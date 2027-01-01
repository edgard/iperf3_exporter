"""Publish only the complete GitHub draft produced by this Release Please run."""

import hashlib
import json
import os
import re
import subprocess
import sys
from pathlib import Path


def api(path, *args):
    repo = os.environ["GITHUB_REPOSITORY"]
    return json.loads(subprocess.check_output(["gh", "api", f"repos/{repo}/{path}", *args]))


def stable_version(tag):
    return tuple(map(int, tag.removeprefix("v").split(".")))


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


def asset_digests(tag):
    archives = [f"iperf3_exporter-{tag}-linux-{arch}.tar.gz" for arch in ("amd64", "arm64")]
    sums = {}
    for name in [*archives, "sha256sums.txt"]:
        path = Path("dist") / name
        if not path.stat().st_size:
            raise ValueError(f"Empty asset: {name}")
        sums[name] = hashlib.sha256(path.read_bytes()).hexdigest()
    lines = (Path("dist") / "sha256sums.txt").read_text().splitlines()
    if sorted(lines) != sorted(f"{sums[name]}  {name}" for name in archives):
        raise ValueError("Checksums must cover exactly both release archives")
    return {name: f"sha256:{digest}" for name, digest in sums.items()}


def main(mode):
    release_id = int(os.environ["RELEASE_ID"])
    sha = os.environ["RELEASE_SHA"]
    tag = os.environ["GORELEASER_CURRENT_TAG"]
    if not re.fullmatch(r"\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?", tag):
        raise ValueError("Unexpected release tag")
    for ref in ("HEAD", f"refs/tags/{tag}^{{commit}}"):
        if subprocess.check_output(["git", "rev-parse", ref], text=True).strip() != sha:
            raise ValueError("Tag and checkout must match the release commit")
    check_draft(release_id, tag, sha, {})
    if mode == "check":
        return
    if mode != "publish":
        raise ValueError("Expected check or publish")

    expected = asset_digests(tag)
    subprocess.run(
        ["gh", "release", "upload", tag, *[f"dist/{name}" for name in expected]], check=True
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
    main(sys.argv[1])
