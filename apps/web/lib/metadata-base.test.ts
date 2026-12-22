import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { resolveMetadataBase } from "./metadata-base";

beforeEach(() => {
  vi.stubEnv("NEXT_PUBLIC_APP_URL", undefined);
  vi.stubEnv("VERCEL_ENV", undefined);
  vi.stubEnv("VERCEL_PROJECT_PRODUCTION_URL", undefined);
  vi.stubEnv("VERCEL_URL", undefined);
});

afterEach(() => {
  vi.unstubAllEnvs();
});

describe("resolveMetadataBase", () => {
  it("prefers NEXT_PUBLIC_APP_URL over Vercel environment variables", () => {
    vi.stubEnv("NEXT_PUBLIC_APP_URL", "https://custom.example.com");
    vi.stubEnv("VERCEL_ENV", "production");
    vi.stubEnv("VERCEL_PROJECT_PRODUCTION_URL", "mycontextprotocol.dev");
    vi.stubEnv("VERCEL_URL", "my-context-protocol-abc.vercel.app");

    expect(resolveMetadataBase().toString()).toBe("https://custom.example.com/");
  });

  it("trims whitespace and normalizes trailing slashes on NEXT_PUBLIC_APP_URL", () => {
    vi.stubEnv("NEXT_PUBLIC_APP_URL", "  https://mycontextprotocol.dev///  ");
    expect(resolveMetadataBase().toString()).toBe("https://mycontextprotocol.dev/");

    vi.stubEnv("NEXT_PUBLIC_APP_URL", "http://localhost:4000/");
    expect(resolveMetadataBase().toString()).toBe("http://localhost:4000/");
  });

  it("uses VERCEL_PROJECT_PRODUCTION_URL in production when NEXT_PUBLIC_APP_URL is unset or blank", () => {
    vi.stubEnv("NEXT_PUBLIC_APP_URL", "   ");
    vi.stubEnv("VERCEL_ENV", "production");
    vi.stubEnv("VERCEL_PROJECT_PRODUCTION_URL", "mycontextprotocol.dev");
    vi.stubEnv("VERCEL_URL", "my-context-protocol-1w2pb8fqm.vercel.app");

    expect(resolveMetadataBase().toString()).toBe("https://mycontextprotocol.dev/");
  });

  it("preserves explicit schemes and normalizes trailing slashes on VERCEL_PROJECT_PRODUCTION_URL", () => {
    vi.stubEnv("VERCEL_ENV", "production");
    vi.stubEnv("VERCEL_PROJECT_PRODUCTION_URL", "  https://mycontextprotocol.dev//  ");
    expect(resolveMetadataBase().toString()).toBe("https://mycontextprotocol.dev/");

    vi.stubEnv("VERCEL_PROJECT_PRODUCTION_URL", "http://staging.example.com/");
    expect(resolveMetadataBase().toString()).toBe("http://staging.example.com/");

    vi.stubEnv("VERCEL_PROJECT_PRODUCTION_URL", "mycontextprotocol.dev/");
    expect(resolveMetadataBase().toString()).toBe("https://mycontextprotocol.dev/");
  });

  it("ignores VERCEL_PROJECT_PRODUCTION_URL on preview and development deployments", () => {
    vi.stubEnv("VERCEL_ENV", "preview");
    vi.stubEnv("VERCEL_PROJECT_PRODUCTION_URL", "mycontextprotocol.dev");
    vi.stubEnv("VERCEL_URL", "my-context-protocol-git-branch.vercel.app");

    expect(resolveMetadataBase().toString()).toBe(
      "https://my-context-protocol-git-branch.vercel.app/",
    );

    vi.stubEnv("VERCEL_ENV", "development");
    expect(resolveMetadataBase().toString()).toBe(
      "https://my-context-protocol-git-branch.vercel.app/",
    );

    vi.stubEnv("VERCEL_ENV", undefined);
    expect(resolveMetadataBase().toString()).toBe(
      "https://my-context-protocol-git-branch.vercel.app/",
    );
  });

  it("falls back to VERCEL_URL in production if VERCEL_PROJECT_PRODUCTION_URL is missing or blank", () => {
    vi.stubEnv("VERCEL_ENV", "production");
    vi.stubEnv("VERCEL_PROJECT_PRODUCTION_URL", "   ");
    vi.stubEnv("VERCEL_URL", "my-context-protocol-abc.vercel.app");

    expect(resolveMetadataBase().toString()).toBe(
      "https://my-context-protocol-abc.vercel.app/",
    );
  });

  it("normalizes VERCEL_URL with or without scheme and trailing slashes", () => {
    vi.stubEnv("VERCEL_URL", "  my-context-protocol-abc.vercel.app///  ");
    expect(resolveMetadataBase().toString()).toBe(
      "https://my-context-protocol-abc.vercel.app/",
    );

    vi.stubEnv("VERCEL_URL", "https://my-context-protocol-abc.vercel.app/");
    expect(resolveMetadataBase().toString()).toBe(
      "https://my-context-protocol-abc.vercel.app/",
    );

    vi.stubEnv("VERCEL_URL", "http://preview.local:3000");
    expect(resolveMetadataBase().toString()).toBe("http://preview.local:3000/");
  });

  it("falls back to http://localhost:3000/ when no environment variables are set", () => {
    expect(resolveMetadataBase().toString()).toBe("http://localhost:3000/");
  });

  it("falls back to http://localhost:3000/ on preview when VERCEL_URL is unset even if VERCEL_PROJECT_PRODUCTION_URL is set", () => {
    vi.stubEnv("VERCEL_ENV", "preview");
    vi.stubEnv("VERCEL_PROJECT_PRODUCTION_URL", "mycontextprotocol.dev");

    expect(resolveMetadataBase().toString()).toBe("http://localhost:3000/");
  });

  it("accepts an explicit env object without reading process.env", () => {
    vi.stubEnv("NEXT_PUBLIC_APP_URL", "https://ignored.example.com");

    const url = resolveMetadataBase({
      VERCEL_ENV: "production",
      VERCEL_PROJECT_PRODUCTION_URL: "mycontextprotocol.dev",
      VERCEL_URL: "deployment.vercel.app",
    });

    expect(url.toString()).toBe("https://mycontextprotocol.dev/");
  });
});
