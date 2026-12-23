import type { Component } from "svelte";
import type { Route } from "../stores/routeCodec";

type PageModule = { default: Component<any> };

function cacheKey(route: Route): string {
  return route.page;
}

function loaderFor(route: Route): () => Promise<PageModule> {
  switch (route.page) {
    case "settings":
      return () => import("../pages/Settings.svelte");
    case "preview-css":
      return () => import("../pages/PreviewCss.svelte");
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

/** Load a page module, deduplicating concurrent requests. */
export function loadPageModule(route: Route): Promise<PageModule> {
  const key = cacheKey(route);
  let cached = pageCache.get(key);
  if (!cached) {
    cached = loaderFor(route)();
    pageCache.set(key, cached);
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
  void import("../components/ThemeSettings.svelte");
  void import("../components/SystemSettings.svelte");
}
