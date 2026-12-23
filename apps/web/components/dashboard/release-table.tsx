"use client";

import { useEffect, useRef, useState } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  fetchReleases,
  fetchCompiledSkills,
  activateRelease,
} from "@/lib/projects-api";
import {
  type McpMetadataFieldId,
  isDeepLinkableMcpFieldId,
} from "@/lib/mcp-metadata-editor-validation";
import {
  metadataHealthTier,
  mcpFocusFieldForBlockingSkill,
} from "@/lib/mcp-metadata-health";
import { ReleaseBodyChangesDialog } from "@/components/dashboard/release-body-changes-dialog";
import { ReleaseSkillMetadataDialog } from "@/components/dashboard/release-skill-metadata-dialog";
import { ReleaseValidationDialog } from "@/components/dashboard/release-validation-dialog";
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Badge, badgeVariants } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import type { ReleaseStatus } from "@/lib/types";
import { cn } from "@/lib/utils";
import { glassSurfaceClasses } from "@/lib/glass";
import { ApiError, formatApiErrorDetail } from "@/lib/api";
import { shortCommitLabel } from "@/lib/commit-display";
import { pluralEn } from "@/lib/pluralize";
import { formatLocalDateTime } from "@/lib/format-local-time";

function mcpBlockingPublishLabel(count: number): string {
  return `${count} ${pluralEn(count, "skill blocks MCP publish", "skills block MCP publish")}`;
}

function mcpNeedsReviewLabel(count: number): string {
  return `${count} ${pluralEn(count, "skill needs MCP review", "skills need MCP review")}`;
}

function mcpWarningOnlyMoreLabel(count: number): string {
  return `+ ${count} ${pluralEn(count, "more skill with warnings only", "more skills with warnings only")}`;
}

/** Skip one-shot URL→dialog hydration when we just synced the URL from an in-app navigation. */
const MCP_DEEP_LINK_UI_SKIP_KEY = "mcp-deep-link-from-ui";

function applyMcpDeepLinkToUrl(
  pathname: string,
  router: ReturnType<typeof useRouter>,
  current: Pick<URLSearchParams, "toString">,
  input: { releaseId: string; skillId: string; field: McpMetadataFieldId }
) {
  const p = new URLSearchParams(current.toString());
  p.set("tab", "releases");
  p.set("mcp_release", input.releaseId);
  p.set("mcp_skill", input.skillId);
  p.set("mcp_field", input.field);
  router.replace(`${pathname}?${p}`, { scroll: false });
}

function clearMcpDeepLinkFromUrl(
  pathname: string,
  router: ReturnType<typeof useRouter>,
  current: Pick<URLSearchParams, "toString">
) {
  const p = new URLSearchParams(current.toString());
  p.delete("mcp_release");
  p.delete("mcp_skill");
  p.delete("mcp_field");
  const qs = p.toString();
  router.replace(qs ? `${pathname}?${qs}` : pathname, { scroll: false });
}

interface ReleaseTableProps {
  projectId: string;
}

function statusVariant(status: ReleaseStatus) {
  switch (status) {
    case "ready":
      return "default";
    case "pending":
      return "secondary";
    case "failed":
      return "destructive";
    default:
      return "secondary";
  }
}

export function ReleaseTable({ projectId }: ReleaseTableProps) {
  // Reset dialog, mutation and error state when navigating between projects.
  return <ProjectReleaseTable key={projectId} projectId={projectId} />;
}

function ProjectReleaseTable({ projectId }: ReleaseTableProps) {
  const metadataNavigationGeneration = useRef(0);
  useEffect(() => () => {
    // Invalidate pending metadata navigation before this project leaves the page.
    metadataNavigationGeneration.current += 1;
  }, []);
  const [activationErrors, setActivationErrors] = useState<Record<string, {
    message: string;
    needsMetadataReview: boolean;
  }>>({});
  const queryClient = useQueryClient();
  const pathname = usePathname();
  const router = useRouter();
  const searchParams = useSearchParams();
  const [metaOpen, setMetaOpen] = useState(false);
  const [metaReleaseId, setMetaReleaseId] = useState<string | null>(null);
  const [validationOpen, setValidationOpen] = useState(false);
  const [validationCtx, setValidationCtx] = useState<{
    id: string;
    label: string;
    pipelineSummary: string | null;
  } | null>(null);
  const [bodyDiffOpen, setBodyDiffOpen] = useState(false);
  const [bodyDiffCtx, setBodyDiffCtx] = useState<{
    releaseId: string;
    label: string;
  } | null>(null);
  const [mcpInitialFocus, setMcpInitialFocus] = useState<{
    skillId: string;
    field: McpMetadataFieldId;
  } | null>(null);

  function openMcpToFirstBlockingSkill(releaseId: string) {
    const generation = metadataNavigationGeneration.current;
    void (async () => {
      try {
        const list = await queryClient.fetchQuery({
          queryKey: ["compiled-skills", projectId, releaseId],
          queryFn: () => fetchCompiledSkills(projectId, releaseId),
        });
        if (generation !== metadataNavigationGeneration.current) return;
        const firstRed = list.find((s) => metadataHealthTier(s) === "red");
        setMcpInitialFocus(
          firstRed
            ? {
                skillId: firstRed.id,
                field: mcpFocusFieldForBlockingSkill(firstRed),
              }
            : null,
        );
        setMetaReleaseId(releaseId);
        setMetaOpen(true);
        if (firstRed) {
          if (typeof sessionStorage !== "undefined") {
            sessionStorage.setItem(MCP_DEEP_LINK_UI_SKIP_KEY, "1");
          }
          applyMcpDeepLinkToUrl(pathname, router, searchParams, {
            releaseId,
            skillId: firstRed.id,
            field: mcpFocusFieldForBlockingSkill(firstRed),
          });
        }
      } catch {
        if (generation !== metadataNavigationGeneration.current) return;
        setMcpInitialFocus(null);
        setMetaReleaseId(releaseId);
        setMetaOpen(true);
      }
    })();
  }

  function openValidationDialog(release: {
    id: string;
    commit_sha: string;
    error_summary?: string | null;
  }) {
    setValidationCtx({
      id: release.id,
      label: shortCommitLabel(release.commit_sha),
      pipelineSummary: release.error_summary ?? null,
    });
    setValidationOpen(true);
  }

  function navigateFromValidationToMcp(target: {
    skillId: string | null;
    field: McpMetadataFieldId;
  }) {
    const rid = validationCtx?.id;
    if (!rid) return;
    if (typeof sessionStorage !== "undefined") {
      sessionStorage.setItem(MCP_DEEP_LINK_UI_SKIP_KEY, "1");
    }
    if (target.skillId) {
      setMcpInitialFocus({ skillId: target.skillId, field: target.field });
    } else {
      setMcpInitialFocus(null);
    }
    setMetaReleaseId(rid);
    setMetaOpen(true);
    setValidationOpen(false);
    if (target.skillId) {
      applyMcpDeepLinkToUrl(pathname, router, searchParams, {
        releaseId: rid,
        skillId: target.skillId,
        field: target.field,
      });
    } else {
      const p = new URLSearchParams(searchParams.toString());
      p.set("tab", "releases");
      router.replace(`${pathname}?${p}`, { scroll: false });
    }
  }

  useEffect(() => {
    if (typeof sessionStorage !== "undefined" && sessionStorage.getItem(MCP_DEEP_LINK_UI_SKIP_KEY)) {
      sessionStorage.removeItem(MCP_DEEP_LINK_UI_SKIP_KEY);
      return;
    }
    const rid = searchParams.get("mcp_release");
    const sid = searchParams.get("mcp_skill");
    const fieldRaw = searchParams.get("mcp_field");
    if (!rid || !sid || !fieldRaw || !isDeepLinkableMcpFieldId(fieldRaw)) return;
    if (metaOpen) return;
    // Translate URL deep-link params into open-dialog state once per change in
    // search params; the `metaOpen` guard above prevents re-entering after
    // the user closes the dialog. There is no external system to sync with.
    /* eslint-disable react-hooks/set-state-in-effect -- one-shot URL deep-link translation, guarded by metaOpen */
    setMetaReleaseId(rid);
    setMcpInitialFocus({ skillId: sid, field: fieldRaw });
    setMetaOpen(true);
    /* eslint-enable react-hooks/set-state-in-effect */
  }, [searchParams, metaOpen]);

  const { data: releases, isLoading } = useQuery({
    queryKey: ["releases", projectId],
    queryFn: () => fetchReleases(projectId),
  });

  const activateMutation = useMutation({
    mutationFn: (releaseId: string) => activateRelease(projectId, releaseId),
    onMutate: (releaseId) => {
      setActivationErrors((current) => {
        const next = { ...current };
        delete next[releaseId];
        return next;
      });
    },
    onError: (error, releaseId) => {
      const detail = error instanceof ApiError
        ? formatApiErrorDetail(error.body).trim()
        : "";
      setActivationErrors((current) => ({
        ...current,
        [releaseId]: {
          message: detail || "Could not activate this release. Try again.",
          needsMetadataReview:
            error instanceof ApiError && error.status === 400 &&
            detail.includes("compiled skills") && detail.includes("ready"),
        },
      }));
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["releases", projectId] });
      queryClient.invalidateQueries({
        queryKey: ["project-catalog", projectId],
      });
      queryClient.invalidateQueries({ queryKey: ["project", projectId] });
      queryClient.invalidateQueries({
        queryKey: ["project-dashboard-summary", projectId],
      });
      queryClient.invalidateQueries({
        queryKey: ["account-dashboard-summary"],
      });
    },
  });

  if (isLoading) {
    return <Skeleton className="h-48" />;
  }

  if (!releases || releases.length === 0) {
    return (
      <div
        className={glassSurfaceClasses(
          "subtle",
          "rounded-xl p-8 text-center text-sm text-muted-foreground",
        )}
      >
        No releases yet. Connect a repository and push to create your first
        release.
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <div className={glassSurfaceClasses("subtle", "overflow-hidden rounded-xl")}>
        <Table>
          <TableCaption className="sr-only">
            Project releases: commit, status, created time, pipeline errors, MCP
            metadata health summaries, and actions including activate and MCP
            metadata editor.
          </TableCaption>
          <TableHeader>
            <TableRow>
              <TableHead>Commit</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Created</TableHead>
              <TableHead>Error</TableHead>
              <TableHead className="text-right">Actions</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {releases.map((release) => {
              const errSummary = release.error_summary?.trim();
              const mcBlock = release.mcp_metadata_blocking_skills ?? 0;
              const mcWarn = release.mcp_metadata_warning_skills ?? 0;
              const hasMcpMetadataIssues = mcBlock > 0 || mcWarn > 0;
              const activationError = activationErrors[release.id];
              const useTopErrorCell =
                Boolean(errSummary) || mcBlock > 0 || Boolean(activationError);
              const bodyChanges = release.skill_body_changes_count ?? 0;

              return (
                <TableRow key={release.id}>
                  <TableCell className="font-mono text-sm align-middle">
                    <div className="flex flex-wrap items-center justify-start gap-1.5">
                      <span>{shortCommitLabel(release.commit_sha)}</span>
                      {bodyChanges > 0 ? (
                        <button
                          type="button"
                          className={cn(
                            badgeVariants({ variant: "outline" }),
                            "h-5 cursor-pointer px-1.5 text-[0.65rem] font-normal hover:bg-muted/80",
                          )}
                          onClick={() => {
                            setBodyDiffCtx({
                              releaseId: release.id,
                              label: shortCommitLabel(release.commit_sha),
                            });
                            setBodyDiffOpen(true);
                          }}
                          aria-label={`View ${bodyChanges} SKILL body ${pluralEn(bodyChanges, "change", "changes")} vs. prior release for ${shortCommitLabel(release.commit_sha)}`}
                        >
                          {bodyChanges}{" "}
                          {pluralEn(bodyChanges, "body change", "body changes")}
                        </button>
                      ) : null}
                    </div>
                  </TableCell>
                  <TableCell className="align-middle">
                    <div className="flex flex-wrap items-center justify-start gap-1.5">
                      <Badge variant={statusVariant(release.status)}>
                        {release.status}
                      </Badge>
                      {release.is_active ? (
                        <Badge
                          variant="default"
                          className="border border-primary/30 bg-primary/15 text-primary"
                        >
                          Active
                        </Badge>
                      ) : null}
                    </div>
                  </TableCell>
                  <TableCell className="text-muted-foreground align-middle text-sm">
                    {formatLocalDateTime(release.created_at)}
                  </TableCell>
                  <TableCell
                    className={cn(
                      "max-w-[14rem] whitespace-normal sm:max-w-[18rem]",
                      useTopErrorCell ? "align-top" : "align-middle",
                    )}
                  >
                    <div className="flex flex-col items-start gap-1.5 text-left">
                      {activationError ? (
                        <div
                          role="alert"
                          className="w-full space-y-2 rounded-md border border-destructive/40 bg-destructive/5 p-2.5 text-sm text-destructive"
                        >
                          <p className="whitespace-pre-wrap break-words">
                            <span className="font-medium">Activation failed.</span>{" "}
                            {activationError.message}
                          </p>
                          {activationError.needsMetadataReview ? (
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              onClick={() => openMcpToFirstBlockingSkill(release.id)}
                            >
                              Review MCP Metadata
                            </Button>
                          ) : null}
                        </div>
                      ) : null}
                      {errSummary ? (
                        <button
                          type="button"
                          onClick={() => openValidationDialog(release)}
                          className="group w-full max-w-full rounded-md text-left transition-colors hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring"
                        >
                          <p className="text-muted-foreground line-clamp-2 text-sm leading-snug whitespace-pre-wrap break-words">
                            {errSummary}
                          </p>
                          <span className="mt-0.5 inline-block text-xs font-medium text-primary underline-offset-4 group-hover:underline">
                            View Full Report
                          </span>
                        </button>
                      ) : release.status === "failed" ? (
                        <button
                          type="button"
                          onClick={() => openValidationDialog(release)}
                          className="text-left text-sm font-medium text-primary underline-offset-4 hover:underline"
                        >
                          View Details
                        </button>
                      ) : null}
                      {hasMcpMetadataIssues ? (
                        <>
                          {mcBlock > 0 ? (
                            <button
                              type="button"
                              onClick={() =>
                                openMcpToFirstBlockingSkill(release.id)
                              }
                              className={cn(
                                "w-fit max-w-full rounded-md border px-2.5 py-1.5 text-left text-xs leading-snug transition-colors",
                                "border-destructive/50 bg-destructive/10 text-destructive",
                                "hover:bg-destructive/15 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none",
                              )}
                            >
                              <p className="font-medium">
                                {mcpBlockingPublishLabel(mcBlock)}
                              </p>
                              {mcWarn > 0 ? (
                                <p className="mt-0.5 text-[0.7rem] font-medium text-amber-900/95 dark:text-amber-100/95">
                                  {mcpWarningOnlyMoreLabel(mcWarn)}
                                </p>
                              ) : null}
                            </button>
                          ) : null}
                          {mcBlock === 0 && mcWarn > 0 ? (
                            <div className="w-fit max-w-full rounded-md border border-amber-500/40 bg-amber-500/10 px-2.5 py-1.5 text-left text-xs leading-snug text-amber-950 dark:text-amber-50">
                              <p className="font-medium text-amber-900 dark:text-amber-100">
                                {mcpNeedsReviewLabel(mcWarn)}
                              </p>
                            </div>
                          ) : null}
                        </>
                      ) : null}
                      {!errSummary &&
                      release.status !== "failed" &&
                      !hasMcpMetadataIssues &&
                      !activationError ? (
                        <span className="text-muted-foreground text-sm">—</span>
                      ) : null}
                    </div>
                  </TableCell>
                  <TableCell className="text-right align-middle">
                    <div className="flex flex-wrap items-center justify-end gap-1.5">
                      {release.status === "ready" && !release.is_active ? (
                        <Button
                          size="sm"
                          variant="outline"
                          onClick={() => activateMutation.mutate(release.id)}
                          disabled={activateMutation.isPending}
                        >
                          Activate
                        </Button>
                      ) : null}
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          setMcpInitialFocus(null);
                          setMetaReleaseId(release.id);
                          setMetaOpen(true);
                        }}
                        aria-label={
                          hasMcpMetadataIssues
                            ? [
                                "MCP Metadata",
                                mcBlock > 0 ? mcpBlockingPublishLabel(mcBlock) : null,
                                mcWarn > 0 ? mcpNeedsReviewLabel(mcWarn) : null,
                              ]
                                .filter(Boolean)
                                .join(", ")
                            : "MCP Metadata"
                        }
                      >
                        MCP Metadata
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </div>
      <ReleaseSkillMetadataDialog
        projectId={projectId}
        releaseId={metaReleaseId}
        open={metaOpen}
        initialMcpFocus={mcpInitialFocus}
        onOpenChange={(open) => {
          setMetaOpen(open);
          if (!open) {
            setMetaReleaseId(null);
            setMcpInitialFocus(null);
            clearMcpDeepLinkFromUrl(pathname, router, searchParams);
          }
        }}
      />
      <ReleaseValidationDialog
        projectId={projectId}
        releaseId={validationCtx?.id ?? null}
        releaseLabel={validationCtx?.label ?? ""}
        pipelineSummary={validationCtx?.pipelineSummary ?? null}
        open={validationOpen}
        onOpenChange={(open) => {
          setValidationOpen(open);
          if (!open) setValidationCtx(null);
        }}
        onNavigateToMcpEditor={navigateFromValidationToMcp}
      />
      <ReleaseBodyChangesDialog
        projectId={projectId}
        releaseId={bodyDiffCtx?.releaseId ?? null}
        releaseLabel={bodyDiffCtx?.label ?? ""}
        open={bodyDiffOpen}
        onOpenChange={(open) => {
          setBodyDiffOpen(open);
          if (!open) setBodyDiffCtx(null);
        }}
      />
    </div>
  );
}
