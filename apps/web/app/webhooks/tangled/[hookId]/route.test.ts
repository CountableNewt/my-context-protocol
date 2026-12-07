import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { POST } from "./route";

const { sendMock, queueOptions } = vi.hoisted(() => ({ sendMock: vi.fn(), queueOptions: [] as unknown[] }));
vi.mock("@vercel/queue", () => ({ QueueClient: class {
  constructor(options: unknown) { queueOptions.push(options); }
  send = sendMock;
} }));
const fetchMock = vi.fn<typeof fetch>();
const context = (hookId = "hook-123") => ({ params: Promise.resolve({ hookId }) });
const payload = '{ "ref": "refs/heads/main", "after": "abc" }\n';
const request = (body: BodyInit = payload, extra: Record<string, string> = {}) => new Request("https://preview.example/webhooks/tangled/hook-123", {
  method: "POST", body,
  headers: {
    "x-tangled-signature-256": "sha256=exact-signature",
    "x-tangled-event": "push",
    "x-tangled-repo": "did:plc:repo/self",
    "x-tangled-hook-id": "12",
    "x-tangled-delivery": "delivery-123",
    authorization: "Bearer attacker",
    cookie: "owner-session=secret",
    ...extra,
  },
});

beforeEach(() => {
  vi.stubEnv("VERCEL_SERVICE_MODE", "1");
  vi.stubEnv("SYNC_SERVICE_URL", "https://sync.internal");
  vi.stubEnv("INTERNAL_SERVICE_TOKEN", "internal-token-that-is-at-least-32-characters");
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  sendMock.mockReset();
  sendMock.mockResolvedValue({ messageId: "message" });
});
afterEach(() => { vi.unstubAllEnvs(); vi.unstubAllGlobals(); });

describe("Tangled webhook durable dispatch", () => {
  it("preserves signed bytes and headers, then acknowledges only after durable publish", async () => {
    fetchMock.mockResolvedValue(Response.json({ event_id: "event-123" }, { status: 202 }));
    let finishPublish!: () => void;
    sendMock.mockReturnValue(new Promise<void>((resolve) => { finishPublish = resolve; }));
    let replied = false;
    const responsePromise = POST(request(), context()).then((response) => { replied = true; return response; });
    await vi.waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1));
    expect(replied).toBe(false);
    const [url, options] = fetchMock.mock.calls[0];
    expect(url).toBe("https://sync.internal/internal/tangled-hooks/accept/hook-123");
    expect(new TextDecoder().decode(options?.body as Uint8Array)).toBe(payload);
    const headers = new Headers(options?.headers);
    expect(headers.get("x-tangled-signature-256")).toBe("sha256=exact-signature");
    expect(headers.get("x-tangled-event")).toBe("push");
    expect(headers.get("x-tangled-repo")).toBe("did:plc:repo/self");
    expect(headers.get("x-tangled-hook-id")).toBe("12");
    expect(headers.get("x-tangled-delivery")).toBe("delivery-123");
    expect(headers.get("authorization")).toBe("Bearer internal-token-that-is-at-least-32-characters");
    expect(headers.has("cookie")).toBe(false);
    expect(options?.redirect).toBe("manual");
    expect(sendMock).toHaveBeenCalledWith("tangled-repository-sync", { event_id: "event-123" }, {
      retentionSeconds: 86400, idempotencyKey: "event-123",
    });
    expect(queueOptions).toEqual([{ region: "iad1" }]);
    finishPublish();
    const response = await responsePromise;
    expect(response.status).toBe(202);
    expect(await response.json()).toEqual({ accepted: true });
    expect(response.headers.get("cache-control")).toBe("no-store");
  });

  it("returns retryable failure for uncertain queue publication without leaking its error", async () => {
    fetchMock.mockResolvedValue(Response.json({ event_id: "event-123" }));
    sendMock.mockRejectedValue(new Error("private-token https://private.internal"));
    const response = await POST(request(), context());
    expect(response.status).toBe(503);
    expect(await response.text()).not.toContain("private-token");
  });

  it("does not dispatch rejected signatures or ignored branches", async () => {
    fetchMock.mockResolvedValue(new Response("private provider context", { status: 401 }));
    const rejected = await POST(request(), context());
    expect(rejected.status).toBe(401);
    expect(await rejected.text()).not.toContain("private");
    expect(sendMock).not.toHaveBeenCalled();
    fetchMock.mockResolvedValue(Response.json({ ignored: true }));
    expect((await POST(request(), context())).status).toBe(200);
    expect(sendMock).not.toHaveBeenCalled();
  });

  it.each([408, 409, 429, 503])("asks the spindle to retry transient accept status %d", async (status) => {
    fetchMock.mockResolvedValue(new Response(null, { status }));
    expect((await POST(request(), context())).status).toBe(503);
    expect(sendMock).not.toHaveBeenCalled();
  });

  it("treats an oversized internal receipt as retryable server failure", async () => {
    fetchMock.mockResolvedValue(new Response("x".repeat(16 * 1024 + 1)));
    expect((await POST(request(), context())).status).toBe(503);
    expect(sendMock).not.toHaveBeenCalled();
  });

  it("bounds actual streamed bytes even when content length is absent or misleading", async () => {
    const body = new Uint8Array(1024 * 1024 + 1);
    expect((await POST(request(body, { "content-length": "1" }), context())).status).toBe(413);
    expect(fetchMock).not.toHaveBeenCalled();
    expect(sendMock).not.toHaveBeenCalled();
  });

  it("fails closed for missing binding, missing signature, malformed receipt and redirects", async () => {
    expect((await POST(request(payload, { "x-tangled-signature-256": "" }), context())).status).toBe(401);
    vi.stubEnv("SYNC_SERVICE_URL", "");
    vi.stubEnv("BACKEND_URL", "https://production.example");
    expect((await POST(request(), context())).status).toBe(503);
    expect(fetchMock).not.toHaveBeenCalled();
    vi.stubEnv("SYNC_SERVICE_URL", "https://sync.internal");
    fetchMock.mockResolvedValue(Response.json({ event_id: "../other" }));
    expect((await POST(request(), context())).status).toBe(503);
    fetchMock.mockResolvedValue(new Response(null, { status: 302, headers: { location: "https://attacker.example" } }));
    expect((await POST(request(), context())).status).toBe(503);
    expect(sendMock).not.toHaveBeenCalled();
  });
});
