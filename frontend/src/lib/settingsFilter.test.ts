import { describe, it, expect } from "vitest";
import { matchesQuery, queryTokens } from "./settingsFilter";

describe("queryTokens", () => {
  it("splits on runs of whitespace", () => {
    expect(queryTokens("  start   centered ")).toEqual(["start", "centered"]);
  });

  it("returns nothing for a blank query", () => {
    expect(queryTokens("   ")).toEqual([]);
  });

  it("folds diacritics so translated labels stay reachable from a plain keyboard", () => {
    expect(queryTokens("Zurücksetzen")).toEqual(["zurucksetzen"]);
  });
});

describe("matchesQuery", () => {
  it("requires every token, in any order", () => {
    const tokens = queryTokens("centered start");
    expect(matchesQuery("Start program centered", tokens)).toBe(true);
    expect(matchesQuery("Start program", tokens)).toBe(false);
  });

  it("ignores case on both sides", () => {
    expect(matchesQuery("Offline Mode (No network activity)", queryTokens("OFFLINE"))).toBe(true);
  });

  it("matches folded text against a folded query", () => {
    expect(matchesQuery("Einstellungen zurücksetzen", queryTokens("zuruck"))).toBe(true);
  });

  it("matches everything when there are no tokens", () => {
    expect(matchesQuery("anything", [])).toBe(true);
  });
});

describe("applySettingsFilter empty panels", () => {
  // Minimal DOM stand-in: just the surface applySettingsFilter touches.
  class FakeEl {
    children: FakeEl[] = [];
    attrs = new Set<string>();
    classes = new Set<string>();
    tagName = "DIV";
    ownText = "";
    constructor(cls = "", text = "") {
      cls.split(" ").filter(Boolean).forEach((c) => this.classes.add(c));
      this.ownText = text;
    }
    get classList() {
      return { contains: (c: string) => this.classes.has(c) };
    }
    get textContent(): string {
      return this.ownText + this.children.map((c) => c.textContent).join(" ");
    }
    get nextElementSibling(): FakeEl | null {
      return null;
    }
    append(...kids: FakeEl[]): this {
      this.children.push(...kids);
      return this;
    }
    hasAttribute(name: string): boolean {
      return this.attrs.has(name);
    }
    toggleAttribute(name: string, force?: boolean): boolean {
      const on = force ?? !this.attrs.has(name);
      if (on) this.attrs.add(name);
      else this.attrs.delete(name);
      return on;
    }
    removeAttribute(name: string): void {
      this.attrs.delete(name);
    }
    contains(other: FakeEl): boolean {
      return this.children.some((c) => c === other || c.contains(other));
    }
    querySelector(selector: string): FakeEl | null {
      return this.querySelectorAll(selector)[0] ?? null;
    }
    querySelectorAll(selector: string): FakeEl[] {
      const wanted = selector.split(",").map((part) => part.trim());
      const matches = (el: FakeEl): boolean =>
        wanted.some((sel) => {
          if (sel.startsWith("[")) return el.hasAttribute(sel.slice(1, -1));
          if (sel.includes(" > ")) {
            const [parentSel, childSel] = sel.split(" > ");
            return (
              el.classes.has(childSel.slice(1)) &&
              this.querySelectorAll(parentSel).some((p) => p.children.includes(el))
            );
          }
          return sel.startsWith(".") && el.classes.has(sel.slice(1));
        });
      const out: FakeEl[] = [];
      const walk = (el: FakeEl): void => {
        for (const child of el.children) {
          if (matches(child)) out.push(child);
          walk(child);
        }
      };
      walk(this);
      return out;
    }
  }

  function panelWithGroup(header: string, label: string): InstanceType<typeof FakeEl> {
    const group = new FakeEl("settings-group").append(
      new FakeEl("SettingsHeader", header),
      new FakeEl("settings-toggle", label),
    );
    return new FakeEl("settings-panel").append(new FakeEl("settings-panel__card").append(group));
  }

  it("hides the whole card of a category with no matching group", async () => {
    const { applySettingsFilter } = await import("./settingsFilter");
    const appearance = panelWithGroup("Theme", "Background");
    const tools = panelWithGroup("Program", "Version");
    const root = new FakeEl("settings-sections").append(appearance, tools);

    const visible = applySettingsFilter(root as unknown as HTMLElement, "background");

    expect(visible).toBe(1);
    expect(appearance.hasAttribute("data-filter-hidden")).toBe(false);
    expect(tools.hasAttribute("data-filter-hidden")).toBe(true);

    // Clearing the query brings every panel back.
    expect(applySettingsFilter(root as unknown as HTMLElement, "")).toBe(-1);
    expect(tools.hasAttribute("data-filter-hidden")).toBe(false);
  });
});
