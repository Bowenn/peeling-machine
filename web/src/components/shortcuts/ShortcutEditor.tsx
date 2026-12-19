// The shortcut editor (B4): a 380 px popover under the rail's "+" (or the
// button being edited). Action tiles, a target picker filled from live data,
// a label that follows the target until typed in, and a key capture field
// judged on key-up: free, used by another button (Reassign moves it), or
// refused. Esc cancels, ⌘/Ctrl+Enter saves.
import { useEffect, useMemo, useRef, useState } from 'react';
import { Icon } from '../../views/icons';
import { PROFILES } from '../rules/rulesApi';
import { GLYPH, Popover } from './ShortcutRail';
import { checkCombo, comboFromEvent, comboParts, formatCombo, isMac, type Combo, type ComboProblem } from './keys';
import { ACTIONS, defaultLabel, describeBreakpoint, newId, type ActionType, type Shortcut, type ShortcutAction } from './shortcuts';
import type { Shortcuts } from './useShortcuts';

const TILE: Record<ActionType, string> = {
  'replay-selected': 'Replay selected',
  'apply-filter': 'Saved filter',
  'toggle-throttle': 'Throttle',
  'toggle-breakpoint': 'Breakpoint',
  clear: 'Clear',
};

const TARGET_LABEL: Partial<Record<ActionType, string>> = {
  'apply-filter': 'Saved filter',
  'toggle-throttle': 'Throttle profile',
  'toggle-breakpoint': 'Breakpoint rule',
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
  const t = sc.editor!;
  const existing = t.mode === 'edit' ? sc.config.shortcuts.find((s) => s.id === t.id) : undefined;
  const preset = t.mode === 'new' ? t.preset : undefined;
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
  const title = existing ? (broken ? 'Fix shortcut' : 'Edit shortcut') : 'New shortcut';

  return (
    <Popover anchor={t.anchor ?? document.querySelector('.sc-rail')?.getBoundingClientRect()} onClose={sc.closeEditor} className="sc-edp" width={380} align={t.anchor && t.anchor.left > window.innerWidth - 400 ? 'right' : 'left'}>
      <div className="sc-eh">
        {title}
        <button type="button" className="sd-x" onClick={sc.closeEditor} aria-label="Close">
          <Icon name="x" size={11} />
        </button>
      </div>
      <div className="sc-eb">
        <div className="sc-ef">
          <span className="sc-flab">Action</span>
          <div className="sc-acts" role="radiogroup" aria-label="Action">
            {ACTIONS.map((a) => (
              <button
                key={a.type}
                type="button"
                role="radio"
                aria-checked={type === a.type}
                aria-pressed={type === a.type}
                title={a.hint}
                onClick={() => {
                  if (type !== a.type) setTarget('');
                  setType(a.type);
                }}
              >
                <Icon name={GLYPH[a.type]} size={13} />
                {TILE[a.type]}
              </button>
            ))}
          </div>
        </div>

        <div className="sc-ef">
          <span className="sc-flab">{type ? (TARGET_LABEL[type] ?? 'Target') : 'Target'}</span>
          {!type ? (
            <select className="sc-sel" disabled>
              <option>Choose an action first</option>
            </select>
          ) : !TARGET_LABEL[type] ? (
            <div className="sc-note">{type === 'clear' ? 'Deletes every captured exchange. No target needed.' : 'Replays whatever is selected. No target needed.'}</div>
          ) : (
            <>
              <select className={broken ? 'sc-sel wrn' : 'sc-sel'} value={target} onChange={(e) => setTarget(e.target.value)} disabled={!options.length && !broken} aria-label={TARGET_LABEL[type]}>
                {broken && <option value={target}>{brokenText(type, target)}</option>}
                {!target && <option value="">{options.length ? 'Choose…' : type === 'apply-filter' ? 'No saved filters yet' : type === 'toggle-breakpoint' ? 'No breakpoint rules yet' : 'Loading…'}</option>}
                {options.map((o) => (
                  <option key={o.value} value={o.value}>
                    {o.label}
                  </option>
                ))}
              </select>
              {!options.length && type === 'apply-filter' && (
                <div className="sc-fmsg d">
                  <Icon name="info" size={12} />
                  <span>
                    Save one from <b>★ Saved</b> → “Save current filter…”, then come back.
                  </span>
                </div>
              )}
              {!options.length && type === 'toggle-breakpoint' && (
                <div className="sc-fmsg d">
                  <Icon name="info" size={12} />
                  <span>
                    Add one in the <b>Breakpoints</b> drawer (“+ Add breakpoint” or “From selected”).
                  </span>
                </div>
              )}
            </>
          )}
        </div>

        <div className="sc-ef">
          <label className="sc-flab" htmlFor={`sc-label-${id}`}>
            Label
          </label>
          <input
            id={`sc-label-${id}`}
            className="sc-inp"
            placeholder="Filled in from the target"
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
            Shortcut <span className="sc-opt">· optional</span>
          </span>
          <div className={`sc-kcap ${listening ? 'lis' : ''} ${refused ? 'bad' : problem?.kind === 'duplicate' ? 'wrn' : ''}`}>
            <Icon name="keyboard" size={13} />
            <input
              className="sc-kin"
              readOnly
              aria-label="Shortcut keys"
              value=""
              placeholder={listening ? (pending ? '' : 'Listening… press the combination') : key ? '' : 'Press keys…'}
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
              <button type="button" className="sc-kx" aria-label="Clear shortcut" onClick={() => setKey(undefined)}>
                <Icon name="x" size={10} />
              </button>
            )}
          </div>
          {listening && !key && (
            <div className="sc-fmsg d">
              Esc cancels capture · Backspace clears
              {suggestion && (
                <>
                  {' · '}
                  <button type="button" className="df-link" onMouseDown={(e) => e.preventDefault()} onClick={() => setKey(suggestion)}>
                    Suggest {formatCombo(suggestion, mac)}
                  </button>
                </>
              )}
            </div>
          )}
          {key && !problem && (
            <div className="sc-fmsg g">
              <Icon name="check" size={12} /> Free.
            </div>
          )}
          {problem?.kind === 'duplicate' && (
            <div className="sc-fmsg o">
              <Icon name="tri" size={12} />
              <span>
                <b>Already used by {problem.message.replace(/^already used by /, '')}.</b> Saving reassigns it to this button (the other keeps no key).
              </span>
            </div>
          )}
          {refused && problem && (
            <div className="sc-fmsg r">
              <Icon name="alert" size={12} />
              <span>{problemText(problem)}</span>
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
            <Icon name="bin" size={12} /> Delete
          </button>
        )}
        <span className="sc-sp" />
        <button type="button" className="tb-ibtn" onClick={sc.closeEditor}>
          Cancel
        </button>
        <button type="button" className="tb-ibtn sc-pri" disabled={!canSave} onClick={save} title={`Save (${mac ? '⌘' : 'Ctrl'}+Enter)`}>
          Save
        </button>
      </div>
    </Popover>
  );
}

// The refusal as one sentence, its first clause in bold.
function problemText(p: ComboProblem) {
  if (p.kind === 'malformed') return <b>Not a valid combination.</b>;
  const m = p.message.charAt(0).toUpperCase() + p.message.slice(1);
  const i = m.indexOf('. ');
  if (i < 0) return <b>{m}.</b>;
  return (
    <>
      <b>{m.slice(0, i + 1)}</b> {m.slice(i + 2)}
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

function brokenText(type: ActionType, key: string): string {
  if (type === 'apply-filter') return `“${key}” was deleted`;
  if (type === 'toggle-breakpoint') return `breakpoint #${key} was deleted`;
  return `“${key}” no longer exists`;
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
