// @vitest-environment jsdom
/**
 * Component/interaction regressions from audit 4. These mount the real
 * components and drive them with DOM events — the bugs they guard (keyboard
 * selection snapping back, a picker promise stranded by Escape, a sort
 * replaying on remount, a confirm with no Cancel) all lived in the wiring
 * between components, stores and events, where pure-function tests passed.
 */
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";
import { get } from "svelte/store";
import SearchOverlay from "./SearchOverlay.svelte";
import AppModal from "./AppModal.svelte";
import SteamGuardRestoreModalBody from "./modals/SteamGuardRestoreModalBody.svelte";
import ReorderPointerGrid from "./ReorderPointerGrid.svelte";
import DragHarness from "./__test__/DragHarness.svelte";
import { initI18n } from "../stores/i18n";
import { securityStatus, securityStatusLoaded } from "../stores/security";
import {
  activeModal,
  cancelActiveModal,
  openAlertNoButton,
  openConfirm,
  openPrompt,
} from "../stores/modal";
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
}

function keydown(el: Element, key: string): void {
  el.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
}

beforeAll(async () => {
  // jsdom gaps the components legitimately use in the real webview.
  globalThis.ResizeObserver = class {
    observe(): void {}
    unobserve(): void {}
    disconnect(): void {}
  } as never;
  Element.prototype.scrollIntoView = () => {};
  Element.prototype.getAnimations = () => [];
  // jsdom has no WAAPI; Svelte transitions drive element.animate. A stub
  // that finishes on the next tick is enough for interaction tests.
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
  // Post-boot state: status loaded, app unlocked (audit 6 gate otherwise
  // suppresses the modal under test).
  securityStatusLoaded.set(true);
  securityStatus.update((s) => ({ ...s, appLocked: false }) as never);
});

afterEach(async () => {
  while (get(activeModal)) cancelActiveModal();
  for (const app of mounted.splice(0)) await unmount(app);
  document.body.innerHTML = "";
  platformListSort.set(null);
  vi.restoreAllMocks();
});

describe("SearchOverlay keyboard navigation", () => {
  it("ArrowDown moves the highlight and Enter picks the moved-to row", async () => {
    const picks: string[] = [];
    const { target } = mountInto(SearchOverlay as never, {
      open: true,
      syncNonce: 1,
      primaryRows: [
        { key: "a:1", title: "Alpha", badge: "Account" },
        { key: "a:2", title: "Beta", badge: "Account" },
        { key: "a:3", title: "Gamma", badge: "Account" },
      ],
    }, {
      pick: (e: CustomEvent<{ key: string }>) => picks.push(e.detail.key),
    });
    await settle();
    const input = target.querySelector("input")!;
    const selected = () =>
      target.querySelector('[aria-selected="true"]')?.textContent?.trim();

    expect(selected()).toContain("Alpha");
    keydown(input, "ArrowDown");
    await settle();
    // The snap-back bug: the highlight returned to Alpha here.
    expect(selected()).toContain("Beta");
    expect(input.getAttribute("aria-activedescendant")).toBe("searchOverlay_option_1");

    keydown(input, "ArrowDown");
    await settle();
    expect(selected()).toContain("Gamma");

    keydown(input, "ArrowUp");
    await settle();
    expect(selected()).toContain("Beta");

    keydown(input, "Enter");
    await settle();
    expect(picks).toEqual(["a:2"]);
  });
});

describe("restore-merge picker dismissal", () => {
  const accounts = [
    { steamId64: "76561198000000001", accountName: "alpha", exists: false },
    { steamId64: "76561198000000002", accountName: "beta", exists: true },
  ];

  /** The exact wiring runRestoreMerge uses. */
  function openPicker(): Promise<string[] | null> {
    return new Promise<string[] | null>((resolve) => {
      void openAlertNoButton({
        title: "Choose accounts",
        bodyComponent: SteamGuardRestoreModalBody,
        bodyProps: { accounts, onDone: resolve },
        onDismiss: () => resolve(null),
      });
    });
  }

  it.each([
    ["Escape", async (target: HTMLElement) => {
      keydown(document.body, "Escape");
      await settle();
      void target;
    }],
    ["close X", async (target: HTMLElement) => {
      target.querySelector<HTMLButtonElement>(".win-btn-close")!.click();
      await settle();
    }],
    ["backdrop", async (target: HTMLElement) => {
      const backdrop = target.querySelector(".modalBG")!;
      backdrop.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
      await settle();
    }],
    ["Cancel button", async (target: HTMLElement) => {
      const cancel = [...target.querySelectorAll("button")].find((b) =>
        b.textContent?.includes("Cancel"),
      )!;
      cancel.click();
      await settle();
    }],
  ])("%s settles the picker promise as a cancel", async (_name, dismiss) => {
    const { target } = mountInto(AppModal as never);
    const picked = openPicker();
    await settle();
    expect(get(activeModal)).not.toBeNull();
    await dismiss(target);
    // The hang bug: this never resolved on Escape/X/backdrop, so the
    // restore stage was never discarded and the Guard button stayed locked.
    await expect(picked).resolves.toBeNull();
    expect(get(activeModal)).toBeNull();
  });

  it("Restore button still resolves the chosen accounts", async () => {
    const { target } = mountInto(AppModal as never);
    const picked = openPicker();
    await settle();
    const restore = [...target.querySelectorAll("button")].find((b) =>
      b.textContent?.includes("Restore"),
    )!;
    restore.click();
    await settle();
    // Only the new account is ticked by default.
    await expect(picked).resolves.toEqual(["76561198000000001"]);
    expect(get(activeModal)).toBeNull();
  });
});

describe("confirm okcancel", () => {
  it("renders a Cancel button that resolves false", async () => {
    const { target } = mountInto(AppModal as never);
    const answer = openConfirm({
      title: "Partial merge",
      body: "<p>Some accounts failed.</p>",
      style: "okcancel",
      positiveLabel: "Retry",
      negativeLabel: "Cancel",
    });
    await settle();
    const labels = [...target.querySelectorAll("button")].map((b) => b.textContent?.trim());
    expect(labels).toContain("Retry");
    expect(labels).toContain("Cancel");
    [...target.querySelectorAll("button")]
      .find((b) => b.textContent?.trim() === "Cancel")!
      .click();
    await settle();
    await expect(answer).resolves.toBe(false);
  });

  it("defaults the negative label to Cancel for okcancel", async () => {
    const { target } = mountInto(AppModal as never);
    const answer = openConfirm({ title: "Sure?", style: "okcancel" });
    await settle();
    const cancel = [...target.querySelectorAll("button")].find(
      (b) => b.textContent?.trim() === "Cancel",
    );
    expect(cancel).toBeDefined();
    cancel!.click();
    await settle();
    await expect(answer).resolves.toBe(false);
  });
});

describe("platform sort queue across remounts", () => {
  it("applies once after load and never replays over a manual order", () => {
    let order = ["beta", "alpha", "gamma"];
    const applied: string[] = [];
    const apply = (kind: string) => {
      applied.push(kind);
      order = [...order].sort();
    };

    // Picked in Settings while the list is unmounted.
    triggerPlatformSort("alpha_asc");

    // First mount: still loading, so the sort waits instead of vanishing.
    const first = createPlatformSortConsumer(apply);
    const stopFirst = first.start();
    expect(applied).toEqual([]);
    first.setReady();
    expect(applied).toEqual(["alpha_asc"]);
    expect(order).toEqual(["alpha", "beta", "gamma"]);
    expect(get(platformListSort)).toBeNull();
    stopFirst();

    // The user drags a manual order, then the list remounts: no replay.
    order = ["gamma", "alpha", "beta"];
    const second = createPlatformSortConsumer(apply);
    const stopSecond = second.start();
    second.setReady();
    expect(applied).toEqual(["alpha_asc"]);
    expect(order).toEqual(["gamma", "alpha", "beta"]);
    stopSecond();
  });

  it("a sort triggered while mounted and ready applies immediately, once", () => {
    const applied: string[] = [];
    const consumer = createPlatformSortConsumer((kind) => applied.push(kind));
    const stop = consumer.start();
    consumer.setReady();
    triggerPlatformSort("alpha_desc");
    expect(applied).toEqual(["alpha_desc"]);
    expect(get(platformListSort)).toBeNull();
    stop();
  });
});

describe("prompt modal", () => {
  it("IME Enter does not submit and Cancel resolves null", async () => {
    const { target } = mountInto(AppModal as never);
    let settled = false;
    const answer = openPrompt({
      title: "Password",
      inputType: "password",
      positiveLabel: "Continue",
      negativeLabel: "Cancel",
    }).then((v) => {
      settled = true;
      return v;
    });
    await settle();
    const input = target.querySelector<HTMLInputElement>('input[type="password"]')!;
    input.value = "secret";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    input.dispatchEvent(
      new KeyboardEvent("keydown", { key: "Enter", isComposing: true, bubbles: true }),
    );
    await settle();
    expect(settled).toBe(false);
    expect(get(activeModal)).not.toBeNull();

    [...target.querySelectorAll("button")]
      .find((b) => b.textContent?.trim() === "Cancel")!
      .click();
    await settle();
    await expect(answer).resolves.toBeNull();
  });
});

describe("reorder drag grid", () => {
  function pointer(type: string, x: number, y: number): Event {
    const e = new MouseEvent(type, { bubbles: true, button: 0, clientX: x, clientY: y });
    Object.assign(e, { pointerId: 1, pointerType: "mouse" });
    return e;
  }

  it("window blur cancels a running drag instead of wedging it", async () => {
    const { target } = mountInto(ReorderPointerGrid as never, {
      items: ["a", "b", "c"],
    });
    await settle();
    const cell = target.querySelector('[data-dnd-name="a"]')!;
    cell.dispatchEvent(pointer("pointerdown", 10, 10));
    window.dispatchEvent(pointer("pointermove", 60, 10));
    await settle();
    expect(target.querySelector(".reorder-pointer-grid__ghost")).not.toBeNull();
    expect(document.body.dataset.dragging).toBe("true");

    window.dispatchEvent(new Event("blur"));
    await settle();
    expect(target.querySelector(".reorder-pointer-grid__ghost")).toBeNull();
    expect(document.body.dataset.dragging).toBeUndefined();
    expect(document.body.style.userSelect).toBe("");
  });

  it("drop moves the dragged identity after the list reorders mid-drag", async () => {
    const reorders: string[][] = [];
    const { app, target } = mountInto(
      DragHarness as never,
      { items: ["a", "b", "c"] },
      { reorder: (e: CustomEvent<{ items: string[] }>) => reorders.push(e.detail.items) },
    );
    await settle();
    const cell = target.querySelector('[data-dnd-name="a"]')!;
    cell.dispatchEvent(pointer("pointerdown", 10, 10));
    window.dispatchEvent(pointer("pointermove", 60, 10));
    await settle();
    // A refresh reorders the list under the running drag.
    (app as { setItems: (next: string[]) => void }).setItems(["b", "c", "a"]);
    await settle();
    window.dispatchEvent(pointer("pointerup", 60, 10));
    await settle();
    // Identity: "a" (now last) drops at the gap (slot 0). The old captured
    // index would have moved "b" from slot 0 to slot 0 and committed nothing.
    expect(reorders).toEqual([["a", "b", "c"]]);
  });
});
