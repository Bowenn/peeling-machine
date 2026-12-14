import { describe, expect, it } from 'vitest';
import { GAP_MARGIN_MS, GAP_PX, findGaps, formatWindow, makeScale, niceStep, tickFrac, ticks } from './timeScale';
import { T0, ex } from './testdata';

describe('makeScale', () => {
  it('maps the window linearly onto the width', () => {
    const s = makeScale(1000, 11_000, 500);
    expect(s.ppms).toBeCloseTo(0.05);
    expect(s.x(1000)).toBe(0);
    expect(s.x(11_000)).toBe(500);
    expect(s.x(6000)).toBeCloseTo(250);
    expect(s.t(250)).toBeCloseTo(6000);
  });

  it('extends linearly outside the window', () => {
    const s = makeScale(0, 1000, 100);
    expect(s.x(-500)).toBeCloseTo(-50);
    expect(s.x(2000)).toBeCloseTo(200);
    expect(s.t(-50)).toBeCloseTo(-500);
  });

  it('draws a gap inside the window as a fixed-width break', () => {
    // 0–10 s, a 60 s gap, then 70–80 s: 20 s of real time over 400 − 32 px
    const s = makeScale(0, 80_000, 400, [{ from: 10_000, to: 70_000 }]);
    expect(s.gaps).toHaveLength(1);
    const g = s.gaps[0];
    expect(g.x1 - g.x0).toBe(GAP_PX);
    expect(s.ppms).toBeCloseTo((400 - GAP_PX) / 20_000);
    expect(s.x(10_000)).toBeCloseTo(184);
    expect(s.x(70_000)).toBeCloseTo(184 + GAP_PX);
    expect(s.x(80_000)).toBeCloseTo(400);
    for (const t of [0, 5000, 10_000, 40_000, 70_000, 75_000, 80_000]) expect(s.t(s.x(t))).toBeCloseTo(t, 3);
  });

  it('ignores gaps that are not fully inside the window', () => {
    const s = makeScale(0, 80_000, 400, [{ from: -10_000, to: 5000 }, { from: 75_000, to: 90_000 }]);
    expect(s.gaps).toHaveLength(0);
    expect(s.ppms).toBeCloseTo(400 / 80_000);
  });
});

describe('findGaps', () => {
  it('finds silences of 20 s or more, keeping a margin on each side', () => {
    const list = [ex({ at: 0, ms: 1000 }), ex({ at: 31_000, ms: 10 })];
    expect(findGaps(list, T0 + 60_000)).toEqual([{ from: T0 + 1000 + GAP_MARGIN_MS, to: T0 + 31_000 - GAP_MARGIN_MS }]);
  });

  it('ignores short silences', () => {
    expect(findGaps([ex({ at: 0 }), ex({ at: 19_000 })], T0 + 60_000)).toEqual([]);
  });

  it('never cuts through an exchange still in flight', () => {
    // a stream started at 0 and still receiving at "now" covers the silence
    const list = [ex({ at: 0, ms: 0, state: 'receiving' }), ex({ at: 40_000 })];
    expect(findGaps(list, T0 + 60_000)).toEqual([]);
  });

  it('measures from the latest end so far, not the previous start', () => {
    const list = [ex({ at: 0, ms: 25_000 }), ex({ at: 1000, ms: 10 }), ex({ at: 30_000 })];
    expect(findGaps(list, T0 + 60_000)).toEqual([]);
  });

  it('leaves out gaps the user opened', () => {
    const list = [ex({ at: 0, ms: 0 }), ex({ at: 60_000 })];
    const [g] = findGaps(list, T0 + 90_000);
    expect(findGaps(list, T0 + 90_000, new Set([g.from]))).toEqual([]);
  });
});

describe('ticks', () => {
  it('puts major ticks at least minPx apart on round clock values', () => {
    const s = makeScale(T0, T0 + 10_000, 1000); // 0.1 px/ms
    const { step, list } = ticks(s, 96);
    expect(step).toBe(1000);
    const majors = list.filter((t) => t.major);
    expect(majors.length).toBe(11);
    for (const t of majors) expect((t.t - T0) % 1000).toBe(0);
    expect(list.filter((t) => !t.major).length).toBe(40); // four minor ticks between majors
  });

  it('draws no ticks inside a gap', () => {
    const s = makeScale(T0, T0 + 80_000, 800, [{ from: T0 + 10_000, to: T0 + 70_000 }]);
    const { list } = ticks(s);
    expect(list.some((t) => t.t > T0 + 10_000 && t.t < T0 + 70_000)).toBe(false);
  });

  it('picks nice steps and label precision', () => {
    expect(niceStep(7)).toBe(10);
    expect(niceStep(1100)).toBe(2000);
    expect(niceStep(1e9)).toBe(36e5);
    expect(tickFrac(5000)).toBe(0);
    expect(tickFrac(200)).toBe(1);
    expect(tickFrac(20)).toBe(2);
    expect(tickFrac(5)).toBe(3);
  });
});

describe('formatWindow', () => {
  it('reads like the preset menu', () => {
    expect(formatWindow(120_000)).toBe('2 min');
    expect(formatWindow(30_000)).toBe('30 s');
    expect(formatWindow(8000)).toBe('8 s');
    expect(formatWindow(500)).toBe('0.5 s');
  });
});
