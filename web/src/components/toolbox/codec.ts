// Encode / decode for the toolbox (B4): base64, base64url, URL
// (percent-encoding, component or form) and hex. Pure and offline: nothing
// here leaves the page. Decoding is tolerant of what people paste
// (whitespace, missing padding, either base64 alphabet, 0x / \x / colon
// separated hex); real mistakes come back as an error with a position.
import { utf8OrNull } from '../../body';
import { t, type Key } from '../../i18n';

export type Codec = 'base64' | 'base64url' | 'url' | 'url-form' | 'hex';

export const CODECS: { codec: Codec; label: string }[] = [
  { codec: 'base64', label: 'Base64' },
  { codec: 'base64url', label: 'Base64url' },
  { codec: 'url', label: 'URL' },
  {
    codec: 'url-form',
    get label() {
      return t('toolbox.codec.name.url-form');
    },
  },
  { codec: 'hex', label: 'Hex' },
];

export type DecodeResult =
  | {
      ok: true;
      bytes: Uint8Array;
      text: string | null; // null: not valid UTF-8 (show a hex dump)
      warnings: string[];
    }
  | { ok: false; error: string; pos?: number }; // pos: index in the input

const enc = new TextEncoder();

export function toBytes(input: string | Uint8Array): Uint8Array {
  return typeof input === 'string' ? enc.encode(input) : input;
}

function done(bytes: Uint8Array, warnings: string[] = []): DecodeResult {
  return { ok: true, bytes, text: utf8OrNull(bytes), warnings };
}

// ---------- encode ----------

export function encode(codec: Codec, input: string | Uint8Array): string {
  const bytes = toBytes(input);
  switch (codec) {
    case 'base64':
      return bytesToBase64(bytes);
    case 'base64url':
      return bytesToBase64(bytes).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
    case 'url':
    case 'url-form':
      return percentEncode(bytes, codec === 'url-form');
    case 'hex':
      return bytesToHex(bytes);
  }
}

export function bytesToBase64(bytes: Uint8Array): string {
  let bin = '';
  for (let i = 0; i < bytes.length; i += 0x8000) {
    bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(bin);
}

export function bytesToHex(bytes: Uint8Array): string {
  let s = '';
  for (const b of bytes) s += b.toString(16).padStart(2, '0');
  return s;
}

// encodeURIComponent's unreserved set (RFC 3986 plus !'()*), on bytes so
// binary input works too. Form mode writes a space as '+'.
const UNRESERVED = /[A-Za-z0-9\-_.!~*'()]/;

function percentEncode(bytes: Uint8Array, form: boolean): string {
  let s = '';
  for (const b of bytes) {
    const c = String.fromCharCode(b);
    if (b < 0x80 && UNRESERVED.test(c)) s += c;
    else if (form && b === 0x20) s += '+';
    else s += '%' + b.toString(16).toUpperCase().padStart(2, '0');
  }
  return s;
}

// ---------- decode ----------

export function decode(codec: Codec, input: string): DecodeResult {
  switch (codec) {
    case 'base64':
    case 'base64url':
      return decodeBase64(input);
    case 'url':
    case 'url-form':
      return decodePercent(input, codec === 'url-form');
    case 'hex':
      return decodeHex(input);
  }
}

const B64 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
const B64_VALUE = (() => {
  const m = new Map<string, number>();
  [...B64].forEach((c, i) => m.set(c, i));
  m.set('-', 62);
  m.set('_', 63);
  return m;
})();

// Both alphabets, any whitespace, padding optional (and only at the end), a
// data: URL prefix stripped.
export function decodeBase64(input: string): DecodeResult {
  let start = 0;
  const data = /^\s*data:[^,]*;base64,/i.exec(input);
  if (data) start = data[0].length;
  const vals: number[] = [];
  let padAt = -1;
  for (let i = start; i < input.length; i++) {
    const c = input[i];
    if (/\s/.test(c)) continue;
    if (c === '=') {
      if (padAt < 0) padAt = i;
      continue;
    }
    const v = B64_VALUE.get(c);
    if (v === undefined || padAt >= 0) {
      return { ok: false, error: t('toolbox.codec.err.base64-char', { char: JSON.stringify(c), pos: i }), pos: i };
    }
    vals.push(v);
  }
  if (vals.length % 4 === 1) {
    return { ok: false, error: t('toolbox.codec.err.base64-length') };
  }
  const out = new Uint8Array(Math.floor((vals.length * 3) / 4));
  let o = 0;
  for (let i = 0; i < vals.length; i += 4) {
    const n =
      (vals[i] << 18) | ((vals[i + 1] ?? 0) << 12) | ((vals[i + 2] ?? 0) << 6) | (vals[i + 3] ?? 0);
    out[o++] = (n >> 16) & 0xff;
    if (i + 2 < vals.length) out[o++] = (n >> 8) & 0xff;
    if (i + 3 < vals.length) out[o++] = n & 0xff;
  }
  return done(out);
}

// Hex digits, with 0x / \x prefixes and whitespace, ':', '-', ',' between
// bytes ignored.
export function decodeHex(input: string): DecodeResult {
  const digits: number[] = [];
  let firstAt = -1;
  for (let i = 0; i < input.length; i++) {
    const c = input[i];
    if (/[\s:,-]/.test(c)) continue;
    if ((c === '0' && /[xX]/.test(input[i + 1] ?? '')) || (c === '\\' && /[xX]/.test(input[i + 1] ?? ''))) {
      // A prefix only at the start of a byte: "0x48", "\x48".
      if (digits.length % 2 === 0 && /[0-9a-fA-F]/.test(input[i + 2] ?? '')) {
        i++;
        continue;
      }
    }
    const v = parseInt(c, 16);
    if (Number.isNaN(v)) return { ok: false, error: t('toolbox.codec.err.hex-char', { char: JSON.stringify(c), pos: i }), pos: i };
    if (firstAt < 0) firstAt = i;
    digits.push(v);
  }
  if (digits.length % 2) return { ok: false, error: t('toolbox.codec.err.hex-odd') };
  const out = new Uint8Array(digits.length / 2);
  for (let i = 0; i < out.length; i++) out[i] = (digits[2 * i] << 4) | digits[2 * i + 1];
  return done(out);
}

// %XX sequences become bytes; everything else is taken as UTF-8 text. A '%'
// that is not followed by two hex digits is kept as it is, with a warning.
// Form mode also turns '+' into a space.
export function decodePercent(input: string, form: boolean): DecodeResult {
  const out: number[] = [];
  const warnings: string[] = [];
  let i = 0;
  while (i < input.length) {
    const c = input[i];
    if (c === '%') {
      const h = input.slice(i + 1, i + 3);
      if (/^[0-9a-fA-F]{2}$/.test(h)) {
        out.push(parseInt(h, 16));
        i += 3;
        continue;
      }
      if (!warnings.length) warnings.push(t('toolbox.codec.warn.stray-percent', { pos: i }));
    }
    if (form && c === '+') {
      out.push(0x20);
      i++;
      continue;
    }
    const cp = input.codePointAt(i)!;
    const ch = String.fromCodePoint(cp);
    out.push(...enc.encode(ch));
    i += ch.length;
  }
  const bytes = Uint8Array.from(out);
  const r = done(bytes, warnings);
  if (r.ok && r.text === null) r.warnings.push(t('toolbox.codec.warn.not-utf8'));
  return r;
}

// ---------- detection ----------

export type GuessWhy = 'percent' | 'hex-sep' | 'hex-only' | 'b64url-alphabet' | 'b64-alphabet' | 'b64-chars';

export interface Guess {
  codec: Codec;
  score: number;
  reason: string; // why, as display text
  why: GuessWhy;
}

const WHY_TEXT: Record<GuessWhy, Key> = {
  percent: 'toolbox.codec.why.percent',
  'hex-sep': 'toolbox.codec.why.hex-sep',
  'hex-only': 'toolbox.codec.why.hex-only',
  'b64url-alphabet': 'toolbox.codec.why.b64url-alphabet',
  'b64-alphabet': 'toolbox.codec.why.b64-alphabet',
  'b64-chars': 'toolbox.codec.why.b64-chars',
};

// Printable share of a decoded text (tabs / newlines count as printable).
function printable(text: string): number {
  if (!text.length) return 0;
  let n = 0;
  for (const ch of text) {
    const c = ch.codePointAt(0)!;
    if (c === 9 || c === 10 || c === 13 || (c >= 32 && c !== 127 && !(c >= 0x80 && c < 0xa0) && c !== 0xfffd)) n++;
  }
  return n / [...text].length;
}

// The codecs the input most likely is, best first; empty when nothing fits
// (plain text). A suggestion for the decode tab, never applied silently.
export function detect(input: string): Guess[] {
  const s = input.trim();
  if (s.length < 2) return [];
  const out: Guess[] = [];
  const add = (codec: Codec, score: number, why: GuessWhy) => out.push({ codec, score, reason: t(WHY_TEXT[why]), why });

  if (/%[0-9a-fA-F]{2}/.test(s)) {
    const form = /\+/.test(s) && !/\s/.test(s);
    add(form ? 'url-form' : 'url', 10, 'percent');
  }

  const compact = s.replace(/\s+/g, '');
  const hexish = /^((0x|\\x)?[0-9a-fA-F]{2}[\s:,-]?)+$/.test(s);
  if (hexish && compact.replace(/0x|\\x|[:,-]/gi, '').length % 2 === 0) {
    const r = decodeHex(s);
    if (r.ok) {
      const sep = /0x|\\x|[\s:,-]/i.test(s);
      const text = r.text !== null && printable(r.text) > 0.95;
      add('hex', sep ? 8 : text ? 6 : 3, sep ? 'hex-sep' : 'hex-only');
    }
  }

  if (/^(data:[^,]*;base64,)?[A-Za-z0-9+/_\-\s]+=*$/.test(s) && compact.length >= 4) {
    const r = decodeBase64(s);
    if (r.ok) {
      const urlAlpha = /[-_]/.test(compact);
      const stdAlpha = /[+/]/.test(compact);
      const text = r.text !== null ? printable(r.text) : 0;
      let score = text > 0.95 ? 7 : r.text !== null ? 3 : compact.length >= 16 ? 2 : 0;
      if (/^eyJ/.test(compact)) score += 2; // base64 of '{"'
      if (/=$/.test(compact) || /^data:/.test(s)) score += 1;
      if (score > 0) {
        if (urlAlpha && !stdAlpha) add('base64url', score + 1, 'b64url-alphabet');
        else if (stdAlpha && !urlAlpha) add('base64', score + 1, 'b64-alphabet');
        else if (!urlAlpha && !stdAlpha) add(/=$/.test(compact) ? 'base64' : 'base64url', score, 'b64-chars');
      }
    }
  }
  return out.sort((a, b) => b.score - a.score);
}

export function looksLikeBase64(s: string): boolean {
  return detect(s).some((g) => (g.codec === 'base64' || g.codec === 'base64url') && g.score >= 7);
}

// A decoded text that is a query string ("q=caf%C3%A9&tag=a%26b" or
// "a=1&b=2"): its parameters, each decoded on its own (so an encoded "&"
// stays inside its value). null when the text isn't one.
export function parseQueryString(text: string): [string, string][] | null {
  const t = text.trim().replace(/^\?/, '');
  if (!t || /\s/.test(t) || !/^[^=&]+=[^&]*(&[^=&]+=[^&]*)*$/.test(t)) return null;
  if (!t.includes('&') && !/%[0-9a-fA-F]{2}|\+/.test(t)) return null; // a lone "a=b" is not worth a table
  try {
    return [...new URLSearchParams(t)];
  } catch {
    return null;
  }
}
