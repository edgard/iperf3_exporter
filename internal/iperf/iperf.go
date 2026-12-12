// Copyright 2019 Edgard Castro
// SPDX-License-Identifier: MIT

// Package iperf provides functionality for running iperf3 tests and parsing results.
package iperf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Runner defines the interface for running iperf3 tests.
type Runner interface {
	Run(ctx context.Context, cfg Config) Result
}

// DefaultRunner is the default implementation of the Runner interface.
type DefaultRunner struct {
	Logger *slog.Logger
}

// NewRunner creates a new default iperf3 runner.
func NewRunner(logger *slog.Logger) Runner {
	return &DefaultRunner{
		Logger: logger,
	}
}

// Result represents the parsed result from an iperf3 test.
type Result struct {
	Success         bool
	SentSeconds     float64
	SentBytes       float64
	ReceivedSeconds float64
	ReceivedBytes   float64
	// TCP-specific fields
	Retransmits float64
	// UDP-specific fields
	SentPackets                float64
	SentJitter                 float64
	SentLostPackets            float64
	SentLostPercent            float64
	ReceivedPackets            float64
	ReceivedJitter             float64
	ReceivedLostPackets        float64
	ReceivedLostPercent        float64
	Cause                      string
	Legacy, MissingRetransmits bool
	Error                      error
}

// Config represents the configuration for an iperf3 test.
type Config struct {
	Target      string
	Port        int
	Period      time.Duration
	Timeout     time.Duration
	ReverseMode bool
	UDPMode     bool
	Bitrate     string
	Bind        string
}

var bitratePattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?([KMG])?(\/[0-9]+)?$`)

// ValidateBitrate validates the bitrate format.
func ValidateBitrate(bitrate string) bool {
	if bitrate == "" {
		return true
	}

	if !bitratePattern.MatchString(bitrate) {
		return false
	}
	if _, suffix, ok := strings.Cut(bitrate, "/"); ok {
		n, err := strconv.Atoi(suffix)
		return err == nil && n > 0 && n <= 1000
	}
	return true
}

const (
	maxStdout = 1 << 20
	maxStderr = 64 << 10
	maxLog    = 4096
)

// Capped writers keep accepting pipe writes while the cancelled command exits.
type limitedOutput struct {
	buf    bytes.Buffer
	limit  int
	stream string
	cancel context.CancelCauseFunc
}

func (w *limitedOutput) Write(p []byte) (int, error) {
	n := min(len(p), w.limit-w.buf.Len())
	_, _ = w.buf.Write(p[:n])
	if n < len(p) {
		w.cancel(fmt.Errorf("%s exceeds %d bytes", w.stream, w.limit))
	}
	return len(p), nil
}

func arguments(c Config) []string {
	args := []string{"-J", "-i", "0", "-t", strconv.FormatInt(int64(c.Period/time.Second), 10), "-c", c.Target, "-p", strconv.Itoa(c.Port)}
	if c.Bind != "" {
		args = append(args, "-B", c.Bind)
	}
	if c.ReverseMode {
		args = append(args, "-R")
	}
	if c.UDPMode {
		args = append(args, "-u")
		if c.Bitrate == "" {
			c.Bitrate = "1M"
		}
	}
	if c.Bitrate != "" {
		args = append(args, "-b", c.Bitrate)
	}
	return args
}

func failed(cause string, err error) Result { return Result{Cause: cause, Error: err} }

func (r *DefaultRunner) Run(ctx context.Context, c Config) Result {
	result := execute(ctx, c)
	outcome := "success"
	if !result.Success {
		outcome = result.Cause
		reason := result.Error.Error()
		r.Logger.Error("iperf3 failed", "target", c.Target, "cause", outcome, "reason", reason[:min(len(reason), maxLog)])
	}
	mode := "tcp"
	if c.UDPMode {
		mode = "udp"
	}
	r.Logger.Debug("probe completed",
		"target", c.Target, "port", c.Port, "mode", mode, "reverse", c.ReverseMode,
		"period", c.Period, "timeout", c.Timeout, "outcome", outcome,
		"legacy_udp", result.Legacy, "retransmits_unavailable", result.MissingRetransmits,
	)
	return result
}

func execute(parent context.Context, c Config) Result {
	if c.Period < time.Second || !ValidateBitrate(c.Bitrate) {
		return failed("invalid_config", errors.New("invalid test period or bitrate"))
	}
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	out := limitedOutput{limit: maxStdout, stream: "stdout", cancel: cancel}
	stderr := limitedOutput{limit: maxStderr, stream: "stderr", cancel: cancel}
	cmd := exec.CommandContext(ctx, GetIperfCmd(), arguments(c)...)
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if cause := context.Cause(ctx); cause != nil {
		switch {
		case errors.Is(cause, context.DeadlineExceeded):
			return failed("timeout", cause)
		case errors.Is(cause, context.Canceled):
			return failed("cancelled", cause)
		default:
			return failed("overflow", cause)
		}
	}
	result := decode(out.buf.Bytes(), c.UDPMode)
	if err != nil && result.Cause != "reported_error" {
		detail, _ := io.ReadAll(io.LimitReader(&stderr.buf, maxLog))
		return failed("execution", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(detail))))
	}
	return result
}

func CheckIperf3Exists() error { _, err := exec.LookPath(GetIperfCmd()); return err }
