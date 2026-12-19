import { describe, expect, it } from 'vitest';
import { encode } from './codec';
import { decodeJwt, extractToken, looksLikeJwt } from './jwt';

// The sample token from the B4 brief (HS256 with a dummy secret).
const SAMPLE =
  'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCIsImtpZCI6ImRldi0yMDI2LTEyIn0.eyJzdWIiOiJ1XzhmMmMiLCJuYW1lIjoiRGV2IFVzZXIiLCJlbWFpbCI6ImRldkBleGFtcGxlLnRlc3QiLCJyb2xlcyI6WyJhZG1pbiIsImJpbGxpbmciXSwiaXNzIjoiaHR0cHM6Ly9hdXRoLmV4YW1wbGUudGVzdCIsImF1ZCI6InBlZWxpbmctZGVtbyIsImlhdCI6MTc5NzM3NDQyNiwibmJmIjoxNzk3Mzc0NDI2LCJleHAiOjE3OTczNzUzMjZ9.TQV_aAaUaIKPzSnyhucMVHhWKwaoHME3Mxl7Nk0NEJ8';
const IAT = 1797374426 * 1000;
const EXP = 1797375326 * 1000;

const b64u = (v: unknown) => encode('base64url', typeof v === 'string' ? v : JSON.stringify(v));
const make = (h: unknown, p: unknown, sig = 'c2ln') => `${b64u(h)}.${b64u(p)}.${sig}`;

describe('decodeJwt', () => {
  it('decodes the sample', () => {
    const r = decodeJwt(SAMPLE, IAT + 60_000, 'UTC');
    if (!r.ok) throw new Error(r.error);
    const j = r.jwt;
    expect(j.header).toEqual({ alg: 'HS256', typ: 'JWT', kid: 'dev-2026-12' });
    expect(j.alg).toBe('HS256');
    expect(j.payload).toMatchObject({ sub: 'u_8f2c', roles: ['admin', 'billing'], aud: 'peeling-demo' });
    expect(j.signature.bytes).toBe(32);
    expect(j.status).toBe('active');
    expect(j.warnings).toEqual([]);
    // Registered claims first, in a fixed order; the rest as they came.
    expect(j.claims.map((c) => c.name)).toEqual(['iss', 'sub', 'aud', 'iat', 'nbf', 'exp', 'name', 'email', 'roles']);
    const exp = j.claims.find((c) => c.name === 'exp')!;
    expect(exp.note).toBe('expires at');
    expect(exp.date).toEqual({ ms: EXP, local: '2026-12-15 22:55:26.000 UTC', relative: 'in 14 min' });
    expect(j.claims.find((c) => c.name === 'iat')!.date!.relative).toBe('1 min ago');
  });

  it('computes the status from the clock', () => {
    expect(decodeJwt(SAMPLE, EXP + 1).ok && (decodeJwt(SAMPLE, EXP + 1) as { jwt: { status: string } }).jwt.status).toBe('expired');
    const early = decodeJwt(SAMPLE, IAT - 10_000);
    expect(early.ok && early.jwt.status).toBe('not-yet-valid');
    const future = decodeJwt(make({ alg: 'HS256' }, { iat: IAT / 1000 + 120 }), IAT);
    expect(future.ok && future.jwt.status).toBe('not-yet-valid');
    const skew = decodeJwt(make({ alg: 'HS256' }, { iat: IAT / 1000 + 30 }), IAT);
    expect(skew.ok && skew.jwt.status).toBe('no-expiry');
    const noExp = decodeJwt(make({ alg: 'HS256' }, { sub: 'x' }), IAT);
    expect(noExp.ok && noExp.jwt.status).toBe('no-expiry');
  });

  it('accepts a header value, a cookie or quotes', () => {
    for (const s of [`Bearer ${SAMPLE}`, `Authorization: Bearer ${SAMPLE}`, `session=${SAMPLE}`, `"${SAMPLE}"`, ` ${SAMPLE}\n`]) {
      expect(extractToken(s)).toBe(SAMPLE);
      expect(decodeJwt(s, IAT).ok).toBe(true);
    }
  });

  it('warns about alg none, missing alg and bad time claims', () => {
    const none = decodeJwt(make({ alg: 'none' }, { exp: 'soon' }, ''), IAT);
    expect(none.ok && none.jwt.warnings).toEqual(['alg "none": the token is unsigned', '"exp" is not a number of seconds']);
    const noAlg = decodeJwt(make({ typ: 'JWT' }, {}), IAT);
    expect(noAlg.ok && noAlg.jwt.warnings).toEqual(['header has no "alg"']);
    const emptySig = decodeJwt(make({ alg: 'RS256' }, {}, ''), IAT);
    expect(emptySig.ok && emptySig.jwt.warnings).toEqual(['signature is empty']);
  });

  it('keeps a non-JSON payload as text', () => {
    const r = decodeJwt(`${b64u({ alg: 'HS256' })}.${b64u('just text')}.c2ln`, IAT);
    expect(r.ok && r.jwt.payload).toBe('just text');
    expect(r.ok && r.jwt.warnings).toEqual(['payload is not JSON']);
  });

  it('says which part is broken', () => {
    expect(decodeJwt('abc.def', IAT)).toMatchObject({ ok: false, error: expect.stringContaining('has 2') });
    expect(decodeJwt(`!!.${b64u({})}.x`, IAT)).toMatchObject({ ok: false, part: 'header' });
    expect(decodeJwt(`${b64u('[1]')}.${b64u({})}.x`, IAT)).toMatchObject({ ok: false, part: 'header' });
    expect(decodeJwt(`${b64u({ alg: 'x' })}.%%%.x`, IAT)).toMatchObject({ ok: false, part: 'payload' });
    expect(decodeJwt(`${b64u({ alg: 'x' })}.${b64u({})}.a+b`, IAT)).toMatchObject({ ok: false, part: 'signature' });
    expect(decodeJwt('', IAT)).toMatchObject({ ok: false, error: 'empty' });
    // a payload cut off mid-way
    expect(decodeJwt('eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1Xzh.abc', IAT)).toMatchObject({ ok: false, part: 'payload', error: expect.stringContaining('not valid JSON') });
  });

  it('recognises an encrypted token', () => {
    expect(decodeJwt('eyJhbGciOiJSU0EtT0FFUCJ9.a.b.c.d', IAT)).toMatchObject({ ok: false, jwe: { header: { alg: 'RSA-OAEP' } } });
    expect(decodeJwt('!!.a.b.c.d', IAT)).toMatchObject({ ok: false, jwe: { header: undefined } });
  });
});

describe('looksLikeJwt', () => {
  it('spots tokens in header values', () => {
    expect(looksLikeJwt(SAMPLE)).toBe(true);
    expect(looksLikeJwt(`Bearer ${SAMPLE}`)).toBe(true);
  });

  it('ignores other dotted values', () => {
    expect(looksLikeJwt('api.github.com')).toBe(false);
    expect(looksLikeJwt('eyJhIjoxfQ.eyJhIjoxfQ.x')).toBe(false); // header without alg
    expect(looksLikeJwt('Basic dXNlcjpwYXNz')).toBe(false);
  });
});
