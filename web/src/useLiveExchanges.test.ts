import { describe, expect, it, vi } from 'vitest';
import type { Exchange } from './types';
import { backfillOnOpen, mergeAll, trimKept } from './useLiveExchanges';
import { ex as mk } from './views/testdata';

function ex(id: number, rev: number, state: Exchange['state'] = 'done'): Exchange {
  return {
    id,
    rev,
    state,
    started_at: '2026-12-13T00:00:00Z',
    duration_ms: 0,
    scheme: 'http',
    method: 'GET',
    host: 'example.com',
    path: '/',
    req_headers: [],
    status: 200,
  };
}

// A promise the test resolves by hand, to order backfills against frames.
function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const tick = () => new Promise((r) => setTimeout(r, 0));

describe('backfillOnOpen', () => {
  it('does not load before the stream opens', () => {
    const es = new EventTarget();
    const load = vi.fn(() => Promise.resolve([]));
    backfillOnOpen(es, load, () => {});
    expect(load).not.toHaveBeenCalled();
  });

  it('loads once per open, including each reconnect', async () => {
    const es = new EventTarget();
    const load = vi.fn(() => Promise.resolve([ex(1, 1)]));
    const apply = vi.fn();
    backfillOnOpen(es, load, apply);

    es.dispatchEvent(new Event('open'));
    await tick();
    expect(load).toHaveBeenCalledTimes(1);
    expect(apply).toHaveBeenCalledTimes(1);

    es.dispatchEvent(new Event('error')); // dropped; EventSource retries
    await tick();
    expect(load).toHaveBeenCalledTimes(1);

    es.dispatchEvent(new Event('open')); // reconnected
    await tick();
    expect(load).toHaveBeenCalledTimes(2);
    expect(apply).toHaveBeenCalledTimes(2);
  });

  it('applies nothing and stops listening after cancel', async () => {
    const es = new EventTarget();
    const d = deferred<Exchange[]>();
    const load = vi.fn(() => d.promise);
    const apply = vi.fn();
    const cancel = backfillOnOpen(es, load, apply);

    es.dispatchEvent(new Event('open'));
    cancel();
    d.resolve([ex(1, 1)]);
    await tick();
    expect(apply).not.toHaveBeenCalled();

    es.dispatchEvent(new Event('open'));
    expect(load).toHaveBeenCalledTimes(1);
  });

  it('survives a failed backfill and retries on the next open', async () => {
    const es = new EventTarget();
    const load = vi
      .fn<() => Promise<Exchange[]>>()
      .mockRejectedValueOnce(new Error('boom'))
      .mockResolvedValueOnce([ex(1, 1)]);
    const apply = vi.fn();
    backfillOnOpen(es, load, apply);

    es.dispatchEvent(new Event('open'));
    await tick();
    expect(apply).not.toHaveBeenCalled();

    es.dispatchEvent(new Event('open'));
    await tick();
    expect(apply).toHaveBeenCalledWith([ex(1, 1)]);
  });

  it('a backfill that lands after newer frames does not roll them back', async () => {
    const es = new EventTarget();
    const d = deferred<Exchange[]>();
    let list: Exchange[] = [];
    backfillOnOpen(
      es,
      () => d.promise,
      (initial) => {
        list = mergeAll(list, initial);
      },
    );

    es.dispatchEvent(new Event('open'));
    // Frames that arrive while the backfill is in flight.
    list = mergeAll(list, [ex(2, 5, 'done'), ex(3, 1, 'pending')]);
    // The backfill was read before exchange 2 finished; 1 is older still.
    d.resolve([ex(2, 2, 'receiving'), ex(1, 3)]);
    await tick();

    expect(list.map((e) => [e.id, e.rev, e.state])).toEqual([
      [3, 1, 'pending'],
      [2, 5, 'done'],
      [1, 3, 'done'],
    ]);
  });
});

describe('trimKept', () => {
  it('keeps the newest exchanges up to the cap', () => {
    const list = [mk(), mk(), mk(), mk()].reverse(); // newest first
    expect(trimKept(list, 2)).toEqual(list.slice(0, 2));
    expect(trimKept(list, 10)).toBe(list);
  });

  it('keeps older exchanges that are held or still in flight, in order', () => {
    const held = mk({ state: 'held', status: 0 });
    const done = mk();
    const recv = mk({ state: 'receiving' });
    const newer = [mk(), mk()].reverse();
    const list = [...newer, recv, done, held];
    expect(trimKept(list, 2)).toEqual([...newer, recv, held]);
  });

  it('keeps the selected exchange past the cap, done or not', () => {
    const sel = mk();
    const newer = [mk(), mk()].reverse();
    expect(trimKept([...newer, sel], 2, sel.id)).toEqual([...newer, sel]);
    expect(trimKept([...newer, sel], 2)).toEqual(newer);
    const burst = Array.from({ length: 1000 }, () => mk({ rev: 1 }));
    let list = mergeAll([sel], burst, sel.id);
    expect(list).toHaveLength(1001);
    expect(list[list.length - 1]).toBe(sel);
    list = mergeAll(list, [mk({ rev: 1 })]); // deselected: goes with the next trim
    expect(list).toHaveLength(1000);
    expect(list.some((e) => e.id === sel.id)).toBe(false);
  });

  it('never drops a held exchange past the cap in mergeAll, until it is done', () => {
    const held = mk({ state: 'held', status: 0, rev: 1 });
    let list = [held];
    const burst = Array.from({ length: 1000 }, () => mk({ rev: 1 }));
    list = mergeAll(list, burst);
    expect(list).toHaveLength(1001);
    expect(list[0].id).toBe(burst[burst.length - 1].id);
    expect(list[list.length - 1]).toBe(held);
    // once released and finished, the next batch trims it
    list = mergeAll(list, [{ ...held, state: 'done', status: 200, rev: 2 }]);
    list = mergeAll(list, [mk({ rev: 1 })]);
    expect(list).toHaveLength(1000);
    expect(list.some((e) => e.id === held.id)).toBe(false);
  });
});

describe('bodies in the live list', () => {
  const withBodies = (id: number, rev: number, state: Exchange['state']): Exchange => ({
    ...ex(id, rev, state),
    req_body: 'YWJj',
    resp_body: 'YQ==',
    resp_timing: [[1, 2]],
    messages: [{ from: 'server', t_us: 0, size: 1, data: 'YQ==' }],
  });

  it('keeps a finished exchange without bodies, sized like bodies=0', () => {
    const [e] = mergeAll([], [withBodies(1, 4, 'done')]);
    expect(e).toMatchObject({ id: 1, rev: 4, bodies_omitted: true, req_size: 3, resp_size: 1 });
    expect(e.req_body).toBeUndefined();
    expect(e.resp_body).toBeUndefined();
    expect(e.messages).toBeUndefined();
    // Timeline draws stream chunks from it; it is bounded server-side.
    expect(e.resp_timing).toEqual([[1, 2]]);
  });

  it('keeps bodies while the exchange is in flight, drops them once it finishes', () => {
    let list = mergeAll([], [withBodies(1, 2, 'receiving')]);
    expect(list[0].resp_body).toBe('YQ==');
    expect(list[0].messages).toHaveLength(1);
    list = mergeAll(list, [withBodies(1, 3, 'done')]);
    expect(list[0]).toMatchObject({ rev: 3, bodies_omitted: true });
    expect(list[0].resp_body).toBeUndefined();
  });

  it('strips finished exchanges that a frame and a backfill both bring', () => {
    const list = mergeAll([], [withBodies(2, 1, 'done'), { ...ex(1, 1), bodies_omitted: true, req_size: 0, resp_size: 0 }]);
    expect(list.every((e) => e.bodies_omitted && e.resp_body === undefined)).toBe(true);
  });
});
