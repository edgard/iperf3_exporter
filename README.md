# iPerf3 Exporter

Measure TCP and UDP throughput, UDP jitter and packet loss with iPerf3 and Prometheus.

Each valid scrape of `/probe` runs one test from the exporter to an iPerf3 server. Start the server on the target with `iperf3 -s` (default port `5201`). Set `reverse_mode=true` to measure traffic from the server back to the exporter.

Scrape `/metrics` for exporter telemetry without starting a test. Restrict access to trusted scrapers because callers choose the probe destination and can generate substantial traffic.

## Installation

### Linux binaries

Install `iperf3` on the exporter's `PATH`. Use iPerf3 3.11 or newer for separate UDP sender and receiver results. The oldest tested client is 3.10.

Run these commands in an empty directory on Linux. They use `curl` and `jq` to select the [latest release](https://github.com/edgard/iperf3_exporter/releases/latest). To pin a release, replace the `version` assignment with a tag from `1.4.0` onward.

The `1.4.0` release has unsigned checksums only. For newer releases,
install GitHub CLI and Cosign. Verify GitHub's attestation and the signature
from the release workflow before extracting the archive. Stop if either check
fails or a file is missing.

```bash
set -eu
arch=amd64  # Use arm64 on 64-bit ARM.
version=$(curl -fsSL https://api.github.com/repos/edgard/iperf3_exporter/releases/latest | jq -er .tag_name)
base=https://github.com/edgard/iperf3_exporter/releases/download/$version
stem=iperf3_exporter-$version-linux-$arch
curl -fsSLO "$base/$stem.tar.gz"
curl -fsSLO "$base/sha256sums.txt"
if [ "$version" != 1.4.0 ]; then
  curl -fsSLO "$base/sha256sums.txt.sigstore.json"
  gh release verify-asset "$version" "$stem.tar.gz" --repo edgard/iperf3_exporter
  commit=$(gh api "repos/edgard/iperf3_exporter/commits/$version" --jq .sha)
  for predicate in https://slsa.dev/provenance/v1 https://spdx.dev/Document/v2.3; do
    gh attestation verify "$stem.tar.gz" --repo edgard/iperf3_exporter --source-digest "$commit" \
      --cert-identity https://github.com/edgard/iperf3_exporter/.github/workflows/release.yml@refs/heads/master \
      --predicate-type "$predicate"
  done
  cosign verify-blob --bundle sha256sums.txt.sigstore.json \
    --certificate-identity https://github.com/edgard/iperf3_exporter/.github/workflows/release.yml@refs/heads/master \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com \
    --certificate-github-workflow-sha "${commit:?Missing release commit}" sha256sums.txt
fi
awk -v file="$stem.tar.gz" '$2 == file' sha256sums.txt | sha256sum -c -
tar -xzf "$stem.tar.gz"
install -Dm755 "$stem/iperf3_exporter" "$HOME/.local/bin/iperf3_exporter"
"$HOME/.local/bin/iperf3_exporter" --version
```

Start the exporter for a local Prometheus instance.

```bash
"$HOME/.local/bin/iperf3_exporter" --web.listen-address=127.0.0.1:9579 --no-web.enable-pprof
```

The SPDX inventory covers the source modules in `go.mod`. It excludes the
container base system and can include packages omitted by the compiler.
Use `--format json` on the SPDX check to inspect the verified inventory.

### Docker

For releases after 1.4.0, use the release version and commit from the
verified archive above. With Docker Buildx and Cosign installed, verify
the multi-platform index and run the verified digest.

```bash
set -eu
image=ghcr.io/edgard/iperf3_exporter
digest=$(docker buildx imagetools inspect "$image:$version" --format '{{json .Manifest}}' | jq -er .digest)
identity=https://github.com/edgard/iperf3_exporter/.github/workflows/release.yml@refs/heads/master
cosign verify --certificate-identity "$identity" --certificate-github-workflow-sha "$commit" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com "$image@$digest"
gh attestation verify "oci://$image@$digest" --repo edgard/iperf3_exporter \
  --cert-identity "$identity" --source-digest "$commit"
docker pull "$image@$digest"
```

Sign in to GHCR first if the CLI requests registry authentication.

The Linux image includes `iperf3` and supports amd64 and arm64. Use `ghcr.io/edgard/iperf3_exporter` (with an underscore) when migrating from the old `iperf3-exporter` image. Replace `latest` with a release tag to pin a version.

```bash
docker run --rm -d --name iperf3_exporter -p 127.0.0.1:9579:9579 \
  ghcr.io/edgard/iperf3_exporter:latest --no-web.enable-pprof
```

This publishes the exporter on the Docker host's loopback interface. Probe targets must be reachable from inside the container. A target of `127.0.0.1` refers to the container itself.

### Building from source

Install Go 1.26.0 or newer, [Task](https://taskfile.dev/installation/) and `iperf3` on your `PATH`.

```bash
git clone https://github.com/edgard/iperf3_exporter.git
cd iperf3_exporter
task setup
task build
./iperf3_exporter --web.listen-address=127.0.0.1:9579 --no-web.enable-pprof
```

## Usage

### Run a probe

Replace `iperf.example.com` with a server you control. The first request checks the exporter. The second runs a five-second TCP test capped at 10 Mbit/s.

```bash
curl -fsS http://127.0.0.1:9579/health
curl -fsS 'http://127.0.0.1:9579/probe?target=iperf.example.com&bitrate=10M&period=5s'
```

Check `iperf3_up` in the response. A value of `1` means the test succeeded. An HTTP 200 response alone does not guarantee a successful test.

### Configuration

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

#### Web Configuration File

Pass `--web.config.file=web.yml` to configure TLS and HTTP basic authentication on all HTTP endpoints. These settings do not secure the iPerf3 test traffic. Replace the example paths and password hash in `web.yml` before starting the exporter.

```yaml
tls_server_config:
  cert_file: server.crt
  key_file: server.key

basic_auth_users:
  username: "<replace with a bcrypt password hash>"
```

For more details on the web configuration file format, see the [exporter-toolkit documentation](https://github.com/prometheus/exporter-toolkit/blob/master/docs/web-configuration.md).

### Timeout Behavior

The probe deadline uses the smallest of the following limits, measured from the start of the request handler.

- The configured `--iperf3.timeout` (default `30s`).
- The time remaining until the request deadline, if one exists.
- The first `X-Prometheus-Scrape-Timeout-Seconds` value minus 500 ms, if supplied.

Only the scrape header gets the 500 ms margin. A 60s header and a 10s configured timeout allow 10s. A 30s header and the default timeout allow 29.5s.

The exporter rounds the requested period to the nearest whole second (ties to even), with a minimum of one second. It then shortens the test to fit strictly within the deadline. A 4s header allows at most 3s of testing. A 5.1s budget allows 5s.

Invalid or nonfinite scrape timeouts and budgets of 1s or less return HTTP 400. A configured timeout of 1s allows startup but leaves too little time for any probe.

### Probe Parameters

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

### Operating the service

The default listener binds to all interfaces. Set `--web.listen-address` to limit exposure. Profiling is enabled by default in 1.x and will become opt-in in a future major release. To avoid a startup warning, explicitly disable it with `--no-web.enable-pprof` or enable it with `--web.enable-pprof`.

Use distinct, clean absolute paths for metrics and probes. A trailing slash preserves subtree routing, so `/measure/` also matches `/measure/child`. The landing page `/`, `/health`, `/ready` and profiling routes are reserved.

- `/health` checks whether the exporter can find `iperf3`. A missing executable prevents startup. If it disappears later, health returns HTTP 503 and probes fail until it is restored.
- `/ready` returns HTTP 200 while the exporter serves requests, even if `iperf3` is missing. Neither check contacts a probe target.
- On SIGTERM or interrupt, the exporter allows active requests up to 30s to finish before cancelling them.

Log levels are `debug`, `info`, `warn` and `error`. Formats are `logfmt` and `json`. Unsupported values warn at startup and independently fall back to info and logfmt.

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

### Available Metrics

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

### Querying the Bandwidth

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

## Contributing

Follow the [shared contribution guide](https://github.com/edgard/.github/blob/master/CONTRIBUTING.md) and [security policy](https://github.com/edgard/.github/blob/master/SECURITY.md).
[Report a vulnerability privately](https://github.com/edgard/iperf3_exporter/security/advisories/new).
Use a local test endpoint and synthetic metrics. Replace private targets,
credentials, authorization headers and identifying metric labels with
placeholders.

Describe changes to probes, metric names, labels and configuration. Run a local
iPerf3 server for probe tests and include before and after examples with sample
labels when metrics change.

Use [Conventional Commits](https://www.conventionalcommits.org/) for commit messages and pull request titles. Release Please uses the squash commit on `master` to determine the next version and generate the changelog.

- `feat: add support for UDP tests`
- `fix: correct metric label in collector`
- `docs: update installation instructions`
- `refactor(collector): simplify error handling`

### Development Prerequisites

- Go 1.26.0 or higher, [Task](https://taskfile.dev/installation/), ShellCheck and Python 3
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
├── Taskfile.yml             # Development, checks and builds
├── go.mod                   # Go module definition
└── README.md                # This file
```

### Building and Testing

Run `task setup` from the repository root to download modules. Before
committing, run `task fmt` and `task check`, then review the diff.
Use `task --list` to see all available commands.

| Command | Result |
| --- | --- |
| `task lint` | Check shell scripts, modules and formatting, then run Go vet and golangci-lint |
| `task test` | Build and run Go tests with the race detector |
| `task test:release` | Test release safeguards offline |
| `task check` | Run lint and both test suites |
| `task build` | Build `./iperf3_exporter` with version and revision metadata |
| `task all` | Tidy modules, run generators, check and build |
| `task clean` | Remove the binary and `dist/` |

Use `task mod`, `task generate` or `task vet` to run those steps individually.
CI uses `task lint:base` with its pinned golangci-lint action. It also checks
vulnerabilities, fuzzing, cross-builds and containers.

Run `promtool test rules tests/bandwidth.yml` to verify the bandwidth queries.

Run `task docker` to build and load a local Linux image. By default it uses
`go env GOARCH`, the image name `ghcr.io/edgard/iperf3_exporter` and a version
from Git. Override `ARCH`, `IMAGE` or `VERSION` as needed. To test the container
on an amd64 or arm64 host, run the following commands.

```bash
task docker IMAGE=iperf3-local VERSION=dev
bash tests/e2e/container.sh iperf3-local:dev "$(go env GOARCH)"
```

## License

Released under the [MIT License](LICENSE). See [NOTICE](NOTICE) for attribution.

## Publishing releases

The [release workflow](.github/workflows/release.yml) runs on `master`.
Release Please creates the version tag and a draft with the release notes.
The tag, checkout and triggering commit must match. GoReleaser builds both
Linux archives and pushes the versioned multi-architecture image. The build
checks the image index, records the checksum manifest digest and stages the
archives and manifest for seven days.

A dedicated job signs and verifies the index digest and attests its provenance.
The publish job validates the staged files, attests their build provenance and
SPDX source inventory, rechecks those files against the build digest, signs
`sha256sums.txt` with keyless Cosign and verifies `sha256sums.txt.sigstore.json`.
It checks all four uploaded digests before publishing. A read-only job then
checks immutability, the tag, GitHub's attestations for every asset, the
signature, archive checksums and both attestation types. The promotion job
rechecks the index signature against the release workflow and commit.
Only after verification do stable releases
move the major, minor and `latest` aliases to the verified image digest.
Prereleases never move them.

If a job fails, inspect the original run, draft ID, tag and commit. Stop on a
commit mismatch. For a partial upload, verify ownership and remove only those
draft assets before retrying. Keep the draft and protected tag. Rerun the build
if its staged files have expired. On image signature or attestation failure,
check the run digest against the registry before retrying the failed job.
Never move aliases manually to work around a failed check.

After publication, rerun only failed verification or promotion jobs. Repeat
the read-only archive check from a checkout with Task, Python 3, GitHub CLI
and Cosign. Set `TAG` to the published tag without a leading `v`. This check
requires an immutable release with signed checksums.

```sh
task release:verify TAG="$TAG"
```

If GitHub's attestation is still pending, retry verification later.
Correct published files in a new version.
