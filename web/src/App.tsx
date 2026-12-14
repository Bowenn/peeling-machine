import { useEffect, useMemo, useRef, useState } from 'react';
import { ExchangeDetail } from './components/ExchangeDetail';
import { Toolbar } from './components/Toolbar';
import { FilterBar } from './components/FilterBar';
import { ReplayModal } from './components/ReplayModal';
import { BreakpointsDrawer } from './components/breakpoints/BreakpointsDrawer';
import { useHoldQueue } from './components/breakpoints/useHoldQueue';
import { RulesPanel } from './components/rules/RulesPanel';
import { HarButtons } from './components/har/HarButtons';
import { useLiveExchanges } from './useLiveExchanges';
import { useFilterQuery } from './filterState';
import { useFilteredExchanges } from './useFilteredExchanges';
import { mergeForDisplay, useHistoryPages } from './history';
import { useFullExchange } from './useFullExchange';
import { LoadOlder } from './views/LoadOlder';
import { clearExchanges } from './api';
import type { Exchange } from './types';
import { ListView } from './views/ListView';
import { TimelineView } from './views/TimelineView';
import { DomainGroupedView } from './views/DomainGroupedView';
import { MainSplit } from './views/MainSplit';
import { ViewSwitcher } from './views/ViewSwitcher';
import { useViewState } from './views/persist';
import { useMedia } from './views/hooks';
import './views/views.css';

export function App() {
  const { exchanges: live, status, clear, refresh } = useLiveExchanges();
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const filter = useFilterQuery();
  // Older pages of history (B2b) live apart from the live list; the views
  // see both, merged by id.
  const history = useHistoryPages(live, filter.model);
  const exchanges = useMemo(() => mergeForDisplay(live, history.older), [live, history.older]);
  const [editSource, setEditSource] = useState<Exchange | null>(null);
  // The replay response can beat its SSE event; keep it so selecting the new
  // exchange shows it right away.
  const [lastReplay, setLastReplay] = useState<Exchange | null>(null);
  const queue = useHoldQueue(live);
  const [bpOpen, setBpOpen] = useState(false);
  const [rulesOpen, setRulesOpen] = useState(false);
  const [view, setView] = useViewState();
  const wide = useMedia('(min-width: 1200px)');

  // Open the breakpoints drawer when something gets held while none was.
  const heldCount = queue.items.length;
  const prevHeld = useRef(0);
  useEffect(() => {
    if (heldCount > 0 && prevHeld.current === 0) setBpOpen(true);
    prevHeld.current = heldCount;
  }, [heldCount]);

  const filtered = useFilteredExchanges(exchanges, filter.model);

  const selected: Exchange | undefined =
    exchanges.find((e) => e.id === selectedId) ??
    (lastReplay?.id === selectedId ? lastReplay : undefined);
  // Listed exchanges may come without bodies (bodies=0); fetch them for the
  // detail pane.
  const full = useFullExchange(selected);

  const onReplayed = (ex: Exchange) => {
    setLastReplay(ex);
    setSelectedId(ex.id);
  };

  // Every view gets the same filtered list and the one selection (B3).
  const clearFilter = () => filter.setQuery('');
  const viewProps = {
    exchanges: filtered,
    total: exchanges.length,
    selectedId,
    onSelect: setSelectedId,
    onClearFilter: clearFilter,
    footer: <LoadOlder history={history} shown={filtered.length} />,
  };
  // A selection the filter hides keeps its detail pane, with a note. (A replay
  // that hasn't arrived on the stream yet is not in `exchanges` at all.)
  const hiddenByFilter =
    selectedId != null &&
    exchanges.some((e) => e.id === selectedId) &&
    !filtered.some((e) => e.id === selectedId);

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
        heldCount={heldCount}
        breakpointsOpen={bpOpen}
        onToggleBreakpoints={() => setBpOpen((o) => !o)}
        switcher={<ViewSwitcher view={view} onChange={setView} iconsOnly={!wide} />}
        onClear={async () => {
          await clearExchanges();
          clear();
          history.reset();
          setSelectedId(null);
          await refresh();
        }}
      >
        <button className="btn" onClick={() => setRulesOpen(true)} title="Rewrite rules and throttling">
          ⇄ Rules
        </button>
        <HarButtons model={filter.model} />
      </Toolbar>
      <FilterBar filter={filter} methods={methods} />
      <MainSplit
        view={view}
        viewColumn={
          view === 'timeline' ? (
            <TimelineView {...viewProps} />
          ) : view === 'domains' ? (
            <DomainGroupedView {...viewProps} />
          ) : (
            <ListView {...viewProps} />
          )
        }
        detail={
          <ExchangeDetail
            exchange={full.exchange}
            bodiesLoading={full.loading}
            bodiesError={full.error}
            originalAvailable={
              !!selected?.replay_of && exchanges.some((e) => e.id === selected.replay_of)
            }
            onSelect={setSelectedId}
            onReplayed={onReplayed}
            onEditReplay={setEditSource}
            hiddenByFilter={hiddenByFilter}
            onClearFilter={clearFilter}
          />
        }
        drawerOpen={bpOpen}
        drawer={
          <BreakpointsDrawer
            queue={queue}
            selected={selected}
            onSelectExchange={setSelectedId}
            onClose={() => setBpOpen(false)}
          />
        }
      />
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
