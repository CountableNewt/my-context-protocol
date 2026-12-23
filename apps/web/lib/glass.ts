import { cn } from "./utils";

export type GlassSurfaceVariant = "subtle" | "default" | "elevated";

/**
 * Shared backdrop blur for chrome glass (header, env banner, and sidebar chrome).
 * Change here to tune chrome frosting consistently.
 */
export const GLASS_CHROME_BACKDROP_BLUR_CLASSES =
  "supports-backdrop-filter:backdrop-blur-xl supports-backdrop-filter:backdrop-saturate-150" as const;

const glassEffectVariants: Record<GlassSurfaceVariant, string> = {
  subtle:
    "supports-backdrop-filter:backdrop-blur-md supports-backdrop-filter:backdrop-saturate-150",
  default: GLASS_CHROME_BACKDROP_BLUR_CLASSES,
  elevated:
    "supports-backdrop-filter:backdrop-blur-2xl supports-backdrop-filter:backdrop-saturate-180",
};

const glassSurfaceVariants: Record<GlassSurfaceVariant, string> = {
  subtle:
    "border border-glass-border bg-card/92 supports-backdrop-filter:bg-glass-subtle shadow-[var(--glass-specular),var(--glass-shadow-subtle)]",
  default:
    "border border-glass-border bg-card/95 supports-backdrop-filter:bg-glass-default shadow-[var(--glass-specular),var(--glass-shadow-subtle)]",
  elevated:
    "border border-glass-border-strong bg-popover/96 supports-backdrop-filter:bg-glass-elevated shadow-[var(--glass-specular),var(--glass-shadow-elevated)]",
};

export function glassEffectClasses(variant: GlassSurfaceVariant = "default") {
  return glassEffectVariants[variant];
}

export function glassSurfaceClasses(
  variant: GlassSurfaceVariant = "default",
  className?: string
) {
  return cn(glassEffectClasses(variant), glassSurfaceVariants[variant], className);
}
