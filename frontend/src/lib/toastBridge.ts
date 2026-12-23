import * as AppEvents from "../../bindings/events/index.js";
import { Events } from "@wailsio/runtime";
import { pushToast } from "../stores/toast";

type WailsToastPayload = {
  type: string;
  title?: string;
  message: string;
  duration?: number;
};

type WindowToastOpts = {
  type: string;
  title?: string;
  message: string;
  renderTo?: string;
  duration?: number;
};

let installed = false;

/**
 * Registers the backend toast listener and `window.notification` as early as
 * the module graph allows - main.ts calls this before its async boot steps,
 * while the Toast component only mounts at the end of them. A startup toast
 * emitted in between used to land before any listener existed and vanish.
 * Payloads queue in the toast store (held until the component mounts), and
 * `i18n:` tokens are left untranslated here: i18n may not be loaded yet, so
 * the component translates at render time.
 */
export function installToastBridge(): void {
  if (installed) return;
  installed = true;

  Events.On(AppEvents.Toast, (ev) => {
    const data = ev.data;
    if (!data || typeof data !== "object") return;
    const p = data as WailsToastPayload;
    if (typeof p.message !== "string" || typeof p.type !== "string") return;
    pushToast({
      type: p.type,
      title: typeof p.title === "string" ? p.title : "",
      message: p.message,
      duration: typeof p.duration === "number" ? p.duration : undefined,
    });
  });

  window.notification = {
    new: (opts: WindowToastOpts): void => {
      if (!opts || typeof opts.message !== "string" || typeof opts.type !== "string") {
        return;
      }
      pushToast({
        type: opts.type,
        title: typeof opts.title === "string" ? opts.title : "",
        message: opts.message,
        duration: typeof opts.duration === "number" ? opts.duration : undefined,
      });
    },
  };
}
