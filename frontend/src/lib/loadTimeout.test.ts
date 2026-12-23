import { describe, expect, it, vi } from "vitest";
import { withLoadTimeout } from "./loadTimeout";

describe("withLoadTimeout", () => {
  it("passes through a load that settles in time", async () => {
    await expect(withLoadTimeout(Promise.resolve(42), 1000, "timed out")).resolves.toBe(42);
  });

  it("rejects a hung load so the retry path can take over", async () => {
    vi.useFakeTimers();
    try {
      const hung = withLoadTimeout(new Promise(() => {}), 15_000, "chunk timed out");
      const assertion = expect(hung).rejects.toThrow("chunk timed out");
      await vi.advanceTimersByTimeAsync(15_000);
      await assertion;
    } finally {
      vi.useRealTimers();
    }
  });
});
