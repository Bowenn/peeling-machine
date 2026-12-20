// The parts of the API's Exchange (docs/api.md) the extension shows: tree
// labels and a read-only text rendering of one exchange. No vscode import:
// unit-tested with vitest.

export type Kind = 'http' | 'ws' | 'tcp' | 'udp';

export interface Decoded {
  encoding: string;
  body?: string;
  truncated?: boolean;
  error?: string;
}

export interface Message {
  from: 'client' | 'server';
  t_us: number;
  type?: string;
  size: number;
  data?: string;
  truncated?: boolean;
  compressed?: boolean;
  error?: string;
}

export interface Exchange {
  id: number;
  kind?: Kind | '';
  started_at: string;
  duration_ms?: number;
  scheme?: string;
  method?: string;
  host: string;
  path?: string;
  req_headers?: [string, string][];
  req_body?: string;
  req_truncated?: boolean;
  status?: number;
  resp_headers?: [string, string][];
  resp_body?: string;
  resp_truncated?: boolean;
  error?: string;
  replay_of?: number;
  imported?: boolean;
  state?: string;
  messages?: Message[];
  messages_truncated?: boolean;
  stream?: { client_bytes?: number; server_bytes?: number; client_messages?: number; server_messages?: number; sni?: string; passthrough?: boolean };
  req_size?: number;
  resp_size?: number;
  bodies_omitted?: boolean;
  req_decoded?: Decoded;
  resp_decoded?: Decoded;
}

export interface Page {
  exchanges: Exchange[];
  total?: number;
  store?: string;
}

export function kindOf(e: Exchange): Kind {
  return e.kind ? e.kind : 'http';
}

/** replayable: what POST /api/exchanges/{id}/replay accepts (not tcp / udp). */
export function replayable(e: Exchange): boolean {
  const k = kindOf(e);
  return k === 'http' || k === 'ws';
}

/** label is the tree row's main text: "GET example.com/path". */
export function label(e: Exchange): string {
  const k = kindOf(e);
  if (k === 'tcp' || k === 'udp') return `${k.toUpperCase()} ${e.host}`;
  const method = k === 'ws' ? 'WS' : e.method || '?';
  return `${method} ${hostOnly(e)}${e.path ?? ''}`;
}

/** hostOnly drops the default port for the scheme from host. */
function hostOnly(e: Exchange): string {
  const h = e.host;
  if ((e.scheme === 'https' && h.endsWith(':443')) || (e.scheme === 'http' && h.endsWith(':80'))) {
    return h.slice(0, h.lastIndexOf(':'));
  }
  return h;
}

/** description is the tree row's dim text: status, duration, size or state. */
export function description(e: Exchange): string {
  const parts: string[] = [];
  const k = kindOf(e);
  if (e.error) parts.push('failed');
  else if (e.state && e.state !== 'done') parts.push(e.state);
  else if (k === 'tcp' || k === 'udp') parts.push(streamSummary(e));
  else if (e.status) parts.push(String(e.status));
  if (e.state === 'done' && e.duration_ms !== undefined) parts.push(formatMs(e.duration_ms));
  if (e.replay_of) parts.push(`replay of #${e.replay_of}`);
  return parts.join(' · ');
}

export type Tone = 'ok' | 'redirect' | 'client' | 'server' | 'failed' | 'live' | 'stream';

export function tone(e: Exchange): Tone {
  if (e.error) return 'failed';
  if (e.state && e.state !== 'done') return 'live';
  const k = kindOf(e);
  if (k === 'tcp' || k === 'udp' || (k === 'ws' && e.status === 101)) return 'stream';
  const s = e.status ?? 0;
  if (s >= 500) return 'server';
  if (s >= 400) return 'client';
  if (s >= 300) return 'redirect';
  if (s >= 200) return 'ok';
  return 'failed';
}

function streamSummary(e: Exchange): string {
  const s = e.stream ?? {};
  const bytes = (s.client_bytes ?? 0) + (s.server_bytes ?? 0);
  return `${formatBytes(bytes)}${s.passthrough ? ' · passthrough' : ''}`;
}

export function formatMs(ms: number): string {
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(ms < 10_000 ? 2 : 1)} s`;
  return `${Math.floor(ms / 60_000)} min ${Math.round((ms % 60_000) / 1000)} s`;
}

export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
  return `${(n / 1024 / 1024).toFixed(1)} MiB`;
}

/** At most this many bytes of one body are rendered. */
export const renderCap = 256 * 1024;

/**
 * bodyText renders a base64 body: as text when it is UTF-8 without control
 * characters (pretty-printed when it is JSON), else as a hex dump.
 */
export function bodyText(b64: string | undefined): string {
  if (!b64) return '';
  const all = Buffer.from(b64, 'base64');
  const buf = all.subarray(0, renderCap);
  const more = all.length > renderCap ? `\n… ${formatBytes(all.length - renderCap)} more not shown` : '';
  const text = utf8(buf);
  if (text !== undefined) {
    const t = text.trim();
    if ((t.startsWith('{') || t.startsWith('[')) && more === '') {
      try {
        return JSON.stringify(JSON.parse(t), null, 2);
      } catch {
        /* not JSON after all */
      }
    }
    return text + more;
  }
  return hexDump(buf) + more;
}

function utf8(buf: Buffer): string | undefined {
  let s: string;
  try {
    s = new TextDecoder('utf-8', { fatal: true }).decode(buf);
  } catch {
    return undefined;
  }
  // Text, not binary: no control characters but tab, line breaks and form feed.
  return /[\u0000-\u0008\u000e-\u001f\u007f]/.test(s) ? undefined : s;
}

export function hexDump(buf: Uint8Array): string {
  const lines: string[] = [];
  for (let off = 0; off < buf.length; off += 16) {
    const row = buf.subarray(off, off + 16);
    const hex = Array.from(row, (b) => b.toString(16).padStart(2, '0')).join(' ');
    const ascii = Array.from(row, (b) => (b >= 0x20 && b < 0x7f ? String.fromCharCode(b) : '.')).join('');
    lines.push(`${off.toString(16).padStart(8, '0')}  ${hex.padEnd(47)}  ${ascii}`);
  }
  return lines.join('\n');
}

function headerLines(h: [string, string][] | undefined): string[] {
  return (h ?? []).map(([k, v]) => `${k}: ${v}`);
}

function bodySection(raw: string | undefined, decoded: Decoded | undefined, truncated: boolean | undefined): string[] {
  const out: string[] = [];
  if (decoded?.body !== undefined) {
    out.push(`[${decoded.encoding} decoded${decoded.error ? `, ${decoded.error}` : ''}${decoded.truncated ? ', cut at the decode cap' : ''}]`);
    out.push(bodyText(decoded.body));
  } else if (raw) {
    if (decoded?.error) out.push(`[${decoded.encoding}: ${decoded.error}; raw bytes below]`);
    out.push(bodyText(raw));
  }
  if (truncated) out.push('[captured body cut at the body cap]');
  return out;
}

/** render is the read-only document an exchange opens as (?decode=1 detail). */
export function render(e: Exchange): string {
  const k = kindOf(e);
  const out: string[] = [];
  const meta = [`#${e.id}`, k, e.started_at];
  if (e.duration_ms !== undefined) meta.push(formatMs(e.duration_ms));
  if (e.state && e.state !== 'done') meta.push(e.state);
  if (e.replay_of) meta.push(`replay of #${e.replay_of}`);
  if (e.imported) meta.push('imported');
  out.push(`# ${meta.join(' · ')}`);
  if (e.error) out.push(`# error: ${e.error}`);
  out.push('');

  if (k === 'tcp' || k === 'udp') {
    out.push(`${k.toUpperCase()} ${e.host}`);
    const s = e.stream ?? {};
    out.push(
      `client → server: ${formatBytes(s.client_bytes ?? 0)} in ${s.client_messages ?? 0} messages`,
      `server → client: ${formatBytes(s.server_bytes ?? 0)} in ${s.server_messages ?? 0} messages`,
    );
    if (s.passthrough) out.push(`TLS passthrough${s.sni ? ` (SNI ${s.sni})` : ''}: not decrypted`);
    out.push('', ...messageLines(e));
    return out.join('\n') + '\n';
  }

  const url = `${e.scheme ?? 'http'}://${hostOnly(e)}${e.path ?? ''}`;
  out.push(`${e.method ?? ''} ${url}`, ...headerLines(e.req_headers));
  const req = bodySection(e.req_body, e.req_decoded, e.req_truncated);
  if (req.length) out.push('', ...req);
  out.push('', '---', '');
  if (e.status) {
    out.push(`HTTP ${e.status}`, ...headerLines(e.resp_headers));
    const resp = bodySection(e.resp_body, e.resp_decoded, e.resp_truncated);
    if (resp.length) out.push('', ...resp);
  } else {
    out.push(e.error ? '(no response)' : '(no response yet)');
  }
  if (k === 'ws') out.push('', '---', '', ...messageLines(e));
  return out.join('\n') + '\n';
}

/** At most this many stream messages are rendered. */
export const messageCap = 500;

function messageLines(e: Exchange): string[] {
  const ms = e.messages ?? [];
  if (ms.length === 0) return [e.stream?.passthrough ? '' : '(no messages captured)'];
  const out: string[] = [];
  for (const [i, m] of ms.slice(0, messageCap).entries()) {
    const arrow = m.from === 'client' ? '→' : '←';
    const flags = [m.type, formatBytes(m.size), m.compressed ? 'inflated' : '', m.truncated ? 'cut' : '', m.error ? `error: ${m.error}` : '']
      .filter(Boolean)
      .join(', ');
    out.push(`${arrow} #${i + 1} +${formatMs(m.t_us / 1000)} (${flags})`);
    if (m.data) out.push(indent(bodyText(m.data)));
  }
  if (ms.length > messageCap) out.push(`… ${ms.length - messageCap} more messages not shown`);
  if (e.messages_truncated) out.push('[the message caps cut the capture]');
  return out;
}

function indent(s: string): string {
  return s
    .split('\n')
    .map((l) => '    ' + l)
    .join('\n');
}
