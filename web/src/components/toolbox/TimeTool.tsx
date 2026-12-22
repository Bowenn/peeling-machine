// Time tool (B4): Unix s / ms / µs / ns, ISO 8601 and HTTP dates, with the
// browser's clock.
import { useMemo } from 'react';
import type { Exchange } from '../../types';
import { Icon } from '../../views/icons';
import { useNow } from '../../useNow';
import { t as tr, useT, type Key } from '../../i18n';
import { CopyButton, FoundIn, Msg, Section, SmallSeg, SourceChip, timeHint } from './Toolbox';
import type { FoundValue } from './found';
import { dateLocale, parseTimestamp, relativeTime, unixKindFor, yearOf, type TsKind } from './timestamp';
import type { Toolbox } from './toolboxState';

const UNIX: { value: TsKind; label: string }[] = [
  { value: 'unix-s', label: 's' },
  { value: 'unix-ms', label: 'ms' },
  { value: 'unix-us', label: 'µs' },
  { value: 'unix-ns', label: 'ns' },
];
// "as seconds", "usually means ms": the unit in a sentence.
const UNIT: Record<string, Key> = {
  'unix-s': 'toolbox.time.unit.seconds',
  'unix-ms': 'toolbox.time.unit.ms',
  'unix-us': 'toolbox.time.unit.us',
  'unix-ns': 'toolbox.time.unit.ns',
};
const unit = (k: string) => tr(UNIT[k]);
const SHORT: Record<string, string> = { 'unix-s': 's', 'unix-ms': 'ms', 'unix-us': 'µs', 'unix-ns': 'ns' };

export function TimeTool({ api, found, selected }: { api: Toolbox; found: FoundValue[]; selected?: Exchange }) {
  const { t, lang } = useT();
  const st = api.state.time;
  const now = useNow(true, 1000);
  const r = useMemo(() => (st.input.trim() ? parseTimestamp(st.input, st.force) : null), [st.input, st.force]);
  const numeric = /^\s*"?-?\d+(\.\d+)?"?\s*$/.test(st.input);
  const auto = numeric && r?.ok && !st.force ? r.kind : null;

  let note: string | undefined;
  if (r?.ok) {
    if (numeric) note = st.force ? t('toolbox.time.note.digits-chosen', { n: r.digits ?? 0, unit: SHORT[st.force] }) : t('toolbox.time.note.digits', { n: r.digits ?? 0 });
    else if (r.kind === 'iso')
      note = r.dateOnly
        ? t('toolbox.time.note.date-only')
        : r.localAssumed
          ? t('toolbox.time.note.local-assumed')
          : r.offset === 'Z' || r.offset === 'z'
            ? 'UTC'
            : t('toolbox.time.note.offset', { offset: r.offset?.replace('-', '−') ?? '' });
    else if (r.kind === 'http-date') note = 'RFC 9110';
  }

  const rows = r?.ok ? resultRows(r.ms, now, !!r.outOfRange, lang) : [];
  const timeItems = found.filter((f) => f.tool === 'time');

  return (
    <>
      <Section label={t('toolbox.time.input')}>
        <div className="tb-row">
          <input
            className={r && !r.ok ? 'tb-tin bad' : 'tb-tin'}
            spellCheck={false}
            placeholder={t('toolbox.time.placeholder')}
            value={st.input}
            onChange={(e) => api.setTime({ input: e.target.value, force: undefined, source: undefined })}
            aria-label={t('toolbox.time.input-label')}
          />
          <button type="button" className="tb-ibtn tb-h28" onClick={() => api.setTime({ input: String(Date.now()), force: undefined, source: undefined })}>
            <Icon name="clock" size={12} /> {t('toolbox.time.now')}
          </button>
        </div>
        {r?.ok && (
          <div className="tb-row tb-mt8">
            <span className="tb-k">{t('toolbox.time.read-as')}</span>
            {numeric ? (
              <SmallSeg label={t('toolbox.time.read-as')} options={UNIX} value={r.kind} auto={auto} onChange={(force) => api.setTime({ force: force === auto ? undefined : force })} />
            ) : (
              <span className="tb-badge">{r.kind === 'http-date' ? t('toolbox.time.kind.http-date') : r.dateOnly ? t('toolbox.time.kind.iso-date') : 'ISO 8601'}</span>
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
            {t('toolbox.time.guessed', { n: r.digits ?? 0, unit: SHORT[r.kind], as: unit(r.guessed.asMagnitude), year: r.guessed.year })}
          </Msg>
        )}
        {r?.ok && r.outOfRange && (
          <div className="tb-row tb-wmsg tb-start">
            <Icon name="tri" size={12} />
            <span className="tb-grow">
              {t('toolbox.time.out-of-range', { year: yearOf(r.ms) })}
              {r.suggest && ` ${t('toolbox.time.usually-means', { n: r.digits ?? 0, unit: unit(r.suggest) })}`}
            </span>
            {r.suggest && (
              <button type="button" className="tb-ibtn" onClick={() => api.setTime({ force: undefined })}>
                {t('toolbox.time.read-as-unit', { unit: SHORT[r.suggest] })}
              </button>
            )}
          </div>
        )}
        {r && !r.ok && <Msg kind="err">{t('toolbox.time.not-a-date')}</Msg>}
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
                <CopyButton text={row.v} label={t('toolbox.time.copy-row', { row: row.k })} />
              </div>
            ))}
          </div>
        ) : (
          <div className="tb-kvbox tb-none">{r ? t('toolbox.time.no-result') : t('toolbox.time.empty')}</div>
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

function resultRows(ms: number, now: number, outOfRange: boolean, lang: string): { k: string; v: string; d?: string }[] {
  const d = new Date(Math.floor(ms));
  const valid = !Number.isNaN(d.getTime());
  const rows: { k: string; v: string; d?: string }[] = [];
  if (valid && !outOfRange) {
    const local = d.toLocaleString(dateLocale(lang), {
      weekday: 'short',
      month: 'short',
      day: 'numeric',
      year: 'numeric',
      hour: 'numeric',
      minute: '2-digit',
      second: '2-digit',
      timeZoneName: 'short',
    });
    rows.push({ k: tr('toolbox.time.row.local'), v: local.replace(/,(?= \d{4})/, '') });
    rows.push({ k: 'UTC ISO', v: d.toISOString() });
    const secs = Math.round(Math.abs(now - ms) / 1000);
    rows.push({ k: tr('toolbox.time.row.relative'), v: relativeTime(ms, now), d: secs >= 60 && secs < 3600 ? `(${secs} s)` : undefined });
  } else {
    rows.push({ k: 'UTC ISO', v: valid ? d.toISOString() : '—', d: tr('toolbox.time.row.out-of-range') });
  }
  rows.push({ k: 'Unix s', v: String(Math.floor(ms / 1000)) });
  rows.push({ k: 'Unix ms', v: String(Math.floor(ms)) });
  return rows;
}

// Exported for the JSON viewer's hover card.
export function describeKind(v: number | string): string {
  if (typeof v === 'number') return tr('toolbox.time.unix-unit', { unit: unit(unixKindFor(v)) });
  return /GMT|UTC$/.test(v) ? tr('toolbox.time.kind.http-date') : 'ISO 8601';
}
