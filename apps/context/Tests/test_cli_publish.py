import contextlib
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import types
import unittest
from unittest import mock
from urllib.error import HTTPError, URLError

SPEC = importlib.util.spec_from_file_location("cli_publish", Path(__file__).resolve().parents[1] / "scripts" / "publish.py")
publisher = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(publisher)
BASE = "https://releasestore.public.blob.vercel-storage.com/myctx"
TOKEN = "PRIVATE_TEST_RELEASE_TOKEN"
LICENSE = (Path(__file__).resolve().parents[3] / "LICENSE").read_bytes()


class PublicationTests(unittest.TestCase):
    def fixture(self, directory):
        manifest = {"schema_version": 1, "version": "0.1.0", "source_commit": "a" * 40, "artifacts": []}
        for goos, arch in publisher.release.PLATFORMS:
            raw = publisher.release.archive((goos + arch).encode(), LICENSE)
            filename = f"myctx_0.1.0_{goos}_{arch}.tar.gz"
            (directory / filename).write_bytes(raw)
            manifest["artifacts"].append({"os": goos, "arch": arch, "filename": filename,
                                          "sha256": hashlib.sha256(raw).hexdigest(), "size": len(raw)})
        path = directory / "manifest.json"
        path.write_text(json.dumps(manifest, indent=2) + "\n")
        (directory / "SHA256SUMS").write_text("".join(f"{item['sha256']}  {item['filename']}\n" for item in manifest["artifacts"]))
        return path

    def remote(self, stored, uploads):
        def fetch(url, digest, size):
            if url not in stored:
                return False
            value = stored[url]
            if len(value) != size or hashlib.sha256(value).hexdigest() != digest:
                raise publisher.PublishError("Published content conflicts with the immutable local release")
            return True

        def upload(path, pathname, token, scope):
            self.assertEqual(token, TOKEN)
            self.assertEqual(scope, "sam-clemente-s-team")
            self.assertTrue(pathname.startswith("myctx/releases/v0.1.0/"))
            self.assertEqual(path.parent.stat().st_mode & 0o777, 0o700)
            url = "https://releasestore.public.blob.vercel-storage.com/" + pathname
            self.assertNotIn(url, stored)
            stored[url] = path.read_bytes()
            uploads.append(path.name)
        return fetch, upload

    def test_manifest_is_last_and_identical_publication_is_idempotent(self):
        with tempfile.TemporaryDirectory() as temporary, mock.patch.dict(os.environ, {"BLOB_READ_WRITE_TOKEN": TOKEN}):
            manifest = self.fixture(Path(temporary))
            stored, uploads = {}, []
            fetch, upload = self.remote(stored, uploads)
            result = publisher.publish(manifest, BASE, fetch=fetch, upload=upload)
            self.assertEqual(uploads[-2:], ["SHA256SUMS", "manifest.json"])
            self.assertEqual(result["uploaded"], 6)
            self.assertEqual(result["already_present"], 0)
            self.assertEqual(result["manifest_url"], BASE + "/releases/v0.1.0/manifest.json")
            again = publisher.publish(manifest, BASE, fetch=fetch, upload=upload)
            self.assertEqual(again["uploaded"], 0)
            self.assertEqual(again["already_present"], 6)
            self.assertEqual(len(uploads), 6)

    def test_publication_freezes_manifest_bytes_before_network_access(self):
        with tempfile.TemporaryDirectory() as temporary, mock.patch.dict(os.environ, {"BLOB_READ_WRITE_TOKEN": TOKEN}):
            manifest = self.fixture(Path(temporary))
            original = manifest.read_bytes()
            stored, uploads = {}, []
            fetch, upload = self.remote(stored, uploads)
            changed = False
            def mutate_then_fetch(url, digest, size):
                nonlocal changed
                if not changed:
                    changed = True
                    manifest.write_text("unreviewed replacement")
                return fetch(url, digest, size)
            publisher.publish(manifest, BASE, fetch=mutate_then_fetch, upload=upload)
            self.assertEqual(stored[BASE + "/releases/v0.1.0/manifest.json"], original)

    def test_conflicting_manifest_stops_before_any_upload(self):
        with tempfile.TemporaryDirectory() as temporary, mock.patch.dict(os.environ, {"BLOB_READ_WRITE_TOKEN": TOKEN}):
            manifest = self.fixture(Path(temporary))
            stored = {BASE + "/releases/v0.1.0/manifest.json": b"conflicting release"}
            uploads = []
            fetch, upload = self.remote(stored, uploads)
            with self.assertRaises(publisher.PublishError):
                publisher.publish(manifest, BASE, fetch=fetch, upload=upload)
            self.assertEqual(uploads, [])

    def test_artifact_conflict_or_uncertain_upload_never_publishes_manifest(self):
        with tempfile.TemporaryDirectory() as temporary, mock.patch.dict(os.environ, {"BLOB_READ_WRITE_TOKEN": TOKEN}):
            manifest = self.fixture(Path(temporary))
            first = json.loads(manifest.read_text())["artifacts"][0]["filename"]
            stored = {BASE + "/releases/v0.1.0/" + first: b"wrong archive"}
            uploads = []
            fetch, upload = self.remote(stored, uploads)
            with self.assertRaises(publisher.PublishError):
                publisher.publish(manifest, BASE, fetch=fetch, upload=upload)
            self.assertEqual(uploads, [])
            stored.clear()
            attempts = []
            def uncertain(path, pathname, token, scope):
                attempts.append(path.name)
                raise publisher.PublishError("Upload outcome is uncertain")
            with self.assertRaises(publisher.PublishError):
                publisher.publish(manifest, BASE, fetch=fetch, upload=uncertain)
            self.assertEqual(attempts, [first])
            self.assertNotIn(BASE + "/releases/v0.1.0/manifest.json", stored)

    def test_invalid_inputs_cannot_select_ambient_storage_or_start_uploads(self):
        invalid_bases = ["http://releasestore.public.blob.vercel-storage.com", "https://example.com",
                         "https://releasestore.private.blob.vercel-storage.com", "https://u:p@releasestore.public.blob.vercel-storage.com",
                         BASE + "/../escape", BASE + "/%2e%2e/escape", BASE + "?token=secret", BASE + "#fragment",
                         "https://releasestore.public.blob.vercel-storage.com:443", BASE + "//other", BASE + "/with.dot"]
        with tempfile.TemporaryDirectory() as temporary, mock.patch.dict(os.environ, {}, clear=True):
            manifest = self.fixture(Path(temporary))
            for base in invalid_bases + [BASE]:
                with self.assertRaises(publisher.PublishError):
                    publisher.publish(manifest, base, fetch=mock.Mock(side_effect=AssertionError("network must not run")))
            with mock.patch.dict(os.environ, {"BLOB_READ_WRITE_TOKEN": TOKEN}):
                (manifest.parent / "SHA256SUMS").write_text("altered")
                with self.assertRaises(publisher.PublishError):
                    publisher.publish(manifest, BASE, fetch=mock.Mock(side_effect=AssertionError("network must not run")))
                (manifest.parent / "SHA256SUMS").unlink()
                with self.assertRaises(publisher.PublishError):
                    publisher.publish(manifest, BASE, fetch=mock.Mock(side_effect=AssertionError("network must not run")))

    def test_upload_uses_explicit_token_and_never_prints_provider_output(self):
        completed = types.SimpleNamespace(returncode=1, stdout=TOKEN.encode(), stderr=TOKEN.encode())
        with mock.patch.object(publisher.subprocess, "run", return_value=completed) as run:
            output = io.StringIO()
            with contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
                with self.assertRaises(publisher.PublishError) as raised:
                    publisher.upload_file(Path("archive.tar.gz"), "releases/v0.1.0/archive.tar.gz", TOKEN, "sam-clemente-s-team")
            command = run.call_args.args[0]
            self.assertEqual(command[command.index("--rw-token") + 1], TOKEN)
            self.assertNotIn("--force", command)
            self.assertIn("--no-multipart", command)
            self.assertIn("31536000", command)
            self.assertEqual(run.call_count, 1)
            self.assertNotIn("BLOB_READ_WRITE_TOKEN", run.call_args.kwargs["env"])
            self.assertNotIn(TOKEN, str(raised.exception) + output.getvalue())
        with mock.patch.object(publisher.subprocess, "run", side_effect=subprocess.TimeoutExpired(["vercel", TOKEN], 180)):
            with self.assertRaises(publisher.PublishError) as raised:
                publisher.upload_file(Path("archive.tar.gz"), "releases/v0.1.0/archive.tar.gz", TOKEN, "sam-clemente-s-team")
            self.assertNotIn(TOKEN, str(raised.exception))

    def test_public_verification_accepts_only_404_as_missing_and_rejects_redirects(self):
        self.assertIsNone(publisher.NoRedirects().redirect_request(None, None, 302, "", {}, "https://other.example"))
        opener = mock.Mock()
        with mock.patch.object(publisher, "build_opener", return_value=opener):
            for status in [301, 302, 401, 403, 429, 500]:
                opener.open.side_effect = HTTPError(BASE, status, TOKEN, {}, io.BytesIO(TOKEN.encode()))
                with self.assertRaises(publisher.PublishError) as raised:
                    publisher.public_matches(BASE, "0" * 64, 1)
                self.assertNotIn(TOKEN, str(raised.exception))
            opener.open.side_effect = HTTPError(BASE, 404, TOKEN, {}, io.BytesIO(b""))
            self.assertFalse(publisher.public_matches(BASE, "0" * 64, 1))
            opener.open.side_effect = URLError(TOKEN)
            with self.assertRaises(publisher.PublishError) as raised:
                publisher.public_matches(BASE, "0" * 64, 1)
            self.assertNotIn(TOKEN, str(raised.exception))
            request = opener.open.call_args.args[0]
            self.assertNotIn("Authorization", request.headers)

    def test_public_verification_checks_exact_size_and_digest(self):
        class Response(io.BytesIO):
            status = 200
        opener = mock.Mock()
        with mock.patch.object(publisher, "build_opener", return_value=opener):
            for contents in [b"too long", b"x", b""]:
                opener.open.return_value = Response(contents)
                with self.assertRaises(publisher.PublishError):
                    publisher.public_matches(BASE, hashlib.sha256(b"y").hexdigest(), 1)
            opener.open.return_value = Response(b"y")
            self.assertTrue(publisher.public_matches(BASE, hashlib.sha256(b"y").hexdigest(), 1))


if __name__ == "__main__":
    unittest.main()
