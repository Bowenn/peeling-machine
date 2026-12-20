// The GUI's exchange filter: a model, a typed query syntax that maps to it
// both ways, and a compiled matcher.
//
// Field names and meanings follow the server's Filter
// (internal/capture/filter.go), which the API's search (GET /api/exchanges)
// and the MCP tools share, so a filter means the same thing in all three and
// toServerFilter hands it to the server search without loss:
//
//   query                         model            server Filter
//   kind:ws,tcp                   kind[]           kind (http, ws, tcp, udp)
//   host:*.api.dev,localhost:3000 host[]           host (comma list, same globs)
//   method:POST,PUT               method[]         method
//   status:404,5xx,400-499        status[]         status (same list)
//   path:/users  (path_contains:) path_contains[]  path_contains (first term; more go in query)
//   type:json    (content_type:)  content_type[]   content_type (first term; more go in query)
//   is:error     (errored_only:true) errored_only  errored_only
//   last:5m      (last_seconds:300)  last_seconds  last_seconds
//   since:<RFC 3339> until:<RFC 3339> since, until since, until
//   state:held,live  (is:held)    state[]          state
//   has:body     (has_body:true)  has_body         has_body
//   bare words                    text[]           query
//
// The server also parses this whole syntax (Filter.query,
// internal/capture/query.go); internal/capture/testdata/query_cases.json
// holds the cases both sides must agree on.
//
// Lists within one term (comma-separated) and repeated list keys are ORed;
// different keys, repeated path/type terms and bare words are ANDed.
import { EXCHANGE_KINDS, kindOf, type Exchange, type ExchangeKind, type ExchangeState } from './types';

export type StateTerm = ExchangeState | 'live';
export const STATE_TERMS: readonly StateTerm[] = ['pending', 'receiving', 'held', 'done', 'live'];

export interface FilterModel {
  kind: ExchangeKind[];
  host: string[]; // globs, lowercased
  method: string[]; // uppercased
  status: string[]; // canonical tokens: '404', '4xx', '400-499'
  path_contains: string[];
  content_type: string[];
  state: StateTerm[];
  has_body: boolean;
  errored_only: boolean;
  last_seconds: number; // 0: no relative window
  since: string; // RFC 3339, '' when unset
  until: string;
  text: string[]; // bare words: host, path or status contains
  invalid: string[]; // tokens that did not parse, kept verbatim
}

export interface ParseError {
  token: string;
  message: string;
}

export function emptyFilter(): FilterModel {
  return {
    kind: [],
    host: [],
    method: [],
    status: [],
    path_contains: [],
    content_type: [],
    state: [],
    has_body: false,
    errored_only: false,
    last_seconds: 0,
    since: '',
    until: '',
    text: [],
    invalid: [],
  };
}

export function isEmptyFilter(m: FilterModel): boolean {
  return serializeQuery(m) === '';
}

// ---------- tokenizing ----------

// The whitespace that separates terms: Go's unicode.IsSpace, spelled out
// (isQuerySpace in internal/capture/query.go is the same list), because
// JavaScript's \s differs (it has U+FEFF and not U+0085) and the two
// parsers must split a query the same way. Also used for trimming.
const QUERY_SPACE = '\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000';
const SPACE_RE = new RegExp(`[${QUERY_SPACE}]`);
const TRIM_RE = new RegExp(`^[${QUERY_SPACE}]+|[${QUERY_SPACE}]+$`, 'g');

function trimSpace(s: string): string {
  return s.replace(TRIM_RE, '');
}

// Splits on whitespace, keeping double-quoted runs together. A token's value
// may be quoted (`path:"a b"`), or the whole token (`"a b"`); `\"` and `\\`
// escape inside quotes. Returns raw tokens (quotes included) so invalid ones
// can be kept verbatim.
export function tokenize(q: string): string[] {
  const out: string[] = [];
  let cur = '';
  let inQuote = false;
  for (let i = 0; i < q.length; i++) {
    const c = q[i];
    if (inQuote) {
      cur += c;
      if (c === '\\' && i + 1 < q.length) cur += q[++i];
      else if (c === '"') inQuote = false;
    } else if (SPACE_RE.test(c)) {
      if (cur) out.push(cur);
      cur = '';
    } else {
      cur += c;
      if (c === '"') inQuote = true;
    }
  }
  if (cur) out.push(cur);
  return out;
}

function unquote(s: string): string {
  if (s.length >= 2 && s.startsWith('"') && s.endsWith('"')) {
    return s.slice(1, -1).replace(/\\(.)/g, '$1');
  }
  if (s.startsWith('"')) return s.slice(1).replace(/\\(.)/g, '$1'); // unclosed
  return s;
}

function quoteIfNeeded(s: string): string {
  if (s !== '' && !SPACE_RE.test(s) && !/["\\]/.test(s)) return s;
  return '"' + s.replace(/(["\\])/g, '\\$1') + '"';
}

function splitList(s: string): string[] {
  return s
    .split(',')
    .map(trimSpace)
    .filter((p) => p !== '');
}

// ---------- parsing ----------

const KEY_ALIASES: Record<string, string> = {
  kind: 'kind',
  host: 'host',
  method: 'method',
  status: 'status',
  path: 'path',
  path_contains: 'path',
  type: 'type',
  content_type: 'type',
  state: 'state',
  is: 'is',
  has: 'has',
  has_body: 'has_body',
  errored_only: 'errored_only',
  last: 'last',
  last_seconds: 'last_seconds',
  since: 'since',
  until: 'until',
};

const STATUS_RE = /^(?:[1-5][0-9][0-9]|[1-5]xx|[1-5][0-9][0-9]-[1-5][0-9][0-9])$/;

// The [min, max] a canonical status token covers.
export function statusRange(t: string): [number, number] {
  if (/^[1-5]xx$/.test(t)) {
    const d = Number(t[0]) * 100;
    return [d, d + 99];
  }
  const dash = t.indexOf('-');
  if (dash > 0) return [Number(t.slice(0, dash)), Number(t.slice(dash + 1))];
  const n = Number(t);
  return [n, n];
}

// The largest last: window, 100 years (MaxLastSeconds in
// internal/capture/filter.go, where a longer one would wrap time.Duration).
export const MAX_LAST_SECONDS = 100 * 365 * 86400;

// '5m' → 300. Units s, m, h, d; a bare number is seconds.
export function parseDuration(s: string): number | null {
  const m = /^(\d+)([smhd]?)$/.exec(trimSpace(s).toLowerCase());
  if (!m) return null;
  const n = Number(m[1]);
  const mult = { '': 1, s: 1, m: 60, h: 3600, d: 86400 }[m[2]]!;
  return n * mult;
}

export function formatDuration(sec: number): string {
  if (sec % 86400 === 0) return `${sec / 86400}d`;
  if (sec % 3600 === 0) return `${sec / 3600}h`;
  if (sec % 60 === 0) return `${sec / 60}m`;
  return `${sec}s`;
}

// Same shape as Go's time.RFC3339 (what the MCP Filter accepts).
const RFC3339_RE = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.(\d+))?(?:Z|([+-])(\d{2}):(\d{2}))$/;

// Parses an RFC 3339 time (upper-case T and Z) to ms since the epoch, or
// null where Go's time.Parse(time.RFC3339, s) fails: the server must accept
// whatever the GUI sends. Not Date.parse, which takes a lowercase 't', rolls
// Feb 30 over to March and reads 24:00 as the next day, yet refuses the
// +24:00 offset Go accepts. The fraction is cut to ms.
export function parseRFC3339(s: string): number | null {
  const m = RFC3339_RE.exec(s);
  if (!m) return null;
  const [y, mo, d, h, mi, sec] = m.slice(1, 7).map(Number);
  const leap = y % 4 === 0 && (y % 100 !== 0 || y % 400 === 0);
  const daysIn = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][mo - 1];
  if (daysIn === undefined || d < 1 || d > daysIn) return null;
  if (h > 23 || mi > 59 || sec > 59) return null;
  let off = 0;
  if (m[8]) {
    // Go allows offsets up to 24:60 ("some people do write offsets of 24 hours").
    const oh = Number(m[9]);
    const om = Number(m[10]);
    if (oh > 24 || om > 60) return null;
    off = (m[8] === '-' ? -1 : 1) * (oh * 60 + om) * 60000;
  }
  const t = new Date(0);
  t.setUTCFullYear(y, mo - 1, d); // not Date.UTC, which reads years 0–99 as 1900–1999
  t.setUTCHours(h, mi, sec, Number((m[7] ?? '').slice(0, 3).padEnd(3, '0')));
  return t.getTime() - off;
}

function parseBool(v: string): boolean | null {
  const l = v.toLowerCase();
  if (l === 'true' || l === '1' || l === 'yes') return true;
  if (l === 'false' || l === '0' || l === 'no') return false;
  return null;
}

function addUnique<T>(list: T[], items: T[]) {
  for (const it of items) if (!list.includes(it)) list.push(it);
}

export function parseQuery(q: string): { model: FilterModel; errors: ParseError[] } {
  const m = emptyFilter();
  const errors: ParseError[] = [];
  for (const raw of tokenize(q)) {
    const err = applyToken(m, raw);
    if (err) {
      m.invalid.push(raw);
      errors.push({ token: raw, message: err });
    }
  }
  return { model: m, errors };
}

// Applies one token to m; returns an error message if it is not valid.
function applyToken(m: FilterModel, raw: string): string | null {
  const colon = raw.startsWith('"') ? -1 : raw.indexOf(':');
  if (colon <= 0) {
    const word = unquote(raw).toLowerCase();
    if (word) addUnique(m.text, [word]);
    return null;
  }
  const keyIn = raw.slice(0, colon).toLowerCase();
  const key = KEY_ALIASES[keyIn];
  const value = unquote(raw.slice(colon + 1));
  if (!key) {
    // 'localhost:3000' or 'http://…' is text to look for, 'hots:x' a typo.
    if (!/^[a-z_]+$/.test(keyIn) || /^[/\d]/.test(value)) {
      addUnique(m.text, [unquote(raw).toLowerCase()]);
      return null;
    }
    return `unknown field "${keyIn}"`;
  }
  if (trimSpace(value) === '') return `${keyIn}: needs a value`;

  switch (key) {
    case 'kind': {
      const ks = splitList(value).map((k) => k.toLowerCase());
      for (const k of ks) {
        if (!EXCHANGE_KINDS.includes(k as ExchangeKind)) {
          return `kind: want one of ${EXCHANGE_KINDS.join(', ')}, got "${k}"`;
        }
      }
      addUnique(m.kind, ks as ExchangeKind[]);
      return null;
    }
    case 'host': {
      const globs = splitList(value).map((h) => h.toLowerCase());
      for (const g of globs) if (!validGlob(g)) return `host: invalid glob "${g}"`;
      addUnique(m.host, globs);
      return null;
    }
    case 'method': {
      const ms = splitList(value).map((x) => x.toUpperCase());
      if (ms.some((x) => !/^[A-Z][A-Z0-9_-]*$/.test(x))) return `method: invalid "${value}"`;
      addUnique(m.method, ms);
      return null;
    }
    case 'status': {
      const ts = splitList(value).map((x) => x.toLowerCase());
      for (const t of ts) {
        if (!STATUS_RE.test(t)) return `status: want 404, 4xx or 400-499, got "${t}"`;
        const [lo, hi] = statusRange(t);
        if (lo > hi) return `status: ${t} is an empty range`;
      }
      addUnique(m.status, ts);
      return null;
    }
    case 'path':
      addUnique(m.path_contains, [value.toLowerCase()]);
      return null;
    case 'type':
      addUnique(m.content_type, [value.toLowerCase()]);
      return null;
    case 'state': {
      const ss = splitList(value).map((x) => x.toLowerCase());
      for (const s of ss) {
        if (!STATE_TERMS.includes(s as StateTerm)) {
          return `state: want one of ${STATE_TERMS.join(', ')}, got "${s}"`;
        }
      }
      addUnique(m.state, ss as StateTerm[]);
      return null;
    }
    case 'is': {
      const v = value.toLowerCase();
      if (v === 'error' || v === 'errored') {
        m.errored_only = true;
        return null;
      }
      if (STATE_TERMS.includes(v as StateTerm)) {
        addUnique(m.state, [v as StateTerm]);
        return null;
      }
      return `is: want error or a state (${STATE_TERMS.join(', ')}), got "${v}"`;
    }
    case 'has':
      if (value.toLowerCase() !== 'body') return `has: only "has:body" is supported`;
      m.has_body = true;
      return null;
    case 'has_body':
    case 'errored_only': {
      const b = parseBool(value);
      if (b === null) return `${keyIn}: want true or false`;
      if (key === 'has_body') m.has_body = b;
      else m.errored_only = b;
      return null;
    }
    case 'last':
    case 'last_seconds': {
      const sec = key === 'last' ? parseDuration(value) : /^\d+$/.test(value) ? Number(value) : null;
      if (sec === null) return `${keyIn}: want a duration like 30s, 5m, 1h or 2d`;
      if (sec > MAX_LAST_SECONDS) return `${keyIn}: at most 36500d (100 years)`;
      m.last_seconds = sec;
      return null;
    }
    case 'since':
    case 'until': {
      // Upper-cased as the Go parser does, and kept that way: toServerFilter
      // sends it as a field, which the server parses with time.RFC3339.
      const v = value.toUpperCase();
      if (parseRFC3339(v) === null) return `${keyIn}: want RFC 3339, e.g. 2026-12-12T21:00:00Z`;
      m[key] = v;
      return null;
    }
  }
  return `unknown field "${keyIn}"`;
}

// ---------- serializing ----------

// The canonical query for a model: parseQuery(serializeQuery(m)) gives m back.
export function serializeQuery(m: FilterModel): string {
  const parts: string[] = [];
  const list = (key: string, vals: string[]) => {
    if (vals.length) parts.push(`${key}:${quoteIfNeeded(vals.join(','))}`);
  };
  list('kind', m.kind);
  list('host', m.host);
  list('method', m.method);
  list('status', m.status);
  for (const p of m.path_contains) parts.push(`path:${quoteIfNeeded(p)}`);
  for (const t of m.content_type) parts.push(`type:${quoteIfNeeded(t)}`);
  list('state', m.state);
  if (m.errored_only) parts.push('is:error');
  if (m.has_body) parts.push('has:body');
  if (m.last_seconds > 0) parts.push(`last:${formatDuration(m.last_seconds)}`);
  if (m.since) parts.push(`since:${m.since}`);
  if (m.until) parts.push(`until:${m.until}`);
  for (const w of m.text) {
    // A bare word with a colon would read back as a field: quote it.
    const s = quoteIfNeeded(w);
    parts.push(s.startsWith('"') || !w.includes(':') ? s : `"${w}"`);
  }
  parts.push(...m.invalid);
  return parts.join(' ');
}

// ---------- globs (Go path.Match semantics, as in internal/mcp/filter.go) ----------

function validGlob(g: string): boolean {
  return compileGlob(g) !== null;
}

type GlobToken =
  | { k: 'star' }
  | { k: 'any' }
  | { k: 'lit'; c: string }
  | { k: 'class'; neg: boolean; ranges: [string, string][] };

export interface Glob {
  test: (s: string) => boolean;
}

// Go's path.Match: '*' is any run of non-'/' characters (so it spans dots),
// '?' one non-'/' character, '[...]' a class ('^' negates, 'a-z' ranges),
// '\' escapes. Returns null exactly where Go returns path.ErrBadPattern, so
// a glob the live list takes never makes the server search answer 400: in a
// class, '-' and ']' must be escaped wherever a character is expected
// ('[-a]', '[a-]', '[a-b-c]', '[]a]' are bad), and a class may not end the
// pattern unclosed. As in Go, '!' is a literal (no negation), a reversed
// range ('[z-a]') is valid and matches nothing, a ']' outside a class is a
// literal, and a class can match '/'.
//
// Not a RegExp on purpose: patterns arrive from shareable ?q= links, and a
// backtracking regex for '*a*a*a…' can hang the tab. This matcher merges runs
// of '*' and only ever backtracks to the last '*', so it is O(pattern × text).
export function compileGlob(g: string): Glob | null {
  const toks: GlobToken[] = [];
  for (let i = 0; i < g.length; i++) {
    const c = g[i];
    if (c === '*') {
      if (toks[toks.length - 1]?.k !== 'star') toks.push({ k: 'star' });
    } else if (c === '?') toks.push({ k: 'any' });
    else if (c === '\\') {
      if (++i >= g.length) return null;
      toks.push({ k: 'lit', c: g[i] });
    } else if (c === '[') {
      let j = i + 1;
      let neg = false;
      if (g[j] === '^') {
        neg = true;
        j++;
      }
      const ranges: [string, string][] = [];
      // Go's getEsc: one class character, which must not be '-' or ']'
      // unescaped, nor the end of the pattern.
      const getEsc = (): string | null => {
        if (j >= g.length || g[j] === '-' || g[j] === ']') return null;
        if (g[j] === '\\' && ++j >= g.length) return null;
        const ch = g[j++];
        return j < g.length ? ch : null;
      };
      for (;;) {
        if (g[j] === ']' && ranges.length > 0) break;
        const lo = getEsc();
        if (lo === null) return null;
        let hi = lo;
        if (g[j] === '-') {
          j++;
          const h = getEsc();
          if (h === null) return null;
          hi = h;
        }
        ranges.push([lo, hi]);
      }
      toks.push({ k: 'class', neg, ranges });
      i = j; // the closing ']'
    } else toks.push({ k: 'lit', c });
  }
  return { test: (s) => globMatch(toks, s) };
}

function matchOne(t: GlobToken, c: string): boolean {
  switch (t.k) {
    case 'lit':
      return t.c === c;
    case 'any':
      return c !== '/';
    case 'class': {
      // Unlike '?' and '*', a class can match '/' (as in Go).
      const inside = t.ranges.some(([lo, hi]) => c >= lo && c <= hi);
      return inside !== t.neg;
    }
    case 'star':
      return false;
  }
}

// Classic wildcard matching: on a mismatch, let the last '*' take one more
// character and retry from just after it. '*' never takes a '/'.
function globMatch(toks: GlobToken[], s: string): boolean {
  let p = 0;
  let i = 0;
  let starP = -1;
  let starI = 0;
  while (i < s.length) {
    if (p < toks.length) {
      const t = toks[p];
      if (t.k === 'star') {
        starP = p++;
        starI = i;
        continue;
      }
      if (matchOne(t, s[i])) {
        p++;
        i++;
        continue;
      }
    }
    if (starP >= 0 && s[starI] !== '/') {
      i = ++starI;
      p = starP + 1;
      continue;
    }
    return false;
  }
  while (p < toks.length && toks[p].k === 'star') p++;
  return p === toks.length;
}

// Mirrors Go's net.SplitHostPort well enough for host globs: 'h:p' or
// '[v6]:p'. Returns the host part (brackets dropped), or null if no port.
function splitHostPort(s: string): string | null {
  let m = /^\[([^\]]*)\]:([^:[\]]*)$/.exec(s);
  if (m) return m[1];
  m = /^([^:[\]]*):([^:[\]]*)$/.exec(s);
  return m ? m[1] : null;
}

interface HostMatcher {
  pattern: string;
  withPort: boolean;
  glob: Glob | null;
}

function compileHosts(globs: string[]): HostMatcher[] {
  return globs.map((p) => ({
    pattern: p,
    withPort: splitHostPort(p) !== null,
    glob: compileGlob(p),
  }));
}

// A pattern with a port matches host:port, any other the bare hostname.
function matchHost(ms: HostMatcher[], host: string): boolean {
  host = host.toLowerCase();
  const bare = splitHostPort(host) ?? host;
  for (const m of ms) {
    const target = m.withPort ? host : bare;
    // Equality first: the glob would read "[::1]" as a character class.
    if (m.pattern === target) return true;
    if (m.glob && m.glob.test(target)) return true;
  }
  return false;
}

// ---------- matching ----------

export type Matcher = (ex: Exchange) => boolean;

function headerValue(h: [string, string][] | undefined, name: string): string {
  if (!h) return '';
  const l = name.toLowerCase();
  for (const [k, v] of h) if (k.toLowerCase() === l) return v;
  return '';
}

// True when the result depends on the current time (a relative window).
export function isTimeRelative(m: FilterModel): boolean {
  return m.last_seconds > 0;
}

// Compiles a model into a predicate. `now` (ms) anchors last_seconds.
export function compileFilter(m: FilterModel, now: number = Date.now()): Matcher {
  const checks: Matcher[] = [];
  if (m.kind.length) {
    const set = new Set<string>(m.kind);
    checks.push((ex) => set.has(kindOf(ex)));
  }
  if (m.host.length) {
    const hm = compileHosts(m.host);
    checks.push((ex) => matchHost(hm, ex.host));
  }
  if (m.method.length) {
    const set = new Set(m.method);
    checks.push((ex) => set.has(ex.method.toUpperCase()));
  }
  if (m.status.length) {
    const ranges = m.status.map(statusRange);
    // As in MCP: no response yet (status 0) never matches a status filter.
    checks.push((ex) => ex.status !== 0 && ranges.some(([lo, hi]) => ex.status >= lo && ex.status <= hi));
  }
  for (const p of m.path_contains) checks.push((ex) => ex.path.toLowerCase().includes(p));
  for (const t of m.content_type) {
    checks.push((ex) => headerValue(ex.resp_headers, 'content-type').toLowerCase().includes(t));
  }
  if (m.state.length) {
    const set = new Set<string>(m.state);
    const live = set.has('live');
    checks.push((ex) => {
      const s = ex.state ?? 'done';
      return set.has(s) || (live && s !== 'done');
    });
  }
  // A body-less snapshot (bodies=0) carries the captured size instead.
  if (m.has_body) checks.push((ex) => (ex.bodies_omitted ? (ex.resp_size ?? 0) > 0 : !!ex.resp_body));
  if (m.errored_only) checks.push((ex) => !!ex.error);
  let since = (m.since ? parseRFC3339(m.since) : null) ?? -Infinity;
  if (m.last_seconds > 0) since = Math.max(since, now - m.last_seconds * 1000);
  const until = (m.until ? parseRFC3339(m.until) : null) ?? Infinity;
  if (since !== -Infinity || until !== Infinity) {
    checks.push((ex) => {
      const t = Date.parse(ex.started_at);
      return t >= since && t < until;
    });
  }
  for (const w of m.text) {
    checks.push(
      (ex) => ex.host.toLowerCase().includes(w) || ex.path.toLowerCase().includes(w) || String(ex.status).includes(w),
    );
  }
  if (checks.length === 0) return () => true;
  return (ex) => {
    for (const c of checks) if (!c(ex)) return false;
    return true;
  };
}

// ---------- server-side search (A4, B2b) ----------

// The server's Filter (internal/capture/filter.go), field for field.
export interface ServerFilter {
  kind?: string; // 'ws,tcp'
  host?: string;
  method?: string;
  status?: string; // '404,5xx,400-403'
  status_min?: number;
  status_max?: number;
  path_contains?: string;
  content_type?: string;
  state?: string; // 'held,live'
  has_body?: boolean;
  errored_only?: boolean;
  since?: string;
  until?: string;
  last_seconds?: number;
  query?: string; // the rest, in this file's query syntax
}

// Translates the model into the server's Filter. Every term has a server
// equivalent: bare words and the second and later path / type terms go into
// `query`, which the server parses with this grammar. `complete` says the
// server answers exactly what compileFilter would; it is false only for a
// model the server cannot take (none today), in which case the caller must
// filter the result locally with compileFilter. Invalid terms are left out,
// as compileFilter ignores them too.
export function toServerFilter(m: FilterModel): { filter: ServerFilter; complete: boolean } {
  const f: ServerFilter = {};
  if (m.kind.length) f.kind = m.kind.join(',');
  if (m.host.length) f.host = m.host.join(',');
  if (m.method.length) f.method = m.method.join(',');
  if (m.status.length) f.status = m.status.join(',');
  if (m.path_contains.length) f.path_contains = m.path_contains[0];
  if (m.content_type.length) f.content_type = m.content_type[0];
  if (m.state.length) f.state = m.state.join(',');
  if (m.has_body) f.has_body = true;
  if (m.errored_only) f.errored_only = true;
  if (m.since) f.since = m.since;
  if (m.until) f.until = m.until;
  if (m.last_seconds > 0) f.last_seconds = m.last_seconds;
  const rest = emptyFilter();
  rest.path_contains = m.path_contains.slice(1);
  rest.content_type = m.content_type.slice(1);
  rest.text = m.text;
  const q = serializeQuery(rest);
  if (q) f.query = q;
  return { filter: f, complete: true };
}
