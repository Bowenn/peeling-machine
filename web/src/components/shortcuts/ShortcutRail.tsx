// The shortcut rail (B4): user buttons in the filter bar's first row, right
// of ★ Saved. As it narrows, key caps hide first, then buttons move into
// "⋯ +N" from the right, then "+" moves into that menu.
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { rich, useT, type Key } from '../../i18n';
import { Icon, type IconName } from '../../views/icons';
import { formatCombo, isMac } from './keys';
import { MAX_SHORTCUTS, actionInfo, shortcutState, type Shortcut, type ShortcutState } from './shortcuts';
import type { RunState, Shortcuts } from './useShortcuts';
import './shortcuts.css';

export const GLYPH: Record<Shortcut['action']['type'], IconName> = {
  'replay-selected': 'replay',
  'apply-filter': 'funnel',
  'toggle-throttle': 'gauge',
  'toggle-breakpoint': 'pause',
  clear: 'bin',
};

const ON_CLASS: Record<string, string> = { 'apply-filter': 'on-f', 'toggle-throttle': 'on-t', 'toggle-breakpoint': 'on-b' };
const KIND: Record<Shortcut['action']['type'], Key> = {
  'replay-selected': 'shortcuts.kind.replay-selected',
  'apply-filter': 'shortcuts.kind.apply-filter',
  'toggle-throttle': 'shortcuts.kind.toggle-throttle',
  'toggle-breakpoint': 'shortcuts.kind.toggle-breakpoint',
  clear: 'shortcuts.kind.clear',
};

const GAP = 6;
const MORE_W = 52;
const ADD_W = 26;

export function ShortcutRail({ sc, total }: { sc: Shortcuts; total: number }) {
  const { t, lang } = useT();
  const mac = isMac();
  const list = sc.config.shortcuts;
  const rail = useRef<HTMLDivElement>(null);
  const measure = useRef<HTMLDivElement>(null);
  const [fit, setFit] = useState<{ caps: boolean; count: number; addInline: boolean }>({ caps: true, count: list.length, addInline: true });
  const [menuFor, setMenuFor] = useState<{ id: string; rect: DOMRect } | null>(null);
  const [moreOpen, setMoreOpen] = useState(false);
  const [tip, setTip] = useState<{ id: string; rect: DOMRect } | null>(null);
  const tipTimer = useRef<number | undefined>(undefined);

  // Measure every button at full size (with and without its key cap), then
  // decide what fits.
  useLayoutEffect(() => {
    const r = rail.current;
    const m = measure.current;
    if (!r || !m) return;
    const compute = () => {
      const avail = r.clientWidth - 12; // padding-left
      const full = [...m.querySelectorAll<HTMLElement>('[data-m="full"]')].map((e) => e.offsetWidth);
      const bare = [...m.querySelectorAll<HTMLElement>('[data-m="bare"]')].map((e) => e.offsetWidth);
      const sum = (ws: number[]) => ws.reduce((a, w) => a + w + GAP, 0);
      const addW = list.length < MAX_SHORTCUTS ? ADD_W + GAP : 0;
      let next: typeof fit;
      if (sum(full) + addW <= avail) next = { caps: true, count: list.length, addInline: true };
      else if (sum(bare) + addW <= avail) next = { caps: false, count: list.length, addInline: true };
      else {
        let count = 0;
        let used = MORE_W;
        while (count < bare.length && used + bare[count] + GAP <= avail) used += bare[count++] + GAP;
        next = { caps: false, count, addInline: false };
      }
      setFit((f) => (f.caps === next.caps && f.count === next.count && f.addInline === next.addInline ? f : next));
    };
    compute();
    const ro = new ResizeObserver(compute);
    ro.observe(r);
    return () => ro.disconnect();
  }, [list, sc.ctx, sc.run, lang]);

  const visible = list.slice(0, fit.count);
  const hidden = list.slice(fit.count);
  const hiddenOn = hidden.some((s) => shortcutState(s, sc.ctx).on);

  const showTip = (id: string, el: HTMLElement) => {
    window.clearTimeout(tipTimer.current);
    tipTimer.current = window.setTimeout(() => setTip({ id, rect: el.getBoundingClientRect() }), 400);
  };
  const hideTip = () => {
    window.clearTimeout(tipTimer.current);
    setTip(null);
  };
  useEffect(() => () => window.clearTimeout(tipTimer.current), []);

  const tipShortcut = tip && list.find((s) => s.id === tip.id);
  const errorFor = visible.find((s) => sc.run[s.id]?.error);
  const armedFor = list.find((s) => sc.run[s.id]?.armed);

  return (
    <div className="sc-rail" ref={rail} role="toolbar" aria-label={t('shortcuts.rail.label')}>
      {visible.map((s) => (
        <ShortcutButton
          key={s.id}
          s={s}
          st={shortcutState(s, sc.ctx)}
          run={sc.run[s.id] ?? {}}
          caps={fit.caps}
          mac={mac}
          onPress={() => {
            hideTip();
            sc.dismissError(s.id);
            sc.press(s, 'click');
          }}
          onMenu={(rect) => {
            hideTip();
            setMenuFor({ id: s.id, rect });
          }}
          onHover={(el) => (el ? showTip(s.id, el) : hideTip())}
        />
      ))}
      {hidden.length > 0 && (
        <button
          type="button"
          className="sc-b sc-more"
          aria-haspopup="menu"
          aria-expanded={moreOpen}
          title={t('shortcuts.rail.more', { n: hidden.length })}
          onClick={() => setMoreOpen((o) => !o)}
        >
          <Icon name="more" size={12} />+{hidden.length}
          {hiddenOn && <span className="sc-ond" />}
        </button>
      )}
      {hidden.length === 0 && fit.addInline && list.length < MAX_SHORTCUTS && (
        <button
          type="button"
          className="sc-b sc-add"
          aria-label={t('shortcuts.rail.add')}
          title={sc.readOnly ? t('shortcuts.rail.read-only') : t('shortcuts.rail.add')}
          disabled={sc.readOnly}
          onClick={(e) => sc.openEditor({ mode: 'new', anchor: e.currentTarget.getBoundingClientRect() })}
        >
          <Icon name="plus" size={12} />
        </button>
      )}
      {list.length >= MAX_SHORTCUTS && hidden.length === 0 && (
        <button type="button" className="sc-b sc-add" disabled title={t('shortcuts.rail.limit', { n: MAX_SHORTCUTS })} aria-label={t('shortcuts.rail.limit', { n: MAX_SHORTCUTS })}>
          <Icon name="plus" size={12} />
        </button>
      )}

      {/* hidden measuring copies */}
      <div className="sc-measure" ref={measure} aria-hidden="true">
        {list.map((s) => (
          <span key={s.id}>
            <span data-m="full" className="sc-b">
              <Icon name="pause" size={12} />
              {s.label}
              {s.key && <span className="kc">{formatCombo(s.key, mac)}</span>}
            </span>
            <span data-m="bare" className="sc-b">
              <Icon name="pause" size={12} />
              {s.label}
            </span>
          </span>
        ))}
      </div>

      {moreOpen && (
        <Popover anchor={rail.current?.querySelector('.sc-more')?.getBoundingClientRect()} onClose={() => setMoreOpen(false)} align="right">
          <div className="sc-mh">{t('shortcuts.rail.more-title')}</div>
          {hidden.map((s) => {
            const st = shortcutState(s, sc.ctx);
            return (
              <button
                key={s.id}
                type="button"
                className={st.on ? 'sc-mi on' : 'sc-mi'}
                disabled={!!st.disabled}
                onClick={() => {
                  setMoreOpen(false);
                  sc.press(s, 'click');
                }}
              >
                <span className="sc-gl">
                  <Icon name={GLYPH[s.action.type]} size={12} />
                </span>
                {s.label}
                {st.on && <span className="sc-mon">{t('shortcuts.state.on')}</span>}
                <span className="sc-sp" />
                {s.key && <span className="kc">{formatCombo(s.key, mac)}</span>}
              </button>
            );
          })}
          {hidden.length > 0 && <div className="sc-msep" />}
          <MenuItem icon="plus" disabled={list.length >= MAX_SHORTCUTS || sc.readOnly} onClick={() => (setMoreOpen(false), sc.openEditor({ mode: 'new' }))}>
            {t('shortcuts.menu.new')}
          </MenuItem>
          <MenuItem icon="pencil" onClick={() => (setMoreOpen(false), sc.setManageOpen(true))}>
            {t('shortcuts.menu.manage')}
          </MenuItem>
          <MenuItem icon="keyboard" kc="?" onClick={() => (setMoreOpen(false), sc.setCheatOpen(true))}>
            {t('shortcuts.menu.cheat')}
          </MenuItem>
        </Popover>
      )}

      {menuFor && (
        <Popover anchor={menuFor.rect} onClose={() => setMenuFor(null)}>
          <MenuItem icon="pencil" onClick={() => (setMenuFor(null), sc.openEditor({ mode: 'edit', id: menuFor.id, anchor: menuFor.rect }))}>
            {t('shortcuts.menu.edit')}
          </MenuItem>
          <MenuItem
            icon="up"
            disabled={list.findIndex((x) => x.id === menuFor.id) === 0}
            onClick={() => {
              sc.move(menuFor.id, list.findIndex((x) => x.id === menuFor.id) - 1);
              setMenuFor(null);
            }}
          >
            {t('shortcuts.menu.move-left')}
          </MenuItem>
          <MenuItem
            icon="down"
            disabled={list.findIndex((x) => x.id === menuFor.id) === list.length - 1}
            onClick={() => {
              sc.move(menuFor.id, list.findIndex((x) => x.id === menuFor.id) + 1);
              setMenuFor(null);
            }}
          >
            {t('shortcuts.menu.move-right')}
          </MenuItem>
          <MenuItem icon="grip" onClick={() => (setMenuFor(null), sc.setManageOpen(true))}>
            {t('shortcuts.menu.manage')}
          </MenuItem>
          <div className="sc-msep" />
          <MenuItem icon="bin" danger onClick={() => (setMenuFor(null), sc.remove(menuFor.id))}>
            {t('shortcuts.menu.remove')}
          </MenuItem>
        </Popover>
      )}

      {tip && tipShortcut && !menuFor && <Tooltip s={tipShortcut} st={shortcutState(tipShortcut, sc.ctx)} rect={tip.rect} mac={mac} />}

      {errorFor && (
        <ErrorPopover
          anchor={rail.current?.querySelector(`[data-sc="${errorFor.id}"]`)?.getBoundingClientRect()}
          message={sc.run[errorFor.id]!.error!.message}
          retry={sc.run[errorFor.id]!.error!.retry}
          onRetry={() => {
            sc.dismissError(errorFor.id);
            sc.refreshTargets();
            window.setTimeout(() => sc.press(errorFor, 'click'), 300);
          }}
        />
      )}
      {armedFor && (
        <ArmedHint anchor={rail.current?.querySelector(`[data-sc="${armedFor.id}"]`)?.getBoundingClientRect() ?? rail.current?.getBoundingClientRect()} s={armedFor} mac={mac} total={total} />
      )}
      {sc.removed && (
        <div className="sc-toast" role="status">
          {t('shortcuts.rail.removed', { label: sc.removed.label })}
          <button type="button" className="tb-ibtn" onClick={sc.undoRemove}>
            {t('shortcuts.rail.undo')}
          </button>
        </div>
      )}
    </div>
  );
}

function ShortcutButton({
  s,
  st,
  run,
  caps,
  mac,
  onPress,
  onMenu,
  onHover,
}: {
  s: Shortcut;
  st: ShortcutState;
  run: RunState;
  caps: boolean;
  mac: boolean;
  onPress: () => void;
  onMenu: (rect: DOMRect) => void;
  onHover: (el: HTMLElement | null) => void;
}) {
  const { t } = useT();
  const toggle = actionInfo(s.action.type).toggle;
  let cls = 'sc-b';
  if (st.on) cls += ` ${ON_CLASS[s.action.type]}`;
  if (st.broken) cls += ' brk';
  else if (st.disabled) cls += ' dis';
  if (run.running) cls += ' run';
  if (run.ok) cls += ' ok';
  if (run.error) cls += ' er';
  if (run.armed) cls += ' arm';
  const glyph = run.running ? (
    <span className="sc-spin" />
  ) : (
    <span className="sc-gl">
      <Icon name={st.broken ? 'tri' : run.ok ? 'check' : GLYPH[s.action.type]} size={12} />
    </span>
  );
  return (
    <button
      type="button"
      data-sc={s.id}
      className={cls}
      aria-pressed={toggle ? !!st.on : undefined}
      aria-disabled={st.disabled ? true : undefined}
      aria-label={`${s.label}${s.key ? ` (${formatCombo(s.key, mac)})` : ''}`}
      onClick={onPress}
      onContextMenu={(e) => {
        e.preventDefault();
        onMenu(e.currentTarget.getBoundingClientRect());
      }}
      onKeyDown={(e) => {
        if ((e.key === 'F10' && e.shiftKey) || e.key === 'ContextMenu') {
          e.preventDefault();
          onMenu(e.currentTarget.getBoundingClientRect());
        }
      }}
      onMouseEnter={(e) => onHover(e.currentTarget)}
      onMouseLeave={() => onHover(null)}
      onFocus={(e) => e.currentTarget.matches(':focus-visible') && onHover(e.currentTarget)}
      onBlur={() => onHover(null)}
    >
      {glyph}
      {run.armed ? t('shortcuts.button.armed') : s.label}
      {caps && s.key && <span className="kc">{formatCombo(s.key, mac)}</span>}
    </button>
  );
}

function Tooltip({ s, st, rect, mac }: { s: Shortcut; st: ShortcutState; rect: DOMRect; mac: boolean }) {
  const { t } = useT();
  const toggle = actionInfo(s.action.type).toggle;
  const turn = st.target
    ? t(st.on ? 'shortcuts.tip.turn-off-target' : 'shortcuts.tip.turn-on-target', { target: st.target })
    : t(st.on ? 'shortcuts.tip.turn-off' : 'shortcuts.tip.turn-on');
  const line2 = st.broken
    ? t('shortcuts.tip.pick-target')
    : st.disabled
      ? capital(st.disabled)
      : s.action.type === 'clear'
        ? t('shortcuts.tip.clear')
        : toggle
          ? turn
          : st.target
            ? t('shortcuts.tip.resend', { target: st.target })
            : t('shortcuts.tip.resend-selection');
  return (
    <div className="sc-tt" style={{ left: rect.left, top: rect.bottom + 6 }} role="tooltip">
      <div>
        <b>{st.broken ? capital(st.broken) : s.label}</b>
        {!st.broken && <> · {t(KIND[s.action.type])}</>}
        {toggle && !st.broken && !st.disabled && <> · {st.on ? t('shortcuts.state.on') : t('shortcuts.state.off')}</>}
        {s.key && (
          <>
            {' '}
            · <span className="kc">{formatCombo(s.key, mac)}</span>
          </>
        )}
      </div>
      <div className="sc-d2">{line2}</div>
    </div>
  );
}

const capital = (t: string) => t.charAt(0).toUpperCase() + t.slice(1);

function ErrorPopover({ anchor, message, retry, onRetry }: { anchor?: DOMRect; message: string; retry?: boolean; onRetry: () => void }) {
  const { t } = useT();
  if (!anchor) return null;
  return (
    <div className="sc-err" style={{ left: anchor.left, top: anchor.bottom + 6 }} role="alert">
      <Icon name="alert" size={12} />
      <span className="sc-grow">{message}</span>
      {retry && (
        <button type="button" className="df-link" onClick={onRetry}>
          {t('shortcuts.error.retry')}
        </button>
      )}
    </div>
  );
}

function ArmedHint({ anchor, s, mac, total }: { anchor?: DOMRect; s: Shortcut; mac: boolean; total: number }) {
  const { t } = useT();
  if (!anchor) return null;
  return (
    <div className="sc-tt" style={{ left: anchor.left, top: anchor.bottom + 6 }} role="status">
      <div>
        {rich(t('shortcuts.armed.press', { n: total }), { key: s.key ? <span className="kc">{formatCombo(s.key, mac)}</span> : null })}
      </div>
      <div className="sc-d2">{t('shortcuts.armed.cancel')}</div>
    </div>
  );
}

// A fixed-position popover under an anchor rect, closed by Esc or a click
// outside.
export function Popover({
  anchor,
  onClose,
  children,
  align = 'left',
  className = 'sc-menu',
  width,
}: {
  anchor?: DOMRect | null;
  onClose: () => void;
  children: ReactNode;
  align?: 'left' | 'right';
  className?: string;
  width?: number;
}) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const down = (e: Event) => {
      if (!ref.current?.contains(e.target as Node)) onClose();
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      }
    };
    const t = window.setTimeout(() => document.addEventListener('pointerdown', down), 0);
    document.addEventListener('keydown', key, true);
    return () => {
      window.clearTimeout(t);
      document.removeEventListener('pointerdown', down);
      document.removeEventListener('keydown', key, true);
    };
  }, [onClose]);
  const style: React.CSSProperties = { top: (anchor?.bottom ?? 100) + 4 };
  if (width) style.width = width;
  if (align === 'right') style.right = Math.max(8, window.innerWidth - (anchor?.right ?? window.innerWidth - 8));
  else style.left = Math.min(anchor?.left ?? 8, window.innerWidth - (width ?? 240) - 8);
  return (
    <div ref={ref} className={`sc-pop ${className}`} style={style} role="menu">
      {children}
    </div>
  );
}

export function MenuItem({ icon, children, onClick, disabled, danger, kc }: { icon: IconName; children: ReactNode; onClick: () => void; disabled?: boolean; danger?: boolean; kc?: string }) {
  return (
    <button type="button" className={danger ? 'sc-mi dg' : 'sc-mi'} disabled={disabled} onClick={onClick} role="menuitem">
      <span className="sc-gl">
        <Icon name={icon} size={12} />
      </span>
      {children}
      {kc && (
        <>
          <span className="sc-sp" />
          <span className="kc">{kc}</span>
        </>
      )}
    </button>
  );
}
