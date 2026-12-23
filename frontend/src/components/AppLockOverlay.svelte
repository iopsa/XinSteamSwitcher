<script lang="ts">
  import { modalFocus } from "../lib/modalFocus";
  import { DUR, fadeMotion, scaleFade } from "../lib/animation";
  import { t } from "../stores/i18n";
  import { tick } from "svelte";
  import {
    loadSecurityStatus,
    securityStatus,
    securityStatusLoadFailed,
    securityStatusLoaded,
    unlockApp,
  } from "../stores/security";

  let password = "";
  let loading = false;
  let error = "";
  let passwordEl: HTMLInputElement | undefined;
  let retryEl: HTMLButtonElement | undefined;
  let panelEl: HTMLFormElement | undefined;
  let retrying = false;
  // Fail closed: before the first status load lands we do not know whether
  // a password exists, so the gate covers the app while loading and stays
  // up (with a retry) if that load fails, instead of opening unlocked.
  $: gateState = !$securityStatusLoaded
    ? $securityStatusLoadFailed
      ? "failed"
      : "loading"
    : $securityStatus.appLocked
      ? "locked"
      : "open";
  let focusedForGate = "";
  $: if (gateState !== "open" && gateState !== focusedForGate) {
    focusedForGate = gateState;
    void tick().then(() => {
      if (gateState === "locked") passwordEl?.focus();
      else if (gateState === "failed") retryEl?.focus();
      else panelEl?.focus();
    });
  }
  $: if (gateState === "open") focusedForGate = "";

  async function retryLoad(): Promise<void> {
    if (retrying) return;
    retrying = true;
    try {
      await loadSecurityStatus();
    } catch {
      // The failure flag keeps the retry gate up.
    } finally {
      retrying = false;
    }
  }
  const titleId = "app-lock-title";
  const passwordId = "app-lock-password";
  const errorId = "app-lock-error";

  async function submit(): Promise<void> {
    if (loading) return;
    error = "";
    loading = true;
    try {
      await unlockApp(password);
      password = "";
    } catch (e) {
      error = $t("Security_UnlockFailed");
      requestAnimationFrame(() => {
        passwordEl?.focus();
      });
    } finally {
      loading = false;
    }
  }

</script>

{#if gateState !== "open"}
  <div
    class="app-lock-overlay"
    role="dialog"
    aria-modal="true"
    aria-labelledby={titleId}
    transition:fadeMotion={{ duration: DUR.fast }}
  >
    <form
      bind:this={panelEl}
      class="app-lock-panel"
      use:modalFocus={{ initialFocus: () => passwordEl ?? retryEl ?? panelEl }}
      on:submit|preventDefault={submit}
      in:scaleFade={{ start: 0.96, duration: DUR.normal, delay: 40 }}
      out:scaleFade={{ start: 0.97, duration: DUR.fast }}
    >
      <div class="app-lock-panel-inner">
        <header class="app-lock-headerbar">
          <span class="app-lock-title-left">
            <svg
              class="header_icon"
              xmlns="http://www.w3.org/2000/svg"
              viewBox="0 0 768 264"
              fill-rule="evenodd"
              stroke-linejoin="round"
              stroke-miterlimit="2"
              aria-hidden="true"
            >
              <use href="img/XSS_Logo_Flat.svg#logo"></use>
            </svg>
          </span>
          <span id={titleId} class="app-lock-title-drag">
            {gateState === "failed"
              ? $t("Security_StatusLoadFailed_Title")
              : $t("Security_Locked_Title")}
          </span>
          <span class="app-lock-title-right" aria-hidden="true"></span>
        </header>

        <div class="app-lock-scroll">
          <div class="modal-block">
            {#if gateState === "loading"}
              <p class="app-lock-body" role="status" aria-busy="true">
                {$t("Security_StatusLoading")}
              </p>
            {:else if gateState === "failed"}
              <p class="app-lock-body" role="alert">
                {$t("Security_StatusLoadFailed_Body")}
              </p>
              <div class="app-lock-actions modal-inline-actions settingsCol inputAndButton">
                <span class="modal-actions-spacer"></span>
                <button
                  bind:this={retryEl}
                  type="button"
                  class="btnicontext modal-primary"
                  disabled={retrying}
                  aria-busy={retrying}
                  on:click={retryLoad}
                >
                  {$t("Button_Retry")}
                </button>
              </div>
            {:else}
            <p class="app-lock-body">{$t("Security_Locked_Body")}</p>
            <label class="app-lock-field" for={passwordId}>
              <span>{$t("Security_Password")}</span>
              <input
                id={passwordId}
                bind:this={passwordEl}
                bind:value={password}
                type="password"
                autocomplete="current-password"
                class="modal-input"
                disabled={loading}
                aria-invalid={error ? "true" : undefined}
                aria-describedby={error ? errorId : undefined}
              />
            </label>
            {#if error}
              <p id={errorId} class="app-lock-error" role="alert">{error}</p>
            {/if}
            <div class="app-lock-actions modal-inline-actions settingsCol inputAndButton">
              <span class="modal-actions-spacer"></span>
              <!-- type="button" with an explicit handler: a submit button only
                   acts through native form submission, which the navigation
                   guard cancels, leaving the button dead to the mouse. -->
              <button type="button" class="btnicontext modal-primary" disabled={loading} on:click={submit}>
                {$t("Security_Unlock")}
              </button>
            </div>
            {/if}
          </div>
        </div>
      </div>
    </form>
  </div>
{/if}

<style lang="scss">
  .app-lock-overlay {
    position: absolute;
    inset: 0;
    /* Above modal (50), search (20050), toast (1000) and context menu
       (999999): the lock is the topmost surface in the app. */
    z-index: 2000000;
    display: grid;
    place-items: center;
    padding: 1rem;
    box-sizing: border-box;
    background: var(--modal-scrim, var(--backdrop-scrim-55));
  }

  .app-lock-panel {
    width: min(420px, calc(100vw - 2rem));
    max-height: min(75vh, calc(100vh - 2rem));
    display: flex;
    flex-direction: column;
    padding: 0;
    border: var(--border-bar-size, 1px) solid var(--border-bar-bg);
    background: var(--modal-bg, var(--mainContentBackground, var(--program-bg)));
    box-shadow: 0 12px 40px var(--shadow-color-45);
    overflow: hidden;
  }

  .app-lock-panel-inner {
    display: flex;
    flex-direction: column;
    min-height: 0;
  }

  .app-lock-headerbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    height: 32px;
    min-height: 32px;
    background: var(--modal-header-bg, var(--border-bar-bg));
    color: var(--modal-header-fg, var(--whiteSecondary));
    user-select: none;
  }

  .app-lock-title-left,
  .app-lock-title-right {
    display: flex;
    align-items: center;
    height: 100%;
    width: 46px;
  }

  .app-lock-headerbar .header_icon {
    height: 10px;
    margin: 0 12px;
    display: block;
    fill: var(--modal-header-fg, var(--whiteSecondary));
    color: var(--modal-header-fg, var(--whiteSecondary));
  }

  .app-lock-title-drag {
    flex: 1;
    font-family: "Segoe UI", sans-serif;
    font-size: 12px;
    font-weight: 500;
    text-align: center;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding: 0 8px;
  }

  .app-lock-scroll {
    min-height: 0;
    overflow: auto;
    padding: 1.25rem 1.5rem;
  }

  .app-lock-body {
    margin: 0 0 0.85rem;
    color: var(--white, #fff);
    line-height: 1.45;
  }

  .app-lock-field {
    display: grid;
    gap: 0.35rem;
    margin-bottom: 0.75rem;
  }

  .app-lock-error {
    color: var(--danger, #ff6b6b) !important;
    margin: 0;
  }

  .app-lock-actions {
    margin-top: 0.35rem;
  }
</style>
