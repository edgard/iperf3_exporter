"""Exercise draft publication without calling GitHub or building images."""

import hashlib
import os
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
                os.environ, RELEASE_ID="42", RELEASE_SHA="abc", GORELEASER_CURRENT_TAG="1.5.0"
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
        Path("dist/sha256sums.txt").write_text("".join(lines))

    def api(self, path, *args):
        if path == "releases/latest":
            return {"tag_name": self.latest}
        self.assertEqual(path, "releases/42")
        if not args:
            return self.draft
        self.assertEqual(args[:2], ("--method", "PATCH"))
        self.assertIn("draft=false", args)
        self.assertEqual(len(self.draft["assets"]), 3)
        self.published.append(args)
        return {"draft": False, "immutable": True, "prerelease": "prerelease=true" in args}

    def upload(self, command, check):
        self.assertTrue(check)
        self.assertEqual(command[:4], ["gh", "release", "upload", self.draft["tag_name"]])
        for path in map(Path, command[4:]):
            digest = "sha256:" + hashlib.sha256(path.read_bytes()).hexdigest()
            self.uploaded.append({"name": path.name, "digest": digest, "state": "uploaded"})
        self.draft["assets"] = self.uploaded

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

    def test_readback_blocks_publication(self):
        self.prepare("1.5.0")

        def changed_upload(*args, **kwargs):
            self.upload(*args, **kwargs)
            self.uploaded[0]["digest"] = "changed"

        with patch.object(release.subprocess, "run", changed_upload), self.assertRaises(ValueError):
            release.main("publish")
        self.assertFalse(self.published)
