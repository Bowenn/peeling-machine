// Timeline lane layout: exchanges grouped per host, bars placed on a scale,
// packed into sub-rows. Pure, so it is unit-tested without a DOM.
import type { Exchange } from '../types';
import { methodLabel, streamSummary } from '../stream';
import { barKind, endMs, startMs, stats, type NodeStats } from './exchange';
import { pack } from './pack';
import type { Scale } from './timeScale';

/** Every size here is also in the Sizes sheet of the design. */
export const TL = {
  LANE_HEAD: 24,
  PAD_Y: 6,
  BAR_H: 16,
  PITCH: 20,
  MAX_ROWS: 8,
  MIN_W: 3,
  STRIP_H: 10,
  GLYPH_W: 6.6, // 11 px mono
  DENSITY_PPS: 12, // below this many px/s, bars < 6 px merge into density columns
  DENSITY_BUCKET: 5,
  AWARE_PPS: 20, // label-aware packing only when zoomed in this far
  FOLLOW_PAD: 24, // "now" sits this far from the right edge while following
  MIN_SPAN: 50,
  COMPACT_W: 560, // below this column width lane headers keep only the worst pill
  BAR_FULL_W: 760, // below this column width the view bar moves sort / gaps / axis into "⋯"
  OVERSCAN: 240,
  TIP_W: 268,
  TIP_H: 150,
} as const;

export type LaneSort = 'first' | 'count' | 'alpha';

export interface BarGeom {
  e: Exchange;
  x: number;
  w: number;
  row: number;
  inside: boolean;
  room: number;
  label: string;
  clipL: boolean;
  clipR: boolean;
}

export interface DensCol {
  x: number;
  n: number;
  tone: '' | 'w' | 'e';
}

export interface LaneGeom {
  host: string;
  stats: NodeStats;
  /** exchanges of this lane that end before / start after the window */
  before: number;
  after: number;
  mode: 'open' | 'collapsed' | 'empty';
  top: number;
  height: number;
  bodyH: number;
  bars: BarGeom[];
  dens: DensCol[];
  overflow: number;
}

export const shortPath = (p: string, n = 30) => (p.length <= n ? p : p.slice(0, n - 1) + '…');

/**
 * Exchanges per host, each list oldest first. `seen` records the first-seen
 * order of hosts and is only ever appended to, so lanes never move when an
 * old exchange leaves the ring.
 */
export function groupByHost(exchanges: readonly Exchange[], seen: Map<string, number>): Map<string, Exchange[]> {
  const m = new Map<string, Exchange[]>();
  for (const e of [...exchanges].sort((a, b) => startMs(a) - startMs(b) || a.id - b.id)) {
    if (!seen.has(e.host)) seen.set(e.host, seen.size);
    const l = m.get(e.host);
    if (l) l.push(e);
    else m.set(e.host, [e]);
  }
  return m;
}

export function orderLanes(byHost: ReadonlyMap<string, Exchange[]>, sort: LaneSort, seen: ReadonlyMap<string, number>): string[] {
  const hosts = [...byHost.keys()];
  if (sort === 'alpha') return hosts.sort((a, b) => a.localeCompare(b));
  if (sort === 'count') return hosts.sort((a, b) => byHost.get(b)!.length - byHost.get(a)!.length || seen.get(a)! - seen.get(b)!);
  return hosts.sort((a, b) => seen.get(a)! - seen.get(b)!);
}

/**
 * Lays out every lane for the window of `scale`: which bars are in view, where
 * (clipped to [0, width]), which sub-row, and the lane heights.
 * - A collapsed lane is its header plus a 10 px strip.
 * - A lane with nothing in the window folds to its header ("empty").
 * - Below DENSITY_PPS, bars narrower than 6 px (except the selection) merge
 *   into 5 px density columns on a row of their own.
 */
export function layoutLanes(
  order: readonly string[],
  byHost: ReadonlyMap<string, Exchange[]>,
  scale: Scale,
  now: number,
  collapsed: ReadonlySet<string>,
  selectedId: number | null,
): { list: LaneGeom[]; height: number } {
  const { w0, w1, width: W } = scale;
  const pps = scale.ppms * 1000;
  const out: LaneGeom[] = [];
  let top = 0;
  for (const host of order) {
    const list = byHost.get(host)!;
    const s = stats(list);
    let before = 0;
    let after = 0;
    const items: (BarGeom & { id: number; labelW: number })[] = [];
    for (const e of list) {
      const a = startMs(e);
      const b = endMs(e, now);
      if (b < w0) {
        before++;
        continue;
      }
      if (a > w1) {
        after++;
        continue;
      }
      const x0 = scale.x(a);
      const wRaw = Math.max(TL.MIN_W, scale.x(b) - x0);
      const x = Math.max(0, x0);
      const w = Math.min(x0 + wRaw, W) - x;
      if (w <= 0) continue;
      const label = `${methodLabel(e)} ${shortPath(e.path || streamSummary(e))}`;
      items.push({
        e, id: e.id, x, w, row: 0, inside: false, room: Infinity, label,
        labelW: label.length * TL.GLYPH_W, clipL: x0 < 0, clipR: x0 + wRaw > W,
      });
    }
    const mode: LaneGeom['mode'] = collapsed.has(host) ? 'collapsed' : items.length === 0 ? 'empty' : 'open';
    let bars: BarGeom[] = [];
    const dens: DensCol[] = [];
    let rows = 0;
    let overflow = 0;
    if (mode === 'open') {
      const tiny = pps < TL.DENSITY_PPS ? items.filter((it) => it.w < 6 && it.id !== selectedId) : [];
      const tinyIds = new Set(tiny.map((t) => t.id));
      const big = items.filter((it) => !tinyIds.has(it.id));
      const buckets = new Map<number, Exchange[]>();
      for (const it of tiny) {
        const k = Math.floor(it.x / TL.DENSITY_BUCKET);
        const l = buckets.get(k);
        if (l) l.push(it.e);
        else buckets.set(k, [it.e]);
      }
      for (const [k, es] of buckets) {
        const kinds = es.map(barKind);
        const tone = kinds.some((z) => z === 'cx' || z === 'c5') ? 'e' : kinds.includes('c4') ? 'w' : '';
        dens.push({ x: k * TL.DENSITY_BUCKET, n: es.length, tone });
      }
      big.sort((a, b) => a.x - b.x);
      const p = pack(big, TL.MAX_ROWS, pps >= TL.AWARE_PPS);
      const row0 = dens.length ? 1 : 0;
      rows = p.rows + row0;
      overflow = p.overflow;
      bars = p.placed.map(({ item, row, inside, room }) => ({ ...item, row: row + row0, inside, room }));
    }
    const bodyH =
      mode === 'open' ? TL.PAD_Y * 2 + rows * TL.PITCH - (TL.PITCH - TL.BAR_H) : mode === 'collapsed' ? TL.STRIP_H : 0;
    const height = TL.LANE_HEAD + bodyH;
    out.push({ host, stats: s, before, after, mode, top, height, bodyH, bars, dens, overflow });
    top += height;
  }
  return { list: out, height: top };
}
