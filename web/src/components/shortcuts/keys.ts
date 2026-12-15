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
  { combo: 'Ctrl+Enter', what: 'sends in the replay and edit dialogs' },
  { combo: 'Meta+Enter', what: 'sends in the replay and edit dialogs' },
  ...['Equal', 'Shift+Equal', 'Minus', 'Shift+Minus', 'Digit0', 'KeyF', 'Shift+KeyF', 'KeyR', 'Shift+KeyR', 'KeyZ', 'Shift+KeyZ', 'BracketLeft', 'BracketRight', 'Alt+ArrowLeft', 'Alt+ArrowRight'].map(
    (combo) => ({ combo, what: 'is used by the Timeline view' }),
  ),
];

// Combos the browser or OS keeps (or that people expect to keep working).
// Not exhaustive: any Cmd / plain-Ctrl combo is refused by rule anyway.
const BROWSER_KEYS = new Set<Combo>([
  // Ctrl+Shift: reopen tab, new incognito / private window, close window,
  // quit, dev tools, clear data, bookmarks bar / manager, hard reload, tab
  // search, bookmark all tabs, Firefox console / network / responsive view.
  ...'A B C D E I J K M N O P Q R T W Y'.split(' ').map((k) => `Ctrl+Shift+Key${k}`),
  'Ctrl+Shift+Delete',
  'Ctrl+Shift+Tab',
  // Alt on Windows / Linux: menus, address bar.
  'Alt+KeyD',
  'Alt+KeyE',
  'Alt+KeyF',
  'Alt+F4',
  // F-keys: help, find next, reload, focus address bar, caret browsing,
  // menu bar, full screen, dev tools.
  'F1',
  'F3',
  'F5',
  'F6',
  'F7',
  'F10',
  'F11',
  'F12',
  'Shift+F3',
  'Shift+F5',
  'Shift+F10',
]);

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

// Allowed: Alt+key, Alt+Shift+key, Ctrl+Shift+key, Ctrl+Alt+key and F-keys
// (alone or with Shift / Alt), minus what the GUI and the browser use, and
// not already taken by another shortcut (selfId: the one being edited).
export function checkCombo(combo: Combo, shortcuts: Bound[], selfId?: string, mac = isMac()): ComboProblem | null {
  const norm = normalizeCombo(combo);
  const p = norm ? parseCombo(norm) : null;
  if (!norm || !p) return { kind: 'malformed' };

  const app = APP_KEYS.find((k) => k.combo === norm);
  if (app) return { kind: 'app', message: `${formatCombo(norm, mac)} ${app.what}` };
  if (BROWSER_KEYS.has(norm)) return { kind: 'browser', message: `${formatCombo(norm, mac)} is reserved by the browser` };
  if (!BINDABLE.test(p.code)) {
    return { kind: 'unbindable', message: 'use a letter, a digit, punctuation or F1–F12' };
  }

  const m = p.mods;
  const fkey = /^F\d+$/.test(p.code);
  if (m.has('Meta')) return { kind: 'browser', message: `${mac ? '⌘' : 'Meta'} shortcuts belong to the browser and the OS` };
  if (m.has('Ctrl') && !m.has('Shift') && !m.has('Alt')) {
    return { kind: 'browser', message: 'Ctrl shortcuts belong to the browser: add Shift or Alt' };
  }
  if (!m.size && !fkey) {
    return { kind: 'needs-modifier', message: `add ${mac ? '⌥ Option' : 'Alt'} (single keys fire too easily while you read)` };
  }
  if (m.size === 1 && m.has('Shift') && !fkey) {
    return { kind: 'needs-modifier', message: `Shift alone types a character: add ${mac ? '⌥ Option' : 'Alt'}` };
  }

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

// The shortcut a key press triggers, if any.
export function matchShortcut<T extends Bound>(e: KeyLike, shortcuts: T[]): T | undefined {
  const c = comboFromEvent(e);
  if (!c) return undefined;
  return shortcuts.find((s) => s.key && normalizeCombo(s.key) === c);
}
