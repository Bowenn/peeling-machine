import type { ReactElement } from 'react';
import type { NodeStats } from './exchange';
import { Icon } from './icons';

/**
 * Pills (ERR / 5xx / 4xx, worst first) followed by state counters (● live, ⏸ held, ⇄ rewritten, ↻ replays).
 * `compact` keeps only the worst pill plus "+" and drops the ⇄ / ↻ counters (narrow columns).
 * `flash` holds the keys whose count just went up: they get a 600 ms highlight.
 */
export function Badges({ s, compact = false, flash }: { s: NodeStats; compact?: boolean; flash?: ReadonlySet<string> }) {
  const f = (k: string) => (flash?.has(k) ? ' flash' : '');
  const pills: ReactElement[] = [];
  if (s.ee) pills.push(<span key="ee" className={'bd r' + f('ee')} title="Transport errors">ERR {s.ee}</span>);
  if (s.e5) pills.push(<span key="e5" className={'bd r' + f('e5')} title="Server errors">5xx {s.e5}</span>);
  if (s.e4) pills.push(<span key="e4" className={'bd y' + f('e4')} title="Client errors">4xx {s.e4}</span>);
  const shown = compact && pills.length > 1 ? [pills[0], <span key="more" className="sc d">+</span>] : pills;
  return (
    <>
      {shown}
      {s.live > 0 && (
        <span className="sc a" title="In flight (pending or receiving)">
          <i className="ld" />
          {s.live}
        </span>
      )}
      {s.held > 0 && (
        <span className="sc y" title="Held at a breakpoint">
          <Icon name="pause" size={10} sw={1} />
          {s.held}
        </span>
      )}
      {!compact && s.rw > 0 && (
        <span className="sc o" title="Rewritten or mocked">
          <Icon name="swap" size={11} sw={1.5} />
          {s.rw}
        </span>
      )}
      {!compact && s.rp > 0 && (
        <span className="sc p" title="Replays">
          <Icon name="replay" size={11} sw={1.5} />
          {s.rp}
        </span>
      )}
    </>
  );
}
