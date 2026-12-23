"use client";

import { useEffect, useState } from "react";
import { glassSurfaceClasses } from "@/lib/glass";
import { subscribeToToasts, type ToastItem } from "@/lib/toast";
import { cn } from "@/lib/utils";

function toastAccentClasses(variant: ToastItem["variant"]) {
  if (variant === "error") {
    return {
      container: "border-destructive/40 text-foreground",
      dot: "bg-destructive shadow-[0_0_8px_var(--destructive)]",
    };
  }

  return {
    container: "border-brand-border text-foreground",
    dot: "bg-brand shadow-[0_0_8px_var(--brand)]",
  };
}

export function Toaster() {
  const [toasts, setToasts] = useState<ToastItem[]>([]);

  useEffect(() => subscribeToToasts(setToasts), []);

  if (toasts.length === 0) {
    return null;
  }

  return (
    <div
      className="pointer-events-none fixed right-4 bottom-4 z-50 flex w-full max-w-sm flex-col gap-2"
      aria-label="Notifications"
      role="region"
    >
      {toasts.map((toast) => {
        const accent = toastAccentClasses(toast.variant);
        return (
          <div
            key={toast.id}
            role="status"
            aria-live={toast.variant === "error" ? "assertive" : "polite"}
            className={cn(
              "pointer-events-auto flex items-center gap-2.5 rounded-xl px-3.5 py-2.5 text-sm font-medium",
              glassSurfaceClasses("elevated"),
              accent.container
            )}
          >
            <span
              aria-hidden="true"
              className={cn("size-2 shrink-0 rounded-full", accent.dot)}
            />
            <span className="min-w-0 flex-1">{toast.message}</span>
          </div>
        );
      })}
    </div>
  );
}
