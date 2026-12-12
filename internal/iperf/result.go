// SPDX-License-Identifier: MIT
package iperf

import (
	"encoding/json"
	"errors"
	"strings"
)

// Pointers distinguish missing and null measurements from measured zeros.
type summary struct {
	Seconds     *float64 `json:"seconds"`
	Bytes       *uint64  `json:"bytes"`
	Retransmits *uint64  `json:"retransmits"`
	Packets     *uint64  `json:"packets"`
	Jitter      *float64 `json:"jitter_ms"`
	Lost        *uint64  `json:"lost_packets"`
	Percent     *float64 `json:"lost_percent"`
}

func (s *summary) valid(udp bool) bool {
	if s == nil || s.Seconds == nil || *s.Seconds <= 0 || s.Bytes == nil {
		return false
	}
	return !udp || (s.Packets != nil && s.Lost != nil && s.Jitter != nil && *s.Jitter >= 0 && s.Percent != nil && *s.Percent >= 0 && *s.Percent <= 100)
}

type report struct {
	Error string `json:"error"`
	Start struct {
		Test struct {
			Protocol string `json:"protocol"`
		} `json:"test_start"`
	} `json:"start"`
	End struct {
		Sent     json.RawMessage `json:"sum_sent"`
		Received json.RawMessage `json:"sum_received"`
		Streams  json.RawMessage `json:"streams"`
		Sum      json.RawMessage `json:"sum"`
	} `json:"end"`
}

func decode(data []byte, udp bool) Result {
	var raw report
	if err := json.Unmarshal(data, &raw); err != nil {
		return failed("invalid_output", err)
	}
	if raw.Error != "" {
		return failed("reported_error", errors.New(raw.Error))
	}
	protocol := "TCP"
	if udp {
		protocol = "UDP"
	}
	if p := raw.Start.Test.Protocol; p != "" && !strings.EqualFold(p, protocol) {
		return failed("invalid_output", errors.New("unexpected protocol"))
	}
	end := raw.End
	var sent, recv *summary
	legacy := udp && end.Sent == nil && end.Received == nil
	if legacy {
		// Decode old-style fields only when neither directional summary exists.
		var streams []struct {
			UDP *summary `json:"udp"`
		}
		if err := json.Unmarshal(end.Streams, &streams); err != nil || len(streams) != 1 {
			return failed("invalid_output", errors.New("expected one legacy UDP stream"))
		}
		sent = streams[0].UDP
		if err := json.Unmarshal(end.Sum, &recv); err != nil {
			return failed("invalid_output", err)
		}
	} else {
		if err := json.Unmarshal(end.Sent, &sent); err != nil {
			return failed("invalid_output", err)
		}
		if err := json.Unmarshal(end.Received, &recv); err != nil {
			return failed("invalid_output", err)
		}
	}
	if !sent.valid(udp) || !recv.valid(udp) {
		return failed("invalid_output", errors.New("missing or invalid test summary"))
	}
	r := Result{Success: true, Legacy: legacy, SentSeconds: *sent.Seconds, ReceivedSeconds: *recv.Seconds, SentBytes: float64(*sent.Bytes), ReceivedBytes: float64(*recv.Bytes)}
	if !udp {
		r.MissingRetransmits = sent.Retransmits == nil
		if !r.MissingRetransmits {
			r.Retransmits = float64(*sent.Retransmits)
		}
		return r
	}
	r.SentPackets, r.ReceivedPackets = float64(*sent.Packets), float64(*recv.Packets)
	r.SentJitter, r.ReceivedJitter = *sent.Jitter, *recv.Jitter
	r.SentLostPackets, r.ReceivedLostPackets = float64(*sent.Lost), float64(*recv.Lost)
	r.SentLostPercent, r.ReceivedLostPercent = *sent.Percent, *recv.Percent
	return r
}
