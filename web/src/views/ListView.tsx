import type { Exchange } from '../types';
import { isDone } from '../types';
import { useNow } from '../useNow';

interface Props {
  exchanges: Exchange[];
  selectedId: number | null;
  onSelect: (id: number) => void;
}

export function ExchangeList({ exchanges, selectedId, onSelect }: Props) {
  const anyLive = exchanges.some((ex) => !isDone(ex));
  const now = useNow(anyLive, 1000);
  return (
    <div className="list">
      <div className="list-header">
        <span className="col-method">Method</span>
        <span className="col-status">Status</span>
        <span className="col-host">Host</span>
        <span className="col-path">Path</span>
        <span className="col-dur">ms</span>
      </div>
      <div className="list-body">
        {exchanges.length === 0 && (
          <div className="empty">
            Waiting for traffic… point a client at <code>http://localhost:8080</code>.
          </div>
        )}
        {exchanges.map((ex) => {
          const live = !isDone(ex);
          return (
          <button
            key={ex.id}
            className={`row ${selectedId === ex.id ? 'selected' : ''} ${ex.error ? 'errored' : ''} ${live ? 'live' : ''} ${ex.state === 'held' ? 'held' : ''}`}
            onClick={() => onSelect(ex.id)}
          >
            <span className={`col-method method-${ex.method}`}>{ex.method}</span>
            <span className={`col-status ${live && !ex.status ? 'status-pending' : statusClass(ex.status)}`}>
              {ex.error ? 'ERR' : ex.status || (live ? '…' : '—')}
              {ex.state === 'held' ? (
                <span
                  className={`held-badge ${ex.hold?.phase ?? ''}`}
                  title={`Held at a ${ex.hold?.phase ?? ''} breakpoint`}
                >
                  ⏸
                </span>
              ) : (
                live && <span className="live-dot" title={ex.state === 'pending' ? 'waiting for response' : 'streaming'} />
              )}
            </span>
            <span className="col-host" title={ex.host}>
              {ex.replay_of ? (
                <span className="replay-badge" title={`Replay of #${ex.replay_of}`}>
                  ↻{' '}
                </span>
              ) : null}
              {schemeIcon(ex.scheme)}
              {ex.host}
            </span>
            <span className="col-path" title={ex.path}>
              {ex.path}
            </span>
            <span className="col-dur">
              {live ? Math.max(ex.duration_ms, now - new Date(ex.started_at).getTime()) : ex.duration_ms}
            </span>
          </button>
          );
        })}
      </div>
    </div>
  );
}

function schemeIcon(s: string): string {
  return s === 'https' ? '🔒 ' : '';
}

function statusClass(s: number): string {
  if (!s) return 'status-none';
  if (s >= 500) return 'status-5xx';
  if (s >= 400) return 'status-4xx';
  if (s >= 300) return 'status-3xx';
  if (s >= 200) return 'status-2xx';
  return 'status-1xx';
}
