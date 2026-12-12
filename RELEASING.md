# Upgrade notes for the 1.4 series

The comparison points are release 1.3.1 and master at `34ab619`. Use a conventional `feat:` for optional concurrency and profiling controls. From 1.3.1 these select 1.4.0. The timeout correction alone is a `fix:` (1.3.2). Stop for explicit compatibility review if a separate change would break callers. Review the release PR against this list and block unexplained differences.

- Existing CLI defaults remain unchanged. The repeatable listener defaults to `:9579`, web config is empty, Linux socket activation is off, telemetry uses `/metrics`, probing uses `/probe`, timeout is 30s and logging uses info and logfmt. Help and version remain available. Unsupported log settings now warn before falling back. Check custom paths for collisions and reserved routes before upgrading.
- The landing page, health, readiness and profiling routes remain available. Specify `--web.enable-pprof` to preserve profiling across a future major release or use `--no-web.enable-pprof` now. Implicit enablement is deprecated. Set `--iperf3.max-concurrent-probes` only if you want excess probes rejected with 429. Zero retains unlimited concurrency.
- Allow more than one second for a probe and more than 1.5s in the scrape header. Only the header reserves 500ms. Periods are rounded and shortened to fit. Check malformed queries, bursts outside 1–1000 and periods over 24h if you see HTTP 400. Zero and empty optional port and period values retain the defaults. Disconnects now stop children. Keep probe request bodies at or below 64 KiB to avoid HTTP 413. Allow 30s for graceful shutdown plus time for cleanup.
- Probe gauges keep the `target` and `port` labels and the families listed in the [README](README.md#available-metrics). Update dashboards using the previously documented nonexistent unqualified UDP loss metrics to use `iperf3_received_lost_packets` and `iperf3_received_lost_percent`. Modern sender jitter and loss use the sender summary. Failed UDP probes now expose zero UDP gauges instead of TCP retransmits. Incomplete results and output over the documented limits report failure. Filter on `iperf3_up` and positive durations.
- Exporter errors count each rejected or failed probe once. Duration counts each executed probe once. Scrape telemetry separately. The Go, process, build and promhttp collectors remain enabled per server. Runtime series can vary with platform and Go version.
- Linux amd64 and arm64 keep the 1.3.1 archive directory and `sha256sums.txt`. Use the README installer. The GHCR path and version, version-amd64, version-arm64, major, major.minor and latest tags are retained. Stable releases update the shared aliases. Prereleases publish only versioned tags. The release binary reports the full commit. Images follow master's non-root user and `/iperf3_exporter` entrypoint. Configure a health probe for `/health` if relying on the older image's built-in check.
- The current project license is MIT per master commit `a29687c`. Headers, image metadata and README now agree with LICENSE. NOTICE retains the SoundCloud and Prometheus acknowledgements. Historical release licenses remain unchanged.

## Refreshing build inputs

Go 1.26.0 is the minimum for the updated Prometheus stack. The release compiler is pinned separately in the workflows. Client 1.25, common 0.74 and exporter-toolkit 0.21 update the registry, exposition and listener dependencies together. Tidy follows their module graph for client_model, procfs, protobuf, YAML, ABNF, systemd, socket, vsock and Go support libraries. It removes unused backoff, compression, connection tracking and OAuth requirements. Review `go mod graph` and `go mod why -m MODULE` for unexpected changes.

```sh
go list -m -u all
# Select and review compatible versions before running go get MODULE@VERSION.
go mod tidy
git diff -- go.mod go.sum
go mod verify
go mod tidy -diff
go vet ./...
go test -race -coverpkg=./... ./...
golangci-lint run
govulncheck ./...
goreleaser check
goreleaser release --snapshot --clean --skip=changelog
```

Resolve each action ref with e.g. `gh api repos/actions/checkout/commits/v6 --jq .sha`. Review the commit and update the SHA and comment together. Use `gh release view --repo OWNER/PROJECT --json tagName` for GoReleaser and golangci-lint and `go list -m -versions golang.org/x/vuln` for govulncheck. Update both workflows together and run actionlint. Keep the minimum job on the exact go.mod version with `GOTOOLCHAIN=local`. Check the stable job's compiler separately.

Use `docker buildx imagetools inspect alpine:3.25` to check both Linux platforms and refresh the index digest in Dockerfile. Keep the GoReleaser base annotation in sync with Dockerfile. Alpine supplies the supported iperf3 revision at build time. Both architectures reported 3.22.1 during this upgrade. Require real forward and reverse TCP and UDP probes before accepting a new revision. If a revision fails, hold publication and use the last verified image digest while investigating.

```sh
for arch in amd64 arm64; do
  make docker ARCH="$arch" IMAGE=iperf-verify VERSION="$arch"
  bash tests/e2e/container.sh "iperf-verify:$arch" "$arch"
done
```

## Publishing and recovery

Release-please chooses the version, tags the release commit and writes the GitHub release notes. The Release workflow checks out that commit and runs GoReleaser once. GoReleaser keeps the notes, builds both Linux archives, publishes the images and attaches the artifacts and checksums to the existing release.

The workflow checks the tag against the checkout and stops if release assets already exist. GoReleaser publishes only versioned tags. After it succeeds, the separate `promote` job checks that the stable tag is still GitHub's latest release and that the published Linux amd64/arm64 index matches GoReleaser's digest. Docker Buildx then assigns that digest to the major, major.minor and latest tags. Prereleases skip promotion. Use the normal release sequence on master. Publishing older maintenance releases would require a separate alias policy.

If only `promote` fails, use **Re-run failed jobs** to retry the same digest without rebuilding. The three registry writes can fail independently, so verify all three tags after a retry.

If GoReleaser fails, inspect the GitHub release and GHCR before retrying. When no assets or images were published, select **Re-run failed jobs** on the original Actions run. This reuses the successful release-please job's outputs. Avoid rerunning the whole workflow.

GoReleaser publishes images before uploading GitHub assets. A retry can rebuild and republish images. If publication was partial, compare the existing digests and checksums with the original run before repairing missing artifacts. The workflow does not resume partial uploads or overwrite existing GitHub assets. If the original build cannot be verified, release a new patch.

After publication, verify the checksums using the README installer and inspect the multi-platform image with `docker buildx imagetools inspect ghcr.io/edgard/iperf3_exporter:VERSION`. Compare the platform digests with the version-amd64 and version-arm64 tags. Snapshot suffixes describe local images only.
