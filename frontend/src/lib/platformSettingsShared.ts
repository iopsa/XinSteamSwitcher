export const ARG_SILENT = "-silent";
export const ARG_OFFLINE = "-offline";

export const closingValues = ["Combined", "Close", "TaskKill"] as const;


export function closingLabel(v: string): string {
  if (v === "Combined") return "Combined (Best)";
  if (v === "Close") return "Close";
  if (v === "TaskKill") return "TaskKill (Old)";
  return v;
}


export const overrideStates: { v: number; key: string }[] = [
  { v: -1, key: "NoDefault" },
  { v: 1, key: "Online" },
  { v: 7, key: "Invisible" },
  { v: 0, key: "Offline" },
  { v: 2, key: "Busy" },
  { v: 3, key: "Away" },
  { v: 4, key: "Snooze" },
  { v: 5, key: "LookingToTrade" },
  { v: 6, key: "LookingToPlay" },
];

export function launchArgTokens(line: string): string[] {
  return line.trim().split(/\s+/).filter((x) => x.length > 0);
}

export function hasLaunchArgFlag(line: string, flag: string): boolean {
  const f = flag.trim().toLowerCase();
  return launchArgTokens(line).some((t) => t.toLowerCase() === f);
}

export function withLaunchArgFlag(line: string, flag: string, on: boolean): string {
  const f = flag.trim();
  const lower = f.toLowerCase();
  const parts = launchArgTokens(line).filter((t) => t.toLowerCase() !== lower);
  if (on) parts.push(f);
  return parts.join(" ");
}

export function sanitizeSettingsPayload(raw: unknown): Record<string, unknown> {
  const source = raw && typeof raw === "object" ? (raw as Record<string, unknown>) : {};
  const next: Record<string, unknown> = { ...source };
  // Game-shortcut settings from older builds are dropped, not carried back.
  delete next.Shortcuts;
  delete next.ShortcutsJson;
  delete next.AlwaysSwapOnShortcut;
  // Leftover fields nothing reads; do not carry them back to the backend.
  delete next.ShowLastUsed;
  delete next.ProfileImageExpiryDays;
  delete next.PullAccountImagesOnSwitch;
  if (!next.AccountNotes || typeof next.AccountNotes !== "object" || Array.isArray(next.AccountNotes)) {
    delete next.AccountNotes;
  }
  return next;
}

export function isClosingMethodForcedPayload(raw: unknown): boolean {
  if (!raw || typeof raw !== "object") return false;
  const o = raw as Record<string, unknown>;
  return o.ClosingMethodForced === true || o.closingMethodForced === true;
}

/** Tray account list bounds: 0 turns it off, 365 is the input's declared max. */
export const TRAY_MAX_MIN = 0;
export const TRAY_MAX_MAX = 365;

/**
 * A number input's min/max attributes do not stop typed, pasted or empty
 * values: bind:value happily yields null, NaN, fractions and out-of-range
 * numbers, which then got saved as-is. Clamp to an integer in range; an
 * empty/invalid entry falls back to `fallback` (the last saved value).
 */
export function normalizeTrayMax(value: unknown, fallback: number): number {
  const n = value === null || value === undefined || value === "" ? Number.NaN : Number(value);
  if (!Number.isFinite(n)) {
    return Math.min(TRAY_MAX_MAX, Math.max(TRAY_MAX_MIN, Math.trunc(fallback) || 0));
  }
  return Math.min(TRAY_MAX_MAX, Math.max(TRAY_MAX_MIN, Math.trunc(n)));
}

/** The part of a backup/restore result that says whether it was partial. */
export type BackupResultPartial = {
  warning?: string;
  skipped?: string[];
};

/**
 * A backup/restore that skipped paths (symlinks/junctions, unreadable
 * entries) finished, but it is not complete: the backend says so in
 * `warning` (with the skipped paths in `skipped`), and reporting plain
 * success would claim a completeness the archive does not have. Returns
 * the warning to show, or null when the result is clean. A skipped list
 * without a warning still counts as partial - the count is all the
 * caller needs to phrase it.
 */
export function partialBackupWarning(
  result: BackupResultPartial | null | undefined,
): { warning: string; skippedCount: number } | null {
  const warning = result?.warning?.trim() ?? "";
  const skippedCount = result?.skipped?.length ?? 0;
  if (!warning && skippedCount === 0) return null;
  return { warning, skippedCount };
}
