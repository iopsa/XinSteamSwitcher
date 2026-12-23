<script lang="ts">
  import { get } from "svelte/store";
  import { route } from "../stores/nav";
  import { t } from "../stores/i18n";
  import { appBgInfo, platformBgInfo } from "../stores/backgroundImage";
  import { openFolderPicker } from "../stores/modal";
  import { pushToast } from "../stores/toast";
  import { formatToastWithError } from "../lib/formatWailsError";
  import * as PlatformService from "../../bindings/XinSteamSwitcher/internal/platform/platformservice.js";
  import ThemePickerControls from "./ThemePickerControls.svelte";
  import BackgroundSettings from "./BackgroundSettings.svelte";
  import SettingsGroup from "./settings/SettingsGroup.svelte";
  import InterfaceScaleSettings from "./InterfaceScaleSettings.svelte";

  // Steam is the only platform, so its background is pickable from the global
  // Appearance page too, not only while standing on the Steam page.
  const PLATFORM_NAME = "Steam";

  /**
   * The discoverable way in: a labelled button in Appearance that opens the
   * file picker. Dragging an image onto the window still works, but nothing
   * on screen said so once the old hint text was removed, and the controls
   * below only exist after an image is already set.
   */
  async function chooseBackground(target: "app" | "platform"): Promise<void> {
    const picked = await openFolderPicker({
      title: target === "app"
        ? get(t)("Settings_ChooseBackgroundImage")
        : get(t)("Settings_ChoosePlatformBackgroundImage", { platform: PLATFORM_NAME }),
      dirsOnly: false,
      positiveLabel: get(t)("Modal_SetBackground_ChooseImage"),
    });
    if (!picked) return;
    try {
      if (target === "app") {
        await PlatformService.SetAppBackground(picked);
        appBgInfo.set(await PlatformService.GetAppBackground());
        pushToast({ type: "success", message: get(t)("Toast_AppBgSet"), duration: 4000 });
      } else {
        await PlatformService.SetPlatformBackground(PLATFORM_NAME, picked);
        platformBgInfo.set(await PlatformService.GetPlatformBackground(PLATFORM_NAME));
        pushToast({
          type: "success",
          message: get(t)("Toast_PlatformBgSet", { platform: PLATFORM_NAME }),
          duration: 4000,
        });
      }
    } catch (e) {
      pushToast({
        type: "error",
        message: formatToastWithError(get(t)("Toast_SaveFailed"), e),
        duration: 8000,
      });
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
  </div>

  <div class="bg-settings-row theme-bg-row bg-choose-row">
    <span class="bg-choose-row__label">{$t("Settings_Background")}</span>
    <span class="bg-choose-row__buttons">
      <button type="button" class="btnicontext" on:click={() => void chooseBackground("app")}>
        <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path d="M21 19V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2ZM8.5 13.5l2.5 3.01L14.5 12l4.5 6H5l3.5-4.5Z"/></svg>
        {$t("Settings_ChooseBackgroundImage")}
      </button>
      <button type="button" class="btnicontext" on:click={() => void chooseBackground("platform")}>
        <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" aria-hidden="true"><path d="M21 19V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2ZM8.5 13.5l2.5 3.01L14.5 12l4.5 6H5l3.5-4.5Z"/></svg>
        {$t("Settings_ChoosePlatformBackgroundImage", { platform: PLATFORM_NAME })}
      </button>
    </span>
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

  .bg-choose-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 0.5rem 0.75rem;
    min-height: 3rem;
    padding-block: 0.55rem;
    font-weight: 500;
  }

  .bg-choose-row__buttons {
    display: inline-flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
</style>
