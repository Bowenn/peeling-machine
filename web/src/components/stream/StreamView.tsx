import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import type * as React from 'react';
import { formatBytes } from '../../body';
import { formatOffset, messagePreview, visibleMessages, windowRange, type DirFilter } from '../../stream';
import { decodedTitle } from '../../frames';
import { kindOf, type DecodedStream, type Exchange, type StreamMessage } from '../../types';
import { BodyViewer } from '../viewers/BodyViewer';
import { FrameView } from './FrameView';
import './stream.css';

const ROW_H = 24;

interface Props {
  exchange: Exchange;
  live: boolean;
  loading?: boolean; // a body-less snapshot while the full exchange is fetched
  loadError?: string;
  // tcp: the frames a protocol decoder made of the messages (undefined when
  // none matched); shown instead of the messages until the user switches.
  decoded?: DecodedStream;
}

// The messages of a ws / tcp / udp exchange: a windowed list (sender,
// time, type, size, preview) and the selected message's payload in the
// body viewer. While the stream is open the list follows new messages as
// long as it is scrolled to the end. Callers key it by exchange id, so
// another exchange starts with a fresh scroll position and selection.
export function StreamView({ exchange, live, loading, loadError, decoded }: Props) {
  const kind = kindOf(exchange);
  const msgs = useMemo(() => exchange.messages ?? [], [exchange.messages]);
  const [dir, setDir] = useState<DirFilter>('all');
  const [hidePings, setHidePings] = useState(false);
  const [selected, setSelected] = useState<number | null>(null);
  const [view, setView] = useState<'frames' | 'messages'>('frames');
  const showFrames = !!decoded && view === 'frames';
  const rows = useMemo(() => visibleMessages(msgs, dir, hidePings), [msgs, dir, hidePings]);

  const listRef = useRef<HTMLDivElement>(null);
  const [scroll, setScroll] = useState({ top: 0, height: 300 });
  const atEnd = useRef(true);
  useLayoutEffect(() => {
    const el = listRef.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setScroll((s) => ({ ...s, height: el.clientHeight })));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  // Follow the end while open.
  useLayoutEffect(() => {
    const el = listRef.current;
    if (el && live && atEnd.current) el.scrollTop = el.scrollHeight;
  }, [rows.length, live]);

  const onScroll = (e: React.UIEvent<HTMLDivElement>) => {
    const el = e.currentTarget;
    atEnd.current = el.scrollTop + el.clientHeight >= el.scrollHeight - ROW_H;
    setScroll({ top: el.scrollTop, height: el.clientHeight });
  };

  const onKeyDown = (ev: React.KeyboardEvent) => {
    if (ev.key !== 'ArrowDown' && ev.key !== 'ArrowUp') return;
    ev.preventDefault();
    const at = selected == null ? -1 : rows.indexOf(selected);
    const next = rows[Math.max(0, Math.min(rows.length - 1, at + (ev.key === 'ArrowDown' ? 1 : -1)))];
    if (next == null) return;
    setSelected(next);
    const el = listRef.current;
    const pos = rows.indexOf(next) * ROW_H;
    if (el && (pos < el.scrollTop || pos + ROW_H > el.scrollTop + el.clientHeight)) {
      el.scrollTop = pos - el.clientHeight / 2;
    }
  };

  const s = exchange.stream;
  const [first, end] = windowRange(scroll.top, scroll.height, ROW_H, rows.length);
  const sel: StreamMessage | undefined = selected != null ? msgs[selected] : undefined;

  if (exchange.bodies_omitted) {
    return (
      <div className={loadError ? 'error-box st-pad' : 'dim st-pad'}>
        {loadError ? `Messages not available: ${loadError}` : loading ? 'Loading messages…' : 'Messages not loaded.'}
      </div>
    );
  }

  return (
    <div className="st">
      <div className="st-bar">
        <span className="st-count c" title="From the client to the server">
          ↑ {s?.client_messages ?? 0} · {formatBytes(s?.client_bytes ?? 0)}
        </span>
        <span className="st-count s" title="From the server to the client">
          ↓ {s?.server_messages ?? 0} · {formatBytes(s?.server_bytes ?? 0)}
        </span>
        {!s?.passthrough && (
          <span className="vseg tight st-dir" role="group" aria-label="Sender">
            {(['all', 'client', 'server'] as DirFilter[]).map((d) => (
              <button key={d} type="button" className={dir === d ? 'on' : ''} aria-pressed={dir === d} onClick={() => setDir(d)}>
                {d === 'all' ? 'All' : d === 'client' ? '↑ Client' : '↓ Server'}
              </button>
            ))}
          </span>
        )}
        {decoded && (
          <span className="vseg tight" role="group" aria-label="Show">
            <button type="button" className={showFrames ? 'on' : ''} aria-pressed={showFrames} onClick={() => setView('frames')}>
              Frames
            </button>
            <button type="button" className={showFrames ? '' : 'on'} aria-pressed={!showFrames} onClick={() => setView('messages')}>
              Chunks
            </button>
          </span>
        )}
        {decoded && (
          <span className="st-proto" title="The protocol decoder (--protocols) that matched this stream">
            decoded as {decodedTitle(decoded)}
          </span>
        )}
        {kind === 'ws' && (
          <label className="st-check">
            <input type="checkbox" checked={hidePings} onChange={(e) => setHidePings(e.target.checked)} /> Hide ping / pong
          </label>
        )}
        {live && <span className="live-text st-live">● open</span>}
      </div>

      {s?.passthrough ? (
        <div className="viewer-notice st-notice">
          TLS passthrough: this host is on the passthrough list, so its traffic was tunneled without decryption. Only
          the byte counts are recorded{s.sni ? ` (SNI ${s.sni})` : ''}.
        </div>
      ) : (
        exchange.messages_truncated && (
          <div className="viewer-notice warn st-notice">
            Only the first messages and bytes were captured (--message-cap, --body-cap); the counts above cover
            everything forwarded.
          </div>
        )
      )}

      {showFrames && decoded && (
        <FrameView key="frames" decoded={decoded} dir={dir} live={live} startedAt={exchange.started_at} />
      )}

      {!s?.passthrough && !showFrames && (
        <div
          className={kind === 'ws' ? 'st-list' : 'st-list notype'}
          ref={listRef}
          onScroll={onScroll}
          tabIndex={0}
          onKeyDown={onKeyDown}
          aria-label="Messages"
        >
          {rows.length === 0 ? (
            <div className="dim st-pad">{msgs.length ? 'No message matches.' : live ? 'No messages yet.' : 'No messages.'}</div>
          ) : (
            <div style={{ height: rows.length * ROW_H, position: 'relative' }}>
              {rows.slice(first, end).map((i, k) => {
                const m = msgs[i];
                return (
                  <button
                    key={i}
                    type="button"
                    tabIndex={-1}
                    className={`st-row ${m.from === 'client' ? 'c' : 's'} ${selected === i ? 'selected' : ''} ${m.error ? 'errored' : ''}`}
                    style={{ top: (first + k) * ROW_H }}
                    onClick={() => setSelected(i)}
                  >
                    <span className="st-arrow" title={m.from === 'client' ? 'client → server' : 'server → client'}>
                      {m.from === 'client' ? '↑' : '↓'}
                    </span>
                    <span className="st-n">#{i + 1}</span>
                    <span className="st-t">{formatOffset(m.t_us)}</span>
                    {kind === 'ws' && <span className={`st-type t-${m.type}`}>{m.type}</span>}
                    <span className="st-size">
                      {formatBytes(m.size)}
                      {(m.truncated || m.compressed) && (
                        <span className="st-flag" title={flagTitle(m)}>
                          {m.compressed ? 'z' : ''}
                          {m.truncated ? '✂' : ''}
                        </span>
                      )}
                    </span>
                    <span className="st-prev">{m.error && !m.data ? m.error : messagePreview(m)}</span>
                  </button>
                );
              })}
            </div>
          )}
        </div>
      )}

      {sel && !showFrames && (
        <div className="st-detail">
          <div className="st-detail-head">
            <span className={sel.from === 'client' ? 'st-c' : 'st-s'}>
              #{selected! + 1} {sel.from === 'client' ? '↑ client → server' : '↓ server → client'}
            </span>
            {sel.type && <span>{sel.type}</span>}
            <span>{formatOffset(sel.t_us)}</span>
            <span>{formatBytes(sel.size)}</span>
            {sel.compressed && <span title="Sent permessage-deflate compressed; shown inflated">inflated</span>}
            <button type="button" className="link-btn st-close" onClick={() => setSelected(null)} aria-label="Close message">
              ×
            </button>
          </div>
          {sel.error && <div className="viewer-notice warn">{sel.error}</div>}
          <BodyViewer
            key={selected}
            headers={undefined}
            body={sel.data}
            truncated={!!sel.truncated || (sel.data ? atob(sel.data).length : 0) < sel.size}
            startedAt={exchange.started_at}
            live={false}
          />
        </div>
      )}
    </div>
  );
}

function flagTitle(m: StreamMessage): string {
  const parts: string[] = [];
  if (m.compressed) parts.push('sent permessage-deflate compressed (shown inflated)');
  if (m.truncated) parts.push('only part of it was captured');
  return parts.join('; ');
}
