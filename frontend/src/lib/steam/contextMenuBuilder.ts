import { get } from "svelte/store";
import { t } from "../../stores/i18n";
import type { MenuItemDef } from "../../stores/contextMenu";
import type { SharedMenuItems } from "../../components/PlatformAccountAdapter";
import type { SteamAccountRow } from "./types";
import { createSteamMenuCommands, type SteamMenuDeps } from "./menuCommands";
import { buildSteamGuardMenuItem, canForgetSteamAccount } from "./steamGuardMenu";
import { steamGuardCodeRemaining } from "./steamGuardCodePeriod";

export function buildSteamExtraMenu(
  acc: SteamAccountRow,
  shared: SharedMenuItems,
  deps: SteamMenuDeps,
): MenuItemDef[] {
  const tr = get(t);
  const rid = acc.steamId64;
  const commands = createSteamMenuCommands(acc, deps, tr);
  const steamGuard = buildSteamGuardMenuItem(acc, {
    openSteamGuard: deps.openSteamGuard,
    openBrowser: deps.openSteamBrowser,
    vaultUnlocked: deps.steamGuardVaultUnlocked,
  }, tr);

  const loginStates = [
    { st: 7, lab: tr("Invisible") }, { st: 0, lab: tr("Offline") }, { st: 1, lab: tr("Online") },
    { st: 2, lab: tr("Busy") }, { st: 3, lab: tr("Away") }, { st: 4, lab: tr("Snooze") },
    { st: 5, lab: tr("LookingToTrade") }, { st: 6, lab: tr("LookingToPlay") },
  ];

  const loginAsChildren: MenuItemDef[] = [
    { type: "search", label: tr("Context_Search") },
    ...loginStates.map((x) => ({
      label: x.lab,
      action: () => void commands.loginAs(x.st),
    })),
  ];

  const copyChildren: MenuItemDef[] = [
    // Only an open vault can produce a code, and only an authenticator has one.
    // The underline counts the code down so the click lands on a live code.
    ...(deps.steamGuardVaultUnlocked && acc.hasSteamGuard
      ? [{
          label: tr("Context_CopySteamGuardCode"),
          action: () => void commands.copySteamGuardCode(),
          progress: steamGuardCodeRemaining,
        }]
      : []),
    { label: tr("Context_CommunityUrl"), action: () => commands.copyCommunityUrl() },
    { label: tr("Context_CommunityUsername"), action: () => commands.copyCommunityUsername() },
    { label: tr("Context_LoginUsername"), action: () => commands.copyLoginUsername() },
    // Steam only shows an account its own trade URL, so this needs the session
    // the vault holds. A half-finished enrollment is excluded deliberately: it is
    // in the vault, but whether it holds a usable session is not guaranteed.
    ...(deps.steamGuardVaultUnlocked && (acc.hasSteamGuard || acc.steamGuardLoginOnly === true)
      ? [{
          label: tr("Context_Steam_TradeLink"),
          action: () => void commands.copyTradeLink(),
        }]
      : []),
    {
      label: tr("Context_CopySteamIdSubmenu"),
      children: [
        { label: tr("Context_Steam_Id64"), action: () => void commands.copySteamId("ID64") },
        { label: tr("Context_Steam_Id3"), action: () => void commands.copySteamId("ID3") },
        { label: tr("Context_Steam_Id32"), action: () => void commands.copySteamId("ID32") },
        // Same number as SteamID32, under the name Steam itself uses for it.
        { label: tr("Context_Steam_FriendCode"), action: () => void commands.copySteamId("FriendCode") },
        { label: tr("Context_Steam_Cs2FriendCode"), action: () => void commands.copySteamId("CS2FriendCode") },
      ],
    },
  ];

  const shortcutChildren: MenuItemDef[] = [
    { type: "search", label: tr("Context_Search") },
    ...loginStates.map((x) => ({
      label: x.lab,
      action: () => void commands.createShortcut(x.st, x.lab),
    })),
  ];

  return [
    shared.swapTo,
    steamGuard,
    { label: tr("Context_LoginAsSubmenu"), children: loginAsChildren },
    { label: tr("Context_CopySubmenu"), children: copyChildren },
    ...(shared.createShortcut ? [{ ...shared.createShortcut, children: shortcutChildren }] : []),
    shared.tags,
    {
      label: tr("Context_ManageSubmenu"),
      children: ([
        shared.gameStats,
        // Only for an account whose ban the settings would actually paint.
        // Nothing to hide otherwise, and nothing to restore.
        acc.hasVisibleBan
          ? {
              label: acc.banStatusHidden
                ? tr("Context_Steam_ShowBanStatus")
                : tr("Context_Steam_HideBanStatus"),
              action: () => void commands.setBanStatusHidden(!acc.banStatusHidden),
            }
          : null,
        {
          label: tr("Context_Steam_OpenUserdata"),
          action: () => void commands.openUserdataFolder(),
        },
        shared.changeImage,
        shared.notes,
        // No Forget for an account the vault holds an authenticator for: see
        // canForgetSteamAccount. A session-only record still forgets, and the
        // record goes with it.
        canForgetSteamAccount(acc) ? shared.forget : null,
      ] as (MenuItemDef | null)[]).filter((x): x is MenuItemDef => x != null),
    },
  ];
}
