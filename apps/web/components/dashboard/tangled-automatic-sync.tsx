"use client";

import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getCurrentUser, linkATProto } from "@/lib/auth";
import { ensureTangledWebhook, fetchTangledWebhookStatus } from "@/lib/projects-api";
import { Button } from "@/components/ui/button";

export const tangledWebhookAuthorizationKey = (projectId: string) => `tangledWebhookAuthorization:${projectId}`;

export function TangledAutomaticSync({ projectId, repoOwner, repoName }: { projectId: string; repoOwner: string; repoName: string }) {
  const router = useRouter();
  const client = useQueryClient();
  const resumedProject = useRef<string | null>(null);
  const creationHandledProject = useRef<string | null>(null);
  const [authorizing, setAuthorizing] = useState(false);
  const [authorizationError, setAuthorizationError] = useState(false);
  const queryKey = ["tangled-webhook", projectId];
  const status = useQuery({ queryKey, queryFn: () => fetchTangledWebhookStatus(projectId) });
  const state = status.data?.registration_state ?? "unregistered";
  const account = useQuery({ queryKey: ["repository-account"], queryFn: getCurrentUser, enabled: state === "authorization_required" });
  const setup = useMutation({
    mutationFn: () => ensureTangledWebhook(projectId),
    onMutate: () => client.cancelQueries({ queryKey: ["tangled-webhook", projectId] }),
    onSuccess: (value) => {
      client.setQueryData(["tangled-webhook", projectId], value);
      void client.invalidateQueries({ queryKey: ["repo-connection", projectId] });
    },
  });
  const resumeSetup = setup.mutate;

  useEffect(() => {
    if (resumedProject.current === projectId) return;
    const current = new URL(window.location.href);
    if (current.searchParams.get("enable_tangled_webhook") !== "1") return;
    resumedProject.current = projectId;
    current.searchParams.delete("enable_tangled_webhook");
    router.replace(current.pathname + current.search + current.hash, { scroll: false });
    const key = tangledWebhookAuthorizationKey(projectId);
    if (sessionStorage.getItem(key) !== "pending") return;
    sessionStorage.removeItem(key);
    creationHandledProject.current = projectId;
    sessionStorage.removeItem(`tangled-auto-setup:${projectId}`);
    resumeSetup();
  }, [projectId, router, resumeSetup]);

  useEffect(() => {
    if (!status.isSuccess || status.isFetching || creationHandledProject.current === projectId) return;
    const key = `tangled-auto-setup:${projectId}`;
    if (sessionStorage.getItem(key) !== "pending") return;
    creationHandledProject.current = projectId;
    sessionStorage.removeItem(key);
    // Connect can return 202 while canonical records are still publishing.
    // Only the initiating browser may finish setup after that connection appears.
    if (state === "unregistered") resumeSetup();
  }, [projectId, state, status.isSuccess, status.isFetching, resumeSetup]);

  async function authorize() {
    const handle = account.data?.atproto_handle || account.data?.atproto_did;
    if (!handle || authorizing) return;
    setAuthorizing(true);
    setAuthorizationError(false);
    try {
      const target = await linkATProto(handle, `/projects/${encodeURIComponent(projectId)}?tab=repo&enable_tangled_webhook=1`);
      sessionStorage.setItem(tangledWebhookAuthorizationKey(projectId), "pending");
      window.location.assign(target);
    } catch {
      sessionStorage.removeItem(tangledWebhookAuthorizationKey(projectId));
      setAuthorizationError(true);
      setAuthorizing(false);
    }
  }

  const registered = status.data?.enabled === true && state === "registered";
  const settings = `https://tangled.org/${encodeURIComponent(repoOwner)}/${encodeURIComponent(repoName)}/settings`;
  return <section className="space-y-2.5 border-t border-border/45 pt-4" aria-label="Tangled automatic sync">
    <h3 className="text-sm font-medium">Automatic Sync</h3>
    {status.isPending ? <p role="status" className="text-muted-foreground text-sm">Checking automatic sync…</p> : status.isError ? <>
      <p role="alert" className="text-sm">Could not check automatic sync. Your repository remains connected.</p>
      <Button variant="outline" onClick={() => status.refetch()}>Retry Status Check</Button>
    </> : registered ? <>
      <p className="text-sm">Pushes to the connected branch trigger a sync automatically.</p>
      <p className="text-muted-foreground text-sm">Change detection: Push Webhook</p>
    </> : <>
      {state === "authorization_required" ? <>
        <p className="text-sm">Authorize your linked ATProto account to enable automatic sync. Your repository is already connected.</p>
        <Button variant="outline" disabled={authorizing || account.isPending || !account.data?.atproto_did} onClick={authorize}>{authorizing ? "Opening Authorization…" : "Authorize Automatic Sync"}</Button>
        {account.isError ? <p role="alert" className="text-sm">Could not check the linked account. <Button variant="outline" onClick={() => account.refetch()}>Retry Account Check</Button></p> : null}
      </> : state === "spindle_required" ? <>
        <p className="text-sm">Choose a spindle in Tangled to enable automatic sync, then retry setup.</p>
        <a className="text-sm underline" href={settings} target="_blank" rel="noreferrer">Open Tangled Settings</a>
      </> : state === "permission_denied" ? <p className="text-sm">Your linked Tangled account needs permission to manage this repository’s webhooks. Your repository remains connected.</p>
        : state === "pending" ? <p role="status" className="text-sm">Automatic sync setup is pending. Retry to check registration.</p>
          : state === "disabled" ? <p className="text-sm">Automatic sync is disabled. Enable it to sync after pushes.</p>
            : state === "failed" ? <p className="text-sm">Automatic sync setup could not finish. Your repository remains connected.</p>
              : <p className="text-sm">Enable automatic sync to pull changes after pushes to the connected branch.</p>}
      {state !== "authorization_required" ? <Button variant="outline" disabled={setup.isPending} onClick={() => setup.mutate()}>{setup.isPending ? "Setting Up…" : state === "unregistered" || state === "disabled" ? "Enable Automatic Sync" : "Retry Automatic Sync"}</Button> : null}
    </>}
    {setup.isPending ? <p role="status" className="text-sm">Setting up automatic sync…</p> : null}
    {setup.isError || authorizationError ? <p role="alert" className="text-destructive text-sm">Could not finish automatic sync setup. Your repository remains connected. Try again.</p> : null}
  </section>;
}
