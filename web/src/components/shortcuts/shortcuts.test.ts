import { describe, expect, it, vi } from 'vitest';
import type { BreakpointRule } from '../../types';
import {
  ACTIONS,
  CONFIG_VERSION,
  MAX_SHORTCUTS,
  STORAGE_KEY,
  defaultLabel,
  emptyConfig,
  loadConfig,
  moveShortcut,
  parseConfig,
  removeShortcut,
  runShortcut,
  saveConfig,
  shortcutState,
  upsertShortcut,
  type Shortcut,
  type ShortcutContext,
  type ShortcutDeps,
} from './shortcuts';

const bp: BreakpointRule = { id: 1, enabled: true, phase: 'request', host: 'localhost', path: '/api/checkout*', method: 'POST', name: 'Checkout' };
const bp2: BreakpointRule = { id: 2, enabled: false, phase: 'response', host: '*.example.com' };

const ctx = (over: Partial<ShortcutContext> = {}): ShortcutContext => ({
  selectedId: 16,
  query: '',
  savedFilters: [{ name: 'errors only', query: 'status:4xx,5xx' }],
  throttles: [
    { id: 'throttle-fast-3g', name: 'Fast 3G', on: true },
    { id: 'throttle-slow-3g', name: 'Slow 3G', on: false },
  ],
  breakpoints: [bp, bp2],
  ...over,
});

const sc = (action: Shortcut['action'], more: Partial<Shortcut> = {}): Shortcut => ({ id: 'x', label: 'X', action, ...more });

function deps(): ShortcutDeps & { calls: unknown[][] } {
  const calls: unknown[][] = [];
  const rec = (name: string) => vi.fn(async (...args: unknown[]) => void calls.push([name, ...args]));
  return {
    calls,
    replay: rec('replay'),
    setQuery: vi.fn((q: string) => void calls.push(['setQuery', q])),
    setThrottle: rec('setThrottle'),
    setBreakpoint: rec('setBreakpoint'),
    clear: rec('clear'),
  };
}

describe('registry', () => {
  it('covers every action type once', () => {
    expect(ACTIONS.map((a) => a.type)).toEqual(['replay-selected', 'apply-filter', 'toggle-throttle', 'toggle-breakpoint', 'clear']);
    expect(ACTIONS.filter((a) => a.toggle).map((a) => a.type)).toEqual(['apply-filter', 'toggle-throttle', 'toggle-breakpoint']);
  });

  it('labels a new button from its target', () => {
    const c = ctx();
    expect(defaultLabel({ type: 'replay-selected' }, c)).toBe('Replay');
    expect(defaultLabel({ type: 'apply-filter', name: 'errors only' }, c)).toBe('errors only');
    expect(defaultLabel({ type: 'toggle-throttle', profile: 'throttle-fast-3g' }, c)).toBe('Fast 3G');
    expect(defaultLabel({ type: 'toggle-throttle', profile: 'x' }, { throttles: [{ id: 'x', name: 'Throttle: Mine', on: false }], breakpoints: null })).toBe('Mine');
    expect(defaultLabel({ type: 'toggle-breakpoint', ruleId: 1 }, c)).toBe('Checkout');
    expect(defaultLabel({ type: 'toggle-breakpoint', ruleId: 2 }, c)).toBe('RESP any *.example.com');
    expect(defaultLabel({ type: 'toggle-breakpoint', ruleId: 9 }, c)).toBe('Breakpoint #9');
  });
});

describe('shortcutState', () => {
  it('replay needs a selection', () => {
    expect(shortcutState(sc({ type: 'replay-selected' }), ctx())).toEqual({ target: '#16' });
    expect(shortcutState(sc({ type: 'replay-selected' }), ctx({ selectedId: null }))).toEqual({ disabled: 'select an exchange first' });
  });

  it('a saved filter is on when the query matches it', () => {
    const s = sc({ type: 'apply-filter', name: 'errors only' });
    expect(shortcutState(s, ctx()).on).toBe(false);
    expect(shortcutState(s, ctx({ query: '  status:4xx,5xx ' })).on).toBe(true);
    expect(shortcutState(sc({ type: 'apply-filter', name: 'gone' }), ctx()).broken).toContain('“gone” no longer exists');
  });

  it('throttles and breakpoints follow the server state', () => {
    expect(shortcutState(sc({ type: 'toggle-throttle', profile: 'throttle-fast-3g' }), ctx())).toEqual({ on: true, target: 'Fast 3G' });
    expect(shortcutState(sc({ type: 'toggle-throttle', profile: 'throttle-slow-3g' }), ctx()).on).toBe(false);
    expect(shortcutState(sc({ type: 'toggle-throttle', profile: 'nope' }), ctx()).broken).toBeTruthy();
    expect(shortcutState(sc({ type: 'toggle-throttle', profile: 'x' }), ctx({ throttles: null }))).toEqual({ disabled: 'loading rules…' });
    expect(shortcutState(sc({ type: 'toggle-breakpoint', ruleId: 1 }), ctx())).toEqual({ on: true, target: 'Checkout' });
    expect(shortcutState(sc({ type: 'toggle-breakpoint', ruleId: 2 }), ctx()).on).toBe(false);
    expect(shortcutState(sc({ type: 'toggle-breakpoint', ruleId: 3 }), ctx()).broken).toBe('breakpoint #3 no longer exists');
    expect(shortcutState(sc({ type: 'toggle-breakpoint', ruleId: 1 }), ctx({ breakpoints: null })).disabled).toBeTruthy();
  });
});

describe('runShortcut', () => {
  it('replays the selection', async () => {
    const d = deps();
    await runShortcut(sc({ type: 'replay-selected' }), ctx(), d);
    expect(d.calls).toEqual([['replay', 16]]);
  });

  it('applies a saved filter, and clears it when it is on', async () => {
    const d = deps();
    const s = sc({ type: 'apply-filter', name: 'errors only' });
    await runShortcut(s, ctx(), d);
    await runShortcut(s, ctx({ query: 'status:4xx,5xx' }), d);
    expect(d.calls).toEqual([['setQuery', 'status:4xx,5xx'], ['setQuery', '']]);
  });

  it('flips throttles and breakpoints', async () => {
    const d = deps();
    await runShortcut(sc({ type: 'toggle-throttle', profile: 'throttle-fast-3g' }), ctx(), d);
    await runShortcut(sc({ type: 'toggle-throttle', profile: 'throttle-slow-3g' }), ctx(), d);
    await runShortcut(sc({ type: 'toggle-breakpoint', ruleId: 1 }), ctx(), d);
    await runShortcut(sc({ type: 'toggle-breakpoint', ruleId: 2 }), ctx(), d);
    expect(d.calls).toEqual([
      ['setThrottle', 'throttle-fast-3g', false],
      ['setThrottle', 'throttle-slow-3g', true],
      ['setBreakpoint', bp, false],
      ['setBreakpoint', bp2, true],
    ]);
  });

  it('clears', async () => {
    const d = deps();
    await runShortcut(sc({ type: 'clear' }), ctx(), d);
    expect(d.calls).toEqual([['clear']]);
  });

  it('refuses disabled and broken buttons, and passes errors on', async () => {
    const d = deps();
    await expect(runShortcut(sc({ type: 'replay-selected' }), ctx({ selectedId: null }), d)).rejects.toThrow('select an exchange first');
    await expect(runShortcut(sc({ type: 'toggle-breakpoint', ruleId: 7 }), ctx(), d)).rejects.toThrow('no longer exists');
    expect(d.calls).toEqual([]);
    d.replay = async () => {
      throw new Error('409: request body was truncated');
    };
    await expect(runShortcut(sc({ type: 'replay-selected' }), ctx(), d)).rejects.toThrow('409');
  });
});

describe('config', () => {
  const good = {
    version: 1,
    shortcuts: [
      { id: 'a', label: 'Fast 3G', action: { type: 'toggle-throttle', profile: 'throttle-fast-3g' }, key: 'Shift+Alt+KeyT' },
      { id: 'b', label: 'Replay', action: { type: 'replay-selected' }, key: 'Alt+KeyR' },
    ],
  };

  it('reads a valid config and normalizes keys', () => {
    const r = parseConfig(good);
    expect(r.readOnly).toBe(false);
    expect(r.dropped).toBe(0);
    expect(r.config.version).toBe(CONFIG_VERSION);
    expect(r.config.shortcuts[0]).toEqual({ ...good.shortcuts[0], key: 'Alt+Shift+KeyT' });
  });

  it('drops bad entries, not the whole config', () => {
    const r = parseConfig({
      version: 1,
      shortcuts: [
        null,
        { id: 'a', label: 'x', action: { type: 'launch-missiles' } },
        { id: 'b', label: 'x', action: { type: 'toggle-breakpoint', ruleId: '1' } },
        { id: 'c', label: 'x', action: { type: 'apply-filter', name: ' ' } },
        { id: 'd', label: '', action: { type: 'clear' }, key: 'Bogus+KeyQ' },
        { id: 'd', label: 'Dup id', action: { type: 'clear' }, key: 'Alt+KeyC' },
        { label: 'No id', action: { type: 'clear' }, key: 'Alt+KeyC' }, // duplicate key: kept off
      ],
    });
    expect(r.dropped).toBe(4);
    expect(r.config.shortcuts.map((s) => [s.label, s.key])).toEqual([
      ['Clear', undefined],
      ['Dup id', 'Alt+KeyC'],
      ['No id', undefined],
    ]);
    expect(new Set(r.config.shortcuts.map((s) => s.id)).size).toBe(3);
  });

  it(`keeps at most ${MAX_SHORTCUTS}`, () => {
    const many = Array.from({ length: 15 }, (_, i) => ({ id: `s${i}`, label: `S${i}`, action: { type: 'clear' } }));
    const r = parseConfig({ version: 1, shortcuts: many });
    expect(r.config.shortcuts).toHaveLength(MAX_SHORTCUTS);
    expect(r.dropped).toBe(3);
  });

  it('migrates a bare array (version 0)', () => {
    const r = parseConfig(good.shortcuts);
    expect(r.config.shortcuts).toHaveLength(2);
    expect(r.readOnly).toBe(false);
  });

  it('shows a newer config read-only', () => {
    const r = parseConfig({ ...good, version: 2 });
    expect(r.readOnly).toBe(true);
    expect(r.config.shortcuts).toHaveLength(2);
  });

  it('starts empty on junk', () => {
    for (const raw of [null, 'x', 42, { shortcuts: [] }, { version: 1, shortcuts: 'no' }])
      expect(parseConfig(raw).config).toEqual(emptyConfig());
  });

  it('round-trips through storage', () => {
    const mem = new Map<string, string>();
    const storage = { getItem: (k: string) => mem.get(k) ?? null, setItem: (k: string, v: string) => void mem.set(k, v) };
    const c = parseConfig(good).config;
    expect(saveConfig(c, storage)).toBe(true);
    expect(JSON.parse(mem.get(STORAGE_KEY)!)).toEqual(c);
    expect(loadConfig(storage).config).toEqual(c);
    mem.set(STORAGE_KEY, '{not json');
    expect(loadConfig(storage).config).toEqual(emptyConfig());
    const full = { setItem: () => { throw new Error('QuotaExceeded'); } };
    expect(saveConfig(c, full)).toBe(false);
  });
});

describe('editing', () => {
  const base = parseConfig({
    version: 1,
    shortcuts: [
      { id: 'a', label: 'A', action: { type: 'clear' }, key: 'Alt+KeyA' },
      { id: 'b', label: 'B', action: { type: 'replay-selected' } },
      { id: 'c', label: 'C', action: { type: 'replay-selected' } },
    ],
  }).config;

  it('adds, replaces and moves a key from another button', () => {
    let c = upsertShortcut(base, { id: 'd', label: '  D  ', action: { type: 'clear' }, key: 'Alt+KeyA' });
    expect(c.shortcuts.map((s) => [s.id, s.label, s.key])).toEqual([
      ['a', 'A', undefined],
      ['b', 'B', undefined],
      ['c', 'C', undefined],
      ['d', 'D', 'Alt+KeyA'],
    ]);
    c = upsertShortcut(c, { id: 'b', label: '', action: { type: 'apply-filter', name: 'errors only' } });
    expect(c.shortcuts[1]).toEqual({ id: 'b', label: 'Apply saved filter', action: { type: 'apply-filter', name: 'errors only' } });
    expect(base.shortcuts[0].key).toBe('Alt+KeyA'); // not mutated
  });

  it(`refuses a ${MAX_SHORTCUTS + 1}th button`, () => {
    let c = emptyConfig();
    for (let i = 0; i < MAX_SHORTCUTS; i++) c = upsertShortcut(c, { id: `s${i}`, label: 'x', action: { type: 'clear' } });
    expect(() => upsertShortcut(c, { id: 'more', label: 'x', action: { type: 'clear' } })).toThrow(`at most ${MAX_SHORTCUTS}`);
    expect(upsertShortcut(c, { id: 's0', label: 'y', action: { type: 'clear' } }).shortcuts[0].label).toBe('y');
  });

  it('removes and reorders', () => {
    expect(removeShortcut(base, 'b').shortcuts.map((s) => s.id)).toEqual(['a', 'c']);
    expect(moveShortcut(base, 'c', 0).shortcuts.map((s) => s.id)).toEqual(['c', 'a', 'b']);
    expect(moveShortcut(base, 'a', 99).shortcuts.map((s) => s.id)).toEqual(['b', 'c', 'a']);
    expect(moveShortcut(base, 'zz', 0)).toBe(base);
  });
});
