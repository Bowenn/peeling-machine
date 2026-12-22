# peeling-machine

English | [简体中文](README.zh-CN.md) | [日本語](README.ja.md) | [한국어](README.ko.md) | [Español](README.es.md)

Peeling Machine is a developer tool for capturing and inspecting local HTTP/HTTPS network traffic. It runs as a local MITM proxy with its own custom Certificate Authority (CA), intercepting, decrypting, and logging requests from browsers and mobile devices for easy API debugging and network analysis.

It is one self-contained Go binary with a React GUI embedded, served in your browser. Besides HTTP it records WebSockets, raw TCP streams and UDP datagrams; it replays, pauses and rewrites traffic; and it runs headless in CI, from VS Code and for AI agents over MCP.

**The [user guide](docs/guide/en/README.md) has the details**; this page is the overview.

## Install

Download the archive for your system from [GitHub Releases](https://github.com/Bowenn/peeling-machine/releases), check it against `checksums.txt` and put the binary on your `PATH`:

```bash
# macOS on Apple silicon; the guide lists the other archives
shasum -a 256 --ignore-missing -c checksums.txt
mkdir peeling-machine && tar -xzf peeling-machine_0.1.0_darwin_arm64.tar.gz -C peeling-machine
install -m 0755 peeling-machine/peeling-machine ~/.local/bin/
peeling-machine version
```

The binaries aren't signed yet, so macOS and Windows ask before the first run: see [macOS](docs/guide/en/01-install.md#allow-the-unsigned-binary-on-macos) and [Windows](docs/guide/en/01-install.md#smartscreen-on-windows).

To build from source instead, you need Go 1.26.2+ (the version in `go.mod`) and, for the GUI build, Node 20.19+ or 22.12+ with [pnpm](https://pnpm.io).

```bash
# Build the React GUI once (produces web/dist, which the Go binary embeds).
cd web && pnpm install && pnpm run build && cd ..

# Build the binary and put it on your PATH.
go build -o ~/.local/bin/peeling-machine ./cmd/peeling-machine
```

From the repository, `go run ./cmd/peeling-machine` works wherever this page writes `peeling-machine`. More in [Install and first run](docs/guide/en/01-install.md).

## Quick start

```bash
# Run (proxy on 127.0.0.1:8080, API + GUI on 127.0.0.1:9090, CA and API token stored in ~/.peeling-machine)
peeling-machine

# Open the GUI (no token to paste: the page gives this machine's browser a session cookie)
open http://127.0.0.1:9090/

# Print the root CA path so you can install it into your OS / browser trust store
peeling-machine ca export

# Send a request through the proxy
curl --cacert "$(peeling-machine ca export)" -x http://127.0.0.1:8080 https://example.com/
```

Trusting the CA on macOS, Windows, Linux, Firefox and phones, and removing it again: [Trust the CA](docs/guide/en/01-install.md#trust-the-ca). Read [Security](#security) first. For a browser, set its HTTP/HTTPS proxy to `127.0.0.1:8080`; for a shell, `eval "$(peeling-machine env)"` ([Capturing traffic](docs/guide/en/02-capturing.md)).

## Features

- **HTTP and HTTPS**, captured with full headers and bodies as they stream; forwarded bodies are never cut, the stored copy is capped at 1 MiB ([Capturing traffic](docs/guide/en/02-capturing.md)).
- **SOCKS5** on the same port, **WebSockets** frame by frame, **raw TCP** streams, **UDP** datagrams, and **TLS passthrough** for apps that pin certificates ([What gets recorded](docs/guide/en/02-capturing.md#what-gets-recorded)).
- **Phone pairing**: a page with a QR code, the CA's fingerprint and per-platform steps ([Phones and other devices](docs/guide/en/02-capturing.md#phones-and-other-devices)).
- **Upstream proxies**: chain through an HTTP or SOCKS5 proxy, or per host from a rules file ([Going through another proxy](docs/guide/en/02-capturing.md#going-through-another-proxy)).
- **Three views**, List, Timeline and Domains, live as traffic arrives ([Views](docs/guide/en/03-reading.md#views)).
- **Body viewers**: JSON tree, server-sent events, media, text, hex; compressed bodies decoded ([Body viewers](docs/guide/en/03-reading.md#body-viewers)).
- **Protocol decoders**: custom TCP protocols split into frames and fields from a JSON file ([Decoded frames](docs/guide/en/03-reading.md#decoded-frames)).
- **Filters**: chips or a typed query (`host:*.api.dev status:5xx method:POST`), shareable as a link, saved by name, and paging through older history ([Finding things](docs/guide/en/04-finding.md)).
- **Replay** any request, unchanged or edited ([Replay](docs/guide/en/05-changing.md#replay)).
- **Breakpoints**: pause requests or responses, edit them, and release them in the order you choose to reproduce races ([Breakpoints](docs/guide/en/05-changing.md#breakpoints)).
- **Rewrite rules and throttling**: change headers, redirect, mock answers, add latency, limit bandwidth ([Rewrite rules and throttling](docs/guide/en/05-changing.md#rewrite-rules-and-throttling)).
- **Toolbox**: base64 / URL / hex, JWT and timestamp decoding in the page; a **diff** of two exchanges; **shortcut buttons** ([Toolbox, diff and shortcut buttons](docs/guide/en/06-toolbox.md)).
- **History in SQLite** across restarts, with retention ([Keeping history in SQLite](docs/guide/en/07-storage.md#keeping-history-in-sqlite)).
- **HAR** export and import, **copy as cURL** ([HAR](docs/guide/en/07-storage.md#har), [Copy as cURL](docs/guide/en/07-storage.md#copy-as-curl)).
- **Headless and CI**: `peeling-machine record --har traffic.har -- npm test`, `env`, a container image ([CI and headless use](docs/guide/en/08-headless.md)).
- **VS Code extension**: start or attach, browse and replay exchanges, route debug sessions and terminals ([VS Code](docs/guide/en/09-vscode.md)).
- **AI agents (MCP)**: read-only by default, write tools behind a flag, secrets redacted ([AI agents](docs/guide/en/10-mcp.md)).
- **Languages**: the GUI, the pairing pages and the extension in English, Simplified Chinese, Japanese, Korean and Spanish, and your own from a folder ([Languages](docs/guide/en/12-languages.md)).

Still planned: see the roadmap, [`docs/plan.md`](docs/plan.md).

## Security

Peeling Machine's root CA is an **attack primitive**: a device that trusts it accepts certificates this process forges for **any** host name. The essentials (details in [Security and troubleshooting](docs/guide/en/11-security.md)):

- **Install the CA only on devices you own, and remove it when you are done** ([Removing the CA](docs/guide/en/01-install.md#removing-the-ca)). Its private key is `~/.peeling-machine/ca.key`.
- **Loopback by default.** Both ports listen on `127.0.0.1`. Binding them to your network (`--proxy-addr 0.0.0.0:8080 --api-addr 0.0.0.0:9090`, for a phone) is an explicit opt-in that prints a `WARN:` and makes the proxy port an open proxy for that network ([On a shared network](docs/guide/en/11-security.md#on-a-shared-network)).
- **The API needs a token** (`~/.peeling-machine/api-token`, `peeling-machine api token`), except `/api/ca` and `/api/health`. A browser on this machine gets a session cookie instead; other devices open the `peeling-machine api url` link once ([API access](docs/guide/en/11-security.md#api-access)).
- **Captures are decrypted traffic.** A `--store=sqlite` database and HAR files hold cookies and `Authorization` headers in the clear ([Files that hold traffic](docs/guide/en/11-security.md#files-that-hold-traffic)).

## Documentation

- [User guide](docs/guide/en/README.md): install, capture, read, find, change traffic, CI, VS Code, MCP, security, languages.
- Developer docs (English): [`docs/api.md`](docs/api.md) (the API contract), [`docs/ci.md`](docs/ci.md) (headless and CI), [`docs/mcp.md`](docs/mcp.md) (MCP tools), [`docs/rewrites.md`](docs/rewrites.md) (rewrite rules), [`docs/proxies.md`](docs/proxies.md) (upstream rules), [`docs/protocols.md`](docs/protocols.md) (protocol decoders), [`vscode/README.md`](vscode/README.md) (the extension).
- [`docs/plan.md`](docs/plan.md) (roadmap) and [`CLAUDE.md`](CLAUDE.md) (architecture notes and invariants).

## Development

```bash
go build ./...
go test -race ./...                                    # full Go suite (keep it race-clean)
go test ./internal/proxy -run TestHTTPSConnectIntercept  # one test
go vet ./...

cd web && pnpm run dev       # GUI dev loop: Vite on :5173, /api proxied to the Go server on 127.0.0.1:9090
cd web && pnpm test          # GUI unit tests (Vitest)

cd vscode && pnpm install && pnpm test    # VS Code extension: type-check + unit tests (Vitest)
cd vscode && pnpm run test:integration    # ...in VS Code against a freshly built binary (opens a window)
cd vscode && pnpm run package             # peeling-machine.vsix
```

- The repo ships a placeholder `web/dist/index.html` so `go build ./...` works before the first `pnpm run build`. The build overwrites it: run `git checkout web/dist/index.html` before committing, and rebuild the Go binary after every GUI build to embed the new bundle.
- The Vite dev server proxies `/api/*` to `127.0.0.1:9090` and adds the API token from `~/.peeling-machine/api-token` as a bearer header, so the Go binary and `pnpm run dev` run side by side with nothing to paste. With a non-default `--ca-dir` or `--api-addr`, set `PEELING_MACHINE_CA_DIR` / `PEELING_MACHINE_API_URL` (e.g. `http://127.0.0.1:19090`) for Vite. Only Vite and `peeling-machine mcp` read these variables.

Two listeners, one process: `127.0.0.1:8080` is the proxy (HTTP and SOCKS5, told apart by the first byte; `CONNECT` tunnels routed by their first bytes to TLS interception, plain HTTP or a raw stream), and `127.0.0.1:9090` serves the API and the GUI, so the proxy port only ever speaks proxy protocol.

```
cmd/peeling-machine   CLI entrypoint and wiring; record, env, the instance lifecycle (free ports, HAR on exit)
internal/ca           root CA generate-or-load + on-demand leaf certs
internal/proxy        HTTP + HTTPS MITM proxy, SOCKS5, tunnels, raw TCP / UDP / WebSocket capture, TLS passthrough, pause points
internal/breakpoint   breakpoint rules and the hold queue
internal/rewrite      rewrite rules, the bandwidth throttle, the rules file
internal/decode       protocol decoders for raw TCP streams
internal/filewatch    poll-based hot reload of the rules, passthrough and protocols files
internal/transport    pluggable upstream (direct, HTTP / SOCKS5 chains, per-host rules)
internal/capture      Store interface: in-memory ring or SQLite, search, fan-out of exchanges
internal/api          REST + SSE API, HAR export / import, pairing pages; serves the embedded GUI
internal/har          HAR 1.2 conversion, streaming writer, structure check
internal/mcp          MCP server, a client of the API
internal/proxyenv     the address file, the proxy / CA variables, the CA bundle
internal/config       flag defaults
web/                  Vite + React + TypeScript GUI; web/dist is //go:embed-ed
vscode/               VS Code extension (its own pnpm project)
docs/guide/           the user guide
Dockerfile            multi-stage build of a minimal, non-root image
```

## License

See [`LICENSE`](LICENSE).
