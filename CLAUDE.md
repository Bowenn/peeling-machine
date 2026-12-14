# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Peeling Machine is a local HTTP/HTTPS debugging proxy. It MITM-intercepts TLS using its own generated root CA, records every request/response exchange, and exposes them to a UI over a REST + SSE API on a second port.

The codebase splits along two deliberately separated boundaries:

- **Go core** (this repo): proxy, CA, capture store, API. Lives on two loopback ports (`127.0.0.1:8080` / `127.0.0.1:9090`); other interfaces are an explicit opt-in.
- **React GUI** (`web/`): Vite + React + TypeScript. Built artifacts in `web/dist` are embedded into the Go binary (`//go:embed` in `web/embed.go`) and served by `internal/api` at non-`/api/*` paths. Consumes the API contract in `docs/api.md`.

## Common Commands

```bash
# Build everything
go build ./...

# Run the full test suite (always with -race; it must pass)
go test -race ./...

# Run a single package's tests
go test ./internal/proxy

# Run a single test by name
go test ./internal/proxy -run TestHTTPSConnectIntercept

# Run the proxy (defaults: proxy 127.0.0.1:8080, API 127.0.0.1:9090, CA + API token under ~/.peeling-machine)
go run ./cmd/peeling-machine

# Run with rewrite rules kept in a file (hot-reloaded; GUI / API edits are saved to it; see docs/rewrites.md)
go run ./cmd/peeling-machine --rewrites ~/.peeling-machine/rewrites.json

# Print the API token (for curl, scripts, the MCP server) / the GUI link with the token (for a phone)
go run ./cmd/peeling-machine api token
go run ./cmd/peeling-machine api url

# MCP server on stdio against the running instance (read-only; see docs/mcp.md)
go run ./cmd/peeling-machine mcp --api-url http://127.0.0.1:9090

# Print root CA cert path (for installing into OS/browser trust store)
go run ./cmd/peeling-machine ca export

# Vet
go vet ./...

# GUI: first-time install + build (produces web/dist that the Go binary embeds)
cd web && pnpm install && pnpm run build

# GUI dev loop (Vite on :5173 with /api proxied to the Go server on :9090)
cd web && pnpm run dev

# GUI unit tests (Vitest)
cd web && pnpm test
```

The GUI uses pnpm; do not commit `package-lock.json` or `yarn.lock` (both are gitignored in `web/`).

## Architecture — the big picture

The proxy is one `http.Server` on `127.0.0.1:8080`; HTTPS is handled by hijacking `CONNECT`:

1. `cmd/peeling-machine` wires together `ca → capture → transport → proxy → api` and runs two goroutines (proxy port + API port).
2. `internal/ca` — root CA is generated on first run under `~/.peeling-machine`; leaf certs are signed on demand (one ECDSA leaf key reused across all hosts) and cached in a `sync.Map`. The leaf key is re-generated per process — it never touches disk.
3. `internal/proxy` — the MITM seam:
   - **Plain HTTP** flows through `handleHTTP`: clone request, strip hop-by-hop headers, forward via `transport.RoundTripper`, capture request + response, copy back.
   - **HTTPS** flows through `handleConnect`: hijack the TCP conn, write `200 Connection Established`, TLS-handshake as server using `ca.LeafFor` through a `GetCertificate` callback driven by SNI, then loop `http.ReadRequest` off the decrypted `*tls.Conn` and forward each one. This keeps the port speaking proxy protocol while parsing cleartext HTTP internally.
   - Hop-by-hop headers (`Connection`, `Proxy-Connection`, `Upgrade`, etc.) are stripped in both directions per RFC 7230 §6.1.
   - **Replay** (`Server.Replay`) reissues a request with no client attached, through the same `beginExchange` (capture, `http.NoBody`, hop-by-hop stripping) and `forward` / `holdResponse` helpers as live traffic, and records it with `ReplayOf` set. It reads the response only up to the capture cap. `internal/api/replay.go` drives it through the `api.Replayer` interface.
   - **Breakpoints** (`hold.go`) pause an exchange at two seams shared by the plain path, the CONNECT loop and Replay: `forward` (request phase: after `beginExchange`, before `roundTrip`) and `holdResponse` (response phase: after upstream headers, before anything is written to the client). A hold registers with `breakpoint.Manager` and blocks only the goroutine serving that exchange. While a response is held, a `readAhead` goroutine reads its body into a bounded buffer (capture cap) for display; after release that buffer is the body the proxy streams from (a bounded pipe), so released responses keep streaming. Edits are applied in place (`applyRequestEdit` / `applyResponseEdit`); abort returns `errHoldAborted` and the caller drops the client connection.
   - **Rewrites** (`rewrite.go`) wrap the same two seams: callers go through `requestPhase` (match the rules once → `Plan.ApplyRequest` headers / URL → `forward` → `send`: request delay, upload throttle, then `roundTrip` or the rule's `localResponse`) and `responsePhase` (`Plan.ApplyResponse` headers → `holdResponse` → response delay → `rewrite.Throttle` on the body). Rewrites run before breakpoints at each seam, so a hold shows the rewritten exchange and its edit wins. `recordRewrites` stores what took effect in `Exchange.Rewrites`.
4. `internal/transport` — pluggable upstream. `Direct()` goes straight to origin; `HTTP(url)` chains through an upstream HTTP proxy (basic auth via URL userinfo → `Proxy-Authorization`); `SOCKS5(addr)` dials through a SOCKS5 proxy via `golang.org/x/net/proxy` wired as `DialContext`. `RulesFromFile(path, log)` loads a JSON rules file (schema in `docs/proxies.md`) whose entries map host globs to `via` strings (`direct` / `http[s]://…` / `socks5[h]://…`), then watches it with `internal/filewatch` (poll-based mtime watcher shared with the rewrites file: a broken edit keeps the previous rules and warns once per broken version, a missing file warns once per outage; `Update` lets a writer save the file without the next poll reloading it). CLI precedence: `--proxies-config` > `--upstream-http` > `--upstream-socks5` > direct. The rest of the code holds only `RoundTripper`, so future chain types stay a one-line swap.
5. `internal/breakpoint` — rules (`Rule`: phase, host glob, path glob, method, per-rule timeout; first enabled match wins) and the hold queue. `Register` + `Wait` is the proxy side; `Release` (optionally with an `Edit`), `Abort` and `ReleaseInOrder` are the API side. Whoever removes a hold from the map under the lock (`claim`) decides it; `Wait` falls back to `timeout` / `client_gone` only if it claims first. Releases wait (up to `HandoffTimeout`, 10 s) for the proxy's `Decision.Handoff()`: request phase fires on `httptrace.WroteRequest` (or when `RoundTrip` returns), response phase when the read-ahead buffer has been written out. `ReleaseInOrder` claims every id at once, then releases them one by one after each handoff, so the order is real at the wire.
6. `internal/rewrite` — rewrite rules (schema in `docs/rewrites.md`): `Rule` = `Match` (method, host glob, path glob with `*` crossing `/`, header name + value glob) + `Action`s (`set-header`, `remove-header`, `rewrite-url`, `delay`, `bandwidth`, `return-status`, `mock-body`). `ParseFile` / `Validate` are strict (unknown fields, fields foreign to an action type, hop-by-hop / `Content-Length` headers, CR/LF in values are errors) and normalize (IDs `rule-<n>`, `enabled` defaults true, phases defaulted). `Manager` holds an immutable rule set behind an atomic pointer plus a `version`; `FromFile` hot-reloads via `filewatch`, `Put(rules, ifVersion)` validates, writes the file atomically (when there is one) and swaps — `ErrConflict` on a stale version. `Manager.Match(req)` returns a per-exchange `Plan` (nil when nothing matches; a nil `*Manager` / `*Plan` is a no-op). Every enabled matching rule applies in order: delays add up, lowest bandwidth wins, first status / body win for local answers. `Throttle` is a token bucket (50 ms burst, min 64 B) that only waits before reading, so errors / EOF pass through and an idle stream's next chunk is immediate.
7. `internal/capture` — bounded ring buffer of `Exchange` records (default 1000) plus two fanouts: `Subscribe()` (finished exchanges) and `SubscribeEvents()` (started / updated / finished, behind `/api/stream?live=1`). Proxy calls `Begin → SetReqBody → SetResponseHead → UpdateRespBody… → SetResponse → Finish`; `SetReqBody` publishes the exchange as started (it enters the ring then), `SetHeld` / `EndHold` mark a breakpoint hold (`state: "held"` + `Hold`, then a `HoldRecord` in `Holds`), `SetRewrites` records the rewrite rules that touched it, `UpdateRespBody` emits throttled updates (`UpdateInterval`, 250 ms, with a trailing timer). Every send is non-blocking so a slow SSE client can't stall the proxy path. Every mutation bumps `Rev`, the only reliable "which snapshot is newer" signal now that a request-phase hold sends `state` back from `held` to `pending`. The live `*Exchange` is only written under the store lock; every reader (`List`, `Get`, events) gets a snapshot copy. `DecodeBody` undoes `Content-Encoding` for display (`?decode=1` on the detail endpoint), never on forwarded bytes.
8. `internal/api` — separate `http.Server` on `127.0.0.1:9090` (so the proxy port only speaks proxy protocol). Endpoints are frozen in `docs/api.md`. `auth.go` guards the whole port: a `Host` allowlist (localhost, IP literals, the configured API host) blocks DNS rebinding, and `/api/*` needs the token from `~/.peeling-machine/api-token` as `Authorization: Bearer` or the `pm_session_<port>` cookie. The cookie holds a random per-process session secret, never the token. A top-level navigation (`Sec-Fetch-Mode: navigate` + `Sec-Fetch-Dest: document`, when sent) to a GUI page from a loopback peer sets it; non-loopback peers must open `/?token=…` first, which swaps the token for the cookie. `/api/ca` and `/api/health` stay public. CORS allows exact loopback origins only, without credentials. This server also mounts the embedded SPA at `/`: non-`/api/*` paths are served from `web.DistFS()`, with a fallback to `index.html` so the React app owns client-side routes. `assets/*` keeps strict 404s — hashed asset names must not be rewritten.
9. `web/` — Vite + React + TypeScript GUI. `web/embed.go` uses `//go:embed all:dist` to bake the built app into the Go binary. A committed placeholder `web/dist/index.html` (a "build the GUI with pnpm" page) ensures `go build` works before the first `pnpm run build`. Every real build overwrites it: run `git checkout web/dist/index.html` before committing, so the hashed build never lands in git.

10. `internal/mcp` — `peeling-machine mcp`, a read-only MCP server on stdio (official Go SDK, `github.com/modelcontextprotocol/go-sdk`). It is only a client of the HTTP API (bearer token read from `<ca-dir>/api-token` on every request, or `PEELING_MACHINE_API_TOKEN`) and never starts a proxy. Tools: `list_exchanges`, `get_exchange` (`?decode=1`, text/pretty JSON/hex, capped), `get_stats`, `wait_for_exchange` (`/api/stream?live=1`, backfills from the list when given `after_id`). Filters live in `filter.go` behind the `Searcher` interface: today `clientSearch` filters `GET /api/exchanges` locally; A4's server-side search plugs in there. `redact.go` masks sensitive headers unless `--mcp-show-secrets`. `main.go` only dispatches to `mcp.Main`.

## Key invariants

- **Two ports, two roles.** `:8080` is a proxy listener and must never serve API traffic; `:9090` is the API and must never accept proxy requests. Keep handlers cleanly separated.
- **Capture path must not block on consumers.** `capture.Store` fans out (started / updated / finished) with `select { case ch <- ex: default: }` — preserve that. A hung SSE client must not back up the proxy.
- **The `transport.RoundTripper` seam is the only place upstream proxy chaining plugs in.** Don't leak `http.Transport` into `internal/proxy`.
- **Loopback is trusted only because the proxy can't reach the API.** The API gives the GUI cookie to loopback peers, and proxied requests arrive from loopback, so `main` wraps the upstream in `transport.GuardSelf(…, APIAddr, ProxyAddr)`: it refuses our own ports on this machine, and refuses any loopback destination for a client on another machine. `proxy.serve` records the client with `transport.WithClientAddr`. For remote clients `GuardSelf` also resolves the destination name itself (request context, 5 s cap) and refuses loopback / unspecified answers, since HTTP / SOCKS5 upstreams resolve on the upstream; `Direct()` additionally re-checks the dialled IP for remote clients on a separate connection pool. Anything new that sends requests on a user's behalf (replay, MCP) must go through that wrapped transport.
- **The cookie is CSRF-checked; bearer is not.** Cookies aren't port-scoped, so `authorized(r, true)` only accepts the cookie on same-origin requests (`Sec-Fetch-Site`, `Origin` vs `Host`). The Vite proxy applies the same rule, and only adds the token for loopback peers (`vite --host` puts it on the LAN).
- **Every `/api/*` route needs the token** unless it's added to `publicAPIPaths` in `internal/api/auth.go` on purpose. New routes get this for free from `guard`; tests that build `Server` without a `Token` run with auth off.
- **Bodies are streamed; only the capture is capped.** `BodyCap` (default 1 MiB) bounds what gets stored + shown — `truncated=true` means the real body was longer. The forwarded body is never cut: responses stream to the client through a `TeeReader` into a `capBuffer` (`internal/proxy/body.go`), chunked when length is unknown, so SSE / long-poll / huge downloads work and memory stays O(BodyCap). Request bodies are peeked up to the cap, then the rest streams.
- **A body-less request must forward `http.NoBody`.** Any non-nil empty reader makes Go's HTTP/2 transport send HEADERS without END_STREAM plus an empty DATA frame; some CDNs (seen on Baidu) reset such streams mid-response.
- **Upstream body failures must surface as client failures.** If the upstream body errors mid-stream, abort the client connection (`panic(http.ErrAbortHandler)` on the plain path, drop the conn on the CONNECT path) — never deliver a short body that looks complete.
- **A hold blocks one exchange, never the proxy.** Waiting happens only in the goroutine serving that exchange; `breakpoint.Manager` holds its lock for map edits only, and store updates stay non-blocking. Every hold has a deadline (`--hold-timeout`, default 2 min, or the rule's `timeout_ms`) that releases it unchanged; don't add a hold path without one. Response-phase holds must not buffer more than the capture cap: an unedited (or header-only edited) release streams on from `readAhead`; only an edited body replaces it.
- **Rewrites run before breakpoints, and match once.** Rules are matched against the request as the client sent it, at the start of `requestPhase`; header / URL rewrites happen before the request hold, delays and throttles after it. Upgrades (101) skip `responsePhase`'s rewrites, delay and throttle. A phase's delay is bounded (`MaxDelayMS`, 5 min, also for the sum over rules) like a hold. A local answer closes (drains) the request body: inside a tunnel, unread body bytes would be parsed as the next request. The upload throttle never wraps `http.NoBody`; the download throttle only wraps bodies that are allowed. A local answer (`return-status` / `mock-body`) still passes through both breakpoints, and the request handoff fires without an upstream write.
- **Ordering is per connection.** HTTP/1.1 is serial on one connection, so `ReleaseInOrder` reorders across connections only; the CONNECT loop handles one request at a time per tunnel.
- **Upgrades are tunneled, not parsed.** `Upgrade` + `Connection` are kept for upgrade requests (`stripHopByHopKeepUpgrade`); on `101` the handshake is captured and `Finish`ed, then `splice` pipes raw bytes both ways.

- **MCP stays an API client.** `internal/mcp` must not import `proxy`, `transport` or touch the store directly; everything goes through `docs/api.md`, so it works against any running instance and inherits the API's auth. Stdout is the MCP protocol: log to stderr only. Tools stay read-only until C2 adds write tools behind `--mcp-allow-write`. Header redaction is on by default; new tools that show headers must go through `Redactor`.

## API contract

`docs/api.md` is the contract between this Go core and its clients (the React GUI, scripts, and the MCP server in `internal/mcp`). Treat it as a schema: changes there should be paired with changes to `internal/api` and `internal/capture.Exchange`.

## Testing conventions

- `internal/ca`: verify root is `IsCA`, reload produces identical cert, leaf chains to root and is cached.
- `internal/capture`: ring wrap, eviction from `byID`, subscribe delivery, cancel-is-idempotent.
- `internal/proxy`: two `httptest` servers (origin + proxy) with a shared trust pool — this is how HTTPS interception is exercised without a real CA install. `forwarding_test.go` pins the forwarding invariants: body-less GET reaches an HTTP/2 origin with `ContentLength==0`, mid-body upstream failure is a client read error, SSE first event arrives while the origin is still streaming, >10 MiB bodies pass intact with a capped capture, and raw bytes echo after a `101` on both the HTTPS and plain paths.
- Run everything with `go test -race ./...`; the suite must stay race-clean. Don't let tests write fields a running goroutine reads; take them as constructor parameters (see `rulesFromFile` in `internal/transport/rules.go`).
- `internal/proxy/hold_test.go`: holds on both phases, each on the plain and CONNECT paths (`forBoth`), via `holdRig` (a proxy with a `breakpoint.Manager`, clients with keep-alives off so each request is its own connection). The ordered-release test fires A then B, releases B before A, and asserts the origin saw B first (5 rounds); others cover timeout, abort (client read error + recorded error), request/response edits, client-gone, a released SSE still streaming, and Replay being held.
- `internal/rewrite`: strict parsing (one case per refusal), normalization (IDs, defaults), matching per field, every action through `ApplyRequest` / `ApplyResponse` and how rules combine, `rewrite-url` both forms (default port dropped for regexps), hits, throttle rate within a tolerance (20 000 B at 20 000 B/s ≈ 0.95 s) and idle burst / error pass-through, `Manager` versions / conflicts / copies, file write-back, hot reload, broken edit warned once, poll loop.
- `internal/filewatch`: change-only reloads, broken edit kept + warned once (again for the next broken version), file missing from the start vs removed later, the poll loop.
- `internal/proxy/rewrite_test.go`: each action end to end on both paths (`forBoth`, via `newRewriteRig`), throttle timing up and down, the streaming invariants with a throttle on (SSE first event, >10 MiB intact, upstream failure aborts, body-less GET to HTTP/2, upgrade tunneled with only the request header recorded), rewrites before breakpoints (hold shows the rewrite, edit wins), a mocked request through both holds, replay + runtime rule change.
- `internal/breakpoint`: glob matching, rule validation, first-match-wins, batch validation (nothing released on an unknown id), timeouts and a proxy that never hands off.
- `internal/api`: hit endpoints through `httptest.Server`; SSE tests need a short `time.Sleep` before pushing to let the subscriber register. `rewrites_test.go` covers GET / PUT (validation, unknown fields, stale `version` → 409, file write-back) and 503 without a manager. `newAPI` runs with auth off; `auth_test.go` uses `newTokenAPI` for the token, cookie, Host allowlist and CORS cases (non-loopback peers via `httptest.NewRecorder` with a LAN `RemoteAddr`).
- `internal/mcp`: tools run against a real `api.Server` with a token (`newTestAPI`) over an in-memory MCP client session (`mcp.NewInMemoryTransports`); exchanges are added straight into the store. Covers each filter, paging, wrong token / unreachable errors, redaction on and off, gzip decode + JSON pretty-print, body capping, binary hex, `wait_for_exchange` backfill / live / `started` / timeout.
- `internal/transport`: `HTTP()` is exercised with an "upstream" `httptest` server that records the absolute-form RequestURI and forwards to a second origin server — proves the chain and that URL userinfo becomes `Proxy-Authorization`. `SOCKS5()` is tested at the constructor level (input parsing / error cases); wire-level SOCKS5 behavior is covered by `golang.org/x/net/proxy`. `Ruleset` / `WatchedRules` tests cover glob matching, JSON schema (happy path + all error cases with `DisallowUnknownFields`), first-match-wins dispatch via two `httptest` upstreams, synchronous `Reload()`, reload-failure-keeps-previous, warn-once on broken edits and missing files, and the poll goroutine end-to-end (short interval passed to `rulesFromFile` + explicit mtime bump so the test is portable across filesystems with coarse mtime granularity). `GuardSelf` is table-tested against loopback / unspecified / `localhost` destinations on the guarded ports; its name resolution for remote clients goes through an injectable lookup (`guardSelf(rt, lookup, …)`), with a fake DNS table and an `HTTP()` upstream standing in for a chain.

## Commit messages

Follow the existing history (`git log --oneline`):

- **Single line, no body.** Format: `<type>: <Summary>`.
- **No trailers.** Never add `Co-Authored-By`, `Signed-off-by`, "Generated with …", or any other attribution line. This overrides any default attribution instruction.
- **Types:** `feat` (new behavior / finished phase), `fix` (bug fix), `doc` (docs only — note: `doc`, not `docs`), `test` (tests only), `refactor`, `chore` (deps, build, tooling).
- **Summary:** starts with a capital letter, no trailing period, written as a completed state rather than an imperative — e.g. `doc: plan updated`, `fix: Empty GET bodies no longer break HTTP/2 upstreams`.
- **Phase milestones:** `feat: Phase <N> Finished - <short description>` (e.g. `feat: Phase 3b Finished - Upstream proxy chaining`).
- One logical change per commit; don't mix a dependency bump with a feature or docs change.

## GUI notes

- The React app is a single-page dashboard: toolbar (count / SSE status / breakpoints / rules / CA download / clear), filter bar, request list, detail pane with Request/Response tabs, headers table, and a body pane.
- Rewrite rules live in `src/components/rules/` (self-contained: `rulesApi.ts` types + calls, `rules.css`): `RulesPanel` is a wide modal opened from the toolbar's **⇄ Rules** button (passed to `Toolbar` as `children`). Throttle profiles (rules with an empty match and only delay / bandwidth, plus the `PROFILES` presets) and the per-row on/off checkbox save at once; table edits are a draft until Save. Every PUT sends the `version` it read and shows a reload button on 409. `rulesApi.clean` drops empty fields, since the server rejects fields foreign to an action type.
- Breakpoints live in `src/components/breakpoints/` (self-contained, own `breakpoints.css`): `BreakpointsDrawer` (right-hand drawer; floats over the detail pane below 1200 px) holds `HoldQueue` (reorder by drag or ↑/↓, per-item release / edit / abort, "Release in this order") and `BreakpointsPanel` (rules). `useHoldQueue` re-fetches `/api/held` when the live stream shows a hold start or end, polls every 2 s while anything is held, and keeps the user's order across refreshes. `HeldEditModal` sends only the fields that changed, so a header-only edit keeps the response streaming. The drawer opens itself when the queue goes from empty to non-empty.
- The body pane is `src/components/viewers/BodyViewer.tsx`: `detectViewer` in `src/body.ts` picks JSON / Events / Media / Text / Hex from the content type and bytes, and a segmented switch overrides it. Compressed bodies are fetched decoded via `?decode=1` (`src/useDecodedBodies.ts`); SSE / NDJSON arrival times come from `resp_timing`, which counts raw captured bytes, so they are dropped when showing a decoded body.
- Filters (B2): `src/filterQuery.ts` holds the `FilterModel`, the typed query syntax (`parseQuery` / `serializeQuery`, round-trip stable), the matcher (`compileFilter`, Go `path.Match` host globs) and `toServerFilter`, which maps the model onto the MCP `Filter` (`internal/mcp/filter.go`) for A4's server-side search. Field names and meanings follow that `Filter`; keep them in step. The query string is the single source of truth: `useFilterQuery` (`src/filterState.ts`) keeps it in `?q=` (`replaceState`, other params untouched), the model is parsed from it, and chips write a new canonical query through `editModel` (reads the latest query, so two edits in one tick both land). `useSearchHistory` keeps recent searches and named saved filters in `localStorage` (`pm.filters.recent` / `pm.filters.saved`). `useFilteredExchanges` caches each result per exchange object in a `WeakMap` (unchanged exchanges keep their object across live batches) and re-evaluates a relative window (`last:5m`) every second. `components/FilterBar.tsx` (own `filterbar.css`) is the UI. B3's views should take `filter.model` / the filtered list from `App` rather than re-parse.
- GUI unit tests use Vitest (`cd web && pnpm test`), next to the code (`src/*.test.ts`); `filterQuery.test.ts` covers the parser, round trips, matching and the server mapping.
- `src/useLiveExchanges.ts` opens `/api/stream?live=1` first, then backfills with `GET /api/exchanges`, merging by `id` and keeping the snapshot with the higher `rev` (servers without `rev`: state, then body length), so a stale backfill never overwrites a newer stream frame. Frames are batched on a 50 ms timer (not rAF, which hidden tabs pause).
- Bodies from the API are base64-encoded `[]byte`; `src/body.ts` has the byte / UTF-8 helpers.
- In dev, Vite proxies `/api` → `127.0.0.1:9090` (see `web/vite.config.ts`), so the browser sees a single origin either way (served by Go in prod, proxied by Vite in dev). The GUI code never handles the token: in prod it's an HttpOnly cookie, in dev the Vite proxy reads `~/.peeling-machine/api-token` and adds `Authorization: Bearer`. `PEELING_MACHINE_CA_DIR` / `PEELING_MACHINE_API_URL` override the token location and target.

## Out of scope (current phase)

No persistence of captures. This is tracked in `docs/plan.md`, not implemented here. Phases 1–3c, the streaming fix, Track 0 (hardening: loopback defaults, exact CORS, Host allowlist, API token), A1 (replay), B1 (body viewers, live exchanges), A2 (breakpoints + hold queue; rules are in memory only), A3 (rewrite rules + throttling; rules in `--rewrites` or in memory), B2 (filters + saved searches; client-side only until A4) and C1 (read-only MCP server) are shipped. Future work is split into three tracks (A capture & network control, B UI/UX, C third-party use: MCP, VS Code), run in the order of the plan's Sequence table.
