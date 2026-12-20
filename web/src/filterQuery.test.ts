import { describe, expect, it } from 'vitest';
import {
  compileFilter,
  emptyFilter,
  compileGlob,
  parseDuration,
  parseQuery,
  parseRFC3339,
  serializeQuery,
  tokenize,
  toServerFilter,
  type FilterModel,
} from './filterQuery';
import type { Exchange } from './types';
import shared from '../../internal/capture/testdata/query_cases.json';

function ex(over: Partial<Exchange> = {}): Exchange {
  return {
    id: 1,
    started_at: '2026-12-12T21:00:00Z',
    duration_ms: 5,
    scheme: 'https',
    method: 'GET',
    host: 'api.example.com',
    path: '/v1/users?page=2',
    req_headers: [],
    status: 200,
    resp_headers: [['Content-Type', 'application/json; charset=utf-8']],
    resp_body: 'e30=',
    state: 'done',
    ...over,
  };
}

function model(over: Partial<FilterModel>): FilterModel {
  return { ...emptyFilter(), ...over };
}

function matches(q: string, e: Exchange, now?: number): boolean {
  const { model: m, errors } = parseQuery(q);
  expect(errors).toEqual([]);
  return compileFilter(m, now)(e);
}

describe('tokenize', () => {
  it('splits on whitespace and keeps quoted runs', () => {
    expect(tokenize('  host:a   path:"a b"  "x y" ')).toEqual(['host:a', 'path:"a b"', '"x y"']);
  });
  it('handles escapes inside quotes', () => {
    expect(tokenize('path:"a \\" b" c')).toEqual(['path:"a \\" b"', 'c']);
  });
  it("splits on Go's unicode.IsSpace, not JavaScript's \\s", () => {
    // Go's list (isQuerySpace in internal/capture/query.go).
    const goSpace = new Set([0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x20, 0x85, 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000]);
    for (let c = 0x2000; c <= 0x200a; c++) goSpace.add(c);
    for (let c = 0; c <= 0xffff; c++) {
      const ch = String.fromCharCode(c);
      const split = tokenize(`a${ch}b`).length === 2;
      if (split !== goSpace.has(c)) expect.fail(`U+${c.toString(16)}: split ${split}`);
    }
  });
});

describe('parseQuery', () => {
  it('parses every field', () => {
    const { model: m, errors } = parseQuery(
      'host:*.API.dev,localhost:3000 method:post,Put status:5xx,404,400-403 path:/Users ' +
        'type:json state:held,live is:error has:body last:5m since:2026-12-12T21:00:00Z ' +
        'until:2026-12-12T22:00:00+01:00 Foo',
    );
    expect(errors).toEqual([]);
    expect(m).toEqual(
      model({
        host: ['*.api.dev', 'localhost:3000'],
        method: ['POST', 'PUT'],
        status: ['5xx', '404', '400-403'],
        path_contains: ['/users'],
        content_type: ['json'],
        state: ['held', 'live'],
        errored_only: true,
        has_body: true,
        last_seconds: 300,
        since: '2026-12-12T21:00:00Z',
        until: '2026-12-12T22:00:00+01:00',
        text: ['foo'],
      }),
    );
  });

  it('accepts the MCP field names as aliases', () => {
    const { model: m, errors } = parseQuery(
      'path_contains:/a content_type:xml errored_only:true has_body:yes last_seconds:90',
    );
    expect(errors).toEqual([]);
    expect(m).toEqual(
      model({ path_contains: ['/a'], content_type: ['xml'], errored_only: true, has_body: true, last_seconds: 90 }),
    );
  });

  it('merges repeated list keys and is:<state>', () => {
    const { model: m } = parseQuery('method:GET method:POST,GET is:held state:done');
    expect(m.method).toEqual(['GET', 'POST']);
    expect(m.state).toEqual(['held', 'done']);
  });

  it('reports bad tokens and keeps them verbatim', () => {
    const q = 'status:6xx hots:x last:soon since:yesterday host:[a state:nope is:weird has:legs method:';
    const { model: m, errors } = parseQuery(q);
    expect(errors.map((e) => e.token)).toEqual(q.split(' '));
    expect(m.invalid).toEqual(q.split(' '));
    expect(serializeQuery(m)).toBe(q);
    expect(errors[1].message).toContain('unknown field "hots"');
  });

  it('treats host:port and URLs as text, not fields', () => {
    const { model: m, errors } = parseQuery('localhost:3000 http://x.dev/a');
    expect(errors).toEqual([]);
    expect(m.text).toEqual(['localhost:3000', 'http://x.dev/a']);
  });

  it('rejects an inverted status range', () => {
    expect(parseQuery('status:499-400').errors).toHaveLength(1);
  });
});

describe('serializeQuery', () => {
  const cases = [
    '',
    'host:*.api.dev status:5xx method:POST',
    'path:"has space" type:json',
    'foo "localhost:3000" "two words"',
    'state:held,live is:error has:body last:1h',
    'since:2026-12-12T21:00:00Z until:2026-12-12T22:00:00Z',
    'path:"quote \\" inside"',
    '"a\u0085b" "c\u00a0d"',
  ];
  for (const q of cases) {
    it(`round-trips ${JSON.stringify(q)}`, () => {
      const a = parseQuery(q);
      expect(a.errors).toEqual([]);
      const s = serializeQuery(a.model);
      expect(parseQuery(s).model).toEqual(a.model);
      // Canonical form is stable.
      expect(serializeQuery(parseQuery(s).model)).toBe(s);
    });
  }

  it('quotes a word holding a separator Go splits on', () => {
    expect(serializeQuery(model({ text: ['a\u0085b'] }))).toBe('"a\u0085b"');
    expect(serializeQuery(model({ text: ['a\ufeffb'] }))).toBe('a\ufeffb');
  });

  it('writes fields in a fixed order', () => {
    expect(serializeQuery(parseQuery('foo status:4xx host:a method:get').model)).toBe(
      'host:a method:GET status:4xx foo',
    );
  });

  it('writes the shortest duration unit', () => {
    expect(serializeQuery(model({ last_seconds: 90 }))).toBe('last:90s');
    expect(serializeQuery(model({ last_seconds: 7200 }))).toBe('last:2h');
    expect(parseDuration('2d')).toBe(172800);
    expect(parseDuration('x')).toBeNull();
  });
});

describe('parseRFC3339 (Go time.Parse with time.RFC3339)', () => {
  it('reads what Go reads', () => {
    expect(parseRFC3339('2026-12-12T21:00:00Z')).toBe(Date.UTC(2026, 11, 12, 21));
    expect(parseRFC3339('2026-12-12T22:00:00+01:00')).toBe(Date.UTC(2026, 11, 12, 21));
    expect(parseRFC3339('2026-12-12T21:00:00.123456789Z')).toBe(Date.UTC(2026, 11, 12, 21, 0, 0, 123));
    expect(parseRFC3339('2026-12-12T21:00:00.5-00:30')).toBe(Date.UTC(2026, 11, 12, 21, 30, 0, 500));
    expect(parseRFC3339('2024-02-29T00:00:00Z')).toBe(Date.UTC(2024, 1, 29));
    expect(parseRFC3339('2000-02-29T00:00:00Z')).toBe(Date.UTC(2000, 1, 29));
    // Go takes offsets up to 24:60; Date.parse does not.
    expect(parseRFC3339('2026-12-13T21:00:00+24:00')).toBe(Date.UTC(2026, 11, 12, 21));
    expect(parseRFC3339('2026-12-12T21:00:00-23:60')).toBe(Date.UTC(2026, 11, 13, 21));
    // Years below 100 stay themselves (Date.UTC would add 1900).
    expect(new Date(parseRFC3339('0050-01-01T00:00:00Z')!).getUTCFullYear()).toBe(50);
  });
  it('refuses what Go refuses, where Date.parse is lenient', () => {
    for (const s of [
      '2026-12-12t21:00:00z', // parseQuery upper-cases first
      '2026-02-30T00:00:00Z',
      '2026-04-31T00:00:00Z',
      '2100-02-29T00:00:00Z',
      '2026-13-01T00:00:00Z',
      '2026-00-01T00:00:00Z',
      '2026-01-00T00:00:00Z',
      '2026-12-12T24:00:00Z',
      '2026-12-12T21:60:00Z',
      '2026-12-12T21:00:60Z',
      '2026-12-12T21:00:00+25:00',
      '2026-12-12T21:00:00+23:61',
      '2026-12-12T21:00:00.Z',
      '2026-12-12T21:00:00',
    ]) {
      expect(parseRFC3339(s), s).toBeNull();
    }
  });
  it('since / until keep the upper-cased value, which the server is sent', () => {
    const { model: m, errors } = parseQuery('since:2026-12-12t21:00:00z until:2026-12-12t22:00:00+01:00');
    expect(errors).toEqual([]);
    expect(m.since).toBe('2026-12-12T21:00:00Z');
    expect(m.until).toBe('2026-12-12T22:00:00+01:00');
    expect(toServerFilter(m).filter).toEqual({ since: '2026-12-12T21:00:00Z', until: '2026-12-12T22:00:00+01:00' });
    expect(parseQuery('since:2026-02-30T00:00:00Z').errors).toHaveLength(1);
  });
});

describe('compileGlob (Go path.Match)', () => {
  it('lets * span dots but not slashes', () => {
    expect(compileGlob('*.example.com')!.test('a.b.example.com')).toBe(true);
    expect(compileGlob('*.example.com')!.test('example.com')).toBe(false);
    expect(compileGlob('*example.com')!.test('example.com')).toBe(true);
    expect(compileGlob('*')!.test('a/b')).toBe(false);
  });
  it('supports ? and classes', () => {
    expect(compileGlob('api?.dev')!.test('api1.dev')).toBe(true);
    expect(compileGlob('api[0-9].dev')!.test('api7.dev')).toBe(true);
    expect(compileGlob('api[^0-9].dev')!.test('api7.dev')).toBe(false);
    expect(compileGlob('a.b')!.test('axb')).toBe(false);
  });
  it('rejects malformed patterns where Go does', () => {
    expect(compileGlob('[abc')).toBeNull();
    expect(compileGlob('[]')).toBeNull();
    expect(compileGlob('[a]')).not.toBeNull();
    expect(compileGlob('[a')).toBeNull(); // a class character may not end the pattern
    expect(compileGlob('a\\')).toBeNull();
    // '-' and ']' must be escaped where a class character is expected.
    expect(compileGlob('[-a]')).toBeNull();
    expect(compileGlob('[a-]')).toBeNull();
    expect(compileGlob('[a-b-c]')).toBeNull();
    expect(compileGlob('[]a]')).toBeNull();
    expect(compileGlob('[\\-a]')!.test('-')).toBe(true);
    expect(compileGlob('[\\]]')!.test(']')).toBe(true);
    // Valid in Go: a stray ']' is a literal, a reversed range matches nothing.
    expect(compileGlob('a]')!.test('a]')).toBe(true);
    expect(compileGlob('[z-a]')!.test('m')).toBe(false);
  });
  it("negates with '^' only; '!' is a literal", () => {
    expect(compileGlob('[!a]x')!.test('ax')).toBe(true);
    expect(compileGlob('[!a]x')!.test('!x')).toBe(true);
    expect(compileGlob('[!a]x')!.test('bx')).toBe(false);
    expect(compileGlob('[^a]x')!.test('bx')).toBe(true);
  });
  it('handles escapes, ranges and literal slashes', () => {
    expect(compileGlob('a\\*b')!.test('a*b')).toBe(true);
    expect(compileGlob('a\\*b')!.test('axb')).toBe(false);
    expect(compileGlob('[a-c\\-]x')!.test('-x')).toBe(true);
    expect(compileGlob('a[/]b')!.test('a/b')).toBe(true); // a class may match '/'
    expect(compileGlob('a/*')!.test('a/b')).toBe(true);
    expect(compileGlob('*b*d')!.test('abcbcd')).toBe(true);
    expect(compileGlob('**')!.test('')).toBe(true);
    expect(compileGlob('a*')!.test('a')).toBe(true);
  });
  it('stays fast on a pathological pattern (no regex backtracking)', () => {
    const g = compileGlob('*a'.repeat(40) + 'b')!;
    const t0 = performance.now();
    expect(g.test('a'.repeat(5000))).toBe(false);
    expect(performance.now() - t0).toBeLessThan(200);
  });
});

describe('compileFilter', () => {
  it('matches everything when empty', () => {
    expect(compileFilter(emptyFilter())(ex())).toBe(true);
  });

  it('host globs follow the MCP rules', () => {
    expect(matches('host:*.example.com', ex())).toBe(true);
    expect(matches('host:*.example.com', ex({ host: 'example.com' }))).toBe(false);
    expect(matches('host:API.EXAMPLE.COM', ex())).toBe(true);
    // A pattern without a port matches the bare hostname...
    expect(matches('host:localhost', ex({ host: 'localhost:3000' }))).toBe(true);
    // ...one with a port matches host:port.
    expect(matches('host:localhost:3000', ex({ host: 'localhost:3000' }))).toBe(true);
    expect(matches('host:localhost:3000', ex({ host: 'localhost:4000' }))).toBe(false);
    expect(matches('host:localhost:*', ex({ host: 'localhost:4000' }))).toBe(true);
    expect(matches('host:other.dev,*.example.com', ex())).toBe(true);
    expect(matches('host:[::1]:8080', ex({ host: '[::1]:8080' }))).toBe(true);
  });

  it('method is a case-insensitive list', () => {
    expect(matches('method:post,get', ex())).toBe(true);
    expect(matches('method:POST', ex())).toBe(false);
  });

  it('status classes, exact codes and ranges are ORed', () => {
    expect(matches('status:2xx', ex())).toBe(true);
    expect(matches('status:5xx,404', ex({ status: 404 }))).toBe(true);
    expect(matches('status:5xx,404', ex({ status: 403 }))).toBe(false);
    expect(matches('status:400-403', ex({ status: 403 }))).toBe(true);
    // No response yet never matches a status filter (as in MCP).
    expect(matches('status:100-599', ex({ status: 0, state: 'pending' }))).toBe(false);
  });

  it('path and type are case-insensitive substrings, ANDed', () => {
    expect(matches('path:/V1/users', ex())).toBe(true);
    expect(matches('path:page=2', ex())).toBe(true);
    expect(matches('path:/v1 path:/admin', ex())).toBe(false);
    expect(matches('type:JSON', ex())).toBe(true);
    expect(matches('type:json', ex({ resp_headers: undefined }))).toBe(false);
  });

  it('state terms, live and held', () => {
    expect(matches('state:held', ex({ state: 'held' }))).toBe(true);
    expect(matches('state:live', ex({ state: 'held' }))).toBe(true);
    expect(matches('state:live', ex({ state: 'receiving' }))).toBe(true);
    expect(matches('state:live', ex())).toBe(false);
    expect(matches('state:done', ex({ state: undefined }))).toBe(true);
    expect(matches('is:pending', ex({ state: 'receiving' }))).toBe(false);
  });

  it('has:body and is:error', () => {
    expect(matches('has:body', ex())).toBe(true);
    expect(matches('has:body', ex({ resp_body: undefined }))).toBe(false);
    expect(matches('has:body', ex({ resp_body: '' }))).toBe(false);
    expect(matches('is:error', ex())).toBe(false);
    expect(matches('is:error', ex({ status: 0, error: 'dial tcp: refused' }))).toBe(true);
  });

  it('time windows', () => {
    const now = Date.parse('2026-12-12T21:05:00Z');
    expect(matches('last:5m', ex(), now)).toBe(true);
    expect(matches('last:4m', ex(), now)).toBe(false);
    expect(matches('since:2026-12-12T21:00:00Z', ex())).toBe(true);
    expect(matches('since:2026-12-12T21:00:01Z', ex())).toBe(false);
    // until is exclusive, as in MCP.
    expect(matches('until:2026-12-12T21:00:00Z', ex())).toBe(false);
    expect(matches('until:2026-12-12T22:00:00+01:00', ex())).toBe(false);
    expect(matches('until:2026-12-12T23:00:00+01:00', ex())).toBe(true);
    // last and since combine: the later bound wins.
    expect(matches('since:2026-12-12T20:00:00Z last:1m', ex(), now)).toBe(false);
  });

  it('bare words look in host, path and status', () => {
    expect(matches('example', ex())).toBe(true);
    expect(matches('users', ex())).toBe(true);
    expect(matches('200', ex())).toBe(true);
    expect(matches('example nope', ex())).toBe(false);
    expect(matches('localhost:3000', ex({ host: 'localhost:3000' }))).toBe(true);
  });

  it('ignores invalid tokens', () => {
    const { model: m } = parseQuery('status:9xx method:GET');
    expect(compileFilter(m)(ex())).toBe(true);
  });

  it('filters a full ring quickly', () => {
    const ring = Array.from({ length: 1000 }, (_, i) =>
      ex({ id: i, host: `h${i % 50}.example.com`, status: [200, 301, 404, 503][i % 4] }),
    );
    const { model: m } = parseQuery('host:h1*.example.com status:4xx,5xx method:GET path:users has:body last:1h');
    const t0 = performance.now();
    let n = 0;
    for (let k = 0; k < 20; k++) {
      const f = compileFilter(m, Date.parse('2026-12-12T21:10:00Z'));
      n = ring.filter(f).length;
    }
    expect(n).toBeGreaterThan(0);
    expect((performance.now() - t0) / 20).toBeLessThan(20);
  });
});

describe('toServerFilter', () => {
  it('maps onto the server Filter', () => {
    const { model: m } = parseQuery(
      'kind:ws,TCP host:*.a.dev,b.dev method:POST,PUT status:5xx,404 path:/x type:json state:held,live has:body is:error last:10m since:2026-12-12T21:00:00Z',
    );
    expect(toServerFilter(m)).toEqual({
      filter: {
        kind: 'ws,tcp',
        host: '*.a.dev,b.dev',
        method: 'POST,PUT',
        status: '5xx,404',
        path_contains: '/x',
        content_type: 'json',
        state: 'held,live',
        has_body: true,
        errored_only: true,
        last_seconds: 600,
        since: '2026-12-12T21:00:00Z',
      },
      complete: true,
    });
    expect(toServerFilter(parseQuery('status:404').model).filter).toEqual({ status: '404' });
    expect(toServerFilter(emptyFilter()).filter).toEqual({});
  });

  it('round-trips kind and reads a missing kind as http', () => {
    const { model: m, errors } = parseQuery('host:a kind:udp kind:ws');
    expect(errors).toEqual([]);
    expect(m.kind).toEqual(['udp', 'ws']);
    expect(serializeQuery(m)).toBe('kind:udp,ws host:a');
    expect(parseQuery('kind:smtp').errors).toHaveLength(1);
    expect(compileFilter(parseQuery('kind:http').model)(ex())).toBe(true);
    expect(compileFilter(parseQuery('kind:tcp').model)(ex({ kind: 'tcp' }))).toBe(true);
    expect(compileFilter(parseQuery('kind:tcp').model)(ex())).toBe(false);
  });

  it('sends bare words and extra path / type terms as a query', () => {
    expect(toServerFilter(parseQuery('path:/a path:/b type:json type:utf "a b" login').model)).toEqual({
      filter: { path_contains: '/a', content_type: 'json', query: 'path:/b type:utf "a b" login' },
      complete: true,
    });
    // Invalid terms are ignored locally, so they are not sent either.
    expect(toServerFilter(parseQuery('hots:x status:404').model).filter).toEqual({ status: '404' });
  });
});

// The cases the Go side runs too (internal/capture/query_test.go), so the
// typed query means the same in the GUI and in Filter.query on the server.
describe('shared query cases', () => {
  const now = Date.parse(shared.now);
  const all: Exchange[] = shared.exchanges.map((e) =>
    ex({
      id: e.id,
      kind: 'kind' in e ? (e.kind as Exchange['kind']) : undefined,
      method: e.method,
      host: e.host,
      path: e.path,
      status: e.status,
      state: e.state as Exchange['state'],
      error: 'error' in e ? e.error : undefined,
      resp_headers: 'content_type' in e && e.content_type ? [['Content-Type', e.content_type]] : [],
      resp_body: e.body ? 'eA==' : undefined,
      started_at: new Date(now - e.age_s * 1000).toISOString(),
    }),
  );
  for (const c of shared.cases) {
    it(c.q === '' ? '(empty)' : c.q, () => {
      const { model, errors } = parseQuery(c.q);
      if ('error' in c && c.error) {
        expect(errors.length).toBeGreaterThan(0);
        return;
      }
      expect(errors).toEqual([]);
      // The fields the history paging and HAR export send; the Go side runs them too.
      if ('server' in c && c.server) expect(toServerFilter(model).filter).toEqual(c.server);
      const match = compileFilter(model, now);
      const got = all.filter(match).map((e) => e.id).sort((a, b) => a - b);
      expect(got).toEqual([...(c.ids ?? [])].sort((a, b) => a - b));
      // Body-less snapshots (bodies=0) match the same way.
      const bare = all.map((e) => ({ ...e, resp_body: undefined, bodies_omitted: true, resp_size: e.resp_body ? 1 : 0 }));
      expect(bare.filter(match).map((e) => e.id).sort((a, b) => a - b)).toEqual(got);
    });
  }
});

describe('search history', () => {
  it('pushRecent dedupes, merges a typed-on query, and caps', async () => {
    const { pushRecent, MAX_RECENT } = await import('./filterState');
    let l: string[] = [];
    l = pushRecent(l, 'host:api');
    l = pushRecent(l, 'host:api.dev');
    expect(l).toEqual(['host:api.dev']);
    l = pushRecent(l, 'status:5xx');
    l = pushRecent(l, 'host:api.dev');
    expect(l).toEqual(['host:api.dev', 'status:5xx']);
    expect(pushRecent(l, '  ')).toBe(l);
    expect(pushRecent(l, 'host:api.dev')).toBe(l);
    for (let i = 0; i < 20; i++) l = pushRecent(l, `method:M${i} x`);
    expect(l).toHaveLength(MAX_RECENT);
  });

  it('upsertSaved replaces by name, case-insensitively', async () => {
    const { upsertSaved } = await import('./filterState');
    let l = upsertSaved([], { name: 'Errors', query: 'is:error' });
    l = upsertSaved(l, { name: ' api ', query: 'host:*.api.dev ' });
    l = upsertSaved(l, { name: 'errors', query: 'status:5xx' });
    expect(l).toEqual([
      { name: 'errors', query: 'status:5xx' },
      { name: 'api', query: 'host:*.api.dev' },
    ]);
  });
});
