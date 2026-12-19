import { useEffect, useRef, useState, type ReactNode } from 'react';

export interface MenuItem {
  label: ReactNode;
  checked?: boolean;
  onSelect: () => void;
}

/** Small popover menu used by the view bars (window presets, lane sort, "⋯" in narrow columns). */
export function Menu({
  button,
  items,
  className = 'sbtn',
  label,
  align = 'left',
}: {
  button: ReactNode;
  items: (MenuItem | 'sep')[];
  className?: string;
  label: string;
  align?: 'left' | 'right';
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (!open) return;
    const close = (ev: Event) => {
      if (ev instanceof KeyboardEvent ? ev.key === 'Escape' : !ref.current?.contains(ev.target as Node)) setOpen(false);
    };
    document.addEventListener('pointerdown', close);
    document.addEventListener('keydown', close);
    return () => {
      document.removeEventListener('pointerdown', close);
      document.removeEventListener('keydown', close);
    };
  }, [open]);
  return (
    <span className="menu-wrap" ref={ref}>
      <button type="button" className={className} aria-haspopup="menu" aria-expanded={open} aria-label={label} onClick={() => setOpen((o) => !o)}>
        {button}
      </button>
      {open && (
        <div className={align === 'right' ? 'menu right' : 'menu'} role="menu">
          {items.map((it, i) =>
            it === 'sep' ? (
              <div key={i} className="msep" />
            ) : (
              <button
                key={i}
                type="button"
                role={it.checked === undefined ? 'menuitem' : 'menuitemradio'}
                aria-checked={it.checked}
                onClick={() => {
                  it.onSelect();
                  setOpen(false);
                }}
              >
                <span className="mk">{it.checked ? '✓' : ''}</span>
                {it.label}
              </button>
            ),
          )}
        </div>
      )}
    </span>
  );
}
