<script lang="ts">
  import * as AppEvents from "../../bindings/events/index.js";
  import { onDestroy, onMount } from "svelte";
  import { get } from "svelte/store";
  import { Events } from "@wailsio/runtime";
  import { fileDropInterceptor, backgroundZoneInterceptor, accountProfileImageDropActive } from "../stores/fileDrop";
  import type { FileDropContext, FileDropTargetDetails } from "../stores/fileDrop";
  import { getDragFileCategory } from "../lib/profileImageDrop";
  import { handleSteamGuardDrop } from "../stores/steamGuardDrop";
  import { securityGateClosed } from "../stores/security";

  const FILES_DROPPED = AppEvents.FilesDropped;

  let offFilesDropped: (() => void) | undefined;

  // Clear any retained drop cue the moment the gate closes.
  $: if ($securityGateClosed) accountProfileImageDropActive.set(false);

  function hasFilesType(e: DragEvent): boolean {
    const types = e.dataTransfer?.types;
    if (!types) {
      return false;
    }
    return Array.from(types as unknown as Iterable<string>).includes("Files");
  }

  function dropHandlersActive(): boolean {
    // Behind the app lock nothing may be dropped into the app: a maFile
    // import, a QR approval or a profile image landing while locked would
    // act on accounts the lock exists to protect.
    if (get(securityGateClosed)) return false;
    return (
      get(fileDropInterceptor) !== null ||
      get(backgroundZoneInterceptor) !== null
    );
  }

  function onDragEnter(e: DragEvent): void {
    if (!hasFilesType(e) || !dropHandlersActive()) {
      return;
    }
    e.preventDefault();
    const rel = e.relatedTarget as Node | null;
    if (rel === null || !document.documentElement.contains(rel)) {
      const rowCue = get(fileDropInterceptor) !== null && getDragFileCategory(e.dataTransfer) === "image";
      accountProfileImageDropActive.set(rowCue);
    }
  }

  function onDragLeave(e: DragEvent): void {
    if (!hasFilesType(e)) {
      return;
    }
    e.preventDefault();
    const rel = e.relatedTarget as Node | null;
    if (rel === null || !document.documentElement.contains(rel)) {
      accountProfileImageDropActive.set(false);
    }
  }

  function onDragOver(e: DragEvent): void {
    if (!hasFilesType(e) || !dropHandlersActive()) {
      return;
    }
    e.preventDefault();
    if (e.dataTransfer) {
      e.dataTransfer.dropEffect = "copy";
    }
  }

  function onDrop(e: DragEvent): void {
    if (hasFilesType(e)) {
      e.preventDefault();
    }
    accountProfileImageDropActive.set(false);
  }

  function normalizePaths(data: unknown): string[] {
    if (Array.isArray(data)) {
      return data.filter((x): x is string => typeof x === "string" && x.trim() !== "");
    }
    if (typeof data === "object" && data !== null && "files" in data) {
      return normalizePaths((data as { files?: unknown }).files);
    }
    return [];
  }

  function normalizeDropTarget(data: unknown): FileDropTargetDetails | undefined {
    if (typeof data !== "object" || data === null || !("target" in data)) {
      return undefined;
    }
    const target = (data as { target?: unknown }).target;
    if (typeof target !== "object" || target === null) {
      return undefined;
    }
    const raw = target as {
      elementId?: unknown;
      classList?: unknown;
      x?: unknown;
      y?: unknown;
    };
    return {
      elementId: typeof raw.elementId === "string" ? raw.elementId : "",
      classList: Array.isArray(raw.classList)
        ? raw.classList.filter((x): x is string => typeof x === "string")
        : [],
      x: typeof raw.x === "number" ? raw.x : 0,
      y: typeof raw.y === "number" ? raw.y : 0,
    };
  }

  onMount(() => {
    document.documentElement.addEventListener("dragenter", onDragEnter, true);
    document.documentElement.addEventListener("dragleave", onDragLeave, true);
    document.documentElement.addEventListener("dragover", onDragOver, true);
    document.documentElement.addEventListener("drop", onDrop, true);

    offFilesDropped = Events.On(FILES_DROPPED, async (ev) => {
      const paths = normalizePaths(ev.data);
      const context: FileDropContext = { target: normalizeDropTarget(ev.data) };
      accountProfileImageDropActive.set(false);
      if (paths.length === 0 || get(securityGateClosed)) {
        return;
      }
      if (await handleSteamGuardDrop(paths)) {
        return;
      }
      const bgIntercept = get(backgroundZoneInterceptor);
      if (bgIntercept) {
        try {
          if (await bgIntercept(paths, context)) {
            return;
          }
        } catch {
          /* bg zone interceptor failed — continue */
        }
      }
      const intercept = get(fileDropInterceptor);
      if (intercept) {
        try {
          await intercept(paths, context);
        } catch {
          /* interceptor failed — nothing else takes dropped files */
        }
      }
    });
  });

  onDestroy(() => {
    document.documentElement.removeEventListener("dragenter", onDragEnter, true);
    document.documentElement.removeEventListener("dragleave", onDragLeave, true);
    document.documentElement.removeEventListener("dragover", onDragOver, true);
    document.documentElement.removeEventListener("drop", onDrop, true);
    offFilesDropped?.();
  });
</script>
