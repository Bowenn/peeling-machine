// The Exchanges view: the newest exchanges of the running instance,
// filtered on the server with the GUI's query syntax, and the read-only
// documents an exchange opens as.

import * as vscode from 'vscode';
import { ApiClient, ApiError } from './api';
import { description, Exchange, kindOf, label, Page, render, replayable, Tone, tone } from './exchange';

const toneIcon: Record<Tone, [string, string | undefined]> = {
  ok: ['pass', 'testing.iconPassed'],
  redirect: ['arrow-right', 'charts.blue'],
  client: ['warning', 'list.warningForeground'],
  server: ['error', 'list.errorForeground'],
  failed: ['circle-slash', 'list.errorForeground'],
  live: ['loading~spin', undefined],
  stream: ['plug', 'charts.purple'],
};

export class ExchangeItem extends vscode.TreeItem {
  constructor(readonly exchange: Exchange) {
    super(label(exchange), vscode.TreeItemCollapsibleState.None);
    this.id = String(exchange.id);
    this.description = description(exchange);
    const [icon, color] = toneIcon[tone(exchange)];
    this.iconPath = new vscode.ThemeIcon(icon, color ? new vscode.ThemeColor(color) : undefined);
    this.contextValue = replayable(exchange) ? 'exchange.replayable' : 'exchange';
    this.tooltip = tooltip(exchange);
    this.command = { command: 'peelingMachine.openExchange', title: vscode.l10n.t('Open'), arguments: [exchange.id] };
  }
}

function tooltip(e: Exchange): vscode.MarkdownString {
  const md = new vscode.MarkdownString();
  md.appendMarkdown(`**#${e.id}** · ${kindOf(e)} · ${new Date(e.started_at).toLocaleString()}\n\n`);
  md.appendCodeblock(label(e), 'text');
  const d = description(e);
  if (d) md.appendMarkdown(d.replace(/[\\`*_{}[\]()#+\-.!|<>]/g, '\\$&'));
  if (e.error) md.appendMarkdown('\n\n' + vscode.l10n.t('error: {0}', e.error.replace(/[\\`*_{}[\]()#+\-.!|<>]/g, '\\$&')));
  return md;
}

export class ExchangesProvider implements vscode.TreeDataProvider<ExchangeItem> {
  private readonly changed = new vscode.EventEmitter<void>();
  readonly onDidChangeTreeData = this.changed.event;
  private client: ApiClient | undefined;
  private items: ExchangeItem[] = [];
  private query = '';
  private timer: NodeJS.Timeout | undefined;
  private inFlight: Promise<void> | undefined;
  private again = false;
  private forceList = false;
  view: vscode.TreeView<ExchangeItem> | undefined;
  /** total: every exchange of the instance; matched: what the filter matches. */
  counts: { total?: number; matched?: number } = {};
  private readonly countsChanged = new vscode.EventEmitter<void>();
  readonly onDidChangeCounts = this.countsChanged.event;

  constructor(private readonly limit: () => number) {}

  get filter(): string {
    return this.query;
  }

  setClient(c: ApiClient | undefined): void {
    this.client = c;
    this.items = [];
    this.counts = {};
    this.changed.fire();
    this.countsChanged.fire();
    if (c) this.schedule(0);
    else this.setMessage(undefined);
  }

  setFilter(q: string): void {
    this.query = q.trim();
    void vscode.commands.executeCommand('setContext', 'peelingMachine.filtered', this.query !== '');
    this.schedule(0);
  }

  getTreeItem(e: ExchangeItem): vscode.TreeItem {
    return e;
  }

  getChildren(parent?: ExchangeItem): ExchangeItem[] {
    return parent ? [] : this.items;
  }

  getParent(): undefined {
    return undefined;
  }

  /** schedule refreshes after ms, merging the calls that come in meanwhile (live traffic). */
  schedule(ms = 400): void {
    if (this.timer) return;
    this.timer = setTimeout(() => {
      this.timer = undefined;
      void this.refresh();
    }, ms);
  }

  /** refresh reloads now; force also loads the list while the view is hidden (the Refresh command). */
  async refresh(force = false): Promise<void> {
    if (force) this.forceList = true;
    if (this.inFlight) {
      this.again = true;
      return this.inFlight;
    }
    this.inFlight = this.load().finally(() => {
      this.inFlight = undefined;
      if (this.again) {
        this.again = false;
        this.schedule(0);
      }
    });
    return this.inFlight;
  }

  private async load(): Promise<void> {
    const c = this.client;
    if (!c) return;
    try {
      const all = await c.json<Page>('GET', '/api/exchanges', { limit: 1, bodies: 0 });
      let page: Page = all;
      // The list is only fetched while someone can see it; the count always.
      const listIt = this.forceList || this.view?.visible !== false;
      this.forceList = false;
      if (listIt) {
        page = await c.json<Page>('GET', '/api/exchanges', { limit: this.limit(), bodies: 0, query: this.query || undefined });
        if (c !== this.client) return;
        this.items = page.exchanges.map((e) => new ExchangeItem(e));
        this.changed.fire();
      }
      this.counts = { total: all.total, matched: this.query ? page.total : undefined };
      this.countsChanged.fire();
      this.setMessage(this.query ? vscode.l10n.t('Filter: {0} ({1} matching)', this.query, page.total ?? page.exchanges.length) : undefined);
    } catch (e) {
      if (c !== this.client) return;
      if (e instanceof ApiError && e.status === 400 && this.query) {
        this.setMessage(vscode.l10n.t('Filter not valid: {0}', e.message));
      } else {
        this.setMessage(vscode.l10n.t('Could not list exchanges: {0}', (e as Error).message));
      }
    }
  }

  private setMessage(m: string | undefined): void {
    if (this.view) this.view.message = m;
  }

  dispose(): void {
    if (this.timer) clearTimeout(this.timer);
    this.changed.dispose();
    this.countsChanged.dispose();
  }
}

export const exchangeScheme = 'peeling-machine-exchange';

export function exchangeUri(id: number, title: string): vscode.Uri {
  const safe = title.replace(/[/\\?#%*:|"<>]/g, ' ').replace(/\s+/g, ' ').slice(0, 80).trim();
  return vscode.Uri.from({ scheme: exchangeScheme, path: `/${id} ${safe}`, query: `id=${id}` });
}

/**
 * Read-only documents of single exchanges (GET /api/exchanges/{id}?decode=1).
 * A document of an exchange still in flight is re-read as the view
 * refreshes; every open one is re-read when the instance changes (ids
 * start again at 1 in a new ring store).
 */
export class ExchangeDocuments implements vscode.TextDocumentContentProvider {
  private readonly changed = new vscode.EventEmitter<vscode.Uri>();
  readonly onDidChange = this.changed.event;
  /** Open documents whose exchange was not done when last rendered. */
  private readonly live = new Map<string, vscode.Uri>();

  constructor(private readonly client: () => ApiClient | undefined) {}

  async provideTextDocumentContent(uri: vscode.Uri): Promise<string> {
    const id = Number(new URLSearchParams(uri.query).get('id'));
    const c = this.client();
    this.live.delete(uri.toString());
    if (!c) return vscode.l10n.t('Peeling Machine is not running.') + '\n';
    if (!Number.isInteger(id) || id <= 0) return vscode.l10n.t('Not an exchange: {0}', uri.toString()) + '\n';
    try {
      const e = await c.json<Exchange>('GET', `/api/exchanges/${id}`, { decode: 1 });
      if (e.state && e.state !== 'done') this.live.set(uri.toString(), uri);
      return render(e);
    } catch (e) {
      return vscode.l10n.t('Exchange #{0}: {1}', id, (e as Error).message) + '\n';
    }
  }

  private open(uri: vscode.Uri): boolean {
    return vscode.workspace.textDocuments.some((d) => d.uri.toString() === uri.toString());
  }

  /** refreshLive re-reads the open documents of exchanges in flight. */
  refreshLive(): void {
    for (const [k, uri] of this.live) {
      if (this.open(uri)) this.changed.fire(uri);
      else this.live.delete(k);
    }
  }

  /** instanceChanged re-reads every open exchange document. */
  instanceChanged(): void {
    for (const d of vscode.workspace.textDocuments) {
      if (d.uri.scheme === exchangeScheme) this.changed.fire(d.uri);
    }
  }

  dispose(): void {
    this.changed.dispose();
  }
}
