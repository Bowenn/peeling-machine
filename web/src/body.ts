import type { HeaderPair } from './types';
import type { Key } from './i18n';

// Go marshals []byte as base64.
export function base64ToBytes(b64: string | undefined): Uint8Array {
  if (!b64) return new Uint8Array(0);
  try {
    const bin = atob(b64);
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    return bytes;
  } catch {
    return new TextEncoder().encode(b64);
  }
}

// Strict UTF-8 decode; null when the bytes are not valid UTF-8 text.
export function utf8OrNull(bytes: Uint8Array): string | null {
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes);
  } catch {
    return null;
  }
}

// Lenient decode (replacement characters) for viewing binary-ish text.
export function utf8Lenient(bytes: Uint8Array): string {
  return new TextDecoder('utf-8').decode(bytes);
}

// A body captured mid-stream or cut by BodyCap may end inside a multi-byte
// UTF-8 sequence; strict decoding would then call the whole body binary.
// Retry without the last 1–3 bytes before giving up.
export function utf8Tolerant(bytes: Uint8Array): string | null {
  for (let cut = 0; cut <= Math.min(3, bytes.length); cut++) {
    const t = utf8OrNull(cut ? bytes.subarray(0, bytes.length - cut) : bytes);
    if (t !== null) return t;
  }
  return null;
}

export function hexDump(bytes: Uint8Array, maxBytes = 64 * 1024): string {
  const rows: string[] = [];
  const max = Math.min(bytes.length, maxBytes);
  for (let i = 0; i < max; i += 16) {
    const chunk = bytes.subarray(i, Math.min(i + 16, max));
    const hex = [...chunk].map((b) => b.toString(16).padStart(2, '0')).join(' ');
    const ascii = [...chunk].map((b) => (b >= 32 && b < 127 ? String.fromCharCode(b) : '.')).join('');
    rows.push(`${i.toString(16).padStart(8, '0')}  ${hex.padEnd(48, ' ')}  ${ascii}`);
  }
  if (bytes.length > max) rows.push(`… (${bytes.length - max} more bytes)`);
  return rows.join('\n');
}

export function findHeader(headers: HeaderPair[] | undefined, name: string): string | undefined {
  if (!headers) return undefined;
  const n = name.toLowerCase();
  for (const [k, v] of headers) if (k.toLowerCase() === n) return v;
  return undefined;
}

// "Application/JSON; charset=utf-8" → "application/json"
export function mediaType(contentType: string | undefined): string {
  return (contentType ?? '').split(';')[0].trim().toLowerCase();
}

export type ViewerKind = 'json' | 'events' | 'media' | 'text' | 'hex';

// Catalog keys of the viewer switch's labels (shown through t()).
export const VIEWER_LABELS: Record<ViewerKind, Key> = {
  json: 'body.viewer.json',
  events: 'body.viewer.events',
  media: 'body.viewer.media',
  text: 'body.viewer.text',
  hex: 'body.viewer.hex',
};

const NDJSON_TYPES = new Set([
  'application/x-ndjson',
  'application/ndjson',
  'application/jsonl',
  'application/x-jsonlines',
  'application/json-seq',
  'application/stream+json',
]);

export type StreamFormat = 'sse' | 'ndjson';

export function streamFormat(mt: string): StreamFormat | null {
  if (mt === 'text/event-stream') return 'sse';
  if (NDJSON_TYPES.has(mt)) return 'ndjson';
  return null;
}

export type MediaKind = 'image' | 'audio' | 'video';

export function mediaKind(mt: string, bytes: Uint8Array): MediaKind | null {
  if (mt.startsWith('image/')) return 'image';
  if (mt.startsWith('audio/')) return 'audio';
  if (mt.startsWith('video/')) return 'video';
  return sniffImage(bytes) ? 'image' : null;
}

// Magic numbers for formats browsers render, for bodies served with a
// missing or generic content type.
function sniffImage(b: Uint8Array): string | null {
  const at = (sig: number[], off = 0) => sig.every((v, i) => b[off + i] === v);
  if (at([0x89, 0x50, 0x4e, 0x47])) return 'image/png';
  if (at([0xff, 0xd8, 0xff])) return 'image/jpeg';
  if (at([0x47, 0x49, 0x46, 0x38])) return 'image/gif';
  if (at([0x52, 0x49, 0x46, 0x46]) && at([0x57, 0x45, 0x42, 0x50], 8)) return 'image/webp';
  if (at([0x00, 0x00, 0x01, 0x00])) return 'image/x-icon';
  return null;
}

export function sniffedImageType(b: Uint8Array): string | null {
  return sniffImage(b);
}

export function looksLikeJSON(text: string): boolean {
  const t = text.trimStart();
  if (!(t.startsWith('{') || t.startsWith('['))) return false;
  try {
    JSON.parse(text);
    return true;
  } catch {
    return false;
  }
}

// The viewer a body opens in before any manual override.
export function detectViewer(contentType: string | undefined, bytes: Uint8Array, text: string | null): ViewerKind {
  const mt = mediaType(contentType);
  if (streamFormat(mt)) return 'events';
  if (mediaKind(mt, bytes)) return 'media';
  if (text !== null) {
    if (mt.includes('json') || looksLikeJSON(text)) return 'json';
    return 'text';
  }
  return 'hex';
}

export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
  return `${(n / 1024 / 1024).toFixed(2)} MiB`;
}

// True when a Content-Encoding value names a coding other than identity.
export function hasContentCoding(v: string | undefined): boolean {
  return (v ?? '')
    .split(',')
    .map((c) => c.trim().toLowerCase())
    .some((c) => c !== '' && c !== 'identity');
}

// Whole-body decode used by the replay editor: UTF-8 text, or a hex preview
// flagged isBinary when the bytes are not valid UTF-8.
export function decodeBody(b64: string | undefined): {
  text: string;
  isBinary: boolean;
  byteLength: number;
} {
  const bytes = base64ToBytes(b64);
  const text = utf8OrNull(bytes);
  if (text === null) return { text: hexDump(bytes, 2048), isBinary: true, byteLength: bytes.length };
  return { text, isBinary: false, byteLength: bytes.length };
}
