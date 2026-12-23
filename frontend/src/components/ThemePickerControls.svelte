<script lang="ts">
  import { tick } from "svelte";
  import { viewportDropdown } from "../lib/actions/viewportDropdown";
  import { DUR, scaleFade } from "../lib/animation";
  import { dropdownDismiss } from "../lib/actions/dropdownDismiss";
  import { get } from "svelte/store";
  import { t } from "../stores/i18n";
  import { pushToast } from "../stores/toast";
  import { formatToastWithError } from "../lib/formatWailsError";
  import {
    currentThemeAccentKey,
    currentThemeCustomAccentColor,
    currentThemeId,
    currentWindowsThemeAccentColor,
    listThemes,
    resolveThemeAccent,
    setUserTheme,
    setUserThemeAccentCustom,
    setUserThemeAccentPreset,
    supportsWindowsThemeAccent,
    WINDOWS_THEME_ACCENT_KEY,
  } from "../lib/themes";

  const themes = listThemes();
  const showWindowsAccent = supportsWindowsThemeAccent();

  let accentOpen = false;
  let accentToggleEl: HTMLButtonElement | null = null;
  let accentMenuEl: HTMLUListElement | null = null;
  let customAccentInput: HTMLInputElement | null = null;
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
  $: currentAccent = currentTheme
    ? resolveThemeAccent(currentTheme.id, $currentThemeAccentKey, $currentThemeCustomAccentColor)
    : null;
  $: customAccentPreviewColor = $currentThemeCustomAccentColor || currentAccent?.color || "#ffffff";
  $: windowsAccentPreviewColor = $currentWindowsThemeAccentColor || "#0078d4";

  function showSaveError(error: unknown): void {
    pushToast({
      type: "error",
      message: formatToastWithError(get(t)("Toast_SaveFailed"), error),
      duration: 8000,
    });
  }

  function accentMenuItems(): HTMLButtonElement[] {
    return accentMenuEl
      ? [...accentMenuEl.querySelectorAll<HTMLButtonElement>(".accent-dropdown-item:not(:disabled)")]
      : [];
  }

  async function openAccentMenu(focusItem: boolean): Promise<void> {
    accentOpen = true;
    if (!focusItem) return;
    await tick();
    const items = accentMenuItems();
    (items.find((item) => item.classList.contains("active")) ?? items[0])?.focus();
  }

  function closeAccentMenu(returnFocus: boolean): void {
    accentOpen = false;
    if (returnFocus) accentToggleEl?.focus();
  }

  function onAccentToggleKeydown(e: KeyboardEvent): void {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    void openAccentMenu(true);
  }

  function onAccentMenuKeydown(e: KeyboardEvent): void {
    const items = accentMenuItems();
    if (items.length === 0) return;
    const idx = items.indexOf(document.activeElement as HTMLButtonElement);
    let next: number | null = null;
    if (e.key === "ArrowDown") next = idx < 0 ? 0 : (idx + 1) % items.length;
    else if (e.key === "ArrowUp") next = idx < 0 ? items.length - 1 : (idx - 1 + items.length) % items.length;
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = items.length - 1;
    else if (e.key === "Tab") {
      closeAccentMenu(false);
      return;
    }
    if (next === null) return;
    e.preventDefault();
    items[next]?.focus();
  }

  async function pickTheme(id: string): Promise<void> {
    requestedThemeId = id;
    try {
      await setUserTheme(id);
    } catch (e) {
      if (requestedThemeId === id) requestedThemeId = null;
      showSaveError(e);
    }
    // Deliberately not closing the accent menu: flipping the theme slider
    // is unrelated, and closing it under a focused menu item dropped focus.
  }

  async function pickPresetAccent(id: string): Promise<void> {
    try {
      await setUserThemeAccentPreset(id);
    } catch (e) {
      showSaveError(e);
    } finally {
      closeAccentMenu(true);
    }
  }

  async function pickCustomAccent(): Promise<void> {
    const nextColor = currentAccent?.color || customAccentPreviewColor;
    try {
      await setUserThemeAccentCustom(nextColor);
    } catch (e) {
      showSaveError(e);
    }
    accentOpen = false;
    await tick();
    if (typeof customAccentInput?.showPicker === "function") {
      customAccentInput.showPicker();
      return;
    }
    // The colour row only exists once custom is active; on a failed save it
    // never renders, so focus returns to the toggle instead of <body>.
    (customAccentInput ?? accentToggleEl)?.focus();
  }

  async function pickWindowsAccent(): Promise<void> {
    try {
      await setUserThemeAccentPreset(WINDOWS_THEME_ACCENT_KEY);
    } catch (e) {
      showSaveError(e);
    } finally {
      closeAccentMenu(true);
    }
  }

  async function updateCustomAccent(event: Event): Promise<void> {
    const input = event.currentTarget as HTMLInputElement | null;
    if (!input) {
      return;
    }
    try {
      await setUserThemeAccentCustom(input.value);
    } catch (e) {
      // Fires continuously while the colour picker is dragged; identical
      // toasts merge, so this stays one row instead of a stack.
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

  {#if currentTheme && currentAccent}
    <div class="rowDropdown">
      <span>{$t("Settings_AccentColor")}</span>
      <div
        class="dropdown accent-dropdown"
        class:show={accentOpen}
        use:dropdownDismiss={accentOpen}
        on:dismiss={() => closeAccentMenu(accentMenuEl?.contains(document.activeElement) ?? false)}
      >
        <button
          type="button"
          bind:this={accentToggleEl}
          class="dropdown-toggle accent-toggle"
          aria-haspopup="menu"
          aria-expanded={accentOpen}
          aria-controls="accent-menu"
          on:click={() => (accentOpen ? closeAccentMenu(false) : void openAccentMenu(false))}
          on:keydown={onAccentToggleKeydown}
        >
          <span class="theme-accent-chip" style={`--accent-chip-color: ${currentAccent.color}`}></span>
          <span class="accent-toggle-label">
            {#if currentAccent.isCustom}
              {$t("Settings_AccentColor_Custom")}
            {:else if currentAccent.id === WINDOWS_THEME_ACCENT_KEY}
              {$t("Settings_WindowsAccent")}
            {:else}
              {currentAccent.label}
            {/if}
          </span>
          <span class="caret" aria-hidden="true"></span>
        </button>

        {#if accentOpen}
          <ul
            bind:this={accentMenuEl}
            id="accent-menu"
            role="menu"
            on:keydown={onAccentMenuKeydown}
            aria-label={$t("Settings_AccentColor")}
            class="custom-dropdown-menu dropdown-menu accent-dropdown-menu"
            use:viewportDropdown
            in:scaleFade={{ start: 0.96, duration: DUR.instant }}
            out:scaleFade={{ start: 0.98, duration: DUR.instant }}
          >
            <li role="none">
              <button
                type="button"
                class="dropdown-item accent-dropdown-item"
                role="menuitemradio"
                aria-checked={currentAccent.isCustom}
                class:active={currentAccent.isCustom}
                on:click={() => void pickCustomAccent()}
              >
                <span
                  class="theme-accent-chip"
                  style={`--accent-chip-color: ${customAccentPreviewColor}`}
                ></span>
                <span>{$t("Settings_AccentColor_Custom")}</span>
              </button>
            </li>

            {#if showWindowsAccent}
              <li role="none">
                <button
                  type="button"
                  class="dropdown-item accent-dropdown-item"
                role="menuitemradio"
                  aria-checked={$currentThemeAccentKey === WINDOWS_THEME_ACCENT_KEY}
                  class:active={$currentThemeAccentKey === WINDOWS_THEME_ACCENT_KEY}
                  on:click={() => void pickWindowsAccent()}
                >
                  <span
                    class="theme-accent-chip"
                    style={`--accent-chip-color: ${windowsAccentPreviewColor}`}
                  ></span>
                  <span>{$t("Settings_WindowsAccent")}</span>
                </button>
              </li>
            {/if}

            {#each currentTheme.accents as accent}
              <li role="none">
                <button
                  type="button"
                  class="dropdown-item accent-dropdown-item"
                role="menuitemradio"
                  aria-checked={$currentThemeAccentKey
                    ? $currentThemeAccentKey === accent.id
                    : accent.id === currentTheme.defaultAccentKey}
                  class:active={$currentThemeAccentKey
                    ? $currentThemeAccentKey === accent.id
                    : accent.id === currentTheme.defaultAccentKey}
                  on:click={() => void pickPresetAccent(accent.id)}
                >
                  <span
                    class="theme-accent-chip"
                    style={`--accent-chip-color: ${accent.color}`}
                  ></span>
                  <span>{accent.label}</span>
                </button>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    </div>
  {/if}

  {#if currentAccent?.isCustom}
    <div class="accent-custom-picker-row">
      <span>{$t("Settings_AccentColor_CustomPicker")}</span>
      <input
        bind:this={customAccentInput}
        type="color"
        class="accent-custom-picker"
        value={currentAccent.color}
        on:input={(event) => void updateCustomAccent(event)}
        aria-label={$t("Settings_AccentColor_CustomPicker")}
      />
    </div>
  {/if}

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
