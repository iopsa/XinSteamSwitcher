/**
 * Serialises account-order saves, coalescing to the newest order still
 * waiting: two rapid drags/sorts used to race, and the slower first save
 * could land after the second and persist the stale order.
 *
 * Resolves `true` only when this exact order was written. A superseded
 * order resolves `false` instead of pretending it saved - callers must not
 * report success (or a position) for an order that never reached disk and
 * whose replacement may still fail.
 */
export function createOrderSaveQueue(
  save: (ids: string[]) => Promise<void>,
): (ids: string[]) => Promise<boolean> {
  let tail: Promise<void> = Promise.resolve();
  let seq = 0;
  return (ids: string[]): Promise<boolean> => {
    const mySeq = ++seq;
    const run = tail.then(async (): Promise<boolean> => {
      if (mySeq !== seq) return false;
      await save(ids);
      return true;
    });
    tail = run.then(
      () => undefined,
      () => undefined,
    );
    return run;
  };
}
