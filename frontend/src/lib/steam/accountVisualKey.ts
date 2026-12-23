import type { SteamAccountRow } from "./types";

export function steamAccountVisualKey(account: SteamAccountRow): string {
  return JSON.stringify([
    account.steamId64,
    account.personaName ?? "",
    account.displayName ?? "",
    account.accountName ?? "",
    account.imageUrl ?? "",
    account.staticImageUrl ?? "",
    account.avatarFrameUrl ?? "",
    account.avatarFrameStillUrl ?? "",
    account.avatarPending ?? false,
    account.metaPending ?? false,
    account.manualProfileImage ?? false,
    account.currentSession ?? false,
    account.offline ?? false,
    account.vac ?? false,
    // Ban badge/name state: hiding a ban flips these without touching vac,
    // and the tile (and its context menu) kept painting the old state.
    account.hasVisibleBan ?? false,
    account.banStatusHidden ?? false,
    account.ltd ?? false,
    account.lastLogin ?? "",
    account.showSteamId ?? false,
    account.showVac ?? false,
    account.showLimited ?? false,
    account.showLastLogin ?? false,
    account.showAccUsername ?? false,
    account.collectInfo ?? false,
    account.showShortNotes ?? false,
    account.note ?? "",
    account.miniProfileHtml ?? "",
    account.showMiniProfile ?? false,
    account.showAvatarFrame ?? false,
    account.syncError ?? "",
    account.tags ?? [],
    // Anything the tile draws has to be here: applyAccountPatch and
    // rowsVisuallyChanged both bail when the key is unchanged, so a field left
    // out silently never repaints.
    account.showSteamGuardLock ?? false,
    // The badge variant itself: without these a vault change that only flips
    // stored/pending state kept the old lock colour on the tile.
    account.hasSteamGuard ?? false,
    account.steamGuardPending ?? false,
    account.steamGuardLoginOnly ?? false,
    account.cs2CooldownExpiresAt ?? "",
    account.cs2CooldownPermanent ?? false,
    account.showCs2Cooldown ?? false,
  ]);
}
