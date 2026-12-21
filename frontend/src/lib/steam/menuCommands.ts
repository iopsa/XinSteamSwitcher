import { dismissToastById, pushToast } from "../../stores/toast";
import { copyText } from "../clipboard";
import { requestPlatformAccountsRefresh } from "../../stores/platformPage";
import type { SteamAccountRow, SteamGuardMenuRequest } from "./types";
import type { SteamBrowserSite } from "./steamBrowserSites";
import { formatToastWithError } from "../formatWailsError";
import { pushShortcutCreatedToast } from "../shortcutToast";
import type { SteamTradeLink } from "../steamGuardModal";
import { copySteamGuardCodeNow, fetchTradeLinkNow, refreshSteamGuardVaultUnlocked } from "./steamGuardQuickCopy";
import * as SteamService from "../../../bindings/XinSteamSwitcher/internal/steam/steamservice.js";
import * as Shortcuts from "wails-shortcuts-service";
import { steamSwitchCoordinator } from "./switchCoordinator";

type Translate = (key: string, vars?: Record<string, string | number>) => string;

/** Keys of the Go SteamIDFormats struct the copy submenu can hand to the clipboard. */
export type SteamIdCopyFormat = "ID64" | "ID3" | "STEAMx" | "ID32" | "FriendCode" | "CS2FriendCode";

export interface SteamMenuDeps {
  name: string;
  openSteamGuard: (request: SteamGuardMenuRequest) => void;
  /**
   * Opens a browser window signed in as an account. Absent when the build has
   * no session-browser support, which hides the entries rather than offering
   * something that cannot work.
   */
  openSteamBrowser?: (account: SteamAccountRow, site: SteamBrowserSite) => void;
  /** Last known vault state. Only an open vault can hand out a code. */
  steamGuardVaultUnlocked: boolean;
}

/**
 * Long enough to cover the request, so the progress toast is dismissed by the
 * answer rather than by its own timer. The Go side gives up at 20s.
 */
const tradeLinkFetchToastMs = 25000;

/** Words each way a trade link can fail to arrive, so none of them read as "no link". */
function tradeLinkFailureMessage(result: SteamTradeLink, tr: Translate): string {
  switch (result.state) {
    case "reauth":
      return tr("SteamGuard_TradeLink_NeedsLogin");
    case "rate-limit":
      return tr("SteamGuard_TradeLink_RateLimited");
    case "offline":
      return tr("SteamGuard_TradeLink_Offline");
    // A page Steam answered that carried no link. Nothing here is retryable, and
    // the account's own settings page is where it would be fixed.
    case "unavailable":
      return tr("SteamGuard_TradeLink_Unavailable");
    default:
      return tr("SteamGuard_Error_TradeLinkFailed");
  }
}

async function clipboardWrite(text: string, tr: Translate): Promise<void> {
  try {
    await copyText(text);
    pushToast({ type: "success", message: tr("Toast_Copied"), duration: 2500 });
  } catch {
    pushToast({ type: "error", message: tr("Toast_CopyFailed"), duration: 4000 });
  }
}

export function createSteamMenuCommands(acc: SteamAccountRow, deps: SteamMenuDeps, tr: Translate) {
  const rid = acc.steamId64;
  const accountDisplay = acc.displayName?.trim() || acc.personaName?.trim() || rid;
  const loginName = (acc.accountName ?? "").trim();

  return {
    async loginAs(personaState: number): Promise<void> {
      try {
        await steamSwitchCoordinator.swapToAccount(rid, personaState, []);
        pushToast({ type: "success", message: tr("Toast_AccountSwitched"), duration: 4000 });
      } catch (e) {
        pushToast({ type: "error", message: formatToastWithError(tr("Toast_SwitchFailed"), e), duration: 8000 });
      }
    },

    async createShortcut(personaState: number, label: string): Promise<void> {
      try {
        const res = await Shortcuts.CreateAccountShortcut("Steam", rid, accountDisplay, String(personaState), label, loginName);
        pushShortcutCreatedToast(res, tr);
      } catch (e) {
        pushToast({ type: "error", message: formatToastWithError(tr("Toast_SwitchFailed"), e), duration: 8000 });
      }
    },

    copyCommunityUrl(): void {
      void clipboardWrite(`https://steamcommunity.com/profiles/${rid}`, tr);
    },

    copyCommunityUsername(): void {
      void clipboardWrite(accountDisplay, tr);
    },

    copyLoginUsername(): void {
      void clipboardWrite(loginName || rid, tr);
    },

    async copySteamId(format: SteamIdCopyFormat): Promise<void> {
      try {
        const formats = await SteamService.GetSteamIDFormats(rid);
        void clipboardWrite(formats[format] ?? (format === "ID64" ? rid : ""), tr);
      } catch {
        if (format === "ID64") void clipboardWrite(rid, tr);
      }
    },

    // The code never reaches the page: Go writes it to the secure clipboard,
    // which clears it again when it expires.
    async copySteamGuardCode(): Promise<void> {
      try {
        await copySteamGuardCodeNow(rid);
        pushToast({ type: "success", message: tr("SteamGuard_Code_Copied"), duration: 2500 });
      } catch (e) {
        pushToast({
          type: "error",
          message: formatToastWithError(tr("SteamGuard_Error_CodeCopyFailed"), e),
          duration: 8000,
        });
        // A locked vault is the likeliest reason, so stop offering the row.
        void refreshSteamGuardVaultUnlocked();
      }
    },

    // Read from Steam on every click rather than remembered. The token in a trade
    // URL is rotated whenever the user presses "Create New URL" on Steam's own
    // settings page, and nothing tells this app when that happened - so a
    // remembered link is one that silently stops working.
    async copyTradeLink(): Promise<void> {
      const pending = pushToast({
        type: "info",
        message: tr("SteamGuard_TradeLink_Fetching"),
        duration: tradeLinkFetchToastMs,
      });
      try {
        const result = await fetchTradeLinkNow(rid);
        dismissToastById(pending);
        if (result.state === "ok" && result.url) {
          await clipboardWrite(result.url, tr);
          return;
        }
        pushToast({ type: "error", message: tradeLinkFailureMessage(result, tr), duration: 8000 });
        // A rejected session is the likeliest reason the vault can no longer
        // answer, so stop offering the rows that depend on it.
        if (result.needsLogin) void refreshSteamGuardVaultUnlocked();
      } catch (e) {
        dismissToastById(pending);
        pushToast({
          type: "error",
          message: formatToastWithError(tr("SteamGuard_Error_TradeLinkFailed"), e),
          duration: 8000,
        });
        void refreshSteamGuardVaultUnlocked();
      }
    },

    // Hiding is a display preference, so the row has to repaint: the ban flags
    // are computed server-side and only come back with the account list.
    async setBanStatusHidden(hidden: boolean): Promise<void> {
      try {
        await SteamService.SetBanStatusHidden(rid, hidden);
        requestPlatformAccountsRefresh(deps.name);
      } catch (e) {
        pushToast({ type: "error", message: formatToastWithError(tr("Toast_SaveFailed"), e), duration: 8000 });
      }
    },

    async openUserdataFolder(): Promise<void> {
      try {
        await SteamService.OpenUserdataFolder(rid);
      } catch (e) {
        pushToast({ type: "error", message: formatToastWithError(tr("Toast_LaunchFailed"), e), duration: 8000 });
      }
    },
  };
}
