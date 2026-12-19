import { useMemo, useRef } from 'react';
import type { Exchange } from './types';
import { compileFilter, isTimeRelative, type FilterModel } from './filterQuery';
import { useNow } from './useNow';

// How often a relative window (last:5m) is re-evaluated, so old exchanges
// drop out without new traffic.
const RELATIVE_TICK_MS = 1000;

// Filters the newest-first exchange list with a model.
//
// Live traffic re-renders this every 50 ms batch, but mergeAll keeps the
// object of every exchange that did not change, so each result is cached per
// exchange object (WeakMap) for as long as the compiled filter lives: a batch
// only re-tests the snapshots it replaced. When the result has the same
// exchanges as last time, the previous array is returned, so memoized
// consumers don't re-render.
export function useFilteredExchanges(exchanges: Exchange[], model: FilterModel): Exchange[] {
  const relative = isTimeRelative(model);
  const now = useNow(relative, RELATIVE_TICK_MS);
  const compiled = useMemo(
    () => ({ match: compileFilter(model, now), cache: new WeakMap<Exchange, boolean>() }),
    // now only matters for relative windows; otherwise don't recompile per tick.
    [model, relative ? now : 0],
  );
  const prev = useRef<Exchange[]>([]);

  return useMemo(() => {
    const { match, cache } = compiled;
    const out: Exchange[] = [];
    for (const ex of exchanges) {
      let ok = cache.get(ex);
      if (ok === undefined) {
        ok = match(ex);
        cache.set(ex, ok);
      }
      if (ok) out.push(ex);
    }
    const p = prev.current;
    if (p.length === out.length && p.every((e, i) => e === out[i])) return p;
    prev.current = out;
    return out;
  }, [exchanges, compiled]);
}
