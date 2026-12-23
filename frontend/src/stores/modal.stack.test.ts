import { get } from "svelte/store";
import { afterEach, describe, expect, it } from "vitest";
import {
  activeModal,
  cancelActiveModal,
  dismissModal,
  dismissSteamGuardModal,
  modalBusy,
  modalStackStore,
  openAlert,
  openConfirm,
  openPrompt,
  setModalBusy,
} from "./modal";

afterEach(() => {
  while (get(activeModal)) dismissModal();
});

describe("modal stack", () => {
  it("a dialog opened over another does not strand the first promise", async () => {
    const first = openPrompt({ title: "First" });
    const second = openConfirm({ title: "Second" });
    expect(get(activeModal)?.title).toBe("Second");

    dismissModal(true);
    await expect(second).resolves.toBe(true);
    // The first dialog is revealed again, still answerable.
    expect(get(activeModal)?.title).toBe("First");

    dismissModal("done");
    await expect(first).resolves.toBe("done");
    expect(get(activeModal)).toBeNull();
  });

  it("cancel settles only the top dialog", async () => {
    const first = openAlert({ title: "First" });
    const second = openConfirm({ title: "Second" });
    cancelActiveModal();
    await expect(second).resolves.toBe(false);
    expect(get(activeModal)?.title).toBe("First");
    cancelActiveModal();
    await expect(first).resolves.toBeUndefined();
  });

  it("busy belongs to its dialog and is restored on reveal", async () => {
    const first = openAlert({ title: "First" });
    setModalBusy(true);
    const second = openConfirm({ title: "Second" });
    expect(get(modalBusy)).toBe(false);
    dismissModal(true);
    await second;
    expect(get(modalBusy)).toBe(true);
    dismissModal();
    await first;
    expect(get(modalBusy)).toBe(false);
  });

  it("busy and dismiss honour the owning modal, not the top", async () => {
    const first = openPrompt({ title: "First" });
    const firstId = get(activeModal)!.id;
    const second = openConfirm({ title: "Second" });
    expect(get(modalStackStore).map((m) => m.title)).toEqual(["First", "Second"]);

    // The covered body reporting busy must not block the dialog on top.
    setModalBusy(true, firstId);
    expect(get(modalBusy)).toBe(false);
    setModalBusy(false, firstId);

    // The covered body finishing closes itself, not the top dialog.
    dismissModal("done", firstId);
    await expect(first).resolves.toBe("done");
    expect(get(activeModal)?.title).toBe("Second");

    // A stale owner id pops nothing.
    dismissModal(true, firstId);
    expect(get(activeModal)?.title).toBe("Second");
    dismissModal(true);
    await expect(second).resolves.toBe(true);
    expect(get(modalStackStore)).toEqual([]);
  });

  it("dismissSteamGuardModal settles it even under another dialog", async () => {
    const { openSteamGuardForAccount } = await import("./modal");
    const guard = openSteamGuardForAccount(
      { id: "1", username: "u" },
      { getCode: async () => null, unlock: async () => { throw new Error("x"); } } as never,
    );
    const over = openConfirm({ title: "Over" });
    dismissSteamGuardModal();
    await expect(guard).resolves.toBeUndefined();
    expect(get(activeModal)?.title).toBe("Over");
    dismissModal(false);
    await over;
  });
});
