import { get } from "svelte/store";
import * as PlatformService from "../../../bindings/XinSteamSwitcher/internal/platform/platformservice.js";
import { offlineMode } from "../../stores/offlineMode";
import { setUserOverride } from "../../stores/backgroundImage";
import {
  DEFAULT_THEME_ID,
  LEGACY_DEFAULT_THEME_ID,
  CUSTOM_THEME_ACCENT_KEY,
  WINDOWS_THEME_ACCENT_KEY,
} from "./types";
import type { ResolvedThemeAccent } from "./types";
import { getThemeOptionById, isKnownThemeId, styleLoaderPathForId, themeStyles } from "./catalog";
import { normalizeHexColor } from "./color";
import {
  syncThemeGoogleFonts,
  removeThemeOverlay,
  removeAccentOverlay,
  removeThemeGoogleFontLinks,
  applyResolvedAccent,
  validateAccentKey,
  clearThemeAccentState,
  ensureWindowsAccentSubscription,
} from "./dom";
import { supportsWindowsThemeAccent } from "./dom";
import { currentThemeId, currentThemeBgUrl, currentThemeAccentKey, currentThemeCustomAccentColor, currentWindowsThemeAccentColor } from "./stores";

const THEME_STORAGE_KEY = "xss:theme";
const THEME_ACCENT_STORAGE_KEY = "xss:theme-accent";
const THEME_ACCENT_CUSTOM_STORAGE_KEY = "xss:theme-accent-custom";
// Pre-rename keys, read as a fallback so existing preferences survive.
const LEGACY_THEME_STORAGE_KEY = "tcno:theme";
const LEGACY_THEME_ACCENT_STORAGE_KEY = "tcno:theme-accent";
const LEGACY_THEME_ACCENT_CUSTOM_STORAGE_KEY = "tcno:theme-accent-custom";

function storageGet(key: string, legacyKey: string): string | null {
  return localStorage.getItem(key) ?? localStorage.getItem(legacyKey);
}

let activeThemeRequestId = 0;

export function resolveThemeAccent(
  themeId: string,
  accentKey = get(currentThemeAccentKey),
  customColor = get(currentThemeCustomAccentColor),
): ResolvedThemeAccent {
  const theme = getThemeOptionById(themeId);
  if (accentKey === CUSTOM_THEME_ACCENT_KEY) {
    return {
      id: CUSTOM_THEME_ACCENT_KEY,
      label: "Custom",
      color: normalizeHexColor(customColor) ?? theme.defaultAccentColor,
      isCustom: true,
    };
  }
  if (accentKey === WINDOWS_THEME_ACCENT_KEY && supportsWindowsThemeAccent()) {
    return {
      id: WINDOWS_THEME_ACCENT_KEY,
      label: "Windows Accent",
      color: get(currentWindowsThemeAccentColor) || theme.defaultAccentColor,
      isCustom: false,
    };
  }
  const preset =
    theme.accents.find((option) => option.id === accentKey) ??
    theme.accents.find((option) => option.id === theme.defaultAccentKey) ?? {
      id: theme.defaultAccentKey,
      label: "Accent",
      color: theme.defaultAccentColor,
    };
  return { ...preset, isCustom: false };
}

async function refreshWindowsThemeAccentColor(): Promise<string> {
  if (!supportsWindowsThemeAccent()) {
    currentWindowsThemeAccentColor.set("");
    return "";
  }
  // The backend only emits windows-accent-changed when the colour differs from the
  // last one it sent, so a slow WebView2 start can subscribe after the only emit and
  // never learn the colour. Pull it once here instead of waiting for an event.
  try {
    const color = normalizeHexColor(await PlatformService.GetWindowsAccentColor()) ?? "";
    if (color) {
      currentWindowsThemeAccentColor.set(color);
      return color;
    }
  } catch {
    /* offline / early boot */
  }
  return get(currentWindowsThemeAccentColor);
}

async function loadStoredThemeId(): Promise<string> {
  try {
    return String((await PlatformService.GetTheme()) ?? "").trim();
  } catch {
    return storageGet(THEME_STORAGE_KEY, LEGACY_THEME_STORAGE_KEY)?.trim() || "";
  }
}

/**
 * Maps a stored theme id to the theme that should actually load.
 * "" (fresh install / never changed) and the former upstream default both
 * land on XSS; any other known theme is an explicit choice and is kept.
 * `migrated` marks the legacy-default remap, whose stored accent belonged
 * to the old palette and must not override the XSS orange.
 */
export function normalizeStoredThemeId(stored: string): { id: string; migrated: boolean } {
  const id = stored.trim();
  if (!id) {
    return { id: DEFAULT_THEME_ID, migrated: false };
  }
  if (id === LEGACY_DEFAULT_THEME_ID) {
    return { id: DEFAULT_THEME_ID, migrated: true };
  }
  if (!isKnownThemeId(id)) {
    return { id: DEFAULT_THEME_ID, migrated: false };
  }
  return { id, migrated: false };
}

async function loadStoredAccentState(): Promise<{ accentKey: string; customColor: string }> {
  try {
    const [accentKey, customColor] = await Promise.all([
      PlatformService.GetThemeAccentPreset(),
      PlatformService.GetThemeAccentCustom(),
    ]);
    return {
      accentKey: String(accentKey ?? "").trim(),
      customColor: String(customColor ?? "").trim(),
    };
  } catch {
    return {
      accentKey: storageGet(THEME_ACCENT_STORAGE_KEY, LEGACY_THEME_ACCENT_STORAGE_KEY)?.trim() || "",
      customColor: storageGet(THEME_ACCENT_CUSTOM_STORAGE_KEY, LEGACY_THEME_ACCENT_CUSTOM_STORAGE_KEY)?.trim() || "",
    };
  }
}

async function persistAccentState(accentKey: string, customColor: string): Promise<void> {
  try {
    await Promise.all([
      PlatformService.SetThemeAccentPreset(accentKey),
      PlatformService.SetThemeAccentCustom(customColor),
    ]);
  } catch {
    /* offline / early boot */
  }

  if (accentKey) {
    localStorage.setItem(THEME_ACCENT_STORAGE_KEY, accentKey);
  } else {
    localStorage.removeItem(THEME_ACCENT_STORAGE_KEY);
  }

  if (customColor) {
    localStorage.setItem(THEME_ACCENT_CUSTOM_STORAGE_KEY, customColor);
  } else {
    localStorage.removeItem(THEME_ACCENT_CUSTOM_STORAGE_KEY);
  }
}

async function applyTheme(id: string): Promise<void> {
  const requestId = ++activeThemeRequestId;
  removeThemeOverlay();
  removeAccentOverlay();
  removeThemeGoogleFontLinks();

  const key = styleLoaderPathForId(id);
  if (!key) {
    console.warn("[themes] Unknown or missing style for theme:", id);
    if (id !== DEFAULT_THEME_ID) {
      await applyTheme(DEFAULT_THEME_ID);
    } else {
      currentThemeId.set(DEFAULT_THEME_ID);
      currentThemeBgUrl.set("");
      syncThemeGoogleFonts(DEFAULT_THEME_ID);
    }
    return;
  }

  const load = themeStyles[key];
  const css = await load();
  if (requestId !== activeThemeRequestId) {
    return;
  }

  removeThemeOverlay();
  const style = document.createElement("style");
  style.id = "xss-theme-overlay";
  style.setAttribute("data-xss-theme-overlay", "");
  style.textContent = css;
  document.head.appendChild(style);
  currentThemeId.set(id);
  currentThemeBgUrl.set(getThemeOptionById(id).backgroundUrl ?? "");
  syncThemeGoogleFonts(id);
}

export async function initTheme(): Promise<void> {
  const [storedId, storedAccent] = await Promise.all([loadStoredThemeId(), loadStoredAccentState()]);
  const { id, migrated } = normalizeStoredThemeId(storedId);
  ensureWindowsAccentSubscription();
  await refreshWindowsThemeAccentColor();
  await applyTheme(id);
  if (migrated) {
    // The stored accent was picked against the old default palette; start
    // XSS on its own orange instead of carrying e.g. cyan over.
    await persistAccentState("", "");
    clearThemeAccentState();
    return;
  }
  applyResolvedAccent(id, storedAccent.accentKey, storedAccent.customColor);
}

export async function setUserTheme(id: string): Promise<void> {
  const next = normalizeStoredThemeId(id).id;
  const previous = get(currentThemeId);
  const persist = next === DEFAULT_THEME_ID ? "" : next;

  try {
    await PlatformService.SetTheme(persist);
  } catch {
    /* offline / early boot */
  }

  localStorage.setItem(THEME_STORAGE_KEY, next);

  if (next === previous) {
    return;
  }

  await persistAccentState("", "");
  clearThemeAccentState();
  await applyTheme(next);
  await setUserOverride(false);
}

export async function setUserThemeAccentPreset(accentKey: string): Promise<void> {
  const theme = getThemeOptionById(get(currentThemeId));
  const validAccentKey = validateAccentKey(theme, accentKey);
  const customColor = normalizeHexColor(get(currentThemeCustomAccentColor)) ?? "";

  if (validAccentKey === WINDOWS_THEME_ACCENT_KEY) {
    await refreshWindowsThemeAccentColor();
  }

  if (!validAccentKey || validAccentKey === theme.defaultAccentKey) {
    await persistAccentState("", customColor);
    applyResolvedAccent(theme.id, "", customColor);
    return;
  }

  await persistAccentState(validAccentKey, customColor);
  applyResolvedAccent(theme.id, validAccentKey, customColor);
}

export async function setUserThemeAccentCustom(color: string): Promise<void> {
  const theme = getThemeOptionById(get(currentThemeId));
  const normalized =
    normalizeHexColor(color) ?? resolveThemeAccent(theme.id).color ?? theme.defaultAccentColor;
  await persistAccentState(CUSTOM_THEME_ACCENT_KEY, normalized);
  applyResolvedAccent(theme.id, CUSTOM_THEME_ACCENT_KEY, normalized);
}

offlineMode.subscribe(() => {
  syncThemeGoogleFonts(get(currentThemeId));
});
