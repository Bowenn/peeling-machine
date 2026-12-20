// Diff state (B4): the A / B exchange ids, whether the diff fills the
// detail pane, picking B in a view, and the last diff for "Reopen last
// diff". Exchanges are fetched with bodies (decoded) by id, so a side that
// left the 1000-ring still works while the server has it.
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useLiveFetch } from '../../liveFetch';
import { ApiError, getExchangeDecoded } from '../../api';
import type { DecodedExchange, Exchange } from '../../types';
import { isDone } from '../../types';

export interface DiffState {
  a: number | null;
  b: number | null;
  open: boolean; // the diff fills the detail pane
  picking: 'a' | 'b' | null; // the next row click fills this slot
}

const CLOSED: DiffState = { a: null, b: null, open: false, picking: null };

export interface Diff {
  state: DiffState;
  last: { a: number; b: number } | null;
  open: (a: number, b: number) => void;
  pick: (a: number) => void; // A set, picking B
  pickSlot: (slot: 'a' | 'b') => void;
  setSlot: (slot: 'a' | 'b', id: number | null) => void;
  // A row click while picking: fills the slot and opens the diff. False when
  // not picking (the click selects as usual).
  onRowPicked: (id: number) => boolean;
  swap: () => void;
  cancelPick: () => void;
  close: () => void;
}

export function useDiff(): Diff {
  const [state, setState] = useState<DiffState>(CLOSED);
  const [last, setLast] = useState<{ a: number; b: number } | null>(null);
  useEffect(() => {
    if (state.open && state.a != null && state.b != null) setLast({ a: state.a, b: state.b });
  }, [state.open, state.a, state.b]);

  const open = useCallback((a: number, b: number) => setState({ a, b, open: true, picking: null }), []);
  const pick = useCallback((a: number) => setState((s) => ({ a, b: s.open ? s.b : null, open: s.open, picking: 'b' })), []);
  const pickSlot = useCallback((slot: 'a' | 'b') => setState((s) => ({ ...s, picking: slot })), []);
  const setSlot = useCallback((slot: 'a' | 'b', id: number | null) => setState((s) => ({ ...s, [slot]: id, picking: null })), []);
  const swap = useCallback(() => setState((s) => ({ ...s, a: s.b, b: s.a })), []);
  const cancelPick = useCallback(() => setState((s) => (s.open ? { ...s, picking: null } : CLOSED)), []);
  const close = useCallback(() => setState(CLOSED), []);
  const latest = useRef(state);
  latest.current = state;
  const onRowPicked = useCallback((id: number) => {
    const s = latest.current;
    if (!s.picking) return false;
    const next = { ...s, [s.picking]: id, picking: null };
    setState({ ...next, open: next.a != null && next.b != null ? true : s.open });
    return true;
  }, []);
  return useMemo(
    () => ({ state, last, open, pick, pickSlot, setSlot, onRowPicked, swap, cancelPick, close }),
    [state, last, open, pick, pickSlot, setSlot, onRowPicked, swap, cancelPick, close],
  );
}

export interface Side {
  id: number;
  summary?: Exchange; // the list entry, shown at once
  full?: DecodedExchange; // with bodies, fetched by id
  loading: boolean;
  gone: boolean; // neither the list nor the server has it
  fetched: boolean; // not in the list, but the server had it
}

// One diff side: the listed summary right away, the full exchange (decoded
// bodies) fetched by id, again whenever the listed snapshot changes (a live
// exchange finishing; while it streams at most once a second, see
// useLiveFetch).
export function useDiffSide(id: number | null, listed: Exchange[]): Side | null {
  const summary = id == null ? undefined : listed.find((e) => e.id === id);
  const rev = summary ? `${summary.rev ?? ''}:${summary.state ?? ''}` : '';
  const key = id == null ? null : `${id}:${rev}`;
  const res = useLiveFetch<DecodedExchange>(id, key, !!summary && !isDone(summary), (signal) =>
    getExchangeDecoded(id!, signal),
  );
  if (id == null) return null;
  const mine = res && res.key.split(':')[0] === String(id) ? res : null;
  const e = mine?.error as { message?: string } | undefined;
  const gone = !!e && (e instanceof ApiError ? e.status === 404 : /: 404$/.test(String(e.message)));
  return {
    id,
    summary: summary ?? mine?.data,
    full: mine?.data,
    loading: !mine || mine.key !== key,
    gone: !summary && gone,
    fetched: !summary && !!mine?.data,
  };
}
