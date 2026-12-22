// Shortcut buttons at run time (B4): the persisted config (pm.shortcuts),
// the live targets (saved filters, throttle profiles, breakpoint rules),
// each button's transient state (running, ok, error, armed clear), the
// keyboard binding and the editor / manage / cheat sheet windows.
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { ApiError, listBreakpoints, replayExchange, updateBreakpoint } from '../../api';
import { t } from '../../i18n';
import { useSearchHistory } from '../../filterState';
import type { BreakpointRule, Exchange } from '../../types';
import { RulesError, getRewrites, putRewrites, setProfile, throttleProfiles } from '../rules/rulesApi';
import { isEditableTarget, matchShortcut, modalOpen } from './keys';
import {
  STORAGE_KEY,
  loadConfig,
  moveShortcut,
  removeShortcut,
  runShortcut,
  saveConfig,
  shortcutState,
  upsertShortcut,
  type Shortcut,
  type ShortcutAction,
  type ShortcutConfig,
  type ShortcutContext,
  type ThrottleInfo,
} from './shortcuts';

export interface RunState {
  running?: boolean; // shown after 150 ms
  ok?: boolean; // 600 ms flash
  error?: { message: string; retry?: boolean };
  armed?: boolean; // keyboard Clear: press again within 3 s
}

export type EditorTarget = { mode: 'new'; preset?: Partial<Shortcut>; anchor?: DOMRect } | { mode: 'edit'; id: string; anchor?: DOMRect };

export interface Shortcuts {
  config: ShortcutConfig;
  readOnly: boolean;
  ctx: ShortcutContext;
  run: Record<string, RunState>;
  press: (s: Shortcut, via: 'click' | 'key') => void;
  dismissError: (id: string) => void;
  save: (s: Shortcut) => void;
  remove: (id: string) => void;
  undoRemove: () => void;
  removed: Shortcut | null; // for the undo toast
  move: (id: string, to: number) => void;
  editor: EditorTarget | null;
  openEditor: (t: EditorTarget) => void;
  closeEditor: () => void;
  manageOpen: boolean;
  setManageOpen: (v: boolean) => void;
  cheatOpen: boolean;
  setCheatOpen: (v: boolean) => void;
  pin: (action: ShortcutAction) => void; // quick-create: opens the editor pre-filled
  isPinned: (action: ShortcutAction) => boolean;
  refreshTargets: () => void;
}

interface Deps {
  selectedId: number | null;
  query: string;
  setQuery: (q: string) => void;
  onReplayed: (ex: Exchange) => void;
  clear: () => Promise<void>;
  totalCount: number; // for the armed-clear hint
}

const sameAction = (a: ShortcutAction, b: ShortcutAction) => JSON.stringify(a) === JSON.stringify(b);

export function useShortcuts(deps: Deps): Shortcuts {
  const [{ config, readOnly }, setLoaded] = useState(() => {
    const r = loadConfig();
    return { config: r.config, readOnly: r.readOnly };
  });
  const history = useSearchHistory();
  const [throttles, setThrottles] = useState<ThrottleInfo[] | null>(null);
  const [breakpoints, setBreakpoints] = useState<BreakpointRule[] | null>(null);
  const [run, setRun] = useState<Record<string, RunState>>({});
  const [editor, setEditor] = useState<EditorTarget | null>(null);
  const [manageOpen, setManageOpen] = useState(false);
  const [cheatOpen, setCheatOpen] = useState(false);
  const [removed, setRemoved] = useState<{ s: Shortcut; index: number } | null>(null);
  const timers = useRef<Record<string, number[]>>({});

  // Other tabs.
  useEffect(() => {
    const on = (e: StorageEvent) => {
      if (e.key !== STORAGE_KEY) return;
      const r = loadConfig();
      setLoaded({ config: r.config, readOnly: r.readOnly });
    };
    window.addEventListener('storage', on);
    return () => window.removeEventListener('storage', on);
  }, []);

  const commit = useCallback(
    (next: ShortcutConfig) => {
      setLoaded((l) => ({ ...l, config: next }));
      if (!readOnly) saveConfig(next);
    },
    [readOnly],
  );

  // Live targets: on mount, on focus, after an action, and every 4 s while a
  // button depends on them (the Rules panel or the drawer may change them).
  const refreshTargets = useCallback(() => {
    getRewrites().then(
      (s) => setThrottles(throttleProfiles(s.rules).map((p) => ({ id: p.id, name: p.name, on: p.on }))),
      () => setThrottles((t) => t ?? []),
    );
    listBreakpoints().then(
      (l) => setBreakpoints(l.rules),
      () => setBreakpoints((b) => b ?? []),
    );
  }, []);
  const needsPoll = config.shortcuts.some((s) => s.action.type === 'toggle-throttle' || s.action.type === 'toggle-breakpoint');
  useEffect(() => {
    refreshTargets();
    window.addEventListener('focus', refreshTargets);
    const t = needsPoll ? window.setInterval(refreshTargets, 4000) : undefined;
    return () => {
      window.removeEventListener('focus', refreshTargets);
      window.clearInterval(t);
    };
  }, [refreshTargets, needsPoll]);

  const ctx: ShortcutContext = useMemo(
    () => ({ selectedId: deps.selectedId, query: deps.query, savedFilters: history.saved, throttles, breakpoints }),
    [deps.selectedId, deps.query, history.saved, throttles, breakpoints],
  );

  const later = (id: string, ms: number, fn: () => void) => {
    const t = window.setTimeout(fn, ms);
    (timers.current[id] ??= []).push(t);
  };
  const clearTimers = (id: string) => {
    (timers.current[id] ?? []).forEach((t) => window.clearTimeout(t));
    timers.current[id] = [];
  };
  const patchRun = (id: string, p: RunState | null) => setRun((r) => ({ ...r, [id]: p ? { ...r[id], ...p } : {} }));

  const latestDeps = useRef(deps);
  latestDeps.current = deps;
  const latestCtx = useRef(ctx);
  latestCtx.current = ctx;

  const execute = useCallback(async (s: Shortcut) => {
    const d = latestDeps.current;
    const id = s.id;
    clearTimers(id);
    patchRun(id, null);
    later(id, 150, () => patchRun(id, { running: true }));
    try {
      await runShortcut(s, latestCtx.current, {
        replay: async (exId) => {
          try {
            d.onReplayed(await replayExchange(exId));
          } catch (e) {
            if (e instanceof ApiError && e.status === 409) throw new Error(t('shortcuts.error.replay-truncated', { id: exId }));
            throw e;
          }
        },
        setQuery: d.setQuery,
        setThrottle: async (profile, on) => {
          const cur = await getRewrites();
          const next = await putRewrites(setProfile(cur.rules, profile, on), cur.version);
          setThrottles(throttleProfiles(next.rules).map((p) => ({ id: p.id, name: p.name, on: p.on })));
        },
        setBreakpoint: async (rule, on) => {
          const r = await updateBreakpoint({ ...rule, enabled: on });
          setBreakpoints((list) => list?.map((x) => (x.id === r.id ? r : x)) ?? list);
        },
        clear: d.clear,
      });
      clearTimers(id);
      patchRun(id, { running: false, ok: true, armed: false });
      later(id, 600, () => patchRun(id, { ok: false }));
    } catch (e) {
      clearTimers(id);
      const conflict = (e instanceof RulesError || e instanceof ApiError) && e.status === 409;
      const message = conflict && s.action.type === 'toggle-throttle' ? t('shortcuts.error.rules-conflict') : e instanceof Error ? e.message : String(e);
      patchRun(id, { running: false, error: { message, retry: conflict } });
      later(id, 6000, () => patchRun(id, { error: undefined }));
      refreshTargets();
    }
  }, [refreshTargets]);

  const press = useCallback(
    (s: Shortcut, via: 'click' | 'key') => {
      const st = shortcutState(s, latestCtx.current);
      if (st.broken) {
        setEditor({ mode: 'edit', id: s.id });
        return;
      }
      if (st.disabled) {
        if (via === 'key') {
          patchRun(s.id, { error: { message: st.disabled } });
          later(s.id, 2000, () => patchRun(s.id, { error: undefined }));
        }
        return;
      }
      // A key press arms Clear first; a second press within 3 s clears.
      if (s.action.type === 'clear' && via === 'key') {
        const armed = run[s.id]?.armed;
        if (!armed) {
          clearTimers(s.id);
          patchRun(s.id, { armed: true, error: undefined });
          later(s.id, 3000, () => patchRun(s.id, { armed: false }));
          return;
        }
      }
      void execute(s);
    },
    [execute, run],
  );

  // Global key binding. Never while typing, never with a modal's own keys.
  const runRef = useRef(run);
  runRef.current = run;
  const latestPress = useRef(press);
  latestPress.current = press;
  const latestConfig = useRef(config);
  latestConfig.current = config;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.repeat || isEditableTarget(e.target)) return;
      if (e.key === 'Escape') {
        const armed = Object.entries(runRef.current).find(([, r]) => r.armed);
        if (armed) patchRun(armed[0], { armed: false });
        return;
      }
      const s = matchShortcut(e, latestConfig.current.shortcuts);
      if (!s || modalOpen()) return;
      e.preventDefault();
      latestPress.current(s, 'key');
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);
  const save = useCallback((s: Shortcut) => commit(upsertShortcut(latestConfig.current, s)), [commit]);
  const remove = useCallback(
    (id: string) => {
      const c = latestConfig.current;
      const index = c.shortcuts.findIndex((x) => x.id === id);
      if (index < 0) return;
      setRemoved({ s: c.shortcuts[index], index });
      commit(removeShortcut(c, id));
    },
    [commit],
  );
  useEffect(() => {
    if (!removed) return;
    const t = window.setTimeout(() => setRemoved(null), 5000);
    return () => window.clearTimeout(t);
  }, [removed]);
  const undoRemove = useCallback(() => {
    if (!removed) return;
    const c = latestConfig.current;
    commit(moveShortcut({ ...c, shortcuts: [...c.shortcuts, removed.s] }, removed.s.id, removed.index));
    setRemoved(null);
  }, [removed, commit]);
  const move = useCallback((id: string, to: number) => commit(moveShortcut(latestConfig.current, id, to)), [commit]);
  const dismissError = useCallback((id: string) => patchRun(id, { error: undefined }), []);

  const pin = useCallback((action: ShortcutAction) => setEditor({ mode: 'new', preset: { action } }), []);
  const isPinned = useCallback((action: ShortcutAction) => config.shortcuts.some((s) => sameAction(s.action, action)), [config]);

  return {
    config,
    readOnly,
    ctx,
    run,
    press,
    dismissError,
    save,
    remove,
    undoRemove,
    removed: removed?.s ?? null,
    move,
    editor,
    openEditor: setEditor,
    closeEditor: useCallback(() => setEditor(null), []),
    manageOpen,
    setManageOpen,
    cheatOpen,
    setCheatOpen,
    pin,
    isPinned,
    refreshTargets,
  };
}

// For pin buttons in the Saved menu, the Rules panel and the breakpoints
// drawer. Null outside the provider (those buttons then don't show).
export const ShortcutsContext = createContext<Pick<Shortcuts, 'pin' | 'isPinned' | 'remove' | 'config'> | null>(null);

export function useShortcutPins() {
  return useContext(ShortcutsContext);
}
