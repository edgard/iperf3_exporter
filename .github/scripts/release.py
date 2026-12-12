"""Verify release-please assets and promote verified GoReleaser images."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tarfile
import tempfile

IMAGE = "ghcr.io/edgard/iperf3_exporter"
SOURCE = "https://github.com/edgard/iperf3_exporter"
ARCHES = ("amd64", "arm64")
OCI = "org.opencontainers.image."
VERSION = re.compile(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-[0-9A-Za-z.-]+)?")
TOOLS = ("docker", "buildx", "imagetools")


def run(*cmd):
    return subprocess.check_output(cmd, text=True).strip()


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def release_info(tag):
    require(VERSION.fullmatch(tag), "Expected an existing numeric release tag")
    info = json.loads(run("gh", "release", "view", tag, "--json",
                          "tagName,body,isDraft,assets"))
    require(info["tagName"] == tag and not info["isDraft"], "Missing published release")
    return info


def resolve(tag, info, created_sha):
    # The release note records the original SHA even after workflow logs expire.
    sha = run("git", "rev-parse", "--verify", f"refs/tags/{tag}^{{commit}}")
    recorded = re.findall(r"^<!-- exporter-source: ([a-f0-9]{40}) -->\r?$",
                          info["body"], re.MULTILINE)
    if created_sha:
        require(sha == created_sha, "Release-please SHA mismatch")
        if not recorded:
            notes = (info["body"] + f"\n\n[Upgrade notes]({SOURCE}/blob/{sha}/RELEASING.md)"
                     + f"\n\n<!-- exporter-source: {sha} -->")
            subprocess.run(["gh", "release", "edit", tag, "--notes-file", "-"],
                           text=True, input=notes, check=True)
            return sha
    require(recorded == [sha], "Missing original commit evidence or moved tag")
    return sha


def verify_archives(directory, tag, sha):
    entries = {}
    for line in (directory / "sha256sums.txt").read_text().splitlines():
        digest, name = line.split()
        require(name not in entries, f"Duplicate checksum for {name}")
        entries[name] = digest
    for arch in ARCHES:
        stem = f"iperf3_exporter-{tag}-linux-{arch}"
        archive = directory / (stem + ".tar.gz")
        require(entries.get(archive.name) == hashlib.sha256(archive.read_bytes()).hexdigest(),
                f"Bad checksum for {archive.name}")
        with tarfile.open(archive) as tar:
            for name in ("README.md", "LICENSE", "NOTICE", "iperf3_exporter"):
                require(tar.getmember(f"{stem}/{name}").isfile(), f"Missing {name}")
            binary = tar.extractfile(f"{stem}/iperf3_exporter").read()
            require(all(x.encode() + b"\0" in binary for x in (sha, tag)),
                    f"Wrong revision or version in {archive.name}")
            machine = int.from_bytes(binary[18:20], "little")
            require(binary[:4] == b"\x7fELF" and machine == {"amd64": 62, "arm64": 183}[arch],
                    f"Wrong architecture in {archive.name}")


def archives(tag, sha, info):
    names = {f"iperf3_exporter-{tag}-linux-{arch}.tar.gz" for arch in ARCHES}
    names.add("sha256sums.txt")
    existing = names.intersection(a["name"] for a in info["assets"])
    local_manifest = None
    if not existing:
        run("goreleaser", "release", "--clean", "--skip=publish,changelog")
        run("git", "diff", "--exit-code", "HEAD", "--", "go.mod", "go.sum")
        verify_archives(Path("dist"), tag, sha)
        local_manifest = Path("dist/sha256sums.txt").read_bytes()
        run("gh", "release", "upload", tag, *[f"dist/{n}" for n in sorted(names)])
    elif existing != names:
        raise SystemExit(f"Incomplete release, verify existing assets before retry: {existing}")
    with tempfile.TemporaryDirectory() as tmp:
        run("gh", "release", "download", tag, "--dir", tmp,
            "--pattern", "*.tar.gz", "--pattern", "sha256sums.txt")
        if local_manifest is not None:
            require((Path(tmp) / "sha256sums.txt").read_bytes() == local_manifest,
                    "Downloaded checksums differ from the verified build")
        for asset in info["assets"]:
            if asset["name"] in names and asset.get("digest"):
                path = Path(tmp) / asset["name"]
                require("sha256:" + hashlib.sha256(path.read_bytes()).hexdigest() == asset["digest"],
                        f"Conflicting release digest for {path.name}")
        verify_archives(Path(tmp), tag, sha)


def inspect(ref, field="Manifest", optional=False):
    p = subprocess.run([*TOOLS, "inspect", ref, "--format", "{{json ." + field + "}}"],
                       capture_output=True, text=True)
    if optional and p.returncode and f"{ref}: not found" in p.stderr:
        return None
    require(p.returncode == 0, f"{ref}: {p.stderr}")
    return json.loads(p.stdout)


def platforms(index):
    digests = {item["platform"]["architecture"]: item["digest"]
               for item in index["manifests"] if item.get("platform", {}).get("os") == "linux"}
    linux = [m for m in index["manifests"] if m.get("platform", {}).get("os") == "linux"]
    require(len(linux) == len(set(digests.values())) == len(ARCHES) and set(digests) == set(ARCHES), f"Unexpected image platforms: {digests}")
    return digests


def verify_image(repo, tag, sha, index):
    digests = platforms(index)
    images = inspect(repo + "@" + index["digest"], "Image")
    for arch, digest in digests.items():
        labels = images["linux/" + arch]["config"]["Labels"]
        annotations = json.loads(run(*TOOLS, "inspect", repo + "@" + digest, "--raw"))["annotations"]
        for metadata in [labels, annotations]:
            expected = {
                "version": tag, "revision": sha, "licenses": "MIT", "ref.name": f"{tag}-{arch}",
                "source": SOURCE, "url": SOURCE, "documentation": f"{SOURCE}/blob/{sha}/README.md",
                "issues": SOURCE + "/issues", "base.name": "alpine:3.25", "registry": "ghcr.io",
                "vendor": "edgard", "authors": "edgard", "title": "iperf3_exporter",
            }
            for key, value in expected.items():
                require(metadata.get(OCI + key) == value, f"{tag}-{arch}: wrong {key}")
            for key in ("description", "created"):
                require(metadata.get(OCI + key), f"{tag}-{arch}: missing {key}")
            require(metadata.get("com.github.package.type") == "container" and
                    metadata.get("com.github.package.vcs-ref") == sha,
                    f"{tag}-{arch}: incorrect package metadata")
    return digests


def aliases(tag):
    if "-" in tag:
        return []
    major, minor, _ = tag.split(".")
    return [major + "." + minor, major, "latest"]


def newer(old, tag):
    require(VERSION.fullmatch(old) and "-" not in old, f"Invalid stable alias version {old}")
    return tuple(map(int, old.split("."))) > tuple(map(int, tag.split(".")))


def promote(repo, tag, sha, index):
    digests = verify_image(repo, tag, sha, index)
    updates = {}
    for arch, digest in digests.items():
        ref = f"{repo}:{tag}-{arch}"
        current = inspect(ref, optional=True)
        if current:
            require(current["digest"] == digest, f"Conflicting platform tag {ref}")
        else:
            updates[ref] = digest
    for alias in aliases(tag):
        ref = repo + ":" + alias
        current = inspect(ref, optional=True)
        if current:
            if current["digest"] == index["digest"]:
                continue
            images = inspect(repo + "@" + current["digest"], "Image")
            old = images["linux/amd64"]["config"]["Labels"][OCI + "version"]
            require(old != tag and alias in aliases(old), f"Conflicting stable alias {ref}")
            if newer(old, tag):
                continue
        updates[ref] = index["digest"]
    for ref, digest in updates.items():
        run(*TOOLS, "create", "--prefer-index=false", "--tag", ref, repo + "@" + digest)
        require(inspect(ref)["digest"] == digest, f"Digest mismatch for {ref}")


def main():
    tag = os.environ["RELEASE_TAG"]
    info = release_info(tag)
    sha = resolve(tag, info, os.environ.get("CREATED_SHA"))
    require(sys.argv[1] in ("resolve", "publish"), "Unknown release operation")
    if sys.argv[1] == "resolve":
        print(f"sha={sha}")
        return
    require(run("git", "rev-parse", "HEAD") == sha == os.environ["RELEASE_SHA"],
            "Checkout mismatch")
    run("go", "mod", "tidy", "-diff")
    run("git", "diff", "--exit-code", "HEAD", "--", "go.mod", "go.sum")
    ref = IMAGE + ":" + tag
    index = inspect(ref, optional=True)
    if index:
        verify_image(IMAGE, tag, sha, index)
    archives(tag, sha, info)
    if not index:
        subprocess.run(["goreleaser", "release", "--clean", "--skip=changelog"], check=True)
        index = inspect(ref)
    # Recheck the version tag after potentially slow uploads, before moving aliases.
    require(inspect(ref)["digest"] == index["digest"], f"Version tag changed: {ref}")
    promote(IMAGE, tag, sha, index)


if __name__ == "__main__":
    main()
