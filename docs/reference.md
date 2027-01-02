# Exporter reference

[Installation](installation.md) · [Example Prometheus jobs](../README.md#prometheus-configuration) · [Metrics](#available-metrics) · [Throughput queries](#querying-the-bandwidth)

## Configuration

Run `iperf3_exporter --help` for all flags or `iperf3_exporter --version` for build information. The defaults below apply when you omit the flags.

| Flag | Description | Default |
|------|-------------|---------|
| `--web.listen-address` | Listen address for all HTTP endpoints (repeatable) | `:9579` |
| `--web.telemetry-path` | Exporter telemetry path | `/metrics` |
| `--web.probe-path` | Path under which to expose the probe endpoint | `/probe` |
| `--iperf3.timeout` | Maximum time per probe, including setup (must be positive) | `30s` |
| `--iperf3.max-concurrent-probes` | Maximum concurrent probes. Zero allows unlimited probes. | `0` |
| `--web.enable-pprof` | Enable profiling at `/debug/pprof/` | `true` |
| `--web.config.file` | Web configuration file for TLS and authentication | None |
| `--web.systemd-socket` | Use systemd socket activation listeners instead of port listeners (Linux only) | `false` |
| `--log.level` | Only log messages with the given severity or above | `info` |
| `--log.format` | Output format of log messages | `logfmt` |

### TLS and basic authentication

Pass `--web.config.file=web.yml` to configure TLS and HTTP basic authentication on all HTTP endpoints. These settings do not secure the iPerf3 test traffic. Replace the example paths and password hash in `web.yml` before starting the exporter.

```yaml
tls_server_config:
  cert_file: server.crt
  key_file: server.key

basic_auth_users:
  username: "<replace with a bcrypt password hash>"
```

For more details on the web configuration file format, see the [exporter-toolkit documentation](https://github.com/prometheus/exporter-toolkit/blob/master/docs/web-configuration.md).

## Timeout Behavior

The probe deadline uses the smallest of the following limits, measured from the start of the request handler.

- The configured `--iperf3.timeout` (default `30s`).
- The time remaining until the request deadline, if one exists.
- The first `X-Prometheus-Scrape-Timeout-Seconds` value minus 500 ms, if supplied.

Only the scrape header gets the 500 ms margin. A 60s header and a 10s configured timeout allow 10s. A 30s header and the default timeout allow 29.5s.

The exporter rounds the requested period to the nearest whole second (ties to even), with a minimum of one second. It then shortens the test to fit strictly within the deadline. A 4s header allows at most 3s of testing. A 5.1s budget allows 5s.

Invalid or nonfinite scrape timeouts and budgets of 1s or less return HTTP 400. A configured timeout of 1s allows startup but leaves too little time for any probe.

## Probe Parameters

Pass these parameters in the query string of `/probe`.

| Parameter | Description | Default |
|-----------|-------------|---------|
| `target` | Server hostname or IP address, without a port (required) | - |
| `port` | Port that the target iperf3 server is listening on | 5201 |
| `reverse_mode` | Run iperf3 in reverse mode (server sends, client receives) | false |
| `udp_mode` | Run iperf3 in UDP mode instead of TCP | false |
| `bitrate` | Bits per second. Accepts decimals, an uppercase `K`, `M` or `G` suffix and an optional burst of 1–1000 packets, e.g. `1M/10`. Zero removes the rate limit. | Unlimited for TCP, `1M` for UDP |
| `period` | Nonnegative Go duration up to `24h`, subject to the probe deadline | 5s |
| `bind` | Local source address passed to `iperf3 -B` | - |

Empty optional values use defaults. The first occurrence wins, even if empty. `port=0` selects 5201 and `period=0s` selects 5s. Use ports 1–65535 otherwise. Encode a scoped address as `fe80::1%25eth0` for target or bind.

```bash
# With an iperf3 server on localhost, these use port 5201 and request 5s.
curl 'http://localhost:9579/probe?target=127.0.0.1&port=0&period=0s'
curl 'http://localhost:9579/probe?target=127.0.0.1&port=&port=1234&period='
# The header reduces the test to 3s.
curl -H 'X-Prometheus-Scrape-Timeout-Seconds: 4' 'http://localhost:9579/probe?target=127.0.0.1'
```

The exporter reads and discards request bodies up to 64 KiB before reserving a probe slot. Larger bodies return HTTP 413 and incomplete bodies return HTTP 400 if the connection is still open.

Malformed query encoding, blank targets and invalid options return HTTP 400. If all probe slots are busy, additional valid requests return HTTP 429 without waiting. These rejections do not start an iPerf3 process. During shutdown the exporter can return HTTP 503 for new probes.

A failed or timed-out run returns HTTP 200 with `iperf3_up` set to `0` and zero measurements for the requested mode. Disconnecting cancels the child process. The exporter suppresses interval reports and stops a run above 1 MiB of standard output or 64 KiB of standard error. Diagnostic excerpts are limited to 4 KiB.

## Operating the service

The default listener binds to all interfaces. Set `--web.listen-address` to limit exposure. Profiling is enabled by default in 1.x and will become opt-in in a future major release. To avoid a startup warning, explicitly disable it with `--no-web.enable-pprof` or enable it with `--web.enable-pprof`.

Use distinct, clean absolute paths for metrics and probes. A trailing slash preserves subtree routing, so `/measure/` also matches `/measure/child`. The landing page `/`, `/health`, `/ready` and profiling routes are reserved.

- `/health` checks whether the exporter can find `iperf3`. A missing executable prevents startup. If it disappears later, health returns HTTP 503 and probes fail until it is restored.
- `/ready` returns HTTP 200 while the exporter serves requests, even if `iperf3` is missing. Neither check contacts a probe target.
- On SIGTERM or interrupt, the exporter allows active requests up to 30s to finish before cancelling them.

Log levels are `debug`, `info`, `warn` and `error`. Formats are `logfmt` and `json`. Unsupported values warn at startup and independently fall back to info and logfmt.

## Available Metrics

Each `/probe` response contains gauges for that test. Prometheus's `up` reports whether the scrape succeeded. Use `iperf3_up` to check the test itself.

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
| `iperf3_exporter_build_info` | Build and version information in labels |
| `iperf3_exporter_duration_seconds_sum` | Total time in seconds spent on executed probes, including failed runs |
| `iperf3_exporter_duration_seconds_count` | Number of executed probes, including failed runs |
| `iperf3_exporter_errors_total` | Rejected probes (HTTP 400, 413 or 429) and failed runs, including cancellations |

## Querying the Bandwidth

Each probe returns gauges for one test. Divide bytes by seconds and convert to Mbit/s. Filter failures and zero durations before averaging so a valid zero-throughput test still counts. Avoid `rate()` on these gauges.

The first query measures received throughput and the second measures sent throughput.

```promql
(iperf3_received_bytes * 8 / 1e6 / (iperf3_received_seconds > 0)) and (iperf3_up == 1)

(iperf3_sent_bytes * 8 / 1e6 / (iperf3_sent_seconds > 0)) and (iperf3_up == 1)
```

For a 30-minute average with a one-minute scrape interval, match the subquery step to your interval.

```promql
avg_over_time(((iperf3_received_bytes * 8 / 1e6 / (iperf3_received_seconds > 0)) and (iperf3_up == 1))[30m:1m])

avg_over_time(((iperf3_sent_bytes * 8 / 1e6 / (iperf3_sent_seconds > 0)) and (iperf3_up == 1))[30m:1m])
```

To check the queries from the repository root, run `promtool test rules tests/bandwidth.yml`.
