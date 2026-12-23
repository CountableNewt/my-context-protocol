import type { CSSProperties } from "react";
import { glassSurfaceClasses } from "@/lib/glass";
import { cn } from "@/lib/utils";
import type { DashboardMethodCount } from "@/lib/types";

export function DashboardMcpMethodsBreakdownCard({
  methods,
  className,
  listClassName,
  style,
  title = "Top Methods (7d)",
}: {
  methods: DashboardMethodCount[];
  className?: string;
  /** Default matches the main dashboard (`max-h-56` scroll). Override for flex parents (e.g. project overview). */
  listClassName?: string;
  style?: CSSProperties;
  title?: string;
}) {
  const maxCount = Math.max(1, ...methods.map((row) => row.count));

  return (
    <div
      className={cn(
        "rounded-xl p-4",
        glassSurfaceClasses("subtle"),
        className
      )}
      style={style}
    >
      <h3 className="shrink-0 text-base font-medium">{title}</h3>
      <ul
        className={cn(
          "mt-3 max-h-56 space-y-1.5 overflow-y-auto text-sm",
          listClassName
        )}
      >
        {methods.length === 0 ? (
          <li className="text-muted-foreground py-4 text-center text-xs">
            No traffic in sample window.
          </li>
        ) : (
          methods.map((row) => {
            const pct = Math.max(4, Math.round((row.count / maxCount) * 100));
            return (
              <li
                key={row.method}
                className="relative overflow-hidden rounded-md px-2.5 py-1.5"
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
                  <span className="text-foreground shrink-0 font-medium tabular-nums">
                    {row.count.toLocaleString()}
                  </span>
                </div>
              </li>
            );
          })
        )}
      </ul>
    </div>
  );
}
