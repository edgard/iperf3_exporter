// SPDX-License-Identifier: MIT

//go:build unix

package e2e

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/edgard/iperf3_exporter/internal/config"
	"github.com/edgard/iperf3_exporter/internal/server"
)

func TestChildCleanup(t *testing.T) {
	pidfile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("PIDFILE", pidfile)
	stub(t, `echo $$ > "$PIDFILE"
printf '{"end":'
exec sleep 20`)
	cfg := config.NewConfig()
	cfg.Logger = slog.Default()
	cfg.Timeout = 1400 * time.Millisecond
	cfg.MaxConcurrent = 1
	s := server.New(cfg)
	ts := httptest.NewServer(s)
	defer ts.Close()
	for _, kind := range []string{"fixed", "chunked", "empty", "timeout"} {
		disconnect := kind != "timeout"
		method := http.MethodGet
		var bodyReader io.Reader
		switch kind {
		case "fixed":
			method, bodyReader = http.MethodPost, strings.NewReader("ignored")
		case "chunked":
			method, bodyReader = http.MethodPost, io.NopCloser(strings.NewReader("ignored"))
		}
		ctx, cancel := context.WithCancel(t.Context())
		req, err := http.NewRequestWithContext(ctx, method, ts.URL+"/probe?target=slow&udp_mode=true", bodyReader)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		done := make(chan string, 1)
		go func() {
			r, err := ts.Client().Do(req)
			if err != nil {
				done <- err.Error()
				return
			}
			defer func() { _ = r.Body.Close() }()
			data, _ := io.ReadAll(r.Body)
			done <- fmt.Sprint(r.StatusCode, string(data))
		}()
		var pid int
		for range 100 {
			data, _ := os.ReadFile(pidfile)
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			if pid > 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if pid <= 0 {
			cancel()
			t.Fatal("child did not start")
		}
		if disconnect {
			cancel()
		}
		body := <-done
		cancel()
		if !disconnect {
			contains(t, body, "200", `iperf3_up{port="5201",target="slow"} 0`, "iperf3_sent_packets")
		}
		for range 80 {
			if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			t.Fatalf("%s HTTP/1.1 request left child %d running", kind, pid)
		}
		if err := os.Remove(pidfile); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOverflowRecovery(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CHILD_LOG", filepath.Join(dir, "calls"))
	stub(t, `echo "$$ $*" >> "$CHILD_LOG"
case "$7" in
  stdout) exec yes ;;
  stderr) exec yes >&2 ;;
  *) echo '{"end":{"sum_sent":{"bytes":1,"seconds":1},"sum_received":{"bytes":1,"seconds":1}}}' ;;
esac`)
	cfg := config.NewConfig()
	cfg.Logger = slog.Default()
	cfg.Timeout = 5 * time.Second
	cfg.MaxConcurrent = 1
	s := server.New(cfg)
	for _, stream := range []string{"stdout", "stderr"} {
		w := get(s, "/probe?target="+stream+"&udp_mode=true")
		if w.Code != http.StatusOK {
			t.Fatal(w.Code)
		}
		contains(t, w.Body.String(), "iperf3_up{port=\"5201\",target=\""+stream+"\"} 0", "iperf3_received_packets")
	}
	r := httptest.NewRequest("GET", "/probe?target=fe80::1%25eth0&bind=fe80::2%25eth0&port=6000&reverse_mode=true&bitrate=1M/10", nil)
	r.Header.Set("X-Prometheus-Scrape-Timeout-Seconds", "4")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	contains(t, w.Body.String(), `iperf3_up{port="6000",target="fe80::1%eth0"} 1`)
	contains(t, get(s, "/metrics").Body.String(), "iperf3_exporter_errors_total 2", "iperf3_exporter_duration_seconds_count 3")
	data, err := os.ReadFile(os.Getenv("CHILD_LOG"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	want := []string{
		"-J -i 0 -t 4 -c stdout -p 5201 -u -b 1M",
		"-J -i 0 -t 4 -c stderr -p 5201 -u -b 1M",
		"-J -i 0 -t 3 -c fe80::1%eth0 -p 6000 -B fe80::2%eth0 -R -b 1M/10",
	}
	if len(lines) != len(want) {
		t.Fatal(lines)
	}
	for i, line := range lines {
		id, args, _ := strings.Cut(line, " ")
		pid, err := strconv.Atoi(id)
		if err != nil || pid <= 0 || args != want[i] {
			t.Fatal(line)
		}
		if !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			t.Fatalf("child %d still present", pid)
		}
	}
}
