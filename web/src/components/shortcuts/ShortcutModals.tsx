// Manage shortcuts (drag or ↑ ↓ to reorder, ✎ edit, × remove) and the
// keyboard shortcuts sheet (?), B4.
import { useEffect, useState, type ReactNode } from 'react';
import { useT, type Key } from '../../i18n';
import { Icon } from '../../views/icons';
import { GLYPH } from './ShortcutRail';
import { KeyCaps } from './ShortcutEditor';
import { isMac } from './keys';
import { escapeCloses } from '../modalKeys';
import { MAX_SHORTCUTS } from './shortcuts';
import type { Shortcuts } from './useShortcuts';

const KIND: Record<string, Key> = {
  'replay-selected': 'shortcuts.manage.kind.replay-selected',
  'apply-filter': 'shortcuts.manage.kind.apply-filter',
  'toggle-throttle': 'shortcuts.manage.kind.toggle-throttle',
  'toggle-breakpoint': 'shortcuts.manage.kind.toggle-breakpoint',
  clear: 'shortcuts.manage.kind.clear',
};

function Modal({ title, right, onClose, width, children }: { title: string; right?: ReactNode; onClose: () => void; width: number; children: ReactNode }) {
  const { t } = useT();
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
          <button type="button" className="sd-x" onClick={onClose} aria-label={t('shortcuts.modal.close')}>
            <Icon name="x" size={11} />
          </button>
        </div>
        {children}
      </div>
    </div>
  );
}

export function ManageShortcuts({ sc }: { sc: Shortcuts }) {
  const { t } = useT();
  const list = sc.config.shortcuts;
  const mac = isMac();
  const [drag, setDrag] = useState<string | null>(null);
  const close = () => sc.setManageOpen(false);
  return (
    <Modal
      title={t('shortcuts.manage.title')}
      right={<span className="sc-count">{t('shortcuts.manage.count', { count: list.length, max: MAX_SHORTCUTS })}</span>}
      onClose={close}
      width={420}
    >
      {sc.readOnly && <div className="sc-fmsg o sc-pad">{t('shortcuts.manage.read-only')}</div>}
      <div className="sc-mgr-list">
        {list.length === 0 && <div className="sc-note sc-pad">{t('shortcuts.manage.empty')}</div>}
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
            <span className="sc-hd" title={t('shortcuts.manage.drag')}>
              <Icon name="grip" size={12} />
            </span>
            <span className="sc-gl">
              <Icon name={GLYPH[s.action.type]} size={12} />
            </span>
            <b className="sc-mname">{s.label}</b>
            <span className="sc-kind">{t(KIND[s.action.type])}</span>
            <span className="sc-sp" />
            {s.key && (
              <span className="sc-kk">
                <KeyCaps combo={s.key} mac={mac} />
              </span>
            )}
            <button type="button" className="tb-ibtn tb-ic0" aria-label={t('shortcuts.manage.move-up', { label: s.label })} disabled={i === 0} onClick={() => sc.move(s.id, i - 1)}>
              <Icon name="up" size={11} />
            </button>
            <button type="button" className="tb-ibtn tb-ic0" aria-label={t('shortcuts.manage.move-down', { label: s.label })} disabled={i === list.length - 1} onClick={() => sc.move(s.id, i + 1)}>
              <Icon name="down" size={11} />
            </button>
            <button
              type="button"
              className="tb-ibtn tb-ic0"
              aria-label={t('shortcuts.manage.edit', { label: s.label })}
              onClick={() => {
                close();
                sc.openEditor({ mode: 'edit', id: s.id });
              }}
            >
              <Icon name="pencil" size={11} />
            </button>
            <button type="button" className="tb-ibtn tb-ic0" aria-label={t('shortcuts.manage.remove', { label: s.label })} onClick={() => sc.remove(s.id)}>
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
          <Icon name="plus" size={11} /> {t('shortcuts.manage.new')}
        </button>
        <span className="sc-sp" />
        <button type="button" className="tb-ibtn" onClick={close}>
          {t('shortcuts.manage.done')}
        </button>
      </div>
    </Modal>
  );
}

// Keys stay as they are; what they do is a catalog key.
const GLOBAL: [string[], Key][] = [
  [['/'], 'shortcuts.cheat.global.filter'],
  [['Esc'], 'shortcuts.cheat.global.escape'],
  [['1', '2', '3'], 'shortcuts.cheat.global.views'],
  [['t'], 'shortcuts.cheat.global.tools'],
  [['d'], 'shortcuts.cheat.global.diff'],
  [['?'], 'shortcuts.cheat.global.sheet'],
];
const LIST: [string[], Key][] = [
  [['↑', '↓'], 'shortcuts.cheat.list.move'],
  [['Home', 'End'], 'shortcuts.cheat.list.first-last'],
];
const TIMELINE: [string[], Key][] = [
  [['+', '−'], 'shortcuts.cheat.timeline.zoom'],
  [['0', 'f'], 'shortcuts.cheat.timeline.fit'],
  [['r'], 'shortcuts.cheat.timeline.clock'],
  [['[', ']'], 'shortcuts.cheat.timeline.prev-next'],
  [['z'], 'shortcuts.cheat.timeline.zoom-selection'],
  [['⌥', '←', '→'], 'shortcuts.cheat.timeline.pan'],
];
const DOMAINS: [string[], Key][] = [
  [['↑', '↓'], 'shortcuts.cheat.domains.move'],
  [['←', '→'], 'shortcuts.cheat.domains.fold'],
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
  const { t } = useT();
  const mac = isMac();
  const close = () => sc.setCheatOpen(false);
  const mine: [ReactNode, string][] = sc.config.shortcuts
    .filter((s) => s.key)
    .map((s) => [<KeyCaps key={s.id} combo={s.key!} mac={mac} />, t('shortcuts.cheat.mine', { label: s.label, kind: t(KIND[s.action.type]) })]);
  return (
    <Modal title={t('shortcuts.cheat.title')} right={<span className="sc-count">{t('shortcuts.cheat.open-close')}</span>} onClose={close} width={640}>
      <div className="sc-cs-grid">
        <KeyTable title={t('shortcuts.cheat.global')} rows={GLOBAL.map(([k, w]) => [caps(k), t(w)])} />
        <KeyTable
          title={t('shortcuts.cheat.mine-title')}
          rows={mine.length ? mine : [[<span key="n" className="sc-note">{t('shortcuts.cheat.none')}</span>, t('shortcuts.cheat.none-hint')]]}
        />
        <KeyTable title={t('shortcuts.cheat.list')} rows={LIST.map(([k, w]) => [caps(k), t(w)])} />
        <KeyTable
          title={view === 'domains' ? t('shortcuts.cheat.domains') : t('shortcuts.cheat.timeline')}
          rows={(view === 'domains' ? DOMAINS : TIMELINE).map(([k, w]) => [caps(k), t(w)])}
        />
      </div>
      <div className="sc-mfoot">
        <span className="sc-note">{t('shortcuts.cheat.never-typing')}</span>
        <span className="sc-sp" />
        <button
          type="button"
          className="tb-ibtn"
          onClick={() => {
            close();
            sc.setManageOpen(true);
          }}
        >
          {t('shortcuts.cheat.manage')}
        </button>
      </div>
    </Modal>
  );
}
