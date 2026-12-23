import { writable } from "svelte/store";
import type { AppBackgroundInfo } from "../../bindings/XinSteamSwitcher/internal/platform/models.js";

export type { AppBackgroundInfo };

/**
 * Brightness for a background nobody has measured — either there is no image, or
 * it was chosen before the app started sampling them. Consumers treat this as
 * "unknown" and fall back to sampling the loaded image on a canvas.
 */
export const UNMEASURED_LUMA = { measured: false, mean: 0, low: 0, high: 0 } as const;

const DEFAULT_BG: AppBackgroundInfo = {
  hasImage: false,
  imageUrl: "",
  opacity: 0.6,
  blur: 6.0,
  alignment: "center",
  fit: "cover",
  luma: UNMEASURED_LUMA,
};

/** App-wide background image state (updated reactively from backend). */
export const appBgInfo = writable<AppBackgroundInfo>({ ...DEFAULT_BG });

/** Platform-specific background image state for the currently active platform. */
export const platformBgInfo = writable<AppBackgroundInfo>({ ...DEFAULT_BG });
