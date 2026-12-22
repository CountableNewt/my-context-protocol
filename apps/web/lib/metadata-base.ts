const DEFAULT_METADATA_BASE = "http://localhost:3000/";
const HAS_SCHEME_RE = /^[a-z][a-z\d+\-.]*:\/\//i;

export interface MetadataBaseEnv {
  NEXT_PUBLIC_APP_URL?: string | undefined;
  VERCEL_ENV?: string | undefined;
  VERCEL_PROJECT_PRODUCTION_URL?: string | undefined;
  VERCEL_URL?: string | undefined;
  [key: string]: string | undefined;
}

function normalizeUrl(raw: string, defaultHttps: boolean): URL {
  const trimmed = raw.trim();
  const withScheme =
    defaultHttps && !HAS_SCHEME_RE.test(trimmed) ? `https://${trimmed}` : trimmed;
  const normalized = withScheme.replace(/\/+$/, "");
  return new URL(`${normalized}/`);
}

/**
 * Resolve the canonical origin for Open Graph / Twitter `metadataBase`.
 *
 * Precedence:
 * 1. `NEXT_PUBLIC_APP_URL`
 * 2. `VERCEL_PROJECT_PRODUCTION_URL` when `VERCEL_ENV === "production"`
 * 3. `VERCEL_URL`
 * 4. `http://localhost:3000/`
 */
export function resolveMetadataBase(env: MetadataBaseEnv = process.env): URL {
  const appUrl = env.NEXT_PUBLIC_APP_URL?.trim();
  if (appUrl) {
    return normalizeUrl(appUrl, false);
  }

  if (env.VERCEL_ENV === "production") {
    const productionUrl = env.VERCEL_PROJECT_PRODUCTION_URL?.trim();
    if (productionUrl) {
      return normalizeUrl(productionUrl, true);
    }
  }

  const vercelUrl = env.VERCEL_URL?.trim();
  if (vercelUrl) {
    return normalizeUrl(vercelUrl, true);
  }

  return new URL(DEFAULT_METADATA_BASE);
}
