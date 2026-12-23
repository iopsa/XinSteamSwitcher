import * as SteamService from "../../../bindings/XinSteamSwitcher/internal/steam/steamservice.js";
import * as PlatformService from "../../../bindings/XinSteamSwitcher/internal/platform/platformservice.js";
import type { Settings } from "../../../bindings/XinSteamSwitcher/internal/steam/models.js";

export type SteamSwitchTransport = {
  saveSettings: (settings: Settings) => Promise<void>;
  swapToAccount: (steamId64: string, personaState: number, extraArgs: string[]) => Promise<void>;
  addNew: () => Promise<void>;
  launchSteam: () => Promise<void>;
  resetSettings: (platformKey: string) => Promise<void>;
};

export function createSteamSwitchCoordinator(transport: SteamSwitchTransport) {
  let saveTail: Promise<void> = Promise.resolve();
  let queuedSaves = 0;

  function beginSave(settings: Settings): Promise<void> {
    try {
      return Promise.resolve(transport.saveSettings(settings));
    } catch (error) {
      return Promise.reject(error);
    }
  }

  function saveSettings(settings: Settings): Promise<void> {
    const previousSave = saveTail;
    queuedSaves += 1;
    const save = queuedSaves === 1
      ? beginSave(settings)
      : previousSave.catch(() => undefined).then(() => beginSave(settings));
    saveTail = save.finally(() => { queuedSaves -= 1; });
    return saveTail;
  }

  async function afterCurrentSave<T>(operation: () => Promise<T>): Promise<T> {
    await saveTail;
    return operation();
  }

  /**
   * Reset must not race a settings save: an in-flight save landing after
   * the reset would resurrect the pre-reset settings while the page shows
   * the reset ones. The reset joins the same chain, so it waits for the
   * current save to settle (a failed save does not block it - the failure
   * was already reported and reverted) and any save queued afterwards
   * waits for the reset.
   */
  function resetSettings(platformKey: string): Promise<void> {
    const previousSave = saveTail;
    queuedSaves += 1;
    const run = previousSave
      .catch(() => undefined)
      .then(() => transport.resetSettings(platformKey));
    saveTail = run.finally(() => { queuedSaves -= 1; });
    return saveTail;
  }

  return {
    saveSettings,
    swapToAccount: (steamId64: string, personaState: number, extraArgs: string[]) =>
      afterCurrentSave(() => transport.swapToAccount(steamId64, personaState, extraArgs)),
    addNew: () => afterCurrentSave(() => transport.addNew()),
    launchSteam: () => afterCurrentSave(() => transport.launchSteam()),
    resetSettings,
  };
}

export const steamSwitchCoordinator = createSteamSwitchCoordinator({
  saveSettings: SteamService.SaveSteamSettings,
  swapToAccount: SteamService.SwapToSteamAccount,
  addNew: SteamService.SteamAddNew,
  launchSteam: SteamService.LaunchSteam,
  resetSettings: PlatformService.ResetPlatformSettings,
});
