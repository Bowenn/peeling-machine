import { describe, expect, it } from 'vitest';
import { ex } from '../../views/testdata';
import { encode } from './codec';
import {
  diffBodies,
  diffCandidates,
  diffExchanges,
  diffHeaders,
  diffQuery,
  diffSeq,
  diffText,
  sortKeysDeep,
  type BodySide,
  type Edit,
} from './diff';
import type { DecodedExchange } from '../../types';

const b64 = (s: string) => encode('base64', s);
const side = (s: string, more: Partial<BodySide> = {}): BodySide => ({ bytes: new TextEncoder().encode(s), ...more });

// Rebuilds both inputs from an edit script: a diff must always do that.
function replay<T>(edits: Edit<T>[]): { a: T[]; b: T[] } {
  return {
    a: edits.filter((e) => e.op !== 'add').map((e) => e.value),
    b: edits.filter((e) => e.op !== 'del').map((e) => e.value),
  };
}

describe('diffSeq', () => {
  it('finds a minimal script', () => {
    const a = [...'ABCABBA'];
    const b = [...'CBABAC'];
    const e = diffSeq(a, b);
    expect(replay(e)).toEqual({ a, b });
    expect(e.filter((x) => x.op !== 'same').length).toBe(5); // the classic Myers example: D = 5
  });

  it('handles empty sides and identical input', () => {
    expect(diffSeq([], [1, 2]).map((e) => e.op)).toEqual(['add', 'add']);
    expect(diffSeq([1, 2], []).map((e) => e.op)).toEqual(['del', 'del']);
    expect(diffSeq([1, 2, 3], [1, 2, 3]).every((e) => e.op === 'same')).toBe(true);
  });

  it('keeps indices right around a trimmed prefix and suffix', () => {
    const e = diffSeq([1, 2, 3, 4, 5], [1, 2, 9, 4, 5]);
    expect(e).toEqual([
      { op: 'same', a: 0, b: 0, value: 1 },
      { op: 'same', a: 1, b: 1, value: 2 },
      { op: 'del', a: 2, value: 3 },
      { op: 'add', b: 2, value: 9 },
      { op: 'same', a: 3, b: 3, value: 4 },
      { op: 'same', a: 4, b: 4, value: 5 },
    ]);
  });

  it('always rebuilds both sides (random cases)', () => {
    let seed = 7;
    const rnd = () => (seed = (seed * 1103515245 + 12345) & 0x7fffffff) % 4;
    for (let t = 0; t < 200; t++) {
      const a = Array.from({ length: rnd() * 5 }, rnd);
      const b = Array.from({ length: rnd() * 5 }, rnd);
      expect(replay(diffSeq(a, b))).toEqual({ a, b });
    }
  });

  it('falls back to one block past the edit cap', () => {
    const info = { aligned: true };
    const a = Array.from({ length: 100 }, (_, i) => `a${i}`);
    const b = Array.from({ length: 100 }, (_, i) => `b${i}`);
    const e = diffSeq(a, b, Object.is, 10, info);
    expect(info.aligned).toBe(false);
    expect(replay(e)).toEqual({ a, b });
  });
});

describe('diffText', () => {
  it('numbers lines and highlights words in changed lines', () => {
    const d = diffText('one\ntwo apples\nthree\n', 'one\ntwo pears\nthree\nfour\n');
    expect(d.added).toBe(2);
    expect(d.removed).toBe(1);
    expect(d.lines.map((l) => [l.op, l.a, l.b, l.text])).toEqual([
      ['same', 1, 1, 'one'],
      ['del', 2, undefined, 'two apples'],
      ['add', undefined, 2, 'two pears'],
      ['same', 3, 3, 'three'],
      ['add', undefined, 4, 'four'],
    ]);
    expect(d.lines[1].segments).toEqual([
      { op: 'same', text: 'two ' },
      { op: 'del', text: 'apples' },
    ]);
    expect(d.lines[2].segments).toEqual([
      { op: 'same', text: 'two ' },
      { op: 'add', text: 'pears' },
    ]);
    expect(d.lines[4].segments).toBeUndefined(); // unpaired
  });

  it('treats CRLF like LF', () => {
    expect(diffText('a\r\nb', 'a\nb').lines.every((l) => l.op === 'same')).toBe(true);
  });

  it('skips word highlights on very long lines', () => {
    const d = diffText('x'.repeat(3000), 'y'.repeat(3000));
    expect(d.lines.every((l) => !l.segments)).toBe(true);
  });

  it('diffs 10 000 lines with a few changes quickly', () => {
    const a = Array.from({ length: 10_000 }, (_, i) => `line ${i}`);
    const b = a.slice();
    b[10] = 'changed';
    b.splice(5000, 1);
    b.push('end');
    const t = performance.now();
    const d = diffText(a.join('\n'), b.join('\n'));
    expect(performance.now() - t).toBeLessThan(500);
    expect([d.added, d.removed, d.aligned]).toEqual([2, 2, true]);
  });
});

describe('diffBodies', () => {
  it('pretty-prints JSON on both sides', () => {
    const d = diffBodies(side('{"id":42,"status":"shipped"}'), side('{\n  "id": 42,\n  "status": "processing"\n}'));
    expect(d.kind).toBe('text');
    if (d.kind !== 'text') return;
    expect(d.json).toBe(true);
    expect(d.equal).toBe(false);
    expect(d.diff.lines.filter((l) => l.op !== 'same').map((l) => l.text)).toEqual([
      '  "status": "shipped"',
      '  "status": "processing"',
    ]);
  });

  it('can sort keys so order does not count', () => {
    const a = side('{"a":1,"b":2}');
    const b = side('{"b":2,"a":1}');
    const unsorted = diffBodies(a, b);
    const sorted = diffBodies(a, b, { sortKeys: true });
    expect(unsorted.kind === 'text' && unsorted.diff.added).toBe(2); // trailing commas move too
    expect(sorted.kind === 'text' && sorted.diff.added).toBe(0);
    expect(sorted.kind === 'text' && sorted.equal).toBe(false); // the bytes still differ
  });

  it('diffs raw text when only one side is JSON', () => {
    const d = diffBodies(side('{"a":1}'), side('not json'));
    expect(d.kind === 'text' && d.json).toBe(false);
  });

  it('reports empty, binary, too large, truncated and unavailable bodies', () => {
    expect(diffBodies(side(''), side(''))).toEqual({ kind: 'empty' });
    const bin = { bytes: Uint8Array.from([0xff, 0xfe, 0x00, 0x81]) };
    expect(diffBodies(bin, bin)).toMatchObject({ kind: 'binary', equal: true, sizeA: 4 });
    expect(diffBodies(side('a'.repeat(20)), side('a'.repeat(20)), { maxBytes: 10 })).toMatchObject({
      kind: 'too-large',
      equal: true,
      sizeA: 20,
    });
    expect(diffBodies(side('x', { truncated: true }), side('y'))).toMatchObject({ kind: 'text', truncatedA: true, truncatedB: undefined });
    expect(diffBodies({ bytes: new Uint8Array(), missing: true }, side('y'))).toEqual({ kind: 'unavailable', side: 'a' });
  });

  it('keeps a body cut inside a UTF-8 sequence as text', () => {
    const cut = new TextEncoder().encode('café').subarray(0, 4); // drops half of é
    expect(diffBodies({ bytes: cut }, side('caf')).kind).toBe('text');
  });
});

describe('diffHeaders', () => {
  it('compares names case-insensitively and repeated headers as lists', () => {
    const d = diffHeaders(
      [
        ['Content-Type', 'application/json'],
        ['Set-Cookie', 'a=1'],
        ['Set-Cookie', 'b=2'],
        ['X-Old', '1'],
        ['Date', 'Mon'],
      ],
      [
        ['content-type', 'application/json'],
        ['Set-Cookie', 'a=1'],
        ['Date', 'Tue'],
        ['X-New', '2'],
      ],
    );
    expect(d.map((h) => [h.name, h.kind, h.ignored ?? false])).toEqual([
      ['Content-Type', 'same', false],
      ['Set-Cookie', 'changed', false],
      ['X-Old', 'removed', false],
      ['Date', 'changed', true],
      ['X-New', 'added', false],
    ]);
    expect(d[1]).toMatchObject({ a: ['a=1', 'b=2'], b: ['a=1'] });
  });

  it('ignores nothing when asked', () => {
    expect(diffHeaders([['Date', 'a']], [['Date', 'b']], [])[0].ignored).toBeUndefined();
  });
});

describe('diffQuery', () => {
  it('compares query parameters by name', () => {
    expect(diffQuery('/s?q=caf%C3%A9&page=1&tag=a', '/s?q=café&page=2&sort=new')).toEqual([
      { name: 'q', kind: 'same', a: ['café'], b: ['café'] },
      { name: 'page', kind: 'changed', a: ['1'], b: ['2'] },
      { name: 'tag', kind: 'removed', a: ['a'], b: [] },
      { name: 'sort', kind: 'added', a: [], b: ['new'] },
    ]);
    expect(diffQuery('/a', '/a')).toEqual([]);
  });
});

describe('diffExchanges', () => {
  const base = {
    host: 'localhost:28101',
    path: '/api/orders/42',
    req_headers: [['Authorization', 'Bearer x']] as [string, string][],
  };

  it('sums up the orders/42 example', () => {
    const a = ex({
      ...base,
      resp_headers: [
        ['ETag', 'W/"o42-1"'],
        ['Cache-Control', 'private, max-age=30'],
        ['X-Request-Id', 'req-0005'],
      ],
      resp_body: b64('{"id":42,"status":"shipped","items":[{"sku":"PEEL-01","qty":2}]}'),
    });
    const b = ex({
      ...base,
      resp_headers: [
        ['ETag', 'W/"o42-2"'],
        ['Cache-Control', 'private, max-age=60'],
        ['X-Request-Id', 'req-0016'],
      ],
      resp_body: b64('{"id":42,"status":"processing","items":[{"sku":"PEEL-01","qty":1}]}'),
      replay_of: a.id,
    });
    const d = diffExchanges(a, b);
    expect(d.identical).toBe(false);
    expect(d.summary).toEqual({ headers: 2, reqBody: false, respBody: true, requestLine: false });
    expect(d.respHeaders.filter((h) => h.kind === 'changed').map((h) => [h.name, !!h.ignored])).toEqual([
      ['ETag', false], // not volatile: it changes with the representation
      ['Cache-Control', false],
      ['X-Request-Id', true],
    ]);
    expect(d.reqBody).toEqual({ kind: 'empty' });
    expect(d.respBody.kind === 'text' && [d.respBody.diff.added, d.respBody.diff.removed]).toEqual([2, 2]);
  });

  it('calls two replays of the same answer identical, volatile headers aside', () => {
    const mk = (id: string) =>
      ex({ ...base, resp_headers: [['Date', id], ['Content-Type', 'application/json']], resp_body: b64('{"ok":true}') });
    const d = diffExchanges(mk('Mon'), mk('Tue'));
    expect(d.identical).toBe(true);
    expect(d.incomplete).toBe(false);
    expect(diffExchanges(mk('Mon'), mk('Tue'), { ignoreHeaders: [] }).identical).toBe(false);
  });

  it('notes request-line changes', () => {
    const d = diffExchanges(ex({ method: 'GET', path: '/a?x=1', status: 200 }), ex({ method: 'POST', path: '/a?x=2', status: 0, error: 'boom' }));
    expect([d.method.changed, d.url.changed, d.status.changed, d.error.changed]).toEqual([true, true, true, true]);
    expect(d.query[0]).toMatchObject({ name: 'x', kind: 'changed' });
    expect(d.summary.requestLine).toBe(true);
  });

  it('uses decoded bodies when present', () => {
    const a: DecodedExchange = {
      ...ex({ resp_headers: [['Content-Encoding', 'gzip']], resp_body: b64('\x1f\x8bgarbage') }),
      resp_decoded: { encoding: 'gzip', body: b64('{"a":1}') },
    };
    const b: DecodedExchange = ex({ resp_body: b64('{"a":2}') });
    const d = diffExchanges(a, b);
    expect(d.respBody.kind === 'text' && d.respBody.json).toBe(true);
    expect(diffExchanges(a, b, { decoded: false }).respBody.kind === 'text').toBe(true);
  });

  it('marks bodies that were not loaded', () => {
    const a = ex({ bodies_omitted: true, resp_size: 10 });
    const b = ex({ bodies_omitted: true, resp_size: 0 });
    const d = diffExchanges(a, b);
    expect(d.respBody).toEqual({ kind: 'unavailable', side: 'a' });
    expect(d.incomplete).toBe(true);
  });
});

describe('diffCandidates', () => {
  it('suggests the original, replays, then neighbours on the same route', () => {
    const o1 = ex({ path: '/api/orders/42' });
    const other = ex({ path: '/api/me' });
    const o2 = ex({ path: '/api/orders/42?x=1' });
    const r = ex({ path: '/api/orders/42', replay_of: o2.id });
    const o3 = ex({ path: '/api/orders/42' });
    const all = [o3, r, o2, other, o1];
    expect(diffCandidates(r, all).map((c) => [c.ex.id, c.why])).toEqual([
      [o2.id, 'original of this replay'],
      [o3.id, 'next call to the same endpoint'],
      [o1.id, 'same endpoint'],
    ]);
    expect(diffCandidates(o2, all).map((c) => c.ex.id)).toEqual([r.id, o1.id, o3.id]);
    expect(diffCandidates(other, all)).toEqual([]);
  });
});

describe('sortKeysDeep', () => {
  it('sorts nested objects and keeps arrays in order', () => {
    expect(JSON.stringify(sortKeysDeep({ b: [{ d: 1, c: 2 }], a: null }))).toBe('{"a":null,"b":[{"c":2,"d":1}]}');
  });
});
