import { derived, get, writable, type Readable, type Writable } from "svelte/store";
import { pushToast } from "../stores/toast";
import { formatWailsError, formatToastWithError } from "./formatWailsError";
import { t } from "../stores/i18n";

export interface ToggleController
  extends Readable<{ value: boolean; loading: boolean; hydrated: boolean; error: boolean }> {
  value: Writable<boolean>;
  loading: Writable<boolean>;
  /** False until the backend value is known; the toggle must stay disabled. */
  hydrated: Writable<boolean>;
  /** True when the backend value could not be read at all. */
  error: Writable<boolean>;
  init: () => Promise<void>;
  /**
   * Record a value read elsewhere (e.g. a settings snapshot) as hydrated.
   * `force` is for a re-read the toggle itself requested after its setter
   * settled: the mid-toggle guard would otherwise refuse it and strand the
   * optimistic value (the desktop-shortcut rollback never landed).
   */
  hydrate: (value: boolean, force?: boolean) => void;
  toggle: () => Promise<void>;
}

export type ToggleOptions = {
  guard?: () => boolean;
  /** Success toast text for the new value, replacing the generic saved-item one. */
  successMessage?: (value: boolean) => string;
  /**
   * The setter has a side effect beyond saving the flag (registering the
   * protocol handler, writing the autostart entry): on failure, roll the UI
   * back and then re-read the backend, adopting its value as truth. A setter
   * that saved the flag before its side effect failed would otherwise leave
   * the box showing the old state while the saved setting says the new one.
   */
  verifyOnError?: boolean;
};

/**
 * Creates a reactive toggle for a boolean application setting.
 *
 * @param getter  Function that fetches the current state from the backend.
 * @param setter  Function that persists the new state to the backend.
 * @param toastLabel  The translated label to show in success toasts.
 * @param options  Optional guard / toast / verify-on-error behaviour.
 */
export function createToggle(
  getter: () => Promise<boolean>,
  setter: (value: boolean) => Promise<void>,
  toastLabel: string,
  options?: ToggleOptions | (() => boolean),
): ToggleController {
  const opts: ToggleOptions = typeof options === "function" ? { guard: options } : options ?? {};
  const value = writable(false);
  const loading = writable(false);
  const hydrated = writable(false);
  const error = writable(false);
  // Bumped by every authoritative write (hydrate, toggle). An init() read
  // that started before one of those must not land afterwards and overwrite
  // it with the stale value it fetched — that un-rolled-back a failed
  // protocol/autostart toggle and re-showed a state that was never saved.
  let generation = 0;

  const store = derived(
    [value, loading, hydrated, error],
    ([$value, $loading, $hydrated, $error]) => ({
      value: $value,
      loading: $loading,
      hydrated: $hydrated,
      error: $error,
    }),
  );

  const toggle = async () => {
    // Before hydration `value` is just the false default: flipping it would
    // save the opposite of a state nobody has read yet.
    if (!get(hydrated) || get(loading) || (opts.guard && !opts.guard())) return;
    const prev = get(value);
    const next = !prev;
    const gen = ++generation;
    loading.set(true);
    /* Optimistic, then revert on failure. The browser has already flipped the
       checkbox and the input is rendered one-way from this store, so leaving the
       store untouched would strand the box showing a state that was never saved. */
    value.set(next);
    try {
      await setter(next);
      pushToast({
        type: "success",
        message: opts.successMessage
          ? opts.successMessage(next)
          : get(t)("Toast_SavedItem", { item: toastLabel }),
        duration: opts.successMessage ? 6000 : 4000,
      });
    } catch (e) {
      // Roll back first, so the box never sits on the unsaved state, then
      // (for side-effect setters) confirm against the backend.
      if (generation === gen) value.set(prev);
      pushToast({
        type: "error",
        message: formatToastWithError(get(t)("Toast_SaveFailed"), e) || formatWailsError(e),
        duration: 8000,
      });
      if (opts.verifyOnError && generation === gen) {
        try {
          const truth = await getter();
          if (generation === gen) value.set(truth);
        } catch {
          /* Keep the rolled-back value; the error toast already reported. */
        }
      }
    } finally {
      loading.set(false);
    }
  };

  return {
    subscribe: store.subscribe,
    value,
    loading,
    hydrated,
    error,
    init: async () => {
      const gen = generation;
      try {
        const fetched = await getter();
        if (generation !== gen) return;
        value.set(fetched);
        error.set(false);
        hydrated.set(true);
      } catch {
        if (generation !== gen) return;
        // Not hydrated: `value` is still the false default, and presenting
        // it as the saved state (editable!) would let a flip overwrite a
        // setting nobody managed to read.
        error.set(true);
      }
    },
    hydrate: (next: boolean, force = false) => {
      // A snapshot landing mid-toggle describes the pre-toggle backend; it
      // must not overwrite the optimistic value or its rollback.
      if (get(loading) && !force) return;
      generation += 1;
      value.set(next);
      error.set(false);
      hydrated.set(true);
    },
    toggle,
  };
}
