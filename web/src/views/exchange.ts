// Derived values shared by the Timeline and Domains views.
import type { Exchange } from '../types';
import { isDone, kindOf } from '../types';

export type ViewName = 'list' | 'timeline' | 'domains';

const parsed = new Map<string, number>();
/** Epoch ms of an ISO timestamp, cached (the same strings are read on every frame). */
export function isoMs(iso: string): number {
  let v = parsed.get(iso);
  if (v === undefined) {
    v = Date.parse(iso);
    if (parsed.size > 20000) parsed.clear();
    parsed.set(iso, v);
  }
  return v;
}

export const startMs = (e: Exchange) => isoMs(e.started_at);
export const isLive = (e: Exchange) => !isDone(e);

/** End of the bar: final for done exchanges, "now" for live ones (elapsed = now − started_at). */
export function endMs(e: Exchange, now: number): number {
  const s = startMs(e);
  if (isDone(e)) return s + Math.max(0, e.duration_ms);
  return Math.max(s + Math.max(0, e.duration_ms), now);
}

export function durationMs(e: Exchange, now: number): number {
  return endMs(e, now) - startMs(e);
}

const MOCK_ACTIONS = new Set(['mock-body', 'return-status']);
export const isMocked = (e: Exchange) => !!e.rewrites?.some((r) => r.actions.some((a) => MOCK_ACTIONS.has(a)));
export const isRewritten = (e: Exchange) => !!e.rewrites?.length;
export const isError = (e: Exchange) => !!e.error;

/** Base bar class: the status colour, or a state that replaces it. */
export type BarKind = 'cx' | 'held' | 'heldr' | 'pend' | 'c1' | 'c2' | 'c3' | 'c4' | 'c5';
export function barKind(e: Exchange): BarKind {
  if (e.error) return 'cx';
  // A connected stream (ws / tcp / udp) has no status of its own: coloured like a success.
  if (kindOf(e) !== 'http' && e.state !== 'pending') return 'c2';
  if (e.state === 'held') return e.hold?.phase === 'response' ? 'heldr' : 'held';
  if (e.state === 'pending' || e.status === 0) return 'pend';
  const c = Math.min(5, Math.max(1, Math.floor(e.status / 100)));
  return `c${c}` as BarKind;
}

/** Colour used for strips, density columns and the overview. */
export function barColor(e: Exchange): string {
  switch (barKind(e)) {
    case 'cx':
    case 'c5':
      return 'var(--red)';
    case 'c4':
    case 'held':
      return 'var(--yellow)';
    case 'heldr':
      return 'var(--purple)';
    case 'c3':
      return 'var(--bar-3xx)';
    case 'c1':
    case 'pend':
      return 'var(--bar-1xx)';
    default:
      return 'var(--bar-2xx)';
  }
}

export type Tone = 'g' | 'y' | 'o' | 'r' | 'p' | 'a' | 'd';
export function statusTone(e: Exchange): Tone {
  if (e.error || e.status >= 500) return 'r';
  if (e.status >= 400) return 'y';
  if (e.status >= 300) return 'a';
  if (e.status >= 200) return 'g';
  return 'd';
}

export function statusText(e: Exchange): string {
  if (e.error) return 'ERR';
  // tcp / udp have no status: a dash once closed.
  if (e.status === 0) return isDone(e) && kindOf(e) !== 'http' ? '—' : '…';
  return String(e.status);
}

const METHOD_TONE: Record<string, Tone> = {
  GET: 'g', POST: 'y', PUT: 'o', PATCH: 'o', DELETE: 'r', HEAD: 'd', OPTIONS: 'd', CONNECT: 'p',
};
export const methodTone = (m: string): Tone => METHOD_TONE[m] ?? 'd';

const KIND_TONE: Record<string, Tone> = { ws: 'a', tcp: 'p', udp: 'o' };
/** Tone of the method column: the method's, or the kind's for a stream (shown as WS / TCP / UDP). */
export const labelTone = (e: Pick<Exchange, 'kind' | 'method'>): Tone => KIND_TONE[kindOf(e)] ?? methodTone(e.method);

export interface NodeStats {
  n: number;
  e4: number; // completed 4xx (no transport error)
  e5: number; // completed 5xx
  ee: number; // transport errors
  live: number; // pending + receiving
  held: number;
  rw: number; // rewritten or mocked
  rp: number; // replays
  maxMs: number | null; // completed only
  lastMs: number; // latest started_at
}

export function stats(list: readonly Exchange[]): NodeStats {
  const s: NodeStats = { n: 0, e4: 0, e5: 0, ee: 0, live: 0, held: 0, rw: 0, rp: 0, maxMs: null, lastMs: 0 };
  for (const e of list) {
    s.n++;
    if (e.error) s.ee++;
    else if (e.status >= 500) s.e5++;
    else if (e.status >= 400) s.e4++;
    if (e.state === 'pending' || e.state === 'receiving') s.live++;
    if (e.state === 'held') s.held++;
    if (e.rewrites?.length) s.rw++;
    if (e.replay_of != null) s.rp++;
    if (isDone(e)) s.maxMs = Math.max(s.maxMs ?? 0, e.duration_ms);
    s.lastMs = Math.max(s.lastMs, startMs(e));
  }
  return s;
}

export const hasTrouble = (s: NodeStats) => s.e4 + s.e5 + s.ee > 0;

/** "4:57:27 PM"; frac adds tenths/hundredths/ms; ampm=false drops the suffix (axis ticks after the first). */
export function formatClock(ms: number, frac = 0, ampm = true): string {
  const d = new Date(ms);
  const h = d.getHours();
  const h12 = h % 12 || 12;
  const mm = String(d.getMinutes()).padStart(2, '0');
  const ss = String(d.getSeconds()).padStart(2, '0');
  let out = `${h12}:${mm}:${ss}`;
  if (frac > 0) out += '.' + String(d.getMilliseconds()).padStart(3, '0').slice(0, frac);
  if (ampm) out += h >= 12 ? ' PM' : ' AM';
  return out;
}

/** "1:13" for durations shown in pills (held for, Live +0:42). */
export function formatMinSec(ms: number): string {
  const sec = Math.max(0, Math.round(ms / 1000));
  return `${Math.floor(sec / 60)}:${String(sec % 60).padStart(2, '0')}`;
}

export function formatMs(ms: number): string {
  return String(Math.round(ms));
}

/** Path without the query string; with collapseIds, numeric / uuid / long-hex segments become ":id". */
export function pathKey(path: string, collapseIds: boolean): string {
  const q = path.indexOf('?');
  const p = q >= 0 ? path.slice(0, q) : path;
  if (!collapseIds) return p || '/';
  return (
    p
      .split('/')
      .map((s) => (/^(\d+|[0-9a-f]{8}-[0-9a-f-]{27}|[0-9a-f]{24,})$/i.test(s) ? ':id' : s))
      .join('/') || '/'
  );
}

/** pathKey for the Domains tree; tcp / udp have no path and group as "(tcp)" / "(udp)". */
export function treePathKey(e: Pick<Exchange, 'kind' | 'path'>, collapseIds: boolean): string {
  const k = kindOf(e);
  return !e.path && k !== 'http' ? `(${k})` : pathKey(e.path, collapseIds);
}

/**
 * Registrable-domain guess for "Nest subdomains": last two labels.
 * No public-suffix list, so IPs and single-label hosts (localhost) never nest, and the port stays on the host.
 */
export function parentDomain(host: string): string | null {
  const name = host.replace(/:\d+$/, '');
  if (!nestable(name)) return null;
  const parts = name.split('.');
  if (parts.length <= 2) return null;
  return parts.slice(-2).join('.');
}

const nestable = (name: string) => !/^\d+\.\d+\.\d+\.\d+$/.test(name) && !name.startsWith('[') && name.includes('.');

/**
 * The group a host joins under "Nest subdomains": its registrable domain
 * (api.github.com → github.com, github.com → itself), or null for hosts that
 * never nest (IPs, localhost and other single-label names).
 */
export function nestKey(host: string): string | null {
  const name = host.replace(/:\d+$/, '');
  return nestable(name) ? (parentDomain(host) ?? name) : null;
}
