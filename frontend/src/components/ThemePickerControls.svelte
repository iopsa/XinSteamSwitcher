<script lang="ts">
  import { get } from "svelte/store";
  import { t } from "../stores/i18n";
  import { pushToast } from "../stores/toast";
  import { formatToastWithError } from "../lib/formatWailsError";
  import { currentThemeId, listThemes, setUserTheme } from "../lib/themes";

  const themes = listThemes();

  // The slider's requested position while a flip is still persisting: rapid
  // clicks toggle from what the user last asked for, not from the store,
  // which only moves once the queued write lands.
  let requestedThemeId: string | null = null;
  $: effectiveThemeId = requestedThemeId ?? $currentThemeId;
  $: if (requestedThemeId !== null && requestedThemeId === $currentThemeId) {
    requestedThemeId = null;
  }

  $: currentTheme = themes.find((theme) => theme.id === $currentThemeId) ?? themes[0];
  $: effectiveTheme = themes.find((theme) => theme.id === effectiveThemeId) ?? currentTheme;
  $: effectiveThemeLabel = effectiveTheme?.label ?? "";

  function showSaveError(error: unknown): void {
    pushToast({
      type: "error",
      message: formatToastWithError(get(t)("Toast_SaveFailed"), error),
      duration: 8000,
    });
  }

  async function pickTheme(id: string): Promise<void> {
    requestedThemeId = id;
    try {
      await setUserTheme(id);
    } catch (e) {
      if (requestedThemeId === id) requestedThemeId = null;
      showSaveError(e);
    }
  }
</script>

<div class="theme-control-group">
  <div class="rowDropdown">
    <span>{$t("Settings_CurrentStyle")}</span>
    <span class="theme-slider-wrap">
    <button
      type="button"
      class="theme-slider"
      class:is-light={effectiveThemeId === "Light"}
      role="switch"
      aria-checked={effectiveThemeId === "Light"}
      aria-label={`${$t("Settings_CurrentStyle")}: ${effectiveThemeLabel}`}
      title={effectiveThemeLabel}
      on:click={() => void pickTheme(effectiveThemeId === "Light" ? "Dark" : "Light")}
    >
      <svg class="theme-slider-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M20.4 14.2A8.5 8.5 0 0 1 9.8 3.6a.6.6 0 0 0-.8-.8 10 10 0 1 0 12.2 12.2.6.6 0 0 0-.8-.8Z"/></svg>
      <span class="theme-slider-knob" aria-hidden="true">
        <svg class="theme-slider-knob-icon is-moon" viewBox="0 0 24 24"><path d="M20.4 14.2A8.5 8.5 0 0 1 9.8 3.6a.6.6 0 0 0-.8-.8 10 10 0 1 0 12.2 12.2.6.6 0 0 0-.8-.8Z"/></svg>
        <svg class="theme-slider-knob-icon is-sun" viewBox="0 0 24 24"><path d="M12 17a5 5 0 1 1 0-10 5 5 0 0 1 0 10Zm0-15 1 3h-2l1-3Zm0 20-1-3h2l-1 3ZM2 12l3-1v2l-3-1Zm20 0-3 1v-2l3 1ZM4.9 4.9l2.8 1.4-1.4 1.4L4.9 4.9Zm14.2 14.2-2.8-1.4 1.4-1.4 1.4 2.8ZM19.1 4.9l-1.4 2.8-1.4-1.4 2.8-1.4ZM4.9 19.1l1.4-2.8 1.4 1.4-2.8 1.4Z"/></svg>
      </span>
      <svg class="theme-slider-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 17a5 5 0 1 1 0-10 5 5 0 0 1 0 10Zm0-15 1 3h-2l1-3Zm0 20-1-3h2l-1 3ZM2 12l3-1v2l-3-1Zm20 0-3 1v-2l3 1ZM4.9 4.9l2.8 1.4-1.4 1.4L4.9 4.9Zm14.2 14.2-2.8-1.4 1.4-1.4 1.4 2.8ZM19.1 4.9l-1.4 2.8-1.4-1.4 2.8-1.4ZM4.9 19.1l1.4-2.8 1.4 1.4-2.8 1.4Z"/></svg>
    </button>
    <span class="theme-slider-label" aria-hidden="true">{effectiveThemeLabel}</span>
    </span>
  </div>

  <slot name="after-controls"></slot>
</div>

<style lang="scss">
  .theme-slider {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: space-between;
    width: 76px;
    height: 38px;
    padding: 0 9px;
    border-radius: 999px;
    border: 1px solid var(--border, rgba(128, 128, 128, 0.4));
    background: var(--surface, rgba(128, 128, 128, 0.15));
    cursor: pointer;
  }
  .theme-slider-icon {
    width: 18px;
    height: 18px;
    fill: currentColor;
    opacity: 0.35;
    z-index: 1;
  }
  .theme-slider-knob {
    position: absolute;
    top: 3px;
    left: 3px;
    width: 30px;
    height: 30px;
    border-radius: 50%;
    background: #fe771e;
    transition: transform 0.2s ease;
  }
  .theme-slider.is-light .theme-slider-knob {
    transform: translateX(38px);
  }
  .theme-slider-knob-icon {
    position: absolute;
    inset: 0;
    margin: auto;
    width: 17px;
    height: 17px;
    fill: #1a1206;
    transition: opacity 0.15s ease;
  }
  .theme-slider-knob-icon.is-sun {
    opacity: 0;
  }
  .theme-slider.is-light .theme-slider-knob-icon.is-moon {
    opacity: 0;
  }
  .theme-slider.is-light .theme-slider-knob-icon.is-sun {
    opacity: 1;
  }
  .theme-slider-wrap {
    display: inline-flex;
    align-items: center;
    gap: 0.6rem;
  }
  .theme-slider-label {
    min-width: 2.6rem;
    font-weight: 600;
  }
</style>
