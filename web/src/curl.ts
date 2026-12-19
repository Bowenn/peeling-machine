// "Copy as cURL": a captured request as a shell command that sends it
// again. Pure, so it is unit-tested (curl.test.ts) down to how bash and zsh
// read the quoting.
//
// - Arguments are single-quoted; a value with a newline, CR or tab uses
//   $'…' (bash, zsh, ksh; Chrome's "copy as cURL" does the same) so the
//   command stays on one line per argument and pastes safely.
// - Hop-by-hop headers (RFC 9110 §7.6.1, plus any named in Connection) are
//   left out, and so are Content-Length (curl computes it) and Host (it is
//   in the URL).
// - A text body goes in --data-raw '…': like --data-binary it keeps the
//   bytes as they are, but curl never reads it as a file name, so a body
//   that starts with @ (say "@/etc/passwd") is sent as text instead of the
//   contents of a local file. A binary body is piped in: printf '<octal escapes>' | curl … --data-binary @-.
//   Past MAX_INLINE_BINARY bytes the command reads body.bin instead, and
//   says so in a note.
import type { Exchange, HeaderPair } from './types';
import { base64ToBytes } from './body';

export const HOP_BY_HOP = [
  'connection',
  'proxy-connection',
  'keep-alive',
  'proxy-authenticate',
  'proxy-authorization',
  'te',
  'trailer',
  'transfer-encoding',
  'upgrade',
];

/** Binary bodies larger than this are not inlined (printf escapes are ~4 bytes per byte). */
export const MAX_INLINE_BINARY = 64 * 1024;

export interface CurlCommand {
  command: string;
  notes: string[];
}

// Characters that never need quoting in a POSIX shell word.
const SAFE = /^[A-Za-z0-9_\-.,:/@%+=]+$/;
// Control characters that $'…' must escape (a text body has no others).
const NEEDS_ANSI = /[\n\r\t\f\v]/;

/** Quotes s as one shell word. */
export function shellQuote(s: string): string {
  if (s === '') return "''";
  if (SAFE.test(s)) return s;
  if (NEEDS_ANSI.test(s)) {
    const body = s.replace(/[\\'\n\r\t\f\v]/g, (c) => {
      switch (c) {
        case '\\':
          return '\\\\';
        case "'":
          return "\\'";
        case '\n':
          return '\\n';
        case '\r':
          return '\\r';
        case '\t':
          return '\\t';
        case '\f':
          return '\\f';
        default:
          return '\\v';
      }
    });
    return `$'${body}'`;
  }
  return `'${s.replace(/'/g, `'\\''`)}'`;
}

/**
 * Text: valid UTF-8 without NUL or control characters other than tab, LF,
 * CR, FF, VT (those are escaped by shellQuote). Anything else is piped in
 * as bytes.
 */
export function bodyText(bytes: Uint8Array): string | null {
  let text: string;
  try {
    text = new TextDecoder('utf-8', { fatal: true }).decode(bytes);
  } catch {
    return null;
  }
  // eslint-disable-next-line no-control-regex
  if (/[\x00-\x08\x0e-\x1f\x7f]/.test(text)) return null;
  return text;
}

/** A printf format string that writes exactly bytes. */
export function printfFormat(bytes: Uint8Array): string {
  let out = '';
  for (const b of bytes) {
    if (b === 0x25) out += '%%';
    else if (b >= 0x20 && b < 0x7f && b !== 0x5c && b !== 0x27) out += String.fromCharCode(b);
    else out += '\\' + b.toString(8).padStart(3, '0');
  }
  return `'${out}'`;
}

function headerList(headers: HeaderPair[]): HeaderPair[] {
  const skip = new Set([...HOP_BY_HOP, 'content-length', 'host']);
  for (const [name, value] of headers) {
    if (name.toLowerCase() === 'connection') {
      for (const tok of value.split(',')) skip.add(tok.trim().toLowerCase());
    }
  }
  return headers.filter(([name]) => !skip.has(name.toLowerCase()));
}

function has(headers: HeaderPair[], name: string): boolean {
  return headers.some(([n]) => n.toLowerCase() === name);
}

/** Builds the command for ex. ex must carry req_body when the request had one. */
export function toCurl(
  ex: Pick<Exchange, 'method' | 'scheme' | 'host' | 'path' | 'req_headers' | 'req_body' | 'req_truncated'>,
): CurlCommand {
  const notes: string[] = [];
  const url = `${ex.scheme || 'http'}://${ex.host}${ex.path}`;
  const opts: string[] = []; // one option (and its value) per line
  const headers = headerList(ex.req_headers ?? []);
  const body = base64ToBytes(ex.req_body);
  const hasBody = body.length > 0;
  const method = ex.method.toUpperCase();

  if (method === 'HEAD') opts.push('--head');
  else if (hasBody ? method !== 'POST' : method !== 'GET') opts.push(`-X ${shellQuote(method)}`);

  if (/[[\]{}]/.test(url)) opts.push('--globoff'); // curl would read them as URL globs
  if (/\/\.\.?(\/|$|\?)/.test(ex.path)) opts.push('--path-as-is'); // keep /./ and /../ as sent

  for (const [name, value] of headers) {
    // "Name:" would make curl drop the header; "Name;" sends it empty.
    opts.push(`-H ${shellQuote(value === '' ? `${name};` : `${name}: ${value}`)}`);
  }
  // curl adds these when they are missing; the captured request had none.
  if (!has(headers, 'user-agent')) opts.push(`-H ${shellQuote('User-Agent:')}`);
  if (!has(headers, 'accept')) opts.push(`-H ${shellQuote('Accept:')}`);
  const ae = headers.find(([n]) => n.toLowerCase() === 'accept-encoding')?.[1] ?? '';
  if (/\b(gzip|deflate|br|zstd)\b/i.test(ae)) opts.push('--compressed'); // show the response decoded

  let prefix = '';
  if (hasBody) {
    const text = bodyText(body);
    if (text !== null) {
      opts.push(`--data-raw ${shellQuote(text)}`); // never --data-binary: '@…' would read a file
    } else if (body.length <= MAX_INLINE_BINARY) {
      prefix = `printf ${printfFormat(body)} | `;
      opts.push('--data-binary @-');
      notes.push(`The ${body.length}-byte binary body is piped in with printf.`);
    } else {
      opts.push('--data-binary @body.bin');
      notes.push(
        `The ${body.length}-byte binary body is too large to inline: save it as body.bin first (e.g. from the HAR export).`,
      );
    }
  }
  if (ex.req_truncated) {
    notes.push(`Only the first ${body.length} bytes of the request body were captured; the command sends just those.`);
  }
  return { command: prefix + [`curl ${shellQuote(url)}`, ...opts].join(' \\\n  '), notes };
}
