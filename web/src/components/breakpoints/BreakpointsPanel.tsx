import { useCallback, useEffect, useState } from 'react';
import { PinButton } from '../shortcuts/PinButton';
import type { BreakpointRule, Exchange, HoldPhase } from '../../types';
import { addBreakpoint, deleteBreakpoint, listBreakpoints, updateBreakpoint } from '../../api';
import { useT, type I18n } from '../../i18n';

interface Props {
  selected?: Exchange; // offered as a template for a new rule
}

interface Draft {
  phase: HoldPhase;
  method: string;
  host: string;
  path: string;
  timeoutSecs: string;
}

const EMPTY: Draft = { phase: 'request', method: '', host: '', path: '', timeoutSecs: '' };

function hostname(hostport: string): string {
  try {
    return new URL(`http://${hostport}`).hostname.replace(/^\[|\]$/g, '');
  } catch {
    return hostport;
  }
}

function describeRule(r: BreakpointRule, t: I18n['t']): string {
  return [r.method || t('breakpoints.rule.any-method'), r.host || t('breakpoints.rule.any-host'), r.path || '/*'].join('  ');
}

// Breakpoint rules: add, toggle, delete. First enabled match wins.
export function BreakpointsPanel({ selected }: Props) {
  const { t } = useT();
  const [rules, setRules] = useState<BreakpointRule[]>([]);
  const [defaultTimeout, setDefaultTimeout] = useState(0);
  const [draft, setDraft] = useState<Draft>(EMPTY);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const l = await listBreakpoints();
      setRules(l.rules);
      setDefaultTimeout(l.default_timeout_ms);
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function act(f: () => Promise<unknown>) {
    try {
      await f();
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
    await load();
  }

  const add = () =>
    act(async () => {
      const secs = Number(draft.timeoutSecs);
      await addBreakpoint({
        enabled: true,
        phase: draft.phase,
        method: draft.method.trim() || undefined,
        host: draft.host.trim() || undefined,
        path: draft.path.trim() || undefined,
        timeout_ms: secs > 0 ? Math.round(secs * 1000) : undefined,
      });
      setDraft((d) => ({ ...EMPTY, phase: d.phase }));
    });

  const set = (patch: Partial<Draft>) => setDraft((d) => ({ ...d, ...patch }));

  return (
    <div className="bp">
      <form
        className="bp-form"
        onSubmit={(e) => {
          e.preventDefault();
          void add();
        }}
      >
        <div className="bp-form-row">
          <select value={draft.phase} onChange={(e) => set({ phase: e.target.value as HoldPhase })} aria-label={t('breakpoints.form.phase')}>
            <option value="request">{t('breakpoints.form.request')}</option>
            <option value="response">{t('breakpoints.form.response')}</option>
          </select>
          <input
            className="bp-method"
            placeholder={t('breakpoints.form.method')}
            value={draft.method}
            onChange={(e) => set({ method: e.target.value })}
            spellCheck={false}
          />
          <input
            className="bp-timeout"
            placeholder={`${Math.round(defaultTimeout / 1000)}s`}
            title={t('breakpoints.form.timeout-title')}
            value={draft.timeoutSecs}
            onChange={(e) => set({ timeoutSecs: e.target.value.replace(/[^\d.]/g, '') })}
            inputMode="decimal"
          />
        </div>
        <div className="bp-form-row">
          <input
            placeholder={t('breakpoints.form.host')}
            value={draft.host}
            onChange={(e) => set({ host: e.target.value })}
            spellCheck={false}
          />
          <input
            placeholder={t('breakpoints.form.path')}
            value={draft.path}
            onChange={(e) => set({ path: e.target.value })}
            spellCheck={false}
          />
        </div>
        <div className="bp-form-row">
          <button type="submit" className="btn btn-small btn-primary">
            {t('breakpoints.form.add')}
          </button>
          {selected && (
            <button
              type="button"
              className="btn btn-small"
              title={t('breakpoints.form.from-selected-title')}
              onClick={() =>
                set({
                  host: hostname(selected.host),
                  path: selected.path.split('?')[0],
                  method: selected.method,
                })
              }
            >
              {t('breakpoints.form.from-selected')}
            </button>
          )}
        </div>
      </form>

      {error && <div className="error-box">{error}</div>}

      {rules.length === 0 ? (
        <div className="dim bp-empty">{t('breakpoints.list.empty')}</div>
      ) : (
        <ul className="bp-list">
          {rules.map((r) => (
            <li key={r.id} className={`bp-rule pin-host ${r.enabled ? '' : 'disabled'}`}>
              <input
                type="checkbox"
                checked={r.enabled}
                onChange={() => void act(() => updateBreakpoint({ ...r, enabled: !r.enabled }))}
                title={r.enabled ? t('breakpoints.rule.disable') : t('breakpoints.rule.enable')}
                aria-label={t('breakpoints.rule.enabled-aria', { rule: describeRule(r, t) })}
              />
              <span className={`hq-phase hq-phase-${r.phase}`}>
                {r.phase === 'request' ? t('breakpoints.phase.req') : t('breakpoints.phase.resp')}
              </span>
              <span className="bp-desc mono" title={describeRule(r, t)}>
                {describeRule(r, t)}
              </span>
              <span className="dim bp-to">
                {r.timeout_ms ? `${r.timeout_ms / 1000}s` : `${Math.round(defaultTimeout / 1000)}s`}
              </span>
              <PinButton action={{ type: 'toggle-breakpoint', ruleId: r.id }} />
              <button className="icon-btn" title={t('breakpoints.rule.delete')} aria-label={t('breakpoints.rule.delete-aria')} onClick={() => void act(() => deleteBreakpoint(r.id))}>
                ×
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
