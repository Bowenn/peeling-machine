// The integration suite, run inside VS Code by runTest.ts. One sequential
// story: start an instance, route a real Node debug session through it,
// look at and replay what it captured, stop it cleanly, then attach to an
// instance started outside VS Code and detach from it.

import * as assert from 'node:assert/strict';
import { ChildProcess, spawn } from 'node:child_process';
import * as fs from 'node:fs';
import * as http from 'node:http';
import * as path from 'node:path';
import * as vscode from 'vscode';
import { Addrs } from '../addrs';
import { Exchange, Page } from '../exchange';
import type { Exports } from '../extension';

const bin = process.env.PM_TEST_BINARY!;
const work = process.env.PM_TEST_WORK!;
const online = process.env.PM_TEST_ONLINE === '1';

async function waitFor<T>(what: string, f: () => T | undefined | Promise<T | undefined>, ms = 15_000): Promise<T> {
  const deadline = Date.now() + ms;
  for (;;) {
    const v = await f();
    if (v !== undefined && v !== false) return v as T;
    if (Date.now() > deadline) throw new Error(`timed out waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 100));
  }
}

function alive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

async function step(name: string, f: () => Promise<void>): Promise<void> {
  const t = Date.now();
  try {
    await f();
    console.log(`  ✓ ${name} (${Date.now() - t} ms)`);
  } catch (e) {
    console.log(`  ✗ ${name}`);
    throw e;
  }
}

/** debug runs fetch.js under the Node debugger and returns the configuration it ran with. */
async function debug(urls: string[]): Promise<vscode.DebugConfiguration> {
  const folder = vscode.workspace.workspaceFolders![0];
  let config: vscode.DebugConfiguration | undefined;
  let output = '';
  const started = vscode.debug.onDidStartDebugSession((s) => (config ??= s.configuration));
  const tracker = vscode.debug.registerDebugAdapterTrackerFactory('*', {
    createDebugAdapterTracker: () => ({
      onDidSendMessage: (m: { type?: string; event?: string; body?: { output?: string } }) => {
        if (m.type === 'event' && m.event === 'output' && m.body?.output) output += m.body.output;
      },
    }),
  });
  const ended = new Promise<void>((r) => {
    const d = vscode.debug.onDidTerminateDebugSession(() => {
      d.dispose();
      r();
    });
  });
  try {
    const ok = await vscode.debug.startDebugging(folder, {
      type: 'node',
      request: 'launch',
      name: 'pm-test',
      program: path.join(folder.uri.fsPath, 'fetch.js'),
      args: urls,
      console: 'internalConsole',
      env: { PM_OWN: '1', NO_PROXY: 'internal.example' },
    });
    assert.ok(ok, 'startDebugging');
    await Promise.race([ended, new Promise((_, rej) => setTimeout(() => rej(new Error('debug session did not end')), 30_000))]);
  } finally {
    started.dispose();
    tracker.dispose();
  }
  console.log(output.trim().split('\n').filter((l) => l.includes('PM-TEST')).map((l) => '      ' + l).join('\n'));
  assert.ok(!output.includes('PM-TEST failed'), `debuggee failed:\n${output}`);
  return config!;
}

export async function run(): Promise<void> {
  const ext = vscode.extensions.getExtension<Exports>('peeling-machine.peeling-machine');
  assert.ok(ext, 'extension found');
  const api = await ext.activate();
  const sup = api.supervisor;
  const cfg = vscode.workspace.getConfiguration('peelingMachine');
  const har = path.join(work, 'out', 'vscode.har');

  // A loopback origin for the debuggee: loopback goes through the proxy
  // with proxyLoopback on.
  const origin = http.createServer((req, res) => {
    res.setHeader('Content-Type', 'application/json');
    res.end(JSON.stringify({ path: req.url, via: req.headers['via'] ?? null }));
  });
  await new Promise<void>((r) => origin.listen(0, '127.0.0.1', r));
  const originUrl = `http://127.0.0.1:${(origin.address() as { port: number }).port}/hello?x=1`;

  try {
    await step('settings', async () => {
      await cfg.update('binaryPath', bin, vscode.ConfigurationTarget.Global);
      await cfg.update('extraArgs', ['--ephemeral-ca', '--har', har], vscode.ConfigurationTarget.Global);
      await cfg.update('attachDefault', false, vscode.ConfigurationTarget.Global);
      await cfg.update('proxyLoopback', true, vscode.ConfigurationTarget.Global);
      await cfg.update('routeTerminals', true, vscode.ConfigurationTarget.Global);
      assert.equal(sup.current().status, 'stopped');
    });

    let addrs: Addrs | undefined;
    await step('start spawns an instance on free ports', async () => {
      await vscode.commands.executeCommand('peelingMachine.start');
      const st = sup.current();
      assert.equal(st.status, 'running');
      if (st.status !== 'running') return;
      assert.ok(st.spawnedHere);
      assert.equal(st.candidate.source, 'own');
      addrs = st.candidate.addrs;
      assert.ok(fs.existsSync(sup.ownAddrFile), 'address file written');
      assert.ok(!(st.vars instanceof Error), `vars: ${st.vars instanceof Error ? st.vars.message : ''}`);
      assert.notEqual(addrs.proxy, '127.0.0.1:0');
      assert.match(addrs.ca_dir, /peeling-machine-ca-/);
    });
    const a = addrs!;

    await step('new terminals get the variables', async () => {
      assert.equal(api.terminalEnv.get('HTTPS_PROXY')?.value, a.proxy_url);
      assert.equal(api.terminalEnv.get('NODE_EXTRA_CA_CERTS')?.value, a.ca_cert);
      assert.equal(api.terminalEnv.get('PEELING_MACHINE_API_TOKEN'), undefined);
    });

    await step('a debug session is left alone while routing is off', async () => {
      const c = await debug([]);
      assert.equal(c.env.HTTPS_PROXY, undefined);
      assert.equal(c.env.NO_PROXY, 'internal.example');
    });

    await step('a routed debug session goes through the proxy', async () => {
      await cfg.update('routeDebugSessions', true, vscode.ConfigurationTarget.Global);
      const urls = [originUrl];
      if (online) urls.push('https://example.com/');
      const c = await debug(urls);
      assert.equal(c.env.HTTPS_PROXY, a.proxy_url);
      assert.equal(c.env.NODE_USE_ENV_PROXY, '1');
      assert.equal(c.env.PM_OWN, '1');
      assert.equal(c.env.NO_PROXY, 'internal.example'); // proxyLoopback: nothing of ours added
      assert.equal(c.env.PEELING_MACHINE_API_TOKEN, undefined);
    });

    const st = sup.current();
    assert.equal(st.status, 'running');
    if (st.status !== 'running') return;
    let captured: Exchange | undefined;
    await step('the request was captured', async () => {
      const page = await waitFor('the capture', async () => {
        const p = await st.client.json<Page>('GET', '/api/exchanges', { query: 'path:/hello', bodies: 0 });
        return p.exchanges.find((e) => e.state === 'done');
      });
      captured = page;
      assert.equal(page.status, 200);
      if (online) {
        const p = await st.client.json<Page>('GET', '/api/exchanges', { host: 'example.com', bodies: 0 });
        assert.equal(p.exchanges[0]?.status, 200, 'HTTPS through the proxy, trusted via NODE_EXTRA_CA_CERTS');
        assert.equal(p.exchanges[0]?.scheme, 'https');
      }
    });

    await step('the tree lists it, filtered on the server', async () => {
      api.exchanges.setFilter('path:/hello');
      await api.exchanges.refresh(true);
      const items = api.exchanges.getChildren();
      assert.ok(items.length >= 1);
      assert.ok(items.every((i) => (i.exchange.path ?? '').startsWith('/hello')));
      assert.match(String(items[0].label), /^GET 127\.0\.0\.1:\d+\/hello\?x=1$/);
      api.exchanges.setFilter('');
    });

    await step('open exchange shows it as a document', async () => {
      await vscode.commands.executeCommand('peelingMachine.openExchange', captured!.id);
      const text = await waitFor('the document', () => vscode.window.activeTextEditor?.document.getText());
      assert.match(text, /GET http:\/\/127\.0\.0\.1:\d+\/hello\?x=1/);
      assert.match(text, /HTTP 200/);
      assert.match(text, /"path": "\/hello\?x=1"/);
    });

    await step('replay resends it', async () => {
      void vscode.commands.executeCommand('peelingMachine.replay', captured!.id); // ends with a message nobody closes
      const r = await waitFor('the replay', async () => {
        const p = await st.client.json<Page>('GET', '/api/exchanges', { query: 'path:/hello', bodies: 0 });
        // Listed as soon as it starts: wait until it is done.
        return p.exchanges.find((e) => e.replay_of === captured!.id && e.state === 'done');
      });
      assert.equal(r.status, 200);
    });

    await step('stop shuts it down cleanly and turns routing off', async () => {
      const pid = a.pid!;
      await vscode.commands.executeCommand('peelingMachine.stop');
      assert.equal(sup.current().status, 'stopped');
      await waitFor('the process to exit', () => !alive(pid));
      assert.ok(fs.existsSync(har), 'HAR written on SIGTERM');
      const entries = JSON.parse(fs.readFileSync(har, 'utf8')).log.entries as unknown[];
      assert.ok(entries.length >= 2, `HAR has ${entries.length} entries`);
      assert.ok(!fs.existsSync(sup.ownAddrFile), 'address file removed');
      assert.ok(!fs.existsSync(a.ca_dir), 'ephemeral CA removed');
      assert.equal(api.terminalEnv.get('HTTPS_PROXY'), undefined);
      const c = await debug([]);
      assert.equal(c.env.HTTPS_PROXY, undefined);
    });

    await step('attach to an instance started outside VS Code, then detach', async () => {
      const file = path.join(work, 'outside.json');
      const child: ChildProcess = spawn(
        bin,
        ['run', '--ephemeral-ca', '--proxy-addr', '127.0.0.1:0', '--api-addr', '127.0.0.1:0', '--addr-file', file],
        { stdio: 'ignore' },
      );
      try {
        await waitFor('the outside instance', () => fs.existsSync(file));
        await cfg.update('addrFile', file, vscode.ConfigurationTarget.Global);
        await vscode.commands.executeCommand('peelingMachine.start');
        const s = sup.current();
        assert.equal(s.status, 'running');
        if (s.status !== 'running') return;
        assert.equal(s.candidate.source, 'setting');
        assert.equal(s.spawnedHere, false);
        assert.equal(await sup.stop(), 'detached');
        assert.ok(alive(child.pid!), 'left running');
      } finally {
        child.kill('SIGTERM');
        await cfg.update('addrFile', undefined, vscode.ConfigurationTarget.Global);
      }
    });

    await step('a missing binary is a clear error', async () => {
      await cfg.update('binaryPath', path.join(work, 'nope'), vscode.ConfigurationTarget.Global);
      await assert.rejects(sup.start({
        binaryPath: path.join(work, 'nope'),
        proxyAddr: '127.0.0.1:0',
        apiAddr: '127.0.0.1:0',
        extraArgs: [],
        addrFile: '',
        attachDefault: false,
        allowNonLoopback: false,
        proxyLoopback: false,
      }), /not an executable file/);
      assert.equal(sup.current().status, 'stopped');
    });
  } finally {
    origin.close();
    await sup.dispose();
  }
}
