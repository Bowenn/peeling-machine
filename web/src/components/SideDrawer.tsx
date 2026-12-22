// The right-hand drawer (B4): one slot, two tabs, Breakpoints [n] · Tools.
// Docked ≥ 1200 px, floating below (MainSplit). A new hold while Tools is
// showing pulses the Breakpoints count once; it never switches tabs.
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Icon } from '../views/icons';
import { useT } from '../i18n';

export type DrawerTab = 'breakpoints' | 'tools';

export function SideDrawer({
  tab,
  onTab,
  onClose,
  heldCount,
  breakpoints,
  tools,
}: {
  tab: DrawerTab;
  onTab: (t: DrawerTab) => void;
  onClose: () => void;
  heldCount: number;
  breakpoints: ReactNode;
  tools: ReactNode;
}) {
  const { t } = useT();
  const [pulse, setPulse] = useState(0);
  const prev = useRef(heldCount);
  useEffect(() => {
    if (heldCount > prev.current && tab === 'tools') setPulse((p) => p + 1);
    prev.current = heldCount;
  }, [heldCount, tab]);

  // Esc closes the drawer when focus is inside it and not in a field (a
  // field blurs first).
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key !== 'Escape' || e.defaultPrevented) return;
    const el = e.target as HTMLElement;
    if (/^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName)) {
      el.blur();
      e.preventDefault();
      return;
    }
    if (el.closest('.modal-backdrop, [role="menu"], [role="dialog"]')) return;
    onClose();
  };

  return (
    <aside className="side-drawer" aria-label={t('drawer.label')} onKeyDown={onKeyDown}>
      <div className="sd-head" role="tablist">
        <button type="button" role="tab" aria-selected={tab === 'breakpoints'} className={tab === 'breakpoints' ? 'sd-tab on' : 'sd-tab'} onClick={() => onTab('breakpoints')}>
          <Icon name="pause" size={12} />
          {t('drawer.breakpoints')}
          {heldCount > 0 && (
            <span key={pulse} className={pulse ? 'sd-nb pulse' : 'sd-nb'}>
              {heldCount}
            </span>
          )}
        </button>
        <button type="button" role="tab" aria-selected={tab === 'tools'} className={tab === 'tools' ? 'sd-tab on' : 'sd-tab'} onClick={() => onTab('tools')}>
          <Icon name="wrench" size={12} />
          {t('drawer.tools')}
        </button>
        <button type="button" className="sd-x" onClick={onClose} title={t('drawer.close-title')} aria-label={t('drawer.close-label')}>
          <Icon name="x" size={12} />
        </button>
      </div>
      {tab === 'breakpoints' ? breakpoints : tools}
    </aside>
  );
}
