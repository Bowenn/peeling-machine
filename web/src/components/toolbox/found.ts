// "Found in #N" (B4): the values in an exchange the toolbox can decode:
// JWTs, base64 and percent-encoded strings, timestamps. From headers, the
// query string and JSON bodies. Pure; the drawer lists them and a click
// loads one into its tool.
import { base64ToBytes, utf8Tolerant } from '../../body';
import { t as tr } from '../../i18n';
import type { DecodedExchange, Exchange, HeaderPair } from '../../types';
import { detect, type Codec } from './codec';
import { extractToken, looksLikeJwt } from './jwt';
import { looksLikeTimestamp, type TsKind } from './timestamp';

export type ToolName = 'codec' | 'jwt' | 'time';

export interface FoundValue {
  tool: ToolName;
  where: 'request' | 'response';
  path: string; // "Authorization", "$.cursor", "query string"
  value: string; // what gets loaded into the tool
  codec?: Codec; // codec tool: the likely codec
  tsKind?: TsKind; // time tool: the detected kind
}

const MAX_PER_TOOL = 20;
const MAX_NODES = 5000; // JSON nodes walked per body
const MAX_BODY = 512 * 1024;

function bodyText(ex: Exchange | DecodedExchange, which: 'req' | 'resp'): string | null {
  const dec = (ex as DecodedExchange)[which === 'req' ? 'req_decoded' : 'resp_decoded'];
  const b64 = dec && !dec.error && dec.encoding && dec.encoding !== 'identity' ? dec.body : which === 'req' ? ex.req_body : ex.resp_body;
  if (!b64) return null;
  const bytes = base64ToBytes(b64);
  if (!bytes.length || bytes.length > MAX_BODY) return null;
  return utf8Tolerant(bytes);
}

function keyPath(parent: string, key: string | number): string {
  if (typeof key === 'number') return `${parent}[${key}]`;
  return /^[A-Za-z_$][\w$]*$/.test(key) ? `${parent}.${key}` : `${parent}[${JSON.stringify(key)}]`;
}

// What a single string or number is, if anything the toolbox can decode.
export function classify(v: unknown): Omit<FoundValue, 'where' | 'path'> | null {
  const ts = looksLikeTimestamp(v);
  if (ts) return { tool: 'time', value: String(v), tsKind: ts };
  if (typeof v !== 'string' || v.length < 8 || v.length > 64 * 1024) return null;
  if (looksLikeJwt(v)) return { tool: 'jwt', value: extractToken(v) };
  if (/^https?:\/\//i.test(v) && !/%[0-9a-fA-F]{2}/.test(v)) return null; // a plain URL
  const g = detect(v)[0];
  if (!g) return null;
  if ((g.codec === 'url' || g.codec === 'url-form') && g.score >= 10) return { tool: 'codec', value: v, codec: g.codec };
  if ((g.codec === 'base64' || g.codec === 'base64url') && g.score >= 7 && v.replace(/\s/g, '').length >= 12) {
    return { tool: 'codec', value: v, codec: g.codec };
  }
  return null;
}

function fromHeaders(headers: HeaderPair[] | undefined, where: FoundValue['where'], out: FoundValue[]) {
  for (const [name, value] of headers ?? []) {
    const n = name.toLowerCase();
    if (n === 'authorization' || n === 'proxy-authorization') {
      if (looksLikeJwt(value)) out.push({ tool: 'jwt', where, path: name, value: extractToken(value) });
      else {
        const basic = /^basic\s+(\S+)$/i.exec(value);
        if (basic) out.push({ tool: 'codec', where, path: name, value: basic[1], codec: 'base64' });
      }
    } else if (n === 'cookie' || n === 'set-cookie') {
      const pairs = n === 'cookie' ? value.split(/;\s*/) : [value.split(';')[0]];
      for (const p of pairs) {
        const i = p.indexOf('=');
        if (i <= 0) continue;
        const c = classify(p.slice(i + 1));
        if (c && c.tool !== 'time') out.push({ ...c, where, path: `${name} · ${p.slice(0, i)}` });
      }
    } else if (n === 'date' || n === 'expires' || n === 'last-modified') {
      const c = classify(value);
      if (c?.tool === 'time') out.push({ ...c, where, path: name });
    } else if (n.startsWith('x-') || n === 'link') {
      const c = classify(value);
      if (c) out.push({ ...c, where, path: name });
    }
  }
}

function fromJson(v: unknown, path: string, where: FoundValue['where'], out: FoundValue[], budget: { n: number }) {
  if (budget.n-- <= 0) return;
  if (Array.isArray(v)) v.forEach((x, i) => fromJson(x, keyPath(path, i), where, out, budget));
  else if (v && typeof v === 'object') {
    for (const [k, x] of Object.entries(v)) fromJson(x, keyPath(path, k), where, out, budget);
  } else {
    const c = classify(v);
    if (c) out.push({ ...c, where, path });
  }
}

function fromBody(ex: Exchange | DecodedExchange, which: 'req' | 'resp', out: FoundValue[]) {
  const text = bodyText(ex, which);
  if (!text) return;
  const t = text.trim();
  const where = which === 'req' ? 'request' : 'response';
  if (t.startsWith('{') || t.startsWith('[')) {
    try {
      fromJson(JSON.parse(t), '$', where, out, { n: MAX_NODES });
    } catch {
      /* not JSON */
    }
  } else if (which === 'req' && /^[^=&\s]+=[^&\s]*(&[^=&\s]+=[^&\s]*)*$/.test(t) && /%[0-9a-fA-F]{2}|\+/.test(t)) {
    out.push({ tool: 'codec', where, path: tr('toolbox.found.form-body'), value: t, codec: 'url-form' });
  }
}

// Every decodable value in an exchange, request first, at most 20 per tool,
// without repeating a value.
export function findValues(ex: Exchange | DecodedExchange): FoundValue[] {
  const all: FoundValue[] = [];
  fromHeaders(ex.req_headers, 'request', all);
  const q = ex.path.indexOf('?');
  if (q >= 0 && /%[0-9a-fA-F]{2}|\+/.test(ex.path.slice(q + 1))) {
    all.push({ tool: 'codec', where: 'request', path: tr('toolbox.found.query-string'), value: ex.path.slice(q + 1), codec: 'url' });
  }
  fromBody(ex, 'req', all);
  fromHeaders(ex.resp_headers, 'response', all);
  fromBody(ex, 'resp', all);

  const seen = new Set<string>();
  const count: Record<ToolName, number> = { codec: 0, jwt: 0, time: 0 };
  return all.filter((f) => {
    const k = `${f.tool}\0${f.value}`;
    if (seen.has(k) || count[f.tool] >= MAX_PER_TOOL) return false;
    seen.add(k);
    count[f.tool]++;
    return true;
  });
}
