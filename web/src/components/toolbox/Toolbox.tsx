// The Tools tab of the side drawer (B4): Codec, JWT and Time, each with its
// input kept for the session (toolboxState.ts), a "Found in #N" list of the
// selected exchange's decodable values, and a fixed privacy footer.
import { useMemo, useState, type ReactNode } from 'react';
import type { Exchange } from '../../types';
import { rich, t, useT, type Key } from '../../i18n';
import { Icon, type IconName } from '../../views/icons';
import { copyText } from '../viewers/copy';
import { CodecTool } from './CodecTool';
import { JwtTool } from './JwtTool';
import { TimeTool } from './TimeTool';
import { findValues, type FoundValue, type ToolName } from './found';
import { dateLocale, relativeTime, parseTimestamp } from './timestamp';
import type { Source, Toolbox as ToolboxApi } from './toolboxState';
import './toolbox.css';

const TOOLS: { tool: ToolName; label: Key; icon: IconName }[] = [
  { tool: 'codec', label: 'toolbox.tool.codec', icon: 'code' },
  { tool: 'jwt', label: 'toolbox.tool.jwt', icon: 'key' },
  { tool: 'time', label: 'toolbox.tool.time', icon: 'clock' },
];

export function Toolbox({ api, selected }: { api: ToolboxApi; selected?: Exchange }) {
  const { state, setTool } = api;
  const { t: tr, lang } = useT();
  // eslint-disable-next-line react-hooks/exhaustive-deps -- lang: the found paths are display text
  const found = useMemo(() => (selected && !selected.bodies_omitted ? findValues(selected) : []), [selected, lang]);
  return (
    <div className="tb-root">
      <div className="tb-switch">
        <div className="vseg tb-full" role="tablist" aria-label={tr('toolbox.tool-tabs')}>
          {TOOLS.map((t) => (
            <button
              key={t.tool}
              type="button"
              role="tab"
              aria-selected={state.tool === t.tool}
              aria-pressed={state.tool === t.tool}
              onClick={() => setTool(t.tool)}
              onKeyDown={(e) => {
                if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
                const i = TOOLS.findIndex((x) => x.tool === state.tool);
                const next = TOOLS[(i + (e.key === 'ArrowLeft' ? TOOLS.length - 1 : 1)) % TOOLS.length];
                setTool(next.tool);
                (e.currentTarget.parentElement?.children[TOOLS.indexOf(next)] as HTMLElement | undefined)?.focus();
              }}
            >
              <Icon name={t.icon} size={13} />
              <span className="lbl">{tr(t.label)}</span>
            </button>
          ))}
        </div>
      </div>
      <div className="tb-body">
        {state.tool === 'codec' && <CodecTool api={api} found={found} selected={selected} />}
        {state.tool === 'jwt' && <JwtTool api={api} />}
        {state.tool === 'time' && <TimeTool api={api} found={found} selected={selected} />}
      </div>
      <PrivacyFooter tool={state.tool} />
    </div>
  );
}

function PrivacyFooter({ tool }: { tool: ToolName }) {
  const { t, lang } = useT();
  const zone = useMemo(() => {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    const short = new Intl.DateTimeFormat(dateLocale(lang), { timeZoneName: 'short' }).formatToParts(new Date()).find((p) => p.type === 'timeZoneName')?.value;
    return short && tz ? `${short}, ${tz}` : tz || t('toolbox.footer.local-time');
  }, [t, lang]);
  const text =
    tool === 'jwt'
      ? t('toolbox.footer.jwt')
      : tool === 'time'
        ? t('toolbox.footer.time', { zone })
        : t('toolbox.footer.codec');
  return (
    <div className="tb-local">
      <span className="tb-gl-ok">
        <Icon name="shield" size={12} />
      </span>
      {text}
    </div>
  );
}

// ---------- shared pieces ----------

export function Section({ label, note, children, className }: { label: ReactNode; note?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={className ? `tb-sec ${className}` : 'tb-sec'}>
      {(label || note) && (
        <div className="tb-lab">
          {label}
          <span className="tb-sp" />
          {note && <span className="tb-note">{note}</span>}
        </div>
      )}
      {children}
    </section>
  );
}

export function SmallSeg<T extends string>({
  options,
  value,
  auto,
  onChange,
  label,
}: {
  options: { value: T; label: ReactNode }[];
  value: T | null;
  auto?: T | null; // the auto-detected option, marked AUTO
  onChange: (v: T) => void;
  label: string;
}) {
  const { t } = useT();
  return (
    <div className="vseg tb-sm" role="group" aria-label={label}>
      {options.map((o) => (
        <button key={o.value} type="button" aria-pressed={value === o.value} onClick={() => onChange(o.value)}>
          {o.label}
          {auto === o.value && <span className="tb-au">{t('toolbox.auto')}</span>}
        </button>
      ))}
    </div>
  );
}

// "request" / "response" in the active language; anything else as it is.
export function whereLabel(where: string, t: (k: Key) => string): string {
  return where === 'request' ? t('toolbox.where.request') : where === 'response' ? t('toolbox.where.response') : where;
}

export function SourceChip({ source }: { source?: Source }) {
  const { t } = useT();
  if (!source) return <span className="tb-src-plain">{t('toolbox.source.pasted')}</span>;
  return (
    <span className="tb-src" title={t('toolbox.source.title')}>
      <Icon name="cursor" size={10} />
      {source.exchangeId != null && rich(t('toolbox.source.from'), { id: <b>#{source.exchangeId}</b> })}
      {source.where && <> · {whereLabel(source.where, t)}</>}
      {source.path && <> · {source.path}</>}
      {source.note && <> · {source.note}</>}
    </span>
  );
}

export function CopyButton({ text, label: labelProp }: { text: string; label?: string }) {
  const { t } = useT();
  const label = labelProp ?? t('toolbox.copy');
  const [done, setDone] = useState(false);
  return (
    <button
      type="button"
      className="tb-ibtn tb-ic0"
      title={done ? t('toolbox.copied') : label}
      aria-label={label}
      onClick={() =>
        void copyText(text).then((ok) => {
          setDone(ok);
          if (ok) setTimeout(() => setDone(false), 1200);
        })
      }
    >
      <Icon name={done ? 'check' : 'copy'} size={12} />
    </button>
  );
}

export function Msg({ kind, children }: { kind: 'err' | 'warn' | 'hint'; children: ReactNode }) {
  return (
    <div className={kind === 'err' ? 'tb-emsg' : kind === 'warn' ? 'tb-wmsg' : 'tb-hint'}>
      <Icon name={kind === 'warn' ? 'tri' : kind === 'err' ? 'alert' : 'info'} size={12} />
      <span>{children}</span>
    </div>
  );
}

// "Found in #N": decodable values of the selected exchange for this tool.
export function FoundIn({
  exchangeId,
  items,
  current,
  onLoad,
  hint,
}: {
  exchangeId: number;
  items: FoundValue[];
  current: string;
  onLoad: (f: FoundValue) => void;
  hint: (f: FoundValue) => ReactNode;
}) {
  const { t } = useT();
  if (!items.length) return null;
  return (
    <Section label={t('toolbox.found.title', { id: exchangeId })} note={t('toolbox.found.note')}>
      <div className="tb-found">
        {items.map((f, i) => (
          <button key={i} type="button" className={f.value === current.trim() ? 'tb-fr on' : 'tb-fr'} onClick={() => onLoad(f)} title={f.value}>
            <span className="tb-fp">
              <span className="tb-d">{whereLabel(f.where, t)} · </span>
              {f.path}
            </span>
            <span className="tb-ft">{hint(f)}</span>
          </button>
        ))}
      </div>
    </Section>
  );
}

// The hint a time value gets in Found in: "ms · 2 s ago".
export function timeHint(f: FoundValue, now: number): string {
  const r = parseTimestamp(f.value);
  if (!r.ok) return '';
  const kind = { 'unix-s': 's', 'unix-ms': 'ms', 'unix-us': 'µs', 'unix-ns': 'ns', iso: 'ISO', 'http-date': t('toolbox.time.kind.http-date') }[r.kind];
  return `${kind} · ${relativeTime(r.ms, now)}`;
}
