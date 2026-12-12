// Copyright 2019 Edgard Castro
// SPDX-License-Identifier: MIT

package config

import (
	"html"
	"strconv"

	"github.com/prometheus/common/version"
	"github.com/prometheus/exporter-toolkit/web"
)

// GetLandingConfig returns the landing page configuration.
func (c *Config) GetLandingConfig() web.LandingConfig {
	config := web.LandingConfig{
		Name:        "iPerf3 Exporter",
		Description: "The iPerf3 exporter allows iPerf3 probing of endpoints for Prometheus monitoring.",
		Version:     version.Info(),
		Links: []web.LandingLinks{
			{
				Address: c.MetricsPath,
				Text:    "Metrics",
			},
		},
		HeaderColor: "#1a73e8",
	}

	// Add probe information
	probe := html.EscapeString(c.ProbePath)
	config.ExtraHTML = `
    <h2>Quick Start</h2>
    <p>To probe a target:</p>
    <pre><a href="` + probe + `?target=example.com">` + probe + `?target=example.com</a></pre>

    <h2>Probe Parameters</h2>
    <table>
        <tr>
            <th>Parameter</th>
            <th>Description</th>
            <th>Default</th>
        </tr>
        <tr>
            <td>target</td>
            <td>Target host to probe (required)</td>
            <td>-</td>
        </tr>
        <tr>
            <td>port</td>
            <td>Port that the target iperf3 server is listening on</td>
            <td>5201</td>
        </tr>
        <tr>
            <td>reverse_mode</td>
            <td>Run iperf3 in reverse mode (server sends, client receives)</td>
            <td>false</td>
        </tr>
        <tr>
            <td>udp_mode</td>
            <td>Run iperf3 in UDP mode instead of TCP</td>
            <td>false</td>
        </tr>
        <tr>
            <td>bitrate</td>
            <td>Target bitrate in bits/sec (format: #[KMG][/#]). For UDP mode, iperf3 defaults to 1 Mbit/sec if not specified.</td>
            <td>-</td>
        </tr>
        <tr>
            <td>period</td>
            <td>Duration up to 24h, rounded to the nearest second (minimum 1s). Zero selects the default.</td>
            <td>5s</td>
        </tr>
    <tr><td>bind</td><td>Local source address</td><td>automatic</td></tr>
    </table>
    <p>The configured timeout caps the test. A scrape timeout header reserves 500ms for the response. The test must fit strictly inside the remaining budget.</p>

    <h2>Prometheus Configuration Example</h2>
    <pre>
scrape_configs:
  - job_name: 'iperf3'
    metrics_path: ` + html.EscapeString(strconv.Quote(c.ProbePath)) + `
    static_configs:
      - targets:
        - foo.server
        - bar.server
    params:
      port: ['5201']
      # bind: ['192.0.2.1']
      # Optional: enable reverse mode
      # reverse_mode: ['true']
      # Optional: enable UDP mode
      # udp_mode: ['true']
      # Optional: set bitrate limit
      # bitrate: ['100M']
      # Optional: set test period
      # period: ['10s']
    relabel_configs:
      - source_labels: [__address__]
        target_label: __param_target
      - source_labels: [__param_target]
        target_label: instance
      - target_label: __address__
        replacement: 127.0.0.1:9579  # The iPerf3 exporter's real hostname:port.
    </pre>
    `

	// Add custom CSS
	config.ExtraCSS = `
    table {
        border-collapse: collapse;
        width: 100%;
    }
    th, td {
        text-align: left;
        padding: 8px;
        border-bottom: 1px solid #ddd;
    }
    th {
        background-color: #f2f2f2;
    }
    pre {
        background-color: #f5f5f5;
        padding: 10px;
        border-radius: 5px;
        overflow-x: auto;
    }
    `

	return config
}
