import { describe, expect, it, vi } from 'vitest';
import { escapeCloses, mayDiscard } from './modalKeys';

function key(over: { key?: string; defaultPrevented?: boolean; target?: unknown } = {}) {
  const e = {
    key: over.key ?? 'Escape',
    defaultPrevented: over.defaultPrevented ?? false,
    target: (over.target ?? { tagName: 'DIV' }) as EventTarget,
    preventDefault: vi.fn(),
  };
  return e;
}

describe('escapeCloses', () => {
  it('closes a clean dialog on Escape', () => {
    const e = key();
    expect(escapeCloses(e, false)).toBe(true);
    expect(e.preventDefault).toHaveBeenCalled();
  });
  it('ignores other keys and events a popover already handled', () => {
    expect(escapeCloses(key({ key: 'Enter' }), false)).toBe(false);
    const e = key({ defaultPrevented: true });
    expect(escapeCloses(e, false)).toBe(false);
    expect(e.preventDefault).not.toHaveBeenCalled();
  });
  it('blurs a focused text field first', () => {
    const input = { tagName: 'INPUT', type: 'text', blur: vi.fn() };
    expect(escapeCloses(key({ target: input }), false)).toBe(false);
    expect(input.blur).toHaveBeenCalled();
    // a checkbox is not a text field
    expect(escapeCloses(key({ target: { tagName: 'INPUT', type: 'checkbox' } }), false)).toBe(true);
  });
  it('asks before discarding unsaved edits', () => {
    const no = vi.fn(() => false);
    expect(escapeCloses(key(), true, no)).toBe(false);
    expect(no).toHaveBeenCalledTimes(1);
    expect(escapeCloses(key(), true, () => true)).toBe(true);
    const never = vi.fn(() => false);
    expect(escapeCloses(key(), false, never)).toBe(true);
    expect(never).not.toHaveBeenCalled();
  });
});

describe('mayDiscard', () => {
  it('asks only when dirty', () => {
    expect(mayDiscard(false, () => false)).toBe(true);
    expect(mayDiscard(true, () => false)).toBe(false);
    expect(mayDiscard(true, () => true)).toBe(true);
  });
});
