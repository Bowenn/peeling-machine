import { useEffect, useRef, useState, type ReactNode } from 'react';
import type { Exchange, HeaderPair, HoldOutcome } from '../types';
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
import { t as tr, useT, type Key } from '../i18n';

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

const OUTCOME: Record<HoldOutcome, Key> = {
  released: 'detail.outcome.released',
  edited: 'detail.outcome.edited',
  timeout: 'detail.outcome.timeout',
  aborted: 'detail.outcome.aborted',
  client_gone: 'detail.outcome.client-gone',
};

// A finished hold's outcome; one the GUI doesn't know is shown as sent.
function outcomeText(o: string): string {
  return o in OUTCOME ? tr(OUTCOME[o as HoldOutcome]) : o.replace('_', ' ');
}

function HiddenNote({ onClearFilter }: { onClearFilter?: () => void }) {
  const { t } = useT();
  return (
    <div className="hidden-note">
      {t('detail.hidden')}{' '}
      {onClearFilter && (
        <button className="link-btn" onClick={onClearFilter}>
          {t('detail.clear-filter')}
        </button>
      )}
    </div>
  );
}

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
  const { t } = useT();
  const [tab, setTab] = useState<Tab>('request');
  // Whether the user picked a tab on this WebSocket (else it opens on Messages).
  const wsTabPicked = useRef(false);
  useEffect(() => {
    wsTabPicked.current = false;
  }, [exchange?.id]);
  const pickTab = (next: Tab) => {
    wsTabPicked.current = true;
    setTab(next);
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
        {t('detail.empty')}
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
        if (!window.confirm(`${e.message}\n\n${t('detail.replay-truncated-confirm')}`)) return;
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
      {bodiesError ? t('detail.body-unavailable', { error: bodiesError }) : bodiesLoading ? t('detail.body-loading') : t('detail.body-not-loaded')}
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
                title={t('detail.replay-title')}
              >
                {replaying ? t('detail.replaying') : `↻ ${t('detail.replay')}`}
              </button>
              <button
                className="btn"
                disabled={!!exchange.bodies_omitted}
                onClick={() => onEditReplay(exchange)}
                title={exchange.bodies_omitted ? t('detail.edit-replay-loading') : t('detail.edit-replay-title')}
              >
                {t('detail.edit-replay')}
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
        {hiddenByFilter && <HiddenNote onClearFilter={onClearFilter} />}
        <div className="meta-line">
          <span>#{exchange.id}</span>
          <span>{new Date(exchange.started_at).toLocaleTimeString()}</span>
          <span>{elapsed} ms</span>
          {exchange.error ? (
            <span className="error">{t('detail.error', { error: exchange.error })}</span>
          ) : exchange.state === 'pending' || (exchange.state === 'held' && exchange.hold?.phase === 'request') ? (
            <span className="live-text">{t('detail.waiting')}</span>
          ) : (
            <span>{t('detail.status', { status: exchange.status })}</span>
          )}
          {exchange.state === 'receiving' && <span className="live-text">{ws ? t('detail.open') : t('detail.streaming')}</span>}
          {exchange.state === 'held' && exchange.hold && (
            <span className="held-text">{t(exchange.hold.phase === 'request' ? 'detail.held-at.request' : 'detail.held-at.response')}</span>
          )}
          {exchange.holds?.map((h) => (
            <span key={h.id} className="dim" title={t('detail.hold-record-title', { id: h.id, rule: h.rule_id })}>
              {t(h.phase === 'request' ? 'detail.hold-record.request' : 'detail.hold-record.response', {
                secs: ((new Date(h.released_at).getTime() - new Date(h.held_at).getTime()) / 1000).toFixed(1),
                outcome: outcomeText(h.outcome),
              })}
            </span>
          ))}
          {exchange.rewrites?.map((r) => (
            <span key={r.rule_id} className="rewritten" title={t('detail.rewrite-title', { id: r.rule_id, actions: r.actions.join(', ') })}>
              ⇄ {r.name || r.rule_id}: {r.actions.join(', ')}
            </span>
          ))}
          {exchange.replay_of ? (
            originalAvailable ? (
              <button
                className="link-btn replay-of"
                onClick={() => onSelect(exchange.replay_of!)}
                title={t('detail.original-title')}
              >
                ↻ {t('detail.replay-of', { id: exchange.replay_of })}
              </button>
            ) : (
              <span className="replay-of" title={t('detail.original-gone')}>
                ↻ {t('detail.replay-of', { id: exchange.replay_of })}
              </span>
            )
          ) : null}
          {exchange.replay_of && onDiffWithOriginal ? (
            <button type="button" className="ctxa" onClick={onDiffWithOriginal} title={t('detail.diff-original-title')}>
              <Icon name="diff" size={11} /> {t('detail.diff-original', { id: exchange.replay_of })}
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
          {t('detail.tab.request')}
        </button>
        <button
          className={`tab ${shown === 'response' ? 'active' : ''}`}
          onClick={() => pickTab('response')}
        >
          {t('detail.tab.response')}
        </button>
        {ws && (
          <button className={`tab ${shown === 'messages' ? 'active' : ''}`} onClick={() => pickTab('messages')}>
            {t('detail.tab.messages')}{' '}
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
            <div className="dim">{t('detail.waiting-response')}</div>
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
  const { t } = useT();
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
            <span className="pill" title={t('detail.passthrough-title')}>
              {t('detail.passthrough')}
            </span>
          )}
        </div>
        {hiddenByFilter && <HiddenNote onClearFilter={onClearFilter} />}
        <div className="meta-line">
          <span>#{exchange.id}</span>
          <span>{new Date(exchange.started_at).toLocaleTimeString()}</span>
          <span>{elapsed} ms</span>
          {s?.sni && <span>{t('detail.sni', { sni: s.sni })}</span>}
          {exchange.error ? (
            <span className="error">{t('detail.error', { error: exchange.error })}</span>
          ) : exchange.state === 'pending' ? (
            <span className="live-text">{t('detail.connecting')}</span>
          ) : live ? (
            <span className="live-text">{t('detail.open')}</span>
          ) : (
            <span>{t('detail.closed')}</span>
          )}
        </div>
      </div>
      {frames.error && <div className="viewer-notice warn st-notice">{t('detail.frames-unavailable', { error: frames.error })}</div>}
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
  const { t } = useT();
  return (
    <div className="side" data-where={where}>
      <section className="headers">
        <h3>{t('detail.headers')}</h3>
        {(!headers || headers.length === 0) && <div className="dim">{t('detail.headers-none')}</div>}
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
        <h3>{t('detail.body')}</h3>
        {errorMsg && <div className="error-box">{errorMsg}</div>}
        {children}
      </section>
    </div>
  );
}
