import type { Component } from "svelte";
import type { Route } from "../stores/routeCodec";
import { CHUNK_LOAD_TIMEOUT_MS, withLoadTimeout } from "./loadTimeout";

type PageModule = { default: Component<any> };

function cacheKey(route: Route): string {
  return route.page;
}

function loaderFor(route: Route): () => Promise<PageModule> {
  switch (route.page) {
    case "settings":
      return () => import("../pages/Settings.svelte");
    case "platform":
      return () => import("../pages/PlatformSteam.svelte");
    case "platform-settings":
      return () => import("../pages/PlatformSettings.svelte");
    case "steam-advanced-clearing":
      return () => import("../pages/SteamAdvancedClearing.svelte");
    case "steam-confirmations":
      return () => import("../pages/SteamConfirmations.svelte");
    case "steam-server-picker":
      return () => import("../pages/SteamServerPicker.svelte");
    case "steam-browser":
      return () => import("../pages/SteamBrowser.svelte");
  }
}

const pageCache = new Map<string, Promise<PageModule>>();

/**
 * Load a page module, deduplicating concurrent requests. A failed load is
 * evicted: caching the rejection would make every later visit (and every
 * Retry button) fail with the same stale error until the app restarts.
 */
export function loadPageModule(route: Route): Promise<PageModule> {
  const key = cacheKey(route);
  let cached = pageCache.get(key);
  if (!cached) {
    // Timed out like a failed load (and evicted below): a hung chunk used to
    // sit on "Loading…" forever with no Retry ever offered.
    cached = withLoadTimeout(loaderFor(route)(), CHUNK_LOAD_TIMEOUT_MS, "Page chunk timed out");
    pageCache.set(key, cached);
    cached.catch(() => {
      if (pageCache.get(key) === cached) pageCache.delete(key);
    });
  }
  return cached;
}

/** Warm the cache for a route without navigating. */
export function prefetchPage(route: Route): void {
  void loadPageModule(route);
}

/** Prefetch routes users open often from the Steam account page. */
export function prefetchCommonPages(): void {
  prefetchPage({ page: "settings" });
  // Prefetch failures are not errors yet - the real navigation retries and
  // reports there - but they must not surface as unhandled rejections.
  void import("../components/ThemeSettings.svelte").catch(() => {});
  void import("../components/SystemSettings.svelte").catch(() => {});
}
