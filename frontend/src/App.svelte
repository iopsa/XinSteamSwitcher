<script lang="ts">
  import * as AppEvents from "../bindings/events/index.js";
  import { onMount } from "svelte";
  import { get } from "svelte/store";
  import { fade, fly } from "svelte/transition";
  import { cubicOut } from "svelte/easing";
  import { Events } from "@wailsio/runtime";
  import { initStreamerMode } from "./stores/streamerMode";
  import { initScreenCovered } from "./stores/screenCovered";
  import { DUR, EASE } from "./lib/animation";
  import { installInputModalityTracking } from "./lib/inputModality";
  import TitleBar from './components/TitleBar.svelte'
  import AppModal from './components/AppModal.svelte'
  import Toast from './components/Toast.svelte'
  import FileDropOverlay from './components/FileDropOverlay.svelte'
  import UserDataMoveOverlay from './components/UserDataMoveOverlay.svelte'
  import AppLockOverlay from './components/AppLockOverlay.svelte'
  import SecurityProgressOverlay from './components/SecurityProgressOverlay.svelte'
  import ContextMenu from './components/ContextMenu.svelte'
  import BackgroundDropZones from './components/BackgroundDropZones.svelte'
  import ActionBar from './components/ActionBar.svelte'
  import { route, navDirection, applyNavigateJSON, navigateBackLikeButton, navigateForward } from './stores/nav'
  import { installPageStatsTracking } from "./lib/pageStatsTrack";
  import { loadPageModule, prefetchCommonPages } from "./lib/pageLoaders";
  import { actionBarStatus } from './stores/fileDrop'
  import { t } from "./stores/i18n";
  import * as PlatformService from "../bindings/XinSteamSwitcher/internal/platform/platformservice.js";
  import { pushToast, setToastsHeldForLock } from "./stores/toast";
  import { formatToastWithError } from "./lib/formatWailsError";
  import { registerSvgRenderBridge } from "./lib/svgRenderBridge";
  import { runLegacyInstallPromptIfNeeded } from "./lib/legacyInstallPrompt";
  import { activeModal, openConfirm } from "./stores/modal";
  import { contextMenu, closeContextMenu } from "./stores/contextMenu";
  import {
    closeSearchOverlay,
    openSearchOverlay,
    searchOverlayCtrl,
    searchOverlayPendingAppend,
  } from "./stores/searchOverlay";
  import {
    commandPaletteHotkey,
    eventMatchesCommandPaletteHotkey,
    loadCommandPaletteHotkey,
  } from "./stores/commandPalette";
  import { platformActionBusy } from "./stores/platformPage";
  import { pageFrameAlert } from "./stores/pageFrameAlert";
  import {
    listInterruptedRestores,
    loadSecurityStatus,
    repairInterruptedRestore,
    securityGateClosed,
    securityStatus,
    securityStatusLoaded,
  } from "./stores/security";
  import { appBgInfo, platformBgInfo, UNMEASURED_LUMA } from "./stores/backgroundImage";
  import type { AppBackgroundInfo } from "./stores/backgroundImage";
  import { currentThemeId } from "./lib/theme/stores";
  import { syncBackdropInk, applyBackdropInk } from "./lib/theme/backdropDom";
  import {
    backgroundObjectPosition,
    normalizeBackgroundAlignment,
    normalizeBackgroundFit,
  } from "./lib/backgroundDisplay";
  import { applyUserDataMoveProgress } from "./stores/userDataMove";
  import { createControllerInputController } from "./lib/controllerInput";
  import { controllerSupportEnabled, loadControllerSupportEnabled } from "./stores/controllerSupport";
  import { preventUnmodifiedBrowserContextMenu } from "./lib/actions/contextMenu";
  import { installSteamGuardBridge } from "./lib/steamGuardBridge";
  import { escapeHtml } from "./lib/html";

  function resolveActiveBg(
    r: typeof $route,
    app: AppBackgroundInfo,
    plat: AppBackgroundInfo
  ): AppBackgroundInfo | null {
    const isPlatformPage =
      r.page === "platform" ||
      r.page === "platform-settings" ||
      r.page === "steam-advanced-clearing" ||
      r.page === "steam-confirmations" ||
      r.page === "steam-server-picker";
    if (isPlatformPage && plat.hasImage) return plat;
    if (app.hasImage) return app;
    return null;
  }

  // The backgrounds arrive async: the app background once at startup, the
  // platform background on every transition. Until both have answered, hold
  // whatever is already showing instead of flashing the app background over
  // the platform one (or vice versa) on every transition.
  let activeBg: AppBackgroundInfo | null = null;
  let appBgLoaded = false;
  let platformBgPending = 0;
  $: {
    const next = resolveActiveBg($route, $appBgInfo, $platformBgInfo);
    if (appBgLoaded && platformBgPending === 0) activeBg = next;
  }
  $: showActionBar = $route.page === "platform";

  // Locking must not leave a context menu or the search overlay live over
  // (or keyboard-reachable under) the lock screen. The boot gate counts
  // too: until the status load lands the app is treated as locked.
  // Toasts are held for the same reason - they must neither expire unseen
  // under the lock nor leak account names over it.
  $: {
    setToastsHeldForLock($securityGateClosed);
    if ($securityGateClosed) {
      if (get(contextMenu)) closeContextMenu();
      if (get(searchOverlayCtrl).open) closeSearchOverlay();
    }
  }

  // Navigation must not leave page-scoped overlays behind: a search or
  // context menu opened on the accounts page used to survive the trip to
  // Settings and greet the user, stale query and all, on return - and its
  // actions still pointed at the page that was left.
  let lastRouteKey = "";
  $: {
    const routeKey = $route.page + ("platformName" in $route ? $route.platformName : "");
    if (lastRouteKey && routeKey !== lastRouteKey) {
      if (get(contextMenu)) closeContextMenu();
      if (get(searchOverlayCtrl).open) closeSearchOverlay();
    }
    lastRouteKey = routeKey;
  }

  // Content sitting straight on the wallpaper needs a text colour chosen for that
  // wallpaper, not for the theme. Re-derived whenever the background changes, and
  // again when the theme does, since the theme colour is half of what the image is
  // composited against.
  let bgLayerEl: HTMLImageElement | null = null;
  $: {
    void $currentThemeId;
    if (activeBg?.hasImage) {
      syncBackdropInk(activeBg.luma, activeBg.opacity, bgLayerEl);
    } else {
      applyBackdropInk(null);
    }
  }

  /** Backgrounds the backend never measured get sampled once the image decodes. */
  function onBgLayerLoad(event: Event): void {
    bgLayerEl = event.currentTarget as HTMLImageElement;
    if (activeBg?.hasImage && !activeBg.luma?.measured) {
      syncBackdropInk(activeBg.luma, activeBg.opacity, bgLayerEl);
    }
  }

  /**
   * The leaving and arriving pages overlap for the length of the crossfade, so
   * the arriving one has to paint on top. Svelte hands the same `<main>` back
   * when a branch re-enters mid-fade, so whatever the leave sets has to be
   * undone on enter or it sticks. Inline rather than by class: Svelte scopes
   * its stylesheet at compile time, so a class added from script matches
   * nothing.
   *
   * Hit-testing needs nothing here - Svelte sets `inert` on an element it is
   * transitioning out, and clears it again if the element comes back.
   */
  function onPageEnter(event: Event): void {
    (event.currentTarget as HTMLElement).style.zIndex = "2";
  }

  function onPageLeave(event: Event): void {
    (event.currentTarget as HTMLElement).style.zIndex = "1";
  }

  let pageLoadAttempt = 0;
  let restoreRepairPromptOpen = false;
  let restoreRepairPromptDismissed = false;

  $: if (
    $securityStatusLoaded &&
    !$securityStatus.appLocked &&
    $securityStatus.interruptedRestorePending &&
    !$activeModal &&
    !restoreRepairPromptOpen &&
    !restoreRepairPromptDismissed
  ) {
    void promptInterruptedRestoreRepair();
  }

  /**
   * One shared instance rather than a literal per call. `platformBgInfo` is
   * written from a reactive block and read by another; a fresh object each pass
   * meant the store always looked changed, and under Svelte 5 the two blocks
   * drove each other forever. Identity is the signal that nothing moved.
   */
  const NO_PLATFORM_BG: AppBackgroundInfo = {
    hasImage: false,
    imageUrl: "",
    opacity: 0.6,
    blur: 4.0,
    alignment: "center",
    fit: "cover",
    luma: UNMEASURED_LUMA,
  };

  function clearPlatformBg(): void {
    if (get(platformBgInfo) !== NO_PLATFORM_BG) {
      platformBgInfo.set(NO_PLATFORM_BG);
    }
  }

  async function loadPlatformBg(platformName: string): Promise<void> {
    platformBgPending += 1;
    try {
      const info = await PlatformService.GetPlatformBackground(platformName);
      platformBgInfo.set(info);
    } catch {
      clearPlatformBg();
    } finally {
      platformBgPending -= 1;
    }
  }

  $: {
    const r = $route;
    if (r.page === "platform" || r.page === "platform-settings") {
      void loadPlatformBg(r.platformName);
    } else if (
      r.page === "steam-advanced-clearing" ||
      r.page === "steam-confirmations" ||
      r.page === "steam-server-picker"
    ) {
      void loadPlatformBg("Steam");
    } else {
      clearPlatformBg();
    }
  }

  function isEditableTarget(t: EventTarget | null): boolean {
    if (!t || !(t instanceof HTMLElement)) {
      return false;
    }
    if (t.isContentEditable) {
      return true;
    }
    const tag = t.tagName;
    if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") {
      return true;
    }
    return t.closest("input, textarea, select, [contenteditable]") !== null;
  }

  async function promptInterruptedRestoreRepair(): Promise<void> {
    restoreRepairPromptOpen = true;
    try {
      const restores = await listInterruptedRestores().catch(() => []);
      const labels = restores
        .map((r) => [r.platformKey, r.accountName || r.uniqueId || r.journalPath].filter(Boolean).join(" / "))
        .filter(Boolean);
      const body = [
        `<p>${escapeHtml($t("Security_InterruptedRestore_Body"))}</p>`,
        labels.length
          ? `<p>${escapeHtml($t("Security_InterruptedRestore_Affected"))}</p><ul>${labels
              .map((label) => `<li>${escapeHtml(label)}</li>`)
              .join("")}</ul>`
          : "",
      ].join("");
      const ok = await openConfirm({
        title: $t("Security_InterruptedRestore_Title"),
        body,
        positiveLabel: $t("Security_InterruptedRestore_Repair"),
        negativeLabel: $t("Security_InterruptedRestore_Later"),
        style: "yesno",
      });
      restoreRepairPromptDismissed = !ok;
      if (!ok) return;
      await repairInterruptedRestore();
      pushToast({ type: "success", message: $t("Security_InterruptedRestore_Repaired"), duration: 5000 });
      await loadSecurityStatus();
    } catch (e) {
      restoreRepairPromptDismissed = true;
      pushToast({
        type: "error",
        message: formatToastWithError($t("Security_InterruptedRestore_RepairFailed"), e),
        duration: 8000,
      });
    } finally {
      restoreRepairPromptOpen = false;
    }
  }

  function onGlobalKeydownCapture(e: KeyboardEvent): void {
    if (get(securityGateClosed)) {
      return;
    }
    const r = get(route);
    if (r.page !== "platform") {
      return;
    }
    if (get(activeModal)) {
      return;
    }
    if (get(contextMenu)) {
      return;
    }
    const hotkey = get(commandPaletteHotkey);
    const isConfiguredCommandHotkey = eventMatchesCommandPaletteHotkey(e, hotkey);
    if (isConfiguredCommandHotkey) {
      if (isEditableTarget(e.target)) {
        return;
      }
      e.preventDefault();
      openSearchOverlay(">");
      return;
    }
    if (e.ctrlKey || e.metaKey || e.altKey) {
      return;
    }
    if (e.key.length !== 1) {
      return;
    }
    // Space activates the focused button/radio and scrolls; it is never a
    // useful first search character, so type-to-search must not claim it.
    if (e.key === " ") {
      return;
    }
    const so = get(searchOverlayCtrl);
    if (so.open) {
      if (isEditableTarget(e.target)) {
        return;
      }
      e.preventDefault();
      searchOverlayPendingAppend.set(e.key);
      return;
    }
    if (isEditableTarget(e.target)) {
      return;
    }
    e.preventDefault();
    openSearchOverlay(e.key);
  }

  function canHandleGlobalNavInput(target: EventTarget | null): boolean {
    if (get(securityGateClosed)) {
      return false;
    }
    if (get(activeModal) || get(contextMenu)) {
      return false;
    }
    return !isEditableTarget(target);
  }

  function onGlobalHistoryKeydownCapture(e: KeyboardEvent): void {
    if (!canHandleGlobalNavInput(e.target)) {
      return;
    }
    const key = e.key;
    const isBack = key === "BrowserBack" || (e.altKey && key === "ArrowLeft");
    const isForward = key === "BrowserForward" || (e.altKey && key === "ArrowRight");
    if (!isBack && !isForward) {
      return;
    }
    e.preventDefault();
    if (isBack) {
      navigateBackLikeButton();
      return;
    }
    navigateForward();
  }

  function onGlobalHistoryMouseUpCapture(e: MouseEvent): void {
    if (!canHandleGlobalNavInput(e.target)) {
      return;
    }
    if (e.button !== 3 && e.button !== 4) {
      return;
    }
    e.preventDefault();
    if (e.button === 3) {
      navigateBackLikeButton();
      return;
    }
    navigateForward();
  }

  onMount(() => {
    // Failure leaves the fail-closed gate up with a retry; it is not an
    // unhandled rejection and never an unlocked app.
    void loadSecurityStatus().catch(() => {});
    // Resolves after the first paint; the html class it sets is what censors the
    // account lists, so hydrate it before any of them can mount.
    let offStreamerMode: (() => void) | undefined;
    void initStreamerMode().then((off) => { offStreamerMode = off; });
    // Lets the account list drop its animated avatar frames while a game holds
    // the screen. Hydrates once, then follows the backend's WinEvent hooks.
    initScreenCovered();
    void loadCommandPaletteHotkey();
    // Loaded-or-failed both count as settled: on failure there is no user
    // wallpaper to protect, so the theme background may show.
    void PlatformService.GetAppBackground().then((info) => {
      appBgInfo.set(info);
    }).catch(() => {}).finally(() => {
      appBgLoaded = true;
    });

	    const offPageStats = installPageStatsTracking();
	    const offSteamGuard = installSteamGuardBridge();
    const offSvgBridge = registerSvgRenderBridge();
    const offInputModality = installInputModalityTracking();
    const controllerInput = createControllerInputController();
    const offControllerSupport = controllerSupportEnabled.subscribe((enabled) => {
      controllerInput.setEnabled(enabled);
    });
    void loadControllerSupportEnabled();
    const offNav = Events.On(AppEvents.Navigate, (ev) => {
      const raw = typeof ev.data === "string" ? ev.data : "";
      applyNavigateJSON(raw);
    });
    void runLegacyInstallPromptIfNeeded().catch(() => {});

    const schedulePrefetch = (): void => {
      prefetchCommonPages();
    };
    if (typeof requestIdleCallback === "function") {
      requestIdleCallback(schedulePrefetch);
    } else {
      setTimeout(schedulePrefetch, 1500);
    }




    const offUserDataMoveProgress = Events.On(AppEvents.UserdataMoveProgress, (ev) => {
      const data = ev.data;
      if (typeof data !== "object" || !data) return;
      applyUserDataMoveProgress({
        phase: data.phase,
        done: data.done,
        total: data.total,
      });
    });

    function parseI18nPayload(raw: string): { key: string; vars?: Record<string, string | number> } {
      const parts = raw.slice(5).split("\u001f");
      const key = parts.shift() ?? "";
      if (parts.length > 1) {
        const vars: Record<string, string | number> = {};
        for (let i = 0; i < parts.length; i += 2) {
          const name = parts[i];
          if (!name) continue;
          vars[name] = parts[i + 1] ?? "";
        }
        return { key, vars };
      }
      if (parts.length === 1) return { key, vars: { platform: parts[0] } };
      return { key };
    }

    const off = Events.On(AppEvents.ActionBarStatus, (ev) => {
      const raw = typeof ev.data === "string" ? ev.data : "";
      if (raw.startsWith("i18n:")) {
        const { key, vars } = parseI18nPayload(raw);
        actionBarStatus.set(vars ? $t(key, vars) : $t(key));
      } else {
        actionBarStatus.set(raw);
      }
    });


    window.addEventListener("keydown", onGlobalKeydownCapture, true);
    window.addEventListener("keydown", onGlobalHistoryKeydownCapture, true);
    window.addEventListener("mouseup", onGlobalHistoryMouseUpCapture, true);
    window.addEventListener("contextmenu", preventUnmodifiedBrowserContextMenu, true);
    return () => {
      window.removeEventListener("keydown", onGlobalKeydownCapture, true);
      window.removeEventListener("keydown", onGlobalHistoryKeydownCapture, true);
      window.removeEventListener("mouseup", onGlobalHistoryMouseUpCapture, true);
      window.removeEventListener("contextmenu", preventUnmodifiedBrowserContextMenu, true);
	      offPageStats();
	      offSteamGuard();
      off?.();
      offNav?.();
      offUserDataMoveProgress?.();
      offStreamerMode?.();
      offSvgBridge?.();
      offInputModality();
      offControllerSupport();
      controllerInput.destroy();
    };
  });
</script>

<div class="container" class:busyCursor={$platformActionBusy.busy}>
  <FileDropOverlay />
  <UserDataMoveOverlay />
  <ContextMenu />
  <a class="skip-link" href="#app-main">Skip to content</a>
  <TitleBar />
  <div class="page" class:page--alert={$pageFrameAlert} class:page--has-bg={!!activeBg}>
    {#key activeBg?.imageUrl}
      {#if activeBg}
        <img
          class="bg-layer"
          src={activeBg.imageUrl}
          alt=""
          aria-hidden="true"
          in:fade={{ duration: 350, easing: cubicOut }}
          out:fade={{ duration: 250, easing: cubicOut }}
          on:load={onBgLayerLoad}
          style="object-fit: {normalizeBackgroundFit(activeBg.fit)}; object-position: {backgroundObjectPosition(normalizeBackgroundAlignment(activeBg.alignment))}; opacity: {activeBg.opacity}; filter: blur({activeBg.blur}px);"
        />
      {/if}
    {/key}
    <div class="page-content-wrapper">
      <div class="page-stage">
      {#key $route.page + ("platformName" in $route ? $route.platformName : "")}
        <main
          id="app-main"
          class="page-content"
          tabindex="-1"
          in:fly={{
            x: $navDirection * 22,
            duration: DUR.normal + 40,
            delay: 40,
            opacity: 0,
            easing: EASE.default,
          }}
          out:fly={{
            x: $navDirection * -14,
            duration: DUR.fast,
            opacity: 0,
            easing: EASE.default,
          }}
          on:introstart={onPageEnter}
          on:outrostart={onPageLeave}
        >
          {#key pageLoadAttempt}
          {#await loadPageModule($route)}
            <p class="page-load-status" role="status">{$t("Button_Loading")}</p>
          {:then { default: Page }}
            {#if $route.page === "settings"}
              <Page />
            {:else if $route.page === "platform"}
              <Page name={$route.platformName} />
            {:else if $route.page === "platform-settings"}
              <Page name={$route.platformName} />
            {:else if $route.page === "steam-advanced-clearing"}
              <Page />
            {:else if $route.page === "steam-confirmations"}
              <Page />
            {:else if $route.page === "steam-server-picker"}
              <Page />
            {:else if $route.page === "steam-browser"}
              <Page />
            {/if}
          {:catch}
            <div class="page-load-error" role="alert">
              <p>{$t("Page_LoadFailed")}</p>
              <button type="button" class="btnicontext" on:click={() => (pageLoadAttempt += 1)}>
                {$t("Button_Retry")}
              </button>
            </div>
          {/await}
          {/key}
        </main>
      {/key}
      </div>
      {#if showActionBar}
        <ActionBar />
      {/if}
    </div>
    <BackgroundDropZones />
    <SecurityProgressOverlay />
    <AppModal />
    <Toast />
    <!-- Last, and with the highest z-index: nothing renders over the lock. -->
    <AppLockOverlay />
  </div>
</div>

<style>
  .container {
    background: var(--program-bg);
    height: 100vh;
    width: 100vw;
    display: flex;
    flex-direction: column;
  }
  .container.busyCursor,
  .container.busyCursor * {
    cursor: progress !important;
  }
  /* Clipped rather than translated out of view: translating by its own height
     lands the bottom edge on exactly y=0, where sub-pixel rounding leaves a
     sliver of the accent border across the top of the window. */
  .skip-link {
    position: absolute;
    left: 1rem;
    top: 1rem;
    z-index: 1000000;
    clip-path: inset(100%);
    padding: 0.5rem 0.75rem;
    background: var(--mainContentBackground);
    color: var(--whiteSecondary);
    border: 2px solid var(--accent);
    border-radius: 4px;
    text-decoration: none;
  }
  .skip-link:focus-visible {
    clip-path: none;
  }
  .page {
    position: relative;
    isolation: isolate;
    border-left: var(--border-bar-size) solid var(--border-bar-bg);
    border-right: var(--border-bar-size) solid var(--border-bar-bg);
    border-bottom: var(--border-bar-size) solid var(--border-bar-bg);
    flex: 1;
    min-height: 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }
  /* The frame the window already draws, turned into a warning. Raised by the
     Steam Guard session browser when its page leaves the trusted list; see
     pageFrameAlert for why the warning has to live out here. */
  .page--alert {
    border-color: var(--danger, #d9534f);
  }
  .bg-layer {
    position: absolute;
    inset: -24px;
    z-index: -1;
    width: calc(100% + 48px);
    height: calc(100% + 48px);
    pointer-events: none;
    will-change: opacity;
  }
  .page-content-wrapper {
    position: relative;
    flex: 1;
    min-height: 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }

  /* Both pages of a navigation share this box while the crossfade runs, so the
     stage owns the flex slot and each page is absolutely filled into it. */
  .page-stage {
    position: relative;
    flex: 1;
    min-height: 0;
  }

  .page-load-status {
    margin: auto;
    opacity: 0.75;
  }
  .page-load-error {
    margin: auto;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
    text-align: center;
  }
  .page-content {
    position: absolute;
    inset: 0;
    z-index: 1;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
</style>
