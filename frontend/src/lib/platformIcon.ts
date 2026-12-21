/** Windows: <>:"/\|?* ; Unix: / ; strip all for consistent asset filenames. */
const ILLEGAL_FILENAME_CHARS = /[<>:"/\\|?*\u0000-\u001f]/g;

const TRAILING_PARENTHETICAL = /^(.*?)\s*\(([^()]+)\)$/;

/**
 * The name artwork is filed under: any trailing parenthetical removed, because
 * every install method of an app shares one icon.
 */
function platformArtworkName(name: string): string {
  const trimmed = name.trim();
  return TRAILING_PARENTHETICAL.exec(trimmed)?.[1]?.trim() || trimmed;
}

function iconFileBase(platformName: string): string {
  return platformArtworkName(platformName).replace(ILLEGAL_FILENAME_CHARS, "").trim();
}

/** Href for `<use href="...">` — same pattern as legacy Blazor (`img/platform/Name.svg#FG`). */
export function platformIconFgHref(platformName: string): string {
  const base = iconFileBase(platformName);
  return `/img/platform/${encodeURIComponent(base)}.svg#FG`;
}

/** `src` for the whole bundled platform artwork, for use as an `<img>`. */
export function platformIconSrc(platformName: string): string {
  const base = iconFileBase(platformName);
  if (!base) return "";
  return `/img/platform/${encodeURIComponent(base)}.svg`;
}
