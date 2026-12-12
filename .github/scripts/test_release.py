"""Exercise release recovery without GitHub or registry credentials."""
from contextlib import ExitStack
import json
import os
from pathlib import Path
import subprocess
import sys
import unittest
from unittest.mock import patch

import release

TAG = "1.4.0"
SHA = "a" * 40
MARKER = f"<!-- exporter-source: {SHA} -->"
FILES = ["sha256sums.txt", *(f"iperf3_exporter-{TAG}-linux-{a}.tar.gz" for a in release.ARCHES)]


class Recovery(unittest.TestCase):
    def setUp(self):
        self.info = {"body": MARKER, "tagName": TAG, "isDraft": False,
                     "assets": [{"name": name} for name in FILES]}
        self.commands = []

        def fixture(*args):
            self.commands.append(args)
            if args[:3] == ("gh", "release", "view"):
                return json.dumps(self.info)
            if args[:2] == ("git", "rev-parse"):
                return SHA
            if args[:3] == ("gh", "release", "download"):
                dest = Path(args[args.index("--dir") + 1])
                for name in FILES:
                    (dest / name).write_bytes(b"modified")
                (dest / FILES[0]).write_text(f"{'0'*64}  {FILES[1]}\n")
            elif args[0] not in ("git", "go"):
                self.fail(args)

        stack = ExitStack()
        self.addCleanup(stack.close)
        self.command = stack.enter_context(patch.object(release, "run", side_effect=fixture))
        self.publish = stack.enter_context(patch.object(subprocess, "run"))
        self.inspect = stack.enter_context(patch.object(release, "inspect", return_value=None))
        stack.enter_context(patch.object(sys, "argv", ["release.py", "publish"]))
        stack.enter_context(patch.dict(os.environ, {"RELEASE_TAG": TAG, "RELEASE_SHA": SHA}, clear=True))

    def test_bad_release(self):
        for tag, body, name in [("master", MARKER, TAG), (TAG, "", TAG),
                                (TAG, MARKER.replace(SHA, "b"*40), TAG), (TAG, MARKER, "1.3.1")]:
            with self.subTest(tag=tag, body=body, name=name):
                os.environ["RELEASE_TAG"] = tag
                self.info.update(body=body, tagName=name)
                with self.assertRaises(SystemExit):
                    release.main()
        self.info["tagName"] = TAG
        self.command.side_effect = [json.dumps(self.info), subprocess.CalledProcessError(1, "git")]
        with self.assertRaises(subprocess.CalledProcessError):
            release.main()
        self.publish.assert_not_called()
        self.inspect.assert_not_called()

    def test_source_recorded_once(self):
        self.info["body"] = "Notes"
        release.resolve(TAG, self.info, SHA)
        self.info["body"] = self.publish.call_args.kwargs["input"]
        self.assertIn(MARKER, self.info["body"])
        self.info["body"] += "\r\n"
        self.assertEqual(release.resolve(TAG, self.info, None), SHA)
        self.publish.assert_called_once()

    def test_wrong_checkout(self):
        os.environ["RELEASE_SHA"] = "b" * 40
        with self.assertRaisesRegex(SystemExit, "Checkout"):
            release.main()
        self.publish.assert_not_called()
        self.inspect.assert_not_called()

    def test_conflicting_download(self):
        with self.assertRaisesRegex(SystemExit, "Bad checksum"):
            release.main()
        self.info["assets"][0]["digest"] = "sha256:" + "f" * 64
        with self.assertRaisesRegex(SystemExit, "Conflicting release digest"):
            release.main()
        self.info["assets"].pop()
        with self.assertRaisesRegex(SystemExit, "Incomplete"):
            release.main()
        self.publish.assert_not_called()

    @patch.object(release, "promote")
    @patch.object(release, "verify_archives")
    def test_retry_after_image_failure(self, verify, promote):
        self.publish.side_effect = [subprocess.CalledProcessError(1, "goreleaser"), None]
        self.inspect.side_effect = [None, None, {"digest": "new"}, {"digest": "new"}]
        with self.assertRaises(subprocess.CalledProcessError):
            release.main()
        promote.assert_not_called()
        release.main()
        self.assertEqual(verify.call_count, 2)
        self.assertEqual([cmd[2] for cmd in self.commands if cmd[0] == "gh"],
                         ["view", "download", "view", "download"])
        promote.assert_called_once_with(release.IMAGE, TAG, SHA, {"digest": "new"})

    @patch.object(release, "verify_archives")
    def test_first_upload_compares_local_manifest(self, verify):
        self.info["assets"] = []
        fixture = self.command.side_effect

        def publish(*args):
            if args[0] == "goreleaser" or args[:3] == ("gh", "release", "upload"):
                return ""
            return fixture(*args)

        self.command.side_effect = publish
        with patch.object(Path, "read_bytes", return_value=b"local") as read:
            read.side_effect = [b"local", b"unexpected remote"]
            with self.assertRaisesRegex(SystemExit, "Downloaded checksums"):
                release.main()
        verify.assert_called_once()
        self.publish.assert_not_called()

    @patch.object(release, "verify_image")
    @patch.object(release, "verify_archives")
    @patch.object(release, "promote")
    def test_changed_version_during_upload(self, promote, verify, image):
        self.inspect.side_effect = [{"digest": "expected"}, {"digest": "other"}]
        with self.assertRaisesRegex(SystemExit, "Version tag changed"):
            release.main()
        promote.assert_not_called()

    def test_missing_platform(self):
        self.inspect.return_value = {"manifests": [
            {"digest": "one", "platform": {"os": "linux", "architecture": "amd64"}}]}
        with self.assertRaisesRegex(SystemExit, "platforms"):
            release.main()
        self.publish.assert_not_called()

    @patch.object(release, "verify_image", return_value={"amd64": "correct"})
    def test_mismatched_architecture_alias(self, verify):
        self.inspect.return_value = {"digest": "wrong"}
        with self.assertRaisesRegex(SystemExit, "Conflicting platform"):
            release.promote("fixture", TAG, SHA, {"digest": "index"})
        self.command.assert_not_called()

    def test_alias_order(self):
        self.assertEqual(release.aliases("1.5.0-rc.1"), [])
        self.assertEqual(release.aliases(TAG), ["1.4", "1", "latest"])
        self.assertTrue(release.newer("1.10.0", "1.9.9"))
        self.assertFalse(release.newer("1.3.2", "1.3.3"))
        self.assertTrue(release.newer(TAG, "1.3.3"))
