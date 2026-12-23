/**
 * A chunk load that neither resolves nor rejects (a wedged WebView resource
 * fetch) must not leave its caller on a loading state forever: reject after
 * `ms` so the existing error/retry path takes over. The underlying load is
 * not cancelled — if it lands later its result is simply ignored here, and
 * a retry re-imports from the module cache.
 */
export function withLoadTimeout<T>(load: Promise<T>, ms: number, message: string): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeout = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new Error(message)), ms);
  });
  return Promise.race([load, timeout]).finally(() => clearTimeout(timer));
}

export const CHUNK_LOAD_TIMEOUT_MS = 15_000;
