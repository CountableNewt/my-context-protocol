import { describe, expect, it } from "vitest";
import {
  GLASS_CHROME_BACKDROP_BLUR_CLASSES,
  glassEffectClasses,
  glassSurfaceClasses,
} from "./glass";

describe("glassSurfaceClasses", () => {
  it("uses a monotonic 3-tier blur ladder with chrome pinned to default", () => {
    expect(glassEffectClasses("subtle")).toBe(
      "supports-backdrop-filter:backdrop-blur-md supports-backdrop-filter:backdrop-saturate-150"
    );
    expect(glassEffectClasses("default")).toBe(
      GLASS_CHROME_BACKDROP_BLUR_CLASSES
    );
    expect(GLASS_CHROME_BACKDROP_BLUR_CLASSES).toContain(
      "supports-backdrop-filter:backdrop-blur-xl"
    );
    expect(GLASS_CHROME_BACKDROP_BLUR_CLASSES).toContain(
      "supports-backdrop-filter:backdrop-saturate-150"
    );
    expect(glassEffectClasses("elevated")).toBe(
      "supports-backdrop-filter:backdrop-blur-2xl supports-backdrop-filter:backdrop-saturate-180"
    );
  });

  it("returns a subtle frosted glass recipe for content surfaces", () => {
    const classes = glassSurfaceClasses("subtle");

    expect(classes).toContain("border-glass-border");
    expect(classes).toContain("supports-backdrop-filter:backdrop-blur-md");
    expect(classes).toContain("supports-backdrop-filter:bg-glass-subtle");
    expect(classes).toContain("var(--glass-specular)");
    expect(classes).toContain("var(--glass-shadow-subtle)");
  });

  it("uses a stronger recipe for elevated floating surfaces", () => {
    const classes = glassSurfaceClasses("elevated");

    expect(classes).toContain("border-glass-border-strong");
    expect(classes).toContain("supports-backdrop-filter:backdrop-blur-2xl");
    expect(classes).toContain("supports-backdrop-filter:backdrop-saturate-180");
    expect(classes).toContain("supports-backdrop-filter:bg-glass-elevated");
    expect(classes).toContain("var(--glass-specular)");
    expect(classes).toContain("var(--glass-shadow-elevated)");
  });

  it("keeps default chrome between subtle and elevated", () => {
    const classes = glassSurfaceClasses();

    expect(classes).toContain("supports-backdrop-filter:backdrop-blur-xl");
    expect(classes).toContain("supports-backdrop-filter:bg-glass-default");
    expect(classes).toContain("var(--glass-shadow-subtle)");
  });
});
