import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { platformIconFgHref, platformIconSrc } from "./platformIcon";

describe("Steam platform artwork", () => {
  it.each([
    ["Steam", "Steam"],
    ["Steam (Flatpak)", "Steam"],
    ["Steam (Snap)", "Steam"],
  ])("resolves %s to the bundled %s logo", (variant, base) => {
    const src = `/img/platform/${encodeURIComponent(base)}.svg`;
    expect(platformIconSrc(variant)).toBe(src);
    expect(platformIconFgHref(variant)).toBe(`${src}#FG`);
    const asset = readFileSync(new URL(`../../public${src}`, import.meta.url), "utf8");
    expect(asset).toContain('id="FG"');
  });
});
