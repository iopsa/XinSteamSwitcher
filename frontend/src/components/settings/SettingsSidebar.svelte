<script lang="ts">
  import { createEventDispatcher } from "svelte";
  import { t } from "../../stores/i18n";
  import type { SettingsCategory } from "../../lib/settingsCategories";
  import SettingsSearch from "./SettingsSearch.svelte";

  export let categories: SettingsCategory[];
  export let active: string;
  export let query: string = "";

  const dispatch = createEventDispatcher<{ select: string; escape: void }>();
</script>

<aside class="settings-sidebar">
  <h1 class="settings-sidebar__title">{$t("Settings_TitleShort")}</h1>
  <p class="settings-sidebar__subtitle">{$t("Settings_PickCategory")}</p>

  <SettingsSearch bind:value={query} on:escape={() => dispatch("escape")} />

  <nav class="settings-sidebar__nav" aria-label={$t("Settings_PickCategory")}>
    {#each categories as category (category.id)}
      <button
        type="button"
        class="settings-sidebar__item"
        class:is-active={active === category.id && !query}
        aria-current={active === category.id && !query ? "page" : undefined}
        on:click={() => {
          query = "";
          dispatch("select", category.id);
        }}
      >
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d={category.icon} /></svg>
        <span>{$t(category.labelKey)}</span>
        <span class="settings-sidebar__chevron" aria-hidden="true">›</span>
      </button>
    {/each}
  </nav>
</aside>
