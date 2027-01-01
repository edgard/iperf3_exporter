"""Check, sign and publish a complete Release Please draft, or verify a public release."""

import hashlib
import json
import os
import re
import subprocess
import sys
from pathlib import Path
from tempfile import TemporaryDirectory

REPO = "edgard/iperf3_exporter"
REF = "refs/heads/master"
MANIFEST = "sha256sums.txt"
BUNDLE = MANIFEST + ".sigstore.json"


def api(path, *args):
    return json.loads(subprocess.check_output(["gh", "api", f"repos/{REPO}/{path}", *args]))


def validate_tag(tag):
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?", tag):
        raise ValueError("Unexpected release tag")


def stable_version(tag):
    return tuple(map(int, tag.removeprefix("v").split(".")))


def archives(tag):
    return [f"iperf3_exporter-{tag}-linux-{arch}.tar.gz" for arch in ("amd64", "arm64")]


def check_draft(release_id, tag, sha, expected):
    draft = api(f"releases/{release_id}")
    if (
        draft["id"] != release_id
        or not draft["draft"]
        or draft["tag_name"] != tag
        or draft["target_commitish"] != sha
    ):
        raise ValueError("Unexpected draft or release target")
    assets = draft["assets"]
    if (
        len(assets) != len(expected)
        or any(a["state"] != "uploaded" for a in assets)
        or {a["name"]: a["digest"] for a in assets} != expected
    ):
        raise ValueError("Unexpected, incomplete or changed draft assets")
    if "-" not in tag and stable_version(api("releases/latest")["tag_name"]) >= stable_version(tag):
        raise ValueError("Refusing to publish a stale stable release")


def digest(path):
    if path.is_symlink() or not path.is_file() or not path.stat().st_size:
        raise ValueError(f"Missing, empty or invalid asset: {path.name}")
    return hashlib.sha256(path.read_bytes()).hexdigest()


def check_archives(tag, directory):
    sums = {name: digest(directory / name) for name in archives(tag)}
    lines = (directory / MANIFEST).read_text().splitlines()
    if sorted(lines) != sorted(f"{value}  {name}" for name, value in sums.items()):
        raise ValueError("Checksums must cover exactly both release archives")
    return sums


def verify_signature(directory, sha):
    subprocess.run([
        "cosign", "verify-blob", "--bundle", directory / BUNDLE,
        "--certificate-identity", f"https://github.com/{REPO}/.github/workflows/release.yml@{REF}",
        "--certificate-oidc-issuer", "https://token.actions.githubusercontent.com",
        "--certificate-github-workflow-sha", sha, directory / MANIFEST,
    ], check=True)


def validated_assets(tag):
    directory = Path("dist")
    if {p.name for p in directory.iterdir()} != {*archives(tag), MANIFEST}:
        raise ValueError("Unexpected build artifact set")
    manifest = directory / MANIFEST
    sums = {MANIFEST: digest(manifest)}
    if sums[MANIFEST] != os.environ["MANIFEST_SHA256"]:
        raise ValueError("Manifest differs from the build job")
    sums.update(check_archives(tag, directory))
    return sums


def sign_assets(tag, sha):
    sums = validated_assets(tag)
    directory = Path("dist")
    manifest = directory / MANIFEST
    subprocess.run(["cosign", "sign-blob", "--yes", "--bundle", directory / BUNDLE, manifest], check=True)
    verify_signature(directory, sha)
    sums[BUNDLE] = digest(directory / BUNDLE)
    return {name: f"sha256:{value}" for name, value in sums.items()}


def verify_published(tag):
    """Read-only check for releases made with this workflow."""
    validate_tag(tag)
    release = api(f"releases/tags/{tag}")
    sha = api(f"commits/{tag}")["sha"]
    if (not re.fullmatch(r"[0-9a-f]{40}", sha) or release["draft"] or not release["immutable"] or release["tag_name"] != tag
            or release["target_commitish"] != sha or release["prerelease"] != ("-" in tag)):
        raise ValueError("Expected an immutable release at the tagged commit")
    names = [*archives(tag), MANIFEST, BUNDLE]
    if (sorted(a["name"] for a in release["assets"]) != sorted(names)
            or any(a["state"] != "uploaded" for a in release["assets"])):
        raise ValueError("Unexpected published assets")
    with TemporaryDirectory() as work:
        directory = Path(work)
        subprocess.run(["gh", "release", "download", tag, "-R", REPO, "--dir", work], check=True)
        for name in names:
            subprocess.run(["gh", "release", "verify-asset", tag, directory / name, "-R", REPO], check=True)
        verify_signature(directory, sha)
        check_archives(tag, directory)
        for name in archives(tag):
            for predicate in ("https://slsa.dev/provenance/v1", "https://spdx.dev/Document/v2.3"):
                subprocess.run([
                    "gh", "attestation", "verify", directory / name, "--repo", REPO,
                    "--cert-identity", f"https://github.com/{REPO}/.github/workflows/release.yml@{REF}",
                    "--source-digest", sha, "--predicate-type", predicate,
                ], check=True)
    print(f"Verified {REPO} {tag} at {sha} ({len(names)} assets)")


def main(mode):
    if (os.environ["GITHUB_REPOSITORY"] != REPO or os.environ["GITHUB_REF"] != REF
            or os.environ["GITHUB_EVENT_NAME"] != "push"):
        raise ValueError("Only upstream master pushes can publish")
    release_id = int(os.environ["RELEASE_ID"])
    sha = os.environ["RELEASE_SHA"]
    tag = os.environ["GORELEASER_CURRENT_TAG"]
    validate_tag(tag)
    if os.environ["GITHUB_SHA"] != sha:
        raise ValueError("Release SHA differs from the signing workflow commit")
    for ref in ("HEAD", f"refs/tags/{tag}^{{commit}}"):
        if subprocess.check_output(["git", "rev-parse", ref], text=True).strip() != sha:
            raise ValueError("Tag and checkout must match the release commit")
    check_draft(release_id, tag, sha, {})
    if mode == "check":
        return
    if mode == "prepare":
        validated_assets(tag)
        return
    if mode != "publish":
        raise ValueError("Expected check, prepare or publish")

    expected = sign_assets(tag, sha)
    subprocess.run(
        ["gh", "release", "upload", tag, "-R", REPO, *[f"dist/{name}" for name in expected]], check=True
    )
    check_draft(release_id, tag, sha, expected)
    prerelease = "-" in tag
    result = api(
        f"releases/{release_id}",
        "--method",
        "PATCH",
        "-F",
        "draft=false",
        "-F",
        f"prerelease={str(prerelease).lower()}",
        "-f",
        f"make_latest={str(not prerelease).lower()}",
    )
    if result["draft"] or result["prerelease"] != prerelease or not result["immutable"]:
        raise ValueError("Check published release state before promoting images")


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "verify":
        verify_published(sys.argv[2])
    elif sys.argv[1:] in (["check"], ["prepare"], ["publish"]):
        main(sys.argv[1])
    else:
        sys.exit("Expected check, prepare, publish or verify TAG")
