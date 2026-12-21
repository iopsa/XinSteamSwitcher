/**
 * Steam is the only platform, so the platform routes carry no choice: they
 * exist to keep the account page and its settings distinct, and any legacy
 * hash naming another platform (or the old home / manage-platforms pages)
 * lands on Steam instead of a page that no longer exists.
 */
export type Route =
  | { page: "settings" }
  | { page: "preview-css" }
  | { page: "platform"; platformName: string }
  | { page: "platform-settings"; platformName: string }
  | { page: "steam-advanced-clearing" }
  | { page: "steam-confirmations" }
  | { page: "steam-server-picker" }
  | { page: "steam-browser"; sessionId: string };

export const STEAM_ROUTE: Route = { page: "platform", platformName: "Steam" };

export function serializeRoute(r: Route): string {
  switch (r.page) {
    case "settings":
      return "#/settings";
    case "preview-css":
      return "#/preview-css";
    case "platform":
      return "#/platform/Steam";
    case "platform-settings":
      return "#/platform-settings/Steam";
    case "steam-advanced-clearing":
      return "#/steam/advanced-clearing";
    case "steam-confirmations":
      return "#/steam/confirmations";
    case "steam-server-picker":
      return "#/steam/server-picker";
    case "steam-browser":
      return "#/steam/browser/" + encodeURIComponent(r.sessionId);
    default:
      return "#/platform/Steam";
  }
}

type RouteParser = (parts: string[]) => Route | null;

const ROUTE_PARSERS: Record<string, RouteParser> = {
  "":                  () => STEAM_ROUTE,
  home:                () => STEAM_ROUTE,
  settings:            () => ({ page: "settings" }),
  "preview-css":       () => ({ page: "preview-css" }),
  test:                () => ({ page: "preview-css" }),
  "manage-platforms":   () => STEAM_ROUTE,
  platform:             () => STEAM_ROUTE,
  "platform-settings":  () => ({ page: "platform-settings", platformName: "Steam" }),
  steam:                (p) => {
    switch (p[1]?.toLowerCase()) {
      case "advanced-clearing": return { page: "steam-advanced-clearing" };
      case "confirmations":     return { page: "steam-confirmations" };
      case "server-picker":     return { page: "steam-server-picker" };
      // The session id names which open window this chrome belongs to, so the
      // toolbar's commands reach the right content view.
      case "browser":           return p[2] ? { page: "steam-browser", sessionId: decodeURIComponent(p[2]) } : null;
      default:                  return null;
    }
  },
};

export function parseHash(hash: string): Route | null {
  let h = (hash.startsWith("#") ? hash.slice(1) : hash).trim();
  if (!h || h === "/") return STEAM_ROUTE;

  const parts = h.split("/").filter((p) => p.length > 0);
  const head = decodeURIComponent(parts[0] || "").toLowerCase();

  const parser = ROUTE_PARSERS[head];
  return parser ? parser(parts) : null;
}

export function validateRoute(r: Route): Route {
  switch (r.page) {
    case "platform":
      return STEAM_ROUTE;
    case "platform-settings":
      return { page: "platform-settings", platformName: "Steam" };
    case "settings":
    case "preview-css":
    case "steam-advanced-clearing":
    case "steam-confirmations":
    case "steam-server-picker":
    case "steam-browser":
      return r;
    default:
      // Legacy route JSON (home, manage-platforms, another platform).
      return STEAM_ROUTE;
  }
}
