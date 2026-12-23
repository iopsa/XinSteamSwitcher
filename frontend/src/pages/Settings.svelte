<script lang="ts">
  import { onMount } from "svelte";
  import { previousPage, appBarTitle, navigateBackLikeButton } from "../stores/nav";
  import { t } from "../stores/i18n";
  import { controllerSpatialNavigation } from "../lib/actions/controllerSpatialNavigation";
  import { settingsFilter } from "../lib/settingsFilter";
  import { DUR, fadeUp } from "../lib/animation";
  import SettingsSidebar from "../components/settings/SettingsSidebar.svelte";
  import { settingsCategories } from "../lib/settingsCategories";
  import ThemeSettings from "../components/ThemeSettings.svelte";
  import SystemSettings from "../components/SystemSettings.svelte";
  import "../styles/Settings.scss";

  const categories = settingsCategories.filter((c) =>
    ["appearance", "behavior", "security", "tools"].includes(c.id),
  );

  let query = "";
  let visibleGroups = -1;
  let activeCategory = "appearance";
  $: searching = query.trim().length > 0;
  $: activeCategoryMeta =
    categories.find((c) => c.id === activeCategory) ?? categories[0];

  $: appBarTitle.set($t("Title_Settings"));

  onMount(() => {
    previousPage.set({ page: "platform", platformName: "Steam" });
  });
</script>

<div class="main-content settings-page" use:controllerSpatialNavigation>
  <div class="settings-shell">
    <SettingsSidebar
      {categories}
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

      <div class="settings-panel" hidden={!searching && activeCategory !== "tools"}>
        <div class="settings-panel__card"><SystemSettings category="tools" showLoadBanner={!searching} /></div>
      </div>

      {#if visibleGroups === 0}
        <p class="settings-empty" in:fadeUp={{ y: 6, duration: DUR.normal }}>
          {$t("Settings_SearchNoResults", { query })}
        </p>
      {:else if !searching}
        <p class="settings-panel__foot">{$t("Settings_ChangesSaveAutomatically")}</p>
      {/if}
    </div>
  </div>
</div>
