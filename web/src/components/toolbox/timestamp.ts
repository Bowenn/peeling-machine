// Timestamp detection and conversion for the toolbox (B4): Unix seconds,
// milliseconds, microseconds and nanoseconds (picked by magnitude), ISO 8601
// and HTTP dates. Pure; "now" is always passed in.
import { intlLocale, t, type Key } from '../../i18n';

export type TsKind = 'unix-s' | 'unix-ms' | 'unix-us' | 'unix-ns' | 'iso' | 'http-date';

const KIND_LABEL: Record<TsKind, Key> = {
  'unix-s': 'toolbox.time.kind.unix-s',
  'unix-ms': 'toolbox.time.kind.unix-ms',
  'unix-us': 'toolbox.time.kind.unix-us',
  'unix-ns': 'toolbox.time.kind.unix-ns',
  iso: 'toolbox.time.kind.iso',
  'http-date': 'toolbox.time.kind.http-date',
};

// Labels in the active language (read when used).
export const TS_KINDS: { kind: TsKind; readonly label: string }[] = (Object.keys(KIND_LABEL) as TsKind[]).map((kind) => ({
  kind,
  get label() {
    return t(KIND_LABEL[kind]);
  },
}));

export type TsResult =
  | {
      ok: true;
      kind: TsKind;
      ms: number; // epoch milliseconds (may carry a fraction)
      numericKinds: TsKind[]; // the other unix kinds the number could be read as
      digits?: number; // integer digits of a unix number
      // Not a standard length (10 / 13 / 16 / 19 digits): the kind was picked
      // because it lands in range, and the magnitude reading did not.
      guessed?: { asMagnitude: TsKind; year: number };
      suggest?: TsKind; // forced kind out of range: the kind the magnitude suggests
      localAssumed?: boolean; // ISO without a zone: read as local time
      dateOnly?: boolean; // ISO date without a time: read as 00:00 UTC
      offset?: string; // ISO zone as written ("Z", "-08:00")
      outOfRange?: boolean; // before 1970 or after 2200: probably the wrong kind
    }
  | { ok: false; error: string };

// Plausible range for a timestamp someone pastes: 1970 … 2200.
export const MIN_MS = 0;
export const MAX_MS = Date.UTC(2200, 0, 1);

const UNIX_SCALE: Record<'unix-s' | 'unix-ms' | 'unix-us' | 'unix-ns', number> = {
  'unix-s': 1000,
  'unix-ms': 1,
  'unix-us': 1 / 1000,
  'unix-ns': 1 / 1e6,
};

const ISO =
  /^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2}(?:[.,]\d+)?)?(Z|[+-]\d{2}(?::?\d{2})?)?)?$/i;
const HTTP_DATE =
  /^(?:Mon|Tue|Wed|Thu|Fri|Sat|Sun), \d{1,2} (?:Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) \d{4} \d{2}:\d{2}:\d{2} (?:GMT|UTC|[+-]\d{4})$/i;

// The unix kind a number's magnitude suggests: up to 11 integer digits is
// seconds (until year 5138), 12–14 milliseconds, 15–17 microseconds, more is
// nanoseconds.
export function unixKindFor(n: number): 'unix-s' | 'unix-ms' | 'unix-us' | 'unix-ns' {
  const a = Math.abs(n);
  if (a < 1e11) return 'unix-s';
  if (a < 1e14) return 'unix-ms';
  if (a < 1e17) return 'unix-us';
  return 'unix-ns';
}

export function parseTimestamp(input: string, force?: TsKind): TsResult {
  const s = input.trim().replace(/^"|"$/g, '');
  if (!s) return { ok: false, error: t('toolbox.time.err.empty') };

  if (/^-?\d+(\.\d+)?$/.test(s)) {
    const n = Number(s);
    const digits = s.replace(/^-/, '').split('.')[0].length;
    const magnitude = unixKindFor(n);
    let kind: TsKind = force ?? magnitude;
    if (!(kind in UNIX_SCALE)) return { ok: false, error: t('toolbox.time.err.number-not', { kind: label(kind) }) };
    const inRange = (k: TsKind) => {
      const v = n * UNIX_SCALE[k as keyof typeof UNIX_SCALE];
      return v >= MIN_MS && v <= MAX_MS;
    };
    let guessed: { asMagnitude: TsKind; year: number } | undefined;
    if (!force && ![10, 13, 16, 19].includes(digits) && !inRange(kind)) {
      const alt = (Object.keys(UNIX_SCALE) as TsKind[]).find(inRange);
      if (alt) {
        guessed = { asMagnitude: kind, year: yearOf(n * UNIX_SCALE[kind as keyof typeof UNIX_SCALE]) };
        kind = alt;
      }
    }
    const ms = n * UNIX_SCALE[kind as keyof typeof UNIX_SCALE];
    const outOfRange = ms < MIN_MS || ms > MAX_MS || undefined;
    return {
      ok: true,
      kind,
      ms,
      digits,
      numericKinds: (Object.keys(UNIX_SCALE) as TsKind[]).filter((k) => k !== kind),
      guessed,
      suggest: force && outOfRange && magnitude !== kind && inRange(magnitude) ? magnitude : undefined,
      outOfRange,
    };
  }

  if (ISO.test(s) && (!force || force === 'iso')) {
    const zone = ISO.exec(s)![1];
    // Date.parse reads a date-only form as UTC and a date-time without a
    // zone as local time; keep that, and say so.
    const norm = s.replace(' ', 'T').replace(',', '.').replace(/([+-]\d{2})(\d{2})$/, '$1:$2');
    const ms = Date.parse(/^[+-]\d{2}$/.test(zone ?? '') ? norm + ':00' : norm);
    if (Number.isNaN(ms)) return { ok: false, error: t('toolbox.time.err.invalid-date') };
    const dateOnly = !s.includes(':');
    return {
      ok: true,
      kind: 'iso',
      ms,
      numericKinds: [],
      localAssumed: !zone && !dateOnly ? true : undefined,
      dateOnly: dateOnly || undefined,
      offset: zone || undefined,
      outOfRange: ms < MIN_MS || ms > MAX_MS || undefined,
    };
  }

  if (HTTP_DATE.test(s) && (!force || force === 'http-date')) {
    const ms = Date.parse(s);
    if (Number.isNaN(ms)) return { ok: false, error: t('toolbox.time.err.invalid-date') };
    return { ok: true, kind: 'http-date', ms, numericKinds: [], outOfRange: ms < MIN_MS || ms > MAX_MS || undefined };
  }

  return { ok: false, error: t('toolbox.time.err.not-timestamp') };
}

// The calendar year of an epoch-ms value, also far outside Date's range.
export function yearOf(ms: number): number {
  const d = new Date(ms);
  return Number.isNaN(d.getTime()) ? Math.floor(1970 + ms / (365.2425 * 86400_000)) : d.getUTCFullYear();
}

function label(k: TsKind): string {
  return KIND_LABEL[k] ? t(KIND_LABEL[k]) : k;
}

// The locale the toolbox formats dates in: en-US in English (as before the
// GUI had languages), else the GUI's language.
export function dateLocale(lang: string): string {
  return lang === 'en' ? 'en-US' : intlLocale(lang);
}

export interface TsFormats {
  local: string; // "2026-12-15 14:41:47.634 PST"
  utc: string; // ISO, "2026-12-15T22:41:47.634Z"
  relative: string; // "4 min ago"
  unixS: string;
  unixMs: string;
  httpDate: string;
}

export function formatTimestamp(ms: number, now: number, timeZone?: string): TsFormats {
  const d = new Date(Math.floor(ms));
  return {
    local: formatLocal(d, timeZone),
    utc: Number.isNaN(d.getTime()) ? '' : d.toISOString(),
    relative: relativeTime(ms, now),
    unixS: String(Math.floor(ms / 1000)),
    unixMs: String(Math.floor(ms)),
    httpDate: d.toUTCString(),
  };
}

// "2026-12-15 14:41:47.634 PST" in the browser's zone (or the given one).
export function formatLocal(d: Date, timeZone?: string): string {
  if (Number.isNaN(d.getTime())) return '';
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
    timeZoneName: 'short',
  }).formatToParts(d);
  const p = (t: string) => parts.find((x) => x.type === t)?.value ?? '';
  const msPart = String(d.getUTCMilliseconds()).padStart(3, '0');
  return `${p('year')}-${p('month')}-${p('day')} ${p('hour')}:${p('minute')}:${p('second')}.${msPart} ${p('timeZoneName')}`;
}

type RelUnit = 's' | 'min' | 'h' | 'd' | 'y';
const REL_FUTURE: Record<RelUnit, Key> = {
  s: 'toolbox.time.rel.in.s',
  min: 'toolbox.time.rel.in.min',
  h: 'toolbox.time.rel.in.h',
  d: 'toolbox.time.rel.in.d',
  y: 'toolbox.time.rel.in.y',
};
const REL_PAST: Record<RelUnit, Key> = {
  s: 'toolbox.time.rel.ago.s',
  min: 'toolbox.time.rel.ago.min',
  h: 'toolbox.time.rel.ago.h',
  d: 'toolbox.time.rel.ago.d',
  y: 'toolbox.time.rel.ago.y',
};

// "just now", "in 14 min", "3 h ago", "2 d ago", "in 1 y" (in the active
// language).
export function relativeTime(ms: number, now: number): string {
  const diff = ms - now;
  const a = Math.abs(diff) / 1000;
  if (a < 5) return t('toolbox.time.rel.just-now');
  const units: [number, RelUnit][] = [
    [60, 's'],
    [60, 'min'],
    [24, 'h'],
    [365, 'd'],
    [Infinity, 'y'],
  ];
  let v = a;
  let unit: RelUnit = 's';
  for (const [size, name] of units) {
    unit = name;
    if (v < size) break;
    v /= size;
  }
  const n = Math.floor(v);
  return t(diff > 0 ? REL_FUTURE[unit] : REL_PAST[unit], { n });
}

// For in-context hints (a JSON value or header that is probably a date):
// stricter than parseTimestamp. Numbers must land between 2000 and 2100 in
// the kind their magnitude suggests; strings must be ISO with a time or an
// HTTP date.
export function looksLikeTimestamp(v: unknown): TsKind | null {
  const lo = Date.UTC(2000, 0, 1);
  const hi = Date.UTC(2100, 0, 1);
  if (typeof v === 'number') {
    if (!Number.isFinite(v) || v <= 0) return null;
    const k = unixKindFor(v);
    const ms = v * UNIX_SCALE[k];
    return ms >= lo && ms < hi && (k !== 'unix-s' || Number.isInteger(v) || v > 1e9) ? k : null;
  }
  if (typeof v === 'string') {
    const s = v.trim();
    if (/^\d{10}$|^\d{13}$/.test(s)) return looksLikeTimestamp(Number(s));
    if ((ISO.test(s) && s.includes(':')) || HTTP_DATE.test(s)) {
      const r = parseTimestamp(s);
      return r.ok && r.ms >= lo && r.ms < hi ? r.kind : null;
    }
  }
  return null;
}
