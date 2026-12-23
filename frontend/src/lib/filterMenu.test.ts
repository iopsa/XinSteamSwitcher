import { describe, expect, it } from "vitest";
import { buildFilterMenuItems, SORT_OPTIONS } from "./filterMenu";
import { platformListSort } from "../stores/platformListSort";

/** Untranslated `t` echoes the key back, so labels assert as resource keys. */
function labels(items: { label?: string }[]): string[] {
  return items.map((item) => item.label ?? "");
}

function sortChildren() {
  const items = buildFilterMenuItems();
  return items[1]?.children ?? [];
}

describe("buildFilterMenuItems", () => {
  it("always leads with Search then Sort By", () => {
    expect(labels(buildFilterMenuItems())).toEqual([
      "Filter_Search",
      "Filter_SortBy",
    ]);
  });

  it("offers last-used ordering on the account list", () => {
    expect(labels(sortChildren())).toEqual([
      "Filter_Sort_AZ",
      "Filter_Sort_ZA",
      "Filter_Sort_LastUsed",
    ]);
  });


  // Steam rows have a display name and an account name, so both orderings nest a
  // by-username variant while the parent row stays clickable for display-name sort.
  it("nests username ordering under each alphabetical entry", () => {
    const [az, za] = sortChildren();
    expect(labels(az?.children ?? [])).toEqual(["Filter_Sort_AZ", "Filter_Sort_Username"]);
    expect(labels(za?.children ?? [])).toEqual(["Filter_Sort_ZA", "Filter_Sort_Username"]);
    expect(az?.action).toBeTypeOf("function");
    expect(za?.action).toBeTypeOf("function");
  });


  it("offers every sort kind flat for the settings dropdown", () => {
    expect(SORT_OPTIONS.map((o) => o.kind)).toEqual([
      "alpha_asc",
      "alpha_desc",
      "steam_user_asc",
      "steam_user_desc",
      "lastused_new_old",
      "lastused_old_new",
    ]);
    expect(new Set(SORT_OPTIONS.map((o) => o.labelKey)).size).toBe(SORT_OPTIONS.length);
  });
});
