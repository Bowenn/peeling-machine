import { useCallback, useEffect, useMemo, useState } from 'react';
import type { Exchange, HeldItem } from '../../types';
import { listHeld } from '../../api';

const SAFETY_POLL_MS = 2000;

// Keeps the queue's display order: ids still held keep their place, newly
// held ids are appended (oldest first).
function reconcile(prev: number[], items: HeldItem[]): number[] {
  const live = new Set(items.map((i) => i.id));
  const kept = prev.filter((id) => live.has(id));
  const known = new Set(kept);
  const added = items.map((i) => i.id).filter((id) => !known.has(id)).sort((a, b) => a - b);
  return [...kept, ...added];
}

// The hold queue, re-fetched whenever the live exchange stream shows a hold
// start or end, plus a slow poll while anything is held (timeouts, dropped
// frames). `order` is the user's release order; move() reorders it.
export function useHoldQueue(exchanges: Exchange[]) {
  const [items, setItems] = useState<HeldItem[]>([]);
  const [order, setOrder] = useState<number[]>([]);
  const [error, setError] = useState<string | null>(null);

  const heldKey = useMemo(
    () =>
      exchanges
        .filter((e) => e.state === 'held')
        .map((e) => e.hold?.id ?? -e.id)
        .sort((a, b) => a - b)
        .join(','),
    [exchanges],
  );

  const refresh = useCallback(async () => {
    try {
      const list = await listHeld();
      setItems(list);
      setOrder((prev) => reconcile(prev, list));
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [heldKey, refresh]);

  const active = items.length > 0 || heldKey !== '';
  useEffect(() => {
    if (!active) return;
    const t = setInterval(() => void refresh(), SAFETY_POLL_MS);
    return () => clearInterval(t);
  }, [active, refresh]);

  const ordered = useMemo(() => {
    const byId = new Map(items.map((i) => [i.id, i]));
    return order.map((id) => byId.get(id)).filter((i): i is HeldItem => !!i);
  }, [items, order]);

  // Moves the item with id to index `to` in the display order.
  const move = useCallback((id: number, to: number) => {
    setOrder((prev) => {
      const from = prev.indexOf(id);
      if (from < 0) return prev;
      const next = prev.slice();
      next.splice(from, 1);
      next.splice(Math.max(0, Math.min(to, next.length)), 0, id);
      return next;
    });
  }, []);

  const reverse = useCallback(() => setOrder((prev) => prev.slice().reverse()), []);

  return { items: ordered, move, reverse, refresh, error };
}
