<script lang="ts">
  import { viewportDropdown } from "../lib/actions/viewportDropdown";
  import { DUR, scaleFade } from "../lib/animation";
  import { dropdownDismiss } from "../lib/actions/dropdownDismiss";
  import { t, availableLocales, locale, setUserLanguage } from "../stores/i18n";
  import SettingsGroup from "./settings/SettingsGroup.svelte";
  import SettingsField from "./settings/SettingsField.svelte";

  let open = false;

  function nameFor(code: string): string {
    const dn = new Intl.DisplayNames([$locale.replace(/_/g, "-")], { type: "language" });
    return dn.of(code.replace(/_/g, "-")) ?? code;
  }

  $: currentLabel = nameFor($locale);

  async function pick(code: string): Promise<void> {
    await setUserLanguage(code);
    open = false;
  }


</script>

<SettingsGroup title={$t("Settings_Header_Language")}>
  <SettingsField label={$t("Header_ChooseLanguage")}>
    <div class="dropdown" class:show={open} use:dropdownDismiss={open} on:dismiss={() => (open = false)}>
      <button type="button" class="dropdown-toggle" on:click={() => (open = !open)}>
        {currentLabel}
        <span class="caret" aria-hidden="true"></span>
      </button>
      {#if open}
        <ul
          class="custom-dropdown-menu dropdown-menu"
          use:viewportDropdown
          in:scaleFade={{ start: 0.96, duration: DUR.instant }}
          out:scaleFade={{ start: 0.98, duration: DUR.instant }}
        >
          {#each availableLocales as code}
            <li role="none">
              <button type="button" class="dropdown-item" on:click={() => void pick(code)}>
                {code} - {nameFor(code)}
              </button>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  </SettingsField>

</SettingsGroup>

<style lang="scss">
  .dropdown-toggle {
    position: relative;
    height: 38px;
  }
</style>
