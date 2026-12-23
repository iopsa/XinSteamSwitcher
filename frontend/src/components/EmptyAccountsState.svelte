<script lang="ts">
  import { t } from "../stores/i18n";

  export let disabled = false;
  export let onAdd: () => void;
</script>

<div class="empty-accounts">
  <div class="empty-accounts__blob empty-accounts__blob--one" aria-hidden="true"></div>
  <div class="empty-accounts__blob empty-accounts__blob--two" aria-hidden="true"></div>
  <div class="empty-accounts__content">
    <div class="empty-accounts__ghosts" aria-hidden="true">
      <div class="ghost ghost--back"><span class="ghost__avatar"></span><span class="ghost__line ghost__line--wide"></span><span class="ghost__line"></span></div>
      <div class="ghost ghost--mid"><span class="ghost__avatar"></span><span class="ghost__line ghost__line--wide"></span><span class="ghost__line"></span></div>
      <div class="ghost ghost--front">
        <span class="ghost__avatar"></span><span class="ghost__line ghost__line--wide"></span><span class="ghost__line"></span>
        <span class="ghost__badge">+</span>
      </div>
    </div>
    <h2>{$t("Empty_NoAccountDetected")}</h2>
    <p>{$t("Empty_NoAccountHint")}</p>
    <button type="button" {disabled} on:click={onAdd}>+ {$t("Empty_AddNewAccount")}</button>
  </div>
</div>

<style>
  .empty-accounts {
    position: relative;
    display: grid;
    place-items: center;
    min-height: min(560px, calc(100vh - 190px));
    overflow: hidden;
    border-radius: 24px;
    isolation: isolate;
  }
  .empty-accounts__blob {
    position: absolute;
    border-radius: 50%;
    filter: blur(70px);
    z-index: -1;
    pointer-events: none;
  }
  .empty-accounts__blob--one {
    width: 460px; height: 460px;
    background: radial-gradient(circle, rgb(254 119 30 / .38), transparent 68%);
    top: -140px; left: 12%;
  }
  .empty-accounts__blob--two {
    width: 420px; height: 420px;
    background: radial-gradient(circle, rgb(255 176 66 / .28), transparent 68%);
    right: 8%; bottom: -170px;
  }
  .empty-accounts__content {
    display: flex; flex-direction: column; align-items: center;
    text-align: center; padding: 32px 24px 84px;
  }
  .empty-accounts__ghosts { position: relative; width: 220px; height: 150px; margin-bottom: 26px; }
  .ghost {
    position: absolute; inset: 18px 28px auto;
    display: flex; flex-direction: column; align-items: center; gap: 10px;
    padding: 18px 16px 20px; border-radius: 24px;
    background: color-mix(in srgb, currentColor 9%, transparent);
    border: 1px solid color-mix(in srgb, currentColor 14%, transparent);
    backdrop-filter: blur(8px);
  }
  .ghost--back { transform: rotate(-7deg) translate(-34px, 8px); opacity: .45; }
  .ghost--mid { transform: rotate(6deg) translate(34px, 6px); opacity: .65; }
  .ghost--front { transform: translateY(-4px); }
  .ghost__avatar {
    width: 52px; height: 52px; border-radius: 50%;
    background: color-mix(in srgb, currentColor 16%, transparent);
  }
  .ghost__line { width: 58%; height: 9px; border-radius: 999px; background: color-mix(in srgb, currentColor 15%, transparent); }
  .ghost__line--wide { width: 78%; }
  .ghost__badge {
    position: absolute; top: -10px; right: -10px;
    width: 30px; height: 30px; display: grid; place-items: center;
    border-radius: 50%; background: var(--accent, #fe771e); color: #111;
    font-size: 20px; font-weight: 800; line-height: 1;
  }
  h2 { margin: 0; font-size: clamp(26px, 4vw, 38px); letter-spacing: -.02em; }
  p { margin: 10px 0 24px; opacity: .72; max-width: 420px; line-height: 1.5; }
  button {
    border: 0; border-radius: 999px; padding: 13px 24px;
    background: var(--accent, #fe771e); color: #111;
    font: inherit; font-weight: 800; cursor: pointer;
    box-shadow: 0 12px 30px rgb(254 119 30 / .28);
  }
  button:hover:not(:disabled) { filter: brightness(1.06); }
  button:disabled { opacity: .55; cursor: default; }
</style>
