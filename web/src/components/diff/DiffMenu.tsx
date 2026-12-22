// "Diff…" in the detail header (B4): the selected exchange becomes A, then
// suggestions for B (a replay's original, the previous / next call to the
// same endpoint), "Pick in the list…" and "Reopen last diff". Key d opens
// it; d again starts picking.
import { useEffect, useRef } from 'react';
import type { Exchange } from '../../types';
import { Icon } from '../../views/icons';
import { useT } from '../../i18n';
import { diffCandidates, type CandidateKind } from '../toolbox/diff';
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
  const { t } = useT();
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

  const icon = (kind: CandidateKind) => (kind === 'original' || kind === 'replay' ? 'replay' : kind === 'previous' ? 'up' : kind === 'next' ? 'down' : 'diff');
  return (
    <span className="df-menu-wrap" ref={ref}>
      <button type="button" className={open ? 'btn on' : 'btn'} aria-haspopup="menu" aria-expanded={open} title={t('diff.menu.title')} onClick={() => setOpen(!open)}>
        <Icon name="diff" size={12} /> {t('diff.menu.button')}
      </button>
      {open && (
        <div className="sc-pop sc-menu df-dmenu" role="menu">
          <div className="sc-mh">{t('diff.menu.heading', { id: selected.id })}</div>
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
                <Icon name={icon(c.kind)} size={12} />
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
              {t('diff.menu.no-next')}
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
            {t('diff.menu.pick')}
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
              {t('diff.menu.reopen', { a: diff.last.a, b: diff.last.b })}
            </button>
          )}
        </div>
      )}
    </span>
  );
}

export function PickBar({ diff, onCancel }: { diff: Diff; onCancel: () => void }) {
  const { t } = useT();
  const slot = diff.state.picking;
  if (!slot) return null;
  const other = slot === 'b' ? diff.state.a : diff.state.b;
  const L = slot.toUpperCase();
  return (
    <div className="pickbar" role="status">
      <span className={`df-L ${slot}`}>{L}</span>
      {other != null ? t('diff.pickbar.pick-with', { slot: L, id: other }) : t('diff.pickbar.pick', { slot: L })}
      <span className="pb-sp" />
      <span className="pb-hint">{t('diff.pickbar.hint')}</span>
      <span className="kc">Esc</span>
      <button type="button" onClick={onCancel} aria-label={t('diff.pickbar.cancel')}>
        <Icon name="x" size={10} />
      </button>
    </div>
  );
}
