import type { ReactNode } from 'react';

/**
 * Shared empty state for Timeline and Domains (the List can use it too).
 * `total` = exchanges before filtering: 0 → waiting for traffic; > 0 → the filter matches nothing.
 */
export function EmptyState({ total, onClearFilter, children }: { total: number; onClearFilter?: () => void; children?: ReactNode }) {
  const noTraffic = total === 0;
  return (
    <div className="empty b3-empty" role="status">
      <div className="ttl">{noTraffic ? 'Waiting for traffic…' : 'No exchanges match this filter'}</div>
      <div className="sub">
        {noTraffic
          ? 'Route a client through the proxy; exchanges appear here live.'
          : `0 / ${total} shown. Grouping and folding are not filters.`}
      </div>
      {!noTraffic && onClearFilter && (
        <button type="button" className="btn" onClick={onClearFilter}>
          Clear filter <kbd className="k">Esc</kbd>
        </button>
      )}
      {children}
    </div>
  );
}
