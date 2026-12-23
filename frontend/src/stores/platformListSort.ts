import { get, writable } from "svelte/store";

export type PlatformSortKind =
  | "alpha_asc"
  | "alpha_desc"
  | "steam_user_asc"
  | "steam_user_desc"
  | "lastused_new_old"
  | "lastused_old_new"
  | "date_new_old"
  | "date_old_new";

export type PlatformSortSignal = { id: number; kind: PlatformSortKind };

/**
 * A one-shot command, not state: the pending sort stays here until the
 * account list consumes it. It used to live in the store forever, so every
 * remount of the list replayed it — overwriting (and re-saving over) any
 * manual drag order made since. A sort picked in Settings while the list is
 * unmounted or still loading stays pending and is applied once, when the
 * list is ready, instead of being dropped or replayed.
 */
export const platformListSort = writable<PlatformSortSignal | null>(null);

let sortSeq = 0;

export function triggerPlatformSort(kind: PlatformSortKind): void {
  sortSeq += 1;
  platformListSort.set({ id: sortSeq, kind });
}

/** Claims the pending sort with this id; a newer pending sort is left alone. */
export function consumePlatformSort(id: number): void {
  if (get(platformListSort)?.id === id) {
    platformListSort.set(null);
  }
}

/**
 * The account list's side of the queue. `start()` subscribes (mount),
 * `setReady()` says the accounts have loaded, and the pending sort is
 * applied exactly once at whichever of those happens last — then consumed,
 * so a remount has nothing to replay over a manual order.
 */
export function createPlatformSortConsumer(
  apply: (kind: PlatformSortKind) => void,
): { start: () => () => void; setReady: () => void; cancelPending: () => void } {
  let pending: PlatformSortSignal | null = null;
  let ready = false;

  function flush(): void {
    if (!pending || !ready) return;
    const sig = pending;
    pending = null;
    consumePlatformSort(sig.id);
    apply(sig.kind);
  }

  return {
    start() {
      const off = platformListSort.subscribe((sig) => {
        if (!sig) return;
        pending = sig;
        flush();
      });
      return () => off();
    },
    setReady() {
      ready = true;
      flush();
    },
    // A manual reorder made while a sort was still waiting for the load is
    // the newer instruction: the pending sort must not land afterwards and
    // overwrite (and re-save over) the order the user just dragged.
    cancelPending() {
      if (!pending) return;
      const sig = pending;
      pending = null;
      consumePlatformSort(sig.id);
    },
  };
}
