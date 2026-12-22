// Routing debug sessions and new terminals through the running instance,
// with the variables `peeling-machine env --shell json` printed for it.
// Both are off by default and switch off when the instance stops.

import * as vscode from 'vscode';
import { LaunchConfig, routeLaunchConfig } from './envmerge';
import { State, Supervisor } from './supervisor';

export class DebugRouting implements vscode.DebugConfigurationProvider {
  constructor(
    private readonly sup: Supervisor,
    private readonly log: (l: string) => void,
  ) {}

  resolveDebugConfigurationWithSubstitutedVariables(
    _folder: vscode.WorkspaceFolder | undefined,
    config: vscode.DebugConfiguration,
  ): vscode.DebugConfiguration {
    if (!vscode.workspace.getConfiguration('peelingMachine').get<boolean>('routeDebugSessions', false)) return config;
    const st = this.sup.current();
    if (st.status !== 'running') return config;
    const name = config.name || config.type;
    if (st.vars instanceof Error) {
      this.log(`debug session "${name}" not routed: ${st.vars.message}`);
      return config;
    }
    const r = routeLaunchConfig(config as LaunchConfig, st.vars, process.platform);
    if (!r.routed) {
      this.log(`debug session "${name}" not routed: ${r.reason}`);
      return config;
    }
    const kept = r.kept.length ? ` (its own ${r.kept.join(', ')} kept)` : '';
    this.log(`debug session "${name}" routed through ${st.candidate.addrs.proxy_url}${kept}`);
    return r.config as vscode.DebugConfiguration;
  }
}

/** TerminalRouting keeps the extension's environment collection in step with the state and the setting. */
export class TerminalRouting {
  constructor(
    private readonly env: vscode.GlobalEnvironmentVariableCollection,
    private readonly log: (l: string) => void,
  ) {
    // Never carried over to a VS Code session in which nothing runs.
    env.persistent = false;
  }

  update(st: State): void {
    const on = vscode.workspace.getConfiguration('peelingMachine').get<boolean>('routeTerminals', false);
    this.env.clear();
    if (!on || st.status !== 'running') return;
    if (st.vars instanceof Error) {
      this.log(`terminals not routed: ${st.vars.message}`);
      return;
    }
    for (const [k, v] of Object.entries(st.vars)) this.env.replace(k, v);
    this.env.description = vscode.l10n.t('Peeling Machine: proxy {0} and its CA', st.candidate.addrs.proxy_url);
    this.log(`new terminals routed through ${st.candidate.addrs.proxy_url}`);
  }
}
