import { describe, expect, it } from 'vitest';
import { ex } from '../../views/testdata';
import { encode } from './codec';
import { classify, findValues } from './found';

const JWT =
  'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJ1XzhmMmMiLCJleHAiOjE3OTczNzUzMjZ9.TQV_aAaUaIKPzSnyhucMVHhWKwaoHME3Mxl7Nk0NEJ8';
const b64 = (s: string) => encode('base64', s);

describe('classify', () => {
  it('recognises what the tools decode', () => {
    expect(classify(JWT)).toMatchObject({ tool: 'jwt' });
    expect(classify('eyJhZnRlciI6IDQyLCAidHMiOiAxNzk3Mzc0NTA3fQ')).toMatchObject({ tool: 'codec', codec: 'base64url' });
    expect(classify('https%3A%2F%2Fshop.example.test%2Fthanks')).toMatchObject({ tool: 'codec', codec: 'url' });
    expect(classify(1797374507)).toMatchObject({ tool: 'time', tsKind: 'unix-s', value: '1797374507' });
    expect(classify('2026-12-15T22:41:47.634Z')).toMatchObject({ tool: 'time', tsKind: 'iso' });
  });

  it('leaves ordinary values alone', () => {
    for (const v of ['processing', 'PEEL-01', 42, 12999, true, null, 'https://cdn.example.test/a.png?size=64', 'W/"o42-22"', 'dev@example.test', 'u_8f2c'])
      expect(classify(v)).toBeNull();
  });
});

describe('findValues', () => {
  it('finds values in headers, the query string and JSON bodies', () => {
    const e = ex({
      path: '/api/search?q=caf%C3%A9&tag=a%26b',
      req_headers: [
        ['Authorization', `Bearer ${JWT}`],
        ['Cookie', `theme=dark; session=${JWT}`],
      ],
      req_body: b64(JSON.stringify({ client_ts: 1797374426000, note: 'gift' })),
      resp_headers: [
        ['Date', 'Tue, 15 Dec 2026 22:41:47 GMT'],
        ['ETag', 'W/"o42-22"'],
      ],
      resp_body: b64(JSON.stringify({ id: 42, created_at: '2026-12-15T22:41:47.634Z', items: [{ cursor: 'eyJhZnRlciI6IDQyLCAidHMiOiAxNzk3Mzc0NTA3fQ' }] })),
    });
    expect(findValues(e).map((f) => [f.where, f.path, f.tool])).toEqual([
      ['request', 'Authorization', 'jwt'],
      // the cookie carries the same token: not repeated
      ['request', 'query string', 'codec'],
      ['request', '$.client_ts', 'time'],
      ['response', 'Date', 'time'],
      ['response', '$.created_at', 'time'],
      ['response', '$.items[0].cursor', 'codec'],
    ]);
  });

  it('reads Basic credentials and decoded bodies', () => {
    const e = {
      ...ex({
        req_headers: [['Authorization', 'Basic dXNlcjpwYXNzd29yZA==']],
        resp_headers: [['Content-Encoding', 'gzip']],
        resp_body: b64('\x1f\x8b binary'),
      }),
      resp_decoded: { encoding: 'gzip', body: b64('{"eta_epoch":1797547305}') },
    };
    expect(findValues(e).map((f) => [f.path, f.tool, f.codec ?? f.tsKind])).toEqual([
      ['Authorization', 'codec', 'base64'],
      ['$.eta_epoch', 'time', 'unix-s'],
    ]);
  });

  it('quotes awkward keys and skips bodies that are not JSON', () => {
    const e = ex({ resp_body: b64('{"weird key":1797374507}'), req_body: b64('plain text 1797374507') });
    expect(findValues(e).map((f) => f.path)).toEqual(['$["weird key"]']);
  });

  it('keeps at most 20 values per tool', () => {
    const many = Object.fromEntries(Array.from({ length: 30 }, (_, i) => [`t${i}`, 1797374507 + i]));
    expect(findValues(ex({ resp_body: b64(JSON.stringify(many)) }))).toHaveLength(20);
  });
});
