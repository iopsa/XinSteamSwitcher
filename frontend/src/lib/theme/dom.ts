import modalPrimaryCss from "../../styles/modal-primary.scss?inline";
import { getThemeOptionById } from "./catalog";
import { buildAccentOverlayCss } from "./color";

const OVERLAY_STYLE_ATTR = "data-xss-theme-overlay";
const ACCENT_OVERLAY_STYLE_ID = "xss-theme-accent-overlay";
const ACCENT_OVERLAY_STYLE_ATTR = "data-xss-theme-accent-overlay";
const MODAL_PRIMARY_STYLE_ID = "xss-modal-primary-overlay";
const MODAL_PRIMARY_STYLE_ATTR = "data-xss-modal-primary-overlay";

export function removeThemeOverlay(): void {
  if (typeof document === "undefined") {
    return;
  }
  document.querySelectorAll(`style[${OVERLAY_STYLE_ATTR}]`).forEach((node) => node.remove());
}

export function removeAccentOverlay(): void {
  if (typeof document === "undefined") {
    return;
  }
  document.querySelectorAll(`style[${ACCENT_OVERLAY_STYLE_ATTR}]`).forEach((node) => node.remove());
}

export function applyAccentOverlay(color: string | null): void {
  removeAccentOverlay();
  if (typeof document === "undefined" || !color) {
    syncModalPrimaryStyles();
    return;
  }
  const style = document.createElement("style");
  style.id = ACCENT_OVERLAY_STYLE_ID;
  style.setAttribute(ACCENT_OVERLAY_STYLE_ATTR, "");
  style.textContent = buildAccentOverlayCss(color);
  document.head.appendChild(style);
  syncModalPrimaryStyles();
}

/**
 * Applies the theme's fixed accent (its info.yaml accent, #fe771e for
 * Dark and Light) as the accent overlay. Called on init and on every
 * Dark/Light flip; there is no user-selectable accent any more.
 */
export function applyThemeAccent(themeId: string): void {
  applyAccentOverlay(getThemeOptionById(themeId).defaultAccentColor);
}

function syncModalPrimaryStyles(): void {
  if (typeof document === "undefined") {
    return;
  }
  let style = document.getElementById(MODAL_PRIMARY_STYLE_ID) as HTMLStyleElement | null;
  if (!style) {
    style = document.createElement("style");
    style.id = MODAL_PRIMARY_STYLE_ID;
    style.setAttribute(MODAL_PRIMARY_STYLE_ATTR, "");
    style.textContent = modalPrimaryCss;
  }
  document.head.appendChild(style);
}
