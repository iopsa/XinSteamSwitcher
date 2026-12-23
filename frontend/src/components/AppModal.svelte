<script lang="ts">
  import { activeModal, modalStackStore, dismissModal, cancelActiveModal } from "../stores/modal";
  import { securityStatus, securityStatusLoaded } from "../stores/security";
  import { withLoadTimeout } from "../lib/loadTimeout";
  import { t } from "../stores/i18n";
  import ModalShell from "./modals/ModalShell.svelte";
  import AlertModalBody from "./modals/AlertModalBody.svelte";
  import ConfirmModalBody from "./modals/ConfirmModalBody.svelte";
  import PromptModalBody from "./modals/PromptModalBody.svelte";
  import PasswordSetupModalBody from "./modals/PasswordSetupModalBody.svelte";
  import TagExpiryModalBody from "./modals/TagExpiryModalBody.svelte";
  import FolderPickerModalBody from "./modals/FolderPickerModalBody.svelte";
  import HelpAboutModalBody from "./modals/HelpAboutModalBody.svelte";

  // The largest component in the app and most sessions never open it, so it is
  // fetched on demand rather than parsed as part of the startup bundle.
  type SteamGuardBody = (typeof import("./modals/SteamGuardModalBody.svelte"))["default"];
  let SteamGuardModalBody: SteamGuardBody | null = null;
  let steamGuardBodyRequested = false;
  let steamGuardBodyFailed = false;

  $: m = $activeModal;

  function loadSteamGuardBody(): void {
    steamGuardBodyRequested = true;
    steamGuardBodyFailed = false;
    // A chunk that neither resolves nor rejects must not leave "Loading…"
    // on screen forever either: time it out into the same retry state.
    const attempt = withLoadTimeout(
      import("./modals/SteamGuardModalBody.svelte"),
      15_000,
      "Steam Guard chunk timed out",
    );
    void attempt.then(
      (mod) => {
        SteamGuardModalBody = mod.default;
      },
      () => {
        steamGuardBodyRequested = false;
        steamGuardBodyFailed = true;
      },
    );
  }

  $: if ($modalStackStore.some((entry) => entry.kind === "steamGuard") && !steamGuardBodyRequested && !steamGuardBodyFailed && !SteamGuardModalBody) {
    loadSteamGuardBody();
  }

  // What the shell renders from. Only ever assigned a real modal, so the
  // markup below can dereference it freely.
  //
  // `m` alone is not safe to read inside the block: when a modal body changes
  // its own state in the same tick that dismisses the modal, Svelte flushes the
  // still-mounted slot after the store has gone null, and a dereference there
  // throws out of the update loop - which stops every component on the page
  // updating, not just this one. The page then looks frozen rather than broken.
  let shown: NonNullable<typeof m> | null = null;
  $: if (m) shown = m;
  // Every stacked body stays mounted, covered ones hidden: unmounting the
  // dialog underneath destroyed its state (typed prompt, folder path, Steam
  // Guard screen), so revealing it restarted it from its initial props.
  let shownStack: typeof $modalStackStore = [];
  $: if ($modalStackStore.length > 0) shownStack = $modalStackStore;

  $: modalTitle = shown?.title ?? "";

  function onResolveAlert(ownerId: number): void {
    dismissModal(undefined, ownerId);
  }

  function onResolve(ownerId: number, e: CustomEvent<unknown>): void {
    dismissModal(e.detail, ownerId);
  }
</script>

{#if m && shown}
  <ModalShell
    kind={shown.kind}
    title={modalTitle}
    modalId={shown.id}
    suppressed={$securityStatusLoaded && $securityStatus.appLocked}
    on:cancel={cancelActiveModal}
  >
    {#each shownStack as entry (entry.id)}
      {@const isTop = entry.id === shown.id}
      <div class="modal-stack-body" hidden={!isTop} aria-hidden={!isTop} inert={!isTop}>

      {#if entry.kind === "about"}
        <HelpAboutModalBody />
      {:else if entry.kind === "alert" || entry.kind === "alertNoButton"}
        <AlertModalBody
          dismissLabel={entry.kind === "alert" ? (entry.dismissLabel ?? $t("Ok")) : undefined}
          html={entry.body}
          component={entry.bodyComponent}
          componentProps={entry.bodyProps}
          modalId={entry.id}
          on:resolve={() => onResolveAlert(entry.id)}
        />
      {:else if entry.kind === "confirm"}
        <ConfirmModalBody
          html={entry.body}
          component={entry.bodyComponent}
          componentProps={entry.bodyProps}
          modalId={entry.id}
          positiveLabel={entry.positiveLabel ?? (entry.style === "yesno" ? $t("Yes") : $t("Ok"))}
          negativeLabel={entry.negativeLabel ?? (entry.style === "yesno" ? $t("No") : $t("Button_Cancel"))}
          style={entry.style}
          on:resolve={(e) => onResolve(entry.id, e)}
        />
      {:else if entry.kind === "prompt"}
        <PromptModalBody
          html={entry.body}
          component={entry.bodyComponent}
          componentProps={entry.bodyProps}
          modalId={entry.id}
          initialValue={entry.initialValue ?? ""}
          positiveLabel={entry.positiveLabel ?? $t("Ok")}
          negativeLabel={entry.negativeLabel ?? $t("Button_Cancel")}
          multiline={entry.multiline ?? false}
          inputType={entry.inputType}
          checkboxLabel={entry.checkboxLabel}
          checkboxInitial={entry.checkboxInitial ?? false}
          returnCheckboxResult={entry.returnCheckboxResult ?? false}
          on:resolve={(e) => onResolve(entry.id, e)}
        />
      {:else if entry.kind === "passwordSetup"}
        <PasswordSetupModalBody
          positiveLabel={entry.positiveLabel ?? $t("Security_SetAppPassword")}
          negativeLabel={entry.negativeLabel ?? $t("Button_Cancel")}
          on:resolve={(e) => onResolve(entry.id, e)}
        />
      {:else if entry.kind === "tagExpiry"}
        <TagExpiryModalBody
          tagName={entry.tagName}
          initialScope={entry.initialScope ?? "account"}
          initialDate={entry.initialDate ?? ""}
          initialTime={entry.initialTime ?? ""}
          positiveLabel={entry.positiveLabel ?? $t("Ok")}
          negativeLabel={entry.negativeLabel ?? $t("Button_Cancel")}
          on:resolve={(e) => onResolve(entry.id, e)}
        />
      {:else if entry.kind === "folder"}
        <FolderPickerModalBody
          html={entry.body}
          component={entry.bodyComponent}
          componentProps={entry.bodyProps}
          modalId={entry.id}
          initialPath={entry.initialPath ?? ""}
          dirsOnly={entry.dirsOnly ?? true}
          soughtFilename={entry.soughtFilename ?? ""}
          suggestedFolder={entry.suggestedFolder ?? ""}
          positiveLabel={entry.positiveLabel ?? (!(entry.dirsOnly ?? true) ? $t("Modal_Button_Select") : $t("Modal_SetUserdata_ChooseFolder"))}
          negativeLabel={entry.negativeLabel ?? $t("Button_Cancel")}
          showPortableButton={entry.showPortableButton ?? false}
          on:resolve={(e) => onResolve(entry.id, e)}
        />
      {:else if entry.kind === "steamGuard"}
        {#if SteamGuardModalBody}
          <svelte:component
            this={SteamGuardModalBody}
            account={entry.account}
            entry={entry.entry}
            knownAccounts={entry.knownAccounts}
            controller={entry.controller}
            modalId={entry.id}
          />
        {:else if steamGuardBodyFailed}
          <div class="modal-lazy-error" role="alert">
            <p>{$t("Page_LoadFailed")}</p>
            <button type="button" class="btnicontext" on:click={loadSteamGuardBody}>
              {$t("Button_Retry")}
            </button>
          </div>
        {:else}
          <p class="modal-lazy-loading" role="status">{$t("SteamGuard_Loading")}</p>
        {/if}
      {/if}
      </div>
    {/each}
  </ModalShell>
{/if}

<style lang="scss">
  .modal-stack-body[hidden] {
    display: none;
  }
  // Only visible for the frame or two the Steam Guard chunk takes to arrive.
  .modal-lazy-loading {
    margin: 0;
    padding: 2rem 1rem;
    text-align: center;
    opacity: 0.7;
  }
  .modal-lazy-error {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
    padding: 2rem 1rem;
    text-align: center;
    p {
      margin: 0;
    }
  }
</style>
