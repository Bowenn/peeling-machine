// Where the filter query lives: the URL (?q=…, so a filter is a shareable
// link) and localStorage (recent searches and named saved filters).
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { parseQuery, serializeQuery, type FilterModel, type ParseError } from './filterQuery';

export const URL_PARAM = 'q';

export function readUrlQuery(): string {
  return new URLSearchParams(window.location.search).get(URL_PARAM) ?? '';
}

// Rewrites only ?q, keeping any other parameter and the hash. replaceState:
// typing should not fill the back button with one entry per keystroke.
export function writeUrlQuery(q: string) {
  const url = new URL(window.location.href);
  if (q.trim()) url.searchParams.set(URL_PARAM, q);
  else url.searchParams.delete(URL_PARAM);
  if (url.href !== window.location.href) window.history.replaceState(window.history.state, '', url);
}

export interface FilterQuery {
  query: string; // what the user sees and edits
  model: FilterModel;
  errors: ParseError[];
  setQuery: (q: string) => void;
  // Edits a copy of the current model and writes it back as the canonical
  // query (what chips do). Reads the latest query, not the last render's, so
  // two edits in one tick both land.
  editModel: (fn: (m: FilterModel) => void) => void;
}

// The query text is the single source of truth: the model is parsed from it,
// and chip edits write a new query (serializeQuery). It starts from, and is
// kept in, the URL.
export function useFilterQuery(): FilterQuery {
  const [query, setQueryState] = useState(readUrlQuery);
  const latest = useRef(query);
  useEffect(() => {
    const onPop = () => {
      latest.current = readUrlQuery();
      setQueryState(latest.current);
    };
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);
  const setQuery = useCallback((q: string) => {
    latest.current = q;
    setQueryState(q);
    writeUrlQuery(q);
  }, []);
  const editModel = useCallback(
    (fn: (m: FilterModel) => void) => {
      const m = parseQuery(latest.current).model;
      fn(m);
      setQuery(serializeQuery(m));
    },
    [setQuery],
  );
  const { model, errors } = useMemo(() => parseQuery(query), [query]);
  return { query, model, errors, setQuery, editModel };
}

// ---------- recent + saved searches ----------

export interface SavedFilter {
  name: string;
  query: string;
}

const RECENT_KEY = 'pm.filters.recent';
const SAVED_KEY = 'pm.filters.saved';
export const MAX_RECENT = 10;

function load<T>(key: string, valid: (v: unknown) => v is T): T[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(key) ?? '[]');
    return Array.isArray(v) ? v.filter(valid) : [];
  } catch {
    return [];
  }
}

// Same-tab listeners (the storage event only reaches other tabs): every
// useSearchHistory instance (filter bar, shortcut buttons) stays in step.
const LOCAL_EVENT = 'pm-search-history';

function store(key: string, v: unknown) {
  try {
    localStorage.setItem(key, JSON.stringify(v));
  } catch {
    /* storage full or disabled: keep the in-memory copy */
  }
  window.dispatchEvent(new CustomEvent(LOCAL_EVENT, { detail: { key, value: v } }));
}

const isString = (v: unknown): v is string => typeof v === 'string';
const isSaved = (v: unknown): v is SavedFilter =>
  typeof v === 'object' && v !== null && isString((v as SavedFilter).name) && isString((v as SavedFilter).query);

// Newest first, without duplicates. A query that extends the newest one
// replaces it, so a pause mid-typing ("host:api" then "host:api.dev") leaves
// one entry.
export function pushRecent(list: string[], q: string): string[] {
  q = q.trim();
  if (!q) return list;
  if (list[0] === q) return list;
  const rest = list.filter((x) => x !== q);
  if (rest.length && q.startsWith(rest[0])) rest.shift();
  return [q, ...rest].slice(0, MAX_RECENT);
}

// Saving under an existing name replaces it (case-insensitive), in place.
export function upsertSaved(list: SavedFilter[], f: SavedFilter): SavedFilter[] {
  const name = f.name.trim();
  const i = list.findIndex((x) => x.name.toLowerCase() === name.toLowerCase());
  const item = { name, query: f.query.trim() };
  if (i < 0) return [...list, item];
  const next = list.slice();
  next[i] = item;
  return next;
}

export interface SearchHistory {
  recent: string[];
  saved: SavedFilter[];
  addRecent: (q: string) => void;
  clearRecent: () => void;
  save: (name: string, query: string) => void;
  remove: (name: string) => void;
}

// localStorage-backed, and kept in step across tabs via the storage event.
export function useSearchHistory(): SearchHistory {
  const [recent, setRecent] = useState(() => load(RECENT_KEY, isString));
  const [saved, setSaved] = useState(() => load(SAVED_KEY, isSaved));
  useEffect(() => {
    const onStorage = (e: StorageEvent) => {
      if (e.key === RECENT_KEY) setRecent(load(RECENT_KEY, isString));
      if (e.key === SAVED_KEY) setSaved(load(SAVED_KEY, isSaved));
    };
    const onLocal = (e: Event) => {
      const { key, value } = (e as CustomEvent<{ key: string; value: unknown }>).detail;
      if (key === RECENT_KEY && Array.isArray(value)) setRecent(value.filter(isString));
      if (key === SAVED_KEY && Array.isArray(value)) setSaved(value.filter(isSaved));
    };
    window.addEventListener('storage', onStorage);
    window.addEventListener(LOCAL_EVENT, onLocal);
    return () => {
      window.removeEventListener('storage', onStorage);
      window.removeEventListener(LOCAL_EVENT, onLocal);
    };
  }, []);

  const addRecent = useCallback((q: string) => {
    setRecent((prev) => {
      const next = pushRecent(prev, q);
      if (next !== prev) store(RECENT_KEY, next);
      return next;
    });
  }, []);
  const clearRecent = useCallback(() => {
    setRecent([]);
    store(RECENT_KEY, []);
  }, []);
  const save = useCallback((name: string, query: string) => {
    if (!name.trim() || !query.trim()) return;
    setSaved((prev) => {
      const next = upsertSaved(prev, { name, query });
      store(SAVED_KEY, next);
      return next;
    });
  }, []);
  const remove = useCallback((name: string) => {
    setSaved((prev) => {
      const next = prev.filter((x) => x.name !== name);
      store(SAVED_KEY, next);
      return next;
    });
  }, []);
  return { recent, saved, addRecent, clearRecent, save, remove };
}
