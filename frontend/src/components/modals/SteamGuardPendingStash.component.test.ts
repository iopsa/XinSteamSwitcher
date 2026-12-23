// @vitest-environment jsdom
/**
 * Audit5 wiring: an enrollment that cannot resume because the pending
 * stash cannot be opened must say so and offer to discard it - behind an
 * explicit confirmation naming the risk, never on the first click - and
 * the offer must disappear once the refreshed state says it is gone.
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
  SteamGuardModalController,
  SteamGuardPendingStashState,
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

function buttonByText(target: HTMLElement, text: string): HTMLButtonElement | undefined {
  return [...target.querySelectorAll("button")].find((b) =>
    b.textContent?.includes(text),
  ) as HTMLButtonElement | undefined;
}

function fakeController(stash: () => SteamGuardPendingStashState) {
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
    resumeSteamGuardEnrollment: vi.fn().mockRejectedValue(new Error("stash cannot be opened")),
    steamGuardPendingStashState: vi.fn().mockImplementation(async () => stash()),
    discardSteamGuardPendingStash: vi.fn().mockResolvedValue(undefined),
  } satisfies Partial<SteamGuardModalController>;
}

async function mountEnrollment(controller: Partial<SteamGuardModalController>): Promise<HTMLElement> {
  const target = document.createElement("div");
  document.body.appendChild(target);
  const app = mount(SteamGuardModalBody, {
    target,
    props: { account, entry: "enrollment", controller: controller as SteamGuardModalController },
  });
  mounted.push(app);
  await settle();
  return target;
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

describe("unrecoverable pending stash on the enrollment error screen", () => {
  it("offers discard only behind the explicit confirmation, then refreshes state", async () => {
    let discarded = false;
    const controller = fakeController(() =>
      discarded
        ? { exists: false, hasPayload: false, recoverable: true }
        : { exists: true, hasPayload: true, recoverable: false },
    );
    controller.discardSteamGuardPendingStash.mockImplementation(async () => {
      discarded = true;
    });
    const target = await mountEnrollment(controller);

    // The state is displayed and discard is offered, but nothing is deleted yet.
    expect(target.textContent).toContain("cannot be opened");
    const discard = buttonByText(target, "Discard unfinished setup data");
    expect(discard).toBeTruthy();
    expect(controller.discardSteamGuardPendingStash).not.toHaveBeenCalled();

    // First click only arms the confirmation, with the risk spelled out.
    discard?.click();
    await settle();
    expect(target.textContent).toContain("only copy of the pending authenticator secret");
    expect(controller.discardSteamGuardPendingStash).not.toHaveBeenCalled();

    // Cancelling disarms it without discarding.
    buttonByText(target, "Cancel")?.click();
    await settle();
    expect(target.textContent).not.toContain("only copy of the pending authenticator secret");
    expect(controller.discardSteamGuardPendingStash).not.toHaveBeenCalled();

    // Confirming discards once, re-reads the state, and the offer goes away.
    buttonByText(target, "Discard unfinished setup data")?.click();
    await settle();
    buttonByText(target, "Discard permanently")?.click();
    await settle();
    expect(controller.discardSteamGuardPendingStash).toHaveBeenCalledTimes(1);
    expect(controller.discardSteamGuardPendingStash).toHaveBeenCalledWith(account.id, "cap");
    expect(controller.steamGuardPendingStashState.mock.calls.length).toBeGreaterThanOrEqual(2);
    expect(target.textContent).not.toContain("cannot be opened");
    expect(buttonByText(target, "Discard unfinished setup data")).toBeUndefined();
    expect(target.textContent).toContain("discarded. Try setup again");
  });

  it("offers no discard when the stash is recoverable", async () => {
    const controller = fakeController(() => ({
      exists: true,
      hasPayload: true,
      recoverable: true,
    }));
    const target = await mountEnrollment(controller);

    expect(controller.steamGuardPendingStashState).toHaveBeenCalled();
    expect(target.textContent).not.toContain("cannot be opened");
    expect(buttonByText(target, "Discard unfinished setup data")).toBeUndefined();
  });
});
