import { describe, expect, it } from 'vitest';
import { formatLocal, formatTimestamp, looksLikeTimestamp, parseTimestamp, relativeTime, unixKindFor } from './timestamp';

const T = Date.UTC(2026, 11, 15, 22, 41, 47, 634); // 2026-12-15T22:41:47.634Z

describe('parseTimestamp', () => {
  it('reads unix numbers by magnitude', () => {
    expect(parseTimestamp('1797374507')).toMatchObject({ ok: true, kind: 'unix-s', ms: 1797374507000 });
    expect(parseTimestamp('1797374426000')).toMatchObject({ ok: true, kind: 'unix-ms', ms: 1797374426000 });
    expect(parseTimestamp('1797374426000123')).toMatchObject({ ok: true, kind: 'unix-us' });
    expect(parseTimestamp('1797374426000123456')).toMatchObject({ ok: true, kind: 'unix-ns' });
    const s = parseTimestamp('1797374507.25');
    expect(s.ok && s.ms).toBe(1797374507250);
  });

  it('lists the other unix readings and lets one be forced', () => {
    const r = parseTimestamp('1797374507');
    expect(r.ok && r.numericKinds).toEqual(['unix-ms', 'unix-us', 'unix-ns']);
    const forced = parseTimestamp('1797374507', 'unix-ms');
    expect(forced).toMatchObject({ ok: true, kind: 'unix-ms', ms: 1797374507, outOfRange: undefined });
    expect(parseTimestamp('1797374507', 'iso').ok).toBe(false);
  });

  it('guesses a kind for a non-standard length', () => {
    // 11 digits: as seconds it would be the year 2539, so milliseconds.
    expect(parseTimestamp('17973744260')).toMatchObject({ ok: true, kind: 'unix-ms', digits: 11, guessed: { asMagnitude: 'unix-s', year: 2539 } });
    expect(parseTimestamp('1797374507')).toMatchObject({ digits: 10, guessed: undefined });
  });

  it('suggests the magnitude kind when a forced kind is out of range', () => {
    expect(parseTimestamp('1797374426000000', 'unix-ms')).toMatchObject({ outOfRange: true, suggest: 'unix-us' });
    expect(parseTimestamp('1797374426000000')).toMatchObject({ kind: 'unix-us', suggest: undefined });
  });

  it('flags implausible values', () => {
    expect(parseTimestamp('99999999999999999999')).toMatchObject({ ok: true, outOfRange: true });
    expect(parseTimestamp('-5')).toMatchObject({ ok: true, outOfRange: true });
    expect(parseTimestamp('1797374507')).toMatchObject({ outOfRange: undefined });
  });

  it('reads ISO 8601 forms', () => {
    expect(parseTimestamp('2026-12-15T22:41:47.634Z')).toMatchObject({ ok: true, kind: 'iso', ms: T });
    expect(parseTimestamp('"2026-12-15T22:41:47.634Z"')).toMatchObject({ ok: true, ms: T });
    expect(parseTimestamp('2026-12-15T14:41:47.634-08:00')).toMatchObject({ ms: T });
    expect(parseTimestamp('2026-12-15T14:41:47.634-0800')).toMatchObject({ ms: T });
    expect(parseTimestamp('2026-12-15T23:41:47.634+01')).toMatchObject({ ms: T });
    expect(parseTimestamp('2026-12-15T22:41:47.953061Z')).toMatchObject({ ok: true });
    expect(parseTimestamp('2026-12-15')).toMatchObject({ ms: Date.UTC(2026, 11, 15), localAssumed: undefined, dateOnly: true });
    expect(parseTimestamp('2026-12-15T14:41:47-08:00')).toMatchObject({ offset: '-08:00' });
    expect(parseTimestamp('2026-12-15 22:41:47')).toMatchObject({ ok: true, localAssumed: true });
  });

  it('reads HTTP dates', () => {
    expect(parseTimestamp('Tue, 15 Dec 2026 22:41:47 GMT')).toMatchObject({
      ok: true,
      kind: 'http-date',
      ms: Date.UTC(2026, 11, 15, 22, 41, 47),
    });
  });

  it('refuses the rest', () => {
    expect(parseTimestamp('')).toMatchObject({ ok: false });
    expect(parseTimestamp('yesterday')).toMatchObject({ ok: false });
    expect(parseTimestamp('2026-13-45')).toMatchObject({ ok: false });
  });
});

describe('unixKindFor', () => {
  it('splits at 1e11, 1e14, 1e17', () => {
    expect(unixKindFor(99_999_999_999)).toBe('unix-s');
    expect(unixKindFor(100_000_000_000)).toBe('unix-ms');
    expect(unixKindFor(1e14)).toBe('unix-us');
    expect(unixKindFor(1e17)).toBe('unix-ns');
  });
});

describe('formatting', () => {
  it('formats every form', () => {
    const f = formatTimestamp(T, T + 4 * 60_000, 'UTC');
    expect(f).toEqual({
      local: '2026-12-15 22:41:47.634 UTC',
      utc: '2026-12-15T22:41:47.634Z',
      relative: '4 min ago',
      unixS: '1797374507',
      unixMs: '1797374507634',
      httpDate: 'Tue, 15 Dec 2026 22:41:47 GMT',
    });
  });

  it('formats in a zone', () => {
    expect(formatLocal(new Date(T), 'America/Los_Angeles')).toBe('2026-12-15 14:41:47.634 PST');
  });

  it('says relative time in the largest unit', () => {
    expect(relativeTime(T, T + 2000)).toBe('just now');
    expect(relativeTime(T, T + 30_000)).toBe('30 s ago');
    expect(relativeTime(T + 14 * 60_000 + 5000, T)).toBe('in 14 min');
    expect(relativeTime(T, T + 3 * 3600_000)).toBe('3 h ago');
    expect(relativeTime(T, T + 50 * 3600_000)).toBe('2 d ago');
    expect(relativeTime(T + 400 * 86400_000, T)).toBe('in 1 y');
  });
});

describe('looksLikeTimestamp', () => {
  it('accepts plausible values', () => {
    expect(looksLikeTimestamp(1797374507)).toBe('unix-s');
    expect(looksLikeTimestamp(1797374426000)).toBe('unix-ms');
    expect(looksLikeTimestamp('1797374507')).toBe('unix-s');
    expect(looksLikeTimestamp('2026-12-15T22:41:47.634Z')).toBe('iso');
    expect(looksLikeTimestamp('Tue, 15 Dec 2026 22:41:47 GMT')).toBe('http-date');
  });

  it('rejects counts, prices and bare dates', () => {
    expect(looksLikeTimestamp(42)).toBeNull();
    expect(looksLikeTimestamp(12999)).toBeNull();
    expect(looksLikeTimestamp(3.5)).toBeNull();
    expect(looksLikeTimestamp(-1797374507)).toBeNull();
    expect(looksLikeTimestamp('2026-12-15')).toBeNull();
    expect(looksLikeTimestamp('u_8f2c')).toBeNull();
    expect(looksLikeTimestamp(null)).toBeNull();
  });
});
