<script lang="ts">
  import { t } from "../stores/i18n";
  import { DUR, fadeMotion, scaleFade } from "../lib/animation";
  import {
    securityGateClosed,
    securityProgressActive,
    securityProgressMessage,
  } from "../stores/security";
  import { modalFocus } from "../lib/modalFocus";

  const titleId = "security-progress-title";
</script>

{#if $securityProgressActive}
  <div class="security-progress-overlay" transition:fadeMotion={{ duration: DUR.fast }}>
    <div
      class="security-progress-panel"
      role="dialog"
      aria-modal="true"
      aria-labelledby={titleId}
      aria-busy="true"
      use:modalFocus={{ enabled: !$securityGateClosed }}
      in:scaleFade={{ start: 0.94, duration: DUR.normal, delay: 40 }}
      out:scaleFade={{ start: 0.97, duration: DUR.fast }}
    >
      <div class="security-progress-spinner" aria-hidden="true"></div>
      <div>
        <h2 id={titleId}>{$t("Security_Progress_Title")}</h2>
        <p role="status" aria-live="polite">{$securityProgressMessage ? $t($securityProgressMessage) : $t("Security_Progress_Working")}</p>
      </div>
    </div>
  </div>
{/if}

<style lang="scss">
  .security-progress-overlay {
    position: fixed;
    inset: 0;
    /* Above modal/search/context/toast, below the app lock (2000000):
       a security operation in flight owns the keyboard until it ends. */
    z-index: 1500000;
    display: grid;
    place-items: center;
    background: rgba(0, 0, 0, 0.62);
  }

  .security-progress-panel {
    display: flex;
    align-items: center;
    gap: 1rem;
    width: min(460px, calc(100vw - 2rem));
    padding: 1.15rem;
    border: 1px solid var(--input-number-border);
    background: var(--program-bg);
    box-shadow: 0 18px 50px rgba(0, 0, 0, 0.35);
  }

  .security-progress-panel h2 {
    margin: 0 0 0.25rem;
    font-size: 1.05rem;
  }

  .security-progress-panel p {
    margin: 0;
    color: var(--whiteSecondary);
  }

  .security-progress-spinner {
    width: 34px;
    height: 34px;
    border: 3px solid rgba(255, 255, 255, 0.22);
    border-top-color: var(--accent);
    border-radius: 50%;
    animation: security-spin 0.9s linear infinite;
    flex: 0 0 auto;
  }

  @keyframes security-spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>
