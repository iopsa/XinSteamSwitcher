<script lang="ts">
  import { onMount } from 'svelte'
  import { fly } from 'svelte/transition'
  import { flip } from 'svelte/animate'
  import { DUR, EASE, flipMotion } from '../lib/animation'
  import { dismissToastById, markToastsReady, toastStore } from '../stores/toast'
  import { installToastBridge } from '../lib/toastBridge'
  import { activeModal } from '../stores/modal'
  import { t as translate } from '../stores/i18n'
  import { controllerSpatialNavigation } from '../lib/actions/controllerSpatialNavigation'
  import ToastTypeIcon from './ToastTypeIcon.svelte'
  import "../styles/toast.scss";

  // Backend payloads may carry `i18n:` tokens and can arrive before i18n has
  // loaded (the bridge registers at boot), so translation happens here, at
  // render time, not when the toast was pushed.
  function renderText(value: string): string {
    if (!value.startsWith('i18n:')) return value
    return $translate(value.slice(5))
  }

  onMount(() => {
    // main.ts installs the bridge before boot; this is the fallback for any
    // mount path that did not, and releasing the startup hold is what lets
    // queued startup toasts show with their full duration.
    installToastBridge()
    markToastsReady()
  })

  // Dismissing the toast whose close button has focus would drop focus to
  // <body> (outside a modal trap, if one is open); move it to the next
  // toast's close button when there is one.
  function onClose(id: string, event: MouseEvent): void {
    const button = event.currentTarget as HTMLButtonElement;
    const hadFocus = document.activeElement === button;
    const root = button.closest('.toast-root');
    dismissToastById(id);
    if (hadFocus) {
      requestAnimationFrame(() => {
        root?.querySelector<HTMLButtonElement>('.toast__close')?.focus();
      });
    }
  }

  function typeClass(type: string): string {
    const t = type.toLowerCase()
    if (t === 'success' || t === 'warning' || t === 'error' || t === 'info') {
      return `toast--${t}`
    }
    return 'toast--info'
  }
</script>

<!-- Type icons: edit `ToastTypeIcon.svelte` (per-type {#if} branches + HTML comment there). -->
<!-- While a modal is open the banner drops to the bottom-left corner: at
     the top it would cover the modal header and its close button, and at
     the bottom centre it would cover the modal's action row. -->
<div
  class="toast-root"
  class:toast-root--modal-open={$activeModal !== null}
>
  <div class="toast-stack" use:controllerSpatialNavigation>
    {#each $toastStore as t (t.id)}
      <div
        class="toast {typeClass(t.type)}"
        data-toast-id={t.id}
        in:fly={{
          y: -14,
          duration: DUR.slow,
          opacity: 0,
          easing: EASE.default,
        }}
        out:fly={{
          y: -14,
          duration: DUR.normal,
          opacity: 0,
          easing: EASE.default,
        }}
        animate:flip={flipMotion()}
        role={t.type.toLowerCase() === 'error' ? 'alert' : 'status'}
      >
        {#if t.count > 1}
          <span class="toast__count" aria-label={$translate("Aria_RepeatedTimes", { count: t.count })}>{t.count}</span>
        {/if}
        <button
          type="button"
          class="toast__close"
          aria-label={$translate("Aria_DismissNotification")}
          on:click|stopPropagation={(e) => onClose(t.id, e)}
        >
          <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
            <path
              fill="currentColor"
              d="M19 6.41L17.59 5 12 10.59 6.41 5 5 6.41 10.59 12 5 17.59 6.41 19 12 13.41 17.59 19 19 17.59 13.41 12z"
            />
          </svg>
        </button>
        <div class="toast__row">
          <div class="toast__icon" aria-hidden="true">
            <ToastTypeIcon type={t.type} />
          </div>
          <div class="toast__text">
            {#if t.title}
              <div class="toast__title">{renderText(t.title)}</div>
            {/if}
            <div class="toast__message">{renderText(t.message)}</div>
          </div>
        </div>
      </div>
    {/each}
  </div>
</div>
