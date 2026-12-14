import { describe, expect, it, vi } from 'vitest';
import type { Exchange } from './types';
import { backfillOnOpen, mergeAll } from './useLiveExchanges';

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
