// Timeline / waterfall view: one lane per host, bars at started_at with length
// duration_ms on a shared axis. Layout math lives in laneLayout.ts / timeScale.ts.
import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { isStream, methodLabel, streamSummary } from '../stream';
import { DiffTag } from './diffTags';
import type * as React from 'react';
import type { Exchange } from '../types';
import {
  barColor, barKind, durationMs, endMs, formatClock, formatMinSec, formatMs, isLive, isMocked, isoMs,
  isRewritten, labelTone, startMs, statusText, statusTone,
} from './exchange';
import { findGaps, formatWindow, makeScale, tickFrac, ticks, type Gap, type Scale } from './timeScale';
import {
  TL, groupByHost, layoutLanes, orderLanes, shortPath, type BarGeom, type LaneGeom, type LaneSort,
} from './laneLayout';
import { useClock, useSize } from './hooks';
import { useStoredState } from './persist';
import { Badges } from './Badges';
import { HeldChip, Icon } from './icons';
import { Menu } from './Menu';
import { EmptyState } from './EmptyState';
import { useT } from '../i18n';

const PRESETS = [5_000, 30_000, 120_000, 600_000];

interface TlSettings {
  spanMs: number;
  follow: boolean;
  sort: LaneSort;
  gaps: boolean;
  relative: boolean;
  collapsed: string[];
}
const DEFAULTS: TlSettings = { spanMs: 120_000, follow: true, sort: 'first', gaps: true, relative: false, collapsed: [] };

export interface TimelineProps {
  /** The filtered exchanges (any order). */
  exchanges: readonly Exchange[];
  /** Exchanges before filtering, for the empty state. */
  total: number;
  selectedId: number | null;
  onSelect: (id: number | null) => void;
  onClearFilter?: () => void;
  /** Freeze the clock (tests, screenshots). */
  now?: number;
  /** Override the width rule (< 760 px column → compact view bar). */
  compact?: boolean;
  /** Shown at the foot of the view (the "load older" control). */
  footer?: React.ReactNode;
}

export function TimelineView(props: TimelineProps) {
  const { exchanges, total, selectedId, onSelect, onClearFilter } = props;
  const { t } = useT();
  const [st, setSt] = useStoredState<TlSettings>('pm.tl', DEFAULTS);
  const [pinnedEnd, setPinnedEnd] = useState<number | null>(null);
  const [openGaps, setOpenGaps] = useState<ReadonlySet<number>>(new Set());
  const [hover, setHover] = useState<number | null>(null);
  const [cursorX, setCursorX] = useState<number | null>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [rootRef, rootSize, rootEl] = useSize<HTMLDivElement>();
  const [lanesRef, lanesSize, lanesEl] = useSize<HTMLDivElement>();
  const W = Math.max(1, lanesSize.width || rootSize.width - 1);
  const compact = props.compact ?? rootSize.width < TL.BAR_FULL_W;

  const anyLive = useMemo(() => exchanges.some(isLive), [exchanges]);
  const following = st.follow || pinnedEnd == null;
  const now = useClock(following ? 250 : 1000, following || anyLive, props.now);

  // ---- lanes: first-seen host order is kept in a ref so new hosts append and old lanes never move
  const seen = useRef<Map<string, number>>(new Map());
  const byHost = useMemo(() => groupByHost(exchanges, seen.current), [exchanges]);
  const order = useMemo(() => orderLanes(byHost, st.sort, seen.current), [byHost, st.sort]);

  // ---- extent of the data
  const extent = useMemo(() => {
    let s0 = Infinity;
    let s1 = -Infinity;
    for (const e of exchanges) {
      s0 = Math.min(s0, startMs(e));
      s1 = Math.max(s1, endMs(e, now));
    }
    if (!isFinite(s0)) return { s0: now - st.spanMs, s1: now };
    return { s0, s1: Math.max(s1, anyLive ? now : s1) };
  }, [exchanges, now, anyLive, st.spanMs]);
  const maxSpan = Math.max(10_000, (extent.s1 - extent.s0) * 1.1);
  const span = Math.min(Math.max(st.spanMs, TL.MIN_SPAN), Math.max(maxSpan, st.spanMs));

  // ---- window + scale
  const w1 = following ? now + (span * TL.FOLLOW_PAD) / W : pinnedEnd!;
  const w0 = w1 - span;
  // Every idle gap; the ones the user opened are drawn at true scale with a
  // marker that compresses them again.
  const allGaps = useMemo(
    () => (st.gaps ? findGaps(exchanges, now) : []),
    // gaps only depend on `now` through live exchanges
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [exchanges, st.gaps, anyLive ? now : 0],
  );
  const gaps = useMemo(() => allGaps.filter((g) => !openGaps.has(g.from)), [allGaps, openGaps]);
  const openedGaps = useMemo(() => allGaps.filter((g) => openGaps.has(g.from)), [allGaps, openGaps]);
  const scale = useMemo(() => makeScale(w0, w1, W, gaps), [w0, w1, W, gaps]);
  const grid = useMemo(() => ({ step: ticks(scale).step }), [scale]);

  // ---- lane layout
  const collapsed = useMemo(() => new Set(st.collapsed), [st.collapsed]);
  const lanes = useMemo(
    () => layoutLanes(order, byHost, scale, now, collapsed, selectedId),
    [order, byHost, scale, now, collapsed, selectedId],
  );

  const geomById = useMemo(() => {
    const m = new Map<number, { lane: LaneGeom; bar: BarGeom }>();
    for (const lane of lanes.list) for (const bar of lane.bars) m.set(bar.e.id, { lane, bar });
    return m;
  }, [lanes]);

  // ---- window control
  const pin = useCallback(
    (end: number) => {
      setPinnedEnd(end);
      if (st.follow) setSt((s) => ({ ...s, follow: false }));
    },
    [st.follow, setSt],
  );
  const follow = useCallback(() => {
    setPinnedEnd(null);
    setSt((s) => ({ ...s, follow: true }));
  }, [setSt]);
  const clampSpan = useCallback((v: number) => Math.min(Math.max(v, TL.MIN_SPAN), maxSpan), [maxSpan]);
  /** Zoom about time `anchor` (default: the centre). */
  const zoom = useCallback(
    (factor: number, anchor?: number) => {
      const next = clampSpan(span * factor);
      setSt((s) => ({ ...s, spanMs: next }));
      if (following) return; // while following, zoom anchors at "now": the right edge stays put
      const a = anchor ?? (w0 + w1) / 2;
      const nw0 = a - ((a - w0) / span) * next;
      pin(nw0 + next);
    },
    [clampSpan, span, following, w0, w1, setSt, pin],
  );
  const fit = useCallback(() => {
    const full = Math.max(TL.MIN_SPAN, extent.s1 - extent.s0);
    const pad = full * 0.05;
    setSt((s) => ({ ...s, spanMs: full + 2 * pad }));
    pin(extent.s1 + pad);
  }, [extent, setSt, pin]);
  const setPreset = useCallback((ms: number) => setSt((s) => ({ ...s, spanMs: ms })), [setSt]);
  const panBy = useCallback((dtMs: number) => pin(w1 + dtMs), [pin, w1]);

  const toggleLane = useCallback(
    (host: string, solo: boolean) =>
      setSt((s) => {
        if (solo) return { ...s, collapsed: order.filter((h) => h !== host) };
        const c = new Set(s.collapsed);
        if (c.has(host)) c.delete(host);
        else c.add(host);
        return { ...s, collapsed: [...c] };
      }),
    [setSt, order],
  );

  // ---- bring the selection into view (on mount, on view switch, on keyboard nav), but not after a click on a bar
  const clickedRef = useRef(false);
  const ensureVisible = useCallback(
    (id: number) => {
      const e = exchanges.find((x) => x.id === id);
      if (!e) return;
      const a = startMs(e);
      const b = endMs(e, now);
      if (b < w0 || a > w1) {
        const mid = Math.min(a + Math.min(b - a, span) / 2, now);
        pin(mid + span / 2);
      }
      if (collapsed.has(e.host)) toggleLane(e.host, false);
      const lane = lanes.list.find((l) => l.host === e.host);
      const el = lanesEl;
      if (lane && el && (lane.top < el.scrollTop || lane.top + lane.height > el.scrollTop + el.clientHeight)) {
        el.scrollTop = Math.max(0, lane.top - 8);
      }
    },
    [exchanges, now, w0, w1, span, pin, collapsed, toggleLane, lanes, lanesEl],
  );
  const measured = lanesSize.width > 0 || (exchanges.length === 0 && rootSize.width > 0);
  useEffect(() => {
    if (selectedId == null || !measured) return; // wait for the first layout: the window depends on the width
    if (clickedRef.current) {
      clickedRef.current = false;
      return;
    }
    ensureVisible(selectedId);
    // only when the selection changes (and once the column has a width)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedId, measured]);

  const selectFromClick = useCallback(
    (id: number) => {
      clickedRef.current = true;
      onSelect(id);
    },
    [onSelect],
  );

  // ---- wheel: Ctrl/⌘ zooms about the cursor, Shift or horizontal scroll pans, vertical scrolls the lanes
  const latest = useRef({ zoom, panBy, scale, w1 });
  latest.current = { zoom, panBy, scale, w1 };
  useEffect(() => {
    const el = rootEl;
    if (!el) return;
    const onWheel = (ev: WheelEvent) => {
      const { zoom: z, panBy: p, scale: sc } = latest.current;
      const rect = el.getBoundingClientRect();
      if (ev.ctrlKey || ev.metaKey) {
        ev.preventDefault();
        z(Math.exp(ev.deltaY * 0.0025), sc.t(ev.clientX - rect.left));
      } else if (ev.shiftKey || Math.abs(ev.deltaX) > Math.abs(ev.deltaY)) {
        ev.preventDefault();
        const d = ev.shiftKey && !ev.deltaX ? ev.deltaY : ev.deltaX;
        p(d / sc.ppms);
      }
    };
    el.addEventListener('wheel', onWheel, { passive: false });
    return () => el.removeEventListener('wheel', onWheel);
  }, [rootEl]);

  // ---- drag to pan (lanes and axis); a click on empty space deselects
  const drag = useRef<{ x: number; end: number; moved: boolean; id: number } | null>(null);
  const [grabbing, setGrabbing] = useState(false);
  const onPanDown = (ev: React.PointerEvent) => {
    if (ev.button !== 0 || (ev.target as HTMLElement).closest('button,.lh2')) return;
    drag.current = { x: ev.clientX, end: w1, moved: false, id: ev.pointerId };
    (ev.currentTarget as HTMLElement).setPointerCapture(ev.pointerId);
  };
  const onPanMove = (ev: React.PointerEvent) => {
    const d = drag.current;
    if (!d) return;
    const dx = ev.clientX - d.x;
    if (!d.moved && Math.abs(dx) < 4) return;
    if (!d.moved) setGrabbing(true);
    d.moved = true;
    pin(d.end - dx / scale.ppms);
  };
  const onPanUp = (ev: React.PointerEvent) => {
    const d = drag.current;
    drag.current = null;
    setGrabbing(false);
    if (d && !d.moved && ev.type === 'pointerup' && (ev.target as HTMLElement).closest('.lanes')) onSelect(null);
  };

  // ---- keyboard
  const sortedById = useMemo(() => [...exchanges].sort((a, b) => a.id - b.id), [exchanges]);
  const onKeyDown = (ev: React.KeyboardEvent) => {
    if (ev.metaKey || ev.ctrlKey) return;
    // Alt combos belong to the shortcut buttons (⌥R, ⌥0, ⌥= … are valid
    // on Windows / Linux, where e.key stays the plain key); only the
    // Alt+arrow pan is the Timeline's.
    if (ev.altKey && ev.key !== 'ArrowLeft' && ev.key !== 'ArrowRight') return;
    const sel = selectedId == null ? undefined : exchanges.find((e) => e.id === selectedId);
    const go = (e?: Exchange) => {
      if (e) onSelect(e.id);
    };
    const k = ev.key;
    let handled = true;
    if (k === '+' || k === '=') zoom(1 / 1.5);
    else if (k === '-' || k === '_') zoom(1.5);
    else if (k === '0') fit();
    else if (k === 'End' || k === 'f' || k === 'F') follow();
    else if (k === 'r' || k === 'R') setSt((s) => ({ ...s, relative: !s.relative }));
    else if ((k === 'z' || k === 'Z') && sel) {
      const a = startMs(sel);
      const d = Math.max(TL.MIN_SPAN, durationMs(sel, now));
      setSt((s) => ({ ...s, spanMs: clampSpan(d * 1.2) }));
      pin(a + d * 1.1);
    } else if (ev.altKey && (k === 'ArrowLeft' || k === 'ArrowRight')) panBy((k === 'ArrowLeft' ? -0.25 : 0.25) * span);
    else if ((k === 'ArrowLeft' || k === 'ArrowRight') && sel) {
      const l = byHost.get(sel.host)!;
      go(l[l.indexOf(sel) + (k === 'ArrowLeft' ? -1 : 1)]);
    } else if ((k === 'ArrowUp' || k === 'ArrowDown') && sel) {
      const dir = k === 'ArrowUp' ? -1 : 1;
      const g = geomById.get(sel.id);
      const cx = g ? g.bar.x + g.bar.w / 2 : scale.x(startMs(sel));
      const sameLane = g?.lane.bars.filter((b) => b.row === g.bar.row + dir) ?? [];
      if (sameLane.length) {
        go(sameLane.reduce((a, b) => (Math.abs(b.x - cx) < Math.abs(a.x - cx) ? b : a)).e);
      } else {
        const idx = order.indexOf(sel.host);
        const next = order[idx + dir];
        const l = next ? byHost.get(next)! : [];
        const t = startMs(sel);
        go(l.reduce<Exchange | undefined>((a, b) => (!a || Math.abs(startMs(b) - t) < Math.abs(startMs(a) - t) ? b : a), undefined));
      }
    } else if (k === '[' || k === ']') {
      if (!sel) go(sortedById[k === '[' ? sortedById.length - 1 : 0]);
      else go(sortedById[sortedById.indexOf(sel) + (k === '[' ? -1 : 1)]);
    } else if (k === 'Escape' && selectedId != null) onSelect(null);
    else handled = false;
    if (handled) {
      ev.preventDefault();
      ev.stopPropagation();
    }
  };

  // ---- hover tooltip after 150 ms
  const hoverTimer = useRef<number | undefined>(undefined);
  const onBarEnter = useCallback((id: number) => {
    window.clearTimeout(hoverTimer.current);
    hoverTimer.current = window.setTimeout(() => setHover(id), 150);
  }, []);
  const onBarLeave = useCallback(() => {
    window.clearTimeout(hoverTimer.current);
    setHover(null);
  }, []);
  useEffect(() => () => window.clearTimeout(hoverTimer.current), []);

  const sel = selectedId == null ? undefined : exchanges.find((e) => e.id === selectedId);
  const relFrom = st.relative ? (sel ? startMs(sel) : w0) : null;

  // ---- render
  const viewTop = scrollTop - TL.OVERSCAN;
  const viewBottom = scrollTop + (lanesSize.height || 800) + TL.OVERSCAN;
  const ahead = Math.max(0, now - w1);
  const hoverGeom = hover != null ? geomById.get(hover) : undefined;

  const liveBtn = following ? (
    <button type="button" className="sbtn on" aria-pressed="true" title={t('views.tl.following-title')} onClick={() => pin(w1)}>
      <i className="ld" />
      {t('views.tl.following')}
    </button>
  ) : (
    <button type="button" className="sbtn" aria-pressed="false" title={t('views.tl.live-title')} onClick={follow}>
      <Icon name="follow" size={12} sw={1.8} /> {t('views.tl.live')} <span className="dim">+{formatMinSec(ahead)}</span>
    </button>
  );
  const presetMenu = (
    <Menu
      label={t('views.tl.window')}
      button={
        <>
          {formatWindow(span)} <Icon name="chevd" size={10} />
        </>
      }
      items={[
        ...PRESETS.map((ms) => ({ label: formatWindow(ms), checked: Math.abs(span - ms) < 1, onSelect: () => setPreset(ms) })),
        'sep' as const,
        { label: t('views.tl.fit-all'), onSelect: fit },
      ]}
    />
  );
  const sortItems = (['first', 'count', 'alpha'] as LaneSort[]).map((s) => ({
    label: t(`views.tl.sort.${s}`),
    checked: st.sort === s,
    onSelect: () => setSt((p) => ({ ...p, sort: s })),
  }));

  return (
    <div className="tl pmv" ref={rootRef} tabIndex={0} onKeyDown={onKeyDown} aria-label={t('views.tl.aria')}>
      <div className="vbar">
        {liveBtn}
        {!compact && <span className="vsep" />}
        <button type="button" className="sbtn ico" aria-label={t('views.tl.zoom-out')} title={t('views.tl.zoom-out')} onClick={() => zoom(1.5)}>
          <Icon name="zout" size={13} />
        </button>
        {presetMenu}
        <button type="button" className="sbtn ico" aria-label={t('views.tl.zoom-in')} title={t('views.tl.zoom-in')} onClick={() => zoom(1 / 1.5)}>
          <Icon name="zin" size={13} />
        </button>
        <button type="button" className="sbtn" title={t('views.tl.fit-all')} onClick={fit}>
          <Icon name="fit" size={12} sw={1.8} /> {t('views.tl.fit')}
        </button>
        {compact ? (
          <>
            <span className="sp" />
            <Menu
              label={t('views.tl.more')}
              className="sbtn ico"
              align="right"
              button={<Icon name="more" />}
              items={[
                ...sortItems,
                'sep',
                { label: t('views.tl.compress-gaps'), checked: st.gaps, onSelect: () => setSt((s) => ({ ...s, gaps: !s.gaps })) },
                { label: t('views.tl.relative'), checked: st.relative, onSelect: () => setSt((s) => ({ ...s, relative: !s.relative })) },
              ]}
            />
          </>
        ) : (
          <>
            <span className="vsep" />
            <Menu
              label={t('views.tl.lane-order')}
              button={
                <>
                  <Icon name="sort" size={12} /> {t('views.tl.lanes', { order: sortItems.find((s) => s.checked)?.label ?? '' })} <Icon name="chevd" size={10} />
                </>
              }
              items={sortItems}
            />
            <span className="sp" />
            <button type="button" className={st.gaps ? 'sw on' : 'sw'} role="switch" aria-checked={st.gaps} onClick={() => setSt((s) => ({ ...s, gaps: !s.gaps }))}>
              <i />
              {t('views.tl.compress-gaps')}
            </button>
            <span className="vsep" />
            <span className="vseg tight" role="group" aria-label={t('views.tl.axis-labels')}>
              <button type="button" aria-pressed={!st.relative} onClick={() => setSt((s) => ({ ...s, relative: false }))}>
                {t('views.tl.clock')}
              </button>
              <button type="button" aria-pressed={st.relative} onClick={() => setSt((s) => ({ ...s, relative: true }))}>
                {t('views.tl.rel')}
              </button>
            </span>
          </>
        )}
      </div>

      <Axis
        scale={scale}
        now={now}
        cursorX={cursorX}
        relFrom={relFrom}
        selStart={sel ? startMs(sel) : null}
        opened={openedGaps}
        onGap={(from, open) =>
          setOpenGaps((s) => {
            const n = new Set(s);
            if (open) n.add(from);
            else n.delete(from);
            return n;
          })
        }
        onPointerDown={onPanDown}
        onPointerMove={onPanMove}
        onPointerUp={onPanUp}
      />

      {exchanges.length === 0 ? (
        <EmptyState total={total} onClearFilter={onClearFilter} />
      ) : (
        <div
          className={grabbing ? 'lanes grab' : 'lanes'}
          ref={lanesRef}
          onScroll={(ev) => setScrollTop((ev.target as HTMLElement).scrollTop)}
          onPointerDown={onPanDown}
          onPointerMove={(ev) => {
            onPanMove(ev);
            const r = (ev.currentTarget as HTMLElement).getBoundingClientRect();
            setCursorX(ev.clientX - r.left);
          }}
          onPointerUp={onPanUp}
          onPointerCancel={onPanUp}
          onPointerLeave={() => setCursorX(null)}
          onDoubleClick={(ev) => {
            if (!(ev.target as HTMLElement).closest('button,.lh2')) fit();
          }}
        >
          <div className="lanes-in" style={{ height: lanes.height }}>
            {lanes.list.map((lane) =>
              lane.top + lane.height < viewTop || lane.top > viewBottom ? null : (
                <Lane
                  key={lane.host}
                  lane={lane}
                  scale={scale}
                  grid={grid}
                  now={now}
                  width={W}
                  list={byHost.get(lane.host)!}
                  selectedId={selectedId}
                  cursorX={cursorX}
                  onToggle={toggleLane}
                  onSelect={selectFromClick}
                  onEnter={onBarEnter}
                  onLeave={onBarLeave}
                />
              ),
            )}
            <ReplayLinks geomById={geomById} ids={[selectedId, hover]} exchanges={exchanges} />
            {hoverGeom && <Tooltip g={hoverGeom} width={W} now={now} scrollTop={scrollTop} viewH={lanesSize.height} />}
          </div>
        </div>
      )}

      <Overview
        order={order}
        byHost={byHost}
        now={now}
        s0={extent.s0}
        s1={extent.s1}
        w0={w0}
        w1={w1}
        onMove={(end) => pin(end)}
        onResize={(nw0, nw1) => {
          setSt((s) => ({ ...s, spanMs: clampSpan(nw1 - nw0) }));
          pin(nw1);
        }}
      />
      {props.footer}
    </div>
  );
}

// ============================================================ axis
function Axis({
  scale, now, cursorX, relFrom, selStart, opened, onGap, ...pan
}: {
  scale: Scale;
  now: number;
  cursorX: number | null;
  relFrom: number | null;
  selStart: number | null;
  /** gaps the user opened (drawn at true scale) */
  opened: readonly Gap[];
  /** open (true) or compress again (false) the gap starting at `from` */
  onGap: (from: number, open: boolean) => void;
  onPointerDown: (e: React.PointerEvent) => void;
  onPointerMove: (e: React.PointerEvent) => void;
  onPointerUp: (e: React.PointerEvent) => void;
}) {
  const { t } = useT();
  const { step, list } = ticks(scale);
  const frac = tickFrac(step);
  let first = true;
  const nowX = scale.x(now);
  const cursorT = cursorX != null ? scale.t(cursorX) : null;
  return (
    <div className="axis" {...pan}>
      {list.map((tk) => {
        if (!tk.major) return <i key={tk.t} className="tk mi" style={{ left: tk.x }} />;
        let label: string;
        if (relFrom == null) {
          label = formatClock(tk.t, frac, first);
        } else {
          const d = (tk.t - relFrom) / 1000;
          label = `${d >= 0 ? '+' : '−'}${Math.abs(d).toFixed(frac)} s`;
        }
        first = false;
        return (
          <span key={tk.t}>
            <i className="tk" style={{ left: tk.x }} />
            <span className="tkl" style={{ left: tk.x }}>
              {label}
            </span>
          </span>
        );
      })}
      {scale.gaps.map((g) => (
        <button
          key={g.from}
          type="button"
          className="gapl"
          style={{ left: g.x0, width: g.x1 - g.x0 }}
          title={t('views.tl.gap-closed', { duration: formatMinSec(g.to - g.from) })}
          onClick={() => onGap(g.from, true)}
        >
          {formatMinSec(g.to - g.from)}
        </button>
      ))}
      {opened.map((g) => {
        const x0 = Math.max(0, scale.x(g.from));
        const x1 = Math.min(scale.width, scale.x(g.to));
        if (x1 - x0 < 8) return null;
        return (
          <button
            key={g.from}
            type="button"
            className="gapo"
            style={{ left: x0, width: x1 - x0 }}
            title={t('views.tl.gap-open', { duration: formatMinSec(g.to - g.from) })}
            onClick={() => onGap(g.from, false)}
          />
        );
      })}
      {nowX >= 0 && nowX <= scale.width && (
        <span className="nowf" style={{ left: nowX }}>
          {t('views.tl.now')}
        </span>
      )}
      {cursorX != null && cursorT != null && (
        <>
          <i className="xh" style={{ left: cursorX }} />
          <span className="xhl" style={{ left: Math.min(cursorX + 4, scale.width - 170) }}>
            {formatClock(cursorT, 2)}
            {selStart != null && ` · ${cursorT >= selStart ? '+' : '−'}${(Math.abs(cursorT - selStart) / 1000).toFixed(2)} s`}
          </span>
        </>
      )}
    </div>
  );
}

// ============================================================ lane
const Lane = memo(function Lane({
  lane, scale, grid, now, width, list, selectedId, cursorX, onToggle, onSelect, onEnter, onLeave,
}: {
  lane: LaneGeom;
  scale: Scale;
  grid: { step: number };
  now: number;
  width: number;
  list: Exchange[];
  selectedId: number | null;
  cursorX: number | null;
  onToggle: (host: string, solo: boolean) => void;
  onSelect: (id: number) => void;
  onEnter: (id: number) => void;
  onLeave: () => void;
}) {
  const { t } = useT();
  const compact = width < TL.COMPACT_W;
  const off = [lane.before ? `◂ ${lane.before}` : '', lane.after ? `${lane.after} ▸` : ''].filter(Boolean).join(' · ');
  const open = lane.mode === 'open';
  const head = (
    <div
      className="lh2"
      role="button"
      tabIndex={-1}
      aria-expanded={open}
      title={t('views.tl.lane-toggle')}
      onClick={(ev) => onToggle(lane.host, ev.altKey)}
    >
      <span className={open ? 'chev open' : 'chev'}>
        <Icon name="chev" size={12} />
      </span>
      <span className="host">{lane.host}</span>
      <span className="n">{lane.stats.n}</span>
      <Badges s={lane.stats} compact={compact} />
      {off && <span className="off">{off}</span>}
    </div>
  );
  const style = { top: lane.top, height: lane.height };
  if (lane.mode === 'collapsed') {
    return (
      <div className="lane lane-pos" style={style}>
        {head}
        <div className="strip">
          {list.map((e) => {
            const a = scale.x(startMs(e));
            const b = scale.x(endMs(e, now));
            if (b < 0 || a > width) return null;
            return <i key={e.id} style={{ left: a, width: Math.max(2, b - a), background: barColor(e) }} />;
          })}
        </div>
      </div>
    );
  }
  if (lane.mode === 'empty') {
    return (
      <div className="lane lane-pos" style={style}>
        {head}
      </div>
    );
  }
  const gridPx = grid.step * scale.ppms;
  const tz = new Date(scale.w0).getTimezoneOffset() * 60_000;
  const firstGrid = Math.ceil((scale.w0 - tz) / grid.step) * grid.step + tz;
  const nowX = scale.x(now);
  return (
    <div className="lane lane-pos" style={style}>
      {head}
      <div
        className="lb"
        style={{
          height: lane.bodyH,
          backgroundImage: scale.gaps.length ? undefined : 'linear-gradient(90deg,var(--grid-line) 0 1px,transparent 1px)',
          backgroundSize: `${gridPx}px 100%`,
          backgroundPosition: `${scale.x(firstGrid)}px 0`,
        }}
      >
        {scale.gaps.map((g) => (
          <i key={g.from} className="gap" style={{ left: g.x0, width: g.x1 - g.x0 }} />
        ))}
        {nowX >= 0 && nowX <= width && <i className="nowl" style={{ left: nowX }} />}
        {cursorX != null && <i className="xhl2" style={{ left: cursorX }} />}
        {lane.dens.map((d) => (
          <i
            key={d.x}
            className={d.tone ? `dens ${d.tone}` : 'dens'}
            title={t('views.tl.density', { n: d.n })}
            style={{ left: d.x, top: TL.PAD_Y + TL.BAR_H - Math.min(16, 5 + 3 * d.n), height: Math.min(16, 5 + 3 * d.n) }}
          />
        ))}
        {lane.bars.map((g) => (
          <Bar key={g.e.id} g={g} scale={scale} now={now} width={width} selected={g.e.id === selectedId} onSelect={onSelect} onEnter={onEnter} onLeave={onLeave} />
        ))}
        {lane.overflow > 0 && (
          <span className="moreb" title={t('views.tl.overflow')}>
            +{lane.overflow}
          </span>
        )}
      </div>
    </div>
  );
});

// ============================================================ bar
function Bar({
  g, scale, now, width, selected, onSelect, onEnter, onLeave,
}: {
  g: BarGeom;
  scale: Scale;
  now: number;
  width: number;
  selected: boolean;
  onSelect: (id: number) => void;
  onEnter: (id: number) => void;
  onLeave: () => void;
}) {
  const { t } = useT();
  const { e, x, w } = g;
  const y = TL.PAD_Y + g.row * TL.PITCH;
  const kind = barKind(e);
  const mocked = isMocked(e);
  const cls = ['b', kind];
  if (mocked) cls.push('mock', `c${Math.floor(e.status / 100)}`);
  else if (isRewritten(e)) cls.push('rw');
  if (e.state === 'receiving') cls.push('recv');
  if (selected) cls.push('sel');
  if (g.clipL) cls.push('cl');
  if (g.clipR) cls.push('cr');

  const showInside = g.inside && w >= 44;
  const ms = durationMs(e, now);
  let text = g.label;
  if (showInside && e.state === 'done' && w >= g.label.length * TL.GLYPH_W + 14 + 110) text += `  ${statusText(e)} · ${formatMs(ms)} ms`;

  // stream: hollow wait segment until the first chunk, then one tick per chunk (skipped when closer than 6 px)
  const s = startMs(e);
  const chunks: number[] = [];
  let waitW = 0;
  if (e.resp_timing?.length) {
    waitW = Math.max(0, Math.min(w, scale.x(s + e.resp_timing[0][1]) - x));
    let last = -Infinity;
    for (const [, at] of e.resp_timing) {
      const tx = scale.x(s + at) - x;
      if (tx > w) break;
      if (tx >= 2 && tx - last >= 6) {
        chunks.push(tx);
        last = tx;
      }
    }
  }
  // finished holds: a muted hatched segment inside the final bar
  const oldHolds = (e.holds ?? [])
    .filter((h) => h.released_at)
    .map((h) => {
      const a = scale.x(isoMs(h.held_at)) - x;
      const b = scale.x(isoMs(h.released_at)) - x;
      return { left: Math.max(0, a), width: Math.max(0, Math.min(w, b) - Math.max(0, a)) };
    })
    .filter((h) => h.width > 0);

  // response-phase hold: the headers arrived at held_at, so the bar is solid
  // status colour up to there, then the purple hatch
  const preW =
    e.state === 'held' && e.hold?.phase === 'response' && e.status
      ? Math.max(0, Math.min(w, scale.x(isoMs(e.hold.held_at)) - x))
      : 0;

  const ariaParams = { label: `${methodLabel(e)} ${e.host}${e.path}`, status: statusText(e), ms: formatMs(ms) };
  const aria =
    e.state && e.state !== 'done'
      ? t('views.tl.bar-aria-state', { ...ariaParams, state: t(`views.state.${e.state}`) })
      : t('views.tl.bar-aria', ariaParams);
  const room = Math.min(150, g.room, width - (x + w + 5) - 4);
  const end = x + w;

  // held: dotted extension to expires_at with the time left
  let holdExt: React.ReactElement | null = null;
  if (e.state === 'held' && e.hold?.expires_at) {
    const exp = isoMs(e.hold.expires_at);
    const xe = Math.min(width, scale.x(exp));
    if (xe > end + 6) {
      holdExt = (
        <>
          <i className={e.hold.phase === 'response' ? 'hx resp' : 'hx'} style={{ left: end, top: y + 8, width: xe - end }} />
          {xe - end > 70 && (
            <span className="hxl" style={{ left: end + 8, top: y }}>
              {t('views.tl.auto-release', { time: formatMinSec(exp - now) })}
            </span>
          )}
        </>
      );
    }
  }

  return (
    <>
      <button
        type="button"
        className={cls.join(' ')}
        aria-label={aria}
        aria-pressed={selected}
        style={{ left: x, top: y, width: w, paddingLeft: preW > 1 ? preW + 6 : undefined }}
        onClick={(ev) => {
          ev.stopPropagation();
          onSelect(e.id);
        }}
        onMouseEnter={() => onEnter(e.id)}
        onMouseLeave={onLeave}
        onFocus={() => onEnter(e.id)}
        onBlur={onLeave}
      >
        {waitW > 1 && <i className="wait" style={{ width: waitW }} />}
        {preW > 1 && <i className={`pre c${Math.min(5, Math.floor(e.status / 100))}`} style={{ width: preW }} />}
        {oldHolds.map((h, i) => (
          <i key={i} className="hseg" style={h} />
        ))}
        {showInside && (
          <>
            <DiffTag id={e.id} size={12} />
            {e.state === 'held' && <HeldChip phase={e.hold?.phase} />}
            {e.replay_of != null && <Icon name="replay" size={10} sw={2} />}
            {mocked && <Icon name="swap" size={10} sw={2} />}
            <span className="bt">{text}</span>
          </>
        )}
        {chunks.map((tx) => (
          <i key={tx} className="tk2" style={{ left: tx }} />
        ))}
      </button>
      {!showInside && room >= 28 && (
        <span className="bl" style={{ left: end + 5, top: y, maxWidth: room }}>
          <DiffTag id={e.id} size={12} />
          {e.state === 'held' && <HeldChip phase={e.hold?.phase} />} <span className={`m ${isStream(e) ? labelTone(e) : e.method}`}>{methodLabel(e)}</span> {shortPath(e.path || streamSummary(e))}{' '}
          {e.error ? <span className="r">ERR</span> : !isLive(e) && <span className={statusTone(e)}>{statusText(e)}</span>}
        </span>
      )}
      {isLive(e) && e.state !== 'held' && end < width - 2 && <i className="ld bar-head" style={{ left: end + 4, top: y + 5 }} />}
      {holdExt}
    </>
  );
}

// ============================================================ replay link (selection or hover)
function ReplayLinks({
  geomById, ids, exchanges,
}: {
  geomById: Map<number, { lane: LaneGeom; bar: BarGeom }>;
  ids: (number | null)[];
  exchanges: readonly Exchange[];
}) {
  const paths: string[] = [];
  for (const id of new Set(ids)) {
    if (id == null) continue;
    const e = exchanges.find((x) => x.id === id);
    const pairs: [number, number][] = [];
    if (e?.replay_of != null) pairs.push([e.replay_of, e.id]);
    for (const r of exchanges) if (r.replay_of === id) pairs.push([id, r.id]);
    for (const [from, to] of pairs) {
      const a = geomById.get(from);
      const b = geomById.get(to);
      if (!a || !b) continue;
      const ax = a.bar.x + Math.min(a.bar.w, 8);
      const ay = a.lane.top + TL.LANE_HEAD + TL.PAD_Y + a.bar.row * TL.PITCH + TL.BAR_H;
      const bx = b.bar.x;
      const by = b.lane.top + TL.LANE_HEAD + TL.PAD_Y + b.bar.row * TL.PITCH + TL.BAR_H / 2;
      paths.push(`M${ax},${ay}V${by}H${bx}`);
    }
  }
  if (!paths.length) return null;
  return (
    <svg className="rlink" width="1" height="1" aria-hidden="true">
      {paths.map((d) => (
        <path key={d} d={d} />
      ))}
    </svg>
  );
}

// ============================================================ tooltip
function Tooltip({ g, width, now, scrollTop, viewH }: { g: { lane: LaneGeom; bar: BarGeom }; width: number; now: number; scrollTop: number; viewH: number }) {
  const { t } = useT();
  const e = g.bar.e;
  const barTop = g.lane.top + TL.LANE_HEAD + TL.PAD_Y + g.bar.row * TL.PITCH;
  let top = barTop + TL.BAR_H + 8;
  if (top + TL.TIP_H > scrollTop + viewH) top = Math.max(scrollTop + 4, barTop - TL.TIP_H - 8);
  const left = Math.min(Math.max(8, g.bar.x + 10), width - TL.TIP_W - 8);
  const ms = durationMs(e, now);
  return (
    <div className="tip" style={{ left, top }} role="tooltip">
      <div className="t1">
        <span className={`m ${labelTone(e)}`}>{methodLabel(e)}</span> {e.host}
        {e.path || ` · ${streamSummary(e)}`}
      </div>
      <div className="t2">
        <span className={statusTone(e)}>{statusText(e)}</span>
        <span className="dim">{formatMs(ms)} ms</span>
        <span className="dim">{e.state && t(`views.state.${e.state}`)}</span>
      </div>
      <dl>
        <dt>{t('views.tl.tip.started')}</dt>
        <dd>{formatClock(startMs(e), 3)}</dd>
        {e.error && (
          <>
            <dt>{t('views.tl.tip.error')}</dt>
            <dd className="r">{e.error}</dd>
          </>
        )}
        {e.hold && (
          <>
            <dt>{t('views.tl.tip.held')}</dt>
            <dd>
              {t(e.hold.phase === 'response' ? 'views.tl.tip.held-response' : 'views.tl.tip.held-request', {
                held: formatMinSec(now - isoMs(e.hold.held_at)),
                left: formatMinSec(isoMs(e.hold.expires_at) - now),
              })}
            </dd>
          </>
        )}
        {!e.hold && !!e.holds?.length && (
          <>
            <dt>{t('views.tl.tip.holds')}</dt>
            <dd>{e.holds.map((h) => t('views.tl.tip.hold', { phase: t(`views.phase.${h.phase}`), outcome: t(`views.outcome.${h.outcome}`) })).join(', ')}</dd>
          </>
        )}
        {e.replay_of != null && (
          <>
            <dt>{t('views.tl.tip.replay')}</dt>
            <dd>{t('views.tl.tip.replay-of', { id: e.replay_of })}</dd>
          </>
        )}
        <dt>{t('views.tl.tip.rewrites')}</dt>
        <dd>{e.rewrites?.length ? e.rewrites.map((r) => r.name || r.rule_id).join(', ') : t('views.tl.tip.rewrites-none')}</dd>
        <dt>{t('views.tl.tip.id')}</dt>
        <dd>
          #{e.id} · {e.scheme}
        </dd>
      </dl>
    </div>
  );
}

// ============================================================ overview (minimap + brush)
function Overview({
  order, byHost, now, s0, s1, w0, w1, onMove, onResize,
}: {
  order: string[];
  byHost: Map<string, Exchange[]>;
  now: number;
  s0: number;
  s1: number;
  w0: number;
  w1: number;
  onMove: (end: number) => void;
  onResize: (w0: number, w1: number) => void;
}) {
  const { t } = useT();
  const [ref, size, el] = useSize<HTMLDivElement>();
  const canvas = useRef<HTMLCanvasElement>(null);
  const pad = Math.max(1000, (s1 - s0) * 0.02);
  const a = Math.min(s0, w0) - pad;
  const b = Math.max(s1, w1, now) + pad;
  const sc = size.width / Math.max(1, b - a);

  useLayoutEffect(() => {
    const c = canvas.current;
    if (!c || !size.width) return;
    const dpr = window.devicePixelRatio || 1;
    c.width = Math.round(size.width * dpr);
    c.height = Math.round(size.height * dpr);
    const ctx = c.getContext('2d')!;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, size.width, size.height);
    const css = getComputedStyle(c);
    const color = (v: string) => css.getPropertyValue(v.slice(4, -1)).trim() || '#7fa95d';
    order.forEach((host, i) => {
      const row = Math.min(i, 7) * 3;
      for (const e of byHost.get(host)!) {
        ctx.fillStyle = color(barColor(e));
        const x = (startMs(e) - a) * sc;
        ctx.fillRect(x, row, Math.max(1.5, (endMs(e, now) - startMs(e)) * sc), 2);
      }
    });
  }, [order, byHost, now, a, sc, size]);

  const drag = useRef<{ mode: 'move' | 'l' | 'r'; x: number; w0: number; w1: number } | null>(null);
  const toT = (clientX: number) => a + (clientX - (el?.getBoundingClientRect().left ?? 0)) / sc;
  const vpLeft = (w0 - a) * sc;
  const vpW = Math.max(8, (w1 - w0) * sc);

  return (
    <div
      className="ov"
      onPointerDown={(ev) => {
        if (ev.button !== 0) return;
        const at = toT(ev.clientX);
        const span = w1 - w0;
        if (!(ev.target as HTMLElement).classList.contains('vp')) {
          onMove(at + span / 2); // click outside the brush centres the window there
          drag.current = { mode: 'move', x: ev.clientX, w0: at - span / 2, w1: at + span / 2 };
        } else {
          const r = (ev.target as HTMLElement).getBoundingClientRect();
          const mode = ev.clientX - r.left < 6 ? 'l' : r.right - ev.clientX < 6 ? 'r' : 'move';
          drag.current = { mode, x: ev.clientX, w0, w1 };
        }
        (ev.currentTarget as HTMLElement).setPointerCapture(ev.pointerId);
      }}
      onPointerMove={(ev) => {
        const d = drag.current;
        if (!d) return;
        const dt = (ev.clientX - d.x) / sc;
        if (d.mode === 'move') onMove(d.w1 + dt);
        else if (d.mode === 'l') onResize(Math.min(d.w0 + dt, d.w1 - TL.MIN_SPAN), d.w1);
        else onResize(d.w0, Math.max(d.w1 + dt, d.w0 + TL.MIN_SPAN));
      }}
      onPointerUp={() => (drag.current = null)}
      onPointerCancel={() => (drag.current = null)}
    >
      <div className="otrk" ref={ref}>
        <canvas ref={canvas} aria-hidden="true" />
        <i className="nw" style={{ left: (now - a) * sc }} />
        <i className="vp" style={{ left: vpLeft, width: vpW }} title={t('views.tl.brush')} />
      </div>
    </div>
  );
}
