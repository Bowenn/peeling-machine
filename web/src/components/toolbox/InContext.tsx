// In-context entry points into the toolbox (B4), kept to three:
// - Authorization / Cookie values that hold a JWT: a "Decode JWT" chip and
//   the token's status pill under the value;
// - timestamps in the JSON viewer: a dotted underline and a hover card;
// - selected text in headers or bodies: a floating "Decode… · Copy" pill.
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Icon } from '../../views/icons';
import { useNow } from '../../useNow';
import { copyText } from '../viewers/copy';
import { t as tr, useT } from '../../i18n';
import { decodeJwt, extractToken, looksLikeJwt } from './jwt';
import { dateLocale, looksLikeTimestamp, parseTimestamp, relativeTime, unixKindFor } from './timestamp';
import { useToolboxLoad } from './toolboxState';

const JWT_HEADERS = new Set(['authorization', 'proxy-authorization', 'cookie', 'set-cookie']);

// The token in a header value, if any (a cookie's first JWT-looking pair).
function tokenIn(name: string, value: string): { token: string; note?: string } | null {
  const n = name.toLowerCase();
  if (!JWT_HEADERS.has(n)) return null;
  if (n === 'cookie' || n === 'set-cookie') {
    for (const p of (n === 'cookie' ? value.split(/;\s*/) : [value.split(';')[0]])) {
      const i = p.indexOf('=');
      if (i > 0 && looksLikeJwt(p.slice(i + 1))) return { token: p.slice(i + 1), note: tr('toolbox.source.cookie', { name: p.slice(0, i) }) };
    }
    return null;
  }
  return looksLikeJwt(value) ? { token: extractToken(value), note: /^bearer\s/i.test(value) ? tr('toolbox.source.bearer-removed') : undefined } : null;
}

export function HeaderValue({ name, value, exchangeId, where }: { name: string; value: string; exchangeId: number; where: 'request' | 'response' }) {
  const load = useToolboxLoad();
  const { t, lang } = useT();
  // lang: the note is display text.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const found = useMemo(() => (load ? tokenIn(name, value) : null), [load, name, value, lang]);
  const now = useNow(!!found, 30_000);
  if (!found || !load) return <>{value}</>;
  const r = decodeJwt(found.token, now);
  const exp = r.ok ? r.jwt.claims.find((c) => c.name === 'exp')?.date : undefined;
  const pill = !r.ok ? null : r.jwt.status === 'expired' ? (
    <span className="tb-pill r">
      <i />
      {t('toolbox.ctx.expired', { when: exp?.relative ?? '' })}
    </span>
  ) : r.jwt.status === 'active' ? (
    <span className="tb-pill g">
      <i />
      {t('toolbox.ctx.expires', { when: exp?.relative ?? '' })}
    </span>
  ) : r.jwt.status === 'not-yet-valid' ? (
    <span className="tb-pill y">
      <i />
      {t('toolbox.ctx.not-yet-valid')}
    </span>
  ) : (
    <span className="tb-pill d">
      <i />
      {t('toolbox.ctx.no-expiry')}
    </span>
  );
  return (
    <>
      {value}
      <span className="ctx-acts">
        <button type="button" className="ctxa" onClick={() => load('jwt', found.token, { exchangeId, where, path: name, note: found.note })}>
          <Icon name="key" size={11} /> {t('toolbox.ctx.decode-jwt')}
        </button>
        {pill}
      </span>
    </>
  );
}

// A JSON primitive that looks like a timestamp: dotted underline and a
// hover card with the date, "Open in Time".
export function TimestampValue({ value, children }: { value: unknown; children: ReactNode }) {
  const load = useToolboxLoad();
  const { t, lang } = useT();
  const kind = useMemo(() => (load ? looksLikeTimestamp(value) : null), [load, value]);
  const [card, setCard] = useState<DOMRect | null>(null);
  const hide = useRef<number | undefined>(undefined);
  const show = useRef<number | undefined>(undefined);
  useEffect(
    () => () => {
      window.clearTimeout(hide.current);
      window.clearTimeout(show.current);
    },
    [],
  );
  if (!kind || !load) return <>{children}</>;
  const r = parseTimestamp(String(value));
  if (!r.ok) return <>{children}</>;
  const label =
    typeof value === 'number'
      ? t('toolbox.time.unix-unit', {
          unit: t(({ 'unix-s': 'toolbox.time.unit.seconds', 'unix-ms': 'toolbox.time.unit.ms', 'unix-us': 'toolbox.time.unit.us', 'unix-ns': 'toolbox.time.unit.ns' } as const)[unixKindFor(value)]),
        })
      : kind === 'http-date'
        ? t('toolbox.time.kind.http-date')
        : 'ISO 8601';
  const local = new Date(r.ms).toLocaleString(dateLocale(lang), { weekday: 'short', month: 'short', day: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit', second: '2-digit', timeZoneName: 'short' });
  return (
    <span
      className="tsu"
      onMouseEnter={(e) => {
        window.clearTimeout(hide.current);
        const rect = e.currentTarget.getBoundingClientRect();
        show.current = window.setTimeout(() => setCard(rect), 250);
      }}
      onMouseLeave={() => {
        window.clearTimeout(show.current);
        hide.current = window.setTimeout(() => setCard(null), 200);
      }}
    >
      {children}
      {card && (
        <span
          className="ts-card"
          style={{ left: card.left, top: card.top - 44 }}
          onMouseEnter={() => window.clearTimeout(hide.current)}
          onMouseLeave={() => setCard(null)}
        >
          <b>{label}</b> · {local}
          <br />
          <span className="d2">{relativeTime(r.ms, Date.now())}</span>
          {' · '}
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              setCard(null);
              load('time', String(value));
            }}
          >
            {t('toolbox.ctx.open-in-time')}
          </button>
        </span>
      )}
    </span>
  );
}

// Selected text inside the detail pane's headers or bodies: a floating
// pill to decode it in the Codec tool (or the JWT tool for a token) or copy.
export function SelectionDecode({ exchangeId }: { exchangeId?: number }) {
  const load = useToolboxLoad();
  const { t } = useT();
  const [sel, setSel] = useState<{ text: string; rect: DOMRect; where?: string } | null>(null);
  useEffect(() => {
    if (!load) return;
    let t: number | undefined;
    const on = () => {
      window.clearTimeout(t);
      t = window.setTimeout(() => {
        const s = window.getSelection();
        const text = s?.toString() ?? '';
        if (!s || s.rangeCount === 0 || s.isCollapsed || text.trim().length < 2 || text.length > 64 * 1024) {
          setSel(null);
          return;
        }
        const node = s.anchorNode instanceof Element ? s.anchorNode : s.anchorNode?.parentElement;
        const side = node?.closest('.detail .side');
        if (!side || node?.closest('input, textarea')) {
          setSel(null);
          return;
        }
        const rect = s.getRangeAt(0).getBoundingClientRect();
        setSel({ text: text.trim(), rect, where: side.getAttribute('data-where') ?? undefined });
      }, 120);
    };
    document.addEventListener('selectionchange', on);
    return () => {
      window.clearTimeout(t);
      document.removeEventListener('selectionchange', on);
    };
  }, [load]);
  if (!sel || !load) return null;
  const jwt = looksLikeJwt(sel.text);
  return (
    <div className="sel-pill" style={{ left: Math.min(sel.rect.left, window.innerWidth - 180), top: Math.max(8, sel.rect.top - 32) }} onMouseDown={(e) => e.preventDefault()}>
      <button
        type="button"
        className="ctxa"
        onClick={() => {
          load(jwt ? 'jwt' : 'codec', jwt ? extractToken(sel.text) : sel.text, { exchangeId, where: sel.where, path: t('toolbox.source.selection') });
          setSel(null);
        }}
      >
        <Icon name="code" size={11} /> {jwt ? t('toolbox.ctx.decode-jwt') : t('toolbox.ctx.decode')}
      </button>
      <button
        type="button"
        className="ctxa plain"
        onClick={() => {
          void copyText(sel.text);
          setSel(null);
        }}
      >
        <Icon name="copy" size={11} /> {t('toolbox.ctx.copy')}
      </button>
    </div>
  );
}
