export type ScrollBlurState = {
  /** Content is taller than the viewport, so a bottom spacer is warranted. */
  scrollable: boolean;
  /** Cards still sit below the fold, so the footer blur should show. */
  moreBelow: boolean;
};

/**
 * Footer-blur state from the grid's real scroll geometry, replacing the old
 * "11+ accounts means it scrolls" guess - which blurred a grid that fit on a
 * tall window and missed one that overflowed with fewer, taller cards.
 *
 * `extraPaddingBottom` is the spacer the scrollable state itself adds; it is
 * subtracted back out so adding the spacer cannot make a fitting grid look
 * scrollable forever.
 */
export function scrollBlurState(input: {
  scrollTop: number;
  clientHeight: number;
  scrollHeight: number;
  extraPaddingBottom: number;
}): ScrollBlurState {
  const contentHeight = input.scrollHeight - Math.max(0, input.extraPaddingBottom);
  const scrollable = contentHeight > input.clientHeight + 1;
  const moreBelow =
    scrollable && input.scrollTop + input.clientHeight < contentHeight - 1;
  return { scrollable, moreBelow };
}
