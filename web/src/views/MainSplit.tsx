// The main area below the filter bar: view column | resize grip | detail pane | breakpoints drawer.
import { useRef, type ReactNode } from 'react';
import type { ViewName } from './exchange';
import { DEFAULT_SPLIT, useSplit, type SplitKey } from './persist';
import { useMedia, useSize } from './hooks';
import { useT } from '../i18n';

export const MIN_VIEW_W = 420;
export const MIN_DETAIL_W = 360;
export const DRAWER_W = 420;

/**
 * Lays out the main area the same way for all three views.
 * - ≥ 1200 px window: view column takes the stored ratio for this view (List 45 %, Timeline 58 %, Domains 45 % by default);
 *   an open drawer is a third column.
 * - < 1200 px: every view uses 45 %; an open drawer floats over the detail pane.
 * The 4 px grip resizes the column; the ratio is stored per view (pm.split.<view>). Double-click the grip to reset.
 */
export function MainSplit({
  view, viewColumn, detail, drawer, drawerOpen, picking,
}: {
  view: ViewName | SplitKey;
  picking?: boolean; // picking B for a diff: rows get a crosshair and an orange ring
  viewColumn: ReactNode;
  detail: ReactNode;
  drawer?: ReactNode;
  drawerOpen?: boolean;
}) {
  const { t } = useT();
  const wide = useMedia('(min-width: 1200px)');
  const [ratio, setRatio] = useSplit(view);
  const [ref, size, el] = useSize<HTMLDivElement>();
  const docked = wide && drawerOpen;
  const avail = Math.max(0, size.width - (docked ? DRAWER_W : 0));
  const r = wide ? ratio : 0.45;
  const vcw = Math.round(Math.min(Math.max(avail * r, Math.min(MIN_VIEW_W, avail)), Math.max(MIN_VIEW_W, avail - MIN_DETAIL_W)));
  const drag = useRef<number | null>(null);

  return (
    <div className="views-main" ref={ref}>
      <div className={picking ? 'view-col picking' : 'view-col'} style={{ width: vcw || `${r * 100}%` }}>
        {viewColumn}
        <div
          className="view-grip"
          role="separator"
          aria-orientation="vertical"
          aria-label={t('views.split.resize')}
          aria-valuenow={Math.round(r * 100)}
          tabIndex={0}
          onPointerDown={(ev) => {
            drag.current = ev.pointerId;
            ev.currentTarget.setPointerCapture(ev.pointerId);
          }}
          onPointerMove={(ev) => {
            if (drag.current == null || !el || !avail) return;
            setRatio((ev.clientX - el.getBoundingClientRect().left) / avail);
          }}
          onPointerUp={() => (drag.current = null)}
          onDoubleClick={() => setRatio(DEFAULT_SPLIT[view])}
          onKeyDown={(ev) => {
            if (ev.key === 'ArrowLeft') setRatio(r - 0.02);
            else if (ev.key === 'ArrowRight') setRatio(r + 0.02);
          }}
        />
      </div>
      {detail}
      {drawerOpen && drawer && <div className={docked ? 'views-drawer docked' : 'views-drawer floating'}>{drawer}</div>}
    </div>
  );
}
