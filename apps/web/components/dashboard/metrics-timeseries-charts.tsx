"use client";

import { useQuery } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import {
  Bar,
  CartesianGrid,
  ComposedChart,
  Line,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";
import {
  fetchAccountDashboardTimeseries,
  fetchProjectDashboardTimeseries,
} from "@/lib/projects-api";
import { fetchAdminDashboardTimeseries } from "@/lib/admin-api";
import {
  DASHBOARD_TIMESERIES_OPTIONS,
  type AdminDashboardTimeseries,
  type AccountDashboardTimeseries,
  type DashboardTimeseriesRange,
  type ProjectDashboardTimeseries,
} from "@/lib/dashboard-timeseries";
import {
  formatDashboardBucketLabel,
  formatLocalBucketRangeTooltip,
  formatLocalDateTime,
} from "@/lib/format-local-time";
import { ApiError, formatApiErrorDetail } from "@/lib/api";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { glassSurfaceClasses } from "@/lib/glass";
import { cn } from "@/lib/utils";

/** Union of account / project / admin timeseries API responses for chart queries. */
type DashboardTimeseriesPayload =
  | AccountDashboardTimeseries
  | ProjectDashboardTimeseries
  | AdminDashboardTimeseries;

type Variant = "account" | "project" | "admin";
type SeriesKey = "requests" | "latency" | "ok" | "err";

const VOLUME_STROKE = "var(--foreground)";
const LATENCY_STROKE = "var(--chart-2)";
const OK_FILL = "oklch(0.696 0.17 162.48)";
const ERR_FILL = "var(--destructive)";
const AXIS_TICK = "var(--muted-foreground)";
const GRID_STROKE = "var(--border)";

const SERIES_PILLS: {
  key: SeriesKey;
  label: string;
  swatch: "line" | "dashed" | "bar";
  color: string;
}[] = [
  { key: "requests", label: "Volume", swatch: "line", color: VOLUME_STROKE },
  { key: "latency", label: "Latency", swatch: "dashed", color: LATENCY_STROKE },
  { key: "ok", label: "2xx–3xx", swatch: "bar", color: OK_FILL },
  { key: "err", label: "Errors", swatch: "bar", color: ERR_FILL },
];

export function MetricsTimeseriesCharts({
  variant,
  projectId,
  className,
}: {
  variant: Variant;
  projectId?: string;
  className?: string;
}) {
  const [range, setRange] = useState<DashboardTimeseriesRange>("24h");
  const [visibleSeries, setVisibleSeries] = useState<Record<SeriesKey, boolean>>({
    requests: true,
    latency: true,
    ok: true,
    err: true,
  });

  const toggleSeries = (key: SeriesKey) => {
    setVisibleSeries((prev) => ({ ...prev, [key]: !prev[key] }));
  };

  const query = useQuery<DashboardTimeseriesPayload>({
    queryKey:
      variant === "account"
        ? ["account-dashboard-timeseries", range]
        : variant === "admin"
          ? ["admin-dashboard-timeseries", range]
          : ["project-dashboard-timeseries", projectId, range],
    queryFn: () => {
      if (variant === "account") return fetchAccountDashboardTimeseries(range);
      if (variant === "admin") return fetchAdminDashboardTimeseries(range);
      return fetchProjectDashboardTimeseries(projectId!, range);
    },
    enabled: variant === "account" || variant === "admin" || !!projectId,
  });

  const hourAxisLabels = range === "1h" || range === "24h";

  const chartRows = useMemo(() => {
    const buckets = query.data?.buckets ?? [];
    return buckets.map((b) => {
      const fail = Math.max(0, b.request_count - b.success_count);
      const successPct =
        b.request_count > 0
          ? Math.round((1000 * b.success_count) / b.request_count) / 10
          : null;
      return {
        label: formatDashboardBucketLabel(b.start, hourAxisLabels),
        startIso: b.start,
        endIso: b.end,
        requests: b.request_count,
        ok: b.success_count,
        err: fail,
        successPct,
        latency: b.avg_latency_ms != null ? Math.round(b.avg_latency_ms) : null,
      };
    });
  }, [query.data?.buckets, hourAxisLabels]);

  const rangeLabel =
    DASHBOARD_TIMESERIES_OPTIONS.find((o) => o.value === range)?.label ?? range;

  const metricsSummaryText = useMemo(() => {
    if (chartRows.length === 0) {
      return `No traffic data for ${rangeLabel}.`;
    }
    const totalReq = chartRows.reduce((s, r) => s + r.requests, 0);
    const totalOk = chartRows.reduce((s, r) => s + r.ok, 0);
    const last = chartRows[chartRows.length - 1];
    return `${rangeLabel}: ${chartRows.length} time buckets, ${totalReq.toLocaleString()} total requests, ${totalOk.toLocaleString()} successful responses. Latest bucket ${last.label}: ${last.requests} requests, ${last.err} non-success.`;
  }, [chartRows, rangeLabel]);

  const tooltipLabel = (
    label: string,
    payload: readonly { payload?: { startIso?: string; endIso?: string } }[]
  ) => {
    const row = payload[0]?.payload;
    if (row?.startIso && row?.endIso) {
      return formatLocalBucketRangeTooltip(row.startIso, row.endIso);
    }
    return label;
  };

  const hasVolumeAxis =
    visibleSeries.requests || visibleSeries.ok || visibleSeries.err;
  const hasLatencyAxis = visibleSeries.latency;
  const anySeriesVisible = hasVolumeAxis || hasLatencyAxis;

  if (query.isLoading) {
    return (
      <div
        className={cn(
          "space-y-4 rounded-xl p-5",
          glassSurfaceClasses("subtle"),
          className
        )}
        role="status"
        aria-live="polite"
      >
        <div className="flex items-center justify-between gap-3">
          <Skeleton className="h-5 w-36" />
          <Skeleton className="h-8 w-40" />
        </div>
        <Skeleton className="h-[260px] w-full rounded-lg" />
      </div>
    );
  }

  if (query.error) {
    const err = query.error;
    return (
      <div
        className={cn(
          "rounded-xl border border-destructive/40 bg-destructive/5 p-5 text-sm",
          className
        )}
        role="alert"
      >
        <p className="font-medium text-destructive">
          Could not load time series.
        </p>
        {err instanceof ApiError ? (
          <pre className="text-muted-foreground mt-2 max-h-32 overflow-auto whitespace-pre-wrap text-xs">
            {formatApiErrorDetail(err.body) || err.message}
          </pre>
        ) : (
          <p className="text-muted-foreground mt-2 text-xs">{String(err)}</p>
        )}
      </div>
    );
  }

  return (
    <section
      className={cn(
        "flex flex-col gap-4 rounded-xl p-5",
        glassSurfaceClasses("subtle"),
        className
      )}
      aria-labelledby="traffic-over-time-heading"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h3 id="traffic-over-time-heading" className="text-base font-medium">
          Traffic Over Time
        </h3>
        <div className="flex flex-wrap items-center gap-2">
          <div
            className="flex flex-wrap items-center gap-1.5"
            role="group"
            aria-label="Toggle chart series"
          >
            {SERIES_PILLS.map((series) => {
              const active = visibleSeries[series.key];
              return (
                <button
                  key={series.key}
                  type="button"
                  aria-pressed={active}
                  onClick={() => toggleSeries(series.key)}
                  className={cn(
                    "inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-xs font-medium transition-all outline-none",
                    "focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1 focus-visible:ring-offset-background",
                    active
                      ? "border-border/60 bg-background/65 text-foreground shadow-2xs supports-backdrop-filter:bg-background/45 supports-backdrop-filter:backdrop-blur-md"
                      : "border-transparent bg-transparent text-muted-foreground opacity-55 hover:border-border/40 hover:opacity-90"
                  )}
                >
                  {series.swatch === "line" ? (
                    <span
                      className="inline-block h-0.5 w-3 rounded-full"
                      style={{ backgroundColor: series.color }}
                      aria-hidden="true"
                    />
                  ) : series.swatch === "dashed" ? (
                    <span
                      className="inline-block h-0 w-3 border-t-2 border-dashed"
                      style={{ borderColor: series.color }}
                      aria-hidden="true"
                    />
                  ) : (
                    <span
                      className="inline-block size-2 rounded-[2px]"
                      style={{ backgroundColor: series.color }}
                      aria-hidden="true"
                    />
                  )}
                  <span>{series.label}</span>
                </button>
              );
            })}
          </div>
          <Select
            value={range}
            onValueChange={(v) => v && setRange(v as DashboardTimeseriesRange)}
          >
            <SelectTrigger
              className="h-8 w-[168px]"
              size="sm"
              aria-label="Time Range for Traffic Charts"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {DASHBOARD_TIMESERIES_OPTIONS.map((opt) => (
                <SelectItem key={opt.value} value={opt.value}>
                  {opt.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>

      <p id="metrics-chart-summary" className="sr-only">
        {metricsSummaryText} A full numeric table of all buckets follows for
        screen readers.
      </p>
      <div className="sr-only">
        <table>
          <caption>Traffic metrics by time bucket ({rangeLabel})</caption>
          <thead>
            <tr>
              <th scope="col">Bucket Label</th>
              <th scope="col">Requests</th>
              <th scope="col">Successful</th>
              <th scope="col">Other</th>
              <th scope="col">Success %</th>
              <th scope="col">Avg Latency (ms)</th>
            </tr>
          </thead>
          <tbody>
            {chartRows.map((row) => (
              <tr key={row.startIso}>
                <td>{row.label}</td>
                <td>{row.requests}</td>
                <td>{row.ok}</td>
                <td>{row.err}</td>
                <td>{row.successPct != null ? `${row.successPct}%` : "—"}</td>
                <td>{row.latency != null ? row.latency : "—"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <figure
        aria-labelledby="traffic-over-time-heading"
        aria-describedby="metrics-chart-summary"
        className="relative"
      >
        <div className="h-[260px] w-full min-w-0" aria-hidden="true">
          {!anySeriesVisible ? (
            <div className="text-muted-foreground flex h-full items-center justify-center text-xs">
              Select a series above to display.
            </div>
          ) : (
            <ResponsiveContainer width="100%" height="100%">
              <ComposedChart
                data={chartRows}
                margin={{ top: 8, right: hasLatencyAxis ? 8 : 12, left: 0, bottom: 4 }}
              >
                <CartesianGrid
                  stroke={GRID_STROKE}
                  strokeOpacity={0.65}
                  strokeDasharray="3 3"
                  vertical={false}
                />
                <XAxis
                  dataKey="label"
                  tick={{ fill: AXIS_TICK, fontSize: 11 }}
                  axisLine={false}
                  tickLine={false}
                  interval="preserveStartEnd"
                  tickMargin={8}
                />
                <YAxis
                  yAxisId="volume"
                  hide={!hasVolumeAxis}
                  tick={{ fill: AXIS_TICK, fontSize: 11 }}
                  axisLine={false}
                  tickLine={false}
                  width={40}
                  allowDecimals={false}
                />
                <YAxis
                  yAxisId="latency"
                  orientation="right"
                  hide={!hasLatencyAxis}
                  tick={{ fill: AXIS_TICK, fontSize: 11 }}
                  axisLine={false}
                  tickLine={false}
                  width={48}
                  tickFormatter={(v: number) => `${v}ms`}
                />
                <Tooltip
                  labelFormatter={tooltipLabel}
                  formatter={(value, name) => {
                    if (value == null) return ["—", String(name)];
                    if (name === "Latency") {
                      return [`${value} ms`, String(name)];
                    }
                    if (typeof value === "number") {
                      return [value.toLocaleString(), String(name)];
                    }
                    return [String(value), String(name)];
                  }}
                  cursor={{
                    fill: "color-mix(in oklch, var(--muted) 55%, transparent)",
                  }}
                  contentStyle={{
                    backgroundColor: "var(--popover)",
                    color: "var(--popover-foreground)",
                    border: "1px solid var(--border)",
                    borderRadius: 10,
                    fontSize: 12,
                    boxShadow:
                      "0 8px 24px -8px color-mix(in oklch, var(--foreground) 14%, transparent)",
                  }}
                  labelStyle={{
                    color: "var(--foreground)",
                    fontWeight: 600,
                    marginBottom: 4,
                  }}
                  itemStyle={{
                    color: "var(--popover-foreground)",
                    padding: "1px 0",
                  }}
                />
                {visibleSeries.ok ? (
                  <Bar
                    yAxisId="volume"
                    dataKey="ok"
                    name="2xx–3xx"
                    stackId="status"
                    fill={OK_FILL}
                    fillOpacity={0.72}
                    radius={visibleSeries.err ? [0, 0, 0, 0] : [3, 3, 0, 0]}
                    maxBarSize={24}
                  />
                ) : null}
                {visibleSeries.err ? (
                  <Bar
                    yAxisId="volume"
                    dataKey="err"
                    name="Errors"
                    stackId="status"
                    fill={ERR_FILL}
                    fillOpacity={0.78}
                    radius={[3, 3, 0, 0]}
                    maxBarSize={24}
                  />
                ) : null}
                {visibleSeries.requests ? (
                  <Line
                    yAxisId="volume"
                    type="monotone"
                    dataKey="requests"
                    name="Volume"
                    stroke={VOLUME_STROKE}
                    strokeWidth={2}
                    dot={false}
                    activeDot={{ r: 3.5, strokeWidth: 0, fill: VOLUME_STROKE }}
                  />
                ) : null}
                {visibleSeries.latency ? (
                  <Line
                    yAxisId="latency"
                    type="monotone"
                    dataKey="latency"
                    name="Latency"
                    stroke={LATENCY_STROKE}
                    strokeWidth={2}
                    strokeDasharray="4 4"
                    dot={false}
                    activeDot={{ r: 3.5, strokeWidth: 0, fill: LATENCY_STROKE }}
                    connectNulls
                  />
                ) : null}
              </ComposedChart>
            </ResponsiveContainer>
          )}
        </div>
      </figure>

      {variant === "admin" && query.data && isAdminTimeseriesPayload(query.data) ? (
        <div className="text-muted-foreground flex flex-wrap items-center justify-between gap-2 border-t border-border/40 pt-3 text-xs">
          <span>{query.data.data_source_note}</span>
          {query.data.rollup_updated_at ? (
            <span>
              Last refresh:{" "}
              <span className="text-foreground font-medium">
                {formatLocalDateTime(query.data.rollup_updated_at)}
              </span>
            </span>
          ) : (
            <span>
              No rollup rows yet — trigger{" "}
              <code className="rounded bg-muted px-1 py-0.5 text-[0.7rem]">
                POST /admin/analytics/rollup-refresh
              </code>
              .
            </span>
          )}
        </div>
      ) : null}
    </section>
  );
}

function isAdminTimeseriesPayload(
  data: DashboardTimeseriesPayload
): data is AdminDashboardTimeseries {
  return "data_source_note" in data && "rollup_updated_at" in data;
}
