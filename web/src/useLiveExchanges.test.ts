import { describe, expect, it } from 'vitest';
import { mergeAll, trimKept } from './useLiveExchanges';
import { ex } from './views/testdata';

describe('trimKept', () => {
  it('keeps the newest exchanges up to the cap', () => {
    const list = [ex(), ex(), ex(), ex()].reverse(); // newest first
    expect(trimKept(list, 2)).toEqual(list.slice(0, 2));
    expect(trimKept(list, 10)).toBe(list);
  });

  it('keeps older exchanges that are held or still in flight, in order', () => {
    const held = ex({ state: 'held', status: 0 });
    const done = ex();
    const recv = ex({ state: 'receiving' });
    const newer = [ex(), ex()].reverse();
    const list = [...newer, recv, done, held];
    expect(trimKept(list, 2)).toEqual([...newer, recv, held]);
  });
});

describe('mergeAll', () => {
  it('adds new exchanges newest first and never drops a held one past the cap', () => {
    const held = ex({ state: 'held', status: 0 });
    let list = [held];
    const burst = Array.from({ length: 1000 }, () => ex());
    list = mergeAll(list, burst);
    expect(list).toHaveLength(1001);
    expect(list[0].id).toBe(burst[burst.length - 1].id);
    expect(list[list.length - 1]).toBe(held);
    // once released and finished, the next batch trims it
    list = mergeAll(list, [{ ...held, state: 'done', status: 200, rev: 2 }]);
    list = mergeAll(list, [ex()]);
    expect(list).toHaveLength(1000);
    expect(list.some((e) => e.id === held.id)).toBe(false);
  });
});
