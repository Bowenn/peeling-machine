// Shortcut buttons (B4): the actions a toolbar button can run, the
// persisted config (localStorage pm.shortcuts, versioned), each button's
// state against what the GUI knows, and running an action through injected
// calls, so all of it is testable without the DOM or the API.
import { t as tr } from '../../i18n';
import type { BreakpointRule } from '../../types';
import { normalizeCombo, type Combo } from './keys';

export type ShortcutAction =
  | { type: 'replay-selected' }
  | { type: 'apply-filter'; name: string } // a saved filter, by name
  | { type: 'toggle-throttle'; profile: string } // a throttle rule id (preset or custom)
  | { type: 'toggle-breakpoint'; ruleId: number }
  | { type: 'clear' };

export type ActionType = ShortcutAction['type'];

export interface Shortcut {
  id: string;
  label: string;
  action: ShortcutAction;
  key?: Combo;
}

export interface ShortcutConfig {
  version: typeof CONFIG_VERSION;
  shortcuts: Shortcut[];
}

export const STORAGE_KEY = 'pm.shortcuts';
export const CONFIG_VERSION = 1;
export const MAX_SHORTCUTS = 12;
export const MAX_LABEL = 40;

// ---------- the action registry ----------
// label is also the stored label of a button saved without one, so it
// stays English here; the editor shows the action names and hints through
// the catalog (shortcuts.action.*).

export interface ActionInfo {
  type: ActionType;
  label: string; // in the editor's action picker
  toggle: boolean; // has an on / off state
  target: 'none' | 'saved-filter' | 'throttle' | 'breakpoint';
  hint: string;
}

export const ACTIONS: ActionInfo[] = [
  { type: 'replay-selected', label: 'Replay selected', toggle: false, target: 'none', hint: 'Re-sends the selected exchange unchanged' },
  { type: 'apply-filter', label: 'Apply saved filter', toggle: true, target: 'saved-filter', hint: 'Sets the filter; again clears it' },
  { type: 'toggle-throttle', label: 'Toggle throttle profile', toggle: true, target: 'throttle', hint: 'Turns a throttle profile on or off for every request' },
  { type: 'toggle-breakpoint', label: 'Toggle breakpoint', toggle: true, target: 'breakpoint', hint: 'Enables or disables a breakpoint rule' },
  { type: 'clear', label: 'Clear', toggle: false, target: 'none', hint: 'Deletes every captured exchange' },
];

export function actionInfo(t: ActionType): ActionInfo {
  return ACTIONS.find((a) => a.type === t)!;
}

// ---------- what the GUI knows (state context) ----------

export interface ThrottleInfo {
  id: string;
  name: string;
  on: boolean;
}

export interface ShortcutContext {
  selectedId: number | null;
  query: string; // the current filter query
  savedFilters: { name: string; query: string }[];
  throttles: ThrottleInfo[] | null; // null: not loaded yet
  breakpoints: BreakpointRule[] | null; // null: not loaded yet
}

export interface ShortcutState {
  on?: boolean; // toggles only
  disabled?: string; // why it can't run now
  broken?: string; // its target is gone: edit it
  target?: string; // what it points at, for the tooltip
}

const sameQuery = (a: string, b: string) => a.trim().replace(/\s+/g, ' ') === b.trim().replace(/\s+/g, ' ');

export function describeBreakpoint(r: BreakpointRule): string {
  if (r.name) return r.name;
  const parts = [r.phase === 'response' ? 'RESP' : 'REQ', r.method || 'any', `${r.host || '*'}${r.path || ''}`];
  return parts.join(' ');
}

export function shortcutState(s: Shortcut, ctx: ShortcutContext): ShortcutState {
  const a = s.action;
  switch (a.type) {
    case 'replay-selected':
      return ctx.selectedId == null ? { disabled: tr('shortcuts.state.select-first') } : { target: `#${ctx.selectedId}` };
    case 'clear':
      return {};
    case 'apply-filter': {
      const f = ctx.savedFilters.find((x) => x.name === a.name);
      if (!f) return { broken: tr('shortcuts.state.filter-gone', { name: a.name }) };
      return { on: !!ctx.query.trim() && sameQuery(f.query, ctx.query), target: f.query };
    }
    case 'toggle-throttle': {
      if (!ctx.throttles) return { disabled: tr('shortcuts.state.loading-rules') };
      const t = ctx.throttles.find((x) => x.id === a.profile);
      if (!t) return { broken: tr('shortcuts.state.throttle-gone', { profile: a.profile }) };
      return { on: t.on, target: t.name };
    }
    case 'toggle-breakpoint': {
      if (!ctx.breakpoints) return { disabled: tr('shortcuts.state.loading-breakpoints') };
      const r = ctx.breakpoints.find((x) => x.id === a.ruleId);
      if (!r) return { broken: tr('shortcuts.state.breakpoint-gone', { id: a.ruleId }) };
      return { on: r.enabled, target: describeBreakpoint(r) };
    }
  }
}

// The label a new button gets from its target. It is saved with the
// button, so it stays English (the user can rename it).
export function defaultLabel(a: ShortcutAction, ctx: Pick<ShortcutContext, 'throttles' | 'breakpoints'>): string {
  switch (a.type) {
    case 'replay-selected':
      return 'Replay';
    case 'clear':
      return 'Clear';
    case 'apply-filter':
      return a.name;
    case 'toggle-throttle':
      return ctx.throttles?.find((t) => t.id === a.profile)?.name.replace(/^Throttle:\s*/, '') ?? a.profile;
    case 'toggle-breakpoint': {
      const r = ctx.breakpoints?.find((x) => x.id === a.ruleId);
      return r ? describeBreakpoint(r) : `Breakpoint #${a.ruleId}`;
    }
  }
}

// ---------- running ----------

export interface ShortcutDeps {
  replay: (id: number) => Promise<unknown>;
  setQuery: (q: string) => void;
  setThrottle: (profile: string, on: boolean) => Promise<unknown>;
  setBreakpoint: (rule: BreakpointRule, on: boolean) => Promise<unknown>;
  clear: () => Promise<unknown>;
}

// Runs a button's action. Refuses (throws) what shortcutState marks
// disabled or broken, so a keyboard press can't do what the button can't.
export async function runShortcut(s: Shortcut, ctx: ShortcutContext, deps: ShortcutDeps): Promise<void> {
  const st = shortcutState(s, ctx);
  if (st.broken) throw new Error(st.broken);
  if (st.disabled) throw new Error(st.disabled);
  const a = s.action;
  switch (a.type) {
    case 'replay-selected':
      await deps.replay(ctx.selectedId!);
      return;
    case 'clear':
      await deps.clear();
      return;
    case 'apply-filter': {
      const f = ctx.savedFilters.find((x) => x.name === a.name)!;
      deps.setQuery(st.on ? '' : f.query);
      return;
    }
    case 'toggle-throttle':
      await deps.setThrottle(a.profile, !st.on);
      return;
    case 'toggle-breakpoint': {
      const r = ctx.breakpoints!.find((x) => x.id === a.ruleId)!;
      await deps.setBreakpoint(r, !st.on);
      return;
    }
  }
}

// ---------- persisted config ----------

export function emptyConfig(): ShortcutConfig {
  return { version: CONFIG_VERSION, shortcuts: [] };
}

function validAction(v: unknown): ShortcutAction | null {
  if (!v || typeof v !== 'object') return null;
  const a = v as Record<string, unknown>;
  switch (a.type) {
    case 'replay-selected':
    case 'clear':
      return { type: a.type };
    case 'apply-filter':
      return typeof a.name === 'string' && a.name.trim() ? { type: 'apply-filter', name: a.name } : null;
    case 'toggle-throttle':
      return typeof a.profile === 'string' && a.profile ? { type: 'toggle-throttle', profile: a.profile } : null;
    case 'toggle-breakpoint':
      return typeof a.ruleId === 'number' && Number.isInteger(a.ruleId) && a.ruleId > 0
        ? { type: 'toggle-breakpoint', ruleId: a.ruleId }
        : null;
    default:
      return null;
  }
}

export interface LoadResult {
  config: ShortcutConfig;
  dropped: number; // entries that were invalid, duplicated or over the cap
  // Written by a newer GUI: shown, but never saved over (it would lose what
  // this version doesn't understand).
  readOnly: boolean;
}

// Old shapes this version still reads. Version 0 is a bare array of
// shortcuts (no envelope).
function migrate(raw: unknown): { version: number; shortcuts: unknown } | null {
  if (Array.isArray(raw)) return { version: 0, shortcuts: raw };
  if (raw && typeof raw === 'object' && typeof (raw as { version?: unknown }).version === 'number') {
    const r = raw as { version: number; shortcuts?: unknown };
    return { version: r.version, shortcuts: r.shortcuts };
  }
  return null;
}

// Tolerant: a bad entry is dropped, not the whole config; keys that are no
// longer valid are kept off the shortcut (the button stays).
export function parseConfig(raw: unknown): LoadResult {
  const m = migrate(raw);
  if (!m) return { config: emptyConfig(), dropped: 0, readOnly: false };
  if (m.version > CONFIG_VERSION) {
    return { config: { version: CONFIG_VERSION, shortcuts: parseList(m.shortcuts).list }, dropped: 0, readOnly: true };
  }
  const { list, dropped } = parseList(m.shortcuts);
  return { config: { version: CONFIG_VERSION, shortcuts: list }, dropped, readOnly: false };
}

function parseList(v: unknown): { list: Shortcut[]; dropped: number } {
  if (!Array.isArray(v)) return { list: [], dropped: 0 };
  const list: Shortcut[] = [];
  const ids = new Set<string>();
  const keys = new Set<string>();
  let dropped = 0;
  for (const item of v) {
    const s = item as Partial<Shortcut> | null;
    const action = validAction(s?.action);
    if (!s || !action || list.length >= MAX_SHORTCUTS) {
      dropped++;
      continue;
    }
    let id = typeof s.id === 'string' && s.id ? s.id : newId();
    while (ids.has(id)) id = newId();
    ids.add(id);
    const out: Shortcut = {
      id,
      label: (typeof s.label === 'string' && s.label.trim() ? s.label.trim() : actionInfo(action.type).label).slice(0, MAX_LABEL),
      action,
    };
    const key = typeof s.key === 'string' ? normalizeCombo(s.key) : null;
    if (key && !keys.has(key)) {
      keys.add(key);
      out.key = key;
    }
    list.push(out);
  }
  return { list, dropped };
}

export function loadConfig(storage: Pick<Storage, 'getItem'> = localStorage): LoadResult {
  try {
    const raw = storage.getItem(STORAGE_KEY);
    return parseConfig(raw == null ? null : JSON.parse(raw));
  } catch {
    return { config: emptyConfig(), dropped: 0, readOnly: false };
  }
}

export function saveConfig(c: ShortcutConfig, storage: Pick<Storage, 'setItem'> = localStorage): boolean {
  try {
    storage.setItem(STORAGE_KEY, JSON.stringify(c));
    return true;
  } catch {
    return false; // storage full or disabled
  }
}

let counter = 0;
export function newId(): string {
  counter++;
  return `sc-${Date.now().toString(36)}-${counter.toString(36)}`;
}

// ---------- editing the list ----------

export function upsertShortcut(c: ShortcutConfig, s: Shortcut): ShortcutConfig {
  const i = c.shortcuts.findIndex((x) => x.id === s.id);
  if (i < 0 && c.shortcuts.length >= MAX_SHORTCUTS) throw new Error(tr('shortcuts.error.max', { n: MAX_SHORTCUTS }));
  const clean: Shortcut = { ...s, label: s.label.trim().slice(0, MAX_LABEL) || actionInfo(s.action.type).label };
  if (!clean.key) delete clean.key;
  // A key moved to this button leaves the one that had it.
  const others = c.shortcuts.map((x) => (x.id !== s.id && clean.key && x.key === clean.key ? withoutKey(x) : x));
  const shortcuts = i < 0 ? [...others, clean] : others.map((x) => (x.id === s.id ? clean : x));
  return { ...c, shortcuts };
}

function withoutKey(s: Shortcut): Shortcut {
  const rest = { ...s };
  delete rest.key;
  return rest;
}

export function removeShortcut(c: ShortcutConfig, id: string): ShortcutConfig {
  return { ...c, shortcuts: c.shortcuts.filter((x) => x.id !== id) };
}

export function moveShortcut(c: ShortcutConfig, id: string, to: number): ShortcutConfig {
  const from = c.shortcuts.findIndex((x) => x.id === id);
  if (from < 0) return c;
  const list = c.shortcuts.slice();
  const [s] = list.splice(from, 1);
  list.splice(Math.max(0, Math.min(to, list.length)), 0, s);
  return { ...c, shortcuts: list };
}
