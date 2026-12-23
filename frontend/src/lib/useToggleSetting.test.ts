import { describe, it, expect, vi } from "vitest";
import { get } from "svelte/store";

// useToggleSetting.ts pulls in toasts and i18n — mock them all
vi.mock("./formatWailsError", () => ({
  formatWailsError: vi.fn(() => "error"),
  formatToastWithError: vi.fn((prefix: string) => `${prefix}: error`),
}));

vi.mock("../stores/toast", () => ({
  pushToast: vi.fn(),
}));

vi.mock("../stores/i18n", () => ({
  t: {
    subscribe: (run: (value: unknown) => void) => {
      run(() => "");
      return () => {};
    },
  },
}));

import { createToggle } from "./useToggleSetting";
import { pushToast } from "../stores/toast";

describe("createToggle", () => {
  it("keeps the new value once the save succeeds", async () => {
    const controller = createToggle(
      async () => false,
      async () => {},
      "label",
    );
    await controller.init();

    await controller.toggle();

    expect(get(controller.value)).toBe(true);
  });

  it("reverts the value when the save fails", async () => {
    const controller = createToggle(
      async () => false,
      async () => {
        throw new Error("backend refused");
      },
      "label",
    );
    await controller.init();

    await controller.toggle();

    expect(get(controller.value)).toBe(false);
  });

  it("shows the new value while the save is still in flight", async () => {
    let release = (): void => {};
    const inFlight = new Promise<void>((resolve) => {
      release = resolve;
    });
    const controller = createToggle(async () => false, () => inFlight, "label");
    await controller.init();

    const pending = controller.toggle();
    expect(get(controller.value)).toBe(true);
    expect(get(controller.loading)).toBe(true);

    release();
    await pending;
    expect(get(controller.value)).toBe(true);
    expect(get(controller.loading)).toBe(false);
  });

  it("does nothing while a save is already running", async () => {
    const setter = vi.fn(async () => {});
    const controller = createToggle(async () => false, setter, "label");
    await controller.init();
    controller.loading.set(true);

    await controller.toggle();

    expect(setter).not.toHaveBeenCalled();
    expect(get(controller.value)).toBe(false);
  });

  it("cannot be toggled before the backend value is hydrated", async () => {
    const setter = vi.fn(async () => {});
    const controller = createToggle(async () => true, setter, "label");

    expect(get(controller.hydrated)).toBe(false);
    await controller.toggle();
    expect(setter).not.toHaveBeenCalled();
    expect(get(controller.value)).toBe(false);

    await controller.init();
    expect(get(controller.hydrated)).toBe(true);
    expect(get(controller.value)).toBe(true);

    await controller.toggle();
    expect(setter).toHaveBeenCalledWith(false);
  });

  it("stays unhydrated with an error when the value cannot be read", async () => {
    const setter = vi.fn(async () => {});
    const controller = createToggle(
      async () => {
        throw new Error("backend down");
      },
      setter,
      "label",
    );
    await controller.init();
    expect(get(controller.hydrated)).toBe(false);
    expect(get(controller.error)).toBe(true);
    await controller.toggle();
    expect(setter).not.toHaveBeenCalled();
  });

  it("hydrate() records a snapshot value as known", async () => {
    const setter = vi.fn(async () => {});
    const controller = createToggle(async () => false, setter, "label");
    controller.hydrate(true);
    expect(get(controller.hydrated)).toBe(true);
    await controller.toggle();
    expect(setter).toHaveBeenCalledWith(false);
  });
});

describe("createToggle side-effect rollback", () => {
  it("rolls back and re-reads backend truth when the side effect fails", async () => {
    // Setter saved the flag (getter now reports true) but registration failed.
    let backend = false;
    const controller = createToggle(
      async () => backend,
      async (v) => { backend = v; throw new Error("register failed"); },
      "label",
      { verifyOnError: true },
    );
    await controller.init();
    await controller.toggle();
    // Adopted the backend truth rather than claiming the rolled-back state.
    expect(get(controller.value)).toBe(true);
    expect(vi.mocked(pushToast)).toHaveBeenCalledWith(
      expect.objectContaining({ type: "error" }),
    );
  });

  it("stays rolled back when the backend also rolled back", async () => {
    const controller = createToggle(
      async () => false,
      async () => { throw new Error("register failed"); },
      "label",
      { verifyOnError: true },
    );
    await controller.init();
    await controller.toggle();
    expect(get(controller.value)).toBe(false);
  });

  it("a stale init read does not overwrite a hydrate that landed first", async () => {
    let release = (_v: boolean): void => {};
    const slow = new Promise<boolean>((resolve) => { release = resolve; });
    const controller = createToggle(() => slow, async () => {}, "label");
    const init = controller.init();
    controller.hydrate(true);
    release(false);
    await init;
    expect(get(controller.value)).toBe(true);
  });

  it("a snapshot hydrate mid-toggle does not overwrite the rollback", async () => {
    let reject = (_e: Error): void => {};
    const pending = new Promise<void>((_resolve, rej) => { reject = rej; });
    const controller = createToggle(async () => false, () => pending, "label");
    await controller.init();
    const toggling = controller.toggle();
    expect(get(controller.value)).toBe(true);
    controller.hydrate(true);
    reject(new Error("nope"));
    await toggling;
    expect(get(controller.value)).toBe(false);
  });
  it("a forced hydrate lands mid-toggle for the toggle's own re-read", async () => {
    // The desktop-shortcut toggle re-reads the backend after its setter
    // settles, while loading is still true; the snapshot guard refused that
    // hydrate and stranded the optimistic value on a failed toggle.
    let reject = (_e: Error): void => {};
    const pending = new Promise<void>((_resolve, rej) => { reject = rej; });
    const controller = createToggle(async () => false, () => pending, "label");
    await controller.init();
    const toggling = controller.toggle();
    expect(get(controller.value)).toBe(true);
    controller.hydrate(false, true);
    expect(get(controller.value)).toBe(false);
    reject(new Error("nope"));
    await toggling;
    expect(get(controller.value)).toBe(false);
  });
});
