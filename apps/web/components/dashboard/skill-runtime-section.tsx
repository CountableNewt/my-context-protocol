"use client";

import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { fetchProjectSkillRuntime, updateProjectSkillRuntime } from "@/lib/projects-api";
import type { SkillRuntimeAssignment } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { glassSurfaceClasses } from "@/lib/glass";
import { ChevronRightIcon } from "lucide-react";

function defaultAssignment(): SkillRuntimeAssignment {
  return {
  skill_id: "",
  scope: "workspace",
  activation_mode: "always",
  target_type: "workspace",
  target_id: "",
  required: false,
  priority: 50,
  };
}

export function SkillRuntimeSection({ projectId }: { projectId: string }) {
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey: ["skill-runtime", projectId],
    queryFn: () => fetchProjectSkillRuntime(projectId),
  });
  const [telemetryEnabled, setTelemetryEnabled] = useState(false);
  const [feedbackEnabled, setFeedbackEnabled] = useState(false);
  const [assignments, setAssignments] = useState<SkillRuntimeAssignment[]>([]);
  const [draft, setDraft] = useState<SkillRuntimeAssignment>(() => defaultAssignment());

  /* eslint-disable react-hooks/set-state-in-effect -- reset editable runtime settings from the fetched server snapshot */
  useEffect(() => {
    if (!query.data) return;
    setTelemetryEnabled(query.data.telemetry_enabled);
    setFeedbackEnabled(query.data.feedback_issue_creation_enabled);
    setAssignments(query.data.assignments);
  }, [query.data]);
  /* eslint-enable react-hooks/set-state-in-effect */

  const save = useMutation({
    mutationFn: () => updateProjectSkillRuntime(projectId, {
      telemetry_enabled: telemetryEnabled,
      telemetry_retention_days: query.data?.telemetry_retention_days ?? 30,
      semantic_enabled: false,
      feedback_issue_creation_enabled: feedbackEnabled,
      assignments,
    }),
    onSuccess: (value) => {
      queryClient.setQueryData(["skill-runtime", projectId], value);
      void queryClient.invalidateQueries({ queryKey: ["skill-usage", projectId] });
    },
  });

  if (query.isLoading) return <Skeleton className="h-80 w-full" />;
  if (query.error || !query.data) return <p className="text-destructive text-sm">Could not load the portable skill runtime.</p>;

  return (
    <div className={glassSurfaceClasses("subtle", "space-y-5 rounded-xl p-5")}>
      <div>
        <h3 className="text-base font-medium">Portable Skill Runtime</h3>
        <p className="text-muted-foreground mt-1 text-sm">
          Configure deterministic activation, feedback draft authorization, and privacy-conscious traces.
        </p>
      </div>

      <div className="grid gap-3 md:grid-cols-2">
        <RuntimeCheckbox label="Skill Telemetry" description={`Opt-in observed skill activity and explicit agent reports, retained for ${query.data.telemetry_retention_days} days. Prompts, skill bodies, code, and credentials are not stored.`} checked={telemetryEnabled} onChange={setTelemetryEnabled} />
        <RuntimeCheckbox label="Feedback Issue Drafts" description="Allows explicit feedback calls to prepare an external issue draft; it does not claim the issue was created." checked={feedbackEnabled} onChange={setFeedbackEnabled} />
      </div>

      <div className="space-y-3 border-t border-border/45 pt-4">
        <div>
          <h4 className="text-sm font-medium">Scoped Assignments</h4>
          <p className="text-muted-foreground text-xs">Explicit assignments take precedence over inferred matches.</p>
        </div>
        {assignments.length > 0 ? (
          <div className="space-y-2">
            {assignments.map((assignment, index) => (
              <div
                key={`${assignment.skill_id}-${assignment.scope}-${assignment.target_type}-${assignment.target_id}-${index}`}
                className="flex flex-wrap items-center gap-x-3 gap-y-1.5 rounded-lg border border-border/45 bg-background/35 px-3 py-2 text-sm"
              >
                <code className="mr-auto font-mono text-xs font-medium">{assignment.skill_id}</code>
                <span className="text-muted-foreground text-xs">{assignment.scope}</span>
                <span className="text-muted-foreground text-xs">{assignment.activation_mode}</span>
                <span className="text-xs">{assignment.target_type}: {assignment.target_id}</span>
                <span className="text-muted-foreground text-xs">{assignment.required ? "Required" : "Advisory"}</span>
                <span className="text-muted-foreground text-xs tabular-nums">Priority {assignment.priority}</span>
                <Button type="button" size="sm" variant="ghost" className="h-7 px-2 text-xs" onClick={() => setAssignments((rows) => rows.filter((_, rowIndex) => rowIndex !== index))}>Remove</Button>
              </div>
            ))}
          </div>
        ) : null}
        <div className="space-y-3 rounded-lg border border-border/45 bg-background/25 p-3.5">
          <div className="grid gap-3 sm:grid-cols-3">
            <div className="space-y-1.5">
              <Label htmlFor="assignment-skill-id" className="text-xs">Skill ID</Label>
              <Input
                id="assignment-skill-id"
                aria-label="Skill ID"
                value={draft.skill_id}
                onChange={(event) => setDraft((value) => ({ ...value, skill_id: event.target.value }))}
                placeholder="skill-id"
              />
            </div>
            <div className="space-y-1.5">
              <Label className="text-xs">Scope</Label>
              <Select
                value={draft.scope}
                onValueChange={(scope) =>
                  setDraft((value) => ({
                    ...value,
                    scope: scope as SkillRuntimeAssignment["scope"],
                    target_type: scope as SkillRuntimeAssignment["target_type"],
                    target_id: scope === "global" ? "*" : "",
                  }))
                }
              >
                <SelectTrigger aria-label="Assignment scope" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {["global", "organization", "workspace", "repository", "task"].map((scope) => (
                    <SelectItem key={scope} value={scope}>{scope}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1.5">
              <Label className="text-xs">Activation mode</Label>
              <Select
                value={draft.activation_mode}
                onValueChange={(activation_mode) =>
                  setDraft((value) => ({
                    ...value,
                    activation_mode: activation_mode as SkillRuntimeAssignment["activation_mode"],
                  }))
                }
              >
                <SelectTrigger aria-label="Activation mode" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {["always", "intent", "event", "explicit"].map((mode) => (
                    <SelectItem key={mode} value={mode}>{mode}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
          <div className="grid gap-3 sm:grid-cols-[1fr_7rem_auto_auto] sm:items-end">
            <div className="space-y-1.5">
              <Label htmlFor="assignment-target-id" className="text-xs">Target ID</Label>
              <Input
                id="assignment-target-id"
                aria-label="Assignment target ID"
                value={draft.target_id}
                onChange={(event) => setDraft((value) => ({ ...value, target_id: event.target.value }))}
                placeholder="Exact target identity"
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="assignment-priority" className="text-xs">Priority</Label>
              <Input
                id="assignment-priority"
                aria-label="Priority"
                type="number"
                min={0}
                max={100}
                value={draft.priority}
                onChange={(event) => setDraft((value) => ({ ...value, priority: Number(event.target.value) }))}
              />
            </div>
            <label className="flex h-9 cursor-pointer items-center gap-2 px-1 text-sm">
              <input
                type="checkbox"
                checked={draft.required}
                onChange={(event) => setDraft((value) => ({ ...value, required: event.target.checked }))}
              />
              Required
            </label>
            <Button
              type="button"
              variant="outline"
              className="h-9"
              disabled={!draft.skill_id.trim() || !draft.target_id.trim()}
              onClick={() => {
                setAssignments((rows) => [
                  ...rows,
                  { ...draft, skill_id: draft.skill_id.trim(), target_id: draft.target_id.trim() },
                ]);
                setDraft(defaultAssignment());
              }}
            >
              Add
            </Button>
          </div>
        </div>
      </div>

      <div className="flex items-center gap-3">
        <Button type="button" onClick={() => save.mutate()} disabled={save.isPending}>
          {save.isPending ? "Saving…" : "Save Runtime"}
        </Button>
        {save.error ? <p className="text-destructive text-xs">Could not save runtime settings.</p> : null}
      </div>

      <details className="group border-t border-border/45 pt-4">
        <summary className="flex cursor-pointer list-none items-center gap-1.5 text-sm font-medium select-none [&::-webkit-details-marker]:hidden">
          <ChevronRightIcon aria-hidden className="text-muted-foreground size-4 transition-transform group-open:rotate-90" />
          <span>Recent Runtime Events</span>
          <span className="text-muted-foreground font-normal tabular-nums">
            ({query.data.recent_events.length})
          </span>
        </summary>
        <div className="mt-3 space-y-2">
          {query.data.recent_events.length === 0 ? (
            <p className="text-muted-foreground text-xs">No opted-in runtime events have been recorded.</p>
          ) : (
            query.data.recent_events.slice(0, 25).map((event) => (
              <div
                key={event.id ?? `${event.trace_id}-${event.skill_id}`}
                className="grid gap-1 rounded-lg border border-border/45 bg-background/35 px-3 py-2 text-xs md:grid-cols-[12rem_1fr_10rem]"
              >
                <code className="font-mono">{event.trace_id}</code>
                <span>{event.event_type}: {event.skill_id ?? "runtime"}</span>
                <span className="text-muted-foreground">{event.reason_code ?? "—"}</span>
              </div>
            ))
          )}
        </div>
      </details>
    </div>
  );
}

function RuntimeCheckbox({ label, description, checked, onChange }: { label: string; description: string; checked: boolean; onChange: (value: boolean) => void }) {
  const id = `runtime-${label.toLowerCase().replaceAll(" ", "-")}`;
  return (
    <label
      htmlFor={id}
      className="flex cursor-pointer items-start gap-3 rounded-lg border border-border/45 bg-background/35 p-3.5 transition-colors hover:bg-background/50"
    >
      <input id={id} type="checkbox" className="mt-1" checked={checked} onChange={(event) => onChange(event.target.checked)} />
      <span>
        <span className="block text-sm font-medium">{label}</span>
        <span className="text-muted-foreground block text-xs leading-relaxed">{description}</span>
      </span>
    </label>
  );
}
