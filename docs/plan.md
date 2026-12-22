# Peeling Machine — Build Plan

> Living roadmap. Everything shipped so far is summarized under
> [Shipped](#shipped); future work is split into three tracks and run in the
> order of the [Sequence](#sequence) table. `CLAUDE.md` is the source of
> truth for the shipped architecture and `docs/api.md` for the GUI/API
> contract; this file tracks intent and sequencing.
>
> Restructured on 2026-12-12: the old Phases 4–8 now live inside the
> tracks (old → new: 4 → A4, 5 → B2 + B3, 6 → A1 + A2, 7 → A3, 8 → B5).

## Context

Peeling Machine is a Charles-like local HTTP/HTTPS debugging proxy. It runs
as a MITM proxy with its own CA, intercepts `CONNECT` tunnels, decrypts TLS,
records traffic, and exposes it to a UI.

**Primary use (drives the ordering):** debugging apps you build yourself,
by hand and through AI agents. Debugging features (replay, breakpoints,
control over the order requests and responses go through) come before
storage and polish.

**Stack decisions (confirmed with user, 2026-04-22):**
- Go backend (`net/http` + `crypto/tls`, no MITM library).
- React SPA in the browser, talking to the Go server over REST + SSE on `localhost`.
- The upstream transport is a swappable interface (`transport.RoundTripper`).
- A single self-contained binary: pure-Go dependencies only (no CGO). Anything
  that needs CGO or root (e.g. packet capture) ships as a separate program.

**Session strategy:** one item per session where possible. When an item has
both backend and GUI work, do the backend and the `docs/api.md` change first,
then build the GUI against the updated contract (as Phases 1 and 2 did).

## Tracks

| Track | Theme | Items |
| --- | --- | --- |
| **0** | Hardening, required by all three tracks | 0 |
| **A** | Capture & network control | A1 Replay · A2 Breakpoints + hold queue · A3 Rewrite + throttling · A4 SQLite · A5 Inbound SOCKS5 + raw streams · A6 JSON protocol decoders · A7 Packet-level capture |
| **B** | UI / UX | B1 Body viewers · B2 Filters + saved searches · B2b History search · B3 Alternate views · B4 Toolbox + shortcut buttons · B5 Phone pairing page |
| **C** | Third-party use | C1 MCP (read-only) · C2 HAR / cURL + MCP actions · C3 Headless/CI mode + VS Code extension |

## Sequence

Work top to bottom. The order is the priority. ✅ = shipped (see [Shipped](#shipped)).

| # | Item | Why it sits here |
| --- | --- | --- |
| 1 | ✅ **0** Hardening | The API holds decrypted traffic; it must be locked down before anything except the GUI (MCP, VS Code) is given access |
| 2 | ✅ **A1** Replay + edit & resend | Biggest debugging win; works on the in-memory history, no SQLite needed |
| 3 | ✅ **C1** MCP server (read-only) | Thin layer over the existing API; agents become useful right away and gain tools as A ships |
| 4 | ✅ **B1** Body viewers + live exchanges | Quick win that improves every capture |
| 5 | ✅ **A2** Breakpoints + hold queue | The race-condition feature; A3 reuses its pause mechanism |
| 6 | ✅ **A3** Rewrite rules + throttling | |
| 7 | ✅ **B2** Richer filters + saved searches | |
| 8 | ✅ **B3** Alternate views (designed in Claude Design first) | |
| 9 | ✅ **A4** SQLite persistence | Pays off once there is a lot of history to search |
| 10 | ✅ **B2b** History search: server-side search + "load older" in the GUI | Finishes B2 now that A4 can search the whole history; until then the GUI saw only the newest 500 |
| 11 | ✅ **C2** HAR import/export, copy as cURL, MCP actions | |
| 12 | ✅ **B4** Toolbox + custom shortcut buttons | Needs the actions from A1–A3 to exist |
| 13 | ✅ **A5** Inbound SOCKS5 + raw TCP/UDP streams | |
| 14 | ✅ **A6** JSON-defined protocol decoders | Builds on A5's raw streams |
| 15 | ✅ **C3** Headless/CI mode (C3a), then VS Code extension (C3b) | The extension mostly wraps the GUI and MCP, so it comes late |
| 16 | ✅ **B5** Phone pairing page | Needs the LAN opt-in from item 0 |
| 17 | ✅ **B6** Multilingual: English, Simplified Chinese, Japanese, Korean, Spanish; outside languages via `--locales`; user guide | Developers in Asia and Latin America; decided 2026-12-21 |
| 18 | ✅ **A8** Connection robustness: idle timeouts, UDP association cap, client-gone inside tunnels | Phone pairing (B5) makes LAN use easy, where these gaps matter; scheduled 2026-12-21 |
| 19 | ✅ **C4** Releases: versioned binaries with the GUI built in | Building from source (Go + Node + pnpm) is the only install path; unblocks a Marketplace extension and a published image; scheduled 2026-12-21 |
| 20 | ✅ **C4b** Windows fixes before the first release | Found testing the v0.1.0 draft on Windows 11 (bb-asus); the user chose to fix first, then release (2026-12-21) |
| — | **A7** Packet-level capture | Separate program; unscheduled |

---

## Track 0 — Hardening

The API and proxy ports currently listen on every network interface, and the
API has no authentication. Fix that before the tracks add more consumers.

**Scope**

- Default `--proxy-addr` / `--api-addr` to `127.0.0.1:8080` / `127.0.0.1:9090`.
  Binding a non-loopback address is an explicit opt-in that logs a `WARN:`.
- CORS: replace the prefix check in `isLocalOrigin` with an exact host match
  (`localhost`, `127.0.0.1`, `[::1]`, any port). Today `http://localhost.evil.com` passes.
- `Host` header allowlist on the API port to block DNS rebinding.
- API token: generated on first run under `~/.peeling-machine/`, required on
  `/api/*`. The embedded GUI must keep working with no manual pasting.
  `/api/ca` stays tokenless so `curl --cacert` flows keep working. The exact
  mechanism (cookie set when the GUI is served, or a bearer header) is decided
  in that session; document it in `docs/api.md`.
- Fix the data race in `TestWatchedRulesPoll` (`go test -race ./...` must pass)
  and add `-race` to the testing conventions in `CLAUDE.md`.
- Fix the doc drift listed in `docs/walkthrough/07-infra-decisions.md` (the
  walkthrough is local only, excluded from git)
  ("过期或冲突的条目"), in particular: header ordering in `docs/api.md`, the
  `web/dist` stub, the Go version in README, `.pem` vs `.crt` CA filename,
  and the stale "Out of scope" list in `docs/api.md`.

**Files:** `cmd/peeling-machine/main.go`, `internal/config/config.go`,
`internal/api/server.go` (+ tests), `internal/transport/rules_test.go`,
`web/src/api.ts`, `docs/api.md`, `README.md`, `CLAUDE.md`.

---

## Track A — Capture & network control

### A1 — Replay + edit & resend

**Scope — backend**
- `POST /api/exchanges/{id}/replay` re-issues the captured request through the
  current upstream transport and records a new `Exchange` linked via `replay_of`.
- `POST /api/replay` sends an ad-hoc request (method, url, headers, body).
- Refuse (or require an explicit override) when `req_truncated` is set, since
  the stored body is incomplete.
- Body-less replays forward `http.NoBody` (see `CLAUDE.md` invariants).
- `capture.Exchange` gains `replay_of uint64`.

**Scope — GUI**
- "Replay" button in the detail pane; "Edit & Replay" modal (method, URL,
  headers table, body editor). Replays are marked in the list.

**Files:** `internal/api/replay.go` *(new)* + tests, `internal/capture/store.go`,
`web/src/components/ReplayModal.tsx` *(new)*, `docs/api.md`.

### A2 — Breakpoints + hold queue

Pause traffic that matches a rule, inspect or edit it, and release it, including
releasing several held items **in an order you choose** to reproduce race
conditions.

**Scope — backend**
- Breakpoint rules (`GET/POST/DELETE /api/breakpoints`): match on host / path /
  method, and on phase: `request` (before forwarding) or `response` (before
  returning to the client).
- A matched exchange is held on a per-exchange channel inside `internal/proxy`
  and announced with a `paused` SSE event.
- Hold queue: `GET /api/held` lists held items; each can be released as-is,
  released with edits, or aborted. A batch release takes an explicit order
  (`POST /api/held/release {"order": [ids…]}`).
- Every hold has a timeout (default and per-rule) that auto-releases, so a
  forgotten breakpoint can't hang a client forever.
- `capture.Exchange` gains `paused bool` / held state.
- Constraint: HTTP/1.1 is serial on one connection, so reordering works across
  connections, not between two requests on the same keep-alive connection.
  Document this in the GUI.

**Scope — GUI**
- Breakpoints panel (rules), a held-items queue with drag-to-reorder and a
  "release in this order" action, paused badge in the list.

**Files:** `internal/proxy` (pause/resume plumbing), `internal/api/breakpoints.go`
*(new)* + tests, `web/src/components/breakpoints/` (`BreakpointsPanel.tsx`,
`HoldQueue.tsx`) *(new)*, `docs/api.md`.

### A3 — Rewrite rules + throttling

A middleware layer in `internal/proxy` that runs before forwarding and while
streaming.

**Scope**
- `--rewrites=<path>` rules file; each entry is `(match, actions)`.
  - Match: method / host / path / header.
  - Actions: `set-header`, `remove-header`, `rewrite-url`, `delay=200ms`,
    `bandwidth=64kbps`, `return-status=503`, `mock-body=…`.
- Throttling lives in the streaming path (`internal/proxy/body.go`) so it
  shapes real transfer speed without breaking the streaming invariants.
- Hot reload: generalize the poll watcher from `internal/transport/rules.go`
  so both rule files share it.
- `GET/PUT /api/rewrites` for live editing; GUI "Rules" tab with a table editor
  and quick on/off toggles for throttle profiles.

**Files:** `internal/rewrite/` *(new)*, `internal/proxy`, `internal/api`,
`web/src/components/rules/RulesPanel.tsx` *(new)*, `docs/rewrites.md` *(new)*.

### A4 — Persistent capture store (SQLite)

Moves captures from the in-memory ring to SQLite using `modernc.org/sqlite`
(pure Go, keeps the single-binary rule).

**Scope**
- Extract a `Store` interface in `internal/capture`; keep the current
  implementation as `RingStore`, add `SQLiteStore`. Subscription fan-out stays
  non-blocking (see invariants), whichever side of the interface it lands on.
- `--store={ring|sqlite}` (default `ring`), `--store-path ~/.peeling-machine/captures.db`.
- Retention limit (max rows and/or max age).
- API: `GET /api/exchanges` gains a `before_id` cursor and server-side search
  (`q=`) that B2's filters can use. Additive only.
- No migration from ring to SQLite.

**Files:** `internal/capture/store.go`, `internal/capture/sqlite.go` *(new)* +
tests, `internal/api/server.go`, `go.mod`, `docs/api.md`.

### A5 — Inbound SOCKS5 + raw TCP/UDP streams

Today SOCKS5 is upstream-only (3b). This lets apps connect **to** Peeling
Machine as a SOCKS5 proxy, which also carries traffic that isn't HTTP.

**Scope**
- SOCKS5 listener: a separate `--socks-addr`, or sniffing the first byte
  (`0x05`) on the existing proxy port. Decide in the session.
- On `CONNECT`, peek at the first bytes: a TLS ClientHello is MITM'd as today,
  plain HTTP goes through the HTTP path, anything else is recorded as a raw
  **stream**.
- `UDP ASSOCIATE`: record datagrams.
- New capture kind: `Exchange` gains `kind` (`http`, `ws`, `tcp`, `udp`) and
  a capped list of chunks/messages (direction, timestamp, bytes).
- The same message model records **WebSocket frames** (today only the
  handshake is captured).
- **TLS passthrough list:** hosts that are tunneled without decryption, for
  apps that pin certificates.

**Files:** `internal/proxy/socks5.go` *(new)*, `internal/capture`, `internal/api`,
GUI stream view, `docs/api.md`.

### A6 — JSON-defined protocol decoders

A JSON file describes how to split a raw TCP stream (from A5) into messages
and fields, so custom binary protocols show up as readable messages.

**Scope**
- `--protocols=<path>`, hot-reloaded. Each entry matches on host:port and
  describes:
  - framing: fixed length, length-prefixed (offset, size, endianness,
    includes-header?), or delimiter;
  - fields: name, type (`uint8/16/32/64`, `bytes`, `string`, `json`), offset/size.
- Decoding is read-only and runs on the captured copy, never on the forwarded
  bytes. A frame that fails to decode is shown raw with the error.
- Later (unscheduled): edit and resend decoded messages.

**Files:** `internal/decode/` *(new)*, `docs/protocols.md` *(new)*, GUI message
view.

### A8 — Connection robustness

Long-lived connections are the gap left by A2/A3 and A5 (see Follow-ups):
fine on loopback, a resource and correctness problem once the proxy is opened
to the LAN (B5).

**Scope**
- **Client gone inside tunnels:** holds, delays and throttle waits notice a
  client that leaves inside a CONNECT tunnel (HTTPS or plain HTTP) or a SOCKS5
  connection, as they already do on the plain path, and end with
  `client_gone`; a request-phase hold that times out because the client left
  never sends the request upstream.
- **Idle timeouts:** intercepted HTTPS sessions (between requests), raw TCP
  tunnels, TLS passthrough and upgraded connections (WebSocket) close after a
  configurable idle time with no bytes either way; the exchange records why.
  Defaults generous enough not to break long-polls / quiet WebSockets; a flag
  per class or one flag, decided in the session; `0` turns a timeout off.
- **UDP association cap:** a global limit on concurrent `UDP ASSOCIATE`
  associations (and so on sockets: each holds at most 257), refusing new ones
  with the SOCKS5 error reply; a flag with a sensible default.
- Every new wait still has a deadline; nothing here may block the proxy path,
  delay forwarded bytes or cut a body that is still flowing.

**Files:** `internal/proxy` (tunnel, socks5, udp, websocket, hold, rewrite),
`cmd/peeling-machine` (flags), `docs/` + guide (all five languages), `CLAUDE.md`.

### A7 — Packet-level capture (unscheduled)

Inspecting individual TCP segments, UDP datagrams and IP fragments needs
packet capture (libpcap / BPF), which needs CGO and admin rights. That breaks
the single-binary rule, so if it is built it ships as a **separate program**
(e.g. `cmd/peeling-sniffer`) that can feed the same API. Revisit only once
A5–A6 show that stream-level capture is not enough.

---

## Track B — UI / UX

**Design workflow:** new screens (B3 views, B4 toolbox, the hold queue in A2,
the stream view in A5) are mocked up in **Claude Design** first, using the
current GUI (screenshots or `web/`) as the visual baseline, then handed back
for implementation. Small components go straight to code.

### B1 — Body viewers + live exchanges

**Scope**
- Viewer picked by content type, with a manual override:
  - JSON: collapsible tree, search, copy path/value.
  - Streams: SSE and NDJSON shown as an event list with timestamps.
  - Media: images inline; audio/video via `<audio>`/`<video>` from the
    captured bytes (shows a notice when the body is truncated by `BodyCap`).
  - Fallbacks: text, hex (as today).
- Decompression of `gzip` / `deflate` / `br` / `zstd` bodies for display.
  Recommended in the backend (stdlib + pure-Go brotli/zstd), exposed as an
  extra decoded field or query flag; decide in the session.
- **Live exchanges:** an exchange appears when it starts and updates as it
  streams, instead of only after it finishes (today a long SSE stream shows up
  only when it closes). Additive SSE event types in `docs/api.md`.

**Files:** `web/src/components/viewers/` *(new)*, `web/src/body.ts`,
`web/src/useLiveExchanges.ts`, `internal/capture`, `internal/api`, `docs/api.md`.

### B2 — Richer filters + saved searches

**Scope**
- Filter bar: method, status-range chips (2xx/3xx/4xx/5xx and exact), host
  glob, path contains, time window, "has body", "errored only".
- A typed query syntax as an alternative (e.g. `host:*.api.dev status:5xx method:POST`).
- Filter state synced to the URL so a filter is a shareable link.
- History of recent searches and named saved filters (localStorage first;
  server-side once settings are shared with C3's VS Code extension).
- Uses A4's server-side search when SQLite is on.

**Files:** `web/src/components/FilterBar.tsx` *(new)*,
`web/src/useFilteredExchanges.ts` *(new)*.

### B2b — History search

The remainder of B2, unblocked by A4.

**Scope**
- Widen the shared `capture.Filter` (`internal/capture/filter.go`) so the
  GUI's `toServerFilter` is nearly lossless: status lists and ranges
  (`404,5xx,400-403`), `state`, `has_body`; optionally a `query` string parsed
  with the same grammar as `web/src/filterQuery.ts` (shared JSON test fixtures).
- GUI: a "load older" row in all three views that pages with
  `before_id` + the current filter, shows `total`, and keeps older pages
  outside the live 1000-cap list.
- Initial load and paging use `bodies=0`; the detail pane fetches bodies lazily.
- MCP tools accept the widened filter.

### B3 — Alternate views

**Scope**
- View switcher: **List** (current), **Timeline / waterfall** (lanes per host,
  bars scaled by `duration_ms`, aligned on `started_at`), **Domain-grouped**
  (collapsible `host → path → exchanges` with counts and error badges).
- All views share one filtered dataset from B2's hook.
- Designed in Claude Design before implementation.

**Files:** `web/src/views/` *(new)*: `ListView.tsx`, `TimelineView.tsx`,
`DomainGroupedView.tsx`.

### B4 — Toolbox + custom shortcut buttons

**Scope**
- Toolbox panel: base64 / URL / hex encode-decode, JWT decode, timestamp
  convert, diff two exchanges.
- Custom shortcut buttons in the toolbar: the user binds a button (and
  optionally a keyboard shortcut) to an action such as replay selected, apply
  a saved filter, toggle a throttle profile, toggle a breakpoint, clear.
- Shortcut config persisted (localStorage first, server-side later as in B2).

**Files:** `web/src/components/toolbox/`, `web/src/components/diff/`,
`web/src/components/shortcuts/` *(new)*.

### B6 — Multilingual

Design: [`docs/superpowers/specs/2026-12-21-i18n-design.md`](superpowers/specs/2026-12-21-i18n-design.md),
delivery plan: [`docs/superpowers/plans/2026-12-21-i18n-delivery.md`](superpowers/plans/2026-12-21-i18n-delivery.md)
(approved 2026-12-21).

**Scope**
- GUI, pairing pages and VS Code extension in `en`, `zh-CN`, `ja`, `ko`, `es`;
  Claude translates, English is the only source of truth, every translation
  says so.
- A user guide (`docs/guide/`) holds the user-facing detail; `README.md`
  becomes a short overview; both in the five languages.
- Users add or override languages with JSON files in `--locales <dir>`
  (GUI and pairing pages; not the extension).
- CLI, logs, API errors, MCP output and developer docs stay English.

**Deliveries:** 1 English guide + short README · 3a catalogs, GUI, pairing
pages · 3c VS Code extension (these three in parallel) · then 2 doc
translations (after 1) and 3b outside languages (after 3a).

### B5 — Phone pairing page

Scoped to a web page only (no companion native app), per decision on 2026-04-23.

**Scope**
- `GET /pair` (served by `internal/api`) renders a page with:
  - a QR encoding `{proxy: "<lan-ip>:8080", ca_sha256: "…", ca_url: "http://<lan-ip>:9090/api/ca"}`
    (as shipped: the QR opens the public phone-facing `/setup` page instead,
    since a phone camera can't act on JSON; see Shipped);
  - the host's LAN IP, with a picker if multi-homed;
  - per-platform install instructions (iOS, Android user-trust store, …).
- Requires the LAN opt-in from Track 0; the page explains how to turn it on.
- QR generated server-side via `github.com/skip2/go-qrcode`; server-rendered Go
  template so the page works even if the SPA bundle is broken.

**Files:** `internal/api/pair.go` *(new)*.

---

## Track C — Third-party use

### C1 — MCP server (read-only)

**Scope**
- `peeling-machine mcp` subcommand speaking MCP over stdio, talking to the
  running instance over the API with the Track 0 token. Built with the
  official Go MCP SDK.
- Tools: list/search exchanges (filters), get exchange (headers + decoded body,
  capped), get stats. Read-only in this step.
- Sensitive headers (`Authorization`, `Cookie`, `Set-Cookie`, …) are
  redacted by default, with an opt-out flag.
- `docs/mcp.md` *(new)*: setup for Claude Code and other MCP clients.

### C2 — HAR / cURL + MCP actions

**Scope**
- HAR export (`GET /api/export.har`, honoring filters) and import.
- "Copy as cURL" in the detail pane.
- MCP gains action tools as A ships: replay, edit & resend, manage breakpoints
  and the hold queue, manage rewrite rules. Behind `--mcp-allow-write`.

### C3 — Headless/CI mode, then VS Code extension

**Scope — headless/CI**
- A mode for automated tests: record to a HAR (or SQLite) file on exit, plus
  a container image.

**Scope — VS Code extension**
- Start/stop the proxy, show the GUI in a webview, commands for replay and
  filters. (As shipped: the GUI opens in the browser, decided 2026-12-20; see
  Follow-ups.)
- Route VS Code debug sessions through the proxy automatically by setting
  `HTTP(S)_PROXY` and CA trust variables (`NODE_EXTRA_CA_CERTS`,
  `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, …) in the launch environment.
- Lives in its own directory (e.g. `vscode/`), not inside `web/`.

---

### C4 — Releases

The Go binary already embeds the built GUI, so a release is one file per
platform. Today the only install path is building from source.

**Scope**
- `peeling-machine version` / `--version`, stamped at build time (version,
  commit, date); `dev` when built without stamping.
- GoReleaser on a `v*` tag through a release-only GitHub Actions workflow
  (not the test CI deferred 2026-12-18): GUI built once, then
  `CGO_ENABLED=0` binaries for macOS / Linux / Windows on amd64 + arm64,
  `.tar.gz` / `.zip`, checksums, generated release notes.
- A third-party licence notice for the bundled Go and JS dependencies.
- Install docs in the guide (all five languages): download, `PATH`, the
  unsigned-binary first run on macOS (Gatekeeper) and Windows (SmartScreen).
- First version: `v0.1.0` (the user tags / approves the release).
- Shipped in PR #41. **v0.1.0 published 2026-12-22** from `60d1b2e` (after
  C4b): six binaries built by the workflow with Go 1.27.5, checked on macOS
  arm64, Windows 11 x86-64 and WSL 2 Ubuntu (C4b test builds) before
  publishing. A first draft from `7408d0a` was deleted unpublished.
- Decide later: Homebrew tap, Scoop, publishing the Docker image to GHCR,
  fixing the module path (`github.com/bowen/…` vs the repo's
  `github.com/Bowenn/…`) so `go install` works, code signing.

### C4b — Windows fixes before the first release

Testing the v0.1.0 draft on a Windows 11 x86-64 machine (and its WSL 2
Ubuntu, which passed everything) found:

**Scope**
- **CA bundle on Windows:** `proxyenv.WriteBundle` finds no system roots on
  Windows (they live in the certificate store, not a file), so `ca-bundle.pem`
  holds only our CA and the variables that replace a trust store
  (`SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, …) make `record` / `env` children
  trust nothing else. Read the Windows root store (pure Go via
  `golang.org/x/sys/windows`) into the bundle; keep the warning only when
  that really fails.
- **Leftover ephemeral dirs:** a hard stop (Stop-Process / TerminateProcess)
  leaves `%TEMP%\peeling-machine-ca-*` with the API token. Clean up stale ones
  at startup (only dirs whose owning process is gone), and document Ctrl+C /
  closing the console as the clean stop on Windows.
- **Docs:** Windows' built-in `curl.exe` (Schannel) refuses the proxy's leaf
  certificates for lack of revocation info: examples and troubleshooting say
  `--ssl-no-revoke` (all five languages).
- Then re-test on Windows and release.
- Shipped in PR #43, re-tested on Windows 11 and WSL 2 Ubuntu (all passed;
  Ctrl+C not automated). Left: a killed instance's `--addr-file` can be
  stale (documented: check `pid` or dial before trusting it).

## Follow-ups from shipped items

Gaps the item sessions left on purpose. Small ones get picked up next to
related work; bigger ones become items.

- **Robustness of long-lived connections** (from A2/A3, A5 and the
  2026-12-19 review). Decided 2026-12-19: kept as follow-ups, not scheduled.
  Scheduled 2026-12-21 as **A8**; shipped in PR #40. Left from it: the UDP
  association cap is global (one LAN device can take every slot; a per-client
  share is possible), and the number of TCP connections has no limit.
  - Client gone inside tunnels: holds, delays and throttle waits don't notice
    a client that leaves inside a CONNECT tunnel (HTTPS or plain HTTP) or a
    SOCKS5 connection; only timeouts end them, and a request-phase hold that
    times out still sends the request upstream.
  - No idle timeout on intercepted HTTPS sessions, tunnels or upgraded
    connections (WebSocket, raw TCP); a silent connection stays open.
  - No global cap on UDP associations (each holds at most 257 sockets);
    matters once the proxy is opened to the LAN.
- **A2:** breakpoint rules are in memory only; no staged edits inside an
  ordered batch release.
- **A3:** rules match only the request (no response status / content type, no
  query string); no body find/replace; `mock-body` is text only; the throttle
  is per exchange, not a shared link; no per-rule hit counters; an ordered
  release of throttled responses can hit A2's 10 s hand-off timeout and fall
  back to unordered.
- **C2, MCP rewrite rules can redirect traffic:** with `--mcp-allow-write`, an
  agent can add a `rewrite-url` rule that sends live traffic, cookies included,
  to a host it picks. Decided 2026-12-15: accepted risk, documented in
  `docs/mcp.md`, no server-side limit.
- **A4/C2, SQLite retention removes old HAR imports:** with `--store=sqlite`,
  imported entries older than `--store-max-age` (default 7 days) are removed
  at the next retention pass, since retention goes by `started_at`. Decided
  2026-12-19: accepted as is, documented in `docs/api.md` and README.
- **Track 0, GuardSelf lookup failure lets a local client through:** on our
  own ports `GuardSelf` resolves the destination name (to catch forms like
  `127.1`); if that lookup fails, a local client is let through, while remote
  clients are still refused. Refusing would break corporate upstreams when
  local DNS fails. Decided 2026-12-19: accepted as is, documented in
  `CLAUDE.md`.
- **B3:** the 120 ms smooth-zoom animation; `domainTree`'s first-seen map
  grows for the session.
- **A5:** breakpoints and rewrites don't act on raw streams (only on HTTP
  inside them); no SOCKS5 username/password auth, no SOCKS `BIND`; UDP goes
  direct only (fails with an HTTP / SOCKS5 upstream). Optional Claude Design
  pass on the stream view: brief in the side-session notes, `a5-design/`.
- **A6:** decoding covers `tcp` streams only; WebSocket messages and UDP
  datagrams could reuse the same field lists, one message per frame, with no
  framing step. Proposed schema extensions, in order:
  - layouts chosen by a type byte;
  - varint lengths;
  - signed and float numbers;
  - fields counted from the end of the frame (trailing checksums);
  - protobuf payloads via a compiled descriptor set (`dynamicpb`, pure Go);
  - optional `description` on protocols and fields.

  The A6 session advised against a YAML / TOML form of the file: `PUT
  /api/protocols` writes it back and would lose comments, and every other
  config file is JSON. No decision yet.
- **C3a:** the `Dockerfile` has never been built (no Docker daemon in the
  session) and no image is published; `docs/ci.md` publishes ports on
  `127.0.0.1` but doesn't warn that a plain `-p 8080:8080` opens the proxy to
  the LAN past host firewalls (Docker writes its own rules); merged without
  that warning on 2026-12-20. Proposals in `docs/ci.md`: pass/fail assertions
  on the recorded traffic, a published image and release binaries.
- **C3b:** the GUI opens in the browser, not inside VS Code: the API's session
  cookie isn't set or accepted in a cross-site iframe. Decided 2026-12-20:
  browser only for now. If wanted later, route the GUI's API calls through
  the extension (option b, no API change; reworks `web/src/api.ts`, the rules
  calls and download links); an API change that lets an iframe hold a session
  (option c) is not recommended. Also from C3b:
  - On Windows, Stop kills the process, so no HAR is written; a clean stop
    (e.g. on stdin close) is proposed.
  - Not checked: visuals, a Python debug session, Windows, Remote / SSH.
  - The documented relay gap in the attach check: proof on the proxy port,
    token to the API port, only matters on machines shared with other users.
  - `pnpm audit` in `vscode/`: 2 moderate `minimatch` advisories through
    `@vscode/vsce`, packaging only.
  - Proposals: breakpoint / hold-queue notifications, a throttle switch, HAR
    export of the current filter, registering `peeling-machine mcp` for VS
    Code's agents.
- **Tests:** `TestOrderedReleaseReachesOriginInOrder` (`internal/proxy`)
  failed once on 2026-12-20 while a web build ran alongside; 20 reruns
  passed. Likely a timing flake under load.
- **B6:** translations are Claude's; the user reviews Chinese after merging
  (not a merge gate), and the `b6-*-handover.md` notes list terms for native
  readers (e.g. TLS 透传, OS / browser menu names written from memory, phone
  menu names). Not checked in a browser: Chinese and Korean GUI layout,
  Firefox, Safari, a real phone. The guide website (VitePress + GitHub Pages)
  and live language reload in an open tab are deferred (spec "Later").
  Completeness counts only values that differ from English, so built-in
  languages show 93–97 % (identical terms like "JSON").
- **B5:** not yet tried on a real phone: whether iOS offers to install the
  profile from `application/x-x509-ca-cert`, the Android installer with the
  PEM `.crt`, and the steps as written. The GUI on a phone still comes from
  `peeling-machine api url` (the QR code never carries the token).
- **B4:** an editor opened from a pin or a broken button is anchored at the
  rail's left edge; very crowded Timeline bars show no A / B diff tag; shortcut
  targets changed elsewhere reach the buttons within about 4 s.
- **Web tooling:** no ESLint (only `tsc -b`). Done 2026-12-19 in PR #24:
  vitest 4.1.12, vite 8.4.4, `@vitejs/plugin-react` 6.3.1; `pnpm audit` clean;
  Node 20.19+ / 22.12+ now required. vitest 5 is out (not needed for any
  advisory).
- **Go toolchain:** govulncheck (2026-12-19) reports six reachable
  standard-library advisories that remain until Go ≥ 1.27.5 (the machine has
  go1.27.2); no module advisories after `golang.org/x/net` v0.65.0.
- **CI:** none yet. Decided 2026-12-18: wait until there are other
  contributors. Until then the manager session trial-merges parallel branches
  and runs the full checks on `dev` (build, vet, gofmt, `go test -race`,
  `pnpm test`, `pnpm run build`) before and after each merge.

## Parked ideas (unscheduled)

- User scripts that inspect or modify traffic as it passes (mitmproxy-addon
  style), probably via an embedded JS or Wasm runtime.
- Native mobile companion app for pairing (deferred 2026-04-23).
- Go `.so` plugins for upstream transports (deferred in 3c; platform-fragile).
- HTTP/2 between client and proxy (today the decrypted client side speaks HTTP/1.1).

---

## Shipped

Details live in `CLAUDE.md` (architecture) and `docs/walkthrough/` (history;
a local, untracked walkthrough in Chinese, excluded from git).

| Phase | Commit | What shipped |
| --- | --- | --- |
| 1 — Go core + API | `10b917f` | Root CA + on-demand leaf certs (`internal/ca`), HTTP + CONNECT MITM proxy (`internal/proxy`), pluggable `transport.RoundTripper`, ring-buffer capture store with SSE fan-out (`internal/capture`), REST + SSE API on a second port (`internal/api`), `ca export` subcommand, contract frozen in `docs/api.md`. |
| 2 — React GUI | `8e9bd22` | Vite + React + TS app in `web/` (pnpm), live list, detail pane, JSON pretty-print / hex body viewer, embedded via `//go:embed` and served by the API port with SPA fallback. |
| 3a — CA-download safety interstitial | `82eab07` | Two-checkbox modal before CA download, per-OS uninstall links, README `## Security`, CLI `WARN:` banner. `/api/ca` stays raw PEM. |
| 3b — Upstream proxy chaining | `335bb70` | `transport.HTTP()` (with basic auth from URL) and `transport.SOCKS5()`, `--upstream-http` / `--upstream-socks5` flags. |
| 3c — Rule-based upstream dispatch | `2368938` | `--proxies-config` JSON rules (host glob → `via`), first match wins, poll-based hot reload that keeps the previous ruleset on a bad edit. Schema in `docs/proxies.md`. |
| Fix — streaming forwarding | `2872313` | Bodies stream through (only the stored copy is capped), body-less requests forward `http.NoBody`, mid-body upstream failures abort the client, protocol upgrades (WebSocket) are tunneled with only the handshake captured. |
| 0 — Hardening | PR #2 (`e189649`) | API and proxy bind loopback by default (non-loopback is an opt-in with a `WARN:`), exact-origin CORS, `Host` allowlist, API token (`<ca-dir>/api-token`, `peeling-machine api token`; GUI via cookie, scripts via `Authorization: Bearer`), proxy refuses to reach its own ports or loopback for remote clients, race-clean tests, placeholder `web/dist`, doc drift fixed. Follow-up fixes (GUI session cookie, DNS-based loopback guard, Vite `--host`) in PR #5. |
| A1 — Replay + edit & resend | PR #3 (`af1a490`) | `POST /api/exchanges/{id}/replay`, `POST /api/replay`, `replay_of` field, refusal on truncated request bodies, Replay button + Edit & Replay modal + replay badges in the GUI. Shares `beginExchange` / `roundTrip` with the live proxy path. |
| B1 — Body viewers + live exchanges | PR #4 (`b3b3384`) | JSON tree / event-stream / media / text / hex viewers, `?decode=1` decoding of gzip / deflate / br / zstd for display, live exchanges (`state`, `/api/stream?live=1` with `exchange_started` / `exchange_updated`). |
| C1 — MCP server (read-only) | PR #7 (`91a768f`) | `peeling-machine mcp` over stdio (official Go SDK): `list_exchanges`, `get_exchange`, `get_stats`, `wait_for_exchange`; secrets redacted by default (`--mcp-show-secrets`, `--mcp-redact-header`); exchanges show breakpoint holds. Setup in `docs/mcp.md`. |
| A2 — Breakpoints + hold queue | PR #6 (`36c5617`) | `internal/breakpoint` rules pause requests before upstream and/or responses before the client; `/api/breakpoints` CRUD, `/api/held` with edit / release / abort and ordered batch release; `state:"held"`, `--hold-timeout` (default 2 min); breakpoints drawer, hold queue and held badges in the GUI. |
| A3 — Rewrite rules + throttling | PR #9 (`10b4161`) | `internal/rewrite` rules (match on method / host / path / headers) with `set-header`, `remove-header`, `rewrite-url`, `delay`, `bandwidth`, `return-status`, `mock-body`; `--rewrites` file hot-reloaded through the shared `internal/filewatch`; rewrites run before breakpoints at each pause point; `GET/PUT /api/rewrites` with a `version` check; `rewrites` field on exchanges; GUI ⇄ Rules panel with throttle profiles. Schema in `docs/rewrites.md`. |
| B2 — Filters + saved searches | PR #8 (`0c42a44`) | Filter bar with chips and a typed query (`host:*.api.dev status:5xx`) that share the MCP filter's field names, filter kept in `?q=` so views are shareable links, recent and named saved filters in `localStorage`, Vitest added to the GUI. Client-side only until A4. |
| A4 — SQLite capture store | PR #11 (`2d44598`) | `capture.Store` interface with `RingStore` and `SQLiteStore` (`modernc.org/sqlite`, no CGO); in-flight exchanges stay in memory and finished ones go through a bounded write queue (drop-oldest, counted), so the proxy never waits on disk; `--store`, `--store-path`, `--store-max-rows`, `--store-max-age`; DB file 0600; one `capture.Filter` shared by the API, MCP and the GUI's `toServerFilter`; `GET /api/exchanges` filter params, `before_id` / `after_id` paging and `total`. GUI "load older" not done yet (shipped in B2b). |
| B3 — Alternate views | PR #12 (`03683d6`), follow-ups PR #14 (`4bbadf5`) | View switcher with List, Timeline (lanes per host, compressible gaps, held / in-flight bars) and Domains (host → path tree with counts and error badges), designed in Claude Design; all views share B2's filtered list and the selection. Follow-ups: held / in-flight exchanges kept past the 1000 cap, response-phase hold drawing, re-closable gaps, "hidden by the current filter" note. |
| Fix — SSE subscribe race + hygiene | PR #13 (`e87430f`) | Stream handlers subscribe before flushing headers; GUI backfill waits for the stream to open and merges in id order; gofmt; `*.tsbuildinfo` untracked. |
| C2 — HAR, copy as cURL, MCP write tools | PR #15 (`7c005fc`) | `GET /api/export.har` (same filter params as the list) and `POST /api/import.har` (fresh ids through the store's queue, marked imported); Copy as cURL plus Export / Import HAR in the GUI; MCP write tools (replay, edit & resend, breakpoints, hold queue incl. ordered release, rewrite rules with the `version` check) listed only with `--mcp-allow-write`, results redacted like reads. |
| Fix — C2 security | PR #17 (`7224205`) | Copy as cURL sends text bodies with `--data-raw`, so a body starting with `@` no longer makes curl read a local file; MCP replays and resends keep masked headers out of requests that a rewrite rule may send to another origin. |
| B2b — History search | PR #16 (`c5caa5e`) | `capture.Filter` widened (status lists and ranges, `state`, `has_body`) in both stores and the MCP tools; "load older" in all three views pages the saved history with the current filter and shows `total`; list and paging use `bodies=0`, the detail pane loads bodies on demand. |
| B4 — Toolbox + shortcut buttons | PR #18 (`33105f3`) | Tools tab in the drawer (codecs, JWT decode, timestamps, values found in the selected exchange, in-context decode chips); diff of two exchanges in the detail pane (split / unified, volatile headers ignored); shortcut buttons in the filter bar bound to replay, saved filters, throttle profiles, breakpoints and clear, with checked key bindings. GUI only. |
| A5 — Inbound SOCKS5 + raw streams | PR #19 (`7a2232a`) | SOCKS5 sniffed on the proxy port (first byte `0x05`); CONNECT tunnels routed by their first bytes (TLS → MITM, HTTP → HTTP path, else raw `tcp`, also server-speaks-first); `UDP ASSOCIATE` flows; exchanges gain `kind` (`http` / `ws` / `tcp` / `udp`) and capped messages (`--message-cap`), incl. WebSocket frames (permessage-deflate inflated, bounded); `--tls-passthrough` / `--tls-passthrough-file`; SQLite schema v2 upgraded in place; HAR keeps WebSocket messages, skips tcp / udp; MCP and GUI message views, kind filter. |
| A6 — JSON-defined protocol decoders | PR #25 (`1aa9d97`) | `--protocols` file (hot-reloaded, strict parsing, `GET` / `PUT /api/protocols` with a `version` check) splits captured `tcp` streams into frames (fixed, length-prefixed, delimiter) with typed fields (`uint8`–`uint64`, `bytes`, `string`, `json`); decoded on read via `?decode=1`, never on the proxy path, so an edited file re-decodes old captures; bad and partial frames shown raw with the reason; bounded by 10 000 frames and `max_frame`; fuzz-tested; MCP `get_exchange` and a GUI Frames view show the fields; `docs/protocols.md`. |
| C3a — Headless / CI mode | PR #26 (`3235aba`) | `peeling-machine record -- <cmd>` runs a command through the proxy (free loopback ports, proxy + CA variables, signals forwarded, HAR on exit, the command's exit code); `run --har / --addr-file / --ephemeral-ca / --summary`, port 0; `peeling-machine env` (sh, fish, PowerShell, dotenv, JSON; CA bundle = system roots + ours) in `internal/proxyenv` for the VS Code extension; shutdown waits for tunnels and SOCKS5 connections and records open streams as cut; token links only on a terminal; distroless non-root `Dockerfile`; `docs/ci.md`. |
| C3b — VS Code extension | PR #27 (`6251c65`) | `vscode/` (TypeScript, own pnpm project, no runtime dependencies): start or attach to an instance (address file, another window's, or the default ports; the instance must prove it holds the CA key before the token is sent), Stop with SIGTERM, status bar, a live Exchanges view filtered on the server with replay, Open GUI in Browser, copy `env` output, open the CA; routing of `launch` debug configurations and terminals through the proxy (off by default, from `peeling-machine env --shell json`); machine-only settings, no webview; 98 unit tests and an integration suite in VS Code; local `.vsix`, not published. |
| B5 — Phone pairing page | PR #28 (`7fa7234`) | `/pair` (server-rendered, same access as the GUI): the LAN opt-in flags while ports are on loopback, else a QR code to the phone-facing `/setup`, an address picker, the CA fingerprint, iOS / Android / desktop / Firefox steps and LAN warnings (unauthenticated proxy port, the open robustness gaps); public `/setup` (CA download, fingerprint, steps, proxy address; no token, no cookie, nothing a LAN device can't already learn); `/api/ca` typed `application/x-x509-ca-cert`; Pair phone link in the toolbar; token form posts only to fixed targets with `form-action 'self'`; `skip2/go-qrcode`. |
| B6 — Multilingual | PRs #31 (`e99a3e8`), #32 (`778f7cd`), #33 (`4b2c1e9`), #35 (`1c1e906`), #36 (`14df452`) | English, Simplified Chinese, Japanese, Korean, Spanish (Claude translates, English authoritative, declared on every translation). #31: user guide `docs/guide/en/` (12 chapters), README trimmed to an overview. #32: `internal/i18n` (embedded JSON catalogs with `source` hashes, matching, plurals), GUI `t()` + language menu, multilingual `/pair` / `/setup` / token page. #33: VS Code extension via `package.nls` + `l10n` with a hash check. #35: README and guide in four languages, `TestTranslatedDocs`, `i18n-status`. #36: outside languages in `--locales` (hot-reloaded, merged key by key), `GET /api/locales[/{code}]`, `peeling-machine locales template|check|list`, `docs/i18n.md`. Design and plans in `docs/superpowers/`. |
| A8 — Connection robustness | PR #40 (`ffd0f0b`) | Holds, rewrite delays and throttles notice a client leaving inside CONNECT tunnels and SOCKS5 (a 1-byte background read, handed back to the next read), so a gone client's held request never goes upstream; `--keepalive-timeout` (5 min, between requests, also on the plain path) and `--stream-idle-timeout` (1 h, raw TCP / passthrough / WebSocket / 101 with no bytes either way), one timer + atomic timestamp per connection, `0` disables; `--max-udp-associations` (32, global, SOCKS5 reply `0x01` past it). |
| C4 — Releases | PR #41 (`4ec9957`) | `peeling-machine version` / `--version` (ldflags, else build info, else `dev`); `.goreleaser.yaml` (GUI built once via `pnpm --dir web`, `CGO_ENABLED=0` darwin / linux / windows × amd64 / arm64, archives with LICENSE + README + `THIRD_PARTY_NOTICES.txt`, `checksums.txt`, draft release); `.github/workflows/release.yml` on `v*` tags only (vet + test, latest stable Go, `contents: write`); `scripts/` notice generator; install-from-release docs in five languages. |
| C4b — Windows fixes | PR #43 (`c032678`) | CA bundle includes the Windows root stores (Trusted Root + Third-Party Root, minus distrusted / non-TLS); ephemeral CA dirs carry a locked `owner.lock` and a start sweeps dirs whose owner died (real dirs only, regular owner files owned by the user, no FIFOs / symlinks); `record` stops cleanly on console close; `run --exit-on-stdin-close`, used by the VS Code extension's Stop on Windows; docs: `curl.exe --ssl-no-revoke`, the clean stop on Windows, stale address files, HAR permissions on Windows (five languages). |
