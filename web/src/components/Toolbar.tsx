import { useState, type ReactNode } from 'react';
import type { Status } from '../useLiveExchanges';
import { CaDownloadModal } from './CaDownloadModal';

interface Props {
  status: Status;
  count: number;
  total: number;
  heldCount: number;
  breakpointsOpen: boolean;
  onToggleBreakpoints: () => void;
  onClear: () => void;
  children?: ReactNode; // extra buttons (e.g. Rules), before Download CA
  switcher?: ReactNode; // the view switcher, right of the SSE status pill
}

export function Toolbar({
  status,
  count,
  total,
  heldCount,
  breakpointsOpen,
  onToggleBreakpoints,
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
        className={`btn bp-toggle ${heldCount > 0 ? 'has-held' : ''}`}
        onClick={onToggleBreakpoints}
        aria-pressed={breakpointsOpen}
        title="Breakpoints and held requests"
      >
        ⏸ Breakpoints
        {heldCount > 0 && <span className="bp-count">{heldCount}</span>}
      </button>

      {children}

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
