import { Fragment, useEffect, useRef, useState, type ReactNode } from 'react';
import { modalOpen } from './shortcuts/keys';
import {
  formatDuration,
  parseQuery,
  type StateTerm,
} from '../filterQuery';
import { useSearchHistory, type FilterQuery } from '../filterState';
import { EXCHANGE_KINDS, type ExchangeKind } from '../types';
import { kindLabel } from '../stream';
import { PinButton } from './shortcuts/PinButton';
import { rich, useT, type Key } from '../i18n';
import './filterbar.css';

interface Props {
  filter: FilterQuery;
  methods: string[]; // methods seen in the traffic
  kinds?: ExchangeKind[]; // exchange kinds seen in the traffic
  rail?: ReactNode; // the shortcut buttons (B4), right of ★ Saved
}

const METHOD_ORDER = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS', 'CONNECT'];
const STATUS_CLASSES = ['2xx', '3xx', '4xx', '5xx'];
const TIME_PRESETS = [60, 300, 900, 3600, 86400];
const STATE_CHIPS: { term: StateTerm; label: Key; title: Key }[] = [
  { term: 'live', label: 'filter.state.live', title: 'filter.state.live-title' },
  { term: 'held', label: 'filter.state.held', title: 'filter.state.held-title' },
  { term: 'done', label: 'filter.state.done', title: 'filter.state.done-title' },
];
const KIND_TITLES: Record<ExchangeKind, Key> = {
  http: 'filter.kind-title.http',
  ws: 'filter.kind-title.ws',
  tcp: 'filter.kind-title.tcp',
  udp: 'filter.kind-title.udp',
};
// The syntax help's examples (query syntax: never translated).
const SYNTAX_EXAMPLES = [
  'kind:ws,tcp', 'host:*.api.dev,localhost:3000', 'method:POST,PUT', 'status:5xx,404,400-403', 'path:/users', 'type:json',
  'state:live,held,done', 'is:error', 'has:body', 'last:5m', 'since:2026-12-12T21:00:00Z', 'until:…',
];
// Typing pauses this long before a query lands in the recent list.
const RECENT_DELAY_MS = 1500;

function toggle<T>(list: T[], v: T): T[] {
  return list.includes(v) ? list.filter((x) => x !== v) : [...list, v];
}

function sortMethods(ms: Iterable<string>): string[] {
  const rank = (m: string) => {
    const i = METHOD_ORDER.indexOf(m);
    return i < 0 ? METHOD_ORDER.length : i;
  };
  return [...new Set(ms)].sort((a, b) => rank(a) - rank(b) || a.localeCompare(b));
}

// The filter bar: a typed query (the source of truth, kept in the URL) and
// chips that read and write it. See src/filterQuery.ts for the syntax.
export function FilterBar({ filter, methods, kinds = [], rail }: Props) {
  const { query, model, errors, setQuery, editModel: edit } = filter;
  const { t, formatDate } = useT();
  const history = useSearchHistory();
  const [menuOpen, setMenuOpen] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);

  // Settled, valid queries go into the recent list.
  const { addRecent } = history;
  useEffect(() => {
    if (!query.trim() || errors.length) return;
    const timer = setTimeout(() => addRecent(query), RECENT_DELAY_MS);
    return () => clearTimeout(timer);
  }, [query, errors.length, addRecent]);

  // "/" focuses the query, as in most search UIs.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null;
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey) return;
      if (el && (el.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName))) return;
      if (modalOpen()) return;
      e.preventDefault();
      inputRef.current?.focus();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  const methodChips = sortMethods([...methods, ...model.method]);
  // Kinds only show once there is more than HTTP to tell apart.
  const kindChips = EXCHANGE_KINDS.filter((k) => kinds.includes(k) || model.kind.includes(k));
  const showKinds = kindChips.some((k) => k !== 'http');
  const exactStatus = model.status.filter((s) => !STATUS_CLASSES.includes(s));
  const timeOptions = TIME_PRESETS.includes(model.last_seconds) || !model.last_seconds
    ? TIME_PRESETS
    : [...TIME_PRESETS, model.last_seconds].sort((a, b) => a - b);

  return (
    <div className="filterbar">
      <div className="fb-row">
        <div className={`fb-query ${errors.length ? 'has-error' : ''}`}>
          <input
            ref={inputRef}
            className="fb-query-input mono"
            type="search"
            spellCheck={false}
            placeholder={t('filter.query.placeholder')}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !errors.length) addRecent(query);
              if (e.key === 'Escape') {
                if (query) setQuery('');
                else e.currentTarget.blur();
              }
            }}
            aria-label={t('filter.query.aria')}
            aria-invalid={errors.length > 0}
          />
          <button
            className={`btn fb-menu-btn ${menuOpen ? 'on' : ''}`}
            onClick={() => setMenuOpen((o) => !o)}
            title={t('filter.saved-button-title')}
            aria-expanded={menuOpen}
          >
            {t('filter.saved-button')}
          </button>
          {menuOpen && (
            <SearchMenu
              query={query}
              history={history}
              onApply={(q) => {
                setQuery(q);
                setMenuOpen(false);
              }}
              onClose={() => setMenuOpen(false)}
            />
          )}
        </div>
        {errors.length > 0 && (
          <span className="fb-errors" title={errors.map((e) => `${e.token}: ${e.message}`).join('\n')}>
            {errors.length > 1
              ? t('filter.errors.more', { message: errors[0].message, n: errors.length - 1 })
              : t('filter.errors.one', { message: errors[0].message })}
          </span>
        )}
        {rail}
      </div>

      <div className="fb-row fb-chips">
        {showKinds && (
          <Group label={t('filter.group.kind')}>
            {kindChips.map((k) => (
              <Chip
                key={k}
                on={model.kind.includes(k)}
                className={`kind-${k}`}
                title={t(KIND_TITLES[k])}
                onClick={() => edit((x) => void (x.kind = toggle(x.kind, k)))}
              >
                {kindLabel(k)}
              </Chip>
            ))}
          </Group>
        )}
        <Group label={t('filter.group.method')}>
          {methodChips.map((m) => (
            <Chip
              key={m}
              on={model.method.includes(m)}
              className={`method-${m}`}
              onClick={() => edit((x) => void (x.method = toggle(x.method, m)))}
            >
              {m}
            </Chip>
          ))}
        </Group>

        <Group label={t('filter.group.status')}>
          {STATUS_CLASSES.map((s) => (
            <Chip
              key={s}
              on={model.status.includes(s)}
              className={`status-${s}`}
              onClick={() => edit((x) => void (x.status = toggle(x.status, s)))}
            >
              {s}
            </Chip>
          ))}
          {exactStatus.map((s) => (
            <Chip key={s} on onClick={() => edit((x) => void (x.status = x.status.filter((y) => y !== s)))} title={t('filter.status.remove')}>
              {s} ×
            </Chip>
          ))}
          <StatusInput onAdd={(s) => edit((x) => void (x.status = x.status.includes(s) ? x.status : [...x.status, s]))} />
        </Group>

        <Group label={t('filter.group.host')}>
          <SyncedInput
            className="fb-text"
            placeholder="*.api.dev, localhost:3000"
            value={model.host.join(',')}
            canon={(v) =>
              v
                .toLowerCase()
                .split(',')
                .map((p) => p.trim())
                .filter(Boolean)
                .join(',')
            }
            onChange={(v) =>
              edit((x) => {
                x.host = [...new Set(v.toLowerCase().split(',').map((p) => p.trim()).filter(Boolean))];
                // This input now owns host: drop a broken host term it replaces.
                x.invalid = x.invalid.filter((term) => !/^host:/i.test(term));
              })
            }
          />
        </Group>

        <Group label={t('filter.group.path')}>
          <SyncedInput
            className="fb-text"
            placeholder={t('filter.path.placeholder')}
            value={model.path_contains[0] ?? ''}
            canon={(v) => v.trim().toLowerCase()}
            onChange={(v) =>
              edit((x) => {
                const rest = x.path_contains.slice(1);
                const p = v.trim().toLowerCase();
                x.path_contains = p ? [p, ...rest.filter((r) => r !== p)] : rest;
              })
            }
          />
        </Group>

        <Group label={t('filter.group.time')}>
          <select
            className="fb-select"
            value={model.last_seconds}
            onChange={(e) => edit((x) => void (x.last_seconds = Number(e.target.value)))}
            aria-label={t('filter.time.aria')}
          >
            <option value={0}>{t('filter.time.any')}</option>
            {timeOptions.map((s) => (
              <option key={s} value={s}>
                {t('filter.time.last', { duration: formatDuration(s) })}
              </option>
            ))}
          </select>
          {model.since && (
            <Chip on onClick={() => edit((x) => void (x.since = ''))} title={t('filter.time.since-title', { time: model.since })}>
              {t('filter.time.since', { time: shortTime(model.since, formatDate) })}
            </Chip>
          )}
          {model.until && (
            <Chip on onClick={() => edit((x) => void (x.until = ''))} title={t('filter.time.until-title', { time: model.until })}>
              {t('filter.time.until', { time: shortTime(model.until, formatDate) })}
            </Chip>
          )}
        </Group>

        <Group label={t('filter.group.show')}>
          <Chip
            on={model.has_body}
            onClick={() => edit((x) => void (x.has_body = !x.has_body))}
            title={t('filter.show.has-body-title')}
          >
            {t('filter.show.has-body')}
          </Chip>
          <Chip
            on={model.errored_only}
            className="fb-chip-error"
            onClick={() => edit((x) => void (x.errored_only = !x.errored_only))}
            title={t('filter.show.errors-title')}
          >
            {t('filter.show.errors')}
          </Chip>
          {STATE_CHIPS.map(({ term, label, title }) => (
            <Chip
              key={term}
              on={model.state.includes(term)}
              className={`fb-chip-${term}`}
              onClick={() => edit((x) => void (x.state = toggle(x.state, term)))}
              title={t(title)}
            >
              {t(label)}
            </Chip>
          ))}
          {model.state
            .filter((s) => !STATE_CHIPS.some((c) => c.term === s))
            .map((s) => (
              <Chip key={s} on onClick={() => edit((x) => void (x.state = x.state.filter((y) => y !== s)))}>
                {s} ×
              </Chip>
            ))}
        </Group>
      </div>
    </div>
  );
}

// In the GUI's language, with the fields toLocaleString() shows.
const SHORT_TIME: Intl.DateTimeFormatOptions = { year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', second: 'numeric' };
function shortTime(rfc: string, formatDate: (d: Date, opts?: Intl.DateTimeFormatOptions) => string): string {
  const d = new Date(rfc);
  return Number.isNaN(d.getTime()) ? rfc : formatDate(d, SHORT_TIME);
}

function Group({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="fb-group" role="group" aria-label={label}>
      <span className="fb-label">{label}</span>
      {children}
    </div>
  );
}

function Chip({
  on,
  onClick,
  className = '',
  title,
  children,
}: {
  on: boolean;
  onClick: () => void;
  className?: string;
  title?: string;
  children: ReactNode;
}) {
  return (
    <button className={`fb-chip ${on ? 'on' : ''} ${className}`} aria-pressed={on} onClick={onClick} title={title}>
      {children}
    </button>
  );
}

// A text input bound to one model field. It keeps what the user typed while
// it means the same as the model (so "a," or a trailing space don't vanish
// mid-typing) and takes the model's value when something else changed it.
function SyncedInput({
  value,
  canon,
  onChange,
  className,
  placeholder,
}: {
  value: string;
  canon: (v: string) => string;
  onChange: (v: string) => void;
  className?: string;
  placeholder?: string;
}) {
  const [local, setLocal] = useState(value);
  const [seen, setSeen] = useState(value);
  if (value !== seen) {
    // The model moved. If it now says something other than what is typed
    // (query edit, saved filter, URL), show the model.
    setSeen(value);
    if (canon(local) !== value) setLocal(value);
  }
  return (
    <input
      className={className}
      type="text"
      spellCheck={false}
      placeholder={placeholder}
      aria-label={placeholder}
      value={local}
      onChange={(e) => {
        setLocal(e.target.value);
        onChange(e.target.value);
      }}
    />
  );
}

function StatusInput({ onAdd }: { onAdd: (s: string) => void }) {
  const { t } = useT();
  const [v, setV] = useState('');
  const [bad, setBad] = useState(false);
  const add = () => {
    const code = v.trim().toLowerCase();
    if (!code) return;
    const { model, errors } = parseQuery(`status:${code}`);
    if (errors.length || model.status.length !== 1) {
      setBad(true);
      return;
    }
    onAdd(model.status[0]);
    setV('');
  };
  return (
    <input
      className={`fb-text fb-code ${bad ? 'bad' : ''}`}
      type="text"
      placeholder={t('filter.status.add-placeholder')}
      size={Math.max(6, [...t('filter.status.add-placeholder')].length + 1)}
      title={t('filter.status.add-title')}
      aria-label={t('filter.status.add-aria')}
      value={v}
      onChange={(e) => {
        setV(e.target.value);
        setBad(false);
      }}
      onKeyDown={(e) => e.key === 'Enter' && add()}
      onBlur={() => v.trim() && add()}
    />
  );
}

function SearchMenu({
  query,
  history,
  onApply,
  onClose,
}: {
  query: string;
  history: ReturnType<typeof useSearchHistory>;
  onApply: (q: string) => void;
  onClose: () => void;
}) {
  const { t } = useT();
  const ref = useRef<HTMLDivElement>(null);
  const [name, setName] = useState('');
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    const onDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (ref.current && !ref.current.contains(target) && !(target as HTMLElement).closest?.('.fb-menu-btn')) onClose();
    };
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [onClose]);

  const canSave = !!query.trim() && !!name.trim();
  const save = () => {
    if (!canSave) return;
    history.save(name, query);
    setName('');
  };

  return (
    <div className="fb-menu" ref={ref} role="dialog" aria-label={t('filter.menu.aria')}>
      <section>
        <h4>{t('filter.menu.save-heading')}</h4>
        <div className="fb-save">
          <input
            className="fb-text"
            placeholder={query.trim() ? t('filter.menu.name-placeholder') : t('filter.menu.name-placeholder-empty')}
            disabled={!query.trim()}
            value={name}
            onChange={(e) => setName(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && save()}
            aria-label={t('filter.menu.name-aria')}
            autoFocus
          />
          <button className="btn" disabled={!canSave} onClick={save}>
            {t('filter.menu.save')}
          </button>
          <button
            className="btn"
            onClick={() => {
              void navigator.clipboard?.writeText(window.location.href).then(() => setCopied(true));
            }}
            title={t('filter.menu.copy-link-title')}
          >
            {copied ? t('filter.menu.copied') : t('filter.menu.copy-link')}
          </button>
        </div>
      </section>

      <section>
        <h4>{t('filter.menu.saved-heading')}</h4>
        {history.saved.length === 0 && <div className="fb-empty">{t('filter.menu.saved-empty')}</div>}
        {history.saved.map((s) => (
          <div key={s.name} className={`fb-item pin-host ${s.query === query.trim() ? 'current' : ''}`}>
            <button className="fb-item-main" onClick={() => onApply(s.query)} title={s.query}>
              <span className="fb-item-name">{s.name}</span>
              <span className="fb-item-query mono">{s.query}</span>
            </button>
            <PinButton action={{ type: 'apply-filter', name: s.name }} />
            <button className="fb-item-x" onClick={() => history.remove(s.name)} title={t('filter.menu.delete-title', { name: s.name })} aria-label={t('filter.menu.delete-aria', { name: s.name })}>
              ×
            </button>
          </div>
        ))}
      </section>

      <section>
        <h4>
          {t('filter.menu.recent-heading')}
          {history.recent.length > 0 && (
            <button className="fb-link" onClick={history.clearRecent}>
              {t('filter.menu.recent-clear')}
            </button>
          )}
        </h4>
        {history.recent.length === 0 && <div className="fb-empty">{t('filter.menu.recent-empty')}</div>}
        {history.recent.map((q) => (
          <div key={q} className={`fb-item ${q === query.trim() ? 'current' : ''}`}>
            <button className="fb-item-main" onClick={() => onApply(q)} title={q}>
              <span className="fb-item-query mono">{q}</span>
            </button>
          </div>
        ))}
      </section>

      <section className="fb-help">
        <h4>{t('filter.menu.syntax-heading')}</h4>
        {rich(t('filter.menu.syntax-help'), {
          examples: SYNTAX_EXAMPLES.map((ex, i) => (
            <Fragment key={ex}>
              {i > 0 && ' '}
              <code>{ex}</code>
            </Fragment>
          )),
        })}
      </section>
    </div>
  );
}
