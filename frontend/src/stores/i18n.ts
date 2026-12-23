import { derived, writable } from "svelte/store";
import localeKeys from "virtual:locale-keys";
import { zipMessages } from "../lib/localeMessages";

// English is the only UI language.
export const locale = writable("en-US");
const messages = writable<Record<string, string>>({});

function interpolate(template: string, vars?: Record<string, string | number>) {
  if (!vars) return template;
  return template.replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? `{${k}}`));
}

export const t = derived(
  messages,
  ($m) => (key: string, vars?: Record<string, string | number>) =>
    interpolate($m[key] ?? key, vars),
);

export async function initI18n() {
  const mod = (await import("../Resources/en-US.json")) as unknown as {
    default: (string | null)[];
  };
  messages.set(zipMessages(localeKeys, mod.default));
  locale.set("en-US");
  if (typeof document !== "undefined") {
    document.documentElement.setAttribute("dir", "ltr");
    document.documentElement.setAttribute("lang", "en-US");
  }
}
