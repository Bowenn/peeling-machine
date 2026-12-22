// The shortcut editor (B4): a 380 px popover under the rail's "+" (or the
// button being edited). Action tiles, a target picker filled from live data,
// a label that follows the target until typed in, and a key capture field
// judged on key-up: free, used by another button (Reassign moves it), or
// refused. Esc cancels, ⌘/Ctrl+Enter saves.
import { useEffect, useMemo, useRef, useState } from 'react';
import { rich, useT, type Key } from '../../i18n';
import { Icon } from '../../views/icons';
import { PROFILES } from '../rules/rulesApi';
import { GLYPH, Popover } from './ShortcutRail';
import { checkCombo, comboFromEvent, comboParts, formatCombo, isMac, type Combo, type ComboProblem } from './keys';
import { ACTIONS, defaultLabel, describeBreakpoint, newId, type ActionType, type Shortcut, type ShortcutAction } from './shortcuts';
import type { Shortcuts } from './useShortcuts';

const TILE: Record<ActionType, Key> = {
  'replay-selected': 'shortcuts.editor.tile.replay-selected',
  'apply-filter': 'shortcuts.editor.tile.apply-filter',
  'toggle-throttle': 'shortcuts.editor.tile.toggle-throttle',
  'toggle-breakpoint': 'shortcuts.editor.tile.toggle-breakpoint',
  clear: 'shortcuts.editor.tile.clear',
};

// The action tiles' tooltips (ACTIONS' hints, which stay English there).
const HINT: Record<ActionType, Key> = {
  'replay-selected': 'shortcuts.action.replay-selected.hint',
  'apply-filter': 'shortcuts.action.apply-filter.hint',
  'toggle-throttle': 'shortcuts.action.toggle-throttle.hint',
  'toggle-breakpoint': 'shortcuts.action.toggle-breakpoint.hint',
  clear: 'shortcuts.action.clear.hint',
};

const TARGET_LABEL: Partial<Record<ActionType, Key>> = {
  'apply-filter': 'shortcuts.editor.target.apply-filter',
  'toggle-throttle': 'shortcuts.editor.target.toggle-throttle',
  'toggle-breakpoint': 'shortcuts.editor.target.toggle-breakpoint',
};

function targetKey(a: ShortcutAction | null): string {
  if (!a) return '';
  if (a.type === 'apply-filter') return a.name;
  if (a.type === 'toggle-throttle') return a.profile;
  if (a.type === 'toggle-breakpoint') return String(a.ruleId);
  return '';
}

function withTarget(type: ActionType, key: string): ShortcutAction | null {
  switch (type) {
    case 'replay-selected':
    case 'clear':
      return { type };
    case 'apply-filter':
      return key ? { type, name: key } : null;
    case 'toggle-throttle':
      return key ? { type, profile: key } : null;
    case 'toggle-breakpoint':
      return key ? { type, ruleId: Number(key) } : null;
  }
}

export function ShortcutEditor({ sc }: { sc: Shortcuts }) {
  const { t } = useT();
  const ed = sc.editor!;
  const existing = ed.mode === 'edit' ? sc.config.shortcuts.find((s) => s.id === ed.id) : undefined;
  const preset = ed.mode === 'new' ? ed.preset : undefined;
  const mac = isMac();
  const [type, setType] = useState<ActionType | null>(existing?.action.type ?? preset?.action?.type ?? null);
  const [target, setTarget] = useState(targetKey(existing?.action ?? preset?.action ?? null));
  const [label, setLabel] = useState(existing?.label ?? '');
  const [labelTouched, setLabelTouched] = useState(!!existing);
  const [key, setKey] = useState<Combo | undefined>(existing?.key ?? preset?.key);
  const [listening, setListening] = useState(false);
  const [pending, setPending] = useState<Combo | null>(null); // held down, judged on key-up
  const id = useMemo(() => existing?.id ?? newId(), [existing]);

  const ctx = sc.ctx;
  const action = type ? withTarget(type, target) : null;
  const options = useMemo(() => targetOptions(type, ctx), [type, ctx]);
  const broken = !!type && TARGET_LABEL[type] && !!target && !options.some((o) => o.value === target);
  const auto = action && !broken ? defaultLabel(action, ctx) : '';
  const shownLabel = labelTouched ? label : auto;
  const problem: ComboProblem | null = key ? checkCombo(key, sc.config.shortcuts, id, mac) : null;
  const refused = !!problem && problem.kind !== 'duplicate';
  const canSave = !!action && !broken && !refused && !!(shownLabel.trim() || auto);

  const save = () => {
    if (!canSave || !action) return;
    const s: Shortcut = { id, label: shownLabel.trim() || auto, action, ...(key ? { key } : {}) };
    sc.save(s);
    sc.closeEditor();
  };

  // ⌘/Ctrl+Enter saves (Esc is the popover's).
  const saveRef = useRef(save);
  saveRef.current = save;
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        saveRef.current();
      }
    };
    document.addEventListener('keydown', on);
    return () => document.removeEventListener('keydown', on);
  }, []);

  const suggestion = useMemo(() => suggestKey(shownLabel, sc.config.shortcuts, id, mac), [shownLabel, sc.config.shortcuts, id, mac]);
  const title = existing ? (broken ? t('shortcuts.editor.title.fix') : t('shortcuts.editor.title.edit')) : t('shortcuts.editor.title.new');
  const dupLabel = problem?.kind === 'duplicate' ? (sc.config.shortcuts.find((s) => s.id === problem.shortcutId)?.label ?? '') : '';

  return (
    <Popover anchor={ed.anchor ?? document.querySelector('.sc-rail')?.getBoundingClientRect()} onClose={sc.closeEditor} className="sc-edp" width={380} align={ed.anchor && ed.anchor.left > window.innerWidth - 400 ? 'right' : 'left'}>
      <div className="sc-eh">
        {title}
        <button type="button" className="sd-x" onClick={sc.closeEditor} aria-label={t('shortcuts.editor.close')}>
          <Icon name="x" size={11} />
        </button>
      </div>
      <div className="sc-eb">
        <div className="sc-ef">
          <span className="sc-flab">{t('shortcuts.editor.action')}</span>
          <div className="sc-acts" role="radiogroup" aria-label={t('shortcuts.editor.action')}>
            {ACTIONS.map((a) => (
              <button
                key={a.type}
                type="button"
                role="radio"
                aria-checked={type === a.type}
                aria-pressed={type === a.type}
                title={t(HINT[a.type])}
                onClick={() => {
                  if (type !== a.type) setTarget('');
                  setType(a.type);
                }}
              >
                <Icon name={GLYPH[a.type]} size={13} />
                {t(TILE[a.type])}
              </button>
            ))}
          </div>
        </div>

        <div className="sc-ef">
          <span className="sc-flab">{type && TARGET_LABEL[type] ? t(TARGET_LABEL[type]!) : t('shortcuts.editor.target')}</span>
          {!type ? (
            <select className="sc-sel" disabled>
              <option>{t('shortcuts.editor.choose-action')}</option>
            </select>
          ) : !TARGET_LABEL[type] ? (
            <div className="sc-note">{type === 'clear' ? t('shortcuts.editor.note.clear') : t('shortcuts.editor.note.replay')}</div>
          ) : (
            <>
              <select className={broken ? 'sc-sel wrn' : 'sc-sel'} value={target} onChange={(e) => setTarget(e.target.value)} disabled={!options.length && !broken} aria-label={t(TARGET_LABEL[type]!)}>
                {broken && <option value={target}>{brokenText(type, target, t)}</option>}
                {!target && (
                  <option value="">
                    {options.length
                      ? t('shortcuts.editor.choose')
                      : type === 'apply-filter'
                        ? t('shortcuts.editor.no-filters')
                        : type === 'toggle-breakpoint'
                          ? t('shortcuts.editor.no-breakpoints')
                          : t('shortcuts.editor.loading')}
                  </option>
                )}
                {options.map((o) => (
                  <option key={o.value} value={o.value}>
                    {o.label}
                  </option>
                ))}
              </select>
              {!options.length && type === 'apply-filter' && (
                <div className="sc-fmsg d">
                  <Icon name="info" size={12} />
                  <span>{rich(t('shortcuts.editor.help.filters'), { saved: <b>{t('shortcuts.editor.help.saved-menu')}</b> })}</span>
                </div>
              )}
              {!options.length && type === 'toggle-breakpoint' && (
                <div className="sc-fmsg d">
                  <Icon name="info" size={12} />
                  <span>{rich(t('shortcuts.editor.help.breakpoints'), { drawer: <b>{t('shortcuts.editor.help.breakpoints-drawer')}</b> })}</span>
                </div>
              )}
            </>
          )}
        </div>

        <div className="sc-ef">
          <label className="sc-flab" htmlFor={`sc-label-${id}`}>
            {t('shortcuts.editor.label')}
          </label>
          <input
            id={`sc-label-${id}`}
            className="sc-inp"
            placeholder={t('shortcuts.editor.label-placeholder')}
            value={shownLabel}
            maxLength={40}
            onChange={(e) => {
              setLabel(e.target.value);
              setLabelTouched(e.target.value !== '');
            }}
          />
        </div>

        <div className="sc-ef">
          <span className="sc-flab">
            {t('shortcuts.editor.key')} <span className="sc-opt">· {t('shortcuts.editor.optional')}</span>
          </span>
          <div className={`sc-kcap ${listening ? 'lis' : ''} ${refused ? 'bad' : problem?.kind === 'duplicate' ? 'wrn' : ''}`}>
            <Icon name="keyboard" size={13} />
            <input
              className="sc-kin"
              readOnly
              aria-label={t('shortcuts.editor.keys')}
              value=""
              placeholder={listening ? (pending ? '' : t('shortcuts.editor.listening')) : key ? '' : t('shortcuts.editor.press-keys')}
              onFocus={() => setListening(true)}
              onBlur={() => {
                setListening(false);
                setPending(null);
              }}
              onKeyDown={(e) => {
                if (e.key === 'Tab') return;
                e.preventDefault();
                e.stopPropagation();
                if (e.key === 'Escape') {
                  e.currentTarget.blur();
                  return;
                }
                if ((e.key === 'Backspace' || e.key === 'Delete') && !e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
                  setKey(undefined);
                  setPending(null);
                  return;
                }
                const c = comboFromEvent(e.nativeEvent);
                if (c) setPending(c);
              }}
              onKeyUp={(e) => {
                e.preventDefault();
                if (pending) {
                  setKey(pending);
                  setPending(null);
                }
              }}
            />
            <span className="sc-kk">{(pending ?? key) && <KeyCaps combo={(pending ?? key)!} mac={mac} />}</span>
            {key && (
              <button type="button" className="sc-kx" aria-label={t('shortcuts.editor.clear-key')} onClick={() => setKey(undefined)}>
                <Icon name="x" size={10} />
              </button>
            )}
          </div>
          {listening && !key && (
            <div className="sc-fmsg d">
              {t('shortcuts.editor.capture-help')}
              {suggestion && (
                <>
                  {' · '}
                  <button type="button" className="df-link" onMouseDown={(e) => e.preventDefault()} onClick={() => setKey(suggestion)}>
                    {t('shortcuts.editor.suggest', { combo: formatCombo(suggestion, mac) })}
                  </button>
                </>
              )}
            </div>
          )}
          {key && !problem && (
            <div className="sc-fmsg g">
              <Icon name="check" size={12} /> {t('shortcuts.editor.free')}
            </div>
          )}
          {problem?.kind === 'duplicate' && (
            <div className="sc-fmsg o">
              <Icon name="tri" size={12} />
              <span>
                <b>{t('shortcuts.editor.dup', { label: dupLabel })}</b> {t('shortcuts.editor.dup-reassign')}
              </span>
            </div>
          )}
          {refused && problem && (
            <div className="sc-fmsg r">
              <Icon name="alert" size={12} />
              <span>{problemText(problem, t)}</span>
            </div>
          )}
        </div>
      </div>
      <div className="sc-ft">
        {existing && (
          <button
            type="button"
            className="tb-ibtn sc-dg"
            onClick={() => {
              sc.remove(existing.id);
              sc.closeEditor();
            }}
          >
            <Icon name="bin" size={12} /> {t('shortcuts.editor.delete')}
          </button>
        )}
        <span className="sc-sp" />
        <button type="button" className="tb-ibtn" onClick={sc.closeEditor}>
          {t('shortcuts.editor.cancel')}
        </button>
        <button type="button" className="tb-ibtn sc-pri" disabled={!canSave} onClick={save} title={t('shortcuts.editor.save-title', { mod: mac ? '⌘' : 'Ctrl' })}>
          {t('shortcuts.editor.save')}
        </button>
      </div>
    </Popover>
  );
}

// The refusal as one sentence, its first sentence in bold. The messages
// come from checkCombo (through the catalog); a full stop is added only
// when the text doesn't end in one.
function problemText(p: ComboProblem, t: (key: Key) => string) {
  if (p.kind === 'malformed') return <b>{t('shortcuts.editor.malformed')}</b>;
  const m = p.message.charAt(0).toUpperCase() + p.message.slice(1);
  const end = /[.。．!?！？]\s+/.exec(m);
  if (!end) return <b>{/[.。．!?！？]$/.test(m) ? m : `${m}.`}</b>;
  const i = end.index + 1;
  return (
    <>
      <b>{m.slice(0, i)}</b> {m.slice(i).trimStart()}
    </>
  );
}

export function KeyCaps({ combo, mac }: { combo: Combo; mac: boolean }) {
  return (
    <>
      {comboParts(combo, mac).map((p, i) => (
        <span key={i} className="kc">
          {p}
        </span>
      ))}
    </>
  );
}

function brokenText(type: ActionType, key: string, t: (key: Key, params?: Record<string, string>) => string): string {
  if (type === 'apply-filter') return t('shortcuts.editor.broken.filter', { name: key });
  if (type === 'toggle-breakpoint') return t('shortcuts.editor.broken.breakpoint', { id: key });
  return t('shortcuts.editor.broken.other', { name: key });
}

function targetOptions(type: ActionType | null, ctx: Shortcuts['ctx']): { value: string; label: string }[] {
  if (type === 'apply-filter') return ctx.savedFilters.map((f) => ({ value: f.name, label: f.name }));
  if (type === 'toggle-throttle') {
    return (ctx.throttles ?? PROFILES.map((p) => ({ id: p.id, name: p.name, on: false }))).map((t) => {
      const hint = PROFILES.find((p) => p.id === t.id)?.hint;
      return { value: t.id, label: hint ? `${t.name.replace(/^Throttle:\s*/, '')} · ${hint}` : t.name };
    });
  }
  if (type === 'toggle-breakpoint') return (ctx.breakpoints ?? []).map((r) => ({ value: String(r.id), label: describeBreakpoint(r) === r.name ? `${r.name} · ${r.phase === 'response' ? 'RESP' : 'REQ'} ${r.method || 'any'} ${r.host || '*'}${r.path || ''}` : describeBreakpoint(r) }));
  return [];
}

// ⌥ + the first free letter of the label.
function suggestKey(label: string, shortcuts: Shortcut[], selfId: string, mac: boolean): Combo | null {
  const letters = [...new Set((label + 'ABCDEFGHIJKLMNOPQRSTUVWXYZ').toUpperCase().replace(/[^A-Z]/g, ''))];
  for (const l of letters) {
    const c = `Alt+Key${l}`;
    if (!checkCombo(c, shortcuts, selfId, mac)) return c;
  }
  return null;
}
