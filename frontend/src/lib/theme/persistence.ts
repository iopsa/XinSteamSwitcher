import { get } from "svelte/store";
import * as PlatformService from "../../../bindings/XinSteamSwitcher/internal/platform/platformservice.js";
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
  removeThemeOverlay,
  removeAccentOverlay,
  applyResolvedAccent,
  validateAccentKey,
  clearThemeAccentState,
  ensureWindowsAccentSubscription,
} from "./dom";
import { supportsWindowsThemeAccent } from "./dom";
import { currentThemeId, currentThemeAccentKey, currentThemeCustomAccentColor, currentWindowsThemeAccentColor } from "./stores";
import { CHUNK_LOAD_TIMEOUT_MS, withLoadTimeout } from "../loadTimeout";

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
 * land on Dark; Light is kept, every removed theme remaps to Dark.
 * `migrated` marks the legacy-default remap, whose stored accent belonged
 * to the old palette and must not override the Dark orange.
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

/**
 * Persists the accent to the settings file, mirroring it in localStorage as
 * the early-boot fallback. A backend failure still updates the mirror, then
 * rethrows so the caller can tell the user the choice may not survive a
 * restart instead of silently swallowing it.
 */
async function persistAccentState(accentKey: string, customColor: string): Promise<void> {
  let failure: unknown = null;
  try {
    await Promise.all([
      PlatformService.SetThemeAccentPreset(accentKey),
      PlatformService.SetThemeAccentCustom(customColor),
    ]);
  } catch (e) {
    failure = e;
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

  if (failure) {
    throw failure;
  }
}

async function applyTheme(id: string): Promise<void> {
  const requestId = ++activeThemeRequestId;
  // The old overlay stays until the new CSS is in hand: stripping it first
  // left the window unthemed (and the accent gone) for the whole load, and
  // permanently if the chunk failed.

  const key = styleLoaderPathForId(id);
  if (!key) {
    console.warn("[themes] Unknown or missing style for theme:", id);
    if (id !== DEFAULT_THEME_ID) {
      await applyTheme(DEFAULT_THEME_ID);
    } else {
      currentThemeId.set(DEFAULT_THEME_ID);
    }
    return;
  }

  const load = themeStyles[key];
  // A hung CSS chunk would also wedge the serialised theme-op queue behind
  // it, so every later flip/accent pick queued forever with no error.
  const css = await withLoadTimeout(load(), CHUNK_LOAD_TIMEOUT_MS, "Theme chunk timed out");
  if (requestId !== activeThemeRequestId) {
    return;
  }

  removeThemeOverlay();
  removeAccentOverlay();
  const style = document.createElement("style");
  style.id = "xss-theme-overlay";
  style.setAttribute("data-xss-theme-overlay", "");
  style.textContent = css;
  document.head.appendChild(style);
  currentThemeId.set(id);
}

export function initTheme(): Promise<void> {
  // Serialised with user flips: an init landing after a flip used to
  // re-apply the stored theme over the one just picked.
  return enqueueThemeOp(initThemeNow);
}

async function initThemeNow(): Promise<void> {
  const [storedId, storedAccent] = await Promise.all([loadStoredThemeId(), loadStoredAccentState()]);
  const { id, migrated } = normalizeStoredThemeId(storedId);
  ensureWindowsAccentSubscription();
  await refreshWindowsThemeAccentColor();
  await applyTheme(id);
  if (migrated) {
    // The stored accent was picked against the old default palette; start
    // Dark on its own orange instead of carrying e.g. cyan over.
    // Boot-time migration: a failed clear is retried next launch, and there
    // is no user action to attach an error toast to yet.
    await persistAccentState("", "").catch(() => {});
    clearThemeAccentState();
    return;
  }
  applyResolvedAccent(id, storedAccent.accentKey, storedAccent.customColor);
}

/**
 * Theme and accent writes are serialised in click order. Each one reads the
 * current theme/accent stores, so two rapid slider flips (or an accent pick
 * landing mid-flip) used to interleave: the second flip read the pre-flip
 * theme and picked the same target again, and an accent validated against
 * the old theme was then applied to the new one.
 */
let themeOpQueue: Promise<unknown> = Promise.resolve();

function enqueueThemeOp<T>(op: () => Promise<T>): Promise<T> {
  const run = themeOpQueue.then(op, op);
  themeOpQueue = run.catch(() => {});
  return run;
}

/**
 * Applies the theme locally even when persisting it fails, then rethrows the
 * first save failure so the picker can surface it.
 */
export function setUserTheme(id: string): Promise<void> {
  return enqueueThemeOp(() => setUserThemeNow(id));
}

async function setUserThemeNow(id: string): Promise<void> {
  const next = normalizeStoredThemeId(id).id;
  const previous = get(currentThemeId);
  const persist = next === DEFAULT_THEME_ID ? "" : next;

  let failure: unknown = null;
  try {
    await PlatformService.SetTheme(persist);
  } catch (e) {
    failure = e;
  }

  localStorage.setItem(THEME_STORAGE_KEY, next);

  if (next !== previous) {
    // Keep the accent across the flip instead of clearing it: only the
    // carried form (see carryAccentAcrossTheme) is written back.
    const carried = carryAccentAcrossTheme(
      next,
      get(currentThemeAccentKey),
      get(currentThemeCustomAccentColor),
    );
    try {
      await persistAccentState(carried.accentKey, carried.customColor);
    } catch (e) {
      failure ??= e;
    }
    await applyTheme(next);
    applyResolvedAccent(next, carried.accentKey, carried.customColor);
  }

  if (failure) {
    throw failure;
  }
}

/**
 * The accent to keep when flipping Dark <-> Light. A flip used to clear the
 * stored accent outright, so trying the other theme silently threw away a
 * custom colour for good. Custom and Windows accents carry over as-is;
 * presets carry when the other theme offers the same key, with the neutral
 * White (Dark) / Black (Light) pair mapping onto each other. Anything else
 * falls back to the new theme's default ("").
 */
export function carryAccentAcrossTheme(
  nextThemeId: string,
  accentKey: string,
  customColor: string,
): { accentKey: string; customColor: string } {
  const theme = getThemeOptionById(nextThemeId);
  const validCustomColor = normalizeHexColor(customColor) ?? "";
  if (accentKey === CUSTOM_THEME_ACCENT_KEY && validCustomColor) {
    return { accentKey: CUSTOM_THEME_ACCENT_KEY, customColor: validCustomColor };
  }
  if (accentKey === WINDOWS_THEME_ACCENT_KEY && supportsWindowsThemeAccent()) {
    return { accentKey: WINDOWS_THEME_ACCENT_KEY, customColor: validCustomColor };
  }
  const counterpart = accentKey === "white" ? "black" : accentKey === "black" ? "white" : accentKey;
  if (counterpart && counterpart !== theme.defaultAccentKey &&
      theme.accents.some((option) => option.id === counterpart)) {
    return { accentKey: counterpart, customColor: validCustomColor };
  }
  return { accentKey: "", customColor: validCustomColor };
}

export function setUserThemeAccentPreset(accentKey: string): Promise<void> {
  return enqueueThemeOp(() => setUserThemeAccentPresetNow(accentKey));
}

async function setUserThemeAccentPresetNow(accentKey: string): Promise<void> {
  const theme = getThemeOptionById(get(currentThemeId));
  const validAccentKey = validateAccentKey(theme, accentKey);
  const customColor = normalizeHexColor(get(currentThemeCustomAccentColor)) ?? "";

  if (validAccentKey === WINDOWS_THEME_ACCENT_KEY) {
    await refreshWindowsThemeAccentColor();
  }

  const storedKey =
    !validAccentKey || validAccentKey === theme.defaultAccentKey ? "" : validAccentKey;
  try {
    await persistAccentState(storedKey, customColor);
  } finally {
    // Show the picked accent even if saving it failed; the error still
    // propagates to the picker for a toast.
    applyResolvedAccent(theme.id, storedKey, customColor);
  }
}

let pendingCustomAccent: string | null = null;
let customAccentQueued = false;

export function setUserThemeAccentCustom(color: string): Promise<void> {
  // The colour picker fires continuously while dragging; queueing every
  // intermediate colour would replay the whole drag through the backend.
  pendingCustomAccent = color;
  if (customAccentQueued) return themeOpQueue.then(() => {});
  customAccentQueued = true;
  return enqueueThemeOp(async () => {
    customAccentQueued = false;
    const latest = pendingCustomAccent ?? color;
    pendingCustomAccent = null;
    await setUserThemeAccentCustomNow(latest);
  });
}

async function setUserThemeAccentCustomNow(color: string): Promise<void> {
  const theme = getThemeOptionById(get(currentThemeId));
  const normalized =
    normalizeHexColor(color) ?? resolveThemeAccent(theme.id).color ?? theme.defaultAccentColor;
  try {
    await persistAccentState(CUSTOM_THEME_ACCENT_KEY, normalized);
  } finally {
    applyResolvedAccent(theme.id, CUSTOM_THEME_ACCENT_KEY, normalized);
  }
}
