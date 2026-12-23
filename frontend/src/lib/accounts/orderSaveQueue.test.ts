import { describe, expect, it, vi } from "vitest";
import { createOrderSaveQueue } from "./orderSaveQueue";

function deferred<T>() {
  let resolve!: (value: T | PromiseLike<T>) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

describe("order save queue", () => {
  it("reports a superseded order as not saved instead of fake success", async () => {
    const first = deferred<void>();
    const save = vi
      .fn<(ids: string[]) => Promise<void>>()
      .mockImplementationOnce(() => first.promise)
      .mockResolvedValue(undefined);
    const queue = createOrderSaveQueue(save);

    const savingFirst = queue(["a", "b"]);
    // Let the first save actually start before newer orders queue behind it.
    await Promise.resolve();
    expect(save).toHaveBeenCalledOnce();
    const savingSecond = queue(["b", "a"]);
    const savingThird = queue(["a", "b", "c"]);
    first.resolve();

    await expect(savingFirst).resolves.toBe(true);
    // Coalesced away: never written, so no success may be reported for it.
    await expect(savingSecond).resolves.toBe(false);
    await expect(savingThird).resolves.toBe(true);
    expect(save.mock.calls.map(([ids]) => ids)).toEqual([
      ["a", "b"],
      ["a", "b", "c"],
    ]);
  });

  it("a failed save rejects its caller and later saves still run", async () => {
    const save = vi
      .fn<(ids: string[]) => Promise<void>>()
      .mockRejectedValueOnce(new Error("disk full"))
      .mockResolvedValue(undefined);
    const queue = createOrderSaveQueue(save);
    await expect(queue(["a"])).rejects.toThrow("disk full");
    await expect(queue(["b"])).resolves.toBe(true);
  });
});
