import type { StreamFormat } from '../../body';

// One parsed event (SSE) or line (NDJSON) of a captured stream body.
export interface StreamEntry {
  index: number; // position among all entries (unique key)
  seq: number; // number among events/lines, comments excluded
  kind: 'event' | 'comment' | 'line';
  event?: string; // SSE event name; absent means the default "message"
  id?: string;
  retry?: string;
  data: string;
  endOffset: number; // byte offset just past this entry in the body
  complete: boolean; // false for a trailing entry still being received
}

const dec = new TextDecoder('utf-8');

// Splits bytes into lines (\n, \r\n or \r), keeping each line's end offset
// so arrival times can be looked up in resp_timing (which counts bytes).
function* lines(bytes: Uint8Array): Generator<{ text: string; end: number; terminated: boolean }> {
  let start = 0;
  for (let i = 0; i < bytes.length; i++) {
    const b = bytes[i];
    if (b !== 0x0a && b !== 0x0d) continue;
    const text = dec.decode(bytes.subarray(start, i));
    if (b === 0x0d && bytes[i + 1] === 0x0a) i++;
    yield { text, end: i + 1, terminated: true };
    start = i + 1;
  }
  if (start < bytes.length) {
    yield { text: dec.decode(bytes.subarray(start)), end: bytes.length, terminated: false };
  }
}

// Server-sent events per the WHATWG parsing rules: fields accumulate until a
// blank line dispatches the event; lines starting with ':' are comments.
export function parseSSE(bytes: Uint8Array): StreamEntry[] {
  const out: StreamEntry[] = [];
  let cur: { event?: string; id?: string; retry?: string; data?: string[] } = {};
  let has = false;
  let seq = 0;
  const push = (end: number, complete: boolean) => {
    out.push({
      index: out.length,
      seq: seq++,
      kind: 'event',
      event: cur.event,
      id: cur.id,
      retry: cur.retry,
      data: (cur.data ?? []).join('\n'),
      endOffset: end,
      complete,
    });
    cur = {};
    has = false;
  };
  for (const { text, end, terminated } of lines(bytes)) {
    if (text === '') {
      if (has) push(end, true);
      continue;
    }
    if (text.startsWith(':')) {
      if (terminated) {
        out.push({ index: out.length, seq: -1, kind: 'comment', data: text.slice(1).trimStart(), endOffset: end, complete: true });
      }
      continue;
    }
    const colon = text.indexOf(':');
    const field = colon < 0 ? text : text.slice(0, colon);
    let value = colon < 0 ? '' : text.slice(colon + 1);
    if (value.startsWith(' ')) value = value.slice(1);
    has = true;
    switch (field) {
      case 'data':
        (cur.data ??= []).push(value);
        break;
      case 'event':
        cur.event = value;
        break;
      case 'id':
        cur.id = value;
        break;
      case 'retry':
        cur.retry = value;
        break;
    }
  }
  if (has) push(bytes.length, false);
  return out;
}

// Newline-delimited JSON: one value per non-empty line.
export function parseNDJSON(bytes: Uint8Array): StreamEntry[] {
  const out: StreamEntry[] = [];
  for (const { text, end, terminated } of lines(bytes)) {
    // RFC 7464 json-seq prefixes records with RS (0x1e).
    const t = text.replace(/^\u001e/, '');
    if (t.trim() === '') continue;
    out.push({ index: out.length, seq: out.length, kind: 'line', data: t, endOffset: end, complete: terminated });
  }
  return out;
}

export function parseStream(format: StreamFormat, bytes: Uint8Array): StreamEntry[] {
  return format === 'sse' ? parseSSE(bytes) : parseNDJSON(bytes);
}

// ms after started_at at which the bytes up to endOffset had all arrived:
// the first timing mark that covers the offset.
export function arrivalMs(timing: [number, number][] | undefined, endOffset: number): number | undefined {
  if (!timing || timing.length === 0) return undefined;
  let lo = 0;
  let hi = timing.length - 1;
  if (timing[hi][0] < endOffset) return undefined;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (timing[mid][0] >= endOffset) hi = mid;
    else lo = mid + 1;
  }
  return timing[lo][1];
}
