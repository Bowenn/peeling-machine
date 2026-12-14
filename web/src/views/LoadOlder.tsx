import type { HistoryState } from '../history';
import { PAGE_SIZE } from '../history';

const fmt = (n: number) => n.toLocaleString();

/**
 * The "load older" row at the foot of every view (B2b): pages history from
 * the server search below what the GUI holds, and says how much matches.
 * `shown` = exchanges the view shows (after the filter).
 */
export function LoadOlder({ history, shown }: { history: HistoryState; shown: number }) {
  const { remaining, store, complete, loading, error, loadOlder } = history;
  const local = complete ? null : (
    <span className="lo-note" title="Some terms of this filter can't be searched on the server, so each page is filtered here: pages can come back short and counts are upper bounds.">
      filtered here
    </span>
  );
  let body;
  if (error) {
    body = (
      <>
        <span className="lo-err">Couldn't load older exchanges: {error}</span>
        <button type="button" className="btn lo-btn" onClick={loadOlder}>
          Retry
        </button>
      </>
    );
  } else if (remaining === 0) {
    body =
      store === 'ring' ? (
        <span className="lo-wrap" title="The in-memory store keeps only the newest exchanges (--buffer-size, 1000 by default). Run with --store=sqlite to keep history across restarts and search all of it.">
          Nothing older in memory. Run with <code>--store=sqlite</code> to keep history.
        </span>
      ) : (
        <span>
          {fmt(shown)} shown · nothing older matches
          {store === 'sqlite' ? ' in the saved history' : ''}
        </span>
      );
  } else {
    body = (
      <>
        <button type="button" className="btn lo-btn" disabled={loading} onClick={loadOlder}>
          {loading ? 'Loading…' : `Load ${remaining == null ? PAGE_SIZE : fmt(Math.min(PAGE_SIZE, remaining))} older`}
        </button>
        <span>
          {remaining == null
            ? `${fmt(shown)} shown`
            : `${fmt(shown)} of ${fmt(shown + remaining)} shown · ${fmt(remaining)} older ${remaining === 1 ? 'match' : 'matches'}`}
          {store === 'sqlite' ? ' in history' : store === 'ring' ? ' in the buffer' : ''}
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
