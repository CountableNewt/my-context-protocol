"use client";

import Link from "next/link";
import { useEffect, useMemo, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { CopyIcon } from "lucide-react";
import {
  fetchProject,
  fetchProjectDashboardSummary,
} from "@/lib/projects-api";
import { ProjectNameHeader } from "@/components/dashboard/project-name-header";
import {
  repositoryOwnerLabel,
  repositoryProviderLabel,
} from "@/components/dashboard/project-connection-summary";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { PublicationReviewSection } from "@/components/dashboard/publication-review-section";
import { RepoConnectionSection } from "@/components/dashboard/repo-connection-section";
import { ReleaseTable } from "@/components/dashboard/release-table";
import { ApiKeyManager } from "@/components/dashboard/api-key-manager";
import { RequestLogsTable } from "@/components/dashboard/request-logs-table";
import { CustomDomainSection } from "@/components/dashboard/custom-domain-section";
import { McpCatalogSection } from "@/components/dashboard/mcp-catalog-section";
import { ProjectOverviewMetrics } from "@/components/dashboard/project-overview-metrics";
import { SkillRuntimeSection } from "@/components/dashboard/skill-runtime-section";
import { SkillUsageSection } from "@/components/dashboard/skill-usage-section";
import { ApiError, formatApiErrorDetail } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { copyTextToClipboard } from "@/lib/clipboard";
import { glassSurfaceClasses } from "@/lib/glass";
import { pluralEn } from "@/lib/pluralize";

function shortSha(sha: string | null | undefined): string {
  if (!sha?.trim()) return "—";
  const t = sha.trim();
  if (t === "pending" || t === "unknown") return t;
  return t.length <= 7 ? t : t.slice(0, 7);
}

const MCP_URL_FALLBACK_COPY =
  "MCP URL not configured yet — verify a custom domain in Settings or configure the server base domain.";

export function ProjectDetailPageClient({ projectId }: { projectId: string }) {
  const router = useRouter();
  const searchParams = useSearchParams();
  const [publicationReviewRequest, setPublicationReviewRequest] = useState<{
    projectId: string;
    nonce: number;
  } | null>(null);

  // Legacy connect callbacks omit tab; mount the repository flow to consume the callback.
  const tab =
    searchParams.get("github_app_installed") === "1"
      ? "repo"
      : (searchParams.get("tab") ?? "overview");
  const tabList = useMemo(
    () =>
      [
        "overview",
        "catalog",
        "connect",
        "repo",
        "releases",
        "runtime",
        "api-keys",
        "logs",
        "settings",
      ] as const,
    [],
  );

  const activeTab = tabList.includes(tab as (typeof tabList)[number])
    ? tab
    : "overview";

  function setTab(next: string) {
    const p = new URLSearchParams(searchParams.toString());
    if (next === "overview") {
      p.delete("tab");
    } else {
      p.set("tab", next);
    }
    const qs = p.toString();
    router.replace(
      qs ? `/projects/${projectId}?${qs}` : `/projects/${projectId}`,
      { scroll: false },
    );
  }

  const {
    data: project,
    isLoading,
    error,
  } = useQuery({
    queryKey: ["project", projectId],
    queryFn: () => fetchProject(projectId),
    enabled: !!projectId,
  });

  // Shares cache key with ProjectOverviewMetrics so Overview chips avoid duplicate fetches.
  const { data: overviewSummary, isLoading: overviewSummaryLoading } = useQuery(
    {
      queryKey: ["project-dashboard-summary", projectId],
      queryFn: () => fetchProjectDashboardSummary(projectId),
      enabled: !!projectId && !!project && activeTab === "overview",
    },
  );

  const isNotFound = error instanceof ApiError && error.status === 404;

  useEffect(() => {
    if (isNotFound) {
      router.replace("/projects");
    }
  }, [isNotFound, router]);

  if (isLoading) {
    return (
      <div
        className="space-y-6"
        role="status"
        aria-live="polite"
        aria-busy="true"
      >
        <Skeleton className="h-8 w-64" />
        <Skeleton className="h-64 rounded-xl" />
      </div>
    );
  }

  if (error) {
    if (isNotFound) {
      return (
        <p className="text-muted-foreground text-sm" role="status">
          This project no longer exists — opening your project list…
        </p>
      );
    }
    return (
      <div className="space-y-4">
        <div className="space-y-2 rounded-md border border-destructive/40 bg-destructive/5 p-4 text-sm">
          <p className="font-medium text-destructive">
            Failed to load project.
          </p>
          {error instanceof ApiError ? (
            <pre className="text-muted-foreground max-h-48 overflow-auto whitespace-pre-wrap break-all text-xs">
              {formatApiErrorDetail(error.body) || error.message}
            </pre>
          ) : (
            <p className="text-muted-foreground text-xs">{String(error)}</p>
          )}
        </div>
        {error instanceof ApiError && error.status === 503 && (
          <PublicationReviewSection key={projectId} projectId={projectId} />
        )}
      </div>
    );
  }

  if (!project) {
    return null;
  }

  const repoConnection = project.repo_connection;
  const activeReleaseCapabilities = overviewSummary
    ? overviewSummary.active_tools +
      overviewSummary.active_resources +
      overviewSummary.active_prompts
    : null;
  const showPublicationDirectly =
    repoConnection?.provider === "tangled" ||
    publicationReviewRequest?.projectId === projectId;

  return (
    <div className="space-y-6 md:space-y-7">
      <div className="space-y-2">
        <ProjectNameHeader project={project} projectId={projectId} />
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <p className="text-muted-foreground font-mono text-sm leading-relaxed break-all">
            {project.mcp_url ?? MCP_URL_FALLBACK_COPY}
          </p>
          {project.mcp_url ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="shrink-0"
              onClick={() =>
                void copyTextToClipboard(project.mcp_url!, {
                  success: "MCP URL copied to clipboard",
                  error: "Could not copy MCP URL",
                })
              }
            >
              <CopyIcon className="mr-1 h-3.5 w-3.5" aria-hidden />
              Copy MCP URL
            </Button>
          ) : null}
        </div>
      </div>

      <Tabs value={activeTab} onValueChange={setTab} className="space-y-5">
        <TabsList className="max-w-full justify-start overflow-x-auto">
          <TabsTrigger value="overview" className="shrink-0">
            Overview
          </TabsTrigger>
          <TabsTrigger value="catalog" className="shrink-0">
            Catalog
          </TabsTrigger>
          <TabsTrigger value="connect" className="shrink-0">
            Connect
          </TabsTrigger>
          <TabsTrigger value="repo" className="shrink-0">
            Repo
          </TabsTrigger>
          <TabsTrigger value="releases" className="shrink-0">
            Releases
          </TabsTrigger>
          <TabsTrigger value="runtime" className="shrink-0">
            Runtime
          </TabsTrigger>
          <TabsTrigger value="api-keys" className="shrink-0">
            API Keys
          </TabsTrigger>
          <TabsTrigger value="logs" className="shrink-0">
            Logs
          </TabsTrigger>
          <TabsTrigger value="settings" className="shrink-0">
            Settings
          </TabsTrigger>
        </TabsList>

        <TabsContent value="overview" className="space-y-4">
          <div className="grid gap-3 md:grid-cols-3">
            {/* Repository chip */}
            <div
              className={glassSurfaceClasses(
                "subtle",
                "flex min-w-0 flex-col justify-between gap-2 rounded-xl p-3.5",
              )}
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-muted-foreground text-xs font-medium">
                  Repository
                </span>
                <Link
                  href={`/projects/${projectId}?tab=repo`}
                  className="text-muted-foreground hover:text-foreground text-xs transition-colors"
                >
                  Manage
                </Link>
              </div>
              {repoConnection ? (
                <div className="min-w-0 space-y-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge variant="outline">
                      {repositoryProviderLabel(repoConnection.provider)}
                    </Badge>
                    {repoConnection.provider === "tangled" &&
                    project.atproto_publication_completed === false ? (
                      <Badge variant="secondary">Private Space needed</Badge>
                    ) : null}
                  </div>
                  <p className="truncate font-mono text-sm font-medium text-foreground">
                    {repositoryOwnerLabel(repoConnection)}/
                    {repoConnection.repo_name}
                  </p>
                  <p className="text-muted-foreground truncate text-xs">
                    Branch:{" "}
                    <span className="font-mono">
                      {repoConnection.default_branch}
                    </span>
                  </p>
                </div>
              ) : repoConnection === null ? (
                <div className="space-y-0.5">
                  <p className="text-sm font-medium text-foreground">
                    Not connected
                  </p>
                  <p className="text-muted-foreground text-xs">
                    Connect a repository to sync skills
                  </p>
                </div>
              ) : (
                <p className="text-muted-foreground text-sm">
                  Connection unavailable
                </p>
              )}
            </div>

            {/* Active release chip */}
            <div
              className={glassSurfaceClasses(
                "subtle",
                "flex min-w-0 flex-col justify-between gap-2 rounded-xl p-3.5",
              )}
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-muted-foreground text-xs font-medium">
                  Active release
                </span>
                <Link
                  href={`/projects/${projectId}?tab=releases`}
                  className="text-muted-foreground hover:text-foreground text-xs transition-colors"
                >
                  Releases
                </Link>
              </div>
              {overviewSummary?.active_release_id ? (
                <div className="min-w-0 space-y-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="font-mono text-sm font-medium text-foreground">
                      {shortSha(overviewSummary.active_commit_sha)}
                    </span>
                    {overviewSummary.active_release_status ? (
                      <Badge variant="secondary">
                        {overviewSummary.active_release_status}
                      </Badge>
                    ) : null}
                  </div>
                  <p className="text-muted-foreground truncate text-xs tabular-nums">
                    {activeReleaseCapabilities}{" "}
                    {pluralEn(
                      activeReleaseCapabilities ?? 0,
                      "capability",
                      "capabilities",
                    )}{" "}
                    ({overviewSummary.active_tools}t ·{" "}
                    {overviewSummary.active_resources}r ·{" "}
                    {overviewSummary.active_prompts}p)
                  </p>
                </div>
              ) : overviewSummaryLoading && project.active_release_id ? (
                <Skeleton className="h-9 w-36 rounded-md" />
              ) : project.active_release_id ? (
                <div className="space-y-0.5">
                  <p className="font-mono text-sm font-medium text-foreground">
                    {shortSha(project.active_release_id)}
                  </p>
                  <p className="text-muted-foreground text-xs">Active</p>
                </div>
              ) : (
                <div className="space-y-0.5">
                  <p className="text-sm font-medium text-foreground">
                    None activated
                  </p>
                  <p className="text-muted-foreground text-xs">
                    Sync and activate a ready release
                  </p>
                </div>
              )}
            </div>

            {/* Domain & auth chip */}
            <div
              className={glassSurfaceClasses(
                "subtle",
                "flex min-w-0 flex-col justify-between gap-2 rounded-xl p-3.5",
              )}
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-muted-foreground text-xs font-medium">
                  Domain &amp; auth
                </span>
                <Link
                  href={`/projects/${projectId}?tab=settings`}
                  className="text-muted-foreground hover:text-foreground text-xs transition-colors"
                >
                  Settings
                </Link>
              </div>
              <div className="min-w-0 space-y-1">
                <p className="truncate font-mono text-sm font-medium text-foreground">
                  {project.custom_domain || project.subdomain}
                </p>
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-muted-foreground text-xs">
                    {project.custom_domain
                      ? project.custom_domain_verified_at
                        ? "Custom domain · Verified"
                        : "Custom domain · Pending"
                      : "Platform subdomain"}
                  </span>
                  {project.mcp_oauth_enabled ? (
                    <Badge variant="secondary">MCP OAuth</Badge>
                  ) : null}
                </div>
              </div>
            </div>
          </div>

          <ProjectOverviewMetrics projectId={projectId} />
        </TabsContent>

        <TabsContent value="catalog">
          <McpCatalogSection projectId={projectId} view="catalog" />
        </TabsContent>

        <TabsContent value="connect">
          <McpCatalogSection projectId={projectId} view="connect" />
        </TabsContent>

        <TabsContent value="repo" className="space-y-5">
          <RepoConnectionSection
            projectId={projectId}
            onReviewPublication={() =>
              setPublicationReviewRequest((prior) => ({
                projectId,
                nonce: (prior?.nonce ?? 0) + 1,
              }))
            }
          />
          {showPublicationDirectly ? (
            <PublicationReviewSection
              key={projectId}
              projectId={projectId}
              reviewRequest={
                publicationReviewRequest?.projectId === projectId
                  ? publicationReviewRequest.nonce
                  : 0
              }
            />
          ) : (
            <details
              className={glassSurfaceClasses("subtle", "rounded-xl p-4")}
            >
              <summary className="cursor-pointer text-sm font-medium text-foreground">
                Private ATProto Space
              </summary>
              <div className="mt-4">
                <PublicationReviewSection
                  key={projectId}
                  projectId={projectId}
                  reviewRequest={0}
                />
              </div>
            </details>
          )}
        </TabsContent>

        <TabsContent value="releases">
          <ReleaseTable projectId={projectId} />
        </TabsContent>

        <TabsContent value="runtime" className="space-y-5">
          <SkillUsageSection key={projectId} projectId={projectId} />
          <SkillRuntimeSection projectId={projectId} />
        </TabsContent>

        <TabsContent value="api-keys">
          <ApiKeyManager
            projectId={projectId}
            mcpUrl={project.mcp_url}
            projectSlug={project.slug}
            mcpOAuthEnabled={project.mcp_oauth_enabled === true}
          />
        </TabsContent>

        <TabsContent value="logs">
          <RequestLogsTable projectId={projectId} />
        </TabsContent>

        <TabsContent value="settings" className="space-y-4">
          <section
            className={glassSurfaceClasses(
              "subtle",
              "space-y-4 rounded-xl p-5",
            )}
            aria-labelledby="project-info-heading"
          >
            <h2
              id="project-info-heading"
              className="text-base leading-snug font-medium text-foreground"
            >
              Project Info
            </h2>
            <dl className="grid gap-3 text-sm sm:grid-cols-2">
              <div className="space-y-0.5">
                <dt className="text-muted-foreground text-xs font-medium">
                  Slug
                </dt>
                <dd className="font-mono text-foreground">{project.slug}</dd>
              </div>
              <div className="space-y-0.5">
                <dt className="text-muted-foreground text-xs font-medium">
                  Platform subdomain
                </dt>
                <dd className="font-mono text-foreground">
                  {project.subdomain}
                </dd>
              </div>
              <div className="space-y-0.5 sm:col-span-2">
                <dt className="text-muted-foreground text-xs font-medium">
                  MCP URL
                </dt>
                <dd className="flex flex-wrap items-center gap-2 font-mono text-foreground break-all">
                  <span>
                    {project.mcp_url ??
                      "Not configured yet — verify a custom domain below or configure the server base domain."}
                  </span>
                  {project.mcp_url ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      className="h-7 px-2 text-xs"
                      onClick={() =>
                        void copyTextToClipboard(project.mcp_url!, {
                          success: "MCP URL copied to clipboard",
                          error: "Could not copy MCP URL",
                        })
                      }
                    >
                      <CopyIcon className="mr-1 h-3 w-3" aria-hidden />
                      Copy
                    </Button>
                  ) : null}
                </dd>
              </div>
            </dl>
          </section>

          <CustomDomainSection projectId={projectId} />
        </TabsContent>
      </Tabs>
    </div>
  );
}
