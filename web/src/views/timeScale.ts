// Time ↔ pixel mapping for the timeline, with optional compressed idle gaps (broken axis).
import type { Exchange } from '../types';
import { endMs, startMs } from './exchange';

export const NICE_MS = [10, 20, 50, 100, 200, 500, 1e3, 2e3, 5e3, 1e4, 15e3, 3e4, 6e4, 12e4, 3e5, 6e5, 18e5, 36e5];
export const niceStep = (minMs: number) => NICE_MS.find((d) => d >= minMs) ?? NICE_MS[NICE_MS.length - 1];

export const GAP_MIN_MS = 20_000; // silence this long (nothing in flight) is compressed
export const GAP_MARGIN_MS = 2_000; // real time kept on each side of a break
export const GAP_PX = 32; // drawn width of a break

export interface Gap {
  from: number;
  to: number;
}

/** Idle stretches ≥ GAP_MIN_MS with nothing in flight. Live exchanges extend to `now`, so they block gaps. */
export function findGaps(exchanges: readonly Exchange[], now: number, open: ReadonlySet<number> = new Set()): Gap[] {
  if (exchanges.length < 2) return [];
  const iv = exchanges.map((e) => [startMs(e), endMs(e, now)] as const).sort((a, b) => a[0] - b[0]);
  const gaps: Gap[] = [];
  let reach = iv[0][1];
  for (let i = 1; i < iv.length; i++) {
    const [s, e] = iv[i];
    if (s - reach >= GAP_MIN_MS) {
      const g = { from: reach + GAP_MARGIN_MS, to: s - GAP_MARGIN_MS };
      if (!open.has(g.from)) gaps.push(g);
    }
    reach = Math.max(reach, e);
  }
  return gaps;
}

interface Seg {
  t0: number;
  t1: number;
  x0: number;
  x1: number;
  gap: boolean;
}

export interface Scale {
  w0: number;
  w1: number;
  width: number;
  /** px per ms in the linear (uncompressed) parts */
  ppms: number;
  segs: Seg[];
  gaps: { from: number; to: number; x0: number; x1: number }[];
  x(t: number): number;
  t(x: number): number;
}

/** Window [w0, w1] drawn over `width` px; gaps fully inside the window become GAP_PX breaks. */
export function makeScale(w0: number, w1: number, width: number, gaps: readonly Gap[] = []): Scale {
  const inside = gaps.filter((g) => g.from > w0 && g.to < w1 && g.to > g.from);
  const gapTime = inside.reduce((a, g) => a + (g.to - g.from), 0);
  const linPx = Math.max(1, width - inside.length * GAP_PX);
  const ppms = linPx / Math.max(1, w1 - w0 - gapTime);
  const segs: Seg[] = [];
  let t = w0;
  let x = 0;
  for (const g of inside) {
    const lx = x + (g.from - t) * ppms;
    segs.push({ t0: t, t1: g.from, x0: x, x1: lx, gap: false });
    segs.push({ t0: g.from, t1: g.to, x0: lx, x1: lx + GAP_PX, gap: true });
    t = g.to;
    x = lx + GAP_PX;
  }
  segs.push({ t0: t, t1: w1, x0: x, x1: width, gap: false });

  const toX = (tt: number) => {
    if (tt <= w0) return (tt - w0) * ppms;
    if (tt >= w1) return width + (tt - w1) * ppms;
    for (const s of segs) {
      if (tt <= s.t1) return s.x0 + ((tt - s.t0) / Math.max(1e-9, s.t1 - s.t0)) * (s.x1 - s.x0);
    }
    return width;
  };
  const toT = (xx: number) => {
    if (xx <= 0) return w0 + xx / ppms;
    if (xx >= width) return w1 + (xx - width) / ppms;
    for (const s of segs) {
      if (xx <= s.x1) return s.t0 + ((xx - s.x0) / Math.max(1e-9, s.x1 - s.x0)) * (s.t1 - s.t0);
    }
    return w1;
  };
  return {
    w0,
    w1,
    width,
    ppms,
    segs,
    gaps: segs.filter((s) => s.gap).map((s) => ({ from: s.t0, to: s.t1, x0: s.x0, x1: s.x1 })),
    x: toX,
    t: toT,
  };
}

export interface Tick {
  t: number;
  x: number;
  major: boolean;
}

/** Major ticks ≥ minPx apart on local-clock multiples, 4 minor ticks between. None inside gaps. */
export function ticks(scale: Scale, minPx = 96): { step: number; list: Tick[] } {
  const step = niceStep(minPx / scale.ppms);
  const minor = step / 5;
  const tz = new Date(scale.w0).getTimezoneOffset() * 60_000; // align to the local clock
  const list: Tick[] = [];
  for (const s of scale.segs) {
    if (s.gap) continue;
    let k = Math.ceil((s.t0 - tz) / minor);
    for (;;) {
      const t = k * minor + tz;
      if (t > s.t1) break;
      const major = Math.abs((t - tz) / step - Math.round((t - tz) / step)) < 1e-6;
      list.push({ t, x: scale.x(t), major });
      k++;
    }
  }
  return { step, list };
}

export const tickFrac = (step: number) => (step >= 1000 ? 0 : step >= 100 ? 1 : step >= 10 ? 2 : 3);

export function formatWindow(ms: number): string {
  const s = ms / 1000;
  if (s >= 60 && Math.abs(s % 60) < 0.5) return `${Math.round(s / 60)} min`;
  if (s >= 10) return `${Math.round(s)} s`;
  return `${+s.toFixed(s < 1 ? 2 : 1)} s`;
}
