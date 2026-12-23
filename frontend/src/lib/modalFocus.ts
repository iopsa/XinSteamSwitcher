type FocusTrapOptions = {
  enabled?: boolean;
  initialFocus?: () => HTMLElement | null | undefined;
  onEscape?: () => void;
};

const FOCUSABLE_SELECTOR = [
  "a[href]",
  "button:not([disabled])",
  "input:not([disabled])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  "[tabindex]:not([tabindex='-1'])",
].join(", ");

function isFocusable(element: HTMLElement): boolean {
  if (element.hidden) return false;
  if (element.getAttribute("aria-hidden") === "true") return false;
  return element.getClientRects().length > 0;
}

function getFocusableElements(node: HTMLElement): HTMLElement[] {
  return Array.from(node.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter(isFocusable);
}

function restoreFocus(target: HTMLElement | null): void {
  if (!target || !target.isConnected) return;
  // Another trap is live (a stacked dialog revealed, or a new one opened in
  // the same tick): it owns focus now, and restoring would pull focus out
  // of it to a control behind the modal.
  if (trapStack.length > 0) return;
  if ("disabled" in target && target.disabled) return;
  // Hidden since the trap opened (panel switched, row filtered out): handing
  // focus back there leaves Space/Enter activating an invisible control.
  if (target.closest("[hidden], [aria-hidden='true']")) return;
  if (target.getClientRects().length === 0) return;
  requestAnimationFrame(() => {
    target.focus({ preventScroll: true });
  });
}

/** Resolved inside the frame so a body rendered after the action mounts still wins. */
function focusInitialElement(
  node: HTMLElement,
  options: FocusTrapOptions,
  isAlive: () => boolean,
): void {
  requestAnimationFrame(() => {
    if (!isAlive() || !node.isConnected) return;
    const target = options.initialFocus?.() ?? getFocusableElements(node)[0] ?? node;
    target.focus({ preventScroll: true });
  });
}

/**
 * Live traps, innermost last. Only the top one answers keys: an app-lock
 * overlay over a modal (or a stacked dialog) must not fight the trap below
 * it for Tab and Escape.
 */
const trapStack: object[] = [];

export function modalFocus(node: HTMLElement, initialOptions: FocusTrapOptions = {}) {
  let options = initialOptions;
  const trapToken = {};
  const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;

  if (!node.hasAttribute("tabindex")) {
    node.tabIndex = -1;
  }

  function handleKeydown(event: KeyboardEvent): void {
    if (options.enabled === false) return;
    if (trapStack[trapStack.length - 1] !== trapToken) return;

    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      options.onEscape?.();
      return;
    }

    if (event.key !== "Tab") return;

    const focusable = getFocusableElements(node);
    if (focusable.length === 0) {
      event.preventDefault();
      node.focus({ preventScroll: true });
      return;
    }

    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    const active = document.activeElement instanceof HTMLElement ? document.activeElement : null;

    if (!active || !node.contains(active) || active === node) {
      event.preventDefault();
      (event.shiftKey ? last : first).focus({ preventScroll: true });
      return;
    }

    if (event.shiftKey && active === first) {
      event.preventDefault();
      last.focus({ preventScroll: true });
      return;
    }

    if (!event.shiftKey && active === last) {
      event.preventDefault();
      first.focus({ preventScroll: true });
    }
  }

  // On the document, not the node: focus can legitimately sit outside the
  // dialog for a moment (a toast's close button, the browser chrome handing
  // focus back to <body>), and Tab/Escape from there used to escape the trap
  // entirely. Bubble phase, so capture-phase owners inside the dialog - an
  // open dropdown, a context menu - still get to claim Escape first by
  // stopping propagation.
  document.addEventListener("keydown", handleKeydown);

  let alive = true;
  if (options.enabled !== false) {
    trapStack.push(trapToken);
    focusInitialElement(node, options, () => alive);
  }

  return {
    update(nextOptions: FocusTrapOptions = {}) {
      const wasEnabled = options.enabled !== false;
      options = nextOptions;
      if (!wasEnabled && options.enabled !== false) {
        trapStack.push(trapToken);
        focusInitialElement(node, options, () => alive);
      } else if (wasEnabled && options.enabled === false) {
        const idx = trapStack.indexOf(trapToken);
        if (idx >= 0) trapStack.splice(idx, 1);
      }
    },
    destroy() {
      alive = false;
      document.removeEventListener("keydown", handleKeydown);
      const idx = trapStack.indexOf(trapToken);
      if (idx >= 0) trapStack.splice(idx, 1);
      restoreFocus(previousFocus);
    },
  };
}
