# VS Code

The Peeling Machine extension for VS Code starts an instance or attaches to a running one, lists and filters its exchanges in a view of its own, opens and replays them, opens the GUI in your browser, and can route debug sessions and new terminals through the proxy with the CA trusted. Its own reference, with every setting and the security details, is [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md).

## Install

The extension is not on the Marketplace; build it from the repository (with Node and pnpm):

```bash
cd vscode && pnpm install && pnpm run package      # peeling-machine.vsix
code --install-extension peeling-machine.vsix
```

It runs the `peeling-machine` binary from your `PATH`, or the one `peelingMachine.binaryPath` names ([Build](01-install.md#build)).

## Start, attach, stop

**Peeling Machine: Start or Attach** (also the status bar item and the Peeling Machine view) uses the first of these that answers:

1. the instance whose address file `peelingMachine.addrFile` names (one you started with `run --addr-file`);
2. an instance the extension started, in this or another VS Code window;
3. an instance on the defaults, `127.0.0.1:8080` / `127.0.0.1:9090` (`peelingMachine.attachDefault`, on by default);
4. otherwise it starts one, `peeling-machine run` on free loopback ports, plus `peelingMachine.extraArgs` (e.g. `["--store=sqlite"]`). Its output goes to the **Peeling Machine** output channel.

**Stop** sends `SIGTERM` to an instance the extension started, so it shuts down cleanly: requests in flight finish and a `--har` file is written. An instance started outside VS Code is only detached from and keeps running. On Windows, where there is no `SIGTERM`, the extension starts its instance with `--exit-on-stdin-close` and Stop closes the instance's input, which shuts it down just as cleanly. An instance another VS Code window started is still terminated on Windows, with no HAR written: stop it from that window, or export a HAR from the GUI first.

`peelingMachine.autoStart` starts or attaches when VS Code starts. The status bar shows the proxy port and the number of exchanges.

## The Exchanges view

The newest exchanges (`peelingMachine.listLimit`, default 200), updated live.

- Click one to open it as a read-only document: request and response with headers and bodies (compressed bodies decoded, JSON pretty-printed, binary as a hex dump), or a stream's messages. A document of an exchange still in flight updates as it goes on.
- **Filter** (the funnel icon, or *Peeling Machine: Filter Exchanges…*) takes the GUI's query syntax ([Query syntax](04-finding.md#query-syntax)), checked by the server. The GUI's saved filters live in the browser and are not visible here.
- **Replay** (on a row) resends the request through the proxy; a request whose body was cut at the capture cap asks first.
- **Open GUI in Browser** opens the GUI with the view's filter. The GUI is not embedded in a VS Code tab: the API's session cookie doesn't work in a tab's cross-site frame, and the extension never hands the token to a page.

## Routing debug sessions and terminals

Off by default. Turn it on with *Peeling Machine: Toggle Routing Debug Sessions Through the Proxy* (`peelingMachine.routeDebugSessions`) and the same command for new terminals (`peelingMachine.routeTerminals`).

The variables are those of `peeling-machine env --shell json` ([The variables](08-headless.md#the-variables)): the proxy, `NO_PROXY` and the CA. Never the API token.

- **Debug sessions:** every `launch` configuration of any debugger gets them while an instance runs, merged into its environment. A variable the configuration sets itself keeps its value; `NO_PROXY` entries are merged. `attach` configurations are left alone, and so is a configuration with `"peelingMachine": false`.
- **Terminals:** new integrated terminals get them while an instance runs. Terminals already open keep their environment.
- Both stop when the instance stops. `peelingMachine.proxyLoopback` also routes `localhost` / `127.0.0.1`.

**Copy Proxy Environment Variables…** copies the same variables in a shell's syntax (sh, fish, PowerShell, dotenv, JSON), for a terminal outside VS Code. **Open CA Certificate** opens, reveals or copies the path of the CA, to install it in a trust store.

## Security

- The extension reads the API token from the instance's token file for each request and sends it only to a loopback API, after the instance has proved that it holds the CA's private key.
- Only loopback instances, unless `peelingMachine.allowNonLoopback` is set.
- Settings that pick the binary, its arguments or an instance are machine-scoped, so a workspace's `.vscode/settings.json` can't set them: opening a repository can't make the extension run a program or send the token somewhere.

On a machine shared with other users, read the notes in [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md#start-attach-stop).

## Language

Which languages the extension speaks, and how it picks one: [Languages in VS Code](12-languages.md#vs-code).
