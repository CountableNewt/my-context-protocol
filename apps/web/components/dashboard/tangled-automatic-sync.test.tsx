/** @vitest-environment jsdom */
import { act, StrictMode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { TangledAutomaticSync, tangledWebhookAuthorizationKey } from "./tangled-automatic-sync";
import { ensureTangledWebhook, fetchTangledWebhookStatus, type TangledWebhookStatus } from "@/lib/projects-api";
import { getCurrentUser, linkATProto } from "@/lib/auth";

const { router } = vi.hoisted(() => ({ router: { replace: vi.fn() } }));
vi.mock("next/navigation", () => ({ useRouter: () => router }));
vi.mock("@/lib/projects-api", () => ({ fetchTangledWebhookStatus: vi.fn(), ensureTangledWebhook: vi.fn() }));
vi.mock("@/lib/auth", () => ({ getCurrentUser: vi.fn(), linkATProto: vi.fn() }));

let host: HTMLDivElement, root: Root, client: QueryClient;
const registered: TangledWebhookStatus = { project_id: "project", enabled: true, registration_state: "registered" };
beforeEach(() => {
  window.history.replaceState({}, "", "/projects/project?tab=repo");
  sessionStorage.clear();
  host = document.createElement("div"); document.body.appendChild(host); root = createRoot(host);
  client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  vi.mocked(fetchTangledWebhookStatus).mockResolvedValue(registered);
  vi.mocked(ensureTangledWebhook).mockResolvedValue(registered);
  vi.mocked(getCurrentUser).mockResolvedValue({ id: "account", atproto_handle: "owner.example", atproto_did: "did:plc:owner" } as Awaited<ReturnType<typeof getCurrentUser>>);
});
afterEach(async () => {
  await act(async () => root.unmount()); host.remove(); client.clear(); sessionStorage.clear(); vi.resetAllMocks();
});
async function settle(check: () => void) {
  let last: unknown;
  for (let i = 0; i < 100; i++) {
    try { check(); return; } catch (error) { last = error; }
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 10)); });
  }
  throw last;
}
async function render() {
  await act(async () => root.render(<StrictMode><QueryClientProvider client={client}><TangledAutomaticSync projectId="project" repoOwner="did:plc:owner" repoName="skills" /></QueryClientProvider></StrictMode>));
}
async function click(label: string) {
  await settle(() => expect([...host.querySelectorAll("button")].some((button) => button.textContent === label && !button.disabled)).toBe(true));
  await act(async () => [...host.querySelectorAll("button")].find((button) => button.textContent === label)!.click());
}

describe("Tangled automatic sync", () => {
  it("shows automatic push sync only after confirmed remote registration and never renders signing material", async () => {
    vi.mocked(fetchTangledWebhookStatus).mockResolvedValue({ ...registered, secret: "signing-secret-never-render", registration_error: "private-provider-response" } as TangledWebhookStatus);
    await render();
    await settle(() => expect(host.textContent).toContain("Change detection: Push Webhook"));
    expect(host.textContent).not.toContain("signing-secret");
    expect(host.textContent).not.toContain("private-provider");
    expect(host.textContent).not.toContain("Copy");
    expect(ensureTangledWebhook).not.toHaveBeenCalled();
    expect(getCurrentUser).not.toHaveBeenCalled();
  });

  it("uses the linked identity and exact project return path for authorization", async () => {
    vi.mocked(fetchTangledWebhookStatus).mockResolvedValue({ ...registered, registration_state: "authorization_required" });
    vi.mocked(linkATProto).mockRejectedValue(new Error("private authorization cause"));
    await render();
    await click("Authorize Automatic Sync");
    await settle(() => expect(linkATProto).toHaveBeenCalledWith("owner.example", "/projects/project?tab=repo&enable_tangled_webhook=1"));
    expect(host.textContent).toContain("Your repository is already connected");
    expect(host.textContent).not.toContain("private authorization cause");
    expect(ensureTangledWebhook).not.toHaveBeenCalled();
    expect(sessionStorage.getItem(tangledWebhookAuthorizationKey("project"))).toBeNull();
  });

  it("resumes setup once after authorized OAuth return and clears its marker through the router", async () => {
    window.history.replaceState({}, "", "/projects/project?tab=repo&enable_tangled_webhook=1#connection");
    sessionStorage.setItem(tangledWebhookAuthorizationKey("project"), "pending");
    await render();
    await settle(() => expect(ensureTangledWebhook).toHaveBeenCalledTimes(1));
    expect(ensureTangledWebhook).toHaveBeenCalledWith("project");
    expect(sessionStorage.getItem(tangledWebhookAuthorizationKey("project"))).toBeNull();
    expect(router.replace).toHaveBeenCalledWith("/projects/project?tab=repo#connection", { scroll: false });
    await settle(() => expect(host.textContent).toContain("Change detection: Push Webhook"));
  });

  it("does not turn an arbitrary query marker into an automatic registration mutation", async () => {
    window.history.replaceState({}, "", "/projects/project?enable_tangled_webhook=1");
    await render();
    await settle(() => expect(router.replace).toHaveBeenCalled());
    expect(ensureTangledWebhook).not.toHaveBeenCalled();
  });

  it("finishes an initiating browser's pending canonical connection once it appears unregistered", async () => {
    sessionStorage.setItem("tangled-auto-setup:project", "pending");
    // A previous connection's cached status must not consume the new intent
    // before this mount's canonical read completes.
    client.setQueryData(["tangled-webhook", "project"], registered);
    vi.mocked(fetchTangledWebhookStatus).mockResolvedValue({ ...registered, registration_state: "unregistered" });
    await render();
    await settle(() => expect(ensureTangledWebhook).toHaveBeenCalledTimes(1));
    expect(sessionStorage.getItem("tangled-auto-setup:project")).toBeNull();
    await settle(() => expect(host.textContent).toContain("Change detection: Push Webhook"));
  });

  it("does not register an existing project without a creation or authorization intent", async () => {
    vi.mocked(fetchTangledWebhookStatus).mockResolvedValue({ ...registered, registration_state: "unregistered" });
    await render();
    await settle(() => expect(host.textContent).toContain("Enable Automatic Sync"));
    expect(ensureTangledWebhook).not.toHaveBeenCalled();
  });

  it.each(["registered", "authorization_required", "spindle_required", "failed"] as const)("clears creation intent without reposting setup for %s", async (registration_state) => {
    sessionStorage.setItem("tangled-auto-setup:project", "pending");
    vi.mocked(fetchTangledWebhookStatus).mockResolvedValue({ ...registered, registration_state });
    await render();
    await settle(() => expect(sessionStorage.getItem("tangled-auto-setup:project")).toBeNull());
    expect(ensureTangledWebhook).not.toHaveBeenCalled();
  });

  it("retries failed registration while retaining the repository and without reconnecting", async () => {
    vi.mocked(fetchTangledWebhookStatus).mockResolvedValue({ ...registered, registration_state: "failed" });
    await render();
    await click("Retry Automatic Sync");
    await settle(() => expect(ensureTangledWebhook).toHaveBeenCalledWith("project"));
    await settle(() => expect(host.textContent).toContain("Change detection: Push Webhook"));
  });

  it("offers trusted repository settings when a spindle is required", async () => {
    vi.mocked(fetchTangledWebhookStatus).mockResolvedValue({ ...registered, registration_state: "spindle_required" });
    await render();
    await settle(() => expect(host.textContent).toContain("Choose a spindle in Tangled"));
    expect(host.querySelector("a")?.getAttribute("href")).toBe("https://tangled.org/did%3Aplc%3Aowner/skills/settings");
    expect(host.textContent).not.toContain("Push Webhook");
    expect(host.textContent).not.toContain("secret");
  });

  it.each(["unregistered", "disabled"] as const)("allows enabling a %s connection", async (registration_state) => {
    vi.mocked(fetchTangledWebhookStatus).mockResolvedValue({ ...registered, enabled: false, registration_state });
    await render();
    await click("Enable Automatic Sync");
    await settle(() => expect(ensureTangledWebhook).toHaveBeenCalledTimes(1));
  });
});
