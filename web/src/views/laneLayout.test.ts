import { describe, expect, it } from 'vitest';
import { TL, groupByHost, layoutLanes, orderLanes } from './laneLayout';
import { pack } from './pack';
import { makeScale } from './timeScale';
import { T0, ex } from './testdata';

describe('pack', () => {
  const item = (id: number, x: number, w: number, labelW = 0) => ({ id, x, w, labelW });

  it('puts bars that do not overlap on one row', () => {
    const p = pack([item(1, 0, 10), item(2, 20, 10), item(3, 40, 10)], 8, false);
    expect(p.rows).toBe(1);
    expect(p.placed.map((x) => x.row)).toEqual([0, 0, 0]);
  });

  it('stacks overlapping bars into sub-rows, first fit', () => {
    const p = pack([item(1, 0, 100), item(2, 10, 10), item(3, 30, 10), item(4, 110, 10)], 8, false);
    expect(p.placed.map((x) => x.row)).toEqual([0, 1, 1, 0]);
    expect(p.rows).toBe(2);
  });

  it('caps the rows and counts the overflow', () => {
    const items = Array.from({ length: 5 }, (_, i) => item(i, i, 100));
    const p = pack(items, 3, false);
    expect(p.rows).toBe(3);
    expect(p.overflow).toBe(2);
    expect(p.placed.slice(3).every((x) => x.row === 2)).toBe(true);
  });

  it('reserves room for an outside label when label-aware', () => {
    // bar 1 is too narrow for its 60 px label; bar 2 starts 20 px later
    const items = [item(1, 0, 10, 60), item(2, 30, 10)];
    expect(pack(items, 8, false).placed.map((x) => x.row)).toEqual([0, 0]);
    expect(pack(items, 8, true).placed.map((x) => x.row)).toEqual([0, 1]);
  });

  it('marks labels that fit inside and the room to the next bar', () => {
    const p = pack([item(1, 0, 100, 40), item(2, 150, 10, 40)], 8, false);
    expect(p.placed[0].inside).toBe(true);
    expect(p.placed[1].inside).toBe(false);
    expect(p.placed[0].room).toBe(150 - 105 - 4);
    expect(p.placed[1].room).toBe(Infinity);
  });
});

describe('lanes', () => {
  it('groups by host in first-seen order, and lanes never move', () => {
    const seen = new Map<string, number>();
    const a = ex({ host: 'b.test', at: 0 });
    const b = ex({ host: 'a.test', at: 100 });
    const c = ex({ host: 'b.test', at: 200 });
    let by = groupByHost([c, b, a], seen);
    expect([...by.keys()]).toEqual(['b.test', 'a.test']);
    expect(by.get('b.test')!.map((e) => e.id)).toEqual([a.id, c.id]);
    // the first b.test exchange leaves the ring: b.test stays first
    by = groupByHost([c, b], seen);
    expect(orderLanes(by, 'first', seen)).toEqual(['b.test', 'a.test']);
  });

  it('orders lanes by traffic or name on request', () => {
    const seen = new Map<string, number>();
    const by = groupByHost([ex({ host: 'z.test' }), ex({ host: 'm.test' }), ex({ host: 'm.test' })], seen);
    expect(orderLanes(by, 'count', seen)).toEqual(['m.test', 'z.test']);
    expect(orderLanes(by, 'alpha', seen)).toEqual(['m.test', 'z.test']);
  });

  it('keeps ports apart', () => {
    const by = groupByHost([ex({ host: 'localhost:28101' }), ex({ host: 'localhost:28102' })], new Map());
    expect(by.size).toBe(2);
  });
});

describe('layoutLanes', () => {
  // 10 s window over 1000 px: 0.1 px/ms, 100 px/s
  const scale = makeScale(T0, T0 + 10_000, 1000);
  const layout = (list: ReturnType<typeof ex>[], now = T0 + 10_000, collapsed = new Set<string>(), sel: number | null = null) => {
    const seen = new Map<string, number>();
    const by = groupByHost(list, seen);
    return layoutLanes(orderLanes(by, 'first', seen), by, scale, now, collapsed, sel);
  };

  it('places bars at started_at with length duration_ms', () => {
    const e = ex({ at: 2000, ms: 1500 });
    const { list } = layout([e]);
    const bar = list[0].bars[0];
    expect(bar.x).toBeCloseTo(200);
    expect(bar.w).toBeCloseTo(150);
    expect(bar.label).toBe('GET /');
  });

  it('gives a 0 ms exchange the minimum width', () => {
    const { list } = layout([ex({ at: 2000, ms: 0 })]);
    expect(list[0].bars[0].w).toBe(TL.MIN_W);
  });

  it('grows a live exchange to now', () => {
    const e = ex({ at: 2000, ms: 0, state: 'pending', status: 0 });
    const { list } = layout([e], T0 + 5000);
    expect(list[0].bars[0].w).toBeCloseTo(300);
  });

  it('clips bars at the window edges and counts what is outside', () => {
    const list = [ex({ at: -5000, ms: 1000 }), ex({ at: -1000, ms: 3000 }), ex({ at: 9000, ms: 5000 }), ex({ at: 12_000 })];
    const [lane] = layout(list).list;
    expect(lane.before).toBe(1);
    expect(lane.after).toBe(1);
    const [l, r] = lane.bars;
    expect(l.x).toBe(0);
    expect(l.clipL).toBe(true);
    expect(l.w).toBeCloseTo(200);
    expect(r.clipR).toBe(true);
    expect(r.x + r.w).toBeCloseTo(1000);
  });

  it('sizes lanes: header + padding + rows', () => {
    const one = layout([ex({ at: 0, ms: 1000 })]).list[0];
    expect(one.height).toBe(TL.LANE_HEAD + TL.PAD_Y * 2 + TL.BAR_H);
    const two = layout([ex({ at: 0, ms: 1000 }), ex({ at: 500, ms: 1000 })]).list[0];
    expect(two.bars.map((b) => b.row)).toEqual([0, 1]);
    expect(two.height).toBe(TL.LANE_HEAD + TL.PAD_Y * 2 + TL.PITCH + TL.BAR_H);
  });

  it('stacks lanes top to bottom', () => {
    const { list, height } = layout([ex({ host: 'a.test', at: 0 }), ex({ host: 'b.test', at: 100 })]);
    expect(list[0].top).toBe(0);
    expect(list[1].top).toBe(list[0].height);
    expect(height).toBe(list[0].height + list[1].height);
  });

  it('folds a lane with nothing in the window to its header', () => {
    const [lane] = layout([ex({ at: -20_000 })]).list;
    expect(lane.mode).toBe('empty');
    expect(lane.height).toBe(TL.LANE_HEAD);
  });

  it('draws a collapsed lane as a strip', () => {
    const [lane] = layout([ex({ at: 0 })], T0 + 10_000, new Set(['example.com'])).list;
    expect(lane.mode).toBe('collapsed');
    expect(lane.bars).toEqual([]);
    expect(lane.height).toBe(TL.LANE_HEAD + TL.STRIP_H);
  });

  it('merges tiny bars into density columns when zoomed far out, but not the selection', () => {
    const wide = makeScale(T0, T0 + 600_000, 1000); // ~1.7 px/s
    const list = [ex({ at: 1000, status: 500 }), ex({ at: 1500 }), ex({ at: 2000 }), ex({ at: 300_000, ms: 120_000 })];
    const seen = new Map<string, number>();
    const by = groupByHost(list, seen);
    const [lane] = layoutLanes(orderLanes(by, 'first', seen), by, wide, T0 + 600_000, new Set(), list[2].id).list;
    expect(lane.dens).toHaveLength(1);
    expect(lane.dens[0].n).toBe(2);
    expect(lane.dens[0].tone).toBe('e');
    // the selected tiny bar and the long one stay bars, below the density row
    expect(lane.bars.map((b) => b.e.id).sort()).toEqual([list[2].id, list[3].id].sort());
    expect(lane.bars.every((b) => b.row >= 1)).toBe(true);
  });
});
