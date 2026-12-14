import type { ViewName } from './exchange';
import { Icon, type IconName } from './icons';

const ITEMS: { view: ViewName; label: string; key: string; icon: IconName }[] = [
  { view: 'list', label: 'List', key: '1', icon: 'list' },
  { view: 'timeline', label: 'Timeline', key: '2', icon: 'timeline' },
  { view: 'domains', label: 'Domains', key: '3', icon: 'tree' },
];

/**
 * Segmented control for the 48 px toolbar, right of the LIVE pill.
 * `iconsOnly` below 1200 px window width (the title still gives name + key).
 */
export function ViewSwitcher({ view, onChange, iconsOnly = false }: { view: ViewName; onChange: (v: ViewName) => void; iconsOnly?: boolean }) {
  return (
    <div className={iconsOnly ? 'vseg icons' : 'vseg'} role="group" aria-label="View">
      {ITEMS.map((it) => (
        <button
          key={it.view}
          type="button"
          aria-pressed={view === it.view}
          aria-label={`${it.label} view`}
          title={`${it.label} (${it.key})`}
          onClick={() => onChange(it.view)}
        >
          <Icon name={it.icon} />
          <span className="lbl">{it.label}</span>
        </button>
      ))}
    </div>
  );
}
