import { useEffect, useRef, useState, type ReactNode } from 'react';
import type { Exchange, HeaderPair } from '../types';
import { isDone, kindOf } from '../types';
import { kindLabel } from '../stream';
import { StreamView } from './stream/StreamView';
import { ApiError, replayExchange } from '../api';
import { useDecodedBodies } from '../useDecodedBodies';
import { useDecodedFrames } from '../useDecodedFrames';
import { useNow } from '../useNow';
import { BodyViewer } from './viewers/BodyViewer';
import { CopyCurlButton } from './CopyCurlButton';
import { HeaderValue } from './toolbox/InContext';
import { Icon } from '../views/icons';

interface Props {
  exchange: Exchange | undefined;
  originalAvailable: boolean; // the exchange this one replays is still listed
  onSelect: (id: number) => void;
  onReplayed: (ex: Exchange) => void;
  onEditReplay: (ex: Exchange) => void;
  hiddenByFilter?: boolean; // selected, but the current filter hides it from the views
  onClearFilter?: () => void;
  // The exchange is a body-less summary (bodies_omitted) while App fetches
  // the full one (useFullExchange); bodiesError if that failed.
  bodiesLoading?: boolean;
  bodiesError?: string;
  diffMenu?: ReactNode; // B4: "Diff…" after Copy as cURL
  onDiffWithOriginal?: () => void; // B4: "Diff with #n" on a replay
}

type Tab = 'request' | 'response' | 'messages';

export function ExchangeDetail({
  exchange,
  originalAvailable,
  onSelect,
  onReplayed,
  onEditReplay,
  hiddenByFilter = false,
  onClearFilter,
  bodiesLoading = false,
  bodiesError,
  diffMenu,
  onDiffWithOriginal,
}: Props) {
  const [tab, setTab] = useState<Tab>('request');
  // Whether the user picked a tab on this WebSocket (else it opens on Messages).
  const wsTabPicked = useRef(false);
  useEffect(() => {
    wsTabPicked.current = false;
  }, [exchange?.id]);
  const pickTab = (t: Tab) => {
    wsTabPicked.current = true;
    setTab(t);
  };
  const [replaying, setReplaying] = useState(false);
  const [replayError, setReplayError] = useState<string | null>(null);

  useEffect(() => setReplayError(null), [exchange?.id]);
  const decoded = useDecodedBodies(exchange);
  const live = exchange ? !isDone(exchange) : false;
  const now = useNow(live);

  if (!exchange) {
    return (
      <div className="detail empty-detail">
        Select a request to inspect headers and body.
      </div>
    );
  }

  async function replay(ex: Exchange) {
    setReplaying(true);
    setReplayError(null);
    try {
      try {
        onReplayed(await replayExchange(ex.id));
      } catch (e) {
        // 409: the stored request body is truncated. Only resend on consent.
        if (!(e instanceof ApiError && e.status === 409)) throw e;
        if (!window.confirm(`${e.message}\n\nReplay with the truncated body anyway?`)) return;
        onReplayed(await replayExchange(ex.id, { allowTruncated: true }));
      }
    } catch (e) {
      setReplayError(e instanceof Error ? e.message : String(e));
    } finally {
      setReplaying(false);
    }
  }

  // Bodies not here yet (or not available): say so instead of "no body".
  const noBodies = exchange.bodies_omitted ? (
    <div className={bodiesError ? 'error-box' : 'dim'}>
      {bodiesError ? `Body not available: ${bodiesError}` : bodiesLoading ? 'Loading body…' : 'Body not loaded.'}
    </div>
  ) : null;

  const elapsed = live ? Math.max(exchange.duration_ms, now - new Date(exchange.started_at).getTime()) : exchange.duration_ms;
  const kind = kindOf(exchange);
  if (kind === 'tcp' || kind === 'udp') {
    return (
      <StreamDetail
        exchange={exchange}
        elapsed={elapsed}
        live={live}
        hiddenByFilter={hiddenByFilter}
        onClearFilter={onClearFilter}
        bodiesLoading={bodiesLoading}
        bodiesError={bodiesError}
      />
    );
  }
  const ws = kind === 'ws';
  // A WebSocket opens on its messages; other exchanges have none.
  const shown: Tab = ws ? (tab === 'request' && !wsTabPicked.current ? 'messages' : tab) : tab === 'messages' ? 'request' : tab;

  return (
    <div className="detail">
      <div className="detail-header">
        <div className="detail-actions">
          {!ws && (
            <>
              <button
                className="btn"
                disabled={replaying}
                onClick={() => void replay(exchange)}
                title="Send this request again, unchanged"
              >
                {replaying ? 'Replaying…' : '↻ Replay'}
              </button>
              <button
                className="btn"
                disabled={!!exchange.bodies_omitted}
                onClick={() => onEditReplay(exchange)}
                title={exchange.bodies_omitted ? 'Loading the request body…' : 'Edit method, URL, headers or body, then send'}
              >
                Edit &amp; Replay
              </button>
              <CopyCurlButton exchange={exchange} />
              {diffMenu}
            </>
          )}
        </div>
        <div className="url-line">
          {ws && <span className="pill kind-ws" title="WebSocket">WS</span>}
          <span className={`pill method-${exchange.method}`}>{exchange.method}</span>
          <span className="scheme">{exchange.scheme}://</span>
          <span className="host">{exchange.host}</span>
          <span className="path">{exchange.path}</span>
        </div>
        {hiddenByFilter && (
          <div className="hidden-note">
            Hidden by the current filter.{' '}
            {onClearFilter && (
              <button className="link-btn" onClick={onClearFilter}>
                Clear filter
              </button>
            )}
          </div>
        )}
        <div className="meta-line">
          <span>#{exchange.id}</span>
          <span>{new Date(exchange.started_at).toLocaleTimeString()}</span>
          <span>{elapsed} ms</span>
          {exchange.error ? (
            <span className="error">error: {exchange.error}</span>
          ) : exchange.state === 'pending' || (exchange.state === 'held' && exchange.hold?.phase === 'request') ? (
            <span className="live-text">waiting for response…</span>
          ) : (
            <span>status: {exchange.status}</span>
          )}
          {exchange.state === 'receiving' && <span className="live-text">{ws ? 'open' : 'streaming…'}</span>}
          {exchange.state === 'held' && exchange.hold && (
            <span className="held-text">⏸ held at {exchange.hold.phase} breakpoint</span>
          )}
          {exchange.holds?.map((h) => (
            <span key={h.id} className="dim" title={`hold #${h.id}, rule #${h.rule_id}`}>
              ⏸ {h.phase} hold {((new Date(h.released_at).getTime() - new Date(h.held_at).getTime()) / 1000).toFixed(1)}s,{' '}
              {h.outcome.replace('_', ' ')}
            </span>
          ))}
          {exchange.rewrites?.map((r) => (
            <span key={r.rule_id} className="rewritten" title={`rewrite rule ${r.rule_id}: ${r.actions.join(', ')}`}>
              ⇄ {r.name || r.rule_id}: {r.actions.join(', ')}
            </span>
          ))}
          {exchange.replay_of ? (
            originalAvailable ? (
              <button
                className="link-btn replay-of"
                onClick={() => onSelect(exchange.replay_of!)}
                title="Show the original exchange"
              >
                ↻ replay of #{exchange.replay_of}
              </button>
            ) : (
              <span className="replay-of" title="The original is no longer in the buffer">
                ↻ replay of #{exchange.replay_of}
              </span>
            )
          ) : null}
          {exchange.replay_of && onDiffWithOriginal ? (
            <button type="button" className="ctxa" onClick={onDiffWithOriginal} title="Compare this replay with its original">
              <Icon name="diff" size={11} /> Diff with #{exchange.replay_of}
            </button>
          ) : null}
        </div>
        {replayError && <div className="error-box replay-error">{replayError}</div>}
      </div>

      <div className="tabs">
        <button
          className={`tab ${shown === 'request' ? 'active' : ''}`}
          onClick={() => pickTab('request')}
        >
          Request
        </button>
        <button
          className={`tab ${shown === 'response' ? 'active' : ''}`}
          onClick={() => pickTab('response')}
        >
          Response
        </button>
        {ws && (
          <button className={`tab ${shown === 'messages' ? 'active' : ''}`} onClick={() => pickTab('messages')}>
            Messages{' '}
            <span className="dim">
              {(exchange.stream?.client_messages ?? 0) + (exchange.stream?.server_messages ?? 0)}
            </span>
          </button>
        )}
      </div>

      {shown === 'messages' ? (
        <StreamView key={exchange.id} exchange={exchange} live={live} loading={bodiesLoading} loadError={bodiesError} />
      ) : shown === 'request' ? (
        <Side key={`${exchange.id}-req`} headers={exchange.req_headers} exchangeId={exchange.id} where="request">
          {noBodies ?? <BodyViewer
            headers={exchange.req_headers}
            body={exchange.req_body}
            truncated={!!exchange.req_truncated}
            decoded={decoded.data?.req_decoded}
            decodeLoading={decoded.loading}
            decodeError={decoded.error}
            startedAt={exchange.started_at}
            live={false}
          />}
        </Side>
      ) : (
        <Side key={`${exchange.id}-resp`} headers={exchange.resp_headers} errorMsg={exchange.error} exchangeId={exchange.id} where="response">
          {exchange.state === 'pending' ? (
            <div className="dim">Waiting for the response…</div>
          ) : noBodies ? (
            noBodies
          ) : (
            <BodyViewer
              headers={exchange.resp_headers}
              body={exchange.resp_body}
              truncated={!!exchange.resp_truncated}
              decoded={decoded.data?.resp_decoded}
              decodeLoading={decoded.loading}
              decodeError={decoded.error}
              timing={exchange.resp_timing}
              startedAt={exchange.started_at}
              live={live}
            />
          )}
        </Side>
      )}
    </div>
  );
}

// The detail pane of a tcp / udp exchange: no request or response, just the
// destination, the counts and the messages.
function StreamDetail({
  exchange,
  elapsed,
  live,
  hiddenByFilter,
  onClearFilter,
  bodiesLoading,
  bodiesError,
}: {
  exchange: Exchange;
  elapsed: number;
  live: boolean;
  hiddenByFilter: boolean;
  onClearFilter?: () => void;
  bodiesLoading: boolean;
  bodiesError?: string;
}) {
  const kind = kindOf(exchange);
  const s = exchange.stream;
  const frames = useDecodedFrames(exchange);
  return (
    <div className="detail">
      <div className="detail-header">
        <div className="url-line">
          <span className={`pill kind-${kind}`}>{kindLabel(kind)}</span>
          <span className="scheme">{kind}://</span>
          <span className="host">{exchange.host}</span>
          {s?.passthrough && (
            <span className="pill" title="Tunneled without decryption (TLS passthrough list)">
              TLS passthrough
            </span>
          )}
        </div>
        {hiddenByFilter && (
          <div className="hidden-note">
            Hidden by the current filter.{' '}
            {onClearFilter && (
              <button className="link-btn" onClick={onClearFilter}>
                Clear filter
              </button>
            )}
          </div>
        )}
        <div className="meta-line">
          <span>#{exchange.id}</span>
          <span>{new Date(exchange.started_at).toLocaleTimeString()}</span>
          <span>{elapsed} ms</span>
          {s?.sni && <span>SNI: {s.sni}</span>}
          {exchange.error ? (
            <span className="error">error: {exchange.error}</span>
          ) : exchange.state === 'pending' ? (
            <span className="live-text">connecting…</span>
          ) : live ? (
            <span className="live-text">open</span>
          ) : (
            <span>closed</span>
          )}
        </div>
      </div>
      {frames.error && <div className="viewer-notice warn st-notice">Decoded frames not available: {frames.error}</div>}
      <StreamView
        key={exchange.id}
        exchange={exchange}
        live={live}
        loading={bodiesLoading}
        loadError={bodiesError}
        decoded={frames.data}
      />
    </div>
  );
}

function Side({
  headers,
  errorMsg,
  children,
  exchangeId,
  where,
}: {
  headers: HeaderPair[] | undefined;
  errorMsg?: string;
  children: React.ReactNode;
  exchangeId: number;
  where: 'request' | 'response';
}) {
  return (
    <div className="side" data-where={where}>
      <section className="headers">
        <h3>Headers</h3>
        {(!headers || headers.length === 0) && <div className="dim">(none)</div>}
        <table>
          <tbody>
            {headers?.map(([k, v], i) => (
              <tr key={i}>
                <td className="hdr-name">{k}</td>
                <td className="hdr-val">
                  <HeaderValue name={k} value={v} exchangeId={exchangeId} where={where} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>

      <section className="body">
        <h3>Body</h3>
        {errorMsg && <div className="error-box">{errorMsg}</div>}
        {children}
      </section>
    </div>
  );
}
