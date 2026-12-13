# Peeling Machine — GUI API Contract (Phase 1)

The Go backend exposes this contract to the React GUI. It is stable for the GUI phase;
changes require updating this file + a capture-store schema bump.

## Transport

- Base URL: `http://localhost:9090` (configurable via `--api-addr`).
- Content type: `application/json; charset=utf-8` unless noted.
- CORS: any `http(s)://localhost:*` / `127.0.0.1:*` origin is accepted.

## Data model

### `Exchange`

```jsonc
{
  "id": 42,                         // monotonically increasing, unique per process
  "started_at": "2026-04-22T18:03:12Z",
  "duration_ms": 184,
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
  "replay_of": 17                   // only on replays: id of the exchange this one resends
}
```

- Headers are ordered `[name, value]` pairs; duplicates preserved.
- Bodies are byte-capped (default 1 MiB). `*_truncated=true` when the cap was hit.
- `error` is present when the upstream round trip failed; `status` will be 0 in that case.
- `replay_of` is present only on exchanges created by the replay endpoints
  below. It points at the source exchange, which may since have been evicted
  from the ring. Omitted (not `0`) on ordinary captures.

## Endpoints

### `GET /api/exchanges?limit=100`

Newest-first listing of captured exchanges. `limit` default 100.

```jsonc
{ "exchanges": [ /* Exchange, newest first */ ] }
```

### `GET /api/exchanges/{id}`

Full detail for one exchange. `404` if evicted from the ring.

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
  · `415` missing JSON content type · `503` replay not configured on this server.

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
  above), `400` for invalid JSON / URL / method / header name or value, `415`
  missing JSON content type, `503` when replay is not configured.

Behavior shared by both replay endpoints:

- Both require `Content-Type: application/json` (`415` otherwise), even the
  body-less `/api/exchanges/{id}/replay`. A cross-site page can send a
  text/plain or form POST without a CORS preflight; a JSON content type forces
  the preflight. With curl: `-H 'Content-Type: application/json'`.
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

Reconnect strategy: client decides. Events produced before the client
connected are **not** replayed; use `/api/exchanges` to backfill.

### `GET /api/ca`

Downloads the root CA PEM so the user can install it into their OS/browser
trust store.

Headers:

- `Content-Type: application/x-pem-file`
- `Content-Disposition: attachment; filename="peeling-machine-ca.crt"`

### `GET /api/health`

Liveness probe. Returns `200 OK` with body `ok`.

## Out of scope (future phases)

- WebSocket (SSE is sufficient for unidirectional event fan-out).
- Persistence / replay of historical events past the ring buffer.
- Breakpoints (holding a live request for editing before it is forwarded).
- Upstream proxy chaining — planned via a swap of `internal/transport.RoundTripper`.
