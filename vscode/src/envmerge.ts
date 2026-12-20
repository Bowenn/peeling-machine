// The proxy and CA variables (from `peeling-machine env --shell json`)
// merged into a debug launch configuration. No vscode import: unit-tested
// with vitest.

/** The variables `env --shell json` prints, in its order. */
export type Vars = Record<string, string>;

/**
 * parseEnvJson reads `env --shell json`: one flat object of strings. A null
 * (the --unset form) or any other type is refused: the extension only adds
 * variables, and removes them by clearing what it added.
 */
export function parseEnvJson(text: string): Vars {
  let raw: unknown;
  try {
    raw = JSON.parse(text);
  } catch (e) {
    throw new Error(`peeling-machine env: not JSON (${(e as Error).message})`);
  }
  if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) {
    throw new Error('peeling-machine env: not a JSON object');
  }
  const out: Vars = {};
  for (const [k, v] of Object.entries(raw as Record<string, unknown>)) {
    if (typeof v !== 'string') throw new Error(`peeling-machine env: ${k} is not a string`);
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(k)) throw new Error(`peeling-machine env: bad variable name ${JSON.stringify(k)}`);
    out[k] = v;
  }
  if (!out.HTTPS_PROXY && !out.https_proxy) throw new Error('peeling-machine env: no HTTPS_PROXY');
  return out;
}

const noProxyNames = new Set(['NO_PROXY', 'no_proxy']);

/** mergeNoProxy keeps the configuration's entries first, then adds ours (deduplicated, case ignored). */
export function mergeNoProxy(theirs: string, ours: string): string {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const e of [...theirs.split(','), ...ours.split(',')]) {
    const t = e.trim();
    if (!t || seen.has(t.toLowerCase())) continue;
    seen.add(t.toLowerCase());
    out.push(t);
  }
  return out.join(',');
}

/** The part of a DebugConfiguration this module reads and writes. */
export interface LaunchConfig {
  type?: string;
  request?: string;
  name?: string;
  env?: unknown;
  environment?: unknown;
  /** `"peelingMachine": false` in launch.json keeps one configuration off the proxy. */
  peelingMachine?: unknown;
  [key: string]: unknown;
}

export type RouteResult =
  | { routed: true; config: LaunchConfig; kept: string[] }
  | { routed: false; config: LaunchConfig; reason: string };

/**
 * routeLaunchConfig returns a copy of config with vars added to its
 * environment, never replacing it:
 * - `env` (an object: node, python / debugpy, go, java, …), created when
 *   absent;
 * - `environment` (an array of {name, value}: cppdbg / cppvsdbg) when the
 *   configuration has one.
 * A variable the configuration sets itself keeps its value (`kept` lists
 * them), except NO_PROXY / no_proxy, whose entries are merged. Names are
 * compared case-insensitively on Windows. `attach` requests and
 * configurations with `"peelingMachine": false` are left alone.
 */
export function routeLaunchConfig(config: LaunchConfig, vars: Vars, platform: NodeJS.Platform): RouteResult {
  if (config.peelingMachine === false) {
    return { routed: false, config, reason: '"peelingMachine": false in the configuration' };
  }
  if (config.request !== 'launch') {
    return { routed: false, config, reason: `request is ${JSON.stringify(config.request ?? '')}, not "launch"` };
  }
  const fold = (k: string) => (platform === 'win32' ? k.toUpperCase() : k);
  const kept: string[] = [];

  if (Array.isArray(config.environment)) {
    const entries = config.environment.map((e) => ({ ...(e as object) })) as { name?: unknown; value?: unknown }[];
    const index = new Map<string, number>();
    entries.forEach((e, i) => {
      if (typeof e.name === 'string') index.set(fold(e.name), i);
    });
    for (const [k, v] of Object.entries(vars)) {
      const i = index.get(fold(k));
      if (i === undefined) {
        index.set(fold(k), entries.length);
        entries.push({ name: k, value: v });
      } else if (noProxyNames.has(k) && typeof entries[i].value === 'string') {
        entries[i].value = mergeNoProxy(entries[i].value as string, v);
      } else if (noProxyNames.has(k)) {
        entries[i].value = v;
      } else {
        kept.push(k);
      }
    }
    return { routed: true, config: { ...config, environment: entries }, kept };
  }

  if (config.env !== undefined && config.env !== null && (typeof config.env !== 'object' || Array.isArray(config.env))) {
    return { routed: false, config, reason: '"env" is not an object' };
  }
  const env: Record<string, unknown> = { ...((config.env as Record<string, unknown> | undefined) ?? {}) };
  const names = new Map<string, string>();
  for (const k of Object.keys(env)) names.set(fold(k), k);
  for (const [k, v] of Object.entries(vars)) {
    const existing = names.get(fold(k));
    if (existing === undefined) {
      names.set(fold(k), k);
      env[k] = v;
    } else if (noProxyNames.has(k)) {
      const cur = env[existing];
      // null in env means "unset" to js-debug: the configuration's own
      // NO_PROXY is gone, so ours stands alone.
      env[existing] = typeof cur === 'string' ? mergeNoProxy(cur, v) : v;
    } else {
      kept.push(k);
    }
  }
  return { routed: true, config: { ...config, env }, kept };
}
