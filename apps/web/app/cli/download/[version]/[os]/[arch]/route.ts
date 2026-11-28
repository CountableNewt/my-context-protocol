import { downloadCLIRelease } from "@/lib/cli-releases";

export const dynamic = "force-dynamic";

export async function GET(_request: Request, context: { params: Promise<{ version: string; os: string; arch: string }> }) {
  const { version, os, arch } = await context.params;
  return downloadCLIRelease(version, os, arch);
}
