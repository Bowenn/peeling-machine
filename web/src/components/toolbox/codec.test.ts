import { describe, expect, it } from 'vitest';
import { decode, detect, encode, looksLikeBase64, parseQueryString, type Codec, type DecodeResult } from './codec';

function text(r: DecodeResult): string | null {
  if (!r.ok) throw new Error(r.error);
  return r.text;
}

describe('encode', () => {
  it('encodes UTF-8 text in every codec', () => {
    expect(encode('base64', 'café ☕')).toBe('Y2Fmw6kg4piV');
    expect(encode('base64url', '{"a":"??>"}')).toBe('eyJhIjoiPz8-In0');
    expect(encode('base64', '{"a":"??>"}')).toBe('eyJhIjoiPz8+In0=');
    expect(encode('url', 'a b&c=d/é')).toBe('a%20b%26c%3Dd%2F%C3%A9');
    expect(encode('url-form', 'a b&c')).toBe('a+b%26c');
    expect(encode('hex', 'Hi\n')).toBe('48690a');
  });

  it('encodes bytes', () => {
    const b = Uint8Array.from([0, 255, 128]);
    expect(encode('base64', b)).toBe('AP+A');
    expect(encode('base64url', b)).toBe('AP-A');
    expect(encode('hex', b)).toBe('00ff80');
    expect(encode('url', b)).toBe('%00%FF%80');
  });

  it('round-trips through decode', () => {
    const samples = ['', 'a', 'ab', 'abc', 'hello world', 'café au lait ☕ 🍰', '{"after":42}'];
    const codecs: Codec[] = ['base64', 'base64url', 'url', 'url-form', 'hex'];
    for (const c of codecs) for (const s of samples) expect(text(decode(c, encode(c, s)))).toBe(s);
  });

  it('round-trips large binary input', () => {
    const b = new Uint8Array(100_000).map((_, i) => (i * 7) & 0xff);
    const r = decode('base64', encode('base64', b));
    expect(r.ok && r.bytes).toEqual(b);
  });
});

describe('decode base64', () => {
  it('accepts both alphabets, missing padding and whitespace', () => {
    expect(text(decode('base64', 'eyJhIjoiPz8-In0'))).toBe('{"a":"??>"}');
    expect(text(decode('base64url', 'eyJhIjoiPz8+In0='))).toBe('{"a":"??>"}');
    expect(text(decode('base64', 'Y2Fm\n w6kg\t4piV'))).toBe('café ☕');
    expect(text(decode('base64', 'YQ'))).toBe('a');
    expect(text(decode('base64', 'YQ=='))).toBe('a');
  });

  it('decodes the sample cursor', () => {
    expect(text(decode('base64url', 'eyJhZnRlciI6IDQyLCAidHMiOiAxNzk3Mzc0NTA3fQ'))).toBe(
      '{"after": 42, "ts": 1797374507}',
    );
  });

  it('strips a data: URL prefix', () => {
    expect(text(decode('base64', 'data:text/plain;base64,aGk='))).toBe('hi');
  });

  it('reports the position of a bad character', () => {
    const r = decode('base64', 'YWJj%ZA');
    expect(r).toMatchObject({ ok: false, pos: 4 });
    expect(!r.ok && r.error).toContain('"%"');
  });

  it('refuses data after padding and an impossible length', () => {
    expect(decode('base64', 'YQ==YQ').ok).toBe(false);
    expect(decode('base64', 'YWJjZ').ok).toBe(false);
  });

  it('gives null text for binary', () => {
    const r = decode('base64', 'AP+A');
    expect(r.ok && r.text).toBeNull();
    expect(r.ok && [...r.bytes]).toEqual([0, 255, 128]);
  });
});

describe('decode hex', () => {
  it('accepts prefixes and separators', () => {
    for (const s of ['48656c6c6f', '48 65 6C 6c 6f', '48:65:6c:6c:6f', '0x48 0x65 0x6c 0x6c 0x6f', '\\x48\\x65\\x6c\\x6c\\x6f', '0x48656c6c6f'])
      expect(text(decode('hex', s))).toBe('Hello');
  });

  it('keeps a 00 byte that looks like a prefix', () => {
    const r = decode('hex', '00 01');
    expect(r.ok && [...r.bytes]).toEqual([0, 1]);
  });

  it('refuses odd digits and bad characters', () => {
    expect(decode('hex', 'abc')).toMatchObject({ ok: false, error: 'odd number of hex digits' });
    expect(decode('hex', 'ab zz')).toMatchObject({ ok: false, pos: 3 });
  });
});

describe('decode URL', () => {
  it('decodes percent escapes as UTF-8', () => {
    expect(text(decode('url', 'https%3A%2F%2Fshop.example.test%2Fthanks%3Fo%3D43'))).toBe(
      'https://shop.example.test/thanks?o=43',
    );
    expect(text(decode('url', 'caf%C3%A9%20au%20lait'))).toBe('café au lait');
  });

  it('turns + into a space only in form mode', () => {
    expect(text(decode('url', 'a+b'))).toBe('a+b');
    expect(text(decode('url-form', 'a+b%2B'))).toBe('a b+');
  });

  it('keeps a stray % with a warning', () => {
    const r = decode('url', '100% sure %zz');
    expect(r.ok && r.text).toBe('100% sure %zz');
    expect(r.ok && r.warnings[0]).toContain("stray '%' at 3");
  });

  it('warns when the bytes are not UTF-8', () => {
    const r = decode('url', '%FF%FE');
    expect(r.ok && r.text).toBeNull();
    expect(r.ok && r.warnings).toContain('the decoded bytes are not valid UTF-8');
  });

  it('passes non-ASCII input through', () => {
    expect(text(decode('url', 'café%20☕'))).toBe('café ☕');
  });
});

describe('detect', () => {
  const best = (s: string) => detect(s)[0]?.codec;

  it('picks the likely codec', () => {
    expect(best('https%3A%2F%2Fshop.example.test')).toBe('url');
    expect(best('q=caf%C3%A9+au+lait')).toBe('url-form');
    expect(best('eyJhZnRlciI6IDQyLCAidHMiOiAxNzk3Mzc0NTA3fQ')).toBe('base64url');
    expect(best('eyJhIjoiPz8+In0=')).toBe('base64');
    expect(best('aGVsbG8gd29ybGQ=')).toBe('base64');
    expect(best('48:65:6c:6c:6f')).toBe('hex');
    expect(best('48656c6c6f20776f726c64')).toBe('hex');
  });

  it('finds nothing in plain text', () => {
    expect(detect('hello there')).toEqual([]);
    expect(detect('x')).toEqual([]);
    expect(detect('GET /api/me')).toEqual([]);
  });

  it('looksLikeBase64 needs readable output', () => {
    expect(looksLikeBase64('aGVsbG8gd29ybGQ=')).toBe(true);
    expect(looksLikeBase64('test')).toBe(false);
  });
});

describe('parseQueryString', () => {
  it('splits a query string and decodes each parameter', () => {
    expect(parseQueryString('q=caf%C3%A9%20au%20lait&tag=a%26b')).toEqual([
      ['q', 'café au lait'],
      ['tag', 'a&b'],
    ]);
    expect(parseQueryString('?a=1&b=')).toEqual([
      ['a', '1'],
      ['b', ''],
    ]);
  });

  it('ignores text that is not one', () => {
    for (const s of ['hello world', 'a=b', '{"a":1}', 'a=1&&b', '']) expect(parseQueryString(s)).toBeNull();
  });
});
