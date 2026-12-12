// SPDX-License-Identifier: MIT
package server

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBudget(t *testing.T) {
	for _, tc := range []struct {
		header, period      string
		limit, want, budget time.Duration
	}{
		{"", "0s", 30000, 5, 30000}, {"", "500ms", 30000, 1, 30000}, {"", "2.5s", 30000, 2, 30000}, {"", "1.5s", 30000, 2, 30000}, {"", "1.2s", 30000, 1, 30000},
		{"60", "5s", 10000, 5, 10000}, {"30", "5s", 30000, 5, 29500},
		{"4", "0s", 30000, 3, 3500}, {"4", "5s", 2000, 1, 2000}, {"1.9", "1s", 30000, 1, 1400}, {"", "5s", 5100, 5, 5100}, {"", "5s", 90000, 5, 90000}, {"1e200", "86400s", 30000, 29, 30000}, {"", "1s", 1400, 1, 1400},
		{"", "1s", 1000, 0, 0}, {"1.5", "", 30000, 0, 0}, {"0.5", "", 30000, 0, 0}, {"NaN", "", 30000, 0, 0}, {"+Inf", "", 30000, 0, 0}, {"bad", "", 30000, 0, 0}, {"0", "", 30000, 0, 0}, {"-1", "", 30000, 0, 0},
	} {
		r := httptest.NewRequest("GET", "/probe?target=x&period="+tc.period, nil)
		if tc.header != "" {
			r.Header.Set(scrapeHeader, tc.header)
		}
		c, err := parseProbe(r, time.Now(), tc.limit*time.Millisecond)
		if (err != nil) != (tc.want == 0) || err == nil && (c.Period != tc.want*time.Second || c.Timeout != tc.budget*time.Millisecond) {
			t.Errorf("%+v => %+v %v", tc, c, err)
		}
	}
	start := time.Now()
	ctx, cancel := context.WithDeadline(t.Context(), start.Add(2*time.Second))
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, "GET", "/probe?target=x", nil)
	c, err := parseProbe(r, start, time.Minute)
	if err != nil || c.Timeout != 2*time.Second || c.Period != time.Second {
		t.Fatal(c, err)
	}
}
func TestQuery(t *testing.T) {
	for _, q := range []string{"target=", "target=%20", "target=%ff", "target=x&port=70000", "target=x&port=-1", "target=x&port=no", "target=x&period=-1s", "target=x&period=86401s", "target=x&period=a", "target=x&udp_mode=a", "target=x&reverse_mode=a", "target=x&bitrate=1M/0", "target=x&bitrate=1M/1001", "target=x&bind=%", "target=x&bind=%00", "target=x&bitrate=bad"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.URL.RawQuery = q
		if _, err := parseProbe(r, time.Now(), time.Minute); err == nil {
			t.Error(q)
		}
	}
	for _, q := range []string{"port=0", "period=0s", "port=0&period=0s", "port=&period=&bind=&reverse_mode=&udp_mode=&bitrate=", "port=5201&port=2", "port=&port=1234&period=", "bitrate=0", "bitrate=1M/1", "bitrate=1M/1000"} {
		r := httptest.NewRequest("GET", "/?target=x&"+q, nil)
		c, err := parseProbe(r, time.Now(), time.Minute)
		if err != nil || c.Port != 5201 || c.Period != 5*time.Second {
			t.Error(q, c, err)
		}
	}
}
func FuzzQuery(f *testing.F) {
	for _, s := range []string{"target=localhost", "target=%", "target=x&port=1&port=2", "target=fe80::1%25eth0", "target=x&period=999999999999999s"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, q string) {
		r := httptest.NewRequest("GET", "/", nil)
		r.URL.RawQuery = q
		c, err := parseProbe(r, time.Now(), time.Minute)
		if err == nil && (c.Target == "" || c.Port < 1 || c.Port > 65535 || c.Period < time.Second || c.Period%time.Second != 0 || c.Period >= c.Timeout) {
			t.Fatal(c)
		}
	})
}

func TestWriteTimeout(t *testing.T) {
	if writeTimeout(90*time.Second) != 95*time.Second || writeTimeout(1<<63-1) != 1<<63-1 || writeTimeout(time.Second) != time.Minute {
		t.Fatal("write timeout bounds")
	}
}
