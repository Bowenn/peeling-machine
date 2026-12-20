import { useEffect, useRef, useState } from 'react';
import { getExchange } from './api';
import type { Exchange } from './types';

export interface FullExchange {
  exchange: Exchange | undefined; // with bodies once loaded; the summary until then
  loading: boolean; // bodies are being fetched
  error?: string;
}

// The list holds body-less snapshots (bodies=0) for every finished
// exchange (live ones too, see forList); the detail pane needs the bodies. This fetches the full
// exchange (GET /api/exchanges/{id}) for a snapshot with bodies_omitted and
// keeps it while the summary's rev is unchanged. Snapshots that already have
// their bodies (live stream frames) pass through.
export function useFullExchange(ex: Exchange | undefined): FullExchange {
  const want = ex?.bodies_omitted ? `${ex.id}:${ex.rev ?? 0}` : null;
  const [got, setGot] = useState<{ key: string; ex?: Exchange; error?: string } | null>(null);
  // The last snapshot with bodies seen for this exchange: when a live one
  // finishes, its list entry loses its bodies, and the in-flight snapshot is
  // shown while the final one loads instead of a "Loading body…" flash.
  const lastFull = useRef<Exchange | undefined>(undefined);
  if (ex && !ex.bodies_omitted) lastFull.current = ex;
  else if (got?.key === want && got.ex) lastFull.current = got.ex;

  useEffect(() => {
    if (!want || !ex) return;
    let cancelled = false;
    getExchange(ex.id).then(
      (full) => !cancelled && setGot({ key: want, ex: full }),
      (e: Error) => !cancelled && setGot({ key: want, error: e.message }),
    );
    return () => {
      cancelled = true;
    };
    // ex is read only for its id, which is part of want.
  }, [want]);

  if (!want || !ex) return { exchange: ex, loading: false };
  if (got?.key !== want) {
    const prev = lastFull.current?.id === ex.id ? lastFull.current : undefined;
    return { exchange: prev ?? ex, loading: true };
  }
  if (got.error) return { exchange: ex, loading: false, error: got.error };
  // The fetch may have raced a newer summary; never show an older snapshot.
  const full = got.ex!;
  return { exchange: (full.rev ?? 0) >= (ex.rev ?? 0) ? full : ex, loading: false };
}
