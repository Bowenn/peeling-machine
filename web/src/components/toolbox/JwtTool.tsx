// JWT tool (B4): header, payload and claims, decoded for reading only. The
// signature is never verified and the token never leaves the page.
import { useMemo, useRef } from 'react';
import { useNow } from '../../useNow';
import { JsonViewer } from '../viewers/JsonViewer';
import { CopyButton, Msg, Section, SourceChip } from './Toolbox';
import { REGISTERED, decodeJwt, extractToken, type ClaimRow, type DecodedJwt } from './jwt';
import type { Toolbox } from './toolboxState';
import { Icon } from '../../views/icons';

const ALG_NAMES: Record<string, string> = {
  HS256: 'HMAC-SHA256',
  HS384: 'HMAC-SHA384',
  HS512: 'HMAC-SHA512',
  RS256: 'RSA-SHA256',
  RS384: 'RSA-SHA384',
  RS512: 'RSA-SHA512',
  ES256: 'ECDSA P-256',
  ES384: 'ECDSA P-384',
  ES512: 'ECDSA P-521',
  PS256: 'RSA-PSS-SHA256',
  EdDSA: 'Ed25519',
};

export function JwtTool({ api }: { api: Toolbox }) {
  const st = api.state.jwt;
  // The status pill and relative times re-render every 30 s.
  const now = useNow(!!st.input, 30_000);
  const r = useMemo(() => (st.input.trim() ? decodeJwt(st.input, now) : null), [st.input, now]);
  const headerRef = useRef<HTMLDivElement>(null);
  const token = extractToken(st.input);
  const stripped = /^\s*(authorization\s*:\s*)?bearer\s/i.test(st.input) ? 'Bearer removed' : undefined;
  const source = st.source ? { ...st.source, note: st.source.note ?? stripped } : stripped ? { note: stripped } : undefined;

  return (
    <>
      <Section label="Token" note={r && !r.ok && r.jwe ? '5 parts' : undefined}>
        <TokenInput value={st.input} bad={!!r && !r.ok && !r.jwe} warn={!!r && ((!r.ok && !!r.jwe) || (r.ok && r.jwt.alg?.toLowerCase() === 'none'))} onChange={(input) => api.setJwt({ input, source: undefined })} />
        <div className="tb-meta">
          {st.input ? <SourceChip source={source} /> : <span>Paste a token, a Bearer header or a cookie value.</span>}
          <span className="tb-sp" />
          {st.input && <span>{token.length} chars</span>}
        </div>
        {r && !r.ok && !r.jwe && !r.part && <Msg kind="err">Not a JWT: {r.error.replace(/^a JWT has /, 'expected ').replace('; this has', ', found')}.</Msg>}
      </Section>

      {r && !r.ok && r.part && (
        <Section label="">
          <div className="tb-errband">
            <Icon name="alert" size={12} />
            <span>
              <b>Part {r.part === 'header' ? 1 : r.part === 'payload' ? 2 : 3} ({r.part}) isn’t valid.</b> {r.error.replace(/^\w+: /, '')}
              {r.part !== 'header' && '. The header (part 1) decodes fine.'}
            </span>
          </div>
        </Section>
      )}

      {r && !r.ok && r.jwe && (
        <Section label="">
          <div className="tb-warnband">
            <Icon name="lockOpen" size={12} />
            <span>
              <b>Encrypted token (JWE):</b> the payload can’t be read without the key. Only the protected header is shown.
            </span>
          </div>
          {r.jwe.header && (
            <div className="tb-row tb-mt8 tb-wrap">
              {Object.entries(r.jwe.header).map(([k, v]) => (
                <span key={k} className="tb-mchip">
                  <span className="tb-d">{k}</span>
                  {typeof v === 'string' ? v : JSON.stringify(v)}
                </span>
              ))}
            </div>
          )}
        </Section>
      )}

      {r?.ok && <Decoded jwt={r.jwt} now={now} headerRef={headerRef} />}
      {!st.input && (
        <Section label="">
          <div className="tb-obody dim tb-empty">
            Header, payload and claims appear here. <span className="tb-jh">Header</span>, <span className="tb-jp">payload</span> and{' '}
            <span className="tb-js">signature</span> keep one colour each.
          </div>
        </Section>
      )}
    </>
  );
}

function Decoded({ jwt, now, headerRef }: { jwt: DecodedJwt; now: number; headerRef: React.RefObject<HTMLDivElement | null> }) {
  const exp = jwt.claims.find((c) => c.name === 'exp')?.date;
  const nbf = jwt.claims.find((c) => c.name === 'nbf')?.date ?? jwt.claims.find((c) => c.name === 'iat')?.date;
  const pill =
    jwt.status === 'expired' ? (
      <span className="tb-pill r">
        <i />
        Expired · {exp?.relative}
      </span>
    ) : jwt.status === 'not-yet-valid' ? (
      <span className="tb-pill y">
        <i />
        Not yet valid · starts {nbf?.relative}
      </span>
    ) : jwt.status === 'active' ? (
      <span className="tb-pill g">
        <i />
        Active · expires {exp?.relative}
      </span>
    ) : (
      <span className="tb-pill d">
        <i />
        No expiry
      </span>
    );
  const none = jwt.alg?.toLowerCase() === 'none';
  const claims = jwt.claims.filter((c) => REGISTERED.has(c.name));
  const zone = new Intl.DateTimeFormat('en-US', { timeZoneName: 'short' }).formatToParts(new Date(now)).find((p) => p.type === 'timeZoneName')?.value;
  const otherWarnings = jwt.warnings.filter((w) => !w.startsWith('alg "none"'));

  return (
    <>
      <Section label="" className="tb-sec-status">
        {none && (
          <div className="tb-warnband tb-mb8">
            <Icon name="tri" size={12} />
            <span>
              <b>alg: none.</b> This token has no signature, so anyone can write one. A server should never accept it.
            </span>
          </div>
        )}
        <div className="tb-row tb-wrap">
          {pill}
          {jwt.alg && (
            <span className={none ? 'tb-mchip o' : 'tb-mchip'}>
              <span className="tb-d">alg</span>
              {jwt.alg}
            </span>
          )}
          {typeof jwt.header.typ === 'string' && (
            <span className="tb-mchip">
              <span className="tb-d">typ</span>
              {jwt.header.typ}
            </span>
          )}
          {typeof jwt.header.kid === 'string' && (
            <span className="tb-mchip">
              <span className="tb-d">kid</span>
              {jwt.header.kid}
            </span>
          )}
          <span className="tb-sp" />
          <button type="button" className="tb-link" onClick={() => headerRef.current?.scrollIntoView({ block: 'start', behavior: 'smooth' })}>
            header, signature ↓
          </button>
        </div>
        {jwt.status === 'not-yet-valid' && (
          <div className="tb-hint">Your clock says {new Date(now).toLocaleTimeString()}. Clock skew between machines can cause this.</div>
        )}
        {jwt.status === 'no-expiry' && typeof jwt.payload === 'object' && (
          <div className="tb-hint">
            No <code>exp</code> claim: this token never expires on its own.
          </div>
        )}
        {otherWarnings.map((w) => (
          <Msg key={w} kind="warn">
            {w}
          </Msg>
        ))}
      </Section>

      {claims.length > 0 && (
        <Section label="Claims" note={`${zone ?? 'local'} · hover a time for UTC`}>
          <table className="tb-ct">
            <thead>
              <tr>
                <th>Claim</th>
                <th>Value</th>
                <th className="rt">When</th>
              </tr>
            </thead>
            <tbody>
              {claims.map((c) => (
                <ClaimTr key={c.name} c={c} now={now} />
              ))}
            </tbody>
          </table>
        </Section>
      )}

      <Section
        label="Payload"
        note={<CopyButton text={jwt.payloadText} label="Copy payload" />}
      >
        <div className="tb-out">
          <div className="tb-obody tb-json">{typeof jwt.payload === 'string' ? jwt.payload : <JsonViewer text={jwt.payloadText} bare />}</div>
        </div>
      </Section>

      <div ref={headerRef}>
        <Section label="Header" note={<CopyButton text={JSON.stringify(jwt.header, null, 2)} label="Copy header" />}>
          <div className="tb-out">
            <div className="tb-obody tb-json">
              <JsonViewer text={JSON.stringify(jwt.header)} bare />
            </div>
          </div>
        </Section>
      </div>

      <Section label="Signature" note={jwt.signature.b64 ? <CopyButton text={jwt.signature.b64} label="Copy signature" /> : undefined}>
        <div className="tb-row tb-wrap">
          <span className="tb-mchip">
            <span className="tb-d">alg</span>
            {jwt.alg ?? '?'}
            {jwt.alg && ALG_NAMES[jwt.alg] ? ` (${ALG_NAMES[jwt.alg]})` : ''}
          </span>
          <span className="tb-mchip">
            <span className="tb-d">length</span>
            {jwt.signature.bytes} bytes
          </span>
          <span className="tb-pill d">
            <i />
            Not verified
          </span>
        </div>
        {jwt.signature.b64 && <div className="tb-sigbox tb-mt8 tb-js">{jwt.signature.b64}</div>}
        <div className="tb-hint">The key isn’t known here, so the signature is shown, never checked.</div>
      </Section>
    </>
  );
}

function ClaimTr({ c, now }: { c: ClaimRow; now: number }) {
  if (!c.date) {
    return (
      <tr>
        <td className="c" title={c.note}>
          {c.name}
        </td>
        <td className="v" colSpan={2}>
          {typeof c.value === 'string' ? c.value : JSON.stringify(c.value)}
        </td>
      </tr>
    );
  }
  const d = new Date(c.date.ms);
  const local = d.toLocaleString('en-US', { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit', second: '2-digit' });
  const future = c.date.ms > now;
  const tone = c.name === 'exp' ? (future ? 'g' : 'r') : c.name === 'nbf' && future ? 'y' : '';
  return (
    <tr>
      <td className="c" title={c.note}>
        {c.name}
      </td>
      <td className="v" title={`${d.toISOString()} · ${c.value}`}>
        {local}
      </td>
      <td className={`rt ${tone}`}>{c.date.relative}</td>
    </tr>
  );
}

// A textarea over a coloured copy of its text: header orange, payload
// purple, signature blue. The two layers share font, padding and wrapping.
function TokenInput({ value, onChange, bad, warn }: { value: string; onChange: (v: string) => void; bad: boolean; warn: boolean }) {
  const back = useRef<HTMLDivElement>(null);
  const parts = value.split('.');
  const colors = ['tb-jh', 'tb-jp', 'tb-js', 'tb-jp', 'tb-js'];
  return (
    <div className={`tb-tok ${bad ? 'bad' : ''} ${warn ? 'warn' : ''}`}>
      <div className="tb-tok-back" ref={back} aria-hidden="true">
        {parts.map((p, i) => (
          <span key={i}>
            {i > 0 && <span className="tb-jd">.</span>}
            <span className={colors[i] ?? ''}>{p}</span>
          </span>
        ))}
        {'\n'}
      </div>
      <textarea
        className="tb-tok-front"
        spellCheck={false}
        placeholder="eyJhbGciOi…"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onScroll={(e) => {
          if (back.current) back.current.scrollTop = e.currentTarget.scrollTop;
        }}
        aria-label="JWT"
      />
    </div>
  );
}
