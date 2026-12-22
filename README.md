# peeling-machine

Peeling Machine is a developer tool for capturing and inspecting local HTTP/HTTPS network traffic. It runs as a local MITM proxy with its own custom Certificate Authority (CA), intercepting, decrypting, and logging requests from browsers and mobile devices for easy API debugging and network analysis.

## Status

**Phases 1–2 + 3a–3c, Track 0 (hardening), A1 (replay), B1 (body viewers), A2 (breakpoints), A3 (rewrite rules and throttling), A4 (SQLite capture store), B2 (filters), B2b (history search), B3 (alternate views), B4 (toolbox and shortcut buttons), A5 (inbound SOCKS5 and raw streams), A6 (JSON-defined protocol decoders), C1 (read-only MCP), C2 (HAR, copy as cURL, MCP actions), C3a (headless / CI mode) and C3b (VS Code extension) shipped.** The proxy, the REST + SSE API, the React GUI, the CA-download safety interstitial, single-upstream proxy chaining, per-host rule-based proxy chaining, and a locked-down API are all in place:

- HTTP and HTTPS traffic routed through the proxy is captured with full headers and bodies (stored copy capped at 1 MiB per body, flagged `truncated`).
- Bodies are streamed, not buffered: server-sent events and long-poll responses reach the browser as they arrive, and large downloads/uploads pass through intact whatever the capture cap.
- The proxy port also speaks **SOCKS5**, so apps that only know SOCKS can use it too. Besides HTTP it records **WebSockets** (every frame, unmasked and inflated), **raw TCP streams** (anything in a SOCKS5 or `CONNECT` tunnel that is neither TLS nor HTTP, including protocols where the server speaks first) and **UDP datagrams** (SOCKS5 `UDP ASSOCIATE`), all as lists of messages with direction, time and bytes. Hosts on a **TLS passthrough** list (apps that pin certificates) are tunneled without decryption. See [SOCKS5, WebSockets and raw streams](#socks5-websockets-and-raw-streams).
- **Protocol decoders** turn a raw TCP stream of a custom protocol into readable frames and fields: a JSON file (`--protocols`, hot-reloaded) says how to split it (fixed length, length-prefixed, delimiter) and which fields a frame holds (unsigned integers, bytes, strings, JSON). Decoding runs on the captured copy when you look at it, so an edited file re-decodes old captures. See [Protocol decoders](#protocol-decoders).
- Captures are exposed over a REST + Server-Sent Events API on a second port.
- Root CA is auto-generated on first run; per-host leaf certs are signed on demand. CA download is gated behind a two-checkbox interstitial and the CLI `ca export` emits a `WARN:` banner on stderr.
- A React + TypeScript GUI (in `web/`) is embedded into the Go binary via `//go:embed` and served from the API port — `go build` ships a single self-contained binary.
- Exchanges show up in the GUI the moment they start and update while they stream — an open SSE stream or long download is visible (status, headers, body so far, elapsed time) before it ends.
- Bodies open in a viewer picked from the content type, with a manual switch: a collapsible JSON tree with search and copy path / copy value; SSE and NDJSON as an event list with per-event arrival times; images, audio and video inline (with a notice when the capture was truncated); plain text and hex as fallbacks. `gzip`, `deflate`, `br` and `zstd` bodies are shown decoded, with a toggle back to the raw bytes.
- The proxy can chain upstream via a single `--upstream-http` / `--upstream-socks5`, or via a JSON rules file (`--proxies-config`) that maps host globs to upstreams with hot reload.
- Both ports listen on loopback only by default, and the API requires a token. The GUI on the same machine is signed in automatically; see [API access](#api-access).
- Any captured request can be replayed, unchanged or edited (method, URL, headers, body), from the GUI or the API. Replays go through the same upstream and capture path as live traffic and show up as new exchanges marked ↻ and linked to their original.
- Breakpoints pause matching traffic before it goes upstream or before the response reaches the client. Held requests and responses can be inspected, edited, aborted, or released **in an order you choose**, which is how you reproduce race conditions in your own apps. Every hold auto-releases after a timeout.
- Rewrite rules change matching traffic on the way through: set or remove request and response headers, send a request to another URL, add latency, limit bandwidth (real transfer speed, streams keep flowing), or answer locally with a status and a mock body. Rules live in a hot-reloaded JSON file (`--rewrites`) and are edited in the GUI's **⇄ Rules** panel, which also has one-click throttle profiles. See [Rewrite rules and throttling](#rewrite-rules-and-throttling).
- The exchange list filters by method, status class or code, host glob, path, time window, state (live / held / done), "has body" and "errors only", from chips or a typed query (`host:*.api.dev status:5xx method:POST`). The filter lives in the URL, so a view is a shareable link; recent searches and named filters are kept in the browser. Every view ends in a **Load older** row that pages back through the whole saved history with the current filter. See [Filtering](#filtering) and [Searching history](#searching-history).
- Three views of the same filtered traffic: the **List**, a **Timeline** (a waterfall with one lane per host, bars placed by start time and duration, following live traffic) and **Domains** (a host → path → exchange tree with counts and error badges). See [Views](#views).
- Captures live in memory (the newest 1000) by default, or with `--store=sqlite` in a SQLite database that survives restarts, with retention by row count and age. Either way the API searches them on the server with the same filter fields the GUI and the MCP tools use (the GUI's whole query syntax included), and pages with `before_id`. See [Keeping history (SQLite)](#keeping-history-sqlite).
- AI agents can read the captures through an MCP server (`peeling-machine mcp`): search with filters, read headers and decoded bodies, get stats, wait for the next matching request. Secret headers are redacted by default. With `--mcp-allow-write` they can also replay and edit requests, manage breakpoints, release held requests in order, and change rewrite rules. See [AI agents (MCP)](#ai-agents-mcp).
- Captures go out and come in as HAR files (the current filter, from the toolbar or `GET /api/export.har`; imports are marked as such), and any request copies as a `curl` command. See [HAR and cURL](#har-and-curl).
- **Headless and CI**: `peeling-machine record --har traffic.har -- npm test` runs a command through the proxy on free ports, with the proxy and CA variables set for it (`HTTPS_PROXY`, `NODE_EXTRA_CA_CERTS`, `SSL_CERT_FILE`, …), and leaves a HAR file behind when it exits, passing its exit code through. A long-running instance writes its HAR on `SIGTERM`, `peeling-machine env` prints the variables for a shell, and a `Dockerfile` builds a minimal image for CI service containers. See [Headless and CI](#headless-and-ci).
- A **VS Code extension** (`vscode/`) starts an instance or attaches to a running one, lists and filters its exchanges, opens and replays them, opens the GUI in the browser, and routes debug sessions and new terminals through the proxy with the CA trusted. See [VS Code](#vs-code).
- **Phone pairing**: **Pair phone** in the toolbar opens `/pair`, a page with a QR code for the phone, the proxy address to enter, the CA's SHA-256 fingerprint and per-platform install steps. See [Phones and other devices](#phones-and-other-devices-lan-opt-in).
- A toolbox decodes what you find in traffic, in the page only: base64 / base64url / URL / hex, JWTs (header, payload, claims with dates; never verified or sent anywhere) and timestamps. A **diff** of two exchanges shows what changed in the request line, headers and bodies. Shortcut buttons next to the filter replay the selection, apply a saved filter, toggle a throttle profile or a breakpoint, or clear, by click or by a key you bind. See [Toolbox, diff and shortcut buttons](#toolbox-diff-and-shortcut-buttons).

Still planned: capture & network control (packet-level capture). See [`docs/plan.md`](docs/plan.md).

## Quick start

Requires Go 1.26.2+ (the version in `go.mod`) and Node 20.19+ or 22.12+ with [pnpm](https://pnpm.io) for a first-time GUI build.

```bash
# Build the React GUI once (produces web/dist, which the Go binary embeds).
cd web && pnpm install && pnpm run build && cd ..

# Build the single self-contained Go binary.
go build ./...

# Run (proxy on 127.0.0.1:8080, API + GUI on 127.0.0.1:9090, CA and API token stored in ~/.peeling-machine)
go run ./cmd/peeling-machine

# Open the GUI (no token to paste: the page gives this machine's browser a session cookie)
open http://127.0.0.1:9090/

# Print the root CA path so you can install it into your OS / browser trust store
go run ./cmd/peeling-machine ca export
```

The repo ships a placeholder `web/dist/index.html` (a page that says to build the GUI) so `go build ./...` works before the first `pnpm run build`. Rebuild the Go binary after every GUI build to pick up the new bundle. The build overwrites the placeholder, so run `git checkout web/dist/index.html` before committing.

### Flags

| Flag | Default | Purpose |
| --- | --- | --- |
| `--proxy-addr` | `127.0.0.1:8080` | proxy listen address, HTTP proxy and SOCKS5 on the same port. Anything beyond loopback is an opt-in and prints a `WARN:` |
| `--api-addr` | `127.0.0.1:9090` | REST + SSE + GUI listen address. Same opt-in rule |
| `--ca-dir` | `~/.peeling-machine` | where the root CA and the API token (`api-token`) live |
| `--buffer-size` | `1000` | capture ring size, with `--store=ring` |
| `--store` | `ring` | where captures live: `ring` (in memory, lost on exit) or `sqlite` (kept across restarts) — see [Keeping history](#keeping-history-sqlite) |
| `--store-path` | `<ca-dir>/captures.db` | the SQLite database for `--store=sqlite`. It holds decrypted traffic |
| `--store-max-rows` | `100000` | `--store=sqlite`: keep at most this many exchanges, dropping the oldest (`0`: no limit) |
| `--store-max-age` | `168h` | `--store=sqlite`: drop exchanges older than this (`0`: keep forever) |
| `--body-cap` | `1048576` | per-body byte cap for captures; also the byte cap of a stream's messages (must not be negative) |
| `--message-cap` | `10000` | messages kept per WebSocket / TCP / UDP exchange (the rest are counted) |
| `--tls-passthrough` | *(none)* | comma-separated host globs whose TLS is tunneled without decryption (apps that pin certificates), e.g. `*.apple.com,pinned.example.com` |
| `--tls-passthrough-file` | *(none)* | a file of such globs, one per line (`#` comments), reloaded when it changes; adds to `--tls-passthrough` |
| `--upstream-http` | *(none)* | chain through an HTTP upstream proxy (e.g. `http://user:pass@host:8080`) |
| `--upstream-socks5` | *(none)* | chain through a SOCKS5 proxy (e.g. `host:1080` or `socks5://user:pass@host:1080`) |
| `--proxies-config` | *(none)* | JSON rules file for per-host upstream dispatch — see [`docs/proxies.md`](docs/proxies.md). Overrides the two flags above. |
| `--hold-timeout` | `2m` | how long a breakpoint hold waits before it is released unchanged (rules can set their own) |
| `--protocols` | *(none)* | JSON protocol decoders file for raw TCP streams — see [`docs/protocols.md`](docs/protocols.md). Hot-reloaded; `PUT /api/protocols` saves to it; created on first save. Without it, decoders live in memory only |
| `--har` | *(none)* | write the captured HTTP and WebSocket exchanges to this HAR file on exit (`SIGTERM` / `SIGINT`); `0600` — see [Headless and CI](#headless-and-ci) |
| `--addr-file` | *(none)* | once listening, write the bound addresses and CA paths as JSON (`-`: one line on stdout); removed on exit. Useful with port `0` (a free port) |
| `--ephemeral-ca` | off | a new CA and API token in a temporary directory, removed on exit, instead of `--ca-dir` |
| `--summary` | off | on exit, print counts by status to stderr |
| `--rewrites` | *(none)* | JSON rewrite rules file — see [`docs/rewrites.md`](docs/rewrites.md). Hot-reloaded; GUI and API edits are saved to it; created on first save. Without it, rules live in memory only |

### Subcommands

| Command | Purpose |
| --- | --- |
| `peeling-machine [run] [flags]` | run the proxy and the API (`run` is optional) |
| `peeling-machine record [flags] -- command [args…]` | run a command through the proxy on free ports and write a HAR when it exits; exits with the command's code (see [Headless and CI](#headless-and-ci)) |
| `peeling-machine env [--shell sh\|fish\|powershell\|dotenv\|json]` | print the proxy and CA variables for a running instance (`eval "$(peeling-machine env)"`) |
| `peeling-machine ca export` | print the root CA path, with a `WARN:` banner on stderr |
| `peeling-machine api token` | print the API token, creating it if needed (for curl, scripts, the MCP server) |
| `peeling-machine api url` | print the GUI link with the token, for a browser on another device |
| `peeling-machine mcp` | MCP server on stdio for AI agents against a running instance; read-only unless `--mcp-allow-write` (see [AI agents (MCP)](#ai-agents-mcp)) |

`ca` and `api` take `--ca-dir`; `api url` also takes `--api-addr`.

## Routing traffic through the proxy

```bash
# Plain HTTP
curl -x http://127.0.0.1:8080 http://example.com/

# HTTPS (after trusting the CA, or pass --cacert)
curl --cacert "$(go run ./cmd/peeling-machine ca export)" \
     -x http://127.0.0.1:8080 https://example.com/
```

The same port is a SOCKS5 proxy (see [SOCKS5, WebSockets and raw streams](#socks5-websockets-and-raw-streams)):

```bash
curl --cacert ~/.peeling-machine/ca.crt --socks5-hostname 127.0.0.1:8080 https://example.com/
```

For a browser, set HTTP/HTTPS proxy to `127.0.0.1:8080` and import the CA (downloadable at `http://127.0.0.1:9090/api/ca`) into the OS / browser trust store. Read [Security](#security) first.

### Phones and other devices (LAN opt-in)

Both ports listen on loopback only, so other devices can't reach them by default. To capture a phone's traffic, bind them to your LAN explicitly:

```bash
go run ./cmd/peeling-machine --proxy-addr 0.0.0.0:8080 --api-addr 0.0.0.0:9090
```

Startup prints a `WARN:` for each port, the pairing page's address and, in a terminal, one GUI link per LAN address, like `http://192.168.1.5:9090/?token=…` (when stderr is not a terminal, a log would keep the token, so it points to `peeling-machine api url` instead).

**The pairing page.** Click **Pair phone** in the GUI's toolbar, or open `http://127.0.0.1:9090/pair` on this computer. It works without the GUI bundle, needs the same access as the GUI (free on this machine, the token from other devices) and changes no setting. While a port is still on loopback it shows the command above instead. Otherwise it shows:

- a QR code for the phone's camera, which opens `http://<your-ip>:9090/setup` on the phone. With several network interfaces, pick the address on the phone's network;
- the proxy server and port to enter in the phone's Wi-Fi settings;
- the CA's SHA-256 fingerprint, to compare on the phone and with `openssl x509 -noout -fingerprint -sha256 -in ~/.peeling-machine/ca.crt`;
- the steps for iOS, Android and desktop browsers, and what the LAN opt-in exposes.

`/setup` is the phone's page: the CA download, its fingerprint, the iOS and Android steps and the proxy to enter. It needs no token, since the phone has none yet, and shows nothing that `/api/ca` and the open proxy port don't already give away (no token, no traffic, no list of your addresses). It works before or after the phone's proxy is set.

By hand, on the phone:

1. Download the CA from `http://<your-ip>:9090/api/ca` (no token needed) and install it. Read [Security](#security) first.
   - **iOS:** open it in Safari and allow the download, then Settings → General → VPN & Device Management → install the profile, then Settings → General → About → Certificate Trust Settings → turn on full trust. Without the last step HTTPS still fails.
   - **Android:** Settings → Security & privacy → More security settings → Encryption & credentials → Install a certificate → CA certificate → pick the downloaded `peeling-machine-ca.crt` (menus differ between makers; search Settings for "CA certificate"). Since Android 7, apps trust user-installed CAs only if their network security config allows it: Chrome and debug builds that opt in (`<debug-overrides>` with `<certificates src="user"/>`) work, most other apps don't, and some pin certificates. Use `--tls-passthrough` for hosts that must keep working. Firefox for Android has its own store.
   - **Firefox** (desktop) also keeps its own store: Settings → Privacy & Security → Certificates → View Certificates → Authorities → Import, then tick "Trust this CA to identify websites".
2. Set the Wi-Fi HTTP proxy to your computer's LAN address, port `8080`, no authentication.
3. To use the GUI on the phone, run `peeling-machine api url --api-addr <your-ip>:9090` and open the link once on the phone. It swaps the token for a session cookie and drops it from the URL; after restarting Peeling Machine, open the link again. Without it the phone sees a "Token required" page. The pairing page doesn't show the token on purpose.

`/api/ca` is served as `application/x-x509-ca-cert` (a PEM file named `peeling-machine-ca.crt`), the type iOS offers to install as a profile and Android's certificate installer accepts.

Only do this on a network you trust, and stop the process or go back to the defaults when you're done:

- The proxy port has no authentication: anyone who can reach it can use it as an open HTTP and SOCKS5 proxy, and their traffic is captured.
- No idle timeouts: intercepted HTTPS sessions, tunnels and upgraded connections (WebSocket, raw TCP) stay open while silent.
- No global cap on UDP associations (each holds up to 257 sockets).
- A client that leaves inside a tunnel isn't noticed: holds, delays and throttles inside it end only at their timeouts.

#### Installing the CA on macOS

Use the command line. Double-clicking the `.crt` imports into whatever keychain is selected in the Keychain Access sidebar. If that's **iCloud** or **Local Items**, the import fails with `Error: -25294` ("The specified keychain could not be found").

```bash
# All users (System keychain, asks for your admin password):
sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain ~/.peeling-machine/ca.crt

# Or only your user (login keychain, macOS shows a password prompt):
security add-trusted-cert -r trustRoot -k ~/Library/Keychains/login.keychain-db ~/.peeling-machine/ca.crt

# Verify: should report success, not CSSMERR_TP_NOT_TRUSTED
security verify-cert -c ~/.peeling-machine/ca.crt
```

If you prefer the GUI: open Keychain Access and select **login** in the sidebar first. Then use File → Import Items, double-click the imported cert, and set Trust to **Always Trust**. Firefox uses its own certificate store, so it won't see this unless its enterprise-roots setting is on.

## SOCKS5, WebSockets and raw streams

The proxy port speaks SOCKS5 as well as HTTP: a connection whose first byte is `0x05` (the SOCKS version) is SOCKS5, anything else is HTTP. So apps and tools that only know SOCKS (`curl --socks5-hostname`, `ssh -o ProxyCommand='nc -X 5 -x …'`, `ALL_PROXY=socks5h://…`, many mobile apps) use the same `127.0.0.1:8080`, with the same loopback default and LAN opt-in. Only "no authentication" is offered, as for the HTTP side.

- **SOCKS5 `CONNECT`** and **HTTP `CONNECT`** tunnels are routed by what the client sends first: a TLS ClientHello is intercepted as usual (HTTPS exchanges), a plain HTTP request goes through the HTTP path (rewrites and breakpoints included), and anything else, or nothing within half a second (a protocol where the server speaks first, like SMTP or MySQL), becomes a raw **tcp** exchange: forwarded as is, each read recorded as a message.
- **SOCKS5 `UDP ASSOCIATE`** relays datagrams. Each destination is a **udp** exchange whose messages are the datagrams both ways; it ends after a minute without traffic or when the client drops the association. UDP only goes direct, not through an upstream proxy.
- **WebSockets** (`ws://`, `wss://`, through any of the above) are **ws** exchanges: the handshake plus every frame, fragments reassembled, unmasked, and inflated when `permessage-deflate` is on. The exchange stays live until the socket closes.
- **TLS passthrough**: hosts matching `--tls-passthrough` / `--tls-passthrough-file` (globs like `*.example.com`, matched against the tunnel's host and the TLS SNI) are tunneled without decryption, for apps that pin their certificates. They show up as tcp exchanges with the SNI and byte counts only.

In the GUI the detail pane of a stream lists its messages (↑ client → server, ↓ server → client, time since start, size, a preview) and opens one in the body viewer; a WebSocket has a **Messages** tab next to Request and Response. Every view shows the kind (`WS`, `TCP`, `UDP`) in the method column, and the filter bar gets **Kind** chips (`kind:ws,tcp` in the query) once there is non-HTTP traffic.

What is forwarded is never cut or changed; only the captured copy is capped, at `--message-cap` messages and `--body-cap` bytes per exchange (the counts always cover everything). Every destination, SOCKS5 or not, goes through the same upstream chain and self-protection as HTTP: a SOCKS5 client cannot reach Peeling Machine's own ports, and one on another machine cannot reach this machine's loopback.

```bash
# A raw TCP stream (here an echo server) and a server-first protocol through SOCKS5
printf 'hello\n' | nc -X 5 -x 127.0.0.1:8080 echo.example 7
nc -X 5 -x 127.0.0.1:8080 smtp.example 25
# Only TCP and UDP exchanges
curl -H "Authorization: Bearer $(peeling-machine api token)" 'http://127.0.0.1:9090/api/exchanges?kind=tcp,udp'
```

## Protocol decoders

A raw TCP stream is recorded as the chunks the network delivered. To read a custom protocol in it, describe the protocol in a JSON file and start with `--protocols`:

```bash
cat > ~/.peeling-machine/protocols.json <<'JSON'
{"protocols": [
  {"name": "kv", "match": {"host": "*:7000"},
   "framing": {"type": "length-prefixed", "size": 2},
   "fields": [
     {"name": "len", "type": "uint16"},
     {"name": "op", "type": "uint8"},
     {"name": "key", "type": "string", "size": 6},
     {"name": "value", "type": "json"}]}
]}
JSON
peeling-machine --protocols ~/.peeling-machine/protocols.json
```

Each entry matches streams by destination (a host glob, with or without a port, optionally one direction only) and gives the **framing** (`fixed` length, `length-prefixed` with offset / size / endianness / whether the length counts the header / an adjustment, or a `delimiter`) and the **fields** (`uint8`–`uint64`, `bytes`, `string`, `json`, each at an offset, sized by the type, a number, another field, or to the end of the frame). The file is checked strictly (a bad entry is refused with a path to it) and reloaded when it changes; a broken edit keeps the previous decoders.

Open a matching tcp exchange and the detail pane lists **Frames** instead of the raw **Chunks**: one row per frame with its fields, and the selected frame's fields as a table above its bytes. Frames split over many reads decode the same as whole ones. A frame that fails to decode is shown raw with the error; bytes after the last whole frame are marked incomplete (still arriving, cut off, or past the capture cap). Decoding is read-only and runs when you look, on the captured copy, never on the forwarded bytes, so editing the file re-decodes earlier captures. The same frames are in the API (`GET /api/exchanges/{id}?decode=1`, field `decoded`), the decoders themselves at `GET` / `PUT /api/protocols`, and MCP `get_exchange` shows them as text. Schema and worked examples: [`docs/protocols.md`](docs/protocols.md).

## Chaining through an upstream proxy

By default Peeling Machine connects straight to origin servers. To route upstream traffic through another proxy — e.g. a corporate HTTP proxy or a SOCKS5 tunnel — pass exactly one of:

```bash
# HTTP (or HTTPS) upstream proxy. Basic auth in the URL becomes Proxy-Authorization.
go run ./cmd/peeling-machine --upstream-http=http://user:pass@corp-proxy.local:8080

# SOCKS5 upstream. Accepts bare host:port or a full socks5:// URL.
go run ./cmd/peeling-machine --upstream-socks5=socks5://user:pass@127.0.0.1:1080
```

If both are set, `--upstream-http` wins and a warning is logged. The selected upstream is logged at startup with credentials redacted.

### Per-host rules

For finer control, point `--proxies-config` at a JSON file that maps host globs to upstreams:

```json
{
  "rules": [
    { "match": { "host": "*.corp.internal" }, "via": "http://corp-proxy:8080" },
    { "match": { "host": "api.example.com" }, "via": "direct" },
    { "match": { "host": "*" },                "via": "socks5://127.0.0.1:1080" }
  ]
}
```

Rules are evaluated top to bottom, first match wins, and edits to the file are picked up within a couple of seconds — no restart. A broken edit keeps the previous ruleset serving. Full schema in [`docs/proxies.md`](docs/proxies.md).

## Replaying requests

Select an exchange in the GUI, then:

- **↻ Replay** sends the captured request again, unchanged.
- **Edit & Replay** opens an editor for the method, URL, headers (toggle, edit, add, remove) and body, then sends your version. ⌘/Ctrl + Enter sends.

Either way the result is a new exchange marked **↻** in the list; its detail pane links back to the original ("replay of #N"). Replays use the current upstream setting (direct, `--upstream-*` or `--proxies-config`) and the same capture cap as live traffic. A few things to know:

- If the original request body was larger than `--body-cap`, only its first part was stored. Replay asks before sending that truncated body; Edit & Replay warns and sends what is in the editor.
- The response is read only up to `--body-cap`, so replaying an endless stream (SSE) finishes once the cap is reached and is marked truncated.
- WebSocket upgrades are not replayed as tunnels (the handshake goes out as a plain GET), TCP and UDP exchanges can't be replayed at all, and binary request bodies can be resent but not edited.

From a script (both endpoints need the [API token](#api-access)):

```bash
AUTH="Authorization: Bearer $(peeling-machine api token)"

# Re-send exchange 42 unchanged
curl -X POST -H "$AUTH" http://localhost:9090/api/exchanges/42/replay

# Send an edited request (body is base64) and link it to exchange 42
curl -X POST -H "$AUTH" -H 'Content-Type: application/json' http://localhost:9090/api/replay -d '{
  "method": "PUT",
  "url": "https://api.example.com/items/1",
  "headers": [["Content-Type", "application/json"]],
  "body": "'"$(printf '{"n":2}' | base64)"'",
  "replay_of": 42
}'
```

Both return the new exchange as JSON, with `replay_of` set. Details in [`docs/api.md`](docs/api.md).

## Breakpoints and request ordering

Click **⏸ Breakpoints** in the toolbar. Add a rule: a phase, plus optional method, host glob (`*.example.com`) and path glob (`/api/*`, where `*` also crosses `/`):

- **Request** phase pauses after the request is captured, before anything is sent upstream.
- **Response** phase pauses when the upstream response headers arrive, before anything reaches the client. The body keeps downloading into a buffer meanwhile (up to `--body-cap`), so you can look at it.

Matching exchanges stop in the **Held** queue (and get a ⏸ badge in the list). For each one you can:

- **Release** it unchanged.
- **Edit…** then release: method, URL, headers and body for a request; status, headers and body for a response. Only what you change is sent: a response released with header edits still streams its real body, while an edited body replaces it (exactly as typed, with a fresh `Content-Length`).
- **Abort**: the client's connection is dropped with no response, as if the network failed, and the exchange is recorded with an error.

To reproduce a race, let several requests pile up, drag them (or use ↑/↓) into the order you want, untick any you want to keep holding, and press **Release in this order**. Each one is let go only after the previous one is on the wire: its request written upstream, or its response written to the client. Two concurrent requests A and B, released B first, reach your server as B then A.

Things to know:

- **One connection is serial.** HTTP/1.1 sends one request at a time per connection, so you can reorder requests on different connections (separate `curl` runs, a browser's parallel connections), not two requests queued on the same keep-alive connection.
- **Every hold times out** (`--hold-timeout`, default 2 minutes, or the rule's own timeout) and is then released unchanged, so a forgotten breakpoint can't hang your app.
- Breakpoints also catch replays; the replay finishes once its hold ends. WebSocket upgrades are never held at the response phase.
- Rules live in memory and are gone after a restart.

From a script:

```bash
AUTH="Authorization: Bearer $(peeling-machine api token)"
# Hold every response from /api/* for up to 30 s
curl -H "$AUTH" -H 'Content-Type: application/json' http://localhost:9090/api/breakpoints \
     -d '{"enabled": true, "phase": "response", "path": "/api/*", "timeout_ms": 30000}'
curl -H "$AUTH" http://localhost:9090/api/held                    # what is held (hold ids)
curl -H "$AUTH" -X POST http://localhost:9090/api/held/release \
     -H 'Content-Type: application/json' -d '{"order": [7, 3]}'   # 7 goes first, then 3
```

Full details (edits, results, events) in [`docs/api.md`](docs/api.md#breakpoints-and-the-hold-queue).

## Rewrite rules and throttling

Click **⇄ Rules** in the toolbar, or start with `--rewrites ~/.peeling-machine/rewrites.json` to keep rules in a file (hot-reloaded, and the GUI saves to it). Each rule is a match (method, host glob, path glob, request headers) plus actions:

| Action | Does |
| --- | --- |
| `set-header` / `remove-header` | change a request header (before it goes upstream) or a response header (before the client sees it) |
| `rewrite-url` | send the request elsewhere: `"url": "http://127.0.0.1:3000"` keeps path and query, or a regexp `from` / `to` |
| `delay` | add latency before the request goes upstream, or before the response reaches the client |
| `bandwidth` | limit download (or upload) speed in kbps; streams still deliver their first event at once |
| `return-status` / `mock-body` | answer locally, without contacting the server |

The panel's **throttle profiles** (Slow 3G, Fast 3G, DSL, +1 s latency) are one click each. Every enabled matching rule applies, in order. Rewrites run before breakpoints at each pause point, so a breakpoint shows the rewritten exchange and your edit there has the last word. Exchanges changed by a rule show **⇄ rule: actions** in the detail pane (`rewrites` in the API).

```bash
cat > ~/.peeling-machine/rewrites.json <<'JSON'
{"rules": [
  {"name": "API down", "match": {"host": "api.example.com", "path": "/v1/*"},
   "actions": [{"type": "return-status", "status": 503},
               {"type": "mock-body", "body": "{\"error\":\"maintenance\"}", "content_type": "application/json"}]},
  {"name": "Slow downloads", "match": {"path": "*.zip"}, "actions": [{"type": "bandwidth", "kbps": 800}]}
]}
JSON
peeling-machine --rewrites ~/.peeling-machine/rewrites.json
```

The schema, how rules combine and the full order of rewrites and breakpoints are in [`docs/rewrites.md`](docs/rewrites.md); the API is `GET` / `PUT /api/rewrites` ([`docs/api.md`](docs/api.md#rewrite-rules)).

## Filtering

The bar under the toolbar filters the exchange list. Click chips (method, `2xx`…`5xx`, Live / Held / Done, Has body, Errors only), type a host glob or a path, pick a time window, or type a query; both stay in sync, so clicking a chip rewrites the query and editing the query moves the chips. Press `/` to jump to the query, `Esc` to clear it.

| Query | Matches |
| --- | --- |
| `host:*.api.dev,localhost:3000` | host glob, case-insensitive: `*.api.dev` is subdomains only, `*api.dev` includes `api.dev`; a pattern with a port matches `host:port`; `[...]` classes follow Go's `path.Match` (only `^` negates) |
| `method:POST,PUT` | any of these methods |
| `status:5xx,404,400-403` | a class, an exact code or a range; an exchange with no response yet never matches |
| `path:/users` | path and query string contain this (case-insensitive) |
| `type:json` | response `Content-Type` contains this |
| `state:live,held,done` (or `is:held`) | `live` is anything not finished yet: pending, receiving or held at a breakpoint |
| `is:error` | the upstream round trip failed |
| `has:body` | a response body was captured |
| `kind:ws,tcp` | exchange kind: `http`, `ws`, `tcp`, `udp` |
| `last:5m`, `since:2026-12-12T21:00:00Z`, `until:…` | time window (`s`, `m`, `h`, `d`, at most `36500d`; RFC 3339, `until` exclusive) |
| any other word | host, path or status contains it |

Commas inside one term mean OR; separate terms mean AND. Quote values with spaces: `path:"a b"`. A term that doesn't parse is underlined in red and ignored. The field names and meanings are the MCP server's (`path_contains:`, `content_type:`, `errored_only:true`, `last_seconds:300` work too), so a filter you build here describes the same exchanges to an agent.

The server understands the same syntax (the API's and the MCP tools' `query` field), so a search typed here can be handed to an agent or `curl` verbatim.

The query is kept in the page URL (`/?q=status%3A5xx`): copy the address bar, or **★ Saved → Copy link**, to share a view. **★ Saved** also lists recent searches and lets you save the current filter under a name; both live in this browser's `localStorage`.

## Views

The switcher in the toolbar (or the keys `1`, `2`, `3`) picks how the filtered exchanges are shown. All three share the filter bar, the selection and the detail pane: switching keeps the selected exchange and scrolls it into view. If the filter hides the selected exchange, the detail pane keeps it and says so, with a link to clear the filter. The view is kept in the URL (`?view=timeline`, next to `?q=`), so a link opens the same view.

- **List**: newest first, one row per exchange. `↑` / `↓` move the selection.
- **Timeline**: one lane per host (`host:port`), each exchange a bar from its start, as long as it took; overlapping calls stack into sub-rows. The colour is the status class: transport errors are outlined in red, a pending request is hollow, a streaming response has moving stripes with a tick per chunk, a held exchange is hatched (yellow at the request, purple at the response) with a dotted line to its auto-release, a mocked answer has a dashed orange outline, and a replay is linked to its original on hover. By default the timeline follows "now" over a 2 min window; dragging, scrolling sideways or zooming pins it, and **Live** (or `End` / `F`) resumes. Zoom with `Ctrl`/`⌘` + wheel, `+` / `−`, the window menu or the overview at the bottom; `0` fits everything, `Z` zooms to the selection, `R` switches the axis between clock time and time relative to the selection. Silences of 20 s or more are compressed to a short break: click it to show the gap at true scale, and click the dashed mark it leaves on the axis to compress it again. `←` / `→` and `↑` / `↓` move between bars, `[` / `]` by id. Click a lane header to fold it (`Alt`-click folds the others).
- **Domains**: a tree of host → path (without the query string) → exchanges, each node with its count, 4xx / 5xx / ERR badges, live / held / rewritten / replay counters, the slowest finished call and the last activity. Rows never move under live traffic; new hosts and paths are added at the end. **Focus errors** (`E`) opens the paths with errors and folds the rest. **Collapse IDs** groups `/users/1` and `/users/2` as `/users/:id`; **Nest subdomains** puts `api.github.com` under `github.com` (IPs and `localhost` stay apart, and ports are never merged). Arrow keys walk the tree; `Shift` + `→` / `←` open or fold a whole subtree.

Drag the edge between the view and the detail pane to resize it (double-click to reset); the width, the timeline zoom and the tree's folding are remembered in the browser.

### Searching history

The GUI starts with the newest 500 exchanges plus live traffic, and keeps the newest 1000 of those. The row at the foot of every view says how many older exchanges match the current filter (`500 of 1,500 shown · 1,000 older matches in history`); **Load 200 older** fetches the next page from the server's search, with the filter, so with `--store=sqlite` you can page back through the whole saved history. Older pages are kept apart from the live list: live traffic never pushes them out, and nothing goes missing between the two. Changing the filter or pressing **Clear** drops them. With the default in-memory store the row says when there is nothing older than the ring.

The list and the older pages come without bodies; the detail pane fetches the selected exchange's bodies when you open it (body viewers, decoding, Replay and Edit & Replay work as before).

## Keeping history (SQLite)

By default captures live in a ring of the newest `--buffer-size` exchanges and disappear when the process exits. With `--store=sqlite` they are written to a SQLite database (`~/.peeling-machine/captures.db`, or `--store-path`) and are still there after a restart:

```bash
peeling-machine --store=sqlite                                   # keep a week, at most 100 000 exchanges
peeling-machine --store=sqlite --store-max-age 24h --store-max-rows 0
```

- The SQLite engine is pure Go (`modernc.org/sqlite`), so it is still one binary with no CGO.
- The proxy never waits on the disk. Exchanges stay in memory while in flight (so live and held exchanges show as usual) and are written when they finish, in batches, by a background writer. If the disk can't keep up, up to 10 000 finished exchanges (256 MiB) queue in memory; past that the oldest queued ones are dropped with a warning, rather than slowing traffic down. Exchanges still in flight when the process stops are not saved.
- Retention runs after every batch and once a minute: `--store-max-rows` keeps the newest N, `--store-max-age` drops what started longer ago. The **Clear** button (`DELETE /api/exchanges`) deletes everything in the database too.
- The API, the GUI and the MCP tools work the same with either store. `GET /api/exchanges` searches on the server (`?host=*.api.dev&status_min=500&before_id=…`, see [`docs/api.md`](docs/api.md#get-apiexchanges)), so an agent can search the whole history, and the GUI's **Load older** row pages through it (see [Searching history](#searching-history)).
- There is no migration from the ring, and the database is not encrypted: see [Security](#security).

## HAR and cURL

**HAR** ([1.2](http://www.softwareishard.com/blog/har-12-spec/), what browser devtools read and write):

- **⤓ HAR** in the toolbar downloads the exchanges matching the current filter. The server applies the whole filter, the query syntax included, so the file holds what the list shows (plus older matches the list hasn't loaded). Large SQLite histories are streamed, not loaded at once.
- **⤒ Import** adds a HAR file's entries as new exchanges, marked `imported`, with fresh ids. They show up live, and with `--store=sqlite` they are saved like captures (and retention applies to their original dates). Limits: 256 MiB, 100 000 entries; non-HTTP entries (`data:`, a `ws:` entry without frames) are skipped and reported.
- WebSockets are written (and read back) the way Chrome's devtools write them: a `wss://` entry with its frames in `_webSocketMessages`. Raw TCP and UDP exchanges have no HTTP to describe and are left out of the file; the response's `X-Skipped-Count` and the file's comment say how many.
- Bodies are decoded in the file (gzip and friends undone), binary ones are base64, and truncated captures are marked (`_truncated` plus a comment). Details in [`docs/api.md`](docs/api.md#har).

```bash
TOKEN=$(peeling-machine api token)
curl -H "Authorization: Bearer $TOKEN" -o errors.har 'http://127.0.0.1:9090/api/export.har?status_min=500'
curl -H "Authorization: Bearer $TOKEN" --data-binary @errors.har http://127.0.0.1:9090/api/import.har
```

**Copy as cURL** in the detail pane copies the request as a bash / zsh command: method, URL, headers (hop-by-hop ones, `Content-Length` and `Host` left out) and the body, quoted so quotes and newlines survive. A binary body is piped in with `printf`; one over 64 KiB is read from `body.bin` instead, and the button's tooltip says so, like it does for a truncated body. To send it through the proxy again, add `-x http://127.0.0.1:8080 --cacert "$(peeling-machine ca export)"`.

## Headless and CI

Record a test run without the GUI and keep a file. The details (signals, shutdown order, the address file, every variable, runtimes that need more, GitHub Actions examples) are in [`docs/ci.md`](docs/ci.md).

```bash
# Run a command through the proxy; the HAR is written when it exits, and its exit code is record's
peeling-machine record --ephemeral-ca --har artifacts/traffic.har -- npm test

# A long-running instance on free ports: the address file appears once it listens
peeling-machine run --ephemeral-ca --proxy-addr 127.0.0.1:0 --api-addr 127.0.0.1:0 \
  --addr-file pm.json --har traffic.har --summary &
eval "$(peeling-machine env --addr-file pm.json)"   # route this shell through it
./integration-tests.sh
kill -TERM %1                                       # finishes in-flight requests, writes traffic.har
```

- `record` starts the proxy and the API on free loopback ports, sets the proxy variables (`HTTP(S)_PROXY`, `ALL_PROXY`, lower case too, all `http://`; `NODE_USE_ENV_PROXY`) and the CA variables (`NODE_EXTRA_CA_CERTS`, `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `GIT_SSL_CAINFO`, …) for the command, forwards signals to it and exits with its code (`125` when `record` itself fails, `127` when the command is not found). The HAR is written whatever the command did.
- The variables that replace a trust store point at `ca-bundle.pem` (the system's roots plus the proxy's CA), so hosts reached without the proxy still verify. `localhost`, `127.0.0.1` and `::1` are added to `NO_PROXY` (after the entries you already have); `--proxy-loopback` captures loopback traffic too. Go on macOS / Windows and Java need more: see [`docs/ci.md`](docs/ci.md#runtimes-that-need-more).
- On `SIGTERM` / `SIGINT`, requests in flight finish (up to 5 s), idle tunnels close, open streams are cut and recorded as cut, then the HAR is written and the store closed.
- `peeling-machine env` prints the variables for `sh`, `fish`, `powershell`, `dotenv` (`>> "$GITHUB_ENV"`) or `json`; the token only with `--with-token`.
- `docker build -t peeling-machine .` builds a distroless, non-root image whose default command listens on `0.0.0.0:8080` / `:9090` inside the container, keeps the CA in `/data` and writes `/data/capture.har` on `docker stop`. No image is published.

## VS Code

The extension in [`vscode/`](vscode/README.md) is built locally (it is not on the Marketplace):

```bash
cd vscode && pnpm install && pnpm run package      # peeling-machine.vsix
code --install-extension peeling-machine.vsix
```

- **Start or Attach** (status bar, command palette, the Peeling Machine view) uses an instance that already runs (an address file from `peelingMachine.addrFile`, one another VS Code window started, or one on `127.0.0.1:8080` / `:9090`), else runs `peeling-machine run` on free loopback ports with `--addr-file`. **Stop** sends it `SIGTERM`, so a `--har` file is written (Windows: terminated); an instance started outside VS Code is only detached from. The binary comes from `PATH` or `peelingMachine.binaryPath`.
- The **Exchanges** view lists the newest exchanges live, filtered on the server with the GUI's query syntax; a row opens as a read-only document (headers, decoded bodies, stream messages) and replays from its context menu.
- **Open GUI in Browser** opens the GUI with the view's filter. The GUI is not embedded in a VS Code tab: a tab is a cross-site iframe, where the API's session cookie is neither set nor sent, and the extension never hands the token to a page.
- **Routing**, off by default: `peelingMachine.routeDebugSessions` adds the variables of `peeling-machine env --shell json` to every `launch` debug configuration (merged into `env`, the configuration's own values kept, `NO_PROXY` entries merged; `"peelingMachine": false` opts one out), `peelingMachine.routeTerminals` to new integrated terminals. Both stop when the instance stops.
- **Copy Proxy Environment Variables…** and **Open CA Certificate** for everything outside VS Code.
- The extension reads the API token from the instance's token file for each request and sends it only to a loopback API, after the instance has proved that it holds the CA's private key. Settings that pick the binary, its arguments or an instance are machine-scoped, so a workspace cannot set them. Details in [`vscode/README.md`](vscode/README.md).

## Toolbox, diff and shortcut buttons

Everything here runs in the page. Decoded values and tokens are never sent anywhere and never written to storage: each tool keeps its input in memory for the session.

**Tools** (toolbar, or `t`) opens a second tab in the right-hand drawer, next to Breakpoints:

- **Codec**: base64, base64url, URL (component or form) and hex, decode or encode. Decoding guesses the codec as you paste (marked **AUTO**, click another to override) and accepts what people paste: whitespace, missing padding, either base64 alphabet, `0x` / `\x` / colon-separated hex. Output is text, a JSON tree, a parameter table for a query string, or a hex dump for binary. A bad character is reported with its offset; **Swap** feeds the output back in, so URL → base64 chains.
- **JWT**: a token, a `Bearer …` header or a cookie value. Header, payload and signature keep one colour each; registered claims are listed with local dates, and a pill says active / expired / not yet valid / no expiry from your clock. Encrypted tokens (JWE) and `alg: none` are called out. The signature is shown, never checked.
- **Time**: Unix seconds, milliseconds, microseconds or nanoseconds (picked by length, overridable), ISO 8601 and HTTP dates, shown as local time, UTC, relative time and Unix values.
- **Found in #N** lists the selected exchange's decodable values (JWTs in `Authorization` / cookies, base64 and URL-encoded strings, timestamps in headers and JSON bodies); a click loads one.
- In the detail pane, an `Authorization` or cookie header holding a JWT gets a **Decode JWT** chip with the token's status, timestamps in the JSON viewer get a hover card with the date, and selected text in headers or bodies gets a **Decode… · Copy** pill.

**Diff** compares two exchanges in the detail pane. Start it with **Diff…** in the detail header (or `d`): the selection becomes A and the menu suggests B (a replay's original, the previous or next call to the same endpoint), or **Pick in the list…** (`d` again) lets you click any row in any view. A replay has a one-click **Diff with #n**, and ⌘/Ctrl-click on a row diffs it with the selection. The diff shows the request line and query parameters, header tables (volatile headers such as `Date` and `X-Request-Id` are ignored by default, but listed), and bodies as a line diff with word highlights (JSON pretty-printed first, keys optionally sorted), split or unified, with unchanged lines folded. Bodies over 256 KiB per side, and binary bodies, get a size and same / different check. Esc or × goes back to the exchange.

**Shortcut buttons** sit in the filter bar, right of ★ Saved. Add one with **+** (or the pin on a saved filter, a throttle profile in Rules, or a breakpoint rule): pick an action, its target and a label, and optionally press a key. Keys need a modifier (⌥ key, ⇧⌥ key, Ctrl ⇧ key) or are F2 / F4 / F8 / F9; the editor refuses the GUI's own keys and the browser's, and offers to move a key that another button has. Toggle buttons light up while their filter, profile or breakpoint is on. Right-click a button to edit, move or remove it; **Manage shortcuts…** reorders them all. A keyboard Clear asks for a second press within 3 s. Buttons are kept in this browser's `localStorage` (`pm.shortcuts`). `?` lists every key.

## AI agents (MCP)

`peeling-machine mcp` is a [Model Context Protocol](https://modelcontextprotocol.io) server on stdio that gives an agent read-only access to what a running Peeling Machine has captured, and with `--mcp-allow-write` lets it act on the traffic. It reads the API token from `~/.peeling-machine/api-token` and talks to the API, so start `peeling-machine` first. With the binary on your `PATH`, register it in Claude Code:

```bash
claude mcp add peeling-machine -- peeling-machine mcp
```

| Tool | What it does |
| --- | --- |
| `list_exchanges` | newest-first summaries, filtered by kind (http / ws / tcp / udp), host glob, method, status codes / classes / ranges, path substring, content type, state, has body, errors only, time window, or a GUI query string; `limit` and `before_id` for paging. The instance runs the search, so with `--store=sqlite` it covers the whole saved history |
| `get_exchange` | one exchange: headers plus bodies with `gzip`/`br`/`zstd`/`deflate` undone, JSON pretty-printed, binary as a hex preview, each body capped (`max_body_bytes`) with a note; for a WebSocket, TCP stream or UDP flow its messages (sender, time, size, payload rendered the same way) |
| `get_stats` | counts by status class, method, kind and host, errors, in-flight, durations, over everything captured (the newest 20 000 at most) or a filtered subset |
| `wait_for_exchange` | block until a matching exchange finishes (or starts), with a timeout |
| `list_breakpoints`, `list_held`, `get_rewrite_rules` | what is paused and what rules shape the traffic |

With `--mcp-allow-write` (`claude mcp add peeling-machine -- peeling-machine mcp --mcp-allow-write`) the agent also gets `replay_exchange`, `resend_exchange` (edit and resend), `create_breakpoint` / `update_breakpoint` / `delete_breakpoint`, `release_held` (optionally edited), `abort_held`, `release_held_in_order` and `put_rewrite_rules` (with the `version` check). **That lets an agent send requests with your captured credentials and change your apps' traffic**; header edits keep real secret values the agent never sees, but redaction is not a boundary against an agent with write access. There is no tool to clear captures. See [`docs/mcp.md`](docs/mcp.md#security).

`Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key` and `X-Auth-Token` values are redacted by default (`Bearer [redacted]`, `sid=[redacted]`); add more with `--mcp-redact-header`, or turn it off with `--mcp-show-secrets`. Bodies and URLs are not redacted, and the agent sees decrypted traffic, so route only what you are willing to share with it. Other clients, flags (`--api-url`, `--ca-dir`), the full tool reference and the security notes are in [`docs/mcp.md`](docs/mcp.md).

## Security

Peeling Machine's root CA is an **attack primitive**. Any device that trusts it will accept forged certificates for **any** hostname from this process, which lets Peeling Machine decrypt every TLS connection on that device — not just traffic you intentionally route through the proxy.

Before you install the CA, understand:

- **Install only on devices you own.** Installing this CA on a machine you don't own is indistinguishable from an attacker planting a MITM certificate.
- **Uninstall when finished.** Treat the CA like a debug-only backstage pass, not a permanent trust anchor. The private key lives in `~/.peeling-machine/ca.key` — anyone with access to that file and to your machine's network can decrypt TLS from any device that trusts the CA. On start, a `ca.key` or `api-token` readable by others is tightened to `0600` and the CA directory to `0700`; a `ca.key` that doesn't belong to `ca.crt` is refused (delete both to generate a new root CA, then install the new `ca.crt`).
- **The capture database is decrypted traffic.** With `--store=sqlite`, every captured request and response (bodies up to `--body-cap`, cookies and `Authorization` headers included) is written in the clear to `~/.peeling-machine/captures.db` and kept until retention removes it (a week by default). The file (and its `-wal` / `-shm` companions) is created `0600` and a directory it creates `0700`; an existing directory such as `/tmp` is left as it is, so keep `--store-path` in a private one. Delete the file (or press **Clear**) when you are done, and don't put it in synced or backed-up folders you don't control.
- **The GUI enforces this with a two-checkbox interstitial** before the browser download; the `ca export` CLI prints a `WARN:` banner on stderr. `/api/ca` itself stays an unauthenticated raw PEM so scripted flows like `curl --cacert "$(peeling-machine ca export)" ...` keep working — the friction lives in the UX, not the endpoint.

### API access

The API serves decrypted traffic, so it is locked down:

- **Loopback by default.** `--proxy-addr` / `--api-addr` default to `127.0.0.1`. Other interfaces are an explicit opt-in that prints a `WARN:` (see [Phones and other devices](#phones-and-other-devices-lan-opt-in)).
- **API token.** Generated on first run in `~/.peeling-machine/api-token` (mode `0600`) and required on `/api/*`, except `/api/ca` and `/api/health` (outside `/api`, the phone's pairing page `/setup` is public too). Scripts send `Authorization: Bearer $(peeling-machine api token)`. The GUI never sees the token: when a browser on the same machine opens a page, it gets an `HttpOnly`, `SameSite=Strict` session cookie holding a separate random secret that lives only as long as the server process. Other devices trade the token for that cookie by opening the token link once (again after each restart). Delete the file to rotate the token.
- **DNS-rebinding protection.** The API port only answers `Host` headers that are `localhost`, an IP address, or the `--api-addr` host.
- **CORS.** Only exact `localhost` / `127.0.0.1` / `[::1]` origins, without credentials. `http://localhost.evil.com` doesn't match.
- **CSRF.** The cookie only counts on same-origin requests (`Sec-Fetch-Site` / `Origin`), so a page on another `localhost` port can't act through it. The Vite dev proxy adds the token only to same-origin requests from this machine, so `vite --host` doesn't hand it to the LAN.
- **No proxying into itself.** The proxy refuses requests to its own API or proxy port on this machine (`502`), so a device using the proxy can't pick up the GUI cookie through it. Clients on other machines can't reach this machine's loopback through the proxy at all, including through names that resolve to loopback and through an upstream chain, which keeps Vite and other local-only services off the LAN.

What the token does *not* cover: programs running as you on the same machine can read the token file. Any local program (including other users' on a shared machine) can load the GUI from loopback and receive a session cookie, which works on the API until the server exits; it does not reveal the token. It keeps out web pages and other devices, not local software.

Full details in [`docs/api.md`](docs/api.md#authentication).

### Uninstalling the CA

| Platform | How |
| --- | --- |
| macOS | `security delete-certificate -c "Peeling Machine Root CA"` (prefix `sudo` if installed in the System keychain), or Keychain Access → System/login → delete the `Peeling Machine` certificate. [Apple docs](https://support.apple.com/guide/keychain-access/remove-a-certificate-kyca3004/mac) |
| Windows | `certmgr.msc` → Trusted Root Certification Authorities → Certificates → delete. [Microsoft docs](https://learn.microsoft.com/en-us/windows-hardware/drivers/install/trusted-root-certification-authorities-certificate-store) |
| Linux | Remove the PEM from `/usr/local/share/ca-certificates/` (Debian/Ubuntu) or `/etc/pki/ca-trust/source/anchors/` (RHEL/Fedora), then `update-ca-certificates` / `update-ca-trust`. [Ubuntu docs](https://ubuntu.com/server/docs/security-trust-store) |
| iOS | Settings → General → VPN & Device Management → remove the profile; also turn off full trust in Settings → General → About → Certificate Trust Settings. [Apple docs](https://support.apple.com/guide/iphone/install-or-remove-configuration-profiles-iph6c493b19/ios) |
| Android | Settings → Security → Encryption & credentials → User credentials → remove. [Google docs](https://support.google.com/pixelphone/answer/2844832) |

## API

The contract is frozen in [`docs/api.md`](docs/api.md). Key endpoints:

| Method | Path | Token | Purpose |
| --- | --- | --- | --- |
| `GET` | `/api/exchanges?limit=100` | yes | newest-first list of captured exchanges, with `total`; filter fields (`host`, `method`, `status` list, `status_min`/`max`, `path_contains`, `content_type`, `kind`, `state`, `has_body`, `errored_only`, `since`/`until`/`last_seconds`, `query`) search on the server, `before_id` / `after_id` page, `bodies=0` leaves bodies out (with their sizes) |
| `GET` | `/api/exchanges/{id}` | yes | full detail for one exchange; `?decode=1` adds bodies with `Content-Encoding` undone |
| `DELETE` | `/api/exchanges` | yes | clear every capture (the SQLite database too, with `--store=sqlite`) |
| `POST` | `/api/exchanges/{id}/replay` | yes | re-send a captured request; returns the new exchange (`replay_of` set) |
| `POST` | `/api/replay` | yes | send an ad-hoc / edited request (method, url, headers, base64 body) |
| `GET` `POST` `DELETE` | `/api/breakpoints` | yes | list / add / clear breakpoint rules; `PUT` / `DELETE /api/breakpoints/{id}` edit or remove one |
| `GET` `PUT` | `/api/rewrites` | yes | read / replace every rewrite rule (`version` guards against overwriting a concurrent change) |
| `GET` | `/api/held` | yes | the hold queue; `GET /api/held/{id}` adds the body |
| `POST` | `/api/held/{id}/release` · `/api/held/{id}/abort` | yes | release one hold (optionally with edits) or drop its connection |
| `POST` | `/api/held/release` | yes | release holds in an explicit order: `{"order": [ids…]}` |
| `GET` | `/api/export.har` | yes | the matching exchanges as a HAR 1.2 file (same filter and paging parameters as `/api/exchanges`), streamed |
| `POST` | `/api/import.har` | yes | add a HAR file's entries as new exchanges marked `imported` |
| `GET` | `/api/stream` | yes | Server-Sent Events — one event per finished exchange; `?live=1` adds `exchange_started` / `exchange_updated` |
| `GET` | `/api/ca` | no | download the root CA as PEM (`application/x-x509-ca-cert`, for phones too) |
| `GET` | `/api/health` | no | liveness probe |
| `GET` | `/pair` | as the GUI | pairing page for this computer: QR code, proxy address, CA fingerprint, steps (HTML) |
| `GET` | `/setup` | no | the phone's page the QR code opens: CA download, fingerprint, steps (HTML) |

```bash
# Follow new traffic live:
curl -N -H "Authorization: Bearer $(go run ./cmd/peeling-machine api token)" \
     http://127.0.0.1:9090/api/stream

# ...including exchanges still in flight:
curl -N -H "Authorization: Bearer $(go run ./cmd/peeling-machine api token)" \
     'http://127.0.0.1:9090/api/stream?live=1'
```

## Architecture at a glance

Two listeners, one process:

- `127.0.0.1:8080` is the proxy, HTTP and SOCKS5 told apart by the first byte. Plain HTTP flows through a forwarding handler; a `CONNECT` (or SOCKS5 `CONNECT`) tunnel is routed by its first bytes: TLS is terminated with an SNI-driven forged leaf cert and the cleartext HTTP parsed off the decrypted connection, plain HTTP is parsed directly, anything else is forwarded and recorded as a raw TCP stream. SOCKS5 `UDP ASSOCIATE` relays datagrams; WebSocket frames are parsed off a copy of the spliced bytes.
- `127.0.0.1:9090` serves the REST + SSE API and the GUI, so the proxy port only ever speaks proxy protocol.

Layout:

```
cmd/peeling-machine   CLI entrypoint, wires everything together; record, env, the instance lifecycle (free ports, HAR on exit)
internal/ca           root CA generate-or-load + on-demand leaf certs
internal/proxy        HTTP + HTTPS MITM proxy, SOCKS5, tunnel routing, raw TCP / UDP / WebSocket capture, TLS passthrough, breakpoint + rewrite pause points
internal/breakpoint   breakpoint rules and the hold queue (release / edit / abort / ordered release)
internal/rewrite      rewrite rules (match + actions), the bandwidth throttle, the rules file
internal/filewatch    poll-based hot reload shared by the proxies and rewrites files
internal/transport    pluggable upstream (direct, HTTP / SOCKS5 chains, per-host rules) for requests and raw connections
internal/capture      Store interface: in-memory ring or SQLite, search, fanout of Exchange records (HTTP and streams)
internal/api          REST + SSE server for the GUI, HAR export / import; also serves the embedded SPA
internal/har          HAR 1.2 types, exchange <-> entry conversion, streaming writer, structure check
internal/mcp          MCP server (`peeling-machine mcp`), a client of the API; write tools behind --mcp-allow-write
internal/proxyenv     the address file, the proxy / CA variables for each shell, the CA bundle (record, env, VS Code)
internal/config       flag defaults
web/                  Vite + React + TypeScript GUI; web/dist is //go:embed-ed
vscode/               VS Code extension (TypeScript, its own pnpm project): start / attach, exchanges view, replay, debug + terminal routing
docs/api.md           frozen GUI contract
docs/mcp.md           MCP server setup and tool reference
docs/rewrites.md      rewrite rules schema and semantics
docs/proxies.md       per-host upstream rules schema (--proxies-config)
docs/ci.md            headless / CI use: record, env, the container image
Dockerfile            multi-stage build of a minimal, non-root image
docs/plan.md          build plan / roadmap
CLAUDE.md             architecture notes & invariants for future work
```

## Development

```bash
go test -race ./...                                    # full Go suite (keep it race-clean)
go test ./internal/proxy                               # one package
go test ./internal/proxy -run TestHTTPSConnectIntercept  # one test
go vet ./...

# GUI dev loop — Vite on :5173 with /api proxied to the Go server on 127.0.0.1:9090
cd web && pnpm run dev

cd web && pnpm test                                    # GUI unit tests (Vitest)

cd vscode && pnpm install && pnpm test                 # VS Code extension: type-check + unit tests (Vitest)
cd vscode && pnpm run test:integration                 # ...in VS Code against a freshly built binary (opens a window)
cd vscode && pnpm run package                          # peeling-machine.vsix
```

The Vite dev server proxies `/api/*` (REST + SSE) to `127.0.0.1:9090` and adds the API token from `~/.peeling-machine/api-token` as a bearer header, so you run the Go binary and `pnpm run dev` side by side with nothing to paste. If you run Go with a non-default `--ca-dir` or `--api-addr`, set `PEELING_MACHINE_CA_DIR` / `PEELING_MACHINE_API_URL` (e.g. `http://127.0.0.1:19090`) for Vite. Only Vite and `peeling-machine mcp` read these variables; the binary's other commands take `--ca-dir` / `--api-addr`. For production, `pnpm run build` writes `web/dist`, which the Go binary picks up on its next `go build`. Restore the placeholder with `git checkout web/dist/index.html` before committing.

## License

See [`LICENSE`](LICENSE).
