# iPerf3 Exporter

A Prometheus exporter for iPerf3 network performance metrics.

[![Go Report Card](https://goreportcard.com/badge/github.com/edgard/iperf3_exporter)](https://goreportcard.com/report/github.com/edgard/iperf3_exporter)
[![Docker Pulls](https://img.shields.io/docker/pulls/ghcr.io/edgard/iperf3_exporter.svg)](https://github.com/users/edgard/packages/container/package/iperf3_exporter)
[![License](https://img.shields.io/badge/License-MIT-blue.svg)](https://github.com/edgard/iperf3_exporter/blob/master/LICENSE)

## ⚠️ IMPORTANT: Docker Image Name Change

**The Docker image has moved to GitHub Container Registry (ghcr.io) and the name has changed from `iperf3-exporter` to `iperf3_exporter` following GitHub's naming standards. If you were using the old image name, please update your references.**

The iPerf3 exporter allows iPerf3 probing of endpoints for Prometheus monitoring, enabling you to measure network performance metrics like bandwidth, jitter, and packet loss.

## Features

- Measure network bandwidth between hosts
- Monitor network performance over time
- Support for both TCP and UDP tests
- Configurable test parameters (duration, bitrate, etc.)
- TLS support for secure communication
- Basic authentication for access control
- Health and readiness endpoints for monitoring
- Prometheus metrics for exporter itself

## Installation

### From Binaries

Select a [release](https://github.com/edgard/iperf3_exporter/releases) and Linux architecture. Run in an empty directory.

```bash
set -eu
version=1.3.1
arch=amd64  # or arm64
base=https://github.com/edgard/iperf3_exporter/releases/download/$version
stem=iperf3_exporter-$version-linux-$arch
curl -fsSLO "$base/$stem.tar.gz"
curl -fsSLO "$base/sha256sums.txt"
awk -v file="$stem.tar.gz" '$2 == file' sha256sums.txt | sha256sum -c -
tar -xzf "$stem.tar.gz"
install -Dm755 "$stem/iperf3_exporter" "$HOME/.local/bin/iperf3_exporter"
"$HOME/.local/bin/iperf3_exporter" --version
```

Install iperf3 on PATH before starting the service. We recommend 3.11+ for directional UDP results. The oldest verified client is 3.10. Containers include iperf3.

### Using Docker

```bash
docker run --rm -d -p 9579:9579 --name iperf3_exporter ghcr.io/edgard/iperf3_exporter:latest
```

The Docker images are available for multiple architectures (amd64, arm64) and are published to GitHub Container Registry.

### Building from Source

```bash
# Clone repository
git clone https://github.com/edgard/iperf3_exporter.git
cd iperf3_exporter

# Build
go build -o iperf3_exporter ./cmd/iperf3_exporter

# Run
./iperf3_exporter
```

## Usage

### Starting the Exporter

```bash
./iperf3_exporter [flags]
```

### Configuration

iPerf3 exporter is configured via command-line flags:

| Flag | Description | Default |
|------|-------------|---------|
| `--web.listen-address` | Addresses on which to expose metrics and web interface (repeatable) | `:9579` |
| `--web.telemetry-path` | Path under which to expose metrics | `/metrics` |
| `--web.probe-path` | Path under which to expose the probe endpoint | `/probe` |
| `--iperf3.timeout` | Maximum probe time | `30s` |
| `--iperf3.max-concurrent-probes` | Concurrent probe limit, 0 allows unlimited probes | `0` |
| `--web.enable-pprof` | Expose profiling under /debug/pprof/ | `true` |
| `--web.config.file` | Path to configuration file that can enable TLS or authentication | |
| `--web.systemd-socket` | Use systemd socket activation listeners instead of port listeners (Linux only) | `false` |
| `--log.level` | Only log messages with the given severity or above | `info` |
| `--log.format` | Output format of log messages | `logfmt` |

#### Web Configuration File

The exporter supports a configuration file for TLS and authentication settings. This file is specified with the `--web.config.file` flag.

Example configuration file:

```yaml
tls_server_config:
  cert_file: server.crt
  key_file: server.key

basic_auth_users:
  username: "<replace with a bcrypt password hash>"
```

For more details on the web configuration file format, see the [exporter-toolkit documentation](https://github.com/prometheus/exporter-toolkit/blob/master/docs/web-configuration.md).

To view all available command-line flags, run:

```bash
./iperf3_exporter -h
```

### Timeout Behavior

Budget the smaller of the configured timeout, the remaining request deadline and the first `X-Prometheus-Scrape-Timeout-Seconds` value minus 500 ms. Only the header gets this margin. With no header or earlier deadline the full configured timeout applies (default 30s). A 60s header and 10s limit give 10s. A 30s header and default limit give 29.5s.

The test must fit strictly inside the budget. Round the period to the nearest whole second (ties to even), with a minimum of 1s, then clamp it. A 4s header allows 3s of testing. A 5.1s budget allows 5s. Invalid or nonfinite headers and budgets of 1s or less return HTTP 400. A positive 1s configured limit still allows the service to start.

### Probe Parameters

When making requests to the `/probe` endpoint, the following parameters can be used:

| Parameter | Description | Default |
|-----------|-------------|---------|
| `target` | Target host to probe (required) | - |
| `port` | Port that the target iperf3 server is listening on | 5201 |
| `reverse_mode` | Run iperf3 in reverse mode (server sends, client receives) | false |
| `udp_mode` | Run iperf3 in UDP mode instead of TCP | false |
| `bitrate` | Bits/sec, optional decimal and K/M/G suffix, optional burst of 1–1000 (e.g. 1M/10). Zero removes the rate limit. For UDP mode, iperf3 defaults to 1 Mbit/sec if not specified. | - |
| `period` | Go duration, at most 24h | 5s |
| `bind` | Bind to a specific local IP address or interface | - |

Empty optional values use defaults. The first occurrence wins, even if empty. `port=0` selects 5201 and `period=0s` selects 5s. Use ports 1–65535 otherwise. Encode a scoped address as `fe80::1%25eth0` for target or bind.

```bash
# With an iperf3 server on localhost, these use port 5201 and request 5s.
curl 'http://localhost:9579/probe?target=127.0.0.1&port=0&period=0s'
curl 'http://localhost:9579/probe?target=127.0.0.1&port=&port=1234&period='
# The header reduces the test to 3s.
curl -H 'X-Prometheus-Scrape-Timeout-Seconds: 4' 'http://localhost:9579/probe?target=127.0.0.1'
```

Send probe parameters in the query string. The exporter reads and discards request bodies up to 64 KiB before reserving a probe slot. Larger bodies return HTTP 413 and incomplete bodies return HTTP 400 if the connection is still open.

Malformed encoding, blank targets and invalid options return HTTP 400. When all configured slots are busy, additional valid requests get HTTP 429 immediately. Neither starts a process. A failed or timed-out run returns HTTP 200 with `iperf3_up 0` and zero measurements for the requested mode. Disconnecting cancels the child. The exporter suppresses interval reports and stops a run above 1 MiB stdout or 64 KiB stderr. Diagnostic excerpts are limited to 4 KiB.

### Operating the service

Restrict network access to trusted scrapers. They choose the destinations. The web configuration protects all routes, including profiling. Set `--no-web.enable-pprof` to disable profiling or `--web.enable-pprof` to keep it. Implicit enablement warns once at startup and will become opt-in in a future major release.

Use distinct, clean absolute paths for metrics and probes. A trailing slash preserves subtree routing, so `/measure/` also matches `/measure/child`. The landing page `/`, `/health`, `/ready` and profiling routes are reserved. A missing executable prevents startup. If it disappears later, health returns 503 and probes report failure until restored. Readiness and telemetry remain available. SIGTERM and interrupt allow active requests up to 30s to finish before forced cancellation.

Log levels are `debug`, `info`, `warn` and `error`. Formats are `logfmt` and `json`. Unsupported values warn at startup and independently fall back to info and logfmt.

## Prometheus Configuration

The iPerf3 exporter needs to be passed the target as a parameter, this can be done with relabelling.

Example config:
```yml
scrape_configs:
  - job_name: 'iperf3'
    metrics_path: /probe
    static_configs:
      - targets:
        - foo.server
        - bar.server
    params:
      port: ['5201']
      # Optional: enable reverse mode
      # reverse_mode: ['true']
      # Optional: enable UDP mode
      # udp_mode: ['true']
      # Optional: set bitrate limit
      # bitrate: ['100M']
      # Optional: set test period
      # period: ['10s']
      # Optional: bind to specific interface/IP
      # bind: ['192.168.1.10']
    relabel_configs:
      - source_labels: [__address__]
        target_label: __param_target
      - source_labels: [__param_target]
        target_label: instance
      - target_label: __address__
        replacement: 127.0.0.1:9579  # The iPerf3 exporter's real hostname:port.
```

### Available Metrics

The exporter provides the following metrics:

| Metric | Description | Labels |
|--------|-------------|--------|
| `iperf3_up` | Was the last iperf3 probe successful (1 for success, 0 for failure) | `target`, `port` |
| `iperf3_sent_seconds` | Total seconds spent sending packets | `target`, `port` |
| `iperf3_sent_bytes` | Total sent bytes for the last test run | `target`, `port` |
| `iperf3_received_seconds` | Total seconds spent receiving packets | `target`, `port` |
| `iperf3_received_bytes` | Total received bytes for the last test run | `target`, `port` |
| `iperf3_retransmits` | Total retransmits for the last test run (TCP mode only, omitted in UDP) | `target`, `port` |
| `iperf3_sent_packets` | Total sent packets for the last UDP test run (UDP mode only) | `target`, `port` |
| `iperf3_sent_jitter_ms` | Jitter in milliseconds for sent packets (UDP mode only) | `target`, `port` |
| `iperf3_sent_lost_packets` | Sender loss count (UDP) | `target`, `port` |
| `iperf3_sent_lost_percent` | Sender loss percentage (UDP) | `target`, `port` |
| `iperf3_received_packets` | Receiver packet count (UDP) | `target`, `port` |
| `iperf3_received_jitter_ms` | Receiver jitter in milliseconds (UDP) | `target`, `port` |
| `iperf3_received_lost_packets` | Receiver loss count (UDP) | `target`, `port` |
| `iperf3_received_lost_percent` | Receiver loss percentage (UDP) | `target`, `port` |

Both roles describe the same transfer. The client sends by default and receives in reverse mode. Modern UDP uses each role's own summary. Legacy single-stream UDP uses the stream for sent and the aggregate for received. Those values can overlap and cannot reliably distinguish endpoint loss or jitter. Unavailable TCP retransmits read as zero. Debug logs distinguish missing data from measured zero.

Scrape `/metrics` separately for Go, process, build and HTTP metrics and the following exporter series.

| Metric | Description |
|--------|-------------|
| `iperf3_exporter_duration_seconds` | Summary of executed probes, including failed runs |
| `iperf3_exporter_errors_total` | Rejected (400/413/429) and failed probes, including cancellations |

### Querying the Bandwidth

Each probe returns gauges for one test. Divide bytes by seconds and convert to Mbit/s. Filter failures and zero durations before averaging so a valid zero-throughput test still counts. Avoid `rate()` on these gauges.

Receiver and sender respectively

```promql
(iperf3_received_bytes * 8 / 1e6 / (iperf3_received_seconds > 0)) and (iperf3_up == 1)

(iperf3_sent_bytes * 8 / 1e6 / (iperf3_sent_seconds > 0)) and (iperf3_up == 1)
```

For a 30-minute average with a one-minute scrape interval, match the subquery step to your interval.

```promql
avg_over_time(((iperf3_received_bytes * 8 / 1e6 / (iperf3_received_seconds > 0)) and (iperf3_up == 1))[30m:1m])

avg_over_time(((iperf3_sent_bytes * 8 / 1e6 / (iperf3_sent_seconds > 0)) and (iperf3_up == 1))[30m:1m])
```

## Contributing

Contributions to the iperf3_exporter are welcome!

This project follows the [Conventional Commits](https://www.conventionalcommits.org/) specification. When contributing, please format your commit messages according to this standard:

```
<type>(<scope>): <description>

[optional body]

[optional footer(s)]
```

Examples:
- `feat: add support for UDP tests`
- `fix: correct metric label in collector`
- `docs: update installation instructions`
- `refactor(collector): simplify error handling`

### Development Prerequisites

- Go 1.26.0 or higher
- For linting, use the CI version of golangci-lint (v2.16.0), built with Go at least as new as your toolchain.
- For container checks, use Docker with Buildx and support for the target architecture.
- iperf3 installed on your system

### Project Structure

```
.
├── cmd/
│   └── iperf3_exporter/     # Main application entry point
├── internal/
│   ├── collector/           # Prometheus collector implementation
│   ├── config/              # Configuration handling
│   ├── iperf/               # iperf3 command execution and result parsing
│   └── server/              # HTTP server implementation
├── tests/
│   └── e2e/                 # End-to-end tests
├── .github/
│   └── workflows/           # GitHub Actions workflows
├── .goreleaser.yaml         # GoReleaser configuration
├── Dockerfile               # Multi-arch Docker build configuration
├── go.mod                   # Go module definition
└── README.md                # This file
```

### Building and Testing

The project uses a Makefile to streamline development tasks:

```bash
# Build the binary
make build

# Run all tests
make test

# Complete development workflow (run mod, generate, lint, vet, tests and build)
make all

# Tidy and download dependencies
make mod

# Run linting
make lint

# Run go vet
make vet

# Generate code (if any generators are configured)
make generate

# Build Docker image for local development
make docker

# See all available commands
make help
```

You can also use standard Go commands directly:

```bash
# Build manually
go build -o iperf3_exporter ./cmd/iperf3_exporter

# Run tests
go test ./...
```

Run `promtool test rules tests/bandwidth.yml` to verify the queries. See [release and upgrade notes](RELEASING.md) for compatibility checks, dependency updates and release recovery.

## License

Released under the [MIT License](LICENSE). See [NOTICE](NOTICE) for attribution.
