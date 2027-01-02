# Install iPerf3 Exporter

## Linux binaries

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

## Docker

For releases after 1.4.0, use the same shell in which you verified the Linux
archive above. The commands below use the `version` and `commit` from that
check. With Docker Buildx, jq, GitHub CLI and Cosign installed, verify the
multi-platform image and run it by digest.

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
docker run --rm -d --name iperf3_exporter -p 127.0.0.1:9579:9579 \
  "$image@$digest" --no-web.enable-pprof
```

Sign in to GHCR first if the CLI requests registry authentication.

The Linux image includes `iperf3` and supports amd64 and arm64. Its name
is `ghcr.io/edgard/iperf3_exporter` (with an underscore).

### Legacy 1.4.0 image

The 1.4.0 image predates image signing. To run that specific version locally
without signature verification, use its version tag.

```bash
docker run --rm -d --name iperf3_exporter -p 127.0.0.1:9579:9579 \
  ghcr.io/edgard/iperf3_exporter:1.4.0 --no-web.enable-pprof
```

Both examples publish the exporter on the Docker host's loopback interface.
Probe targets must be reachable inside the container. A target of
`127.0.0.1` refers to the container itself.

[Run your first probe](../README.md#run-a-probe) · [Configuration and metrics](reference.md)
