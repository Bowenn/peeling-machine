import type {
  BreakpointRule,
  DecodedExchange,
  Exchange,
  HeldItem,
  HoldEdit,
  HoldResult,
  ReplayRequest,
} from './types';
import type { ServerFilter } from './filterQuery';

// When bundled and served by Go, the app is same-origin as the API (:9090).
// In Vite dev, Vite proxies /api → :9090 (see vite.config.ts). Either way
// relative URLs work — no base URL configuration needed.
//
// Auth needs no code here: /api/* requires the API token, which reaches the
// browser as an HttpOnly cookie set when Go serves the page (sent
// automatically by fetch and EventSource), or is added by the Vite proxy in
// dev. See docs/api.md "Authentication".

// The newest exchanges, without bodies (bodies_omitted; the detail pane
// fetches them with getExchange).
export async function listExchanges(limit = 500): Promise<Exchange[]> {
  const r = await fetch(`/api/exchanges?limit=${limit}&bodies=0`);
  if (!r.ok) throw new Error(`list exchanges: ${r.status}`);
  const j: { exchanges: Exchange[] } = await r.json();
  return j.exchanges ?? [];
}

export interface SearchPage {
  exchanges: Exchange[]; // newest first, without bodies
  total: number; // every match in range, before limit
  store?: 'ring' | 'sqlite'; // which capture store answered
}

// Server-side search (GET /api/exchanges with a filter, see docs/api.md),
// without bodies. beforeId pages towards older exchanges.
export async function searchExchanges(
  filter: ServerFilter,
  opts: { beforeId?: number; afterId?: number; limit: number },
  signal?: AbortSignal,
): Promise<SearchPage> {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(filter)) {
    if (v === undefined || v === '' || v === false) continue;
    q.set(k, v === true ? '1' : String(v));
  }
  if (opts.beforeId) q.set('before_id', String(opts.beforeId));
  if (opts.afterId) q.set('after_id', String(opts.afterId));
  q.set('limit', String(opts.limit));
  q.set('bodies', '0');
  const r = await fetch(`/api/exchanges?${q}`, { signal });
  if (!r.ok) throw await apiError(r, 'search');
  const j: SearchPage = await r.json();
  return { exchanges: j.exchanges ?? [], total: j.total ?? 0, store: j.store };
}

export async function getExchange(id: number): Promise<Exchange> {
  const r = await fetch(`/api/exchanges/${id}`);
  if (!r.ok) throw new Error(`get exchange ${id}: ${r.status}`);
  return r.json();
}

// Detail with req_decoded / resp_decoded: bodies with Content-Encoding
// (gzip, deflate, br, zstd) undone by the server, for display only.
export async function getExchangeDecoded(id: number, signal?: AbortSignal): Promise<DecodedExchange> {
  const r = await fetch(`/api/exchanges/${id}?decode=1`, { signal });
  if (!r.ok) throw new Error(`get decoded exchange ${id}: ${r.status}`);
  return r.json();
}

// SSE stream with lifecycle events: exchange_started, exchange_updated and
// exchange (finished). See docs/api.md.
export function openLiveStream(): EventSource {
  return new EventSource('/api/stream?live=1');
}

export async function clearExchanges(): Promise<void> {
  const r = await fetch('/api/exchanges', { method: 'DELETE' });
  if (!r.ok && r.status !== 204) throw new Error(`clear: ${r.status}`);
}

export function caDownloadUrl(): string {
  return '/api/ca';
}

// ApiError carries the HTTP status so callers can react to specific refusals
// (e.g. 409 when a replay source has a truncated request body).
export class ApiError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function apiError(r: Response, what: string): Promise<ApiError> {
  let msg = `${what}: ${r.status}`;
  try {
    const text = (await r.text()).trim();
    try {
      const j: { error?: string } = JSON.parse(text);
      if (j.error) msg = j.error;
    } catch {
      if (text) msg = `${what}: ${text}`; // http.Error sends plain text
    }
  } catch {
    /* no body */
  }
  return new ApiError(r.status, msg);
}

// Re-sends a captured request unchanged; resolves to the new exchange.
export async function replayExchange(
  id: number,
  opts: { allowTruncated?: boolean } = {},
): Promise<Exchange> {
  const q = opts.allowTruncated ? '?allow_truncated=true' : '';
  const r = await fetch(`/api/exchanges/${id}/replay${q}`, { method: 'POST' });
  if (!r.ok) throw await apiError(r, `replay ${id}`);
  return r.json();
}

// Sends an ad-hoc (usually edited) request; resolves to the new exchange.
export async function sendReplay(req: ReplayRequest): Promise<Exchange> {
  const r = await fetch('/api/replay', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
  if (!r.ok) throw await apiError(r, 'replay');
  return r.json();
}

// --- Breakpoints and the hold queue (docs/api.md) ---

async function jsonCall<T>(what: string, url: string, init: RequestInit = {}, body?: unknown): Promise<T> {
  if (body !== undefined) {
    init.headers = { 'Content-Type': 'application/json' };
    init.body = JSON.stringify(body);
  }
  const r = await fetch(url, init);
  if (!r.ok) throw await apiError(r, what);
  if (r.status === 204) return undefined as T;
  return r.json();
}

export interface BreakpointList {
  rules: BreakpointRule[];
  default_timeout_ms: number;
}

export const listBreakpoints = () => jsonCall<BreakpointList>('list breakpoints', '/api/breakpoints');

export const addBreakpoint = (rule: Omit<BreakpointRule, 'id'>) =>
  jsonCall<BreakpointRule>('add breakpoint', '/api/breakpoints', { method: 'POST' }, rule);

export const updateBreakpoint = (rule: BreakpointRule) =>
  jsonCall<BreakpointRule>('update breakpoint', `/api/breakpoints/${rule.id}`, { method: 'PUT' }, rule);

export const deleteBreakpoint = (id: number) =>
  jsonCall<void>('delete breakpoint', `/api/breakpoints/${id}`, { method: 'DELETE' });

export async function listHeld(): Promise<HeldItem[]> {
  const j = await jsonCall<{ held: HeldItem[] }>('list held', '/api/held');
  return j.held ?? [];
}

export const getHeld = (id: number) => jsonCall<HeldItem>(`held ${id}`, `/api/held/${id}`);

export const releaseHeld = (id: number, edit?: HoldEdit) =>
  jsonCall<HoldResult>(`release ${id}`, `/api/held/${id}/release`, { method: 'POST' }, edit);

export const abortHeld = (id: number) =>
  jsonCall<HoldResult>(`abort ${id}`, `/api/held/${id}/abort`, { method: 'POST' });

export async function releaseHeldInOrder(order: number[]): Promise<HoldResult[]> {
  const j = await jsonCall<{ released: HoldResult[] }>(
    'release in order',
    '/api/held/release',
    { method: 'POST' },
    { order },
  );
  return j.released;
}

// --- HAR export / import (docs/api.md "HAR") ---

// The export URL for a server-side filter (capture.Filter's query
// parameters, as GET /api/exchanges takes them). A plain link: the GUI
// cookie authorizes the same-origin download.
export function exportHarUrl(filter: Record<string, string | number | boolean | undefined>): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(filter)) {
    if (v === undefined || v === '' || v === false) continue;
    q.set(k, v === true ? '1' : String(v));
  }
  const s = q.toString();
  return '/api/export.har' + (s ? `?${s}` : '');
}

export interface ImportResult {
  imported: number;
  first_id?: number;
  last_id?: number;
  skipped: number;
  errors?: { index: number; error: string }[];
}

// Uploads a HAR file; its entries become new (imported) exchanges, which
// arrive over the live stream like captures.
export async function importHar(file: Blob): Promise<ImportResult> {
  const r = await fetch('/api/import.har', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: file,
  });
  if (!r.ok) throw await apiError(r, 'import HAR');
  return r.json();
}
