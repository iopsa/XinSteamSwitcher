<script lang="ts">
  import { createEventDispatcher } from "svelte";
  import { get } from "svelte/store";
  import { viewportDropdown } from "../../lib/actions/viewportDropdown";
  import { DUR, scaleFade } from "../../lib/animation";
  import { dropdownDismiss } from "../../lib/actions/dropdownDismiss";
  import { t } from "../../stores/i18n";
  import { capabilities } from "../../stores/osCapabilities";
  import { route } from "../../stores/nav";
  import { offlineMode } from "../../stores/offlineMode";
  import { openAlert } from "../../stores/modal";
  import {
    ARG_OFFLINE,
    ARG_SILENT,
    closingValues,
    closingLabel,
    normalizeTrayMax,
    overrideStates,
    TRAY_MAX_MAX,
    TRAY_MAX_MIN,
    withLaunchArgFlag,
  } from "../../lib/platformSettingsShared";
  import { SORT_OPTIONS } from "../../lib/filterMenu";
  import { triggerPlatformSort, type PlatformSortKind } from "../../stores/platformListSort";
  import { pushToast } from "../../stores/toast";
  import SettingsGroup from "./SettingsGroup.svelte";
  import SettingsToggle from "./SettingsToggle.svelte";
  import SettingsField from "./SettingsField.svelte";
  import ProcessMethodDropdown from "./ProcessMethodDropdown.svelte";
  import SteamGuardSettingsSection from "./SteamGuardSettingsSection.svelte";
  import type { Settings } from "../../../bindings/XinSteamSwitcher/internal/steam/models";

  export let name: string;
  export let steamSettings: Settings;
  /** null until the shortcut state has been read; the toggle stays disabled. */
  export let hasDesktopShortcut: boolean | null = null;
  export let silentOn: boolean = false;
  export let steamOfflineOn: boolean = false;
  export let closingMethodUiLocked: boolean = false;
  /** Which sidebar category this instance renders; "all" keeps the old full list. */
  export let category: "all" | "steam" | "guard" = "all";
  $: showSteam = category === "all" || category === "steam";
  $: showGuard = category === "all" || category === "guard";

  const dispatch = createEventDispatcher();
  let stateOpen = false;
  let sortOpen = false;
  // Last in-range TrayMax, so clearing the field restores it instead of
  // saving null/NaN over the stored value.
  let lastTrayMax = normalizeTrayMax(steamSettings.TrayAccNumber, 3);

  function onTrayMaxChange(): void {
    steamSettings.TrayAccNumber = normalizeTrayMax(steamSettings.TrayAccNumber, lastTrayMax);
    lastTrayMax = steamSettings.TrayAccNumber;
    dispatch("save");
  }

  function onSortPick(kind: PlatformSortKind): void {
    sortOpen = false;
    // Queued in the store until the account list consumes it (it may be
    // unmounted or still loading), so the success toast is not claiming a
    // sort that was dropped.
    triggerPlatformSort(kind);
    pushToast({ type: "success", message: $t("Toast_AccountsSorted"), duration: 3000 });
  }

  function overrideLabel(v: number): string {
    const row = overrideStates.find((x) => x.v === v);
    return row ? $t(row.key) : $t("NoDefault");
  }

  // The picker needs Steam's relay list from the network, so offline mode has
  // nothing to show it. Say so rather than opening an empty page.
  async function openServerPicker(): Promise<void> {
    if (get(offlineMode)) {
      await openAlert({
        title: $t("ServerPicker_Offline_Title"),
        body: $t("ServerPicker_Offline_Body"),
      });
      return;
    }
    route.set({ page: "steam-server-picker" });
  }
</script>


{#if showSteam}
<SettingsGroup title={$t("Settings_Header_GeneralSettings")}>
  <div class="settings-grid">
    {#if $capabilities.shortcuts}
      <SettingsToggle
        id="ps-desktop-shortcut"
        checked={hasDesktopShortcut === true}
        disabled={hasDesktopShortcut === null}
        label={$t("Settings_Shortcut", { platform: name })}
        on:change={() => dispatch("toggleDesktopShortcut")}
      />
    {/if}
    {#if $capabilities.elevation}
      <SettingsToggle
        id="ps-run-admin"
        checked={steamSettings.RunAsAdmin}
        label={$t("Settings_Admin", { platform: name })}
        on:change={() => {
          steamSettings.RunAsAdmin = !steamSettings.RunAsAdmin;
          dispatch("save");
        }}
      />
    {/if}
    <SettingsToggle
      id="ps-autostart"
      checked={steamSettings.AutoStart}
      label={$t("Settings_AutoStart", { platform: name })}
      on:change={() => {
        steamSettings.AutoStart = !steamSettings.AutoStart;
        dispatch("save");
      }}
    />
    <SettingsToggle
      id="ps-shortnotes"
      checked={steamSettings.ShowShortNotes}
      label={$t("Settings_ShowShortNotes")}
      on:change={() => {
        steamSettings.ShowShortNotes = !steamSettings.ShowShortNotes;
        dispatch("save");
      }}
    />
  </div>
  <div class="settings-actions">
    {#if $capabilities.serverPicker}
      <button type="button" class="btnicontext" on:click={() => void openServerPicker()}>
      <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path d="M3 2.5h18A1.5 1.5 0 0 1 22.5 4v2A1.5 1.5 0 0 1 21 7.5H3A1.5 1.5 0 0 1 1.5 6V4A1.5 1.5 0 0 1 3 2.5zM5 3.8a1.2 1.2 0 1 0 0 2.4 1.2 1.2 0 1 0 0-2.4zM8.5 4.1h10.5v1.8H8.5zM3 9.5h18a1.5 1.5 0 0 1 1.5 1.5v2a1.5 1.5 0 0 1-1.5 1.5H3A1.5 1.5 0 0 1 1.5 13v-2A1.5 1.5 0 0 1 3 9.5zM5 10.8a1.2 1.2 0 1 0 0 2.4 1.2 1.2 0 1 0 0-2.4zM8.5 11.1h10.5v1.8H8.5zM3 16.5h18a1.5 1.5 0 0 1 1.5 1.5v2a1.5 1.5 0 0 1-1.5 1.5H3A1.5 1.5 0 0 1 1.5 20v-2A1.5 1.5 0 0 1 3 16.5zM5 17.8a1.2 1.2 0 1 0 0 2.4 1.2 1.2 0 1 0 0-2.4zM8.5 18.1h10.5v1.8H8.5z" fill-rule="evenodd"/></svg>
        {$t("ServerPicker_Button")}
      </button>
    {/if}
  </div>
</SettingsGroup>
{/if}

{#if showSteam}
<SettingsGroup title={$t("Settings_Header_AccountDisplay")}>
  <div class="settings-grid">
    <SettingsToggle
      id="ps-show-user"
      checked={steamSettings.Steam_ShowAccUsername}
      label={$t("Steam_ShowAccUsername")}
      on:change={() => {
        steamSettings.Steam_ShowAccUsername = !steamSettings.Steam_ShowAccUsername;
        dispatch("save");
      }}
    />
    <SettingsToggle
      id="ps-show-sid"
      checked={steamSettings.Steam_ShowSteamID}
      label={$t("Steam_ShowSteamID")}
      on:change={() => {
        steamSettings.Steam_ShowSteamID = !steamSettings.Steam_ShowSteamID;
        dispatch("save");
      }}
    />
    <SettingsToggle
      id="ps-show-ll"
      checked={steamSettings.Steam_ShowLastLogin}
      label={$t("Steam_ShowLastLogin")}
      on:change={() => {
        steamSettings.Steam_ShowLastLogin = !steamSettings.Steam_ShowLastLogin;
        dispatch("save");
      }}
    />
    <SettingsToggle
      id="ps-show-vac"
      checked={steamSettings.Steam_ShowVAC}
      label={$t("Steam_ShowVac")}
      on:change={() => {
        steamSettings.Steam_ShowVAC = !steamSettings.Steam_ShowVAC;
        dispatch("save");
      }}
    />
    <SettingsToggle
      id="ps-show-ltd"
      checked={steamSettings.Steam_ShowLimited}
      label={$t("Steam_ShowLimited")}
      on:change={() => {
        steamSettings.Steam_ShowLimited = !steamSettings.Steam_ShowLimited;
        dispatch("save");
      }}
    />
    <SettingsToggle
      id="ps-show-miniprofile"
      checked={steamSettings.Steam_ShowMiniProfile}
      label={$t("Steam_ShowMiniProfile")}
      tooltip={$t("Tooltip_SteamShowMiniProfile")}
      on:change={() => {
        steamSettings.Steam_ShowMiniProfile = !steamSettings.Steam_ShowMiniProfile;
        dispatch("save");
      }}
    />
    <SettingsToggle
      id="ps-show-avatar-frame"
      checked={steamSettings.Steam_ShowAvatarFrame}
      label={$t("Steam_ShowAvatarFrame")}
      tooltip={$t("Tooltip_SteamShowAvatarFrame")}
      on:change={() => {
        steamSettings.Steam_ShowAvatarFrame = !steamSettings.Steam_ShowAvatarFrame;
        dispatch("save");
      }}
    />
    <SettingsToggle
      id="ps-show-steam-guard-lock"
      checked={steamSettings.Steam_ShowSteamGuardLock}
      label={$t("Steam_ShowSteamGuardLock")}
      tooltip={$t("Tooltip_SteamShowSteamGuardLock")}
      on:change={() => {
        steamSettings.Steam_ShowSteamGuardLock = !steamSettings.Steam_ShowSteamGuardLock;
        dispatch("save");
      }}
    />
  </div>

  <SettingsField
    label={$t("Settings_SortAccounts")}
    note={$t("Settings_SortAccounts_Hint")}
  >
    <div
      class="dropdown"
      class:show={sortOpen}
      use:dropdownDismiss={sortOpen}
      on:dismiss={() => (sortOpen = false)}
    >
      <button type="button" class="dropdown-toggle" aria-haspopup="menu" aria-expanded={sortOpen} aria-controls="ps-sort-menu" on:click={() => (sortOpen = !sortOpen)}>
        {$t("Filter_SortBy")}
        <span class="caret" aria-hidden="true"></span>
      </button>
      {#if sortOpen}
        <ul
          id="ps-sort-menu"
          role="menu"
          aria-label={$t("Filter_SortBy")}
          class="custom-dropdown-menu dropdown-menu"
          use:viewportDropdown
          in:scaleFade={{ start: 0.96, duration: DUR.instant }}
          out:scaleFade={{ start: 0.98, duration: DUR.instant }}
        >
          {#each SORT_OPTIONS as option}
            <li role="none">
              <button
                type="button"
                class="dropdown-item"
                role="menuitem"
                on:click={() => onSortPick(option.kind)}
              >
                {$t(option.labelKey)}
              </button>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  </SettingsField>
</SettingsGroup>
{/if}

<!-- Everything here needs an authenticated Steam session, so it is grouped apart
     from the display toggles that work on any account. -->
{#if showGuard}
<SettingsGroup title={$t("Settings_Header_SteamGuardAuth")}>
  <!-- One row: the three are alternatives of the same kind, and stacked they
       read as three unrelated features. Each is independent - any one being on
       is enough for the account check to run. -->
  <p class="cs2-states-label">{$t("Settings_ShowStates")}</p>
  <div class="settings-grid cs2-states">
    <SettingsToggle
      id="ps-collect-cs2-cooldown"
      checked={steamSettings.Steam_CollectCS2Cooldowns}
      label={$t("Steam_State_Cs2Cooldown")}
      tooltip={$t("Tooltip_SteamShowCs2Cooldown")}
      on:change={() => {
        steamSettings.Steam_CollectCS2Cooldowns = !steamSettings.Steam_CollectCS2Cooldowns;
        dispatch("save");
      }}
    />
    <SettingsToggle
      id="ps-show-cs2-rank"
      checked={steamSettings.Steam_ShowCS2Rank}
      label={$t("Steam_State_Cs2Rank")}
      tooltip={$t("Tooltip_SteamShowCs2Rank")}
      on:change={() => {
        steamSettings.Steam_ShowCS2Rank = !steamSettings.Steam_ShowCS2Rank;
        dispatch("save");
      }}
    />
    <SettingsToggle
      id="ps-show-cs2-prime"
      checked={steamSettings.Steam_ShowCS2PrimeTag}
      label={$t("Steam_State_Cs2Prime")}
      tooltip={$t("Tooltip_SteamShowCs2PrimeTag")}
      on:change={() => {
        steamSettings.Steam_ShowCS2PrimeTag = !steamSettings.Steam_ShowCS2PrimeTag;
        dispatch("save");
      }}
    />
  </div>
</SettingsGroup>
{/if}

{#if showSteam}
<SettingsGroup title={$t("Settings_Header_LaunchOptions")}>
  <div class="settings-grid">
    <SettingsToggle
      id="ps-silent"
      checked={silentOn}
      label={$t("Steam_StartSilent")}
      on:change={() => {
        steamSettings.LaunchArguments = withLaunchArgFlag(steamSettings.LaunchArguments ?? "", ARG_SILENT, !silentOn);
        dispatch("save");
      }}
    />
    <SettingsToggle
      id="ps-steam-offline"
      checked={steamOfflineOn}
      label={$t("Steam_OfflineMode")}
      tooltip={$t("Tooltip_SteamOfflineMode")}
      on:change={() => {
        steamSettings.LaunchArguments = withLaunchArgFlag(steamSettings.LaunchArguments ?? "", ARG_OFFLINE, !steamOfflineOn);
        dispatch("saveImmediate");
      }}
    />
    <SettingsToggle
      id="ps-steam-switcher"
      checked={steamSettings.ShowSteamSwitcher}
      label={$t("Settings_ShowSteamSwitcher")}
      span
      on:change={() => {
        steamSettings.ShowSteamSwitcher = !steamSettings.ShowSteamSwitcher;
        dispatch("save");
      }}
    />
  </div>

  <SettingsField
    label={$t("Settings_LaunchArgumentsForPlatform", { platform: name })}
    forId="ps-launch-args"
    note={$t("Settings_LaunchArguments_Hint")}
    wide
  >
    <input
      id="ps-launch-args"
      type="text"
      spellcheck="false"
      autocomplete="off"
      bind:value={steamSettings.LaunchArguments}
      on:input={() => dispatch("save")}
    />
  </SettingsField>

  <SettingsField label={$t("Steam_OverrideDefaultState")}>
    <div
      class="dropdown"
      class:show={stateOpen}
      use:dropdownDismiss={stateOpen}
      on:dismiss={() => (stateOpen = false)}
    >
      <button type="button" class="dropdown-toggle" aria-haspopup="menu" aria-expanded={stateOpen} aria-controls="ps-state-menu" on:click={() => (stateOpen = !stateOpen)}>
        {overrideLabel(steamSettings.Steam_OverrideState)}
        <span class="caret" aria-hidden="true"></span>
      </button>
      {#if stateOpen}
        <ul
          id="ps-state-menu"
          role="menu"
          class="custom-dropdown-menu dropdown-menu"
          use:viewportDropdown
          in:scaleFade={{ start: 0.96, duration: DUR.instant }}
          out:scaleFade={{ start: 0.98, duration: DUR.instant }}
        >
          {#each overrideStates as o}
            <li role="none">
              <button
                type="button"
                class="dropdown-item"
                role="menuitemradio"
                aria-checked={o.v === steamSettings.Steam_OverrideState}
                on:click={() => {
                  steamSettings.Steam_OverrideState = o.v;
                  stateOpen = false;
                  dispatch("save");
                }}
              >
                {$t(o.key)}
              </button>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  </SettingsField>
</SettingsGroup>
{/if}

{#if showGuard}
<SteamGuardSettingsSection />
{/if}

{#if showSteam}
<SettingsGroup title={$t("Settings_Header_TraySettings")}>
  <SettingsField
    label={$t("Settings_TrayMax")}
    forId="ps-tray-max"
    note={$t("Settings_TrayMax_Hint")}
  >
    <input
      id="ps-tray-max"
      type="number"
      min={TRAY_MAX_MIN}
      max={TRAY_MAX_MAX}
      step="1"
      inputmode="numeric"
      bind:value={steamSettings.TrayAccNumber}
      on:change={onTrayMaxChange}
    />
    <SettingsToggle
      id="ps-tray-name"
      checked={steamSettings.Steam_TrayAccountName}
      label={$t("Steam_Tray_AccountName")}
      on:change={() => {
        steamSettings.Steam_TrayAccountName = !steamSettings.Steam_TrayAccountName;
        dispatch("save");
      }}
    />
  </SettingsField>
</SettingsGroup>
{/if}

{#if showSteam}
<SettingsGroup title={$t("Settings_Header_ProfileImages")}>
  <div class="settings-grid">
    <SettingsToggle
      id="ps-collect"
      checked={steamSettings.CollectInfo}
      label={$t("Settings_SteamCollectInfo")}
      span
      on:change={() => {
        steamSettings.CollectInfo = !steamSettings.CollectInfo;
        dispatch("save");
      }}
    />
  </div>
  <SettingsField
    label={$t("Settings_ImageExpiry")}
    forId="ps-image-expiry"
    note={$t("Settings_ImageExpiry_Hint")}
  >
    <input
      id="ps-image-expiry"
      type="number"
      min="0"
      max="365"
      bind:value={steamSettings.Steam_ImageExpiryTime}
      on:change={() => dispatch("save")}
    />
  </SettingsField>
</SettingsGroup>
{/if}

<!-- The closing-method picker is the only thing left in this group, so the
     group itself goes when the picker does rather than leaving a bare heading. -->
{#if $capabilities.closingMethods && !closingMethodUiLocked}
{#if showSteam}
  <SettingsGroup title={$t("Settings_Header_ProcessManagement")}>
    <ProcessMethodDropdown
      values={closingValues}
      current={steamSettings.ClosingMethod}
      label={$t("Settings_Header_ClosingMethod", { platform: name })}
      labelFn={closingLabel}
      tooltip={$t("Tooltip_ClosingMethod")}
      on:select={(e) => {
        steamSettings.ClosingMethod = e.detail.value;
        dispatch("save");
      }}
    />
  </SettingsGroup>
{/if}
{/if}

<style lang="scss">
  .dropdown-toggle {
    position: relative;
    height: 38px;
  }

  /* Lines up with the toggles below it, which the grid pads by the same amount. */
  .cs2-states-label {
    margin: 0 0 0.35rem;
    padding-inline: var(--settings-toggle-pad-x, 0.4rem);
    color: var(--whiteSecondary);
  }

  /* Sized to the labels rather than the grid's fixed columns, so the three sit
     together instead of spreading across the panel. */
  .cs2-states {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem 1.25rem;
  }
</style>
