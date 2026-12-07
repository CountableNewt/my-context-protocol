import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { processTangledSyncMessage, tangledSyncRetry } from "./tangled-sync-queue";

vi.mock("@vercel/queue", () => ({ QueueClient: class { send = vi.fn(); } }));
const fetchMock = vi.fn<typeof fetch>();
beforeEach(() => {
  vi.stubEnv("VERCEL_SERVICE_MODE", "1");
  vi.stubEnv("SYNC_SERVICE_URL", "https://sync.internal");
  vi.stubEnv("INTERNAL_SERVICE_TOKEN", "internal-token-that-is-at-least-32-characters");
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
});
afterEach(() => { vi.unstubAllEnvs(); vi.unstubAllGlobals(); });

describe("Tangled sync queue consumer", () => {
  it.each(["ready", "failed", "ignored"])("acknowledges durable terminal status %s", async (status) => {
    fetchMock.mockResolvedValue(Response.json({ status }));
    await expect(processTangledSyncMessage({ event_id: "event-123" })).resolves.toBeUndefined();
    const [url, options] = fetchMock.mock.calls[0];
    expect(url).toBe("https://sync.internal/internal/tangled-hooks/process/event-123");
    expect(options?.method).toBe("POST");
    expect(new Headers(options?.headers).get("authorization")).toBe("Bearer internal-token-that-is-at-least-32-characters");
    expect(options?.redirect).toBe("manual");
    expect(options?.signal).toBeDefined();
  });

  it("retries publication continuation promptly without acknowledging a partial sync", async () => {
    fetchMock.mockResolvedValue(Response.json({ status: "publishing" }, { status: 202 }));
    const error = await processTangledSyncMessage({ event_id: "event-123" }).catch((error: unknown) => error);
    expect(error).toBeInstanceOf(Error);
    expect(tangledSyncRetry(error, { deliveryCount: 100 })).toEqual({ afterSeconds: 5 });
  });

  it.each([409, 500, 503, 302, 404])("retries internal status %d without exposing response bodies", async (status) => {
    fetchMock.mockResolvedValue(new Response("private-provider-token", { status }));
    const error = await processTangledSyncMessage({ event_id: "event-123" }).catch((error: unknown) => error);
    expect(error).toBeInstanceOf(Error);
    expect(String(error)).not.toContain("private-provider-token");
    expect(tangledSyncRetry(error, { deliveryCount: 100 })).toEqual({ afterSeconds: 300 });
  });

  it("acknowledges only malformed queue messages without invoking backend", async () => {
    for (const message of [null, {}, { event_id: "../other" }, { event_id: "event", token: "secret" }]) {
      const error = await processTangledSyncMessage(message).catch((error: unknown) => error);
      expect(tangledSyncRetry(error, { deliveryCount: 1 })).toEqual({ acknowledge: true });
    }
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("does not acknowledge malformed successful responses or missing branch bindings", async () => {
    fetchMock.mockResolvedValue(Response.json({ status: "running" }));
    await expect(processTangledSyncMessage({ event_id: "event" })).rejects.toThrow("unrecognized");
    vi.stubEnv("SYNC_SERVICE_URL", "");
    fetchMock.mockReset();
    await expect(processTangledSyncMessage({ event_id: "event" })).rejects.toThrow("Missing sync service binding");
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
