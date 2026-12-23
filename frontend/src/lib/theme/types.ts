export const DEFAULT_THEME_ID = "Dark";
/** Stored id of the former upstream default. Any stored id that is not a
 *  current theme (Dark/Light) — including every removed theme — remaps to
 *  Dark; see normalizeStoredThemeId. */
export const LEGACY_DEFAULT_THEME_ID = "default";

export type ThemeOption = {
  id: string;
  label: string;
  /** The theme's fixed accent colour, applied as the accent overlay on
   *  init and on every Dark/Light flip. There is no accent picker. */
  defaultAccentColor: string;
};

export const DEFAULT_THEME_OPTION: ThemeOption = {
  id: DEFAULT_THEME_ID,
  label: "Dark",
  defaultAccentColor: "#fe771e",
};
