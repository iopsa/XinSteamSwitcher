import { describe, expect, it, vi } from "vitest";
import { createSteamSwitchCoordinator, type SteamSwitchTransport } from "./switchCoordinator";
import type { Settings } from "../../../bindings/XinSteamSwitcher/internal/steam/models.js";

function deferred<T>() {
  let resolve!: (value: T | PromiseLike<T>) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

describe("Steam switch coordinator", () => {
  it("does not begin a switch until the current settings save resolves", async () => {
    const pendingSave = deferred<void>();
    const saveSettings = vi.fn(() => pendingSave.promise);
    const swapToAccount = vi.fn().mockResolvedValue(undefined);
    const addNew = vi.fn().mockResolvedValue(undefined);
    const launchSteam = vi.fn().mockResolvedValue(undefined);
    const resetSettings = vi.fn().mockResolvedValue(undefined);
    const coordinator = createSteamSwitchCoordinator({
      saveSettings,
      swapToAccount,
      addNew,
      launchSteam,
      resetSettings,
    });

    const saving = coordinator.saveSettings({} as Settings);
    const switching = coordinator.swapToAccount("76561198000000000", -1, []);
    const adding = coordinator.addNew();
    const launching = coordinator.launchSteam();

    await Promise.resolve();
    expect(saveSettings).toHaveBeenCalledOnce();
    expect(swapToAccount).not.toHaveBeenCalled();
    expect(addNew).not.toHaveBeenCalled();
    expect(launchSteam).not.toHaveBeenCalled();

    pendingSave.resolve();
    await saving;
    await switching;
    await adding;
    await launching;
    expect(swapToAccount).toHaveBeenCalledWith("76561198000000000", -1, []);
    expect(addNew).toHaveBeenCalledOnce();
    expect(launchSteam).toHaveBeenCalledOnce();
  });

  it("propagates a failed save to the waiting switch and accepts later saves", async () => {
    const failure = new Error("save failed");
    const saveSettings = vi
      .fn<SteamSwitchTransport["saveSettings"]>()
      .mockRejectedValueOnce(failure)
      .mockResolvedValue(undefined);
    const swapToAccount = vi.fn().mockResolvedValue(undefined);
    const addNew = vi.fn().mockResolvedValue(undefined);
    const launchSteam = vi.fn().mockResolvedValue(undefined);
    const resetSettings = vi.fn().mockResolvedValue(undefined);
    const coordinator = createSteamSwitchCoordinator({
      saveSettings,
      swapToAccount,
      addNew,
      launchSteam,
      resetSettings,
    });

    const failedSave = coordinator.saveSettings({} as Settings);
    const blockedSwitch = coordinator.swapToAccount("76561198000000000", -1, []);
    await expect(failedSave).rejects.toBe(failure);
    await expect(blockedSwitch).rejects.toBe(failure);
    expect(swapToAccount).not.toHaveBeenCalled();

    await expect(coordinator.saveSettings({} as Settings)).resolves.toBeUndefined();
    await expect(coordinator.swapToAccount("76561198000000000", -1, [])).resolves.toBeUndefined();
    expect(swapToAccount).toHaveBeenCalledWith("76561198000000000", -1, []);
  });

  it("reset waits for an in-flight save and a later save waits for the reset", async () => {
    const pendingSave = deferred<void>();
    const pendingReset = deferred<void>();
    const saveSettings = vi
      .fn<SteamSwitchTransport["saveSettings"]>()
      .mockImplementationOnce(() => pendingSave.promise)
      .mockResolvedValue(undefined);
    const resetSettings = vi.fn(() => pendingReset.promise);
    const coordinator = createSteamSwitchCoordinator({
      saveSettings,
      swapToAccount: vi.fn().mockResolvedValue(undefined),
      addNew: vi.fn().mockResolvedValue(undefined),
      launchSteam: vi.fn().mockResolvedValue(undefined),
      resetSettings,
    });

    const saving = coordinator.saveSettings({} as Settings);
    const resetting = coordinator.resetSettings("Steam");
    const savingAfter = coordinator.saveSettings({} as Settings);
    await Promise.resolve();
    // The reset must not overtake the save it would be undone by.
    expect(resetSettings).not.toHaveBeenCalled();
    expect(saveSettings).toHaveBeenCalledOnce();

    pendingSave.resolve();
    await saving;
    await Promise.resolve();
    expect(resetSettings).toHaveBeenCalledWith("Steam");
    // Nor may the next save land in the middle of the reset.
    expect(saveSettings).toHaveBeenCalledOnce();

    pendingReset.resolve();
    await resetting;
    await savingAfter;
    expect(saveSettings).toHaveBeenCalledTimes(2);
  });

  it("a failed save does not block the reset", async () => {
    const coordinator = createSteamSwitchCoordinator({
      saveSettings: vi.fn().mockRejectedValue(new Error("save failed")),
      swapToAccount: vi.fn().mockResolvedValue(undefined),
      addNew: vi.fn().mockResolvedValue(undefined),
      launchSteam: vi.fn().mockResolvedValue(undefined),
      resetSettings: vi.fn().mockResolvedValue(undefined),
    });
    await expect(coordinator.saveSettings({} as Settings)).rejects.toThrow("save failed");
    await expect(coordinator.resetSettings("Steam")).resolves.toBeUndefined();
  });
});
