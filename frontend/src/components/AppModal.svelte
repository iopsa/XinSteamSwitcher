<script lang="ts">
  import { activeModal, dismissModal, cancelActiveModal } from "../stores/modal";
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
    const attempt = Promise.race([
      import("./modals/SteamGuardModalBody.svelte"),
      new Promise<never>((_, reject) =>
        setTimeout(() => reject(new Error("Steam Guard chunk timed out")), 15_000),
      ),
    ]);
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

  $: if (m?.kind === "steamGuard" && !steamGuardBodyRequested && !steamGuardBodyFailed && !SteamGuardModalBody) {
    loadSteamGuardBody();
  }

  // What the open modal renders from. Only ever assigned a real modal, so the
  // markup below can dereference it freely.
  //
  // `m` alone is not safe to read inside the block: when a modal body changes
  // its own state in the same tick that dismisses the modal, Svelte flushes the
  // still-mounted slot after the store has gone null, and a dereference there
  // throws out of the update loop - which stops every component on the page
  // updating, not just this one. The page then looks frozen rather than broken.
  let shown: NonNullable<typeof m> | null = null;
  $: if (m) shown = m;

  $: modalTitle = (() => {
    if (!shown) return "";
    return shown.title;
  })();

  function onResolveAlert(): void {
    dismissModal();
  }

  function onResolve(e: CustomEvent<unknown>): void {
    dismissModal(e.detail);
  }
</script>

{#if m && shown}
  <ModalShell
    kind={shown.kind}
    title={modalTitle}
    modalId={shown.id}
    on:cancel={cancelActiveModal}
  >
    {#key shown.id}
      {#if shown.kind === "about"}
        <HelpAboutModalBody />
      {:else if shown.kind === "alert" || shown.kind === "alertNoButton"}
        <AlertModalBody
          dismissLabel={shown.kind === "alert" ? (shown.dismissLabel ?? $t("Ok")) : undefined}
          html={shown.body}
          component={shown.bodyComponent}
          componentProps={shown.bodyProps}
          on:resolve={onResolveAlert}
        />
      {:else if shown.kind === "confirm"}
        <ConfirmModalBody
          html={shown.body}
          component={shown.bodyComponent}
          componentProps={shown.bodyProps}
          positiveLabel={shown.positiveLabel ?? (shown.style === "yesno" ? $t("Yes") : $t("Ok"))}
          negativeLabel={shown.negativeLabel ?? $t("No")}
          style={shown.style}
          on:resolve={onResolve}
        />
      {:else if shown.kind === "prompt"}
        <PromptModalBody
          html={shown.body}
          component={shown.bodyComponent}
          componentProps={shown.bodyProps}
          initialValue={shown.initialValue ?? ""}
          positiveLabel={shown.positiveLabel ?? $t("Ok")}
          multiline={shown.multiline ?? false}
          inputType={shown.inputType}
          checkboxLabel={shown.checkboxLabel}
          checkboxInitial={shown.checkboxInitial ?? false}
          returnCheckboxResult={shown.returnCheckboxResult ?? false}
          modalId={shown.id}
          on:resolve={onResolve}
        />
      {:else if shown.kind === "passwordSetup"}
        <PasswordSetupModalBody
          positiveLabel={shown.positiveLabel ?? $t("Security_SetAppPassword")}
          negativeLabel={shown.negativeLabel ?? $t("Button_Cancel")}
          on:resolve={onResolve}
        />
      {:else if shown.kind === "tagExpiry"}
        <TagExpiryModalBody
          tagName={shown.tagName}
          initialScope={shown.initialScope ?? "account"}
          initialDate={shown.initialDate ?? ""}
          initialTime={shown.initialTime ?? ""}
          positiveLabel={shown.positiveLabel ?? $t("Ok")}
          negativeLabel={shown.negativeLabel ?? $t("Button_Cancel")}
          on:resolve={onResolve}
        />
      {:else if shown.kind === "folder"}
        <FolderPickerModalBody
          html={shown.body}
          component={shown.bodyComponent}
          componentProps={shown.bodyProps}
          initialPath={shown.initialPath ?? ""}
          dirsOnly={shown.dirsOnly ?? true}
          soughtFilename={shown.soughtFilename ?? ""}
          suggestedFolder={shown.suggestedFolder ?? ""}
          positiveLabel={shown.positiveLabel ?? (!(shown.dirsOnly ?? true) ? $t("Modal_Button_Select") : $t("Modal_SetUserdata_ChooseFolder"))}
          showPortableButton={shown.showPortableButton ?? false}
          on:resolve={onResolve}
        />
      {:else if shown.kind === "steamGuard"}
        {#if SteamGuardModalBody}
          <svelte:component
            this={SteamGuardModalBody}
            account={shown.account}
            entry={shown.entry}
            knownAccounts={shown.knownAccounts}
            controller={shown.controller}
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
    {/key}
  </ModalShell>
{/if}

<style lang="scss">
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
