/** @vitest-environment jsdom */
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, expect, it, vi } from "vitest";
import { ApiError } from "@/lib/api";
import { fetchProject, fetchProjectDashboardSummary } from "@/lib/projects-api";
import { ProjectDetailPageClient } from "./project-detail-page-client";

const replaceMock = vi.hoisted(() => vi.fn());

vi.mock("next/navigation", () => ({
  useRouter: () => ({ replace: replaceMock }),
  useSearchParams: () => new URLSearchParams(window.location.search),
}));
vi.mock("@/contexts/auth-context", () => ({
  useAuth: () => ({ user: { plan: "free" } }),
}));
vi.mock("@/lib/projects-api", () => ({
  fetchProject: vi.fn(),
  fetchProjectDashboardSummary: vi.fn(),
  fetchRepoConnection: vi.fn().mockResolvedValue(null),
  fetchUserGithubRepos: vi.fn().mockResolvedValue([]),
  connectRepo: vi.fn(),
  triggerSync: vi.fn(),
}));
vi.mock("@/components/dashboard/project-name-header", () => ({
  ProjectNameHeader: () => null,
}));
vi.mock("@/components/dashboard/release-table", () => ({
  ReleaseTable: () => <div data-testid="release-table" />,
}));
vi.mock("@/components/dashboard/api-key-manager", () => ({
  ApiKeyManager: () => <div data-testid="api-key-manager" />,
}));
vi.mock("@/components/dashboard/request-logs-table", () => ({
  RequestLogsTable: () => <div data-testid="request-logs-table" />,
}));
vi.mock("@/components/dashboard/custom-domain-section", () => ({
  CustomDomainSection: () => <div data-testid="custom-domain-section" />,
}));
vi.mock("@/components/dashboard/mcp-catalog-section", () => ({
  McpCatalogSection: ({ view }: { view?: string }) => (
    <div data-testid={`mcp-catalog-section-${view ?? "catalog"}`} />
  ),
}));
vi.mock("@/components/dashboard/project-overview-metrics", () => ({
  ProjectOverviewMetrics: () => <div data-testid="project-overview-metrics" />,
}));
vi.mock("@/components/dashboard/skill-runtime-section", () => ({
  SkillRuntimeSection: () => null,
}));
vi.mock("@/components/dashboard/skill-usage-section", () => ({
  SkillUsageSection: () => null,
}));

const baseProject = {
  id: "project-1",
  account_id: "acct-1",
  name: "Skills",
  slug: "skills",
  subdomain: "skills",
  created_at: "2026-01-01T00:00:00Z",
  repo_connection: {
    provider: "github",
    repo_owner: "acme",
    repo_name: "skills",
    default_branch: "main",
  },
  custom_domain: "mcp.acme.dev",
  custom_domain_verified_at: "2026-01-02T00:00:00Z",
  mcp_oauth_enabled: true,
};

const baseSummary = {
  project_id: "project-1",
  total_requests: 120,
  requests_last_24h: 14,
  requests_last_7d: 64,
  success_rate_last_7d: 0.984,
  metrics_sample_size_last_7d: 64,
  avg_latency_ms_last_7d: 42,
  p95_latency_ms_last_7d: 110,
  method_breakdown_last_7d: [],
  active_release_id: "rel-1",
  active_commit_sha: "abcdef1234567890",
  active_release_status: "ready",
  active_tools: 3,
  active_resources: 2,
  active_prompts: 1,
  capability_usage_last_7d: [],
};

beforeEach(() => {
  replaceMock.mockReset();
  vi.mocked(fetchProject).mockResolvedValue(baseProject);
  vi.mocked(fetchProjectDashboardSummary).mockResolvedValue(baseSummary);
});

it("mounts the repository picker on an installation callback without a tab or pending selection", async () => {
  window.history.replaceState(
    {},
    "",
    "/projects/project-1?github_app_installed=1",
  );
  sessionStorage.clear();
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  client.setQueryData(["github-repos"], []);
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  try {
    await act(async () => {
      root.render(
        <QueryClientProvider client={client}>
          <ProjectDetailPageClient projectId="project-1" />
        </QueryClientProvider>,
      );
    });
    await vi.waitFor(async () => {
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 10));
      });
      expect(host.textContent).toContain(
        "No repositories are accessible to MyContextProtocol yet.",
      );
    });
    expect(host.querySelector("a")?.textContent).toBe(
      "Configure GitHub Access",
    );
    expect(window.location.search).toBe("?tab=repo");
    expect(
      host.querySelector('[role="tab"][aria-selected="true"]')?.textContent,
    ).toBe("Repo");
  } finally {
    await act(async () => root.unmount());
    host.remove();
    client.clear();
  }
});

it("keeps record verification available when a canonical audit blocks normal project reads", async () => {
  vi.mocked(fetchProject).mockRejectedValueOnce(
    new ApiError("Unavailable", 503, {
      reason: "Canonical records are missing or invalid",
    }),
  );
  window.history.replaceState({}, "", "/projects/project-broken");
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  try {
    await act(async () =>
      root.render(
        <QueryClientProvider client={client}>
          <ProjectDetailPageClient projectId="project-broken" />
        </QueryClientProvider>,
      ),
    );
    await vi.waitFor(async () => {
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 10));
      });
      expect(host.textContent).toContain("Failed to load project.");
      expect(
        [...host.querySelectorAll("button")].some(
          (button) => button.textContent === "Verify records",
        ),
      ).toBe(true);
    });
  } finally {
    await act(async () => root.unmount());
    host.remove();
    client.clear();
  }
});

it("renders the focused 9-tab layout with compact Overview status chips and clean MCP URL fallback", async () => {
  window.history.replaceState({}, "", "/projects/project-1");
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const host = document.createElement("div");
  document.body.appendChild(host);
  const root = createRoot(host);
  try {
    await act(async () => {
      root.render(
        <QueryClientProvider client={client}>
          <ProjectDetailPageClient projectId="project-1" />
        </QueryClientProvider>,
      );
    });
    await vi.waitFor(async () => {
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 10));
      });
      expect(host.textContent).toContain("abcdef1");
    });

    const tabs = [...host.querySelectorAll('[role="tab"]')].map(
      (el) => el.textContent,
    );
    expect(tabs).toEqual([
      "Overview",
      "Catalog",
      "Connect",
      "Repo",
      "Releases",
      "Runtime",
      "API Keys",
      "Logs",
      "Settings",
    ]);

    expect(host.textContent).toContain("Repository");
    expect(host.textContent).toContain("acme/skills");
    expect(host.textContent).toContain("Active release");
    expect(host.textContent).toContain("6 capabilities");
    expect(host.textContent).toContain("Domain & auth");
    expect(host.textContent).toContain("mcp.acme.dev");
    expect(host.textContent).toContain("MCP OAuth");
    expect(host.textContent).not.toContain("SAAS_MCP_BASE_DOMAIN");
    expect(
      host.querySelector('[data-testid="project-overview-metrics"]'),
    ).not.toBeNull();
    expect(
      host.querySelector('[data-testid="custom-domain-section"]'),
    ).toBeNull();
    expect(
      host.querySelector('[data-testid="mcp-catalog-section-catalog"]'),
    ).toBeNull();
  } finally {
    await act(async () => root.unmount());
    host.remove();
    client.clear();
  }
});

it("mounts Catalog, Connect, and Settings tabs cleanly from the URL query parameter", async () => {
  const cases: Array<{ tab: string; testId: string; extraText?: string }> = [
    { tab: "catalog", testId: "mcp-catalog-section-catalog" },
    { tab: "connect", testId: "mcp-catalog-section-connect" },
    { tab: "settings", testId: "custom-domain-section", extraText: "Project Info" },
  ];

  for (const c of cases) {
    window.history.replaceState({}, "", `/projects/project-1?tab=${c.tab}`);
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const host = document.createElement("div");
    document.body.appendChild(host);
    const root = createRoot(host);
    try {
      await act(async () => {
        root.render(
          <QueryClientProvider client={client}>
            <ProjectDetailPageClient projectId="project-1" />
          </QueryClientProvider>,
        );
      });
      await vi.waitFor(async () => {
        await act(async () => {
          await new Promise((resolve) => setTimeout(resolve, 10));
        });
        expect(host.querySelector(`[data-testid="${c.testId}"]`)).not.toBeNull();
      });
      if (c.extraText) {
        expect(host.textContent).toContain(c.extraText);
      }
      expect(host.textContent).not.toContain("SAAS_MCP_BASE_DOMAIN");
    } finally {
      await act(async () => root.unmount());
      host.remove();
      client.clear();
    }
  }
});
