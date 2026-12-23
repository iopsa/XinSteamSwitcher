// @vitest-environment jsdom
/**
 * Audit 6: the QR sign-in session is generation-guarded. A begin that
 * lands after the modal was destroyed (handle still empty at teardown,
 * so there was nothing to cancel yet) must close the session it opened
 * instead of polling it behind a closed modal; a poll landing after
 * destroy must not schedule another or complete the login.
 */
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

vi.mock("../../../bindings/events/index.js", () => ({
  SteamAccountUpdated: "steam:account-updated",
  SteamguardSensitiveViewRevoked: "steamguard:sensitive-view-revoked",
}));
vi.mock("@wailsio/runtime", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  Events: { On: () => () => {}, Emit: vi.fn() },
}));
vi.mock("../../lib/steamGuardBridge", () => ({
  loadSteamGuardSwitcherProfile: vi.fn().mockResolvedValue(null),
}));

import SteamGuardModalBody from "./SteamGuardModalBody.svelte";
import { initI18n } from "../../stores/i18n";
import type {
  SteamCredentialResult,
  SteamGuardModalController,
} from "../../lib/steamGuardModal";

const account = { id: "76561198000000001", username: "test_user" };
const mounted: ReturnType<typeof mount>[] = [];

async function settle(): Promise<void> {
  for (let i = 0; i < 5; i++) {
    flushSync();
    await new Promise((r) => setTimeout(r, 0));
  }
  flushSync();
}

function deferred<T>() {
  let resolve!: (value: T | PromiseLike<T>) => void;
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

function qrResult(handle: string): SteamCredentialResult {
  return {
    handle,
    state: "waiting",
    challenges: [],
    canSubmitEmailCode: false,
    canSubmitDeviceCode: false,
    canPoll: true,
    pollAfterMillis: 750,
    expiresAtUnix: 0,
    capabilityRefreshRequired: false,
    registryUpdated: false,
    qrImage: "data:image/png;base64,AAAA",
  };
}

function fakeController(
  begin: () => Promise<SteamCredentialResult>,
  poll: () => Promise<SteamCredentialResult>,
) {
  return {
    requestSensitiveView: vi.fn().mockResolvedValue({
      capability: "cap",
      lease: "lease",
      accountId: account.id,
    }),
    endSensitiveView: vi.fn().mockResolvedValue(undefined),
    getSteamGuardVaultStatus: vi.fn().mockResolvedValue({
      configured: true,
      unlocked: true,
      rememberForSession: false,
      savedAccountDataEncrypted: false,
      hasSecurityKey: false,
      passwordOpens: true,
    }),
    beginQRLogin: vi.fn().mockImplementation(begin),
    pollQRLogin: vi.fn().mockImplementation(poll),
    cancelQRLogin: vi.fn().mockResolvedValue(undefined),
    cancelCredentialLogin: vi.fn().mockResolvedValue(undefined),
  } satisfies Partial<SteamGuardModalController>;
}

async function mountLoginOnlySetup(
  controller: Partial<SteamGuardModalController>,
): Promise<{ app: ReturnType<typeof mount>; target: HTMLElement }> {
  const target = document.createElement("div");
  document.body.appendChild(target);
  const app = mount(SteamGuardModalBody, {
    target,
    props: {
      account,
      entry: "login-only-setup",
      controller: controller as SteamGuardModalController,
    },
  });
  mounted.push(app);
  await settle();
  const signIn = [...target.querySelectorAll("button")].find((b) =>
    b.textContent?.includes("Sign in"),
  );
  signIn?.click();
  await settle();
  return { app, target };
}

beforeAll(async () => {
  globalThis.ResizeObserver = class {
    observe(): void {}
    unobserve(): void {}
    disconnect(): void {}
  } as never;
  Element.prototype.scrollIntoView = () => {};
  await initI18n();
});

afterEach(async () => {
  while (mounted.length) await unmount(mounted.pop() as never);
  document.body.innerHTML = "";
  vi.clearAllMocks();
});

describe("QR login generation guard", () => {
  it("a begin landing after destroy closes its session and never polls", async () => {
    const begin = deferred<SteamCredentialResult>();
    const controller = fakeController(
      () => begin.promise,
      () => Promise.resolve(qrResult("h1")),
    );
    const { app } = await mountLoginOnlySetup(controller);
    expect(controller.beginQRLogin).toHaveBeenCalledOnce();

    await unmount(app);
    mounted.splice(mounted.indexOf(app), 1);
    begin.resolve(qrResult("h1"));
    await settle();
    await new Promise((r) => setTimeout(r, 900));
    await settle();

    expect(controller.cancelQRLogin).toHaveBeenCalledWith(account.id, "cap", "h1");
    expect(controller.pollQRLogin).not.toHaveBeenCalled();
  });

  it("a poll landing after destroy schedules no further poll", async () => {
    const poll = deferred<SteamCredentialResult>();
    const controller = fakeController(
      () => Promise.resolve(qrResult("h1")),
      () => poll.promise,
    );
    const { app } = await mountLoginOnlySetup(controller);
    expect(controller.beginQRLogin).toHaveBeenCalledOnce();
    // Wait for the first poll timer (750ms floor) to fire.
    await new Promise((r) => setTimeout(r, 850));
    await settle();
    expect(controller.pollQRLogin).toHaveBeenCalledOnce();

    await unmount(app);
    mounted.splice(mounted.indexOf(app), 1);
    poll.resolve(qrResult("h1"));
    await settle();
    await new Promise((r) => setTimeout(r, 900));
    await settle();

    expect(controller.pollQRLogin).toHaveBeenCalledOnce();
  });
});
