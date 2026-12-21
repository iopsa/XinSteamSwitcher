import { get } from "svelte/store";
import { t } from "../stores/i18n";
import { openSearchOverlay } from "../stores/searchOverlay";
import { triggerPlatformSort } from "../stores/platformListSort";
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
 * Search and Sort By, shared by the action bar's Filter button and the right-click
 * menu on empty space in the account list.
 */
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
