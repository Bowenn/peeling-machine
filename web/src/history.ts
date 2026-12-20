// "Load older" (B2b): pages of history from the server search, kept apart
// from the live list.
//
// The live list (useLiveExchanges) holds the newest MAX_KEPT exchanges plus
// older ones still in flight; it is contiguous down to its floor (see
// liveFloor). Older pages are fetched below that floor with the current
// filter (GET /api/exchanges?<filter>&before_id=…&bodies=0) and live in
// their own list, so the 1000 cap and trimKept still apply to live data
// only. The views get both, merged by id.
//
// While older pages are loaded, exchanges that the live list trims (the
// oldest finished ones, just above the older pages) are handed over to the
// older list instead of vanishing, so no gap opens between the two. The
// older list resets when the filter changes or the capture is cleared.
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { searchExchanges, type SearchPage } from './api';
import { compileFilter, toServerFilter, type FilterModel } from './filterQuery';
import type { Exchange } from './types';
import { isDone } from './types';
import { MAX_KEPT, withoutBodies } from './useLiveExchanges';

export const PAGE_SIZE = 200;

// The id the live list is complete down to: every exchange with an id at or
// above it is in the list. trimKept keeps the newest `max` and, past them,
// only exchanges still in flight (or selected), so below position max the
// list has gaps.
export function liveFloor(live: Exchange[], max = MAX_KEPT): number | null {
  if (live.length === 0) return null;
  return live[Math.min(live.length, max) - 1].id;
}

// The live list and the older pages as one newest-first list. Live
// snapshots win (they are fresher).
export function mergeForDisplay(live: Exchange[], older: Exchange[]): Exchange[] {
  if (older.length === 0) return live;
  const ids = new Set(live.map((e) => e.id));
  const out = live.concat(older.filter((e) => !ids.has(e.id)));
  out.sort((a, b) => b.id - a.id);
  return out;
}

export { withoutBodies };

export interface OlderPages {
  items: Exchange[]; // newest first, all below `anchor`
  anchor: number | null; // live floor the pages hang below; null: none loaded
  cursor: number | null; // before_id for the next page
  remaining: number | null; // matches below cursor (null: not asked yet)
  store?: SearchPage['store'];
}

export const NO_PAGES: OlderPages = { items: [], anchor: null, cursor: null, remaining: null };

// Applies one fetched page. `before` is the before_id it was asked with.
export function addPage(p: OlderPages, before: number | null, page: SearchPage): OlderPages {
  const ids = new Set(p.items.map((e) => e.id));
  const fresh = page.exchanges.filter((e) => !ids.has(e.id));
  const items = p.items.concat(fresh);
  const last = page.exchanges[page.exchanges.length - 1];
  return {
    items,
    anchor: p.anchor ?? before,
    cursor: last ? last.id : before,
    remaining: Math.max(0, page.total - page.exchanges.length),
    store: page.store,
  };
}

// Marks the first page as asked for, before it arrives: the pages hang below
// `before` from now on, so what the live list trims while the request is in
// flight is handed over (handOver needs an anchor) instead of falling into a
// gap above the page. A failed request retries from the same cursor.
export function beginLoad(p: OlderPages, before: number | null): OlderPages {
  if (p.anchor != null || before == null) return p;
  return { ...p, anchor: before, cursor: before };
}

// Moves what the live list trimmed (finished exchanges between the old and
// the new floor) into the older pages, so they stay listed. Only while pages
// are loaded; `keep` filters what is worth keeping.
export function handOver(
  p: OlderPages,
  prevLive: Exchange[],
  floor: number | null,
  keep: (e: Exchange) => boolean,
): OlderPages {
  if (p.anchor == null || floor == null || floor <= p.anchor) return p;
  const moved = prevLive.filter((e) => e.id >= p.anchor! && e.id < floor && isDone(e) && keep(e)).map(withoutBodies);
  const ids = new Set(p.items.map((e) => e.id));
  const items = moved.filter((e) => !ids.has(e.id)).concat(p.items);
  items.sort((a, b) => b.id - a.id);
  return { ...p, items, anchor: floor };
}

export interface HistoryState {
  older: Exchange[];
  remaining: number | null; // older matches not loaded yet
  store?: SearchPage['store'];
  complete: boolean; // false: pages are filtered locally, counts approximate
  loading: boolean;
  error: string | null;
  loadOlder: () => void;
  reset: () => void;
}

const PROBE_DEBOUNCE_MS = 300;
const PROBE_EVERY_MS = 2000;

// Pages older exchanges for the filter. Before the first page it asks for
// the count only (limit=1), so the control can say how much history matches.
export function useHistoryPages(live: Exchange[], model: FilterModel): HistoryState {
  const { filter, complete } = useMemo(() => toServerFilter(model), [model]);
  const key = useMemo(() => JSON.stringify(filter), [filter]);
  const match = useMemo(() => compileFilter(model), [model]);
  const [pages, setPages] = useState<{ key: string; p: OlderPages }>({ key, p: NO_PAGES });
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [epoch, setEpoch] = useState(0); // bumped by reset
  const p = pages.key === key ? pages.p : NO_PAGES;
  const floor = liveFloor(live);

  const latest = useRef({ p, floor, filter, key, complete, match });
  latest.current = { p, floor, filter, key, complete, match };
  const inflight = useRef<AbortController | null>(null);

  // A new filter (or a reset) drops the pages and any request in flight.
  useEffect(() => {
    inflight.current?.abort();
    inflight.current = null;
    setLoading(false);
    setError(null);
    setPages({ key, p: NO_PAGES });
  }, [key, epoch]);

  // Hand trimmed live exchanges over to the pages.
  const prevLive = useRef(live);
  useEffect(() => {
    const before = prevLive.current;
    prevLive.current = live;
    setPages((cur) => {
      if (cur.key !== latest.current.key) return cur;
      const next = handOver(cur.p, before, floor, latest.current.match);
      return next === cur.p ? cur : { key: cur.key, p: next };
    });
  }, [live, floor]);

  // Count what is older than the live list, until a page is loaded. The
  // floor moves with every trim under heavy traffic, so re-counting is
  // throttled (PROBE_EVERY_MS); a new filter is counted after a short pause.
  // A floor change only reschedules the timer (to the same instant): it
  // must not abort a count in flight, or under steady traffic none would
  // ever land. A newer count, a new filter or loading a page aborts it.
  const probing = p.anchor == null;
  const lastProbe = useRef(0);
  const keyChanged = useRef(0);
  const probeCtl = useRef<AbortController | null>(null);
  useEffect(() => {
    keyChanged.current = Date.now();
  }, [key, epoch]);
  useEffect(
    () => () => {
      probeCtl.current?.abort();
      probeCtl.current = null;
    },
    [key, probing, epoch],
  );
  useEffect(() => {
    if (!probing) return;
    const at = Math.max(lastProbe.current + PROBE_EVERY_MS, keyChanged.current + PROBE_DEBOUNCE_MS);
    const t = window.setTimeout(() => {
      lastProbe.current = Date.now();
      probeCtl.current?.abort();
      const ctl = new AbortController();
      probeCtl.current = ctl;
      searchExchanges(filter, { beforeId: latest.current.floor ?? undefined, limit: 1 }, ctl.signal).then(
        (page) =>
          !ctl.signal.aborted &&
          setPages((cur) =>
            cur.key === key && cur.p.anchor == null
              ? { key, p: { ...cur.p, remaining: page.total, store: page.store } }
              : cur,
          ),
        () => {
          /* the control still offers to load; errors show then */
        },
      );
    }, Math.max(0, at - Date.now()));
    return () => window.clearTimeout(t);
  }, [key, floor, probing, epoch]);

  const loadOlder = useCallback(() => {
    const { p, floor, filter, key } = latest.current;
    if (inflight.current) return;
    const before = p.cursor ?? floor;
    const ctl = new AbortController();
    inflight.current = ctl;
    setLoading(true);
    setError(null);
    setPages((cur) => (cur.key === key ? { key, p: beginLoad(cur.p, before) } : cur));
    searchExchanges(filter, { beforeId: before ?? undefined, limit: PAGE_SIZE }, ctl.signal)
      .then(
        (page) => {
          if (ctl.signal.aborted) return;
          setPages((cur) => (cur.key === key ? { key, p: addPage(cur.p, before, page) } : cur));
        },
        (e: Error) => {
          if (!ctl.signal.aborted) setError(e.message);
        },
      )
      .finally(() => {
        if (inflight.current === ctl) {
          inflight.current = null;
          setLoading(false);
        }
      });
  }, []);

  const reset = useCallback(() => setEpoch((n) => n + 1), []);

  return {
    older: p.items,
    remaining: p.remaining,
    store: p.store,
    complete,
    loading,
    error,
    loadOlder,
    reset,
  };
}
