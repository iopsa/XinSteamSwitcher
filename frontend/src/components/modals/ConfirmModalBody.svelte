<script lang="ts">
  import { createEventDispatcher } from "svelte";
  import type { Component } from "svelte";
  import ModalBodyShell from "./ModalBodyShell.svelte";

  export let html: string | undefined = undefined;
  export let component: Component<any> | undefined = undefined;
  export let componentProps: Record<string, unknown> | undefined = undefined;
  export let modalId = 0;
  export let positiveLabel = "";
  export let negativeLabel: string | undefined = undefined;
  export let style: string = "";

  const dispatch = createEventDispatcher<{ resolve: boolean }>();

  function positive(): void {
    dispatch("resolve", true);
  }

  function negative(): void {
    dispatch("resolve", false);
  }
</script>

<div class="modal-block">
  <ModalBodyShell
    {html}
    {component}
    {componentProps}
    {modalId}
  />
  <div class="modal-inline-actions settingsCol inputAndButton" data-confirm-style={style}>
    <span class="modal-actions-spacer"></span>
    <button type="button" class="btnicontext modal-primary" on:click={positive}>
      {positiveLabel}
    </button>
    <!-- Both styles get their negative button: okcancel rendered only the
         positive one, so Retry/Cancel confirms offered no visible Cancel. -->
    <!-- Initial focus lands on the safe answer, never the positive one:
         Enter/Space right after the dialog appears must not confirm a
         destructive action the user has not read yet. -->
    <button type="button" class="btnicontext" data-modal-autofocus on:click={negative}>
      {negativeLabel}
    </button>
  </div>
</div>
