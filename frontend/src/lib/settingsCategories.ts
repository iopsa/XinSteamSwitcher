/** Sidebar categories for the settings pages (Concept 2 layout). */
export interface SettingsCategory {
  id: string;
  labelKey: string;
  descKey: string;
  /** 24x24 SVG path, filled. */
  icon: string;
}

export const settingsCategories: SettingsCategory[] = [
  {
    id: "appearance",
    labelKey: "Settings_Category_Appearance",
    descKey: "Settings_Category_Appearance_Desc",
    icon: "M12 3a9 9 0 1 0 9 9c0-.46-.04-.92-.1-1.36a5.39 5.39 0 0 1-4.4 2.26 5.4 5.4 0 0 1-5.4-5.4c0-1.81.89-3.42 2.26-4.4C12.92 3.04 12.46 3 12 3Z",
  },
  {
    id: "behavior",
    labelKey: "Settings_Category_Behavior",
    descKey: "Settings_Category_Behavior_Desc",
    icon: "M19.14 12.94a7.07 7.07 0 0 0 0-1.88l2.03-1.58a.49.49 0 0 0 .12-.64l-1.92-3.32a.49.49 0 0 0-.59-.22l-2.39.96a7.03 7.03 0 0 0-1.62-.94l-.36-2.54a.48.48 0 0 0-.47-.41h-3.84a.48.48 0 0 0-.47.41l-.36 2.54a7.03 7.03 0 0 0-1.62.94l-2.39-.96a.49.49 0 0 0-.59.22L2.74 8.84a.48.48 0 0 0 .12.64l2.03 1.58a7.07 7.07 0 0 0 0 1.88l-2.03 1.58a.49.49 0 0 0-.12.64l1.92 3.32c.14.24.42.34.59.22l2.39-.96c.49.38 1.03.7 1.62.94l.36 2.54c.05.24.24.41.48.41h3.84c.24 0 .44-.17.47-.41l.36-2.54a7.03 7.03 0 0 0 1.62-.94l2.39.96c.22.1.45 0 .59-.22l1.92-3.32a.49.49 0 0 0-.12-.64l-2.01-1.58ZM12 15.6A3.6 3.6 0 1 1 15.6 12 3.6 3.6 0 0 1 12 15.6Z",
  },
  {
    id: "security",
    labelKey: "Settings_Category_SecurityPrivacy",
    descKey: "Settings_Category_SecurityPrivacy_Desc",
    icon: "M12 1 3 5v6c0 5.55 3.84 10.74 9 12 5.16-1.26 9-6.45 9-12V5l-9-4Zm-2 16-4-4 1.41-1.41L10 14.17l6.59-6.59L18 9l-8 8Z",
  },
  {
    id: "steam",
    labelKey: "Settings_Category_Steam",
    descKey: "Settings_Category_Steam_Desc",
    icon: "M8 5v14l11-7L8 5Z",
  },
  {
    id: "guard",
    labelKey: "Settings_Category_SteamGuard",
    descKey: "Settings_Category_SteamGuard_Desc",
    icon: "M12 17a2 2 0 0 0 2-2c0-.74-.4-1.38-1-1.72V10a1 1 0 1 0-2 0v3.28c-.6.34-1 .98-1 1.72a2 2 0 0 0 2 2Zm6-9h-1V6a5 5 0 0 0-10 0v2H6a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V10a2 2 0 0 0-2-2Zm-9-2a3 3 0 0 1 6 0v2H9V6Z",
  },
  {
    id: "tools",
    labelKey: "Settings_Category_Tools",
    descKey: "Settings_Category_Tools_Desc",
    icon: "M22.7 19 13.6 9.9a6 6 0 0 0-7.5-7.5l3.2 3.2-2.8 2.8-3.2-3.2a6 6 0 0 0 7.5 7.5l9.1 9.1a2.12 2.12 0 0 0 3-3l-.2.2Z",
  },
];
