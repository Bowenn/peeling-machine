import { useEffect, useState } from 'react';
import type { Exchange, HeaderPair } from '../types';
import { decodeBody } from '../body';
import { sendReplay } from '../api';
import { escapeCloses, mayDiscard } from './modalKeys';
import { useT } from '../i18n';

interface Props {
  source: Exchange | null; // modal is open while non-null
  onClose: () => void;
  onSent: (ex: Exchange) => void;
}

interface HeaderRow {
  key: number;
  name: string;
  value: string;
  enabled: boolean;
}

const METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS'];

// The server computes these from the body (see docs/api.md), so they are
// not offered for editing.
const DERIVED_HEADERS = new Set(['content-length', 'transfer-encoding']);

let rowSeq = 0;
const row = (name: string, value: string): HeaderRow => ({
  key: ++rowSeq,
  name,
  value,
  enabled: true,
});

// UTF-8 text → base64, the encoding the API uses for bodies.
function encodeBody(text: string): string {
  const bytes = new TextEncoder().encode(text);
  let bin = '';
  for (let i = 0; i < bytes.length; i += 0x8000) {
    bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(bin);
}

export function ReplayModal({ source, onClose, onSent }: Props) {
  const { t } = useT();
  const [method, setMethod] = useState('GET');
  const [url, setUrl] = useState('');
  const [headers, setHeaders] = useState<HeaderRow[]>([]);
  const [body, setBody] = useState('');
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const decoded = decodeBody(source?.req_body);
  const binary = decoded.isBinary;

  // Re-seed the form from the source exchange every time the modal opens.
  useEffect(() => {
    if (!source) return;
    setMethod(source.method);
    setUrl(`${source.scheme}://${source.host}${source.path}`);
    setHeaders(
      (source.req_headers ?? [])
        .filter(([k]) => !DERIVED_HEADERS.has(k.toLowerCase()))
        .map(([k, v]) => row(k, v)),
    );
    const d = decodeBody(source.req_body);
    setBody(d.isBinary ? '' : d.text);
    setError(null);
    setSending(false);
  }, [source]);

  // Edited away from the source: Esc and backdrop clicks ask first.
  const seedHeaders = (source?.req_headers ?? []).filter(([k]) => !DERIVED_HEADERS.has(k.toLowerCase()));
  const dirty =
    !!source &&
    (method !== source.method ||
      url !== `${source.scheme}://${source.host}${source.path}` ||
      body !== (binary ? '' : decoded.text) ||
      headers.length !== seedHeaders.length ||
      headers.some((h, i) => !h.enabled || h.name !== seedHeaders[i][0] || h.value !== seedHeaders[i][1]));

  useEffect(() => {
    if (!source) return;
    const onKey = (e: KeyboardEvent) => escapeCloses(e, dirty) && onClose();
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [source, onClose, dirty]);

  if (!source) return null;

  const updateHeader = (key: number, patch: Partial<HeaderRow>) =>
    setHeaders((hs) => hs.map((h) => (h.key === key ? { ...h, ...patch } : h)));

  async function send() {
    if (!source || sending) return;
    setSending(true);
    setError(null);
    const pairs: HeaderPair[] = headers
      .filter((h) => h.enabled && h.name.trim() !== '')
      .map((h) => [h.name.trim(), h.value]);
    try {
      const ex = await sendReplay({
        method: method.trim().toUpperCase() || 'GET',
        url: url.trim(),
        headers: pairs,
        // Binary bodies are not editable here; resend the captured bytes.
        body: binary ? source.req_body : body ? encodeBody(body) : undefined,
        replay_of: source.id,
      });
      onSent(ex);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setSending(false);
    }
  }

  return (
    <div className="modal-backdrop" onClick={() => mayDiscard(dirty) && onClose()} role="presentation">
      <div
        className="modal replay-modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby="replay-modal-title"
        onClick={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
            e.preventDefault();
            void send();
          }
        }}
      >
        <h2 id="replay-modal-title" className="modal-title">
          {t('replay.title')} <span className="dim">#{source.id}</span>
        </h2>

        <div className="replay-url">
          <input
            className="replay-method"
            list="replay-methods"
            value={method}
            onChange={(e) => setMethod(e.target.value)}
            aria-label={t('replay.method')}
            spellCheck={false}
          />
          <datalist id="replay-methods">
            {METHODS.map((m) => (
              <option key={m} value={m} />
            ))}
          </datalist>
          <input
            className="replay-url-input"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            aria-label={t('replay.url')}
            spellCheck={false}
          />
        </div>

        <section className="replay-section">
          <h3>{t('replay.headers')}</h3>
          <table className="replay-headers">
            <tbody>
              {headers.map((h) => (
                <tr key={h.key} className={h.enabled ? '' : 'disabled'}>
                  <td>
                    <input
                      type="checkbox"
                      checked={h.enabled}
                      onChange={(e) => updateHeader(h.key, { enabled: e.target.checked })}
                      aria-label={h.name ? t('replay.send-header', { name: h.name }) : t('replay.send-header-unnamed')}
                    />
                  </td>
                  <td>
                    <input
                      value={h.name}
                      placeholder={t('replay.name')}
                      onChange={(e) => updateHeader(h.key, { name: e.target.value })}
                      spellCheck={false}
                    />
                  </td>
                  <td>
                    <input
                      value={h.value}
                      placeholder={t('replay.value')}
                      onChange={(e) => updateHeader(h.key, { value: e.target.value })}
                      spellCheck={false}
                    />
                  </td>
                  <td>
                    <button
                      className="icon-btn"
                      title={t('replay.remove-header')}
                      onClick={() => setHeaders((hs) => hs.filter((x) => x.key !== h.key))}
                    >
                      ×
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <button className="btn btn-small" onClick={() => setHeaders((hs) => [...hs, row('', '')])}>
            + {t('replay.add-header')}
          </button>
          <div className="dim replay-note">
            {t('replay.headers-note')}
          </div>
        </section>

        <section className="replay-section">
          <h3>{t('replay.body')}</h3>
          {source.req_truncated && (
            <div className="warn-box">
              {t('replay.truncated', { n: decoded.byteLength })}
            </div>
          )}
          {binary ? (
            <div className="dim">
              {t('replay.binary', { n: decoded.byteLength })}
            </div>
          ) : (
            <textarea
              className="replay-body"
              value={body}
              onChange={(e) => setBody(e.target.value)}
              placeholder={t('replay.no-body')}
              spellCheck={false}
            />
          )}
        </section>

        {error && <div className="error-box">{error}</div>}

        <div className="modal-actions">
          <span className="dim replay-hint">{t('replay.hint')}</span>
          <button className="btn" onClick={onClose}>
            {t('replay.cancel')}
          </button>
          <button className="btn btn-primary" disabled={sending || !url.trim()} onClick={() => void send()}>
            {sending ? t('replay.sending') : t('replay.send')}
          </button>
        </div>
      </div>
    </div>
  );
}
