// Copyright 2019 Edgard Castro
// SPDX-License-Identifier: MIT

// Package collector provides the Prometheus collector for iperf3 metrics.
package collector

import (
	"strconv"

	"github.com/edgard/iperf3_exporter/internal/iperf"
	"github.com/prometheus/client_golang/prometheus"
)

// Collector exposes one completed test. Gathering never starts a subprocess.
type Collector struct {
	cfg    iperf.Config
	result iperf.Result
}

func New(cfg iperf.Config, result iperf.Result) *Collector { return &Collector{cfg, result} }

func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	prometheus.DescribeByCollect(c, ch)
}

func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	r := c.result
	up := 1.0
	if !r.Success {
		up = 0
		r = iperf.Result{}
	}
	emit := func(name, help string, value float64) {
		desc := prometheus.NewDesc("iperf3_"+name, help, []string{"target", "port"}, nil)
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, value, c.cfg.Target, strconv.Itoa(c.cfg.Port))
	}
	emit("up", "Was the last iperf3 probe successful (1 for success, 0 for failure).", up)
	emit("sent_seconds", "Total seconds spent sending packets.", r.SentSeconds)
	emit("sent_bytes", "Total sent bytes for the last test run.", r.SentBytes)
	emit("received_seconds", "Total seconds spent receiving packets.", r.ReceivedSeconds)
	emit("received_bytes", "Total received bytes for the last test run.", r.ReceivedBytes)
	if !c.cfg.UDPMode {
		emit("retransmits", "Total retransmits for the last test run.", r.Retransmits)
		return
	}
	emit("sent_packets", "Total sent packets for the last UDP test run.", r.SentPackets)
	emit("sent_jitter_ms", "Jitter in milliseconds for sent packets in UDP mode.", r.SentJitter)
	emit("sent_lost_packets", "Total lost packets from the sender in the last UDP test run.", r.SentLostPackets)
	emit("sent_lost_percent", "Percentage of packets lost from the sender in the last UDP test run.", r.SentLostPercent)
	emit("received_packets", "Total received packets for the last UDP test run.", r.ReceivedPackets)
	emit("received_jitter_ms", "Jitter in milliseconds for received packets in UDP mode.", r.ReceivedJitter)
	emit("received_lost_packets", "Total lost packets at the receiver in the last UDP test run.", r.ReceivedLostPackets)
	emit("received_lost_percent", "Percentage of packets lost at the receiver in the last UDP test run.", r.ReceivedLostPercent)
}
