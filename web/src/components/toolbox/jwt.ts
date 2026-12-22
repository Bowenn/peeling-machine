// JWT decode for the toolbox (B4). Decodes the header and payload for
// reading only: the signature is never verified and the token never leaves
// the page.
import { t, type Key } from '../../i18n';
import { decodeBase64 } from './codec';
import { formatLocal, relativeTime } from './timestamp';

export type JwtStatus = 'active' | 'expired' | 'not-yet-valid' | 'no-expiry';

export interface ClaimRow {
  name: string;
  value: unknown;
  // Registered time claims (exp, iat, nbf, auth_time) with a numeric value.
  date?: { ms: number; local: string; relative: string };
  note?: string; // what the claim means, for a tooltip
}

export interface DecodedJwt {
  token: string; // the token as decoded, prefix stripped
  header: Record<string, unknown>;
  payload: unknown; // usually an object; a JWS may carry any JSON (or text)
  payloadText: string; // the payload as text, for copying
  signature: { b64: string; bytes: number };
  alg?: string;
  claims: ClaimRow[];
  status: JwtStatus;
  warnings: string[];
}

export type JwtPart = 'header' | 'payload' | 'signature';

export type JwtResult =
  | { ok: true; jwt: DecodedJwt }
  | {
      ok: false;
      error: string;
      part?: JwtPart;
      detail?: string; // with part: the error without the part's prefix
      parts?: number; // not three parts: how many there are
      jwe?: { header?: Record<string, unknown> };
    };

const TIME_CLAIMS = new Set(['exp', 'iat', 'nbf', 'auth_time']);

const CLAIM_NOTES: Record<string, Key> = {
  iss: 'toolbox.jwt.claim.iss',
  sub: 'toolbox.jwt.claim.sub',
  aud: 'toolbox.jwt.claim.aud',
  exp: 'toolbox.jwt.claim.exp',
  nbf: 'toolbox.jwt.claim.nbf',
  iat: 'toolbox.jwt.claim.iat',
  jti: 'toolbox.jwt.claim.jti',
  auth_time: 'toolbox.jwt.claim.auth-time',
  azp: 'toolbox.jwt.claim.azp',
  scope: 'toolbox.jwt.claim.scope',
  nonce: 'toolbox.jwt.claim.nonce',
};

const PART_ERROR: Record<JwtPart, Key> = {
  header: 'toolbox.jwt.err.header',
  payload: 'toolbox.jwt.err.payload',
  signature: 'toolbox.jwt.err.signature',
};

// A broken part: the message with the part's prefix, and without it.
function partError(part: JwtPart, detail: string): JwtResult {
  return { ok: false, part, detail, error: t(PART_ERROR[part], { error: detail }) };
}

const ORDER = ['iss', 'sub', 'aud', 'iat', 'nbf', 'exp', 'auth_time', 'jti'];

// Registered claims: shown in the claims table (the rest stay in the payload).
export const REGISTERED = new Set(ORDER);

// Strips what usually comes with a pasted token: an "Authorization:" header
// name, a "Bearer" scheme, quotes, a "name=" cookie prefix, whitespace.
export function extractToken(input: string): string {
  let s = input.trim();
  s = s.replace(/^authorization\s*:\s*/i, '');
  s = s.replace(/^bearer\s+/i, '');
  s = s.replace(/^["']|["'];?$/g, '');
  const cookie = /^[^=\s.]+=(.+)$/.exec(s);
  if (cookie && cookie[1].split('.').length >= 3) s = cookie[1];
  return s.replace(/\s+/g, '');
}

const B64URL_PART = /^[A-Za-z0-9_-]+$/;

// A cheap check for in-context hints (a header value, a cookie, a JSON
// string): three base64url parts whose header decodes to JSON with "alg".
export function looksLikeJwt(s: string): boolean {
  const t = extractToken(s);
  if (!/^eyJ/.test(t) || t.length > 64 * 1024) return false;
  const parts = t.split('.');
  if (parts.length !== 3 || !B64URL_PART.test(parts[0]) || !B64URL_PART.test(parts[1])) return false;
  const h = decodeJson(parts[0]);
  return h.ok && typeof h.value === 'object' && h.value !== null && 'alg' in h.value;
}

function decodeJson(part: string): { ok: true; value: unknown; text: string } | { ok: false; error: string } {
  if (!B64URL_PART.test(part)) return { ok: false, error: t('toolbox.jwt.err.not-base64url') };
  const r = decodeBase64(part);
  if (!r.ok) return { ok: false, error: r.error };
  if (r.text === null) return { ok: false, error: t('toolbox.jwt.err.not-utf8') };
  try {
    return { ok: true, value: JSON.parse(r.text), text: r.text };
  } catch {
    return { ok: false, error: t('toolbox.jwt.err.not-json') };
  }
}

export function decodeJwt(input: string, now: number, timeZone?: string): JwtResult {
  const token = extractToken(input);
  if (!token) return { ok: false, error: t('toolbox.jwt.err.empty') };
  const parts = token.split('.');
  if (parts.length === 5) {
    // Only the protected header (part 1) is readable.
    const h = decodeJson(parts[0]);
    const header = h.ok && h.value && typeof h.value === 'object' && !Array.isArray(h.value) ? (h.value as Record<string, unknown>) : undefined;
    return { ok: false, jwe: { header }, error: t('toolbox.jwt.err.jwe') };
  }
  if (parts.length !== 3) {
    return { ok: false, parts: parts.length, error: t('toolbox.jwt.err.parts', { n: parts.length }) };
  }
  const [h, p, sig] = parts;

  const header = decodeJson(h);
  if (!header.ok) return partError('header', header.error);
  if (typeof header.value !== 'object' || header.value === null || Array.isArray(header.value)) {
    return partError('header', t('toolbox.jwt.err.not-object'));
  }
  const hdr = header.value as Record<string, unknown>;

  // The payload of a JWS may be any bytes; JWTs carry a JSON claims set.
  let payload: unknown;
  let payloadText: string;
  const warnings: string[] = [];
  const pj = decodeJson(p);
  if (pj.ok) {
    payload = pj.value;
    payloadText = pj.text;
  } else {
    const raw = B64URL_PART.test(p) ? decodeBase64(p) : null;
    if (!raw?.ok || raw.text === null) return partError('payload', pj.error);
    // Text that starts like JSON but doesn't parse is a broken token, not a
    // text payload (usually cut off while copying).
    if (/^\s*[[{]/.test(raw.text)) {
      let why = t('toolbox.jwt.err.not-json');
      try {
        JSON.parse(raw.text);
      } catch (e) {
        why = t('toolbox.jwt.err.invalid-json', { error: (e as Error).message });
      }
      return partError('payload', why);
    }
    payload = raw.text;
    payloadText = raw.text;
    warnings.push(t('toolbox.jwt.warn.payload-not-json'));
  }

  if (sig && !B64URL_PART.test(sig)) return partError('signature', t('toolbox.jwt.err.not-base64url'));
  const sigBytes = sig ? decodeBase64(sig) : null;
  if (sigBytes && !sigBytes.ok) return partError('signature', sigBytes.error);

  const alg = typeof hdr.alg === 'string' ? hdr.alg : undefined;
  if (!alg) warnings.push(t('toolbox.jwt.warn.no-alg'));
  if (alg?.toLowerCase() === 'none') warnings.push(t('toolbox.jwt.warn.alg-none'));
  if (alg && alg.toLowerCase() !== 'none' && !sig) warnings.push(t('toolbox.jwt.warn.empty-signature'));

  const claims: ClaimRow[] = [];
  let status: JwtStatus = 'no-expiry';
  if (typeof payload === 'object' && payload !== null && !Array.isArray(payload)) {
    const obj = payload as Record<string, unknown>;
    const names = Object.keys(obj).sort((a, b) => rank(a) - rank(b));
    for (const name of names) {
      const value = obj[name];
      const row: ClaimRow = { name, value };
      if (Object.prototype.hasOwnProperty.call(CLAIM_NOTES, name)) row.note = t(CLAIM_NOTES[name]);
      if (TIME_CLAIMS.has(name)) {
        if (typeof value === 'number' && Number.isFinite(value)) {
          const ms = value * 1000;
          row.date = { ms, local: formatLocal(new Date(ms), timeZone), relative: relativeTime(ms, now) };
        } else {
          warnings.push(t('toolbox.jwt.warn.time-not-number', { name }));
        }
      }
      claims.push(row);
    }
    const exp = typeof obj.exp === 'number' ? obj.exp * 1000 : undefined;
    const nbf = typeof obj.nbf === 'number' ? obj.nbf * 1000 : undefined;
    const iat = typeof obj.iat === 'number' ? obj.iat * 1000 : undefined;
    // Without nbf, an iat more than 60 s ahead counts too (clock skew).
    if ((nbf !== undefined && nbf > now) || (nbf === undefined && iat !== undefined && iat > now + 60_000)) status = 'not-yet-valid';
    else if (exp !== undefined) status = exp <= now ? 'expired' : 'active';
  }

  return {
    ok: true,
    jwt: {
      token,
      header: hdr,
      payload,
      payloadText,
      signature: { b64: sig, bytes: sigBytes?.ok ? sigBytes.bytes.length : 0 },
      alg,
      claims,
      status,
      warnings,
    },
  };
}

function rank(name: string): number {
  const i = ORDER.indexOf(name);
  return i < 0 ? ORDER.length : i;
}
