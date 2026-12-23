import type { Component } from "svelte";
import { get, writable } from "svelte/store";
import type {
  SteamGuardAccountRef,
  SteamGuardAccountSummary,
  SteamGuardModalController,
  SteamGuardModalEntry,
} from "../lib/steamGuardModal";

type ModalBase = { id: number };

export type ModalBodyOptions = {
  body?: string;
  bodyComponent?: Component<any>;
  bodyProps?: Record<string, unknown>;
};

export type PasswordSetupResult = { password: string };
export type PromptWithCheckboxResult = { value: string; checked: boolean };
export type TagExpiryResult = {
  scope: "account" | "all";
  expiresAt: string;
};

type ActiveModal =
  | (ModalBase & { kind: "alert"; title: string; dismissLabel?: string } & ModalBodyOptions)
  | (ModalBase & { kind: "alertNoButton"; title: string } & ModalBodyOptions)
  | (ModalBase & { kind: "about"; title: string })
  | (ModalBase & {
      kind: "confirm";
      title: string;
      style: "yesno" | "okcancel";
      positiveLabel?: string;
      negativeLabel?: string;
    } & ModalBodyOptions)
  | (ModalBase & {
      kind: "prompt";
      title: string;
      inputType: "text" | "password";
      /** When true (text only), uses a textarea; Enter inserts a newline instead of submitting. */
      multiline?: boolean;
      initialValue?: string;
      positiveLabel?: string;
      negativeLabel?: string;
      checkboxLabel?: string;
      checkboxInitial?: boolean;
      returnCheckboxResult?: boolean;
    } & ModalBodyOptions)
  | (ModalBase & {
      kind: "passwordSetup";
      title: string;
      positiveLabel?: string;
      negativeLabel?: string;
    })
  | (ModalBase & {
      kind: "tagExpiry";
      title: string;
      tagName: string;
      initialScope?: "account" | "all";
      initialDate?: string;
      initialTime?: string;
      positiveLabel?: string;
      negativeLabel?: string;
    })
  | (ModalBase & {
      kind: "folder";
      title: string;
      initialPath?: string;
      positiveLabel?: string;
      negativeLabel?: string;
      dirsOnly?: boolean;
      soughtFilename?: string;
      suggestedFolder?: string;
      showPortableButton?: boolean;
    } & ModalBodyOptions)
  | (ModalBase & {
      kind: "steamGuard";
      title: string;
      account: SteamGuardAccountRef;
      entry: SteamGuardModalEntry;
      knownAccounts: SteamGuardAccountSummary[];
      controller: SteamGuardModalController;
    });

type ModalEntry = {
  modal: ActiveModal;
  resolve: (value: unknown) => void;
  busy: boolean;
};

/**
 * A stack, not one slot. Opening a dialog from inside another (a confirm over
 * the stats report, a prompt over Steam Guard) used to overwrite the single
 * resolver, leaving the first opener's promise pending forever and its flow
 * stranded. The new dialog goes on top; dismissing it reveals the one below,
 * whose promise then settles normally when it closes.
 */
const modalStack: ModalEntry[] = [];
let nextModalId = 0;

function publishTopModal(): void {
  const top = modalStack[modalStack.length - 1];
  activeModal.set(top ? top.modal : null);
  modalBusy.set(top ? top.busy : false);
}

function openModal(modal: ActiveModal, resolve: (value: unknown) => void): void {
  modalStack.push({ modal, resolve, busy: false });
  publishTopModal();
}

function bumpId(): number {
  nextModalId += 1;
  return nextModalId;
}

export const activeModal = writable<ActiveModal | null>(null);

/**
 * Set by a modal body while an operation it cannot cancel is in flight. Escape,
 * the backdrop and the close button respect it, the same way a body already
 * withholds its back action: tearing a modal down mid-ceremony leaves the
 * native security-key prompt on screen with nothing left to answer it.
 */
export const modalBusy = writable(false);

export function setModalBusy(busy: boolean): void {
  const top = modalStack[modalStack.length - 1];
  if (top) top.busy = busy;
  modalBusy.set(busy);
}

export function dismissModal(result?: unknown): void {
  const entry = modalStack.pop();
  // The busy flag belongs to the entry that raised it: revealing the modal
  // below restores its own, and a leaked flag dies with its entry instead of
  // leaving every later modal refusing Escape.
  publishTopModal();
  entry?.resolve(result);
}

export function openAlert(
  opts: {
    title: string;
    dismissLabel?: string;
  } & ModalBodyOptions,
): Promise<void> {
  return new Promise((resolve) => {
    openModal({ id: bumpId(), kind: "alert", ...opts }, () => resolve());
  });
}

export function openAlertNoButton(
  opts: {
    title: string;
  } & ModalBodyOptions,
): Promise<void> {
  return new Promise((resolve) => {
    openModal({ id: bumpId(), kind: "alertNoButton", ...opts }, () => resolve());
  });
}

export function openAbout(opts: { title: string }): Promise<void> {
  return new Promise((resolve) => {
    openModal({ id: bumpId(), kind: "about", ...opts }, () => resolve());
  });
}

export function openConfirm(
  opts: {
    title: string;
    style?: "yesno" | "okcancel";
    positiveLabel?: string;
    negativeLabel?: string;
  } & ModalBodyOptions,
): Promise<boolean> {
  return new Promise((resolve) => {
    openModal({
      id: bumpId(),
      kind: "confirm",
      title: opts.title,
      style: opts.style ?? "yesno",
      positiveLabel: opts.positiveLabel,
      negativeLabel: opts.negativeLabel,
      body: opts.body,
      bodyComponent: opts.bodyComponent,
      bodyProps: opts.bodyProps,
    }, resolve as (value: unknown) => void);
  });
}

export function openPrompt(
  opts: {
    title: string;
    inputType?: "text" | "password";
    multiline?: boolean;
    initialValue?: string;
    positiveLabel?: string;
    negativeLabel?: string;
  } & ModalBodyOptions,
): Promise<string | null> {
  return new Promise((resolve) => {
    openModal({
      id: bumpId(),
      kind: "prompt",
      title: opts.title,
      body: opts.body,
      bodyComponent: opts.bodyComponent,
      bodyProps: opts.bodyProps,
      inputType: opts.inputType ?? "text",
      multiline: opts.multiline,
      initialValue: opts.initialValue,
      positiveLabel: opts.positiveLabel,
      negativeLabel: opts.negativeLabel,
    }, (value) => resolve(typeof value === "string" ? value : null));
  });
}

export function openPromptWithCheckbox(
  opts: {
    title: string;
    inputType?: "text" | "password";
    initialValue?: string;
    positiveLabel?: string;
    negativeLabel?: string;
    checkboxLabel: string;
    checkboxInitial?: boolean;
  } & ModalBodyOptions,
): Promise<PromptWithCheckboxResult | null> {
  return new Promise((resolve) => {
    openModal({
      id: bumpId(),
      kind: "prompt",
      title: opts.title,
      body: opts.body,
      bodyComponent: opts.bodyComponent,
      bodyProps: opts.bodyProps,
      inputType: opts.inputType ?? "text",
      initialValue: opts.initialValue,
      positiveLabel: opts.positiveLabel,
      negativeLabel: opts.negativeLabel,
      checkboxLabel: opts.checkboxLabel,
      checkboxInitial: opts.checkboxInitial ?? false,
      returnCheckboxResult: true,
    }, resolve as (value: unknown) => void);
  });
}

export function openPasswordSetupModal(opts: {
  title: string;
  positiveLabel?: string;
  negativeLabel?: string;
}): Promise<PasswordSetupResult | null> {
  return new Promise((resolve) => {
    openModal({
      id: bumpId(),
      kind: "passwordSetup",
      title: opts.title,
      positiveLabel: opts.positiveLabel,
      negativeLabel: opts.negativeLabel,
    }, resolve as (value: unknown) => void);
  });
}

export function openTagExpiryModal(opts: {
  title: string;
  tagName: string;
  initialScope?: "account" | "all";
  initialDate?: string;
  initialTime?: string;
  positiveLabel?: string;
  negativeLabel?: string;
}): Promise<TagExpiryResult | null> {
  return new Promise((resolve) => {
    openModal({
      id: bumpId(),
      kind: "tagExpiry",
      title: opts.title,
      tagName: opts.tagName,
      initialScope: opts.initialScope,
      initialDate: opts.initialDate,
      initialTime: opts.initialTime,
      positiveLabel: opts.positiveLabel,
      negativeLabel: opts.negativeLabel,
    }, resolve as (value: unknown) => void);
  });
}

/** Returned from [openFolderPicker] when the user chooses portable mode. */
export const FOLDER_PICKER_PORTABLE = "__portable__";
/** Returned from [openFolderPicker] when the user chooses the default AppData location. */
export const FOLDER_PICKER_APPDATA = "__appdata__";

export function openFolderPicker(
  opts: {
    title: string;
    initialPath?: string;
    positiveLabel?: string;
    negativeLabel?: string;
    dirsOnly?: boolean;
    soughtFilename?: string;
    /** Folder-name pattern to highlight, e.g. `XinSteamSwitcher-Authenticators-Backup-*`. */
    suggestedFolder?: string;
    showPortableButton?: boolean;
  } & ModalBodyOptions,
): Promise<string | null> {
  return new Promise((resolve) => {
    openModal({
      id: bumpId(),
      kind: "folder",
      title: opts.title,
      body: opts.body,
      bodyComponent: opts.bodyComponent,
      bodyProps: opts.bodyProps,
      initialPath: opts.initialPath,
      positiveLabel: opts.positiveLabel,
      negativeLabel: opts.negativeLabel,
      dirsOnly: opts.dirsOnly ?? true,
      soughtFilename: opts.soughtFilename,
      suggestedFolder: opts.suggestedFolder,
      showPortableButton: opts.showPortableButton,
    }, resolve as (value: unknown) => void);
  });
}

export type OpenSteamGuardModalOptions = {
  account: SteamGuardAccountRef;
  controller: SteamGuardModalController;
  entry?: SteamGuardModalEntry;
  knownAccounts?: SteamGuardAccountSummary[];
  title?: string;
};

export function openSteamGuardModal(opts: OpenSteamGuardModalOptions): Promise<void> {
  return new Promise((resolve) => {
    openModal({
      id: bumpId(),
      kind: "steamGuard",
      title: opts.title ?? "Steam Guard",
      account: opts.account,
      entry: opts.entry ?? "account",
      knownAccounts: opts.knownAccounts ?? [],
      controller: opts.controller,
    }, () => resolve());
  });
}

export function openSteamGuardForAccount(
  account: SteamGuardAccountRef,
  controller: SteamGuardModalController,
  knownAccounts: SteamGuardAccountSummary[] = [],
): Promise<void> {
  return openSteamGuardModal({ account, controller, knownAccounts, entry: "account" });
}

export function openSteamGuardImport(
  account: SteamGuardAccountRef,
  controller: SteamGuardModalController,
): Promise<void> {
  return openSteamGuardModal({ account, controller, entry: "import" });
}

export function openSteamGuardEnrollment(
  account: SteamGuardAccountRef,
  controller: SteamGuardModalController,
): Promise<void> {
  return openSteamGuardModal({ account, controller, entry: "enrollment" });
}

export function openSteamGuardQrLogin(
  account: SteamGuardAccountRef,
  controller: SteamGuardModalController,
): Promise<void> {
  return openSteamGuardModal({ account, controller, entry: "qr" });
}

/**
 * Settles and closes the Steam Guard modal wherever it sits in the stack: a
 * flow that is about to open its own dialogs closes it deliberately first,
 * even if another dialog is currently on top of it.
 */
export function dismissSteamGuardModal(): void {
  const idx = modalStack.findIndex((entry) => entry.modal.kind === "steamGuard");
  if (idx < 0) return;
  const [entry] = modalStack.splice(idx, 1);
  publishTopModal();
  entry.resolve(undefined);
}

export function cancelActiveModal(): void {
  const m = get(activeModal);
  if (!m) return;
  if (m.kind === "alert" || m.kind === "alertNoButton") dismissModal();
  else if (m.kind === "confirm") dismissModal(false);
  else dismissModal(null);
}
