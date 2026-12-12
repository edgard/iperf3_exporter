// SPDX-License-Identifier: MIT
package iperf

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDecode(t *testing.T) {
	for _, s := range []string{"", "null", "{}", "{", `{"error":"busy"}`, `{"end":{"sum_received":{}}}`} {
		for _, udp := range []bool{false, true} {
			if r := decode([]byte(s), udp); r.Success || r.Error == nil {
				t.Error(s)
			}
		}
	}
	const valid = `{"start":{"test_start":{"protocol":"TCP"}},"end":{"sum_sent":{"bytes":0,"seconds":1},"sum_received":{"bytes":0,"seconds":1}}}`
	for _, change := range [][2]string{{"TCP", "UDP"}, {`"bytes":0`, `"bytes":-1`}, {`"bytes":0`, `"bytes":null`}, {"seconds\":1", "seconds\":0"}, {"seconds\":1", "seconds\":1e999"}} {
		if decode([]byte(strings.Replace(valid, change[0], change[1], 1)), false).Success {
			t.Error(change)
		}
	}
	for _, missing := range []bool{true, false} {
		s := valid
		if !missing {
			s = strings.Replace(s, `"bytes"`, `"retransmits":0,"bytes"`, 1)
		}
		r := decode([]byte(s), false)
		if !r.Success || r.Retransmits != 0 || r.MissingRetransmits != missing {
			t.Error(r)
		}
	}
}
func TestDirectional(t *testing.T) {
	const template = `{"start":{"test_start":{"protocol":"UDP","reverse":%d}},"end":{"sum_sent":{"bytes":12000,"seconds":1,"packets":12,"jitter_ms":0,"lost_packets":0,"lost_percent":0},"sum_received":{"bytes":9000,"seconds":1,"packets":9,"jitter_ms":2,"lost_packets":3,"lost_percent":25},"sum":{"bytes":123}}}`
	for reverse := range 2 {
		s := fmt.Sprintf(template, reverse)
		r := decode([]byte(s), true)
		if !r.Success || r.SentBytes != 12000 || r.ReceivedBytes != 9000 || r.SentPackets != 12 || r.ReceivedPackets != 9 || r.SentLostPackets != 0 || r.ReceivedLostPackets != 3 || r.ReceivedLostPercent != 25 || r.ReceivedJitter != 2 {
			t.Error(r)
		}
		// Directional reports must not depend on the shape of the legacy summary.
		withLegacy := strings.Replace(s, `"sum":{"bytes":123}`, `"sum":{"bytes":-1}`, 1)
		if got := decode([]byte(withLegacy), true); !got.Success || got.ReceivedBytes != 9000 {
			t.Errorf("unused aggregate affected directional report: %+v", got)
		}
		for _, change := range [][2]string{{"sum_received", "missing"}, {"percent\":25", "percent\":101"}, {"packets\":9", "packets\":-1"}} {
			if decode([]byte(strings.Replace(s, change[0], change[1], 1)), true).Success {
				t.Error(change)
			}
		}
	}
	for _, v := range []string{"3.10", "3.11", "3.22.1"} {
		for _, direction := range []string{"", "-reverse"} {
			data, err := os.ReadFile("testdata/reports/" + v + "-udp" + direction + ".client.json")
			if err != nil {
				t.Fatal(err)
			}
			r := decode(data, true)
			if !r.Success || r.Legacy != (v == "3.10") {
				t.Error(v, r)
			}
			if v == "3.10" {
				if decode(bytes.Replace(data, []byte(`"sum"`), []byte(`"other"`), 1), true).Success {
					t.Error("missing legacy sum")
				}
			} else if decode(bytes.Replace(data, []byte("sum_sent"), []byte("other"), 1), true).Success {
				t.Error("masked incomplete pair")
			}
		}
	}
}
func TestProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell")
	}
	d := t.TempDir()
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	c := Config{Target: "localhost", Port: 5201, Period: 3 * time.Second, Timeout: 3500 * time.Millisecond}
	for _, tc := range []struct{ script, cause string }{
		{`echo '{"error":"busy"}'; exit 1`, "reported_error"},
		{"echo fail >&2; exit 1", "execution"},
		{"echo broken", "invalid_output"},
		{"exec yes", "overflow"},
		{"exec yes >&2", "overflow"},
		{"exec sleep 10", "timeout"},
		{"exec sleep 10", "cancelled"},
		{`echo '{"end":{"sum_sent":{"bytes":1,"seconds":1},"sum_received":{"bytes":1,"seconds":1}}}'`, "success"},
	} {
		if err := os.WriteFile(filepath.Join(d, "iperf3"), []byte("#!/bin/sh\n"+tc.script+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
		for _, jsonLog := range []bool{false, true} {
			var b bytes.Buffer
			opts := &slog.HandlerOptions{Level: slog.LevelDebug}
			var h slog.Handler = slog.NewTextHandler(&b, opts)
			if jsonLog {
				h = slog.NewJSONHandler(&b, opts)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			if tc.cause == "timeout" {
				cancel()
				ctx, cancel = context.WithTimeout(t.Context(), 50*time.Millisecond)
			}
			if tc.cause == "cancelled" {
				cancel()
			}
			r := NewRunner(slog.New(h)).Run(ctx, c)
			cancel()
			if r.Cause != tc.cause && (tc.cause != "success" || !r.Success) {
				t.Fatal(tc.cause, r, b.String())
			}
			for _, field := range []string{"period", "timeout", "target", "localhost", "port", "5201", "mode", "tcp", "outcome", tc.cause} {
				if !strings.Contains(b.String(), field) {
					t.Error(field, b.String())
				}
			}
			if tc.cause == "reported_error" && !strings.Contains(b.String(), "busy") {
				t.Error(b.String())
			}
			if tc.cause == "overflow" && (!strings.Contains(b.String(), "exceeds") || b.Len() > maxLog) {
				t.Error(b.Len())
			}
		}
	}
}
func TestLimits(t *testing.T) {
	for _, limit := range []int{maxStdout, maxStderr} {
		ctx, cancel := context.WithCancelCause(t.Context())
		w := limitedOutput{limit: limit, cancel: cancel}
		_, _ = w.Write(make([]byte, limit))
		if ctx.Err() != nil {
			t.Fatal("exact limit")
		}
		_, _ = w.Write([]byte("x"))
		if w.buf.Len() != limit || ctx.Err() == nil {
			t.Fatal("overflow")
		}
		cancel(nil)
	}
}
func FuzzDecode(f *testing.F) {
	paths, _ := filepath.Glob("testdata/reports/*.json")
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data, strings.Contains(path, "udp"))
	}
	f.Add([]byte(`{"end":`), true)
	for _, number := range []string{"1e999", "-1", "18446744073709551616", "null"} {
		f.Add(fmt.Appendf(nil, `{"end":{"sum_sent":{"seconds":1,"bytes":%s},"sum_received":{"seconds":1,"bytes":0}}}`, number), false)
	}
	f.Fuzz(func(t *testing.T, data []byte, udp bool) {
		r := decode(data, udp)
		if r.Success && (r.Error != nil || r.SentSeconds <= 0 || r.ReceivedSeconds <= 0) {
			t.Fatal(r)
		}
		if !r.Success && r.Error == nil {
			t.Fatal("missing error")
		}
	})
}
