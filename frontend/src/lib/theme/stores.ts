import { writable } from "svelte/store";
import { DEFAULT_THEME_ID } from "./types";

export const currentThemeId = writable<string>(DEFAULT_THEME_ID);
