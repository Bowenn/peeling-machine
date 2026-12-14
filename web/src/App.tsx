import { useEffect, useMemo, useRef, useState } from 'react';
import { ExchangeList } from './components/ExchangeList';
import { ExchangeDetail } from './components/ExchangeDetail';
import { Toolbar } from './components/Toolbar';
import { ReplayModal } from './components/ReplayModal';
import { BreakpointsDrawer } from './components/breakpoints/BreakpointsDrawer';
import { useHoldQueue } from './components/breakpoints/useHoldQueue';
import { RulesPanel } from './components/rules/RulesPanel';
import { useLiveExchanges } from './useLiveExchanges';
import { clearExchanges } from './api';
import type { Exchange } from './types';

export function App() {
  const { exchanges, status, clear, refresh } = useLiveExchanges();
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const [filter, setFilter] = useState('');
  const [methodFilter, setMethodFilter] = useState<string>('');
  const [editSource, setEditSource] = useState<Exchange | null>(null);
  // The replay response can beat its SSE event; keep it so selecting the new
  // exchange shows it right away.
  const [lastReplay, setLastReplay] = useState<Exchange | null>(null);
  const queue = useHoldQueue(exchanges);
  const [bpOpen, setBpOpen] = useState(false);
  const [rulesOpen, setRulesOpen] = useState(false);

  // Open the breakpoints drawer when something gets held while none was.
  const heldCount = queue.items.length;
  const prevHeld = useRef(0);
  useEffect(() => {
    if (heldCount > 0 && prevHeld.current === 0) setBpOpen(true);
    prevHeld.current = heldCount;
  }, [heldCount]);

  const filtered = useMemo(() => {
    const q = filter.trim().toLowerCase();
    return exchanges.filter((ex) => {
      if (methodFilter && ex.method !== methodFilter) return false;
      if (!q) return true;
      return (
        ex.host.toLowerCase().includes(q) ||
        ex.path.toLowerCase().includes(q) ||
        String(ex.status).includes(q)
      );
    });
  }, [exchanges, filter, methodFilter]);

  const selected: Exchange | undefined =
    exchanges.find((e) => e.id === selectedId) ??
    (lastReplay?.id === selectedId ? lastReplay : undefined);

  const onReplayed = (ex: Exchange) => {
    setLastReplay(ex);
    setSelectedId(ex.id);
  };

  const methods = useMemo(() => {
    const s = new Set<string>();
    exchanges.forEach((e) => s.add(e.method));
    return [...s].sort();
  }, [exchanges]);

  return (
    <div className="app">
      <Toolbar
        status={status}
        count={filtered.length}
        total={exchanges.length}
        filter={filter}
        onFilterChange={setFilter}
        methodFilter={methodFilter}
        onMethodFilterChange={setMethodFilter}
        methods={methods}
        heldCount={heldCount}
        breakpointsOpen={bpOpen}
        onToggleBreakpoints={() => setBpOpen((o) => !o)}
        onClear={async () => {
          await clearExchanges();
          clear();
          setSelectedId(null);
          await refresh();
        }}
      >
        <button className="btn" onClick={() => setRulesOpen(true)} title="Rewrite rules and throttling">
          ⇄ Rules
        </button>
      </Toolbar>
      <div className={bpOpen ? 'split with-drawer' : 'split'}>
        <ExchangeList
          exchanges={filtered}
          selectedId={selectedId}
          onSelect={setSelectedId}
        />
        <ExchangeDetail
          exchange={selected}
          originalAvailable={
            !!selected?.replay_of && exchanges.some((e) => e.id === selected.replay_of)
          }
          onSelect={setSelectedId}
          onReplayed={onReplayed}
          onEditReplay={setEditSource}
        />
        {bpOpen && (
          <BreakpointsDrawer
            queue={queue}
            selected={selected}
            onSelectExchange={setSelectedId}
            onClose={() => setBpOpen(false)}
          />
        )}
      </div>
      <RulesPanel open={rulesOpen} onClose={() => setRulesOpen(false)} selected={selected} />
      <ReplayModal
        source={editSource}
        onClose={() => setEditSource(null)}
        onSent={(ex) => {
          setEditSource(null);
          onReplayed(ex);
        }}
      />
    </div>
  );
}
