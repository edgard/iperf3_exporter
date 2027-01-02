# Exporter releases

For installation and signature verification, see [Install iPerf3 Exporter](installation.md).

Release Please reads the squash commit on `master` to determine the next
version and generate the changelog. Follow the [PR title convention](https://github.com/edgard/.github/blob/master/CONTRIBUTING.md#open-a-pull-request).

## Test locally

Run `task test:release` for offline checks. The container tests require Docker
Buildx with support for the target architecture.

Run `task docker` to build and load a local Linux image. By default it uses
`go env GOARCH`, the image name `ghcr.io/edgard/iperf3_exporter` and a version
from Git. Override `ARCH`, `IMAGE` or `VERSION` as needed. To test the container
on an amd64 or arm64 host, run the following commands.

```bash
task docker IMAGE=iperf3-local VERSION=dev
bash tests/e2e/container.sh iperf3-local:dev "$(go env GOARCH)"
```

## Publish and verify

The [release workflow](../.github/workflows/release.yml) runs on `master`.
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
