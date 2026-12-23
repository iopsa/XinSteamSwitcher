import { get } from "svelte/store";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { dismissToastById, MAX_VISIBLE_TOASTS, pushToast, toastStore } from "./toast";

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

  it("merged visible toasts decrement before they leave", () => {
    const id = pushToast({ type: "info", message: "twice", duration: 60_000 });
    pushToast({ type: "info", message: "twice", duration: 60_000 });
    dismissToastById(id);
    expect(get(toastStore)[0]?.count).toBe(1);
    dismissToastById(id);
    expect(get(toastStore)).toHaveLength(0);
  });
});
