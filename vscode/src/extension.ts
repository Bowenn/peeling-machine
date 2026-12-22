// The Peeling Machine extension: start or attach to an instance, show its
// exchanges, replay and filter them through the API, open the GUI in the
// browser, and route debug sessions and terminals through the proxy.
//
// The GUI is opened in the external browser (vscode.env.openExternal), not
// in a webview: a webview embeds it in a cross-site iframe, where the API
// neither sets nor accepts its session cookie (internal/api/auth.go), and
// the token must never reach a webview. See README.md, "The GUI".

import * as os from 'node:os';
import * as vscode from 'vscode';
import { guiUrl, portOf } from './addrs';
import { ApiClient, ApiError, Stream } from './api';
import { Shell, shells } from './args';
import { Exchange, label } from './exchange';
import { Candidate } from './instance';
import { redact } from './redact';
import { DebugRouting, TerminalRouting } from './routing';
import { Settings, State, Supervisor } from './supervisor';
import { ExchangeDocuments, ExchangeItem, ExchangesProvider, exchangeScheme, exchangeUri } from './tree';

const recentKey = 'peelingMachine.recentFilters';

/** What activate returns: used by the integration tests only. */
export interface Exports {
  supervisor: Supervisor;
  exchanges: ExchangesProvider;
  terminalEnv: vscode.GlobalEnvironmentVariableCollection;
}

let supervisor: Supervisor | undefined;

export function activate(context: vscode.ExtensionContext): Exports {
  const out = vscode.window.createOutputChannel('Peeling Machine', { log: true });
  const log = (l: string) => out.info(redact(l));
  const sup = new Supervisor(context.globalStorageUri.fsPath, log);
  supervisor = sup;

  const cfg = () => vscode.workspace.getConfiguration('peelingMachine');
  const settings = (): Settings => ({
    binaryPath: cfg().get('binaryPath', ''),
    proxyAddr: cfg().get('proxyAddr', '127.0.0.1:0') || '127.0.0.1:0',
    apiAddr: cfg().get('apiAddr', '127.0.0.1:0') || '127.0.0.1:0',
    extraArgs: (cfg().get<unknown[]>('extraArgs', []) ?? []).filter((a): a is string => typeof a === 'string'),
    addrFile: cfg().get('addrFile', ''),
    attachDefault: cfg().get('attachDefault', true),
    allowNonLoopback: cfg().get('allowNonLoopback', false),
    proxyLoopback: cfg().get('proxyLoopback', false),
  });

  const docs = new ExchangeDocuments(() => {
    const st = sup.current();
    return st.status === 'running' ? st.client : undefined;
  });
  const exchanges = new ExchangesProvider(() => Math.min(2000, Math.max(10, cfg().get('listLimit', 200))));
  const view = vscode.window.createTreeView('peelingMachine.exchanges', { treeDataProvider: exchanges });
  exchanges.view = view;
  const terminals = new TerminalRouting(context.environmentVariableCollection, log);
  const status = vscode.window.createStatusBarItem('peelingMachine.status', vscode.StatusBarAlignment.Left, 50);
  status.name = 'Peeling Machine';
  status.command = 'peelingMachine.menu';

  context.subscriptions.push(
    out,
    docs,
    view,
    exchanges,
    status,
    vscode.workspace.registerTextDocumentContentProvider(exchangeScheme, docs),
    vscode.debug.registerDebugConfigurationProvider('*', new DebugRouting(sup, log)),
    view.onDidChangeVisibility((e) => e.visible && exchanges.schedule(0)),
  );

  // --- the live stream: counts, the tree, noticing that the instance went away
  // Reconnects back off from 1 s to 30 s (reset by an event); a 401 / 403
  // (the token changed under a running instance) is not retried.
  let live: Stream | undefined;
  let liveGen = 0;
  let backoff = 1000;
  const openLive = async (st: State, retry = false) => {
    const gen = ++liveGen;
    live?.close();
    live = undefined;
    if (st.status !== 'running') return;
    if (!retry) backoff = 1000;
    const again = () => {
      const wait = backoff;
      backoff = Math.min(backoff * 2, 30_000);
      setTimeout(() => gen === liveGen && void openLive(sup.current(), true), wait);
    };
    try {
      const s = await st.client.stream(
        '/api/stream?live=1',
        () => {
          backoff = 1000;
          exchanges.schedule();
        },
        (err) => {
          if (gen !== liveGen) return;
          if (err) log(`live stream ended: ${err.message}`);
          if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
            void vscode.window.showWarningMessage(
              vscode.l10n.t('Peeling Machine: the API refused the token ({0}); the Exchanges view no longer updates live. Stop and start again.', err.status),
            );
            return;
          }
          void sup.checkAlive().then((alive) => {
            if (alive && gen === liveGen) again();
          });
        },
      );
      if (gen === liveGen) live = s;
      else s.close();
    } catch (e) {
      log(`live stream: ${(e as Error).message}`);
      if (gen === liveGen) again();
    }
  };
  context.subscriptions.push({ dispose: () => (liveGen++, live?.close()) });

  const updateStatus = () => {
    const st = sup.current();
    const routing = [cfg().get('routeDebugSessions') ? '$(debug-alt)' : '', cfg().get('routeTerminals') ? '$(terminal)' : '']
      .filter(Boolean)
      .join('');
    switch (st.status) {
      case 'stopped':
        status.text = '$(circle-slash) Peeling Machine';
        status.tooltip = vscode.l10n.t('Peeling Machine is not running. Click for actions.');
        break;
      case 'starting':
      case 'stopping':
        status.text = `$(loading~spin) Peeling Machine`;
        status.tooltip = st.status === 'starting' ? vscode.l10n.t('Starting…') : vscode.l10n.t('Stopping…');
        break;
      case 'running': {
        const n = exchanges.counts.total;
        status.text = `$(radio-tower) :${portOf(st.candidate.addrs.proxy)}${n !== undefined ? ` · ${n}` : ''}${routing ? ' ' + routing : ''}`;
        const md = new vscode.MarkdownString();
        const who = st.spawnedHere ? vscode.l10n.t('started by this window') : describeInstance(st.candidate);
        md.appendMarkdown(vscode.l10n.t('**Peeling Machine** — {0}', who) + '\n\n');
        md.appendMarkdown(vscode.l10n.t('Proxy: `{0}`  \nAPI and GUI: `{1}`', st.candidate.addrs.proxy_url, st.candidate.addrs.api_url ?? '') + '\n\n');
        if (n !== undefined) md.appendMarkdown(vscode.l10n.t('Exchanges captured: {0}', n) + '\n\n');
        md.appendMarkdown(
          (cfg().get('routeDebugSessions') ? vscode.l10n.t('Debug sessions: routed') : vscode.l10n.t('Debug sessions: not routed')) +
            ' · ' +
            (cfg().get('routeTerminals') ? vscode.l10n.t('New terminals: routed') : vscode.l10n.t('New terminals: not routed')),
        );
        if (st.vars instanceof Error) md.appendMarkdown('\n\n' + vscode.l10n.t('Routing unavailable: {0}', st.vars.message));
        status.tooltip = md;
        break;
      }
    }
    status.show();
  };
  exchanges.onDidChangeCounts(() => {
    updateStatus();
    docs.refreshLive();
  });

  let shownClient: ApiClient | undefined;
  sup.onChange((st) => {
    void vscode.commands.executeCommand('setContext', 'peelingMachine.running', st.status === 'running');
    const client = st.status === 'running' ? st.client : undefined;
    // Only a new instance (or none) resets the view and the stream; a
    // change of the routing variables keeps them.
    if ((st.status === 'running' || st.status === 'stopped') && client !== shownClient) {
      shownClient = client;
      exchanges.setClient(client);
      docs.instanceChanged();
      void openLive(st);
    }
    terminals.update(st);
    updateStatus();
  });
  updateStatus();

  context.subscriptions.push(
    vscode.workspace.onDidChangeConfiguration((e) => {
      if (e.affectsConfiguration('peelingMachine.proxyLoopback')) {
        void sup.reloadVars(settings()).then(() => terminals.update(sup.current()));
      } else if (e.affectsConfiguration('peelingMachine.routeTerminals')) {
        terminals.update(sup.current());
      }
      if (e.affectsConfiguration('peelingMachine.listLimit')) exchanges.schedule(0);
      if (e.affectsConfiguration('peelingMachine')) updateStatus();
    }),
  );

  // --- commands
  const running = () => {
    const st = sup.current();
    if (st.status !== 'running') {
      void vscode.window.showWarningMessage(vscode.l10n.t('Peeling Machine is not running.'), vscode.l10n.t('Start or Attach')).then((a) => {
        if (a) void vscode.commands.executeCommand('peelingMachine.start');
      });
      return undefined;
    }
    return st;
  };

  const start = async () => {
    const now = sup.current().status;
    if (now === 'starting' || now === 'stopping') {
      void vscode.window.showInformationMessage(
        now === 'starting'
          ? vscode.l10n.t('Peeling Machine is starting; try again in a moment.')
          : vscode.l10n.t('Peeling Machine is stopping; try again in a moment.'),
      );
      return;
    }
    try {
      await vscode.window.withProgress(
        { location: vscode.ProgressLocation.Window, title: vscode.l10n.t('Peeling Machine: starting') },
        () => sup.start(settings()),
      );
    } catch (e) {
      const msg = redact((e as Error).message);
      log(`start failed: ${msg}`);
      const openSettings = vscode.l10n.t('Open Settings');
      const showLog = vscode.l10n.t('Show Log');
      const a = await vscode.window.showErrorMessage(vscode.l10n.t('Peeling Machine could not start: {0}', msg), openSettings, showLog);
      if (a === openSettings) void vscode.commands.executeCommand('workbench.action.openSettings', 'peelingMachine');
      if (a === showLog) out.show();
    }
  };

  const openExchange = async (arg?: unknown) => {
    const st = running();
    if (!st) return;
    let id = idOf(arg);
    if (id === undefined) {
      const v = await vscode.window.showInputBox({ prompt: vscode.l10n.t('Exchange id'), validateInput: validId });
      if (!v) return;
      id = Number(v.replace(/^#/, ''));
    }
    const item = exchanges.getChildren().find((i) => i.exchange.id === id);
    const doc = await vscode.workspace.openTextDocument(exchangeUri(id, item ? label(item.exchange) : 'exchange'));
    await vscode.window.showTextDocument(doc, { preview: true });
  };

  const replay = async (arg?: unknown) => {
    const st = running();
    if (!st) return;
    let id = idOf(arg) ?? (view.selection[0] ? view.selection[0].exchange.id : undefined);
    if (id === undefined || arg === undefined) {
      const v = await vscode.window.showInputBox({
        prompt: vscode.l10n.t('Replay exchange: id'),
        value: id !== undefined ? String(id) : '',
        validateInput: validId,
      });
      if (!v) return;
      id = Number(v.replace(/^#/, ''));
    }
    const path = `/api/exchanges/${id}/replay`;
    let ex: Exchange;
    try {
      ex = await st.client.json<Exchange>('POST', path);
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) {
        const a = await vscode.window.showWarningMessage(
          vscode.l10n.t("Exchange #{0}'s request body was cut at the capture cap. Replay only the captured part?", id),
          { modal: true },
          vscode.l10n.t('Replay Captured Part'),
        );
        if (!a) return;
        try {
          ex = await st.client.json<Exchange>('POST', path, { allow_truncated: 'true' });
        } catch (e2) {
          void vscode.window.showErrorMessage(vscode.l10n.t('Replay failed: {0}', (e2 as Error).message));
          return;
        }
      } else {
        void vscode.window.showErrorMessage(vscode.l10n.t('Replay failed: {0}', (e as Error).message));
        return;
      }
    }
    exchanges.schedule(0);
    const result = ex.error
      ? vscode.l10n.t('Replayed #{0} as #{1}, which failed: {2}', id, ex.id, ex.error)
      : vscode.l10n.t('Replayed #{0} as #{1}: {2}', id, ex.id, ex.status ?? '');
    const a = await vscode.window.showInformationMessage(result, vscode.l10n.t('Open'));
    if (a) await openExchange(ex.id);
  };

  const filter = async () => {
    const st = running();
    if (!st) return;
    const recent = context.globalState.get<string[]>(recentKey, []);
    const qp = vscode.window.createQuickPick();
    qp.title = vscode.l10n.t('Filter exchanges');
    qp.placeholder = vscode.l10n.t('GUI query syntax, e.g. {0}', 'host:*.example.com status:4xx,5xx method:POST');
    qp.value = exchanges.filter;
    qp.items = recent.map((q) => ({ label: q, description: vscode.l10n.t('recent') }));
    const picked = await new Promise<string | undefined>((resolve) => {
      qp.onDidAccept(() => {
        const sel = qp.selectedItems[0];
        resolve(sel && sel.label !== qp.value && qp.activeItems.includes(sel) ? sel.label : qp.value);
        qp.hide();
      });
      qp.onDidHide(() => resolve(undefined));
      qp.show();
    });
    qp.dispose();
    if (picked === undefined) return;
    const q = picked.trim();
    if (q) {
      try {
        await st.client.json('GET', '/api/exchanges', { limit: 1, bodies: 0, query: q });
      } catch (e) {
        void vscode.window.showErrorMessage(vscode.l10n.t('Filter not valid: {0}', (e as Error).message));
        return;
      }
      await context.globalState.update(recentKey, [q, ...recent.filter((r) => r !== q)].slice(0, 10));
    }
    exchanges.setFilter(q);
  };

  const openGui = async () => {
    const st = running();
    if (!st) return;
    // The GUI page needs no token from a loopback browser: a top-level
    // navigation gets the session cookie (internal/api/auth.go).
    // asExternalUri forwards the port when VS Code runs remotely. Only the
    // base goes through vscode.Uri: its toString() encodes the "=" of a
    // query and openExternal passes "&", "#" and "+" on raw, so the filter
    // is added to the string. openExternal opens a string as it is (its
    // implementation takes one); a Uri is the fallback.
    const base = await vscode.env.asExternalUri(vscode.Uri.parse(st.candidate.addrs.api_url! + '/'));
    const url = guiUrl(base.toString(true), exchanges.filter);
    try {
      await vscode.env.openExternal(url as unknown as vscode.Uri);
    } catch {
      await vscode.env.openExternal(vscode.Uri.parse(url));
    }
  };

  const copyEnv = async () => {
    const st = running();
    if (!st) return;
    const def: Shell = process.platform === 'win32' ? 'powershell' : (process.env.SHELL ?? '').endsWith('fish') ? 'fish' : 'sh';
    const pick = await vscode.window.showQuickPick(
      [def, ...shells.filter((s) => s !== def)].map((s) => ({ label: s, description: s === def ? vscode.l10n.t('your shell') : undefined })),
      { title: vscode.l10n.t('Copy the proxy and CA variables ({0})', 'peeling-machine env'), placeHolder: vscode.l10n.t('Format') },
    );
    if (!pick) return;
    try {
      const text = await sup.envOutput(st.candidate, settings(), pick.label as Shell);
      await vscode.env.clipboard.writeText(text);
      void vscode.window.showInformationMessage(
        vscode.l10n.t('Copied the {0} variables for {1} (without the API token).', pick.label, st.candidate.addrs.proxy_url),
      );
    } catch (e) {
      void vscode.window.showErrorMessage(`peeling-machine env: ${(e as Error).message}`);
    }
  };

  const openCaCert = async () => {
    const st = running();
    if (!st) return;
    const file = vscode.Uri.file(st.candidate.addrs.ca_cert);
    const pick = await vscode.window.showQuickPick(
      [
        { label: vscode.l10n.t('Open in Editor'), id: 'open' },
        { label: os.platform() === 'darwin' ? vscode.l10n.t('Reveal in Finder') : vscode.l10n.t('Reveal in File Manager'), id: 'reveal' },
        { label: vscode.l10n.t('Copy Path'), id: 'copy', description: file.fsPath },
      ],
      { title: vscode.l10n.t('The CA certificate (install it in a trust store to trust intercepted HTTPS)') },
    );
    if (pick?.id === 'open') await vscode.window.showTextDocument(file);
    else if (pick?.id === 'reveal') await vscode.commands.executeCommand('revealFileInOS', file);
    else if (pick?.id === 'copy') await vscode.env.clipboard.writeText(file.fsPath);
  };

  const toggle = async (key: 'routeDebugSessions' | 'routeTerminals') => {
    const on = !cfg().get<boolean>(key, false);
    await cfg().update(key, on, vscode.ConfigurationTarget.Global);
    const later = on && sup.current().status !== 'running';
    const debug = key === 'routeDebugSessions';
    const msg = !on
      ? debug
        ? vscode.l10n.t('Debug sessions are no longer routed through Peeling Machine.')
        : vscode.l10n.t('New terminals are no longer routed through Peeling Machine.')
      : later
        ? debug
          ? vscode.l10n.t('Debug sessions are routed through Peeling Machine once an instance runs.')
          : vscode.l10n.t('New terminals are routed through Peeling Machine once an instance runs.')
        : debug
          ? vscode.l10n.t('Debug sessions are routed through Peeling Machine.')
          : vscode.l10n.t('New terminals are routed through Peeling Machine.');
    void vscode.window.showInformationMessage(msg);
  };

  const menu = async () => {
    const st = sup.current();
    type Item = vscode.QuickPickItem & { cmd: string };
    const routeDebug = {
      label: `$(debug-alt) ${cfg().get('routeDebugSessions') ? vscode.l10n.t('Stop Routing Debug Sessions') : vscode.l10n.t('Route Debug Sessions')}`,
      cmd: 'peelingMachine.toggleDebugRouting',
    };
    const routeTerminals = {
      label: `$(terminal) ${cfg().get('routeTerminals') ? vscode.l10n.t('Stop Routing New Terminals') : vscode.l10n.t('Route New Terminals')}`,
      cmd: 'peelingMachine.toggleTerminalRouting',
    };
    const showLog = { label: `$(output) ${vscode.l10n.t('Show Log')}`, cmd: 'peelingMachine.showLog' };
    const items: Item[] =
      st.status === 'running'
        ? [
            { label: `$(link-external) ${vscode.l10n.t('Open GUI in Browser')}`, cmd: 'peelingMachine.openGui' },
            { label: `$(filter) ${vscode.l10n.t('Filter Exchanges…')}`, cmd: 'peelingMachine.filter' },
            { label: `$(debug-restart) ${vscode.l10n.t('Replay Exchange…')}`, cmd: 'peelingMachine.replay' },
            { label: `$(clippy) ${vscode.l10n.t('Copy Proxy Environment Variables…')}`, cmd: 'peelingMachine.copyEnv' },
            { label: `$(workspace-trusted) ${vscode.l10n.t('Open CA Certificate')}`, cmd: 'peelingMachine.openCaCert' },
            routeDebug,
            routeTerminals,
            showLog,
            st.spawnedHere || st.candidate.source === 'own'
              ? { label: `$(debug-stop) ${vscode.l10n.t('Stop')}`, cmd: 'peelingMachine.stop' }
              : { label: `$(debug-disconnect) ${vscode.l10n.t('Detach')}`, cmd: 'peelingMachine.stop' },
          ]
        : [{ label: `$(play) ${vscode.l10n.t('Start or Attach')}`, cmd: 'peelingMachine.start' }, routeDebug, routeTerminals, showLog];
    const pick = await vscode.window.showQuickPick(items, { title: 'Peeling Machine' });
    if (pick) await vscode.commands.executeCommand(pick.cmd);
  };

  const reg = (id: string, f: (...a: unknown[]) => unknown) => context.subscriptions.push(vscode.commands.registerCommand(id, f));
  reg('peelingMachine.start', start);
  reg('peelingMachine.stop', async () => {
    const r = await sup.stop();
    if (r === 'detached') {
      void vscode.window.showInformationMessage(vscode.l10n.t('Detached. That instance was not started by VS Code and keeps running.'));
    }
  });
  reg('peelingMachine.menu', menu);
  reg('peelingMachine.openGui', openGui);
  reg('peelingMachine.filter', filter);
  reg('peelingMachine.clearFilter', () => exchanges.setFilter(''));
  reg('peelingMachine.refresh', () => exchanges.refresh(true));
  reg('peelingMachine.openExchange', openExchange);
  reg('peelingMachine.replay', replay);
  reg('peelingMachine.copyEnv', copyEnv);
  reg('peelingMachine.openCaCert', openCaCert);
  reg('peelingMachine.toggleDebugRouting', () => toggle('routeDebugSessions'));
  reg('peelingMachine.toggleTerminalRouting', () => toggle('routeTerminals'));
  reg('peelingMachine.showLog', () => out.show());

  // An instance this or another window started is picked up at once;
  // anything else waits for Start (or peelingMachine.autoStart).
  if (cfg().get('autoStart', false)) void start();
  else void sup.start(settings(), true).catch((e: Error) => log(`attach: ${e.message}`));

  return { supervisor: sup, exchanges, terminalEnv: context.environmentVariableCollection };
}

export async function deactivate(): Promise<void> {
  await supervisor?.dispose();
}

function idOf(arg: unknown): number | undefined {
  if (typeof arg === 'number' && Number.isInteger(arg) && arg > 0) return arg;
  if (arg instanceof ExchangeItem) return arg.exchange.id;
  if (typeof arg === 'object' && arg !== null && typeof (arg as { id?: unknown }).id === 'number') return (arg as { id: number }).id;
  return undefined;
}

function validId(v: string): string | undefined {
  return /^#?[1-9]\d*$/.test(v.trim()) ? undefined : vscode.l10n.t('A positive exchange id, like 42');
}

/** describeInstance is instance.describe for people: translated (describe stays English for the log). */
function describeInstance(c: Candidate): string {
  switch (c.source) {
    case 'setting':
      return vscode.l10n.t('the instance in {0}', c.addrFile ?? '');
    case 'own':
      return vscode.l10n.t('the instance started by VS Code ({0})', c.addrs.proxy);
    case 'default':
      return vscode.l10n.t('the instance on {0}', c.addrs.proxy);
  }
}
