// Escape and backdrop clicks in modal dialogs, shared so none of them throws
// away what is being typed.
import { isEditableTarget } from './shortcuts/keys';

export const DISCARD_PROMPT = 'Discard your unsaved changes?';

// Whether a dialog with unsaved edits (dirty) may close: asks first.
export function mayDiscard(dirty: boolean, confirm: (msg: string) => boolean = (m) => window.confirm(m)): boolean {
  return !dirty || confirm(DISCARD_PROMPT);
}

type EscapeEvent = Pick<KeyboardEvent, 'key' | 'defaultPrevented' | 'target' | 'preventDefault'>;

// Whether this keydown should close the dialog. Not when something inside
// already took it (a popover over the dialog calls preventDefault); a
// focused text field is blurred first, as in the side drawer; with unsaved
// edits it asks (mayDiscard).
export function escapeCloses(e: EscapeEvent, dirty: boolean, confirm?: (msg: string) => boolean): boolean {
  if (e.key !== 'Escape' || e.defaultPrevented) return false;
  e.preventDefault();
  if (isEditableTarget(e.target)) {
    (e.target as HTMLElement).blur();
    return false;
  }
  return mayDiscard(dirty, confirm);
}
