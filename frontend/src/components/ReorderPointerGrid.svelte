<script lang="ts" context="module">
  /**
   * Edge autoscroll velocity for a drag pointer at `pos` inside a scroll
   * viewport spanning [start, end]: 0 away from the edges, ramping to
   * `maxSpeed` at (and past) the edge itself.
   */
  export function edgeScrollDelta(
    pos: number,
    start: number,
    end: number,
    edge = 48,
    maxSpeed = 14,
  ): number {
    if (pos < start + edge) {
      return -Math.ceil(maxSpeed * Math.min(1, (start + edge - pos) / edge));
    }
    if (pos > end - edge) {
      return Math.ceil(maxSpeed * Math.min(1, (pos - (end - edge)) / edge));
    }
    return 0;
  }
</script>

<script lang="ts">
  import { createEventDispatcher, onDestroy, onMount } from "svelte";
  import { flip } from "svelte/animate";
  import { flipMotion, staggerDelay, tileIn, tileOut } from "../lib/animation";
  import {
    insertionIndexFromTileHover,
    moveItem,
    previewSlots,
  } from "../lib/reorderList";
  import {
    nextGridNavigationId,
    type GridNavigationCell,
    type GridNavigationKey,
  } from "../lib/gridNavigation";
  import { moveFocusSpatially, type SpatialDirection } from "../lib/spatialFocus";

  /** Unique string ids; order is the canonical list. */
  export let items: string[] = [];
  /** When true, drag-reorder is disabled (e.g. while a tag filter is active). */
  export let reorderDisabled = false;
  export let dragThresholdPx = 8;
  /** Classes on the scroll/flex container (e.g. `platform_list`). */
  export let listClass = "";
  /** Classes on each draggable cell wrapper (e.g. `platform_list_item`). */
  export let itemClass = "";
  export let placeholderClass = "";
  export let ghostClass = "";
  export let ariaLabel: string | undefined = undefined;
  export let listRole: "list" | "group" | undefined = "list";
  export let itemRole: "listitem" | "button" = "listitem";
  export let itemAriaLabel: ((id: string) => string) | undefined = undefined;
  export let activeItem: string | undefined = undefined;
  export let selectOnArrow = false;

  const dispatch = createEventDispatcher<{
    reorder: { items: string[] };
    itemclick: { id: string };
  }>();

  /** Avoid stale closures in window listeners. */
  let itemsSnap: string[] = [];
  $: itemsSnap = items;

  // The drag is tracked by item identity, never by slot: the list can
  // reorder or shrink under a running drag (a refresh landing mid-drag),
  // and a captured index would then preview and drop a different tile.
  let draggingId: string | null = null;
  let dragOverIndex: number | null = null;
  $: dragFromIndex = draggingId === null ? -1 : itemsSnap.indexOf(draggingId);

  let pendingDrag: {
    pointerId: number;
    id: string;
    startX: number;
    startY: number;
    grabOffsetX: number;
    grabOffsetY: number;
    width: number;
    height: number;
    /** Live cell element — clone before the drag starts, or the node is destroyed by previewSlots. */
    cellEl: HTMLElement;
    pointerType: string;
    lastX: number;
    lastY: number;
  } | null = null;

  // Touch drags arm on long-press: a plain swipe on a card must scroll the
  // grid (touch-action: pan-y below), not pick the card up.
  let longPressTimer: ReturnType<typeof setTimeout> | null = null;
  /** True once a move/down reports buttons held; only then does a
   *  buttons=0 move prove the release happened outside the window. */
  let dragButtonsSeen = false;
  let autoScrollFrame: number | null = null;
  let lastDragPointer = { x: 0, y: 0 };

  function clearLongPress(): void {
    if (longPressTimer !== null) {
      clearTimeout(longPressTimer);
      longPressTimer = null;
    }
  }

  function stopAutoScroll(): void {
    if (autoScrollFrame !== null) {
      cancelAnimationFrame(autoScrollFrame);
      autoScrollFrame = null;
    }
  }

  function autoScrollStep(): void {
    autoScrollFrame = null;
    if (draggingId === null || !listEl) return;
    const rect = listEl.getBoundingClientRect();
    const dy = edgeScrollDelta(lastDragPointer.y, rect.top, rect.bottom);
    const dx = edgeScrollDelta(lastDragPointer.x, rect.left, rect.right);
    if (dx !== 0 || dy !== 0) {
      // jsdom (and any webview without Element.scrollBy) must not throw
      // out of the rAF loop as an unhandled error; scroll offsets are the
      // same movement without the convenience method.
      if (typeof listEl.scrollBy === "function") {
        listEl.scrollBy(dx, dy);
      } else {
        listEl.scrollLeft += dx;
        listEl.scrollTop += dy;
      }
      // The tiles moved under a stationary pointer: re-hit-test so the gap
      // follows the scroll instead of waiting for the next pointermove.
      hitTestDragOver(lastDragPointer.x, lastDragPointer.y);
    }
    autoScrollFrame = requestAnimationFrame(autoScrollStep);
  }

  function startAutoScroll(): void {
    stopAutoScroll();
    autoScrollFrame = requestAnimationFrame(autoScrollStep);
  }

  /** Deep clone of the dragged cell for the floating ghost (pixel-accurate to the real tile). */
  let dragVisualClone: HTMLElement | null = null;

  let ghostX = 0;
  let ghostY = 0;
  let ghostW = 0;
  let ghostH = 0;

  let listEl: HTMLDivElement | null = null;
  let localActiveId = "";
  let activeGridId = "";

  $: activeGridId =
    activeItem && itemsSnap.includes(activeItem)
      ? activeItem
      : localActiveId && itemsSnap.includes(localActiveId)
        ? localActiveId
        : (itemsSnap[0] ?? "");

  $: displaySlots =
    draggingId === null || dragFromIndex < 0
      ? itemsSnap.map((id): string | null => id)
      : previewSlots(
          itemsSnap,
          dragFromIndex,
          Math.max(0, Math.min(dragOverIndex ?? dragFromIndex, itemsSnap.length - 1)),
        );

  let suppressNextClick = false;
  /** If no synthetic post-drag click fires, expire suppress so the next real click is not eaten. */
  let suppressClickExpire: ReturnType<typeof setTimeout> | null = null;

  /**
   * The dragged tile is destroyed while a drag runs - `previewSlots` swaps it for
   * a gap - and rebuilt on drop; without this it would play its full staggered
   * entrance at the moment it lands.
   */
  let suppressEntry = false;
  let suppressEntryExpire: ReturnType<typeof setTimeout> | null = null;

  function suppressEntryForDrop(): void {
    if (suppressEntryExpire) clearTimeout(suppressEntryExpire);
    suppressEntry = true;
    suppressEntryExpire = setTimeout(() => {
      suppressEntry = false;
      suppressEntryExpire = null;
    }, 0);
  }

  /* Reflow is only worth animating once the layout is settled: mid-drag the
     slots shuffle on every pointer move, and hit-testing reads the rects that
     an in-flight animation would be moving. */
  $: flipParams = flipMotion({ enabled: draggingId === null });
  $: tileMotion = draggingId === null && !suppressEntry;

  function armSuppressClickAfterDrag(): void {
    if (suppressClickExpire) {
      clearTimeout(suppressClickExpire);
      suppressClickExpire = null;
    }
    suppressNextClick = true;
    suppressClickExpire = setTimeout(() => {
      suppressNextClick = false;
      suppressClickExpire = null;
    }, 0);
  }

  function hitTestDragOver(clientX: number, clientY: number): void {
    if (draggingId === null || !listEl) return;
    if (typeof document.elementFromPoint !== "function") return;
    const el = document.elementFromPoint(clientX, clientY);
    const cell = el?.closest("[data-dnd-cell]");
    if (!cell || !listEl.contains(cell)) return;
    const isGap = (cell as HTMLElement).dataset.dndGap === "true";
    if (isGap) {
      const visual = Number((cell as HTMLElement).dataset.dndVisual);
      if (!Number.isNaN(visual)) dragOverIndex = visual;
      return;
    }
    const id = (cell as HTMLElement).dataset.dndName ?? "";
    if (!id) return;
    dragOverIndex = insertionIndexFromTileHover(
      itemsSnap,
      dragFromIndex,
      id,
      clientX,
      cell as HTMLElement,
    );
  }

  function stripCellForGhostClone(el: HTMLElement): void {
    el.removeAttribute("data-dnd-cell");
    el.removeAttribute("data-dnd-visual");
    el.removeAttribute("data-dnd-name");
    el.removeAttribute("tabindex");
    el.removeAttribute("role");
    el.removeAttribute("aria-label");
    el.classList.remove("reorder-pointer-grid__cell");
    el.style.cursor = "grabbing";
    el.style.width = "100%";
    el.style.height = "100%";
    el.style.boxSizing = "border-box";
    /* Grid layout margins (e.g. .platform_list_item { margin: 10px }) must not apply inside the fixed-size ghost. */
    el.style.margin = "0";
    el.style.maxWidth = "none";
    el.style.maxHeight = "none";
    /* A tile grabbed mid-entrance still carries that transition's inline
       transform and opacity; cloned as-is they would offset or dim the ghost. */
    el.style.transform = "none";
    el.style.opacity = "1";
    // Avoid duplicate ids / radio group side effects in the floating copy
    el.querySelectorAll("input").forEach((n) => n.remove());
    el.querySelectorAll("[id]").forEach((n) => n.removeAttribute("id"));
    el.querySelectorAll("label[for]").forEach((n) => n.removeAttribute("for"));
  }

  function beginPointerDrag(
    e: PointerEvent,
    pd: NonNullable<typeof pendingDrag>,
  ): void {
    const visual = pd.cellEl.cloneNode(true) as HTMLElement;
    stripCellForGhostClone(visual);
    dragVisualClone = visual;

    draggingId = pd.id;
    dragOverIndex = itemsSnap.indexOf(pd.id);
    ghostW = pd.width;
    ghostH = pd.height;
    ghostX = e.clientX - pd.grabOffsetX;
    ghostY = e.clientY - pd.grabOffsetY;
    document.body.style.userSelect = "none";
    document.body.dataset.dragging = "true";
    lastDragPointer = { x: e.clientX, y: e.clientY };
    // Capture on the list (the dragged cell is swapped for a gap): the
    // pointerup then still arrives after a release outside the window,
    // instead of the drag being cancelled by mouseleave the moment the
    // pointer crosses the window edge during edge autoscroll.
    try {
      listEl?.setPointerCapture?.(pd.pointerId);
    } catch {
      // Pointer already gone; the buttons=0 move guard still ends it.
    }
    startAutoScroll();
  }

  function endPointerDrag(commit: boolean): void {
    dragButtonsSeen = false;
    clearLongPress();
    stopAutoScroll();
    if (pendingDrag && draggingId === null) {
      pendingDrag = null;
      return;
    }
    if (draggingId !== null) {
      // Resolve the slot from identity at drop time; a tile that vanished
      // mid-drag commits nothing.
      const from = itemsSnap.indexOf(draggingId);
      const to = Math.max(0, Math.min(dragOverIndex ?? from, itemsSnap.length - 1));
      armSuppressClickAfterDrag();
      suppressEntryForDrop();
      dragOverIndex = null;
      pendingDrag = null;
      draggingId = null;
      dragVisualClone = null;
      document.body.style.userSelect = "";
      delete document.body.dataset.dragging;
      if (commit && from >= 0 && from !== to) {
        dispatch("reorder", { items: moveItem(itemsSnap, from, to) });
      }
    } else {
      pendingDrag = null;
    }
  }

  function onWindowPointerMove(e: PointerEvent): void {
    if (!pendingDrag && draggingId === null) return;
    // Released outside the window: no pointerup ever arrives, and the next
    // move back inside reports no buttons held. That drag is over - cancel
    // it instead of letting a later, unrelated pointerup commit the drop.
    if (e.buttons > 0) dragButtonsSeen = true;
    if ((draggingId !== null || pendingDrag) && e.pointerType === "mouse" && e.buttons === 0 && dragButtonsSeen) {
      cancelDrag();
      return;
    }
    // A second finger/pen must not steer (or end) the first pointer's drag.
    if (pendingDrag && e.pointerId !== pendingDrag.pointerId) return;

    if (pendingDrag && draggingId === null) {
      pendingDrag.lastX = e.clientX;
      pendingDrag.lastY = e.clientY;
      const dx = e.clientX - pendingDrag.startX;
      const dy = e.clientY - pendingDrag.startY;
      if (dx * dx + dy * dy < dragThresholdPx * dragThresholdPx) return;
      if (pendingDrag.pointerType === "touch") {
        // Moved before the long-press armed: this is a scroll, not a drag.
        clearLongPress();
        pendingDrag = null;
        return;
      }
      beginPointerDrag(e, pendingDrag);
      // The gap it just opened is not in the document until Svelte flushes, so
      // hit-testing now reads the pre-drag layout. beginPointerDrag has already
      // placed the ghost, and the next move is a frame away.
      return;
    }

    if (draggingId !== null && pendingDrag) {
      lastDragPointer = { x: e.clientX, y: e.clientY };
      ghostX = e.clientX - pendingDrag.grabOffsetX;
      ghostY = e.clientY - pendingDrag.grabOffsetY;
      hitTestDragOver(e.clientX, e.clientY);
    }
  }

  function onWindowPointerUp(e: PointerEvent): void {
    if (pendingDrag && e.pointerId !== pendingDrag.pointerId) return;
    if (pendingDrag && draggingId === null) {
      pendingDrag = null;
      return;
    }
    endPointerDrag(true);
  }

  function onWindowPointerCancel(e: PointerEvent): void {
    if (pendingDrag && e.pointerId !== pendingDrag.pointerId) return;
    endPointerDrag(false);
  }

  function onWindowKeyDown(e: KeyboardEvent): void {
    if (e.key !== "Escape") return;
    if (draggingId === null && !pendingDrag) return;
    e.preventDefault();
    cancelDrag();
  }

  /**
   * Abandons any pending or running drag without committing. Window blur
   * (Alt-Tab mid-drag) and the page hiding both swallow the pointerup that
   * would have ended it; without this the ghost, the gap and
   * `user-select: none` stayed wedged until the next pointerdown.
   */
  function cancelDrag(): void {
    if (draggingId === null && !pendingDrag) return;
    dragButtonsSeen = false;
    clearLongPress();
    stopAutoScroll();
    suppressEntryForDrop();
    dragOverIndex = null;
    pendingDrag = null;
    draggingId = null;
    dragVisualClone = null;
    document.body.style.userSelect = "";
    delete document.body.dataset.dragging;
    armSuppressClickAfterDrag();
  }

  function onCellPointerDown(e: PointerEvent, id: string): void {
    if (reorderDisabled) {
      return;
    }
    if (e.button !== 0) return;
    // One drag at a time: a second pointerdown used to overwrite the pending
    // drag, orphaning the first pointer's long-press/move handling.
    if (pendingDrag || draggingId !== null) return;
    if (!itemsSnap.includes(id)) return;
    dragButtonsSeen = e.buttons > 0;
    const el = e.currentTarget as HTMLElement;
    const r = el.getBoundingClientRect();
    pendingDrag = {
      pointerId: e.pointerId,
      id,
      startX: e.clientX,
      startY: e.clientY,
      grabOffsetX: e.clientX - r.left,
      grabOffsetY: e.clientY - r.top,
      width: r.width,
      height: r.height,
      cellEl: e.currentTarget as HTMLElement,
      pointerType: e.pointerType,
      lastX: e.clientX,
      lastY: e.clientY,
    };
    if (e.pointerType === "touch") {
      clearLongPress();
      const pd = pendingDrag;
      longPressTimer = setTimeout(() => {
        longPressTimer = null;
        if (pendingDrag !== pd || draggingId !== null) return;
        navigator.vibrate?.(10);
        beginPointerDrag(
          { clientX: pd.lastX, clientY: pd.lastY } as PointerEvent,
          pd,
        );
      }, 350);
    }
  }

  /** Mount cloned tile into the ghost layer (arbitrary DOM from cloneNode). */
  function ghostCloneMount(node: HTMLElement, clone: HTMLElement | null) {
    function apply(c: HTMLElement | null) {
      node.replaceChildren();
      if (c) node.appendChild(c);
    }
    apply(clone);
    return {
      update(next: HTMLElement | null) {
        apply(next);
      },
      destroy() {
        node.replaceChildren();
      },
    };
  }

  function onCellClick(id: string): void {
    if (suppressClickExpire) {
      clearTimeout(suppressClickExpire);
      suppressClickExpire = null;
    }
    if (suppressNextClick) {
      suppressNextClick = false;
      return;
    }
    dispatch("itemclick", { id });
  }

  function isGridNavigationKey(key: string): key is GridNavigationKey {
    return key === "ArrowLeft" || key === "ArrowRight" || key === "ArrowUp" || key === "ArrowDown";
  }

  function gridKeyDirection(key: GridNavigationKey): SpatialDirection {
    if (key === "ArrowUp") return "up";
    if (key === "ArrowDown") return "down";
    if (key === "ArrowLeft") return "left";
    return "right";
  }

  function cellsForKeyboardNavigation(): GridNavigationCell[] {
    if (!listEl) return [];
    return Array.from(listEl.querySelectorAll<HTMLElement>("[data-dnd-cell][data-dnd-name]"))
      .map((cell, index) => {
        const rect = cell.getBoundingClientRect();
        return {
          id: cell.dataset.dndName ?? "",
          index,
          left: rect.left,
          right: rect.right,
          top: rect.top,
          bottom: rect.bottom,
          width: rect.width,
          height: rect.height,
        };
      })
      .filter((cell) => cell.id && cell.width > 0 && cell.height > 0);
  }

  function focusCell(id: string): void {
    if (!listEl) return;
    const cell = Array.from(listEl.querySelectorAll<HTMLElement>("[data-dnd-cell][data-dnd-name]"))
      .find((candidate) => candidate.dataset.dndName === id);
    cell?.focus({ preventScroll: true });
    cell?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
  }

  function moveCellFocus(e: KeyboardEvent, id: string): boolean {
    if (!isGridNavigationKey(e.key)) return false;
    const nextId = nextGridNavigationId(cellsForKeyboardNavigation(), id, e.key);
    if (!nextId) {
      if (!moveFocusSpatially(gridKeyDirection(e.key))) return false;
      e.preventDefault();
      e.stopPropagation();
      return true;
    }
    e.preventDefault();
    e.stopPropagation();
    localActiveId = nextId;
    if (selectOnArrow) {
      dispatch("itemclick", { id: nextId });
    }
    requestAnimationFrame(() => focusCell(nextId));
    return true;
  }

  function onCellKeyDown(e: KeyboardEvent, id: string): void {
    if (moveCellFocus(e, id)) {
      return;
    }
    // Space is the other activation key for a focused cell; leaving it
    // unhandled scrolled the grid instead. Repeat is not a new activation.
    if (e.key !== "Enter" && e.key !== " " && e.code !== "Space") {
      return;
    }
    if (e.repeat) {
      e.preventDefault();
      return;
    }
    e.preventDefault();
    onCellClick(id);
  }

  let teardown: (() => void) | undefined;

  onMount(() => {
    const move = (e: PointerEvent) => onWindowPointerMove(e);
    const up = (e: PointerEvent) => onWindowPointerUp(e);
    const cancel = (e: PointerEvent) => onWindowPointerCancel(e);
    const key = (e: KeyboardEvent) => onWindowKeyDown(e);
    const touchMove = (e: TouchEvent) => {
      // Once a long-press drag is running, the grid must stop scrolling
      // under it; before that, pan-y scrolling is the whole point.
      if (draggingId !== null) e.preventDefault();
    };
    window.addEventListener("touchmove", touchMove, { passive: false });
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", cancel);
    window.addEventListener("keydown", key, true);
    const blur = () => cancelDrag();
    // No mouseleave cancel: leaving the window mid-drag (edge autoscroll,
    // overshoot) is not a release. Pointer capture delivers the real
    // pointerup, and a buttons=0 move on re-entry cancels a drag whose
    // release happened outside.
    const visibility = () => {
      if (document.hidden) cancelDrag();
    };
    window.addEventListener("blur", blur);
    document.addEventListener("visibilitychange", visibility);
    teardown = () => {
      window.removeEventListener("blur", blur);
      document.removeEventListener("visibilitychange", visibility);
      window.removeEventListener("touchmove", touchMove);
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", cancel);
      window.removeEventListener("keydown", key, true);
    };
  });

  onDestroy(() => {
    clearLongPress();
    stopAutoScroll();
    teardown?.();
    document.body.style.userSelect = "";
    delete document.body.dataset.dragging;
    if (suppressClickExpire) clearTimeout(suppressClickExpire);
    if (suppressEntryExpire) clearTimeout(suppressEntryExpire);
  });
</script>

<div
  bind:this={listEl}
  class="reorder-pointer-grid {listClass}"
  role={listRole}
  aria-label={ariaLabel}
>
  <!-- One element for both slot kinds: `animate:flip` only works on the
       immediate child of a keyed each, and a branch in between disqualifies it.

       `|global` on the entrance is load-bearing: Svelte 5 transitions are local
       by default, and a local intro is skipped while its enclosing block is
       still initialising - which is the case that matters here, the grid
       rendering with a full list of ids already in hand. The exit stays local
       on purpose: a tile should shrink away when it is removed, not when the
       page it lives on is being navigated away from. -->
  {#each displaySlots as slot, i (slot === null ? `gap-${i}` : slot)}
    <!-- svelte-ignore a11y-no-noninteractive-element-interactions -->
    <!-- svelte-ignore a11y-no-noninteractive-tabindex -->
    <div
      class={slot === null
        ? `reorder-pointer-grid__gap ${placeholderClass}`
        : `reorder-pointer-grid__cell ${itemClass}`}
      class:dragging={slot !== null && draggingId === slot}
      role={slot === null ? "presentation" : itemRole}
      aria-label={slot !== null && itemAriaLabel ? itemAriaLabel(slot) : undefined}
      tabindex={slot === null ? undefined : slot === activeGridId ? 0 : -1}
      data-dnd-cell
      data-dnd-visual={i}
      data-dnd-gap={slot === null ? "true" : undefined}
      data-dnd-name={slot ?? undefined}
      on:focus={() => { if (slot !== null) localActiveId = slot; }}
      on:pointerdown={(e) => { if (slot !== null) onCellPointerDown(e, slot); }}
      on:keydown={(e) => { if (slot !== null) onCellKeyDown(e, slot); }}
      on:click={() => { if (slot !== null) onCellClick(slot); }}
      animate:flip={flipParams}
      in:tileIn|global={{ enabled: slot !== null && tileMotion, delay: staggerDelay(i) }}
      out:tileOut={{ enabled: slot !== null && draggingId === null }}
    >
      {#if slot !== null}
        <slot name="item" rowId={slot} index={i} />
      {/if}
    </div>
  {/each}
</div>

{#if draggingId && dragVisualClone}
  <div
    class="reorder-pointer-grid__ghost {ghostClass}"
    style:left="{ghostX}px"
    style:top="{ghostY}px"
    style:width="{ghostW}px"
    style:height="{ghostH}px"
    aria-hidden="true"
  >
    <div
      class="reorder-pointer-grid__ghost-mirror"
      use:ghostCloneMount={dragVisualClone}
    ></div>
  </div>
{:else if draggingId && $$slots.ghost}
  <div
    class="reorder-pointer-grid__ghost {ghostClass}"
    style:left="{ghostX}px"
    style:top="{ghostY}px"
    style:width="{ghostW}px"
    style:height="{ghostH}px"
    aria-hidden="true"
  >
    <slot name="ghost" rowId={draggingId} />
  </div>
{:else if draggingId}
  <div
    class="reorder-pointer-grid__ghost {ghostClass}"
    style:left="{ghostX}px"
    style:top="{ghostY}px"
    style:width="{ghostW}px"
    style:height="{ghostH}px"
    aria-hidden="true"
  >
    <span class="reorder-pointer-grid__ghost-fallback">{draggingId}</span>
  </div>
{/if}

<style lang="scss">
  .reorder-pointer-grid__cell {
    cursor: grab;
    /* Vertical swipes scroll the grid; touch reorder is long-press first. */
    touch-action: pan-y;
  }

  .reorder-pointer-grid__ghost {
    position: fixed;
    margin: 0;
    z-index: 10000;
    pointer-events: none;
    opacity: 0.96;
    cursor: grabbing;
    box-shadow: 0 12px 36px var(--shadow-color-50);
    transition: none;
    left: 0;
    top: 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    /* Same as .acc_list / list chrome — cloned tiles are often transparent (Steam label.acc). */
    background: var(--mainContentBackground);
    border-radius: 6px;

    &:hover {
      transform: none !important;
      animation: none !important;
      filter: none !important;
    }
  }

  .reorder-pointer-grid__ghost-mirror {
    flex: 1;
    min-height: 0;
    min-width: 0;
    width: 100%;
    height: 100%;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    background: transparent;
    border-radius: inherit;
  }

  .reorder-pointer-grid__ghost-fallback {
    display: flex;
    align-items: center;
    justify-content: center;
    height: 100%;
    width: 100%;
    font-weight: 700;
    color: var(--accent);
    padding: 0.5rem;
    text-align: center;
    word-break: break-word;
  }

</style>
