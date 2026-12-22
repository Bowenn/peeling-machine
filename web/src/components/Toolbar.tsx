import { useState, type ReactNode } from 'react';
import type { Status } from '../useLiveExchanges';
import { CaDownloadModal } from './CaDownloadModal';
import { Icon } from '../views/icons';
import { useT } from '../i18n';
import { LanguageMenu } from './LanguageMenu';

interface Props {
  status: Status;
  count: number;
  total: number;
  heldCount: number;
  breakpointsOpen: boolean;
  onToggleBreakpoints: () => void;
  toolsOpen: boolean; // B4: the drawer shows the Tools tab
  onToggleTools: () => void;
  onClear: () => void;
  children?: ReactNode; // extra buttons (e.g. Rules), before Pair phone / Download CA
  switcher?: ReactNode; // the view switcher, right of the SSE status pill
}

export function Toolbar({
  status,
  count,
  total,
  heldCount,
  breakpointsOpen,
  onToggleBreakpoints,
  toolsOpen,
  onToggleTools,
  onClear,
  children,
  switcher,
}: Props) {
  const [caModalOpen, setCaModalOpen] = useState(false);
  const { t, lang } = useT();
  return (
    <header className="toolbar">
      <div className="brand" title="Peeling Machine">
        <span className="brand-dot" />
        <span>Peeling Machine</span>
      </div>

      <span className="count" title={t('toolbar.count-title')}>
        {count} / {total}
      </span>

      <span className={`status status-${status}`} title={t('toolbar.status-title', { status: t(`toolbar.status.${status}`) })}>
        <span className="status-dot" />
        {t(`toolbar.status.${status}`)}
      </span>

      {switcher}

      <div className="spacer" />

      <button
        className="btn tools-btn"
        onClick={onToggleTools}
        aria-pressed={toolsOpen}
        title={t('toolbar.tools-title')}
      >
        <Icon name="wrench" size={12} />
        <span className="tb-lbl">{t('toolbar.tools')}</span>
      </button>

      <button
        className={`btn bp-toggle ${heldCount > 0 ? 'has-held' : ''}`}
        onClick={onToggleBreakpoints}
        aria-pressed={breakpointsOpen}
        title={heldCount > 0 ? `${t('toolbar.breakpoints-title')} · ${t('toolbar.held-count', { n: heldCount })}` : t('toolbar.breakpoints-title')}
      >
        ⏸ <span className="tb-txt">{t('toolbar.breakpoints')}</span>
        {heldCount > 0 && <span className="bp-count">{heldCount}</span>}
      </button>

      {children}

      <a
        className="btn"
        href={`/pair?lang=${encodeURIComponent(lang)}`}
        target="_blank"
        rel="noopener noreferrer"
        title={t('toolbar.pair-title')}
      >
        <span className="tb-txt">{t('toolbar.pair')}</span>
      </a>
      <button className="btn" onClick={() => setCaModalOpen(true)} title={t('toolbar.download-ca')}>
        <span className="tb-txt">{t('toolbar.download-ca')}</span>
      </button>
      <button className="btn btn-danger" onClick={onClear} title={t('toolbar.clear')}>
        <span className="tb-txt">{t('toolbar.clear')}</span>
      </button>

      <LanguageMenu />

      <CaDownloadModal open={caModalOpen} onClose={() => setCaModalOpen(false)} />
    </header>
  );
}
