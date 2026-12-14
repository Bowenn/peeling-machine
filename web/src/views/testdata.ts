// Exchange factory for the views' unit tests.
import type { Exchange } from '../types';

export const T0 = Date.UTC(2026, 11, 14, 0, 57, 0);

let nextId = 1;

/** A finished 200 GET; `at` and `ms` are relative to T0. */
export function ex(over: Partial<Exchange> & { at?: number; ms?: number } = {}): Exchange {
  const { at = 0, ms = 10, ...rest } = over;
  return {
    id: nextId++,
    started_at: new Date(T0 + at).toISOString(),
    duration_ms: ms,
    scheme: 'http',
    method: 'GET',
    host: 'example.com',
    path: '/',
    req_headers: [],
    status: 200,
    state: 'done',
    ...rest,
  };
}
