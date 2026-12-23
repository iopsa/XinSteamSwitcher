import { get, writable } from "svelte/store";

/**
 * A modal body's current way out, surfaced as the back button in the modal
 * headerbar. Bodies publish it rather than the shell guessing, because only the
 * body knows whether the current screen goes back, closes, or returns to a list.
 *
 * `ownerId` is the modal the publishing body belongs to: a covered body stays
 * mounted and keeps publishing, so the shell only shows the action while its
 * owner is the dialog on top, and one body unmounting cannot clear another's.
 */
export interface ModalBackAction {
	/** Tooltip and accessible name. Mirrors the label the screen's own control uses. */
	label: string;
	run: () => void;
	ownerId?: number;
}

export const modalBackAction = writable<ModalBackAction | null>(null);

export function setModalBackAction(action: ModalBackAction | null, ownerId?: number): void {
	if (!action && ownerId !== undefined && get(modalBackAction)?.ownerId !== ownerId) return;
	modalBackAction.set(action ? { ...action, ownerId } : null);
}

/** Bodies must call this when they unmount, or a stale action outlives its screen. */
export function clearModalBackAction(ownerId?: number): void {
	if (ownerId !== undefined && get(modalBackAction)?.ownerId !== ownerId) return;
	modalBackAction.set(null);
}
