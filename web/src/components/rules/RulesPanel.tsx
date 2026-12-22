import { useCallback, useEffect, useMemo, useState } from 'react';
import type { Exchange } from '../../types';
import {
  PROFILES,
  RulesError,
  actionFields,
  describeAction,
  getRewrites,
  putRewrites,
  setProfile,
  throttleProfiles,
  type ActionType,
  type RewriteRule,
  type RewriteSet,
  type RuleAction,
  type RulePhase,
} from './rulesApi';
import { PinButton } from '../shortcuts/PinButton';
import { escapeCloses, mayDiscard } from '../modalKeys';
import { useT, type Key } from '../../i18n';
import './rules.css';

interface Props {
  open: boolean;
  onClose: () => void;
  selected?: Exchange; // offered as a template for a new rule
}

const ACTION_TYPES: { type: ActionType; label: Key }[] = [
  { type: 'set-header', label: 'rules.action.set-header' },
  { type: 'remove-header', label: 'rules.action.remove-header' },
  { type: 'rewrite-url', label: 'rules.action.rewrite-url' },
  { type: 'delay', label: 'rules.action.delay' },
  { type: 'bandwidth', label: 'rules.action.bandwidth' },
  { type: 'return-status', label: 'rules.action.return-status' },
  { type: 'mock-body', label: 'rules.action.mock-body' },
];

function newAction(type: ActionType): RuleAction {
  switch (type) {
    case 'set-header':
      return { type, phase: 'request', name: '', value: '' };
    case 'remove-header':
      return { type, phase: 'request', name: '' };
    case 'rewrite-url':
      return { type, url: '' };
    case 'delay':
      return { type, phase: 'request', ms: 500 };
    case 'bandwidth':
      return { type, phase: 'response', kbps: 256 };
    case 'return-status':
      return { type, status: 503 };
    case 'mock-body':
      return { type, body: '', content_type: 'application/json' };
  }
}

function hostname(hostport: string): string {
  try {
    return new URL(`http://${hostport}`).hostname.replace(/^\[|\]$/g, '');
  } catch {
    return hostport;
  }
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
const errText = (e: unknown) => (e instanceof Error ? e.message : String(e));

// The "Rules" panel (A3): throttle profiles as quick toggles, and a table
// editor for every rewrite rule. Toggles save at once; table edits are a
// draft until Save. Saving replaces the whole list (PUT /api/rewrites) with
// the version it was read at, so a concurrent change is reported, not lost.
export function RulesPanel({ open, onClose, selected }: Props) {
  const { t } = useT();
  const [saved, setSaved] = useState<RewriteSet | null>(null);
  const [draft, setDraft] = useState<RewriteRule[]>([]);
  const [expanded, setExpanded] = useState<number | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [conflict, setConflict] = useState(false);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      const s = await getRewrites();
      setSaved(s);
      setDraft(s.rules);
      setExpanded(null);
      setError(null);
      setConflict(false);
    } catch (e) {
      setError(errText(e));
    }
  }, []);

  useEffect(() => {
    if (open) void load();
  }, [open, load]);

  const dirty = saved !== null && !same(draft, saved.rules);

  // Esc blurs a field first and asks before dropping unsaved table edits.
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => escapeCloses(e, dirty) && onClose();
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose, dirty]);

  // put saves rules; on success the server's copy (ids assigned, phases
  // defaulted) becomes the saved state. keepDraft carries unsaved edits on.
  async function put(rules: RewriteRule[], nextDraft?: (s: RewriteSet) => RewriteRule[]) {
    if (!saved) return;
    setBusy(true);
    try {
      const s = await putRewrites(rules, saved.version);
      setSaved(s);
      setDraft(nextDraft ? nextDraft(s) : s.rules);
      setError(null);
      setConflict(false);
    } catch (e) {
      setError(errText(e));
      setConflict(e instanceof RulesError && e.status === 409);
    } finally {
      setBusy(false);
    }
  }

  // toggle flips one saved rule right away. Unsaved edits stay in the draft.
  function toggle(id: string | undefined, index: number, on: boolean) {
    if (!saved) return;
    const inSaved = id !== undefined && saved.rules.some((r) => r.id === id);
    const flip = (rules: RewriteRule[]) => rules.map((r) => (r.id === id ? { ...r, enabled: on } : r));
    if (!inSaved) {
      setDraft((d) => d.map((r, i) => (i === index ? { ...r, enabled: on } : r)));
      return;
    }
    const wasDirty = dirty;
    void put(flip(saved.rules), (s) => (wasDirty ? flip(draft) : s.rules));
  }

  // Throttle profiles: the built-in presets plus any rule that only
  // delays / throttles. Turning a preset on turns the other presets off.
  const profiles = useMemo(() => throttleProfiles(saved?.rules ?? []), [saved]);

  function toggleProfile(id: string, on: boolean) {
    if (!saved) return;
    const rules = setProfile(saved.rules, id, on);
    const wasDirty = dirty;
    // Carry the same change into unsaved edits.
    void put(rules, (s) => {
      if (!wasDirty) return s.rules;
      const byId = new Map(s.rules.map((r) => [r.id, r]));
      const kept = draft.map((r) => {
        const sr = r.id ? byId.get(r.id) : undefined;
        return sr && (r.id === id || PROFILES.some((p) => p.id === r.id)) ? { ...r, enabled: sr.enabled } : r;
      });
      const added = s.rules.filter((r) => r.id === id && !draft.some((d) => d.id === id));
      return [...kept, ...added];
    });
  }

  const update = (i: number, r: RewriteRule) => setDraft((d) => d.map((x, j) => (j === i ? r : x)));
  const remove = (i: number) => {
    setDraft((d) => d.filter((_, j) => j !== i));
    setExpanded(null);
  };
  const move = (i: number, by: number) => {
    const j = i + by;
    if (j < 0 || j >= draft.length) return;
    setDraft((d) => {
      const c = [...d];
      [c[i], c[j]] = [c[j], c[i]];
      return c;
    });
    setExpanded((e) => (e === i ? j : e === j ? i : e));
  };
  const add = (r: RewriteRule) => {
    setDraft((d) => [...d, r]);
    setExpanded(draft.length);
  };

  if (!open) return null;

  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && !dirty && onClose()}>
      <div className="modal rules-modal" role="dialog" aria-modal="true" aria-label={t('rules.title')}>
        <div className="rules-head">
          <h2 className="modal-title">{t('rules.title')}</h2>
          <span className="dim rules-source" title={saved?.path}>
            {saved?.path
              ? t('rules.source.file', { path: saved.path })
              : t('rules.source.memory', { flag: '--rewrites <file>' })}
          </span>
          <span className="spacer" />
          <button className="icon-btn" onClick={() => mayDiscard(dirty) && onClose()} title={t('rules.close')} aria-label={t('rules.close')}>
            ×
          </button>
        </div>

        <section className="rules-section">
          <h3>{t('rules.profiles.title')}</h3>
          <div className="rules-profiles">
            {profiles.map((p) => (
              <label key={p.id} className={`rules-profile pin-host ${p.on ? 'on' : ''}`} title={p.hint}>
                <input
                  type="checkbox"
                  checked={p.on}
                  disabled={busy || !saved}
                  onChange={(e) => toggleProfile(p.id, e.target.checked)}
                />
                <span className="rules-profile-name">{p.name}</span>
                <span className="dim rules-profile-hint">{p.hint}</span>
                <PinButton action={{ type: 'toggle-throttle', profile: p.id }} />
              </label>
            ))}
          </div>
          <p className="dim rules-note">{t('rules.profiles.note')}</p>
        </section>

        <section className="rules-section">
          <h3>{t('rules.list.title')}</h3>
          {draft.length === 0 ? (
            <div className="dim rules-empty">{t('rules.list.empty')}</div>
          ) : (
            <table className="rules-table">
              <thead>
                <tr>
                  <th className="rules-col-on">{t('rules.table.on')}</th>
                  <th>{t('rules.table.name')}</th>
                  <th>{t('rules.table.method')}</th>
                  <th>{t('rules.table.host')}</th>
                  <th>{t('rules.table.path')}</th>
                  <th>{t('rules.table.headers')}</th>
                  <th>{t('rules.table.actions')}</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {draft.map((r, i) => (
                  <RuleRow
                    key={i}
                    rule={r}
                    index={i}
                    count={draft.length}
                    expanded={expanded === i}
                    busy={busy}
                    onToggle={(on) => toggle(r.id, i, on)}
                    onExpand={() => setExpanded(expanded === i ? null : i)}
                    onChange={(nr) => update(i, nr)}
                    onMove={(by) => move(i, by)}
                    onRemove={() => remove(i)}
                  />
                ))}
              </tbody>
            </table>
          )}
          <div className="rules-add">
            <button
              className="btn btn-small"
              onClick={() =>
                add({
                  enabled: true,
                  match: {},
                  actions: [{ type: 'set-header', phase: 'request', name: '', value: '' }],
                })
              }
            >
              {t('rules.add')}
            </button>
            {selected && (
              <button
                className="btn btn-small"
                title={t('rules.add-from-selected-title')}
                onClick={() =>
                  add({
                    enabled: true,
                    match: {
                      method: selected.method,
                      host: hostname(selected.host),
                      path: selected.path.split('?')[0],
                    },
                    actions: [{ type: 'return-status', status: 503 }],
                  })
                }
              >
                {t('rules.add-from-selected')}
              </button>
            )}
          </div>
        </section>

        {error && (
          <div className="error-box rules-error">
            {error}
            {conflict && (
              <button className="btn btn-small" onClick={() => void load()}>
                {t('rules.reload')}
              </button>
            )}
          </div>
        )}

        <div className="rules-foot">
          <span className="dim">{dirty ? t('rules.unsaved') : saved ? t('rules.version', { version: saved.version }) : ''}</span>
          <span className="spacer" />
          <button
            className="btn btn-small"
            disabled={!dirty || busy}
            onClick={() => {
              if (!saved) return;
              setDraft(saved.rules);
              setError(null);
              setConflict(false);
            }}
          >
            {t('rules.discard')}
          </button>
          <button
            className="btn btn-small btn-primary"
            disabled={!dirty || busy}
            onClick={() => void put(draft)}
          >
            {t('rules.save')}
          </button>
        </div>
      </div>
    </div>
  );
}

interface RowProps {
  rule: RewriteRule;
  index: number;
  count: number;
  expanded: boolean;
  busy: boolean;
  onToggle: (on: boolean) => void;
  onExpand: () => void;
  onChange: (r: RewriteRule) => void;
  onMove: (by: number) => void;
  onRemove: () => void;
}

function RuleRow({
  rule,
  index,
  count,
  expanded,
  busy,
  onToggle,
  onExpand,
  onChange,
  onMove,
  onRemove,
}: RowProps) {
  const { t } = useT();
  const m = rule.match;
  const setMatch = (patch: Partial<RewriteRule['match']>) => onChange({ ...rule, match: { ...m, ...patch } });
  return (
    <>
      <tr className={`rules-row ${rule.enabled ? '' : 'disabled'} ${expanded ? 'expanded' : ''}`}>
        <td className="rules-col-on">
          <input
            type="checkbox"
            checked={rule.enabled}
            disabled={busy}
            onChange={(e) => onToggle(e.target.checked)}
            title={rule.enabled ? t('rules.row.disable') : t('rules.row.enable')}
            aria-label={t('rules.row.enabled-aria')}
          />
        </td>
        <td>
          <input
            className="rules-cell"
            value={rule.name ?? ''}
            placeholder={rule.id ?? t('rules.row.name-placeholder')}
            onChange={(e) => onChange({ ...rule, name: e.target.value })}
          />
        </td>
        <td>
          <input
            className="rules-cell rules-method"
            value={m.method ?? ''}
            placeholder={t('rules.row.method-placeholder')}
            onChange={(e) => setMatch({ method: e.target.value.toUpperCase() })}
            spellCheck={false}
          />
        </td>
        <td>
          <input
            className="rules-cell mono"
            value={m.host ?? ''}
            placeholder="*"
            onChange={(e) => setMatch({ host: e.target.value })}
            spellCheck={false}
          />
        </td>
        <td>
          <input
            className="rules-cell mono"
            value={m.path ?? ''}
            placeholder="/*"
            onChange={(e) => setMatch({ path: e.target.value })}
            spellCheck={false}
          />
        </td>
        <td className="dim mono rules-summary" onClick={onExpand}>
          {(m.headers ?? []).map((h) => (h.value ? `${h.name}: ${h.value}` : h.name)).join(', ') || '—'}
        </td>
        <td className="rules-summary" onClick={onExpand} title={t('rules.row.edit-actions')}>
          {rule.actions.map((a, i) => (
            <span key={i} className={`rules-chip rules-chip-${a.type}`}>
              {describeAction(a)}
            </span>
          ))}
        </td>
        <td className="rules-row-btns">
          <button
            className="icon-btn"
            title={expanded ? t('rules.row.collapse') : t('rules.row.expand')}
            aria-label={expanded ? t('rules.row.collapse') : t('rules.row.expand')}
            onClick={onExpand}
          >
            {expanded ? '▾' : '✎'}
          </button>
          <button className="icon-btn" title={t('rules.row.move-up')} aria-label={t('rules.row.move-up')} disabled={index === 0} onClick={() => onMove(-1)}>
            ↑
          </button>
          <button
            className="icon-btn"
            title={t('rules.row.move-down')}
            aria-label={t('rules.row.move-down')}
            disabled={index === count - 1}
            onClick={() => onMove(1)}
          >
            ↓
          </button>
          <button className="icon-btn" title={t('rules.row.delete')} aria-label={t('rules.row.delete-aria')} onClick={onRemove}>
            ×
          </button>
        </td>
      </tr>
      {expanded && (
        <tr className="rules-detail">
          <td colSpan={8}>
            <RuleDetail rule={rule} onChange={onChange} />
          </td>
        </tr>
      )}
    </>
  );
}

function RuleDetail({ rule, onChange }: { rule: RewriteRule; onChange: (r: RewriteRule) => void }) {
  const { t } = useT();
  const headers = rule.match.headers ?? [];
  const setHeaders = (h: typeof headers) => onChange({ ...rule, match: { ...rule.match, headers: h } });
  const setAction = (i: number, a: RuleAction) =>
    onChange({ ...rule, actions: rule.actions.map((x, j) => (j === i ? a : x)) });
  return (
    <div className="rules-editor">
      <div className="rules-editor-col">
        <h4>{t('rules.detail.match-headers')}</h4>
        <p className="dim rules-note">{t('rules.detail.match-note')}</p>
        {headers.map((h, i) => (
          <div key={i} className="rules-line">
            <input
              placeholder={t('rules.detail.header-name')}
              value={h.name}
              onChange={(e) =>
                setHeaders(headers.map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))
              }
              spellCheck={false}
            />
            <input
              placeholder={t('rules.detail.value-glob')}
              value={h.value ?? ''}
              onChange={(e) =>
                setHeaders(headers.map((x, j) => (j === i ? { ...x, value: e.target.value } : x)))
              }
              spellCheck={false}
            />
            <button
              className="icon-btn"
              title={t('rules.detail.remove')}
              aria-label={t('rules.detail.remove-header')}
              onClick={() => setHeaders(headers.filter((_, j) => j !== i))}
            >
              ×
            </button>
          </div>
        ))}
        <button className="btn btn-small" onClick={() => setHeaders([...headers, { name: '', value: '' }])}>
          {t('rules.detail.add-header')}
        </button>
        {rule.id && <p className="dim rules-note">{t('rules.detail.id', { id: rule.id })}</p>}
      </div>
      <div className="rules-editor-col rules-editor-actions">
        <h4>{t('rules.detail.actions')}</h4>
        {rule.actions.map((a, i) => (
          <ActionEditor
            key={i}
            action={a}
            onChange={(na) => setAction(i, na)}
            onRemove={
              rule.actions.length > 1
                ? () => onChange({ ...rule, actions: rule.actions.filter((_, j) => j !== i) })
                : undefined
            }
          />
        ))}
        <button
          className="btn btn-small"
          onClick={() => onChange({ ...rule, actions: [...rule.actions, newAction('set-header')] })}
        >
          {t('rules.detail.add-action')}
        </button>
      </div>
    </div>
  );
}

function ActionEditor({
  action: a,
  onChange,
  onRemove,
}: {
  action: RuleAction;
  onChange: (a: RuleAction) => void;
  onRemove?: () => void;
}) {
  const { t } = useT();
  const fields = actionFields(a.type);
  const set = (patch: Partial<RuleAction>) => onChange({ ...a, ...patch });
  const num = (v: string) => (v === '' ? 0 : Number(v.replace(/[^\d]/g, '')));
  return (
    <div className="rules-line rules-action">
      <select
        value={a.type}
        onChange={(e) => onChange(newAction(e.target.value as ActionType))}
        aria-label={t('rules.editor.action')}
      >
        {ACTION_TYPES.map((at) => (
          <option key={at.type} value={at.type}>
            {t(at.label)}
          </option>
        ))}
      </select>
      {fields.includes('phase') && (
        <select
          value={a.phase ?? (a.type === 'bandwidth' ? 'response' : 'request')}
          onChange={(e) => set({ phase: e.target.value as RulePhase })}
          aria-label={t('rules.editor.phase')}
        >
          <option value="request">
            {a.type === 'bandwidth' ? t('rules.editor.phase-upload') : t('rules.editor.phase-request')}
          </option>
          <option value="response">
            {a.type === 'bandwidth' ? t('rules.editor.phase-download') : t('rules.editor.phase-response')}
          </option>
        </select>
      )}
      {(a.type === 'set-header' || a.type === 'remove-header') && (
        <input
          placeholder={t('rules.editor.header')}
          value={a.name ?? ''}
          onChange={(e) => set({ name: e.target.value })}
          spellCheck={false}
        />
      )}
      {a.type === 'set-header' && (
        <input
          placeholder={t('rules.editor.value')}
          value={a.value ?? ''}
          onChange={(e) => set({ value: e.target.value })}
          spellCheck={false}
        />
      )}
      {a.type === 'rewrite-url' && (
        <>
          <input
            className="rules-wide"
            placeholder={t('rules.editor.url-placeholder', { url: 'http://127.0.0.1:3000' })}
            value={a.url ?? ''}
            onChange={(e) => set({ url: e.target.value })}
            spellCheck={false}
          />
          {!a.url && (
            <>
              <input
                placeholder={t('rules.editor.from')}
                value={a.from ?? ''}
                onChange={(e) => set({ from: e.target.value })}
                spellCheck={false}
              />
              <input
                placeholder={t('rules.editor.to')}
                value={a.to ?? ''}
                onChange={(e) => set({ to: e.target.value })}
                spellCheck={false}
              />
            </>
          )}
        </>
      )}
      {a.type === 'delay' && (
        <label className="rules-unit">
          <input inputMode="numeric" value={a.ms || ''} onChange={(e) => set({ ms: num(e.target.value) })} />
          ms
        </label>
      )}
      {a.type === 'bandwidth' && (
        <label className="rules-unit">
          <input
            inputMode="numeric"
            value={a.kbps || ''}
            onChange={(e) => set({ kbps: num(e.target.value) })}
          />
          kbps
        </label>
      )}
      {a.type === 'return-status' && (
        <input
          className="rules-status"
          aria-label={t('rules.editor.status')}
          inputMode="numeric"
          value={a.status || ''}
          onChange={(e) => set({ status: num(e.target.value) })}
        />
      )}
      {a.type === 'mock-body' && (
        <>
          <input
            placeholder="Content-Type"
            value={a.content_type ?? ''}
            onChange={(e) => set({ content_type: e.target.value })}
            spellCheck={false}
          />
          <textarea
            className="rules-body mono"
            placeholder={t('rules.editor.body')}
            value={a.body ?? ''}
            onChange={(e) => set({ body: e.target.value })}
            spellCheck={false}
          />
        </>
      )}
      <span className="spacer" />
      {onRemove && (
        <button className="icon-btn" title={t('rules.editor.remove-action')} aria-label={t('rules.editor.remove-action')} onClick={onRemove}>
          ×
        </button>
      )}
    </div>
  );
}
