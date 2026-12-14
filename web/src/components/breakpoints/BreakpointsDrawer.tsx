import { useState } from 'react';
import type { Exchange, HeldItem } from '../../types';
import { BreakpointsPanel } from './BreakpointsPanel';
import { HoldQueue } from './HoldQueue';
import { HeldEditModal } from './HeldEditModal';
import './breakpoints.css';

interface Props {
  queue: {
    items: HeldItem[];
    move: (id: number, to: number) => void;
    reverse: () => void;
    refresh: () => Promise<void>;
    error: string | null;
  };
  selected?: Exchange;
  onSelectExchange: (id: number) => void;
  onClose: () => void;
}

// Side panel for A2: the hold queue on top (what is paused now) and the
// breakpoint rules below. Self-contained so it can be restyled on its own.
export function BreakpointsDrawer({ queue, selected, onSelectExchange, onClose }: Props) {
  const [editId, setEditId] = useState<number | null>(null);
  return (
    <aside className="bp-drawer" aria-label="Breakpoints">
      <div className="bp-drawer-head">
        <span className="bp-title">Breakpoints</span>
        <span className="spacer" />
        <button className="icon-btn" onClick={onClose} title="Close">
          ×
        </button>
      </div>

      <section className="bp-section">
        <h3>
          Held <span className="dim">{queue.items.length}</span>
        </h3>
        {queue.error && <div className="error-box">{queue.error}</div>}
        <HoldQueue
          items={queue.items}
          move={queue.move}
          reverse={queue.reverse}
          refresh={queue.refresh}
          onEdit={setEditId}
          onSelectExchange={onSelectExchange}
        />
        <p className="bp-note dim">
          Each item is let go only after the previous one is on the wire. HTTP/1.1 sends one request at
          a time per connection, so reordering works across connections, not between two requests on one
          keep-alive connection.
        </p>
      </section>

      <section className="bp-section">
        <h3>Rules</h3>
        <BreakpointsPanel selected={selected} />
      </section>

      <HeldEditModal holdId={editId} onClose={() => setEditId(null)} onReleased={() => void queue.refresh()} />
    </aside>
  );
}
