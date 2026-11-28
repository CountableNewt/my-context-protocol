/** @vitest-environment jsdom */
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fetchCompiledSkills, fetchReleaseValidation } from "@/lib/projects-api";
import type { ValidationErrorEntry } from "@/lib/types";
import { ReleaseValidationDialog } from "./release-validation-dialog";

vi.mock("@/lib/projects-api", () => ({
  fetchCompiledSkills: vi.fn(),
  fetchReleaseValidation: vi.fn(),
}));

describe("ReleaseValidationDialog error messages", () => {
  let host: HTMLDivElement;
  let root: Root;
  let client: QueryClient;
  const navigate = vi.fn();

  beforeEach(() => {
    vi.mocked(fetchCompiledSkills).mockResolvedValue([]);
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

  async function renderError(entry: ValidationErrorEntry) {
    vi.mocked(fetchReleaseValidation).mockResolvedValue({ is_valid: false, errors: [entry] });
    await act(async () => {
      root.render(
        <QueryClientProvider client={client}>
          <ReleaseValidationDialog
            projectId="project-1"
            releaseId="release-1"
            releaseLabel="Release 1"
            open
            onOpenChange={vi.fn()}
            onNavigateToMcpEditor={navigate}
          />
        </QueryClientProvider>
      );
    });
    for (let attempt = 0; attempt < 100; attempt++) {
      const cell = document.querySelector<HTMLTableCellElement>("tbody tr td:last-child");
      if (cell) return cell;
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 10)); });
    }
    throw new Error("Validation error row did not render");
  }

  it("shows a readable release error separately from its working metadata action", async () => {
    const cell = await renderError({ path: "release", message: "validation_failed" });
    expect(cell.querySelector("p")?.textContent).toBe("Validation failed.");
    const button = cell.querySelector<HTMLButtonElement>("button");
    expect(button?.textContent).toBe("Open MCP Metadata — Skill body");
    await act(async () => button!.click());
    expect(navigate).toHaveBeenCalledWith({ skillId: null, field: "skill_body" });
  });

  it("preserves custom validation text and technical identifiers", async () => {
    const message = "custom_rule_failed: keep input_schema unchanged";
    const cell = await renderError({ path: "skills/example/SKILL.md", message });
    expect(cell.querySelector("p")?.textContent).toBe(message);
  });
});
