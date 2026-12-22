# A8 — Connection Robustness Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Inside CONNECT tunnels and SOCKS5 connections, holds, rewrite delays and throttle waits notice a client that left; idle connections close after a configurable time; concurrent SOCKS5 UDP associations are capped.

**Architecture:** `serveTunnel` reads through a new `watchConn` (`internal/proxy/clientgone.go`) that, while an exchange is being processed, runs one background 1-byte read on the tunnel (net/http's `connReader` technique) and cancels that exchange's context when the client closes or errors. A byte it reads is kept and handed to the next `Read`, so no byte of the next request (or of an unread body) is lost or reordered. Idle timeouts use one `idleWatch` per connection (`internal/proxy/idle.go`): an atomic "last activity" stamp touched on every read and write, and one `time.AfterFunc` that re-arms itself only when it fires; between requests a read deadline does the job. The UDP cap is an atomic counter on `Server`.

**Tech Stack:** Go (net, crypto/tls, net/http, context), existing `internal/proxy` test rigs.

**Spec:** the A8 task brief (session that started this one) and `docs/plan.md` § "A8 — Connection robustness".

## Global Constraints

- Every wait has a deadline; a hold blocks only its exchange; capture never blocks; the proxy path never waits on storage.
- Forwarded bytes are never cut or delayed by capture; a stream that is still flowing is never cut.
- Upstream failures surface as client failures.
- Shutdown order (`conns.go` drain → HAR → summary → store) still works.
- Hot path O(1): no per-chunk goroutine, timer or allocation for idle tracking.
- `0` disables a timeout / the cap.
- Commit messages: `<type>: <Summary>`, one line, no trailers. Last commit `feat: A8 Finished - Connection robustness`.
- Docs: guide chapters in all five languages with updated markers; `TestTranslatedDocs` passes and `i18n-status` reports all current. `docs/plan.md` untouched.

## Decisions

| Item | Decision | Why |
|---|---|---|
| Flags | Two timeouts: `--keepalive-timeout` (HTTP connections between requests: plain proxy keep-alive, intercepted HTTPS and plain-HTTP tunnels) and `--stream-idle-timeout` (raw TCP, TLS passthrough, WebSocket and other `101` connections) | The two classes cost very differently when cut: closing an idle keep-alive connection only costs a reconnect, closing a quiet stream breaks the session. One flag would force the stream-friendly value on keep-alive connections. |
| `--keepalive-timeout` default | **5 min** | Browsers keep used idle sockets about 5 min; Go clients 90 s. Long-polls and SSE are requests in flight, never "between requests", so unaffected. |
| `--stream-idle-timeout` default | **1 h** | Real-world middleboxes already drop silent connections far sooner (cloud load balancers ~60 s, Cloudflare WS ~100 s), so anything that works on the internet keeps traffic flowing well within an hour; IMAP IDLE re-issues every 29 min; WebSocket libraries ping every 20–60 s. An hour still reclaims forgotten connections from LAN devices. |
| `--max-udp-associations` default | **32**, `0` = no limit | A developer rarely has more than a handful; 32 × 257 = 8 224 sockets worst case, flows idle out after 60 s. Global, not per client (see Review Focus / report: all local clients share 127.0.0.1). Refusal: SOCKS5 reply `0x01` (general failure). |
| Server fields | `KeepAliveTimeout`, `StreamIdleTimeout`, `MaxUDPAssociations` on `proxy.Server`; `0` = off; `New` sets the defaults | Same meaning as the flags; tests that build via `New` get production behaviour. |
| Recorded error | `ErrIdleTimeout = errors.New("closed: idle timeout")`, recorded as `fmt.Errorf("%w: no bytes either way for %s", ErrIdleTimeout, d)` | Mirrors `ErrShutdownCut`. |
| Client gone | `errClientGone = errors.New("client went away")`; per-request contexts are `context.WithCancelCause` with that cause (`ErrShutdownCut` when `drain` closed the conn) | Same outcome as the plain path (`client_gone`). Like net/http, a client that half-closes its sending side while waiting counts as gone. |
| Write activity | A completed write touches the idle stamp; a blocked write does not | A reader slower than ~32 KiB per timeout (≈ 9 B/s at 1 h) is indistinguishable from a dead one; nobody real is that slow. |

## Review Focus

1. A pipelined client (next request already sent) — the background read must not lose or reorder its bytes → `TestTunnelPipelinedRequestsSurviveWatch`.
2. A large upload held at the request phase (body larger than the capture cap, rest still unread) — releasing it must forward the whole body intact while the watch ran → `TestTunnelLargeHeldUploadIntact`.
3. A WebSocket / raw stream that only one side talks on (server pushes every few hundred ms, client silent) must not be cut → covered by the "slow stream not cut" cases, which send from one side only.
4. Keep-alive deadline must not leak into the next request's body read (slow upload after a request on a reused tunnel) → `TestKeepAliveDeadlineClearedForBody`.
5. Shutdown while a tunneled request is held: the hold ends at once (not at its timeout) and the exchange says the proxy cut it → `TestShutdownEndsTunneledHold`.

---

### Task 1: Plan

- [ ] Write this file; commit `doc: A8 connection robustness plan written`.

### Task 2: Client gone inside tunnels

**Files:**
- Create: `internal/proxy/clientgone.go`, `internal/proxy/clientgone_test.go`
- Modify: `internal/proxy/proxy.go` (`serveTunnel`), `internal/proxy/body.go` (`tunnelBody` EOF hook), `internal/proxy/hold.go` (abort message from cause), `internal/proxy/rewrite.go` (`send`, `responsePhase`, `sleepCtx`), `internal/rewrite/throttle.go` (`ThrottleContext`), `internal/breakpoint/manager.go` (`Wait` prefers client gone), tests next to each.

**Interfaces:**
- Produces: `var errClientGone error`; `type watchConn struct` with `newWatchConn(c net.Conn, t *tracked) *watchConn`, `(*watchConn).setRequest(cancel context.CancelCauseFunc)`, `arm()`, `disarm()`, `Read`, `SetReadDeadline`, `SetDeadline`; `clientGoneErr(ctx) error` (nil while ctx live; `context.Cause` if it is `errClientGone` / `ErrShutdownCut`, else `errClientGone`); `rewrite.ThrottleContext(ctx context.Context, rc io.ReadCloser, bps int64) io.ReadCloser`.
- `tunnelBody` gains `onEOF func()`, called **before** `eof.Store(true)` so that `finish` seeing EOF implies the re-arm already happened.

`watchConn` rules (one mutex): `arm` starts the background read only when not already armed, no foreground `Read` is in progress, nothing is stashed and the conn hasn't failed; the goroutine reads one byte off the inner conn; a byte is stashed, an error that isn't our own abort cancels the current request with `errClientGone` (or `ErrShutdownCut` when `t.wasCut()`) and is stashed for later reads. `disarm` / any `Read` aborts a pending background read by setting a past read deadline, waits for the goroutine, then restores the deadline last given to `SetReadDeadline`. `Read` returns a stashed byte first, then a stashed error, else reads the inner conn.

`serveTunnel` per request: `reqCtx, cancel := context.WithCancelCause(ctx)`; `wc.setRequest(cancel)`; `wc.arm()` right after `beginExchange`; at the end of the iteration (every exit path) `wc.disarm()` and `cancel(nil)`. Before `http.ReadRequest`: `wc.disarm()` (keep-alive deadline is Task 3).

`send`: after the delay, `if err := clientGoneErr(req.Context()); err != nil` → record `fmt.Errorf("%w before the request was sent", err)`, finish, return `errHoldAborted`-like `errDropClient`. `responsePhase`: after the response delay, same check → close body, record, finish, return error (callers already drop the client on error). Download / upload throttles use `ThrottleContext(req.Context(), …)`; a cancelled wait returns `context.Cause(ctx)`. Callers treat `errDropClient` like `errHoldAborted` (rename: one `errDropClient` sentinel; `errHoldAborted` wraps it).

`breakpoint.Wait`: when the timer wins but `ctx.Err() != nil`, the fallback is `OutcomeClientGone`.

`abortExchange`: when the cause is `ErrShutdownCut`, record `ErrShutdownCut` instead of "client went away…".

- [ ] **Step 1: failing tests** (`internal/proxy/clientgone_test.go`, a `forTunnels(t, func(t, open func() *rawClient))` helper running each case over **CONNECT+TLS**, **CONNECT+plain HTTP** and **SOCKS5+plain HTTP**; the plain path is already covered by `TestClientGoneWhileHeld` and gets response / delay / throttle siblings):
  - `TestTunnelClientGoneDuringRequestHold`: rule on request phase, hold timeout 1 min; client sends head, waits `waitHeld`, closes. Want: exchange done, `Holds[0].Outcome == "client_gone"`, queue empty, origin saw **no** request, all within 3 s.
  - `TestTunnelClientGoneDuringResponseHold`: response-phase rule; client closes while held. Want `client_gone`, exchange error contains "client went away", within 3 s.
  - `TestTunnelClientGoneDuringDelay`: rewrite rule `delay` 30 s request phase; client closes after 100 ms. Want: origin saw nothing, exchange error contains "client went away", done within 3 s. Same with a response-phase delay: done within 3 s.
  - `TestTunnelClientGoneDuringThrottle`: download throttle 1 kbps, origin body 64 KiB; client reads the status line then half-closes (gone for the proxy, while writes to it still succeed, so only the throttle's wait can end the exchange). Want exchange done within 3 s with a "client went away" error.
  - `TestClientGoneDuringResponseHold` / `…DuringDelay` / `…DuringThrottle` for the plain path (`newHoldRig` / `newRewriteRig`, client timeout).
  - `TestTimedOutRequestHoldOfGoneClientNotSent`: `breakpoint` unit: register with 1 ms timeout, sleep 5 ms, cancel ctx, `Wait` 50× → always `OutcomeClientGone`.
  - Review Focus 1: `TestTunnelPipelinedRequestsSurviveWatch`: two requests written back to back in one write on a TLS tunnel, then two responses read in order with the right bodies (also through SOCKS5).
  - Review Focus 2: `TestTunnelLargeHeldUploadIntact`: body cap 1 KiB, 256 KiB upload with `Content-Length`, request hold released after 200 ms; origin receives all 256 KiB byte-identical; response 200; a second request on the same tunnel works.
  - Review Focus 5: `TestShutdownEndsTunneledHold`: request hold (timeout 1 min) inside a TLS tunnel; `Shutdown` with a 200 ms context; returns within 3 s; exchange error is `ErrShutdownCut`'s text.
  - `TestThrottleContextCancelled` in `internal/rewrite`: 1 B/s, cancel during the wait → `Read` returns within 100 ms with the cause.
- [ ] **Step 2:** run `go test ./internal/proxy ./internal/rewrite ./internal/breakpoint -run 'ClientGone|Pipelined|LargeHeld|EndsTunneledHold|ThrottleContext|TimedOutRequestHold'` → FAIL (holds time out / requests reach the origin).
- [ ] **Step 3:** implement as above.
- [ ] **Step 4:** the same run passes; `go test -race ./internal/... -count=1` passes; new tests pass with `-count=5`.
- [ ] **Step 5:** commit `feat: Holds, delays and throttles notice a client leaving a tunnel`.

### Task 3: Idle timeouts

**Files:**
- Create: `internal/proxy/idle.go`, `internal/proxy/idle_test.go`
- Modify: `internal/proxy/proxy.go` (fields, `New`, `Serve`'s `http.Server.IdleTimeout`, `serveTunnel` keep-alive deadline, `spliceUpgrade`), `internal/proxy/tunnel.go` (`pipe`), `internal/proxy/websocket.go` (`spliceWS`), `internal/proxy/body.go` (`splice`).

**Interfaces:**
- Produces: `const DefaultKeepAliveTimeout = 5 * time.Minute`, `DefaultStreamIdleTimeout = time.Hour`; `Server.KeepAliveTimeout`, `Server.StreamIdleTimeout time.Duration` (0 = off); `var ErrIdleTimeout`; `newIdleWatch(d time.Duration, onIdle func()) *idleWatch` (nil when `d <= 0`), nil-safe `touch()`, `stop()`; `idleErr(d) error`.

`idleWatch`: `start time.Time`, `last atomic.Int64` (ns since start, monotonic), `stopped atomic.Bool`, one `*time.Timer` from `time.AfterFunc(d, w.check)`; `check` computes the silence; ≥ d → `onIdle()`, else `Reset(d - silence)`; it does nothing once stopped.

Wiring: `pipe` / `spliceWS` touch after each read and after each completed write; `onIdle` runs the existing `teardown` (inside its `once`) with `idleErr(d)` recorded first; `splice` wraps both directions in a touching reader/writer and closes both conns on idle (no exchange to record: it was finished at the 101). `serveTunnel`: before `http.ReadRequest`, `wc.SetReadDeadline` = the earlier of `ctx`'s deadline and now + `KeepAliveTimeout` (none when 0); cleared right after the head is read. `Serve` sets `http.Server.IdleTimeout = KeepAliveTimeout`.

- [ ] **Step 1: failing tests** (rigs set the timeouts with a `rigOpt` before serving; short values, e.g. 300 ms):
  - `TestKeepAliveTimeoutClosesIdleTunnel`: TLS tunnel through SOCKS5 and HTTP CONNECT, one request, then silence → conn closed within 300 ms…2 s; `KeepAliveTimeout = 0` → still open after 1 s and a second request works.
  - `TestKeepAliveTimeoutPlainHTTPTunnel`: same for CONNECT to a plain-HTTP origin.
  - `TestKeepAliveTimeoutPlainProxy`: plain proxy request on a raw conn to the rig, then silence → closed.
  - `TestKeepAliveDoesNotCutSlowResponse`: SSE origin sending an event every 100 ms for 1.5 s with keep-alive 300 ms → all events arrive, response completes.
  - Review Focus 4: `TestKeepAliveDeadlineClearedForBody`: keep-alive 300 ms; second request on the tunnel uploads its body in 4 pieces 200 ms apart (total > timeout) → origin gets the whole body.
  - `TestStreamIdleTimeoutRawTCP`: SOCKS5 raw stream to a silent server → closed, exchange `Error` contains `closed: idle timeout`; echo with one byte every 100 ms for 1.5 s (timeout 300 ms) → not cut, no error; `StreamIdleTimeout = 0` → open after 1 s.
  - `TestStreamIdleTimeoutPassthrough`: passthrough host, TLS handshake then silence → closed, error recorded, `Stream.Passthrough`.
  - `TestStreamIdleTimeoutWebSocket`: `wsEchoOrigin` via CONNECT and plain path, silence → closed, error recorded; server-only pushes every 100 ms (a test origin that writes frames) for 1.5 s → not cut.
  - `TestStreamIdleTimeoutOtherUpgrade`: a non-WebSocket `101` origin, silence → client conn closed.
- [ ] **Step 2:** run `go test ./internal/proxy -run 'KeepAlive|StreamIdle'` → FAIL.
- [ ] **Step 3:** implement.
- [ ] **Step 4:** pass, `-race`, `-count=5`; `go test -race ./internal/proxy` whole package (shutdown tests unchanged).
- [ ] **Step 5:** commit `feat: Idle keep-alive connections and streams are closed after a timeout`.

### Task 4: UDP association cap

**Files:** Modify `internal/proxy/udp.go`, `internal/proxy/proxy.go` (field, default); Test `internal/proxy/udp_test.go`.

**Interfaces:** `const DefaultMaxUDPAssociations = 32`; `Server.MaxUDPAssociations int` (0 = no limit); `Server.udpAssocs atomic.Int32`.

`serveUDPAssociate`: before opening the relay socket, `if max > 0 && s.udpAssocs.Add(1) > max` → decrement, `writeSOCKSReply(c, socksRepFailure, nil)`, Warn at most once a minute (`udpRefusedLog atomic.Int64`), return; otherwise `defer s.udpAssocs.Add(-1)` (after `closeFlows`).

- [ ] **Step 1:** `TestSOCKS5UDPAssociationCap`: `MaxUDPAssociations = 2`; two associations succeed, the third's reply byte 1 is `0x01` and the conn closes; closing the first lets a new one succeed (poll up to 2 s); with `0`, 5 associations succeed.
- [ ] **Step 2:** FAIL. **Step 3:** implement. **Step 4:** pass, `-race -count=5`.
- [ ] **Step 5:** commit `feat: Concurrent SOCKS5 UDP associations are capped`.

### Task 5: Flags

**Files:** Modify `internal/config/config.go` (`KeepAliveTimeout`, `StreamIdleTimeout`, `MaxUDPAssociations` + defaults), `cmd/peeling-machine/instance.go` (`proxyFlags`, wiring), `cmd/peeling-machine/main.go` (refuse negatives like `--body-cap`); Test `cmd/peeling-machine/instance_test.go`, `main_test.go`, `internal/config/config_test.go`.

Flag help: `--keepalive-timeout` "close an HTTP connection (plain, or an intercepted / plain-HTTP tunnel) after this long without a request (0: never)"; `--stream-idle-timeout` "close a raw TCP, TLS passthrough or WebSocket / upgraded connection after this long with no bytes either way (0: never)"; `--max-udp-associations` "concurrent SOCKS5 UDP associations; more are refused (0: no limit)".

- [ ] **Step 1:** `TestInstanceConnectionFlags`: parse `--keepalive-timeout 7s --stream-idle-timeout 0 --max-udp-associations 3` via `proxyFlags`, `startInstance` → `in.proxy` fields equal; defaults from `config.Default()` are 5m / 1h / 32. `TestNegativeConnectionFlagsRefused` mirrors `TestNegativeBodyCapRefused`.
- [ ] **Step 2:** FAIL. **Step 3:** implement. **Step 4:** pass.
- [ ] **Step 5:** commit `feat: Flags for keep-alive and stream idle timeouts and the UDP association cap`.

### Task 6: Docs

**Files:** `CLAUDE.md` (architecture item 3, item 5, invariants, testing); `docs/api.md` (the hold timeouts paragraph: client gone everywhere; stream `error` values incl. `closed: idle timeout…` and `cut: the proxy shut down`); guide `02-capturing.md` (What gets recorded: idle closes; SOCKS5 UDP cap), `05-changing.md` (holds / delays end when the client leaves), `11-security.md` (On a shared network: the three gaps replaced by the protections and flags; "A request hangs" unchanged) in `en`, then `zh-CN`, `ja`, `ko`, `es` with markers and notices updated to the new English hashes and today's date.

- [ ] **Step 1:** edit English; translate; update markers.
- [ ] **Step 2:** `go test ./internal/i18n -run TestTranslatedDocs` passes; `go run ./internal/i18n/cmd/i18n-status` reports everything current.
- [ ] **Step 3:** commit `doc: Connection robustness documented`.

### Task 7: Verification and finish

- [ ] `go test -race ./...`; new tests with `-count=5`; `go vet ./...`; `gofmt -l cmd internal` empty; `CGO_ENABLED=0 go build ./...`; `cd web && pnpm test && pnpm run build` then `git checkout web/dist/index.html`; `cd vscode && pnpm test`.
- [ ] Hand-over note `a8-robustness-handover.md` in the shared notes folder.
- [ ] Commit `feat: A8 Finished - Connection robustness` (the CLAUDE.md "Out of scope" line gains A8).
