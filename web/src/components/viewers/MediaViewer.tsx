import { useEffect, useState } from 'react';
import { mediaKind, mediaType, sniffedImageType } from '../../body';
import { useT } from '../../i18n';

interface Props {
  bytes: Uint8Array;
  contentType: string | undefined;
  truncated: boolean;
}

// Blob URLs share the GUI's origin, so a blob typed text/html or
// image/svg+xml would run script if opened in its own tab. Only types a
// browser can never execute get a typed blob; SVG goes through a data: URL
// (opaque origin, top-level navigation blocked); anything else is octet-stream.
const SAFE_IMAGE = /^image\/(png|jpeg|pjpeg|gif|webp|avif|bmp|x-icon|vnd\.microsoft\.icon|apng)$/;
const SAFE_AV = /^(audio|video)\/[a-z0-9.+-]+$/;

function safeType(mt: string, bytes: Uint8Array): string {
  if (SAFE_IMAGE.test(mt) || SAFE_AV.test(mt)) return mt;
  return sniffedImageType(bytes) ?? 'application/octet-stream';
}

function svgDataUrl(bytes: Uint8Array): string {
  let bin = '';
  for (let i = 0; i < bytes.length; i += 0x8000) {
    bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return `data:image/svg+xml;base64,${btoa(bin)}`;
}

// Renders captured bytes as an image / audio / video element. A capture cut
// by BodyCap is incomplete: images render partly, and audio/video may not
// play or stop early.
export function MediaViewer({ bytes, contentType, truncated }: Props) {
  const { t } = useT();
  const mt = mediaType(contentType);
  const kind = mediaKind(mt, bytes) ?? 'image';
  const svg = mt === 'image/svg+xml';
  const blobType = svg ? mt : safeType(mt, bytes);
  const [failed, setFailed] = useState(false);
  const [dims, setDims] = useState<string | null>(null);
  const [url, setUrl] = useState<string | null>(null);

  // Created and revoked in one effect so StrictMode's double run never leaves
  // a revoked URL in use.
  useEffect(() => {
    setFailed(false);
    setDims(null);
    if (svg) {
      setUrl(svgDataUrl(bytes));
      return;
    }
    const u = URL.createObjectURL(new Blob([bytes as BlobPart], { type: blobType }));
    setUrl(u);
    return () => URL.revokeObjectURL(u);
  }, [bytes, blobType, svg]);

  return (
    <div className="media-viewer">
      {truncated && (
        <div className="viewer-notice warn">
          {t(kind === 'image' ? 'viewer.media.truncated-image' : kind === 'audio' ? 'viewer.media.truncated-audio' : 'viewer.media.truncated-video')}
        </div>
      )}
      {failed && <div className="viewer-notice warn">{t('viewer.media.failed', { type: blobType })}</div>}
      {url && kind === 'image' && (
        <div className="media-frame checker">
          <img
            src={url}
            alt={t('viewer.media.alt')}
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
