import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ExchangeDetail } from './components/ExchangeDetail';
import { Toolbar } from './components/Toolbar';
import { FilterBar } from './components/FilterBar';
import { ReplayModal } from './components/ReplayModal';
import { BreakpointsDrawer } from './components/breakpoints/BreakpointsDrawer';
import { SideDrawer, type DrawerTab } from './components/SideDrawer';
import { Toolbox } from './components/toolbox/Toolbox';
import { ToolboxContext, useToolboxState } from './components/toolbox/toolboxState';
import { SelectionDecode } from './components/toolbox/InContext';
import { DiffView } from './components/diff/DiffView';
import { DiffMenu, PickBar } from './components/diff/DiffMenu';
import { useDiff } from './components/diff/useDiff';
import { ShortcutRail } from './components/shortcuts/ShortcutRail';
import { ShortcutEditor } from './components/shortcuts/ShortcutEditor';
import { CheatSheet, ManageShortcuts } from './components/shortcuts/ShortcutModals';
import { ShortcutsContext, useShortcuts } from './components/shortcuts/useShortcuts';
import { isEditableTarget, modalOpen } from './components/shortcuts/keys';
import { DiffTagsContext } from './views/diffTags';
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
import { kindOf, type Exchange } from './types';
import { ListView } from './views/ListView';
import { TimelineView } from './views/TimelineView';
import { DomainGroupedView } from './views/DomainGroupedView';
import { MainSplit } from './views/MainSplit';
import { ViewSwitcher } from './views/ViewSwitcher';
import { useViewState } from './views/persist';
import { useMedia } from './views/hooks';
import { useT } from './i18n';
import './views/views.css';

export function App() {
  const { t } = useT();
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const { exchanges: live, status, clear, refresh } = useLiveExchanges(selectedId);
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
  // One drawer slot, two tabs (B4): Breakpoints · Tools.
  const [drawer, setDrawer] = useState<{ open: boolean; tab: DrawerTab }>({ open: false, tab: 'breakpoints' });
  const toggleTab = useCallback((tab: DrawerTab) => setDrawer((d) => (d.open && d.tab === tab ? { ...d, open: false } : { open: true, tab })), []);
  const showTools = useCallback(() => setDrawer({ open: true, tab: 'tools' }), []);
  const toolbox = useToolboxState(showTools);
  const diff = useDiff();
  const [diffMenuOpen, setDiffMenuOpen] = useState(false);
  const [rulesOpen, setRulesOpen] = useState(false);
  const [view, setView] = useViewState();
  // The view switcher shows its labels from 1440 px; below, icons with the
  // names in their titles leave the toolbar room for longer languages (B6).
  const wide = useMedia('(min-width: 1440px)');

  // Open the breakpoints drawer when something gets held while none was
  // (if Tools is showing, SideDrawer pulses the count instead).
  const heldCount = queue.items.length;
  const prevHeld = useRef(0);
  useEffect(() => {
    if (heldCount > 0 && prevHeld.current === 0) setDrawer((d) => (d.open ? d : { open: true, tab: 'breakpoints' }));
    prevHeld.current = heldCount;
  }, [heldCount]);

  const filtered = useFilteredExchanges(exchanges, filter.model);

  const selected: Exchange | undefined =
    exchanges.find((e) => e.id === selectedId) ??
    (lastReplay?.id === selectedId ? lastReplay : undefined);
  // Listed exchanges may come without bodies (bodies=0); fetch them for the
  // detail pane.
  const full = useFullExchange(selected);

  const onReplayed = useCallback((ex: Exchange) => {
    setLastReplay(ex);
    setSelectedId(ex.id);
  }, []);
  // Throws when the server refuses (the shortcut rail shows it; the toolbar
  // button alerts). The refresh only picks up what arrived meanwhile, so its
  // failure is not the clear's.
  const doClear = useCallback(async () => {
    await clearExchanges();
    clear();
    history.reset();
    setSelectedId(null);
    diff.close();
    await refresh().catch(() => {
      /* the stream still delivers new exchanges */
    });
  }, [clear, history, refresh, diff]);
  const onClearClick = useCallback(() => {
    doClear().catch((e) => window.alert(t('app.clear-failed', { error: e instanceof Error ? e.message : String(e) })));
  }, [doClear, t]);
  const sc = useShortcuts({ selectedId, query: filter.query, setQuery: filter.setQuery, onReplayed, clear: doClear, totalCount: exchanges.length });

  // A row click while picking fills the diff slot; ⌘/Ctrl-click diffs the
  // row with the selection. Only pointer clicks: arrow keys still select.
  const lastPointer = useRef({ t: 0, mod: false });
  useEffect(() => {
    const on = (e: PointerEvent) => (lastPointer.current = { t: Date.now(), mod: e.metaKey || e.ctrlKey });
    window.addEventListener('pointerdown', on, true);
    return () => window.removeEventListener('pointerdown', on, true);
  }, []);
  const selectFromView = (id: number | null) => {
    const p = lastPointer.current;
    const byPointer = Date.now() - p.t < 800;
    if (id != null && byPointer && diff.onRowPicked(id)) return;
    if (id != null && byPointer && p.mod && selectedId != null && id !== selectedId) {
      lastPointer.current = { t: 0, mod: false };
      diff.open(selectedId, id);
      return;
    }
    setSelectedId(id);
  };

  // Built-in keys (B4): t toggles Tools, d starts a diff, ? the cheat sheet,
  // Esc cancels picking / closes the diff.
  // d works only where the Diff… menu is drawn: not in diff mode, and not
  // for tcp / udp (their detail pane has no diff).
  const diffable = !diff.state.open && !!selected && kindOf(selected) !== 'tcp' && kindOf(selected) !== 'udp';
  const keyState = useRef({ selectedId, diffMenuOpen, diff, toggleTab, sc, diffable });
  keyState.current = { selectedId, diffMenuOpen, diff, toggleTab, sc, diffable };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const k = keyState.current;
      if (e.key === 'Escape' && !isEditableTarget(e.target) && !document.querySelector('.modal-backdrop, .sc-pop')) {
        if (k.diff.state.picking) {
          k.diff.cancelPick();
          e.preventDefault();
          e.stopPropagation();
        } else if (k.diff.state.open) {
          k.diff.close();
          e.preventDefault();
          e.stopPropagation();
        }
        return;
      }
      if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || isEditableTarget(e.target)) return;
      if (modalOpen()) return;
      if (e.key === '?') k.sc.setCheatOpen(true);
      else if (e.key === 't') k.toggleTab('tools');
      else if (e.key === 'd' && k.selectedId != null && k.diffable) {
        if (k.diffMenuOpen) {
          setDiffMenuOpen(false);
          k.diff.pick(k.selectedId);
        } else setDiffMenuOpen(true);
      } else return;
      e.preventDefault();
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, []);

  // Every view gets the same filtered list and the one selection (B3).
  const clearFilter = () => filter.setQuery('');
  const viewProps = {
    exchanges: filtered,
    total: exchanges.length,
    selectedId,
    onSelect: selectFromView,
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
    exchanges.forEach((e) => kindOf(e) === 'http' && s.add(e.method));
    return [...s].sort();
  }, [exchanges]);
  const kinds = useMemo(() => [...new Set(exchanges.map(kindOf))], [exchanges]);

  const pins = useMemo(() => ({ pin: sc.pin, isPinned: sc.isPinned, remove: sc.remove, config: sc.config }), [sc.pin, sc.isPinned, sc.remove, sc.config]);
  const tags = useMemo(
    () => (diff.state.open || diff.state.picking ? { a: diff.state.a, b: diff.state.b } : { a: null, b: null }),
    [diff.state],
  );

  return (
    <ToolboxContext.Provider value={toolbox.load}>
    <ShortcutsContext.Provider value={pins}>
    <DiffTagsContext.Provider value={tags}>
    <div className="app">
      <Toolbar
        status={status}
        count={filtered.length}
        total={exchanges.length}
        heldCount={heldCount}
        breakpointsOpen={drawer.open && drawer.tab === 'breakpoints'}
        onToggleBreakpoints={() => toggleTab('breakpoints')}
        toolsOpen={drawer.open && drawer.tab === 'tools'}
        onToggleTools={() => toggleTab('tools')}
        switcher={<ViewSwitcher view={view} onChange={setView} iconsOnly={!wide} />}
        onClear={onClearClick}
      >
        <button className="btn rules-btn" onClick={() => setRulesOpen(true)} title={t('app.rules-title')}>
          ⇄ <span className="tb-txt">{t('app.rules')}</span>
        </button>
        <HarButtons model={filter.model} />
      </Toolbar>
      <FilterBar filter={filter} methods={methods} kinds={kinds} rail={<ShortcutRail sc={sc} total={exchanges.length} />} />
      <MainSplit
        view={diff.state.open ? 'diff' : view}
        picking={!!diff.state.picking}
        viewColumn={
          <>
            <PickBar diff={diff} onCancel={diff.cancelPick} />
            {view === 'timeline' ? (
              <TimelineView {...viewProps} />
            ) : view === 'domains' ? (
              <DomainGroupedView {...viewProps} />
            ) : (
              <ListView {...viewProps} />
            )}
          </>
        }
        detail={
          diff.state.open ? (
            <DiffView diff={diff} listed={exchanges} selectedId={selectedId} />
          ) : (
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
            diffMenu={
              selected && (
                <DiffMenu selected={selected} listed={exchanges} diff={diff} open={diffMenuOpen} setOpen={setDiffMenuOpen} />
              )
            }
            onDiffWithOriginal={selected?.replay_of ? () => diff.open(selected.replay_of!, selected.id) : undefined}
          />
          )
        }
        drawerOpen={drawer.open}
        drawer={
          <SideDrawer
            tab={drawer.tab}
            onTab={(tab) => setDrawer({ open: true, tab })}
            onClose={() => setDrawer((d) => ({ ...d, open: false }))}
            heldCount={heldCount}
            breakpoints={<BreakpointsDrawer queue={queue} selected={selected} onSelectExchange={setSelectedId} />}
            tools={<Toolbox api={toolbox} selected={full.exchange} />}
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
      {sc.editor && <ShortcutEditor sc={sc} />}
      {sc.manageOpen && <ManageShortcuts sc={sc} />}
      {sc.cheatOpen && <CheatSheet sc={sc} view={view} />}
      <SelectionDecode exchangeId={selected?.id} />
    </div>
    </DiffTagsContext.Provider>
    </ShortcutsContext.Provider>
    </ToolboxContext.Provider>
  );
}
