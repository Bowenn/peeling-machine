import { useEffect, useRef } from 'react';
import type * as React from 'react';
import type { ReactNode } from 'react';
import type { Exchange } from '../types';
import { isDone } from '../types';
import { useNow } from '../useNow';
import { EmptyState } from './EmptyState';
import { HeldChip, Icon } from './icons';
import { DiffTag } from './diffTags';
import { isStream, methodClass, methodLabel, streamSummary } from '../stream';
import { useT } from '../i18n';

interface Props {
  /** The filtered exchanges, newest first. */
  exchanges: Exchange[];
  /** Exchanges before filtering, for the empty state. */
  total: number;
  selectedId: number | null;
  onSelect: (id: number | null) => void;
  onClearFilter?: () => void;
  /** Shown below the rows (the "load older" control). */
  footer?: ReactNode;
}

export function ListView({ exchanges, total, selectedId, onSelect, onClearFilter, footer }: Props) {
  const { t } = useT();
  const anyLive = exchanges.some((ex) => !isDone(ex));
  const now = useNow(anyLive, 1000);
  const body = useRef<HTMLDivElement>(null);

  // Keep the selection in view: on mount (a view switch) and when it changes.
  useEffect(() => {
    if (selectedId == null) return;
    body.current?.querySelector(`[data-id="${selectedId}"]`)?.scrollIntoView({ block: 'nearest' });
  }, [selectedId]);

  const onKeyDown = (ev: React.KeyboardEvent) => {
    if (ev.metaKey || ev.ctrlKey || ev.altKey) return;
    const i = exchanges.findIndex((e) => e.id === selectedId);
    let next: Exchange | undefined;
    if (ev.key === 'ArrowDown') next = exchanges[i < 0 ? 0 : i + 1];
    else if (ev.key === 'ArrowUp') next = exchanges[i < 0 ? 0 : i - 1];
    else if (ev.key === 'Home') next = exchanges[0];
    else if (ev.key === 'End') next = exchanges[exchanges.length - 1];
    else if (ev.key === 'Escape' && selectedId != null) {
      onSelect(null);
      ev.preventDefault();
      return;
    } else return;
    ev.preventDefault();
    if (next) onSelect(next.id);
  };

  return (
    <div className="list">
      <div className="list-header">
        <span className="col-method" title={t('views.list.method')}>{t('views.list.method')}</span>
        <span className="col-status" title={t('views.list.status')}>{t('views.list.status')}</span>
        <span className="col-host" title={t('views.list.host')}>{t('views.list.host')}</span>
        <span className="col-path" title={t('views.list.path')}>{t('views.list.path')}</span>
        <span className="col-dur">ms</span>
      </div>
      {exchanges.length === 0 ? (
        <EmptyState total={total} onClearFilter={onClearFilter} />
      ) : (
        <div className="list-body" ref={body} tabIndex={0} onKeyDown={onKeyDown} aria-label={t('views.list.aria')}>
          {exchanges.map((ex) => {
            const live = !isDone(ex);
            return (
              <button
                key={ex.id}
                data-id={ex.id}
                tabIndex={-1}
                className={`row ${selectedId === ex.id ? 'selected' : ''} ${ex.error ? 'errored' : ''} ${live ? 'live' : ''} ${ex.state === 'held' ? 'held' : ''}`}
                onClick={() => onSelect(ex.id)}
              >
                <span className={`col-method ${methodClass(ex)}`}>
                  <DiffTag id={ex.id} />
                  {methodLabel(ex)}
                </span>
                <span
                  className={`col-status ${live && !ex.status ? 'status-pending' : isStream(ex) && !ex.error ? 'status-1xx' : statusClass(ex.status)}`}
                >
                  {ex.error ? 'ERR' : ex.status || (live ? '…' : '—')}
                  {ex.state === 'held' ? (
                    <HeldChip phase={ex.hold?.phase} />
                  ) : (
                    live && <span className="live-dot" title={ex.state === 'pending' ? t('views.list.waiting') : t('views.list.streaming')} />
                  )}
                </span>
                <span className="col-host" title={ex.host}>
                  {ex.replay_of ? (
                    <span className="replay-badge" title={t('views.replay-of', { id: ex.replay_of })}>
                      <Icon name="replay" size={11} sw={1.8} />
                    </span>
                  ) : null}
                  {(ex.scheme === 'https' || ex.stream?.passthrough) && (
                    <span className="lock-icon" title="HTTPS">
                      <Icon name="lock" size={11} />
                    </span>
                  )}
                  {ex.host}
                </span>
                {ex.path || !isStream(ex) ? (
                  <span className="col-path" title={ex.path}>
                    {ex.path}
                  </span>
                ) : (
                  <span className="col-path stream-sum">{streamSummary(ex)}</span>
                )}
                <span className="col-dur">
                  {live ? Math.max(ex.duration_ms, now - new Date(ex.started_at).getTime()) : ex.duration_ms}
                </span>
              </button>
            );
          })}
        </div>
      )}
      {footer}
    </div>
  );
}

function statusClass(s: number): string {
  if (!s) return 'status-none';
  if (s >= 500) return 'status-5xx';
  if (s >= 400) return 'status-4xx';
  if (s >= 300) return 'status-3xx';
  if (s >= 200) return 'status-2xx';
  return 'status-1xx';
}
