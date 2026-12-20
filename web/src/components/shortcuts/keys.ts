// Key bindings for shortcut buttons (B4): a canonical combo string built
// from KeyboardEvent.code (Option on macOS changes .key, not .code), the
// rules for which combos are allowed, and conflict checks against the GUI's
// own keys, the browser's and other shortcuts.

export interface KeyLike {
  key: string;
  code: string;
  altKey: boolean;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
}

// "Ctrl+Alt+Shift+Meta+<code>", modifiers in that order, e.g. "Alt+KeyR",
// "Ctrl+Shift+Digit4", "F8".
export type Combo = string;

const MOD_ORDER = ['Ctrl', 'Alt', 'Shift', 'Meta'] as const;
type Mod = (typeof MOD_ORDER)[number];

const MODIFIER_CODES = /^(Shift|Control|Alt|Meta|OS)(Left|Right)?$|^(CapsLock|Fn|FnLock)$/;

// The key part a binding may use: letters, digits, F-keys and punctuation.
const BINDABLE =
  /^(Key[A-Z]|Digit[0-9]|F([1-9]|1[0-2])|Comma|Period|Slash|Semicolon|Quote|BracketLeft|BracketRight|Backslash|Minus|Equal|Backquote)$/;

// null for a lone modifier press (the capture field keeps waiting).
export function comboFromEvent(e: KeyLike): Combo | null {
  if (!e.code || MODIFIER_CODES.test(e.code)) return null;
  const mods: Mod[] = [];
  if (e.ctrlKey) mods.push('Ctrl');
  if (e.altKey) mods.push('Alt');
  if (e.shiftKey) mods.push('Shift');
  if (e.metaKey) mods.push('Meta');
  return [...mods, e.code].join('+');
}

export function parseCombo(c: Combo): { mods: Set<Mod>; code: string } | null {
  const parts = c.split('+');
  const code = parts.pop();
  if (!code) return null;
  const mods = new Set<Mod>();
  for (const p of parts) {
    if (!(MOD_ORDER as readonly string[]).includes(p) || mods.has(p as Mod)) return null;
    mods.add(p as Mod);
  }
  return { mods, code };
}

// Puts modifiers in canonical order; null when malformed.
export function normalizeCombo(c: string): Combo | null {
  const p = parseCombo(c);
  if (!p) return null;
  return [...MOD_ORDER.filter((m) => p.mods.has(m)), p.code].join('+');
}

function keyLabel(code: string): string {
  if (code.startsWith('Key')) return code.slice(3);
  if (code.startsWith('Digit')) return code.slice(5);
  const punct: Record<string, string> = {
    Comma: ',',
    Period: '.',
    Slash: '/',
    Semicolon: ';',
    Quote: "'",
    BracketLeft: '[',
    BracketRight: ']',
    Backslash: '\\',
    Minus: '-',
    Equal: '=',
    Backquote: '`',
    Escape: 'Esc',
    Enter: '↵',
    ArrowLeft: '←',
    ArrowRight: '→',
    ArrowUp: '↑',
    ArrowDown: '↓',
  };
  return punct[code] ?? code;
}

// macOS: "⌃⌥⇧⌘R"; elsewhere "Ctrl+Alt+Shift+Win+R" (Meta shown as Meta).
export function formatCombo(c: Combo, mac: boolean): string {
  const p = parseCombo(c);
  if (!p) return c;
  const k = keyLabel(p.code);
  if (mac) {
    const sym: Record<Mod, string> = { Ctrl: '⌃', Alt: '⌥', Shift: '⇧', Meta: '⌘' };
    return MOD_ORDER.filter((m) => p.mods.has(m)).map((m) => sym[m]).join('') + k;
  }
  return [...MOD_ORDER.filter((m) => p.mods.has(m)).map((m) => (m === 'Meta' ? 'Meta' : m)), k].join('+');
}

// The caps a combo is drawn with: ["⌥", "R"] on macOS, ["Alt", "R"] elsewhere.
export function comboParts(c: Combo, mac: boolean): string[] {
  const p = parseCombo(c);
  if (!p) return [c];
  const sym: Record<Mod, string> = mac ? { Ctrl: '⌃', Alt: '⌥', Shift: '⇧', Meta: '⌘' } : { Ctrl: 'Ctrl', Alt: 'Alt', Shift: 'Shift', Meta: 'Meta' };
  return [...MOD_ORDER.filter((m) => p.mods.has(m)).map((m) => sym[m]), keyLabel(p.code)];
}

export function isMac(platform = typeof navigator === 'undefined' ? '' : navigator.platform): boolean {
  return /Mac|iPhone|iPad/i.test(platform);
}

// ---------- reserved keys ----------

// The GUI's own keys. Global ones fire anywhere outside text fields; view
// ones only while that view has focus, but a global shortcut would still
// take them away.
export const APP_KEYS: { combo: Combo; what: string }[] = [
  { combo: 'Slash', what: 'focuses the filter' },
  { combo: 'Escape', what: 'clears the filter, closes dialogs, deselects' },
  { combo: 'Digit1', what: 'switches to the List view' },
  { combo: 'Digit2', what: 'switches to the Timeline view' },
  { combo: 'Digit3', what: 'switches to the Domains view' },
  { combo: 'KeyT', what: 'toggles the Tools drawer' },
  { combo: 'KeyD', what: 'starts a diff of the selected exchange' },
  { combo: 'Shift+Slash', what: 'opens the keyboard shortcuts sheet' },
  { combo: 'Ctrl+Enter', what: 'sends in the replay and edit dialogs' },
  { combo: 'Meta+Enter', what: 'sends in the replay and edit dialogs' },
  ...['Equal', 'Shift+Equal', 'Minus', 'Shift+Minus', 'Digit0', 'KeyF', 'Shift+KeyF', 'KeyR', 'Shift+KeyR', 'KeyZ', 'Shift+KeyZ', 'BracketLeft', 'BracketRight', 'Alt+ArrowLeft', 'Alt+ArrowRight', 'Alt+Home'].map(
    (combo) => ({ combo, what: 'is used by the Timeline view' }),
  ),
];

// Combos the browser or OS keeps (or that people expect to keep working).
// Not exhaustive: any Cmd / plain-Ctrl combo is refused by rule anyway.
const BROWSER_KEYS = new Set<Combo>([
  // Ctrl+Shift: reopen tab, new incognito / private window, close window,
  // quit, dev tools, clear data, bookmarks bar / manager, hard reload, tab
  // search, history, save as, bookmark all tabs, Firefox console / network /
  // responsive view.
  ...'T N W Q B I J C R O M P A E K H S Y D'.split(' ').map((k) => `Ctrl+Shift+Key${k}`),
  'Ctrl+Shift+Delete',
  'Ctrl+Shift+Tab',
]);

// Alt on Windows / Linux opens browser menus and the address bar.
const BROWSER_KEYS_NOT_MAC = new Set<Combo>(['Alt+KeyD', 'Alt+KeyE', 'Alt+KeyF', 'Alt+Shift+KeyD', 'Alt+Shift+KeyE', 'Alt+Shift+KeyF']);

// The only F-keys browsers leave alone.
const FREE_FKEYS = new Set(['F2', 'F4', 'F8', 'F9']);

export type ComboProblem =
  | { kind: 'malformed' }
  | { kind: 'unbindable'; message: string }
  | { kind: 'app'; message: string }
  | { kind: 'browser'; message: string }
  | { kind: 'needs-modifier'; message: string }
  | { kind: 'duplicate'; message: string; shortcutId: string };

export interface Bound {
  id: string;
  label: string;
  key?: Combo;
}

// Allowed: Alt+key, Alt+Shift+key (letters and digits), Ctrl+Shift+key
// (letters and digits, never Cmd) and F2 / F4 / F8 / F9 alone, minus what the
// GUI and the browser use, and not already taken by another shortcut (selfId:
// the one being edited). Matched on KeyboardEvent.code.
export function checkCombo(combo: Combo, shortcuts: Bound[], selfId?: string, mac = isMac()): ComboProblem | null {
  const norm = normalizeCombo(combo);
  const p = norm ? parseCombo(norm) : null;
  if (!norm || !p) return { kind: 'malformed' };

  const app = APP_KEYS.find((k) => k.combo === norm);
  if (app) return { kind: 'app', message: `${formatCombo(norm, mac)} ${app.what}` };
  if (BROWSER_KEYS.has(norm) || (!mac && BROWSER_KEYS_NOT_MAC.has(norm))) {
    return { kind: 'browser', message: `${formatCombo(norm, mac)} is reserved by the browser` };
  }
  if (!BINDABLE.test(p.code)) {
    return { kind: 'unbindable', message: 'use a letter, a digit, punctuation or F1–F12' };
  }

  const m = p.mods;
  const fkey = /^F\d+$/.test(p.code);
  const alt = mac ? '⌥' : 'Alt';
  const allowedText = `Allowed: ${alt} key, ${mac ? '⇧⌥' : 'Shift+Alt+'} key, ${mac ? '⌃⇧' : 'Ctrl+Shift+'} key, F2 F4 F8 F9.`;
  if (m.has('Meta')) return { kind: 'browser', message: `${mac ? '⌘' : 'Meta'} shortcuts belong to the browser and the OS` };
  if (fkey) {
    if (!FREE_FKEYS.has(p.code)) return { kind: 'browser', message: `${p.code} is reserved by the browser` };
    if (m.size) return { kind: 'unbindable', message: `use ${p.code} alone` };
    return checkDuplicate(norm, shortcuts, selfId);
  }
  if (m.has('Ctrl') && m.has('Alt')) {
    return { kind: 'unbindable', message: `${mac ? '⌃⌥' : 'Ctrl+Alt'} types characters on many keyboards. ${allowedText}` };
  }
  if (m.has('Ctrl') && !m.has('Shift')) {
    return { kind: 'browser', message: 'Ctrl shortcuts belong to the browser: add Shift' };
  }
  if (!m.size || (m.size === 1 && m.has('Shift'))) {
    return {
      kind: 'needs-modifier',
      message: `Add a modifier. Single keys fire too easily while reading, and the Timeline uses many. ${allowedText}`,
    };
  }
  if (m.has('Shift') && !/^(Key[A-Z]|Digit\d)$/.test(p.code)) {
    return { kind: 'unbindable', message: 'with Shift, use a letter or a digit' };
  }
  return checkDuplicate(norm, shortcuts, selfId);
}

function checkDuplicate(norm: Combo, shortcuts: Bound[], selfId?: string): ComboProblem | null {
  const dup = shortcuts.find((s) => s.id !== selfId && s.key && normalizeCombo(s.key) === norm);
  if (dup) return { kind: 'duplicate', message: `already used by “${dup.label}”`, shortcutId: dup.id };
  return null;
}

// Where a key press should not trigger shortcuts: text fields, selects,
// contenteditable.
export function isEditableTarget(t: EventTarget | null): boolean {
  if (!t || typeof (t as HTMLElement).tagName !== 'string') return false;
  const el = t as HTMLElement;
  const tag = el.tagName;
  if (tag === 'TEXTAREA' || tag === 'SELECT' || el.isContentEditable) return true;
  if (tag !== 'INPUT') return false;
  const type = ((el as HTMLInputElement).type || 'text').toLowerCase();
  return !['checkbox', 'radio', 'button', 'submit', 'reset', 'range', 'color', 'file'].includes(type);
}

// Whether a modal dialog is open: global keys (view switch, "/", t / d / ?,
// user shortcuts) must not act behind it.
export function modalOpen(): boolean {
  return typeof document !== 'undefined' && !!document.querySelector('.modal-backdrop');
}

// The shortcut a key press triggers, if any.
export function matchShortcut<T extends Bound>(e: KeyLike, shortcuts: T[]): T | undefined {
  const c = comboFromEvent(e);
  if (!c) return undefined;
  return shortcuts.find((s) => s.key && normalizeCombo(s.key) === c);
}
