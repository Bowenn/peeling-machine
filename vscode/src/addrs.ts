// The address file a `peeling-machine run --addr-file` writes once both of
// its ports listen (internal/proxyenv/addrs.go, docs/ci.md), and the
// loopback rules the extension applies before it talks to an instance.
// No vscode import: unit-tested with vitest.

import * as path from 'node:path';

/** What an instance says about itself. Never holds the API token. */
export interface Addrs {
  proxy: string;
  proxy_url: string;
  socks5_url?: string;
  /** Absent when the instance runs without an API (record --no-api). */
  api?: string;
  api_url?: string;
  ca_dir: string;
  ca_cert: string;
  ca_bundle?: string;
  token_file?: string;
  pid?: number;
}

const stringFields = [
  'proxy',
  'proxy_url',
  'socks5_url',
  'api',
  'api_url',
  'ca_dir',
  'ca_cert',
  'ca_bundle',
  'token_file',
] as const;

/**
 * parseAddrs reads an address file's text. It is strict about what the
 * extension relies on (proxy, the CA, http URLs) and ignores fields it does
 * not know, so a newer instance's file still reads.
 */
export function parseAddrs(text: string, source: string): Addrs {
  let raw: unknown;
  try {
    raw = JSON.parse(text);
  } catch (e) {
    throw new Error(`${source}: not JSON (${(e as Error).message})`);
  }
  if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) {
    throw new Error(`${source}: not a JSON object`);
  }
  const o = raw as Record<string, unknown>;
  const a: Partial<Addrs> = {};
  for (const k of stringFields) {
    const v = o[k];
    if (v === undefined || v === null || v === '') continue;
    if (typeof v !== 'string') throw new Error(`${source}: "${k}" is not a string`);
    a[k] = v;
  }
  if (o.pid !== undefined && o.pid !== null) {
    if (typeof o.pid !== 'number' || !Number.isInteger(o.pid) || o.pid <= 0) {
      throw new Error(`${source}: "pid" is not a process id`);
    }
    a.pid = o.pid;
  }
  if (!a.proxy || !a.proxy_url) throw new Error(`${source}: no proxy address`);
  if (!a.ca_dir || !a.ca_cert) throw new Error(`${source}: no CA`);
  for (const k of ['proxy_url', 'api_url'] as const) {
    const v = a[k];
    if (v !== undefined && !isHttpUrl(v)) throw new Error(`${source}: "${k}" is not an http:// URL`);
  }
  if (a.api_url && !a.token_file) throw new Error(`${source}: an API without a token file`);
  return a as Addrs;
}

function isHttpUrl(s: string): boolean {
  try {
    const u = new URL(s);
    return u.protocol === 'http:' && u.host !== '';
  } catch {
    return false;
  }
}

/** splitHostPort splits "host:port" / "[v6]:port" like Go's net.SplitHostPort. */
export function splitHostPort(addr: string): { host: string; port: string } | undefined {
  const m = /^\[([^\]]*)\]:(\d*)$/.exec(addr) ?? /^([^:]*):(\d*)$/.exec(addr);
  if (!m) return undefined;
  return { host: m[1], port: m[2] };
}

function joinHostPort(host: string, port: string): string {
  return host.includes(':') ? `[${host}]:${port}` : `${host}:${port}`;
}

/** dialAddr mirrors proxyenv.DialAddr: a wildcard host becomes 127.0.0.1. */
export function dialAddr(addr: string): string {
  const hp = splitHostPort(addr);
  if (!hp) return addr;
  const h = hp.host;
  if (h === '' || h === '0.0.0.0' || h === '::' || /^0+(\.0+){3}$/.test(h)) {
    return joinHostPort('127.0.0.1', hp.port);
  }
  return addr;
}

/**
 * defaultAddrs describes an instance started without --addr-file (the
 * defaults of `run`: 127.0.0.1:8080 / :9090, ~/.peeling-machine), the way
 * proxyenv.NewAddrs would. The bundle is left to `env`, which checks it.
 */
export function defaultAddrs(proxyAddr: string, apiAddr: string, caDir: string): Addrs {
  const p = dialAddr(proxyAddr);
  return {
    proxy: proxyAddr,
    proxy_url: `http://${p}`,
    socks5_url: `socks5h://${p}`,
    api: apiAddr,
    api_url: `http://${dialAddr(apiAddr)}`,
    ca_dir: caDir,
    ca_cert: path.join(caDir, 'ca.crt'),
    token_file: path.join(caDir, 'api-token'),
  };
}

/** isLoopbackHost: localhost, 127.0.0.0/8, ::1 (and its IPv4-mapped forms). */
export function isLoopbackHost(host: string): boolean {
  const h = host.replace(/^\[|\]$/g, '').replace(/\.$/, '').toLowerCase();
  if (h === 'localhost' || h.endsWith('.localhost')) return true;
  if (/^127(\.\d{1,3}){3}$/.test(h)) return h.split('.').every((p) => Number(p) <= 255);
  if (h === '::1' || /^(0{0,4}:){7}0{0,3}1$/.test(h)) return true;
  const mapped = /^::ffff:(127(?:\.\d{1,3}){3})$/.exec(h);
  return mapped !== null && isLoopbackHost(mapped[1]);
}

/** urlHost is the hostname of an http URL, or undefined. */
function urlHost(u: string): string | undefined {
  try {
    return new URL(u).hostname;
  } catch {
    return undefined;
  }
}

/**
 * nonLoopback lists the addresses of a that leave this machine: the
 * extension sends the bearer token to api_url and routes programs to
 * proxy_url, so by default both must be loopback.
 */
export function nonLoopback(a: Addrs): string[] {
  const out: string[] = [];
  for (const u of [a.proxy_url, a.api_url]) {
    if (u === undefined) continue;
    const h = urlHost(u);
    if (h === undefined || !isLoopbackHost(h)) out.push(u);
  }
  return out;
}

/** port is the port of an address ("" when there is none). */
export function portOf(addr: string): string {
  return splitHostPort(addr)?.port ?? '';
}

/**
 * guiUrl is the GUI's address with a filter in ?q= (the GUI's own URL
 * form, web/src/filterState.ts), percent-encoded so that &, #, + and %
 * in the filter survive.
 */
export function guiUrl(base: string, filter: string): string {
  const b = base.replace(/\/+$/, '') + '/';
  return filter ? `${b}?q=${encodeURIComponent(filter)}` : b;
}
