import { useEffect, useRef, useState } from 'react';
import type { Exchange } from './types';
import { isDone } from './types';
import { listExchanges, openLiveStream } from './api';

export type Status = 'connecting' | 'live' | 'error';

const MAX_KEPT = 1000;
const BATCH_MS = 50;

// Only for servers without `rev` (they have no 'held' state either).
const STATE_RANK = { pending: 0, held: 0, receiving: 1, done: 2 } as const;

// Whether snapshot b is at least as far along as a, so an older one (e.g. a
// backfill that raced the stream) never replaces a newer one. `rev` decides
// when both have it: a breakpoint hold sends state back (held → pending), so
// state alone can't. Older servers: snapshots only move forward (pending →
// receiving → done, bodies only grow).
function notOlder(a: Exchange, b: Exchange): boolean {
  if (a.rev !== undefined && b.rev !== undefined) return b.rev >= a.rev;
  const ra = STATE_RANK[a.state ?? 'done'];
  const rb = STATE_RANK[b.state ?? 'done'];
  if (ra !== rb) return rb > ra;
  if (rb === STATE_RANK.done) return true;
  return (b.resp_body?.length ?? 0) >= (a.resp_body?.length ?? 0);
}

// Keeps the newest MAX_KEPT exchanges, plus any older one still in flight or
// held at a breakpoint: those are still in the hold queue (or still
// streaming), so they must stay selectable until they finish. Once one is
// done it goes with the next trim.
export function trimKept(list: Exchange[], max = MAX_KEPT): Exchange[] {
  if (list.length <= max) return list;
  const out = list.slice(0, max);
  for (let i = max; i < list.length; i++) if (!isDone(list[i])) out.push(list[i]);
  return out;
}

// Merges incoming snapshots into the newest-first list by id, keeping
// whichever snapshot of an exchange is further along.
export function mergeAll(prev: Exchange[], incoming: Iterable<Exchange>): Exchange[] {
  let next: Exchange[] | null = null;
  const index = new Map<number, number>();
  prev.forEach((e, i) => index.set(e.id, i));
  const added: Exchange[] = [];
  for (const ex of incoming) {
    const i = index.get(ex.id);
    if (i === undefined) {
      index.set(ex.id, -1 - added.length);
      added.push(ex);
      continue;
    }
    if (i < 0) {
      const a = -1 - i;
      if (notOlder(added[a], ex)) added[a] = ex;
      continue;
    }
    const cur = (next ?? prev)[i];
    if (!notOlder(cur, ex)) continue;
    next ??= prev.slice();
    next[i] = ex;
  }
  if (added.length === 0) return next ?? prev;
  added.sort((a, b) => b.id - a.id);
  return trimKept([...added, ...(next ?? prev)]);
}

// Subscribes to /api/stream?live=1 (exchanges appear when they start and
// update while they stream) and backfills with /api/exchanges. Exchanges are
// kept newest-first in state. Frames are batched for BATCH_MS so a burst of
// updates costs one render. A timer, not requestAnimationFrame: rAF is paused
// in hidden tabs, which would freeze the list until the tab is shown again.
export function useLiveExchanges(): {
  exchanges: Exchange[];
  status: Status;
  clear: () => void;
  refresh: () => Promise<void>;
} {
  const [exchanges, setExchanges] = useState<Exchange[]>([]);
  const [status, setStatus] = useState<Status>('connecting');
  const esRef = useRef<EventSource | null>(null);

  const refresh = async () => {
    const initial = await listExchanges(500);
    setExchanges(initial);
  };

  useEffect(() => {
    let cancelled = false;
    let pending = new Map<number, Exchange>();
    let timer: ReturnType<typeof setTimeout> | null = null;

    const flush = () => {
      timer = null;
      const batch = pending;
      pending = new Map();
      if (batch.size > 0) setExchanges((prev) => mergeAll(prev, batch.values()));
    };
    const onFrame = (ev: MessageEvent<string>) => {
      try {
        const ex: Exchange = JSON.parse(ev.data);
        const prev = pending.get(ex.id);
        if (!prev || notOlder(prev, ex)) pending.set(ex.id, ex);
        timer ??= setTimeout(flush, BATCH_MS);
      } catch {
        /* ignore bad frame */
      }
    };

    // Open the stream first, then backfill, so nothing that starts in
    // between is missed; mergeAll reconciles the overlap.
    const es = openLiveStream();
    esRef.current = es;
    es.addEventListener('open', () => setStatus('live'));
    es.addEventListener('error', () => setStatus('error'));
    es.addEventListener('exchange_started', onFrame);
    es.addEventListener('exchange_updated', onFrame);
    es.addEventListener('exchange', onFrame);

    listExchanges(500)
      .then((initial) => {
        if (!cancelled) setExchanges((prev) => mergeAll(prev, initial));
      })
      .catch(() => {
        /* non-fatal; SSE may still work */
      });

    return () => {
      cancelled = true;
      if (timer) clearTimeout(timer);
      es.close();
      esRef.current = null;
    };
  }, []);

  const clear = () => setExchanges([]);
  return { exchanges, status, clear, refresh };
}
