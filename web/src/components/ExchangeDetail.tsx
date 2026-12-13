import { useState } from 'react';
import type { Exchange, HeaderPair } from '../types';
import { isDone } from '../types';
import { useDecodedBodies } from '../useDecodedBodies';
import { useNow } from '../useNow';
import { BodyViewer } from './viewers/BodyViewer';

interface Props {
  exchange: Exchange | undefined;
}

type Tab = 'request' | 'response';

export function ExchangeDetail({ exchange }: Props) {
  const [tab, setTab] = useState<Tab>('request');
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

  const elapsed = live ? Math.max(exchange.duration_ms, now - new Date(exchange.started_at).getTime()) : exchange.duration_ms;

  return (
    <div className="detail">
      <div className="detail-header">
        <div className="url-line">
          <span className={`pill method-${exchange.method}`}>{exchange.method}</span>
          <span className="scheme">{exchange.scheme}://</span>
          <span className="host">{exchange.host}</span>
          <span className="path">{exchange.path}</span>
        </div>
        <div className="meta-line">
          <span>#{exchange.id}</span>
          <span>{new Date(exchange.started_at).toLocaleTimeString()}</span>
          <span>{elapsed} ms</span>
          {exchange.error ? (
            <span className="error">error: {exchange.error}</span>
          ) : exchange.state === 'pending' ? (
            <span className="live-text">waiting for response…</span>
          ) : (
            <span>status: {exchange.status}</span>
          )}
          {exchange.state === 'receiving' && <span className="live-text">streaming…</span>}
        </div>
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
        <Side key={`${exchange.id}-req`} headers={exchange.req_headers}>
          <BodyViewer
            headers={exchange.req_headers}
            body={exchange.req_body}
            truncated={!!exchange.req_truncated}
            decoded={decoded.data?.req_decoded}
            decodeLoading={decoded.loading}
            decodeError={decoded.error}
            startedAt={exchange.started_at}
            live={false}
          />
        </Side>
      ) : (
        <Side key={`${exchange.id}-resp`} headers={exchange.resp_headers} errorMsg={exchange.error}>
          {exchange.state === 'pending' ? (
            <div className="dim">Waiting for the response…</div>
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

function Side({
  headers,
  errorMsg,
  children,
}: {
  headers: HeaderPair[] | undefined;
  errorMsg?: string;
  children: React.ReactNode;
}) {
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
        <h3>Body</h3>
        {errorMsg && <div className="error-box">{errorMsg}</div>}
        {children}
      </section>
    </div>
  );
}
