<script lang="ts">
  import { onMount } from "svelte";
  import { t } from "../../stores/i18n";
  import * as PlatformService from "../../../bindings/XinSteamSwitcher/internal/platform/platformservice.js";

  // Swap this single asset path when the final XSS logo is chosen.
  const APP_LOGO_SRC = "img/XinSteamSwitcher500.webp";
  const APP_NAME = "XinSteamSwitcher";

  // The backend build config is the single source for the version; no
  // hardcoded fallback here to go stale on the next release.
  let currentVersion = "";

  onMount(() => {
    void PlatformService.GetAppVersion()
      .then((v) => {
        currentVersion = (v || "").replace(/^v/i, "");
      })
      .catch(() => {
        currentVersion = "";
      });
  });
</script>

<div class="about-info">
  <!-- Decorative: the name right below it is the accessible label. -->
  <img class="about-info__logo" src={APP_LOGO_SRC} draggable="false" alt="" aria-hidden="true" />
  <h2 class="about-info__name">{APP_NAME}</h2>
  <p class="about-info__version" aria-live="polite">
    {$t("About_AppVersion", {
      version: currentVersion ? `v${currentVersion}` : $t("About_VersionUnknown"),
    })}
  </p>
  <p class="about-info__attribution">{$t("About_License")}</p>
</div>

<style lang="scss">
  /* The About card is fixed-size (see ModalShell); everything inside scales
     proportionally with the card width via container query units, so the logo
     and name always fit the card — including when a small window shrinks it. */
  .about-info {
    container-type: inline-size;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    text-align: center;
    height: 100%;
    box-sizing: border-box;
    padding: 1rem;
    overflow-y: auto;
    color: inherit;
  }

  .about-info__logo {
    display: block;
    /* 95px is 28% of the 340px card; cqw keeps it proportional when a
       smaller window shrinks the card (the container is narrower than the
       card by the modal/about padding). */
    width: min(95px, 36.5cqw);
    height: auto;
    aspect-ratio: 1;
    object-fit: contain;
    border-radius: 8px;
    user-select: none;
  }

  .about-info__name {
    margin: 1rem 0 0;
    font-size: clamp(1.1rem, 10.8cqw, 1.75rem);
    font-weight: 700;
    line-height: 1.1;
    overflow-wrap: anywhere;
  }

  .about-info__version {
    margin: 0.5rem 0 0;
    font-size: clamp(0.9rem, 4.5cqw, 1.15rem);
    color: var(--text-body-muted, inherit);
    opacity: 0.85;
    overflow-wrap: anywhere;
  }

  .about-info__attribution {
    margin: 1.75rem 0 0;
    font-size: 0.75rem;
    color: var(--text-body-muted, inherit);
    opacity: 0.65;
  }
</style>
