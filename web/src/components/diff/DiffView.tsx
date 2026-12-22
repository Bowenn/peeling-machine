// The diff of two exchanges (B4), filling the detail pane: A / B slots,
// options, then request line, headers, bodies and timing. Split view when
// the pane is ≥ 900 px wide, unified below (the user's choice then sticks).
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { Exchange, HeaderPair } from '../../types';
import { Icon } from '../../views/icons';
import { useSize } from '../../views/hooks';
import { useStoredState } from '../../views/persist';
import { rich, useT } from '../../i18n';
import {
  VOLATILE_HEADERS,
  diffCandidates,
  diffExchanges,
  wordSegments,
  type BodyDiff,
  type ExchangeDiff,
  type HeaderDiff,
  type Segment,
} from '../toolbox/diff';
import { foldLines, lineRuns, splitRows, type Item } from './display';
import { useDiffSide, type Diff, type Side } from './useDiff';
import './diff.css';

interface Props {
  diff: Diff;
  listed: Exchange[]; // everything the GUI has (live + loaded history)
  selectedId: number | null;
}

const SPLIT_MIN = 900;
const NARROW = 560;

export function DiffView({ diff, listed, selectedId }: Props) {
  const { t } = useT();
  const { state } = diff;
  const a = useDiffSide(state.a, listed);
  const b = useDiffSide(state.b, listed);
  const [ref, size] = useSize<HTMLDivElement>();
  const [layoutPref, setLayoutPref] = useStoredState<{ v: 'split' | 'unified' | null }>('pm.diff.layout', { v: null });
  const [hideSame, setHideSame] = useState(true);
  const [ignoreVolatile, setIgnoreVolatile] = useState(true);
  const [sortKeys, setSortKeys] = useState(false);
  const narrow = size.width > 0 && size.width < NARROW;
  const layout = layoutPref.v ?? (size.width >= SPLIT_MIN ? 'split' : 'unified');

  const ready = a?.summary && b?.summary;
  const d = useMemo(() => {
    if (!a?.summary || !b?.summary) return null;
    return diffExchanges(a.full ?? a.summary, b.full ?? b.summary, { ignoreHeaders: ignoreVolatile ? VOLATILE_HEADERS : [], sortKeys });
  }, [a?.summary, a?.full, b?.summary, b?.full, ignoreVolatile, sortKeys]);

  const same = state.a != null && state.a === state.b;
  const opts = { layout, hideSame, narrow };

  return (
    <div className="detail df-root" ref={ref}>
      <div className={narrow ? 'df-head stack' : 'df-head'}>
        <div className="df-slots">
          <Slot letter="a" side={a} diff={diff} listed={listed} selectedId={selectedId} other={b} />
          <Slot letter="b" side={b} diff={diff} listed={listed} selectedId={selectedId} other={a} same={same} />
        </div>
        <button type="button" className="df-swp" title={t('diff.swap')} aria-label={t('diff.swap')} onClick={diff.swap}>
          <Icon name="swap" size={12} />
        </button>
        <button type="button" className="df-swp" title={t('diff.close-title')} aria-label={t('diff.close')} onClick={diff.close}>
          <Icon name="x" size={11} />
        </button>
      </div>

      <div className="df-opts">
        <div className="vseg tb-sm" role="group" aria-label={t('diff.layout')}>
          <button type="button" aria-pressed={layout === 'split'} onClick={() => setLayoutPref({ v: 'split' })}>
            {t('diff.layout.split')}
          </button>
          <button type="button" aria-pressed={layout === 'unified'} onClick={() => setLayoutPref({ v: 'unified' })}>
            {t('diff.layout.unified')}
          </button>
        </div>
        <Switch on={hideSame} onChange={setHideSame} label={narrow ? t('diff.opt.hide-same') : t('diff.opt.hide-unchanged')} />
        {!narrow && <Switch on={ignoreVolatile} onChange={setIgnoreVolatile} label={t('diff.opt.ignore-volatile')} />}
        {!narrow && <Switch on={sortKeys} onChange={setSortKeys} label={t('diff.opt.sort-keys')} />}
        <span className="df-sp" />
        {d && !same && <Summary d={d} />}
      </div>

      <div className="df-body">
        {state.picking && !(a?.summary && b?.summary) ? (
          <Center icon="cursor" title={t('diff.state.pick-title', { slot: state.picking.toUpperCase() })}>
            {t('diff.state.pick-body')}
          </Center>
        ) : a?.gone || b?.gone ? (
          <Gone side={(a?.gone ? a : b)!} letter={a?.gone ? 'A' : 'B'} listed={listed} diff={diff} other={(a?.gone ? b : a) ?? null} />
        ) : same && a?.summary ? (
          <Center icon="tri" title={t('diff.state.same-title', { id: a.id })} warn>
            <PickAnother letter="B" suggestion={suggestionLink(a.summary, listed, (id) => diff.setSlot('b', id))} />
          </Center>
        ) : !ready || !d ? (
          <Center icon="clock" title={t('diff.state.loading')}>
            {t('diff.state.loading-body')}
          </Center>
        ) : d.identical && !d.incomplete ? (
          <Identical d={d} ignoreVolatile={ignoreVolatile} onCompareAll={() => setIgnoreVolatile(false)} />
        ) : (
          <Sections d={d} a={a!} b={b!} opts={opts} />
        )}
      </div>
    </div>
  );
}

// ---------- header: slots ----------

function Slot({
  letter,
  side,
  diff,
  listed,
  selectedId,
  other,
  same,
}: {
  letter: 'a' | 'b';
  side: Side | null;
  diff: Diff;
  listed: Exchange[];
  selectedId: number | null;
  other: Side | null;
  same?: boolean;
}) {
  const { t } = useT();
  const [menu, setMenu] = useState(false);
  const [typing, setTyping] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!menu) return;
    const close = (e: Event) => {
      if (e instanceof KeyboardEvent ? e.key === 'Escape' : !ref.current?.contains(e.target as Node)) {
        setMenu(false);
        setTyping(false);
      }
    };
    document.addEventListener('pointerdown', close);
    document.addEventListener('keydown', close);
    return () => {
      document.removeEventListener('pointerdown', close);
      document.removeEventListener('keydown', close);
    };
  }, [menu]);

  const picking = diff.state.picking === letter;
  const ex = side?.summary;
  const L = letter.toUpperCase();
  const base = other?.summary;
  const suggestions = base ? diffCandidates(base, listed).filter((c) => c.ex.id !== side?.id) : [];
  const set = (id: number | null) => {
    diff.setSlot(letter, id);
    setMenu(false);
    setTyping(false);
  };

  let cls = `df-slot ${letter}`;
  let body: ReactNode;
  if (picking) {
    cls += ' picking';
    body = (
      <>
        <span className="df-pt df-ui">{t('diff.slot.picking')}</span>
        <span className="df-sp" />
        <span className="kc">Esc</span>
      </>
    );
  } else if (!side) {
    cls += ' empty';
    body = (
      <>
        <span className="df-pt df-ui">{t('diff.slot.empty')}</span>
        <span className="df-sp" />
        <span className="df-tm df-ui">{t('diff.slot.empty-hint')}</span>
      </>
    );
  } else if (side.gone) {
    cls += ' gone';
    body = (
      <>
        <span className="df-id">#{side.id}</span>
        <span className="df-pt">{ex ? `${ex.method} ${ex.path}` : t('diff.slot.unknown')}</span>
        <span className="df-gone">{t('diff.gone', { id: side.id })}</span>
      </>
    );
  } else {
    if (same) cls += ' same';
    body = ex ? (
      <>
        <span className="df-id">#{ex.id}</span>
        {ex.replay_of != null && (
          <span className="df-rp" title={t('diff.slot.replay-of', { id: ex.replay_of })}>
            <Icon name="replay" size={11} />
          </span>
        )}
        <span className={`df-m method-${ex.method}`}>{ex.method}</span>
        <span className="df-pt" title={`${ex.host}${ex.path}`}>
          {ex.path}
        </span>
        <span className={`df-st ${statusClass(ex)}`}>{ex.error ? 'ERR' : ex.status || '…'}</span>
        <span className="df-tm">{new Date(ex.started_at).toLocaleTimeString()}</span>
        {same && <span className="df-same">{t('diff.slot.same-as-a')}</span>}
        {side.fetched && (
          <span className="df-cv" title={t('diff.slot.fetched')}>
            <Icon name="cloud" size={11} />
          </span>
        )}
        {side.loading && <span className="df-spin" title={t('diff.slot.loading')} />}
        <span className="df-sp" />
      </>
    ) : (
      <>
        <span className="df-id">#{side.id}</span>
        <span className="df-spin" />
        <span className="df-sp" />
      </>
    );
  }

  return (
    <div className="df-slot-wrap" ref={ref}>
      <button type="button" className={cls} onClick={() => setMenu((m) => !m)} aria-haspopup="menu" aria-expanded={menu} aria-label={t('diff.slot.label', { slot: L })}>
        <span className="df-L">{L}</span>
        {body}
        <span className="df-cv">
          <Icon name="chevd" size={10} />
        </span>
      </button>
      {menu && (
        <div className="sc-pop sc-menu df-menu" role="menu">
          <div className="sc-mh">{t('diff.slot.label', { slot: L })}</div>
          <button type="button" className="sc-mi" disabled={selectedId == null} onClick={() => selectedId != null && set(selectedId)}>
            <Icon name="cursor" size={12} />
            {selectedId != null ? t('diff.slot.use-selected-id', { id: selectedId }) : t('diff.slot.use-selected')}
          </button>
          {typing ? (
            <form
              className="sc-mi df-type"
              onSubmit={(e) => {
                e.preventDefault();
                const v = Number(new FormData(e.currentTarget).get('id')?.toString().replace('#', ''));
                if (Number.isInteger(v) && v > 0) set(v);
              }}
            >
              #
              <input name="id" autoFocus inputMode="numeric" placeholder={t('diff.slot.id-placeholder')} aria-label={t('diff.slot.id-label')} />
            </form>
          ) : (
            <button type="button" className="sc-mi" onClick={() => setTyping(true)}>
              <Icon name="pencil" size={12} />
              {t('diff.slot.type-id')}
            </button>
          )}
          <button
            type="button"
            className="sc-mi"
            onClick={() => {
              diff.pickSlot(letter);
              setMenu(false);
            }}
          >
            <Icon name="cursor" size={12} />
            {t('diff.slot.pick')}
          </button>
          {suggestions.length > 0 && (
            <>
              <div className="sc-msep" />
              <div className="sc-mh">{t('diff.slot.suggestions')}</div>
              {suggestions.map((c) => (
                <button key={c.ex.id} type="button" className="sc-mi" onClick={() => set(c.ex.id)}>
                  <Icon name={c.kind === 'original' || c.kind === 'replay' ? 'replay' : 'diff'} size={12} />#{c.ex.id} · {c.why}
                </button>
              ))}
            </>
          )}
          {side && (
            <>
              <div className="sc-msep" />
              <button type="button" className="sc-mi" onClick={() => set(null)}>
                <Icon name="x" size={11} />
                {t('diff.slot.clear')}
              </button>
            </>
          )}
        </div>
      )}
    </div>
  );
}

function statusClass(ex: Exchange): string {
  if (ex.error) return 'status-5xx';
  const s = ex.status;
  if (!s) return 'status-none';
  return `status-${Math.floor(s / 100)}xx`;
}

// The best suggestion as a link, or null without one.
function suggestionLink(base: Exchange, listed: Exchange[], onPick: (id: number) => void): ReactNode {
  const c = diffCandidates(base, listed)[0];
  if (!c) return null;
  return (
    <button type="button" className="df-link" onClick={() => onPick(c.ex.id)}>
      #{c.ex.id} · {c.why}
    </button>
  );
}

// "Pick another B." or "Pick another B, or use a suggestion: <link>".
function PickAnother({ letter, suggestion }: { letter: string; suggestion: ReactNode }) {
  const { t } = useT();
  return <>{suggestion ? rich(t('diff.pick-another-or', { slot: letter }), { link: suggestion }) : t('diff.pick-another', { slot: letter })}</>;
}

function Switch({ on, onChange, label }: { on: boolean; onChange: (v: boolean) => void; label: string }) {
  return (
    <button type="button" className={on ? 'sw on df-sw' : 'sw df-sw'} role="switch" aria-checked={on} onClick={() => onChange(!on)}>
      <i />
      {label}
    </button>
  );
}

function Summary({ d }: { d: ExchangeDiff }) {
  const { t } = useT();
  const parts: ReactNode[] = [];
  if (d.summary.requestLine) parts.push(t('diff.summary.request-line'));
  // The count is bold: the plural form is picked by n, {count} filled by rich.
  if (d.summary.headers) parts.push(rich(t('diff.summary.headers', { n: d.summary.headers }), { count: <b>{d.summary.headers}</b> }));
  const bodyLines = [d.reqBody, d.respBody].reduce((n, x) => n + (x.kind === 'text' ? x.diff.added + x.diff.removed : 0), 0);
  const bodyOther = [d.reqBody, d.respBody].some((x) => (x.kind === 'binary' || x.kind === 'too-large') && !x.equal);
  if (bodyLines) parts.push(rich(t('diff.summary.body-lines', { n: bodyLines }), { count: <b>{bodyLines}</b> }));
  else if (bodyOther) parts.push(t('diff.summary.body-differs'));
  if (!parts.length) parts.push(t('diff.summary.none'));
  return (
    <span className="df-sum">
      {parts.map((p, i) => (
        <span key={i}>
          {i > 0 && ' · '}
          {p}
        </span>
      ))}
    </span>
  );
}

// ---------- states ----------

function Center({ icon, title, children, warn }: { icon: 'cursor' | 'tri' | 'clock' | 'check'; title: string; children: ReactNode; warn?: boolean }) {
  return (
    <div className="df-center">
      <span className={warn ? 'df-ci o' : icon === 'check' ? 'df-ci g' : 'df-ci'}>
        <Icon name={icon} size={18} />
      </span>
      <b>{title}</b>
      <span>{children}</span>
    </div>
  );
}

function Identical({ d, ignoreVolatile, onCompareAll }: { d: ExchangeDiff; ignoreVolatile: boolean; onCompareAll: () => void }) {
  const { t } = useT();
  const ignored = [...d.reqHeaders, ...d.respHeaders].filter((h) => h.ignored && h.kind !== 'same');
  return (
    <Center icon="check" title={t('diff.identical.title')}>
      {ignored.length > 0 && ignoreVolatile ? (
        <>
          {t('diff.identical.ignoring', { n: ignored.length, names: ignored.map((h) => h.name).join(', ') })}{' '}
          <button type="button" className="df-link" onClick={onCompareAll}>
            {t('diff.identical.compare-too')}
          </button>
        </>
      ) : (
        t('diff.identical.match')
      )}
    </Center>
  );
}

function Gone({ side, letter, listed, diff, other }: { side: Side; letter: 'A' | 'B'; listed: Exchange[]; diff: Diff; other: Side | null }) {
  const { t } = useT();
  return (
    <Center icon="tri" title={t('diff.gone', { id: side.id })} warn>
      {t('diff.gone-body')}{' '}
      <PickAnother letter={letter} suggestion={other?.summary ? suggestionLink(other.summary, listed, (id) => diff.setSlot(letter === 'A' ? 'a' : 'b', id)) : null} />
    </Center>
  );
}

// ---------- sections ----------

interface Opts {
  layout: 'split' | 'unified';
  hideSame: boolean;
  narrow: boolean;
}

function Sections({ d, a, b, opts }: { d: ExchangeDiff; a: Side; b: Side; opts: Opts }) {
  const { t } = useT();
  const A = a.summary!;
  const B = b.summary!;
  const delta = B.duration_ms - A.duration_ms;
  return (
    <>
      <RequestLine d={d} a={A} b={B} />
      <HeadersSection title={t('diff.sec.req-headers')} rows={d.reqHeaders} a={A.id} b={B.id} opts={opts} />
      <HeadersSection title={t('diff.sec.resp-headers')} rows={d.respHeaders} a={A.id} b={B.id} opts={opts} />
      <BodySection title={t('diff.sec.req-body')} body={d.reqBody} ctype={ctype(A.req_headers)} opts={opts} />
      <BodySection title={t('diff.sec.resp-body')} body={d.respBody} ctype={ctype(A.resp_headers)} opts={opts} />
      <Fold title={t('diff.sec.timing')} initiallyOpen={false} note={t('diff.timing.note', { a: A.duration_ms, b: B.duration_ms })}>
        <div className="df-notice">
          {delta === 0 ? t('diff.timing.same') : t('diff.timing.delta', { delta: `${delta > 0 ? '+' : ''}${delta}` })}
        </div>
      </Fold>
    </>
  );
}

function ctype(h: HeaderPair[] | undefined): string | undefined {
  return h?.find(([k]) => k.toLowerCase() === 'content-type')?.[1].split(';')[0];
}

function Fold({ title, count, note, initiallyOpen, children }: { title: string; count?: number; note?: ReactNode; initiallyOpen: boolean; children: ReactNode }) {
  const [open, setOpen] = useState(initiallyOpen);
  return (
    <section className="df-sec">
      <button type="button" className="df-sh" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <span className={open ? 'df-chev open' : 'df-chev'}>
          <Icon name="chev" size={10} />
        </span>
        {title}
        {count ? <span className="df-cnt">{count}</span> : null}
        {note && <span className="df-same-note">{note}</span>}
      </button>
      {open && children}
    </section>
  );
}

function RequestLine({ d, a, b }: { d: ExchangeDiff; a: Exchange; b: Exchange }) {
  const { t } = useT();
  const pathA = a.path.split('?')[0];
  const pathB = b.path.split('?')[0];
  const rows: { part: string; a: string | null; b: string | null; param?: boolean }[] = [
    { part: t('diff.part.method'), a: a.method, b: b.method },
    { part: t('diff.part.host'), a: a.host, b: b.host },
    { part: t('diff.part.path'), a: pathA, b: pathB },
    ...d.query.map((q) => ({ part: q.name, a: q.a.length ? q.a.join(', ') : null, b: q.b.length ? q.b.join(', ') : null, param: true })),
    { part: t('diff.part.status'), a: a.error ? `ERR ${a.error}` : String(a.status), b: b.error ? `ERR ${b.error}` : String(b.status) },
  ];
  const changed = rows.filter((r) => r.a !== r.b).length;
  if (!changed) {
    return (
      <Fold title={t('diff.sec.request-line')} initiallyOpen={false} note={t('diff.request-line.same', { line: `${a.method} ${a.path} · ${a.status}` })}>
        <HeaderTable rows={rows.map((r) => ({ name: r.part, kind: 'same' as const, a: [r.a ?? ''], b: [r.b ?? ''] }))} a={a.id} b={b.id} nameLabel={t('diff.col.part')} />
      </Fold>
    );
  }
  return (
    <Fold title={t('diff.sec.request-line')} count={changed} initiallyOpen>
      <HeaderTable
        rows={rows.map((r) => ({
          name: r.part,
          kind: r.a === r.b ? 'same' : r.a == null ? 'added' : r.b == null ? 'removed' : 'changed',
          a: r.a == null ? [] : [r.a],
          b: r.b == null ? [] : [r.b],
        }))}
        a={a.id}
        b={b.id}
        nameLabel={t('diff.col.part')}
      />
    </Fold>
  );
}

function HeadersSection({ title, rows, a, b, opts }: { title: string; rows: HeaderDiff[]; a: number; b: number; opts: Opts }) {
  const { t } = useT();
  const [showIgnored, setShowIgnored] = useState(false);
  const [showSame, setShowSame] = useState(!opts.hideSame);
  useEffect(() => setShowSame(!opts.hideSame), [opts.hideSame]);
  const changed = rows.filter((r) => r.kind !== 'same' && !r.ignored);
  const ignored = rows.filter((r) => r.ignored && r.kind !== 'same');
  const same = rows.filter((r) => r.kind === 'same');
  if (!changed.length) {
    return (
      <Fold title={title} initiallyOpen={false} note={
          rows.length
            ? ignored.length
              ? t('diff.headers.same-ignored', { same: same.length, n: ignored.length })
              : t('diff.headers.same', { n: same.length })
            : t('diff.headers.none')
        }
      >
        {rows.length > 0 && <HeaderTable rows={rows} a={a} b={b} narrow={opts.narrow} />}
      </Fold>
    );
  }
  const shown = [...changed, ...(showIgnored ? ignored : []), ...(showSame ? same : [])];
  const fold = (
    <>
      {ignored.length > 0 && !showIgnored && (
        <FoldRow
          label={t('diff.headers.volatile-ignored', { n: ignored.length })}
          names={t('diff.headers.differ', { names: ignored.map((h) => (h.a.length > 1 || h.b.length > 1 ? `${h.name} (×${Math.max(h.a.length, h.b.length)})` : h.name)).join(', ') })}
          onShow={() => setShowIgnored(true)}
          narrow={opts.narrow}
        />
      )}
      {same.length > 0 && !showSame && <FoldRow label={t('diff.headers.unchanged', { n: same.length })} names={same.map((h) => h.name).join(', ')} onShow={() => setShowSame(true)} narrow={opts.narrow} />}
    </>
  );
  return (
    <Fold title={title} count={changed.length} initiallyOpen>
      <HeaderTable rows={shown} a={a} b={b} narrow={opts.narrow} extra={fold} />
    </Fold>
  );
}

function FoldRow({ label, names, onShow, narrow }: { label: string; names: string; onShow: () => void; narrow?: boolean }) {
  const { t } = useT();
  if (narrow) {
    return (
      <div className="df-hfold">
        {label} ·{' '}
        <button type="button" className="df-link" onClick={onShow}>
          {t('diff.show')}
        </button>
      </div>
    );
  }
  return (
    <tr className="df-fold">
      <td />
      <td>{label}</td>
      <td>{names}</td>
      <td>
        <button type="button" className="df-link" onClick={onShow}>
          {t('diff.show')}
        </button>
      </td>
    </tr>
  );
}

const MARK: Record<string, string> = { same: '', changed: '~', added: '+', removed: '−' };

function HeaderTable({ rows, a, b, nameLabel, narrow, extra }: { rows: HeaderDiff[]; a: number; b: number; nameLabel?: string; narrow?: boolean; extra?: ReactNode }) {
  const { t } = useT();
  if (narrow) {
    return (
      <div className="df-hlist">
        {rows.map((r, i) => (
          <div key={i} className="df-hitem">
            <div className="df-hname">{r.name}</div>
            {r.kind === 'same' ? (
              <div className="df-hl">{r.a.join(', ')}</div>
            ) : (
              <>
                {r.a.length > 0 && <div className="df-hl dl">− {r.a.join(', ')}</div>}
                {r.b.length > 0 && <div className="df-hl ad">+ {r.b.join(', ')}</div>}
              </>
            )}
          </div>
        ))}
        {extra}
      </div>
    );
  }
  return (
    <table className="df-hdt">
      <colgroup>
        <col style={{ width: '4%' }} />
        <col style={{ width: '22%' }} />
        <col style={{ width: '37%' }} />
        <col style={{ width: '37%' }} />
      </colgroup>
      <thead>
        <tr>
          <th />
          <th>{nameLabel ?? t('diff.col.name')}</th>
          <th>
            <span className="df-abt A">A</span> #{a}
          </th>
          <th>
            <span className="df-abt B">B</span> #{b}
          </th>
        </tr>
      </thead>
      <tbody>
        {rows.map((r, i) => {
          const va = r.a.join(', ');
          const vb = r.b.join(', ');
          const w = r.kind === 'changed' ? wordSegments(va, vb) : null;
          const mk = r.kind === 'added' ? 'mk ad' : r.kind === 'removed' ? 'mk dl' : 'mk';
          return (
            <tr key={i} className={r.ignored ? 'ign' : undefined}>
              <td className={mk}>{MARK[r.kind]}</td>
              <td className="nm" title={r.name}>
                {r.name}
              </td>
              <td className={r.kind === 'changed' || r.kind === 'removed' ? 'dl' : r.kind === 'added' ? 'nil' : undefined} title={va}>
                {r.kind === 'added' ? t('diff.absent') : w ? <Words segs={w.a} /> : va}
              </td>
              <td className={r.kind === 'changed' || r.kind === 'added' ? 'ad' : r.kind === 'removed' ? 'nil' : undefined} title={vb}>
                {r.kind === 'removed' ? t('diff.absent') : w ? <Words segs={w.b} /> : vb}
              </td>
            </tr>
          );
        })}
        {extra}
      </tbody>
    </table>
  );
}

function Words({ segs }: { segs: Segment[] }) {
  return (
    <>
      {segs.map((s, i) =>
        s.op === 'same' ? (
          <span key={i}>{s.text}</span>
        ) : (
          <span key={i} className={s.op === 'del' ? 'df-wd' : 'df-wa'}>
            {s.text}
          </span>
        ),
      )}
    </>
  );
}

function fmtSize(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MiB`;
}

function BodySection({ title, body, ctype, opts }: { title: string; body: BodyDiff; ctype?: string; opts: Opts }) {
  const { t } = useT();
  const [expanded, setExpanded] = useState<Set<number>>(() => new Set());
  if (body.kind === 'empty') return <Fold title={title} initiallyOpen={false} note={t('diff.body.both-empty')}>{null}</Fold>;
  if (body.kind === 'unavailable') {
    return (
      <Fold title={title} initiallyOpen note={t('diff.body.loading')}>
        <div className="df-skel-box">
          <div className="df-skel" style={{ width: '30%' }} />
          <div className="df-skel" style={{ width: '60%' }} />
          <div className="df-skel" style={{ width: '45%' }} />
        </div>
      </Fold>
    );
  }
  const trunc = body.truncatedA || body.truncatedB;
  const truncNote = trunc && (
    <div className="tb-warnband df-mb6">
      <Icon name="tri" size={12} />
      <span>
        {rich(t('diff.body.truncated'), {
          title: <b>{t('diff.body.truncated-title', { side: body.truncatedA && body.truncatedB ? t('diff.body.a-and-b') : body.truncatedA ? 'A' : 'B' })}</b>,
        })}
      </span>
    </div>
  );
  if (body.kind === 'binary' || body.kind === 'too-large') {
    const what =
      body.kind === 'too-large' ? (
        <>
          {rich(t('diff.body.too-large', { a: fmtSize(body.sizeA), b: fmtSize(body.sizeB) }), { title: <b>{t('diff.body.too-large-title')}</b> })}{' '}
          <b className={body.equal ? 'df-g' : 'df-o'}>{body.equal ? t('diff.body.identical') : t('diff.body.different')}</b>
        </>
      ) : (
        <>
          <b>{t('diff.body.binary')}</b>{' '}
          {body.equal
            ? t('diff.body.binary-identical', { size: fmtSize(body.sizeA) })
            : body.sizeA === body.sizeB
              ? t('diff.body.binary-same-size', { size: fmtSize(body.sizeA) })
              : t('diff.body.binary-sizes', { a: fmtSize(body.sizeA), b: fmtSize(body.sizeB) })}
        </>
      );
    return (
      <Fold title={title} initiallyOpen note={ctype}>
        {truncNote}
        <div className="df-notice">
          <Icon name="info" size={12} />
          <span>{what}</span>
        </div>
      </Fold>
    );
  }
  const n = body.diff.added + body.diff.removed;
  const desc = `${body.json ? t('diff.body.json-pretty') : ctype ?? t('diff.body.text')} · ${body.sizeA === body.sizeB ? fmtSize(body.sizeA) : `${fmtSize(body.sizeA)} → ${fmtSize(body.sizeB)}`}`;
  if (!n) {
    return (
      <Fold title={title} initiallyOpen={false} note={body.equal ? t('diff.body.identical-note', { size: fmtSize(body.sizeA) }) : t('diff.body.same-after-format', { desc })}>
        {null}
      </Fold>
    );
  }
  const items = opts.hideSame ? foldLines(body.diff.lines, expanded) : body.diff.lines.map((line): Item => ({ kind: 'line', line }));
  const expand = (id: number) => setExpanded((s) => new Set(s).add(id));
  return (
    <Fold title={title} count={n} initiallyOpen note={desc}>
      {truncNote}
      {!body.diff.aligned && <div className="df-notice df-mb6">{t('diff.body.unaligned')}</div>}
      {opts.layout === 'split' && !opts.narrow ? <SplitLines items={items} json={body.json} onExpand={expand} /> : <UnifiedLines items={items} json={body.json} onExpand={expand} />}
    </Fold>
  );
}

function Text({ text, json, segs }: { text: string; json: boolean; segs?: Segment[] }) {
  return (
    <>
      {lineRuns(text, json, segs).map((r, i) => (
        <span key={i} className={[r.tone ? `df-t${r.tone}` : '', r.hl === 'del' ? 'df-wd' : r.hl === 'add' ? 'df-wa' : ''].join(' ').trim() || undefined}>
          {r.text}
        </span>
      ))}
    </>
  );
}

function FoldLine({ item, onExpand }: { item: Extract<Item, { kind: 'fold' }>; onExpand: (id: number) => void }) {
  const { t } = useT();
  return (
    <button type="button" className="df-fold2" onClick={() => onExpand(item.id)}>
      <Icon name="chev" size={10} />
      <span className="df-a">{t('diff.fold.lines', { n: item.count })}</span>
      <span>
        · {item.from}–{item.to}
      </span>
    </button>
  );
}

function SplitLines({ items, json, onExpand }: { items: Item[]; json: boolean; onExpand: (id: number) => void }) {
  const rows = splitRows(items);
  return (
    <div className="df-ln">
      {rows.map((r, i) => {
        if (r.kind === 'fold') return <FoldLine key={`f${r.id}`} item={r} onExpand={onExpand} />;
        const { a, b } = r.row;
        const ca = a ? (a.op === 'del' ? 'dl' : '') : 'pd';
        const cb = b ? (b.op === 'add' ? 'ad' : '') : 'pd';
        return (
          <div key={i} className="df-lr2">
            <span className={`nb ${ca}`}>{a?.a ?? ''}</span>
            <span className={`mk ${ca}`}>{a?.op === 'del' ? '−' : ''}</span>
            <span className={`tx ${ca}`}>{a && <Text text={a.text} json={json} segs={a.segments} />}</span>
            <span className={`nb sep ${cb}`}>{b?.b ?? ''}</span>
            <span className={`mk ${cb}`}>{b?.op === 'add' ? '+' : ''}</span>
            <span className={`tx ${cb}`}>{b && <Text text={b.text} json={json} segs={b.segments} />}</span>
          </div>
        );
      })}
    </div>
  );
}

function UnifiedLines({ items, json, onExpand }: { items: Item[]; json: boolean; onExpand: (id: number) => void }) {
  return (
    <div className="df-ln">
      {items.map((it, i) => {
        if (it.kind === 'fold') return <FoldLine key={`f${it.id}`} item={it} onExpand={onExpand} />;
        const l = it.line;
        const c = l.op === 'del' ? 'df-lu dl' : l.op === 'add' ? 'df-lu ad' : 'df-lu';
        return (
          <div key={i} className={c}>
            <span className="nb">{l.a ?? ''}</span>
            <span className="nb">{l.b ?? ''}</span>
            <span className="mk">{l.op === 'del' ? '−' : l.op === 'add' ? '+' : ''}</span>
            <span className="tx">
              <Text text={l.text} json={json} segs={l.segments} />
            </span>
          </div>
        );
      })}
    </div>
  );
}
