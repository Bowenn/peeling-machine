import type { HistoryState } from '../history';
import { PAGE_SIZE } from '../history';
import { rich, useT } from '../i18n';

/**
 * The "load older" row at the foot of every view (B2b): pages history from
 * the server search below what the GUI holds, and says how much matches.
 * `shown` = exchanges the view shows (after the filter).
 */
export function LoadOlder({ history, shown }: { history: HistoryState; shown: number }) {
  const { remaining, store, complete, loading, error, loadOlder } = history;
  const { t, formatNumber } = useT();
  const fmt = (n: number) => formatNumber(n);
  const local = complete ? null : (
    <span className="lo-note" title={t('views.older.filtered-here-title')}>
      {t('views.older.filtered-here')}
    </span>
  );
  let body;
  if (error) {
    body = (
      <>
        <span className="lo-err">{t('views.older.error', { error })}</span>
        <button type="button" className="btn lo-btn" onClick={loadOlder}>
          {t('views.older.retry')}
        </button>
      </>
    );
  } else if (remaining === 0) {
    body =
      store === 'ring' ? (
        <span className="lo-wrap" title={t('views.older.ring-end-title')}>
          {rich(t('views.older.ring-end'), { flag: <code>--store=sqlite</code> })}
        </span>
      ) : (
        <span>{t(store === 'sqlite' ? 'views.older.none-history' : 'views.older.none', { shown: fmt(shown) })}</span>
      );
  } else {
    body = (
      <>
        <button type="button" className="btn lo-btn" disabled={loading} onClick={loadOlder}>
          {loading
            ? t('views.older.loading')
            : t('views.older.load', { count: remaining == null ? PAGE_SIZE : fmt(Math.min(PAGE_SIZE, remaining)) })}
        </button>
        <span>
          {remaining == null
            ? t(store === 'sqlite' ? 'views.older.shown-history' : store === 'ring' ? 'views.older.shown-buffer' : 'views.older.shown', {
                shown: fmt(shown),
              })
            : t(store === 'sqlite' ? 'views.older.shown-of-history' : store === 'ring' ? 'views.older.shown-of-buffer' : 'views.older.shown-of', {
                n: remaining,
                shown: fmt(shown),
                all: fmt(shown + remaining),
                remaining: fmt(remaining),
              })}
        </span>
        {local}
      </>
    );
  }
  return (
    <div className="load-older" role="status" aria-live="polite">
      {body}
    </div>
  );
}
