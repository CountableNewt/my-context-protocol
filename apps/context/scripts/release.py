#!/usr/bin/env python3
"""Build immutable myctx releases and generate a checksum-pinned Homebrew formula."""
import argparse
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile
from urllib.parse import urlsplit

PLATFORMS = (("darwin", "arm64"), ("darwin", "amd64"),
             ("linux", "arm64"), ("linux", "amd64"))
VERSION = re.compile(r"^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$")
COMMIT = re.compile(r"^[0-9a-f]{40}$")
DIGEST = re.compile(r"^[0-9a-f]{64}$")
REPOSITORY = Path(__file__).resolve().parents[3]


def validate_version(version):
    if not isinstance(version, str) or not VERSION.fullmatch(version):
        raise ValueError("version must be a stable SemVer such as 0.1.0")
    return version


def archive(binary, license_bytes):
    """Normalize every archive field so the same binary has the same checksum."""
    output = io.BytesIO()
    with gzip.GzipFile(fileobj=output, mode="wb", filename="", mtime=0) as compressed:
        with tarfile.open(fileobj=compressed, mode="w", format=tarfile.USTAR_FORMAT) as tar:
            for name, contents, mode in (("myctx", binary, 0o755), ("LICENSE", license_bytes, 0o644)):
                entry = tarfile.TarInfo(name)
                entry.size = len(contents)
                entry.mode = mode
                entry.mtime = 0
                entry.uid = entry.gid = 0
                entry.uname = entry.gname = ""
                tar.addfile(entry, io.BytesIO(contents))
    return output.getvalue()


def validate_manifest(manifest):
    if not isinstance(manifest, dict) or set(manifest) != {"schema_version", "version", "source_commit", "artifacts"}:
        raise ValueError("invalid release manifest fields")
    if type(manifest["schema_version"]) is not int or manifest["schema_version"] != 1:
        raise ValueError("unsupported release manifest schema")
    version = validate_version(manifest["version"])
    if not isinstance(manifest["source_commit"], str) or not COMMIT.fullmatch(manifest["source_commit"]):
        raise ValueError("source_commit must be a complete lowercase Git commit SHA")
    artifacts = manifest["artifacts"]
    if not isinstance(artifacts, list) or len(artifacts) != len(PLATFORMS):
        raise ValueError("release must contain all four supported platform archives")
    indexed = {}
    for item in artifacts:
        if not isinstance(item, dict) or set(item) != {"os", "arch", "filename", "sha256", "size"}:
            raise ValueError("invalid release artifact fields")
        platform = (item["os"], item["arch"])
        if platform not in PLATFORMS or platform in indexed:
            raise ValueError("unsupported or duplicate release platform")
        expected = f"myctx_{version}_{platform[0]}_{platform[1]}.tar.gz"
        if item["filename"] != expected or not isinstance(item["sha256"], str) or not DIGEST.fullmatch(item["sha256"]):
            raise ValueError("invalid archive filename or SHA-256")
        if type(item["size"]) is not int or item["size"] <= 0:
            raise ValueError("archive size must be a positive integer")
        indexed[platform] = item
    return indexed


def verify_files(manifest, directory):
    for item in validate_manifest(manifest).values():
        path = directory / item["filename"]
        if path.is_symlink() or not path.is_file():
            raise ValueError("release archive must be a regular file")
        raw = path.read_bytes()
        if len(raw) != item["size"] or hashlib.sha256(raw).hexdigest() != item["sha256"]:
            raise ValueError("release archive does not match its manifest")
        with tarfile.open(fileobj=io.BytesIO(raw), mode="r:gz") as tar:
            entries = tar.getmembers()
            expected = {"myctx": 0o755, "LICENSE": 0o644}
            if (len(entries) != 2 or {entry.name for entry in entries} != set(expected)
                    or any(not entry.isfile() or entry.mode != expected[entry.name] for entry in entries)):
                raise ValueError("release archive must contain only myctx and LICENSE with their expected permissions")
            notice = tar.extractfile("LICENSE").read()
            if not notice.startswith(b"MIT License\n") or b"Permission is hereby granted" not in notice:
                raise ValueError("release archive must retain the source MIT license notice")


def build(version, source_commit, output, repo=REPOSITORY):
    version = validate_version(version)
    if not COMMIT.fullmatch(source_commit):
        raise ValueError("source commit must be a complete lowercase Git SHA")
    if output.exists():
        raise ValueError("release output already exists; immutable releases cannot be overwritten")
    resolved = subprocess.check_output(["git", "rev-parse", "--verify", source_commit + "^{commit}"], cwd=repo, text=True).strip()
    if resolved != source_commit:
        raise ValueError("source commit identity did not match")
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="myctx-release-", dir=output.parent) as temporary:
        temporary = Path(temporary)
        source = temporary / "source"
        source.mkdir()
        # Build the exact committed CLI, never dirty files from the caller's checkout.
        raw = subprocess.check_output(["git", "archive", source_commit, "apps/context", "LICENSE"], cwd=repo)
        with tarfile.open(fileobj=io.BytesIO(raw)) as tar:
            tar.extractall(source, filter="data")
        release = temporary / "release"
        release.mkdir()
        manifest = {"schema_version": 1, "version": version,
                    "source_commit": source_commit, "artifacts": []}
        for goos, arch in PLATFORMS:
            binary = temporary / "myctx"
            environment = dict(os.environ, GOOS=goos, GOARCH=arch, CGO_ENABLED="0", GOFLAGS="", GOWORK="off")
            subprocess.run([os.environ.get("GO", "go"), "build", "-trimpath", "-buildvcs=false",
                            "-ldflags", f"-s -w -buildid= -X main.version={version}",
                            "-o", str(binary), "."], cwd=source / "apps/context", env=environment, check=True)
            compressed = archive(binary.read_bytes(), (source / "LICENSE").read_bytes())
            filename = f"myctx_{version}_{goos}_{arch}.tar.gz"
            (release / filename).write_bytes(compressed)
            manifest["artifacts"].append({"os": goos, "arch": arch, "filename": filename,
                                          "sha256": hashlib.sha256(compressed).hexdigest(), "size": len(compressed)})
        verify_files(manifest, release)
        (release / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
        (release / "SHA256SUMS").write_text("".join(f"{item['sha256']}  {item['filename']}\n" for item in manifest["artifacts"]))
        # Publish the complete local artifact directory only after all checks pass.
        release.rename(output)
    return manifest


def formula(manifest, base_url):
    artifacts = validate_manifest(manifest)
    parsed = urlsplit(base_url)
    if (parsed.scheme != "https" or not parsed.hostname or not re.fullmatch(r"[A-Za-z0-9.-]+", parsed.netloc)
            or parsed.username or parsed.password or parsed.query or parsed.fragment or parsed.path not in ("", "/")):
        raise ValueError("download base URL must be an HTTPS origin without credentials, port, or path")
    base_url = base_url.rstrip("/")
    version = manifest["version"]
    lines = ["class Myctx < Formula", '  desc "Control MyContextProtocol projects and agent guidelines"',
             '  homepage "https://mycontextprotocol.dev"', f'  version "{version}"',
             '  license "MIT"', ""]
    for goos, ruby_os in (("darwin", "macos"), ("linux", "linux")):
        lines.append(f"  on_{ruby_os} do")
        for arch, ruby_arch in (("arm64", "arm"), ("amd64", "intel")):
            item = artifacts[(goos, arch)]
            lines.extend([f"    on_{ruby_arch} do", f'      url "{base_url}/cli/download/v{version}/{goos}/{arch}"',
                          f'      sha256 "{item["sha256"]}"', "    end"])
        lines.extend(["  end", ""])
    lines.extend(["  def install", '    bin.install "myctx"', '    pkgshare.install "LICENSE"', "  end", "", "  test do",
                  '    assert_match %Q("version": "#{version}"), shell_output("#{bin}/myctx --version")',
                  "  end", "end", ""])
    return "\n".join(lines)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    release = commands.add_parser("build", help="Cross-compile and package an exact Git commit")
    release.add_argument("--version", required=True)
    release.add_argument("--source-commit", required=True)
    release.add_argument("--output", required=True, type=Path)
    brew = commands.add_parser("formula", help="Generate a formula from verified local release archives")
    brew.add_argument("--manifest", required=True, type=Path)
    brew.add_argument("--output", required=True, type=Path)
    brew.add_argument("--base-url", default="https://mycontextprotocol.dev")
    check = commands.add_parser("verify", help="Verify all local release artifacts and archive contents")
    check.add_argument("--manifest", required=True, type=Path)
    args = parser.parse_args()
    try:
        if args.command == "build":
            manifest = build(args.version, args.source_commit, args.output.resolve())
            print(json.dumps({"version": manifest["version"], "source_commit": manifest["source_commit"], "artifacts": len(manifest["artifacts"])}))
        else:
            manifest = json.loads(args.manifest.read_text())
            verify_files(manifest, args.manifest.parent)
            if args.command == "formula":
                args.output.parent.mkdir(parents=True, exist_ok=True)
                args.output.write_text(formula(manifest, args.base_url))
            print("Verified release artifacts" if args.command == "verify" else "Generated checksum-pinned Homebrew formula")
    except (ValueError, OSError, subprocess.CalledProcessError, tarfile.TarError) as error:
        parser.exit(1, f"Release failed: {error}\n")


if __name__ == "__main__":
    main()
