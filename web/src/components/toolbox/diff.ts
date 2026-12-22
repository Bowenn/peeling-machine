// Diff of two exchanges for the toolbox (B4): request line, query
// parameters, headers and bodies. Bodies are compared as text lines (JSON
// pretty-printed first, keys optionally sorted), with word highlights inside
// changed lines; binary or oversized bodies get a size / equality check
// only. Pure: the caller fetches the exchanges (with bodies) first.
import { base64ToBytes, findHeader, utf8Tolerant } from '../../body';
import { t, type Key } from '../../i18n';
import type { DecodedExchange, Exchange, HeaderPair } from '../../types';

// ---------- generic sequence diff ----------

export type Op = 'same' | 'add' | 'del';

export interface Edit<T> {
  op: Op;
  a?: number; // index in a (same / del)
  b?: number; // index in b (same / add)
  value: T;
}

// Myers' O(ND) diff over the middle part (common prefix / suffix trimmed
// first). Past maxEdits differences it gives up on alignment and reports the
// middle as one removed block followed by one added block, and sets
// info.aligned to false.
export function diffSeq<T>(
  a: T[],
  b: T[],
  eq: (x: T, y: T) => boolean = Object.is,
  maxEdits = 4000,
  info?: { aligned: boolean },
): Edit<T>[] {
  let pre = 0;
  while (pre < a.length && pre < b.length && eq(a[pre], b[pre])) pre++;
  let suf = 0;
  while (suf < a.length - pre && suf < b.length - pre && eq(a[a.length - 1 - suf], b[b.length - 1 - suf])) suf++;

  const out: Edit<T>[] = [];
  for (let i = 0; i < pre; i++) out.push({ op: 'same', a: i, b: i, value: a[i] });
  const mid = myers(a.slice(pre, a.length - suf), b.slice(pre, b.length - suf), eq, maxEdits, info);
  for (const e of mid) {
    out.push({
      op: e.op,
      a: e.a === undefined ? undefined : e.a + pre,
      b: e.b === undefined ? undefined : e.b + pre,
      value: e.value,
    });
  }
  for (let i = suf; i > 0; i--) out.push({ op: 'same', a: a.length - i, b: b.length - i, value: a[a.length - i] });
  return out;
}

function myers<T>(a: T[], b: T[], eq: (x: T, y: T) => boolean, maxEdits: number, info?: { aligned: boolean }): Edit<T>[] {
  const n = a.length;
  const m = b.length;
  const block = (): Edit<T>[] => [
    ...a.map((value, i): Edit<T> => ({ op: 'del', a: i, value })),
    ...b.map((value, j): Edit<T> => ({ op: 'add', b: j, value })),
  ];
  if (!n || !m) return block();
  const max = Math.min(n + m, maxEdits);
  const off = max + 1;
  const v = new Int32Array(2 * max + 3);
  const trace: Int32Array[] = [];
  let found = -1;
  for (let d = 0; d <= max && found < 0; d++) {
    trace.push(v.slice());
    for (let k = -d; k <= d; k += 2) {
      let x = k === -d || (k !== d && v[off + k - 1] < v[off + k + 1]) ? v[off + k + 1] : v[off + k - 1] + 1;
      let y = x - k;
      while (x < n && y < m && eq(a[x], b[y])) {
        x++;
        y++;
      }
      v[off + k] = x;
      if (x >= n && y >= m) {
        found = d;
        break;
      }
    }
  }
  if (found < 0) {
    if (info) info.aligned = false;
    return block();
  }

  // Walk the trace back from (n, m).
  const rev: Edit<T>[] = [];
  let x = n;
  let y = m;
  for (let d = found; d > 0; d--) {
    const vd = trace[d];
    const k = x - y;
    const prevK = k === -d || (k !== d && vd[off + k - 1] < vd[off + k + 1]) ? k + 1 : k - 1;
    const px = vd[off + prevK];
    const py = px - prevK;
    while (x > px && y > py) {
      x--;
      y--;
      rev.push({ op: 'same', a: x, b: y, value: a[x] });
    }
    if (x === px) rev.push({ op: 'add', b: --y, value: b[y] });
    else rev.push({ op: 'del', a: --x, value: a[x] });
  }
  while (x > 0 && y > 0) {
    x--;
    y--;
    rev.push({ op: 'same', a: x, b: y, value: a[x] });
  }
  return rev.reverse();
}

// ---------- text ----------

export interface Segment {
  op: Op;
  text: string;
}

export interface DiffLine {
  op: Op;
  a?: number; // 1-based line number in A
  b?: number; // 1-based line number in B
  text: string;
  // For a changed line (a del paired with an add): its words, with what
  // changed marked. Absent for long lines and unpaired ones.
  segments?: Segment[];
}

export interface TextDiff {
  lines: DiffLine[];
  added: number;
  removed: number;
  aligned: boolean; // false: too many changes, shown as one block
}

const MAX_WORD_DIFF_LINE = 2000; // chars; longer lines get no word highlights

function splitLines(s: string): string[] {
  if (s === '') return [];
  const lines = s.split(/\r?\n/);
  if (lines[lines.length - 1] === '') lines.pop();
  return lines;
}

function tokens(s: string): string[] {
  return s.match(/\w+|\s+|[^\w\s]/gu) ?? [];
}

export function wordSegments(a: string, b: string): { a: Segment[]; b: Segment[] } {
  const edits = diffSeq(tokens(a), tokens(b), Object.is, 500);
  const sa: Segment[] = [];
  const sb: Segment[] = [];
  const push = (list: Segment[], op: Op, text: string) => {
    const last = list[list.length - 1];
    if (last && last.op === op) last.text += text;
    else list.push({ op, text });
  };
  for (const e of edits) {
    if (e.op !== 'add') push(sa, e.op, e.value);
    if (e.op !== 'del') push(sb, e.op, e.value);
  }
  return { a: sa, b: sb };
}

export function diffText(a: string, b: string, maxEdits = 4000): TextDiff {
  const la = splitLines(a);
  const lb = splitLines(b);
  const info = { aligned: true };
  const edits = diffSeq(la, lb, Object.is, maxEdits, info);
  const aligned = info.aligned;
  const lines: DiffLine[] = edits.map((e) => ({
    op: e.op,
    a: e.a === undefined ? undefined : e.a + 1,
    b: e.b === undefined ? undefined : e.b + 1,
    text: e.value,
  }));
  // Pair each run of removed lines with the run of added lines right after
  // it, line by line, for word highlights.
  if (aligned) {
    for (let i = 0; i < lines.length; ) {
      if (lines[i].op !== 'del') {
        i++;
        continue;
      }
      let j = i;
      while (j < lines.length && lines[j].op === 'del') j++;
      let k = j;
      while (k < lines.length && lines[k].op === 'add') k++;
      const pairs = Math.min(j - i, k - j);
      for (let p = 0; p < pairs; p++) {
        const d = lines[i + p];
        const ad = lines[j + p];
        if (d.text.length > MAX_WORD_DIFF_LINE || ad.text.length > MAX_WORD_DIFF_LINE) continue;
        const w = wordSegments(d.text, ad.text);
        d.segments = w.a;
        ad.segments = w.b;
      }
      i = k;
    }
  }
  return {
    lines,
    added: lines.filter((l) => l.op === 'add').length,
    removed: lines.filter((l) => l.op === 'del').length,
    aligned,
  };
}

// ---------- JSON ----------

export function sortKeysDeep(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(sortKeysDeep);
  if (v && typeof v === 'object') {
    const out: Record<string, unknown> = {};
    for (const k of Object.keys(v as object).sort()) out[k] = sortKeysDeep((v as Record<string, unknown>)[k]);
    return out;
  }
  return v;
}

function prettyJson(text: string, sortKeys: boolean): string | null {
  const t = text.trim();
  if (!t || !(t.startsWith('{') || t.startsWith('['))) return null;
  try {
    const v = JSON.parse(t);
    return JSON.stringify(sortKeys ? sortKeysDeep(v) : v, null, 2);
  } catch {
    return null;
  }
}

// ---------- bodies ----------

export const MAX_DIFF_BYTES = 256 * 1024; // per side

export interface BodySide {
  bytes: Uint8Array;
  truncated?: boolean; // the capture is cut (the real body was longer)
  contentType?: string;
  encoding?: string; // Content-Encoding that was undone for display
  missing?: boolean; // not loaded (bodies_omitted, or the decode failed)
}

export type BodyDiff =
  | { kind: 'empty' } // both empty
  | { kind: 'unavailable'; side: 'a' | 'b' | 'both' } // bodies not loaded
  | { kind: 'binary'; sizeA: number; sizeB: number; equal: boolean; truncatedA?: boolean; truncatedB?: boolean }
  | { kind: 'too-large'; sizeA: number; sizeB: number; equal: boolean; truncatedA?: boolean; truncatedB?: boolean }
  | {
      kind: 'text';
      json: boolean; // both sides were JSON, pretty-printed
      equal: boolean; // byte-identical (a JSON diff can show no lines and still not be)
      sizeA: number;
      sizeB: number;
      truncatedA?: boolean;
      truncatedB?: boolean;
      diff: TextDiff;
    };

function bytesEqual(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

export function diffBodies(a: BodySide, b: BodySide, opts: { sortKeys?: boolean; maxBytes?: number } = {}): BodyDiff {
  if (a.missing || b.missing) return { kind: 'unavailable', side: a.missing && b.missing ? 'both' : a.missing ? 'a' : 'b' };
  const sizeA = a.bytes.length;
  const sizeB = b.bytes.length;
  if (!sizeA && !sizeB) return { kind: 'empty' };
  const equal = bytesEqual(a.bytes, b.bytes);
  const trunc = { truncatedA: a.truncated || undefined, truncatedB: b.truncated || undefined };
  const max = opts.maxBytes ?? MAX_DIFF_BYTES;
  if (sizeA > max || sizeB > max) return { kind: 'too-large', sizeA, sizeB, equal, ...trunc };
  const ta = sizeA ? utf8Tolerant(a.bytes) : '';
  const tb = sizeB ? utf8Tolerant(b.bytes) : '';
  if (ta === null || tb === null) return { kind: 'binary', sizeA, sizeB, equal, ...trunc };
  const ja = prettyJson(ta, !!opts.sortKeys);
  const jb = prettyJson(tb, !!opts.sortKeys);
  const json = ja !== null && jb !== null;
  return {
    kind: 'text',
    json,
    equal,
    sizeA,
    sizeB,
    ...trunc,
    diff: diffText(json ? ja : ta, json ? jb : tb),
  };
}

// The body of one side of an exchange, preferring the decoded copy
// (Content-Encoding undone by the server) when asked and present.
export function bodySide(ex: Exchange | DecodedExchange, which: 'req' | 'resp', decoded: boolean): BodySide {
  const headers = which === 'req' ? ex.req_headers : ex.resp_headers;
  const contentType = findHeader(headers, 'content-type');
  const dec = decoded ? (ex as DecodedExchange)[which === 'req' ? 'req_decoded' : 'resp_decoded'] : undefined;
  if (dec && !dec.error && dec.encoding && dec.encoding !== 'identity') {
    return { bytes: base64ToBytes(dec.body), truncated: dec.truncated, contentType, encoding: dec.encoding };
  }
  if (ex.bodies_omitted) {
    const size = which === 'req' ? ex.req_size : ex.resp_size;
    return { bytes: new Uint8Array(0), missing: !!size, contentType };
  }
  const body = which === 'req' ? ex.req_body : ex.resp_body;
  const truncated = which === 'req' ? ex.req_truncated : ex.resp_truncated;
  return { bytes: base64ToBytes(body), truncated, contentType };
}

// ---------- headers ----------

// Headers that differ on every response and say nothing about behaviour.
// They are still listed, marked ignored, so nothing is hidden for good.
// ETag is deliberately not here: it changes when the representation does,
// which is usually the point of a diff.
export const VOLATILE_HEADERS = [
  'date',
  'age',
  'expires',
  'x-request-id',
  'x-correlation-id',
  'traceparent',
  'tracestate',
  'x-amzn-trace-id',
  'cf-ray',
  'server-timing',
  'x-runtime',
  'x-response-time',
];

export type ChangeKind = 'same' | 'changed' | 'added' | 'removed';

export interface HeaderDiff {
  name: string; // as A spells it (B's spelling when only in B)
  kind: ChangeKind;
  a: string[];
  b: string[];
  ignored?: boolean; // a volatile header (still compared)
}

function group(headers: HeaderPair[] | undefined): Map<string, { name: string; values: string[] }> {
  const m = new Map<string, { name: string; values: string[] }>();
  for (const [k, v] of headers ?? []) {
    const key = k.toLowerCase();
    const g = m.get(key);
    if (g) g.values.push(v);
    else m.set(key, { name: k, values: [v] });
  }
  return m;
}

// Names compared case-insensitively; repeated headers compared as ordered
// lists. Order: A's header order, then headers only in B.
export function diffHeaders(a: HeaderPair[] | undefined, b: HeaderPair[] | undefined, ignore: string[] = VOLATILE_HEADERS): HeaderDiff[] {
  const ga = group(a);
  const gb = group(b);
  const ign = new Set(ignore.map((s) => s.toLowerCase()));
  const out: HeaderDiff[] = [];
  const kind = (x: string[], y: string[]): ChangeKind =>
    x.length === y.length && x.every((v, i) => v === y[i]) ? 'same' : 'changed';
  for (const [key, ha] of ga) {
    const hb = gb.get(key);
    const d: HeaderDiff = hb
      ? { name: ha.name, kind: kind(ha.values, hb.values), a: ha.values, b: hb.values }
      : { name: ha.name, kind: 'removed', a: ha.values, b: [] };
    if (ign.has(key)) d.ignored = true;
    out.push(d);
  }
  for (const [key, hb] of gb) {
    if (ga.has(key)) continue;
    const d: HeaderDiff = { name: hb.name, kind: 'added', a: [], b: hb.values };
    if (ign.has(key)) d.ignored = true;
    out.push(d);
  }
  return out;
}

// ---------- request line ----------

export interface ParamDiff {
  name: string;
  kind: ChangeKind;
  a: string[];
  b: string[];
}

export function diffQuery(pathA: string, pathB: string): ParamDiff[] {
  const pa = params(pathA);
  const pb = params(pathB);
  const out: ParamDiff[] = [];
  for (const [k, va] of pa) {
    const vb = pb.get(k);
    if (!vb) out.push({ name: k, kind: 'removed', a: va, b: [] });
    else out.push({ name: k, kind: va.join('\0') === vb.join('\0') ? 'same' : 'changed', a: va, b: vb });
  }
  for (const [k, vb] of pb) if (!pa.has(k)) out.push({ name: k, kind: 'added', a: [], b: vb });
  return out;
}

function params(path: string): Map<string, string[]> {
  const m = new Map<string, string[]>();
  const q = path.indexOf('?');
  if (q < 0) return m;
  let sp: URLSearchParams;
  try {
    sp = new URLSearchParams(path.slice(q + 1));
  } catch {
    return m;
  }
  for (const [k, v] of sp) {
    const list = m.get(k);
    if (list) list.push(v);
    else m.set(k, [v]);
  }
  return m;
}

export interface Change<T> {
  a: T;
  b: T;
  changed: boolean;
}

const change = <T>(a: T, b: T): Change<T> => ({ a, b, changed: a !== b });

export function exchangeUrl(ex: Exchange): string {
  return `${ex.scheme}://${ex.host}${ex.path}`;
}

// ---------- the whole exchange ----------

export interface DiffOptions {
  ignoreHeaders?: string[]; // default VOLATILE_HEADERS; [] to compare all
  sortKeys?: boolean;
  decoded?: boolean; // use req_decoded / resp_decoded when present
  maxBytes?: number;
}

export interface ExchangeDiff {
  a: number; // ids
  b: number;
  method: Change<string>;
  url: Change<string>;
  query: ParamDiff[];
  status: Change<number>;
  error: Change<string>;
  durationMs: Change<number>;
  reqHeaders: HeaderDiff[];
  respHeaders: HeaderDiff[];
  reqBody: BodyDiff;
  respBody: BodyDiff;
  // Nothing differs apart from ignored headers and duration.
  identical: boolean;
  // A body could not be compared (not loaded): identical is not proof.
  incomplete: boolean;
  // Counts for a summary line ("3 headers, response body").
  summary: { headers: number; reqBody: boolean; respBody: boolean; requestLine: boolean };
}

function bodyChanged(d: BodyDiff): boolean {
  return d.kind !== 'empty' && d.kind !== 'unavailable' && !d.equal;
}

export function diffExchanges(
  a: Exchange | DecodedExchange,
  b: Exchange | DecodedExchange,
  opts: DiffOptions = {},
): ExchangeDiff {
  const ignore = opts.ignoreHeaders ?? VOLATILE_HEADERS;
  const decoded = opts.decoded ?? true;
  const bodyOpts = { sortKeys: opts.sortKeys, maxBytes: opts.maxBytes };
  const reqHeaders = diffHeaders(a.req_headers, b.req_headers, ignore);
  const respHeaders = diffHeaders(a.resp_headers, b.resp_headers, ignore);
  const reqBody = diffBodies(bodySide(a, 'req', decoded), bodySide(b, 'req', decoded), bodyOpts);
  const respBody = diffBodies(bodySide(a, 'resp', decoded), bodySide(b, 'resp', decoded), bodyOpts);
  const method = change(a.method, b.method);
  const url = change(exchangeUrl(a), exchangeUrl(b));
  const status = change(a.status, b.status);
  const error = change(a.error ?? '', b.error ?? '');
  const headers = [...reqHeaders, ...respHeaders].filter((h) => h.kind !== 'same' && !h.ignored).length;
  const requestLine = method.changed || url.changed || status.changed || error.changed;
  const summary = { headers, reqBody: bodyChanged(reqBody), respBody: bodyChanged(respBody), requestLine };
  return {
    a: a.id,
    b: b.id,
    method,
    url,
    query: diffQuery(a.path, b.path),
    status,
    error,
    durationMs: change(a.duration_ms, b.duration_ms),
    reqHeaders,
    respHeaders,
    reqBody,
    respBody,
    identical: !requestLine && !headers && !summary.reqBody && !summary.respBody,
    incomplete: reqBody.kind === 'unavailable' || respBody.kind === 'unavailable',
    summary,
  };
}

// ---------- picking B ----------

// Candidates for B once A is chosen, best first: the original of a replay,
// replays of A, then the closest earlier and later exchange with the same
// method, host and path (query ignored).
export type CandidateKind = 'original' | 'replay' | 'previous' | 'next' | 'same';

export interface Candidate {
  ex: Exchange;
  kind: CandidateKind;
  why: string; // the kind as display text
}

const WHY_TEXT: Record<CandidateKind, Key> = {
  original: 'diff.why.original',
  replay: 'diff.why.replay',
  previous: 'diff.why.previous',
  next: 'diff.why.next',
  same: 'diff.why.same',
};

export function diffCandidates(a: Exchange, all: Exchange[], limit = 5): Candidate[] {
  const out: Candidate[] = [];
  const seen = new Set<number>([a.id]);
  const add = (ex: Exchange | undefined, kind: CandidateKind) => {
    if (ex && !seen.has(ex.id)) {
      seen.add(ex.id);
      out.push({ ex, kind, why: t(WHY_TEXT[kind]) });
    }
  };
  if (a.replay_of != null) add(all.find((e) => e.id === a.replay_of), 'original');
  for (const e of all) if (e.replay_of === a.id) add(e, 'replay');
  const route = (e: Exchange) => `${e.method} ${e.host}${e.path.split('?')[0]}`;
  const same = all.filter((e) => e.id !== a.id && route(e) === route(a)).sort((x, y) => x.id - y.id);
  const prev = same.filter((e) => e.id < a.id).pop();
  const next = same.find((e) => e.id > a.id);
  add(prev, 'previous');
  add(next, 'next');
  for (const e of same.slice().reverse()) add(e, 'same');
  return out.slice(0, limit);
}
