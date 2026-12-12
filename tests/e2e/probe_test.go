// SPDX-License-Identifier: MIT
package e2e

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"github.com/edgard/iperf3_exporter/internal/collector"
	"github.com/edgard/iperf3_exporter/internal/config"
	"github.com/edgard/iperf3_exporter/internal/iperf"
	"github.com/edgard/iperf3_exporter/internal/server"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/exporter-toolkit/web"
)

type runFunc func(context.Context, iperf.Config) iperf.Result

func (f runFunc) Run(ctx context.Context, c iperf.Config) iperf.Result { return f(ctx, c) }
func newServer(limit int, f runFunc) *server.Server {
	c := config.NewConfig()
	c.Logger = slog.Default()
	c.MaxConcurrent = limit
	return server.NewWithRunner(c, f)
}
func get(h http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}
func contains(t *testing.T, s string, want ...string) {
	t.Helper()
	for _, v := range want {
		if !strings.Contains(s, v) {
			t.Fatalf("missing %q in %.1000s", v, s)
		}
	}
}

func TestProductionHandler(t *testing.T) {
	calls := 0
	s := newServer(0, func(ctx context.Context, c iperf.Config) iperf.Result {
		calls++
		if c.Target != "host" || c.Port != 1234 || c.Period != 2*time.Second || c.Bind != "::1" || !c.ReverseMode || !c.UDPMode || c.Bitrate != "5M" {
			t.Errorf("unexpected config %+v", c)
		}
		return iperf.Result{Success: true, SentBytes: 123}
	})
	w := get(s, "/probe?target=host&port=1234&period=2s&bind=::1&reverse_mode=true&udp_mode=true&bitrate=5M")
	contains(t, w.Body.String(), `iperf3_sent_bytes{port="1234",target="host"} 123`, "iperf3_sent_packets")
	get(s, "/metrics")
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestRegistries(t *testing.T) {
	f := func(context.Context, iperf.Config) iperf.Result { return iperf.Result{} }
	a, b := newServer(0, f), newServer(0, f)
	get(a, "/probe?target=a")
	get(a, "/metrics")
	for i, s := range []*server.Server{a, b} {
		body := get(s, "/metrics").Body.String()
		count := []string{"1", "0"}[i]
		contains(t, body, "iperf3_exporter_errors_total "+count, "iperf3_exporter_duration_seconds_count "+count, "go_goroutines", "iperf3_exporter_build_info", "go_build_info", "promhttp_metric_handler_requests_in_flight 1", `promhttp_metric_handler_requests_total{code="200"} `+count)
		if runtime.GOOS == "linux" {
			contains(t, body, "process_cpu_seconds_total", "process_resident_memory_bytes")
		}
		if strings.Contains(body, "iperf3_up") {
			t.Fatal("probe series leaked")
		}
	}
}

func TestProbeInputs(t *testing.T) {
	var calls int
	s := newServer(0, func(_ context.Context, c iperf.Config) iperf.Result {
		calls++
		if c.Port != 5201 || c.Period != 5*time.Second {
			t.Error(c)
		}
		if calls == 3 && (c.Target != "fe80::1%eth0" || c.Bind != "fe80::2%eth0") {
			t.Error(c)
		}
		return iperf.Result{Success: true}
	})
	for _, p := range []string{"127.0.0.1&bind=127.0.0.1", "::1&bind=::1", "fe80%3A%3A1%25eth0&bind=fe80%3A%3A2%25eth0", "localhost&bind=127.0.0.1"} {
		contains(t, get(s, "/probe?port=0&period=0s&target="+p).Body.String(), `port="5201"`)
	}
	for _, p := range []string{"", "x&port=-1", "x&bind=%", "x&period=-1s"} {
		if get(s, "/probe?target="+p).Code != 400 {
			t.Error(p)
		}
	}
	if calls != 4 {
		t.Fatal(calls)
	}
}

func TestOverlap(t *testing.T) {
	entered := make(chan struct{})
	unblock := make(chan struct{})
	s := newServer(0, func(_ context.Context, c iperf.Config) iperf.Result {
		if c.Target == "first" {
			close(entered)
			<-unblock
			return iperf.Result{Success: true, SentBytes: 17}
		}
		return iperf.Result{SentBytes: 35}
	})
	done := make(chan string)
	go func() { done <- get(s, "/probe?target=first&port=1").Body.String() }()
	<-entered
	second := get(s, "/probe?target=second&port=2&udp_mode=true").Body.String()
	close(unblock)
	first := <-done
	contains(t, first, `iperf3_sent_bytes{port="1",target="first"} 17`, "iperf3_retransmits")
	contains(t, second, `iperf3_sent_bytes{port="2",target="second"} 0`, "iperf3_received_packets")
	if strings.Contains(first, "second\"") || strings.Contains(second, "first") || strings.Contains(second, "retransmits") {
		t.Fatal(first, second)
	}
}
func TestAdmission(t *testing.T) {
	entered := make(chan struct{})
	var calls atomic.Int32
	s := newServer(1, func(ctx context.Context, c iperf.Config) iperf.Result {
		switch calls.Add(1) {
		case 1:
			close(entered)
			<-ctx.Done()
			return iperf.Result{Error: ctx.Err()}
		case 2:
			return iperf.Result{Error: context.DeadlineExceeded}
		default:
			return iperf.Result{Success: true}
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, "GET", "/probe?target=wait", nil))
	}()
	<-entered
	if get(s, "/probe").Code != 400 || get(s, "/probe?target=busy").Code != 429 {
		t.Fatal("admission")
	}
	cancel()
	<-done
	w := get(s, "/probe?target=slow")
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	contains(t, w.Body.String(), `iperf3_up{port="5201",target="slow"} 0`)
	contains(t, get(s, "/probe?target=ok").Body.String(), `iperf3_up{port="5201",target="ok"} 1`)
	contains(t, get(s, "/metrics").Body.String(), "iperf3_exporter_errors_total 4", "iperf3_exporter_duration_seconds_count 3")
}
func TestRepeatGather(t *testing.T) {
	r := prometheus.NewRegistry()
	r.MustRegister(collector.New(iperf.Config{Target: "fixture", Port: 5201}, iperf.Result{Success: true}))
	for range 2 {
		if m, err := r.Gather(); err != nil || len(m) != 6 {
			t.Fatal(m, err)
		}
	}
}

func stub(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell")
	}
	d := t.TempDir()
	path := filepath.Join(d, "iperf3")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	return path
}
func TestGolden(t *testing.T) {
	base := "../../internal/iperf/testdata/"
	cases, err := filepath.Glob(base + "reports/*.json")
	if err != nil || len(cases) < 14 {
		t.Fatal(cases, err)
	}
	stub(t, `exec cat "$REPORT"`)
	cfg := config.NewConfig()
	cfg.Logger = slog.Default()
	s := server.New(cfg)
	for _, file := range cases {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		t.Run(name, func(t *testing.T) {
			t.Setenv("REPORT", file)
			q := "/probe?target=fixture"
			if strings.Contains(name, "-udp") {
				q += "&udp_mode=true"
			}
			if strings.Contains(name, "reverse") {
				q += "&reverse_mode=true"
			}
			w := get(s, q)
			lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
			sort.Strings(lines)
			actual := strings.Join(lines, "\n") + "\n"
			expected, err := os.ReadFile(base + "golden/" + name + ".txt")
			if err != nil {
				t.Fatal(err)
			}
			if name == "failure-udp" {
				// 1.3.1 incorrectly returned TCP families. Use a known UDP schema with zero values.
				schema, err := os.ReadFile(base + "golden/3.10-udp.client.txt")
				if err != nil {
					t.Fatal(err)
				}
				expected = regexp.MustCompile(`(?m)} [^\n]+$`).ReplaceAll(schema, []byte("} 0"))
			} else if strings.Contains(name, "-udp") && !strings.HasPrefix(name, "3.10") {
				expected = regexp.MustCompile(`(?m)^(iperf3_sent_jitter_ms\{.*\}) .+$`).ReplaceAll(expected, []byte("$1 0"))
			}
			if actual != string(expected) {
				t.Errorf("want %s got %s", expected, actual)
			}
		})
	}
}

func TestTrailingSlashRoutes(t *testing.T) {
	cfg := config.NewConfig()
	cfg.MetricsPath, cfg.ProbePath = "/stats/", "/measure/"
	cfg.Logger = slog.Default()
	cfg.WebConfig = &web.FlagConfig{}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	s := server.NewWithRunner(cfg, runFunc(func(context.Context, iperf.Config) iperf.Result { return iperf.Result{Success: true} }))
	contains(t, get(s, "/").Body.String(), "/stats/", "/measure/?target=example.com")
	contains(t, get(s, "/stats/").Body.String(), "iperf3_exporter_errors_total")
	contains(t, get(s, "/measure/?target=host").Body.String(), `iperf3_up{port="5201",target="host"} 1`)
	for _, path := range []string{"//", "/stats//", "/measure/../", "/debug/pprof/", "/health/", "/ready/"} {
		cfg.ProbePath = path
		if cfg.Validate() == nil {
			t.Errorf("accepted %q", path)
		}
	}
}

func TestProfilingDisabledUnderCustomRoute(t *testing.T) {
	cfg := config.NewConfig()
	cfg.Profiling = false
	cfg.ProbePath = "/debug/"
	cfg.Logger = slog.Default()
	s := server.NewWithRunner(cfg, runFunc(func(context.Context, iperf.Config) iperf.Result {
		t.Fatal("profile request started a probe")
		return iperf.Result{}
	}))
	for _, path := range []string{"/debug/pprof", "/debug/pprof/", "/debug/pprof/heap"} {
		if w := get(s, path+"?target=host"); w.Code != 404 {
			t.Errorf("%s returned %d", path, w.Code)
		}
	}
}

func TestProfilingMethodsUnderCustomRoute(t *testing.T) {
	cfg := config.NewConfig()
	cfg.ProbePath = "/debug/"
	cfg.Logger = slog.Default()
	s := server.NewWithRunner(cfg, runFunc(func(context.Context, iperf.Config) iperf.Result {
		t.Fatal("profile request started a probe")
		return iperf.Result{}
	}))
	for _, method := range []string{"GET", "HEAD", "POST", "OPTIONS"} {
		want := http.StatusMethodNotAllowed
		if method == "GET" || method == "HEAD" {
			want = http.StatusOK
		}
		for _, path := range []string{"/debug/pprof/", "/debug/pprof/heap", "/debug/pprof/cmdline"} {
			w := httptest.NewRecorder()
			s.ServeHTTP(w, httptest.NewRequest(method, path+"?target=fixture", nil))
			if w.Code != want {
				t.Errorf("%s %s returned %d, want %d", method, path, w.Code, want)
			}
		}
	}
	contains(t, get(s, "/metrics").Body.String(), "iperf3_exporter_duration_seconds_count 0", "iperf3_exporter_errors_total 0")
}

func TestProbeBodyAdmission(t *testing.T) {
	calls := 0
	s := newServer(1, func(context.Context, iperf.Config) iperf.Result {
		calls++
		return iperf.Result{Success: true}
	})
	const limit = 64 << 10
	for _, tc := range []struct {
		body io.Reader
		want int
	}{
		{strings.NewReader(strings.Repeat("x", limit+1)), 413},
		{io.NopCloser(strings.NewReader(strings.Repeat("x", limit+1))), 413},
		{iotest.ErrReader(io.ErrUnexpectedEOF), 400},
		{strings.NewReader(strings.Repeat("x", limit)), 200},
	} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/probe?target=fixture", tc.body))
		if w.Code != tc.want {
			t.Errorf("want %d got %d", tc.want, w.Code)
		}
	}
	if calls != 1 {
		t.Fatalf("got %d runner calls, want 1", calls)
	}
	contains(t, get(s, "/metrics").Body.String(), "iperf3_exporter_duration_seconds_count 1", "iperf3_exporter_errors_total 3")
}
