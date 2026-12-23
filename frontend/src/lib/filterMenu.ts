import { get } from "svelte/store";
import { t } from "../stores/i18n";
import { openSearchOverlay } from "../stores/searchOverlay";
import { triggerPlatformSort, type PlatformSortKind } from "../stores/platformListSort";
import type { MenuItemDef } from "../stores/contextMenu";

type Translate = (key: string, params?: Record<string, unknown>) => string;

/**
 * Steam accounts carry both a display name and an account name, so its alphabetical
 * entries stay clickable as-is and nest the by-username variant underneath.
 */
function alphaSortChildren(tr: Translate): MenuItemDef[] {
  return [
    {
      label: tr("Filter_Sort_AZ"),
      action: () => triggerPlatformSort("alpha_asc"),
      children: [
        {
          label: tr("Filter_Sort_AZ"),
          action: () => triggerPlatformSort("alpha_asc"),
        },
        {
          label: tr("Filter_Sort_Username"),
          action: () => triggerPlatformSort("steam_user_asc"),
        },
      ],
    },
    {
      label: tr("Filter_Sort_ZA"),
      action: () => triggerPlatformSort("alpha_desc"),
      children: [
        {
          label: tr("Filter_Sort_ZA"),
          action: () => triggerPlatformSort("alpha_desc"),
        },
        {
          label: tr("Filter_Sort_Username"),
          action: () => triggerPlatformSort("steam_user_desc"),
        },
      ],
    },
  ];
}

/**
 * Flat sort choices for the Steam settings "Sort accounts" dropdown — the
 * reachable path since the action bar's Filter button was removed. The
 * nested menu below stays for context-menu use.
 */
export const SORT_OPTIONS: { kind: PlatformSortKind; labelKey: string }[] = [
  { kind: "alpha_asc", labelKey: "Filter_Sort_AZ" },
  { kind: "alpha_desc", labelKey: "Filter_Sort_ZA" },
  { kind: "steam_user_asc", labelKey: "Filter_Sort_AZ_Username" },
  { kind: "steam_user_desc", labelKey: "Filter_Sort_ZA_Username" },
  { kind: "lastused_new_old", labelKey: "Filter_Sort_LastUsed_NewOld" },
  { kind: "lastused_old_new", labelKey: "Filter_Sort_LastUsed_OldNew" },
];

/** Search and Sort By, as a nested context menu. */
export function buildFilterMenuItems(): MenuItemDef[] {
  const tr = get(t) as Translate;
  const sortChildren: MenuItemDef[] = [
    ...alphaSortChildren(tr),
    {
      label: tr("Filter_Sort_LastUsed"),
      children: [
        {
          label: tr("Filter_Sort_NewOld"),
          action: () => triggerPlatformSort("lastused_new_old"),
        },
        {
          label: tr("Filter_Sort_OldNew"),
          action: () => triggerPlatformSort("lastused_old_new"),
        },
      ],
    },
  ];

  return [
    {
      label: tr("Filter_Search"),
      action: () => openSearchOverlay(""),
    },
    {
      label: tr("Filter_SortBy"),
      children: sortChildren,
    },
  ];
}
