import { describe, expect, it } from "vitest";
import { parseHash, serializeRoute, STEAM_ROUTE, validateRoute, type Route } from "./routeCodec";

describe("Steam-only routing", () => {
  it("opens the Steam platform page from the root hash", () => {
    expect(parseHash("#/")).toEqual(STEAM_ROUTE);
    expect(parseHash("")).toEqual(STEAM_ROUTE);
    expect(serializeRoute(STEAM_ROUTE)).toBe("#/platform/Steam");
  });

  it.each(["#/home", "#/manage-platforms", "#/platform/Epic%20Games", "#/platform/Discord", "#/preview-css", "#/test"])(
    "redirects legacy hash %s to Steam",
    (hash) => {
      expect(parseHash(hash)).toEqual(STEAM_ROUTE);
    },
  );

  it("normalizes platform-settings to Steam", () => {
    expect(parseHash("#/platform-settings/Ubisoft")).toEqual({
      page: "platform-settings",
      platformName: "Steam",
    });
    expect(validateRoute({ page: "platform", platformName: "Discord" })).toEqual(STEAM_ROUTE);
    expect(validateRoute({ page: "platform-settings", platformName: "Discord" })).toEqual({
      page: "platform-settings",
      platformName: "Steam",
    });
  });

  it("preserves explicit non-platform routes", () => {
    const route: Route = { page: "settings" };
    expect(validateRoute(route)).toBe(route);
  });
});

describe("Steam confirmations route", () => {
  it("round-trips the singleton window route without account data in the URL", () => {
    const route: Route = { page: "steam-confirmations" };
    expect(serializeRoute(route)).toBe("#/steam/confirmations");
    expect(parseHash("#/steam/confirmations")).toEqual(route);
  });
});
