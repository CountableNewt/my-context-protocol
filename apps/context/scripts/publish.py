#!/usr/bin/env python3
"""Publish an immutable, locally verified myctx release to its dedicated Blob store."""
import argparse
import hashlib
from http.client import HTTPException
import importlib.util
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import tarfile
from urllib.error import HTTPError, URLError
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener

_SPEC = importlib.util.spec_from_file_location("myctx_release", Path(__file__).with_name("release.py"))
release = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(release)
MAX_ARTIFACT_BYTES = 64 << 20


class PublishError(Exception):
    """A fixed, credential-free operator message."""


class NoRedirects(HTTPRedirectHandler):
    def redirect_request(self, request, response, code, message, headers, target):
        return None


def blob_location(base_url):
    parsed = urlsplit(base_url)
    if (parsed.scheme != "https" or not parsed.hostname
            or parsed.netloc != parsed.hostname
            or not re.fullmatch(r"[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.public\.blob\.vercel-storage\.com", parsed.hostname)
            or parsed.query or parsed.fragment):
        raise PublishError("Blob base URL must use the dedicated public Blob HTTPS origin")
    prefix = parsed.path.strip("/")
    if "//" in parsed.path or parsed.path and not parsed.path.startswith("/"):
        raise PublishError("Invalid Blob path prefix")
    if prefix and any(not re.fullmatch(r"[A-Za-z0-9_-]+", part) or part in (".", "..")
                      for part in prefix.split("/")):
        raise PublishError("Invalid Blob path prefix")
    origin = f"https://{parsed.hostname}"
    return origin + ("/" + prefix if prefix else ""), prefix


def public_matches(url, digest, size):
    """Read only the exact public URL. A 404 is the sole upload permission."""
    request = Request(url, headers={"Accept-Encoding": "identity", "User-Agent": "MyContextCLI-release"})
    try:
        response = build_opener(NoRedirects()).open(request, timeout=45)
    except HTTPError as error:
        status = error.code
        error.close()
        if status == 404:
            return False
        raise PublishError("Unexpected public download response; publication stopped") from None
    except (OSError, URLError, TimeoutError, HTTPException):
        raise PublishError("Public download verification failed; no upload was retried") from None
    try:
        with response:
            if response.status != 200:
                raise PublishError("Unexpected public download response; publication stopped")
            actual_size = 0
            actual_digest = hashlib.sha256()
            while True:
                chunk = response.read(min(64 << 10, size + 1 - actual_size))
                if not chunk:
                    break
                actual_size += len(chunk)
                if actual_size > size:
                    raise PublishError("Published content conflicts with the immutable local release")
                actual_digest.update(chunk)
            if actual_size != size or actual_digest.hexdigest() != digest:
                raise PublishError("Published content conflicts with the immutable local release")
    except (OSError, URLError, TimeoutError, HTTPException):
        raise PublishError("Public download verification failed; no upload was retried") from None
    return True


def upload_file(path, pathname, token, scope):
    command = ["vercel", "blob", "put", str(path), "--access", "public", "--pathname", pathname,
               "--cache-control-max-age", "31536000", "--no-multipart", "--rw-token", token, "--scope", scope]
    # Explicit --rw-token selects only the reviewed release store. Never permit
    # ambient project/OIDC storage credentials to substitute for this token.
    environment = {key: value for key, value in os.environ.items()
                   if key not in ("BLOB_READ_WRITE_TOKEN", "VERCEL_OIDC_TOKEN", "BLOB_STORE_ID")}
    try:
        result = subprocess.run(command, env=environment, capture_output=True, timeout=180, check=False)
    except (OSError, subprocess.SubprocessError):
        raise PublishError("Blob upload outcome is uncertain; verify public files before running publication again") from None
    if result.returncode:
        # subprocess errors/output can embed the command or token. Do not render
        # either; a later explicit run first verifies the immutable public URL.
        raise PublishError("Blob upload did not complete; verify public files before running publication again")


def publish(manifest_path, base_url, scope="sam-clemente-s-team", *, fetch=None, upload=None):
    fetch = fetch or public_matches
    upload = upload or upload_file
    base_url, prefix = blob_location(base_url)
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_-]{0,99}", scope):
        raise PublishError("Invalid Vercel team scope")
    manifest_path = Path(manifest_path)
    if manifest_path.is_symlink() or not manifest_path.is_file():
        raise PublishError("Manifest must be a regular local release file")
    try:
        manifest_bytes = manifest_path.read_bytes()
        if len(manifest_bytes) > 64 << 10:
            raise PublishError("Release manifest exceeds the publication size limit")
        manifest = json.loads(manifest_bytes)
        release.validate_manifest(manifest)
        if any(item["size"] > MAX_ARTIFACT_BYTES for item in manifest["artifacts"]):
            raise PublishError("Release artifact exceeds the publication size limit")
        release.verify_files(manifest, manifest_path.parent)
        files = []
        for item in manifest["artifacts"]:
            contents = (manifest_path.parent / item["filename"]).read_bytes()
            if len(contents) != item["size"] or hashlib.sha256(contents).hexdigest() != item["sha256"]:
                raise PublishError("Local archive changed after verification")
            files.append((item["filename"], contents))
        sums = manifest_path.parent / "SHA256SUMS"
        expected_sums = "".join(f"{item['sha256']}  {item['filename']}\n" for item in manifest["artifacts"]).encode()
        if sums.is_symlink() or sums.read_bytes() != expected_sums:
            raise PublishError("Local checksum file does not match the verified manifest")
        files.append(("SHA256SUMS", expected_sums))
        files.append(("manifest.json", manifest_bytes))
    except (ValueError, OSError, tarfile.TarError):
        raise PublishError("Local release verification failed; no files were uploaded") from None
    if any(len(contents) > MAX_ARTIFACT_BYTES for _, contents in files):
        raise PublishError("Release artifact exceeds the publication size limit")
    token = os.environ.get("BLOB_READ_WRITE_TOKEN", "")
    if not token or len(token) > 4096 or any(not 33 <= ord(character) <= 126 for character in token):
        raise PublishError("Set BLOB_READ_WRITE_TOKEN to the dedicated CLI release store credential")
    version_path = f"releases/v{manifest['version']}"
    # Detect a conflicting manifest before creating any orphaned release files.
    manifest_bytes = files[-1][1]
    manifest_url = f"{base_url}/{version_path}/manifest.json"
    fetch(manifest_url, hashlib.sha256(manifest_bytes).hexdigest(), len(manifest_bytes))
    uploaded = present = 0
    with tempfile.TemporaryDirectory(prefix="myctx-publication-") as temporary:
        for filename, contents in files:
            pathname = "/".join(part for part in (prefix, version_path, filename) if part)
            url = f"{base_url}/{version_path}/{filename}"
            digest = hashlib.sha256(contents).hexdigest()
            if fetch(url, digest, len(contents)):
                present += 1
                continue
            # Freeze verified bytes in a private directory before the CLI reads
            # them, instead of uploading mutable paths from the build checkout.
            path = Path(temporary) / filename
            path.write_bytes(contents)
            upload(path, pathname, token, scope)
            if not fetch(url, digest, len(contents)):
                raise PublishError("Uploaded release file is not publicly verified; publication stopped")
            uploaded += 1
    return {"version": manifest["version"], "uploaded": uploaded, "already_present": present,
            "manifest_url": manifest_url}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--manifest", required=True, type=Path)
    parser.add_argument("--blob-base-url", required=True)
    parser.add_argument("--scope", default="sam-clemente-s-team")
    args = parser.parse_args()
    try:
        result = publish(args.manifest, args.blob_base_url, args.scope)
    except PublishError as error:
        parser.exit(1, f"Publication stopped: {error}\n")
    print(json.dumps(result))


if __name__ == "__main__":
    main()
