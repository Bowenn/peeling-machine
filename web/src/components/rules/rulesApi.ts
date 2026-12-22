// Rewrite rules (A3): types mirroring internal/rewrite and the
// GET/PUT /api/rewrites calls. Schema: docs/rewrites.md.
//
// PROFILES names and hints, and the rule names setProfile writes, are
// persisted (saved as rules, shown by shortcut buttons): they stay English.
import { t } from '../../i18n';

export type RulePhase = 'request' | 'response';

export type ActionType =
  'set-header' | 'remove-header' | 'rewrite-url' | 'delay' | 'bandwidth' | 'return-status' | 'mock-body';

export interface RuleAction {
  type: ActionType;
  phase?: RulePhase;
  name?: string;
  value?: string;
  url?: string;
  from?: string;
  to?: string;
  ms?: number;
  kbps?: number;
  status?: number;
  body?: string;
  content_type?: string;
}

export interface HeaderMatch {
  name: string;
  value?: string;
}

export interface RewriteRule {
  id?: string; // assigned by the server when missing
  name?: string;
  enabled: boolean;
  match: {
    method?: string;
    host?: string;
    path?: string;
    headers?: HeaderMatch[];
  };
  actions: RuleAction[];
}

export interface RewriteSet {
  rules: RewriteRule[];
  version: number;
  path?: string; // the --rewrites file; absent when rules live in memory
}

export class RulesError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function call(init?: RequestInit): Promise<RewriteSet> {
  const r = await fetch('/api/rewrites', init);
  if (!r.ok) {
    let msg = t('rules.error.status', { status: r.status });
    try {
      const j: { error?: string } = await r.json();
      if (j.error) msg = j.error;
    } catch {
      /* not JSON */
    }
    throw new RulesError(r.status, msg);
  }
  return r.json();
}

export const getRewrites = () => call();

// Replaces every rule. With version, fails with 409 if the rules changed
// since they were read (another tab, or an edit of the rules file).
export const putRewrites = (rules: RewriteRule[], version?: number) =>
  call({
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ rules: rules.map(clean), version }),
  });

// Drops empty optional fields: the server rejects fields that don't belong
// to an action's type, and the editor keeps them around as "".
function clean(r: RewriteRule): RewriteRule {
  const match: RewriteRule['match'] = {};
  if (r.match.method?.trim()) match.method = r.match.method.trim();
  if (r.match.host?.trim()) match.host = r.match.host.trim();
  if (r.match.path?.trim()) match.path = r.match.path.trim();
  const headers = (r.match.headers ?? []).filter((h) => h.name.trim());
  if (headers.length) match.headers = headers.map((h) => (h.value ? h : { name: h.name }));
  const out: RewriteRule = { enabled: r.enabled, match, actions: r.actions.map(cleanAction) };
  if (r.id) out.id = r.id;
  if (r.name?.trim()) out.name = r.name.trim();
  return out;
}

const FIELDS: Record<ActionType, (keyof RuleAction)[]> = {
  'set-header': ['phase', 'name', 'value'],
  'remove-header': ['phase', 'name'],
  'rewrite-url': ['url', 'from', 'to'],
  delay: ['phase', 'ms'],
  bandwidth: ['phase', 'kbps'],
  'return-status': ['status'],
  'mock-body': ['body', 'content_type'],
};

export function actionFields(t: ActionType): (keyof RuleAction)[] {
  return FIELDS[t];
}

function cleanAction(a: RuleAction): RuleAction {
  const out: Record<string, unknown> = { type: a.type };
  for (const f of FIELDS[a.type]) {
    const v = a[f];
    if (v === undefined || v === '' || (typeof v === 'number' && (!Number.isFinite(v) || v === 0))) continue;
    out[f] = v;
  }
  // A mock-body with an empty body goes out without "body": the server
  // treats a missing body as empty. A url wins over from/to.
  if (a.type === 'rewrite-url' && out.url) {
    delete out.from;
    delete out.to;
  }
  return out as unknown as RuleAction;
}

export function describeAction(a: RuleAction): string {
  const ph = a.phase === 'response' ? 'resp ' : a.phase === 'request' ? 'req ' : '';
  switch (a.type) {
    case 'set-header':
      return `${ph}${a.name}: ${a.value ?? ''}`;
    case 'remove-header':
      return `${ph}−${a.name}`;
    case 'rewrite-url':
      return a.url ? `→ ${a.url}` : `${a.from} → ${a.to}`;
    case 'delay':
      return `${ph}+${a.ms} ms`;
    case 'bandwidth':
      return `${a.phase === 'request' ? '↑' : '↓'} ${formatKbps(a.kbps ?? 0)}`;
    // Display only: throttle hints (throttleProfiles) use delay / bandwidth.
    case 'return-status':
      return t('rules.chip.answer', { status: a.status ?? '' });
    case 'mock-body':
      return a.body ? t('rules.chip.mock-body', { size: a.body.length }) : t('rules.chip.mock-body-empty');
  }
}

export function formatKbps(k: number): string {
  return k >= 1000 ? `${+(k / 1000).toFixed(1)} Mbps` : `${k} kbps`;
}

// A throttle profile is a rule for every request (empty match) that only
// shapes timing: delay / bandwidth.
export function isThrottle(r: RewriteRule): boolean {
  const m = r.match;
  const everything = !m.method && !m.host && !m.path && !(m.headers ?? []).length;
  return (
    everything && r.actions.length > 0 && r.actions.every((a) => a.type === 'delay' || a.type === 'bandwidth')
  );
}

export interface Profile {
  id: string;
  name: string;
  hint: string;
  actions: RuleAction[];
}

// Built-in throttle profiles, applied to every request. Delay is added once
// per request (before it goes upstream); bandwidth shapes the bodies.
export const PROFILES: Profile[] = [
  {
    id: 'throttle-slow-3g',
    name: 'Slow 3G',
    hint: '400 kbps down/up, +400 ms',
    actions: [
      { type: 'delay', phase: 'request', ms: 400 },
      { type: 'bandwidth', phase: 'response', kbps: 400 },
      { type: 'bandwidth', phase: 'request', kbps: 400 },
    ],
  },
  {
    id: 'throttle-fast-3g',
    name: 'Fast 3G',
    hint: '1.6 Mbps down, 750 kbps up, +150 ms',
    actions: [
      { type: 'delay', phase: 'request', ms: 150 },
      { type: 'bandwidth', phase: 'response', kbps: 1600 },
      { type: 'bandwidth', phase: 'request', kbps: 750 },
    ],
  },
  {
    id: 'throttle-dsl',
    name: 'DSL',
    hint: '5 Mbps down, 1 Mbps up, +40 ms',
    actions: [
      { type: 'delay', phase: 'request', ms: 40 },
      { type: 'bandwidth', phase: 'response', kbps: 5000 },
      { type: 'bandwidth', phase: 'request', kbps: 1000 },
    ],
  },
  {
    id: 'throttle-latency-1s',
    name: '+1 s latency',
    hint: 'every request waits 1 s',
    actions: [{ type: 'delay', phase: 'request', ms: 1000 }],
  },
];

export interface ProfileState {
  id: string;
  name: string;
  hint: string;
  on: boolean;
  preset: boolean;
}

// Throttle profiles as the Rules panel and shortcut buttons show them: the
// built-in presets (on when their rule exists and is enabled), then any
// other rule that only delays / throttles.
export function throttleProfiles(rules: RewriteRule[]): ProfileState[] {
  const out: ProfileState[] = PROFILES.map((p) => {
    const r = rules.find((x) => x.id === p.id);
    return { id: p.id, name: p.name, hint: p.hint, on: !!r?.enabled, preset: true };
  });
  for (const r of rules) {
    if (r.id && isThrottle(r) && !PROFILES.some((p) => p.id === r.id)) {
      out.push({ id: r.id, name: r.name || r.id, hint: r.actions.map(describeAction).join(', '), on: r.enabled, preset: false });
    }
  }
  return out;
}

// The rule list with one profile turned on or off. Turning a preset on turns
// the other presets off; a preset turned on for the first time is added as a
// rule.
export function setProfile(rules: RewriteRule[], id: string, on: boolean): RewriteRule[] {
  const preset = PROFILES.find((p) => p.id === id);
  let next = rules.map((r) => {
    if (r.id === id) return { ...r, enabled: on };
    if (on && preset && PROFILES.some((p) => p.id === r.id)) return { ...r, enabled: false };
    return r;
  });
  if (preset && !next.some((r) => r.id === id)) {
    next = [...next, { id, name: `Throttle: ${preset.name}`, enabled: on, match: {}, actions: preset.actions }];
  }
  return next;
}
