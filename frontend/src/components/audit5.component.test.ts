// @vitest-environment jsdom
/**
 * Component/interaction regressions from audit 5 (frontend): Escape must
 * reach modal/search when no context menu is open, the app lock must cover
 * and inert a modal under it, confirm focus starts on the safe answer,
 * settings search must not steal keys from other controls, a pending sort
 * must not overwrite a manual order, and a drag released outside the
 * window must cancel instead of committing later.
 */
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";
import { get } from "svelte/store";
import ContextMenu from "./ContextMenu.svelte";
import AppModal from "./AppModal.svelte";
import AppLockOverlay from "./AppLockOverlay.svelte";
import SearchOverlay from "./SearchOverlay.svelte";
import SettingsSearch from "./settings/SettingsSearch.svelte";
import DragHarness from "./__test__/DragHarness.svelte";
import { initI18n } from "../stores/i18n";
import { activeModal, cancelActiveModal, openConfirm } from "../stores/modal";
import { closeContextMenu, contextMenu, openContextMenu } from "../stores/contextMenu";
import { securityStatus, securityStatusLoaded } from "../stores/security";
import {
  createPlatformSortConsumer,
  platformListSort,
  triggerPlatformSort,
} from "../stores/platformListSort";

const mounted: ReturnType<typeof mount>[] = [];

function mountInto(
  component: never,
  props: Record<string, unknown> = {},
  events: Record<string, (e: never) => void> = {},
) {
  const target = document.createElement("div");
  document.body.appendChild(target);
  const app = mount(component, { target, props, events } as never);
  mounted.push(app);
  return { app, target };
}

async function settle(): Promise<void> {
  flushSync();
  await Promise.resolve();
  flushSync();
  await new Promise((r) => setTimeout(r, 0));
  flushSync();
}

function keydown(el: Element, key: string): KeyboardEvent {
  const ev = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true });
  el.dispatchEvent(ev);
  return ev;
}

beforeAll(async () => {
  globalThis.ResizeObserver = class {
    observe(): void {}
    unobserve(): void {}
    disconnect(): void {}
  } as never;
  Element.prototype.scrollIntoView = () => {};
  Element.prototype.getAnimations = () => [];
  Element.prototype.animate = (() => {
    const animation: Record<string, unknown> = {
      onfinish: null,
      oncancel: null,
      currentTime: 0,
      playState: "finished",
      cancel: () => {},
      finish: () => {},
      play: () => {},
      pause: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
    };
    setTimeout(() => {
      (animation.onfinish as (() => void) | null)?.();
    }, 0);
    return animation;
  }) as never;
  if (!window.matchMedia) {
    window.matchMedia = ((query: string) => ({
      matches: false,
      media: query,
      addEventListener: () => {},
      removeEventListener: () => {},
    })) as never;
  }
  await initI18n();
});

beforeEach(() => {
  securityStatusLoaded.set(true);
  securityStatus.update((s) => ({ ...s, appLocked: false }) as never);
});

afterEach(async () => {
  while (get(activeModal)) cancelActiveModal();
  closeContextMenu();
  // Loaded + unlocked is the post-boot state these tests run in; the
  // not-yet-loaded gate (audit 6) would suppress modals/search entirely.
  securityStatusLoaded.set(true);
  securityStatus.update((s) => ({ ...s, appLocked: false }) as never);
  for (const app of mounted.splice(0)) await unmount(app);
  document.body.innerHTML = "";
  platformListSort.set(null);
  vi.restoreAllMocks();
});

describe("Escape with ContextMenu mounted but closed", () => {
  it("closes the modal instead of being swallowed", async () => {
    mountInto(ContextMenu as never);
    const { target } = mountInto(AppModal as never);
    const answer = openConfirm({
      title: "Delete account?",
      body: "<p>Sure?</p>",
      style: "okcancel",
      positiveLabel: "Delete",
      negativeLabel: "Cancel",
    });
    await settle();
    expect(get(activeModal)).not.toBeNull();
    expect(get(contextMenu)).toBeNull();
    keydown(document.body, "Escape");
    await settle();
    expect(get(activeModal)).toBeNull();
    await expect(answer).resolves.toBe(false);
    void target;
  });

  it("closes search instead of being swallowed", async () => {
    mountInto(ContextMenu as never);
    let closed = false;
    const { target } = mountInto(SearchOverlay as never, {
      open: true,
      syncNonce: 1,
      primaryRows: [{ key: "a:1", title: "Alpha", badge: "Account" }],
    }, {
      close: () => { closed = true; },
    });
    await settle();
    const input = target.querySelector("input")!;
    keydown(input, "Escape");
    await settle();
    expect(closed).toBe(true);
  });

  it("still claims Escape while the menu is open, modal stays", async () => {
    mountInto(ContextMenu as never);
    mountInto(AppModal as never);
    const answer = openConfirm({ title: "Sure?", style: "okcancel" });
    await settle();
    openContextMenu(10, 10, [{ label: "Item", action: () => {} }]);
    await settle();
    expect(get(contextMenu)).not.toBeNull();
    keydown(document.body, "Escape");
    await settle();
    expect(get(contextMenu)).toBeNull();
    expect(get(activeModal)).not.toBeNull();
    keydown(document.body, "Escape");
    await settle();
    await expect(answer).resolves.toBe(false);
  });
});

describe("app lock over modal", () => {
  it("hides/inerts the modal and renders the lock after it", async () => {
    const modalMount = mountInto(AppModal as never);
    const lockMount = mountInto(AppLockOverlay as never);
    const answer = openConfirm({
      title: "Delete account?",
      style: "okcancel",
      positiveLabel: "Delete",
      negativeLabel: "Cancel",
    });
    await settle();
    expect(modalMount.target.querySelector(".modalBG")).not.toBeNull();

    securityStatus.update((s) => ({ ...s, appLocked: true }) as never);
    securityStatusLoaded.set(true);
    await settle();

    const backdrop = modalMount.target.querySelector(".modalBG")!;
    expect(backdrop.hasAttribute("hidden")).toBe(true);
    expect(backdrop.getAttribute("aria-hidden")).toBe("true");
    expect(lockMount.target.querySelector(".app-lock-overlay")).not.toBeNull();
    // Escape under the lock must not dismiss the hidden modal.
    keydown(document.body, "Escape");
    await settle();
    expect(get(activeModal)).not.toBeNull();

    // Unlocking reveals the same modal, still answerable.
    securityStatus.update((s) => ({ ...s, appLocked: false }) as never);
    await settle();
    expect(modalMount.target.querySelector(".modalBG")!.hasAttribute("hidden")).toBe(false);
    keydown(document.body, "Escape");
    await settle();
    await expect(answer).resolves.toBe(false);
  });
});

describe("confirm initial focus", () => {
  it("lands on the negative (safe) button", async () => {
    const { target } = mountInto(AppModal as never);
    void openConfirm({
      title: "Delete account?",
      style: "okcancel",
      positiveLabel: "Delete",
      negativeLabel: "Cancel",
    });
    await settle();
    await new Promise((r) => requestAnimationFrame(() => r(null)));
    await settle();
    const cancel = [...target.querySelectorAll("button")].find(
      (b) => b.textContent?.trim() === "Cancel",
    )!;
    expect(cancel.hasAttribute("data-modal-autofocus")).toBe(true);
    expect(document.activeElement).toBe(cancel);
  });
});

describe("settings search key ownership", () => {
  it("does not steal Escape or typing from another control", async () => {
    let escaped = false;
    const { target } = mountInto(SettingsSearch as never, { value: "abc" }, {
      escape: () => { escaped = true; },
    });
    await settle();
    const other = document.createElement("button");
    other.textContent = "Other";
    document.body.appendChild(other);
    other.focus();
    const ev = keydown(other, "Escape");
    await settle();
    expect(escaped).toBe(false);
    expect(ev.defaultPrevented).toBe(false);
    // Typing on a focused button is the button's, not a search query.
    const typeEv = keydown(other, "x");
    await settle();
    expect(typeEv.defaultPrevented).toBe(false);
    const input = target.querySelector("input")!;
    expect(input.value).toBe("abc");
  });

  it("claims Escape when the search box itself is focused", async () => {
    const { target } = mountInto(SettingsSearch as never, { value: "abc" });
    await settle();
    const input = target.querySelector("input")!;
    input.focus();
    const ev = keydown(input, "Escape");
    await settle();
    expect(ev.defaultPrevented).toBe(true);
    expect(input.value).toBe("");
  });
});

describe("pending sort vs manual order", () => {
  it("cancelPending drops a waiting sort so setReady cannot overwrite manual order", () => {
    const applied: string[] = [];
    triggerPlatformSort("alpha_asc");
    const consumer = createPlatformSortConsumer((kind) => applied.push(kind));
    const stop = consumer.start();
    // User drags a manual order from the cached list before load finishes.
    consumer.cancelPending();
    consumer.setReady();
    expect(applied).toEqual([]);
    expect(get(platformListSort)).toBeNull();
    stop();
  });
});

describe("drag released outside the window", () => {
  it("cancels on a buttons=0 move and a later pointerup commits nothing", async () => {
    const reorders: string[][] = [];
    const { target } = mountInto(DragHarness as never, { items: ["a", "b", "c"] }, {
      reorder: (e: CustomEvent<{ items: string[] }>) => reorders.push(e.detail.items),
    });
    await settle();
    const cell = target.querySelector<HTMLElement>("[data-dnd-cell][data-dnd-name='a']")!;
    const pointer = (type: string, x: number, y: number, buttons: number) =>
      new PointerEvent(type, {
        pointerId: 1,
        pointerType: "mouse",
        button: 0,
        buttons,
        clientX: x,
        clientY: y,
        bubbles: true,
        cancelable: true,
      });
    cell.dispatchEvent(pointer("pointerdown", 10, 10, 1));
    window.dispatchEvent(pointer("pointermove", 60, 10, 1));
    await settle();
    expect(document.body.dataset.dragging).toBe("true");
    // Released outside: re-entering with no buttons held cancels the drag.
    window.dispatchEvent(pointer("pointermove", 80, 10, 0));
    await settle();
    expect(document.body.dataset.dragging).toBeUndefined();
    window.dispatchEvent(pointer("pointerup", 80, 10, 0));
    await settle();
    expect(reorders).toEqual([]);
  });
});
