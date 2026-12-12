// Copyright 2019 Edgard Castro
// SPDX-License-Identifier: MIT

// Package main provides the entry point for the iperf3_exporter.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/edgard/iperf3_exporter/internal/config"
	"github.com/edgard/iperf3_exporter/internal/iperf"
	"github.com/edgard/iperf3_exporter/internal/server"
)

func main() {
	// Parse command line flags
	cfg := config.ParseFlags()

	// Log version and build information
	cfg.Logger.Info("Starting iperf3 exporter")

	// Check if iperf3 exists
	if err := iperf.CheckIperf3Exists(); err != nil {
		cfg.Logger.Error("iperf3 command not found, please install iperf3", "err", err)
		os.Exit(1)
	}

	srv := server.New(cfg)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, srv, 30*time.Second); err != nil {
		cfg.Logger.Error("HTTP server failed", "err", err)
		os.Exit(1)
	}
	cfg.Logger.Info("Server stopped gracefully")
}

func serve(ctx context.Context, srv *server.Server, grace time.Duration) error {
	if ctx.Err() != nil {
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- srv.Start() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), grace)
		defer cancel()
		if err := srv.Stop(drain); err != nil {
			return err
		}
		return <-done
	}
}
