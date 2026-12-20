import { useCallback, useEffect, useRef, useState } from 'react';
import type { HeldItem, HoldEdit } from '../../types';
import { decodeBody, formatBytes } from '../../body';
import { getHeld, releaseHeld } from '../../api';
import { HeaderEditor, headerRow, rowsToPairs, type HeaderRow } from './HeaderEditor';
import { escapeCloses, mayDiscard } from '../modalKeys';

interface Props {
  holdId: number | null; // open while non-null
  onClose: () => void;
  onReleased: () => void;
}

// UTF-8 text → base64, the encoding the API uses for bodies.
function encodeBody(text: string): string {
  const bytes = new TextEncoder().encode(text);
  let bin = '';
  for (let i = 0; i < bytes.length; i += 0x8000) {
    bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(bin);
}

const samePairs = (a: [string, string][], b: [string, string][]) =>
  a.length === b.length && a.every(([k, v], i) => k === b[i][0] && v === b[i][1]);

// "Edit & release" for one held item. Only fields that were changed are
// sent, so a response released with header edits only keeps streaming its
// original body instead of being replaced.
export function HeldEditModal({ holdId, onClose, onReleased }: Props) {
  const [item, setItem] = useState<HeldItem | null>(null);
  const [method, setMethod] = useState('');
  const [url, setUrl] = useState('');
  const [status, setStatus] = useState('');
  const [rows, setRows] = useState<HeaderRow[]>([]);
  const [body, setBody] = useState('');
  const [bodyDirty, setBodyDirtyState] = useState(false);
  // Mirror for the async loader, which must not clobber a body being edited.
  const bodyDirtyRef = useRef(false);
  const setBodyDirty = (v: boolean) => {
    bodyDirtyRef.current = v;
    setBodyDirtyState(v);
  };
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(
    async (seedForm: boolean) => {
      if (holdId === null) return;
      try {
        const it = await getHeld(holdId);
        setItem(it);
        if (seedForm) {
          setMethod(it.method);
          setUrl(it.url);
          setStatus(it.status ? String(it.status) : '');
          setRows(it.headers.map(([k, v]) => headerRow(k, v)));
          bodyDirtyRef.current = false;
          setBodyDirtyState(false);
        }
        // The body of a held response may still be arriving; follow it until
        // the user starts editing it.
        setBody((cur) => {
          const d = decodeBody(it.body);
          return seedForm || !bodyDirtyRef.current ? (d.isBinary ? '' : d.text) : cur;
        });
        setError(null);
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e));
      }
    },
    [holdId],
  );

  useEffect(() => {
    setItem(null);
    setBusy(false);
    setError(null);
    void load(true);
  }, [load]);

  const isReq = item?.phase === 'request';
  // Only the fields that changed, so a header-only edit keeps the response
  // streaming. Empty: nothing edited (Esc and backdrop clicks close at once).
  const buildEdit = (): HoldEdit => {
    const edit: HoldEdit = {};
    if (!item) return edit;
    if (isReq) {
      if (method.trim() && method.trim() !== item.method) edit.method = method.trim();
      if (url.trim() && url.trim() !== item.url) edit.url = url.trim();
    } else if (status.trim() && Number(status) !== item.status) {
      edit.status = Number(status);
    }
    const pairs = rowsToPairs(rows);
    if (!samePairs(pairs, item.headers)) edit.headers = pairs;
    if (bodyDirty) edit.body = body ? encodeBody(body) : '';
    return edit;
  };
  const dirty = Object.keys(buildEdit()).length > 0;

  useEffect(() => {
    if (holdId === null) return;
    const onKey = (e: KeyboardEvent) => escapeCloses(e, dirty) && onClose();
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [holdId, onClose, dirty]);

  if (holdId === null) return null;

  const decoded = decodeBody(item?.body);

  async function release() {
    if (!item || busy) return;
    const edit = buildEdit();
    setBusy(true);
    setError(null);
    try {
      await releaseHeld(item.id, edit);
      onReleased();
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setBusy(false);
    }
  }

  return (
    <div className="modal-backdrop" onClick={() => mayDiscard(dirty) && onClose()} role="presentation">
      <div
        className="modal replay-modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby="held-edit-title"
        onClick={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
            e.preventDefault();
            void release();
          }
        }}
      >
        <h2 id="held-edit-title" className="modal-title">
          Edit &amp; release{' '}
          <span className="dim">
            {item ? `${item.phase} · hold #${item.id} · exchange #${item.exchange_id}` : `hold #${holdId}`}
          </span>
        </h2>

        {!item && !error && <div className="dim">Loading…</div>}

        {item && (
          <>
            {isReq ? (
              <div className="replay-url">
                <input
                  className="replay-method"
                  value={method}
                  onChange={(e) => setMethod(e.target.value)}
                  aria-label="Method"
                  spellCheck={false}
                />
                <input
                  className="replay-url-input"
                  value={url}
                  onChange={(e) => setUrl(e.target.value)}
                  aria-label="URL"
                  spellCheck={false}
                />
              </div>
            ) : (
              <div className="replay-url">
                <input
                  className="replay-method"
                  value={status}
                  onChange={(e) => setStatus(e.target.value.replace(/\D/g, ''))}
                  aria-label="Status"
                  inputMode="numeric"
                />
                <div className="held-edit-target mono dim" title={item.url}>
                  {item.method} {item.url}
                </div>
              </div>
            )}

            <section className="replay-section">
              <h3>Headers</h3>
              <HeaderEditor rows={rows} onChange={setRows} />
              <div className="dim replay-note">
                Changing any header replaces all of them. Content-Length follows the body.
                {isReq && ' A Host header sets the Host line.'}
              </div>
            </section>

            <section className="replay-section">
              <h3>
                Body{' '}
                <span className="dim">
                  {formatBytes(item.body_size)}
                  {!item.body_complete && ' so far'}
                </span>
              </h3>
              {!item.body_allowed ? (
                <div className="dim">This response cannot carry a body.</div>
              ) : (
                <>
                  {!item.body_complete && (
                    <div className="warn-box">
                      The response body is still arriving from upstream.{' '}
                      <button className="link-btn" onClick={() => void load(false)}>
                        Refresh
                      </button>
                      . Leave it untouched to stream the real body on release; editing it replaces
                      the whole body with what is below.
                    </div>
                  )}
                  {item.body_truncated && (
                    <div className="warn-box">
                      Only the first {formatBytes(decoded.byteLength)} of the body are shown (body
                      cap). Editing replaces the whole body, not just this part.
                    </div>
                  )}
                  {decoded.isBinary && !bodyDirty ? (
                    <div className="dim">
                      Binary body ({formatBytes(decoded.byteLength)}) — sent unchanged.{' '}
                      <button
                        className="link-btn"
                        onClick={() => {
                          setBody('');
                          setBodyDirty(true);
                        }}
                      >
                        Replace with text
                      </button>
                    </div>
                  ) : (
                    <textarea
                      className="replay-body"
                      value={body}
                      onChange={(e) => {
                        setBody(e.target.value);
                        setBodyDirty(true);
                      }}
                      placeholder="(no body)"
                      spellCheck={false}
                    />
                  )}
                  {bodyDirty && (
                    <div className="dim replay-note">
                      Body edited: it is sent exactly as typed (not re-compressed).{' '}
                      <button className="link-btn" onClick={() => void load(true)}>
                        Undo edits
                      </button>
                    </div>
                  )}
                </>
              )}
            </section>
          </>
        )}

        {error && <div className="error-box">{error}</div>}

        <div className="modal-actions">
          <span className="dim replay-hint">⌘/Ctrl + Enter to release</span>
          <button className="btn" onClick={onClose}>
            Cancel
          </button>
          <button className="btn btn-primary" disabled={busy || !item} onClick={() => void release()}>
            {busy ? 'Releasing…' : 'Release'}
          </button>
        </div>
      </div>
    </div>
  );
}
