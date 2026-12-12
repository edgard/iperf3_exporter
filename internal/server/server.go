// Copyright 2019 Edgard Castro
// SPDX-License-Identifier: MIT

// Package server provides the HTTP server for the iperf3 exporter.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"sync"
	"time"

	"github.com/edgard/iperf3_exporter/internal/collector"
	"github.com/edgard/iperf3_exporter/internal/config"
	"github.com/edgard/iperf3_exporter/internal/iperf"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	versioncollector "github.com/prometheus/client_golang/prometheus/collectors/version"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/exporter-toolkit/web"
)

type Server struct {
	config   *config.Config
	logger   *slog.Logger
	server   *http.Server
	runner   iperf.Runner
	duration prometheus.Summary
	failures prometheus.Counter
	slots    chan struct{}
	cancel   context.CancelFunc
	mu       sync.Mutex
	closed   bool
	active   sync.WaitGroup
}

func New(cfg *config.Config) *Server { return NewWithRunner(cfg, iperf.NewRunner(cfg.Logger)) }

func NewWithRunner(cfg *config.Config, runner iperf.Runner) *Server {
	s := &Server{
		config: cfg, logger: cfg.Logger, runner: runner,
		duration: prometheus.NewSummary(prometheus.SummaryOpts{Name: "iperf3_exporter_duration_seconds", Help: "Duration of collections by the iperf3 exporter."}),
		failures: prometheus.NewCounter(prometheus.CounterOpts{Name: "iperf3_exporter_errors_total", Help: "Errors raised by the iperf3 exporter."}),
	}
	if cfg.MaxConcurrent > 0 {
		s.slots = make(chan struct{}, cfg.MaxConcurrent)
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		versioncollector.NewCollector("iperf3_exporter"),
		collectors.NewBuildInfoCollector(),
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		s.duration, s.failures,
	)
	mux := http.NewServeMux()
	mux.Handle(cfg.MetricsPath, promhttp.InstrumentMetricHandler(reg, promhttp.HandlerFor(reg, promhttp.HandlerOpts{})))
	mux.HandleFunc(cfg.ProbePath, s.probeHandler)
	mux.HandleFunc("/", s.indexHandler)
	mux.HandleFunc("/health", s.healthHandler)
	mux.HandleFunc("/ready", s.readyHandler)
	// Prevent a custom parent route (e.g. /debug/) from catching profile requests.
	if !cfg.Profiling {
		mux.HandleFunc("/debug/pprof", http.NotFound)
		mux.HandleFunc("/debug/pprof/", http.NotFound)
	} else {
		// Reserve the whole subtree for every method. Otherwise a POST can
		// fall through to a user-configured /debug/ probe or telemetry route.
		profiles := http.NewServeMux()
		profiles.HandleFunc("GET /debug/pprof/", pprof.Index)
		profiles.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
		profiles.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
		profiles.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
		profiles.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
		mux.Handle("/debug/pprof/", profiles)
	}
	base, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.server = &http.Server{
		Handler:      s.withLogging(mux),
		ReadTimeout:  time.Minute,
		WriteTimeout: writeTimeout(cfg.Timeout),
		BaseContext:  func(net.Listener) context.Context { return base },
	}
	return s
}

func writeTimeout(timeout time.Duration) time.Duration {
	const slack = 5 * time.Second
	return max(time.Minute, min(timeout, time.Duration(1<<63-1)-slack)+slack)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.server.Handler.ServeHTTP(w, r) }

func (s *Server) Start() error {
	if s.serverClosed() {
		return nil
	}
	err := web.ListenAndServe(s.server, s.config.WebConfig, s.logger)
	if errors.Is(err, http.ErrServerClosed) && s.serverClosed() {
		return nil
	}
	return err
}

func (s *Server) serverClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	err := s.server.Shutdown(ctx)
	s.cancel()
	if err != nil {
		_ = s.server.Close()
	}
	s.active.Wait()
	return err
}

func (s *Server) probeHandler(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	// HTTP/1.x disconnect monitoring starts once net/http reaches the body EOF.
	// Keep accepting small POSTs, but never reserve a slot while reading them.
	if r.Body != nil && r.Body != http.NoBody {
		const maxBody = 64 << 10
		if _, err := io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, maxBody)); err != nil {
			s.failures.Inc()
			if r.ProtoMajor == 1 {
				w.Header().Set("Connection", "close")
			}
			if _, oversized := errors.AsType[*http.MaxBytesError](err); oversized {
				http.Error(w, "probe body exceeds 64 KiB", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "invalid probe body", http.StatusBadRequest)
			}
			return
		}
	}
	cfg, err := parseProbe(r, start, s.config.Timeout)
	if err != nil {
		s.failures.Inc()
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		http.Error(w, "shutting down", http.StatusServiceUnavailable)
		return
	}
	s.active.Add(1)
	s.mu.Unlock()
	defer s.active.Done()
	if s.slots != nil {
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		default:
			s.failures.Inc()
			http.Error(w, "probe limit reached", http.StatusTooManyRequests)
			return
		}
	}
	ctx, cancel := context.WithDeadline(r.Context(), start.Add(cfg.Timeout))
	defer cancel()

	result := s.runner.Run(ctx, cfg)
	if !result.Success {
		s.failures.Inc()
	}
	s.duration.Observe(time.Since(start).Seconds())
	reg := prometheus.NewRegistry()
	reg.MustRegister(collector.New(cfg, result))
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(w, r)
}

// indexHandler handles requests to the / endpoint using the exporter-toolkit landing page.
func (s *Server) indexHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)

		return
	}

	// Get landing page configuration from config
	landingConfig := s.config.GetLandingConfig()

	// Create and serve the landing page
	landingPage, err := web.NewLandingPage(landingConfig)
	if err != nil {
		s.logger.Warn("Failed to create landing page", "err", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)

		return
	}

	landingPage.ServeHTTP(w, r)
}

// healthHandler handles requests to the /health endpoint.
func (s *Server) healthHandler(w http.ResponseWriter, _ *http.Request) {
	// Check if iperf3 exists
	if err := iperf.CheckIperf3Exists(); err != nil {
		s.logger.Error("iperf3 command not found", "err", err)
		http.Error(w, "iperf3 command not found", http.StatusServiceUnavailable)

		return
	}

	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintln(w, "OK")
}

// readyHandler handles requests to the /ready endpoint.
func (s *Server) readyHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintln(w, "Ready")
}

// withLogging adds logging middleware to the HTTP handler.
func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		// Create a custom response writer to capture the status code
		rw := &responseWriter{
			ResponseWriter: w,
			statusCode:     http.StatusOK,
		}

		next.ServeHTTP(rw, r)

		duration := time.Since(start)

		s.logger.Debug("HTTP request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rw.statusCode,
			"duration", duration.String(),
			"remote_addr", r.RemoteAddr,
		)
	})
}

// responseWriter is a custom response writer that captures the status code.
type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

// WriteHeader captures the status code.
func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}
