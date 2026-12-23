import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

/**
 * The fixed 955x540 window budget, read from the stylesheets themselves so
 * a change to any one piece (card height, tag bar, action bar) that breaks
 * "exactly two rows fit, even with the tag filter bar showing" fails here
 * instead of on screen.
 */
function read(rel: string): string {
  return readFileSync(fileURLToPath(new URL(rel, import.meta.url)), "utf8");
}

const acclist = read("../styles/acclist.scss");
const actionbar = read("../styles/actionbar.scss");
const toast = read("../styles/toast.scss");
const tagFilterBar = read("../components/TagFilterBar.svelte");
const emptyState = read("../components/EmptyAccountsState.svelte");

function numberIn(source: string, pattern: RegExp, label: string): number {
  const match = source.match(pattern);
  if (!match) throw new Error(`could not find ${label}`);
  return Number(match[1]);
}

describe("fixed window layout budget", () => {
  it("fits exactly two card rows in 540px with the tag filter bar showing", () => {
    const titleBar = 32;
    const frameBottom = 7;
    const rem = 12;
    const tagHeight = numberIn(tagFilterBar, /height:\s*([\d.]+)rem/, "tag bar height") * rem;
    const tagMargin = numberIn(tagFilterBar, /margin:\s*0 0 ([\d.]+)rem/, "tag bar margin") * rem;
    const pillFont = Math.min(
      numberIn(actionbar, /font-size:\s*clamp\([\d.]+px,\s*[\d.]+vw,\s*([\d.]+)px\)/, "pill font cap"),
      (numberIn(actionbar, /font-size:\s*clamp\([\d.]+px,\s*([\d.]+)vw/, "pill font vw") * 955) / 100,
    );
    const pillHeight = numberIn(actionbar, /height:\s*([\d.]+)em/, "pill height") * pillFont;
    const pillMarginTop = numberIn(actionbar, /margin:\s*([\d.]+)em auto/, "pill margin top") * pillFont;
    const pillMarginBottom = numberIn(actionbar, /margin:\s*[\d.]+em auto ([\d.]+)px/, "pill margin bottom");
    const gridViewport =
      540 - titleBar - frameBottom - (tagHeight + tagMargin) -
      (pillHeight + pillMarginTop + pillMarginBottom);
    const factor = numberIn(acclist, /\(100cqw - 80px\) \/ 5 \* ([\d.]+)\)/, "card height factor");
    const cardHeight = ((900 - 80) / 5) * factor;
    const twoRows = 16 + cardHeight + 12 + cardHeight + 16;
    expect(twoRows).toBeLessThanOrEqual(gridViewport);
    expect(twoRows + 12 + cardHeight).toBeGreaterThan(gridViewport);
  });

  it("keeps the pill adaptive below the design width instead of a 14px floor", () => {
    const floor = numberIn(actionbar, /font-size:\s*clamp\(([\d.]+)px/, "pill font floor");
    const vw = numberIn(actionbar, /font-size:\s*clamp\([\d.]+px,\s*([\d.]+)vw/, "pill font vw");
    const cap = numberIn(actionbar, /font-size:\s*clamp\([\d.]+px,\s*[\d.]+vw,\s*([\d.]+)px\)/, "pill font cap");
    const at = (width: number) => Math.max(floor, Math.min(cap, (vw * width) / 100));
    expect(at(955)).toBeCloseTo(14, 0);
    expect(at(720)).toBeLessThan(14);
    expect(at(640)).toBeLessThan(at(720));
    expect(actionbar).toContain("max-width: calc(100% - 1rem)");
    expect(actionbar).toMatch(/\.actionbar__actions \{[^}]*min-width: 0/);
  });

  it("blurs from real scroll state, with a matching spacer and no solid band", () => {
    // Measured scroll geometry (scrollBlur.ts), not an account-count guess.
    expect(acclist).toContain(".steam-acclist.acc--more-below::after");
    expect(acclist).toContain(".steam-acclist.acc--scrollable .acc_list.reorder-pointer-grid");
    expect(acclist).not.toContain(":nth-child(11)");
    expect(acclist).toContain("padding-bottom: calc(16px + var(--acc-footer-blur))");
    expect(acclist).toContain("height: var(--acc-footer-blur)");
    expect(acclist).not.toMatch(/var\(--xss-bg\) 100%/);
    expect(emptyState).not.toContain("min-height: min(560px");
  });

  it("card min-height has no floor that breaks the two-row budget", () => {
    // A 135px floor outgrew the budget on narrow/short windows where the
    // cqw term shrinks; the dvh cap keeps two rows inside the window.
    expect(acclist).not.toContain("max(135px");
    const caps = acclist.match(/min-height: min\(calc\(\(100cqw - 80px\) \/ 5 \* 0\.94\), calc\(\(100dvh - 180px\) \/ 2\)\)/g);
    expect(caps?.length).toBe(3);
    const twoRowsAt540 = 16 + Math.min(((900 - 80) / 5) * 0.94, (540 - 180) / 2) * 2 + 12 + 16;
    expect(twoRowsAt540).toBeLessThanOrEqual(540 - 32 - 7 - 32 - 65);
  });

  it("drops toasts below the modal header zone while a modal is open", () => {
    expect(toast).toMatch(/\.toast-root--modal-open \{[^}]*align-items: flex-end/);
    expect(toast).toMatch(/\.toast-stack \{[^}]*max-height: 100%/);
  });
});
