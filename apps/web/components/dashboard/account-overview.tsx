"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import dynamic from "next/dynamic";
import { fetchAccountDashboardSummary } from "@/lib/projects-api";
import { ApiError, formatApiErrorDetail } from "@/lib/api";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { DashboardStatCard } from "@/components/dashboard/dashboard-stat-card";
import { pluralEn } from "@/lib/pluralize";
import { glassSurfaceClasses } from "@/lib/glass";
import { cn } from "@/lib/utils";

const MetricsTimeseriesCharts = dynamic(
  () =>
    import("@/components/dashboard/metrics-timeseries-charts").then(
      (module) => module.MetricsTimeseriesCharts
    ),
  {
    loading: () => (
      <div
        role="status"
        className={cn(
          "space-y-4 rounded-xl p-5",
          glassSurfaceClasses("subtle")
        )}
      >
        <div className="flex items-center justify-between gap-3">
          <Skeleton className="h-5 w-36" />
          <Skeleton className="h-8 w-40" />
        </div>
        <Skeleton className="h-[260px] w-full rounded-lg" />
      </div>
    ),
  }
);

function formatPct(x: number | null | undefined): string {
  if (x == null) return "—";
  return `${Math.round(x * 1000) / 10}%`;
}

export function AccountOverview() {
  const [breakdownTab, setBreakdownTab] = useState<"projects" | "methods">(
    "projects"
  );

  const { data, isLoading, error } = useQuery({
    queryKey: ["account-dashboard-summary"],
    queryFn: fetchAccountDashboardSummary,
  });

  if (isLoading) {
    return (
      <div className="space-y-5">
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          {Array.from({ length: 4 }).map((_, i) => (
            <Skeleton key={i} className="h-24 rounded-xl" />
          ))}
        </div>
        <div className="grid gap-5 lg:grid-cols-[minmax(0,1.65fr)_minmax(0,1fr)]">
          <Skeleton className="h-[340px] rounded-xl" />
          <Skeleton className="h-[340px] rounded-xl" />
        </div>
      </div>
    );
  }

  if (error) {
    return (
      <div className="rounded-xl border border-destructive/40 bg-destructive/5 p-4 text-sm">
        <p className="font-medium text-destructive">
          Could not load dashboard metrics.
        </p>
        {error instanceof ApiError ? (
          <pre className="text-muted-foreground mt-2 max-h-40 overflow-auto whitespace-pre-wrap break-all text-xs">
            {formatApiErrorDetail(error.body) || error.message}
          </pre>
        ) : (
          <p className="text-muted-foreground mt-2 text-xs">{String(error)}</p>
        )}
      </div>
    );
  }

  if (!data) return null;

  const logWord = pluralEn(data.metrics_sample_size_last_7d, "log", "logs");
  const successHint =
    data.requests_last_7d > data.metrics_sample_size_last_7d
      ? `Based on newest ${data.metrics_sample_size_last_7d.toLocaleString()} ${logWord} in the last 7 days.`
      : "Based on MCP request logs: HTTP 2xx/3xx with no logged JSON-RPC error. Failed calls use non-success HTTP status and/or a logged error code.";

  const publishedCapsHint = [
    `${data.active_tools_total.toLocaleString()} ${pluralEn(data.active_tools_total, "tool", "tools")}`,
    `${data.active_resources_total.toLocaleString()} ${pluralEn(data.active_resources_total, "resource", "resources")}`,
    `${data.active_prompts_total.toLocaleString()} ${pluralEn(data.active_prompts_total, "prompt", "prompts")}`,
  ].join(" · ");

  const publishedHint = `${data.projects_with_active_release.toLocaleString()} of ${data.projects_total.toLocaleString()} ${pluralEn(data.projects_total, "project", "projects")} with an active release (${publishedCapsHint}).`;

  const maxProjectCount = Math.max(
    1,
    ...data.top_projects_last_7d.map((row) => row.request_count)
  );
  const maxMethodCount = Math.max(
    1,
    ...data.method_breakdown_last_7d.map((row) => row.count)
  );

  return (
    <div className="space-y-5">
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <DashboardStatCard
          title="Requests (7d)"
          value={data.requests_last_7d.toLocaleString()}
          subtitle={`${data.requests_last_24h.toLocaleString()} / 24h · ${data.total_requests.toLocaleString()} total`}
        />
        <DashboardStatCard
          title="Success rate"
          value={formatPct(data.success_rate_last_7d)}
          subtitle="HTTP 2xx · no RPC err"
          hint={successHint}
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
          title="Published"
          value={`${data.projects_with_active_release} / ${data.projects_total}`}
          subtitle={`${data.active_tools_total.toLocaleString()}t · ${data.active_resources_total.toLocaleString()}r · ${data.active_prompts_total.toLocaleString()}p`}
          hint={publishedHint}
        />
      </div>

      <div className="grid gap-5 lg:grid-cols-[minmax(0,1.65fr)_minmax(0,1fr)]">
        <MetricsTimeseriesCharts variant="account" />

        <section
          className={cn(
            "flex min-h-0 flex-col gap-4 rounded-xl p-5",
            glassSurfaceClasses("subtle")
          )}
          aria-labelledby="dashboard-breakdown-heading"
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3
              id="dashboard-breakdown-heading"
              className="text-base font-medium"
            >
              {breakdownTab === "projects" ? "Top Projects" : "MCP Methods"}
            </h3>
            <Tabs
              value={breakdownTab}
              onValueChange={(v) => {
                if (v === "projects" || v === "methods") {
                  setBreakdownTab(v);
                }
              }}
            >
              <TabsList className="h-8">
                <TabsTrigger value="projects" className="px-2.5 text-xs">
                  Projects
                </TabsTrigger>
                <TabsTrigger value="methods" className="px-2.5 text-xs">
                  Methods
                </TabsTrigger>
              </TabsList>
            </Tabs>
          </div>

          {breakdownTab === "projects" ? (
            <ul className="max-h-[260px] flex-1 space-y-1.5 overflow-y-auto pr-0.5 text-sm">
              {data.top_projects_last_7d.length === 0 ? (
                <li className="text-muted-foreground flex h-[220px] items-center justify-center text-xs">
                  No per-project traffic in the last 7 days.
                </li>
              ) : (
                data.top_projects_last_7d.map((row) => {
                  const pct = Math.max(
                    4,
                    Math.round((row.request_count / maxProjectCount) * 100)
                  );
                  return (
                    <li
                      key={row.project_id}
                      className="relative overflow-hidden rounded-md px-2.5 py-2 transition-colors hover:bg-muted/40"
                    >
                      <span
                        aria-hidden="true"
                        className="bg-foreground/[0.06] dark:bg-foreground/[0.09] pointer-events-none absolute inset-y-0 left-0 rounded-md"
                        style={{ width: `${pct}%` }}
                      />
                      <div className="relative flex items-center justify-between gap-3">
                        <Link
                          href={`/projects/${row.project_id}`}
                          className="min-w-0 truncate text-xs font-medium text-foreground underline-offset-4 hover:underline"
                        >
                          {row.project_name}
                        </Link>
                        <span className="shrink-0 font-mono text-xs font-medium tabular-nums text-foreground">
                          {row.request_count.toLocaleString()}
                        </span>
                      </div>
                    </li>
                  );
                })
              )}
            </ul>
          ) : (
            <ul className="max-h-[260px] flex-1 space-y-1.5 overflow-y-auto pr-0.5 text-sm">
              {data.method_breakdown_last_7d.length === 0 ? (
                <li className="text-muted-foreground flex h-[220px] items-center justify-center text-xs">
                  No MCP method traffic in the last 7 days.
                </li>
              ) : (
                data.method_breakdown_last_7d.map((row) => {
                  const pct = Math.max(
                    4,
                    Math.round((row.count / maxMethodCount) * 100)
                  );
                  return (
                    <li
                      key={row.method}
                      className="relative overflow-hidden rounded-md px-2.5 py-2"
                    >
                      <span
                        aria-hidden="true"
                        className="bg-foreground/[0.06] dark:bg-foreground/[0.09] pointer-events-none absolute inset-y-0 left-0 rounded-md"
                        style={{ width: `${pct}%` }}
                      />
                      <div className="relative flex items-center justify-between gap-3 font-mono text-xs">
                        <span className="min-w-0 truncate" title={row.method}>
                          {row.method}
                        </span>
                        <span className="shrink-0 font-medium tabular-nums text-foreground">
                          {row.count.toLocaleString()}
                        </span>
                      </div>
                    </li>
                  );
                })
              )}
            </ul>
          )}
        </section>
      </div>
    </div>
  );
}
