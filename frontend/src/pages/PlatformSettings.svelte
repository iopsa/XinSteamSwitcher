<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { route, previousPage, appBarTitle, navigateBackLikeButton } from "../stores/nav";
  import { t } from "../stores/i18n";
  import { openConfirm, openFolderPicker } from "../stores/modal";
  import { pushToast } from "../stores/toast";
  import ThemeSettings from "../components/ThemeSettings.svelte";
  import SystemSettings from "../components/SystemSettings.svelte";
  import SettingsSidebar from "../components/settings/SettingsSidebar.svelte";
  import { settingsCategories } from "../lib/settingsCategories";
  import PlatformSettingsSteamSection from "../components/settings/PlatformSettingsSteamSection.svelte";
  import PlatformSettingsToolsSection from "../components/settings/PlatformSettingsToolsSection.svelte";
  import { settingsFilter } from "../lib/settingsFilter";
  import { escapeHtml } from "../lib/html";
  import * as Wails from "../../bindings/XinSteamSwitcher/internal/platform/platformservice.js";
  import * as Shortcuts from "wails-shortcuts-service";
  import { GetSteamSettings, RefreshVACStatus, RefreshAllSteamImages } from "../../bindings/XinSteamSwitcher/internal/steam/steamservice.js";
  import { requestPlatformAccountsRefresh } from "../stores/platformPage";
  import { controllerSpatialNavigation } from "../lib/actions/controllerSpatialNavigation";
  import { Settings } from "../../bindings/XinSteamSwitcher/internal/steam/models.js";
  import {
    ARG_OFFLINE,
    ARG_SILENT,
    hasLaunchArgFlag,
    sanitizeSettingsPayload,
    isClosingMethodForcedPayload,
    partialBackupWarning,
    type BackupResultPartial,
  } from "../lib/platformSettingsShared";
  import { steamSwitchCoordinator } from "../lib/steam/switchCoordinator";
  import { formatWailsError } from "../lib/formatWailsError";
  import "../styles/Settings.scss";

  export let name: string;

  $: appBarTitle.set($t("Title_Template_Settings", { platformName: name }));
  $: if (name) {
    route.set({ page: "platform-settings", platformName: name });
    previousPage.set({ page: "platform", platformName: name });
  }

  let steamSettings: Settings | null = null;
  let installFolder = "";
  let loadError = "";
  let settingsLoading = true;

  let hasDesktopShortcut: boolean | null = null;
  let desktopShortcutBusy = false;
  let hasBackupFolders = false;
  let backingUp = false;
  let restoringBackup = false;
  let closingMethodUiLocked = false;

  let saveTimer: ReturnType<typeof setTimeout> | undefined;
  let steamSavePending = false;
  // Reset / exe-path pick / reload replace the settings object wholesale.
  // A debounced save scheduled before that (or an edit made during it)
  // must not land afterwards and resurrect the pre-reset settings over
  // the reset ones the page is showing.
  let steamSettingsBusy = false;
  let steamSaveGeneration = 0;

  function invalidateSteamSaves(): void {
    steamSaveGeneration += 1;
    clearTimeout(saveTimer);
    saveTimer = undefined;
    steamSavePending = false;
  }
  // Last snapshot the backend accepted, so a failed save can put the toggles
  // back instead of leaving them looking active over unsaved state.
  let lastSavedSteamSettings: string | null = null;

  let query = "";
  let visibleGroups = -1;
  let activeCategory = "appearance";
  $: searching = query.trim().length > 0;
  $: activeCategoryMeta =
    settingsCategories.find((c) => c.id === activeCategory) ?? settingsCategories[0];

  $: silentOn =
    steamSettings
      ? hasLaunchArgFlag(steamSettings.LaunchArguments ?? "", ARG_SILENT)
      : false;
  $: steamOfflineOn =
    steamSettings
      ? hasLaunchArgFlag(steamSettings.LaunchArguments ?? "", ARG_OFFLINE)
      : false;

  function debouncedSaveSteam(): void {
    if (!steamSettings || steamSettingsBusy) return;
    steamSavePending = true;
    clearTimeout(saveTimer);
    saveTimer = setTimeout(() => {
      void flushSteamSave();
    }, 450);
  }

  async function flushSteamSave(): Promise<void> {
    clearTimeout(saveTimer);
    saveTimer = undefined;
    if (!steamSettings || !steamSavePending || steamSettingsBusy) return;
    steamSavePending = false;
    const generation = steamSaveGeneration;
    const attempted = JSON.stringify(steamSettings);
    try {
      await steamSwitchCoordinator.saveSettings(steamSettings);
      // A reset/reload superseded this save while it was in flight; its
      // completion must not mark the old snapshot as the saved state.
      if (generation !== steamSaveGeneration) return;
      lastSavedSteamSettings = attempted;
      requestPlatformAccountsRefresh(name);
    } catch (e) {
      if (generation !== steamSaveGeneration) return;
      pushToast({
        type: "error",
        title: "",
        message: formatWailsError(e) || String(e),
        duration: 8000,
      });
      // Revert only if nothing newer was edited while the save was in
      // flight; newer edits keep their own pending save.
      if (
        lastSavedSteamSettings !== null &&
        steamSettings &&
        JSON.stringify(steamSettings) === attempted
      ) {
        steamSettings = Settings.createFrom(
          JSON.parse(lastSavedSteamSettings) as Partial<Settings>,
        );
        if (steamSettings.LaunchArguments === undefined) steamSettings.LaunchArguments = "";
      }
    }
  }

  function bumpSteamSettings(): void {
    steamSettings = steamSettings;
  }

  function onSteamSave(): void {
    bumpSteamSettings();
    debouncedSaveSteam();
  }

  function onSteamSaveImmediate(): void {
    if (steamSettingsBusy) return;
    bumpSteamSettings();
    steamSavePending = true;
    void flushSteamSave();
  }

  async function refreshDesktopShortcutState(): Promise<void> {
    if (desktopShortcutBusy) return;
    try {
      hasDesktopShortcut = await Shortcuts.PlatformShortcutExists(name);
    } catch {
      hasDesktopShortcut = false;
    }
  }

  async function refreshBackupPathState(): Promise<void> {
    try {
      hasBackupFolders = await Wails.HasPlatformBackupFolders(name);
    } catch {
      hasBackupFolders = false;
    }
  }

  async function onToggleDesktopShortcut(): Promise<void> {
    if (hasDesktopShortcut === null || desktopShortcutBusy) return;
    desktopShortcutBusy = true;
    const was = hasDesktopShortcut;
    hasDesktopShortcut = !was;
    try {
      if (hasDesktopShortcut) {
        const res = await Shortcuts.CreatePlatformShortcut(name);
        pushToast({
          type: "success",
          title: "",
          message: $t(res.alreadyExisted ? "Toast_ShortcutAlreadyExists" : "Toast_ShortcutCreated"),
          duration: 5000,
        });
      } else {
        await Shortcuts.DeletePlatformShortcut(name);
        pushToast({ type: "success", title: "", message: $t("Done"), duration: 3000 });
      }
    } catch (err) {
      hasDesktopShortcut = was;
      pushToast({
        type: "error",
        title: "",
        message: err instanceof Error ? err.message : String(err),
        duration: 8000,
      });
    } finally {
      desktopShortcutBusy = false;
    }
  }

  async function refreshInstallFolder(): Promise<void> {
    try {
      installFolder = (await Wails.GetPlatformInstallFolder(name)) ?? "";
    } catch {
      installFolder = "";
    }
  }

  async function loadAllSettings(): Promise<void> {
    settingsLoading = true;
    loadError = "";
    try {
      await refreshInstallFolder();
      await loadSteamSettings();
      await refreshBackupPathState();
      await refreshDesktopShortcutState();
    } catch (e) {
      loadError = e instanceof Error ? e.message : String(e);
    } finally {
      settingsLoading = false;
    }
  }

  onMount(() => {
    void loadAllSettings();
  });

  onDestroy(() => {
    void flushSteamSave();
  });

  async function onPickFolder(): Promise<void> {
    try {
      const r = await Wails.ResolvePlatformLaunch(name);
      const picked = await openFolderPicker({
        title: $t("Settings_PickSteamExe"),
        body: `<p>${$t("Modal_LocatePlatform", { platformExe: r.soughtExeName })}</p>`,
        initialPath: r.initialPath ?? installFolder ?? "",
        dirsOnly: false,
        soughtFilename: r.soughtExeName,
        positiveLabel: $t("Modal_Button_Select"),
      });
      if (picked) {
        steamSettingsBusy = true;
        invalidateSteamSaves();
        try {
          await Wails.ConfirmPlatformExePath(name, picked);
          await refreshInstallFolder();
          const raw = await GetSteamSettings();
          steamSettings = Settings.createFrom(sanitizeSettingsPayload(raw) as Partial<Settings>);
          if (steamSettings.LaunchArguments === undefined) steamSettings.LaunchArguments = "";
          lastSavedSteamSettings = JSON.stringify(steamSettings);
        } finally {
          steamSettingsBusy = false;
          invalidateSteamSaves();
        }
        pushToast({
          type: "success",
          title: "",
          message: $t("Toast_PlatformPathUpdated"),
          duration: 5000,
        });
      }
    } catch (e) {
      pushToast({
        type: "error",
        title: "",
        message: e instanceof Error ? e.message : String(e),
        duration: 8000,
      });
    }
  }

  async function loadSteamSettings(): Promise<void> {
    const raw = await GetSteamSettings();
    closingMethodUiLocked = isClosingMethodForcedPayload(raw);
    steamSettings = Settings.createFrom(sanitizeSettingsPayload(raw) as Partial<Settings>);
    if (steamSettings.LaunchArguments === undefined) steamSettings.LaunchArguments = "";
    lastSavedSteamSettings = JSON.stringify(steamSettings);
  }

  async function onReset(): Promise<void> {
    const ok = await openConfirm({
      title: $t("Button_ResetSteamSettings"),
      body: `<p>${$t("Settings_ResetSteamSettingsConfirm", { platform: name })}</p>`,
      style: "yesno",
      positiveLabel: $t("Yes"),
      negativeLabel: $t("No"),
    });
    if (!ok) return;

    // Cancel any debounced save first, then let the coordinator order the
    // reset after an in-flight save: either one landing after the reset
    // would resurrect the settings the user just reset.
    steamSettingsBusy = true;
    invalidateSteamSaves();
    try {
      await runWithToast(async () => {
        await steamSwitchCoordinator.resetSettings(name);
        await refreshInstallFolder();
        await loadSteamSettings();
        await refreshDesktopShortcutState();
      }, $t("Toast_SteamSettingsReset"));
    } finally {
      steamSettingsBusy = false;
      invalidateSteamSaves();
    }
  }

  async function onOpenFolder(): Promise<void> {
    try {
      await Wails.OpenPlatformFolder(name);
    } catch (e) {
      pushToast({
        type: "error",
        title: "",
        message: e instanceof Error ? e.message : String(e),
        duration: 8000,
      });
    }
  }

  /**
   * A partial backup/restore (paths skipped) is a warning carrying the
   * backend's own explanation, never a plain success; success is only for
   * a clean result.
   */
  function reportBackupResult(result: BackupResultPartial, successMessage: string, successDuration: number): void {
    const partial = partialBackupWarning(result);
    if (partial) {
      pushToast({
        type: "warning",
        title: "",
        message: partial.warning || $t("Toast_BackupRestorePartialSkipped", { count: partial.skippedCount }),
        duration: 12000,
      });
      return;
    }
    pushToast({ type: "success", title: "", message: successMessage, duration: successDuration });
  }

  async function onBackup(everything: boolean): Promise<void> {
    // Backup and restore share the same config/userdata; never run both.
    if (backingUp || restoringBackup) return;
    backingUp = true;
    try {
      const result = await Wails.BackupPlatform(name, everything);
      reportBackupResult(result, $t("Done"), 4000);
    } catch (e) {
      pushToast({
        type: "error",
        title: "",
        message: e instanceof Error ? e.message : String(e),
        duration: 8000,
      });
    } finally {
      backingUp = false;
    }
  }

  async function onOpenBackupFolder(): Promise<void> {
    try {
      await Wails.OpenPlatformBackupFolder(name);
    } catch (e) {
      pushToast({
        type: "error",
        title: "",
        message: e instanceof Error ? e.message : String(e),
        duration: 8000,
      });
    }
  }

  async function onRestoreLatestBackup(): Promise<void> {
    if (backingUp || restoringBackup) return;
    restoringBackup = true;
    try {
      // Name the exact archive and get confirmation first: restoring
      // overwrites the current Steam config and userdata.
      const archive = await Wails.LatestPlatformBackupArchive(name);
      const archiveName = archive.split(/[\\/]/).pop() || archive;
      const ok = await openConfirm({
        title: $t("Button_Restore"),
        body: `<p>${$t("Settings_RestoreConfirm", { archive: escapeHtml(archiveName) })}</p>`,
        style: "yesno",
        positiveLabel: $t("Button_Restore"),
        negativeLabel: $t("Button_Cancel"),
      });
      if (!ok) return;
      const result = await Wails.RestoreLatestPlatformBackup(name);
      // The partial-restore warning already names the safety backup, so it
      // replaces the success message rather than sitting beside it.
      reportBackupResult(
        result,
        result.safetyBackupPath
          ? $t("Toast_RestoreCompleteWithSafety", { path: result.safetyBackupPath })
          : $t("Toast_RestoreComplete"),
        8000,
      );
    } catch (e) {
      pushToast({
        type: "error",
        title: "",
        message: e instanceof Error ? e.message : String(e),
        duration: 8000,
      });
    } finally {
      restoringBackup = false;
    }
  }

  async function runWithToast(op: () => Promise<void>, successMsg: string): Promise<void> {
    try {
      await op();
      pushToast({ type: "success", title: "", message: successMsg, duration: 5000 });
    } catch (e) {
      pushToast({
        type: "error",
        title: "",
        // Backend refusal keys (e.g. CollectInfo off) are i18n keys.
        message: formatWailsError(e, {
          i18nFirstLineKeys: new Set(["Toast_CollectInfoDisabled"]),
          translateMessage: (k) => $t(k),
        }),
        duration: 8000,
      });
    }
  }

  async function onRefreshVac(): Promise<void> {
    await runWithToast(() => RefreshVACStatus(), $t("Toast_Steam_VacRefreshing"));
  }

  async function onRefreshImages(): Promise<void> {
    await runWithToast(() => RefreshAllSteamImages(), $t("Toast_ImagesRefreshing"));
  }

</script>

<div class="main-content settings-page" use:controllerSpatialNavigation>
  <div class="settings-shell">
    <SettingsSidebar
      categories={settingsCategories}
      active={activeCategory}
      bind:query
      on:select={(e) => (activeCategory = e.detail)}
      on:escape={() => navigateBackLikeButton()}
    />

    <div
      class="settings-panel-wrap settings-sections"
      use:settingsFilter={query}
      on:filtered={(e) => (visibleGroups = e.detail)}
    >
      {#if loadError}
        <div class="platform-settings-err" role="alert">
          <span>{loadError}</span>
          <button
            type="button"
            class="btnicontext"
            disabled={settingsLoading}
            aria-busy={settingsLoading}
            on:click={() => void loadAllSettings()}
          >{settingsLoading ? $t("Button_Loading") : $t("Button_Retry")}</button>
        </div>
      {/if}

      {#if !searching}
        <h2 class="settings-panel__title">{$t(activeCategoryMeta.labelKey)}</h2>
        <p class="settings-panel__desc">{$t(activeCategoryMeta.descKey)}</p>
      {/if}

      <div class="settings-panel" hidden={!searching && activeCategory !== "appearance"}>
        <div class="settings-panel__card"><ThemeSettings /></div>
      </div>

      <div class="settings-panel" hidden={!searching && activeCategory !== "behavior"}>
        <div class="settings-panel__card"><SystemSettings category="behavior" /></div>
      </div>

      <div class="settings-panel" hidden={!searching && activeCategory !== "security"}>
        <div class="settings-panel__card"><SystemSettings category="security" showLoadBanner={!searching} /></div>
      </div>

      <div class="settings-panel" hidden={!searching && activeCategory !== "steam"}>
        <div class="settings-panel__card">
          {#if steamSettings}
            <PlatformSettingsSteamSection
              {name}
              {steamSettings}
              {hasDesktopShortcut}
              {silentOn}
              {steamOfflineOn}
              {closingMethodUiLocked}
              category="steam"
              on:save={onSteamSave}
              on:saveImmediate={onSteamSaveImmediate}
              on:toggleDesktopShortcut={onToggleDesktopShortcut}
            />
          {:else}
            <p class="settings-panel-state" role="status" aria-busy={settingsLoading}>
              {settingsLoading ? $t("Settings_Loading") : $t("Settings_LoadFailed")}
            </p>
          {/if}
        </div>
      </div>

      <div class="settings-panel" hidden={!searching && activeCategory !== "guard"}>
        <div class="settings-panel__card">
          {#if steamSettings}
            <PlatformSettingsSteamSection
              {name}
              {steamSettings}
              {hasDesktopShortcut}
              {silentOn}
              {steamOfflineOn}
              {closingMethodUiLocked}
              category="guard"
              on:save={onSteamSave}
              on:saveImmediate={onSteamSaveImmediate}
              on:toggleDesktopShortcut={onToggleDesktopShortcut}
            />
          {:else}
            <p class="settings-panel-state" role="status" aria-busy={settingsLoading}>
              {settingsLoading ? $t("Settings_Loading") : $t("Settings_LoadFailed")}
            </p>
          {/if}
        </div>
      </div>

      <div class="settings-panel" hidden={!searching && activeCategory !== "tools"}>
        <div class="settings-panel__card">
          {#if steamSettings}
            <PlatformSettingsToolsSection
              {name}
              {installFolder}
              {hasBackupFolders}
              {backingUp}
              {restoringBackup}
              on:pickFolder={onPickFolder}
              on:reset={onReset}
              on:backup={(e) => onBackup(e.detail.everything)}
              on:openBackupFolder={onOpenBackupFolder}
              on:restoreLatestBackup={onRestoreLatestBackup}
              on:refreshVac={onRefreshVac}
              on:refreshImages={onRefreshImages}
              on:openFolder={onOpenFolder}
            />
          {:else}
            <p class="settings-panel-state" role="status" aria-busy={settingsLoading}>
              {settingsLoading ? $t("Settings_Loading") : $t("Settings_LoadFailed")}
            </p>
          {/if}
          <SystemSettings category="tools" showLoadBanner={!searching} />
        </div>
      </div>

      {#if visibleGroups === 0}
        <p class="settings-empty">{$t("Settings_SearchNoResults", { query })}</p>
      {:else if !searching}
        <p class="settings-panel__foot">{$t("Settings_ChangesSaveAutomatically")}</p>
      {/if}
    </div>
  </div>
</div>

<style lang="scss">
  .platform-settings-err {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    flex-wrap: wrap;
    padding: 0.5rem 0.4rem;
    color: var(--red);
  }
  .settings-panel-state {
    margin: 0;
    padding: 1rem 0.4rem;
    opacity: 0.8;
  }
</style>
