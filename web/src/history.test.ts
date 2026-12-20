import { describe, expect, it } from 'vitest';
import type { Exchange } from './types';
import { addPage, beginLoad, handOver, liveFloor, mergeForDisplay, NO_PAGES, withoutBodies, type OlderPages } from './history';
import { mergeAll, notOlder, trimKept } from './useLiveExchanges';

function ex(id: number, over: Partial<Exchange> = {}): Exchange {
  return {
    id,
    rev: 1,
    state: 'done',
    started_at: '2026-12-13T00:00:00Z',
    duration_ms: 0,
    scheme: 'http',
    method: 'GET',
    host: 'example.com',
    path: '/',
    req_headers: [],
    status: 200,
    ...over,
  };
}
const range = (hi: number, lo: number) => Array.from({ length: hi - lo + 1 }, (_, i) => ex(hi - i));
const ids = (l: Exchange[]) => l.map((e) => e.id);

describe('liveFloor', () => {
  it('is the oldest id the live list is complete down to', () => {
    expect(liveFloor([])).toBeNull();
    expect(liveFloor(range(10, 1), 5)).toBe(6);
    expect(liveFloor(range(10, 7), 5)).toBe(7);
    // trimKept keeps an old in-flight exchange past the cap: not the floor.
    const kept = trimKept([...range(10, 4), ex(3, { state: 'pending' })], 5);
    expect(ids(kept)).toEqual([10, 9, 8, 7, 6, 3]);
    expect(liveFloor(kept, 5)).toBe(6);
  });
});

describe('mergeForDisplay', () => {
  it('passes the live list through when no pages are loaded', () => {
    const live = range(5, 1);
    expect(mergeForDisplay(live, [])).toBe(live);
  });
  it('merges by id, newest first, live snapshots winning', () => {
    const live = [ex(9), ex(8), ex(3, { state: 'pending', rev: 4 })];
    const older = [ex(7), ex(5), ex(3, { rev: 2 }), ex(2)];
    const out = mergeForDisplay(live, older);
    expect(ids(out)).toEqual([9, 8, 7, 5, 3, 2]);
    expect(out.find((e) => e.id === 3)!.rev).toBe(4);
  });
});

describe('addPage', () => {
  it('anchors the first page at its before_id and pages with the oldest id', () => {
    let p: OlderPages = NO_PAGES;
    p = addPage(p, 500, { exchanges: [ex(499), ex(450), ex(300)], total: 10, store: 'sqlite' });
    expect(p).toMatchObject({ anchor: 500, cursor: 300, remaining: 7, store: 'sqlite' });
    p = addPage(p, 300, { exchanges: [ex(299)], total: 1, store: 'sqlite' });
    expect(ids(p.items)).toEqual([499, 450, 300, 299]);
    expect(p).toMatchObject({ anchor: 500, cursor: 299, remaining: 0 });
  });
  it('ends on an empty page (the ring has nothing older)', () => {
    const p = addPage(NO_PAGES, 12, { exchanges: [], total: 0, store: 'ring' });
    expect(p).toMatchObject({ items: [], anchor: 12, cursor: 12, remaining: 0, store: 'ring' });
  });
  it('drops duplicates', () => {
    const p = addPage({ ...NO_PAGES, items: [ex(5)], anchor: 9, cursor: 5 }, 5, { exchanges: [ex(5), ex(4)], total: 2 });
    expect(ids(p.items)).toEqual([5, 4]);
  });
});

describe('handOver', () => {
  const all = () => true;
  it('does nothing until a page is loaded', () => {
    expect(handOver(NO_PAGES, range(10, 1), 8, all)).toBe(NO_PAGES);
  });
  it('moves what the live list trimmed into the pages, without bodies', () => {
    const p: OlderPages = { items: [ex(4), ex(2)], anchor: 5, cursor: 2, remaining: 3 };
    const prev = [...range(10, 5).map((e) => (e.id === 6 ? { ...e, resp_body: 'aGk=' } : e)), ex(4, { state: 'pending' })];
    const next = handOver(p, prev, 8, (e) => e.id !== 7);
    expect(ids(next.items)).toEqual([6, 5, 4, 2]);
    expect(next.anchor).toBe(8);
    const six = next.items[0];
    expect(six.resp_body).toBeUndefined();
    expect(six).toMatchObject({ bodies_omitted: true, resp_size: 2 });
    // The live list still holds in-flight 4; the older page keeps its own copy.
    expect(next.remaining).toBe(3);
  });
  it('leaves the pages alone when the floor did not move up', () => {
    const p: OlderPages = { items: [ex(4)], anchor: 5, cursor: 4, remaining: 0 };
    expect(handOver(p, range(10, 5), 5, all)).toBe(p);
    expect(handOver(p, range(10, 5), null, all)).toBe(p);
  });
  it('keeps the two lists gapless while live traffic trims', () => {
    // Live holds 5 (cap), pages hang below; 3 new exchanges trim 3 old ones.
    let live = range(10, 6);
    let p = addPage(NO_PAGES, liveFloor(live, 5), { exchanges: range(5, 3), total: 3 });
    const prev = live;
    live = trimKept([...range(13, 11), ...live], 5);
    p = handOver(p, prev, liveFloor(live, 5), all);
    expect(ids(mergeForDisplay(live, p.items))).toEqual(ids(range(13, 3)));
  });
});

describe('bodies', () => {
  it('withoutBodies records sizes', () => {
    const e = withoutBodies(ex(1, { req_body: 'YWJj', resp_body: 'YQ==', resp_timing: [[1, 2]] }));
    expect(e).toMatchObject({ bodies_omitted: true, req_size: 3, resp_size: 1 });
    expect(e.req_body).toBeUndefined();
    expect(e.resp_timing).toBeUndefined();
    expect(withoutBodies(e)).toBe(e);
  });
  it('a body-less backfill at the same rev keeps the frame with bodies', () => {
    const frame = ex(1, { rev: 3, resp_body: 'aGk=' });
    const backfill = withoutBodies(frame);
    expect(notOlder(frame, backfill)).toBe(false);
    expect(notOlder(backfill, frame)).toBe(true);
    expect(notOlder(frame, { ...backfill, rev: 4 })).toBe(true);
    expect(mergeAll([frame], [backfill])[0]).toBe(frame);
  });
});

describe('beginLoad', () => {
  const all = () => true;
  it('anchors the pages when the first request starts, so trims during it are kept', () => {
    // Live holds 5 (cap). The first page is asked below its floor (6).
    let live = range(10, 6);
    const before = liveFloor(live, 5)!;
    let p = beginLoad(NO_PAGES, before);
    expect(p).toMatchObject({ anchor: 6, cursor: 6 });
    // Traffic while the request is in flight trims 6 and 7 from live.
    const prev = live;
    live = trimKept([...range(12, 11), ...live], 5);
    p = handOver(p, prev, liveFloor(live, 5), all);
    // The page arrives: everything from 5 down plus the handed-over 7, 6.
    p = addPage(p, before, { exchanges: range(5, 3), total: 3 });
    expect(ids(mergeForDisplay(live, p.items))).toEqual(ids(range(12, 3)));
    expect(p).toMatchObject({ anchor: 8, cursor: 3, remaining: 0 });
  });
  it('leaves loaded pages alone, and a failed first request retries from its before_id', () => {
    const loaded: OlderPages = { items: [ex(4)], anchor: 5, cursor: 4, remaining: 1 };
    expect(beginLoad(loaded, 4)).toBe(loaded);
    const started = beginLoad(NO_PAGES, 9);
    expect(started.cursor).toBe(9);
    expect(beginLoad(NO_PAGES, null)).toBe(NO_PAGES);
  });
});
