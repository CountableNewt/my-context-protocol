"use client";

import { useQuery } from "@tanstack/react-query";
import dynamic from "next/dynamic";
import { fetchProjectDashboardSummary } from "@/lib/projects-api";
import { ApiError, formatApiErrorDetail } from "@/lib/api";
import { Skeleton } from "@/components/ui/skeleton";
import { DashboardStatCard } from "@/components/dashboard/dashboard-stat-card";
import { DashboardMcpMethodsBreakdownCard } from "@/components/dashboard/dashboard-mcp-methods-breakdown-card";
import { glassSurfaceClasses } from "@/lib/glass";
import { pluralEn } from "@/lib/pluralize";

const MetricsTimeseriesCharts = dynamic(
  () =>
    import("@/components/dashboard/metrics-timeseries-charts").then(
      (module) => module.MetricsTimeseriesCharts,
    ),
  {
    loading: () => (
      <div
        className={glassSurfaceClasses("subtle", "rounded-xl p-4")}
        role="status"
      >
        <p className="text-muted-foreground text-sm">Loading charts…</p>
      </div>
    ),
  },
);

function formatPct(x: number | null | undefined): string {
  if (x == null) return "—";
  return `${Math.round(x * 1000) / 10}%`;
}

export function ProjectOverviewMetrics({ projectId }: { projectId: string }) {
  const { data, isLoading, error } = useQuery({
    queryKey: ["project-dashboard-summary", projectId],
    queryFn: () => fetchProjectDashboardSummary(projectId),
    enabled: !!projectId,
  });

  if (isLoading) {
    return (
      <div className="space-y-4">
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
          {Array.from({ length: 4 }).map((_, i) => (
            <Skeleton key={i} className="h-24 rounded-xl" />
          ))}
        </div>
        <div className="grid gap-4 lg:grid-cols-[minmax(0,1.75fr)_minmax(0,1fr)]">
          <Skeleton className="h-80 rounded-xl" />
          <Skeleton className="h-80 rounded-xl" />
        </div>
      </div>
    );
  }

  if (error) {
    return (
      <div className="rounded-xl border border-destructive/40 bg-destructive/5 p-4 text-sm">
        <p className="font-medium text-destructive">
          Could not load project metrics.
        </p>
        {error instanceof ApiError ? (
          <pre className="text-muted-foreground mt-2 max-h-32 overflow-auto whitespace-pre-wrap break-all text-xs">
            {formatApiErrorDetail(error.body) || error.message}
          </pre>
        ) : null}
      </div>
    );
  }

  if (!data) return null;

  const logWord = pluralEn(data.metrics_sample_size_last_7d, "log", "logs");
  const successHint =
    data.requests_last_7d > data.metrics_sample_size_last_7d
      ? `Based on newest ${data.metrics_sample_size_last_7d.toLocaleString()} ${logWord} in the last 7 days.`
      : "Based on MCP request logs: HTTP 2xx/3xx with no logged JSON-RPC error. Failed calls use non-success HTTP status and/or a logged error code.";

  const totalActiveCapabilities =
    data.active_tools + data.active_resources + data.active_prompts;

  return (
    <div className="space-y-4">
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <DashboardStatCard
          title="Calls (7d)"
          value={data.requests_last_7d.toLocaleString()}
          subtitle={`${data.requests_last_24h.toLocaleString()} / 24h · ${data.total_requests.toLocaleString()} total`}
        />
        <DashboardStatCard
          title="Success rate"
          value={formatPct(data.success_rate_last_7d)}
          hint={successHint}
          subtitle={
            data.metrics_sample_size_last_7d > 0
              ? `${data.metrics_sample_size_last_7d.toLocaleString()} ${logWord} sampled`
              : "Last 7 days"
          }
        />
        <DashboardStatCard
          title="Latency (7d)"
          value={
            data.avg_latency_ms_last_7d != null
              ? `${Math.round(data.avg_latency_ms_last_7d)} ms`
              : "—"
          }
          subtitle={
            data.p95_latency_ms_last_7d != null
              ? `avg · p95 ${data.p95_latency_ms_last_7d} ms`
              : "avg · p95 —"
          }
        />
        <DashboardStatCard
          title="Active capabilities"
          value={totalActiveCapabilities.toLocaleString()}
          subtitle={`${data.active_tools}t · ${data.active_resources}r · ${data.active_prompts}p`}
        />
      </div>

      <div className="grid min-w-0 gap-4 lg:grid-cols-[minmax(0,1.75fr)_minmax(0,1fr)] lg:items-start">
        <div className="min-w-0">
          <MetricsTimeseriesCharts variant="project" projectId={projectId} />
        </div>
        <div className="min-w-0">
          <DashboardMcpMethodsBreakdownCard
            methods={data.method_breakdown_last_7d}
            title="Top Methods (7d)"
            className={glassSurfaceClasses(
              "subtle",
              "flex min-h-0 flex-col overflow-hidden rounded-xl border-0",
            )}
            listClassName="mt-3 max-h-80 space-y-2 overflow-y-auto overscroll-contain text-sm lg:max-h-[420px]"
          />
        </div>
      </div>
    </div>
  );
}
