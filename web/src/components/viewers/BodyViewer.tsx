import { useMemo, useState } from 'react';
import {
  VIEWER_LABELS,
  base64ToBytes,
  detectViewer,
  findHeader,
  formatBytes,
  hasContentCoding,
  hexDump,
  mediaType,
  streamFormat,
  utf8Lenient,
  utf8Tolerant,
  type ViewerKind,
} from '../../body';
import type { DecodedBody, HeaderPair } from '../../types';
import { EventStreamViewer } from './EventStreamViewer';
import { JsonViewer } from './JsonViewer';
import { MediaViewer } from './MediaViewer';

interface Props {
  headers: HeaderPair[] | undefined;
  body: string | undefined; // base64, as captured
  truncated: boolean;
  decoded?: DecodedBody; // server-decoded copy when the body has a Content-Encoding
  decodeLoading?: boolean;
  decodeError?: string;
  timing?: [number, number][]; // resp_timing, offsets into the raw captured bytes
  startedAt: string;
  live: boolean; // exchange still in flight
}

const KINDS: ViewerKind[] = ['json', 'events', 'media', 'text', 'hex'];

// Picks a viewer from the content type and the bytes, with a manual override.
// Compressed bodies are shown decoded (server-side ?decode=1) unless the user
// asks for the raw bytes.
export function BodyViewer({ headers, body, truncated, decoded, decodeLoading, decodeError, timing, startedAt, live }: Props) {
  const [override, setOverride] = useState<ViewerKind | null>(null);
  const [showRaw, setShowRaw] = useState(false);

  const ct = findHeader(headers, 'content-type');
  const encoding = findHeader(headers, 'content-encoding');
  const compressed = hasContentCoding(encoding);

  const raw = useMemo(() => base64ToBytes(body), [body]);
  const decodedBytes = useMemo(() => (decoded?.body ? base64ToBytes(decoded.body) : null), [decoded?.body]);
  const usingDecoded = compressed && !showRaw && decodedBytes !== null;
  const bytes = usingDecoded ? decodedBytes! : raw;
  const text = useMemo(() => utf8Tolerant(bytes), [bytes]);

  const auto = detectViewer(ct, bytes, text);
  const kind = override ?? auto;
  const mt = mediaType(ct);

  if (raw.length === 0) {
    return <div className="dim">{live ? '(nothing captured yet)' : '(empty)'}</div>;
  }

  return (
    <div className="body-viewer">
      <div className="viewer-bar">
        <div className="viewer-switch" role="tablist" aria-label="Body viewer">
          {KINDS.map((k) => (
            <button
              key={k}
              role="tab"
              aria-selected={kind === k}
              className={`seg ${kind === k ? 'active' : ''}`}
              onClick={() => setOverride(k === auto ? null : k)}
              title={k === auto ? 'Picked automatically from the content type' : undefined}
            >
              {VIEWER_LABELS[k]}
              {k === auto && <span className="auto-dot" />}
            </button>
          ))}
        </div>
        <span className="dim viewer-size">
          {formatBytes(raw.length)}
          {truncated ? ' captured, truncated' : ''}
          {usingDecoded && ` → ${formatBytes(decodedBytes!.length)} decoded`}
        </span>
        {compressed && (
          <span className="encoding-chip">
            {encoding}
            {decodeLoading && !decoded && ' · decoding…'}
            {decodedBytes !== null && (
              <button className="link-btn" onClick={() => setShowRaw((v) => !v)}>
                {showRaw ? 'show decoded' : 'show raw'}
              </button>
            )}
          </span>
        )}
      </div>

      {truncated && kind !== 'media' && (
        <div className="viewer-notice warn">
          Only the first {formatBytes(raw.length)} were captured (BodyCap); the client received the whole body.
        </div>
      )}
      {compressed && decodeError && <div className="viewer-notice warn">Could not fetch the decoded body: {decodeError}</div>}
      {compressed && decoded?.error && (
        <div className="viewer-notice warn">
          Decoding {decoded.encoding} stopped: {decoded.error}
          {decodedBytes?.length ? ` — showing the ${formatBytes(decodedBytes.length)} recovered.` : '.'}
          {truncated && ' The captured copy is truncated, so this is expected.'}
        </div>
      )}
      {compressed && decoded?.truncated && (
        <div className="viewer-notice">Decoded output was capped at 8 MiB.</div>
      )}

      {kind === 'json' &&
        (text !== null ? <JsonViewer text={text} /> : <div className="viewer-notice">This body is not UTF-8 text.</div>)}
      {kind === 'events' && (
        <EventStreamViewer
          bytes={bytes}
          format={streamFormat(mt) ?? (text?.includes('data:') ? 'sse' : 'ndjson')}
          timing={usingDecoded ? undefined : timing}
          startedAt={startedAt}
          live={live}
        />
      )}
      {kind === 'media' && (
        <MediaViewer bytes={bytes} contentType={ct} truncated={truncated || !!decoded?.error} />
      )}
      {kind === 'text' && (
        <>
          {text === null && <div className="viewer-notice">Not valid UTF-8; invalid bytes are shown as �.</div>}
          <pre className="body-pre">{text ?? utf8Lenient(bytes)}</pre>
        </>
      )}
      {kind === 'hex' && <pre className="body-pre hex">{hexDump(bytes)}</pre>}
    </div>
  );
}
