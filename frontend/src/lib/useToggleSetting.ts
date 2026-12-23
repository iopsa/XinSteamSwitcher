import { derived, get, writable, type Readable, type Writable } from "svelte/store";
import { pushToast } from "../stores/toast";
import { formatWailsError } from "./formatWailsError";
import { t } from "../stores/i18n";

export interface ToggleController
  extends Readable<{ value: boolean; loading: boolean; hydrated: boolean }> {
  value: Writable<boolean>;
  loading: Writable<boolean>;
  /** False until the backend value is known; the toggle must stay disabled. */
  hydrated: Writable<boolean>;
  init: () => Promise<void>;
  /** Record a value read elsewhere (e.g. a settings snapshot) as hydrated. */
  hydrate: (value: boolean) => void;
  toggle: () => Promise<void>;
}

/**
 * Creates a reactive toggle for a boolean application setting.
 *
 * @param getter  Function that fetches the current state from the backend.
 * @param setter  Function that persists the new state to the backend.
 * @param toastLabel  The translated label to show in success toasts.
 * @param guard   Optional guard function — if it returns false, the toggle is blocked.
 */
export function createToggle(
  getter: () => Promise<boolean>,
  setter: (value: boolean) => Promise<void>,
  toastLabel: string,
  guard?: () => boolean,
): ToggleController {
  const value = writable(false);
  const loading = writable(false);
  const hydrated = writable(false);

  const store = derived([value, loading, hydrated], ([$value, $loading, $hydrated]) => ({
    value: $value,
    loading: $loading,
    hydrated: $hydrated,
  }));

  const toggle = async () => {
    // Before hydration `value` is just the false default: flipping it would
    // save the opposite of a state nobody has read yet.
    if (!get(hydrated) || get(loading) || (guard && !guard())) return;
    const prev = get(value);
    const next = !prev;
    loading.set(true);
    /* Optimistic, then revert on failure. The browser has already flipped the
       checkbox and the input is rendered one-way from this store, so leaving the
       store untouched would strand the box showing a state that was never saved. */
    value.set(next);
    try {
      await setter(next);
      pushToast({
        type: "success",
        message: get(t)("Toast_SavedItem", { item: toastLabel }),
        duration: 4000,
      });
    } catch (e) {
      value.set(prev);
      pushToast({
        type: "error",
        message: formatWailsError(e),
        duration: 8000,
      });
    } finally {
      loading.set(false);
    }
  };

  return {
    subscribe: store.subscribe,
    value,
    loading,
    hydrated,
    init: async () => {
      try {
        value.set(await getter());
      } catch {
        value.set(false);
      } finally {
        hydrated.set(true);
      }
    },
    hydrate: (next: boolean) => {
      value.set(next);
      hydrated.set(true);
    },
    toggle,
  };
}
