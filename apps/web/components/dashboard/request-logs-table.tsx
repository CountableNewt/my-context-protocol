"use client";

import { useQuery } from "@tanstack/react-query";
import { fetchRequestLogs } from "@/lib/projects-api";
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { ApiError, formatApiErrorDetail } from "@/lib/api";
import { formatLocalDateTime } from "@/lib/format-local-time";
import type { RequestLog } from "@/lib/types";
import { copyTextToClipboard } from "@/lib/clipboard";
import { glassSurfaceClasses } from "@/lib/glass";
import { pluralEn } from "@/lib/pluralize";
import { CopyIcon } from "lucide-react";
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuTrigger,
} from "@/components/ui/context-menu";

interface RequestLogsTableProps {
  projectId: string;
}

const TSV_HEADER =
  "timestamp\tmethod\thttp_status\tlatency_ms\tclient_id\terror_code\terror_message";

function tsvCell(value: string | null | undefined): string {
  if (value == null || value === "") return "";
  return String(value).replace(/\r\n|\r|\n/g, " ").replace(/\t/g, " ");
}

/** Tab-separated; suitable for spreadsheets and terminals. */
export function formatRequestLogsTsv(logs: RequestLog[], includeHeader: boolean): string {
  const lines: string[] = [];
  if (includeHeader) lines.push(TSV_HEADER);
  for (const log of logs) {
    lines.push(
      [
        tsvCell(formatLocalDateTime(log.timestamp)),
        tsvCell(log.method),
        tsvCell(String(log.status)),
        tsvCell(log.latency_ms != null ? String(log.latency_ms) : ""),
        tsvCell(log.client_id),
        tsvCell(log.error_code),
        tsvCell(log.error_message),
      ].join("\t")
    );
  }
  return lines.join("\n");
}

function statusBadgeVariant(
  status: number
): "default" | "secondary" | "destructive" {
  if (status >= 500) return "destructive";
  if (status >= 400) return "destructive";
  if (status >= 300) return "secondary";
  return "default";
}

export function RequestLogsTable({ projectId }: RequestLogsTableProps) {
  const { data: logs, isLoading, error } = useQuery({
    queryKey: ["request-logs", projectId],
    queryFn: () => fetchRequestLogs(projectId, { limit: 100 }),
  });

  const copyAll = () => {
    if (!logs?.length) return;
    const text = formatRequestLogsTsv(logs, true);
    void copyTextToClipboard(text, {
      success: `Copied ${logs.length} log row(s) to clipboard`,
      error: "Could not copy logs",
    });
  };

  const copyRow = (log: RequestLog) => {
    const text = formatRequestLogsTsv([log], true);
    void copyTextToClipboard(text, {
      success: "Copied log row to clipboard",
      error: "Could not copy row",
    });
  };

  if (isLoading) {
    return <Skeleton className="h-48" />;
  }

  if (error) {
    return (
      <div className="space-y-2 rounded-md border border-destructive/40 bg-destructive/5 p-4 text-sm">
        <p className="font-medium text-destructive">Could not load request logs.</p>
        {error instanceof ApiError ? (
          <pre className="text-muted-foreground max-h-48 overflow-auto whitespace-pre-wrap break-all text-xs">
            {formatApiErrorDetail(error.body) || error.message}
          </pre>
        ) : (
          <p className="text-muted-foreground text-xs">{String(error)}</p>
        )}
      </div>
    );
  }

  if (!logs || logs.length === 0) {
    return (
      <div
        className={glassSurfaceClasses(
          "subtle",
          "rounded-xl p-8 text-center text-sm text-muted-foreground",
        )}
      >
        No request logs yet. MCP requests will appear here.
      </div>
    );
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-muted-foreground text-xs tabular-nums">
          {logs.length.toLocaleString()} recent{" "}
          {pluralEn(logs.length, "request", "requests")}
        </p>
        <Button type="button" variant="outline" size="sm" onClick={copyAll}>
          <CopyIcon className="h-3.5 w-3.5" aria-hidden />
          Copy All Logs
        </Button>
      </div>
      <div className={glassSurfaceClasses("subtle", "overflow-hidden rounded-xl")}>
        <Table>
          <TableCaption className="sr-only">
            Recent MCP request logs: timestamp, method, HTTP status, latency,
            client id, error details, and copy actions.
          </TableCaption>
          <TableHeader>
            <TableRow>
              <TableHead>Timestamp</TableHead>
              <TableHead>Method</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Latency</TableHead>
              <TableHead>Client</TableHead>
              <TableHead>Error</TableHead>
              <TableHead className="w-10 text-right">
                <span className="sr-only">Actions</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {logs.map((log) => (
              <ContextMenu key={log.id}>
                <ContextMenuTrigger
                  title="Right-click for row actions"
                  render={<TableRow className="cursor-context-menu" />}
                >
                  <TableCell className="text-muted-foreground text-sm">
                    {formatLocalDateTime(log.timestamp)}
                  </TableCell>
                  <TableCell className="font-mono text-sm">{log.method}</TableCell>
                  <TableCell>
                    <Badge variant={statusBadgeVariant(log.status)}>{log.status}</Badge>
                  </TableCell>
                  <TableCell className="tabular-nums">{log.latency_ms ?? "-"} ms</TableCell>
                  <TableCell className="font-mono text-sm">{log.client_id ?? "-"}</TableCell>
                  <TableCell className="max-w-[280px] align-top text-sm">
                    <span className="text-muted-foreground block font-mono text-xs">
                      {log.error_code ?? "—"}
                    </span>
                    {log.error_message ? (
                      <span
                        className="text-destructive mt-0.5 line-clamp-4 whitespace-pre-wrap break-words"
                        title={log.error_message}
                      >
                        {log.error_message}
                      </span>
                    ) : null}
                  </TableCell>
                  <TableCell className="text-right align-middle">
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      aria-label={`Copy ${log.method} log row`}
                      title="Copy row (TSV)"
                      onClick={(event) => {
                        event.stopPropagation();
                        copyRow(log);
                      }}
                    >
                      <CopyIcon className="size-3.5" aria-hidden />
                    </Button>
                  </TableCell>
                </ContextMenuTrigger>
                <ContextMenuContent>
                  <ContextMenuItem onClick={() => copyRow(log)}>Copy Row</ContextMenuItem>
                </ContextMenuContent>
              </ContextMenu>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  );
}
