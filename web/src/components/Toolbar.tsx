import { useState, type ReactNode } from 'react';
import type { Status } from '../useLiveExchanges';
import { CaDownloadModal } from './CaDownloadModal';
import { Icon } from '../views/icons';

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
  return (
    <header className="toolbar">
      <div className="brand">
        <span className="brand-dot" />
        <span>Peeling Machine</span>
      </div>

      <span className="count" title="Shown / captured">
        {count} / {total}
      </span>

      <span className={`status status-${status}`} title={`SSE: ${status}`}>
        <span className="status-dot" />
        {status}
      </span>

      {switcher}

      <div className="spacer" />

      <button
        className="btn tools-btn"
        onClick={onToggleTools}
        aria-pressed={toolsOpen}
        title="Toolbox: codec, JWT, time (t)"
      >
        <Icon name="wrench" size={12} />
        <span className="tb-lbl">Tools</span>
      </button>

      <button
        className={`btn bp-toggle ${heldCount > 0 ? 'has-held' : ''}`}
        onClick={onToggleBreakpoints}
        aria-pressed={breakpointsOpen}
        title="Breakpoints and held requests"
      >
        ⏸ Breakpoints
        {heldCount > 0 && <span className="bp-count">{heldCount}</span>}
      </button>

      {children}

      <a
        className="btn"
        href="/pair"
        target="_blank"
        rel="noopener noreferrer"
        title="Pair a phone: QR code, CA install and proxy steps (opens a new tab)"
      >
        Pair phone
      </a>
      <button className="btn" onClick={() => setCaModalOpen(true)}>
        Download CA
      </button>
      <button className="btn btn-danger" onClick={onClear}>
        Clear
      </button>

      <CaDownloadModal open={caModalOpen} onClose={() => setCaModalOpen(false)} />
    </header>
  );
}
