import { QueueClient } from "@vercel/queue";
import { getBackendOrigin } from "@/lib/backend-origin";

export const TANGLED_SYNC_TOPIC = "tangled-repository-sync";
// Producers and consumers share one explicit region, including during builds.
export const tangledSyncQueue = new QueueClient({ region: "iad1" });
const opaqueId = /^[A-Za-z0-9_-]{1,128}$/;

export function isTangledEventId(value: unknown): value is string {
  return typeof value === "string" && opaqueId.test(value);
}

export function internalSyncHeaders(): Headers {
  const token = process.env.INTERNAL_SERVICE_TOKEN;
  if (!token || token.length < 32) throw new Error("Internal sync authorization is unavailable");
  return new Headers({ authorization: `Bearer ${token}`, "content-type": "application/json" });
}

export async function enqueueTangledSync(eventId: string): Promise<void> {
  if (!isTangledEventId(eventId)) throw new Error("Invalid Tangled event receipt");
  await tangledSyncQueue.send(TANGLED_SYNC_TOPIC, { event_id: eventId }, {
    retentionSeconds: 86400,
    idempotencyKey: eventId,
  });
}

class InvalidTangledQueueMessage extends Error {}
class TangledSyncPending extends Error {}

/** Queue messages contain only a private receipt ID, never provider bodies or credentials. */
export async function processTangledSyncMessage(message: unknown): Promise<void> {
  if (!message || typeof message !== "object" || !("event_id" in message) ||
      !isTangledEventId(message.event_id) || Object.keys(message).length !== 1) {
    throw new InvalidTangledQueueMessage("Invalid Tangled queue receipt");
  }
  const response = await fetch(`${getBackendOrigin("sync")}/internal/tangled-hooks/process/${encodeURIComponent(message.event_id)}`, {
    method: "POST",
    headers: internalSyncHeaders(),
    redirect: "manual",
    cache: "no-store",
    signal: AbortSignal.timeout(85_000),
  });
  if (response.status === 202) {
    await response.body?.cancel();
    throw new TangledSyncPending("Tangled publication is pending");
  }
  if (response.status !== 200) {
    await response.body?.cancel();
    throw new Error("Tangled sync request did not complete");
  }
  const body: unknown = await readTangledJSON(response);
  if (body && typeof body === "object" && "status" in body &&
      ["ready", "failed", "ignored"].includes(String(body.status))) return;
  if (body && typeof body === "object" && "ignored" in body && body.ignored === true) return;
  throw new Error("Tangled sync returned an unrecognized result");
}

export function tangledSyncRetry(error: unknown, metadata: { deliveryCount: number }) {
  if (error instanceof InvalidTangledQueueMessage) return { acknowledge: true as const };
  if (error instanceof TangledSyncPending) return { afterSeconds: 5 };
  // Recoverable failures keep retrying until queue expiry; daily reconciliation is
  // the fallback. A delivery-count cutoff must not silently discard pending work.
  return { afterSeconds: Math.min(300, 5 * 2 ** Math.min(metadata.deliveryCount, 6)) };
}

export async function readTangledJSON(response: Response): Promise<unknown> {
  const bytes = await readBoundedBody(response.body, 16 * 1024);
  return JSON.parse(new TextDecoder().decode(bytes));
}

export class TangledBodyTooLarge extends Error {}

export async function readBoundedBody(body: ReadableStream<Uint8Array> | null, limit: number): Promise<Uint8Array> {
  if (!body) return new Uint8Array();
  const reader = body.getReader();
  const chunks: Uint8Array[] = [];
  let size = 0;
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      size += value.byteLength;
      if (size > limit) {
        await reader.cancel();
        throw new TangledBodyTooLarge("Tangled body exceeds the size limit");
      }
      chunks.push(value);
    }
  } finally {
    reader.releaseLock();
  }
  const bytes = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) { bytes.set(chunk, offset); offset += chunk.byteLength; }
  return bytes;
}
