import copy
import hashlib
import importlib.util
import io
import json
import os
import shutil
from pathlib import Path
import subprocess
import tarfile
import tempfile
import unittest
from unittest import mock

SPEC = importlib.util.spec_from_file_location("release", Path(__file__).resolve().parents[1] / "scripts" / "release.py")
release = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(release)
LICENSE = (Path(__file__).resolve().parents[3] / "LICENSE").read_bytes()


class ReleaseTests(unittest.TestCase):
    def fixture(self, directory):
        manifest = {"schema_version": 1, "version": "0.1.0", "source_commit": "a" * 40, "artifacts": []}
        for goos, arch in release.PLATFORMS:
            raw = release.archive((goos + arch).encode(), LICENSE)
            filename = f"myctx_0.1.0_{goos}_{arch}.tar.gz"
            (directory / filename).write_bytes(raw)
            manifest["artifacts"].append({"os": goos, "arch": arch, "filename": filename,
                                          "size": len(raw), "sha256": hashlib.sha256(raw).hexdigest()})
        return manifest

    def test_archive_is_reproducible_and_contains_only_normalized_executable(self):
        raw = release.archive(b"executable", LICENSE)
        self.assertEqual(raw, release.archive(b"executable", LICENSE))
        with tarfile.open(fileobj=io.BytesIO(raw), mode="r:gz") as archive:
            entries = archive.getmembers()
            self.assertEqual(len(entries), 2)
            entry = entries[0]
            self.assertEqual((entry.name, entry.mode, entry.uid, entry.gid, entry.mtime), ("myctx", 0o755, 0, 0, 0))
            self.assertEqual(archive.extractfile(entry).read(), b"executable")
            notice = entries[1]
            self.assertEqual((notice.name, notice.mode, notice.uid, notice.gid, notice.mtime), ("LICENSE", 0o644, 0, 0, 0))
            self.assertEqual(archive.extractfile(notice).read(), LICENSE)

    def test_manifest_rejects_mutable_or_ambiguous_artifacts(self):
        with tempfile.TemporaryDirectory() as temporary:
            manifest = self.fixture(Path(temporary))
            release.verify_files(manifest, Path(temporary))
            for mutate in [lambda m: m.update(version="latest"),
                           lambda m: m.update(version="01.0.0"),
                           lambda m: m.update(source_commit="main"),
                           lambda m: m.update(schema_version=True),
                           lambda m: m["artifacts"].pop(),
                           lambda m: m["artifacts"].__setitem__(1, copy.deepcopy(m["artifacts"][0])),
                           lambda m: m["artifacts"][0].update(filename="../secret"),
                           lambda m: m["artifacts"][0].update(sha256="bad"),
                           lambda m: m["artifacts"][0].update(size=True),
                           lambda m: m["artifacts"][0].update(url="https://unexpected.example")]:
                changed = copy.deepcopy(manifest)
                mutate(changed)
                with self.assertRaises(ValueError):
                    release.validate_manifest(changed)
            (Path(temporary) / manifest["artifacts"][0]["filename"]).write_bytes(b"replaced")
            with self.assertRaises(ValueError):
                release.verify_files(manifest, Path(temporary))

    def test_verification_requires_the_license_notice_and_exact_archive_members(self):
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            manifest = self.fixture(directory)
            item = manifest["artifacts"][0]
            invalid = release.archive(b"executable", b"")
            (directory / item["filename"]).write_bytes(invalid)
            item.update(size=len(invalid), sha256=hashlib.sha256(invalid).hexdigest())
            with self.assertRaises(ValueError):
                release.verify_files(manifest, directory)
            output = io.BytesIO()
            with tarfile.open(fileobj=output, mode="w:gz") as archive:
                executable = tarfile.TarInfo("myctx")
                executable.mode = 0o755
                archive.addfile(executable, io.BytesIO(b""))
            invalid = output.getvalue()
            (directory / item["filename"]).write_bytes(invalid)
            item.update(size=len(invalid), sha256=hashlib.sha256(invalid).hexdigest())
            with self.assertRaises(ValueError):
                release.verify_files(manifest, directory)

    def test_formula_pins_each_platform_and_verifies_version(self):
        with tempfile.TemporaryDirectory() as temporary:
            manifest = self.fixture(Path(temporary))
            text = release.formula(manifest, "https://mycontextprotocol.dev")
            self.assertIn("class Myctx < Formula", text)
            self.assertIn('version "0.1.0"', text)
            self.assertIn('bin.install "myctx"', text)
            self.assertIn('pkgshare.install "LICENSE"', text)
            self.assertIn('shell_output("#{bin}/myctx --version")', text)
            for item in manifest["artifacts"]:
                self.assertIn(f'/cli/download/v0.1.0/{item["os"]}/{item["arch"]}', text)
                self.assertIn(f'sha256 "{item["sha256"]}"', text)
            for origin in ["http://example.com", "https://user:secret@example.com", "https://example.com/path", 'https://example.com/"#{raise}']:
                with self.assertRaises(ValueError):
                    release.formula(manifest, origin)

    @unittest.skipUnless(shutil.which("ruby"), "Ruby is required for formula semantic validation")
    def test_formula_version_assertion_matches_actual_cli_json(self):
        with tempfile.TemporaryDirectory() as temporary:
            manifest = self.fixture(Path(temporary))
            formula = release.formula(manifest, "https://mycontextprotocol.dev")
            assertion = next(line.strip() for line in formula.splitlines() if "assert_match" in line)
            output = json.dumps({"name": "MyContextCLI", "version": "0.1.0"}, indent=2) + "\n"
            program = ("version = '0.1.0'; bin = '/unused'; "
                       "def assert_match(expected, actual); raise 'version assertion mismatch' unless actual.include?(expected); end; "
                       f"def shell_output(command); {json.dumps(output)}; end; " + assertion)
            result = subprocess.run(["ruby", "-e", program], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_build_uses_committed_source_and_never_overwrites_release(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            repository = root / "repo"
            source = repository / "apps" / "context"
            source.mkdir(parents=True)
            (source / "main.go").write_text("committed")
            (repository / "LICENSE").write_bytes(LICENSE)
            subprocess.run(["git", "init", "-q", str(repository)], check=True)
            subprocess.run(["git", "add", "."], cwd=repository, check=True)
            subprocess.run(["git", "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "commit", "-qm", "fixture"], cwd=repository, check=True)
            commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=repository, text=True).strip()
            (source / "main.go").write_text("dirty")
            (repository / "LICENSE").write_text("uncommitted replacement")
            go = root / "fake-go"
            go.write_text('''#!/usr/bin/env python3
import os,sys
from pathlib import Path
assert Path('main.go').read_text() == 'committed'
assert os.environ['CGO_ENABLED'] == '0'
assert os.environ['GOFLAGS'] == ''
assert os.environ['GOWORK'] == 'off'
assert '-trimpath' in sys.argv and '-buildvcs=false' in sys.argv
assert 'main.version=0.1.0' in sys.argv[sys.argv.index('-ldflags')+1]
Path(sys.argv[sys.argv.index('-o')+1]).write_bytes((os.environ['GOOS']+os.environ['GOARCH']).encode())
''')
            go.chmod(0o755)
            with mock.patch.dict(os.environ, {"GO": str(go), "GOFLAGS": "unreviewed"}):
                manifest = release.build("0.1.0", commit, root / "release", repository)
                other = release.build("0.1.0", commit, root / "second", repository)
                with self.assertRaises(ValueError):
                    release.build("0.1.0", commit, root / "release", repository)
            self.assertEqual(manifest, other)
            self.assertEqual(manifest["source_commit"], commit)
            self.assertEqual(len(manifest["artifacts"]), 4)
            self.assertEqual(json.loads((root / "release" / "manifest.json").read_text()), manifest)
            self.assertEqual(len((root / "release" / "SHA256SUMS").read_text().splitlines()), 4)
            release.verify_files(manifest, root / "release")


if __name__ == "__main__":
    unittest.main()
