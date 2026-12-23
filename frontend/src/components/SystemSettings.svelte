<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { get, writable } from "svelte/store";
  import { t } from "../stores/i18n";
  import { capabilities, currentOS } from "../stores/osCapabilities";
  import { pushToast } from "../stores/toast";
  import { formatToastWithError } from "../lib/formatWailsError";
  import { collapse, DUR } from "../lib/animation";
  import * as PlatformService from "../../bindings/XinSteamSwitcher/internal/platform/platformservice.js";
  import * as SteamService from "../../bindings/XinSteamSwitcher/internal/steam/steamservice.js";
  import type { SteamShortcutState } from "../../bindings/XinSteamSwitcher/internal/steam/models.js";
  import { addToSteamNotices } from "../lib/steamShortcutNotices";
  import { offlineMode, setUserOfflineMode } from "../stores/offlineMode";
  import {
    setAutoStreamerMode,
    setStreamerMode,
    streamerState,
  } from "../stores/streamerMode";
  import { activeModal, openConfirm, openPasswordSetupModal, openPrompt } from "../stores/modal";
  import { contextMenu } from "../stores/contextMenu";
  import SettingsGroup from "./settings/SettingsGroup.svelte";
  import SettingsToggle from "./settings/SettingsToggle.svelte";
  import SettingsField from "./settings/SettingsField.svelte";
  import {
    deleteQuarantine,
    disableSavedAccountEncryption,
    enableSavedAccountEncryption,
    isWeakPassword,
    listQuarantines,
    loadSecurityStatus,
    repairInterruptedRestore,
    removeAppPassword,
    retryQuarantineImport,
    changeAppPassword,
    securityStatus,
    setAppPassword,
    type SecurityQuarantineInfo,
  } from "../stores/security";
  import {
    commandPaletteHotkey,
    formatCommandPaletteHotkeyEvent,
    loadCommandPaletteHotkey,
    normalizeCommandPaletteHotkey,
    setCommandPaletteHotkey,
  } from "../stores/commandPalette";
  import {
    applyControllerSupportEnabled,
    loadControllerSupportEnabled,
    setControllerSupportEnabled,
  } from "../stores/controllerSupport";
  import { createToggle } from "../lib/useToggleSetting";
  import { openMoveUserDataModal, openUserDataFolder, openStatsModal } from "../lib/settingsOperations";

  /** Which sidebar category this instance renders; "all" keeps the old full list. */
  export let category: "all" | "behavior" | "security" | "tools" = "all";
  /**
   * Whether this instance owns the load banner. Every category instance
   * hydrates from the same snapshot, so the banner belongs in whichever
   * panel is on screen — it used to be Behavior-only, leaving Security and
   * Tools with silently unhydrated toggles and no retry. Pages with several
   * instances pass false for the extras while searching, when every panel
   * is visible at once and the banner would repeat.
   */
  export let showLoadBanner = true;
  $: showBehavior = category === "all" || category === "behavior";
  $: showSecurity = category === "all" || category === "security";
  $: showTools = category === "all" || category === "tools";

  // The backend build config is the single source for the version; when it
  // cannot be read, show a dash rather than a hardcoded number that goes
  // stale on the next release.
  function formatAppVersion(version: string): string {
    const trimmed = version.trim();
    if (!trimmed) return "—";
    return trimmed.startsWith("v") ? trimmed : `v${trimmed}`;
  }


  let currentVersion = "";
  let userDataPath = "";
  let settingsLoading = true;
  let settingsLoadFailed = false;

  const userDataMoveLoading = writable(false);
  const offlineLoading = writable(false);
  const offlineHydrated = writable(false);
  const securityLoading = writable(false);
  let quarantines: SecurityQuarantineInfo[] = [];
  let commandPaletteHotkeyCaptureActive = false;

  function stopCommandPaletteHotkeyCapture(): void {
    if (!commandPaletteHotkeyCaptureActive) return;
    commandPaletteHotkeyCaptureActive = false;
    window.removeEventListener("keydown", onCommandPaletteHotkeyCaptureKeydown, true);
    window.removeEventListener("blur", stopCommandPaletteHotkeyCapture);
  }

  function startCommandPaletteHotkeyCapture(): void {
    if (commandPaletteHotkeyCaptureActive) return;
    commandPaletteHotkeyCaptureActive = true;
    window.addEventListener("keydown", onCommandPaletteHotkeyCaptureKeydown, true);
    window.addEventListener("blur", stopCommandPaletteHotkeyCapture);
  }

  function toggleCommandPaletteHotkeyCapture(): void {
    if (commandPaletteHotkeyCaptureActive) {
      stopCommandPaletteHotkeyCapture();
      return;
    }
    startCommandPaletteHotkeyCapture();
  }

  let hotkeyCaptureButtonEl: HTMLButtonElement | null = null;

  function onCommandPaletteHotkeyCaptureKeydown(e: KeyboardEvent): void {
    if (!commandPaletteHotkeyCaptureActive) return;
    // The settings panels stay mounted while hidden: switching category
    // mid-capture left this listener swallowing every keypress in the app
    // and binding the next one as the hotkey. A capture whose button is no
    // longer on screen is over, and the key belongs to whoever pressed it.
    if (!hotkeyCaptureButtonEl || hotkeyCaptureButtonEl.closest("[hidden]") || hotkeyCaptureButtonEl.getClientRects().length === 0) {
      stopCommandPaletteHotkeyCapture();
      return;
    }
    // A modal (or the app lock, or a context menu) opened over Settings owns
    // the keyboard: capture must end, not swallow the modal's typing/Escape
    // and bind it as the hotkey.
    if (get(activeModal) || get(securityStatus).appLocked || get(contextMenu)) {
      stopCommandPaletteHotkeyCapture();
      return;
    }
    e.preventDefault();
    e.stopPropagation();
    if (e.key === "Escape") {
      stopCommandPaletteHotkeyCapture();
      return;
    }
    const next = formatCommandPaletteHotkeyEvent(e);
    if (!next) return;
    stopCommandPaletteHotkeyCapture();
    void setCommandPaletteHotkey(next);
  }

  const exitToTray = createToggle(
    () => PlatformService.GetExitToTray(),
    (v) => PlatformService.SetExitToTray(v),
    get(t)("Settings_ExitToTray"),
  );

  const minimizeOnSwitch = createToggle(
    () => PlatformService.GetMinimizeOnSwitch(),
    (v) => PlatformService.SetMinimizeOnSwitch(v),
    get(t)("Settings_MinimizeOnSwitch"),
  );

  const startTrayWithWindows = createToggle(
    () => PlatformService.GetStartTrayWithWindows(),
    (v) => PlatformService.SetStartTrayWithWindows(v),
    get(t)("Settings_Tray_StartWindows"),
    // Writes/removes the autostart entry, not just the flag: a failed write
    // rolls the box back and re-reads the backend truth.
    { verifyOnError: true },
  );

  const alwaysRunAsAdmin = createToggle(
    () => PlatformService.GetAlwaysRunAsAdmin(),
    (v) => PlatformService.SetAlwaysRunAsAdmin(v),
    get(t)("Settings_AlwaysAdmin"),
  );

  /* Saving the preference cannot elevate the process that is already running,
     and registering the elevated startup task needs admin rights, so offer the
     restart that makes both true. */
  async function toggleAlwaysRunAsAdmin(): Promise<void> {
    const enabling = !get(alwaysRunAsAdmin.value);
    await alwaysRunAsAdmin.toggle();
    if (!enabling || !get(alwaysRunAsAdmin.value)) return;
    let elevated: boolean;
    try {
      elevated = await PlatformService.IsRunningAsAdmin();
    } catch {
      return;
    }
    if (elevated) return;
    const ok = await openConfirm({
      title: $t("Modal_Title_ConfirmAction"),
      body: $t("Prompt_RestartAsAdmin"),
      style: "yesno",
      positiveLabel: $t("Ok"),
      negativeLabel: $t("No"),
    });
    if (ok) await PlatformService.RestartAsAdmin(["--open-page=settings"]);
  }

  /* The shortcut file, not the saved flag, is what decides how this row reads,
     so every path through it ends by re-reading the backend. */
  let steamShortcut: SteamShortcutState | null = null;
  const addToSteamLoading = writable(false);

  async function refreshSteamShortcut(): Promise<void> {
    try {
      steamShortcut = await SteamService.GetSteamShortcutState();
    } catch {
      steamShortcut = null;
    }
  }

  async function toggleAddToSteam(next: boolean): Promise<void> {
    if (get(addToSteamLoading)) return;
    addToSteamLoading.set(true);
    try {
      await SteamService.SetAddToSteam(next);
      pushToast({
        type: "success",
        message: $t("Toast_SavedItem", { item: $t("Settings_AddToSteam") }),
        duration: 4000,
      });
    } catch (e) {
      pushToast({ type: "error", message: formatToastWithError($t("Settings_AddToSteam"), e), duration: 8000 });
    } finally {
      await refreshSteamShortcut();
      addToSteamLoading.set(false);
    }
  }

  const streamerMode = createToggle(
    () => PlatformService.GetStreamerMode(),
    (v) => setStreamerMode(v),
    get(t)("Settings_StreamerMode"),
  );

  const autoStreamerMode = createToggle(
    () => PlatformService.GetAutoStreamerMode(),
    (v) => setAutoStreamerMode(v),
    get(t)("Settings_AutoStreamerMode"),
  );

  const hideFromScreenshots = createToggle(
    () => PlatformService.GetHideFromScreenshots(),
    (v) => PlatformService.SetHideFromScreenshots(v),
    get(t)("Settings_HideFromScreenshots"),
  );

  const startProgramCentered = createToggle(
    () => PlatformService.GetStartProgramCentered(),
    (v) => PlatformService.SetStartProgramCentered(v),
    get(t)("Settings_StartCentered"),
  );

  const statsEnabled = createToggle(
    () => PlatformService.GetStatsEnabled(),
    (v) => PlatformService.SetStatsEnabled(v),
    get(t)("Settings_CollectStats"),
  );

  const protocol = createToggle(
    () => PlatformService.GetProtocolEnabled(),
    (v) => PlatformService.SetProtocolEnabled(v),
    get(t)("Settings_Protocol"),
    {
      // Registering/unregistering the handler can fail after the setting is
      // saved: roll the toggle back, show the error, and re-read the backend
      // so the box never claims ON for a handler that is not registered.
      verifyOnError: true,
      successMessage: (next) => get(t)(next ? "Toast_ProtocolEnabled" : "Toast_ProtocolDisabled"),
    },
  );

  const controllerSupport = createToggle(
    () => loadControllerSupportEnabled(),
    (v) => setControllerSupportEnabled(v),
    get(t)("Settings_ControllerSupport"),
  );

  const desktopHomeShortcut = createToggle(
    () => PlatformService.GetDesktopHomeShortcutExists(),
    (v) => PlatformService.SetDesktopHomeShortcut(v),
    get(t)("Settings_DesktopShortcut"),
  );
  async function refreshDesktopShortcutState(force = false): Promise<boolean> {
    try {
      desktopHomeShortcut.hydrate(await PlatformService.GetDesktopHomeShortcutExists(), force);
      return true;
    } catch {
      return false;
    }
  }
  desktopHomeShortcut.toggle = async () => {
    if (!get(desktopHomeShortcut.hydrated) || get(desktopHomeShortcut.loading)) return;
    const prev = get(desktopHomeShortcut.value);
    const next = !prev;
    desktopHomeShortcut.loading.set(true);
    desktopHomeShortcut.value.set(next);
    try {
      await PlatformService.SetDesktopHomeShortcut(next);
      // Forced: loading is still true, and the hydrate guard would refuse
      // the re-read and leave the optimistic value unverified.
      if (!(await refreshDesktopShortcutState(true))) {
        desktopHomeShortcut.hydrate(next, true);
      }
      pushToast({ type: "success", message: get(t)("Toast_SavedItem", { item: get(t)("Settings_DesktopShortcut") }), duration: 4000 });
    } catch (e) {
      /* The shortcut either exists on disk or it doesn't — re-read rather than
         assume the failed call left the previous state intact. If even the
         re-read fails, roll back to the pre-toggle value. */
      if (!(await refreshDesktopShortcutState(true))) {
        desktopHomeShortcut.hydrate(prev, true);
      }
      pushToast({ type: "error", message: formatToastWithError($t("Toast_SaveFailed"), e), duration: 8000 });
    } finally {
      desktopHomeShortcut.loading.set(false);
    }
  };

  type SettingsSnapshot = Awaited<ReturnType<typeof PlatformService.ReadSettings>>;

  function applySettingsSnapshot(settings: SettingsSnapshot): void {
    offlineMode.set(settings.offlineMode);
    offlineHydrated.set(true);
    protocol.hydrate(settings.protocolEnabled);
    exitToTray.hydrate(settings.exitToTray);
    statsEnabled.hydrate(settings.statsEnabled);
    minimizeOnSwitch.hydrate(settings.minimizeOnSwitch);
    startTrayWithWindows.hydrate(settings.startTrayWithWindows);
    alwaysRunAsAdmin.hydrate(settings.alwaysRunAsAdmin);
    startProgramCentered.hydrate(settings.startProgramCentered);
    streamerMode.hydrate(settings.streamerMode);
    autoStreamerMode.hydrate(settings.autoStreamerMode);
    hideFromScreenshots.hydrate(settings.hideFromScreenshots);
    controllerSupport.hydrate(applyControllerSupportEnabled(settings.controllerSupportEnabled));
    commandPaletteHotkey.set(normalizeCommandPaletteHotkey(settings.commandPaletteHotkey));
    currentVersion = settings.appVersion || "";
  }

  async function initSettingsIndividually(): Promise<void> {
    // Offline mode is hydrated at app start (initOfflineMode in main.ts);
    // the snapshot path above is the only fresher source.
    offlineHydrated.set(true);
    void protocol.init();
    void exitToTray.init();
    void statsEnabled.init();
    void minimizeOnSwitch.init();
    void startProgramCentered.init();
    void streamerMode.init();
    void autoStreamerMode.init();
    if ($capabilities.screenCaptureExclusion) {
      void hideFromScreenshots.init();
    }
    void controllerSupport.init();
    void loadCommandPaletteHotkey();
    void PlatformService.GetAppVersion()
      .then((v) => { currentVersion = v || ""; })
      .catch(() => { currentVersion = ""; });
    if ($capabilities.autostart) {
      void startTrayWithWindows.init();
    }
    if ($capabilities.elevation) {
      void alwaysRunAsAdmin.init();
    }
  }

  async function hydrateSettings(): Promise<void> {
    settingsLoading = true;
    try {
      applySettingsSnapshot(await PlatformService.ReadSettings());
      settingsLoadFailed = false;
    } catch {
      settingsLoadFailed = true;
      await initSettingsIndividually();
    } finally {
      settingsLoading = false;
    }
  }

  async function retrySettingsLoad(): Promise<void> {
    await hydrateSettings();
    if (showSecurity) void refreshSecurity();
    if (showBehavior) void refreshSteamShortcut();
    void PlatformService.GetUserDataLocation()
      .then((v) => { userDataPath = v || ""; })
      .catch(() => { userDataPath = ""; });
  }

  /* `setUserOfflineMode` only writes the store once the backend call succeeds, so
     this has the same stranded-checkbox problem as the toggles above. */
  async function toggleOfflineMode(): Promise<void> {
    if (!get(offlineHydrated) || get(offlineLoading)) return;
    const prev = get(offlineMode);
    const next = !prev;
    offlineLoading.set(true);
    offlineMode.set(next);
    try {
      await setUserOfflineMode(next);
      pushToast({ type: "success", message: next ? $t("Toast_OfflineModeEnabled") : $t("Toast_OfflineModeDisabled"), duration: 6000 });
    } catch (e) {
      offlineMode.set(prev);
      pushToast({ type: "error", message: formatToastWithError($t("Toast_SaveFailed"), e), duration: 8000 });
    } finally {
      offlineLoading.set(false);
    }
  }

  async function refreshSecurity(): Promise<void> {
    try {
      const status = await loadSecurityStatus();
      quarantines = status.quarantineCount > 0 ? await listQuarantines() : [];
    } catch {
      quarantines = [];
    }
  }

  async function promptSecurityPassword(title: string, body: string): Promise<string | null> {
    return openPrompt({
      title,
      body,
      inputType: "password",
      positiveLabel: $t("Ok"),
      negativeLabel: $t("Button_Cancel"),
    });
  }

  async function onSetAppPassword(): Promise<void> {
    if (get(securityLoading)) return;
    const result = await openPasswordSetupModal({
      title: $t("Security_SetAppPassword"),
      positiveLabel: $t("Security_SetAppPassword"),
      negativeLabel: $t("Button_Cancel"),
    });
    if (!result) return;
    securityLoading.set(true);
    try {
      await setAppPassword(result.password);
      await refreshSecurity();
      pushToast({ type: "success", message: $t("Security_AppPasswordSet"), duration: 4000 });
    } catch (e) {
      pushToast({ type: "error", message: formatToastWithError($t("Toast_SaveFailed"), e), duration: 8000 });
    } finally {
      securityLoading.set(false);
    }
  }

  async function onChangeAppPassword(): Promise<void> {
    if (get(securityLoading)) return;
    const current = await promptSecurityPassword(
      $t("Security_ChangeAppPassword"),
      $t("Security_CurrentPasswordBody"),
    );
    if (current === null) return;
    const result = await openPasswordSetupModal({
      title: $t("Security_ChangeAppPassword"),
      positiveLabel: $t("Security_ChangeAppPassword"),
      negativeLabel: $t("Button_Cancel"),
    });
    if (!result) return;
    securityLoading.set(true);
    try {
      await changeAppPassword(current, result.password);
      await refreshSecurity();
      pushToast({ type: "success", message: $t("Security_AppPasswordChanged"), duration: 4000 });
    } catch (e) {
      pushToast({ type: "error", message: formatToastWithError($t("Security_PasswordActionFailed"), e), duration: 8000 });
    } finally {
      securityLoading.set(false);
    }
  }

  async function onRemoveAppPassword(): Promise<void> {
    if (get(securityLoading)) return;
    const password = await promptSecurityPassword(
      $t("Security_RemoveAppPassword"),
      $t($securityStatus.savedAccountDataEncrypted ? "Security_RemovePasswordEncryptedBody" : "Security_CurrentPasswordBody"),
    );
    if (password === null) return;
    securityLoading.set(true);
    try {
      await removeAppPassword(password);
      await refreshSecurity();
      pushToast({ type: "success", message: $t("Security_AppPasswordRemoved"), duration: 5000 });
    } catch (e) {
      pushToast({ type: "error", message: formatToastWithError($t("Security_PasswordActionFailed"), e), duration: 8000 });
    } finally {
      securityLoading.set(false);
    }
  }

  async function onToggleSavedDataEncryption(next: boolean): Promise<void> {
    if (get(securityLoading)) return;
    const password = await promptSecurityPassword(
      next ? $t("Security_EnableEncryption") : $t("Security_DisableEncryption"),
      next ? $t("Security_EnableEncryptionBody") : $t("Security_DisableEncryptionBody"),
    );
    if (password === null) {
      await refreshSecurity();
      return;
    }
    if (next && isWeakPassword(password)) {
      const ok = await openConfirm({
        title: $t("Security_WeakPasswordTitle"),
        body: $t("Security_WeakPasswordBody"),
        positiveLabel: $t("Security_WeakPasswordContinue"),
        negativeLabel: $t("Button_Cancel"),
        style: "okcancel",
      });
      if (!ok) {
        await refreshSecurity();
        return;
      }
    }
    securityLoading.set(true);
    try {
      if (next) {
        await enableSavedAccountEncryption(password);
      } else {
        await disableSavedAccountEncryption(password);
      }
      await refreshSecurity();
      pushToast({ type: "success", message: next ? $t("Security_EncryptionEnabled") : $t("Security_EncryptionDisabled"), duration: 5000 });
    } catch (e) {
      await refreshSecurity();
      pushToast({ type: "error", message: formatToastWithError($t("Security_PasswordActionFailed"), e), duration: 8000 });
    } finally {
      securityLoading.set(false);
    }
  }

  function onSavedDataEncryptionChange(next: boolean): void {
    if (get(securityLoading) || $securityStatus.operationBusy) return;
    void onToggleSavedDataEncryption(next);
  }

  async function onRetryQuarantine(id: string): Promise<void> {
    const password = await promptSecurityPassword($t("Security_QuarantineRetry"), $t("Security_QuarantineRetryBody"));
    if (password === null) return;
    securityLoading.set(true);
    try {
      await retryQuarantineImport(id, password);
      await refreshSecurity();
      pushToast({ type: "success", message: $t("Security_QuarantineRetryDone"), duration: 5000 });
    } catch (e) {
      pushToast({ type: "error", message: formatToastWithError($t("Security_PasswordActionFailed"), e), duration: 8000 });
    } finally {
      securityLoading.set(false);
    }
  }

  async function onDeleteQuarantine(id: string): Promise<void> {
    const ok = await openConfirm({
      title: $t("Security_QuarantineDelete"),
      body: $t("Security_QuarantineDeleteBody"),
      positiveLabel: $t("Security_QuarantineDelete"),
      negativeLabel: $t("Button_Cancel"),
      style: "okcancel",
    });
    if (!ok) return;
    securityLoading.set(true);
    try {
      await deleteQuarantine(id);
      await refreshSecurity();
    } finally {
      securityLoading.set(false);
    }
  }

  async function onRepairInterruptedRestore(): Promise<void> {
    const ok = await openConfirm({
      title: $t("Security_InterruptedRestore_Title"),
      body: $t("Security_InterruptedRestore_Body"),
      positiveLabel: $t("Security_InterruptedRestore_Repair"),
      negativeLabel: $t("Security_InterruptedRestore_Later"),
      style: "yesno",
    });
    if (!ok) return;
    securityLoading.set(true);
    try {
      await repairInterruptedRestore();
      await refreshSecurity();
      pushToast({ type: "success", message: $t("Security_InterruptedRestore_Repaired"), duration: 5000 });
    } catch (e) {
      pushToast({ type: "error", message: formatToastWithError($t("Security_InterruptedRestore_RepairFailed"), e), duration: 8000 });
    } finally {
      securityLoading.set(false);
    }
  }

  onMount(() => {
    void hydrateSettings();
    void PlatformService.GetUserDataLocation()
      .then((v) => { userDataPath = v || ""; })
      .catch(() => { userDataPath = ""; });
    if (showSecurity) void refreshSecurity();
    if (showBehavior) void refreshSteamShortcut();
    if (showBehavior && $capabilities.shortcuts) {
      void desktopHomeShortcut.init();
    }
  });

  onDestroy(() => {
    stopCommandPaletteHotkeyCapture();
  });
</script>

{#if showLoadBanner && settingsLoading}
  <p class="settings-note" role="status" aria-busy="true">{$t("Settings_Loading")}</p>
{:else if showLoadBanner && settingsLoadFailed}
  <div class="settings-note settings-load-error" role="alert">
    <span>{$t("Settings_LoadFailed")}</span>
    <button type="button" class="btnicontext" on:click={() => void retrySettingsLoad()}>
      {$t("Button_Retry")}
    </button>
  </div>
{/if}

{#if showBehavior}
<SettingsGroup title={$t("Settings_Header_GeneralSettings")}>
  <div class="settings-grid">
    <SettingsToggle
      id="gs-offline"
      checked={$offlineMode}
      disabled={!$offlineHydrated || $offlineLoading}
      label={$t("Settings_OfflineMode")}
      tooltip={$t("Settings_OfflineMode_Tooltip")}
      span
      on:change={() => void toggleOfflineMode()}
    />
    <SettingsToggle
      id="gs-min-switch"
      checked={$minimizeOnSwitch.value}
      disabled={!$minimizeOnSwitch.hydrated || $minimizeOnSwitch.loading}
      label={$t("Settings_MinimizeOnSwitch")}
      on:change={() => void minimizeOnSwitch.toggle()}
    />
    <SettingsToggle
      id="gs-start-centered"
      checked={$startProgramCentered.value}
      disabled={!$startProgramCentered.hydrated || $startProgramCentered.loading}
      label={$t("Settings_StartCentered")}
      on:change={() => void startProgramCentered.toggle()}
    />
    {#if $capabilities.controllerInput}
      <SettingsToggle
        id="settings-controller-support"
        checked={$controllerSupport.value}
        disabled={!$controllerSupport.hydrated || $controllerSupport.loading}
        label={$t("Settings_ControllerSupport")}
        on:change={() => void controllerSupport.toggle()}
      />
    {/if}
    {#if $capabilities.shortcuts}
      <SettingsToggle
        id="gs-desktop-home"
        checked={$desktopHomeShortcut.value}
        disabled={!$desktopHomeShortcut.hydrated || $desktopHomeShortcut.loading}
        label={$t("Settings_DesktopShortcut")}
        on:change={() => void desktopHomeShortcut.toggle()}
      />
    {/if}
  </div>

  <SettingsField label={$t("Settings_CommandPaletteHotkey")}>
    <button
      type="button"
      bind:this={hotkeyCaptureButtonEl}
      class="btnicontext hotkey-button"
      class:capturing={commandPaletteHotkeyCaptureActive}
      aria-pressed={commandPaletteHotkeyCaptureActive}
      on:click={toggleCommandPaletteHotkeyCapture}
    >
      <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 4.5h16a3 3 0 0 1 3 3v9a3 3 0 0 1-3 3H4a3 3 0 0 1-3-3v-9a3 3 0 0 1 3-3zM4 7h4v2H4zm6 0h4v2h-4zm6 0h4v2h-4zM4 11h4v2H4zm6 0h4v2h-4zm6 0h4v2h-4zM7 15h10v2H7z" fill-rule="evenodd"/></svg>
      {commandPaletteHotkeyCaptureActive ? $t("Settings_CommandPaletteHotkey_Prompt") : $commandPaletteHotkey}
    </button>
  </SettingsField>
</SettingsGroup>
{/if}

{#if showSecurity}
<SettingsGroup title={$t("Settings_Header_Privacy")}>
  <div class="settings-grid">
    {#if $capabilities.screenCaptureExclusion}
      <SettingsToggle
        id="gs-hide-from-screenshots"
        checked={$hideFromScreenshots.value}
        disabled={!$hideFromScreenshots.hydrated || $hideFromScreenshots.loading}
        label={$t("Settings_HideFromScreenshots")}
        tooltip={$t("Settings_HideFromScreenshots_Tooltip")}
        on:change={() => void hideFromScreenshots.toggle()}
      />
    {/if}
    <div class="settings-stack">
      <SettingsToggle
        id="gs-streamer-mode"
        checked={$streamerMode.value}
        disabled={!$streamerMode.hydrated || $streamerMode.loading}
        label={$t("Settings_StreamerMode")}
        tooltip={$t("Settings_StreamerMode_Tooltip")}
        on:change={() => void streamerMode.toggle()}
      />
      {#if $capabilities.broadcastDetection}
        <div class="settings-sub">
          <SettingsToggle
            id="gs-auto-streamer-mode"
          checked={$autoStreamerMode.value}
          disabled={!$autoStreamerMode.hydrated || $autoStreamerMode.loading}
          label={$t("Settings_AutoStreamerMode")}
          tooltip={$t("Settings_AutoStreamerMode_Tooltip")}
            on:change={() => void autoStreamerMode.toggle()}
          />
        </div>
        {#if $streamerState.autoEnabled && $streamerState.autoActive}
          <p class="settings-note">
            {$t("Settings_AutoStreamerMode_Active", { app: $streamerState.detectedExe })}
          </p>
        {/if}
      {/if}
    </div>
  </div>
</SettingsGroup>
{/if}

{#if showBehavior}
<SettingsGroup title={$t("Settings_Header_System")}>
  <div class="settings-grid">
    {#if $capabilities.autostart}
      <SettingsToggle
        id="gs-start-tray-win"
        checked={$startTrayWithWindows.value}
        disabled={!$startTrayWithWindows.hydrated || $startTrayWithWindows.loading}
        label={$currentOS === "windows"
          ? $t("Settings_Tray_StartWindows")
          : $t("Settings_Tray_StartWithSystem")}
        on:change={() => void startTrayWithWindows.toggle()}
      />
    {/if}
    {#if $capabilities.elevation}
      <SettingsToggle
        id="gs-always-admin"
        checked={$alwaysRunAsAdmin.value}
        disabled={!$alwaysRunAsAdmin.hydrated || $alwaysRunAsAdmin.loading}
        label={$t("Settings_AlwaysAdmin")}
        tooltip={$t("Settings_AlwaysAdmin_Tooltip")}
        on:change={() => void toggleAlwaysRunAsAdmin()}
      />
    {/if}
    <SettingsToggle
      id="gs-exit-tray"
      checked={$exitToTray.value}
      disabled={!$exitToTray.hydrated || $exitToTray.loading}
      label={$t("Settings_ExitToTray")}
      on:change={() => void exitToTray.toggle()}
    />
    {#if steamShortcut?.steamInstalled}
      <SettingsToggle
        id="gs-add-to-steam"
        checked={steamShortcut.enabled}
        disabled={$addToSteamLoading}
        label={$t("Settings_AddToSteam")}
        tooltip={$t("Settings_AddToSteam_Tooltip")}
        span
        manual
        on:change={(e) => void toggleAddToSteam(e.detail)}
      />
    {/if}
    {#if $capabilities.protocolHandler}
      <SettingsToggle
        id="gs-protocol"
        checked={$protocol.value}
        disabled={!$protocol.hydrated || $protocol.loading}
        label={$t("Settings_Protocol")}
        span
        on:change={() => void protocol.toggle()}
      />
    {/if}
  </div>
  {#each addToSteamNotices(steamShortcut) as notice (notice)}
    <p class="settings-note" transition:collapse={{ duration: DUR.fast }}>{$t(notice)}</p>
  {/each}
</SettingsGroup>
{/if}

{#if showSecurity}
<SettingsGroup title={$t("Settings_Header_Security")}>
  <div class="settings-actions">
    {#if $securityStatus.appPasswordSet}
      <button type="button" class="btnicontext" disabled={$securityLoading} on:click={() => void onChangeAppPassword()}>
        <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path d="M7 6A6 6 0 1 1 7 18 6 6 0 1 1 7 6ZM7 9.4A2.6 2.6 0 1 0 7 14.6 2.6 2.6 0 1 0 7 9.4ZM11 10.2H22.5V17.5H19.8V13.8H17.3V18.5H14.8V13.8H11Z"/></svg>
        {$t("Security_ChangeAppPassword")}
      </button>
      <button type="button" class="btnicontext" disabled={$securityLoading} on:click={() => void onRemoveAppPassword()}>
        <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path d="M2.5 10V8A5.5 5.5 0 0 1 13.5 8V13H10.5V8A2.5 2.5 0 0 0 5.5 8V10ZM9.8 11H20.2A1.8 1.8 0 0 1 22 12.8V20.7A1.8 1.8 0 0 1 20.2 22.5H9.8A1.8 1.8 0 0 1 8 20.7V12.8A1.8 1.8 0 0 1 9.8 11Z"/></svg>
        {$t("Security_RemoveAppPassword")}
      </button>
    {:else}
      <button type="button" class="btnicontext" disabled={$securityLoading} on:click={() => void onSetAppPassword()}>
        <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path d="M7 6A6 6 0 1 1 7 18 6 6 0 1 1 7 6ZM7 9.4A2.6 2.6 0 1 0 7 14.6 2.6 2.6 0 1 0 7 9.4ZM11 10.2H22.5V17.5H19.8V13.8H17.3V18.5H14.8V13.8H11Z"/></svg>
        {$t("Security_SetAppPassword")}
      </button>
    {/if}
  </div>

  {#if $securityStatus.appPasswordSet}
    <div class="settings-grid">
      <SettingsToggle
        id="security-encrypt-cache"
        checked={$securityStatus.savedAccountDataEncrypted}
        disabled={$securityLoading || $securityStatus.operationBusy}
        label={$t("Security_EncryptSavedAccountData")}
        span
        manual
        on:change={(e) => onSavedDataEncryptionChange(e.detail)}
      />
    </div>
  {/if}

  {#if $securityStatus.interruptedRestorePending}
    <div class="settings-card settings-card--warn">
      <span>{$t("Security_InterruptedRestorePending")}</span>
      <div class="settings-card__row">
        <button type="button" class="btnicontext" disabled={$securityLoading} on:click={() => void onRepairInterruptedRestore()}>
          <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path d="M5.41 2.59A6 6 0 1 1 2.59 5.41L5.67 8.49A2 2 0 0 0 8.49 5.67zM12.3 8.56L21.5 18.1A2.4 2.4 0 0 1 18.1 21.5L8.9 11.96z"/></svg>
          {$t("Security_InterruptedRestore_Repair")}
        </button>
      </div>
    </div>
  {/if}

  {#if quarantines.length > 0}
    <div class="settings-card settings-card--warn">
      <span>{$t("Security_QuarantineStatus", { count: quarantines.length })}</span>
      {#each quarantines as q}
        <div class="settings-card__row">
          <span class="settings-path">{q.accounts.join(", ")}</span>
          <button type="button" class="btnicontext" disabled={$securityLoading} on:click={() => void onRetryQuarantine(q.id)}>
            <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512" aria-hidden="true"><path d="M463.5 224H472c13.3 0 24-10.7 24-24V72c0-9.7-5.8-18.5-14.8-22.2s-19.3-1.7-26.2 5.2L413.4 96.6c-87.6-86.5-228.7-86.2-315.8 1c-87.5 87.5-87.5 229.3 0 316.8s229.3 87.5 316.8 0c12.5-12.5 12.5-32.8 0-45.3s-32.8-12.5-45.3 0c-62.5 62.5-163.8 62.5-226.3 0s-62.5-163.8 0-226.3c62.2-62.2 162.7-62.5 225.3-1l-30.4 30.4c-6.9 6.9-8.9 17.2-5.2 26.2s12.5 14.8 22.2 14.8H463.5z"/></svg>
            {$t("Security_QuarantineRetry")}
          </button>
          <button type="button" class="btnicontext" disabled={$securityLoading} on:click={() => void onDeleteQuarantine(q.id)}>
            <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path fill-rule="evenodd" d="M9.5 2h5a1.5 1.5 0 0 1 1.5 1.5V4h4.5a1.2 1.2 0 0 1 1.2 1.2v1.6A1.2 1.2 0 0 1 20.5 8h-17A1.2 1.2 0 0 1 2.3 6.8V5.2A1.2 1.2 0 0 1 3.5 4H8v-.5A1.5 1.5 0 0 1 9.5 2ZM4.9 9.4H19.1L18.1 20.2A2 2 0 0 1 16.11 22H7.89A2 2 0 0 1 5.9 20.2L4.9 9.4ZM9.3 12.2h1.9v7.2H9.3zM12.8 12.2h1.9v7.2h-1.9z"/></svg>
            {$t("Security_QuarantineDelete")}
          </button>
        </div>
      {/each}
    </div>
  {/if}
</SettingsGroup>
{/if}

{#if showSecurity}
<SettingsGroup title={$t("Settings_Header_StatsSharing")}>
  <div class="settings-grid">
    <div class="settings-stack">
      <SettingsToggle
        id="gs-stats-enabled"
        checked={$statsEnabled.value}
        disabled={!$statsEnabled.hydrated || $statsEnabled.loading}
        label={$t("Settings_CollectStats")}
        on:change={() => void statsEnabled.toggle()}
      />
    </div>

  </div>

</SettingsGroup>
{/if}

{#if showTools}
<SettingsGroup title={$t("Settings_Header_Program")}>
  <SettingsField label={$t("Settings_Version")} spread>
    <span>{formatAppVersion(currentVersion)}</span>
  </SettingsField>
  <p class="settings-note settings-path">{$t("Settings_CurrentDataLocation", { path: userDataPath || "…" })}</p>
  <p class="settings-links">
    <button
      type="button"
      class="fancyLink"
      disabled={$userDataMoveLoading}
      on:click={() => void openMoveUserDataModal(userDataMoveLoading, userDataPath)}
    >{$t("Settings_SetDataLocation")}</button>
    <button type="button" class="fancyLink" on:click={() => void openUserDataFolder()}
      >{$t("Settings_OpenUserDataFolder")}</button>
  </p>
  <div class="settings-actions">
    <button type="button" class="btnicontext" on:click={() => void openStatsModal()}>
      <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path d="M3.5 13h3a1 1 0 0 1 1 1v6.5a1 1 0 0 1-1 1h-3a1 1 0 0 1-1-1V14a1 1 0 0 1 1-1zM10.5 5.5h3a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1h-3a1 1 0 0 1-1-1v-14a1 1 0 0 1 1-1zM17.5 9.5h3a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1h-3a1 1 0 0 1-1-1v-10a1 1 0 0 1 1-1z"/></svg>
      {$t("Settings_ViewStats")}
    </button>
  </div>
</SettingsGroup>
{/if}

<style lang="scss">
  .settings-load-error {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    flex-wrap: wrap;
  }

  .hotkey-button {
    position: relative;
    min-width: 7rem;
    height: 38px;
  }

  .hotkey-button.capturing {
    background: var(--accent);
    color: var(--text-on-bright-bg);
  }
</style>
