import { describe, expect, it } from "vitest";
import { scrollBlurState } from "./scrollBlur";

describe("scrollBlurState", () => {
  it("does not blur a grid that fits, however many cards it holds", () => {
    expect(
      scrollBlurState({ scrollTop: 0, clientHeight: 600, scrollHeight: 500, extraPaddingBottom: 0 }),
    ).toEqual({ scrollable: false, moreBelow: false });
  });

  it("blurs while cards remain below the fold", () => {
    expect(
      scrollBlurState({ scrollTop: 0, clientHeight: 400, scrollHeight: 900, extraPaddingBottom: 112 }),
    ).toEqual({ scrollable: true, moreBelow: true });
  });

  it("stops blurring once scrolled to the last row", () => {
    // Viewport bottom reaches the content end (900 - 112 spacer = 788).
    expect(
      scrollBlurState({ scrollTop: 388, clientHeight: 400, scrollHeight: 900, extraPaddingBottom: 112 }),
    ).toEqual({ scrollable: true, moreBelow: false });
  });

  it("the spacer alone does not make a fitting grid scrollable", () => {
    expect(
      scrollBlurState({ scrollTop: 0, clientHeight: 400, scrollHeight: 500, extraPaddingBottom: 112 }),
    ).toEqual({ scrollable: false, moreBelow: false });
  });
});
