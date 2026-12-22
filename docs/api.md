# Peeling Machine — API Contract

The Go backend exposes this contract to the React GUI and to other local
clients (scripts, and the MCP server in [`mcp.md`](mcp.md)). Changes require updating this
file together with `internal/api` and `internal/capture.Exchange`.

## Transport

- Base URL: `http://127.0.0.1:9090` (configurable via `--api-addr`). The API
  listens on loopback only by default; binding another interface (e.g.
  `--api-addr 0.0.0.0:9090` for a phone) is an explicit opt-in that prints a
  `WARN:` at startup.
- Content type: `application/json; charset=utf-8` unless noted.
- Errors: the replay, breakpoint, hold-queue, rewrite and import endpoints
  answer `{"error": "…"}` JSON. The others (`/api/exchanges*`,
  `/api/export.har`, and the `401` / `403` from the token and Host checks)
  answer with a plain-text message.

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
  cookie gets a `401` "Token required" HTML page instead of the GUI (and
  instead of `/pair`). Its form sends the pasted token back to `/pair` when
  that was asked for, and to `/` otherwise. Opening
  `/?token=<token>` once (from any peer) exchanges the token for the session
  cookie and answers `303 See Other` to the
  same path without the `token` parameter (cleaned; a path that starts with
  `//` goes to `/`, so the link can't redirect off the site). A wrong token gets the `401` page
  again. `peeling-machine api url` prints this link, and startup prints one
  per LAN address when the API is bound beyond loopback. The `401` page is in
  the language the [pairing pages](#page-language) would use (`Vary:
  Accept-Language`); when `?lang=` chose it, its form carries `lang` as a
  hidden field, and the redirect keeps every parameter but `token` (so
  `/pair?token=…&ip=…&lang=ko` lands on `/pair?ip=…&lang=ko`).
- `/assets/*` (hashed build output) is never gated, and neither is
  `GET /setup`, the phone's side of
  [pairing](#phone-pairing-get-pair-get-setup) (it sets no cookie). Every
  other non-`/api` path follows the rules above, `/pair` included.
- In the Vite dev server (`:5173`) the page isn't served by Go, so there is no
  cookie; the Vite proxy reads the token file and adds the `Authorization`
  header to `/api` requests instead, applying the same same-origin rule and
  only for peers on loopback (so `vite --host` doesn't hand the token to the
  LAN). Other requests are forwarded without it and get `401`. `/pair` and
  `/setup` are forwarded to Go as well, `/pair` only for loopback peers (Go
  sees Vite's loopback address, so it would otherwise serve anyone).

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
methods `GET, POST, PUT, DELETE, OPTIONS` and headers `Authorization, Content-Type`.
Lookalikes such as `http://localhost.evil.com` or
`http://localhost@evil.com` are not allowed. Credentials are never allowed
cross-origin (`Access-Control-Allow-Credentials` is not sent), so a
cross-origin page must send the bearer token itself. The bundled GUI is
same-origin and doesn't use CORS at all. The `401` and `403` answers of the
token and Host checks carry no CORS headers, so a cross-origin page sees them
as an opaque network error.

## Data model

### `Exchange`

```jsonc
{
  "id": 42,                         // monotonically increasing, unique per process
  "kind": "http",                   // "http" | "ws" | "tcp" | "udp" — see Stream exchanges; "" (old captures) = "http"
  "started_at": "2026-04-22T18:03:12Z",
  "duration_ms": 184,                // see below
  "scheme": "https",                // "http" | "https"; "tcp" / "udp" for those kinds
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
  "imported": true,                 // only on exchanges added by POST /api/import.har
  "state": "done",                  // "pending" | "receiving" | "held" | "done" — see Live exchanges
  "resp_timing": [[13, 4], [27, 1009]], // stream bodies only, see below
  "hold": { /* HoldInfo */ },       // only while state is "held" — see Breakpoints
  "holds": [ /* HoldRecord */ ],    // finished breakpoint holds, oldest first; omitted when none
  "rewrites": [ /* RewriteHit */ ], // rewrite rules that changed the exchange; omitted when none
  "messages": [ /* Message */ ],    // ws / tcp / udp only: frames, chunks or datagrams, oldest first
  "messages_truncated": false,      // the message caps cut the list or some data
  "stream": { /* StreamInfo */ },   // ws / tcp / udp only: traffic counts
  "rev": 7,                         // change counter: of two snapshots, the higher rev is newer
  "bodies_omitted": true,           // only in lists asked for with bodies=0: bodies and messages left out
  "req_size": 512, "resp_size": 2048 // with bodies_omitted: the captured body sizes in bytes (omitted when 0)
}
```

- Headers are `[name, value]` pairs. Repeated values of one header name are
  all kept, in the order they were received. The order **between different
  header names is not guaranteed** (Go's `http.Header` is a map); sort on the
  client if you need a stable order.
- `duration_ms` runs from the start of the request (`Begin`) to the end of
  forwarding the response body, so for a streamed response (SSE, long poll,
  large download) it includes the whole transfer. For a WebSocket (`kind:
  "ws"`) and the other stream kinds it covers the whole connection. For any
  other protocol upgrade (`101` to something that is not `websocket`) it
  covers only the handshake; the tunneled bytes afterwards are not captured.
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
  from the ring or removed by retention. Omitted (not `0`) on ordinary captures.
- `imported` is present (and `true`) only on exchanges added from a HAR file
  by [`POST /api/import.har`](#post-apiimporthar): they were not captured by
  this proxy. Omitted on captures.
- `state: "held"` means a breakpoint has paused the exchange; `hold` says at
  which phase and until when (see [Breakpoints](#breakpoints-and-the-hold-queue)).
  A request-phase hold goes back to `pending` when released, a response-phase
  hold goes on to `receiving`, so `state` alone does not order snapshots.
- `rev` increases on every change to the exchange. Use it to pick the newer of
  two snapshots of one exchange (a list backfill against a stream frame).
- `holds` lists finished holds. Each `HoldRecord` is the `HoldInfo` plus
  `released_at` and `outcome`:

  ```jsonc
  {
    "id": 3,                          // hold id (GET /api/held/{id} while it was held)
    "phase": "response",              // "request" | "response"
    "rule_id": 2,                     // the breakpoint rule that matched
    "held_at": "2026-12-12T21:40:00.120Z",
    "expires_at": "2026-12-12T21:42:00.120Z", // auto-release time
    "released_at": "2026-12-12T21:40:07.512Z", // HoldRecord only
    "outcome": "released"             // HoldRecord only: released | edited | timeout | aborted | client_gone
  }
  ```

  After an `edited` request-phase hold, `method`, `host`, `path`,
  `req_headers` and (if replaced) `req_body` show the edited request that was
  forwarded; after an edited response-phase hold, `status`, `resp_headers`
  and `resp_body` show what the client received.

- `rewrites` lists the rewrite rules that changed the exchange (see
  [Rewrite rules](#rewrite-rules)), each with the action types that took
  effect, in the order they first did:

  ```jsonc
  { "rule_id": "api-down", "name": "Maintenance mode", "actions": ["return-status", "mock-body"] }
  ```

  After a request rewrite, `method`, `host`, `path` and `req_headers` show
  what was forwarded; `status`, `resp_headers` and `resp_body` show what the
  client received (for `return-status` / `mock-body`, the local answer —
  upstream was never contacted). The list can grow while the exchange is in
  flight (response-phase actions are added when the response head arrives).

### Stream exchanges

Besides HTTP request / response pairs (`kind: "http"`), the proxy records
three kinds of stream (A5), all with the same message model:

| `kind` | What | `host` | Messages |
| --- | --- | --- | --- |
| `ws` | A WebSocket. The exchange is its HTTP handshake (`status: 101`, headers as usual) and stays `receiving` until the socket closes | the handshake's `Host` | one per WebSocket message (fragments reassembled) or control frame |
| `tcp` | A raw TCP stream: a SOCKS5 or HTTP `CONNECT` tunnel that carries neither TLS nor HTTP, or one where the server speaks first; also a TLS tunnel on the passthrough list | `host:port` the client asked for | one per read, as it arrived (none for a passthrough) |
| `udp` | The datagrams between one SOCKS5 `UDP ASSOCIATE` client and one destination | `host:port` | one per datagram |

`tcp` and `udp` exchanges have no `method`, `path`, headers or bodies, and
`status` is `0`; `error` is set when the destination could not be reached or
failed mid-stream (the client's connection is then reset). They are
`pending` until connected, `receiving` while open, `done` when closed (a UDP
flow closes after 60 s without a datagram, or with its association).

A `tcp` (passthrough included) or `ws` exchange that the proxy closed itself
says why in `error`: `closed: idle timeout: no bytes either way for <d>`
after `--stream-idle-timeout` (default 1 h) without traffic either way, or
`cut: the proxy shut down` when shutdown had to cut it. The proxy port
refuses a SOCKS5 `UDP ASSOCIATE` past `--max-udp-associations` (default 32)
with reply `0x01`; nothing is recorded for it.

`Message`:

```jsonc
{
  "from": "client",       // "client" | "server": who sent it
  "t_us": 1234567,        // microseconds after started_at
  "type": "text",         // ws only: "text" | "binary" | "close" | "ping" | "pong"
  "size": 18,             // real payload length
  "data": "eyJvcCI6ImhpIn0=", // captured payload, base64 like bodies; absent when nothing was kept
  "truncated": false,     // data is shorter than size (the caps)
  "compressed": true,     // ws: sent permessage-deflate compressed; data and size are the inflated payload
  "error": ""             // why data is not what it should show (could not be inflated, not WebSocket framing)
}
```

`StreamInfo`, counts of everything forwarded, captured or not:

```jsonc
{ "client_bytes": 518, "server_bytes": 4096, // raw bytes each way
  "client_messages": 3, "server_messages": 5,
  "sni": "bank.example",   // the TLS server name, for a passthrough
  "passthrough": true }    // TLS tunneled without decryption: counts, no messages
```

- **Caps.** Messages are capped per exchange like bodies: at most
  `--message-cap` messages (default 10 000) and `--body-cap` bytes of `data`
  over all of them (default 1 MiB). Past the byte cap messages are still
  listed (time, size) with no data; past the count cap they are only
  counted. Either way `messages_truncated` is `true`. What is forwarded is
  never cut or changed.
- **WebSocket payloads** are unmasked and, with `permessage-deflate`,
  inflated (only up to the cap: a message that inflates further is cut and
  marked with an `error`, and with context takeover the later ones are shown
  as sent).
- `messages` are left out with `bodies=0`, like bodies; `stream` stays.
- A `tcp` stream that a protocol decoder matches can be read as frames and
  fields with [`?decode=1`](#decoded-frames) (A6).
- On the live stream a stream exchange gets `exchange_updated` frames as its
  messages arrive, throttled like body updates (one every 250 ms per
  exchange, with a trailing one).

### Live exchanges

An exchange is listed (and sent to live subscribers) from the moment its
request has been captured and forwarded, not only once it finishes. List and
detail endpoints may therefore return exchanges whose `state` is `pending` or
`receiving`; re-fetch, or follow `/api/stream?live=1`, to see them change.

## Endpoints

All endpoints need the token (see [Authentication](#authentication)) except
`GET /api/ca` and `GET /api/health`.

### `GET /api/exchanges`

Newest-first listing and server-side search of captured exchanges. Includes
in-flight exchanges (`state` other than `done`): exchanges are listed from
the moment they start, not when they finish. Results are ordered by `id`,
newest first; ids are handed out when a request starts and never reused
(not after `DELETE`, and with `--store=sqlite` not after a restart).

```jsonc
{
  "exchanges": [ /* Exchange, newest first */ ],
  "total": 1234,  // every match, before limit (added with A4)
  "store": "sqlite" // "ring" (in memory, the newest --buffer-size) or "sqlite" (saved history); added with B2b
}
```

Every parameter is optional and they combine with AND. The filter fields
are the same model as the MCP tools' filter ([`mcp.md`](mcp.md)) and the
GUI's typed query (`toServerFilter` in `web/src/filterQuery.ts`), with the
same names and meanings, so one filter means the same thing to all three.
Since B2b the GUI's whole query fits: status lists, `state`, `has_body`, and
`query` for everything else.

| Parameter | Meaning |
| --- | --- |
| `limit` | page size, default `100`; `0` or negative returns every match |
| `before_id` | only ids below this: pass the smallest id of the previous page to get the next, older, one |
| `after_id` | only ids above this: what arrived since a known id |
| `bodies` | `0` / `false` leaves `req_body`, `resp_body`, `resp_timing` and `messages` out (summaries, stats); each exchange then has `bodies_omitted: true` and the captured lengths in `req_size` / `resp_size` (absent when 0). Fetch `GET /api/exchanges/{id}` for the bodies |
| `kind` | exchange kind, comma-separated, any matches: `http`, `ws`, `tcp`, `udp` (see [Stream exchanges](#stream-exchanges)). Captures from before A5 count as `http` |
| `host` | host glob, case-insensitive, Go `path.Match` rules (`*` spans dots): `api.example.com`, `*.example.com` (subdomains only), `*example.com` (both). Matched against the hostname without port, unless the pattern has a port (`localhost:3000`). Comma-separated globs: any matches |
| `method` | method, case-insensitive; comma-separated list: any matches |
| `status` | status codes, comma-separated, any matches: exact codes (`404`), classes (`5xx`) and inclusive ranges (`400-403`), e.g. `404,5xx,400-403`. A single code works as before |
| `status_min`, `status_max` | status range, inclusive (ANDed with `status`). An exchange without a response yet (status 0) never matches a status filter |
| `path_contains` | case-insensitive substring of the path including the query string |
| `content_type` | case-insensitive substring of the response `Content-Type` |
| `state` | lifecycle state, comma-separated, any matches: `pending`, `receiving`, `held`, `done`, or `live` (anything not `done`). Exchanges saved by `--store=sqlite` are always `done`; in-flight ones are in memory |
| `has_body` | `1` / `true`: only exchanges with a non-empty captured response body |
| `errored_only` | `1` / `true`: only exchanges whose upstream round trip failed (non-empty `error`) |
| `since`, `until` | RFC 3339 start time bounds (`T` / `Z` in either case); `since` inclusive, `until` exclusive |
| `last_seconds` | only exchanges started in the last N seconds (combines with `since` / `until`); at most 3153600000 (100 years) |
| `query` | a filter in the GUI's typed query syntax, ANDed with the other parameters: `kind:ws,tcp host:*.api.dev method:POST status:4xx,5xx path:/users type:json state:live is:error has:body last:5m since:… until:…` and bare words (each must be a substring of the host, the path or the status). Repeated `path:` / `type:` terms and bare words all must match. Parsed by `internal/capture/query.go`, the same grammar as `web/src/filterQuery.ts`; `internal/capture/testdata/query_cases.json` holds the cases both run. A term that doesn't parse is a `400` (the GUI ignores it instead) |

A malformed value (a bad glob, a non-integer, a time that isn't RFC 3339,
`status_min` above `status_max`, a status like `4x` or `500-400`, an
unknown `state` or `kind`, a `query` term that doesn't parse) is `400` with a
message, never an empty result. Unknown parameters are ignored.

```bash
# 5xx from the API host in the last hour, ten at a time
curl -H "Authorization: Bearer $TOKEN" \
  'http://127.0.0.1:9090/api/exchanges?host=*.api.dev&status_min=500&status_max=599&last_seconds=3600&limit=10'
# the next page: before_id = the smallest id of this one
curl -H "Authorization: Bearer $TOKEN" \
  'http://127.0.0.1:9090/api/exchanges?host=*.api.dev&status_min=500&status_max=599&last_seconds=3600&limit=10&before_id=4711'
# a GUI search verbatim, summaries only
curl -G -H "Authorization: Bearer $TOKEN" 'http://127.0.0.1:9090/api/exchanges' \
  --data-urlencode 'query=host:*.api.dev status:404,5xx login' -d bodies=0 -d limit=50
```

What is searched depends on `--store`, not on the request: the in-memory
ring (`--store=ring`, the newest `--buffer-size`) or the whole SQLite
history (`--store=sqlite`, within its retention limits), in both cases
together with the exchanges still in flight. `store` says which (absent on
servers before B2b). Servers before A4 ignore the
filter parameters and answer without `total`; a client that sees no
`total` should filter by itself (the MCP server does).

### `GET /api/exchanges/{id}`

Full detail for one exchange. `404` if it was never captured, was evicted
from the ring, removed by SQLite retention, or cleared; `400` if `{id}` is not
a number.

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

#### Decoded frames

With `?decode=1`, a `tcp` exchange that one of the protocol decoders
([`protocols.md`](protocols.md)) matches also gets `decoded`: its captured
messages joined per direction and cut into frames, each with its fields.
Omitted when no decoder matches (and for every other kind, and for a TLS
passthrough). `messages` is still there, unchanged.

```jsonc
{
  /* ...Exchange fields, messages as captured... */
  "decoded": {
    "client": "kv-req",        // the protocol that decoded client → server bytes; omitted when none matched
    "server": "kv-resp",       // the same for server → client
    "frames": [                // both directions, in the order they were completed
      {
        "from": "client",      // "client" | "server"
        "message": 5,          // index in messages of the message holding the frame's last byte
        "t_us": 62703,         // that message's t_us
        "offset": 0,           // where the frame starts in its direction's bytes
        "size": 28,            // frame length (a delimiter is not counted)
        "data": "ABoBAAAAAQZ1c2VyOjd7Im5hbWUiOiJBZGEifQ==", // the frame's bytes, base64
        "fields": [
          { "name": "op", "type": "uint8", "offset": 2, "size": 1, "value": 1 },
          { "name": "key", "type": "string", "offset": 8, "size": 6, "value": "user:7" },
          { "name": "value", "type": "json", "offset": 14, "size": 14, "value": { "name": "Ada" } }
        ],
        "error": "",           // set when the frame is not fully decoded; data is the raw bytes, fields those read before the error
        "incomplete": false    // the bytes end before the frame does (stream open, ended inside it, or capture cut)
      }
    ],
    "frames_truncated": false  // more than 10 000 frames: the rest are left out
  }
}
```

- Field `value`: a number for `uint8` / `uint16` / `uint32`, a decimal string
  for `uint64`, base64 for `bytes`, text for `string`, the JSON value for
  `json`.
- A field that fails marks only its frame. A framing error (a bad length, no
  delimiter within `max_frame`) makes the rest of that direction one raw frame
  with `error`, since later frame boundaries are unknown.
- Decoding runs here, on each request, over the stored capture: the proxy
  never runs a decoder, a changed protocols file applies to earlier captures,
  and only what was captured (`--body-cap`, `--message-cap`) can be decoded.

### `DELETE /api/exchanges`

Clears every capture: the ring, or with `--store=sqlite` the database rows
too. Exchanges in flight keep running but are not recorded when they finish.
Ids keep counting up. Responds `204 No Content` (`500` if the database
could not be cleared).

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
- `400` invalid id, or a `tcp` / `udp` exchange (there is no request to
  resend) · `404` id not captured (any more) · `409` truncated request body
  · `503` replay not configured on this server.
- A `ws` exchange replays its handshake as a plain `GET` (`Upgrade` is a
  hop-by-hop header and is not resent), so no socket is opened.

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
  is sent), except a `Host` equal to the `replay_of` exchange's host when `url`
  points to another host: that stale one is ignored. `Content-Length` and `Transfer-Encoding` headers are ignored; the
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

### Breakpoints and the hold queue

A breakpoint rule pauses matching exchanges at one of two phases:

- `request`: after the request is captured, **before anything is sent
  upstream**.
- `response`: after the upstream response headers arrive, **before anything
  is written to the client**. While held, the body is read ahead from
  upstream into a buffer (up to `--body-cap`), so it can be shown and edited;
  nothing reaches the client until release.

A paused exchange is a **hold**. Holds wait in a queue until they are released
(as-is or with edits), aborted, or time out. They apply to plain HTTP, every
request inside an intercepted HTTPS tunnel, and replays (a replay call then
returns only once its hold ends). A hold blocks only the connection it is on;
everything else keeps flowing. Protocol upgrades (`101`, WebSocket) are never
held at the response phase.

**Timeouts.** Every hold has a deadline (`expires_at`): the rule's
`timeout_ms`, or the server default (`--hold-timeout`, 2 minutes; see
`default_timeout_ms`). At the deadline the hold is released unchanged
(`outcome: "timeout"`), so a forgotten breakpoint can't hang a client. A
client that disconnects while held ends the hold too (`client_gone`, error
`client went away while held at … breakpoint`), on plain HTTP, inside a
CONNECT tunnel (HTTPS or plain HTTP), in a SOCKS5 connection and for a replay
whose API call is cancelled; a request held for a client that left is never
sent upstream, even when its deadline passes at the same moment. As with Go's
HTTP server, a client that half-closes its sending side while it waits counts
as gone. Rewrite delays and bandwidth waits end the same way (`client went
away before the request was sent` / `… during the response delay`). A hold
ended because the proxy shut down records `cut: the proxy shut down`.

When the server runs without a breakpoint manager, every breakpoint and
hold-queue endpoint answers `503`.

**Ordering, and its limit.** Releasing holds one after another in a chosen
order is how you reproduce a race: `POST /api/held/release` lets each go only
after the previous one has been *handed on* — its request written upstream
(request phase), or its response written to the client as far as it had
arrived (response phase). HTTP/1.1 is serial per connection: a client never
sends a second request on a keep-alive connection before the first one's
response, so reordering works **across connections**, not between two
requests on one connection. Browsers open several connections per host, and
most HTTP clients do when requests overlap; `curl` runs are separate
connections.

#### `Rule`

```jsonc
{
  "id": 2,                // assigned by the server
  "enabled": true,        // disabled rules match nothing; false when left out of a POST
  "phase": "response",    // required: "request" | "response"
  "host": "*.example.com",// optional glob on the hostname (no port), case-insensitive; "*" stops at "/"
  "path": "/api/*",       // optional glob on the URL path (no query); "*" also matches "/"
  "method": "POST",       // optional, exact, case-insensitive (stored upper-case)
  "timeout_ms": 30000,    // optional auto-release for holds made by this rule; 0 = server default, max 86400000
  "name": "slow login"    // optional label
}
```

Empty match fields match anything. Rules are checked in order and the first
enabled match wins. Deleting or disabling a rule does not release the holds it
already made.

#### `GET /api/breakpoints`

```jsonc
{ "rules": [ /* Rule, in match order */ ], "default_timeout_ms": 120000 }
```

#### `POST /api/breakpoints`

Body: a `Rule` without `id`. Unknown fields are rejected. `201` with the
stored `Rule`; `400` for an invalid phase, method, glob or timeout.

#### `PUT /api/breakpoints/{id}`

Body: the whole `Rule` (its `id` is taken from the path). Use it to toggle
`enabled`. `200` with the stored `Rule`; `400` invalid; `404` unknown id.

#### `DELETE /api/breakpoints/{id}` · `DELETE /api/breakpoints`

Delete one rule or all of them. `204`; `404` for an unknown id.

#### `HeldItem`

```jsonc
{
  "id": 3,                       // hold id: use it in /api/held/{id}
  "exchange_id": 42,             // the exchange (state "held" while this hold lasts)
  "phase": "request",            // "request" | "response"
  "rule_id": 2,
  "held_at": "2026-12-12T21:40:00.120Z",
  "expires_at": "2026-12-12T21:42:00.120Z",
  "method": "POST",              // the request's method
  "url": "https://example.com/api/login?x=1",
  "status": 200,                 // response phase only
  "headers": [["Host","example.com"], ["Content-Type","application/json"]],
                                 // what will be forwarded: request headers (with Host first) or
                                 // response headers, hop-by-hop headers already removed
  "body": "base64...",           // GET /api/held/{id} only
  "body_size": 17,               // bytes of body known so far (capped at --body-cap)
  "body_truncated": false,       // the real body is longer than --body-cap
  "body_complete": true,         // false while a response body is still being read ahead
  "body_allowed": true           // false for responses that cannot carry a body (HEAD, 1xx, 204, 304)
}
```

#### `GET /api/held`

```jsonc
{ "held": [ /* HeldItem without body, oldest first */ ] }
```

Watch `/api/stream?live=1` for `state: "held"` frames (or poll) to know when
to re-fetch.

#### `GET /api/held/{id}`

One `HeldItem` with `body`. For a response-phase hold the body grows while it
is read ahead; `body_complete` says when it has all arrived (or reached the
cap). `404` when not held (released, aborted, timed out, or never existed).

#### `POST /api/held/{id}/release`

Releases one hold. No body (or `{}`) releases it unchanged
(`outcome: "released"`). A JSON `Edit` releases it changed
(`outcome: "edited"`); absent fields keep what is held:

```jsonc
{
  "method": "PUT",                          // request phase only; CONNECT refused
  "url": "https://example.com/other?y=2",   // request phase only; absolute http(s); also sets Host
  "status": 503,                            // response phase only; 200-599
  "headers": [["X-Debug","1"]],             // both: replaces ALL headers (a Host pair sets the Host line, unless it is the held host and url moved the request to another host)
  "body": "eyJvayI6ZmFsc2V9"                // both: base64; replaces the body ("" = empty)
}
```

- `Content-Length` and `Transfer-Encoding` in `headers` are ignored: the body
  decides them. Hop-by-hop headers are removed again after the edit.
- Released **unchanged** (or with only status / header edits), a response
  body is not buffered: it streams on to the client from the read-ahead, with
  the original length or chunking, so SSE and large downloads keep working.
- A replaced **body** is sent exactly as given (with a matching
  `Content-Length`) and the rest of the upstream body is dropped. The body you
  were shown is capped at `--body-cap`: if `body_truncated` was set, your
  edited body replaces the whole original, not just the part you saw. The body
  is not re-encoded: if the response has a `Content-Encoding`, send encoded
  bytes or drop that header.
- The call returns once the exchange has been handed on (see Ordering), at
  most 10 s later:

```jsonc
{ "id": 3, "exchange_id": 42, "phase": "request", "outcome": "edited", "handed_off": true }
```

`handed_off: false` means the proxy had not handed it on within 10 s (e.g. a
slow upstream connect); it is released all the same. `400` for an invalid
edit (the hold stays held); `404` when not held.

#### `POST /api/held/{id}/abort`

Drops the client's connection without a response (as if the network failed)
and records the exchange as finished with `error`
(`"aborted at request breakpoint"` / `"aborted at response breakpoint"`). A
request-phase abort never reaches upstream; a response-phase abort keeps the
upstream `status` and `resp_headers` on the exchange (the client got none of
it). Returns the same result object with `outcome: "aborted"`; `404` when not
held.

#### `POST /api/held/release`

Releases several holds in an explicit order:

```jsonc
{ "order": [7, 3] }   // hold ids; 7 is handed on before 3 is released
```

- Every id must currently be held and appear once, or nothing is released:
  `409 {"error": "...", "not_held": [ids]}` for ids that are not held, `400`
  for an empty order or a duplicate.
- All listed holds leave the queue at once (they can't time out while waiting
  their turn), then are released one by one, each after the previous one was
  handed on (or after 10 s without a handoff). Holds not listed stay held.
- `200 {"released": [ /* result objects, in release order */ ]}`. The call
  returns when the last one has been handed on.

### Rewrite rules

Rewrite rules change matching exchanges: set or remove headers, rewrite the
URL, add delay, limit bandwidth, or answer locally without upstream. The rule
schema, matching, how several rules combine, and the order of rewrites and
breakpoints are in [`rewrites.md`](rewrites.md). The whole rule list is read
and replaced at once.

#### `GET /api/rewrites`

```jsonc
{
  "rules": [ /* Rule, as in rewrites.md, normalized: ids assigned, phases defaulted, "enabled" explicit */ ],
  "version": 4,                       // opaque; changes on every change (PUT or file reload) and starts at a random point per process
  "path": "/Users/me/rewrites.json"   // the --rewrites file; omitted when rules live in memory only
}
```

#### `PUT /api/rewrites`

Replaces every rule. Body: `{"rules": [...], "version": 4}`. `version` is
optional: when sent, the PUT fails with `409` if the rules changed since that
version (another client, or an edit of the rules file), so changes are not
silently overwritten. Send `"rules": []` to remove every rule.

- `200` with the same shape as `GET` (the saved rules and their new
  `version`). The new rules apply to exchanges that start after the call.
- `400 {"error": "..."}` for invalid JSON, an unknown field, a missing
  `rules`, or a rule that fails validation (the message names the rule and the
  action). Nothing changes.
- `409 {"error": "..."}` for a stale `version`. Nothing changes.
- `500 {"error": "..."}` if the rules file could not be written. Nothing changes.

With `--rewrites`, a successful PUT writes the rules to the file first
(atomically), so the file always holds the active rules.

`503` from both when the server runs without a rewrite manager (the binary
always has one).

### Protocol decoders

Protocol decoders describe how a raw TCP stream splits into frames and
fields; [`protocols.md`](protocols.md) has the schema. They are used by
[`?decode=1`](#decoded-frames). The whole list is read and replaced at once,
like the rewrite rules.

#### `GET /api/protocols`

```jsonc
{
  "protocols": [ /* Protocol, as in protocols.md, normalized: "enabled" explicit, endian and max_frame defaulted */ ],
  "version": 9,                        // opaque; changes on every change (PUT or file reload), random start per process
  "path": "/Users/me/protocols.json"   // the --protocols file; omitted when decoders live in memory only
}
```

#### `PUT /api/protocols`

Replaces every decoder. Body: `{"protocols": [...], "version": 9}`.
`version` is optional: when sent, the PUT fails with `409` if the decoders
changed since that version. Send `"protocols": []` to remove every decoder.

- `200` with the same shape as `GET`. The new decoders apply to every
  following `?decode=1`, earlier captures included.
- `400 {"error": "..."}` for invalid JSON, an unknown field, a missing
  `protocols`, or a decoder that fails validation (the message names the
  protocol and the field). Nothing changes.
- `409 {"error": "..."}` for a stale `version`. Nothing changes.
- `500 {"error": "..."}` if the protocols file could not be written. Nothing
  changes.

With `--protocols`, a successful PUT writes the file first (atomically).
`503` from both when the server runs without a decoder manager (the binary
always has one).

### HAR

[HAR 1.2](http://www.softwareishard.com/blog/har-12-spec/) is the format
browser devtools and most HTTP tools read and write. Both endpoints need the
token.

#### `GET /api/export.har`

Downloads the matching exchanges as one HAR file
(`Content-Disposition: attachment; filename="peeling-machine-<time>.har"`,
`X-Total-Count`: the number of matching exchanges, counted before the file is
written, so an eviction or a Clear during a long export can leave fewer
entries). It takes **the same search
parameters as [`GET /api/exchanges`](#get-apiexchanges)**: every filter
field, `before_id` / `after_id`, and `limit`, which here defaults to *all*
(with a limit, the newest that many). `bodies` is ignored: the file always
has bodies. A bad value is `400`.

```bash
curl -H "Authorization: Bearer $TOKEN" -o api.har \
  'http://127.0.0.1:9090/api/export.har?host=*.example.com&status_min=500'
```

- Entries are oldest first. The file is streamed: the server reads the
  matching ids first, then the exchanges a hundred at a time, so a large
  SQLite history never sits in memory at once.
- Response content is the **decoded** body, as the spec asks: `gzip`, `br`,
  `zstd` and `deflate` are undone (`content.compression` says how much was
  saved). UTF-8 text goes in `text`; anything else is base64 with
  `"encoding": "base64"`.
- Request bodies go in `postData.text`; binary ones as base64 with
  `"_encoding": "base64"` (HAR 1.2 has no encoding field there).
- Peeling Machine's own fields start with `_`, as the spec allows:

  | Field | Meaning |
  | --- | --- |
  | `postData._truncated`, `content._truncated` | only the first bytes of a longer body were captured (`--body-cap`); a `comment` says how many. `bodySize` is then the `Content-Length` if known, else `-1` |
  | `content._contentEncoded` | the body could not be decoded, so `text` is the body as sent, still encoded |
  | `response._error` | the upstream round trip failed (`status` 0), as in Chrome's HAR files |
  | `entry._peelingMachine` | `{id, state, replay_of, imported, rewrites, holds}` of the capture |

- A WebSocket is written the way Chrome's devtools write one: its request
  URL is `ws://` / `wss://`, `_resourceType` is `"websocket"`, and its
  messages are in `_webSocketMessages`: `{type: "send" | "receive", time:
  <Unix seconds>, opcode: 1 | 2 | 8 | 9 | 10, data}`, `data` being the text
  of a text frame and base64 otherwise, plus `_truncated` / `_size` when the
  capture cut it.
- `tcp` and `udp` exchanges have no HTTP to describe and are left out:
  `X-Skipped-Count` and the file's `log.comment` say how many matched.
- Not recorded by the proxy, so fixed: `httpVersion` is `HTTP/1.1`,
  `headersSize` is `-1`, and all of `time` is in `timings.wait`
  (`blocked` / `dns` / `connect` / `ssl` are `-1`). An exchange still in
  flight is exported as it is so far, with a `comment` saying so.
- If the store fails part-way, the connection is dropped rather than ending a
  file that looks complete.

#### `POST /api/import.har`

Body: a HAR file (any content type; at most **256 MiB** and **100 000
entries**, else `413`). Each entry becomes a new, finished exchange through
the store's insert path: it gets a **fresh id**, `imported: true`, reaches
live clients as an `exchange` event, and with `--store=sqlite` is saved like
a capture (so retention applies: entries older than `--store-max-age` go at
the next pass).

```json
{"imported": 12, "first_id": 431, "last_id": 442, "skipped": 1,
 "errors": [{"index": 3, "error": "skipped: url \"wss://…\" is not http or https"}]}
```

- Entries are inserted oldest first, so ids follow `startedDateTime`.
- An entry with `_webSocketMessages` and a `ws://` / `wss://` URL (as Chrome
  writes them, and the export above) becomes a `ws` exchange with those
  messages, capped by `--message-cap` / `--body-cap`.
- Skipped, and listed in `errors` (the first 20): URLs that are not
  `http(s)` (`data:`, `blob:`, a `ws:` entry without messages), entries without a host, invalid
  methods, bad dates (also years outside 1678–2262) or undecodable bodies. Not JSON, or no `log.entries` array: `400`, nothing
  imported.
- Kept: method, URL, headers (HTTP/2 pseudo-headers such as `:authority` and
  invalid header lines are left out), bodies (`postData.params` become a
  form body when there is no `text`), status, timing (`time` →
  `duration_ms`), `response._error` and the `_peelingMachine` fields. Bodies
  larger than `--body-cap` are cut to it and marked truncated.
- Content is decoded in a HAR, so a `Content-Encoding` response header is
  dropped when there is a body (unless `_contentEncoded` says it is still
  encoded).
- `replay_of` survives only when the original is in the same file; it is
  mapped to the original's new id.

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
| `exchange_updated` | response headers arrived (`state: "receiving"`), more of the response body was captured, or a breakpoint hold started (`state: "held"`) or ended | Exchange snapshot |
| `exchange` | the exchange finished (`state: "done"`) — same frame as without `live=1` | final Exchange |

- Every frame carries the full Exchange snapshot so far (not a delta); merge by `id`,
  keeping the snapshot with the higher `rev`. (Servers before breakpoints have
  no `rev`; there, keep whichever is further along: `pending` < `receiving` <
  `done`, then the longer `resp_body`.) A backfill from `/api/exchanges` can be
  older than a frame that already arrived, and a non-`done` frame must never
  replace a `done` one.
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

- `Content-Type: application/x-x509-ca-cert` (since B5; was
  `application/x-pem-file`). iOS Safari offers this type for install as a
  profile; Android installs the downloaded `.crt` from its settings. Both
  accept PEM, and so does `curl --cacert`.
- `Content-Disposition: attachment; filename="peeling-machine-ca.crt"`

### Phone pairing: `GET /pair`, `GET /setup`

Two server-rendered HTML pages (Go `html/template`, no scripts), so they work
when the GUI bundle is missing or broken. Neither shows the token, and neither
changes a setting: listen addresses and the token stay what the command line
set. Both answer `200` with:

- `Content-Type: text/html; charset=utf-8`
- `Cache-Control: no-store`
- `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`
- `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff`
- `Vary: Accept-Language`

<a id="page-language"></a>**Language.** Both pages (and the "Token
required" page) are in English, Simplified Chinese, Japanese, Korean or
Spanish (B6; catalogs in `internal/i18n/locales`, English authoritative),
or in a language from the instance's `--locales` folder
([`i18n.md`](i18n.md)):

- `?lang=<code>` (`en`, `zh-CN`, `ja`, `ko`, `es` or a code from the folder,
  as `GET /api/locales` lists them; case and region are matched, so `zh-cn`
  or `es-MX` work) picks one. A value that is not one of
  the available languages, or longer than 35 bytes, is ignored and never
  echoed.
- Otherwise the best match for `Accept-Language` (the first preference
  that matches well wins); Traditional Chinese (`zh-TW`, `zh-HK`,
  `zh-Hant`) gets Simplified Chinese unless the folder has a Traditional
  Chinese file. Otherwise English.
- `<html lang>` names the language. A switch at the bottom links every
  language with `?lang=`, keeping the page's other parameters (`ip`) except
  `token`. While `?lang=` chose the language, `/pair`'s address links keep
  it. The GUI's **Pair phone** link passes the GUI's language.

Commands, flags, paths and the `WARN:` lines stay as the CLI prints them.

**`GET /pair`** is for the computer running Peeling Machine and follows the
GUI rule: free from loopback (a navigation sets the session cookie), the
token or cookie from anywhere else (`/pair?token=…` swaps it like `/`).

- While the proxy or the API listens on loopback only, it names the port(s)
  still on loopback and shows the opt-in command
  (`--proxy-addr 0.0.0.0:<port> --api-addr 0.0.0.0:<port>`) and the `WARN:`
  lines it prints. There is no QR code then.
- Otherwise it lists the addresses a phone can use. An API bound to one
  address offers that one; a wildcard API offers the proxy's address when
  the proxy is bound to one, else each IPv4 address of this machine's
  interfaces that are up (no loopback or link-local, private ranges first),
  with the interface name. `?ip=<address>` picks one; an address not on the
  list falls back to the first. "No LAN address found" when there is none.
- For the picked address: a QR code (inline SVG) holding
  `http://<address>:<api-port>/setup`, the same URL as text, the proxy
  server and port to enter on the phone, the CA's SHA-256 fingerprint (as
  `openssl x509 -fingerprint -sha256` prints it), iOS / Android / desktop
  steps, `peeling-machine api url --api-addr <address>:<api-port>` for the
  GUI on the phone, and what the LAN opt-in exposes.

**`GET /setup`** is public: the phone opens it from the QR code before it has
any token. It shows the CA download (`/api/ca`) with the CA's SHA-256
fingerprint, iOS and Android steps, and the proxy to enter: the host the
request reached the API on when the proxy listens on every interface, else
the proxy's bound address (a note instead when the proxy is on loopback). It
reveals nothing a device that can reach the API port doesn't already get
from `/api/ca` and the open proxy port: no token, no traffic, no list of this
machine's addresses. The `Host` allowlist applies as everywhere.

### Languages

The languages the GUI can offer: the five built-in ones and any loaded
from the instance's `--locales` folder ([`i18n.md`](i18n.md)). Both
endpoints need the token like every `/api/*` route, answer
`Cache-Control: no-cache`, and are read-only: nothing in the API writes a
language file.

#### `GET /api/locales`

```jsonc
{
  "locales": [
    { "code": "en", "name": "English", "english_name": "English",
      "builtin": true, "user_provided": false, "completeness": 1 },
    { "code": "ja", "name": "日本語", "english_name": "Japanese",
      "builtin": true, "user_provided": true, "completeness": 0.972 },  // a built-in language with overrides from the folder
    { "code": "vi", "name": "Tiếng Việt", "english_name": "Vietnamese",
      "builtin": false, "user_provided": true, "completeness": 0.52 }   // a language added by the folder
  ]
}
```

- Order: English, the built-in languages (`zh-CN`, `ja`, `ko`, `es`), then
  the others by code.
- `builtin`: bundled with the binary and the GUI. `user_provided`: a file in
  the folder contributes, either a whole language (`builtin: false`) or
  overrides of a built-in one. The GUI fetches `GET /api/locales/{code}` for
  every language with `user_provided`.
- `completeness`: the share of English keys (`gui` and `pages` together)
  the language translates, `0`–`1`: a key counts only when, after
  validation, its value differs from the English one. Missing keys, dropped
  keys and values identical to English (a fresh `locales template` file, or
  strings that legitimately stay the same, such as "JSON") count as
  untranslated, so built-in languages are slightly below `1`; English is
  `1`. A built-in language with overrides is counted over the merged
  language. `peeling-machine locales list` and `check` show the same
  number, rounded down to a whole percent.
- `name` is the language's name in itself (the menu label), `english_name`
  its English name.

#### `GET /api/locales/{code}`

```jsonc
{
  "code": "vi",
  "gui": {
    "toolbar.clear": "Xóa",                                      // translated
    "toolbar.download-ca": "Download CA",                        // not translated: English
    "diff.fold.lines": { "other": "{n} dòng không đổi" }          // plural forms, CLDR categories
  }
}
```

- `gui` holds every key of the English `gui` section, merged key by key:
  the folder's file, then the built-in translation of that code, then
  English. Values are plain text with `{name}` placeholders (see
  [`i18n.md`](i18n.md#the-file)); render them as text.
- `{code}` must be exactly a `code` from `GET /api/locales` (`zh-CN`, not
  `zh-cn`); it is looked up among the loaded languages, never used as a
  path. Anything else is `404 {"error": "unknown language"}`.
- The pairing pages' `pages` section isn't served: those pages are rendered
  by the server.

### `GET /api/health`

Liveness probe. Returns `200 OK` with body `ok`. No token required.

## Not in this contract yet

Planned items in `docs/plan.md` are added here when they ship. HAR import /
export shipped in C2 (above); the MCP write tools (C2) use the endpoints
above and add none of their own.

The API itself stays on SSE for server-to-client events; there is no
WebSocket endpoint. (The proxy records the WebSocket traffic it forwards as
`ws` exchanges; that's unrelated to this API.) Upstream proxy chaining shipped in Phases 3b–3c
and is configured by CLI flags and `docs/proxies.md`, not through this API.
