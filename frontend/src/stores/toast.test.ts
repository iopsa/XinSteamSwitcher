import { get } from "svelte/store";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  dismissToastById,
  holdToastsUntilReady,
  markToastsReady,
  MAX_PENDING_TOASTS,
  MAX_VISIBLE_TOASTS,
  pushToast,
  setToastsHeldForLock,
  toastStore,
} from "./toast";

function visibleMessages(): string[] {
  return get(toastStore).map((t) => t.message);
}

describe("toast stack limit", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    for (const t of [...get(toastStore)]) dismissToastById(t.id);
    vi.runAllTimers();
  });

  afterEach(() => {
    setToastsHeldForLock(false);
    vi.useRealTimers();
  });

  it("shows at most MAX_VISIBLE_TOASTS and queues the rest in order", () => {
    for (let i = 1; i <= MAX_VISIBLE_TOASTS + 2; i++) {
      pushToast({ type: "info", message: `m${i}`, duration: 60_000 });
    }
    expect(visibleMessages()).toEqual(["m1", "m2", "m3"]);
    dismissToastById(get(toastStore)[0].id);
    expect(visibleMessages()).toEqual(["m2", "m3", "m4"]);
    dismissToastById(get(toastStore)[0].id);
    expect(visibleMessages()).toEqual(["m3", "m4", "m5"]);
  });

  it("promotes queued toasts when visible ones expire", () => {
    pushToast({ type: "info", message: "short", duration: 1000 });
    for (let i = 2; i <= MAX_VISIBLE_TOASTS + 1; i++) {
      pushToast({ type: "info", message: `m${i}`, duration: 60_000 });
    }
    expect(visibleMessages()).not.toContain(`m${MAX_VISIBLE_TOASTS + 1}`);
    vi.advanceTimersByTime(1000);
    expect(visibleMessages()).toContain(`m${MAX_VISIBLE_TOASTS + 1}`);
    expect(get(toastStore)).toHaveLength(MAX_VISIBLE_TOASTS);
  });

  it("merges duplicates in the queue instead of queueing twice", () => {
    for (let i = 1; i <= MAX_VISIBLE_TOASTS; i++) {
      pushToast({ type: "info", message: `m${i}`, duration: 60_000 });
    }
    const first = pushToast({ type: "error", message: "queued", duration: 60_000 });
    const second = pushToast({ type: "error", message: "queued", duration: 60_000 });
    expect(second).toBe(first);
    dismissToastById(get(toastStore)[0].id);
    const promoted = get(toastStore).find((t) => t.message === "queued");
    expect(promoted?.count).toBe(2);
  });

  it("dismissing a queued toast removes it before promotion", () => {
    for (let i = 1; i <= MAX_VISIBLE_TOASTS; i++) {
      pushToast({ type: "info", message: `m${i}`, duration: 60_000 });
    }
    const queuedId = pushToast({ type: "info", message: "never", duration: 60_000 });
    dismissToastById(queuedId);
    dismissToastById(get(toastStore)[0].id);
    expect(visibleMessages()).not.toContain("never");
    expect(get(toastStore)).toHaveLength(MAX_VISIBLE_TOASTS - 1);
  });

  it("bounds the pending queue, evicting oldest info before errors", () => {
    for (let i = 1; i <= MAX_VISIBLE_TOASTS; i++) {
      pushToast({ type: "info", message: `v${i}`, duration: 60_000 });
    }
    pushToast({ type: "error", message: "keep-me", duration: 60_000 });
    for (let i = 1; i <= MAX_PENDING_TOASTS + 3; i++) {
      pushToast({ type: "info", message: `q${i}`, duration: 60_000 });
    }
    // Drain everything visible; the queue can hold at most the cap, and the
    // error queued first must survive the info flood behind it.
    const seen: string[] = [];
    for (let guard = 0; guard < 50 && get(toastStore).length > 0; guard++) {
      seen.push(...visibleMessages());
      dismissToastById(get(toastStore)[0].id);
    }
    expect(seen).toContain("keep-me");
    expect(new Set(seen).size).toBeLessThanOrEqual(MAX_VISIBLE_TOASTS + MAX_PENDING_TOASTS);
  });

  it("holds startup toasts until ready, then shows them with full duration", () => {
    holdToastsUntilReady();
    pushToast({ type: "success", message: "startup", duration: 1000 });
    expect(visibleMessages()).toEqual([]);
    vi.advanceTimersByTime(60_000);
    markToastsReady();
    expect(visibleMessages()).toEqual(["startup"]);
    vi.advanceTimersByTime(999);
    expect(visibleMessages()).toEqual(["startup"]);
    vi.advanceTimersByTime(1);
    expect(visibleMessages()).toEqual([]);
  });

  it("treats toast types case-insensitively for merge and eviction", () => {
    const id = pushToast({ type: "Error", message: "boom", duration: 60_000 });
    expect(pushToast({ type: "error", message: "boom", duration: 60_000 })).toBe(id);
    expect(get(toastStore)[0]?.count).toBe(2);
    dismissToastById(id);
    dismissToastById(id);

    for (let i = 1; i <= MAX_VISIBLE_TOASTS; i++) {
      pushToast({ type: "info", message: `v${i}`, duration: 60_000 });
    }
    pushToast({ type: "Warning", message: "keep-me", duration: 60_000 });
    for (let i = 1; i <= MAX_PENDING_TOASTS + 3; i++) {
      pushToast({ type: "info", message: `q${i}`, duration: 60_000 });
    }
    const seen: string[] = [];
    for (let guard = 0; guard < 50 && get(toastStore).length > 0; guard++) {
      seen.push(...visibleMessages());
      dismissToastById(get(toastStore)[0].id);
    }
    expect(seen).toContain("keep-me");
  });

  it("merged visible toasts decrement before they leave", () => {
    const id = pushToast({ type: "info", message: "twice", duration: 60_000 });
    pushToast({ type: "info", message: "twice", duration: 60_000 });
    dismissToastById(id);
    expect(get(toastStore)[0]?.count).toBe(1);
    dismissToastById(id);
    expect(get(toastStore)).toHaveLength(0);
  });
  it("holds toasts under the app lock and replays them after unlock", () => {
    pushToast({ type: "info", message: "before-lock", duration: 1000 });
    expect(visibleMessages()).toEqual(["before-lock"]);
    setToastsHeldForLock(true);
    // Hidden under the lock, not expired unseen.
    expect(visibleMessages()).toEqual([]);
    pushToast({ type: "error", message: "during-lock", duration: 1000 });
    vi.advanceTimersByTime(60_000);
    expect(visibleMessages()).toEqual([]);
    setToastsHeldForLock(false);
    expect(visibleMessages()).toEqual(["before-lock", "during-lock"]);
    vi.advanceTimersByTime(999);
    expect(visibleMessages()).toEqual(["before-lock", "during-lock"]);
    vi.advanceTimersByTime(1);
    expect(visibleMessages()).toEqual([]);
  });
});
