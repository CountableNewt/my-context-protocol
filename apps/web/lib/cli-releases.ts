import { NextResponse } from "next/server";

const manifestLimit = 16 * 1024;
const versionPattern = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/;
const operatingSystems = ["darwin", "linux"] as const;
const architectures = ["amd64", "arm64"] as const;

type OperatingSystem = typeof operatingSystems[number];
type Architecture = typeof architectures[number];

export interface CLIArtifact {
  os: OperatingSystem;
  arch: Architecture;
  filename: string;
  sha256: string;
  size: number;
}

export interface CLIRelease {
  schema_version: 1;
  version: string;
  source_commit: string;
  artifacts: CLIArtifact[];
}

class ReleaseUnavailable extends Error {
  constructor(readonly status: 404 | 502 | 503) { super("CLI release unavailable"); }
}

/** Only this deployment's configured public Blob store may receive a request. */
function releaseBaseURL(): URL {
  try {
    const configured = process.env.CLI_RELEASE_BASE_URL ?? "";
    if (/[\s%\\]/.test(configured) || /(?:^|\/)\.{1,2}(?:\/|$)/.test(configured)) {
      throw new Error("Invalid public release store");
    }
    const url = new URL(configured);
    if (url.protocol !== "https:" || url.port || url.username || url.password || url.search || url.hash
      || !/^[a-z0-9-]+\.public\.blob\.vercel-storage\.com$/.test(url.hostname)
      || !/^(?:\/[A-Za-z0-9_-]+)*\/?$/.test(url.pathname)) {
      throw new Error("Invalid public release store");
    }
    url.pathname = url.pathname.replace(/\/$/, "") + "/";
    return url;
  } catch {
    throw new ReleaseUnavailable(503);
  }
}

export function isCLIReleaseVersion(value: string): boolean {
  return value.length <= 100 && versionPattern.test(value);
}

function isPlatform(os: string, arch: string): os is OperatingSystem {
  return operatingSystems.includes(os as OperatingSystem) && architectures.includes(arch as Architecture);
}

function object(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hasKeys(value: Record<string, unknown>, keys: string[]): boolean {
  return Object.keys(value).length === keys.length && keys.every((key) => Object.hasOwn(value, key));
}

/** Reconstruct a bounded, exact manifest; no provider-supplied URLs are used. */
function validateRelease(value: unknown, version: string): CLIRelease {
  if (!object(value) || !hasKeys(value, ["schema_version", "version", "source_commit", "artifacts"])
    || value.schema_version !== 1 || value.version !== version
    || typeof value.source_commit !== "string" || !/^[0-9a-f]{40}$/.test(value.source_commit)
    || !Array.isArray(value.artifacts) || value.artifacts.length !== 4) {
    throw new ReleaseUnavailable(502);
  }
  const seen = new Set<string>();
  const artifacts: CLIArtifact[] = value.artifacts.map((artifact: unknown) => {
    if (!object(artifact) || !hasKeys(artifact, ["os", "arch", "filename", "sha256", "size"])
      || typeof artifact.os !== "string" || typeof artifact.arch !== "string"
      || !isPlatform(artifact.os, artifact.arch)
      || artifact.filename !== `myctx_${version}_${artifact.os}_${artifact.arch}.tar.gz`
      || typeof artifact.sha256 !== "string" || !/^[0-9a-f]{64}$/.test(artifact.sha256)
      || typeof artifact.size !== "number" || !Number.isSafeInteger(artifact.size) || artifact.size <= 0
      || seen.has(`${artifact.os}/${artifact.arch}`)) {
      throw new ReleaseUnavailable(502);
    }
    seen.add(`${artifact.os}/${artifact.arch}`);
    return {
      os: artifact.os,
      arch: artifact.arch as Architecture,
      filename: artifact.filename as string,
      sha256: artifact.sha256,
      size: artifact.size,
    };
  });
  return { schema_version: 1, version, source_commit: value.source_commit, artifacts };
}

async function readManifest(response: Response): Promise<unknown> {
  const length = response.headers.get("content-length");
  if (length && (!/^\d+$/.test(length) || Number(length) > manifestLimit)) {
    await response.body?.cancel();
    throw new ReleaseUnavailable(502);
  }
  if (!response.body) throw new ReleaseUnavailable(502);
  const reader = response.body.getReader();
  const chunks: Uint8Array[] = [];
  let size = 0;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      size += value.byteLength;
      if (size > manifestLimit) {
        await reader.cancel();
        throw new ReleaseUnavailable(502);
      }
      chunks.push(value);
    }
  } finally { reader.releaseLock(); }
  const body = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) { body.set(chunk, offset); offset += chunk.byteLength; }
  try { return JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(body)); }
  catch { throw new ReleaseUnavailable(502); }
}

async function loadRelease(base: URL, version: string): Promise<CLIRelease> {
  let response: Response;
  try {
    response = await fetch(new URL(`releases/v${version}/manifest.json`, base), {
      cache: "no-store",
      redirect: "manual",
      credentials: "omit",
      headers: { accept: "application/json" },
      signal: AbortSignal.timeout(5000),
    });
  } catch { throw new ReleaseUnavailable(503); }
  if (response.status !== 200) {
    await response.body?.cancel();
    throw new ReleaseUnavailable(response.status === 404 ? 404 : response.status >= 500 ? 503 : 502);
  }
  return validateRelease(await readManifest(response), version);
}

function releaseFailure(error: unknown): NextResponse {
  if (error instanceof ReleaseUnavailable && error.status === 404) {
    return NextResponse.json({ error: "NotFound", message: "Unknown CLI release or platform" }, {
      status: 404, headers: { "cache-control": "no-store" },
    });
  }
  return NextResponse.json({ error: "ReleaseUnavailable", message: "CLI release is unavailable" }, {
    status: error instanceof ReleaseUnavailable ? error.status : 503,
    headers: { "cache-control": "no-store" },
  });
}

export async function latestCLIRelease(): Promise<NextResponse> {
  try {
    const version = (process.env.CLI_RELEASE_VERSION ?? "").replace(/^v/, "");
    if (!isCLIReleaseVersion(version)) throw new ReleaseUnavailable(503);
    const release = await loadRelease(releaseBaseURL(), version);
    return NextResponse.json(release, { headers: { "cache-control": "public, max-age=60, s-maxage=60" } });
  } catch (error) {
    // A pinned latest release that was never uploaded is a deployment failure,
    // while an explicitly requested unpublished version is an ordinary 404.
    return releaseFailure(error instanceof ReleaseUnavailable && error.status === 404 ? new ReleaseUnavailable(503) : error);
  }
}

export async function downloadCLIRelease(versionPath: string, os: string, arch: string): Promise<NextResponse> {
  // Invalid caller input never reaches the configured Blob origin.
  const version = versionPath.startsWith("v") ? versionPath.slice(1) : "";
  if (!isCLIReleaseVersion(version) || !isPlatform(os, arch)) {
    return NextResponse.json({ error: "NotFound", message: "Unknown CLI release or platform" }, {
      status: 404, headers: { "cache-control": "no-store" },
    });
  }
  try {
    const base = releaseBaseURL();
    const release = await loadRelease(base, version);
    const artifact = release.artifacts.find((item) => item.os === os && item.arch === arch)!;
    const response = NextResponse.redirect(new URL(`releases/v${version}/${artifact.filename}`, base), 308);
    response.headers.set("cache-control", "public, max-age=31536000, immutable");
    return response;
  } catch (error) { return releaseFailure(error); }
}
