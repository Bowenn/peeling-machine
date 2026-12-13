import { useMemo, useState } from 'react';
import type { StreamFormat } from '../../body';
import { arrivalMs, parseStream, type StreamEntry } from './streams';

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

  const label = format === 'sse' ? 'event' : 'line';
  const count = entries.length - comments;

  return (
    <div className="stream-viewer">
      <div className="viewer-toolbar">
        <input
          className="viewer-search"
          placeholder={`Filter ${label}s…`}
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
        <span className="dim">
          {count} {label}
          {count === 1 ? '' : 's'}
          {live && <span className="live-badge">live</span>}
        </span>
        <span className="spacer" />
        {comments > 0 && (
          <label className="dim checkbox">
            <input type="checkbox" checked={showComments} onChange={(e) => setShowComments(e.target.checked)} />
            {comments} comment{comments === 1 ? '' : 's'}
          </label>
        )}
      </div>
      {!timing?.length && (
        <div className="viewer-notice">No arrival times recorded for this body; events are shown in order.</div>
      )}
      <div className="stream-list mono">
        {shown.length === 0 && <div className="dim stream-empty">{live ? 'Waiting for events…' : 'No events.'}</div>}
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
  const pretty = open ? prettyData(entry.data) : null;
  const firstLine = entry.data.split('\n', 1)[0];
  return (
    <div className={`stream-entry ${entry.kind === 'comment' ? 'stream-comment' : ''} ${pending ? 'stream-pending' : ''}`}>
      <button className="stream-head" onClick={onToggle}>
        <span className="stream-idx">{entry.kind === 'comment' ? ':' : `#${entry.seq}`}</span>
        <span className="stream-time" title={ms !== undefined ? new Date(start + ms).toISOString() : 'arrival time unknown'}>
          {ms !== undefined ? fmtOffset(ms) : '—'}
        </span>
        {entry.kind === 'event' && <span className="stream-event">{entry.event || 'message'}</span>}
        {entry.kind === 'comment' && <span className="stream-event dim">comment</span>}
        {entry.id !== undefined && <span className="stream-id">id={entry.id}</span>}
        <span className="stream-preview">{firstLine || <span className="dim">(empty data)</span>}</span>
        {pending && <span className="dim">receiving…</span>}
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
