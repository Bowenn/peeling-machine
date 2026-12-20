import { describe, expect, it } from 'vitest';
import { fetchDelay, LIVE_REFETCH_MS } from './liveFetch';

describe('fetchDelay', () => {
  it('fetches a finished exchange at once', () => {
    expect(fetchDelay(false, 1000, 1100)).toBe(0);
  });
  it('waits out the rest of the interval while live', () => {
    expect(fetchDelay(true, -Infinity, 5000)).toBe(0);
    expect(fetchDelay(true, 1000, 1250)).toBe(LIVE_REFETCH_MS - 250);
    expect(fetchDelay(true, 1000, 1000 + LIVE_REFETCH_MS + 5)).toBe(0);
  });
  it('is never longer than the interval (a clock step back)', () => {
    expect(fetchDelay(true, 9000, 1000)).toBe(LIVE_REFETCH_MS);
  });
});
