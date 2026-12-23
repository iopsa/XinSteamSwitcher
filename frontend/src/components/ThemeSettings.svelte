<script lang="ts">
  import { route } from "../stores/nav";
  import { t } from "../stores/i18n";
  import { appBgInfo, platformBgInfo } from "../stores/backgroundImage";
  import ThemePickerControls from "./ThemePickerControls.svelte";
  import BackgroundSettings from "./BackgroundSettings.svelte";
  import SettingsGroup from "./settings/SettingsGroup.svelte";
  import InterfaceScaleSettings from "./InterfaceScaleSettings.svelte";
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
  </div>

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

  .theme-controls,
  .theme-bg-row {
    padding-inline: var(--settings-toggle-pad-x, 0.4rem);
  }
</style>
