// JWT tool (B4): header, payload and claims, decoded for reading only. The
// signature is never verified and the token never leaves the page.
import { useMemo, useRef } from 'react';
import { useNow } from '../../useNow';
import { JsonViewer } from '../viewers/JsonViewer';
import { CopyButton, Msg, Section, SourceChip } from './Toolbox';
import { REGISTERED, decodeJwt, extractToken, type ClaimRow, type DecodedJwt } from './jwt';
import { dateLocale as locale } from './timestamp';
import type { Toolbox } from './toolboxState';
import { Icon } from '../../views/icons';
import { rich, useT } from '../../i18n';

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
  const { t, lang } = useT();
  const st = api.state.jwt;
  // The status pill and relative times re-render every 30 s.
  const now = useNow(!!st.input, 30_000);
  // lang: errors, warnings and relative times are display text.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const r = useMemo(() => (st.input.trim() ? decodeJwt(st.input, now) : null), [st.input, now, lang]);
  const headerRef = useRef<HTMLDivElement>(null);
  const token = extractToken(st.input);
  const stripped = /^\s*(authorization\s*:\s*)?bearer\s/i.test(st.input) ? t('toolbox.source.bearer-removed') : undefined;
  const source = st.source ? { ...st.source, note: st.source.note ?? stripped } : stripped ? { note: stripped } : undefined;

  return (
    <>
      <Section label={t('toolbox.jwt.token')} note={r && !r.ok && r.jwe ? t('toolbox.jwt.five-parts') : undefined}>
        <TokenInput value={st.input} bad={!!r && !r.ok && !r.jwe} warn={!!r && ((!r.ok && !!r.jwe) || (r.ok && r.jwt.alg?.toLowerCase() === 'none'))} onChange={(input) => api.setJwt({ input, source: undefined })} />
        <div className="tb-meta">
          {st.input ? <SourceChip source={source} /> : <span>{t('toolbox.jwt.paste-hint')}</span>}
          <span className="tb-sp" />
          {st.input && <span>{t('toolbox.chars', { n: token.length })}</span>}
        </div>
        {r && !r.ok && !r.jwe && !r.part && (
          <Msg kind="err">{r.parts != null ? t('toolbox.jwt.not-jwt-parts', { n: r.parts }) : t('toolbox.jwt.not-jwt', { error: r.error })}</Msg>
        )}
      </Section>

      {r && !r.ok && r.part && (
        <Section label="">
          <div className="tb-errband">
            <Icon name="alert" size={12} />
            <span>
              <b>{t(`toolbox.jwt.bad-part.${r.part}`)}</b> {r.part !== 'header' ? t('toolbox.jwt.bad-part-detail-header-ok', { error: r.detail ?? r.error }) : r.detail ?? r.error}
            </span>
          </div>
        </Section>
      )}

      {r && !r.ok && r.jwe && (
        <Section label="">
          <div className="tb-warnband">
            <Icon name="lockOpen" size={12} />
            <span>
              {rich(t('toolbox.jwt.jwe-band'), { title: <b>{t('toolbox.jwt.jwe-title')}</b> })}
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
            {rich(t('toolbox.jwt.empty'), {
              header: <span className="tb-jh">{t('toolbox.jwt.empty-header')}</span>,
              payload: <span className="tb-jp">{t('toolbox.jwt.empty-payload')}</span>,
              signature: <span className="tb-js">{t('toolbox.jwt.empty-signature')}</span>,
            })}
          </div>
        </Section>
      )}
    </>
  );
}

function Decoded({ jwt, now, headerRef }: { jwt: DecodedJwt; now: number; headerRef: React.RefObject<HTMLDivElement | null> }) {
  const { t, lang } = useT();
  const exp = jwt.claims.find((c) => c.name === 'exp')?.date;
  const nbf = jwt.claims.find((c) => c.name === 'nbf')?.date ?? jwt.claims.find((c) => c.name === 'iat')?.date;
  const pill =
    jwt.status === 'expired' ? (
      <span className="tb-pill r">
        <i />
        {t('toolbox.jwt.status.expired', { when: exp?.relative ?? '' })}
      </span>
    ) : jwt.status === 'not-yet-valid' ? (
      <span className="tb-pill y">
        <i />
        {t('toolbox.jwt.status.not-yet-valid', { when: nbf?.relative ?? '' })}
      </span>
    ) : jwt.status === 'active' ? (
      <span className="tb-pill g">
        <i />
        {t('toolbox.jwt.status.active', { when: exp?.relative ?? '' })}
      </span>
    ) : (
      <span className="tb-pill d">
        <i />
        {t('toolbox.jwt.status.no-expiry')}
      </span>
    );
  const none = jwt.alg?.toLowerCase() === 'none';
  const claims = jwt.claims.filter((c) => REGISTERED.has(c.name));
  const zone = new Intl.DateTimeFormat(locale(lang), { timeZoneName: 'short' }).formatToParts(new Date(now)).find((p) => p.type === 'timeZoneName')?.value;
  const algNone = t('toolbox.jwt.warn.alg-none');
  const otherWarnings = jwt.warnings.filter((w) => w !== algNone);

  return (
    <>
      <Section label="" className="tb-sec-status">
        {none && (
          <div className="tb-warnband tb-mb8">
            <Icon name="tri" size={12} />
            <span>
              {rich(t('toolbox.jwt.alg-none-band'), { title: <b>alg: none.</b> })}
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
            {t('toolbox.jwt.jump-header')}
          </button>
        </div>
        {jwt.status === 'not-yet-valid' && (
          <div className="tb-hint">{t('toolbox.jwt.clock-skew', { time: new Date(now).toLocaleTimeString() })}</div>
        )}
        {jwt.status === 'no-expiry' && typeof jwt.payload === 'object' && (
          <div className="tb-hint">{rich(t('toolbox.jwt.no-exp'), { exp: <code>exp</code> })}</div>
        )}
        {otherWarnings.map((w) => (
          <Msg key={w} kind="warn">
            {w}
          </Msg>
        ))}
      </Section>

      {claims.length > 0 && (
        <Section label={t('toolbox.jwt.claims')} note={t('toolbox.jwt.claims-note', { zone: zone ?? t('toolbox.jwt.local') })}>
          <table className="tb-ct">
            <thead>
              <tr>
                <th>{t('toolbox.jwt.col.claim')}</th>
                <th>{t('toolbox.jwt.col.value')}</th>
                <th className="rt">{t('toolbox.jwt.col.when')}</th>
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
        label={t('toolbox.jwt.payload')}
        note={<CopyButton text={jwt.payloadText} label={t('toolbox.jwt.copy-payload')} />}
      >
        <div className="tb-out">
          <div className="tb-obody tb-json">{typeof jwt.payload === 'string' ? jwt.payload : <JsonViewer text={jwt.payloadText} bare />}</div>
        </div>
      </Section>

      <div ref={headerRef}>
        <Section label={t('toolbox.jwt.header')} note={<CopyButton text={JSON.stringify(jwt.header, null, 2)} label={t('toolbox.jwt.copy-header')} />}>
          <div className="tb-out">
            <div className="tb-obody tb-json">
              <JsonViewer text={JSON.stringify(jwt.header)} bare />
            </div>
          </div>
        </Section>
      </div>

      <Section label={t('toolbox.jwt.signature')} note={jwt.signature.b64 ? <CopyButton text={jwt.signature.b64} label={t('toolbox.jwt.copy-signature')} /> : undefined}>
        <div className="tb-row tb-wrap">
          <span className="tb-mchip">
            <span className="tb-d">alg</span>
            {jwt.alg ?? '?'}
            {jwt.alg && ALG_NAMES[jwt.alg] ? ` (${ALG_NAMES[jwt.alg]})` : ''}
          </span>
          <span className="tb-mchip">
            <span className="tb-d">{t('toolbox.jwt.length')}</span>
            {t('toolbox.jwt.bytes', { n: jwt.signature.bytes })}
          </span>
          <span className="tb-pill d">
            <i />
            {t('toolbox.jwt.not-verified')}
          </span>
        </div>
        {jwt.signature.b64 && <div className="tb-sigbox tb-mt8 tb-js">{jwt.signature.b64}</div>}
        <div className="tb-hint">{t('toolbox.jwt.signature-hint')}</div>
      </Section>
    </>
  );
}

function ClaimTr({ c, now }: { c: ClaimRow; now: number }) {
  const { lang } = useT();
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
  const local = d.toLocaleString(locale(lang), { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit', second: '2-digit' });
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
  const { t } = useT();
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
        aria-label={t('toolbox.jwt.input-label')}
      />
    </div>
  );
}
