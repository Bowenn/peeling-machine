import { useEffect, useState } from 'react';
import type { Exchange, HeaderPair } from '../types';
import { decodeBody, findHeader, prettyPrintIfJSON } from '../body';
import { ApiError, replayExchange } from '../api';

interface Props {
  exchange: Exchange | undefined;
  originalAvailable: boolean; // the exchange this one replays is still listed
  onSelect: (id: number) => void;
  onReplayed: (ex: Exchange) => void;
  onEditReplay: (ex: Exchange) => void;
}

type Tab = 'request' | 'response';

export function ExchangeDetail({
  exchange,
  originalAvailable,
  onSelect,
  onReplayed,
  onEditReplay,
}: Props) {
  const [tab, setTab] = useState<Tab>('request');
  const [replaying, setReplaying] = useState(false);
  const [replayError, setReplayError] = useState<string | null>(null);

  useEffect(() => setReplayError(null), [exchange?.id]);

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

  return (
    <div className="detail">
      <div className="detail-header">
        <div className="detail-actions">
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
            onClick={() => onEditReplay(exchange)}
            title="Edit method, URL, headers or body, then send"
          >
            Edit &amp; Replay
          </button>
        </div>
        <div className="url-line">
          <span className={`pill method-${exchange.method}`}>{exchange.method}</span>
          <span className="scheme">{exchange.scheme}://</span>
          <span className="host">{exchange.host}</span>
          <span className="path">{exchange.path}</span>
        </div>
        <div className="meta-line">
          <span>#{exchange.id}</span>
          <span>{new Date(exchange.started_at).toLocaleTimeString()}</span>
          <span>{exchange.duration_ms} ms</span>
          {exchange.error ? (
            <span className="error">error: {exchange.error}</span>
          ) : (
            <span>status: {exchange.status}</span>
          )}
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
        </div>
        {replayError && <div className="error-box replay-error">{replayError}</div>}
      </div>

      <div className="tabs">
        <button
          className={`tab ${tab === 'request' ? 'active' : ''}`}
          onClick={() => setTab('request')}
        >
          Request
        </button>
        <button
          className={`tab ${tab === 'response' ? 'active' : ''}`}
          onClick={() => setTab('response')}
        >
          Response
        </button>
      </div>

      {tab === 'request' ? (
        <Side
          headers={exchange.req_headers}
          body={exchange.req_body}
          truncated={exchange.req_truncated}
        />
      ) : (
        <Side
          headers={exchange.resp_headers}
          body={exchange.resp_body}
          truncated={exchange.resp_truncated}
          errorMsg={exchange.error}
        />
      )}
    </div>
  );
}

function Side({
  headers,
  body,
  truncated,
  errorMsg,
}: {
  headers: HeaderPair[] | undefined;
  body: string | undefined;
  truncated: boolean | undefined;
  errorMsg?: string;
}) {
  const ct = findHeader(headers, 'content-type');
  const decoded = decodeBody(body);
  const display = decoded.isBinary ? decoded.text : prettyPrintIfJSON(decoded.text, ct);

  return (
    <div className="side">
      <section className="headers">
        <h3>Headers</h3>
        {(!headers || headers.length === 0) && <div className="dim">(none)</div>}
        <table>
          <tbody>
            {headers?.map(([k, v], i) => (
              <tr key={i}>
                <td className="hdr-name">{k}</td>
                <td className="hdr-val">{v}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>

      <section className="body">
        <h3>
          Body{' '}
          <span className="dim">
            ({decoded.byteLength} bytes
            {truncated ? ', truncated' : ''}
            {decoded.isBinary ? ', binary — hex preview' : ''})
          </span>
        </h3>
        {errorMsg && <div className="error-box">{errorMsg}</div>}
        {decoded.byteLength === 0 && !errorMsg ? (
          <div className="dim">(empty)</div>
        ) : (
          <pre className="body-pre">{display}</pre>
        )}
      </section>
    </div>
  );
}
