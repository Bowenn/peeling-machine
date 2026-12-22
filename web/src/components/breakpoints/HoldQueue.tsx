import { useState } from 'react';
import type { HeldItem, HoldResult } from '../../types';
import { abortHeld, releaseHeld, releaseHeldInOrder } from '../../api';
import { useNow } from '../../useNow';
import { rich, useT, type I18n } from '../../i18n';

interface Props {
  items: HeldItem[]; // in release order
  move: (id: number, to: number) => void;
  reverse: () => void;
  refresh: () => Promise<void>;
  onEdit: (holdId: number) => void;
  onSelectExchange: (id: number) => void;
}

function fmtSecs(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  return s >= 60 ? `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}` : `${s}s`;
}

function shortURL(u: string): string {
  try {
    const p = new URL(u);
    return p.host + p.pathname + p.search;
  } catch {
    return u;
  }
}

function describe(results: HoldResult[], t: I18n['t']): string {
  const ids = results.map((r) =>
    r.handed_off ? `#${r.exchange_id}` : t('breakpoints.queue.no-handoff', { id: r.exchange_id }),
  );
  return t('breakpoints.queue.released-order', { list: ids.join(' → ') });
}

// The held items, in the order a batch release would let them go. Reorder by
// dragging or with ↑/↓, untick items to leave them held, then "Release in
// this order".
export function HoldQueue({ items, move, reverse, refresh, onEdit, onSelectExchange }: Props) {
  const { t } = useT();
  const now = useNow(items.length > 0, 1000);
  const [excluded, setExcluded] = useState<Set<number>>(new Set());
  const [dragId, setDragId] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<{ text: string; error?: boolean } | null>(null);

  const included = items.filter((i) => !excluded.has(i.id));

  async function run(f: () => Promise<string>) {
    setBusy(true);
    setMessage(null);
    try {
      setMessage({ text: await f() });
    } catch (e) {
      setMessage({ text: e instanceof Error ? e.message : String(e), error: true });
    } finally {
      setBusy(false);
      await refresh();
    }
  }

  const toggle = (id: number) =>
    setExcluded((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  const msg = message && (
    <div className={message.error ? 'error-box hq-msg' : 'hq-msg dim'}>{message.text}</div>
  );

  if (items.length === 0) {
    return (
      <>
        <div className="hq-empty dim">{t('breakpoints.queue.empty')}</div>
        {msg}
      </>
    );
  }

  return (
    <div className="hq">
      <ol className="hq-list">
        {items.map((it, idx) => {
          const age = now - new Date(it.held_at).getTime();
          const left = new Date(it.expires_at).getTime() - now;
          return (
            <li
              key={it.id}
              className={`hq-item ${dragId === it.id ? 'dragging' : ''} ${excluded.has(it.id) ? 'excluded' : ''}`}
              draggable
              onDragStart={(e) => {
                setDragId(it.id);
                e.dataTransfer.effectAllowed = 'move';
                e.dataTransfer.setData('text/plain', String(it.id));
              }}
              onDragEnd={() => setDragId(null)}
              onDragOver={(e) => {
                e.preventDefault();
                e.dataTransfer.dropEffect = 'move';
              }}
              onDrop={(e) => {
                e.preventDefault();
                const id = Number(e.dataTransfer.getData('text/plain'));
                if (id && id !== it.id) move(id, idx);
                setDragId(null);
              }}
            >
              <div className="hq-row">
                <span className="hq-grip" title={t('breakpoints.queue.drag')}>
                  ⋮⋮
                </span>
                <input
                  type="checkbox"
                  checked={!excluded.has(it.id)}
                  onChange={() => toggle(it.id)}
                  title={t('breakpoints.queue.include')}
                  aria-label={t('breakpoints.queue.include-aria', { id: it.exchange_id })}
                />
                <span className="hq-pos">{idx + 1}</span>
                <span className={`hq-phase hq-phase-${it.phase}`}>
                  {it.phase === 'request' ? t('breakpoints.phase.req') : t('breakpoints.phase.resp')}
                </span>
                <span className={`hq-method method-${it.method}`}>{it.method}</span>
                {it.phase === 'response' && <span className="hq-status">{it.status}</span>}
                <button className="link-btn hq-url mono" title={it.url} onClick={() => onSelectExchange(it.exchange_id)}>
                  {shortURL(it.url)}
                </button>
              </div>
              <div className="hq-row hq-meta">
                <span className="dim">
                  {rich(t('breakpoints.queue.meta', { id: it.exchange_id, age: fmtSecs(age) }), {
                    release: (
                      <span className={left < 15000 ? 'hq-expiring' : ''}>
                        {t('breakpoints.queue.auto-release', { time: fmtSecs(left) })}
                      </span>
                    ),
                  })}
                </span>
                <span className="spacer" />
                <button className="icon-btn hq-move" disabled={idx === 0} onClick={() => move(it.id, idx - 1)} title={t('breakpoints.queue.move-up')} aria-label={t('breakpoints.queue.move-up')}>
                  ↑
                </button>
                <button
                  className="icon-btn hq-move"
                  disabled={idx === items.length - 1}
                  onClick={() => move(it.id, idx + 1)}
                  title={t('breakpoints.queue.move-down')}
                  aria-label={t('breakpoints.queue.move-down')}
                >
                  ↓
                </button>
                <button
                  className="btn btn-small"
                  disabled={busy}
                  onClick={() =>
                    void run(async () => {
                      const r = await releaseHeld(it.id);
                      return t('breakpoints.queue.released', { id: r.exchange_id });
                    })
                  }
                >
                  {t('breakpoints.queue.release')}
                </button>
                <button className="btn btn-small" disabled={busy} onClick={() => onEdit(it.id)}>
                  {t('breakpoints.queue.edit')}
                </button>
                <button
                  className="btn btn-small btn-danger"
                  disabled={busy}
                  title={t('breakpoints.queue.abort-title')}
                  onClick={() =>
                    void run(async () => {
                      const r = await abortHeld(it.id);
                      return t('breakpoints.queue.aborted', { id: r.exchange_id });
                    })
                  }
                >
                  {t('breakpoints.queue.abort')}
                </button>
              </div>
            </li>
          );
        })}
      </ol>

      <div className="hq-actions">
        <button
          className="btn btn-primary"
          disabled={busy || included.length === 0}
          onClick={() => void run(async () => describe(await releaseHeldInOrder(included.map((i) => i.id)), t))}
        >
          {busy ? t('breakpoints.queue.releasing') : t('breakpoints.queue.release-order', { n: included.length })}
        </button>
        <button className="btn" disabled={busy || items.length < 2} onClick={reverse} title={t('breakpoints.queue.reverse-title')}>
          ⇅ {t('breakpoints.queue.reverse')}
        </button>
      </div>
      {msg}
    </div>
  );
}
