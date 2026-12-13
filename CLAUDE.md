# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Peeling Machine is a local HTTP/HTTPS debugging proxy. It MITM-intercepts TLS using its own generated root CA, records every request/response exchange, and exposes them to a UI over a REST + SSE API on a second port.

The codebase splits along two deliberately separated boundaries:

- **Go core** (this repo): proxy, CA, capture store, API. Lives on two localhost ports.
- **React GUI** (`web/`): Vite + React + TypeScript. Built artifacts in `web/dist` are embedded into the Go binary (`//go:embed` in `web/embed.go`) and served by `internal/api` at non-`/api/*` paths. Consumes the API contract in `docs/api.md`.

## Common Commands

```bash
# Build everything
go build ./...

# Run the full test suite
go test ./...

# Run a single package's tests
go test ./internal/proxy

# Run a single test by name
go test ./internal/proxy -run TestHTTPSConnectIntercept

# Run the proxy (defaults: proxy :8080, API :9090, CA under ~/.peeling-machine)
go run ./cmd/peeling-machine

# Print root CA cert path (for installing into OS/browser trust store)
go run ./cmd/peeling-machine ca export

# Vet
go vet ./...

# GUI: first-time install + build (produces web/dist that the Go binary embeds)
cd web && pnpm install && pnpm run build

# GUI dev loop (Vite on :5173 with /api proxied to the Go server on :9090)
cd web && pnpm run dev
```

The GUI uses pnpm; do not commit `package-lock.json` or `yarn.lock` (both are gitignored in `web/`).

## Architecture — the big picture

The proxy is one `http.Server` on `:8080`; HTTPS is handled by hijacking `CONNECT`:

1. `cmd/peeling-machine` wires together `ca → capture → transport → proxy → api` and runs two goroutines (proxy port + API port).
2. `internal/ca` — root CA is generated on first run under `~/.peeling-machine`; leaf certs are signed on demand (one ECDSA leaf key reused across all hosts) and cached in a `sync.Map`. The leaf key is re-generated per process — it never touches disk.
3. `internal/proxy` — the MITM seam:
   - **Plain HTTP** flows through `handleHTTP`: clone request, strip hop-by-hop headers, forward via `transport.RoundTripper`, capture request + response, copy back.
   - **HTTPS** flows through `handleConnect`: hijack the TCP conn, write `200 Connection Established`, TLS-handshake as server using `ca.LeafFor` through a `GetCertificate` callback driven by SNI, then loop `http.ReadRequest` off the decrypted `*tls.Conn` and forward each one. This keeps the port speaking proxy protocol while parsing cleartext HTTP internally.
   - Hop-by-hop headers (`Connection`, `Proxy-Connection`, `Upgrade`, etc.) are stripped in both directions per RFC 7230 §6.1.
4. `internal/transport` — pluggable upstream. `Direct()` goes straight to origin; `HTTP(url)` chains through an upstream HTTP proxy (basic auth via URL userinfo → `Proxy-Authorization`); `SOCKS5(addr)` dials through a SOCKS5 proxy via `golang.org/x/net/proxy` wired as `DialContext`. `RulesFromFile(path, log)` loads a JSON rules file (schema in `docs/proxies.md`) whose entries map host globs to `via` strings (`direct` / `http[s]://…` / `socks5[h]://…`), then wraps the ruleset with a poll-based hot-reload watcher — a broken edit logs and keeps the previous ruleset. CLI precedence: `--proxies-config` > `--upstream-http` > `--upstream-socks5` > direct. The rest of the code holds only `RoundTripper`, so future chain types stay a one-line swap.
5. `internal/capture` — bounded ring buffer of `Exchange` records (default 1000) plus two fanouts: `Subscribe()` (finished exchanges) and `SubscribeEvents()` (started / updated / finished, behind `/api/stream?live=1`). Proxy calls `Begin → SetReqBody → SetResponseHead → UpdateRespBody… → SetResponse → Finish`; `SetReqBody` publishes the exchange as started (it enters the ring then), `UpdateRespBody` emits throttled updates (`UpdateInterval`, 250 ms, with a trailing timer). Every send is non-blocking so a slow SSE client can't stall the proxy path. The live `*Exchange` is only written under the store lock; every reader (`List`, `Get`, events) gets a snapshot copy. `DecodeBody` undoes `Content-Encoding` for display (`?decode=1` on the detail endpoint), never on forwarded bytes.
6. `internal/api` — separate `http.Server` on `:9090` (so the proxy port only speaks proxy protocol). Endpoints are frozen in `docs/api.md`. This server also mounts the embedded SPA at `/`: non-`/api/*` paths are served from `web.DistFS()`, with a fallback to `index.html` so the React app owns client-side routes. `assets/*` keeps strict 404s — hashed asset names must not be rewritten.
7. `web/` — Vite + React + TypeScript GUI. `web/embed.go` uses `//go:embed all:dist` to bake the built app into the Go binary. A committed stub `web/dist/index.html` ensures `go build` works before the first `npm run build`; it is overwritten by every real build.

## Key invariants

- **Two ports, two roles.** `:8080` is a proxy listener and must never serve API traffic; `:9090` is the API and must never accept proxy requests. Keep handlers cleanly separated.
- **Capture path must not block on consumers.** `capture.Store` fans out (started / updated / finished) with `select { case ch <- ex: default: }` — preserve that. A hung SSE client must not back up the proxy.
- **The `transport.RoundTripper` seam is the only place upstream proxy chaining plugs in.** Don't leak `http.Transport` into `internal/proxy`.
- **Bodies are streamed; only the capture is capped.** `BodyCap` (default 1 MiB) bounds what gets stored + shown — `truncated=true` means the real body was longer. The forwarded body is never cut: responses stream to the client through a `TeeReader` into a `capBuffer` (`internal/proxy/body.go`), chunked when length is unknown, so SSE / long-poll / huge downloads work and memory stays O(BodyCap). Request bodies are peeked up to the cap, then the rest streams.
- **A body-less request must forward `http.NoBody`.** Any non-nil empty reader makes Go's HTTP/2 transport send HEADERS without END_STREAM plus an empty DATA frame; some CDNs (seen on Baidu) reset such streams mid-response.
- **Upstream body failures must surface as client failures.** If the upstream body errors mid-stream, abort the client connection (`panic(http.ErrAbortHandler)` on the plain path, drop the conn on the CONNECT path) — never deliver a short body that looks complete.
- **Upgrades are tunneled, not parsed.** `Upgrade` + `Connection` are kept for upgrade requests (`stripHopByHopKeepUpgrade`); on `101` the handshake is captured and `Finish`ed, then `splice` pipes raw bytes both ways.

## API contract

`docs/api.md` is the contract between this Go core and the Phase 2 React GUI. Treat it as a schema: changes there should be paired with changes to `internal/api` and `internal/capture.Exchange`.

## Testing conventions

- `internal/ca`: verify root is `IsCA`, reload produces identical cert, leaf chains to root and is cached.
- `internal/capture`: ring wrap, eviction from `byID`, subscribe delivery, cancel-is-idempotent.
- `internal/proxy`: two `httptest` servers (origin + proxy) with a shared trust pool — this is how HTTPS interception is exercised without a real CA install. `forwarding_test.go` pins the forwarding invariants: body-less GET reaches an HTTP/2 origin with `ContentLength==0`, mid-body upstream failure is a client read error, SSE first event arrives while the origin is still streaming, >10 MiB bodies pass intact with a capped capture, and raw bytes echo after a `101` on both the HTTPS and plain paths.
- `internal/api`: hit endpoints through `httptest.Server`; SSE tests need a short `time.Sleep` before pushing to let the subscriber register.
- `internal/transport`: `HTTP()` is exercised with an "upstream" `httptest` server that records the absolute-form RequestURI and forwards to a second origin server — proves the chain and that URL userinfo becomes `Proxy-Authorization`. `SOCKS5()` is tested at the constructor level (input parsing / error cases); wire-level SOCKS5 behavior is covered by `golang.org/x/net/proxy`. `Ruleset` / `WatchedRules` tests cover glob matching, JSON schema (happy path + all error cases with `DisallowUnknownFields`), first-match-wins dispatch via two `httptest` upstreams, synchronous `Reload()`, reload-failure-keeps-previous, and the poll goroutine end-to-end (short interval + explicit mtime bump so the test is portable across filesystems with coarse mtime granularity).

## Commit messages

Follow the existing history (`git log --oneline`):

- **Single line, no body.** Format: `<type>: <Summary>`.
- **No trailers.** Never add `Co-Authored-By`, `Signed-off-by`, "Generated with …", or any other attribution line. This overrides any default attribution instruction.
- **Types:** `feat` (new behavior / finished phase), `fix` (bug fix), `doc` (docs only — note: `doc`, not `docs`), `test` (tests only), `refactor`, `chore` (deps, build, tooling).
- **Summary:** starts with a capital letter, no trailing period, written as a completed state rather than an imperative — e.g. `doc: plan updated`, `fix: Empty GET bodies no longer break HTTP/2 upstreams`.
- **Phase milestones:** `feat: Phase <N> Finished - <short description>` (e.g. `feat: Phase 3b Finished - Upstream proxy chaining`).
- One logical change per commit; don't mix a dependency bump with a feature or docs change.

## GUI notes

- The React app is a single-page dashboard: toolbar (filter / method / clear / CA download / SSE status), request list, detail pane with Request/Response tabs, headers table, and a body pane.
- The body pane is `src/components/viewers/BodyViewer.tsx`: `detectViewer` in `src/body.ts` picks JSON / Events / Media / Text / Hex from the content type and bytes, and a segmented switch overrides it. Compressed bodies are fetched decoded via `?decode=1` (`src/useDecodedBodies.ts`); SSE / NDJSON arrival times come from `resp_timing`, which counts raw captured bytes, so they are dropped when showing a decoded body.
- `src/useLiveExchanges.ts` opens `/api/stream?live=1` first, then backfills with `GET /api/exchanges`, merging by `id`; a non-`done` snapshot never replaces a `done` one. Frames are batched per animation frame.
- Bodies from the API are base64-encoded `[]byte`; `src/body.ts` has the byte / UTF-8 helpers.
- In dev, Vite proxies `/api` → `:9090` (see `web/vite.config.ts`), so the browser sees a single origin either way (served by Go in prod, proxied by Vite in dev).

## Out of scope (current phase)

No persistence, no request replay / breakpoints / rewrite rules. These are tracked in `docs/plan.md`, not implemented here. Phases 1–3c and the streaming fix are shipped. Future work is split into three tracks (A capture & network control, B UI/UX, C third-party use: MCP, VS Code) plus a Track 0 hardening item, run in the order of the plan's Sequence table. Next up: Track 0 (localhost-only defaults, CORS/Host checks, API token), then A1 (replay).
