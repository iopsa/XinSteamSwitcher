<script lang="ts">
  import { onMount } from "svelte";
  import { get } from "svelte/store";
  import * as PlatformService from "../../bindings/XinSteamSwitcher/internal/platform/platformservice.js";
  import { t } from "../stores/i18n";
  import { pushToast } from "../stores/toast";
  import { formatToastWithError } from "../lib/formatWailsError";
  import SettingsField from "./settings/SettingsField.svelte";

  let scale = 0;
  let saving = false;
  let loaded = false;
  let loadFailed = false;
  const scales = [0.75, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2];

  // A scale written by hand (or by a future preset list) may not be one of
  // the presets; without a matching <option> the select renders blank and
  // the current value is invisible. Offer it as its own option instead.
  $: isPreset = scale === 0 || scales.includes(scale);

  async function load(): Promise<void> {
    loaded = false;
    loadFailed = false;
    try {
      scale = await PlatformService.GetInterfaceScale();
    } catch {
      loadFailed = true;
    } finally {
      loaded = true;
    }
  }

  onMount(() => {
    void load();
  });

  async function save(next: number): Promise<void> {
    if (saving || !loaded || loadFailed) return;
    saving = true;
    const previous = scale;
    scale = next;
    try {
      await PlatformService.SetInterfaceScale(next);
    } catch (error) {
      scale = previous;
      pushToast({ type: "error", message: formatToastWithError(get(t)("Toast_SaveFailed"), error), duration: 8000 });
    } finally { saving = false; }
  }
</script>

<SettingsField label={$t("Settings_InterfaceScale")} forId="interface-scale" note={$t("Settings_InterfaceScale_Hint")}>
  {#if loadFailed}
    <span class="scale-load-error" role="alert">
      <span>{$t("Settings_LoadFailed")}</span>
      <button type="button" class="btnicontext" on:click={() => void load()}>{$t("Button_Retry")}</button>
    </span>
  {:else}
    <select id="interface-scale" value={scale} disabled={saving || !loaded} aria-busy={!loaded}
      on:change={(event) => void save(Number(event.currentTarget.value))}>
      <option value={0}>{$t("Settings_InterfaceScale_Automatic")}</option>
      {#if !isPreset}
        <option value={scale}>{Math.round(scale * 100)}%</option>
      {/if}
      {#each scales as value}<option {value}>{Math.round(value * 100)}%</option>{/each}
    </select>
  {/if}
</SettingsField>

<style>
  select { padding: 0.5em; color: var(--whiteSecondary); background: var(--even-darker-code-background); border: 1px solid var(--input-number-border); border-radius: 4px; }
  .scale-load-error { display: inline-flex; align-items: center; gap: 0.6rem; flex-wrap: wrap; }
</style>
