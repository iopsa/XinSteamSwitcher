<script lang="ts">
  import { onMount } from "svelte";
  import * as PlatformService from "../../../bindings/XinSteamSwitcher/internal/platform/platformservice.js";

  // Swap this single asset path when the final XSS logo is chosen.
  const APP_LOGO_SRC = "img/XinSteamSwitcher500.webp";
  const APP_NAME = "XinSteamSwitcher";
  const FALLBACK_VERSION = "0.1.0";

  let currentVersion = FALLBACK_VERSION;

  onMount(() => {
    void PlatformService.GetAppVersion()
      .then((v) => {
        currentVersion = (v || FALLBACK_VERSION).replace(/^v/i, "");
      })
      .catch(() => {
        currentVersion = FALLBACK_VERSION;
      });
  });
</script>

<div class="about-info">
  <img class="about-info__logo" src={APP_LOGO_SRC} draggable="false" alt="{APP_NAME} logo" />
  <h2 class="about-info__name">{APP_NAME}</h2>
  <p class="about-info__version">App Version v{currentVersion}</p>
  <p class="about-info__attribution">
    XinSteamSwitcher — licensed under the MIT License.
  </p>
</div>

<style lang="scss">
  .about-info {
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    padding: clamp(1rem, 4vw, 2.5rem) 1rem;
    color: inherit;
  }

  .about-info__logo {
    display: block;
    width: min(220px, 60vw);
    height: auto;
    aspect-ratio: 1;
    object-fit: contain;
    border-radius: 8px;
    user-select: none;
  }

  .about-info__name {
    margin: clamp(1rem, 3vw, 1.75rem) 0 0;
    font-size: clamp(1.75rem, 6vw, 3rem);
    font-weight: 700;
    line-height: 1.1;
    overflow-wrap: anywhere;
  }

  .about-info__version {
    margin: 0.5rem 0 0;
    font-size: clamp(1rem, 3vw, 1.25rem);
    color: var(--text-body-muted, inherit);
    opacity: 0.85;
  }

  .about-info__attribution {
    margin: clamp(1.5rem, 5vw, 3rem) 0 0;
    font-size: 0.75rem;
    color: var(--text-body-muted, inherit);
    opacity: 0.65;
  }
</style>
