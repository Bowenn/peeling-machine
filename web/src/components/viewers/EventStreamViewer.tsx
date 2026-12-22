import { useMemo, useState } from 'react';
import type { StreamFormat } from '../../body';
import { arrivalMs, parseStream, type StreamEntry } from './streams';
import { useT } from '../../i18n';

interface Props {
  bytes: Uint8Array;
  format: StreamFormat;
  timing?: [number, number][];
  startedAt: string;
  live: boolean; // the exchange is still receiving
}

function prettyData(data: string): { text: string; json: boolean } {
  const t = data.trimStart();
  if (t.startsWith('{') || t.startsWith('[')) {
    try {
      return { text: JSON.stringify(JSON.parse(data), null, 2), json: true };
    } catch {
      /* not JSON */
    }
  }
  return { text: data, json: false };
}

function fmtOffset(ms: number): string {
  return ms < 1000 ? `+${ms} ms` : `+${(ms / 1000).toFixed(3)} s`;
}

export function EventStreamViewer({ bytes, format, timing, startedAt, live }: Props) {
  const { t } = useT();
  const entries = useMemo(() => parseStream(format, bytes), [format, bytes]);
  const [filter, setFilter] = useState('');
  const [showComments, setShowComments] = useState(false);
  const [open, setOpen] = useState<Set<number>>(() => new Set());
  const start = useMemo(() => new Date(startedAt).getTime(), [startedAt]);

  const comments = entries.filter((e) => e.kind === 'comment').length;
  const q = filter.trim().toLowerCase();
  const shown = entries.filter(
    (e) =>
      (showComments || e.kind !== 'comment') &&
      (!q || e.data.toLowerCase().includes(q) || (e.event ?? '').toLowerCase().includes(q)),
  );

  const toggle = (i: number) =>
    setOpen((prev) => {
      const next = new Set(prev);
      if (next.has(i)) next.delete(i);
      else next.add(i);
      return next;
    });

  const sse = format === 'sse';
  const count = entries.length - comments;

  return (
    <div className="stream-viewer">
      <div className="viewer-toolbar">
        <input
          className="viewer-search"
          placeholder={sse ? t('viewer.events.filter-sse') : t('viewer.events.filter-ndjson')}
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
        <span className="dim">
          {sse ? t('viewer.events.count-sse', { n: count }) : t('viewer.events.count-ndjson', { n: count })}
          {live && <span className="live-badge">{t('viewer.events.live')}</span>}
        </span>
        <span className="spacer" />
        {comments > 0 && (
          <label className="dim checkbox">
            <input type="checkbox" checked={showComments} onChange={(e) => setShowComments(e.target.checked)} />
            {t('viewer.events.comments', { n: comments })}
          </label>
        )}
      </div>
      {!timing?.length && (
        <div className="viewer-notice">{t('viewer.events.no-timing')}</div>
      )}
      <div className="stream-list mono">
        {shown.length === 0 && <div className="dim stream-empty">{live ? t('viewer.events.waiting') : t('viewer.events.none')}</div>}
        {shown.map((e) => (
          <EntryRow
            key={e.index}
            entry={e}
            ms={arrivalMs(timing, e.endOffset)}
            start={start}
            open={open.has(e.index)}
            onToggle={() => toggle(e.index)}
            pending={!e.complete && live}
          />
        ))}
      </div>
    </div>
  );
}

function EntryRow({
  entry,
  ms,
  start,
  open,
  onToggle,
  pending,
}: {
  entry: StreamEntry;
  ms: number | undefined;
  start: number;
  open: boolean;
  onToggle: () => void;
  pending: boolean;
}) {
  const { t } = useT();
  const pretty = open ? prettyData(entry.data) : null;
  const firstLine = entry.data.split('\n', 1)[0];
  return (
    <div className={`stream-entry ${entry.kind === 'comment' ? 'stream-comment' : ''} ${pending ? 'stream-pending' : ''}`}>
      <button className="stream-head" onClick={onToggle}>
        <span className="stream-idx">{entry.kind === 'comment' ? ':' : `#${entry.seq}`}</span>
        <span className="stream-time" title={ms !== undefined ? new Date(start + ms).toISOString() : t('viewer.events.time-unknown')}>
          {ms !== undefined ? fmtOffset(ms) : '—'}
        </span>
        {entry.kind === 'event' && <span className="stream-event">{entry.event || 'message'}</span>}
        {entry.kind === 'comment' && <span className="stream-event dim">{t('viewer.events.comment')}</span>}
        {entry.id !== undefined && <span className="stream-id">id={entry.id}</span>}
        <span className="stream-preview">{firstLine || <span className="dim">{t('viewer.events.empty-data')}</span>}</span>
        {pending && <span className="dim">{t('viewer.events.receiving')}</span>}
      </button>
      {open && pretty && (
        <pre className={`body-pre stream-data ${pretty.json ? 'is-json' : ''}`}>
          {pretty.text}
          {entry.retry !== undefined && `\n\nretry: ${entry.retry}`}
        </pre>
      )}
    </div>
  );
}
