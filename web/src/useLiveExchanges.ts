import { useEffect, useRef, useState } from 'react';
import type { Exchange } from './types';
import { isDone } from './types';
import { listExchanges, openLiveStream } from './api';

export type Status = 'connecting' | 'live' | 'error';

export const MAX_KEPT = 1000;
const BATCH_MS = 50;

// Only for servers without `rev` (they have no 'held' state either).
const STATE_RANK = { pending: 0, held: 0, receiving: 1, done: 2 } as const;

// Whether snapshot b is at least as far along as a, so an older one (e.g. a
// backfill that raced the stream) never replaces a newer one. `rev` decides
// when both have it: a breakpoint hold sends state back (held → pending), so
// state alone can't. Older servers: snapshots only move forward (pending →
// receiving → done, bodies only grow).
// Of two snapshots at the same rev, one with bodies beats one without (a
// bodies=0 backfill must not blank a frame that carried them).
export function notOlder(a: Exchange, b: Exchange): boolean {
  if (a.rev !== undefined && b.rev !== undefined) {
    if (b.rev !== a.rev) return b.rev > a.rev;
    return !b.bodies_omitted || !!a.bodies_omitted;
  }
  const ra = STATE_RANK[a.state ?? 'done'];
  const rb = STATE_RANK[b.state ?? 'done'];
  if (ra !== rb) return rb > ra;
  if (rb === STATE_RANK.done) return true;
  return (b.resp_body?.length ?? 0) >= (a.resp_body?.length ?? 0);
}

// Keeps the newest MAX_KEPT exchanges, plus any older one still in flight or
// held at a breakpoint: those are still in the hold queue (or still
// streaming), so they must stay selectable until they finish. Once one is
// done it goes with the next trim. The selected exchange (keepId) is kept
// too, so the detail pane doesn't lose it under traffic; it goes with the
// first trim after it is deselected.
export function trimKept(list: Exchange[], max = MAX_KEPT, keepId: number | null = null): Exchange[] {
  if (list.length <= max) return list;
  const out = list.slice(0, max);
  for (let i = max; i < list.length; i++) if (!isDone(list[i]) || list[i].id === keepId) out.push(list[i]);
  return out;
}

// Decoded byte length of a base64 body.
function b64Size(b?: string): number {
  if (!b) return 0;
  const pad = b.endsWith('==') ? 2 : b.endsWith('=') ? 1 : 0;
  return (b.length * 3) / 4 - pad;
}

// A body-less copy, as the server sends with bodies=0.
export function withoutBodies(e: Exchange): Exchange {
  if (e.bodies_omitted) return e;
  const { req_body, resp_body, resp_timing: _t, messages: _m, ...rest } = e;
  return { ...rest, bodies_omitted: true, req_size: b64Size(req_body), resp_size: b64Size(resp_body) };
}

// What the live list keeps of a snapshot. A finished exchange is kept
// without bodies or messages (each up to the body cap, so MAX_KEPT of them
// could hold gigabytes); the detail pane, diff, cURL and replay fetch them
// by id (useFullExchange). resp_timing stays: it is bounded on the server
// and the Timeline draws stream chunks from it. An exchange still in flight
// keeps its bodies, so the live viewers keep streaming.
export function forList(e: Exchange): Exchange {
  if (!isDone(e) || e.bodies_omitted) return e;
  const s = withoutBodies(e);
  return e.resp_timing ? { ...s, resp_timing: e.resp_timing } : s;
}

// Merges incoming snapshots into the newest-first list by id, keeping
// whichever snapshot of an exchange is further along (finished ones without
// bodies, see forList).
export function mergeAll(prev: Exchange[], incoming: Iterable<Exchange>, keepId: number | null = null): Exchange[] {
  let next: Exchange[] | null = null;
  const index = new Map<number, number>();
  prev.forEach((e, i) => index.set(e.id, i));
  const added: Exchange[] = [];
  for (const raw of incoming) {
    const ex = forList(raw);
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
  // Merge, not prepend: a backfill can land after newer frames, and its
  // older exchanges belong below them.
  added.sort((a, b) => b.id - a.id);
  const base = next ?? prev;
  const out: Exchange[] = [];
  let i = 0;
  let j = 0;
  while (i < added.length || j < base.length) {
    if (j >= base.length || (i < added.length && added[i].id > base[j].id)) out.push(added[i++]);
    else out.push(base[j++]);
  }
  return trimKept(out, MAX_KEPT, keepId);
}

// Runs one backfill per 'open' of the stream, including each reconnect.
// The server subscribes before it answers, so by 'open' every later change
// will arrive as a frame and a list fetched from then on leaves no gap. A
// reconnect missed whatever happened while the stream was down, so it gets
// its own backfill. Results are merged by `rev`, so a slow backfill that
// lands after newer frames (or after a later backfill) is harmless. Returns
// a cancel function; nothing is applied after it is called.
export function backfillOnOpen(
  es: Pick<EventTarget, 'addEventListener' | 'removeEventListener'>,
  load: () => Promise<Exchange[]>,
  apply: (initial: Exchange[]) => void,
): () => void {
  let cancelled = false;
  const onOpen = () => {
    load()
      .then((initial) => {
        if (!cancelled) apply(initial);
      })
      .catch(() => {
        /* non-fatal; the stream may still work */
      });
  };
  es.addEventListener('open', onOpen);
  return () => {
    cancelled = true;
    es.removeEventListener('open', onOpen);
  };
}

// Subscribes to /api/stream?live=1 (exchanges appear when they start and
// update while they stream) and backfills with /api/exchanges (bodies=0:
// stream frames carry bodies, backfilled snapshots don't; finished ones are
// kept without them either way). Exchanges are kept newest-first in state. Frames are batched for BATCH_MS so a burst of
// updates costs one render. A timer, not requestAnimationFrame: rAF is paused
// in hidden tabs, which would freeze the list until the tab is shown again.
// selectedId is never trimmed (see trimKept).
export function useLiveExchanges(selectedId: number | null = null): {
  exchanges: Exchange[];
  status: Status;
  clear: () => void;
  refresh: () => Promise<void>;
} {
  const [exchanges, setExchanges] = useState<Exchange[]>([]);
  const [status, setStatus] = useState<Status>('connecting');
  const esRef = useRef<EventSource | null>(null);
  const keep = useRef(selectedId);
  keep.current = selectedId;

  const dropPending = useRef(() => {});

  // Merged, not replaced: frames that arrived while the list was fetched
  // (e.g. right after a Clear) are newer than it.
  const refresh = async () => {
    const initial = await listExchanges(500);
    setExchanges((prev) => mergeAll(prev, initial, keep.current));
  };

  useEffect(() => {
    let pending = new Map<number, Exchange>();
    let timer: ReturnType<typeof setTimeout> | null = null;

    const flush = () => {
      timer = null;
      const batch = pending;
      pending = new Map();
      if (batch.size > 0) setExchanges((prev) => mergeAll(prev, batch.values(), keep.current));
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
    dropPending.current = () => {
      pending = new Map();
      if (timer) clearTimeout(timer);
      timer = null;
    };

    // Backfill only once the stream is open (see backfillOnOpen), so
    // nothing that starts in between is missed; mergeAll reconciles the
    // overlap.
    const es = openLiveStream();
    esRef.current = es;
    es.addEventListener('open', () => setStatus('live'));
    es.addEventListener('error', () => setStatus('error'));
    es.addEventListener('exchange_started', onFrame);
    es.addEventListener('exchange_updated', onFrame);
    es.addEventListener('exchange', onFrame);

    const stopBackfill = backfillOnOpen(
      es,
      () => listExchanges(500),
      (initial) => setExchanges((prev) => mergeAll(prev, initial, keep.current)),
    );

    return () => {
      stopBackfill();
      if (timer) clearTimeout(timer);
      es.close();
      esRef.current = null;
    };
  }, []);

  // Frames still batched are from before the clear; flushing them would put
  // cleared exchanges back.
  const clear = () => {
    dropPending.current();
    setExchanges([]);
  };
  return { exchanges, status, clear, refresh };
}
