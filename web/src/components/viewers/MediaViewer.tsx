import { useEffect, useState } from 'react';
import { mediaKind, mediaType, sniffedImageType } from '../../body';

interface Props {
  bytes: Uint8Array;
  contentType: string | undefined;
  truncated: boolean;
}

// Renders captured bytes as an image / audio / video element through a blob
// URL. A capture cut by BodyCap is incomplete: images render partly, and
// audio/video may not play or stop early.
export function MediaViewer({ bytes, contentType, truncated }: Props) {
  const mt = mediaType(contentType);
  const kind = mediaKind(mt, bytes) ?? 'image';
  const blobType = mt || sniffedImageType(bytes) || 'application/octet-stream';
  const [failed, setFailed] = useState(false);
  const [dims, setDims] = useState<string | null>(null);
  const [url, setUrl] = useState<string | null>(null);

  // Created and revoked in one effect so StrictMode's double run never leaves
  // a revoked URL in use.
  useEffect(() => {
    const u = URL.createObjectURL(new Blob([bytes as BlobPart], { type: blobType }));
    setUrl(u);
    setFailed(false);
    setDims(null);
    return () => URL.revokeObjectURL(u);
  }, [bytes, blobType]);

  return (
    <div className="media-viewer">
      {truncated && (
        <div className="viewer-notice warn">
          The body was truncated by the capture cap (BodyCap), so this {kind} is incomplete
          {kind === 'image' ? ' and may render partly.' : ' and may not play, or may stop early.'}
        </div>
      )}
      {failed && <div className="viewer-notice warn">The browser could not decode this body as {blobType}.</div>}
      {url && kind === 'image' && (
        <div className="media-frame checker">
          <img
            src={url}
            alt="response body"
            onError={() => setFailed(true)}
            onLoad={(e) => setDims(`${e.currentTarget.naturalWidth} × ${e.currentTarget.naturalHeight}`)}
          />
        </div>
      )}
      {url && kind === 'audio' && <audio controls src={url} onError={() => setFailed(true)} />}
      {url && kind === 'video' && (
        <video controls src={url} className="media-video" onError={() => setFailed(true)} />
      )}
      <div className="dim media-meta">
        {blobType}
        {dims && ` · ${dims}`}
      </div>
    </div>
  );
}
