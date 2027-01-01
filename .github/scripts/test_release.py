"""Exercise draft publication without calling GitHub or building images."""

import hashlib
import os
import subprocess
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

import release


class PublicationTest(unittest.TestCase):
    def setUp(self):
        work = TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.addCleanup(os.chdir, Path.cwd())
        os.chdir(work.name)
        Path("dist").mkdir()
        self.draft = {
            "id": 42,
            "tag_name": "1.5.0",
            "target_commitish": "abc",
            "draft": True,
            "assets": [],
        }
        self.latest = "1.4.0"
        self.published = []
        self.uploaded = []
        for mock in (
            patch.dict(
                os.environ, RELEASE_ID="42", RELEASE_SHA="abc", GORELEASER_CURRENT_TAG="1.5.0",
                GITHUB_REPOSITORY=release.REPO, GITHUB_REF=release.REF,
                GITHUB_EVENT_NAME="push", GITHUB_SHA="abc",
            ),
            patch.object(release, "api", self.api),
            patch.object(release.subprocess, "check_output", return_value="abc"),
            patch.object(release.subprocess, "run", self.upload),
        ):
            mock.start()
            self.addCleanup(mock.stop)

    def prepare(self, tag):
        os.environ["GORELEASER_CURRENT_TAG"] = self.draft["tag_name"] = tag
        lines = []
        for arch in ("amd64", "arm64"):
            path = Path(f"dist/iperf3_exporter-{tag}-linux-{arch}.tar.gz")
            path.write_bytes(arch.encode())
            lines.append(f"{hashlib.sha256(path.read_bytes()).hexdigest()}  {path.name}\n")
        manifest = Path("dist/sha256sums.txt")
        manifest.write_text("".join(lines))
        os.environ["MANIFEST_SHA256"] = hashlib.sha256(manifest.read_bytes()).hexdigest()

    def api(self, path, *args):
        if path == "releases/latest":
            return {"tag_name": self.latest}
        self.assertEqual(path, "releases/42")
        if not args:
            return self.draft
        self.assertEqual(args[:2], ("--method", "PATCH"))
        self.assertIn("draft=false", args)
        self.assertEqual(len(self.draft["assets"]), 4)
        self.published.append(args)
        return {"draft": False, "immutable": True, "prerelease": "prerelease=true" in args}

    def upload(self, command, check):
        self.assertTrue(check)
        if command[:2] == ["cosign", "sign-blob"]:
            command[command.index("--bundle") + 1].write_bytes(b"signature")
            return
        if command[:2] == ["cosign", "verify-blob"]:
            self.assertIn("abc", command)
            self.assertIn("https://token.actions.githubusercontent.com", command)
            self.assertIn("https://github.com/edgard/iperf3_exporter/.github/workflows/release.yml@refs/heads/master", command)
            return
        self.assertEqual(command[:4], ["gh", "release", "upload", self.draft["tag_name"]])
        self.assertEqual(command[4:6], ["-R", release.REPO])
        for path in map(Path, command[6:]):
            digest = "sha256:" + hashlib.sha256(path.read_bytes()).hexdigest()
            self.uploaded.append({"name": path.name, "digest": digest, "state": "uploaded"})
        self.draft["assets"] = self.uploaded

    def test_prepare_validates_without_publishing(self):
        self.prepare("1.5.0")
        release.main("prepare")
        self.assertFalse(self.uploaded)
        self.assertFalse(self.published)
        Path("dist/sha256sums.txt").write_text("bad\n")
        with self.assertRaises(ValueError):
            release.main("prepare")

    def test_stable(self):
        self.prepare("1.5.0")
        release.main("publish")
        self.assertIn("make_latest=true", self.published[0])

    def test_prerelease(self):
        self.prepare("1.5.0-rc.1")
        release.main("publish")
        self.assertIn("prerelease=true", self.published[0])
        self.assertIn("make_latest=false", self.published[0])

    def test_stale_or_partial_draft(self):
        self.latest = "1.6.0"
        with self.assertRaises(ValueError):
            release.main("check")
        self.latest = "1.4.0"
        self.draft["assets"] = [{"name": "partial"}]
        with self.assertRaises(ValueError):
            release.main("check")

    def test_bad_checksum_blocks_upload(self):
        self.prepare("1.5.0")
        Path("dist/sha256sums.txt").write_text("bad\n")
        with self.assertRaises(ValueError):
            release.main("publish")
        self.assertFalse(self.uploaded)

    def test_invalid_build_never_reaches_signing(self):
        self.prepare("1.5.0")
        with patch.object(release.subprocess, "run") as run:
            with patch.dict(os.environ, GITHUB_SHA="def"), self.assertRaises(ValueError):
                release.main("publish")
            Path("dist/unexpected").touch()
            with self.assertRaises(ValueError):
                release.main("publish")
            Path("dist/unexpected").unlink()
            Path("dist/iperf3_exporter-1.5.0-linux-amd64.tar.gz").write_bytes(b"tampered")
            with self.assertRaises(ValueError):
                release.main("publish")
            run.assert_not_called()

    def test_bad_signature_blocks_upload(self):
        self.prepare("1.5.0")
        with patch.object(release, "verify_signature", side_effect=subprocess.CalledProcessError(1, "cosign")):
            with self.assertRaises(subprocess.CalledProcessError):
                release.main("publish")
        self.assertFalse(self.uploaded)
        self.assertFalse(self.published)

    def test_readback_blocks_publication(self):
        self.prepare("1.5.0")

        def changed_upload(*args, **kwargs):
            self.upload(*args, **kwargs)
            if self.uploaded:
                self.uploaded[0]["digest"] = "changed"

        with patch.object(release.subprocess, "run", changed_upload), self.assertRaises(ValueError):
            release.main("publish")
        self.assertFalse(self.published)


class PublishedTest(unittest.TestCase):
    def setUp(self):
        self.tag = "1.5.0-rc.1"
        self.sha = "a" * 40
        self.packages = release.archives(self.tag)
        self.files = {name: name.encode() for name in self.packages}
        self.files[release.MANIFEST] = "".join(
            f"{hashlib.sha256(data).hexdigest()}  {name}\n" for name, data in self.files.items()
        ).encode()
        self.files[release.BUNDLE] = b"signature"
        self.metadata = dict(tag_name=self.tag, target_commitish=self.sha, draft=False, immutable=True,
                             prerelease=True, assets=[dict(name=n, state="uploaded") for n in self.files])
        self.verified = []
        api = patch.object(release, "api", self.read)
        run = patch.object(release.subprocess, "run", self.command)
        for mock in (api, run):
            mock.start()
            self.addCleanup(mock.stop)

    def read(self, path):
        return {f"releases/tags/{self.tag}": self.metadata, f"commits/{self.tag}": {"sha": self.sha}}[path]

    def command(self, cmd, check):
        self.assertTrue(check)
        if cmd[:4] == ["gh", "release", "download", self.tag]:
            for name, data in self.files.items():
                (Path(cmd[cmd.index("--dir") + 1]) / name).write_bytes(data)
        elif cmd[:4] == ["gh", "release", "verify-asset", self.tag]:
            self.verified.append(cmd[4].name)
        elif cmd[:3] == ["gh", "attestation", "verify"]:
            self.assertEqual(cmd[cmd.index("--source-digest") + 1], self.sha)
            self.assertIn(f"https://github.com/{release.REPO}/.github/workflows/release.yml@{release.REF}", cmd)
            self.verified.append((cmd[3].name, cmd[-1]))
        else:
            self.assertEqual(cmd[:2], ["cosign", "verify-blob"])
            self.assertEqual(cmd[cmd.index("--certificate-github-workflow-sha") + 1], self.sha)
            self.verified.append("cosign")

    def test_all_assets_and_signature_checked(self):
        release.verify_published(self.tag)
        expected = [(name, predicate) for name in release.archives(self.tag)
                    for predicate in ("https://slsa.dev/provenance/v1", "https://spdx.dev/Document/v2.3")]
        self.assertCountEqual(self.verified, [*self.files, "cosign", *expected])

    def test_reject_invalid_publication_before_download(self):
        with patch.object(release.subprocess, "run") as run:
            with self.assertRaises(ValueError):
                release.verify_published("--latest")
            for change in (dict(immutable=False), dict(target_commitish="master"), dict(prerelease=False),
                           dict(assets=self.metadata["assets"] * 2)):
                with patch.dict(self.metadata, change), self.assertRaises(ValueError):
                    release.verify_published(self.tag)
            run.assert_not_called()

    def test_mismatch_with_signed_manifest(self):
        self.files[self.packages[0]] = b"modified"
        with self.assertRaises(ValueError):
            release.verify_published(self.tag)
