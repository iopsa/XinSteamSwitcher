<script lang="ts">
  import { get } from "svelte/store";
  import { route } from "../stores/nav";
  import { actionBarStatus } from "../stores/fileDrop";
  import { platformActionBusy, selectedAccount, triggerPlatformAction } from "../stores/platformPage";
  import { tooltip } from "../lib/actions/tooltip";
  import { collapse, DUR } from "../lib/animation";
  import { t } from "../stores/i18n";
  import { openAbout } from "../stores/modal";
  import { prefetchPage } from "../lib/pageLoaders";
  import "../styles/actionbar.scss";

  $: r = $route;
  $: isPlatformPage = r.page === "platform";
  $: isActionBusy = $platformActionBusy.busy;

  function prefetchSettingsTarget(): void {
    const cur = get(route);
    if (cur.page === "platform") {
      prefetchPage({ page: "platform-settings", platformName: cur.platformName });
    } else {
      prefetchPage({ page: "settings" });
      void import("../components/ThemeSettings.svelte").catch(() => {});
      void import("../components/SystemSettings.svelte").catch(() => {});
    }
  }

  function openSettings(): void {
    const cur = get(route);
    if (cur.page === "platform") {
      route.set({ page: "platform-settings", platformName: cur.platformName });
    } else {
      route.set({ page: "settings" });
    }
  }

  function showHelpModal() {
    void openAbout({ title: $t("Modal_Title_Info") });
  }

</script>

<!-- The bar is dropped entirely on pages that have no actions. Collapsing its
     height hands the space back to the page instead of snapping it away. -->
<footer
  class="actionbar"
  data-busy={$platformActionBusy.busy}
  transition:collapse={{ duration: DUR.fast }}
>
<span class="actionbar__status" role="status" aria-live="polite">{$actionBarStatus}</span>
  <div class="actionbar__actions">
    {#if isPlatformPage}
      <button class="btnicontext actionbar__add" type="button" aria-label={$t("Button_AddNew")} use:tooltip={$t("Tooltip_AddNew")} disabled={isActionBusy} on:click={() => triggerPlatformAction("addNew")}
        ><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 448 512" aria-hidden="true"
          ><path
            d="M416 208H272V64c0-17.67-14.33-32-32-32h-32c-17.67 0-32 14.33-32 32v144H32c-17.67 0-32 14.33-32 32v32c0 17.67 14.33 32 32 32h144v144c0 17.67 14.33 32 32 32h32c17.67 0 32-14.33 32-32V304h144c17.67 0 32-14.33 32-32v-32c0-17.67-14.33-32-32-32z"
          /></svg
        >{$t("Button_AddNew")}</button
      >
      <button
        class="btnicontext actionbar__login"
        type="button"
        aria-label={$t("Button_Login")}
        use:tooltip={$t("Tooltip_Login")}
        disabled={isActionBusy || !$selectedAccount.uniqueId}
        on:click={() => triggerPlatformAction("login")}
        >{$t("Button_Login")}<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512" aria-hidden="true">
          <path d="M217.9 105.9L340.7 228.7c7.2 7.2 11.3 17 11.3 27.3s-4.1 20.1-11.3 27.3L217.9 406.1c-6.4 6.4-15 9.9-24 9.9c-18.7 0-33.9-15.2-33.9-33.9V160c0-18.7 15.2-33.9 33.9-33.9c9 0 17.6 3.5 24 9.9z"/></svg>
        </button
      >
    {/if}
    <button class="square" aria-label={$t("Aria_OpenSettings")} use:tooltip={$t("Tooltip_Settings")} on:mouseenter={prefetchSettingsTarget} on:focus={prefetchSettingsTarget} on:click={openSettings}><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512" aria-hidden="true"><!--!Font Awesome Free v5.15.4 by @fontawesome - https://fontawesome.com License - https://fontawesome.com/license/free Copyright 2026 Fonticons, Inc.--><path d="M487.4 315.7l-42.6-24.6c4.3-23.2 4.3-47 0-70.2l42.6-24.6c4.9-2.8 7.1-8.6 5.5-14-11.1-35.6-30-67.8-54.7-94.6-3.8-4.1-10-5.1-14.8-2.3L380.8 110c-17.9-15.4-38.5-27.3-60.8-35.1V25.8c0-5.6-3.9-10.5-9.4-11.7-36.7-8.2-74.3-7.8-109.2 0-5.5 1.2-9.4 6.1-9.4 11.7V75c-22.2 7.9-42.8 19.8-60.8 35.1L88.7 85.5c-4.9-2.8-11-1.9-14.8 2.3-24.7 26.7-43.6 58.9-54.7 94.6-1.7 5.4.6 11.2 5.5 14L67.3 221c-4.3 23.2-4.3 47 0 70.2l-42.6 24.6c-4.9 2.8-7.1 8.6-5.5 14 11.1 35.6 30 67.8 54.7 94.6 3.8 4.1 10 5.1 14.8 2.3l42.6-24.6c17.9 15.4 38.5 27.3 60.8 35.1v49.2c0 5.6 3.9 10.5 9.4 11.7 36.7 8.2 74.3 7.8 109.2 0 5.5-1.2 9.4-6.1 9.4-11.7v-49.2c22.2-7.9 42.8-19.8 60.8-35.1l42.6 24.6c4.9 2.8 11 1.9 14.8-2.3 24.7-26.7 43.6-58.9 54.7-94.6 1.5-5.5-.7-11.3-5.6-14.1zM256 336c-44.1 0-80-35.9-80-80s35.9-80 80-80 80 35.9 80 80-35.9 80-80 80z"/></svg></button>
  <button type="button" class="square" aria-label={$t("Aria_OpenInfo")} use:tooltip={$t("Tooltip_Info")} on:click={showHelpModal}><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 384 512" aria-hidden="true"><!--!Font Awesome Free v5.15.4 by @fontawesome - https://fontawesome.com License - https://fontawesome.com/license/free Copyright 2026 Fonticons, Inc.--><path d="M202.021 0C122.202 0 70.503 32.703 29.914 91.026c-7.363 10.58-5.093 25.086 5.178 32.874l43.138 32.709c10.373 7.865 25.132 6.026 33.253-4.148 25.049-31.381 43.63-49.449 82.757-49.449 30.764 0 68.816 19.799 68.816 49.631 0 22.552-18.617 34.134-48.993 51.164-35.423 19.86-82.299 44.576-82.299 106.405V320c0 13.255 10.745 24 24 24h72.471c13.255 0 24-10.745 24-24v-5.773c0-42.86 125.268-44.645 125.268-160.627C377.504 66.256 286.902 0 202.021 0zM192 373.459c-38.196 0-69.271 31.075-69.271 69.271 0 38.195 31.075 69.27 69.271 69.27s69.271-31.075 69.271-69.271-31.075-69.27-69.271-69.27z"/></svg></button>
  </div>
</footer>
