// Starting, attaching to and stopping an instance. No vscode import: the
// settings and the log come in from extension.ts.

import { ChildProcess, execFile, spawn } from 'node:child_process';
import * as fs from 'node:fs/promises';
import { randomBytes } from 'node:crypto';
import * as net from 'node:net';
import * as os from 'node:os';
import * as path from 'node:path';
import * as tls from 'node:tls';
import { Addrs, dialAddr, parseAddrs, splitHostPort } from './addrs';
import { ApiClient } from './api';
import { checkExtraArgs, envArgs, resolveBinary, runArgs, Shell, stopsByStdin } from './args';
import { parseEnvJson, Vars } from './envmerge';
import { Candidate, describe, findInstance } from './instance';
import { LineBuffer, redact } from './redact';

export interface Settings {
  binaryPath: string;
  proxyAddr: string;
  apiAddr: string;
  extraArgs: string[];
  addrFile: string;
  attachDefault: boolean;
  allowNonLoopback: boolean;
  proxyLoopback: boolean;
}

export type State =
  | { status: 'stopped' }
  | { status: 'starting' }
  | { status: 'stopping' }
  | {
      status: 'running';
      candidate: Candidate;
      /** Started by this window: Stop terminates it, closing the window stops it. */
      spawnedHere: boolean;
      client: ApiClient;
      /** The routing variables, or the reason there are none. */
      vars: Vars | Error;
    };

/** How long a spawned instance may take to write its address file. */
const startTimeoutMs = 20_000;
/** How long Stop waits for a clean shutdown (HAR, SQLite queue) before SIGKILL. */
const stopTimeoutMs = 15_000;

export class Supervisor {
  private state: State = { status: 'stopped' };
  private child: ChildProcess | undefined;
  private listeners: ((s: State) => void)[] = [];
  private disposed = false;

  constructor(
    private readonly storageDir: string,
    private readonly log: (line: string) => void,
  ) {}

  get ownAddrFile(): string {
    return path.join(this.storageDir, 'instance.json');
  }

  current(): State {
    return this.state;
  }

  onChange(f: (s: State) => void): { dispose(): void } {
    this.listeners.push(f);
    return { dispose: () => (this.listeners = this.listeners.filter((l) => l !== f)) };
  }

  private set(s: State): void {
    this.state = s;
    for (const l of this.listeners) l(s);
  }

  /**
   * start attaches to a running instance or starts one (not with
   * attachOnly). Errors are thrown with a message for the user. It returns
   * whether an instance is now in use.
   */
  async start(s: Settings, attachOnly = false): Promise<boolean> {
    if (this.state.status !== 'stopped') return this.state.status === 'running';
    this.set({ status: 'starting' });
    try {
      const found = await findInstance(
        {
          // At activation (attachOnly) only an instance another window
          // started is picked up; the others wait for Start.
          addrFileSetting: attachOnly ? '' : expandHome(s.addrFile),
          ownAddrFile: this.ownAddrFile,
          attachDefault: attachOnly ? false : s.attachDefault,
          defaultProxyAddr: '127.0.0.1:8080',
          defaultApiAddr: '127.0.0.1:9090',
          defaultCaDir: path.join(os.homedir(), '.peeling-machine'),
          allowNonLoopback: s.allowNonLoopback,
        },
        {
          readFile: async (f) => {
            try {
              return await fs.readFile(f, 'utf8');
            } catch {
              return undefined;
            }
          },
          exists: async (f) => fs.access(f).then(
            () => true,
            () => false,
          ),
          probe,
          verify: verifyCa,
          removeFile: async (f) => {
            await fs.rm(f, { force: true });
          },
        },
      );
      for (const n of found.notes) this.log(n);
      if (found.kind === 'attach') {
        const c = found.candidate;
        this.log(`attached to ${describe(c)}; API ${c.addrs.api_url}`);
        await this.running(c, false, s);
        return true;
      }
      if (attachOnly) {
        this.set({ status: 'stopped' });
        return false;
      }
      await this.spawn(s);
      return true;
    } catch (e) {
      this.set({ status: 'stopped' });
      throw e;
    }
  }

  private async findBinary(s: Settings): Promise<string> {
    const b = await resolveBinary(s.binaryPath, {
      platform: process.platform,
      pathEnv: process.env.PATH ?? process.env.Path ?? '',
      pathExt: process.env.PATHEXT ?? '',
      home: os.homedir(),
      isExecutable: async (f) => {
        try {
          const st = await fs.stat(f);
          if (!st.isFile()) return false;
          if (process.platform === 'win32') return true;
          await fs.access(f, fs.constants.X_OK);
          return true;
        } catch {
          return false;
        }
      },
    });
    if (b instanceof Error) throw b;
    return b;
  }

  private async spawn(s: Settings): Promise<void> {
    const bad = checkExtraArgs(s.extraArgs);
    if (bad) throw new Error(bad);
    const bin = await this.findBinary(s);
    if (this.disposed) throw new Error('the extension is shutting down');
    await fs.mkdir(this.storageDir, { recursive: true, mode: 0o700 });
    const file = this.ownAddrFile;
    // The file is shared by every window; a leftover one (or a peer's) is
    // not removed here but told apart by its pid below.
    // On Windows the instance is stopped by closing its stdin (kill() would
    // be TerminateProcess: no HAR, no clean store close).
    const byStdin = stopsByStdin(process.platform);
    const args = runArgs({ proxyAddr: s.proxyAddr, apiAddr: s.apiAddr, addrFile: file, extraArgs: s.extraArgs, exitOnStdinClose: byStdin });
    this.log(`starting ${bin} ${args.join(' ')}`);
    const child = spawn(bin, args, { stdio: [byStdin ? 'pipe' : 'ignore', 'pipe', 'pipe'], windowsHide: true });
    child.stdin?.on('error', () => {}); // EPIPE once the child is gone
    this.child = child;
    const tail: string[] = [];
    for (const stream of [child.stdout, child.stderr]) {
      const lb = new LineBuffer();
      stream?.setEncoding('utf8');
      stream?.on('data', (c: string) => {
        for (const l of lb.push(c)) {
          const r = redact(l);
          tail.push(r);
          if (tail.length > 20) tail.shift();
          this.log(r);
        }
      });
      stream?.on('end', () => lb.flush().forEach((l) => this.log(redact(l))));
    }
    const exited = new Promise<number | string>((resolve) => {
      child.on('error', (e) => resolve(e.message));
      child.on('exit', (code, sig) => resolve(sig ?? code ?? 0));
    });
    exited.then((how) => {
      this.log(`peeling-machine exited (${how})`);
      // A child killed by a failed start must not stop a newer instance.
      if (this.child !== child) return;
      this.child = undefined;
      const st = this.state;
      if (st.status === 'running' && st.spawnedHere && st.candidate.addrs.pid === child.pid) this.set({ status: 'stopped' });
    });

    const exitedEarly = exited.then((how) => {
      throw new Error(`peeling-machine exited before it was ready (${how})${tail.length ? ': ' + tail[tail.length - 1] : ''}`);
    });
    exitedEarly.catch(() => {}); // a later exit is handled above, not here
    const addrs = await Promise.race([waitForAddrFile(file, startTimeoutMs, child.pid), exitedEarly]).catch((e) => {
      child.kill('SIGKILL');
      throw e;
    });
    const c: Candidate = { source: 'own', addrs, addrFile: file };
    this.log(`started: proxy ${addrs.proxy_url}, API ${addrs.api_url}`);
    try {
      await this.running(c, true, s);
    } catch (e) {
      // Never leave an instance behind that the UI says is not running.
      await terminate(child, this.log);
      throw e;
    }
  }

  private async running(c: Candidate, spawnedHere: boolean, s: Settings): Promise<void> {
    const client = new ApiClient(c.addrs.api_url!, c.addrs.token_file!);
    // Fails early, with the reason, when the token file is unreadable.
    await client.json('GET', '/api/exchanges', { limit: 1, bodies: 0 });
    const vars = await this.loadVars(c, s).catch((e: Error) => e);
    if (vars instanceof Error) this.log(`routing variables unavailable: ${vars.message}`);
    this.set({ status: 'running', candidate: c, spawnedHere, client, vars });
  }

  /** loadVars runs `peeling-machine env --shell json` for the running instance. */
  private async loadVars(c: Candidate, s: Settings): Promise<Vars> {
    const out = await this.envOutput(c, s, 'json');
    return parseEnvJson(out);
  }

  /** reloadVars recomputes the routing variables (after peelingMachine.proxyLoopback changed). */
  async reloadVars(s: Settings): Promise<void> {
    const st = this.state;
    if (st.status !== 'running') return;
    const vars = await this.loadVars(st.candidate, s).catch((e: Error) => e);
    if (this.state === st) this.set({ ...st, vars });
  }

  /** envOutput is `peeling-machine env` in a shell's syntax, for the clipboard. */
  async envOutput(c: Candidate, s: Settings, shell: Shell): Promise<string> {
    const bin = await this.findBinary(s);
    const args = envArgs(c, { shell, proxyLoopback: s.proxyLoopback });
    return new Promise((resolve, reject) => {
      execFile(bin, args, { timeout: 10_000, windowsHide: true, maxBuffer: 1024 * 1024 }, (err, stdout, stderr) => {
        if (err) reject(new Error(redact(String(stderr).trim() || err.message)));
        else resolve(String(stdout));
      });
    });
  }

  /**
   * stop ends the instance when the extension started it (this window, or
   * another one through the shared address file): SIGTERM, so it writes
   * its HAR and closes its store, then SIGKILL after stopTimeoutMs. On
   * Windows this window's own instance is stopped by closing its stdin
   * instead; another window's can only be terminated there. An instance
   * started outside VS Code is only detached from.
   */
  async stop(): Promise<'stopped' | 'detached' | 'none'> {
    const st = this.state;
    if (st.status !== 'running') return 'none';
    this.set({ status: 'stopping' });
    try {
      if (st.spawnedHere && this.child) {
        await terminate(this.child, this.log);
        return 'stopped';
      }
      if (st.candidate.source === 'own' && st.candidate.addrs.pid && (await probe(st.candidate.addrs))) {
        await terminatePid(st.candidate.addrs.pid, st.candidate.addrs, this.log);
        return 'stopped';
      }
      this.log(`detached from ${describe(st.candidate)} (not started by VS Code, left running)`);
      return 'detached';
    } finally {
      this.set({ status: 'stopped' });
    }
  }

  /** lost is called when the live stream ended: the instance may be gone. */
  async checkAlive(): Promise<boolean> {
    const st = this.state;
    if (st.status !== 'running') return false;
    if ((await probe(st.candidate.addrs)) && (await verifyCa(st.candidate.addrs))) return true;
    if (this.state === st) {
      this.log(`${describe(st.candidate)} stopped answering`);
      this.set({ status: 'stopped' });
    }
    return false;
  }

  /** dispose stops an instance this window started (VS Code closing or the extension unloading). */
  async dispose(): Promise<void> {
    this.disposed = true;
    const st = this.state;
    if (st.status === 'running' && st.spawnedHere) await this.stop();
    else if (this.child) await terminate(this.child, this.log);
  }
}

function expandHome(p: string): string {
  const t = p.trim();
  if (t === '~' || t.startsWith('~/') || t.startsWith('~\\')) return path.join(os.homedir(), t.slice(1));
  return t;
}

/** probe: the proxy port accepts a connection and the API answers /api/health. */
export async function probe(a: Addrs): Promise<boolean> {
  const hp = splitHostPort(dialAddr(a.proxy));
  if (!hp) return false;
  const ok = await new Promise<boolean>((resolve) => {
    const sock = net.connect({ host: hp.host, port: Number(hp.port) });
    const done = (v: boolean) => {
      sock.destroy();
      resolve(v);
    };
    sock.setTimeout(1500, () => done(false));
    sock.once('connect', () => done(true));
    sock.once('error', () => done(false));
  });
  if (!ok || !a.api_url) return ok;
  return new ApiClient(a.api_url, a.token_file ?? '').health();
}

/**
 * verifyCa checks that a is the instance whose CA is in a.ca_cert, before
 * the token is sent to it (see FindDeps.verify):
 *
 * 1. the proxy port proves it holds the CA's private key: after a CONNECT
 *    to a random *.invalid name it presents a certificate for that name
 *    signed by the CA (the proxy signs leaves before it dials anything, and
 *    a tunnel without a request records nothing). The key is 0600 in a
 *    0700 directory, so a process of another user that took the port
 *    cannot do this;
 * 2. the API serves the same CA (GET /api/ca, public), which keeps the
 *    token from a server that is not Peeling Machine at all.
 */
export async function verifyCa(a: Addrs): Promise<boolean> {
  if (!a.api_url) return false;
  let mine: string;
  try {
    mine = await fs.readFile(a.ca_cert, 'utf8');
  } catch {
    return false;
  }
  if (!mine.includes('BEGIN CERTIFICATE')) return false;
  if (!(await provesCaKey(a, mine))) return false;
  const served = await new ApiClient(a.api_url, '').publicText('/api/ca');
  return served !== undefined && served.trim() === mine.trim();
}

/** provesCaKey: step 1 of verifyCa. */
export function provesCaKey(a: Addrs, caPem: string, timeoutMs = 3000): Promise<boolean> {
  const hp = splitHostPort(dialAddr(a.proxy));
  if (!hp) return Promise.resolve(false);
  const name = `pm-check-${randomBytes(8).toString('hex')}.invalid`;
  return new Promise<boolean>((resolve) => {
    let settled = false;
    let tlsSock: tls.TLSSocket | undefined;
    const sock = net.connect({ host: hp.host, port: Number(hp.port) });
    const done = (ok: boolean) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      tlsSock?.destroy();
      sock.destroy();
      resolve(ok);
    };
    const timer = setTimeout(() => done(false), timeoutMs);
    sock.once('error', () => done(false));
    sock.once('connect', () => sock.write(`CONNECT ${name}:443 HTTP/1.1\r\nHost: ${name}:443\r\n\r\n`));
    let head = '';
    const onData = (c: Buffer) => {
      head += c.toString('latin1');
      const end = head.indexOf('\r\n\r\n');
      if (end < 0) {
        if (head.length > 4096) done(false);
        return;
      }
      sock.off('data', onData);
      if (!/^HTTP\/1\.[01] 200[ \r]/.test(head) || end + 4 !== head.length) return done(false);
      tlsSock = tls.connect({ socket: sock, servername: name, ca: [caPem], rejectUnauthorized: true, ALPNProtocols: ['http/1.1'] });
      tlsSock.once('secureConnect', () => done(tlsSock!.authorized));
      tlsSock.once('error', () => done(false));
    };
    sock.on('data', onData);
  });
}

/** waitForAddrFile waits for the address file the process pid writes. */
async function waitForAddrFile(file: string, timeoutMs: number, pid: number | undefined): Promise<Addrs> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const a = parseAddrs(await fs.readFile(file, 'utf8'), file);
      if (pid === undefined || a.pid === pid) return a;
    } catch {
      /* not there yet, or half a file from another writer */
    }
    await sleep(100);
  }
  throw new Error(`peeling-machine did not write ${file} within ${timeoutMs / 1000} s`);
}

function sleep(ms: number): Promise<void> {
  return new Promise((r) => setTimeout(r, ms));
}

async function terminate(child: ChildProcess, log: (l: string) => void): Promise<void> {
  if (child.exitCode !== null || child.signalCode !== null) return;
  const exited = new Promise<void>((r) => child.once('exit', () => r()));
  if (child.stdin) {
    // Started with --exit-on-stdin-close (Windows): closing the pipe is
    // the clean stop; kill('SIGTERM') would be TerminateProcess there.
    child.stdin.end();
  } else {
    child.kill('SIGTERM');
  }
  const t = setTimeout(() => {
    log(`peeling-machine did not stop within ${stopTimeoutMs / 1000} s; killing it`);
    child.kill('SIGKILL');
  }, stopTimeoutMs);
  await exited;
  clearTimeout(t);
}

async function terminatePid(pid: number, a: Addrs, log: (l: string) => void): Promise<void> {
  try {
    process.kill(pid, 'SIGTERM');
  } catch (e) {
    log(`could not signal process ${pid}: ${(e as Error).message}`);
    return;
  }
  const deadline = Date.now() + stopTimeoutMs;
  while (Date.now() < deadline) {
    if (!(await probe(a))) {
      // Give it a moment to finish writing files after closing its ports.
      for (let i = 0; i < 50; i++) {
        try {
          process.kill(pid, 0);
        } catch {
          return;
        }
        await sleep(100);
      }
      return;
    }
    await sleep(200);
  }
  log(`process ${pid} did not stop within ${stopTimeoutMs / 1000} s; killing it`);
  try {
    process.kill(pid, 'SIGKILL');
  } catch {
    /* gone */
  }
}
