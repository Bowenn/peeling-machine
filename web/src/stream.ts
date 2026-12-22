// Pure helpers for stream exchanges (ws, tcp, udp): labels for the views,
// message previews and the message list's filtering and windowing.
import { base64ToBytes, formatBytes, utf8OrNull } from './body';
import { t } from './i18n';
import { kindOf, type Exchange, type ExchangeKind, type StreamMessage } from './types';

const KIND_LABEL: Record<ExchangeKind, string> = { http: 'HTTP', ws: 'WS', tcp: 'TCP', udp: 'UDP' };

export function kindLabel(k: ExchangeKind): string {
  return KIND_LABEL[k];
}

export const isStream = (ex: Pick<Exchange, 'kind'>) => kindOf(ex) !== 'http';

/** What the views show in the method column: the method, or the kind for a stream ("WS", "TCP", "UDP"). */
export function methodLabel(ex: Pick<Exchange, 'kind' | 'method'>): string {
  const k = kindOf(ex);
  return k === 'http' ? ex.method : KIND_LABEL[k];
}

/** CSS class for that label: method-GET… or kind-ws / kind-tcp / kind-udp. */
export function methodClass(ex: Pick<Exchange, 'kind' | 'method'>): string {
  const k = kindOf(ex);
  return k === 'http' ? `method-${ex.method}` : `kind-${k}`;
}

/** The path column of a tcp / udp exchange (they have no path): what it carried. */
export function streamSummary(ex: Pick<Exchange, 'stream' | 'kind'>): string {
  const s = ex.stream;
  if (!s) return '';
  const bytes = s.client_bytes + s.server_bytes;
  const size = formatBytes(bytes);
  if (s.passthrough) {
    return s.sni ? t('stream.summary.passthrough-sni', { sni: s.sni, size }) : t('stream.summary.passthrough', { size });
  }
  const n = s.client_messages + s.server_messages;
  const k = kindOf(ex);
  if (k === 'udp') return t('stream.summary.datagrams', { n, size });
  if (k === 'ws') return t('stream.summary.messages', { n, size });
  return t('stream.summary.chunks', { n, size });
}

/** "+12.345 ms" below a second, "+1.234 s" below a minute, "+2:03.5" beyond. */
export function formatOffset(tUs: number): string {
  const ms = tUs / 1000;
  if (ms < 1000) return `+${ms.toFixed(3)} ms`;
  if (ms < 60000) return `+${(ms / 1000).toFixed(3)} s`;
  const m = Math.floor(ms / 60000);
  return `+${m}:${((ms % 60000) / 1000).toFixed(1).padStart(4, '0')}`;
}

const CONTROL = new Set(['ping', 'pong']);

export type DirFilter = 'all' | 'client' | 'server';

/** Indexes of the messages to list: by sender, optionally without WebSocket pings / pongs. */
export function visibleMessages(msgs: readonly StreamMessage[], dir: DirFilter, hidePings: boolean): number[] {
  const out: number[] = [];
  msgs.forEach((m, i) => {
    if (dir !== 'all' && m.from !== dir) return;
    if (hidePings && m.type && CONTROL.has(m.type)) return;
    out.push(i);
  });
  return out;
}

/**
 * A one-line preview of a payload: its text when it is UTF-8 (control
 * characters shown as ·), else hex bytes; at most max characters.
 */
export function messagePreview(m: StreamMessage, max = 160): string {
  const bytes = base64ToBytes(m.data);
  if (bytes.length === 0) return m.size > 0 ? t('stream.preview.not-captured') : t('stream.preview.empty');
  const text = utf8OrNull(bytes.subarray(0, Math.min(bytes.length, max * 4)));
  if (text !== null && m.type !== 'binary' && m.type !== 'close' && printable(text)) {
    const one = text.replace(/[\u0000-\u001f\u007f]/g, '·');
    return one.length > max ? one.slice(0, max) + '…' : one;
  }
  if (m.type === 'close' && bytes.length >= 2) {
    const code = (bytes[0] << 8) | bytes[1];
    const reason = utf8OrNull(bytes.subarray(2)) ?? '';
    return `close ${code}${reason ? ` ${reason}` : ''}`;
  }
  const n = Math.min(bytes.length, Math.floor(max / 3));
  let hex = '';
  for (let i = 0; i < n; i++) hex += (i ? ' ' : '') + bytes[i].toString(16).padStart(2, '0');
  return n < bytes.length ? hex + ' …' : hex;
}

// Mostly text: at most 1 in 10 characters a control character (tabs and newlines aside).
function printable(s: string): boolean {
  let bad = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if ((c < 32 && c !== 9 && c !== 10 && c !== 13) || c === 127) bad++;
  }
  return bad * 10 <= s.length;
}

/** The rows to render for a scroll position: [first, end) with overscan. */
export function windowRange(scrollTop: number, height: number, rowH: number, n: number, overscan = 8): [number, number] {
  const first = Math.max(0, Math.floor(scrollTop / rowH) - overscan);
  const end = Math.min(n, Math.ceil((scrollTop + height) / rowH) + overscan);
  return [first, Math.max(first, end)];
}
