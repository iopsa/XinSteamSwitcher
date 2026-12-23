<script lang="ts">
  import { createEventDispatcher } from "svelte";
  import ReorderPointerGrid from "../ReorderPointerGrid.svelte";

  export let items: string[] = [];
  const dispatch = createEventDispatcher<{ reorder: { items: string[] } }>();

  export function setItems(next: string[]): void {
    items = next;
  }
</script>

<ReorderPointerGrid {items} on:reorder={(e) => dispatch("reorder", e.detail)}>
  <span slot="item" let:rowId>{rowId}</span>
</ReorderPointerGrid>
