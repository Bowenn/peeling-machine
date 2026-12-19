// Time tool (B4): Unix s / ms / µs / ns, ISO 8601 and HTTP dates, with the
// browser's clock.
import { useMemo } from 'react';
import type { Exchange } from '../../types';
import { Icon } from '../../views/icons';
import { useNow } from '../../useNow';
import { CopyButton, FoundIn, Msg, Section, SmallSeg, SourceChip, timeHint } from './Toolbox';
import type { FoundValue } from './found';
import { parseTimestamp, relativeTime, unixKindFor, yearOf, type TsKind } from './timestamp';
import type { Toolbox } from './toolboxState';

const UNIX: { value: TsKind; label: string }[] = [
  { value: 'unix-s', label: 's' },
  { value: 'unix-ms', label: 'ms' },
  { value: 'unix-us', label: 'µs' },
  { value: 'unix-ns', label: 'ns' },
];
const UNIT: Record<string, string> = { 'unix-s': 'seconds', 'unix-ms': 'ms', 'unix-us': 'µs', 'unix-ns': 'ns' };
const SHORT: Record<string, string> = { 'unix-s': 's', 'unix-ms': 'ms', 'unix-us': 'µs', 'unix-ns': 'ns' };

export function TimeTool({ api, found, selected }: { api: Toolbox; found: FoundValue[]; selected?: Exchange }) {
  const st = api.state.time;
  const now = useNow(true, 1000);
  const r = useMemo(() => (st.input.trim() ? parseTimestamp(st.input, st.force) : null), [st.input, st.force]);
  const numeric = /^\s*"?-?\d+(\.\d+)?"?\s*$/.test(st.input);
  const auto = numeric && r?.ok && !st.force ? r.kind : null;

  let note: string | undefined;
  if (r?.ok) {
    if (numeric) note = `${r.digits} digits${st.force ? ` · you chose ${SHORT[st.force]}` : ''}`;
    else if (r.kind === 'iso') note = r.dateOnly ? 'read as 00:00 UTC' : r.localAssumed ? 'no zone: read as local time' : r.offset === 'Z' || r.offset === 'z' ? 'UTC' : `offset ${r.offset?.replace('-', '−')}`;
    else if (r.kind === 'http-date') note = 'RFC 9110';
  }

  const rows = r?.ok ? resultRows(r.ms, now, !!r.outOfRange) : [];
  const timeItems = found.filter((f) => f.tool === 'time');

  return (
    <>
      <Section label="Input">
        <div className="tb-row">
          <input
            className={r && !r.ok ? 'tb-tin bad' : 'tb-tin'}
            spellCheck={false}
            placeholder="1797374426000, 2026-12-15T22:41:47Z or an HTTP date"
            value={st.input}
            onChange={(e) => api.setTime({ input: e.target.value, force: undefined, source: undefined })}
            aria-label="Timestamp"
          />
          <button type="button" className="tb-ibtn tb-h28" onClick={() => api.setTime({ input: String(Date.now()), force: undefined, source: undefined })}>
            <Icon name="clock" size={12} /> Now
          </button>
        </div>
        {r?.ok && (
          <div className="tb-row tb-mt8">
            <span className="tb-k">Read as</span>
            {numeric ? (
              <SmallSeg label="Read as" options={UNIX} value={r.kind} auto={auto} onChange={(force) => api.setTime({ force: force === auto ? undefined : force })} />
            ) : (
              <span className="tb-badge">{r.kind === 'http-date' ? 'HTTP date' : r.dateOnly ? 'ISO date' : 'ISO 8601'}</span>
            )}
            <span className="tb-sp" />
            {note && <span className="tb-note">{note}</span>}
          </div>
        )}
        {st.input && st.source && (
          <div className="tb-meta">
            <SourceChip source={st.source} />
          </div>
        )}
        {r?.ok && r.guessed && (
          <Msg kind="warn">
            {r.digits} digits isn’t a standard length. Guessed {SHORT[r.kind]}: as {UNIT[r.guessed.asMagnitude]} it would be the year {r.guessed.year}.
          </Msg>
        )}
        {r?.ok && r.outOfRange && (
          <div className="tb-row tb-wmsg tb-start">
            <Icon name="tri" size={12} />
            <span className="tb-grow">
              Year {yearOf(r.ms)} is outside 1970–2200.
              {r.suggest && ` ${r.digits} digits usually means ${UNIT[r.suggest]}.`}
            </span>
            {r.suggest && (
              <button type="button" className="tb-ibtn" onClick={() => api.setTime({ force: undefined })}>
                Read as {SHORT[r.suggest]}
              </button>
            )}
          </div>
        )}
        {r && !r.ok && <Msg kind="err">Not a date. Paste Unix seconds / ms / µs / ns, ISO 8601, or an HTTP date.</Msg>}
      </Section>

      <Section label="">
        {r?.ok ? (
          <div className="tb-kvbox">
            {rows.map((row) => (
              <div key={row.k} className="tb-kvr">
                <span className="tb-kk">{row.k}</span>
                <span className="tb-kv" title={row.v}>
                  {row.v}
                  {row.d && <span className="tb-d"> {row.d}</span>}
                </span>
                <CopyButton text={row.v} label={`Copy ${row.k}`} />
              </div>
            ))}
          </div>
        ) : (
          <div className="tb-kvbox tb-none">{r ? 'No result.' : 'Local time, UTC, relative time and Unix values appear here.'}</div>
        )}
      </Section>

      {selected && (
        <FoundIn
          exchangeId={selected.id}
          items={timeItems}
          current={st.input}
          onLoad={(f) => api.load('time', f.value, { exchangeId: selected.id, where: f.where, path: f.path })}
          hint={(f) => timeHint(f, now)}
        />
      )}
    </>
  );
}

function resultRows(ms: number, now: number, outOfRange: boolean): { k: string; v: string; d?: string }[] {
  const d = new Date(Math.floor(ms));
  const valid = !Number.isNaN(d.getTime());
  const rows: { k: string; v: string; d?: string }[] = [];
  if (valid && !outOfRange) {
    const local = d.toLocaleString('en-US', {
      weekday: 'short',
      month: 'short',
      day: 'numeric',
      year: 'numeric',
      hour: 'numeric',
      minute: '2-digit',
      second: '2-digit',
      timeZoneName: 'short',
    });
    rows.push({ k: 'Local', v: local.replace(/,(?= \d{4})/, '') });
    rows.push({ k: 'UTC ISO', v: d.toISOString() });
    const secs = Math.round(Math.abs(now - ms) / 1000);
    rows.push({ k: 'Relative', v: relativeTime(ms, now), d: secs >= 60 && secs < 3600 ? `(${secs} s)` : undefined });
  } else {
    rows.push({ k: 'UTC ISO', v: valid ? d.toISOString() : '—', d: '(out of range)' });
  }
  rows.push({ k: 'Unix s', v: String(Math.floor(ms / 1000)) });
  rows.push({ k: 'Unix ms', v: String(Math.floor(ms)) });
  return rows;
}

// Exported for the JSON viewer's hover card.
export function describeKind(v: number | string): string {
  if (typeof v === 'number') return `Unix ${UNIT[unixKindFor(v)]}`;
  return /GMT|UTC$/.test(v) ? 'HTTP date' : 'ISO 8601';
}
