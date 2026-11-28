import { getBackendOrigin } from "@/lib/backend-origin";
import { enqueueTangledSync, internalSyncHeaders, isTangledEventId, readBoundedBody, readTangledJSON, TangledBodyTooLarge } from "@/lib/tangled-sync-queue";

export const runtime = "nodejs";
export const maxDuration = 30;
const maxBodyBytes = 1024 * 1024;
const signedHeaders = ["x-tangled-signature-256", "x-tangled-event", "x-tangled-repo", "x-tangled-hook-id", "x-tangled-delivery"];
const reply = (status: number, body: object) => Response.json(body, { status, headers: { "cache-control": "no-store" } });

/** Acknowledge only after both the private receipt and durable queue publish exist. */
export async function POST(request: Request, context: { params: Promise<{ hookId: string }> }) {
  const { hookId } = await context.params;
  if (!isTangledEventId(hookId)) return reply(404, { error: "Not found" });
  if (!request.headers.get("x-tangled-signature-256")) return reply(401, { error: "Invalid webhook signature" });
  const contentLength = request.headers.get("content-length");
  if (contentLength && Number(contentLength) > maxBodyBytes) return reply(413, { error: "Webhook body is too large" });
  let body: Uint8Array;
  try {
    body = await readBoundedBody(request.body, maxBodyBytes);
  } catch (error) {
    if (error instanceof TangledBodyTooLarge) return reply(413, { error: "Webhook body is too large" });
    return reply(503, { error: "Webhook delivery is temporarily unavailable" });
  }
  try {
    const headers = internalSyncHeaders();
    for (const name of signedHeaders) {
      const value = request.headers.get(name);
      if (value !== null) headers.set(name, value);
    }
    const response = await fetch(`${getBackendOrigin("sync")}/internal/tangled-hooks/accept/${encodeURIComponent(hookId)}`, {
      method: "POST",
      headers,
      body: body as BodyInit,
      redirect: "manual",
      cache: "no-store",
      signal: AbortSignal.any([request.signal, AbortSignal.timeout(20_000)]),
    });
    if ([400, 401, 403, 404, 413].includes(response.status)) {
      await response.body?.cancel();
      return reply(response.status, { error: response.status === 401 ? "Invalid webhook signature" : "Webhook was rejected" });
    }
    if (!response.ok) {
      await response.body?.cancel();
      return reply(503, { error: "Webhook delivery is temporarily unavailable" });
    }
    const accepted = await readTangledJSON(response);
    if (accepted && typeof accepted === "object" && "ignored" in accepted && accepted.ignored === true) {
      return reply(200, { ignored: true });
    }
    if (!accepted || typeof accepted !== "object" || !("event_id" in accepted) || !isTangledEventId(accepted.event_id)) {
      return reply(503, { error: "Webhook delivery is temporarily unavailable" });
    }
    await enqueueTangledSync(accepted.event_id);
    return reply(202, { accepted: true });
  } catch {
    return reply(503, { error: "Webhook delivery is temporarily unavailable" });
  }
}
