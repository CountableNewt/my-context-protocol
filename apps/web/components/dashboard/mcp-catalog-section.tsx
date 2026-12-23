"use client";

import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import dynamic from "next/dynamic";
import { ChevronDownIcon, ChevronRightIcon, CopyIcon, PencilIcon } from "lucide-react";
import {
  fetchProjectCatalog,
  fetchProjectDashboardSummary,
  updateProjectCatalogMarkdown,
} from "@/lib/projects-api";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { ApiError, formatApiErrorDetail } from "@/lib/api";
import { copyTextToClipboard, mcpEventsUrl } from "@/lib/clipboard";
import { pluralEn } from "@/lib/pluralize";
import { glassSurfaceClasses } from "@/lib/glass";
import { MYCONTEXT_CATALOG_TOOL_NAME } from "@/lib/mcp-tool-names";
import { cn } from "@/lib/utils";
import type { DashboardCapabilityUsage, ProjectCatalog } from "@/lib/types";

const MarkdownPreview = dynamic(
  () =>
    import("@/components/dashboard/markdown-preview").then(
      (module) => module.MarkdownPreview,
    ),
  {
    loading: () => (
      <p role="status" className="text-muted-foreground text-xs">
        Loading preview…
      </p>
    ),
  },
);

const CATALOG_MARKDOWN_MAX_CHARS = 512 * 1024;

const CODE_BLOCK_SURFACE =
  "rounded-lg border border-border/60 bg-muted/35 dark:bg-muted/20";

type CapabilityKind = "Tool" | "Resource" | "Prompt";
type CapabilityFilter = "all" | "tool" | "resource" | "prompt";
export type McpCatalogView = "all" | "catalog" | "connect";

interface CapabilityRowItem {
  id: string;
  kind: CapabilityKind;
  filterKey: Exclude<CapabilityFilter, "all">;
  name: string;
  identifier: string;
  description: string | null;
  usage: DashboardCapabilityUsage | undefined;
  isDiscovery: boolean;
  invokeFirst: boolean;
  useWhen: string[];
  avoidWhen: string[];
  failureModes: string[];
  inputSchemaJson: string | null;
  sampleRpc: string;
  copyLabel: string;
  copyValue: string;
  copySuccessMessage: string;
}

function mcpHostOrigin(mcpUrl: string): string | null {
  try {
    return new URL(mcpUrl).origin;
  } catch {
    return null;
  }
}

function capabilityUsageMapKey(kind: string, key: string): string {
  return `${kind}\u001e${key}`;
}

function lookupCapabilityUsage(
  map: Map<string, DashboardCapabilityUsage>,
  kind: string,
  key: string,
): DashboardCapabilityUsage | undefined {
  return map.get(capabilityUsageMapKey(kind, key));
}

function sampleToolsCall(name: string) {
  return JSON.stringify(
    {
      jsonrpc: "2.0",
      id: 2,
      method: "tools/call",
      params: {
        name,
        arguments: {},
      },
    },
    null,
    2,
  );
}

function sampleResourcesRead(uri: string) {
  return JSON.stringify(
    {
      jsonrpc: "2.0",
      id: 2,
      method: "resources/read",
      params: { uri },
    },
    null,
    2,
  );
}

function samplePromptsGet(name: string) {
  return JSON.stringify(
    {
      jsonrpc: "2.0",
      id: 2,
      method: "prompts/get",
      params: { name, arguments: {} },
    },
    null,
    2,
  );
}

function kindBadgeClasses(kind: CapabilityKind) {
  switch (kind) {
    case "Tool":
      return "border-blue-500/25 bg-blue-500/10 text-blue-700 dark:text-blue-300";
    case "Resource":
      return "border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300";
    case "Prompt":
      return "border-violet-500/25 bg-violet-500/10 text-violet-700 dark:text-violet-300";
  }
}

function formatSchema(raw: string | null | undefined): string | null {
  if (!raw?.trim()) return null;
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw.trim();
  }
}

function CopyableCodeBlock({
  label,
  code,
  copyLabel = "Copy",
  copySuccess = "Copied to clipboard",
  maxHeightClass = "max-h-56",
}: {
  label?: string;
  code: string;
  copyLabel?: string;
  copySuccess?: string;
  maxHeightClass?: string;
}) {
  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between gap-2">
        {label ? (
          <span className="text-muted-foreground text-xs font-medium">
            {label}
          </span>
        ) : (
          <span />
        )}
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-7 px-2.5 text-xs"
          onClick={() =>
            void copyTextToClipboard(code, {
              success: copySuccess,
              error: "Could not copy snippet",
            })
          }
        >
          <CopyIcon className="mr-1 h-3 w-3" aria-hidden />
          {copyLabel}
        </Button>
      </div>
      <pre
        className={cn(
          CODE_BLOCK_SURFACE,
          maxHeightClass,
          "overflow-auto p-3 font-mono text-xs leading-relaxed",
        )}
      >
        {code}
      </pre>
    </div>
  );
}

function CatalogWorkspace({
  projectId,
  data,
  capabilityUsageByTarget,
  dashboardMetricsFetched,
}: {
  projectId: string;
  data: ProjectCatalog;
  capabilityUsageByTarget: Map<string, DashboardCapabilityUsage>;
  dashboardMetricsFetched: boolean;
}) {
  const queryClient = useQueryClient();
  const [draft, setDraft] = useState("");
  const [saveError, setSaveError] = useState<string | null>(null);
  const [catalogEditorOpen, setCatalogEditorOpen] = useState(false);
  const [previewExpanded, setPreviewExpanded] = useState(true);
  const [filter, setFilter] = useState<CapabilityFilter>("all");
  const [expandedIds, setExpandedIds] = useState<Record<string, boolean>>({});

  const catalogOverrideKey = data.catalog_markdown_override ?? "";
  const catalogSyncKey = useMemo(
    () =>
      `${projectId}:${data.catalog_markdown ?? ""}:${data.catalog_markdown_generated ?? ""}:${catalogOverrideKey}`,
    [projectId, data.catalog_markdown, data.catalog_markdown_generated, catalogOverrideKey],
  );

  const [prevCatalogSyncKey, setPrevCatalogSyncKey] = useState("");
  if (catalogSyncKey !== prevCatalogSyncKey) {
    setPrevCatalogSyncKey(catalogSyncKey);
    setDraft(data.catalog_markdown ?? "");
  }

  const saveMutation = useMutation({
    mutationFn: async () => {
      const trimmedDraft = draft.trim();
      const trimmedGen = (
        data.catalog_markdown_generated ??
        data.catalog_markdown ??
        ""
      ).trim();
      const markdown = trimmedDraft === trimmedGen ? "" : trimmedDraft;
      if (markdown.length > CATALOG_MARKDOWN_MAX_CHARS) {
        throw new Error(
          `Catalog markdown must be ${CATALOG_MARKDOWN_MAX_CHARS.toLocaleString()} characters or fewer`,
        );
      }
      return updateProjectCatalogMarkdown(projectId, { markdown });
    },
    onSuccess: () => {
      setSaveError(null);
      setCatalogEditorOpen(false);
      void queryClient.invalidateQueries({
        queryKey: ["project-catalog", projectId],
      });
    },
    onError: (e: unknown) => {
      setSaveError(
        e instanceof ApiError
          ? formatApiErrorDetail(e.body) || e.message
          : e instanceof Error
            ? e.message
            : String(e),
      );
    },
  });

  const restoreMutation = useMutation({
    mutationFn: () => updateProjectCatalogMarkdown(projectId, { markdown: "" }),
    onSuccess: () => {
      setSaveError(null);
      setCatalogEditorOpen(false);
      void queryClient.invalidateQueries({
        queryKey: ["project-catalog", projectId],
      });
    },
    onError: (e: unknown) => {
      setSaveError(
        e instanceof ApiError
          ? formatApiErrorDetail(e.body) || e.message
          : e instanceof Error
            ? e.message
            : String(e),
      );
    },
  });

  const catalogToolUsage = lookupCapabilityUsage(
    capabilityUsageByTarget,
    "tool",
    MYCONTEXT_CATALOG_TOOL_NAME,
  );

  const capabilities = useMemo<CapabilityRowItem[]>(() => {
    const toolItems: CapabilityRowItem[] = data.tools.map((t) => ({
      id: `tool:${t.name}`,
      kind: "Tool",
      filterKey: "tool",
      name: t.name,
      identifier: t.name,
      description: t.description ?? null,
      usage: lookupCapabilityUsage(capabilityUsageByTarget, "tool", t.name),
      isDiscovery: t.name === MYCONTEXT_CATALOG_TOOL_NAME,
      invokeFirst: false,
      useWhen: [],
      avoidWhen: [],
      failureModes: [],
      inputSchemaJson: formatSchema(t.input_schema_json),
      sampleRpc: sampleToolsCall(t.name),
      copyLabel: "Copy name",
      copyValue: t.name,
      copySuccessMessage: "Tool name copied",
    }));

    const resourceItems: CapabilityRowItem[] = data.resources.map((r) => ({
      id: `resource:${r.uri}`,
      kind: "Resource",
      filterKey: "resource",
      name: r.name?.trim() || r.uri,
      identifier: r.uri,
      description: r.description ?? null,
      usage: lookupCapabilityUsage(capabilityUsageByTarget, "resource", r.uri),
      isDiscovery: false,
      invokeFirst: r.invoke_first === true,
      useWhen: r.use_when ?? [],
      avoidWhen: r.avoid_when ?? [],
      failureModes: r.failure_modes ?? [],
      inputSchemaJson: null,
      sampleRpc: sampleResourcesRead(r.uri),
      copyLabel: "Copy URI",
      copyValue: r.uri,
      copySuccessMessage: "Resource URI copied",
    }));

    const promptItems: CapabilityRowItem[] = data.prompts.map((p) => ({
      id: `prompt:${p.name}`,
      kind: "Prompt",
      filterKey: "prompt",
      name: p.name,
      identifier: p.name,
      description: p.description ?? null,
      usage: lookupCapabilityUsage(capabilityUsageByTarget, "prompt", p.name),
      isDiscovery: false,
      invokeFirst: false,
      useWhen: [],
      avoidWhen: [],
      failureModes: [],
      inputSchemaJson: null,
      sampleRpc: samplePromptsGet(p.name),
      copyLabel: "Copy name",
      copyValue: p.name,
      copySuccessMessage: "Prompt name copied",
    }));

    return [...toolItems, ...resourceItems, ...promptItems];
  }, [data.tools, data.resources, data.prompts, capabilityUsageByTarget]);

  const filteredCapabilities = useMemo(() => {
    if (filter === "all") return capabilities;
    return capabilities.filter((item) => item.filterKey === filter);
  }, [capabilities, filter]);

  const hasCustomOverride = Boolean(
    data.catalog_markdown_override?.trim().length,
  );
  const trimmedDraft = draft.trim();
  const catalogMarkdownGenerated =
    data.catalog_markdown_generated ?? data.catalog_markdown ?? "";
  const trimmedGen = catalogMarkdownGenerated.trim();
  const wouldSendEmpty = trimmedDraft === trimmedGen;
  const customTooLong =
    !wouldSendEmpty && trimmedDraft.length > CATALOG_MARKDOWN_MAX_CHARS;
  const catalogDirty = trimmedDraft !== (data.catalog_markdown ?? "").trim();
  const catalogSaving = saveMutation.isPending || restoreMutation.isPending;

  const liveCatalogMarkdown = data.catalog_markdown ?? "";
  const catalogPreviewEmpty = !liveCatalogMarkdown.trim();

  const skillToolsCount = data.tools.filter(
    (t) => t.name !== MYCONTEXT_CATALOG_TOOL_NAME,
  ).length;
  const totalSkillCapabilities =
    skillToolsCount + data.resources.length + data.prompts.length;

  function toggleRow(id: string) {
    setExpandedIds((prev) => ({ ...prev, [id]: !prev[id] }));
  }

  const filterTabs: Array<{
    key: CapabilityFilter;
    label: string;
    count: number;
  }> = [
    { key: "all", label: "All", count: capabilities.length },
    { key: "tool", label: "Tools", count: data.tools.length },
    { key: "resource", label: "Resources", count: data.resources.length },
    { key: "prompt", label: "Prompts", count: data.prompts.length },
  ];

  return (
    <div className="space-y-4">
      <section
        className={glassSurfaceClasses(
          "subtle",
          "space-y-3 rounded-xl p-4 sm:p-5",
        )}
        aria-labelledby="mcp-catalog-heading"
      >
        <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <h2
                id="mcp-catalog-heading"
                className="text-base leading-snug font-medium text-foreground"
              >
                Catalog Markdown
              </h2>
              <Badge variant={hasCustomOverride ? "default" : "secondary"}>
                {hasCustomOverride ? "Custom" : "Auto-generated"}
              </Badge>
              {dashboardMetricsFetched ? (
                <span className="text-muted-foreground text-xs tabular-nums">
                  Catalog hits (7d):{" "}
                  <span className="text-foreground font-medium">
                    {catalogToolUsage
                      ? catalogToolUsage.invocations_last_7d.toLocaleString()
                      : "0"}
                  </span>
                </span>
              ) : null}
            </div>
            <p className="text-muted-foreground text-xs leading-relaxed">
              Returned by{" "}
              <code className="font-mono text-foreground/90">
                {MYCONTEXT_CATALOG_TOOL_NAME}
              </code>
              {data.release_id ? (
                <>
                  {" "}
                  for active release{" "}
                  <code className="font-mono text-foreground/90">
                    {data.release_id.slice(0, 8)}
                  </code>
                  {data.release_status ? ` (${data.release_status})` : ""} ·{" "}
                  {totalSkillCapabilities}{" "}
                  {pluralEn(
                    totalSkillCapabilities,
                    "skill capability",
                    "skill capabilities",
                  )}
                  .
                </>
              ) : (
                " — no active release yet. Connect a repository, sync, and activate a ready release."
              )}
            </p>
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={catalogPreviewEmpty}
              onClick={() =>
                void copyTextToClipboard(liveCatalogMarkdown, {
                  success: "Catalog markdown copied",
                  error: "Could not copy markdown",
                })
              }
            >
              <CopyIcon className="mr-1 h-3.5 w-3.5" aria-hidden />
              Copy Markdown
            </Button>
            <Button
              type="button"
              size="sm"
              onClick={() => {
                setSaveError(null);
                setCatalogEditorOpen(true);
              }}
            >
              <PencilIcon className="mr-1 h-3.5 w-3.5" aria-hidden />
              Edit Catalog Markdown…
            </Button>
          </div>
        </div>

        <div className="space-y-1.5">
          <div className="flex items-center justify-between gap-2">
            <button
              type="button"
              onClick={() => setPreviewExpanded((prev) => !prev)}
              aria-expanded={previewExpanded}
              className="text-muted-foreground hover:text-foreground inline-flex items-center gap-1 text-xs font-medium transition-colors"
            >
              {previewExpanded ? (
                <ChevronDownIcon className="h-3.5 w-3.5" aria-hidden />
              ) : (
                <ChevronRightIcon className="h-3.5 w-3.5" aria-hidden />
              )}
              Live preview
            </button>
            {catalogDirty ? (
              <span className="text-amber-700 text-xs dark:text-amber-400">
                Unsaved edits in editor
              </span>
            ) : null}
          </div>

          {previewExpanded ? (
            <div
              className={cn(
                "max-h-28 overflow-auto rounded-lg p-3",
                CODE_BLOCK_SURFACE,
              )}
            >
              {catalogPreviewEmpty ? (
                <span className="text-muted-foreground text-xs leading-relaxed">
                  No catalog markdown yet. Activate a release or open the editor
                  to provide custom instructions.
                </span>
              ) : (
                <MarkdownPreview markdown={liveCatalogMarkdown} />
              )}
            </div>
          ) : null}
        </div>

        <Dialog
          open={catalogEditorOpen}
          onOpenChange={(open) => {
            setCatalogEditorOpen(open);
            if (!open) setSaveError(null);
          }}
        >
          <DialogContent
            showCloseButton
            className="flex h-[min(90vh,calc(100vh-2rem))] max-h-[min(90vh,calc(100vh-2rem))] w-full flex-col gap-0 overflow-hidden p-0 sm:max-w-[min(56rem,calc(100vw-2rem))]"
          >
            <DialogHeader className="shrink-0 space-y-2 border-b border-border/50 px-4 py-3">
              <DialogTitle>Edit Catalog Markdown</DialogTitle>
              <DialogDescription>
                Markdown returned by{" "}
                <code className="font-mono text-xs">
                  {MYCONTEXT_CATALOG_TOOL_NAME}
                </code>
                . Saving text identical to the auto-generated catalog clears the
                custom override.
              </DialogDescription>
            </DialogHeader>
            <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-hidden px-4 py-3">
              <Label
                htmlFor={`mcp-catalog-md-${projectId}`}
                className="sr-only"
              >
                Catalog Markdown
              </Label>
              <div
                className={cn(
                  "flex min-h-0 flex-1 flex-col overflow-hidden rounded-lg p-3",
                  glassSurfaceClasses("default"),
                )}
              >
                <textarea
                  id={`mcp-catalog-md-${projectId}`}
                  value={draft}
                  onChange={(e) => {
                    setSaveError(null);
                    setDraft(e.target.value);
                  }}
                  spellCheck={false}
                  aria-invalid={customTooLong}
                  className={cn(
                    "min-h-[min(50vh,26rem)] w-full flex-1 resize-y rounded-md border border-input/80 bg-transparent px-2.5 py-2 font-mono text-xs",
                    "placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50",
                    "outline-none dark:bg-input/20",
                    customTooLong &&
                      "border-destructive focus-visible:border-destructive",
                  )}
                />
              </div>
              <div className="text-muted-foreground flex flex-wrap items-center justify-between gap-2 text-xs">
                <span>
                  {trimmedDraft.length.toLocaleString()} /{" "}
                  {CATALOG_MARKDOWN_MAX_CHARS.toLocaleString()} characters
                </span>
                {customTooLong ? (
                  <span className="text-destructive font-medium">
                    Too long to save
                  </span>
                ) : null}
              </div>
              {saveError ? (
                <p className="text-destructive text-xs">{saveError}</p>
              ) : null}
            </div>
            <DialogFooter className="mx-0 mb-0 mt-0 shrink-0 border-t border-border/40 bg-background/35 px-4 py-3 supports-backdrop-filter:bg-background/22 sm:justify-end">
              <Button
                type="button"
                variant="outline"
                onClick={() => setCatalogEditorOpen(false)}
              >
                Cancel
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={catalogSaving || !hasCustomOverride}
                onClick={() => restoreMutation.mutate()}
              >
                Use Auto-Generated Catalog
              </Button>
              <Button
                type="button"
                disabled={
                  catalogSaving ||
                  !catalogDirty ||
                  customTooLong ||
                  (wouldSendEmpty && !hasCustomOverride)
                }
                onClick={() => saveMutation.mutate()}
              >
                Save Catalog Markdown
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </section>

      <section
        className={glassSurfaceClasses(
          "subtle",
          "space-y-4 rounded-xl p-4 sm:p-5",
        )}
        aria-labelledby="mcp-capabilities-heading"
      >
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="space-y-0.5">
            <h2
              id="mcp-capabilities-heading"
              className="text-base leading-snug font-medium text-foreground"
            >
              Capabilities
            </h2>
            <p className="text-muted-foreground text-xs">
              Expand any row to inspect routing hints and sample JSON-RPC calls.
            </p>
          </div>
          <div
            className="flex flex-wrap items-center gap-1.5"
            role="group"
            aria-label="Filter capabilities"
          >
            {filterTabs.map((item) => {
              const active = filter === item.key;
              return (
                <button
                  key={item.key}
                  type="button"
                  onClick={() => setFilter(item.key)}
                  aria-pressed={active}
                  className={cn(
                    "inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors",
                    active
                      ? "border-foreground/20 bg-foreground text-background"
                      : "border-border/60 bg-background/40 text-muted-foreground hover:text-foreground",
                  )}
                >
                  <span>{item.label}</span>
                  <span
                    className={cn(
                      "tabular-nums text-[11px]",
                      active ? "opacity-80" : "opacity-70",
                    )}
                  >
                    {item.count}
                  </span>
                </button>
              );
            })}
          </div>
        </div>

        {filteredCapabilities.length === 0 ? (
          <p className="text-muted-foreground py-4 text-center text-sm">
            No capabilities match this filter in the active release.
          </p>
        ) : (
          <div className="space-y-2">
            {filteredCapabilities.map((item) => {
              const expanded = Boolean(expandedIds[item.id]);
              const hasRoutingHints =
                item.useWhen.length > 0 ||
                item.avoidWhen.length > 0 ||
                item.failureModes.length > 0;

              return (
                <div
                  key={item.id}
                  className={cn(
                    "rounded-lg border border-border/55 bg-background/35 transition-colors supports-backdrop-filter:bg-background/20",
                    expanded && "border-border/80 bg-background/50",
                  )}
                >
                  <div className="flex items-start gap-2 p-3 sm:items-center">
                    <button
                      type="button"
                      onClick={() => toggleRow(item.id)}
                      aria-expanded={expanded}
                      className="flex min-w-0 flex-1 items-start gap-2.5 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring sm:items-center"
                    >
                      <span className="text-muted-foreground mt-0.5 shrink-0 sm:mt-0">
                        {expanded ? (
                          <ChevronDownIcon className="h-4 w-4" aria-hidden />
                        ) : (
                          <ChevronRightIcon className="h-4 w-4" aria-hidden />
                        )}
                      </span>
                      <div className="min-w-0 flex-1 space-y-1">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span
                            className={cn(
                              "inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-medium leading-none",
                              kindBadgeClasses(item.kind),
                            )}
                          >
                            {item.kind}
                          </span>
                          {item.isDiscovery ? (
                            <Badge variant="secondary" className="text-[11px]">
                              Discovery
                            </Badge>
                          ) : null}
                          {item.invokeFirst ? (
                            <Badge variant="secondary" className="text-[11px]">
                              Invoke first
                            </Badge>
                          ) : null}
                          <span className="min-w-0 truncate font-mono text-xs font-medium text-foreground">
                            {item.name}
                          </span>
                        </div>
                        {item.identifier !== item.name ? (
                          <p className="text-muted-foreground truncate font-mono text-[11px]">
                            {item.identifier}
                          </p>
                        ) : null}
                        {item.description ? (
                          <p className="text-muted-foreground line-clamp-1 text-xs">
                            {item.description}
                          </p>
                        ) : null}
                      </div>
                    </button>

                    <div className="flex shrink-0 items-center gap-2">
                      <span className="text-muted-foreground hidden text-xs tabular-nums sm:inline">
                        {item.usage
                          ? `${item.usage.invocations_last_7d.toLocaleString()} / 7d`
                          : "—"}
                      </span>
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        className="h-7 px-2 text-xs"
                        onClick={(e) => {
                          e.stopPropagation();
                          void copyTextToClipboard(item.copyValue, {
                            success: item.copySuccessMessage,
                            error: "Could not copy",
                          });
                        }}
                      >
                        <CopyIcon className="mr-1 h-3 w-3" aria-hidden />
                        {item.copyLabel}
                      </Button>
                    </div>
                  </div>

                  {expanded ? (
                    <div className="space-y-3 border-t border-border/50 px-4 py-3 text-xs">
                      {item.description ? (
                        <p className="text-muted-foreground leading-relaxed">
                          {item.description}
                        </p>
                      ) : null}

                      <div className="text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 tabular-nums">
                        <span>
                          Usage (7d):{" "}
                          <span className="text-foreground font-medium">
                            {item.usage
                              ? `${item.usage.invocations_last_7d.toLocaleString()} ${pluralEn(item.usage.invocations_last_7d, "call", "calls")} · ${item.usage.successful_last_7d.toLocaleString()} successful`
                              : "No calls recorded"}
                          </span>
                        </span>
                        {item.identifier !== item.name ? (
                          <span className="break-all font-mono">
                            URI: {item.identifier}
                          </span>
                        ) : null}
                      </div>

                      {item.kind === "Resource" ? (
                        hasRoutingHints ? (
                          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                            {item.useWhen.length > 0 ? (
                              <div className="space-y-1">
                                <p className="font-medium text-foreground">
                                  Use when
                                </p>
                                <ul className="text-muted-foreground list-inside list-disc space-y-0.5">
                                  {item.useWhen.map((line) => (
                                    <li key={line}>{line}</li>
                                  ))}
                                </ul>
                              </div>
                            ) : null}
                            {item.avoidWhen.length > 0 ? (
                              <div className="space-y-1">
                                <p className="font-medium text-foreground">
                                  Skip when
                                </p>
                                <ul className="text-muted-foreground list-inside list-disc space-y-0.5">
                                  {item.avoidWhen.map((line) => (
                                    <li key={line}>{line}</li>
                                  ))}
                                </ul>
                              </div>
                            ) : null}
                            {item.failureModes.length > 0 ? (
                              <div className="space-y-1 sm:col-span-2 lg:col-span-1">
                                <p className="font-medium text-foreground">
                                  Failure modes
                                </p>
                                <ul className="text-muted-foreground list-inside list-disc space-y-0.5">
                                  {item.failureModes.map((line) => (
                                    <li key={line}>{line}</li>
                                  ))}
                                </ul>
                              </div>
                            ) : null}
                          </div>
                        ) : (
                          <p className="text-muted-foreground">
                            No routing hints yet. Add{" "}
                            <code className="font-mono">use_when</code>,{" "}
                            <code className="font-mono">avoid_when</code>, or{" "}
                            <code className="font-mono">failure_modes</code> in{" "}
                            <code className="font-mono">SKILL.md</code> front
                            matter and re-sync.
                          </p>
                        )
                      ) : null}

                      <CopyableCodeBlock
                        label="Sample JSON-RPC request"
                        code={item.sampleRpc}
                        copyLabel="Copy RPC JSON"
                        copySuccess="Sample RPC JSON copied"
                        maxHeightClass="max-h-44"
                      />

                      {item.inputSchemaJson ? (
                        <details>
                          <summary className="text-muted-foreground hover:text-foreground cursor-pointer font-medium">
                            Input schema
                          </summary>
                          <pre
                            className={cn(
                              CODE_BLOCK_SURFACE,
                              "mt-2 max-h-44 overflow-auto p-3 font-mono text-xs leading-relaxed",
                            )}
                          >
                            {item.inputSchemaJson}
                          </pre>
                        </details>
                      ) : null}
                    </div>
                  ) : null}
                </div>
              );
            })}
          </div>
        )}
      </section>
    </div>
  );
}

function ConnectWorkspace({ data }: { data: ProjectCatalog }) {
  const url = data.mcp_url ?? null;
  const displayUrl = url ?? "https://your-mcp-host/mcp";
  const eventsUrl = url ? mcpEventsUrl(url) : null;
  const oauthOnHost = data.mcp_oauth_enabled === true;
  const oauthOrigin = url ? mcpHostOrigin(url) : null;

  const claudeCodeSnippet = oauthOnHost
    ? `claude mcp add --transport http mycontext ${displayUrl}`
    : `claude mcp add --transport http mycontext ${displayUrl} \\\n  --header "Authorization: Bearer <YOUR_API_KEY>"`;

  const mcpJsonSnippet = JSON.stringify(
    {
      mcpServers: {
        mycontext: {
          url: displayUrl,
          headers: {
            Authorization: "Bearer <YOUR_API_KEY>",
          },
        },
      },
    },
    null,
    2,
  );

  const oauthDiscoverySnippet = oauthOrigin
    ? [
        `Protected resource:    ${oauthOrigin}/.well-known/oauth-protected-resource`,
        `Authorization server:  ${oauthOrigin}/.well-known/oauth-authorization-server`,
        `Authorize (PKCE):      ${oauthOrigin}/authorize`,
        `Token endpoint:        ${oauthOrigin}/token`,
      ].join("\n")
    : "Configure a custom domain or server base domain to view host OAuth discovery URLs.";

  const sampleInitialize = JSON.stringify(
    {
      jsonrpc: "2.0",
      id: 1,
      method: "initialize",
      params: {
        protocolVersion: "2024-11-05",
        capabilities: {},
        clientInfo: { name: "example", version: "1.0.0" },
      },
    },
    null,
    2,
  );

  const sampleCatalogToolsCall = sampleToolsCall(MYCONTEXT_CATALOG_TOOL_NAME);

  const sampleInitializeResponse = JSON.stringify(
    {
      jsonrpc: "2.0",
      id: 1,
      result: {
        protocolVersion: "2024-11-05",
        capabilities: {
          tools: { listChanged: true },
          resources: { subscribe: true, listChanged: true },
          prompts: { listChanged: true },
        },
        serverInfo: {
          name: "MyContextProtocol",
          version: "1.0.0",
          title: "MyContextProtocol — Your project",
          description: "Hosted MCP skills for this project.",
        },
        instructions: `You are connected to MyContextProtocol…\nDiscovery: call tool \`${MYCONTEXT_CATALOG_TOOL_NAME}\` first…`,
      },
    },
    null,
    2,
  );

  return (
    <div className="space-y-4">
      <section
        className={glassSurfaceClasses(
          "subtle",
          "space-y-3 rounded-xl p-4 sm:p-5",
        )}
        aria-labelledby="mcp-endpoints-heading"
      >
        <h2
          id="mcp-endpoints-heading"
          className="text-base leading-snug font-medium text-foreground"
        >
          Endpoints
        </h2>
        <div className="grid gap-3 md:grid-cols-3">
          <div className={cn(CODE_BLOCK_SURFACE, "space-y-1.5 p-3")}>
            <div className="flex items-center justify-between gap-2">
              <span className="text-muted-foreground text-xs font-medium">
                MCP URL
              </span>
              {url ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-6 px-2 text-xs"
                  onClick={() =>
                    void copyTextToClipboard(url, {
                      success: "MCP URL copied to clipboard",
                      error: "Could not copy MCP URL",
                    })
                  }
                >
                  <CopyIcon className="mr-1 h-3 w-3" aria-hidden />
                  Copy
                </Button>
              ) : null}
            </div>
            <p className="break-all font-mono text-xs text-foreground">
              {url ?? "Not configured yet — verify a custom domain in Settings."}
            </p>
          </div>

          <div className={cn(CODE_BLOCK_SURFACE, "space-y-1.5 p-3")}>
            <div className="flex items-center justify-between gap-2">
              <span className="text-muted-foreground text-xs font-medium">
                Events SSE URL
              </span>
              {eventsUrl ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-6 px-2 text-xs"
                  onClick={() =>
                    void copyTextToClipboard(eventsUrl, {
                      success: "MCP events URL copied",
                      error: "Could not copy events URL",
                    })
                  }
                >
                  <CopyIcon className="mr-1 h-3 w-3" aria-hidden />
                  Copy
                </Button>
              ) : null}
            </div>
            <p className="break-all font-mono text-xs text-foreground">
              {eventsUrl ?? "Available once an MCP URL is configured."}
            </p>
          </div>

          <div className={cn(CODE_BLOCK_SURFACE, "space-y-1.5 p-3")}>
            <div className="flex items-center justify-between gap-2">
              <span className="text-muted-foreground text-xs font-medium">
                Discovery tool
              </span>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-6 px-2 text-xs"
                onClick={() =>
                  void copyTextToClipboard(MYCONTEXT_CATALOG_TOOL_NAME, {
                    success: "Tool name copied",
                    error: "Could not copy tool name",
                  })
                }
              >
                <CopyIcon className="mr-1 h-3 w-3" aria-hidden />
                Copy
              </Button>
            </div>
            <p className="break-all font-mono text-xs text-foreground">
              {MYCONTEXT_CATALOG_TOOL_NAME}
            </p>
          </div>
        </div>
      </section>

      <section
        className={glassSurfaceClasses(
          "subtle",
          "space-y-4 rounded-xl p-4 sm:p-5",
        )}
        aria-labelledby="mcp-connect-heading"
      >
        <div className="space-y-1">
          <h2
            id="mcp-connect-heading"
            className="text-base leading-snug font-medium text-foreground"
          >
            Connect to MCP
          </h2>
          <p className="text-muted-foreground text-xs leading-relaxed">
            {oauthOnHost
              ? "Authenticate with an API key (API Keys tab) or a host OAuth token, then call initialize and mycontext_catalog."
              : "Create an API key in the API Keys tab, then connect over HTTP JSON-RPC using Bearer authentication."}
          </p>
        </div>

        <Tabs defaultValue="claude-code" className="space-y-3">
          <TabsList className="max-w-full justify-start overflow-x-auto">
            <TabsTrigger value="claude-code" className="shrink-0">
              Claude Code
            </TabsTrigger>
            <TabsTrigger value="mcp-json" className="shrink-0">
              mcp.json
            </TabsTrigger>
            <TabsTrigger value="oauth-host" className="shrink-0">
              OAuth Host
            </TabsTrigger>
            <TabsTrigger value="json-rpc" className="shrink-0">
              JSON-RPC
            </TabsTrigger>
          </TabsList>

          <TabsContent value="claude-code" className="space-y-3 pt-1">
            <p className="text-muted-foreground text-xs leading-relaxed">
              {oauthOnHost
                ? "Add this project as an HTTP MCP server, then run /mcp in Claude Code to complete OAuth sign-in."
                : "Add this project as an HTTP MCP server with a project API key from the API Keys tab."}
            </p>
            <CopyableCodeBlock
              label="Terminal command"
              code={claudeCodeSnippet}
              copyLabel="Copy command"
              copySuccess="Claude Code command copied"
            />
          </TabsContent>

          <TabsContent value="mcp-json" className="space-y-3 pt-1">
            <p className="text-muted-foreground text-xs leading-relaxed">
              Add this server entry to your client&apos;s{" "}
              <code className="font-mono">mcp.json</code> (Cursor, Windsurf, VS
              Code, or Claude Desktop) with an API key from the API Keys tab.
            </p>
            <CopyableCodeBlock
              label="mcp.json snippet"
              code={mcpJsonSnippet}
              copyLabel="Copy JSON"
              copySuccess="mcp.json snippet copied"
            />
          </TabsContent>

          <TabsContent value="oauth-host" className="space-y-3 pt-1">
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant={oauthOnHost ? "default" : "secondary"}>
                {oauthOnHost ? "MCP OAuth enabled" : "API key auth only"}
              </Badge>
              <span className="text-muted-foreground text-xs">
                {oauthOnHost
                  ? "Interactive clients use authorization code + PKCE on this MCP host; send Bearer access tokens."
                  : "OAuth host endpoints are not enabled on this deployment; authenticate with an API key."}
              </span>
            </div>
            <CopyableCodeBlock
              label="OAuth discovery & token endpoints"
              code={oauthDiscoverySnippet}
              copyLabel="Copy endpoints"
              copySuccess="OAuth endpoints copied"
            />
            <details className="rounded-lg border border-border/55 bg-background/30 px-3 py-2 text-xs">
              <summary className="cursor-pointer font-medium text-foreground">
                OAuth troubleshooting &amp; WSL2 notes
              </summary>
              <div className="text-muted-foreground mt-2 space-y-2 leading-relaxed">
                <p>
                  For Claude Code, pass{" "}
                  <code className="font-mono">--callback-port</code> if your
                  OAuth redirect setup requires a fixed localhost port. If the
                  browser cannot reach Claude&apos;s local callback, paste the
                  full callback URL back into Claude Code. Claude.ai Custom
                  Connectors should use the full HTTPS MCP URL.
                </p>
                <p>
                  If authentication fails, verify that protected-resource
                  metadata, authorization-server metadata, dynamic registration
                  scopes, and token responses all agree on{" "}
                  <code className="font-mono">mcp:invoke</code>. For custom
                  domains, confirm the public scheme and host match the URL the
                  client uses.
                </p>
                <p>
                  Machine clients can use{" "}
                  <code className="font-mono">client_credentials</code> on{" "}
                  <code className="font-mono">POST /token</code> when a
                  confidential client is registered. On WSL2, default NAT
                  networking can prevent a Windows browser from reaching a WSL
                  localhost callback.
                </p>
              </div>
            </details>
          </TabsContent>

          <TabsContent value="json-rpc" className="space-y-3 pt-1">
            <p className="text-muted-foreground text-xs leading-relaxed">
              Send <code className="font-mono">POST</code> requests with{" "}
              <code className="font-mono">
                Authorization: Bearer &lt;token&gt;
              </code>
              . Call <code className="font-mono">initialize</code>, then invoke{" "}
              <code className="font-mono">{MYCONTEXT_CATALOG_TOOL_NAME}</code>{" "}
              for the full skill map. Optionally subscribe to{" "}
              <code className="font-mono">GET …/events</code> for SSE{" "}
              <code className="font-mono">list_changed</code> updates or check{" "}
              <code className="font-mono">X-MCP-Catalog-Revision</code>.
            </p>
            <div className="grid gap-3 lg:grid-cols-2">
              <CopyableCodeBlock
                label="1. Initialize request"
                code={sampleInitialize}
                copyLabel="Copy JSON"
                copySuccess="Initialize JSON copied"
                maxHeightClass="max-h-48"
              />
              <CopyableCodeBlock
                label={`2. Call ${MYCONTEXT_CATALOG_TOOL_NAME}`}
                code={sampleCatalogToolsCall}
                copyLabel="Copy JSON"
                copySuccess="tools/call JSON copied"
                maxHeightClass="max-h-48"
              />
            </div>
            <details className="rounded-lg border border-border/55 bg-background/30 px-3 py-2 text-xs">
              <summary className="cursor-pointer font-medium text-foreground">
                Example initialize response
              </summary>
              <div className="mt-2">
                <CopyableCodeBlock
                  code={sampleInitializeResponse}
                  copyLabel="Copy response"
                  copySuccess="Sample response copied"
                  maxHeightClass="max-h-52"
                />
              </div>
            </details>
          </TabsContent>
        </Tabs>
      </section>
    </div>
  );
}

interface McpCatalogSectionProps {
  projectId: string;
  view?: McpCatalogView;
}

export function McpCatalogSection({
  projectId,
  view = "catalog",
}: McpCatalogSectionProps) {
  const { data, isLoading, error } = useQuery({
    queryKey: ["project-catalog", projectId],
    queryFn: () => fetchProjectCatalog(projectId),
  });

  const needsMetrics = view === "catalog" || view === "all";
  const { data: projectMetrics, isFetched: dashboardMetricsFetched } = useQuery(
    {
      queryKey: ["project-dashboard-summary", projectId],
      queryFn: () => fetchProjectDashboardSummary(projectId),
      enabled: !!projectId && needsMetrics,
    },
  );

  const capabilityUsageByTarget = useMemo(() => {
    const rows = projectMetrics?.capability_usage_last_7d ?? [];
    const m = new Map<string, DashboardCapabilityUsage>();
    for (const r of rows) {
      m.set(capabilityUsageMapKey(r.kind, r.key), r);
    }
    return m;
  }, [projectMetrics?.capability_usage_last_7d]);

  if (isLoading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-40 w-full rounded-xl" />
        <Skeleton className="h-56 w-full rounded-xl" />
      </div>
    );
  }

  if (error) {
    return (
      <div className="space-y-2 rounded-xl border border-destructive/40 bg-destructive/5 p-4 text-sm">
        <p className="font-medium text-destructive">
          Could not load MCP catalog.
        </p>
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

  if (!data) {
    return null;
  }

  if (view === "connect") {
    return <ConnectWorkspace data={data} />;
  }

  if (view === "all") {
    return (
      <div className="space-y-6">
        <CatalogWorkspace
          projectId={projectId}
          data={data}
          capabilityUsageByTarget={capabilityUsageByTarget}
          dashboardMetricsFetched={dashboardMetricsFetched}
        />
        <ConnectWorkspace data={data} />
      </div>
    );
  }

  return (
    <CatalogWorkspace
      projectId={projectId}
      data={data}
      capabilityUsageByTarget={capabilityUsageByTarget}
      dashboardMetricsFetched={dashboardMetricsFetched}
    />
  );
}

export function McpCatalogPanel({ projectId }: { projectId: string }) {
  return <McpCatalogSection projectId={projectId} view="catalog" />;
}

export function McpConnectPanel({ projectId }: { projectId: string }) {
  return <McpCatalogSection projectId={projectId} view="connect" />;
}
