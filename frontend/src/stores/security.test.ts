import { get } from "svelte/store";
import { beforeEach, describe, expect, it, vi } from "vitest";

const getSecurityStatus = vi.fn();

vi.mock("../../bindings/XinSteamSwitcher/internal/security/securityservice.js", () => ({
  GetSecurityStatus: (...args: unknown[]) => getSecurityStatus(...args),
  SetAppPassword: vi.fn(),
  UnlockApp: vi.fn(),
  ChangePassword: vi.fn(),
  RemoveAppPassword: vi.fn(),
  EnableSavedAccountEncryption: vi.fn(),
  DisableSavedAccountEncryption: vi.fn(),
  DeleteQuarantine: vi.fn(),
  ListQuarantines: vi.fn(),
  RetryQuarantineImport: vi.fn(),
  ListInterruptedRestores: vi.fn(),
  RepairInterruptedRestore: vi.fn(),
}));

import {
  loadSecurityStatus,
  securityGateClosed,
  securityStatusLoadFailed,
  securityStatusLoaded,
} from "./security";

const lockedStatus = {
  appPasswordSet: true,
  appLocked: true,
  savedAccountDataEncrypted: false,
  operationBusy: false,
  quarantineCount: 0,
  interruptedRestorePending: false,
};

describe("loadSecurityStatus boot gate", () => {
  beforeEach(() => {
    getSecurityStatus.mockReset();
    securityStatusLoaded.set(false);
    securityStatusLoadFailed.set(false);
  });

  it("gate is closed before the first load lands (fail closed)", () => {
    expect(get(securityGateClosed)).toBe(true);
  });

  it("retries transient failures and then opens the gate state", async () => {
    getSecurityStatus
      .mockRejectedValueOnce(new Error("backend not ready"))
      .mockResolvedValue(lockedStatus);
    const status = await loadSecurityStatus({ delaysMs: [0] });
    expect(status.appLocked).toBe(true);
    expect(getSecurityStatus).toHaveBeenCalledTimes(2);
    expect(get(securityStatusLoaded)).toBe(true);
    expect(get(securityStatusLoadFailed)).toBe(false);
    // Loaded but locked: gate remains closed.
    expect(get(securityGateClosed)).toBe(true);
  });

  it("final failure leaves loaded=false, raises the failure flag, gate closed", async () => {
    getSecurityStatus.mockRejectedValue(new Error("down"));
    await expect(
      loadSecurityStatus({ attempts: 2, delaysMs: [0] }),
    ).rejects.toThrow("down");
    expect(getSecurityStatus).toHaveBeenCalledTimes(2);
    expect(get(securityStatusLoaded)).toBe(false);
    expect(get(securityStatusLoadFailed)).toBe(true);
    expect(get(securityGateClosed)).toBe(true);
  });

  it("a manual retry after failure can succeed", async () => {
    getSecurityStatus.mockRejectedValueOnce(new Error("down"));
    await expect(
      loadSecurityStatus({ attempts: 1, delaysMs: [0] }),
    ).rejects.toThrow("down");
    getSecurityStatus.mockResolvedValue({ ...lockedStatus, appLocked: false });
    await loadSecurityStatus({ attempts: 1, delaysMs: [0] });
    expect(get(securityStatusLoaded)).toBe(true);
    expect(get(securityStatusLoadFailed)).toBe(false);
    expect(get(securityGateClosed)).toBe(false);
  });

  it("concurrent callers share one attempt sequence", async () => {
    let resolveStatus!: (v: typeof lockedStatus) => void;
    getSecurityStatus.mockImplementation(
      () => new Promise((resolve) => { resolveStatus = resolve; }),
    );
    const a = loadSecurityStatus({ delaysMs: [0] });
    const b = loadSecurityStatus({ delaysMs: [0] });
    resolveStatus(lockedStatus);
    await Promise.all([a, b]);
    expect(getSecurityStatus).toHaveBeenCalledOnce();
  });
});
