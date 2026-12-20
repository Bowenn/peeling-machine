import { useEffect, useRef, useState } from 'react';

// A live exchange changes every UpdateInterval (250 ms); detail fetches that
// follow it (decoded bodies, diff sides) re-run at most this often while it
// streams, and at once when it finishes.
export const LIVE_REFETCH_MS = 1000;

// How long to wait before the next fetch for the same exchange: none when it
// is done (or another exchange), else what is left of LIVE_REFETCH_MS since
// the last one.
export function fetchDelay(live: boolean, lastAt: number, now: number, gap = LIVE_REFETCH_MS): number {
  return live ? Math.max(0, Math.min(gap, lastAt + gap - now)) : 0;
}

export interface Fetched<T> {
  key: string;
  data?: T;
  error?: unknown;
}

// Runs load whenever key changes, throttled while `live` (fetchDelay), for
// exchange `group`. A newer fetch aborts the one in flight, so superseded
// requests stop instead of finishing unseen; so does another group or
// unmounting. The last result stays until the next one lands.
export function useLiveFetch<T>(
  group: number | null,
  key: string | null,
  live: boolean,
  load: (signal: AbortSignal) => Promise<T>,
): Fetched<T> | null {
  const [res, setRes] = useState<Fetched<T> | null>(null);
  const last = useRef<{ group: number | null; at: number }>({ group: null, at: -Infinity });
  const ctl = useRef<AbortController | null>(null);
  const loadRef = useRef(load);
  loadRef.current = load;

  useEffect(() => {
    if (key == null) return;
    if (last.current.group !== group) {
      ctl.current?.abort();
      ctl.current = null;
      last.current = { group, at: -Infinity };
    }
    const t = window.setTimeout(() => {
      last.current = { group, at: Date.now() };
      ctl.current?.abort();
      const c = new AbortController();
      ctl.current = c;
      loadRef.current(c.signal).then(
        (data) => !c.signal.aborted && setRes({ key, data }),
        (error) => !c.signal.aborted && setRes({ key, error }),
      );
    }, fetchDelay(live, last.current.at, Date.now()));
    return () => window.clearTimeout(t);
  }, [group, key, live]);
  useEffect(() => () => ctl.current?.abort(), []);
  return res;
}
