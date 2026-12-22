// Command lines for the peeling-machine binary, and finding it. No vscode
// import: unit-tested with vitest.

import * as path from 'node:path';
import { Candidate } from './instance';

/** Flags the extension sets itself on `run`; extra arguments may not repeat them. */
const ownRunFlags = ['addr-file', 'proxy-addr', 'api-addr', 'exit-on-stdin-close'];

/**
 * checkExtraArgs refuses extra `run` arguments the extension relies on
 * setting itself, and anything that is not a flag (`run` takes no
 * positional arguments). Go's flag package accepts -flag and --flag, with
 * or without "=value".
 */
export function checkExtraArgs(extra: readonly string[]): string | undefined {
  for (const a of extra) {
    if (typeof a !== 'string' || !a.startsWith('-')) continue;
    const name = a.replace(/^--?/, '').split('=')[0];
    if (name === 'exit-on-stdin-close') {
      return `peelingMachine.extraArgs: ${a} is set by the extension (it stops the instances it starts on Windows that way)`;
    }
    if (ownRunFlags.includes(name)) {
      return `peelingMachine.extraArgs: ${a} is set by the extension (use peelingMachine.proxyAddr / apiAddr instead)`;
    }
  }
  return undefined;
}

export interface RunOptions {
  proxyAddr: string;
  apiAddr: string;
  addrFile: string;
  extraArgs: readonly string[];
  /** Ask the instance to stop when its stdin closes (see stopsByStdin). */
  exitOnStdinClose?: boolean;
}

/**
 * stopsByStdin reports whether the extension stops an instance it started
 * by closing its stdin rather than with SIGTERM: on Windows, where Node's
 * kill() is TerminateProcess and the instance could write no HAR.
 */
export function stopsByStdin(platform: string): boolean {
  return platform === 'win32';
}

/** runArgs is the command line of an instance the extension starts. */
export function runArgs(o: RunOptions): string[] {
  return [
    'run',
    '--proxy-addr',
    o.proxyAddr,
    '--api-addr',
    o.apiAddr,
    '--addr-file',
    o.addrFile,
    ...(o.exitOnStdinClose ? ['--exit-on-stdin-close'] : []),
    ...o.extraArgs,
  ];
}

export const shells = ['sh', 'fish', 'powershell', 'dotenv', 'json'] as const;
export type Shell = (typeof shells)[number];

export interface EnvOptions {
  shell: Shell;
  proxyLoopback: boolean;
}

/**
 * envArgs asks `peeling-machine env` for an instance's variables: through
 * its address file when it has one, else through the addresses run's
 * defaults describe. Never --with-token: the token stays out of the
 * variables the extension hands to programs and the clipboard.
 */
export function envArgs(c: Candidate, o: EnvOptions): string[] {
  const args = ['env', '--shell', o.shell];
  if (c.addrFile) {
    args.push('--addr-file', c.addrFile);
  } else {
    args.push('--proxy-addr', c.addrs.proxy, '--ca-dir', c.addrs.ca_dir);
    if (c.addrs.api) args.push('--api-addr', c.addrs.api);
  }
  if (o.proxyLoopback) args.push('--proxy-loopback');
  return args;
}

export interface BinaryDeps {
  platform: NodeJS.Platform;
  /** $PATH (Path on Windows). */
  pathEnv: string;
  /** %PATHEXT% on Windows. */
  pathExt: string;
  home: string;
  isExecutable(file: string): Promise<boolean>;
}

export const binaryName = 'peeling-machine';

/**
 * resolveBinary finds the binary: the configured path (~ expanded, a bare
 * name looked up on PATH), else `peeling-machine` on PATH. It returns the
 * absolute path, or an Error saying what to set.
 */
export async function resolveBinary(setting: string, d: BinaryDeps): Promise<string | Error> {
  const configured = setting.trim();
  let want = configured || binaryName;
  if (want === '~' || want.startsWith('~/') || want.startsWith('~\\')) {
    want = path.join(d.home, want.slice(1));
  }
  const p = d.platform === 'win32' ? path.win32 : path.posix;
  const hasDir = want.includes('/') || (d.platform === 'win32' && want.includes('\\'));
  if (hasDir) {
    if (!p.isAbsolute(want)) {
      return new Error(`peelingMachine.binaryPath must be an absolute path (got ${configured})`);
    }
    for (const f of withExts(want, d)) {
      if (await d.isExecutable(f)) return f;
    }
    return new Error(`peelingMachine.binaryPath: ${want} is not an executable file`);
  }
  const sep = d.platform === 'win32' ? ';' : ':';
  for (const dir of d.pathEnv.split(sep)) {
    if (!dir || !p.isAbsolute(dir)) continue; // a relative PATH entry would run what a workspace put there
    for (const f of withExts(p.join(dir, want), d)) {
      if (await d.isExecutable(f)) return f;
    }
  }
  return new Error(
    configured
      ? `${want} was not found on PATH; set peelingMachine.binaryPath to its absolute path`
      : `${binaryName} was not found on PATH. Install it (go build -o ~/bin/peeling-machine ./cmd/peeling-machine in the repository) or set peelingMachine.binaryPath`,
  );
}

function withExts(file: string, d: BinaryDeps): string[] {
  if (d.platform !== 'win32') return [file];
  if (/\.[^\\/.]+$/.test(file)) return [file];
  const exts = (d.pathExt || '.EXE;.CMD;.BAT;.COM').split(';').filter(Boolean);
  return exts.map((e) => file + e.toLowerCase());
}
