import { get } from "svelte/store";
import { beforeEach, describe, expect, it, vi } from "vitest";

const platformServiceMock = vi.hoisted(() => ({
  GetTheme: vi.fn(),
  SetTheme: vi.fn(),
}));

vi.mock("../../styles/modal-primary.scss?inline", () => ({
  default: "/* modal primary */",
}));
vi.mock("../../../bindings/XinSteamSwitcher/internal/platform/platformservice.js", () => platformServiceMock);

type LoadedThemeModules = {
  dom: typeof import("./dom");
  persistence: typeof import("./persistence");
  stores: typeof import("./stores");
  types: typeof import("./types");
};

type FakeElement = {
  id: string;
  tagName: string;
  textContent: string;
  attributes: Map<string, string>;
  parentNode: FakeHead | null;
  remove: () => void;
  setAttribute: (name: string, value: string) => void;
};

type FakeHead = {
  children: FakeElement[];
  appendChild: (node: FakeElement) => FakeElement;
};

function createFakeDocument(): Document {
  const head: FakeHead = {
    children: [],
    appendChild(node) {
      const existingIndex = this.children.indexOf(node);
      if (existingIndex >= 0) {
        this.children.splice(existingIndex, 1);
      }
      node.parentNode = this;
      this.children.push(node);
      return node;
    },
  };

  const createElement = (tagName: string): FakeElement => ({
    id: "",
    tagName: tagName.toLowerCase(),
    textContent: "",
    attributes: new Map(),
    parentNode: null,
    remove() {
      if (!this.parentNode) {
        return;
      }
      const index = this.parentNode.children.indexOf(this);
      if (index >= 0) {
        this.parentNode.children.splice(index, 1);
      }
      this.parentNode = null;
    },
    setAttribute(name: string, value: string) {
      this.attributes.set(name, value);
    },
  });

  const querySelectorAll = (selector: string): FakeElement[] => {
    const match = selector.match(/^([a-z]+)\[([^\]]+)\]$/i);
    if (!match) {
      return [];
    }
    const [, tagName, attrName] = match;
    return head.children.filter((node) => node.tagName === tagName && node.attributes.has(attrName));
  };

  const documentLike = {
    head,
    createElement,
    getElementById(id: string) {
      return head.children.find((node) => node.id === id) ?? null;
    },
    querySelectorAll,
  };

  return documentLike as unknown as Document;
}

function installFakeBrowserGlobals(): void {
  Object.defineProperty(globalThis, "navigator", {
    value: { userAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64)", platform: "Win32" },
    configurable: true,
  });
  Object.defineProperty(globalThis, "document", {
    value: createFakeDocument(),
    configurable: true,
  });
}

function cssVar(css: string, name: string): string {
  const match = css.match(new RegExp(`${name}:\\s*([^;]+);`));
  if (!match) {
    throw new Error(`Missing CSS variable ${name}`);
  }
  return match[1].trim();
}

function getAccentOverlayCss(): string {
  const style = (document as unknown as { getElementById: (id: string) => FakeElement | null }).getElementById(
    "xss-theme-accent-overlay",
  );
  expect(style).not.toBeNull();
  return style?.textContent ?? "";
}

async function loadThemeModules(): Promise<LoadedThemeModules> {
  return {
    dom: await import("./dom"),
    persistence: await import("./persistence"),
    stores: await import("./stores"),
    types: await import("./types"),
  };
}

describe("fixed theme accent", () => {
  beforeEach(() => {
    vi.resetModules();
    installFakeBrowserGlobals();
    const store = new Map<string, string>();
    Object.defineProperty(globalThis, "localStorage", {
      value: {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => void store.set(k, v),
        removeItem: (k: string) => void store.delete(k),
      },
      configurable: true,
    });
    platformServiceMock.GetTheme.mockReset().mockResolvedValue("");
    platformServiceMock.SetTheme.mockReset().mockResolvedValue(undefined);
  });

  it("applyThemeAccent puts the fixed orange overlay on for Dark and Light", async () => {
    const { dom } = await loadThemeModules();
    dom.applyThemeAccent("Dark");
    expect(cssVar(getAccentOverlayCss(), "--accent")).toBe("#fe771e");
    dom.applyThemeAccent("Light");
    expect(cssVar(getAccentOverlayCss(), "--accent")).toBe("#fe771e");
    // Unknown ids fall back to the Dark default accent.
    dom.applyThemeAccent("NoSuchTheme");
    expect(cssVar(getAccentOverlayCss(), "--accent")).toBe("#fe771e");
  });

  it("initTheme applies the stored theme with the fixed accent and drops stale accent keys", async () => {
    localStorage.setItem("xss:theme-accent", "custom");
    localStorage.setItem("xss:theme-accent-custom", "#123456");
    localStorage.setItem("tcno:theme-accent", "cyan");
    platformServiceMock.GetTheme.mockResolvedValue("Light");

    const { persistence, stores } = await loadThemeModules();
    await persistence.initTheme();

    expect(get(stores.currentThemeId)).toBe("Light");
    expect(cssVar(getAccentOverlayCss(), "--accent")).toBe("#fe771e");
    expect(localStorage.getItem("xss:theme-accent")).toBeNull();
    expect(localStorage.getItem("xss:theme-accent-custom")).toBeNull();
    expect(localStorage.getItem("tcno:theme-accent")).toBeNull();
  });

  it("a Dark/Light flip reapplies the fixed accent overlay", async () => {
    const { persistence, stores } = await loadThemeModules();
    stores.currentThemeId.set("Dark");

    await persistence.setUserTheme("Light");

    expect(platformServiceMock.SetTheme).toHaveBeenCalledWith("Light");
    expect(get(stores.currentThemeId)).toBe("Light");
    expect(cssVar(getAccentOverlayCss(), "--accent")).toBe("#fe771e");

    await persistence.setUserTheme("Dark");

    expect(platformServiceMock.SetTheme).toHaveBeenCalledWith("");
    expect(get(stores.currentThemeId)).toBe("Dark");
    expect(cssVar(getAccentOverlayCss(), "--accent")).toBe("#fe771e");
  });
});

describe("stored theme migration to the Dark default", () => {
  beforeEach(() => {
    vi.resetModules();
    installFakeBrowserGlobals();
  });

  it("maps fresh, legacy and removed-theme storage to Dark, keeps Light", async () => {
    const { persistence, types } = await loadThemeModules();
    const { normalizeStoredThemeId } = persistence;
    const { DEFAULT_THEME_ID, LEGACY_DEFAULT_THEME_ID } = types;

    expect(DEFAULT_THEME_ID).toBe("Dark");
    expect(normalizeStoredThemeId("")).toBe("Dark");
    expect(normalizeStoredThemeId(LEGACY_DEFAULT_THEME_ID)).toBe("Dark");
    expect(normalizeStoredThemeId("Light")).toBe("Light");
    expect(normalizeStoredThemeId("XSS")).toBe("Dark");
    expect(normalizeStoredThemeId("Pink")).toBe("Dark");
    expect(normalizeStoredThemeId("NoSuchTheme")).toBe("Dark");
  });
});
