import { describe, expect, it } from "vitest";
import { edgeScrollDelta } from "./ReorderPointerGrid.svelte";

describe("edgeScrollDelta", () => {
  it("is still away from the edges", () => {
    expect(edgeScrollDelta(200, 0, 400)).toBe(0);
    expect(edgeScrollDelta(48, 0, 400)).toBe(0);
    expect(edgeScrollDelta(352, 0, 400)).toBe(0);
  });

  it("ramps toward the edges and caps at max speed", () => {
    expect(edgeScrollDelta(24, 0, 400)).toBe(-7);
    expect(edgeScrollDelta(0, 0, 400)).toBe(-14);
    expect(edgeScrollDelta(-100, 0, 400)).toBe(-14);
    expect(edgeScrollDelta(376, 0, 400)).toBe(7);
    expect(edgeScrollDelta(400, 0, 400)).toBe(14);
    expect(edgeScrollDelta(500, 0, 400)).toBe(14);
  });
});
