// Manage shortcuts (drag or ↑ ↓ to reorder, ✎ edit, × remove) and the
// keyboard shortcuts sheet (?), B4.
import { useEffect, useState, type ReactNode } from 'react';
import { Icon } from '../../views/icons';
import { GLYPH } from './ShortcutRail';
import { KeyCaps } from './ShortcutEditor';
import { isMac } from './keys';
import { escapeCloses } from '../modalKeys';
import { MAX_SHORTCUTS } from './shortcuts';
import type { Shortcuts } from './useShortcuts';

const KIND: Record<string, string> = {
  'replay-selected': 'replay',
  'apply-filter': 'filter',
  'toggle-throttle': 'throttle',
  'toggle-breakpoint': 'breakpoint',
  clear: 'clear',
};

function Modal({ title, right, onClose, width, children }: { title: string; right?: ReactNode; onClose: () => void; width: number; children: ReactNode }) {
  useEffect(() => {
    // Not when the shortcut editor over Manage took the Escape.
    const on = (e: KeyboardEvent) => escapeCloses(e, false) && onClose();
    document.addEventListener('keydown', on);
    return () => document.removeEventListener('keydown', on);
  }, [onClose]);
  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal sc-modal" style={{ maxWidth: width }} role="dialog" aria-modal="true" aria-label={title}>
        <div className="sc-mhead">
          <span className="sc-mtitle">{title}</span>
          <span className="sc-sp" />
          {right}
          <button type="button" className="sd-x" onClick={onClose} aria-label="Close">
            <Icon name="x" size={11} />
          </button>
        </div>
        {children}
      </div>
    </div>
  );
}

export function ManageShortcuts({ sc }: { sc: Shortcuts }) {
  const list = sc.config.shortcuts;
  const mac = isMac();
  const [drag, setDrag] = useState<string | null>(null);
  const close = () => sc.setManageOpen(false);
  return (
    <Modal title="Manage shortcuts" right={<span className="sc-count">{list.length} of {MAX_SHORTCUTS}</span>} onClose={close} width={420}>
      {sc.readOnly && <div className="sc-fmsg o sc-pad">Saved by a newer version of the GUI: shown read-only.</div>}
      <div className="sc-mgr-list">
        {list.length === 0 && <div className="sc-note sc-pad">No shortcut buttons yet.</div>}
        {list.map((s, i) => (
          <div
            key={s.id}
            className={drag === s.id ? 'sc-mgr drag' : 'sc-mgr'}
            draggable
            onDragStart={(e) => {
              setDrag(s.id);
              e.dataTransfer.effectAllowed = 'move';
            }}
            onDragEnd={() => setDrag(null)}
            onDragOver={(e) => {
              e.preventDefault();
              if (drag && drag !== s.id) sc.move(drag, i);
            }}
          >
            <span className="sc-hd" title="Drag to reorder">
              <Icon name="grip" size={12} />
            </span>
            <span className="sc-gl">
              <Icon name={GLYPH[s.action.type]} size={12} />
            </span>
            <b className="sc-mname">{s.label}</b>
            <span className="sc-kind">{KIND[s.action.type]}</span>
            <span className="sc-sp" />
            {s.key && (
              <span className="sc-kk">
                <KeyCaps combo={s.key} mac={mac} />
              </span>
            )}
            <button type="button" className="tb-ibtn tb-ic0" aria-label={`Move ${s.label} up`} disabled={i === 0} onClick={() => sc.move(s.id, i - 1)}>
              <Icon name="up" size={11} />
            </button>
            <button type="button" className="tb-ibtn tb-ic0" aria-label={`Move ${s.label} down`} disabled={i === list.length - 1} onClick={() => sc.move(s.id, i + 1)}>
              <Icon name="down" size={11} />
            </button>
            <button
              type="button"
              className="tb-ibtn tb-ic0"
              aria-label={`Edit ${s.label}`}
              onClick={() => {
                close();
                sc.openEditor({ mode: 'edit', id: s.id });
              }}
            >
              <Icon name="pencil" size={11} />
            </button>
            <button type="button" className="tb-ibtn tb-ic0" aria-label={`Remove ${s.label}`} onClick={() => sc.remove(s.id)}>
              <Icon name="x" size={10} />
            </button>
          </div>
        ))}
      </div>
      <div className="sc-mfoot">
        <button
          type="button"
          className="tb-ibtn"
          disabled={list.length >= MAX_SHORTCUTS || sc.readOnly}
          onClick={() => {
            close();
            sc.openEditor({ mode: 'new' });
          }}
        >
          <Icon name="plus" size={11} /> New shortcut
        </button>
        <span className="sc-sp" />
        <button type="button" className="tb-ibtn" onClick={close}>
          Done
        </button>
      </div>
    </Modal>
  );
}

const GLOBAL: [string[], string][] = [
  [['/'], 'Focus the filter'],
  [['Esc'], 'Clear filter · close · deselect'],
  [['1', '2', '3'], 'List · Timeline · Domains'],
  [['t'], 'Toggle the Tools drawer'],
  [['d'], 'Diff the selected exchange…'],
  [['?'], 'This sheet'],
];
const LIST: [string[], string][] = [
  [['↑', '↓'], 'Move selection'],
  [['Home', 'End'], 'First · last'],
];
const TIMELINE: [string[], string][] = [
  [['+', '−'], 'Zoom'],
  [['0', 'f'], 'Fit · follow live'],
  [['r'], 'Clock / relative'],
  [['[', ']'], 'Previous · next exchange'],
  [['z'], 'Zoom to the selection'],
  [['⌥', '←', '→'], 'Pan'],
];
const DOMAINS: [string[], string][] = [
  [['↑', '↓'], 'Move'],
  [['←', '→'], 'Fold · unfold'],
];

function KeyTable({ title, rows }: { title: string; rows: [ReactNode, string][] }) {
  return (
    <div>
      <div className="sc-flab sc-mb">{title}</div>
      <table className="sc-cs">
        <tbody>
          {rows.map(([k, what], i) => (
            <tr key={i}>
              <td className="k">{k}</td>
              <td>{what}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

const caps = (keys: string[]) => (
  <>
    {keys.map((k) => (
      <span key={k} className="kc">
        {k}
      </span>
    ))}
  </>
);

export function CheatSheet({ sc, view }: { sc: Shortcuts; view: 'list' | 'timeline' | 'domains' }) {
  const mac = isMac();
  const close = () => sc.setCheatOpen(false);
  const mine: [ReactNode, string][] = sc.config.shortcuts
    .filter((s) => s.key)
    .map((s) => [<KeyCaps key={s.id} combo={s.key!} mac={mac} />, `${s.label} (${KIND[s.action.type]})`]);
  return (
    <Modal title="Keyboard shortcuts" right={<span className="sc-count">? to open · Esc to close</span>} onClose={close} width={640}>
      <div className="sc-cs-grid">
        <KeyTable title="Global" rows={GLOBAL.map(([k, w]) => [caps(k), w])} />
        <KeyTable title="Your buttons" rows={mine.length ? mine : [[<span key="n" className="sc-note">none</span>, 'Add one with + in the filter bar']]} />
        <KeyTable title="List" rows={LIST.map(([k, w]) => [caps(k), w])} />
        <KeyTable title={view === 'domains' ? 'Domains' : 'Timeline'} rows={(view === 'domains' ? DOMAINS : TIMELINE).map(([k, w]) => [caps(k), w])} />
      </div>
      <div className="sc-mfoot">
        <span className="sc-note">Shortcuts never fire while you type in a field.</span>
        <span className="sc-sp" />
        <button
          type="button"
          className="tb-ibtn"
          onClick={() => {
            close();
            sc.setManageOpen(true);
          }}
        >
          Manage your buttons…
        </button>
      </div>
    </Modal>
  );
}
