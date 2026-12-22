import { describe, expect, it } from 'vitest';
import { BinaryDeps, checkExtraArgs, envArgs, resolveBinary, runArgs, stopsByStdin } from '../src/args';
import { Candidate } from '../src/instance';

describe('runArgs', () => {
  it('builds the run command line, extra arguments last', () => {
    expect(
      runArgs({ proxyAddr: '127.0.0.1:0', apiAddr: '127.0.0.1:0', addrFile: '/s/instance.json', extraArgs: ['--store=sqlite', '--har', '/tmp/x.har'] }),
    ).toEqual(['run', '--proxy-addr', '127.0.0.1:0', '--api-addr', '127.0.0.1:0', '--addr-file', '/s/instance.json', '--store=sqlite', '--har', '/tmp/x.har']);
  });

  it('asks for --exit-on-stdin-close before the extra arguments when stopping by stdin', () => {
    expect(runArgs({ proxyAddr: 'a', apiAddr: 'b', addrFile: 'f', extraArgs: ['--summary'], exitOnStdinClose: true })).toEqual([
      'run',
      '--proxy-addr',
      'a',
      '--api-addr',
      'b',
      '--addr-file',
      'f',
      '--exit-on-stdin-close',
      '--summary',
    ]);
  });

  it('stops by closing stdin on Windows only (SIGTERM is TerminateProcess there)', () => {
    expect(stopsByStdin('win32')).toBe(true);
    expect(stopsByStdin('darwin')).toBe(false);
    expect(stopsByStdin('linux')).toBe(false);
  });

  it.each(['--addr-file', '-addr-file=x', '--proxy-addr=0.0.0.0:8080', '-api-addr', '--exit-on-stdin-close', '-exit-on-stdin-close=false'])('refuses %s in the extra arguments', (a) => {
    expect(checkExtraArgs(['--summary', a])).toMatch(/set by the extension/);
  });

  it('lets other flags and values through', () => {
    expect(checkExtraArgs(['--store=sqlite', '--har', '/tmp/addr-file', '--ephemeral-ca'])).toBeUndefined();
  });
});

describe('envArgs', () => {
  const own: Candidate = {
    source: 'own',
    addrFile: '/s/instance.json',
    addrs: { proxy: '127.0.0.1:1', proxy_url: 'http://127.0.0.1:1', ca_dir: '/ca', ca_cert: '/ca/ca.crt' },
  };
  const def: Candidate = {
    source: 'default',
    addrs: {
      proxy: '127.0.0.1:8080',
      proxy_url: 'http://127.0.0.1:8080',
      api: '127.0.0.1:9090',
      api_url: 'http://127.0.0.1:9090',
      ca_dir: '/home/u/.peeling-machine',
      ca_cert: '/home/u/.peeling-machine/ca.crt',
      token_file: '/home/u/.peeling-machine/api-token',
    },
  };

  it('uses the address file when there is one', () => {
    expect(envArgs(own, { shell: 'json', proxyLoopback: false })).toEqual(['env', '--shell', 'json', '--addr-file', '/s/instance.json']);
  });

  it('describes the default instance by its addresses', () => {
    expect(envArgs(def, { shell: 'sh', proxyLoopback: true })).toEqual([
      'env', '--shell', 'sh', '--proxy-addr', '127.0.0.1:8080', '--ca-dir', '/home/u/.peeling-machine', '--api-addr', '127.0.0.1:9090', '--proxy-loopback',
    ]);
  });

  it('never asks for the token', () => {
    for (const c of [own, def]) expect(envArgs(c, { shell: 'dotenv', proxyLoopback: true })).not.toContain('--with-token');
  });
});

describe('resolveBinary', () => {
  const deps = (files: string[], over: Partial<BinaryDeps> = {}): BinaryDeps => ({
    platform: 'linux',
    pathEnv: '/usr/bin:relative/bin:/home/u/go/bin',
    pathExt: '',
    home: '/home/u',
    isExecutable: async (f) => files.includes(f),
    ...over,
  });

  it('finds peeling-machine on PATH, skipping relative entries', async () => {
    expect(await resolveBinary('', deps(['/home/u/go/bin/peeling-machine']))).toBe('/home/u/go/bin/peeling-machine');
    expect(await resolveBinary('', deps(['relative/bin/peeling-machine']))).toBeInstanceOf(Error);
  });

  it('says what to set when it is not on PATH', async () => {
    const e = await resolveBinary('', deps([]));
    expect(e).toBeInstanceOf(Error);
    expect((e as Error).message).toMatch(/peelingMachine\.binaryPath/);
  });

  it('uses the configured path, ~ expanded', async () => {
    expect(await resolveBinary('~/bin/pm', deps(['/home/u/bin/pm']))).toBe('/home/u/bin/pm');
    expect(await resolveBinary(' /opt/pm ', deps(['/opt/pm']))).toBe('/opt/pm');
    expect((await resolveBinary('/opt/pm', deps([]))) as Error).toBeInstanceOf(Error);
    expect(((await resolveBinary('bin/pm', deps(['bin/pm']))) as Error).message).toMatch(/absolute/);
  });

  it('looks a bare configured name up on PATH', async () => {
    expect(await resolveBinary('pm-dev', deps(['/usr/bin/pm-dev']))).toBe('/usr/bin/pm-dev');
  });

  it('adds PATHEXT on Windows', async () => {
    const win = deps(['C:\\tools\\peeling-machine.exe'], { platform: 'win32', pathEnv: 'C:\\Windows;C:\\tools', pathExt: '.COM;.EXE' });
    expect(await resolveBinary('', win)).toBe('C:\\tools\\peeling-machine.exe');
    expect(await resolveBinary('C:\\tools\\peeling-machine', win)).toBe('C:\\tools\\peeling-machine.exe');
    expect(await resolveBinary('C:\\tools\\peeling-machine.exe', win)).toBe('C:\\tools\\peeling-machine.exe');
  });
});
