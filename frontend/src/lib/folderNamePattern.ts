/**
 * Matches a folder name against a pattern where `*` stands for any run of
 * characters, as in `XinSteamSwitcher-Authenticators-Backup-*`. Everything else is
 * literal, and matching ignores case: this only decides what to highlight, so
 * being generous costs nothing and a folder that fails still selects.
 */
export function folderNameMatches(name: string, pattern: string): boolean {
  const trimmedPattern = pattern.trim();
  const trimmedName = name.trim();
  if (!trimmedPattern || !trimmedName) return false;
  const matches = (pattern: string) => {
    const source = pattern
      .split("*")
      .map((part) => part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"))
      .join(".*");
    return new RegExp(`^${source}$`, "i").test(trimmedName);
  };
  if (matches(trimmedPattern)) return true;
  // Backups made before the rename carry the old app name; highlight those too.
  const legacyPattern = trimmedPattern.replace(/XinSteamSwitcher/gi, "TcNo-Acc-Switcher");
  return legacyPattern !== trimmedPattern && matches(legacyPattern);
}
