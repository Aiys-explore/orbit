"""Run with python -B scripts/test_package_release.py on Windows x64."""
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import zipfile

import package_release as pack
import verify_release as release


class ReleaseTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        base = pack.BUILD / "pack-tests"
        base.mkdir(parents=True, exist_ok=True)
        tmp = tempfile.TemporaryDirectory(dir=base)
        cls.addClassCleanup(tmp.cleanup)
        cls.work = Path(tmp.name)

    def test_fresh_default_and_protected_paths(self):
        with patch.object(pack, "BUILD", self.work):
            first = pack.destination(None, "0.2.0")
            self.assertNotEqual(first, pack.destination(None, "0.2.0"))
            self.assertEqual(first.parent, self.work / "candidates")
        for parent in (pack.BUILD / "release", pack.ROOT / "magpie/bin", pack.ROOT / "video-intro"):
            with self.subTest(parent=parent.name), self.assertRaises(ValueError):
                pack.destination(parent / "new", "0.2.0")
        with self.assertRaises(FileExistsError):
            pack.package(self.work)

    def test_discovery_marker(self):
        with tempfile.TemporaryDirectory(dir=self.work) as tmp, patch.object(release, "ROOT", Path(tmp)):
            (Path(tmp) / "magpie-plugin.json").write_text('{"path":"wrong"}', encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "Magpie discovery"):
                release.version()

    def test_release_tag_must_match_package_before_build(self):
        ver = json.loads((release.PLUGIN / "package.json").read_bytes())["version"]
        self.assertEqual(release.version("v" + ver), ver)
        dest = self.work / "wrong-tag"
        with patch.object(pack, "build") as build:
            for tag in ("", ver, "V" + ver, "v" + ver + "-wrong", "v" + ver + "\n"):
                with self.subTest(tag=tag), self.assertRaisesRegex(ValueError, "Release tag"):
                    pack.package(dest, tag=tag)
            build.assert_not_called()
        self.assertFalse(dest.exists())

    def test_prerelease_and_invalid_versions(self):
        meta = json.loads((release.PLUGIN / "package.json").read_bytes())
        with tempfile.TemporaryDirectory(dir=self.work) as tmp, patch.object(release, "PLUGIN", Path(tmp)):
            path = Path(tmp) / "package.json"
            for ver in ("0.2.0-rc.1", "1.2.3", "1.2.3-rc-2"):
                path.write_text(json.dumps({**meta, "version": ver}), encoding="utf-8")
                self.assertEqual(release.version("v" + ver), ver)
            for ver in ("dev", "v1.2.3", "01.2.3", "1.2.3-rc..1", "1.2.3-01", "1.2.3-bad_value", "1.2.3 -X other"):
                path.write_text(json.dumps({**meta, "version": ver}), encoding="utf-8")
                with self.subTest(ver=ver), self.assertRaisesRegex(ValueError, "name or version"):
                    release.version()

    def test_both_targets_use_package_version_and_check_binary(self):
        ver = "1.2.3-rc.4"
        for target, flag in (("orbit", "version"), ("orbit-uninstall", "--version")):
            with self.subTest(target=target), patch.object(pack.subprocess, "run") as run, \
                    patch.object(pack.subprocess, "check_output", return_value=f"{target} dev".encode()) as probe:
                with self.assertRaisesRegex(ValueError, "Unexpected .* version"):
                    pack.build(target, self.work, ver, {})
                command = run.call_args.args[0]
                self.assertEqual(command[-1], "./cmd/" + target)
                flags = command[command.index("-ldflags") + 1].split()
                self.assertEqual(flags[flags.index("-X") + 1], "orbit/internal/version.Version=" + ver)
                self.assertEqual(probe.call_args.args[0], [self.work / (target + ".exe"), flag])

    def test_no_output_on_failure(self):
        dest = self.work / "failed"
        with patch.object(pack, "build", side_effect=ValueError("test failure")), self.assertRaisesRegex(ValueError, "test failure"):
            pack.package(dest)
        self.assertFalse(dest.exists())

    def test_project_licenses(self):
        self.assertIn(b"Copyright (c) 2026 Aiys Explore", release.rights()["LICENSE"])
        self.assertIn(b"All rights reserved", release.rights()["BRANDING.md"])
        with tempfile.TemporaryDirectory(dir=self.work) as tmp, patch.object(release, "ROOT", Path(tmp)):
            (Path(tmp) / "LICENSE").write_bytes(b"incomplete")
            with self.assertRaisesRegex(ValueError, "project licensing"):
                release.rights()

    def test_reject_changed_notice(self):
        with patch.dict(release.NOTICES, {"internal/webview2/NOTICE.md": "0" * 64}):
            with self.assertRaisesRegex(ValueError, "changed notice"):
                release.notices()

    def test_reproducible_and_detect_tampering(self):
        # Other developers may edit the plugin during the two npm invocations.
        snapshot = self.work / "plugin"
        for name in release.SOURCES:
            path = snapshot / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes((release.PLUGIN / name).read_bytes())
        plugin = patch.object(release, "PLUGIN", snapshot)
        plugin.start()
        self.addCleanup(plugin.stop)
        movie = self.work / "sample.mp4"
        movie.write_bytes(b"\x00\x00\x00\x10ftypisom0000")
        with patch.object(pack, "BUILD", self.work):
            first = pack.package(video=movie)
            second = pack.package(self.work / "new directory", movie, tag="v" + release.version())
        self.assertEqual((first / release.SUMS).read_bytes(), (second / release.SUMS).read_bytes())
        self.assertEqual(release.filenames(release.version(), False), [
            "orbit-windows-amd64.zip", "orbit-magpie-windows-amd64.zip",
            f"orbit-desktop-companion-{release.version()}.tgz", "orbit.exe", "orbit-uninstall.exe",
            "LICENSE", "BRANDING.md", "NOTICE.txt",
        ])
        manifest = (first / "SHA256SUMS.txt").read_text(encoding="ascii").splitlines()
        self.assertIn(release.sha(first / "orbit.exe") + "  orbit.exe", manifest)
        with patch.object(release, "UPDATE_MAX_BYTES", 1), self.assertRaisesRegex(ValueError, "download limit"):
            release.verify(first)
        with self.assertRaisesRegex(ValueError, "Release tag"):
            release.verify(first, tag="wrong")
        self.assertEqual((first / f"orbit-{release.version()}.mp4").read_bytes(), movie.read_bytes())
        with self.assertRaises(FileExistsError):
            pack.package(second)
        with zipfile.ZipFile(second / release.COMPANION, "a") as z:
            self.assertEqual(len(z.namelist()), 22 + len(release.extras()))
            for doc in ("LICENSE", "BRANDING.md"):
                self.assertEqual(z.read(release.NAME + "/" + doc), release.rights()[doc])
            self.assertIn("docs/hooks-harness.html", z.namelist())
            self.assertIn(release.NAME + "/page/monitors.svg", z.namelist())
            self.assertIn("Install-Orbit.cmd",z.namelist())
            z.writestr(release.NAME + "/launch/runtime.js", b"fixture")
        with self.assertRaisesRegex(ValueError, "SHA256SUMS"):
            release.verify(second)
        names = release.filenames(release.version(), True)
        (second / release.SUMS).write_bytes(release.manifest(second, names))
        with self.assertRaisesRegex(ValueError, "Unexpected or duplicate"):
            release.verify(second)
        with zipfile.ZipFile(first / release.STANDALONE) as z:
            files = {n: z.read(n) for n in z.namelist()}
        files["NOTICE.txt"] = b"incomplete"
        forged = self.work / "changed.zip"
        pack.write_zip(forged, files)
        forged.replace(first / release.STANDALONE)
        (first / release.SUMS).write_bytes(release.manifest(first, names))
        with self.assertRaisesRegex(ValueError, "ZIP mismatch: NOTICE"):
            release.verify(first)


if __name__ == "__main__":
    unittest.main()
