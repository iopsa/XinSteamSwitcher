import { describe, expect, it } from "vitest";
import type { AccountRowProjection } from "../../components/PlatformAccountAdapter";
import { buildAccountSearchRows, hasActiveAccountTags, mergeGameStatsByAccount, sortAccountIds, type SearchHayCache } from "./accountPageModel";

type Row = {
  id: string;
  tags?: { id: string; name: string; color: string }[];
};

const rows = {
  tags: (row: Row) => row.tags,
} as AccountRowProjection<Row>;

describe("accountPageModel", () => {
  it("reports active tags only when a loaded account has at least one tag", () => {
    expect(hasActiveAccountTags([], rows)).toBe(false);
    expect(hasActiveAccountTags([{ id: "a" }, { id: "b", tags: [] }], rows)).toBe(false);
    expect(hasActiveAccountTags([{ id: "a", tags: [{ id: "tag1", name: "Tagged", color: "#333333" }] }], rows)).toBe(true);
  });

  it("retains other accounts when one account's game stats refresh", () => {
    const current = {
      accountA: { Game: { wins: { statValue: "1", indicatorMarkup: "" } } },
      accountB: { Game: { wins: { statValue: "2", indicatorMarkup: "" } } },
    };
    const patch = {
      accountA: { Game: { wins: { statValue: "3", indicatorMarkup: "" } } },
    };

    expect(mergeGameStatsByAccount(current, patch)).toEqual({
      accountA: patch.accountA,
      accountB: current.accountB,
    });
  });

  it("refuses to sort an empty list so no empty order gets saved", () => {
    expect(sortAccountIds([], () => undefined, rows, "alpha_asc")).toBeNull();
  });
  it("does not serve a haystack cached for a different query", () => {
    // Steam's haystack only carries the SteamID64 for id-like queries: a
    // text search first must not poison the id search that follows.
    const account = { id: "a", name: "Alpha", steamId64: "76561198000000001" };
    const projection = {
      id: (row: typeof account) => row.id,
      name: (row: typeof account) => row.name,
      accountLogin: (row: typeof account) => row.name,
      imageUrl: () => "",
      imagePending: () => false,
      manualProfileImage: () => false,
      searchHay: (row: typeof account, query: string) =>
        /^\d{5,}$/.test(query) ? `${row.name}\n${row.steamId64}` : row.name,
    } as never;
    const cache: SearchHayCache = new Map();
    const build = (query: string) =>
      buildAccountSearchRows({
        accounts: [account],
        rows: projection,
        query,
        max: 10,
        rowVersions: {},
        avatarEpoch: {},
        searchHayCache: cache,
        offlineMode: false,
        profileFallback: "",
        accountBadge: "Account",
        platformKey: "Steam",
        streamer: false,
        avatarSalt: "",
      });
    expect(build("alpha")).toHaveLength(1);
    expect(build("76561198000000001")).toHaveLength(1);
    expect(build("76561198000000002")).toHaveLength(0);
  });
});
