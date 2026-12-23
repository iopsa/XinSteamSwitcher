import { get } from "svelte/store";
import * as PlatformService from "../../../bindings/XinSteamSwitcher/internal/platform/platformservice.js";
import { DEFAULT_THEME_ID, LEGACY_DEFAULT_THEME_ID } from "./types";
import { isKnownThemeId, styleLoaderPathForId, themeStyles } from "./catalog";
import { applyThemeAccent, removeAccentOverlay, removeThemeOverlay } from "./dom";
import { currentThemeId } from "./stores";
import { CHUNK_LOAD_TIMEOUT_MS, withLoadTimeout } from "../loadTimeout";

const THEME_STORAGE_KEY = "xss:theme";
// Pre-rename key, read as a fallback so existing preferences survive.
const LEGACY_THEME_STORAGE_KEY = "tcno:theme";
// Accent-picker keys written by older builds. Nothing reads them any
// more; init drops them so they do not linger in localStorage forever.
const REMOVED_ACCENT_STORAGE_KEYS = [
  "xss:theme-accent",
  "xss:theme-accent-custom",
  "tcno:theme-accent",
  "tcno:theme-accent-custom",
];

let activeThemeRequestId = 0;

async function loadStoredThemeId(): Promise<string> {
  try {
    return String((await PlatformService.GetTheme()) ?? "").trim();
  } catch {
    return (localStorage.getItem(THEME_STORAGE_KEY) ?? localStorage.getItem(LEGACY_THEME_STORAGE_KEY))?.trim() || "";
  }
}

/**
 * Maps a stored theme id to the theme that should actually load.
 * "" (fresh install / never changed) and the former upstream default both
 * land on Dark; Light is kept, every removed theme remaps to Dark.
 */
export function normalizeStoredThemeId(stored: string): string {
  const id = stored.trim();
  if (!id || id === LEGACY_DEFAULT_THEME_ID || !isKnownThemeId(id)) {
    return DEFAULT_THEME_ID;
  }
  return id;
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
      applyThemeAccent(DEFAULT_THEME_ID);
    }
    return;
  }

  const load = themeStyles[key];
  // A hung CSS chunk would also wedge the serialised theme-op queue behind
  // it, so every later flip queued forever with no error.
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
  // The fixed orange accent overlay goes back on top of the theme CSS,
  // on init and on every flip alike.
  applyThemeAccent(id);
}

export function initTheme(): Promise<void> {
  // Serialised with user flips: an init landing after a flip used to
  // re-apply the stored theme over the one just picked.
  return enqueueThemeOp(initThemeNow);
}

async function initThemeNow(): Promise<void> {
  for (const key of REMOVED_ACCENT_STORAGE_KEYS) {
    try {
      localStorage.removeItem(key);
    } catch {
      /* storage unavailable; the keys are inert either way */
    }
  }
  const id = normalizeStoredThemeId(await loadStoredThemeId());
  await applyTheme(id);
}

/**
 * Theme writes are serialised in click order: two rapid slider flips used
 * to interleave, the second reading the pre-flip theme and picking the
 * same target again.
 */
let themeOpQueue: Promise<unknown> = Promise.resolve();

function enqueueThemeOp<T>(op: () => Promise<T>): Promise<T> {
  const run = themeOpQueue.then(op, op);
  themeOpQueue = run.catch(() => {});
  return run;
}

/**
 * Applies the theme locally even when persisting it fails, then rethrows
 * the save failure so the picker can surface it.
 */
export function setUserTheme(id: string): Promise<void> {
  return enqueueThemeOp(() => setUserThemeNow(id));
}

async function setUserThemeNow(id: string): Promise<void> {
  const next = normalizeStoredThemeId(id);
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
    await applyTheme(next);
  }

  if (failure) {
    throw failure;
  }
}
