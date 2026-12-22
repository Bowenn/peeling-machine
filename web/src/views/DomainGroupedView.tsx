// Domain-grouped view: host → path → exchanges, with counts, badges and stable
// ordering. Grouping and ordering live in domainTree.ts.
import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { DiffTag } from './diffTags';
import type * as React from 'react';
import type { Exchange } from '../types';
import { formatClock, formatMs, hasTrouble, labelTone, startMs, statusText, statusTone, type NodeStats } from './exchange';
import { isStream, methodLabel, streamSummary } from '../stream';
import {
  buildTree, flattenRows, newTreeOrder, openRule, pathNodeKey, type Row, type TNode, type TreeSort,
} from './domainTree';
import { useSize } from './hooks';
import { useStoredState } from './persist';
import { Badges } from './Badges';
import { HeldChip, Icon } from './icons';
import { Menu } from './Menu';
import { EmptyState } from './EmptyState';
import { useT } from '../i18n';

export const TREE = {
  ROW_H: 28,
  INDENT: 16,
  BASE_PAD: 10,
  OVERSCAN: 12, // rows
  WIDE_W: 760, // ≥ this: full labels in the view bar
  COMPACT_W: 560, // < this: N column only, "⋯" menu
  FLASH_MS: 600,
} as const;

interface TreeSettings {
  /** Hosts / domains the user folded (hosts start open). */
  closed: string[];
  /** Paths the user opened (paths start closed). */
  open: string[];
  sort: TreeSort;
  ids: boolean;
  nest: boolean;
}
const DEFAULTS: TreeSettings = { closed: [], open: [], sort: 'first', ids: false, nest: false };

export interface DomainTreeProps {
  exchanges: readonly Exchange[];
  total: number;
  selectedId: number | null;
  onSelect: (id: number | null) => void;
  onClearFilter?: () => void;
  /** Override the width rule. */
  mode?: 'wide' | 'mid' | 'compact';
  /** Shown below the tree (the "load older" control). */
  footer?: React.ReactNode;
}

export function DomainGroupedView({ exchanges, total, selectedId, onSelect, onClearFilter, mode: modeProp, footer }: DomainTreeProps) {
  const { t } = useT();
  const [st, setSt] = useStoredState<TreeSettings>('pm.tree', DEFAULTS);
  const [rootRef, rootSize] = useSize<HTMLDivElement>();
  const [rowsRef, rowsSize, rowsEl] = useSize<HTMLDivElement>();
  const [scrollTop, setScrollTop] = useState(0);
  const [focusKey, setFocusKey] = useState<string | null>(null);
  const mode = modeProp ?? (rootSize.width >= TREE.WIDE_W ? 'wide' : rootSize.width >= TREE.COMPACT_W || !rootSize.width ? 'mid' : 'compact');
  const compact = mode === 'compact';

  const closed = useMemo(() => new Set(st.closed), [st.closed]);
  const open = useMemo(() => new Set(st.open), [st.open]);

  // ---- stable order: live traffic never re-sorts rows (see TreeOrder)
  const ord = useRef(newTreeOrder());
  const tree = useMemo(
    () => buildTree(exchanges, { ids: st.ids, nest: st.nest, sort: st.sort }, ord.current),
    [exchanges, st.ids, st.nest, st.sort],
  );

  // ---- flatten visible rows
  const isOpen = useMemo(() => openRule(closed, open), [open, closed]);
  const rows = useMemo(() => flattenRows(tree, isOpen), [tree, isOpen]);
  const indexOf = useMemo(() => new Map(rows.map((r, i) => [r.node.key, i])), [rows]);
  const nodeByKey = useMemo(() => {
    const m = new Map<string, TNode>();
    const walk = (nodes: TNode[]) => nodes.forEach((n) => (m.set(n.key, n), walk(n.children)));
    walk(tree);
    return m;
  }, [tree]);

  // ---- open / close
  const setOpen = useCallback(
    (n: TNode, value: boolean) =>
      setSt((s) => {
        if (n.kind === 'path') {
          const o = new Set(s.open);
          if (value) o.add(n.key);
          else o.delete(n.key);
          return { ...s, open: [...o] };
        }
        const c = new Set(s.closed);
        if (value) c.delete(n.key);
        else c.add(n.key);
        return { ...s, closed: [...c] };
      }),
    [setSt],
  );
  const setSubtree = useCallback(
    (n: TNode, value: boolean) =>
      setSt((s) => {
        const o = new Set(s.open);
        const c = new Set(s.closed);
        const walk = (x: TNode) => {
          if (x.kind === 'path') value ? o.add(x.key) : o.delete(x.key);
          else if (x.kind !== 'leaf') value ? c.delete(x.key) : c.add(x.key);
          x.children.forEach(walk);
        };
        walk(n);
        return { ...s, open: [...o], closed: [...c] };
      }),
    [setSt],
  );
  const expandAll = () => setSt((s) => ({ ...s, closed: [], open: [...nodeByKey.values()].filter((n) => n.kind === 'path').map((n) => n.key) }));
  const collapseAll = () => setSt((s) => ({ ...s, open: [], closed: tree.map((n) => n.key) }));
  const focusErrors = () =>
    setSt((s) => {
      const nodes = [...nodeByKey.values()];
      return {
        ...s,
        open: nodes.filter((n) => n.kind === 'path' && hasTrouble(n.stats)).map((n) => n.key),
        closed: nodes.filter((n) => (n.kind === 'host' || n.kind === 'domain') && !hasTrouble(n.stats)).map((n) => n.key),
      };
    });

  // ---- reveal the selection (expand host + path, scroll into view) unless it came from a click here
  const clicked = useRef(false);
  const pendingScroll = useRef<string | null>(null);
  const [reveal, setReveal] = useState(0);
  useEffect(() => {
    if (selectedId == null) return;
    if (clicked.current) {
      clicked.current = false;
      return;
    }
    const e = exchanges.find((x) => x.id === selectedId);
    if (!e) return;
    const pk = pathNodeKey(e, st.ids);
    const leafKey = nodeByKey.get(pk)?.kind === 'leaf' ? pk : `#${e.id}`;
    setSt((s) => {
      const parentDomainKey = [...nodeByKey.values()].find((n) => n.kind === 'domain' && n.children.some((c) => c.key === e.host))?.key;
      const c = s.closed.filter((k) => k !== e.host && k !== parentDomainKey);
      const o = nodeByKey.get(pk)?.kind === 'path' && !s.open.includes(pk) ? [...s.open, pk] : s.open;
      return c.length === s.closed.length && o === s.open ? s : { ...s, closed: c, open: o };
    });
    setFocusKey(leafKey);
    pendingScroll.current = leafKey;
    setReveal((n) => n + 1); // runs the scroll below once the expanded rows are laid out
    // only when the selection changes
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedId]);

  const scrollToKey = useCallback(
    (key: string) => {
      const i = indexOf.get(key);
      if (i == null || !rowsEl) return false;
      const y = i * TREE.ROW_H;
      if (y < rowsEl.scrollTop) rowsEl.scrollTop = y;
      else if (y + TREE.ROW_H > rowsEl.scrollTop + rowsEl.clientHeight) rowsEl.scrollTop = y + TREE.ROW_H - rowsEl.clientHeight;
      return true;
    },
    [indexOf, rowsEl],
  );

  // ---- scroll anchoring: keep the first visible row in place when rows are inserted above it
  const anchor = useRef<{ key: string; offset: number } | null>(null);
  useLayoutEffect(() => {
    const el = rowsEl;
    if (pendingScroll.current && scrollToKey(pendingScroll.current)) {
      pendingScroll.current = null;
      anchor.current = null;
      return;
    }
    const a = anchor.current;
    if (el && a) {
      const i = indexOf.get(a.key);
      if (i != null) {
        const want = i * TREE.ROW_H + a.offset;
        if (Math.abs(want - el.scrollTop) >= 1 && el.scrollTop > 0) el.scrollTop = want;
      }
    }
  }, [rows, indexOf, rowsEl, scrollToKey, reveal]);
  const onScroll = (ev: React.UIEvent<HTMLDivElement>) => {
    const y = ev.currentTarget.scrollTop;
    setScrollTop(y);
    const i = Math.floor(y / TREE.ROW_H);
    const r = rows[i];
    anchor.current = r ? { key: r.node.key, offset: y - i * TREE.ROW_H } : null;
  };

  // ---- badge flash when a node's error / live / held counts go up
  const prev = useRef(new Map<string, NodeStats>());
  const [flash, setFlash] = useState<Map<string, Set<string>>>(new Map());
  useEffect(() => {
    const next = new Map<string, Set<string>>();
    for (const n of nodeByKey.values()) {
      if (n.kind === 'leaf' && !n.single) continue;
      const p = prev.current.get(n.key);
      if (p) {
        const f = new Set<string>();
        (['e4', 'e5', 'ee'] as const).forEach((k) => n.stats[k] > p[k] && f.add(k));
        if (f.size) next.set(n.key, f);
      }
      prev.current.set(n.key, n.stats);
    }
    if (!next.size) return;
    setFlash(next);
    const timer = window.setTimeout(() => setFlash(new Map()), TREE.FLASH_MS);
    return () => window.clearTimeout(timer);
  }, [nodeByKey]);

  // ---- keyboard (roving focus, aria-activedescendant)
  const focusIdx = focusKey != null ? indexOf.get(focusKey) ?? -1 : -1;
  const moveFocus = (i: number) => {
    const r = rows[Math.max(0, Math.min(rows.length - 1, i))];
    if (!r) return;
    setFocusKey(r.node.key);
    scrollToKey(r.node.key);
  };
  const activate = (r: Row) => {
    if (r.node.kind === 'leaf') {
      clicked.current = true;
      onSelect(r.node.e!.id);
    } else setOpen(r.node, !r.open);
  };
  const onKeyDown = (ev: React.KeyboardEvent) => {
    // Alt combos belong to the shortcut buttons (⌥⇧8 is * on Windows / Linux).
    if (ev.metaKey || ev.ctrlKey || ev.altKey) return;
    const r = rows[focusIdx];
    const k = ev.key;
    let handled = true;
    if (k === 'ArrowDown') moveFocus(focusIdx + 1);
    else if (k === 'ArrowUp') moveFocus(focusIdx < 0 ? 0 : focusIdx - 1);
    else if (k === 'Home') moveFocus(0);
    else if (k === 'End') moveFocus(rows.length - 1);
    else if (k === 'ArrowRight' && r) {
      if (ev.shiftKey && r.node.kind !== 'leaf') setSubtree(r.node, true);
      else if (r.node.kind !== 'leaf' && !r.open) setOpen(r.node, true);
      else if (r.node.kind !== 'leaf') moveFocus(focusIdx + 1);
    } else if (k === 'ArrowLeft' && r) {
      if (ev.shiftKey && r.node.kind !== 'leaf') setSubtree(r.node, false);
      else if (r.node.kind !== 'leaf' && r.open) setOpen(r.node, false);
      else if (r.node.parent) {
        setFocusKey(r.node.parent);
        scrollToKey(r.node.parent);
      }
    } else if ((k === ' ' || k === 'Enter') && r) activate(r);
    else if (k === 'e' || k === 'E') focusErrors();
    else if (k === '*' && r) {
      let n: TNode | undefined = r.node;
      while (n && n.kind !== 'host' && n.parent) n = nodeByKey.get(n.parent);
      if (n) setSubtree(n, true);
    } else if (k === 'Escape' && selectedId != null) onSelect(null);
    else handled = false;
    if (handled) {
      ev.preventDefault();
      ev.stopPropagation();
    }
  };

  // ---- view bar
  const sortItems = (['first', 'name', 'count', 'last'] as TreeSort[]).map((s) => ({
    label: t(`views.tree.sort.${s}`),
    checked: st.sort === s,
    onSelect: () => {
      ord.current.snapshot = null; // take a fresh snapshot for the new sort
      setSt((p) => ({ ...p, sort: s }));
    },
  }));
  const toggle = (k: 'ids' | 'nest') => setSt((s) => ({ ...s, [k]: !s[k] }));
  const sw = (k: 'ids' | 'nest', label: string) => (
    <button type="button" className={st[k] ? 'sw on' : 'sw'} role="switch" aria-checked={st[k]} onClick={() => toggle(k)}>
      <i />
      {label}
    </button>
  );
  const bar =
    mode === 'wide' ? (
      <div className="vbar">
        <button type="button" className="sbtn" onClick={expandAll}>
          <Icon name="expand" size={13} /> {t('views.tree.expand-all')}
        </button>
        <button type="button" className="sbtn" onClick={collapseAll}>
          <Icon name="collapse" size={13} /> {t('views.tree.collapse-all')}
        </button>
        <span className="vsep" />
        <button type="button" className="sbtn" title={t('views.tree.focus-errors-title')} onClick={focusErrors}>
          <Icon name="warn" size={12} /> {t('views.tree.focus-errors')}
        </button>
        <span className="sp" />
        {sw('ids', t('views.tree.collapse-ids'))}
        {sw('nest', t('views.tree.nest'))}
        <span className="vsep" />
        <Menu
          label={t('views.tree.sort')}
          align="right"
          button={
            <>
              <Icon name="sort" size={12} /> {sortItems.find((s) => s.checked)?.label} <Icon name="chevd" size={10} />
            </>
          }
          items={sortItems}
        />
      </div>
    ) : (
      <div className="vbar">
        <button type="button" className="sbtn ico" aria-label={t('views.tree.expand-all')} title={t('views.tree.expand-all')} onClick={expandAll}>
          <Icon name="expand" size={13} />
        </button>
        <button type="button" className="sbtn ico" aria-label={t('views.tree.collapse-all')} title={t('views.tree.collapse-all')} onClick={collapseAll}>
          <Icon name="collapse" size={13} />
        </button>
        <button type="button" className="sbtn" title={t('views.tree.focus-errors-title')} onClick={focusErrors}>
          <Icon name="warn" size={12} /> {compact ? t('views.tree.focus-errors-short') : t('views.tree.focus-errors')}
        </button>
        <span className="sp" />
        {compact ? (
          <Menu
            label={t('views.tree.more')}
            className="sbtn ico"
            align="right"
            button={<Icon name="more" />}
            items={[
              { label: t('views.tree.collapse-ids'), checked: st.ids, onSelect: () => toggle('ids') },
              { label: t('views.tree.nest'), checked: st.nest, onSelect: () => toggle('nest') },
              'sep',
              ...sortItems,
            ]}
          />
        ) : (
          <>
            {sw('ids', t('views.tree.collapse-ids-short'))}
            {sw('nest', t('views.tree.nest-short'))}
            <span className="vsep" />
            <Menu label={t('views.tree.sort')} className="sbtn ico" align="right" button={<Icon name="sort" size={13} />} items={sortItems} />
          </>
        )}
      </div>
    );

  const first = Math.max(0, Math.floor(scrollTop / TREE.ROW_H) - TREE.OVERSCAN);
  const last = Math.min(rows.length, Math.ceil((scrollTop + (rowsSize.height || 900)) / TREE.ROW_H) + TREE.OVERSCAN);

  return (
    <div className="tree pmv" ref={rootRef}>
      {bar}
      <div className="th" role="presentation">
        <span className="c1">{t('views.tree.col-name')}</span>
        {compact ? (
          <span className="cn">{t('views.tree.col-n')}</span>
        ) : (
          <>
            <span className="cn">{t('views.tree.col-n-id')}</span>
            <span className="cm">{t('views.tree.col-max')}</span>
            <span className="cl">{t('views.tree.col-last')}</span>
          </>
        )}
      </div>
      {exchanges.length === 0 ? (
        <EmptyState total={total} onClearFilter={onClearFilter} />
      ) : (
        <div
          className="tree-rows"
          ref={rowsRef}
          role="tree"
          aria-label={t('views.tree.aria')}
          tabIndex={0}
          aria-activedescendant={focusKey != null && focusIdx >= 0 ? rowId(focusKey) : undefined}
          onKeyDown={onKeyDown}
          onScroll={onScroll}
          onFocus={() => focusKey == null && rows[0] && setFocusKey(rows[0].node.key)}
        >
          <div style={{ height: rows.length * TREE.ROW_H, position: 'relative' }}>
            {rows.slice(first, last).map((r, j) => (
              <TreeRow
                key={r.node.key}
                row={r}
                top={(first + j) * TREE.ROW_H}
                compact={compact}
                selectedId={selectedId}
                focused={r.node.key === focusKey}
                flash={flash.get(r.node.key)}
                onClick={() => {
                  setFocusKey(r.node.key);
                  activate(r);
                }}
              />
            ))}
          </div>
        </div>
      )}
      {footer}
    </div>
  );
}

const rowId = (key: string) => 'tr-' + key.replace(/[^\w-]/g, (c) => '_' + c.charCodeAt(0).toString(16));

/** Vertical guide lines: one 1 px line under each ancestor's chevron. */
function guides(level: number): React.CSSProperties {
  if (level < 1) return {};
  const ks = Array.from({ length: level }, (_, k) => k);
  // background-image only, so row states (.sel, .err, :hover) keep their background-color
  return {
    backgroundImage: ks.map(() => 'linear-gradient(var(--border),var(--border))').join(','),
    backgroundPosition: ks.map((k) => `${TREE.BASE_PAD + k * TREE.INDENT + 7}px 0`).join(','),
    backgroundSize: ks.map(() => '1px 100%').join(','),
    backgroundRepeat: 'no-repeat',
  };
}

function PathName({ name, query }: { name: string; query?: string }) {
  const parts = name.split(':id');
  return (
    <>
      {parts.map((p, i) => (
        <span key={i}>
          {i > 0 && <span className="id">:id</span>}
          {p}
        </span>
      ))}
      {query && <span className="dim">{query}</span>}
    </>
  );
}

const TreeRow = memo(function TreeRow({
  row, top, compact, selectedId, focused, flash, onClick,
}: {
  row: Row;
  top: number;
  compact: boolean;
  selectedId: number | null;
  focused: boolean;
  flash?: Set<string>;
  onClick: () => void;
}) {
  const { t } = useT();
  const n = row.node;
  const pad = TREE.BASE_PAD + n.level * TREE.INDENT;
  const base: React.CSSProperties = { position: 'absolute', left: 0, right: 0, top, paddingLeft: pad, ...guides(n.level) };

  if (n.kind === 'leaf') {
    const e = n.e!;
    const cls = ['tr'];
    if (n.single) cls.push('cmp');
    if (e.id === selectedId) cls.push('sel');
    if (e.error) cls.push('err');
    if (e.state === 'held') cls.push('held');
    if (focused) cls.push('focus');
    const q = e.path.indexOf('?');
    return (
      <div
        id={rowId(n.key)}
        className={cls.join(' ')}
        style={base}
        role="treeitem"
        aria-level={n.level + 1}
        aria-selected={e.id === selectedId}
        onClick={onClick}
      >
        <span className="chev sp0" />
        <span className={`lm ${labelTone(e)}`}>{methodLabel(e)}</span>
        <span className={`ls ${statusTone(e)}`}>{statusText(e)}</span>
        <DiffTag id={e.id} />
        <span className="lp" title={e.path}>
          {isStream(e) && !e.path ? (
            <span className="dim">{streamSummary(e)}</span>
          ) : n.single ? (
            <PathName name={n.name} query={q >= 0 ? e.path.slice(q) : undefined} />
          ) : (
            e.path
          )}
        </span>
        <span className="ico">
          {e.state === 'held' && <HeldChip phase={e.hold?.phase} />}
          {(e.state === 'pending' || e.state === 'receiving') && <i className="ld" />}
          {e.replay_of != null && (
            <span className="p" title={t('views.replay-of', { id: e.replay_of })}>
              <Icon name="replay" size={12} />
            </span>
          )}
          {!!e.rewrites?.length && (
            <span className="o" title={e.rewrites.map((r) => r.name || r.rule_id).join(', ')}>
              <Icon name="swap" size={12} sw={1.5} />
            </span>
          )}
        </span>
        <span className="rt">
          <span className="cn">#{e.id}</span>
          {!compact && (
            <>
              <span className="cm">{e.state === 'done' ? formatMs(e.duration_ms) : '—'}</span>
              <span className="cl">{formatClock(startMs(e))}</span>
            </>
          )}
        </span>
      </div>
    );
  }

  const s = n.stats;
  const methods = n.kind === 'path' && !compact ? [...new Map(n.list.map((e) => [methodLabel(e), labelTone(e)])).entries()] : [];
  return (
    <div
      id={rowId(n.key)}
      className={`tr ${n.kind === 'domain' ? 'host' : n.kind}${focused ? ' focus' : ''}`}
      style={base}
      role="treeitem"
      aria-level={n.level + 1}
      aria-expanded={row.open}
      onClick={onClick}
    >
      <span className={row.open ? 'chev open' : 'chev'}>
        <Icon name="chev" size={12} />
      </span>
      <span className="nm" title={n.name}>
        {n.kind === 'path' ? <PathName name={n.name} /> : n.name}
      </span>
      {methods.length > 0 && (
        <span className="mm">
          {methods.map(([m, tone]) => (
            <span key={m} className={tone}>
              {m}
            </span>
          ))}
        </span>
      )}
      <span className="bgs">
        <Badges s={s} compact={compact} flash={flash} />
      </span>
      <span className="rt">
        <span className="cn">{s.n}</span>
        {!compact && (
          <>
            <span className="cm">{s.maxMs != null ? formatMs(s.maxMs) : '—'}</span>
            <span className="cl">{formatClock(s.lastMs)}</span>
          </>
        )}
      </span>
    </div>
  );
});
