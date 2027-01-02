# iPerf3 Exporter

Measure TCP and UDP throughput, jitter and packet loss with Prometheus.
Each scrape of `/probe` runs an iPerf3 test against the server you specify.
Scraping `/metrics` collects exporter statistics without generating test traffic.

**Restrict access to trusted scrapers.** Callers choose the destination and
can generate substantial traffic. The examples below bind the exporter to
loopback and turn off profiling.

## Installation

- **Linux amd64 or arm64** — [Download and verify the binary](https://github.com/edgard/iperf3_exporter/blob/master/docs/installation.md#linux-binaries)
  and install `iperf3` on your `PATH`.
- **Docker** — [Verify and run the multi-platform image](https://github.com/edgard/iperf3_exporter/blob/master/docs/installation.md#docker).
  The image includes `iperf3`.

### Building from source

Install Go 1.26.0 or newer, [Task](https://taskfile.dev/installation/) and
`iperf3`. Use iPerf3 3.11 or newer for separate UDP sender and receiver results.

```bash
git clone https://github.com/edgard/iperf3_exporter.git
cd iperf3_exporter
task setup
task build
./iperf3_exporter --web.listen-address=127.0.0.1:9579 --no-web.enable-pprof
```

## Run a probe

On a server you control, run `iperf3 -s` (default port 5201). In another
terminal, replace `iperf.example.com` with that server's hostname. The second
request sends traffic from the exporter to the server for five seconds at up
to 10 Mbit/s.

```bash
curl -fsS http://127.0.0.1:9579/health
curl -fsS 'http://127.0.0.1:9579/probe?target=iperf.example.com&bitrate=10M&period=5s'
```

The probe succeeded if `iperf3_up` is `1`. A failed test can still return
HTTP 200. Add `reverse_mode=true` to test the opposite direction or
`udp_mode=true` to use UDP.

See the [reference](https://github.com/edgard/iperf3_exporter/blob/master/docs/reference.md) for flags, authentication, timeouts,
probe parameters and metrics.

## Prometheus Configuration

The first job runs one probe per server every minute. The second scrapes the exporter itself. Replace the example hostnames with your iPerf3 servers and use the exporter's address as seen by Prometheus. The loopback address works when Prometheus and the exporter share a host network.

```yaml
scrape_configs:
  - job_name: iperf3
    scrape_interval: 1m
    scrape_timeout: 15s
    metrics_path: /probe
    static_configs:
      - targets: [iperf-a.example.com, iperf-b.example.com]
    params:
      port: ['5201']
      period: ['5s']
      bitrate: ['10M']
      # reverse_mode: ['true']
      # udp_mode: ['true']
      # bind: ['192.0.2.10']
    relabel_configs:
      - source_labels: [__address__]
        target_label: __param_target
      - source_labels: [__param_target]
        target_label: instance
      - target_label: __address__
        replacement: 127.0.0.1:9579

  - job_name: iperf3_exporter
    metrics_path: /metrics
    static_configs:
      - targets: ['127.0.0.1:9579']
```

This example caps each test at 10 Mbit/s. Remove `bitrate` to measure unrestricted TCP throughput. For UDP, choose a rate appropriate for the link. If you run multiple modes against the same target, use distinct job names or labels to keep the results separate.

## Contributing

Run `task setup`, `task fmt` and `task check` from the repository root.
Checks require Python 3, ShellCheck and the CI version of golangci-lint (v2.16.0),
built with Go at least as new as your toolchain. Use `task --list` for all
commands. Use a local test endpoint and synthetic metric labels in reports.

[Contribution guide](https://github.com/edgard/.github/blob/master/CONTRIBUTING.md) · [Release guide](https://github.com/edgard/iperf3_exporter/blob/master/docs/release.md) · [Security policy](https://github.com/edgard/.github/blob/master/SECURITY.md) · [Report a vulnerability privately](https://github.com/edgard/iperf3_exporter/security/advisories/new)

[MIT license](LICENSE) · [Attribution](NOTICE)
