import { processTangledSyncMessage, tangledSyncQueue, tangledSyncRetry } from "@/lib/tangled-sync-queue";

export const runtime = "nodejs";
export const maxDuration = 120;

export const POST = tangledSyncQueue.handleCallback(processTangledSyncMessage, {
  visibilityTimeoutSeconds: 120,
  retry: tangledSyncRetry,
});
