import { useState, type ReactNode } from 'react';
import type { Status } from '../useLiveExchanges';
import { CaDownloadModal } from './CaDownloadModal';

interface Props {
  status: Status;
  count: number;
  total: number;
  filter: string;
  onFilterChange: (v: string) => void;
  methodFilter: string;
  onMethodFilterChange: (v: string) => void;
  methods: string[];
  heldCount: number;
  breakpointsOpen: boolean;
  onToggleBreakpoints: () => void;
  onClear: () => void;
  children?: ReactNode; // extra buttons (e.g. Rules), before Download CA
}

export function Toolbar({
  status,
  count,
  total,
  filter,
  onFilterChange,
  methodFilter,
  onMethodFilterChange,
  methods,
  heldCount,
  breakpointsOpen,
  onToggleBreakpoints,
  onClear,
  children,
}: Props) {
  const [caModalOpen, setCaModalOpen] = useState(false);
  return (
    <header className="toolbar">
      <div className="brand">
        <span className="brand-dot" />
        <span>Peeling Machine</span>
      </div>

      <input
        className="filter"
        type="search"
        placeholder="Filter host / path / status…"
        value={filter}
        onChange={(e) => onFilterChange(e.target.value)}
      />

      <select
        className="method-select"
        value={methodFilter}
        onChange={(e) => onMethodFilterChange(e.target.value)}
        aria-label="Filter by method"
      >
        <option value="">All methods</option>
        {methods.map((m) => (
          <option key={m} value={m}>
            {m}
          </option>
        ))}
      </select>

      <span className="count">
        {count} / {total}
      </span>

      <span className={`status status-${status}`} title={`SSE: ${status}`}>
        <span className="status-dot" />
        {status}
      </span>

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
