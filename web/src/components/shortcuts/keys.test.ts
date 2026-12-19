import { describe, expect, it } from 'vitest';
import {
  checkCombo,
  comboFromEvent,
  comboParts,
  formatCombo,
  isEditableTarget,
  isMac,
  matchShortcut,
  normalizeCombo,
  type KeyLike,
} from './keys';

const ev = (code: string, mods: Partial<KeyLike> = {}): KeyLike => ({
  key: '',
  code,
  altKey: false,
  ctrlKey: false,
  metaKey: false,
  shiftKey: false,
  ...mods,
});

describe('combos', () => {
  it('builds a canonical combo from an event code', () => {
    // Option+R on a Mac gives key "®": the code is what counts.
    expect(comboFromEvent({ ...ev('KeyR', { altKey: true }), key: '®' })).toBe('Alt+KeyR');
    expect(comboFromEvent(ev('Digit4', { shiftKey: true, ctrlKey: true }))).toBe('Ctrl+Shift+Digit4');
    expect(comboFromEvent(ev('F8'))).toBe('F8');
    expect(comboFromEvent(ev('AltLeft', { altKey: true }))).toBeNull();
    expect(comboFromEvent(ev('ShiftRight', { shiftKey: true }))).toBeNull();
    expect(comboFromEvent(ev(''))).toBeNull();
  });

  it('normalizes modifier order and refuses junk', () => {
    expect(normalizeCombo('Shift+Alt+KeyK')).toBe('Alt+Shift+KeyK');
    expect(normalizeCombo('Meta+Ctrl+KeyK')).toBe('Ctrl+Meta+KeyK');
    expect(normalizeCombo('Hyper+KeyK')).toBeNull();
    expect(normalizeCombo('Alt+Alt+KeyK')).toBeNull();
    expect(normalizeCombo('')).toBeNull();
  });

  it('formats for macOS and others', () => {
    expect(formatCombo('Alt+Shift+KeyR', true)).toBe('⌥⇧R');
    expect(formatCombo('Ctrl+Shift+Digit4', true)).toBe('⌃⇧4');
    expect(formatCombo('Alt+KeyR', false)).toBe('Alt+R');
    expect(formatCombo('Alt+BracketLeft', false)).toBe('Alt+[');
    expect(formatCombo('F8', false)).toBe('F8');
  });

  it('splits a combo into caps', () => {
    expect(comboParts('Alt+Shift+KeyR', true)).toEqual(['⌥', '⇧', 'R']);
    expect(comboParts('Ctrl+Shift+Digit4', false)).toEqual(['Ctrl', 'Shift', '4']);
  });

  it('detects macOS', () => {
    expect(isMac('MacIntel')).toBe(true);
    expect(isMac('Win32')).toBe(false);
  });
});

describe('checkCombo', () => {
  const shortcuts = [
    { id: 'a', label: 'Fast 3G', key: 'Alt+KeyT' },
    { id: 'b', label: 'Replay' },
  ];
  const ok = (c: string, mac = false) => checkCombo(c, shortcuts, undefined, mac);

  it('allows Alt, Shift+Alt, Ctrl+Shift and F2 / F4 / F8 / F9', () => {
    for (const c of ['Alt+KeyR', 'Alt+Shift+KeyR', 'Alt+Shift+Digit3', 'Ctrl+Shift+KeyL', 'F2', 'F4', 'F8', 'F9', 'Alt+Digit5', 'Alt+Comma'])
      expect(ok(c)).toBeNull();
  });

  it('refuses the rest of the F-keys, F-keys with modifiers, Ctrl+Alt and Shift+Alt punctuation', () => {
    for (const c of ['F1', 'F3', 'F5', 'F6', 'F7', 'F10', 'F11', 'F12']) expect(ok(c)).toMatchObject({ kind: 'browser' });
    expect(ok('Shift+F9')).toMatchObject({ kind: 'unbindable', message: 'use F9 alone' });
    expect(ok('Ctrl+Alt+KeyR')).toMatchObject({ kind: 'unbindable' });
    expect(ok('Alt+Shift+Comma')).toMatchObject({ kind: 'unbindable' });
  });

  it("refuses the GUI's own keys", () => {
    expect(ok('Slash')).toMatchObject({ kind: 'app', message: '/ focuses the filter' });
    expect(ok('Escape')).toMatchObject({ kind: 'app' });
    expect(ok('Digit2')).toMatchObject({ kind: 'app', message: '2 switches to the Timeline view' });
    expect(ok('KeyF')).toMatchObject({ kind: 'app', message: 'F is used by the Timeline view' });
    expect(ok('Shift+KeyZ')).toMatchObject({ kind: 'app' });
    expect(ok('Alt+ArrowLeft')).toMatchObject({ kind: 'app' });
    expect(ok('Alt+Home')).toMatchObject({ kind: 'app' });
    expect(ok('KeyT')).toMatchObject({ kind: 'app', message: 'T toggles the Tools drawer' });
    expect(ok('KeyD')).toMatchObject({ kind: 'app' });
    expect(ok('Shift+Slash')).toMatchObject({ kind: 'app' });
    expect(ok('Ctrl+Enter')).toMatchObject({ kind: 'app' });
  });

  it("refuses the browser's keys", () => {
    expect(ok('Ctrl+Shift+KeyT')).toMatchObject({ kind: 'browser' });
    expect(ok('Ctrl+Shift+KeyI')).toMatchObject({ kind: 'browser' });
    expect(ok('Ctrl+Shift+KeyH')).toMatchObject({ kind: 'browser' });
    expect(ok('Ctrl+Shift+KeyS')).toMatchObject({ kind: 'browser' });
    expect(ok('Alt+KeyD')).toMatchObject({ kind: 'browser' });
    expect(ok('Alt+KeyD', true)).toBeNull(); // Option+D is free on macOS
    expect(ok('Meta+KeyK', true)).toMatchObject({ kind: 'browser', message: '⌘ shortcuts belong to the browser and the OS' });
    expect(ok('Ctrl+KeyK')).toMatchObject({ kind: 'browser', message: expect.stringContaining('add Shift') });
  });

  it('asks for a modifier on plain and Shift-only keys', () => {
    expect(ok('KeyQ')).toMatchObject({ kind: 'needs-modifier', message: expect.stringContaining('Alt key') });
    expect(ok('KeyQ', true)).toMatchObject({ message: expect.stringContaining('⌥ key, ⇧⌥ key, ⌃⇧ key, F2 F4 F8 F9') });
    expect(ok('Shift+KeyQ')).toMatchObject({ kind: 'needs-modifier' });
  });

  it('refuses keys that cannot be bound', () => {
    expect(ok('Alt+Space')).toMatchObject({ kind: 'unbindable' });
    expect(ok('Alt+ArrowUp')).toMatchObject({ kind: 'unbindable' });
    expect(ok('Alt+Tab')).toMatchObject({ kind: 'unbindable' });
    expect(ok('nonsense+')).toMatchObject({ kind: 'malformed' });
  });

  it('finds duplicates, except on the shortcut being edited', () => {
    expect(ok('Alt+KeyT')).toEqual({ kind: 'duplicate', message: 'already used by “Fast 3G”', shortcutId: 'a' });
    expect(checkCombo('Alt+KeyT', shortcuts, 'a', false)).toBeNull();
  });
});

describe('matching', () => {
  it('matches a press to a shortcut', () => {
    const list = [
      { id: 'a', label: 'A', key: 'Alt+KeyT' },
      { id: 'b', label: 'B', key: 'Shift+Alt+KeyT' }, // stored unnormalized
      { id: 'c', label: 'C' },
    ];
    expect(matchShortcut(ev('KeyT', { altKey: true }), list)?.id).toBe('a');
    expect(matchShortcut(ev('KeyT', { altKey: true, shiftKey: true }), list)?.id).toBe('b');
    expect(matchShortcut(ev('KeyT'), list)).toBeUndefined();
    expect(matchShortcut(ev('AltLeft', { altKey: true }), list)).toBeUndefined();
  });

  it('knows which targets are text fields', () => {
    const el = (tagName: string, more: object = {}) => ({ tagName, isContentEditable: false, ...more }) as unknown as EventTarget;
    expect(isEditableTarget(el('INPUT'))).toBe(true);
    expect(isEditableTarget(el('INPUT', { type: 'search' }))).toBe(true);
    expect(isEditableTarget(el('INPUT', { type: 'checkbox' }))).toBe(false);
    expect(isEditableTarget(el('TEXTAREA'))).toBe(true);
    expect(isEditableTarget(el('SELECT'))).toBe(true);
    expect(isEditableTarget(el('DIV', { isContentEditable: true }))).toBe(true);
    expect(isEditableTarget(el('BUTTON'))).toBe(false);
    expect(isEditableTarget(null)).toBe(false);
  });
});
