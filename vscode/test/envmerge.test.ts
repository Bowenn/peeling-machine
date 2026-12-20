import { describe, expect, it } from 'vitest';
import { mergeNoProxy, parseEnvJson, routeLaunchConfig } from '../src/envmerge';

// The shape of `peeling-machine env --shell json` (docs/ci.md, "The variables").
const vars = parseEnvJson(
  JSON.stringify({
    HTTP_PROXY: 'http://127.0.0.1:5000',
    HTTPS_PROXY: 'http://127.0.0.1:5000',
    http_proxy: 'http://127.0.0.1:5000',
    https_proxy: 'http://127.0.0.1:5000',
    NO_PROXY: 'localhost,127.0.0.1,::1',
    no_proxy: 'localhost,127.0.0.1,::1',
    NODE_USE_ENV_PROXY: '1',
    NODE_EXTRA_CA_CERTS: '/ca/ca.crt',
    SSL_CERT_FILE: '/ca/ca-bundle.pem',
    REQUESTS_CA_BUNDLE: '/ca/ca-bundle.pem',
  }),
);

describe('parseEnvJson', () => {
  it.each([
    ['not JSON', 'x', /not JSON/],
    ['an array', '[]', /not a JSON object/],
    ['the --unset form', '{"HTTPS_PROXY":null}', /not a string/],
    ['a bad name', '{"HTTPS_PROXY":"x","A B":"y"}', /bad variable name/],
    ['no proxy', '{"SSL_CERT_FILE":"x"}', /no HTTPS_PROXY/],
  ])('refuses %s', (_n, text, msg) => expect(() => parseEnvJson(text)).toThrow(msg));
});

describe('mergeNoProxy', () => {
  it('keeps theirs first, adds ours, drops duplicates ignoring case', () => {
    expect(mergeNoProxy('internal.corp, LOCALHOST', 'localhost,127.0.0.1,::1')).toBe('internal.corp,LOCALHOST,127.0.0.1,::1');
    expect(mergeNoProxy('', 'localhost')).toBe('localhost');
  });
});

describe('routeLaunchConfig', () => {
  it('adds the variables to a launch configuration without env', () => {
    const cfg = { type: 'node', request: 'launch', name: 'app', program: 'app.js' };
    const r = routeLaunchConfig(cfg, vars, 'darwin');
    expect(r.routed).toBe(true);
    expect(r.config.env).toEqual(vars);
    expect(r.config.program).toBe('app.js');
    expect(cfg).not.toHaveProperty('env'); // the input is not changed
  });

  it("merges into env, keeping the configuration's own values", () => {
    const cfg = {
      type: 'python',
      request: 'launch',
      env: { DEBUG: '1', HTTPS_PROXY: 'http://corp:3128', NO_PROXY: 'internal.corp' },
    };
    const r = routeLaunchConfig(cfg, vars, 'linux');
    if (!r.routed) throw new Error(r.reason);
    const env = r.config.env as Record<string, string>;
    expect(env.DEBUG).toBe('1');
    expect(env.HTTPS_PROXY).toBe('http://corp:3128');
    expect(env.HTTP_PROXY).toBe('http://127.0.0.1:5000');
    expect(env.NO_PROXY).toBe('internal.corp,localhost,127.0.0.1,::1');
    expect(env.no_proxy).toBe('localhost,127.0.0.1,::1');
    expect(r.kept).toEqual(['HTTPS_PROXY']);
    expect(cfg.env.NO_PROXY).toBe('internal.corp');
  });

  it("treats a null NO_PROXY (js-debug's unset) as none", () => {
    const r = routeLaunchConfig({ request: 'launch', env: { NO_PROXY: null } }, vars, 'linux');
    expect(r.routed && (r.config.env as Record<string, unknown>).NO_PROXY).toBe('localhost,127.0.0.1,::1');
  });

  it('compares names ignoring case on Windows only', () => {
    const cfg = { request: 'launch', env: { https_proxy: 'http://corp:3128', Path: 'C:\\x' } };
    const win = routeLaunchConfig(cfg, { HTTPS_PROXY: 'http://127.0.0.1:5000', NO_PROXY: 'localhost' }, 'win32');
    expect(win.routed && win.config.env).toEqual({ https_proxy: 'http://corp:3128', Path: 'C:\\x', NO_PROXY: 'localhost' });
    const mac = routeLaunchConfig(cfg, { HTTPS_PROXY: 'http://127.0.0.1:5000' }, 'darwin');
    expect(mac.routed && mac.config.env).toMatchObject({ https_proxy: 'http://corp:3128', HTTPS_PROXY: 'http://127.0.0.1:5000' });
  });

  it("merges into cppdbg's environment array", () => {
    const cfg = {
      type: 'cppdbg',
      request: 'launch',
      environment: [
        { name: 'LANG', value: 'C' },
        { name: 'NO_PROXY', value: 'internal.corp' },
        { name: 'SSL_CERT_FILE', value: '/etc/mine.pem' },
      ],
    };
    const r = routeLaunchConfig(cfg, vars, 'linux');
    if (!r.routed) throw new Error(r.reason);
    const env = r.config.environment as { name: string; value: string }[];
    const get = (n: string) => env.find((e) => e.name === n)?.value;
    expect(get('LANG')).toBe('C');
    expect(get('NO_PROXY')).toBe('internal.corp,localhost,127.0.0.1,::1');
    expect(get('SSL_CERT_FILE')).toBe('/etc/mine.pem');
    expect(get('HTTPS_PROXY')).toBe('http://127.0.0.1:5000');
    expect(env.filter((e) => e.name === 'NO_PROXY')).toHaveLength(1);
    expect(r.config).not.toHaveProperty('env');
    expect(r.kept).toEqual(['SSL_CERT_FILE']);
    expect(cfg.environment[1].value).toBe('internal.corp');
  });

  it.each([
    [{ request: 'attach', type: 'node' }, /attach/],
    [{ type: 'node' }, /not "launch"/],
    [{ request: 'launch', peelingMachine: false }, /"peelingMachine": false/],
    [{ request: 'launch', env: 'FOO=1' }, /not an object/],
    [{ request: 'launch', env: [] }, /not an object/],
  ])('leaves %j alone', (cfg, reason) => {
    const r = routeLaunchConfig(cfg, vars, 'linux');
    expect(r.routed).toBe(false);
    if (!r.routed) expect(r.reason).toMatch(reason);
    expect(r.config).toBe(cfg);
  });

  it('routes with "peelingMachine": true too', () => {
    expect(routeLaunchConfig({ request: 'launch', peelingMachine: true }, vars, 'linux').routed).toBe(true);
  });
});
