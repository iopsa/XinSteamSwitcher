import { derived, writable } from "svelte/store";
import * as SecurityService from "../../bindings/XinSteamSwitcher/internal/security/securityservice.js";
import { InterruptedRestoreInfo, QuarantineInfo, Status } from "../../bindings/XinSteamSwitcher/internal/security/models.js";

export type SecurityStatus = InstanceType<typeof Status>;
export type SecurityQuarantineInfo = InstanceType<typeof QuarantineInfo>;
export type SecurityInterruptedRestoreInfo = InstanceType<typeof InterruptedRestoreInfo>;

function defaultStatus(): SecurityStatus {
  return new Status({
    appPasswordSet: false,
    appLocked: false,
    savedAccountDataEncrypted: false,
    operationBusy: false,
    quarantineCount: 0,
    interruptedRestorePending: false,
  });
}

export const securityStatus = writable<SecurityStatus>(defaultStatus());
export const securityStatusLoaded = writable(false);
/** The boot status load failed after retries: the gate stays closed. */
export const securityStatusLoadFailed = writable(false);
/**
 * Fail closed: until the first status load lands we do not know whether an
 * app password exists, so "not loaded yet" must gate exactly like "locked"
 * instead of defaulting to an unlocked, usable app.
 */
export const securityGateClosed = derived(
  [securityStatus, securityStatusLoaded],
  ([$securityStatus, $securityStatusLoaded]) =>
    !$securityStatusLoaded || $securityStatus.appLocked,
);
export const securityProgressMessage = writable("");
export const securityProgressActive = derived(
  [securityStatus, securityProgressMessage],
  ([$securityStatus, $securityProgressMessage]) =>
    $securityStatus.operationBusy || $securityProgressMessage.trim() !== "",
);

export type LoadSecurityStatusOptions = {
  attempts?: number;
  delaysMs?: number[];
  timeoutMs?: number;
};

let loadInFlight: Promise<SecurityStatus> | null = null;

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function fetchSecurityStatus(timeoutMs: number): Promise<SecurityStatus> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return await Promise.race([
      SecurityService.GetSecurityStatus(),
      new Promise<never>((_, reject) => {
        timer = setTimeout(
          () => reject(new Error("security status load timed out")),
          timeoutMs,
        );
      }),
    ]);
  } finally {
    if (timer !== undefined) clearTimeout(timer);
  }
}

/**
 * Loads the security status, retrying transient boot failures. Concurrent
 * callers share one attempt sequence. On final failure the loaded flag is
 * left untouched (false at boot, so the gate stays closed and the lock
 * overlay offers a retry) and the failure flag is raised.
 */
export function loadSecurityStatus(
  options: LoadSecurityStatusOptions = {},
): Promise<SecurityStatus> {
  if (loadInFlight) return loadInFlight;
  const attempts = Math.max(1, options.attempts ?? 3);
  const delaysMs = options.delaysMs ?? [250, 750];
  const timeoutMs = options.timeoutMs ?? 5_000;
  loadInFlight = (async () => {
    let lastError: unknown;
    for (let attempt = 0; attempt < attempts; attempt++) {
      try {
        const status = await fetchSecurityStatus(timeoutMs);
        securityStatus.set(status);
        securityStatusLoaded.set(true);
        securityStatusLoadFailed.set(false);
        return status;
      } catch (error) {
        lastError = error;
        const wait = delaysMs[Math.min(attempt, delaysMs.length - 1)];
        if (attempt + 1 < attempts && wait > 0) await delay(wait);
      }
    }
    securityStatusLoadFailed.set(true);
    throw lastError;
  })().finally(() => {
    loadInFlight = null;
  });
  return loadInFlight;
}

export async function setAppPassword(password: string): Promise<void> {
  await SecurityService.SetAppPassword(password);
  await loadSecurityStatus();
}

export async function unlockApp(password: string): Promise<void> {
  await SecurityService.UnlockApp(password);
  await loadSecurityStatus();
}

export async function changeAppPassword(oldPassword: string, newPassword: string): Promise<void> {
  await runSecurityProgress("Security_Progress_ChangePassword", async () => {
    await SecurityService.ChangePassword(oldPassword, newPassword);
  });
}

export async function removeAppPassword(password: string): Promise<void> {
  await runSecurityProgress("Security_Progress_RemovePassword", async () => {
    await SecurityService.RemoveAppPassword(password);
  });
}

export async function enableSavedAccountEncryption(password: string): Promise<void> {
  await runSecurityProgress("Security_Progress_Encrypt", async () => {
    await SecurityService.EnableSavedAccountEncryption(password);
  });
}

export async function disableSavedAccountEncryption(password: string): Promise<void> {
  await runSecurityProgress("Security_Progress_Decrypt", async () => {
    await SecurityService.DisableSavedAccountEncryption(password);
  });
}

export async function deleteQuarantine(id: string): Promise<void> {
  await SecurityService.DeleteQuarantine(id);
  await loadSecurityStatus();
}

export async function listQuarantines(): Promise<SecurityQuarantineInfo[]> {
  return SecurityService.ListQuarantines();
}

export async function retryQuarantineImport(id: string, password: string): Promise<void> {
  await runSecurityProgress("Security_Progress_RetryQuarantine", async () => {
    await SecurityService.RetryQuarantineImport(id, password);
  });
}

export async function listInterruptedRestores(): Promise<SecurityInterruptedRestoreInfo[]> {
  return SecurityService.ListInterruptedRestores();
}

export async function repairInterruptedRestore(): Promise<void> {
  await runSecurityProgress("Security_Progress_RepairInterruptedRestore", async () => {
    await SecurityService.RepairInterruptedRestore();
  });
}

export function isWeakPassword(password: string): boolean {
  const p = password.trim().toLowerCase();
  if (p.length < 8) return true;
  return ["password", "123456", "12345678", "qwerty", "letmein"].includes(p);
}

async function runSecurityProgress(key: string, fn: () => Promise<void>): Promise<void> {
  securityProgressMessage.set(key);
  try {
    await fn();
    await loadSecurityStatus();
  } finally {
    securityProgressMessage.set("");
  }
}
