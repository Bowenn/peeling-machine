# Peeling Machine for VS Code

Runs [Peeling Machine](https://github.com/Bowenn/peeling-machine), the local
HTTP(S) debugging proxy, from VS Code:

- **starts** an instance (`peeling-machine run` on free loopback ports) or
  **attaches** to one that is already running, and stops it cleanly;
- lists the captured **exchanges** in a view of its own, filtered on the
  server with the GUI's query syntax, opens one as a read-only document and
  **replays** it;
- opens the **GUI** in your browser, with the view's filter;
- **routes debug sessions** and, if you like, **new terminals** through the
  proxy, with the CA trusted, using the variables of `peeling-machine env`.

It is not published to the Marketplace; build the `.vsix` yourself
([Development](#development)).

**Languages:** English, 简体中文 (Simplified Chinese), 日本語 (Japanese),
한국어 (Korean) and Español (Spanish), following VS Code's display language.
Translations by Claude; English is authoritative. The server's outside
language files (`--locales`) don't apply to the extension: VS Code reads an
extension's command and setting names only from the extension's own files.
Log lines in the output channel and the exchange documents stay English.

## Requirements

The `peeling-machine` binary, on `PATH` or named by
`peelingMachine.binaryPath`. From the repository:

```bash
go build -o ~/bin/peeling-machine ./cmd/peeling-machine   # with the GUI: cd web && pnpm install && pnpm run build first
```

## Start, attach, stop

**Peeling Machine: Start or Attach** (also the status bar item and the
Exchanges view) uses the first of these that answers:

1. the instance whose address file `peelingMachine.addrFile` names (one you
   started with `run --addr-file`);
2. the instance the extension started, in this or another VS Code window
   (its address file is in the extension's global storage);
3. an instance on `run`'s defaults, `127.0.0.1:8080` / `127.0.0.1:9090` with
   the CA in `~/.peeling-machine` (`peelingMachine.attachDefault`, on by
   default);
4. otherwise it starts one:
   `peeling-machine run --proxy-addr 127.0.0.1:0 --api-addr 127.0.0.1:0 --addr-file <global storage>/instance.json`
   plus `peelingMachine.extraArgs`, and reads the ports it chose from the
   address file. Its output goes to the **Peeling Machine** output channel.

Before it sends the API token to an instance, the extension checks that the
instance holds the CA's private key: its proxy port must answer a `CONNECT`
to a random `*.invalid` name with a certificate for that name signed by the
CA in the instance's CA directory (nothing is dialed or recorded), and its
API must serve the same CA. The key is `0600` in a `0700` directory, so a
process of another user that took one of the ports when nothing ran there
does not get the token.

The proof is made on the proxy port and the token goes to the API port, so
it is not airtight on a machine shared with other users: a process of
another user holding the API port (and the proxy port, relaying the proof
to an instance of yours running on other ports) would pass. There, turn
`peelingMachine.attachDefault` off and attach through address files only.
Note that a running instance already lets every local process in through
the GUI's loopback session cookie (main README, *Security*).

A new window attaches by itself to an instance another window started
(only that one: the others wait for Start). `peelingMachine.autoStart`
starts or attaches when VS Code starts.

**Stop** sends `SIGTERM` to an instance the extension started (in any
window), so it shuts down like `run` does on a terminal: requests in flight
finish, a `--har` file is written, a SQLite store writes its queue. After
15 s it is killed. An instance started outside VS Code is only detached from
and keeps running. Closing the window that started an instance stops it.

On **Windows** there is no `SIGTERM`: the extension starts its instances
with `--exit-on-stdin-close` and a stdin pipe, and Stop closes the pipe, so
the instance shuts down just as cleanly (killed after 15 s too). An instance
another window started can't be reached that way: Stop terminates it, so no
HAR is written and a SQLite store loses what was still queued; stop it from
the window that started it, or export a HAR from the GUI first.

## The Exchanges view

The newest exchanges (`peelingMachine.listLimit`, default 200), updated live
from `/api/stream`. Click one to open it as a read-only document: request
and response with headers and bodies (compressed bodies decoded, JSON
pretty-printed, binary as a hex dump), or a stream's messages. A document of an exchange still in flight
updates as it goes on.

- **Filter** (funnel icon, or *Peeling Machine: Filter Exchanges…*) takes
  the GUI's typed query (`host:*.example.com status:4xx,5xx method:POST
  last:5m`, see the guide's
  [query syntax](../docs/guide/en/04-finding.md#query-syntax)), checked by the server; the last ten
  filters are offered again. The GUI's own saved filters live in the
  browser's storage and are not visible here.
- **Replay** (on a row, or *Replay Exchange…* with an id) resends the
  request through the proxy (`POST /api/exchanges/{id}/replay`); a request
  whose body was cut at the capture cap asks first.
- **Open GUI in Browser** opens the instance's GUI with the view's filter in
  `?q=`.

The status bar shows the proxy port and the number of exchanges captured.

## Routing debug sessions and terminals

Off by default. Turn it on with *Peeling Machine: Toggle Routing Debug
Sessions Through the Proxy* (or `peelingMachine.routeDebugSessions`) and
*…New Terminals…* (`peelingMachine.routeTerminals`).

The variables are those of `peeling-machine env --shell json` for the
running instance (the logic lives in Go, `internal/proxyenv`): the proxy
variables in both cases, `NO_PROXY`, `NODE_USE_ENV_PROXY`, the CA in
`NODE_EXTRA_CA_CERTS` and the bundle in `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`
and the like. [`docs/ci.md`](../docs/ci.md#the-variables) lists them and the
runtimes that need more (Go and .NET on macOS / Windows, Java, Node before
22.21). Never the API token.

**Debug sessions.** Every `launch` configuration of any debugger gets them
while an instance runs, merged into its environment, not replacing it:

- `env` (Node, Python, Go, Java, …) is created or added to; `environment`
  (the C++ debuggers' list of `{name, value}`) is added to;
- a variable the configuration sets itself keeps its value (the output
  channel says which); for the proxy variables either case counts, so a
  configuration's own `https_proxy` keeps both of ours out. `NO_PROXY` /
  `no_proxy` are merged instead: the configuration's entries (from either
  case) first, then ours, into both;
- `attach` configurations are left alone, and so is a configuration with
  `"peelingMachine": false`.

Variables from an `envFile` are read by the debugger after the extension
has run; the debugger decides which wins.

**Terminals.** New integrated terminals get the variables while an instance
runs. Terminals that are already open keep their environment (VS Code marks
them as stale). When the instance stops, or the setting is turned off, the
variables are removed for new terminals.

`peelingMachine.proxyLoopback` also routes `localhost` / `127.0.0.1`
(`env --proxy-loopback`), for a program talking to a server on this machine.

**Copy Proxy Environment Variables…** copies the same variables in a
shell's syntax (sh, fish, PowerShell, dotenv, JSON), for a terminal outside
VS Code. **Open CA Certificate** opens, reveals or copies the path of the
CA, to install it in a trust store.

## The GUI

The GUI opens in your browser, not in a VS Code tab. A tab (a webview) shows
pages in a cross-site iframe; the API gives the GUI its session cookie only
on a top-level navigation from a loopback browser (`internal/api/auth.go`),
and a cookie in a cross-site iframe is a third-party cookie anyway. So an
embedded GUI would not authenticate, and making it do so would need either
an API change that lets an iframe hold a session, or a GUI that talks to the
API through the extension instead of `fetch` / `EventSource`. Neither is
built; the browser needs no token at all (the loopback page load sets the
cookie). With VS Code running remotely, the link goes through
`asExternalUri`, which forwards the port.

## Settings

| Setting | Default | |
| --- | --- | --- |
| `peelingMachine.binaryPath` | `""` | absolute path of the binary; empty: `peeling-machine` on `PATH` |
| `peelingMachine.proxyAddr` / `apiAddr` | `127.0.0.1:0` | where an instance the extension starts listens; port `0` = a free one |
| `peelingMachine.extraArgs` | `[]` | more `run` arguments: `["--store=sqlite"]`, `["--ephemeral-ca"]`, `["--har", "/tmp/vscode.har"]`, `["--rewrites", "…"]` |
| `peelingMachine.addrFile` | `""` | an instance's address file to attach to first |
| `peelingMachine.attachDefault` | `true` | attach to an instance on `127.0.0.1:8080` / `:9090` |
| `peelingMachine.allowNonLoopback` | `false` | allow an instance whose proxy or API is not on loopback (the token then crosses the network in clear text) |
| `peelingMachine.autoStart` | `false` | start or attach when VS Code starts |
| `peelingMachine.routeDebugSessions` | `false` | route `launch` debug sessions |
| `peelingMachine.routeTerminals` | `false` | route new terminals |
| `peelingMachine.proxyLoopback` | `false` | route loopback destinations too |
| `peelingMachine.listLimit` | `200` | rows in the Exchanges view |

The settings that pick a binary, its arguments or an instance are
machine-scoped: a workspace's `.vscode/settings.json` cannot set them, so
opening a repository cannot make the extension run a program or send the
token somewhere. The routing switches may be set per workspace.

## Security

- The API token is read from the instance's token file for every request
  and sent only as `Authorization: Bearer` to the instance's loopback API,
  after the CA key check above (repeated when the live stream drops). It is never written to settings, logs, URLs or
  the variables handed to programs; the output channel masks `token=` values
  and bearer headers in what the instance prints.
- Only loopback addresses, unless `peelingMachine.allowNonLoopback` is set.
- No webview: nothing of the extension's runs in a page.
- The extension uses no API that the GUI, `curl` or the MCP server don't;
  the API's authentication is unchanged.

## Development

```bash
cd vscode
pnpm install
pnpm run build             # tsc → out/
pnpm test                  # type-check + vitest (the pure parts)
pnpm run test:integration  # VS Code with the extension, against a freshly built binary
pnpm run package           # peeling-machine.vsix
code --install-extension peeling-machine.vsix
```

`vscode/` is its own pnpm project (not a workspace shared with `web/`),
so the GUI's build, its lockfile and the Go embed are untouched. It has no
runtime dependencies: Node's `http` talks to the API, and the `.vsix` holds
`out/`, `package.nls*.json` and `l10n/bundle.l10n.*.json`.

Translations: the contribution text in `package.json` is `%key%`
references into `package.nls.json` (English) and `package.nls.<locale>.json`
(`zh-cn`, `ja`, `ko`, `es`); runtime messages are `vscode.l10n.t('English
text', …)` with `{0}` placeholders, translated in `l10n/bundle.l10n.<locale>.json`.
Keep every message a string literal: `test/l10n.test.ts` collects them from
`src` and refuses anything else. `l10n/sources/<locale>.json` records, per
entry (`nls:<key>`, `l10n:<English text>`), the first 12 hex characters of
the SHA-256 of the English text it was translated from. `pnpm test` fails
when an entry is missing or extra, when placeholders, `code` spans or
command links differ from English, or when a hash no longer matches. So
changing English text means translating it again in all four languages and
updating its hashes in the same change.

The unit tests cover the address file, attach-vs-spawn, the `run` / `env`
command lines and finding the binary, merging the variables into launch
configurations, the SSE parser, redaction, the exchange rendering and the
translations.
`test:integration` (`src/test/`) builds the binary with `go build`, then
runs VS Code (the installed one on macOS, `VSCODE_EXECUTABLE`, or one
`@vscode/test-electron` downloads into `.vscode-test/`) with a throw-away
profile: Start spawns an instance with `--ephemeral-ca --har`, a Node debug
session is left alone with routing off and goes through the proxy with it
on (`PM_TEST_ONLINE=1` adds an HTTPS request to example.com, checking the CA
variables), the capture is listed with a filter, opened and replayed, Stop
writes the HAR and removes the routing, and an instance started outside VS
Code is attached to and detached from. It opens a VS Code window while it
runs.

## Not built (yet)

- The GUI inside VS Code (see [The GUI](#the-gui)).
- Breakpoints and the hold queue (release / abort from a notification),
  rewrite-rule profiles (throttle on / off), HAR export of the view's
  filter, clearing the capture, an MCP server registration
  (`peeling-machine mcp`) for VS Code's agents.
- A clean stop on Windows of an instance another window started (only the
  window that started it holds its stdin).
