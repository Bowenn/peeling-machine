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

2. The GUI session cookie `pm_session_<port>` (e.g. `pm_session_9090`; the
   port keeps two instances on one machine apart), set with `HttpOnly;
   SameSite=Strict; Path=/; Max-Age=2592000`. Browsers send it automatically
   with `fetch` and `EventSource`, so the GUI code never touches the token.

   The cookie's value is **not** the token. It is a random 32-byte secret
   that the server makes at startup and keeps only in memory, so a leaked
   cookie can't be used as a bearer token and stops working when the process
   exits. Restarting the server signs every browser out: on this machine the
   next page load sets a fresh cookie; other devices open the token link
   again. The token itself is never accepted as a cookie value.

   On `/api/*` the cookie only counts for a **same-origin** request: one whose
   `Sec-Fetch-Site` is absent, `same-origin` or `none`, and whose `Origin`,
   if present, has the same host and port as `Host`. Cookies are scoped by
   site, not port, so the browser would otherwise attach ours to requests from
   a page on another `localhost` port too. Bearer requests skip this check;
   browsers can't add that header cross-origin on their own.

**How the browser gets the cookie.**

- A **top-level navigation** to any GUI page (a non-`/api/*`, non-`/assets/*`
  path) from a **loopback** peer sets the cookie. Opening
  `http://127.0.0.1:9090/` on the same machine just works. A request the
  browser marks as something else (`Sec-Fetch-Mode` other than `navigate`, or
  `Sec-Fetch-Dest` other than `document`: a `fetch`, an `iframe`, a script
  or image tag on another page) is still served but gets no cookie. Clients
  that send neither header (`curl`, older browsers) get the cookie.
- A **non-loopback** peer (a phone after the LAN opt-in) without a valid
  cookie gets a `401` "Token required" HTML page instead of the GUI. Opening
  `/?token=<token>` once (from any peer) exchanges the token for the session
  cookie and answers `303 See Other` to the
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
  that resolves to one of them) fail the same way. That keeps the Vite dev
  server and other loopback-only services off the LAN when the proxy is on
  it. Clients on this machine can still proxy to local dev servers.

  Names are checked when the request arrives, whatever the upstream: the
  proxy resolves the name itself (at most 5 s) before handing the request on,
  so the check holds with `--upstream-http`, `--upstream-socks5` and
  `--proxies-config`, where the upstream would otherwise do the resolving
  (an upstream on this machine, such as `ssh -D`, would connect back into
  loopback). A name this machine's resolver reports as not found is passed
  on, since the upstream may know it; any other lookup failure refuses the
  request. Direct connections are checked again at dial time, which also
  catches a name whose DNS answer changes between the two lookups.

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
  "error": "",                      // non-empty on upstream failure
  "replay_of": 17,                  // only on replays: id of the exchange this one resends
  "state": "done",                  // "pending" | "receiving" | "done" — see Live exchanges
  "resp_timing": [[13, 4], [27, 1009]] // stream bodies only, see below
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
- `state` is the exchange's lifecycle: `pending` (request captured and
  forwarded, no response yet), `receiving` (status and response headers are
  in, the body is still streaming), `done` (finished, successfully or with
  `error`). While not `done`, `duration_ms` is the time elapsed so far and
  `resp_body` is what has been captured so far.
- `resp_timing` is present only for stream content types (`text/event-stream`,
  `application/x-ndjson`, `application/ndjson`, `application/jsonl`,
  `application/x-jsonlines`, `application/json-seq`, `application/stream+json`).
  Each entry is `[captured_bytes, ms_since_started_at]`: by that many
  milliseconds after `started_at`, the first `captured_bytes` bytes of the body
  had arrived. One entry per upstream read (reads in the same millisecond are
  merged), at most 4096, and only up to the body cap. A client finds an
  event's arrival time as the first entry whose `captured_bytes` reaches the
  event's end offset.
- `replay_of` is present only on exchanges created by the replay endpoints
  below. It points at the source exchange, which may since have been evicted
  from the ring. Omitted (not `0`) on ordinary captures.

### Live exchanges

An exchange is listed (and sent to live subscribers) from the moment its
request has been captured and forwarded, not only once it finishes. List and
detail endpoints may therefore return exchanges whose `state` is `pending` or
`receiving`; re-fetch, or follow `/api/stream?live=1`, to see them change.

## Endpoints

All endpoints need the token (see [Authentication](#authentication)) except
`GET /api/ca` and `GET /api/health`.

### `GET /api/exchanges?limit=100`

Newest-first listing of captured exchanges, ordered by when they started
(exchanges enter the list when they start, not when they finish). Includes
in-flight exchanges (`state` other than `done`). `limit` default 100.

```jsonc
{ "exchanges": [ /* Exchange, newest first */ ] }
```

### `GET /api/exchanges/{id}`

Full detail for one exchange. `404` if evicted from the ring.

#### `?decode=1` — bodies with `Content-Encoding` undone

Adds `req_decoded` / `resp_decoded` to the detail object. Each is present only
when that side has a body and a `Content-Encoding` other than `identity`.
Without the flag the response is unchanged.

```jsonc
{
  /* ...Exchange fields, resp_body still the raw captured bytes... */
  "resp_decoded": {
    "encoding": "gzip",      // the Content-Encoding value that was undone ("gzip, br" = br applied last)
    "body": "base64...",     // decoded bytes, same encoding rules as every body
    "truncated": false,      // decoded output stopped at the 8 MiB decode cap
    "error": ""              // set when decoding failed part-way; body holds what was recovered
  }
}
```

- Codings: `gzip` / `x-gzip`, `deflate` (zlib-wrapped or raw), `br`, `zstd`.
  An unknown coding yields `error` and no `body`.
- Only the stored capture is decoded, on demand; the forwarded bytes are never
  touched. A capture truncated by `BodyCap` usually decodes to a prefix plus
  `"error": "unexpected EOF"`.
- Decoding is a query flag rather than an always-present field so list and
  SSE payloads stay the size of the capture.

### `DELETE /api/exchanges`

Clears the in-memory buffer. Responds `204 No Content`.

### `POST /api/exchanges/{id}/replay`

Re-sends the captured request of exchange `{id}` unchanged (method, URL
rebuilt as `scheme://host + path`, headers in order, request body) through
the proxy's current upstream transport, and records the result as a **new**
exchange with `replay_of: {id}`. No request body is needed.

Query parameters:

- `allow_truncated=true` — replay even though the source has
  `req_truncated: true`. Without it such a replay is refused with `409`,
  because only the first `--body-cap` bytes of the body were stored; with it,
  exactly those stored bytes are sent.

Responses:

- `200` — the new `Exchange` (already finished and also pushed on
  `/api/stream`). An upstream failure is still `200`: the exchange carries
  `error` and `status: 0`, the same as a failed live request.
- `400` invalid id · `404` id not in the ring · `409` truncated request body
  · `503` replay not configured on this server.

### `POST /api/replay`

Sends an ad-hoc request — typically an edited copy of a captured one — and
records it as a new exchange.

```jsonc
{
  "method": "POST",                          // optional, default "GET"; CONNECT is refused
  "url": "https://example.com/api?x=1",      // required, absolute http:// or https://
  "headers": [["Content-Type","application/json"]],  // optional, ordered pairs, duplicates kept
  "body": "eyJhIjoxfQ==",                    // optional, base64 (same encoding as Exchange bodies)
  "replay_of": 17                            // optional, links the new exchange to its original
}
```

- Unknown fields are rejected. The JSON body may be at most 64 MiB.
- A `Host` header sets the Host line (the URL still decides where the request
  is sent). `Content-Length` and `Transfer-Encoding` headers are ignored; the
  body decides them. An empty body is sent as no body at all.
- Responses: `200` with the new `Exchange` (upstream failures included, as
  above), `400` for invalid JSON / URL / method / header name or value, `503`
  when replay is not configured.

Behavior shared by both replay endpoints:

- Both need the API token like every other `/api/*` route (see
  [Authentication](#authentication)); the GUI cookie only counts on
  same-origin requests, so a cross-site page cannot trigger a replay.
- The replay is attributed to the API caller: a caller on another machine
  (after the LAN opt-in) cannot replay into this machine's loopback, and no
  replay can target Peeling Machine's own ports. Such a replay is recorded
  with `error` set, like the same request sent through the proxy.
- The request goes through the same path as live traffic: the current
  upstream transport (direct, `--upstream-*` or `--proxies-config` rules), the
  same capture (`--body-cap`), and the same hop-by-hop stripping
  (`Connection`, `Proxy-Connection`, `Proxy-Authorization`, `Upgrade`, …).
  Protocol upgrades (WebSocket) are not replayed as tunnels.
- The response body is read only up to the body cap; reading then stops and
  the capture is marked `resp_truncated`. An endless stream (SSE) therefore
  ends the replay once the cap is reached, or when the upstream finishes,
  whichever comes first. Closing the API request cancels the upstream request.
- Errors are JSON: `{ "error": "human-readable message" }`.

### `GET /api/stream`

Server-Sent Events stream of newly finalized exchanges.

```
event: exchange
data: { ...Exchange JSON... }

```

#### `GET /api/stream?live=1` — lifecycle events

Opt-in. Adds two event types to the same stream; without `live=1` the stream
is exactly as above (finished exchanges only).

| Event | When | `data` |
| --- | --- | --- |
| `exchange_started` | the request was captured and forwarded (`state: "pending"`) | Exchange snapshot |
| `exchange_updated` | response headers arrived (`state: "receiving"`), or more of the response body was captured | Exchange snapshot |
| `exchange` | the exchange finished (`state: "done"`) — same frame as without `live=1` | final Exchange |

- Every frame carries the full Exchange snapshot so far (not a delta); merge by `id`,
  keeping whichever snapshot is further along (`pending` < `receiving` < `done`,
  then the longer `resp_body`). A backfill from `/api/exchanges` can be older
  than a frame that already arrived, and a non-`done` frame must never replace
  a `done` one.
- Body updates are throttled per exchange to one every 250 ms, with a trailing
  update so the last bytes before a pause are delivered. The header update is
  sent immediately. Updates stop once the captured body reaches the body cap.
- Frames for one exchange are sent in order, but delivery is best-effort: a
  subscriber that falls behind has frames dropped rather than slowing the
  proxy, so a client may see `exchange_updated` without a prior
  `exchange_started`, or miss a frame altogether.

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

- Breakpoints and a hold queue (A2), rewrite rules and throttling (A3).
- Persistence past the in-memory ring buffer (A4, SQLite).
- In-progress exchanges over SSE (B1).

The API itself stays on SSE for server-to-client events; there is no
WebSocket endpoint. (The proxy does tunnel WebSocket traffic it forwards;
that's unrelated to this API.) Upstream proxy chaining shipped in Phases 3b–3c
and is configured by CLI flags and `docs/proxies.md`, not through this API.
