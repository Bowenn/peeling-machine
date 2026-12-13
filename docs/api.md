# Peeling Machine — API Contract

The Go backend exposes this contract to the React GUI and to other local
clients (scripts, and later the MCP server). Changes require updating this
file together with `internal/api` and `internal/capture.Exchange`.

## Transport

- Base URL: `http://127.0.0.1:9090` (configurable via `--api-addr`). The API
  listens on loopback only by default; binding another interface (e.g.
  `--api-addr 0.0.0.0:9090` for a phone) is an explicit opt-in that prints a
  `WARN:` at startup.
- Content type: `application/json; charset=utf-8` unless noted.

## Authentication

Every `/api/*` endpoint requires the API token, except `GET /api/ca` and
`GET /api/health`, which stay open so `curl --cacert` flows and liveness
probes need no setup. CORS preflights (`OPTIONS`) never need the token.

**The token.** 32 random bytes, hex-encoded (64 characters), generated on
first run at `<ca-dir>/api-token` (default `~/.peeling-machine/api-token`,
mode `0600`). It persists across restarts; delete the file to rotate it.
Read it with:

```bash
peeling-machine api token          # prints the token (creates it if missing)
cat ~/.peeling-machine/api-token   # same thing
```

**Sending it.** A request is authorized by either of:

1. `Authorization: Bearer <token>`: for scripts, `curl`, the MCP server, and
   anything else that isn't the browser GUI. The scheme is case-insensitive.

   ```bash
   curl -H "Authorization: Bearer $(peeling-machine api token)" \
        http://127.0.0.1:9090/api/exchanges
   ```

2. The GUI cookie `pm_token_<port>` (e.g. `pm_token_9090`; the port keeps two
   instances on one machine apart), set with `HttpOnly; SameSite=Strict;
   Path=/; Max-Age=2592000`. Browsers send it automatically with `fetch` and
   `EventSource`, so the GUI code never touches the token.

   On `/api/*` the cookie only counts for a **same-origin** request: one whose
   `Sec-Fetch-Site` is absent, `same-origin` or `none`, and whose `Origin`,
   if present, has the same host and port as `Host`. Cookies are scoped by
   site, not port, so the browser would otherwise attach ours to requests from
   a page on another `localhost` port too. Bearer requests skip this check;
   browsers can't add that header cross-origin on their own.

**How the browser gets the cookie.**

- Any GUI page (a non-`/api/*`, non-`/assets/*` path) served to a **loopback**
  peer sets the cookie. Opening `http://127.0.0.1:9090/` on the same machine
  just works.
- A **non-loopback** peer (a phone after the LAN opt-in) without a valid
  cookie gets a `401` "Token required" HTML page instead of the GUI. Opening
  `/?token=<token>` once sets the cookie and answers `303 See Other` to the
  same path without the `token` parameter. A wrong token gets the `401` page
  again. `peeling-machine api url` prints this link, and startup prints one
  per LAN address when the API is bound beyond loopback.
- `/assets/*` (hashed build output) is never gated.
- In the Vite dev server (`:5173`) the page isn't served by Go, so there is no
  cookie; the Vite proxy reads the token file and adds the `Authorization`
  header to `/api` requests instead, applying the same same-origin rule and
  only for peers on loopback (so `vite --host` doesn't hand the token to the
  LAN). Other requests are forwarded without it and get `401`.

Because loopback peers are trusted with the cookie, the proxy never forwards
into it:

- Requests to the API's own (or the proxy's own) port on this machine fail
  with `502` and an `error` on the captured exchange. Otherwise anything
  allowed to use the proxy could fetch the cookie through it.
- Requests from a proxy client on another machine to **any** loopback
  destination here (`localhost`, `127.0.0.0/8`, `::1`, `0.0.0.0`, or a name
  that resolves to one of them, checked when the request arrives, whatever
  the upstream, and again at dial time for direct connections) fail the same way. That keeps the Vite dev
  server and other loopback-only services off the LAN when the proxy is on
  it. Clients on this machine can still proxy to local dev servers.

**Failures.** A missing or wrong token on `/api/*` answers
`401 Unauthorized` with `WWW-Authenticate: Bearer realm="peeling-machine"`
and a plain-text body.

## Host allowlist (DNS rebinding)

Every request on the API port, `/api/*` or GUI, must carry a `Host` header
that is `localhost`, an IP literal (`127.0.0.1`, `[::1]`, a LAN address), or
the host part of `--api-addr`, with any port. Anything else, such as
`attacker.example`, answers `403 Forbidden`. A DNS-rebinding page always sends
its own domain name as `Host`, so it is rejected; IP literals can't be
rebound, and phones on the LAN reach the API by IP.

## CORS

Pages on an `http(s)` origin whose host is exactly `localhost`, `127.0.0.1`
or `[::1]` (any port) get `Access-Control-Allow-Origin` echoed back, with
methods `GET, DELETE, OPTIONS` and headers `Authorization, Content-Type`.
Lookalikes such as `http://localhost.evil.com` or
`http://localhost@evil.com` are not allowed. Credentials are never allowed
cross-origin (`Access-Control-Allow-Credentials` is not sent), so a
cross-origin page must send the bearer token itself. The bundled GUI is
same-origin and doesn't use CORS at all.

## Data model

### `Exchange`

```jsonc
{
  "id": 42,                         // monotonically increasing, unique per process
  "started_at": "2026-04-22T18:03:12Z",
  "duration_ms": 184,                // see below
  "scheme": "https",                // "http" | "https"
  "method": "GET",
  "host": "example.com:443",
  "path": "/api/users?page=2",
  "req_headers": [["Accept","*/*"], ["User-Agent","curl/8"]],
  "req_body": "base64-or-utf8-bytes",  // JSON-encoded []byte: base64 by default
  "req_truncated": false,
  "status": 200,
  "resp_headers": [["Content-Type","application/json"]],
  "resp_body": "...",
  "resp_truncated": false,
  "error": ""                       // non-empty on upstream failure
}
```

- Headers are `[name, value]` pairs. Repeated values of one header name are
  all kept, in the order they were received. The order **between different
  header names is not guaranteed** (Go's `http.Header` is a map); sort on the
  client if you need a stable order.
- `duration_ms` runs from the start of the request (`Begin`) to the end of
  forwarding the response body, so for a streamed response (SSE, long poll,
  large download) it includes the whole transfer. For a protocol upgrade
  (`101`, e.g. WebSocket) it covers only the handshake; the tunneled bytes
  afterwards are not captured.
- Bodies are byte-capped (default 1 MiB). `*_truncated=true` when the cap was hit.
- `error` is present when the upstream round trip failed; `status` will be 0 in that case.

## Endpoints

All endpoints need the token (see [Authentication](#authentication)) except
`GET /api/ca` and `GET /api/health`.

### `GET /api/exchanges?limit=100`

Newest-first listing of captured exchanges. `limit` default 100.

```jsonc
{ "exchanges": [ /* Exchange, newest first */ ] }
```

### `GET /api/exchanges/{id}`

Full detail for one exchange. `404` if evicted from the ring.

### `DELETE /api/exchanges`

Clears the in-memory buffer. Responds `204 No Content`.

### `GET /api/stream`

Server-Sent Events stream of newly finalized exchanges.

```
event: exchange
data: { ...Exchange JSON... }

```

Browsers' `EventSource` can't set headers, so the GUI relies on the cookie
here; other clients send the bearer header. Reconnect strategy: client decides. Events produced before the client
connected are **not** replayed; use `/api/exchanges` to backfill.

### `GET /api/ca`

Downloads the root CA PEM so the user can install it into their OS/browser
trust store. No token required.

Headers:

- `Content-Type: application/x-pem-file`
- `Content-Disposition: attachment; filename="peeling-machine-ca.crt"`

### `GET /api/health`

Liveness probe. Returns `200 OK` with body `ok`. No token required.

## Not in this contract yet

These are planned in `docs/plan.md` and will be added here when they ship:

- Replay and edit-and-resend (Track A1).
- Breakpoints and a hold queue (A2), rewrite rules and throttling (A3).
- Persistence past the in-memory ring buffer (A4, SQLite).
- In-progress exchanges over SSE (B1).

The API itself stays on SSE for server-to-client events; there is no
WebSocket endpoint. (The proxy does tunnel WebSocket traffic it forwards;
that's unrelated to this API.) Upstream proxy chaining shipped in Phases 3b–3c
and is configured by CLI flags and `docs/proxies.md`, not through this API.
