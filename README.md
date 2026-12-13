# peeling-machine

Peeling Machine is a developer tool for capturing and inspecting local HTTP/HTTPS network traffic. It runs as a local MITM proxy with its own custom Certificate Authority (CA), intercepting, decrypting, and logging requests from browsers and mobile devices for easy API debugging and network analysis.

## Status

**Phases 1–2 + 3a–3c shipped.** The proxy, the REST + SSE API, the React GUI, the CA-download safety interstitial, single-upstream proxy chaining, and per-host rule-based proxy chaining are all in place:

- HTTP and HTTPS traffic routed through the proxy is captured with full headers and bodies (stored copy capped at 1 MiB per body, flagged `truncated`).
- Bodies are streamed, not buffered: server-sent events and long-poll responses reach the browser as they arrive, and large downloads/uploads pass through intact whatever the capture cap. WebSocket (`ws://` / `wss://`) upgrades are tunneled; only the handshake is captured.
- Captures are exposed over a REST + Server-Sent Events API on a second port.
- Root CA is auto-generated on first run; per-host leaf certs are signed on demand. CA download is gated behind a two-checkbox interstitial and the CLI `ca export` emits a `WARN:` banner on stderr.
- A React + TypeScript GUI (in `web/`) is embedded into the Go binary via `//go:embed` and served from the API port — `go build` ships a single self-contained binary.
- The proxy can chain upstream via a single `--upstream-http` / `--upstream-socks5`, or via a JSON rules file (`--proxies-config`) that maps host globs to upstreams with hot reload.
- Any captured request can be replayed, unchanged or edited (method, URL, headers, body), from the GUI or the API. Replays go through the same upstream and capture path as live traffic and show up as new exchanges marked ↻ and linked to their original.

Still planned, in three tracks: capture & network control (breakpoints with manual request ordering, rewrite/throttling, SQLite, inbound SOCKS5, custom protocol decoders), UI/UX (body viewers, filters, views, toolbox, phone pairing), and third-party use (MCP server for AI agents, VS Code extension). See [`docs/plan.md`](docs/plan.md).

## Quick start

Requires Go 1.22+ (tested on 1.26) and Node 20+ with [pnpm](https://pnpm.io) for a first-time GUI build.

```bash
# Build the React GUI once (produces web/dist, which the Go binary embeds).
cd web && pnpm install && pnpm run build && cd ..

# Build the single self-contained Go binary.
go build ./...

# Run (proxy on :8080, API + GUI on :9090, CA stored in ~/.peeling-machine)
go run ./cmd/peeling-machine

# Open the GUI:
open http://localhost:9090/

# Print the root CA path so you can install it into your OS / browser trust store
go run ./cmd/peeling-machine ca export
```

The repo ships a placeholder `web/dist/index.html` so `go build ./...` works before the first `pnpm run build`; rebuild the Go binary after every GUI build to pick up the new bundle.

### Flags

| Flag | Default | Purpose |
| --- | --- | --- |
| `--proxy-addr` | `:8080` | proxy listen address |
| `--api-addr` | `:9090` | REST + SSE listen address |
| `--ca-dir` | `~/.peeling-machine` | where the root CA lives |
| `--buffer-size` | `1000` | in-memory capture ring size |
| `--body-cap` | `1048576` | per-body byte cap for captures |
| `--upstream-http` | *(none)* | chain through an HTTP upstream proxy (e.g. `http://user:pass@host:8080`) |
| `--upstream-socks5` | *(none)* | chain through a SOCKS5 proxy (e.g. `host:1080` or `socks5://user:pass@host:1080`) |
| `--proxies-config` | *(none)* | JSON rules file for per-host upstream dispatch — see [`docs/proxies.md`](docs/proxies.md). Overrides the two flags above. |

## Routing traffic through the proxy

```bash
# Plain HTTP
curl -x http://localhost:8080 http://example.com/

# HTTPS (after trusting the CA, or pass --cacert)
curl --cacert "$(go run ./cmd/peeling-machine ca export)" \
     -x http://localhost:8080 https://example.com/
```

For a browser, set HTTP/HTTPS proxy to `localhost:8080` and import the CA (downloadable at `http://localhost:9090/api/ca`) into the OS / browser trust store. Read [Security](#security) first.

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
- WebSocket upgrades are not replayed as tunnels; binary request bodies can be resent but not edited.

From a script (both endpoints need `Content-Type: application/json`):

```bash
# Re-send exchange 42 unchanged
curl -X POST -H 'Content-Type: application/json' http://localhost:9090/api/exchanges/42/replay

# Send an edited request (body is base64) and link it to exchange 42
curl -X POST -H 'Content-Type: application/json' http://localhost:9090/api/replay -d '{
  "method": "PUT",
  "url": "https://api.example.com/items/1",
  "headers": [["Content-Type", "application/json"]],
  "body": "'"$(printf '{"n":2}' | base64)"'",
  "replay_of": 42
}'
```

Both return the new exchange as JSON, with `replay_of` set. Details in [`docs/api.md`](docs/api.md).

## Security

Peeling Machine's root CA is an **attack primitive**. Any device that trusts it will accept forged certificates for **any** hostname from this process, which lets Peeling Machine decrypt every TLS connection on that device — not just traffic you intentionally route through the proxy.

Before you install the CA, understand:

- **Install only on devices you own.** Installing this CA on a machine you don't own is indistinguishable from an attacker planting a MITM certificate.
- **Uninstall when finished.** Treat the CA like a debug-only backstage pass, not a permanent trust anchor. The private key lives in `~/.peeling-machine/ca.key` — anyone with access to that file and to your machine's network can decrypt TLS from any device that trusts the CA.
- **The GUI enforces this with a two-checkbox interstitial** before the browser download; the `ca export` CLI prints a `WARN:` banner on stderr. `/api/ca` itself stays an unauthenticated raw PEM so scripted flows like `curl --cacert "$(peeling-machine ca export)" ...` keep working — the friction lives in the UX, not the endpoint.

### Uninstalling the CA

| Platform | How |
| --- | --- |
| macOS | `security delete-certificate -c "Peeling Machine Root CA"` (prefix `sudo` if installed in the System keychain), or Keychain Access → System/login → delete the `Peeling Machine` certificate. [Apple docs](https://support.apple.com/guide/keychain-access/remove-a-certificate-kyca3004/mac) |
| Windows | `certmgr.msc` → Trusted Root Certification Authorities → Certificates → delete. [Microsoft docs](https://learn.microsoft.com/en-us/windows-hardware/drivers/install/trusted-root-certification-authorities-certificate-store) |
| Linux | Remove the PEM from `/usr/local/share/ca-certificates/` (Debian/Ubuntu) or `/etc/pki/ca-trust/source/anchors/` (RHEL/Fedora), then `update-ca-certificates` / `update-ca-trust`. [Ubuntu docs](https://ubuntu.com/server/docs/security-trust-store) |
| iOS | Settings → General → VPN & Device Management → remove the profile; also turn off full trust in Settings → General → About → Certificate Trust Settings. [Apple docs](https://support.apple.com/guide/iphone/install-or-remove-configuration-profiles-iph6c493b19/ios) |
| Android | Settings → Security → Encryption & credentials → User credentials → remove. [Google docs](https://support.google.com/pixelphone/answer/2844832) |

## API

The GUI contract is frozen in [`docs/api.md`](docs/api.md). Key endpoints:

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/exchanges?limit=100` | newest-first list of captured exchanges |
| `GET` | `/api/exchanges/{id}` | full detail for one exchange |
| `DELETE` | `/api/exchanges` | clear the in-memory buffer |
| `POST` | `/api/exchanges/{id}/replay` | re-send a captured request; returns the new exchange (`replay_of` set) |
| `POST` | `/api/replay` | send an ad-hoc / edited request (method, url, headers, base64 body) |
| `GET` | `/api/stream` | Server-Sent Events — one event per new exchange |
| `GET` | `/api/ca` | download the root CA as PEM |
| `GET` | `/api/health` | liveness probe |

```bash
# Follow new traffic live:
curl -N http://localhost:9090/api/stream
```

## Architecture at a glance

Two listeners, one process:

- `:8080` is the proxy. Plain HTTP flows through a forwarding handler; HTTPS hijacks the `CONNECT` tunnel, TLS-terminates with an SNI-driven forged leaf cert, and then parses cleartext HTTP off the decrypted connection.
- `:9090` serves the REST + SSE API so the proxy port only ever speaks proxy protocol.

Layout:

```
cmd/peeling-machine   CLI entrypoint, wires everything together
internal/ca           root CA generate-or-load + on-demand leaf certs
internal/proxy        HTTP + HTTPS MITM proxy, CONNECT handler
internal/transport    pluggable upstream RoundTripper (direct today, chained proxies later)
internal/capture      bounded ring buffer + fanout of Exchange records
internal/api          REST + SSE server for the GUI; also serves the embedded SPA
internal/config       flag defaults
web/                  Vite + React + TypeScript GUI; web/dist is //go:embed-ed
docs/api.md           frozen GUI contract
docs/plan.md          build plan / roadmap
CLAUDE.md             architecture notes & invariants for future work
```

## Development

```bash
go test ./...                                          # full Go suite
go test ./internal/proxy                               # one package
go test ./internal/proxy -run TestHTTPSConnectIntercept  # one test
go vet ./...

# GUI dev loop — Vite on :5173 with /api proxied to the Go server on :9090
cd web && pnpm run dev
```

The Vite dev server proxies `/api/*` (REST + SSE) to `localhost:9090`, so you run the Go binary and `pnpm run dev` side by side. For production, `pnpm run build` writes `web/dist` which the Go binary picks up on its next `go build`.

## License

See [`LICENSE`](LICENSE).
