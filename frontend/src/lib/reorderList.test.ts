import { describe, expect, it } from "vitest";
import { insertionIndexFromTileHover, previewSlots, reorderItemByCommand } from "./reorderList";

describe("reorderItemByCommand", () => {
  it("moves an item one slot left and right", () => {
    expect(reorderItemByCommand(["a", "b", "c"], "b", "left")).toMatchObject({
      items: ["b", "a", "c"],
      moved: true,
      position: 1,
      total: 3,
    });
    expect(reorderItemByCommand(["a", "b", "c"], "b", "right")).toMatchObject({
      items: ["a", "c", "b"],
      moved: true,
      position: 3,
      total: 3,
    });
  });

  it("moves an item to the start or end", () => {
    expect(reorderItemByCommand(["a", "b", "c", "d"], "c", "start")).toMatchObject({
      items: ["c", "a", "b", "d"],
      moved: true,
      position: 1,
    });
    expect(reorderItemByCommand(["a", "b", "c", "d"], "b", "end")).toMatchObject({
      items: ["a", "c", "d", "b"],
      moved: true,
      position: 4,
    });
  });

  it("reports boundary and missing-item no-ops", () => {
    expect(reorderItemByCommand(["a", "b"], "a", "left")).toMatchObject({
      items: ["a", "b"],
      moved: false,
      position: 1,
    });
    expect(reorderItemByCommand(["a", "b"], "x", "right")).toMatchObject({
      items: ["a", "b"],
      moved: false,
      position: 0,
      total: 2,
    });
  });
});

/** Only getBoundingClientRect is read, so a tile is just its horizontal span. */
function tileSpanning(left: number, width: number): HTMLElement {
  return {
    getBoundingClientRect: () => ({ left, width, right: left + width }),
  } as unknown as HTMLElement;
}

describe("insertionIndexFromTileHover", () => {
  const order = ["a", "b", "c", "d"];

  it("drops before the tile when the pointer is on its left half", () => {
    expect(insertionIndexFromTileHover(order, 3, "b", 210, tileSpanning(200, 100))).toBe(1);
  });

  it("drops after the tile when the pointer is on its right half", () => {
    expect(insertionIndexFromTileHover(order, 3, "b", 290, tileSpanning(200, 100))).toBe(2);
  });

  // The hit test can run before the preview gap has rendered, so it still finds
  // the dragged tile - which is not in the list being hit-tested.
  it("leaves the gap alone when the hit lands on the dragged tile", () => {
    for (const clientX of [210, 290]) {
      const index = insertionIndexFromTileHover(order, 2, "c", clientX, tileSpanning(200, 100));
      expect(index).toBe(2);
      expect(previewSlots(order, 2, index)).toEqual(["a", "b", null, "d"]);
    }
  });
});
