import { describe, expect, it } from 'vitest';
import { Addrs } from '../src/addrs';
import { FindDeps, FindOptions, findInstance } from '../src/instance';

const addrs = (port: number, over: Partial<Addrs> = {}): Addrs => ({
  proxy: `127.0.0.1:${port}`,
  proxy_url: `http://127.0.0.1:${port}`,
  api: `127.0.0.1:${port + 1}`,
  api_url: `http://127.0.0.1:${port + 1}`,
  ca_dir: '/ca',
  ca_cert: '/ca/ca.crt',
  token_file: '/ca/api-token',
  ...over,
});

const opts = (over: Partial<FindOptions> = {}): FindOptions => ({
  addrFileSetting: '',
  ownAddrFile: '/storage/instance.json',
  attachDefault: true,
  defaultProxyAddr: '127.0.0.1:8080',
  defaultApiAddr: '127.0.0.1:9090',
  defaultCaDir: '/home/u/.peeling-machine',
  allowNonLoopback: false,
  ...over,
});

/** A fake world: files by path, the proxy ports that answer. */
function world(files: Record<string, string>, alive: string[], existing: string[] = [], impostors: string[] = []) {
  const removed: string[] = [];
  const probed: string[] = [];
  const deps: FindDeps = {
    readFile: async (p) => files[p],
    exists: async (p) => p in files || existing.includes(p),
    probe: async (a) => {
      probed.push(a.proxy);
      return alive.includes(a.proxy);
    },
    verify: async (a) => !impostors.includes(a.api_url ?? ''),
    removeFile: async (p) => {
      removed.push(p);
      delete files[p];
    },
  };
  return { deps, removed, probed };
}

describe('findInstance', () => {
  it('spawns when nothing runs', async () => {
    const w = world({}, []);
    expect(await findInstance(opts(), w.deps)).toEqual({ kind: 'spawn', notes: [] });
    expect(w.probed).toEqual([]); // no CA on the default dir: not even probed
  });

  it('attaches to its own live instance', async () => {
    const w = world({ '/storage/instance.json': JSON.stringify(addrs(5000)) }, ['127.0.0.1:5000']);
    const r = await findInstance(opts(), w.deps);
    expect(r.kind).toBe('attach');
    if (r.kind === 'attach') {
      expect(r.candidate.source).toBe('own');
      expect(r.candidate.addrFile).toBe('/storage/instance.json');
    }
  });

  it('removes its own stale or broken address file and goes on', async () => {
    for (const text of [JSON.stringify(addrs(5000)), '{broken']) {
      const w = world({ '/storage/instance.json': text }, []);
      const r = await findInstance(opts({ attachDefault: false }), w.deps);
      expect(r.kind).toBe('spawn');
      expect(w.removed).toEqual(['/storage/instance.json']);
      expect(r.notes).toHaveLength(1);
    }
  });

  it('prefers the configured address file and never removes it', async () => {
    const w = world(
      { '/x/pm.json': JSON.stringify(addrs(6000)), '/storage/instance.json': JSON.stringify(addrs(5000)) },
      ['127.0.0.1:5000', '127.0.0.1:6000'],
    );
    const r = await findInstance(opts({ addrFileSetting: '/x/pm.json' }), w.deps);
    expect(r.kind === 'attach' && r.candidate.source).toBe('setting');

    const dead = world({ '/x/pm.json': JSON.stringify(addrs(6000)) }, []);
    const r2 = await findInstance(opts({ addrFileSetting: '/x/pm.json', attachDefault: false }), dead.deps);
    expect(r2.kind).toBe('spawn');
    expect(dead.removed).toEqual([]);
    expect(r2.notes.join()).toMatch(/not answering/);
  });

  it('says when the configured address file is missing', async () => {
    const w = world({}, []);
    const r = await findInstance(opts({ addrFileSetting: '/x/pm.json' }), w.deps);
    expect(r.notes).toEqual(['/x/pm.json: no such address file']);
  });

  it('attaches to the default instance when its CA exists and it answers', async () => {
    const w = world({}, ['127.0.0.1:8080'], ['/home/u/.peeling-machine/ca.crt']);
    const r = await findInstance(opts(), w.deps);
    expect(r.kind).toBe('attach');
    if (r.kind === 'attach') {
      expect(r.candidate.source).toBe('default');
      expect(r.candidate.addrFile).toBeUndefined();
      expect(r.candidate.addrs.api_url).toBe('http://127.0.0.1:9090');
    }
    const off = await findInstance(opts({ attachDefault: false }), world({}, ['127.0.0.1:8080'], ['/home/u/.peeling-machine/ca.crt']).deps);
    expect(off.kind).toBe('spawn');
  });

  it('refuses non-loopback instances unless allowed, before probing them', async () => {
    const far = JSON.stringify(addrs(6000, { api_url: 'http://192.168.1.5:6001' }));
    const w = world({ '/x/pm.json': far }, ['127.0.0.1:6000']);
    const r = await findInstance(opts({ addrFileSetting: '/x/pm.json' }), w.deps);
    expect(r.kind).toBe('spawn');
    expect(r.notes.join()).toMatch(/192\.168\.1\.5.*allowNonLoopback/);
    expect(w.probed).toEqual([]);

    const ok = await findInstance(opts({ addrFileSetting: '/x/pm.json', allowNonLoopback: true }), world({ '/x/pm.json': far }, ['127.0.0.1:6000']).deps);
    expect(ok.kind).toBe('attach');
  });

  it('never attaches to an API that does not serve its CA (a squatted port)', async () => {
    const w = world({}, ['127.0.0.1:8080'], ['/home/u/.peeling-machine/ca.crt'], ['http://127.0.0.1:9090']);
    const r = await findInstance(opts(), w.deps);
    expect(r.kind).toBe('spawn');
    expect(r.notes.join()).toMatch(/does not prove it holds the CA.*not sending it the token/);
  });

  it('skips an instance without an API', async () => {
    const { api, api_url, token_file, ...noApi } = addrs(5000);
    void api;
    void api_url;
    void token_file;
    const w = world({ '/storage/instance.json': JSON.stringify(noApi) }, ['127.0.0.1:5000']);
    const r = await findInstance(opts({ attachDefault: false }), w.deps);
    expect(r.kind).toBe('spawn');
    expect(r.notes.join()).toMatch(/without an API/);
  });

  it('reads the own file once when the setting names it', async () => {
    const w = world({ '/storage/instance.json': JSON.stringify(addrs(5000)) }, []);
    await findInstance(opts({ addrFileSetting: '/storage/instance.json', attachDefault: false }), w.deps);
    expect(w.probed).toEqual(['127.0.0.1:5000']);
  });
});
