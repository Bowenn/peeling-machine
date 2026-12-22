import type { ReactNode } from 'react';
import { rich, useT } from '../i18n';

/**
 * Shared empty state for Timeline and Domains (the List can use it too).
 * `total` = exchanges before filtering: 0 → waiting for traffic; > 0 → the filter matches nothing.
 */
export function EmptyState({ total, onClearFilter, children }: { total: number; onClearFilter?: () => void; children?: ReactNode }) {
  const { t } = useT();
  const noTraffic = total === 0;
  return (
    <div className="empty b3-empty" role="status">
      <div className="ttl">{noTraffic ? t('views.empty.waiting') : t('views.empty.no-match')}</div>
      <div className="sub">
        {noTraffic
          ? t('views.empty.waiting-sub')
          : t('views.empty.no-match-sub', { total })}
      </div>
      {!noTraffic && onClearFilter && (
        <button type="button" className="btn" onClick={onClearFilter}>
          {rich(t('views.empty.clear'), { key: <kbd className="k">Esc</kbd> })}
        </button>
      )}
      {children}
    </div>
  );
}
