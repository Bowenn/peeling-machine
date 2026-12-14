// 16×16 stroke icons used by B3 (currentColor). Swap for your existing icon set if you have one.
import type { ReactNode } from 'react';

const P: Record<string, ReactNode> = {
  list: <path d="M2.5 4h11M2.5 8h11M2.5 12h11" />,
  timeline: <path d="M2 3.5h6M5 8h9M3 12.5h6" strokeWidth={2.2} />,
  tree: <path d="M3 2.5v9.5M3 5h3M3 12h3M8 5h6M8 12h6" />,
  chev: <path d="M6 3.5l4.5 4.5L6 12.5" />,
  chevd: <path d="M3.5 6l4.5 4.5L12.5 6" />,
  pause: (
    <>
      <rect x="3.5" y="3" width="3" height="10" rx=".8" fill="currentColor" stroke="none" />
      <rect x="9.5" y="3" width="3" height="10" rx=".8" fill="currentColor" stroke="none" />
    </>
  ),
  replay: <path d="M13.2 8a5.2 5.2 0 1 1-1.6-3.7M13.4 2.2v3.2h-3.2" />,
  swap: <path d="M2.5 5.5h10M10 3l2.7 2.5L10 8M13.5 10.5h-10M6 8l-2.7 2.5L6 13" />,
  zin: <path d="M7 2.5a4.5 4.5 0 1 1 0 9 4.5 4.5 0 0 1 0-9zM10.5 10.5L14 14M5 7h4M7 5v4" />,
  zout: <path d="M7 2.5a4.5 4.5 0 1 1 0 9 4.5 4.5 0 0 1 0-9zM10.5 10.5L14 14M5 7h4" />,
  fit: <path d="M1.5 3v10M14.5 3v10M4.5 8h7M6.5 5.5L4 8l2.5 2.5M9.5 5.5L12 8l-2.5 2.5" />,
  follow: <path d="M2 8h8.5M7.5 4.5L11 8l-3.5 3.5M13.5 3v10" />,
  more: (
    <>
      <circle cx="3.5" cy="8" r="1.1" fill="currentColor" stroke="none" />
      <circle cx="8" cy="8" r="1.1" fill="currentColor" stroke="none" />
      <circle cx="12.5" cy="8" r="1.1" fill="currentColor" stroke="none" />
    </>
  ),
  sort: <path d="M5 3v10M2.5 10.5L5 13l2.5-2.5M11 13V3M8.5 5.5L11 3l2.5 2.5" />,
  expand: <path d="M3 3.5h10M5.5 7h7.5M5.5 10.5h7.5M3 14h10M2.6 7l1.6 1.2-1.6 1.2" />,
  collapse: <path d="M3 4h10M3 8h10M3 12h10M6 6l2 2 2-2" />,
  warn: <path d="M8 2.5L14.2 13.2H1.8zM8 6.8v3M8 11.6v.4" />,
  lock: (
    <>
      <rect x="3.5" y="7" width="9" height="6.5" rx="1.5" fill="currentColor" />
      <path d="M5.5 7V5a2.5 2.5 0 0 1 5 0v2" />
    </>
  ),
  x: <path d="M4 4l8 8M12 4l-8 8" strokeWidth={2} />,
};

export type IconName = keyof typeof P;

export function Icon({ name, size = 14, sw = 1.6, className }: { name: IconName; size?: number; sw?: number; className?: string }) {
  return (
    <svg
      className={className ? `ic ${className}` : 'ic'}
      width={size}
      height={size}
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth={sw}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      {P[name]}
    </svg>
  );
}

/** ⏸ chip: yellow for a request-phase hold, purple for a response-phase hold. */
export function HeldChip({ phase = 'request' }: { phase?: 'request' | 'response' }) {
  return (
    <span className={phase === 'response' ? 'hc p' : 'hc'} title={`Held at breakpoint (${phase} phase)`}>
      <Icon name="pause" size={8} sw={1} />
    </span>
  );
}
