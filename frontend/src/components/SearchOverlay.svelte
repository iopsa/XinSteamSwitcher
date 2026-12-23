<script lang="ts" context="module">
  export type SearchResultRow = {
    key: string;
    title: string;
    badge: string;
    accountIconUrl?: string;
    /** Category-style row (e.g. a game). */
    isCategory?: boolean;
    categoryChecked?: boolean;
  };

  export type SearchOverlayKeyResult =
    | { type: "close" }
    | { type: "move"; selectedIndex: number }
    | { type: "pick"; selectedIndex: number }
    | { type: "noop" };

  export function resolveSearchOverlayKey(
    key: string,
    queryLength: number,
    selectedIndex: number,
    resultCount: number,
    isComposing = false,
  ): SearchOverlayKeyResult {
    // Enter that confirms an IME composition is not a pick.
    if (isComposing) {
      return { type: "noop" };
    }
    if (key === "Escape") {
      return { type: "close" };
    }
    if (key === "ArrowDown") {
      return {
        type: "move",
        selectedIndex: Math.min(selectedIndex + 1, Math.max(0, resultCount - 1)),
      };
    }
    if (key === "ArrowUp") {
      return {
        type: "move",
        selectedIndex: Math.max(selectedIndex - 1, 0),
      };
    }
    if (key === "Enter" && resultCount > 0) {
      return { type: "pick", selectedIndex };
    }
    if (key === "Backspace" && queryLength === 0) {
      return { type: "close" };
    }
    return { type: "noop" };
  }

  export function searchOverlayOptionId(index: number): string {
    return `searchOverlay_option_${index}`;
  }

  /**
   * Where the selection lands after the rows change under it. The selected
   * row is tracked by key, not slot: rows refresh/reorder without a query
   * change (accounts loading, a category toggled), and keeping the index
   * would let Enter pick whichever row slid into that slot. A vanished key
   * keeps the clamped slot so the highlight does not jump to the top.
   */
  export function resolveSearchSelectionIndex(
    rows: readonly { key: string }[],
    selectedKey: string | null,
    fallbackIndex: number,
  ): number {
    if (rows.length === 0) return 0;
    if (selectedKey !== null) {
      const idx = rows.findIndex((row) => row.key === selectedKey);
      if (idx >= 0) return idx;
    }
    return Math.min(Math.max(fallbackIndex, 0), rows.length - 1);
  }

  export function resolveSearchOverlayActiveDescendant(
    selectedIndex: number,
    resultCount: number,
  ): string | undefined {
    if (resultCount <= 0 || selectedIndex < 0 || selectedIndex >= resultCount) {
      return undefined;
    }
    return searchOverlayOptionId(selectedIndex);
  }
</script>

<script lang="ts">
  import { createEventDispatcher, onDestroy, onMount, tick } from "svelte";
  import { get } from "svelte/store";
  import { DUR, fadeMotion, scaleFade } from "../lib/animation";
  import { searchOverlayCtrl, searchOverlayPendingAppend } from "../stores/searchOverlay";
  import { t } from "../stores/i18n";
  import "../styles/SearchOverlay.scss";

  const dispatch = createEventDispatcher<{ pick: SearchResultRow; close: void }>();

  export let open = false;
  /** Bump when parent re-opens overlay to apply `initialQuery`. */
  export let syncNonce = 0;
  export let initialQuery = "";
  export let query = "";
  export let placeholder = "";
  export let primaryRows: SearchResultRow[] = [];
  export let categoryRows: SearchResultRow[] = [];
  export let categoryHint = "";

  let inputEl: HTMLInputElement | null = null;
  let dialogEl: HTMLDivElement | null = null;
  let selectedIndex = 0;
  let selectedKey: string | null = null;
  let appliedNonce = -1;
  let focusTimeout: ReturnType<typeof setTimeout> | null = null;
  let openerEl: HTMLElement | null = null;
  let lastQueryForSelection: string | null = null;

  const searchDialogTitleId = "searchOverlay_dialogTitle";
  const searchInputLabelId = "searchOverlay_inputLabel";
  const searchResultsId = "searchOverlay_results";
  const searchStatusId = "searchOverlay_status";
  const searchCategoryHeadingId = "searchOverlay_categoryHeading";

  $: flatPrimary = primaryRows;
  $: flatCategory = categoryRows;
  $: combined = [...flatPrimary, ...flatCategory];
  $: hasResults = combined.length > 0;
  // Rows changed identity/order under an unchanged query: follow the
  // selected row to its new slot instead of highlighting its replacement.
  $: {
    const resolved = resolveSearchSelectionIndex(combined, selectedKey, selectedIndex);
    if (resolved !== selectedIndex) selectedIndex = resolved;
    const key = combined[selectedIndex]?.key ?? null;
    if (key !== selectedKey) selectedKey = key;
  }
  $: selectedRow = combined[selectedIndex] ?? null;
  $: activeDescendantId = resolveSearchOverlayActiveDescendant(selectedIndex, combined.length);
  $: selectedSectionLabel =
    selectedRow === null
      ? ""
      : selectedIndex < flatPrimary.length
        ? ""
        : categoryHint;
  $: selectedAnnouncement =
    selectedRow === null
      ? ""
      : [selectedRow.title, selectedRow.badge, selectedSectionLabel, selectedRow.categoryChecked ? "selected" : ""]
          .filter(Boolean)
          .join(", ");

  function restoreOpenerFocus(): void {
    // The opener may have been hidden or unmounted while the overlay was up
    // (a settings panel switched away): focusing it would leave Space/Enter
    // activating a control nobody can see.
    if (
      !openerEl ||
      typeof openerEl.focus !== "function" ||
      !openerEl.isConnected ||
      openerEl.closest("[hidden], [aria-hidden='true']") ||
      openerEl.getClientRects().length === 0
    ) {
      openerEl = null;
      return;
    }
    try {
      openerEl.focus({ preventScroll: true });
    } catch {
      openerEl.focus();
    }
    openerEl = null;
  }

  /** `openSearchOverlay` always bumps `nonce`; drive reset off that to avoid ordering bugs with `prevOpen`. */
  $: if (open && syncNonce !== appliedNonce) {
    appliedNonce = syncNonce;
    const active = document.activeElement;
    openerEl = active instanceof HTMLElement && !dialogEl?.contains(active) ? active : openerEl;
    query = initialQuery;
    lastQueryForSelection = initialQuery;
    selectedIndex = 0;
    selectedKey = null;
    if (focusTimeout !== null) {
      clearTimeout(focusTimeout);
      focusTimeout = null;
    }
    void tick().then(() => {
      focusTimeout = setTimeout(() => {
        focusTimeout = null;
        inputEl?.focus();
      }, 50);
    });
  }

  // A new query is a new result list: keeping the old index would let Enter
  // pick whichever account slid into that slot. One block, so the tracker
  // cannot be updated before the comparison reads it.
  $: if (open && query !== lastQueryForSelection) {
    if (lastQueryForSelection !== null) {
      selectedIndex = 0;
      selectedKey = null;
    }
    lastQueryForSelection = query;
  }

  $: if (!open && openerEl) {
    void tick().then(() => {
      if (!open) {
        restoreOpenerFocus();
      }
    });
  }

  onMount(() => {
    return searchOverlayPendingAppend.subscribe((ch) => {
      if (!ch || !get(searchOverlayCtrl).open) {
        return;
      }
      query += ch;
      searchOverlayPendingAppend.set(null);
    });
  });

  onDestroy(() => {
    if (focusTimeout !== null) {
      clearTimeout(focusTimeout);
    }
  });

  // Clamp only when it actually moves. Callers may hand us a freshly built
  // `primaryRows` array on every pass, so `combined` changes identity
  // constantly; an unconditional self-assignment here re-entered the update
  // cycle forever under Svelte 5 and hung the page.
  $: if (selectedIndex >= combined.length) {
    const clamped = Math.max(0, combined.length - 1);
    if (clamped !== selectedIndex) {
      selectedIndex = clamped;
    }
  }

  $: if (open && activeDescendantId) {
    void tick().then(() => {
      const activeOption = document.getElementById(activeDescendantId);
      activeOption?.scrollIntoView?.({ block: "nearest" });
    });
  }

  function onOverlayClick(): void {
    dispatch("close");
  }

  function pickRow(row: SearchResultRow): void {
    dispatch("pick", row);
  }

  function onDialogKeydown(e: KeyboardEvent): void {
    // Modal dialog: Tab must not walk into the page behind it. The input is
    // the only tab stop (options are reached with the arrow keys).
    if (e.key === "Tab") {
      e.preventDefault();
      inputEl?.focus();
    }
  }

  function onInputKeydown(e: KeyboardEvent): void {
    const result = resolveSearchOverlayKey(e.key, query.length, selectedIndex, combined.length, e.isComposing);
    if (result.type === "close") {
      dispatch("close");
      e.preventDefault();
      // Claimed: the same Escape must not also clear the selection (or
      // navigate) on the page behind the overlay.
      e.stopPropagation();
      return;
    }
    if (result.type === "move") {
      selectedIndex = result.selectedIndex;
      // Identity follows the move: the rows-changed block resolves the
      // selection by key, so leaving the old key here snapped the highlight
      // straight back and Enter picked the row the user had moved away from.
      selectedKey = combined[result.selectedIndex]?.key ?? null;
      e.preventDefault();
      return;
    }
    if (result.type === "pick") {
      const row = combined[result.selectedIndex];
      if (row) {
        pickRow(row);
      }
      e.preventDefault();
      e.stopPropagation();
    }
  }

  function combinedIndexFor(i: number, section: "p" | "c"): number {
    if (section === "p") {
      return i;
    }
    return flatPrimary.length + i;
  }
</script>

{#if open}
  <!-- svelte-ignore a11y-click-events-have-key-events -->
  <!-- svelte-ignore a11y-no-static-element-interactions -->
  <div
    class="searchOverlay_overlay"
    role="presentation"
    on:click|self={onOverlayClick}
    transition:fadeMotion={{ duration: DUR.fast }}
  >
    <div
      bind:this={dialogEl}
      class="searchOverlay_content"
      role="dialog"
      aria-modal="true"
      tabindex="-1"
      on:keydown={onDialogKeydown}
      aria-labelledby={searchDialogTitleId}
      in:scaleFade={{ start: 0.97, duration: DUR.normal, delay: 30 }}
      out:scaleFade={{ start: 0.98, duration: DUR.fast }}
    >
      <h2 id={searchDialogTitleId} class="searchOverlay_srOnly">{$t("Context_Search")}</h2>
      <label id={searchInputLabelId} class="searchOverlay_srOnly" for="searchOverlay_input">
        {placeholder || $t("Context_Search")}
      </label>
      <input
        id="searchOverlay_input"
        bind:this={inputEl}
        bind:value={query}
        type="text"
        class="searchOverlay_searchInput"
        placeholder={placeholder || $t("Context_Search")}
        role="combobox"
        aria-labelledby={searchInputLabelId}
        aria-controls={searchResultsId}
        aria-expanded={hasResults}
        aria-haspopup="listbox"
        aria-autocomplete="list"
        aria-activedescendant={activeDescendantId}
        spellcheck="false"
        autocomplete="off"
        on:keydown={onInputKeydown}
      />
      <div id={searchStatusId} class="searchOverlay_srOnly" aria-live="polite">
        {selectedAnnouncement}
      </div>
      {#if hasResults}
        <div id={searchResultsId} class="searchOverlay_results" role="listbox" aria-label={$t("Context_Search")}>
          {#each flatPrimary as row, i (row.key)}
            <button
              type="button"
              id={searchOverlayOptionId(combinedIndexFor(i, "p"))}
              class="searchOverlay_resultItem"
              role="option"
              tabindex="-1"
              aria-label={[row.title, row.badge].filter(Boolean).join(", ")}
              aria-selected={combinedIndexFor(i, "p") === selectedIndex}
              class:searchOverlay_selected={combinedIndexFor(i, "p") === selectedIndex}
              on:mousedown|preventDefault
              on:click={() => pickRow(row)}
              on:mouseenter={() => { selectedIndex = combinedIndexFor(i, "p"); selectedKey = row.key; }}
            >
              <span class="searchOverlay_resultTitleWithIcon">
                {#if row.accountIconUrl}
                  <img src={row.accountIconUrl} alt="" class="searchOverlay_categoryIcon" />
                {/if}
                <span class="searchOverlay_resultTitle">{row.title}</span>
              </span>
              <span class="searchOverlay_resultCategory">{row.badge}</span>
            </button>
          {/each}
          {#if flatCategory.length > 0}
            <div class="searchOverlay_categorySection" role="group" aria-labelledby={searchCategoryHeadingId}>
              {#if categoryHint}
                <span id={searchCategoryHeadingId} class="searchOverlay_categoryHint">{categoryHint}</span>
              {/if}
              {#each flatCategory as row, i (row.key)}
                <button
                  type="button"
                  id={searchOverlayOptionId(combinedIndexFor(i, "c"))}
                  class="searchOverlay_resultItem searchOverlay_categoryResultItem"
                  role="option"
                  tabindex="-1"
                  aria-label={[row.title, row.badge, categoryHint, row.categoryChecked ? "selected" : ""].filter(Boolean).join(", ")}
                  aria-selected={combinedIndexFor(i, "c") === selectedIndex}
                  class:searchOverlay_categoryChecked={row.categoryChecked}
                  class:searchOverlay_selected={combinedIndexFor(i, "c") === selectedIndex}
                  on:mousedown|preventDefault
                  on:click={() => pickRow(row)}
                  on:mouseenter={() => { selectedIndex = combinedIndexFor(i, "c"); selectedKey = row.key; }}
                >
                  <span class="searchOverlay_resultTitleWithIcon">
                    {#if row.accountIconUrl}
                      <img src={row.accountIconUrl} alt="" class="searchOverlay_categoryIcon" />
                    {/if}
                    <span class="searchOverlay_resultTitle">{row.title}</span>
                  </span>
                  <span class="searchOverlay_resultCategory">{row.badge}</span>
                </button>
              {/each}
            </div>
          {/if}
        </div>
      {/if}
    </div>
  </div>
{/if}
