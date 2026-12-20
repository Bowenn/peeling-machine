// View choice in the URL (?view=), with localStorage fallbacks. Never touches ?q=.
import { useCallback, useEffect, useRef, useState } from 'react';
import type { ViewName } from './exchange';

const VIEWS: readonly ViewName[] = ['list', 'timeline', 'domains'];
const isView = (v: unknown): v is ViewName => typeof v === 'string' && (VIEWS as readonly string[]).includes(v);

export function readLS<T>(key: string, fallback: T): T {
  try {
    const raw = localStorage.getItem(key);
    return raw == null ? fallback : { ...fallback, ...JSON.parse(raw) };
  } catch {
    return fallback;
  }
}

export function writeLS(key: string, value: unknown) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
  } catch {
    /* private mode / quota: the setting just isn't remembered */
  }
}

function viewFromLocation(): ViewName {
  const v = new URLSearchParams(location.search).get('view');
  if (isView(v)) return v;
  try {
    const s = localStorage.getItem('pm.view');
    if (isView(s)) return s;
  } catch {
    /* ignore */
  }
  return 'list';
}

/**
 * The active view. Order of truth: ?view= in the URL, then localStorage "pm.view", then List.
 * Changing it rewrites only the `view` param with replaceState, so ?q= and any other params stay as they are.
 * Keys 1 / 2 / 3 switch views when focus is not in a text field.
 */
export function useViewState(): [ViewName, (v: ViewName) => void] {
  const [view, setViewState] = useState<ViewName>(viewFromLocation);

  const setView = useCallback((v: ViewName) => {
    setViewState(v);
    const url = new URL(location.href);
    if (v === 'list') url.searchParams.delete('view');
    else url.searchParams.set('view', v);
    history.replaceState(history.state, '', url);
    try {
      localStorage.setItem('pm.view', v);
    } catch {
      /* ignore */
    }
  }, []);

  useEffect(() => {
    const onPop = () => setViewState(viewFromLocation());
    const onKey = (ev: KeyboardEvent) => {
      if (ev.metaKey || ev.ctrlKey || ev.altKey || ev.defaultPrevented) return;
      const t = ev.target as HTMLElement | null;
      if (t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))) return;
      if (document.querySelector('.modal-backdrop')) return; // not behind a dialog
      const v = ({ '1': 'list', '2': 'timeline', '3': 'domains' } as const)[ev.key as '1' | '2' | '3'];
      if (v) {
        ev.preventDefault();
        setView(v);
      }
    };
    window.addEventListener('popstate', onPop);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('popstate', onPop);
      window.removeEventListener('keydown', onKey);
    };
  }, [setView]);

  return [view, setView];
}

/** Default view-column share of the main area at ≥ 1200 px. Below 1200 px every view uses 45 %. */
/** "diff" is the column while a diff fills the detail pane (B4): 0.2 clamps to the 420 px minimum. */
export type SplitKey = ViewName | 'diff';
export const DEFAULT_SPLIT: Record<SplitKey, number> = { list: 0.45, timeline: 0.58, domains: 0.45, diff: 0.2 };

/** Column ratio per view, stored as localStorage "pm.split.<view>". */
export function useSplit(view: SplitKey): [number, (r: number) => void] {
  const [ratios, setRatios] = useState(() =>
    Object.fromEntries([...VIEWS, 'diff' as const].map((v) => [v, readLS(`pm.split.${v}`, { r: DEFAULT_SPLIT[v] }).r])) as Record<SplitKey, number>,
  );
  const set = useCallback(
    (r: number) => {
      const c = Math.min(0.7, Math.max(0.2, r));
      setRatios((prev) => ({ ...prev, [view]: c }));
      writeLS(`pm.split.${view}`, { r: c });
    },
    [view],
  );
  return [ratios[view], set];
}

/** useState that mirrors itself into localStorage (debounced, so drag/zoom doesn't write every frame). */
export function useStoredState<T extends object>(key: string, fallback: T): [T, (u: T | ((p: T) => T)) => void] {
  const [v, setV] = useState<T>(() => readLS(key, fallback));
  const timer = useRef<number | undefined>(undefined);
  useEffect(() => {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => writeLS(key, v), 300);
    return () => window.clearTimeout(timer.current);
  }, [key, v]);
  return [v, setV];
}
