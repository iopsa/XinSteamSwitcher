import { DEFAULT_THEME_ID, DEFAULT_THEME_OPTION } from "./types";
import type { ThemeOption } from "./types";
import { normalizeHexColor } from "./color";

// Already parsed: the yaml-as-json Vite plugin turns each of these into a JSON
// module at build time, so no parser ships and none of this runs on startup.
const themeInfos = import.meta.glob("../../styles/themes/*/info.yaml", {
  import: "default",
  eager: true,
}) as Record<string, unknown>;

export const themeStyles = import.meta.glob("../../styles/themes/*/style.scss", {
  query: "?inline",
  import: "default",
}) as Record<string, () => Promise<string>>;

type ThemeInfoYaml = {
  name?: unknown;
  accent?: unknown;
};

function normPath(p: string): string {
  return p.replace(/\\/g, "/");
}

function folderFromInfoPath(path: string): string {
  const m = normPath(path).match(/themes\/([^/]+)\/info\.yaml$/i);
  return m?.[1] ?? "";
}

export function styleLoaderPathForId(themeId: string): string | null {
  const suffix = `themes/${themeId}/style.scss`;
  for (const k of Object.keys(themeStyles)) {
    if (normPath(k).endsWith(suffix)) {
      return k;
    }
  }
  return null;
}

function parseThemeInfo(info: unknown, id: string): ThemeOption | null {
  if (!info || typeof info !== "object") {
    return null;
  }
  const parsed = info as ThemeInfoYaml;

  const label = typeof parsed.name === "string" && parsed.name.trim() ? parsed.name.trim() : id;
  const accent = normalizeHexColor(parsed.accent) ?? DEFAULT_THEME_OPTION.defaultAccentColor;

  return {
    id,
    label,
    defaultAccentColor: accent,
  };
}

function buildThemeCatalog(): ThemeOption[] {
  const rest: ThemeOption[] = [];
  for (const [path, info] of Object.entries(themeInfos)) {
    const id = folderFromInfoPath(path);
    // The default theme's folder only supplies its stylesheet; its picker
    // entry is DEFAULT_THEME_OPTION, listed first below.
    if (!id || id === DEFAULT_THEME_ID || !styleLoaderPathForId(id)) {
      continue;
    }
    const theme = parseThemeInfo(info, id);
    if (theme) {
      rest.push(theme);
    }
  }
  rest.sort((a, b) => a.label.localeCompare(b.label, undefined, { sensitivity: "base" }));
  return [DEFAULT_THEME_OPTION, ...rest];
}

const THEMES = buildThemeCatalog();
const THEMES_BY_ID = new Map(THEMES.map((theme) => [theme.id, theme] as const));

export function listThemes(): ThemeOption[] {
  return THEMES;
}

export function getThemeOptionById(id: string): ThemeOption {
  return THEMES_BY_ID.get(id) ?? DEFAULT_THEME_OPTION;
}

export function isKnownThemeId(id: string): boolean {
  return THEMES_BY_ID.has(id);
}
