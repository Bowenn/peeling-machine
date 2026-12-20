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
 * ours left out). The proxy variables count in either case: a
 * configuration's own HTTPS_PROXY keeps both HTTPS_PROXY and https_proxy
 * out, since clients read either. NO_PROXY / no_proxy are merged instead:
 * the configuration's entries (from either case) first, then ours, in both.
 * Other names are compared case-insensitively on Windows only. `attach`
 * requests and configurations with `"peelingMachine": false` are left alone.
 */
export function routeLaunchConfig(config: LaunchConfig, vars: Vars, platform: NodeJS.Platform): RouteResult {
  if (config.peelingMachine === false) {
    return { routed: false, config, reason: '"peelingMachine": false in the configuration' };
  }
  if (config.request !== 'launch') {
    return { routed: false, config, reason: `request is ${JSON.stringify(config.request ?? '')}, not "launch"` };
  }

  let entries: { name: string; value: unknown }[];
  let rebuild: (es: { name: string; value: unknown }[]) => LaunchConfig;
  if (Array.isArray(config.environment)) {
    const others = config.environment.filter((e) => typeof (e as { name?: unknown })?.name !== 'string');
    entries = config.environment
      .filter((e) => typeof (e as { name?: unknown })?.name === 'string')
      .map((e) => ({ ...(e as { name: string; value: unknown }) }));
    rebuild = (es) => ({ ...config, environment: [...others, ...es] });
  } else {
    if (config.env !== undefined && config.env !== null && (typeof config.env !== 'object' || Array.isArray(config.env))) {
      return { routed: false, config, reason: '"env" is not an object' };
    }
    entries = Object.entries((config.env as Record<string, unknown> | undefined) ?? {}).map(([name, value]) => ({ name, value }));
    rebuild = (es) => ({ ...config, env: Object.fromEntries(es.map((e) => [e.name, e.value])) });
  }

  const isProxy = (k: string) => /_proxy$/i.test(k);
  const key = (k: string) => (isProxy(k) || platform === 'win32' ? k.toUpperCase() : k);
  const theirs = new Set(entries.map((e) => key(e.name)));
  // Their NO_PROXY entries, from every case variant; null (js-debug's
  // "unset") and non-strings count as none.
  const theirNoProxy = entries
    .filter((e) => key(e.name) === 'NO_PROXY' && typeof e.value === 'string')
    .map((e) => e.value as string)
    .join(',');
  const kept: string[] = [];
  const out = [...entries];
  for (const [k, v] of Object.entries(vars)) {
    if (key(k) === 'NO_PROXY') {
      const merged = mergeNoProxy(theirNoProxy, v);
      const exact = out.find((e) => e.name === k || (platform === 'win32' && e.name.toUpperCase() === k.toUpperCase()));
      if (exact) exact.value = merged;
      else out.push({ name: k, value: merged });
    } else if (theirs.has(key(k))) {
      kept.push(k);
    } else {
      out.push({ name: k, value: v });
    }
  }
  return { routed: true, config: rebuild(out), kept };
}
