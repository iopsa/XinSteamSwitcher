/**
 * The destinations a Steam Guard session window can be opened on.
 *
 * Go holds the same closed set and derives the URL from it, so only the name
 * crosses the boundary. Adding one means adding it there too; a name this side
 * alone is refused rather than opened.
 */
export type SteamBrowserSite = "store" | "community" | "chat";
