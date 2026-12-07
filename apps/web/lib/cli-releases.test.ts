import { afterEach, describe, expect, it, vi } from "vitest";
import { downloadCLIRelease, latestCLIRelease } from "./cli-releases";
import { GET as latestGET } from "../app/cli/latest/route";
import { GET as downloadGET } from "../app/cli/download/[version]/[os]/[arch]/route";

const base = "https://release-test.public.blob.vercel-storage.com/myctx/";
const manifest = {
  schema_version: 1,
  version: "0.1.0",
  source_commit: "a".repeat(40),
  artifacts: ["darwin", "linux"].flatMap((os) => ["amd64", "arm64"].map((arch) => ({
    os, arch, filename: `myctx_0.1.0_${os}_${arch}.tar.gz`, sha256: "b".repeat(64), size: 123456,
  }))),
};

function configure() {
  vi.stubEnv("CLI_RELEASE_BASE_URL", base);
  vi.stubEnv("CLI_RELEASE_VERSION", "v0.1.0");
}

function mockManifest(value: unknown = manifest) {
  const fetcher = vi.fn().mockImplementation(async () => Response.json(value));
  vi.stubGlobal("fetch", fetcher);
  return fetcher;
}

afterEach(() => { vi.unstubAllGlobals(); vi.unstubAllEnvs(); });

describe("public CLI releases", () => {
  it("returns only the verified pinned latest manifest without credentials", async () => {
    configure();
    const fetcher = mockManifest();
    const response = await latestGET();
    expect(response.status).toBe(200);
    expect(await response.json()).toEqual(manifest);
    expect(response.headers.get("cache-control")).toBe("public, max-age=60, s-maxage=60");
    expect(response.headers.get("set-cookie")).toBeNull();
    const [url, options] = fetcher.mock.calls[0];
    expect(String(url)).toBe(`${base}releases/v0.1.0/manifest.json`);
    expect(options).toMatchObject({ cache: "no-store", redirect: "manual", credentials: "omit", headers: { accept: "application/json" } });
  });

  it("redirects each supported platform to its immutable archive rather than proxying binary bytes", async () => {
    configure();
    const fetcher = mockManifest();
    for (const os of ["darwin", "linux"]) for (const arch of ["amd64", "arm64"]) {
      const response = await downloadGET(new Request("https://mycontextprotocol.dev/cli/download/v0.1.0/darwin/arm64?url=https://attacker.example&auth_token=secret", { headers: { cookie: "private-cookie", authorization: "Bearer private-token" } }), { params: Promise.resolve({ version: "v0.1.0", os, arch }) });
      expect(response.status).toBe(308);
      expect(response.headers.get("location")).toBe(`${base}releases/v0.1.0/myctx_0.1.0_${os}_${arch}.tar.gz`);
      expect(response.headers.get("cache-control")).toBe("public, max-age=31536000, immutable");
      expect(response.headers.get("set-cookie")).toBeNull();
    }
    expect(fetcher).toHaveBeenCalledTimes(4);
    for (const [, options] of fetcher.mock.calls) expect(options.headers).toEqual({ accept: "application/json" });
  });

  it("rejects invalid versions and platforms before any upstream fetch", async () => {
    configure();
    const fetcher = mockManifest();
    for (const [version, os, arch] of [["0.1.0", "darwin", "arm64"], ["v../../secret", "darwin", "arm64"], ["v0.1.0?token=secret", "linux", "arm64"], ["v01.1.0", "linux", "amd64"], ["v0.1.0", "windows", "amd64"], ["v0.1.0", "darwin", "../../secret"]]) {
      const response = await downloadCLIRelease(version, os, arch);
      expect(response.status).toBe(404);
      expect(response.headers.get("cache-control")).toBe("no-store");
    }
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("fails closed for absent configuration and non-Blob or malformed configured destinations", async () => {
    configure();
    const fetcher = mockManifest();
    for (const url of ["", "https://attacker.example", "https://store.public.blob.vercel-storage.com.attacker.example", "http://release-test.public.blob.vercel-storage.com", "https://user:secret@release-test.public.blob.vercel-storage.com", `${base}?credential=secret`, `${base}#secret`, `${base}../private`, `${base}%2fprivate`]) {
      vi.stubEnv("CLI_RELEASE_BASE_URL", url);
      expect((await latestCLIRelease()).status).toBe(503);
    }
    vi.stubEnv("CLI_RELEASE_BASE_URL", base);
    vi.stubEnv("CLI_RELEASE_VERSION", "latest");
    expect((await latestCLIRelease()).status).toBe(503);
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("rejects mismatched, duplicate, incomplete, or injected archive metadata", async () => {
    configure();
    const invalid = [
      { ...manifest, version: "0.2.0" },
      { ...manifest, schema_version: 2 },
      { ...manifest, source_commit: "not-a-commit" },
      { ...manifest, artifacts: manifest.artifacts.slice(0, 3) },
      { ...manifest, artifacts: [manifest.artifacts[0], ...manifest.artifacts.slice(0, 3)] },
      ...[{ filename: "../../private" }, { filename: "https://attacker.example/archive.tar.gz" }, { sha256: "not-a-checksum" }, { size: 0 }, { size: 1.5 }, { os: "windows" }, { url: "https://attacker.example" }].map((change) => ({ ...manifest, artifacts: [{ ...manifest.artifacts[0], ...change }, ...manifest.artifacts.slice(1)] })),
    ];
    for (const value of invalid) {
      const fetcher = mockManifest(value);
      const response = await downloadCLIRelease("v0.1.0", "darwin", "arm64");
      expect(response.status).toBe(502);
      expect(response.headers.get("location")).toBeNull();
      expect(await response.text()).not.toContain("attacker");
      expect(fetcher).toHaveBeenCalledTimes(1);
    }
  });

  it("bounds decoded manifests and rejects redirects without following their destination", async () => {
    configure();
    for (const upstream of [new Response("x".repeat(16 * 1024 + 1)), new Response("{}", { headers: { "content-length": "999999" } }), new Response("not-json"), new Response(null, { status: 302, headers: { location: "https://attacker.example" } })]) {
      const fetcher = vi.fn().mockResolvedValue(upstream);
      vi.stubGlobal("fetch", fetcher);
      const response = await latestCLIRelease();
      expect(response.status).toBe(502);
      expect(fetcher).toHaveBeenCalledTimes(1);
      expect(fetcher.mock.calls[0][1].redirect).toBe("manual");
    }
  });

  it("returns safe retryable errors for upstream outages and network failures", async () => {
    configure();
    for (const upstream of [vi.fn().mockResolvedValue(new Response("PRIVATE_PROVIDER_ERROR", { status: 500 })), vi.fn().mockRejectedValue(new Error("https://secret.example?token=PRIVATE_PROVIDER_ERROR"))]) {
      vi.stubGlobal("fetch", upstream);
      const response = await latestCLIRelease();
      expect(response.status).toBe(503);
      expect(await response.text()).not.toContain("PRIVATE_PROVIDER_ERROR");
      expect(response.headers.get("cache-control")).toBe("no-store");
    }
  });

  it("distinguishes an unpublished requested version from a missing configured latest release", async () => {
    configure();
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async () => new Response("PRIVATE_BLOB_BODY", { status: 404 })));
    const requested = await downloadCLIRelease("v9.9.9", "darwin", "arm64");
    expect(requested.status).toBe(404);
    expect(await requested.text()).not.toContain("PRIVATE_BLOB_BODY");
    const latest = await latestCLIRelease();
    expect(latest.status).toBe(503);
    expect(await latest.text()).not.toContain("PRIVATE_BLOB_BODY");
  });
});
