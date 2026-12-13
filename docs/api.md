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
  "state": "done",                  // "pending" | "receiving" | "done" — see Live exchanges
  "resp_timing": [[13, 4], [27, 1009]] // stream bodies only, see below
}
```

- Headers are ordered `[name, value]` pairs; duplicates preserved.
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

### Live exchanges

An exchange is listed (and sent to live subscribers) from the moment its
request has been captured and forwarded, not only once it finishes. List and
detail endpoints may therefore return exchanges whose `state` is `pending` or
`receiving`; re-fetch, or follow `/api/stream?live=1`, to see them change.

## Endpoints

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
  and never let a non-`done` frame replace a `done` one.
- Body updates are throttled per exchange to one every 250 ms, with a trailing
  update so the last bytes before a pause are delivered. The header update is
  sent immediately. Updates stop once the captured body reaches the body cap.
- Frames for one exchange are sent in order, but delivery is best-effort: a
  subscriber that falls behind has frames dropped rather than slowing the
  proxy, so a client may see `exchange_updated` without a prior
  `exchange_started`, or miss a frame altogether.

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
- Request editing / breakpoints / replay.
- Upstream proxy chaining — planned via a swap of `internal/transport.RoundTripper`.
