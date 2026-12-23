<script lang="ts">
  import * as AppEvents from "../../bindings/events/index.js";
  import { onDestroy, onMount } from "svelte";
  import SteamAccountAvatar from "../components/SteamAccountAvatar.svelte";
  import { cs2CooldownRemaining, cs2CooldownTooltip } from "../lib/steam/cs2Cooldown";
  import PlatformAccountsBase from "../components/PlatformAccountsBase.svelte";
  import type { AccountNameStatus, PlatformAccountAdapter, SharedMenuItems } from "../components/PlatformAccountAdapter";
  import type { MenuItemDef } from "../stores/contextMenu";
  import { pushToast } from "../stores/toast";
  import { t } from "../stores/i18n";
  import * as SteamService from "../../bindings/XinSteamSwitcher/internal/steam/steamservice.js";
  import {
    AccountPatch,
    SteamAccountEnrichmentDTO,
    SteamAccountListItemDTO,
  } from "../../bindings/XinSteamSwitcher/internal/steam/models.js";
  import { formatToastWithError, formatWailsError } from "../lib/formatWailsError";
  import * as AccountTagsService from "../../bindings/XinSteamSwitcher/internal/accounttags/service.js";
  import { buildSteamExtraMenu } from "../lib/steam/contextMenuBuilder";
  import type { SteamMenuDeps } from "../lib/steam/menuCommands";
  import type { SteamAccountRow } from "../lib/steam/types";
  import { steamAccountVisualKey } from "../lib/steam/accountVisualKey";
  import { emitSteamGuardMenuRequest } from "../lib/steam/steamGuardMenuRequest";
  import {
    refreshSteamGuardVaultUnlocked,
    steamGuardVaultUnlockedNow,
  } from "../lib/steam/steamGuardQuickCopy";
  import {
    clearSteamGuardActionAccount,
    publishSteamGuardActionAccounts,
  } from "../stores/steamGuardAction";
  import { steamSwitchCoordinator } from "../lib/steam/switchCoordinator";
  import { activeModal } from "../stores/modal";
  import {
    openSteamBrowserNow,
    steamBrowserAvailable,
    type SteamBrowserSite,
  } from "../lib/steam/steamBrowserOpen";
  import "../styles/miniprofile.scss";
  import "../styles/platformAccountsShared.scss";

  const PROFILE_PLACEHOLDER = "/img/BasicDefault.webp";

  /** Forget refusals Go names as i18n keys, so the shared toast can say them. */
  const STEAM_FORGET_ERR_KEYS = new Set([
    "Toast_Steam_ForgetHasAuthenticator",
    "Toast_Steam_ForgetNeedsVaultUnlock",
    "Toast_Steam_ForgetGuardUnavailable",
  ]);

  type SteamAccountPatch = AccountPatch & {
    avatarFrameUrl?: string; avatarFrameStillUrl?: string; miniProfileHtml?: string;
    showMiniProfile?: boolean; showAvatarFrame?: boolean;
    showSteamGuardLock?: boolean;
  };

  export let name: string;

  let steamMainEl: HTMLDivElement | null = null;

  function buildSteamExtraMenuAdapter(acc: SteamAccountRow, shared: SharedMenuItems): MenuItemDef[] {
    // This menu is built from the cached vault state; the refresh is for the next one.
    void refreshSteamGuardVaultUnlocked();
    return buildSteamExtraMenu(acc, shared, getSteamMenuDeps());
  }

  function getSteamMenuDeps(): SteamMenuDeps {
    return {
      name,
      openSteamGuard: emitSteamGuardMenuRequest,
      openSteamBrowser: steamBrowserSupported ? openSteamBrowserFromMenu : undefined,
      steamGuardVaultUnlocked: steamGuardVaultUnlockedNow(),
    };
  }

  $: adapter = {
    platformKey: "Steam",
    profileFallback: PROFILE_PLACEHOLDER,

    id: (a: SteamAccountRow) => a.steamId64,
    name: (a: SteamAccountRow) => a.displayName?.trim() || a.personaName?.trim() || a.steamId64,
    imageUrl: (a: SteamAccountRow) => a.imageUrl,
    imagePending: (a: SteamAccountRow) => a.avatarPending ?? false,
    currentSession: (a: SteamAccountRow) => a.currentSession ?? false,
    manualProfileImage: (a: SteamAccountRow) => a.manualProfileImage ?? false,
    tags: (a: SteamAccountRow) => a.tags,
    note: (a: SteamAccountRow) => a.note ?? "",
    shouldShowNote: (a: SteamAccountRow) => a.showShortNotes === true && !!(a.note ?? "").trim(),
    shouldShowLastUsed: (a: SteamAccountRow) => a.showLastLogin === true && !!(a.lastLogin ?? "").trim(),
    lastUsed: (a: SteamAccountRow) => a.lastLogin ?? "",
    accountLogin: (a: SteamAccountRow) => (a.accountName ?? "").trim(),

    // Forgetting a session-only Steam Guard account deletes that record with it,
    // which the shared prompt does not cover. An account with an authenticator is
    // never asked, because it is offered no Forget at all.
    forgetPrompt: (a: SteamAccountRow) =>
      a.steamGuardLoginOnly === true ? $t("Prompt_ForgetAccount_SteamGuard") : undefined,
    nameStatus: (a: SteamAccountRow): AccountNameStatus | null => {
      // VAC outranks limited: it is the harder verdict, and an account can be both.
      if (a.showVac === true && a.vac === true) return { kind: "vac", label: $t("Steam_Status_VacBanned") };
      if (a.showLimited === true && a.ltd === true) return { kind: "limited", label: $t("Steam_Status_Limited") };
      return null;
    },

    extraA11yStatus: (a: SteamAccountRow): string[] => {
      if (a.showCs2Cooldown === false) return [];
      const cooldown = cs2CooldownRemaining(a.cs2CooldownExpiresAt, a.cs2CooldownPermanent, Date.now());
      return cooldown ? [cs2CooldownTooltip(cooldown, $t)] : [];
    },

    visualKey: steamAccountVisualKey,

    loadAccountsList: async () => {
      const rows = await SteamService.GetSteamAccountsList();
      // No displayName here on purpose — it is enrichment-owned. This row is spread over the
      // existing one, so carrying the key at all would overwrite the community name already on
      // screen with the vdf persona until the enrichment round-trip lands.
      return rows.map((r: SteamAccountListItemDTO) => ({
        steamId64: r.steamId64,
        personaName: r.personaName,
        accountName: r.accountName,
        currentSession: r.currentSession ?? false,
        hasSteamGuard: r.hasSteamGuard ?? false,
        steamGuardPending: r.steamGuardPending ?? false,
        steamGuardLoginOnly: r.steamGuardLoginOnly ?? false,
      })) as SteamAccountRow[];
    },
    loadAccountsEnrichment: async () => {
      const rows = await SteamService.GetSteamAccountsEnrichment();
      return rows.map((r: SteamAccountEnrichmentDTO) => ({
        steamId64: r.steamId64,
        displayName: r.displayName,
        lastLogin: r.lastLogin,
        offline: r.offline ?? false,
        imageUrl: r.imageUrl,
        staticImageUrl: r.staticImageUrl,
        avatarPending: r.avatarPending ?? false,
        metaPending: r.metaPending ?? false,
        vac: r.vac ?? false,
        ltd: r.ltd ?? false,
        hasVisibleBan: r.hasVisibleBan ?? false,
        banStatusHidden: r.banStatusHidden ?? false,
        showSteamId: r.showSteamId ?? false,
        showVac: r.showVac ?? false,
        showLimited: r.showLimited ?? false,
        showLastLogin: r.showLastLogin ?? false,
        showAccUsername: r.showAccUsername ?? false,
        collectInfo: r.collectInfo ?? false,
        showShortNotes: r.showShortNotes ?? false,
        note: r.note ?? "",
        avatarFrameUrl: r.avatarFrameUrl,
        avatarFrameStillUrl: r.avatarFrameStillUrl,
        miniProfileHtml: r.miniProfileHtml,
        showMiniProfile: r.showMiniProfile ?? false,
        showAvatarFrame: r.showAvatarFrame ?? false,
        showSteamGuardLock: r.showSteamGuardLock ?? true,
        syncError: r.syncError ?? "",
        tags: r.tags,
        manualProfileImage: r.manualProfileImage ?? false,
        cs2CooldownExpiresAt: r.cs2CooldownExpiresAt ?? "",
        cs2CooldownPermanent: r.cs2CooldownPermanent ?? false,
        showCs2Cooldown: r.showCs2Cooldown ?? true,
      })) as SteamAccountRow[];
    },
    swapTo: (id: string) => steamSwitchCoordinator.swapToAccount(id, -1, []),
    saveOrder: (ids: string[]) => SteamService.SaveSteamAccountOrder(ids),
    addNew: () => steamSwitchCoordinator.addNew(),
    forget: async (id: string) => {
      try {
        await SteamService.ForgetSteamAccount(id);
      } catch (e) {
        // The shared Forget toast does no i18n of its own, so the keys Go names
        // its refusals with are resolved here rather than shown raw.
        throw new Error(formatWailsError(e, {
          i18nFirstLineKeys: STEAM_FORGET_ERR_KEYS,
          translateMessage: (key) => $t(key),
        }));
      }
    },
    rename: async (id: string, newName: string) => {
      await AccountTagsService.RenameAccount("Steam", id, newName);
    },
    changeImage: (id: string, path: string) => SteamService.ChangeAccountImage(id, path),
    clearManualImage: (id: string) => SteamService.ClearManualAccountProfileImage(id),
    getNote: (id: string) => AccountTagsService.GetAccountNote("Steam", id),
    setNote: (id: string, note: string) => AccountTagsService.SetAccountNote("Steam", id, note),
    launch: () => steamSwitchCoordinator.launchSteam(),
    closePlatform: () => SteamService.CloseSteam(),
    refreshOnWindowFocus: true,
    // Two calls, because Steam answers to two different clients here.
    // RefreshAllSteamImages drops the cached profile XML, miniprofile HTML and
    // avatars, which is everything the public community pages can tell us.
    // The CS2 rank, cooldown and Prime state are not on those pages at all -
    // they come from an authenticated GCPD read that only the Steam Guard sweep
    // can make, so without the second call a refresh can never move them.
    refreshAccounts: async () => {
      // Images first, but a refusal there (CollectInfo off) must not skip
      // the Guard sweep; it is rethrown after so the toast stays honest.
      let imageError: unknown = null;
      try {
        await SteamService.RefreshAllSteamImages();
      } catch (e) {
        imageError = e;
      }
      await SteamService.RefreshSteamGuardData();
      if (imageError) throw imageError;
    },
    refreshAllProfileImages: () => SteamService.RefreshAllSteamImages(),

    buildMenu: (_acc, shared) => buildSteamExtraMenuAdapter(_acc as SteamAccountRow, shared),
    // Right-click on empty space. Adding an account belongs to no row, and this
    // is the only way in that works when the list is empty.
    buildBackgroundMenu: () => [{
      label: $t("Context_NewAccount"),
      action: () => emitSteamGuardMenuRequest({
        action: "add", steamId64: "", accountName: "", displayName: "", pending: false,
      }),
    }],

    updateEventName: AppEvents.SteamAccountUpdated,

    // Its own event rather than an AccountPatch: that DTO's vac/ltd/imageUrl
    // fields carry no omitempty, so a cooldown-only patch would arrive with all
    // of them at their zero value and the merge would apply them.
    extraUpdateEvents: [
      {
        name: "steam-cs2-cooldown-updated",
        targetId: (raw: unknown) => ((raw as { steamId64?: string })?.steamId64 ?? "").trim(),
        apply: (raw: unknown, account: SteamAccountRow) => {
          const p = raw as {
            cs2CooldownExpiresAt?: string;
            cs2CooldownPermanent?: boolean;
            tags?: SteamAccountRow["tags"];
          };
          return {
            ...account,
            cs2CooldownExpiresAt: p.cs2CooldownExpiresAt ?? "",
            cs2CooldownPermanent: p.cs2CooldownPermanent === true,
            tags: Array.isArray(p.tags) ? p.tags : account.tags ?? [],
          } as SteamAccountRow;
        },
      },
    ],
    buildPatch: (raw: unknown) =>
      raw instanceof AccountPatch ? raw : AccountPatch.createFrom(raw as Record<string, unknown>),
    patchTargetId: (patch: unknown) => {
      const p = patch as { steamId64?: string };
      return (p.steamId64 ?? "").trim();
    },
    applyPatch: (patch: unknown, account: SteamAccountRow) => {
      const p = patch as SteamAccountPatch;
      // AccountPatch.imageUrl has no omitempty and the generated constructor defaults it to "",
      // so a patch that never touched the avatar still arrives carrying a blank. Treat blank as
      // "not carried", like the string fields below — nothing clears an avatar by sending "".
      const patchUrl = typeof p.imageUrl === "string" ? p.imageUrl.trim() : "";
      const nextUrl = patchUrl !== "" ? patchUrl : account.imageUrl;
      const errMsg = typeof p.error === "string" ? p.error : account.syncError ?? "";
      const nextManual = typeof p.manualProfileImage === "boolean" ? p.manualProfileImage : (account.manualProfileImage ?? false);
      return {
        ...account,
        imageUrl: nextUrl,
        vac: typeof p.vac === "boolean" ? p.vac : account.vac,
        ltd: typeof p.ltd === "boolean" ? p.ltd : account.ltd,
        avatarPending: typeof p.avatarPending === "boolean" ? p.avatarPending : account.avatarPending,
        metaPending: typeof p.metaPending === "boolean" ? p.metaPending : account.metaPending,
        manualProfileImage: nextManual, syncError: errMsg,
        displayName: typeof p.displayName === "string" && p.displayName.trim() !== "" ? p.displayName.trim() : account.displayName ?? "",
        staticImageUrl: typeof p.staticImageUrl === "string" && p.staticImageUrl.trim() !== "" ? p.staticImageUrl.trim() : account.staticImageUrl ?? "",
        avatarFrameUrl: typeof p.avatarFrameUrl === "string" && p.avatarFrameUrl.trim() !== "" ? p.avatarFrameUrl.trim() : account.avatarFrameUrl ?? "",
        avatarFrameStillUrl: typeof p.avatarFrameStillUrl === "string" && p.avatarFrameStillUrl.trim() !== "" ? p.avatarFrameStillUrl.trim() : account.avatarFrameStillUrl ?? "",
        miniProfileHtml: typeof p.miniProfileHtml === "string" && p.miniProfileHtml.trim() !== "" ? p.miniProfileHtml.trim() : account.miniProfileHtml ?? "",
        showMiniProfile: typeof p.showMiniProfile === "boolean" ? p.showMiniProfile : account.showMiniProfile,
        showAvatarFrame: typeof p.showAvatarFrame === "boolean" ? p.showAvatarFrame : account.showAvatarFrame,
        showSteamGuardLock: typeof p.showSteamGuardLock === "boolean" ? p.showSteamGuardLock : account.showSteamGuardLock,
      } as SteamAccountRow;
    },

    searchHay: (a: SteamAccountRow, trimmed: string) => {
      const parts = [a.displayName ?? "", a.personaName ?? "", a.note ?? ""];
      if (a.showAccUsername) parts.push(a.accountName ?? "");
      if (trimmed.toLowerCase().split(/\s+/).some((w) => /^\d{5,}$/.test(w))) parts.push(a.steamId64 ?? "");
      return parts.join("\n");
    },

    onAfterLoad: async (accounts: SteamAccountRow[], ctx) => {
      publishSteamGuardActionAccounts(accounts);
      if (!ctx?.hadCachedAccounts || ctx.enrichChanged) {
        SteamService.StartSteamProfileRefresh();
      }
      void refreshSteamGuardVaultUnlocked();
    },
  } satisfies PlatformAccountAdapter<SteamAccountRow>;

  // Hidden rather than shown-and-failing on a build with no session browser.
  let steamBrowserSupported = false;

  // The vault-unlocked flag the context menu reads is a cache: a menu is built
  // synchronously, so it can only report what was known last time. It is
  // refreshed while building one, which means the refresh lands for the next
  // menu - and the first right-click after unlocking the vault was missing
  // everything that flag gates.
  //
  // Unlocking happens in the Steam Guard window, so the cache is refreshed as
  // that window closes, which is before the user can reach a menu again.
  let steamGuardWasOpen = false;
  $: {
    const steamGuardOpen = $activeModal?.kind === "steamGuard";
    if (steamGuardWasOpen && !steamGuardOpen) void refreshSteamGuardVaultUnlocked();
    steamGuardWasOpen = steamGuardOpen;
  }

  function openSteamBrowserFromMenu(account: SteamAccountRow, site: SteamBrowserSite): void {
    void openSteamBrowserNow(account.steamId64, site)
      .then((result) => {
        // A session too old to renew is not an error to read and dismiss. Open
        // the Steam Guard window on the sign-in screen, which is the only thing
        // that can be done about it.
        if (!result.needsLogin) return;
        emitSteamGuardMenuRequest({
          action: "login-again",
          steamId64: account.steamId64,
          accountName: (account.accountName ?? "").trim(),
          displayName:
            account.displayName?.trim() || account.personaName?.trim() || account.steamId64,
          pending: account.steamGuardPending === true,
          imageUrl: account.imageUrl?.trim() || undefined,
          staticImageUrl: account.staticImageUrl?.trim() || undefined,
        });
      })
      .catch((error) => {
        pushToast({
          type: "error",
          message: formatToastWithError($t("SteamGuard_Error_BrowserOpenFailed"), error),
          duration: 8000,
        });
      });
  }

  onMount(() => {
    void steamBrowserAvailable().then((ok) => (steamBrowserSupported = ok));
  });

  onDestroy(() => {
    clearSteamGuardActionAccount();
  });
</script>

<div class="platform-page-shell" bind:this={steamMainEl}>
  <PlatformAccountsBase {name} {adapter}>
    <svelte:fragment slot="account-avatar" let:acc let:epoch let:fallback>
      <SteamAccountAvatar account={acc} {epoch} {fallback} boundary={steamMainEl} />
    </svelte:fragment>

    <svelte:fragment slot="account-before-name" let:acc>
      {@const a = acc}
      {#if a.showAccUsername && a.accountName}
        <p class="streamerCensor">{a.accountName}</p>
      {/if}
    </svelte:fragment>

    <!-- No account-after-name fragment: the cooldown and Prime states are
         managed tags drawn by AccountTagBubbles, and the CS2 rank is a game
         stats metric drawn in the stats row with every other game's. -->

    <svelte:fragment slot="account-after-stats" let:acc>
      {@const a = acc}
      {#if a.showSteamId}
        <p class="streamerCensor steamId">{a.steamId64}</p>
      {/if}
    </svelte:fragment>

    <svelte:fragment slot="account-footer" let:acc>
      {@const a = acc}
      {#if a.syncError}
        <div class="steam_meta_err" title={a.syncError}>{a.syncError}</div>
      {:else if a.metaPending || a.avatarPending}
        <div class="steam_meta_pending">{$t("Status_Updating")}</div>
      {/if}
    </svelte:fragment>
  </PlatformAccountsBase>
</div>
