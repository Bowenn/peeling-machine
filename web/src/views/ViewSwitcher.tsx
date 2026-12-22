import type { ViewName } from './exchange';
import { Icon, type IconName } from './icons';
import { useT, type Key } from '../i18n';

const ITEMS: { view: ViewName; label: Key; key: string; icon: IconName }[] = [
  { view: 'list', label: 'views.switcher.list', key: '1', icon: 'list' },
  { view: 'timeline', label: 'views.switcher.timeline', key: '2', icon: 'timeline' },
  { view: 'domains', label: 'views.switcher.domains', key: '3', icon: 'tree' },
];

/**
 * Segmented control for the 48 px toolbar, right of the LIVE pill.
 * `iconsOnly` below 1200 px window width (the title still gives name + key).
 */
export function ViewSwitcher({ view, onChange, iconsOnly = false }: { view: ViewName; onChange: (v: ViewName) => void; iconsOnly?: boolean }) {
  const { t } = useT();
  return (
    <div className={iconsOnly ? 'vseg icons' : 'vseg'} role="group" aria-label={t('views.switcher.aria')}>
      {ITEMS.map((it) => {
        const label = t(it.label);
        return (
          <button
            key={it.view}
            type="button"
            aria-pressed={view === it.view}
            aria-label={t('views.switcher.item-aria', { view: label })}
            title={t('views.switcher.item-title', { view: label, key: it.key })}
            onClick={() => onChange(it.view)}
          >
            <Icon name={it.icon} />
            <span className="lbl">{label}</span>
          </button>
        );
      })}
    </div>
  );
}
