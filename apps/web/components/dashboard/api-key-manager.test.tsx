/** @vitest-environment jsdom */
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createApiKey, fetchApiKeys } from "@/lib/projects-api";
import { ApiKeyManager } from "./api-key-manager";

vi.mock("@/lib/projects-api", () => ({
  fetchApiKeys: vi.fn(),
  createApiKey: vi.fn(),
  updateApiKey: vi.fn(),
  revokeApiKey: vi.fn(),
}));

describe("ApiKeyManager created key dialog layout", () => {
  let host: HTMLDivElement;
  let root: Root;
  let client: QueryClient;

  beforeEach(() => {
    vi.mocked(fetchApiKeys).mockResolvedValue([]);
    vi.mocked(createApiKey).mockResolvedValue({
      id: "key-1",
      key: "mcp_8dcacbf49ea75a8438ba17770153639b415c83ee6b19a95e0c2776d13120d4e3",
      prefix: "mcp_8dca",
      name: "14\" MacBook Pro M5 Pro",
    });
    client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    host = document.createElement("div");
    document.body.appendChild(host);
    root = createRoot(host);
  });

  afterEach(async () => {
    await act(async () => root.unmount());
    client.clear();
    host.remove();
    vi.resetAllMocks();
  });

  it("widens the created key dialog and constrains grid children so the mcp.json snippet cannot overflow the dialog", async () => {
    await act(async () => {
      root.render(
        <QueryClientProvider client={client}>
          <ApiKeyManager
            projectId="project-1"
            mcpUrl="https://mcp.example.com/mcp"
            projectSlug="my-skills"
          />
        </QueryClientProvider>,
      );
    });

    await vi.waitFor(() => {
      const createButton = [...host.querySelectorAll("button")].find((button) =>
        button.textContent?.includes("Create API Key"),
      );
      expect(createButton).toBeTruthy();
    });

    const createButton = [...host.querySelectorAll("button")].find((button) =>
      button.textContent?.includes("Create API Key"),
    )!;
    await act(async () => {
      createButton.click();
    });

    const initialDialog = document.querySelector<HTMLElement>(
      '[data-slot="dialog-content"]',
    );
    expect(initialDialog).toBeTruthy();
    expect(initialDialog?.className).toContain("grid-cols-1");
    expect(initialDialog?.className).toContain(
      "sm:max-w-[min(42rem,calc(100vw-2rem))]",
    );

    const form = initialDialog?.querySelector("form");
    expect(form).toBeTruthy();
    await act(async () => {
      form!.dispatchEvent(
        new Event("submit", { bubbles: true, cancelable: true }),
      );
    });

    await vi.waitFor(() => {
      const dialog = document.querySelector<HTMLElement>(
        '[data-slot="dialog-content"]',
      );
      expect(dialog?.textContent).toContain("API Key Created");
      expect(dialog?.className).toContain("grid-cols-1");
      expect(dialog?.className).toContain(
        "sm:max-w-[min(56rem,calc(100vw-2rem))]",
      );
      expect(dialog?.className).not.toContain(
        "sm:max-w-[min(42rem,calc(100vw-2rem))]",
      );
    });

    const createdDialog = document.querySelector<HTMLElement>(
      '[data-slot="dialog-content"]',
    )!;
    const pre = createdDialog.querySelector("pre");
    expect(pre).toBeTruthy();
    expect(pre?.className).toContain("max-w-full");
    expect(pre?.className).toContain("overflow-auto");
    expect(pre?.textContent).toContain("Bearer mcp_8dcacbf49ea75a8438ba17770153639b415c83ee6b19a95e0c2776d13120d4e3");
  });
});
