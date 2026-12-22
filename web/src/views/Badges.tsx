import type { ReactElement } from 'react';
import type { NodeStats } from './exchange';
import { Icon } from './icons';
import { useT } from '../i18n';

/**
 * Pills (ERR / 5xx / 4xx, worst first) followed by state counters (● live, ⏸ held, ⇄ rewritten, ↻ replays).
 * `compact` keeps only the worst pill plus "+" and drops the ⇄ / ↻ counters (narrow columns).
 * `flash` holds the keys whose count just went up: they get a 600 ms highlight.
 */
export function Badges({ s, compact = false, flash }: { s: NodeStats; compact?: boolean; flash?: ReadonlySet<string> }) {
  const { t } = useT();
  const f = (k: string) => (flash?.has(k) ? ' flash' : '');
  const pills: ReactElement[] = [];
  if (s.ee) pills.push(<span key="ee" className={'bd r' + f('ee')} title={t('views.badge.transport-errors')}>ERR {s.ee}</span>);
  if (s.e5) pills.push(<span key="e5" className={'bd r' + f('e5')} title={t('views.badge.server-errors')}>5xx {s.e5}</span>);
  if (s.e4) pills.push(<span key="e4" className={'bd y' + f('e4')} title={t('views.badge.client-errors')}>4xx {s.e4}</span>);
  const shown = compact && pills.length > 1 ? [pills[0], <span key="more" className="sc d">+</span>] : pills;
  return (
    <>
      {shown}
      {s.live > 0 && (
        <span className="sc a" title={t('views.badge.live')}>
          <i className="ld" />
          {s.live}
        </span>
      )}
      {s.held > 0 && (
        <span className="sc y" title={t('views.badge.held')}>
          <Icon name="pause" size={10} sw={1} />
          {s.held}
        </span>
      )}
      {!compact && s.rw > 0 && (
        <span className="sc o" title={t('views.badge.rewritten')}>
          <Icon name="swap" size={11} sw={1.5} />
          {s.rw}
        </span>
      )}
      {!compact && s.rp > 0 && (
        <span className="sc p" title={t('views.badge.replays')}>
          <Icon name="replay" size={11} sw={1.5} />
          {s.rp}
        </span>
      )}
    </>
  );
}
