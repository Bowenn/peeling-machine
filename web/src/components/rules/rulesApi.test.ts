import { describe, expect, it } from 'vitest';
import { PROFILES, setProfile, throttleProfiles, type RewriteRule } from './rulesApi';

const header: RewriteRule = {
  id: 'add-debug',
  enabled: true,
  match: { host: 'localhost' },
  actions: [{ type: 'set-header', phase: 'request', name: 'X-Debug', value: '1' }],
};
const fast: RewriteRule = {
  id: 'throttle-fast-3g',
  name: 'Throttle: Fast 3G',
  enabled: true,
  match: {},
  actions: [{ type: 'delay', phase: 'request', ms: 150 }],
};
const mine: RewriteRule = { id: 'rule-3', name: 'Half a second', enabled: false, match: {}, actions: [{ type: 'delay', ms: 500 }] };

describe('throttleProfiles', () => {
  it('lists presets, then custom throttle rules', () => {
    const p = throttleProfiles([header, fast, mine]);
    expect(p.map((x) => [x.id, x.on, x.preset])).toEqual([
      ['throttle-slow-3g', false, true],
      ['throttle-fast-3g', true, true],
      ['throttle-dsl', false, true],
      ['throttle-latency-1s', false, true],
      ['rule-3', false, false],
    ]);
    expect(p[4]).toMatchObject({ name: 'Half a second', hint: '+500 ms' });
  });
});

describe('setProfile', () => {
  it('adds a preset the first time it is turned on, and turns the other presets off', () => {
    const next = setProfile([header, fast], 'throttle-slow-3g', true);
    expect(next.map((r) => [r.id, r.enabled])).toEqual([
      ['add-debug', true],
      ['throttle-fast-3g', false],
      ['throttle-slow-3g', true],
    ]);
    expect(next[2]).toMatchObject({ name: 'Throttle: Slow 3G', match: {} });
  });

  it('turns one off without touching the others', () => {
    expect(setProfile([header, fast], 'throttle-fast-3g', false).map((r) => r.enabled)).toEqual([true, false]);
  });

  it('leaves presets alone when a custom profile goes on', () => {
    expect(setProfile([fast, mine], 'rule-3', true).map((r) => r.enabled)).toEqual([true, true]);
  });
});

describe('PROFILES', () => {
  it('keeps PROFILES names English (persisted data)', () => {
    expect(PROFILES.map((p) => p.name)).toEqual(['Slow 3G', 'Fast 3G', 'DSL', '+1 s latency']);
  });
});
