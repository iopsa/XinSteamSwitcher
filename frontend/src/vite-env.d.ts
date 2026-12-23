/// <reference types="svelte" />
/// <reference types="vite/client" />

/** Shared key index emitted by vite-plugin-locale-values; each locale module is a value array in this order. */
declare module "virtual:locale-keys" {
  const keys: string[]
  export default keys
}

interface WindowToastOpts {
  type: string
  title?: string
  message: string
  renderTo?: string
  duration?: number
}

interface Window {
  /** Global toast API (mirrors legacy host bridge); set while Toast.svelte is mounted. */
  notification?: {
    new: (opts: WindowToastOpts) => void
  }
  /** Boot watchdog from public/boot-watchdog.js; absent if that script failed to load. */
  __xssBoot?: {
    ready: () => void
    fail: (stage: string, error: unknown) => void
    progress: () => void
  }
}

/** Typings for Wails shortcuts bindings (see `wails-shortcuts-service` path in tsconfig / Vite alias). */
declare module "wails-shortcuts-service" {
  import type { CancellablePromise } from "@wailsio/runtime"
  import type { ShortcutResult } from "../bindings/XinSteamSwitcher/internal/shortcuts/models.js"

  export function CreateAccountShortcut(
    platformKey: string,
    uniqueID: string,
    displayName: string,
    stateSuffix: string,
    stateTitle: string,
    accountLogin: string,
  ): CancellablePromise<ShortcutResult>

  export function CreatePlatformShortcut(platformKey: string): CancellablePromise<ShortcutResult>
  export function DeletePlatformShortcut(platformKey: string): CancellablePromise<void>
  export function PlatformShortcutExists(platformKey: string): CancellablePromise<boolean>
  export function ReportSVGRenderResult(
    id: string,
    pngBase64: string,
    errMsg: string,
  ): CancellablePromise<void>
  export function ResolveAccountShortcutStem(
    platformKey: string,
    uniqueID: string,
    displayName: string,
    accountLogin: string,
  ): CancellablePromise<string>
}
