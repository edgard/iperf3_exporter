// Copyright 2019 Edgard Castro
// SPDX-License-Identifier: MIT

// Package config provides configuration handling for the iperf3_exporter.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"strings"
	"time"

	"github.com/alecthomas/kingpin/v2"
	"github.com/prometheus/common/version"
	"github.com/prometheus/exporter-toolkit/web"
	webflag "github.com/prometheus/exporter-toolkit/web/kingpinflag"
)

// Config represents the configuration for the iperf3_exporter.
type Config struct {
	ListenAddress string
	MetricsPath   string
	ProbePath     string
	Timeout       time.Duration
	Logger        *slog.Logger
	WebConfig     *web.FlagConfig
	MaxConcurrent int
	Profiling     bool
}

// NewConfig creates a new Config with default values.
func NewConfig() *Config {
	return &Config{
		ListenAddress: ":9579",
		Profiling:     true,
		MetricsPath:   "/metrics",
		ProbePath:     "/probe",
		Timeout:       30 * time.Second,
	}
}

// ParseFlags parses the command line flags and returns a Config.
func ParseFlags() *Config {
	cfg := NewConfig()

	// Define command-line flags (note: web.listen-address is handled by exporter-toolkit)

	kingpin.Flag("web.telemetry-path", "Path under which to expose metrics.").
		Default(cfg.MetricsPath).StringVar(&cfg.MetricsPath)

	kingpin.Flag("web.probe-path", "Path under which to expose the probe endpoint.").
		Default(cfg.ProbePath).StringVar(&cfg.ProbePath)

	kingpin.Flag("iperf3.timeout", "iperf3 run timeout.").
		Default(cfg.Timeout.String()).DurationVar(&cfg.Timeout)

	kingpin.Flag("iperf3.max-concurrent-probes", "Maximum concurrent probes (0 for unlimited).").Default("0").IntVar(&cfg.MaxConcurrent)
	var explicit bool
	kingpin.Flag("web.enable-pprof", "Enable profiling (implicit default deprecated, use --no-web.enable-pprof to disable).").Default("true").IsSetByUser(&explicit).BoolVar(&cfg.Profiling)
	// Add web configuration flags (TLS, basic auth, etc.)
	cfg.WebConfig = webflag.AddFlags(kingpin.CommandLine, cfg.ListenAddress)

	// Set up logging
	logLevel := kingpin.Flag("log.level", "Only log messages with the given severity or above. One of: [debug, info, warn, error]").
		Default("info").String()

	logFormat := kingpin.Flag("log.format", "Output format of log messages. One of: [logfmt, json]").
		Default("logfmt").String()

	// Version information
	kingpin.Version(version.Print("iperf3_exporter"))
	kingpin.HelpFlag.Short('h')

	// Parse flags
	kingpin.Parse()

	// Startup warnings must be visible even at --log.level=error.
	startup := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if *logFormat == "json" {
		startup = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	} else if *logFormat != "logfmt" {
		startup.Warn("unsupported --log.format, using logfmt")
	}
	if !explicit {
		startup.Warn("Implicit profiling is deprecated and will be disabled in a future major release. Set --web.enable-pprof or --no-web.enable-pprof explicitly.")
	}

	var logLevelSlog slog.Level

	switch *logLevel {
	case "debug":
		logLevelSlog = slog.LevelDebug
	case "info":
		logLevelSlog = slog.LevelInfo
	case "warn":
		logLevelSlog = slog.LevelWarn
	case "error":
		logLevelSlog = slog.LevelError
	default:
		startup.Warn("unsupported --log.level, using info")
		logLevelSlog = slog.LevelInfo
	}

	var handler slog.Handler
	if *logFormat == "json" {
		handler = slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: logLevelSlog})
	} else {
		handler = slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: logLevelSlog})
	}

	cfg.Logger = slog.New(handler)

	// Validate configuration
	if err := cfg.Validate(); err != nil {
		cfg.Logger.Error("Invalid configuration", "err", err)
		os.Exit(1)
	}

	return cfg
}

// Validate validates the configuration.
func (c *Config) Validate() error {
	if c.MetricsPath == c.ProbePath {
		return errors.New("metrics and probe paths must differ")
	}
	for _, p := range []string{c.MetricsPath, c.ProbePath} {
		// ServeMux accepts a trailing slash as a subtree route. Preserve it for
		// existing scrapers while rejecting paths that would be normalized.
		base := strings.TrimSuffix(p, "/")
		reserved := base == "/" || base == "/health" || base == "/ready" ||
			base == "/debug/pprof" || strings.HasPrefix(base, "/debug/pprof/")
		if reserved || !strings.HasPrefix(base, "/") || path.Clean(base) != base ||
			strings.ContainsAny(base, "{}?#%\\ \r\n\t") {
			return fmt.Errorf("invalid or reserved endpoint path %q", p)
		}
	}
	if c.MaxConcurrent < 0 {
		return errors.New("iperf3.max-concurrent-probes cannot be negative")
	}
	if c.Timeout <= 0 {
		return errors.New("timeout must be greater than 0")
	}

	if c.Logger == nil {
		return errors.New("logger cannot be nil")
	}

	// Validate web configuration
	if c.WebConfig == nil {
		return errors.New("web configuration cannot be nil")
	}

	// Note: Additional web config validation is handled by web.ListenAndServe
	// which checks for listen addresses and validates TLS config if provided

	return nil
}
