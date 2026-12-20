// Attach or spawn: which instance "Start" uses. No vscode import: the
// file system and the network come in as FindDeps, so the order and the
// refusals are unit-tested.

import { Addrs, defaultAddrs, nonLoopback, parseAddrs } from './addrs';

/**
 * Where an instance was found:
 * - setting: the address file named by peelingMachine.addrFile;
 * - own: the extension's own address file (an instance this or another
 *   VS Code window started);
 * - default: an instance on run's default addresses (127.0.0.1:8080 /
 *   :9090, ~/.peeling-machine) started outside VS Code.
 */
export type Source = 'setting' | 'own' | 'default';

export interface Candidate {
  source: Source;
  addrs: Addrs;
  /** The address file it was read from (absent for the default instance). */
  addrFile?: string;
}

export interface FindOptions {
  /** peelingMachine.addrFile, "" when unset. */
  addrFileSetting: string;
  /** The address file the extension's own instances write. */
  ownAddrFile: string;
  /** peelingMachine.attachDefault: look for an instance on run's defaults. */
  attachDefault: boolean;
  defaultProxyAddr: string;
  defaultApiAddr: string;
  defaultCaDir: string;
  /** peelingMachine.allowNonLoopback. */
  allowNonLoopback: boolean;
}

export interface FindDeps {
  /** The file's text, or undefined when it does not exist. */
  readFile(path: string): Promise<string | undefined>;
  exists(path: string): Promise<boolean>;
  /** Whether the instance answers: the proxy port accepts, the API is healthy. */
  probe(a: Addrs): Promise<boolean>;
  /**
   * Whether the API is the instance whose CA is in a.ca_cert: GET /api/ca
   * (public) returns the same certificate. The CA directory is private
   * (0700), so a process of another user squatting the port cannot pass
   * this, and the token is only sent once it has.
   */
  verify(a: Addrs): Promise<boolean>;
  /** Removes a stale own address file (an instance that died without cleaning up). */
  removeFile(path: string): Promise<void>;
}

export type FindResult =
  | { kind: 'attach'; candidate: Candidate; notes: string[] }
  | { kind: 'spawn'; notes: string[] };

/**
 * findInstance picks the instance to use, in order: the configured address
 * file, the extension's own, then run's defaults. The first one that
 * answers wins; otherwise the caller spawns one. notes says what was
 * skipped and why, for the output channel.
 */
export async function findInstance(o: FindOptions, d: FindDeps): Promise<FindResult> {
  const notes: string[] = [];

  const fromFile = async (source: Source, file: string): Promise<Candidate | undefined> => {
    const text = await d.readFile(file);
    if (text === undefined) {
      if (source === 'setting') notes.push(`${file}: no such address file`);
      return undefined;
    }
    let addrs: Addrs;
    try {
      addrs = parseAddrs(text, file);
    } catch (e) {
      notes.push((e as Error).message);
      if (source === 'own') await d.removeFile(file);
      return undefined;
    }
    return { source, addrs, addrFile: file };
  };

  const usable = async (c: Candidate | undefined): Promise<Candidate | undefined> => {
    if (!c) return undefined;
    const far = nonLoopback(c.addrs);
    if (far.length > 0 && !o.allowNonLoopback) {
      notes.push(
        `${describe(c)}: ${far.join(', ')} is not a loopback address; set peelingMachine.allowNonLoopback to use it`,
      );
      return undefined;
    }
    if (!c.addrs.api_url) {
      notes.push(`${describe(c)}: runs without an API`);
      return undefined;
    }
    if (!(await d.probe(c.addrs))) {
      notes.push(`${describe(c)}: not answering`);
      if (c.source === 'own' && c.addrFile) await d.removeFile(c.addrFile);
      return undefined;
    }
    if (!(await d.verify(c.addrs))) {
      notes.push(`${describe(c)}: the API on ${c.addrs.api_url} does not serve the CA in ${c.addrs.ca_cert}; not sending it the token`);
      return undefined;
    }
    return c;
  };

  if (o.addrFileSetting) {
    const c = await usable(await fromFile('setting', o.addrFileSetting));
    if (c) return { kind: 'attach', candidate: c, notes };
  }
  if (o.ownAddrFile !== o.addrFileSetting) {
    const c = await usable(await fromFile('own', o.ownAddrFile));
    if (c) return { kind: 'attach', candidate: c, notes };
  }
  if (o.attachDefault) {
    const addrs = defaultAddrs(o.defaultProxyAddr, o.defaultApiAddr, o.defaultCaDir);
    if (await d.exists(addrs.ca_cert)) {
      const c = await usable({ source: 'default', addrs });
      if (c) return { kind: 'attach', candidate: c, notes };
    }
  }
  return { kind: 'spawn', notes };
}

export function describe(c: Candidate): string {
  switch (c.source) {
    case 'setting':
      return `the instance in ${c.addrFile}`;
    case 'own':
      return `the instance started by VS Code (${c.addrs.proxy})`;
    case 'default':
      return `the instance on ${c.addrs.proxy}`;
  }
}
