// @vitest-environment jsdom
/**
 * Component/interaction regressions from audit 6 (frontend): the boot
 * security gate fails closed with a retry, Escape has exactly one owner
 * (search vs selection, lock vs navigation), Tab dismisses the context
 * menu, the security progress overlay traps focus, a drag survives
 * mouseleave and a missing Element.scrollBy, and About/empty are
 * screen-reader honest.
 */
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";
import { get } from "svelte/store";
import AppLockOverlay from "./AppLockOverlay.svelte";
import ContextMenu from "./ContextMenu.svelte";
import DragHarness from "./__test__/DragHarness.svelte";
import EmptyAccountsState from "./EmptyAccountsState.svelte";
import SearchOverlay from "./SearchOverlay.svelte";
import SecurityProgressOverlay from "./SecurityProgressOverlay.svelte";
import SettingsSearch from "./settings/SettingsSearch.svelte";
import HelpAboutModalBody from "./modals/HelpAboutModalBody.svelte";
import { initI18n } from "../stores/i18n";
import { closeContextMenu, contextMenu, openContextMenu } from "../stores/contextMenu";
import {
  securityProgressMessage,
  securityStatus,
  securityStatusLoadFailed,
  securityStatusLoaded,
} from "../stores/security";
import {
  closeSearchOverlay,
  openSearchOverlay,
  searchOverlayCtrl,
  searchOverlayPendingAppend,
} from "../stores/searchOverlay";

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

function keydown(el: Element, key: string, init: KeyboardEventInit = {}): KeyboardEvent {
  const ev = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...init });
  el.dispatchEvent(ev);
  return ev;
}

function setSecurity(loaded: boolean, appLocked: boolean, loadFailed = false): void {
  securityStatus.update((s) => ({ ...s, appLocked }) as never);
  securityStatusLoaded.set(loaded);
  securityStatusLoadFailed.set(loadFailed);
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
  setSecurity(true, false);
});

afterEach(async () => {
  closeContextMenu();
  closeSearchOverlay();
  securityProgressMessage.set("");
  setSecurity(true, false);
  for (const app of mounted.splice(0)) await unmount(app);
  document.body.innerHTML = "";
  vi.restoreAllMocks();
});

describe("boot security gate fails closed", () => {
  it("covers the app while the status is still loading", async () => {
    setSecurity(false, false);
    const { target } = mountInto(AppLockOverlay as never);
    await settle();
    expect(target.querySelector(".app-lock-overlay")).not.toBeNull();
    expect(target.textContent).toContain("Checking app lock");
    // No password form and no way through until the status is known.
    expect(target.querySelector("input[type='password']")).toBeNull();
  });

  it("stays up with a retry when the status load failed", async () => {
    setSecurity(false, false, true);
    const { target } = mountInto(AppLockOverlay as never);
    await settle();
    expect(target.querySelector(".app-lock-overlay")).not.toBeNull();
    expect(target.textContent).toContain("Could not check app lock");
    const retry = [...target.querySelectorAll("button")].find((b) =>
      b.textContent?.includes("Try again"),
    );
    expect(retry).toBeTruthy();
  });

  it("opens once loaded and unlocked", async () => {
    setSecurity(true, false);
    const { target } = mountInto(AppLockOverlay as never);
    await settle();
    expect(target.querySelector(".app-lock-overlay")).toBeNull();
  });
});

describe("Escape ownership", () => {
  it("search Escape is claimed and does not reach the page behind it", async () => {
    let closed = false;
    const { target } = mountInto(SearchOverlay as never, {
      open: true,
      syncNonce: 1,
      primaryRows: [{ key: "a:1", title: "Alpha", badge: "Account" }],
    }, {
      close: () => { closed = true; },
    });
    await settle();
    const pageKeydown = vi.fn();
    window.addEventListener("keydown", pageKeydown);
    try {
      const input = target.querySelector("input")!;
      keydown(input, "Escape");
      await settle();
      expect(closed).toBe(true);
      // The selection-clearing page handler must not see the same Escape.
      expect(pageKeydown).not.toHaveBeenCalled();
    } finally {
      window.removeEventListener("keydown", pageKeydown);
    }
  });

  it("closing search drops a queued append character", () => {
    openSearchOverlay("a");
    searchOverlayPendingAppend.set("x");
    closeSearchOverlay();
    expect(get(searchOverlayCtrl).open).toBe(false);
    expect(get(searchOverlayPendingAppend)).toBeNull();
    openSearchOverlay("b");
    expect(get(searchOverlayPendingAppend)).toBeNull();
    closeSearchOverlay();
  });

  it("settings search Escape does not navigate under the app lock", async () => {
    setSecurity(true, true);
    let escaped = false;
    const { target } = mountInto(SettingsSearch as never, { value: "" }, {
      escape: () => { escaped = true; },
    });
    await settle();
    const input = target.querySelector("input")!;
    input.focus();
    keydown(input, "Escape");
    await settle();
    expect(escaped).toBe(false);
  });
});

describe("context menu Tab", () => {
  it("Tab dismisses the menu instead of walking focus out of it", async () => {
    mountInto(ContextMenu as never);
    openContextMenu(10, 10, [
      { label: "One", action: () => {} },
      { label: "Two", action: () => {} },
    ]);
    await settle();
    expect(get(contextMenu)).not.toBeNull();
    const ev = keydown(document.body, "Tab");
    await settle();
    expect(ev.defaultPrevented).toBe(true);
    expect(get(contextMenu)).toBeNull();
  });
});

describe("security progress overlay", () => {
  it("is a modal dialog that traps Tab and claims Escape", async () => {
    securityProgressMessage.set("Security_Progress_Encrypt");
    const { target } = mountInto(SecurityProgressOverlay as never);
    await settle();
    const panel = target.querySelector<HTMLElement>(".security-progress-panel")!;
    expect(panel).not.toBeNull();
    expect(panel.getAttribute("role")).toBe("dialog");
    expect(panel.getAttribute("aria-modal")).toBe("true");
    const tab = keydown(document.body, "Tab");
    await settle();
    expect(tab.defaultPrevented).toBe(true);
    expect(document.activeElement).toBe(panel);
    const esc = keydown(document.body, "Escape");
    expect(esc.defaultPrevented).toBe(true);
  });
});

describe("drag mouseleave and scrollBy gate", () => {
  it("mouseleave does not cancel the drag and autoscroll needs no scrollBy", async () => {
    // jsdom has no Element.scrollBy: the autoscroll rAF used to throw an
    // unhandled error and fail the whole suite despite green tests.
    expect(typeof Element.prototype.scrollBy).not.toBe("function");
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
    // Pointer crosses the window edge mid-drag: not a release.
    document.dispatchEvent(new MouseEvent("mouseleave", { bubbles: false }));
    // Let several autoscroll frames run at the edge (rect is 0-sized in
    // jsdom, so the delta is non-zero and scrollBy would be called).
    await new Promise((r) => setTimeout(r, 80));
    await settle();
    expect(document.body.dataset.dragging).toBe("true");
    window.dispatchEvent(pointer("pointerup", 60, 10, 0));
    await settle();
    expect(document.body.dataset.dragging).toBeUndefined();
    void reorders;
  });
});

describe("About and empty state a11y", () => {
  it("About logo is decorative and the version is announced politely", async () => {
    const { target } = mountInto(HelpAboutModalBody as never);
    await settle();
    const img = target.querySelector("img")!;
    expect(img.getAttribute("alt")).toBe("");
    const version = target.querySelector(".about-info__version")!;
    expect(version.getAttribute("aria-live")).toBe("polite");
    expect(version.textContent).toContain("App Version");
  });

  it("empty state announces itself and the button label has no plus", async () => {
    const { target } = mountInto(EmptyAccountsState as never, { onAdd: () => {} });
    await settle();
    expect(target.querySelector("[role='status']")?.textContent).toContain(
      "No account detected",
    );
    const button = target.querySelector("button")!;
    expect(button.getAttribute("aria-label")).toBe("Add New Account");
  });
});
