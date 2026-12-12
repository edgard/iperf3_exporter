// SPDX-License-Identifier: MIT
package server

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/edgard/iperf3_exporter/internal/iperf"
)

const scrapeHeader = "X-Prometheus-Scrape-Timeout-Seconds"

func parseProbe(r *http.Request, start time.Time, timeout time.Duration) (iperf.Config, error) {
	var c iperf.Config
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return c, errors.New("invalid query encoding")
	}
	for k, values := range q {
		if !validArgument(k) {
			return c, errors.New("invalid query key")
		}
		for _, v := range values {
			if !validArgument(v) {
				return c, errors.New("invalid query value")
			}
		}
	}
	c.Target = q.Get("target")
	if strings.TrimSpace(c.Target) == "" {
		return c, errors.New("'target' parameter must be specified")
	}
	c.Bind = q.Get("bind")
	c.Bitrate = q.Get("bitrate")
	if !iperf.ValidateBitrate(c.Bitrate) {
		return c, errors.New("invalid bitrate or burst size")
	}
	if v := q.Get("port"); v != "" {
		c.Port, err = strconv.Atoi(v)
		if err != nil || c.Port < 0 || c.Port > 65535 {
			return c, errors.New("port must be 1–65535 or 0 for default")
		}
	}
	if c.Port == 0 {
		c.Port = 5201
	}
	for key, dst := range map[string]*bool{"udp_mode": &c.UDPMode, "reverse_mode": &c.ReverseMode} {
		if v := q.Get(key); v != "" {
			*dst, err = strconv.ParseBool(v)
			if err != nil {
				return c, fmt.Errorf("%s must be a boolean", key)
			}
		}
	}
	if v := q.Get("period"); v != "" {
		c.Period, err = time.ParseDuration(v)
		if err != nil || c.Period < 0 || c.Period > 24*time.Hour {
			return c, errors.New("invalid period (maximum 24h)")
		}
	}
	if c.Period == 0 {
		c.Period = 5 * time.Second
	}
	if deadline, ok := r.Context().Deadline(); ok {
		timeout = min(timeout, deadline.Sub(start))
	}
	if values := r.Header.Values(scrapeHeader); len(values) > 0 {
		seconds, err := strconv.ParseFloat(values[0], 64)
		if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0.5 {
			return c, errors.New("invalid scrape timeout")
		}
		if seconds-0.5 < timeout.Seconds() {
			timeout = time.Duration((seconds - 0.5) * float64(time.Second))
		}
	}
	if timeout <= time.Second {
		return c, errors.New("insufficient timeout for a one-second test")
	}
	c.Timeout = timeout
	rounded := max(1, time.Duration(math.RoundToEven(c.Period.Seconds())))
	c.Period = min(rounded, (timeout-1)/time.Second) * time.Second
	return c, nil
}

func validArgument(v string) bool { return utf8.ValidString(v) && !strings.ContainsRune(v, 0) }
