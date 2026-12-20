// "Diff…" in the detail header (B4): the selected exchange becomes A, then
// suggestions for B (a replay's original, the previous / next call to the
// same endpoint), "Pick in the list…" and "Reopen last diff". Key d opens
// it; d again starts picking.
import { useEffect, useRef } from 'react';
import type { Exchange } from '../../types';
import { Icon } from '../../views/icons';
import { diffCandidates } from '../toolbox/diff';
import type { Diff } from './useDiff';

// Whether Enter belongs to the focused element: a field, or a button or link
// (a menu item activates itself) other than the Diff… toggle, where Enter
// takes the first suggestion as its ↵ hint says.
function ownKeys(t: HTMLElement): boolean {
  if (t.closest('input,textarea,select')) return true;
  return !!t.closest('button,a') && !t.closest('.df-menu-wrap > button');
}

export function DiffMenu({
  selected,
  listed,
  diff,
  open,
  setOpen,
}: {
  selected: Exchange;
  listed: Exchange[];
  diff: Diff;
  open: boolean;
  setOpen: (v: boolean) => void;
}) {
  const ref = useRef<HTMLSpanElement>(null);
  const cands = diffCandidates(selected, listed);
  const route = (e: Exchange) => `${e.method} ${e.host}${e.path.split('?')[0]}`;
  const hasNext = listed.some((e) => e.id > selected.id && route(e) === route(selected));

  useEffect(() => {
    if (!open) return;
    const down = (e: Event) => !ref.current?.contains(e.target as Node) && setOpen(false);
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        setOpen(false);
      } else if (e.key === 'Enter' && cands[0] && !ownKeys(e.target as HTMLElement)) {
        e.preventDefault();
        diff.open(selected.id, cands[0].ex.id);
        setOpen(false);
      }
    };
    document.addEventListener('pointerdown', down);
    document.addEventListener('keydown', key, true);
    return () => {
      document.removeEventListener('pointerdown', down);
      document.removeEventListener('keydown', key, true);
    };
  }, [open, setOpen, cands, diff, selected.id]);

  const icon = (why: string) => (why.startsWith('original') || why.startsWith('replay') ? 'replay' : why.startsWith('previous') ? 'up' : why.startsWith('next') ? 'down' : 'diff');
  return (
    <span className="df-menu-wrap" ref={ref}>
      <button type="button" className={open ? 'btn on' : 'btn'} aria-haspopup="menu" aria-expanded={open} title="Compare with another exchange (d)" onClick={() => setOpen(!open)}>
        <Icon name="diff" size={12} /> Diff…
      </button>
      {open && (
        <div className="sc-pop sc-menu df-dmenu" role="menu">
          <div className="sc-mh">Diff #{selected.id} with…</div>
          {cands.map((c, i) => (
            <button
              key={c.ex.id}
              type="button"
              className="sc-mi"
              role="menuitem"
              onClick={() => {
                diff.open(selected.id, c.ex.id);
                setOpen(false);
              }}
            >
              <span className="sc-gl">
                <Icon name={icon(c.why)} size={12} />
              </span>
              #{c.ex.id} · {c.why}
              {i === 0 && (
                <>
                  <span className="sc-sp" />
                  <span className="kc">↵</span>
                </>
              )}
            </button>
          ))}
          {!hasNext && (
            <button type="button" className="sc-mi" disabled>
              <span className="sc-gl">
                <Icon name="down" size={12} />
              </span>
              Next same URL · none yet
            </button>
          )}
          <div className="sc-msep" />
          <button
            type="button"
            className="sc-mi"
            role="menuitem"
            onClick={() => {
              diff.pick(selected.id);
              setOpen(false);
            }}
          >
            <span className="sc-gl">
              <Icon name="cursor" size={12} />
            </span>
            Pick in the list…
            <span className="sc-sp" />
            <span className="kc">d</span>
          </button>
          {diff.last && (
            <button
              type="button"
              className="sc-mi"
              role="menuitem"
              onClick={() => {
                diff.open(diff.last!.a, diff.last!.b);
                setOpen(false);
              }}
            >
              <span className="sc-gl">
                <Icon name="diff" size={12} />
              </span>
              Reopen last diff (#{diff.last.a} ↔ #{diff.last.b})
            </button>
          )}
        </div>
      )}
    </span>
  );
}

export function PickBar({ diff, onCancel }: { diff: Diff; onCancel: () => void }) {
  const slot = diff.state.picking;
  if (!slot) return null;
  const other = slot === 'b' ? diff.state.a : diff.state.b;
  return (
    <div className="pickbar" role="status">
      <span className={`df-L ${slot}`}>{slot.toUpperCase()}</span>
      Pick {slot.toUpperCase()} {other != null ? `to diff with #${other}` : 'for the diff'}
      <span className="pb-sp" />
      <span className="pb-hint">click a row ·</span>
      <span className="kc">Esc</span>
      <button type="button" onClick={onCancel} aria-label="Cancel picking">
        <Icon name="x" size={10} />
      </button>
    </div>
  );
}
