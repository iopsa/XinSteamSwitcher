<script lang="ts">
  import { get } from "svelte/store";
  import { route } from "../stores/nav";
  import { t } from "../stores/i18n";
  import { pushToast } from "../stores/toast";
  import { formatToastWithError } from "../lib/formatWailsError";
  import { appBgInfo, platformBgInfo } from "../stores/backgroundImage";
  import ThemePickerControls from "./ThemePickerControls.svelte";
  import BackgroundSettings from "./BackgroundSettings.svelte";
  import SettingsGroup from "./settings/SettingsGroup.svelte";
  import SettingsToggle from "./settings/SettingsToggle.svelte";
  import { animationsEnabled, setAnimationsEnabled } from "../stores/animationSettings";
  import InterfaceScaleSettings from "./InterfaceScaleSettings.svelte";

  let savingReduceMotion = false;

  /* Stored as "animations enabled", shown as "reduce motion": inverting at the
     switch costs less than migrating the stored setting. */
  async function toggleReduceMotion(): Promise<void> {
    if (savingReduceMotion) return;
    savingReduceMotion = true;
    const label = get(t)("Settings_ReduceMotion");
    const previous = get(animationsEnabled);
    /* Optimistic: the box renders from the store, so waiting for the round trip
       leaves it on the state the user just clicked away from. */
    animationsEnabled.set(!previous);
    try {
      await setAnimationsEnabled(!previous);
      pushToast({ type: "success", message: get(t)("Toast_SavedItem", { item: label }), duration: 4000 });
    } catch (e) {
      animationsEnabled.set(previous);
      pushToast({
        type: "error",
        message: formatToastWithError(get(t)("Toast_SaveFailed"), e),
        duration: 8000,
      });
    } finally {
      savingReduceMotion = false;
    }
  }
</script>

<SettingsGroup title={$t("Settings_Header_Theme")}>
  <div class="theme-controls">
    <ThemePickerControls>
      <button
        slot="after-controls"
        type="button"
        class="btnicontext"
        on:click={() => route.set({ page: "preview-css" })}
      >
        <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path fill-rule="evenodd" d="M12 5C6 5 2 9.6 1 12 2 14.4 6 19 12 19 18 19 22 14.4 23 12 22 9.6 18 5 12 5ZM12 8.6A3.4 3.4 0 1 1 12 15.4 3.4 3.4 0 1 1 12 8.6Z"/></svg>
        {$t("PreviewCss")}
      </button>
    </ThemePickerControls>
  </div>

  <div class="settings-grid">
    <InterfaceScaleSettings />
    <SettingsToggle
      id="theme-reduce-motion"
      checked={!$animationsEnabled}
      disabled={savingReduceMotion}
      label={$t("Settings_ReduceMotion")}
      tooltip={$t("Settings_ReduceMotion_Tooltip")}
      span
      on:change={() => void toggleReduceMotion()}
    />
  </div>

  <p class="settings-note theme-bg-hint">{$t("Settings_BgDropHint")}</p>

  {#if $appBgInfo.hasImage}
    <div class="bg-settings-row theme-bg-row">
      <BackgroundSettings target="app" />
    </div>
  {/if}

  {#if $platformBgInfo.hasImage}
    <div class="bg-settings-row theme-bg-row">
      <BackgroundSettings target="platform" />
    </div>
  {/if}
</SettingsGroup>

<style lang="scss">
  button {
    position: relative;
    height: 38px;
  }

  /* The same gutter every settings row carries, taken from the variable rather
     than repeated, so a theme that widens it moves these with the toggles. */
  .theme-controls,
  .theme-bg-row,
  .theme-bg-hint {
    padding-inline: var(--settings-toggle-pad-x, 0.4rem);
  }
</style>
