// 16×16 stroke icons used by B3 (currentColor). Swap for your existing icon set if you have one.
import type { ReactNode } from 'react';
import { useT } from '../i18n';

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
  // B4: toolbox, diff, shortcut buttons
  wrench: (
    <>
      <path d="M9.8 2.3a3.2 3.2 0 0 0 3.9 3.9L8.4 11.5a1.9 1.9 0 1 1-2.7-2.7z" />
      <path d="M3.5 12.5l-1 1" />
      <path d="M2.3 2.3l3 3M4.3 2l-2.3 2.3" />
    </>
  ),
  gauge: (
    <>
      <path d="M2.5 11.5a5.5 5.5 0 1 1 11 0" />
      <path d="M8 11.5l2.6-3.4" />
    </>
  ),
  funnel: <path d="M2.5 3h11l-4.2 5v4.5l-2.6 1.2V8z" />,
  bin: <path d="M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5" />,
  plus: <path d="M8 3v10M3 8h10" />,
  code: <path d="M5.5 4.5L2 8l3.5 3.5M10.5 4.5L14 8l-3.5 3.5" />,
  key: (
    <>
      <circle cx="5.5" cy="8" r="3" />
      <path d="M8.5 8h5.5M12 8v2.3M14 8v1.6" />
    </>
  ),
  clock: (
    <>
      <circle cx="8" cy="8" r="5.8" />
      <path d="M8 4.8V8l2.2 1.5" />
    </>
  ),
  cursor: <path d="M4 2.5l8 5.5-3.6.7 2.1 4.2-1.6.8-2.1-4.2L4 12z" />,
  info: (
    <>
      <circle cx="8" cy="8" r="6" />
      <path d="M8 7.2v4M8 4.9v.1" />
    </>
  ),
  alert: (
    <>
      <circle cx="8" cy="8" r="6" />
      <path d="M8 4.8v3.6M8 10.8v.1" />
    </>
  ),
  tri: (
    <>
      <path d="M8 2.2l6.2 11H1.8z" />
      <path d="M8 6.5v3.2M8 11.6v.1" />
    </>
  ),
  copy: (
    <>
      <rect x="5.5" y="5.5" width="8" height="8" rx="1.5" />
      <path d="M10.5 5.5V3.5a1 1 0 0 0-1-1h-6a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2" />
    </>
  ),
  swapv: <path d="M5 2.5v11M2.5 5L5 2.5 7.5 5M11 13.5v-11M8.5 11l2.5 2.5 2.5-2.5" />,
  shield: (
    <>
      <path d="M8 1.8l5 2v3.6c0 3.1-2.1 5.6-5 6.8-2.9-1.2-5-3.7-5-6.8V3.8z" />
      <path d="M5.8 8l1.6 1.6 2.9-3" />
    </>
  ),
  diff: (
    <>
      <rect x="2" y="2.5" width="5" height="11" rx="1" />
      <rect x="9" y="2.5" width="5" height="11" rx="1" />
      <path d="M4.5 6v3M3 7.5h3M10 7.5h3" />
    </>
  ),
  pencil: <path d="M10.5 2.8l2.7 2.7L6 12.7 3 13l.3-3z" />,
  keyboard: (
    <>
      <rect x="1.5" y="4" width="13" height="8" rx="1.5" />
      <path d="M4 6.6h.1M6.4 6.6h.1M8.8 6.6h.1M11.2 6.6h.1M4.8 9.4h6.4" />
    </>
  ),
  grip: (
    <>
      <circle cx="6" cy="4" r=".9" fill="currentColor" />
      <circle cx="10" cy="4" r=".9" fill="currentColor" />
      <circle cx="6" cy="8" r=".9" fill="currentColor" />
      <circle cx="10" cy="8" r=".9" fill="currentColor" />
      <circle cx="6" cy="12" r=".9" fill="currentColor" />
      <circle cx="10" cy="12" r=".9" fill="currentColor" />
    </>
  ),
  pin: <path d="M6 2.5h4M7 2.5v4L4.5 9h7L9 6.5v-4M8 9v4.5" />,
  check: <path d="M3 8.5l3.2 3L13 4.5" />,
  up: <path d="M8 13V3M4 7l4-4 4 4" />,
  down: <path d="M8 3v10M4 9l4 4 4-4" />,
  download: <path d="M8 2.5v9M4.5 8L8 11.5 11.5 8M3 13.5h10" />,
  upload: <path d="M8 13.5v-9M4.5 8L8 4.5 11.5 8M3 2.5h10" />,
  cloud: <path d="M4.5 12.5a3 3 0 0 1-.3-6A4 4 0 0 1 12 6a3.2 3.2 0 0 1 .3 6.5z" />,
  lockOpen: (
    <>
      <rect x="3.5" y="7" width="9" height="6.5" rx="1.5" />
      <path d="M5.5 7V5a2.5 2.5 0 0 1 5 0v2" />
    </>
  ),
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
  const { t } = useT();
  return (
    <span className={phase === 'response' ? 'hc p' : 'hc'} title={t(phase === 'response' ? 'views.held-chip.response' : 'views.held-chip.request')}>
      <Icon name="pause" size={8} sw={1} />
    </span>
  );
}
