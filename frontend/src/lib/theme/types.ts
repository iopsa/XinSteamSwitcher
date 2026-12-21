export const DEFAULT_THEME_ID = "XSS";
/** Stored id of the former upstream default (Dracula Cyan). It was also the
 *  value persisted for "never changed", so it cannot be told apart from an
 *  explicit choice: it remaps to XSS, and Dracula Cyan stays selectable
 *  under its own id for anyone who wants it back. */
export const LEGACY_DEFAULT_THEME_ID = "default";
export const CUSTOM_THEME_ACCENT_KEY = "custom";
export const WINDOWS_THEME_ACCENT_KEY = "windows";

export type ThemeAccentOption = {
  id: string;
  label: string;
  color: string;
};

export type ResolvedThemeAccent = ThemeAccentOption & {
  isCustom: boolean;
};

export type ThemeOption = {
  id: string;
  label: string;
  googleFontsCss: string | null;
  backgroundUrl: string | null;
  defaultAccentColor: string;
  defaultAccentKey: string;
  accents: ThemeAccentOption[];
};

export const DEFAULT_THEME_OPTION: ThemeOption = {
  id: DEFAULT_THEME_ID,
  label: "XSS (Default)",
  googleFontsCss: null,
  backgroundUrl: null,
  defaultAccentColor: "#fe771e",
  defaultAccentKey: "slash-orange",
  accents: [
    { id: "slash-orange", label: "Slash Orange", color: "#fe771e" },
    { id: "ember", label: "Ember", color: "#ff8a3d" },
    { id: "amber", label: "Amber", color: "#fbbf24" },
    { id: "white", label: "White", color: "#f5f5f5" },
    { id: "green", label: "Green", color: "#57d977" },
    { id: "red", label: "Red", color: "#ff6b5e" },
    { id: "purple", label: "Purple", color: "#b79cff" },
    { id: "cyan", label: "Cyan", color: "#6fd3e7" },
  ],
};
