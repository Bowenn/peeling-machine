import { useEffect, useRef, useState } from 'react';
import type { Exchange } from './types';
import { isDone } from './types';
import { listExchanges, openLiveStream } from './api';

export type Status = 'connecting' | 'live' | 'error';

const MAX_KEPT = 1000;

// Merges incoming snapshots into the newest-first list by id. A snapshot that
// is not final never replaces a finished one (frames can be dropped, and a
// backfill can race the stream).
function mergeAll(prev: Exchange[], incoming: Iterable<Exchange>): Exchange[] {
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
      if (!(isDone(added[a]) && !isDone(ex))) added[a] = ex;
      continue;
    }
    const cur = (next ?? prev)[i];
    if (isDone(cur) && !isDone(ex)) continue;
    next ??= prev.slice();
    next[i] = ex;
  }
  if (added.length === 0) return next ?? prev;
  added.sort((a, b) => b.id - a.id);
  return [...added, ...(next ?? prev)].slice(0, MAX_KEPT);
}

// Subscribes to /api/stream?live=1 (exchanges appear when they start and
// update while they stream) and backfills with /api/exchanges. Exchanges are
// kept newest-first in state. Frames are batched per animation frame so a
// burst of updates costs one render.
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
    let frame = 0;

    const flush = () => {
      frame = 0;
      const batch = pending;
      pending = new Map();
      if (batch.size > 0) setExchanges((prev) => mergeAll(prev, batch.values()));
    };
    const onFrame = (ev: MessageEvent<string>) => {
      try {
        const ex: Exchange = JSON.parse(ev.data);
        const prev = pending.get(ex.id);
        if (!(prev && isDone(prev) && !isDone(ex))) pending.set(ex.id, ex);
        if (!frame) frame = requestAnimationFrame(flush);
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
      if (frame) cancelAnimationFrame(frame);
      es.close();
      esRef.current = null;
    };
  }, []);

  const clear = () => setExchanges([]);
  return { exchanges, status, clear, refresh };
}
