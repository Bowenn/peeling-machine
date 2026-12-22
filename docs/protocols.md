# Protocol decoders

A raw TCP stream (a `tcp` exchange, see [api.md](api.md#stream-exchanges)) is
recorded as the chunks it arrived in: one message per read, cut wherever the
network cut it. A **protocol decoder** describes how such a stream splits
into frames and which fields a frame holds, so a custom binary or line-based
protocol shows up as readable messages in the GUI, the API and the MCP tools.

Decoders live in a JSON file given with `--protocols`:

```bash
peeling-machine --protocols ~/.peeling-machine/protocols.json
```

The file is reloaded when it changes (polled every 2 s). A broken edit keeps
the previous decoders and is warned about once; a missing file means no
decoders and is warned about once if it disappears later. `PUT /api/protocols`
replaces the decoders and writes the file (atomically), creating it on the
first save. Without `--protocols`, decoders live in memory only (set them with
`PUT /api/protocols`).

## How decoding works

Decoding is **read-only and runs on read**. The proxy records a tcp stream as
before; when a client asks for an exchange with `?decode=1`, the API runs the
matching decoder over the captured messages and adds the frames to the answer.
So:

- the forwarded bytes are never touched, and the proxy never waits on a
  decoder;
- an edited protocols file applies to streams captured before the edit (open
  the exchange again);
- what can be decoded is what was captured: the first `--body-cap` bytes and
  `--message-cap` messages of a stream (1 MiB and 10 000 by default).

Each direction (client → server, server → client) is decoded on its own. Its
captured chunks are joined back into one byte stream, so a frame split over
many reads, or many frames in one read, decode the same. Frames from both
directions are then listed in the order they were completed.

What happens at the edges:

| Situation | Shown as |
| --- | --- |
| A frame whose fields all decode | the frame with its fields |
| A field fails (runs past the frame, bad UTF-8, invalid JSON) | the frame's raw bytes with `error`, plus the fields read before it; the next frame decodes normally |
| A framing error (a length below the header or over `max_frame`, no delimiter within `max_frame`) | the rest of that direction as one raw frame with `error`; decoding of that direction stops, since the frame boundaries after it are unknown |
| Bytes after the last whole frame | one raw frame marked `incomplete`, with why: the stream is still open, it ended inside the frame, or the capture caps cut it |

At most 10 000 frames are decoded per exchange (`frames_truncated` past that).

## Schema

```jsonc
{
  "protocols": [
    {
      "name": "kv",                 // required, unique: shown as "decoded as kv"
      "enabled": true,              // default true
      "match": {
        "host": "kv.internal:7000", // required glob on the stream's destination
        "from": "client"            // optional: "client" or "server" (default: both directions)
      },
      "framing": { "type": "length-prefixed", "size": 2 },
      "endian": "big",              // default byte order: "big" (default) or "little"
      "max_frame": 1048576,         // bytes; default 16 MiB, at most 64 MiB
      "fields": [ /* Field, in order */ ]
    }
  ]
}
```

Parsing is strict: an unknown key, a key that does not belong to the framing
type, an unknown type, an impossible offset or size, or a duplicate name is an
error that names the entry, e.g. `protocol 2 ("kv"): field 3 ("key"): size_field
"n" is not an earlier field`. One bad entry rejects the whole file (or PUT).

### `match`

`host` follows the same rules as the TLS passthrough list: a Go `path.Match`
glob, case-insensitive, where `*` also spans dots. A glob without a port
matches any port (`*.example.com`, `10.0.0.5`); one with a port only that port
(`kv.internal:7000`, `*:7000`). `"*"` matches every stream.

For each direction the **first enabled** protocol whose `match` fits decodes
it. With `from`, a request / response protocol whose two directions look
different takes two entries for the same host.

### `framing`

| `type` | Keys | A frame is |
| --- | --- | --- |
| `fixed` | `length` (≥ 1, ≤ `max_frame`) | the next `length` bytes |
| `length-prefixed` | `offset` (default 0), `size` (1, 2, 4 or 8), `endian` (default: the protocol's), `includes_header` (default false), `adjust` (default 0) | a header with an unsigned length field of `size` bytes at `offset`, then the rest |
| `delimiter` | `delimiter` (text) or `delimiter_hex` (bytes as hex), exactly one, at most 64 bytes | the bytes up to the delimiter (the delimiter is not part of the frame) |

For `length-prefixed`, the **header** is the bytes from the start of the frame
to the end of the length field (`offset + size`). The frame is

- `header + length + adjust` bytes when `includes_header` is false (the length
  counts what follows the length field), or
- `length + adjust` bytes when it is true (the length counts the whole frame).

`adjust` (±1 MiB) covers lengths that leave something out (a trailer, a
checksum) or count something extra. A frame shorter than its header or longer
than `max_frame` is a framing error.

### `Field`

```jsonc
{ "name": "key", "type": "string", "offset": 8, "size": 6, "size_field": "klen", "endian": "little" }
```

| Key | |
| --- | --- |
| `name` | required, unique within the protocol |
| `type` | `uint8`, `uint16`, `uint32`, `uint64`, `bytes`, `string`, `json` |
| `offset` | where the field starts in the frame; omitted: right after the previous field (0 for the first) |
| `size` | `bytes` / `string` / `json` only: the field's length |
| `size_field` | `bytes` / `string` / `json` only: an earlier `uint` field whose value is the length |
| `endian` | `uint16` / `32` / `64` only: overrides the protocol's byte order |

A `uint` field's size is its width. A `bytes` / `string` / `json` field with
neither `size` nor `size_field` runs to the end of the frame; a field placed
right after it (no `offset`) is refused, since it would start at the end.
Fields may overlap when given explicit offsets (reading one byte two ways, say).
For a `fixed` frame every field must fit in `length`; every static offset must
fit in `max_frame`.

Values, as the API returns them:

| Type | `value` |
| --- | --- |
| `uint8` / `uint16` / `uint32` | a JSON number |
| `uint64` | a decimal string (it may not fit a JavaScript number) |
| `bytes` | base64, like bodies |
| `string` | text; trailing NUL bytes are dropped (fixed-width C strings); not valid UTF-8 is a field error |
| `json` | the JSON value itself; not valid JSON is a field error |

A protocol with no fields only frames the stream: each frame is shown as its
bytes.

## Example: a length-prefixed binary protocol

A key-value protocol on port 7000. Each request is a 2-byte big-endian length
(counting what follows), an opcode, a 4-byte request id, a 1-byte key length,
the key, and a JSON value to the end of the frame. The server answers with one
JSON object per line.

```
00 1a | 01 | 00 00 00 01 | 06 | 75 73 65 72 3a 37 | 7b 22 6e 61 6d 65 22 3a 22 41 64 61 22 7d
len=26  op   id=1          klen  "user:7"            {"name":"Ada"}
```

```json
{
  "protocols": [
    {
      "name": "kv-req",
      "match": { "host": "*:7000", "from": "client" },
      "framing": { "type": "length-prefixed", "size": 2 },
      "fields": [
        { "name": "len",   "type": "uint16" },
        { "name": "op",    "type": "uint8" },
        { "name": "id",    "type": "uint32" },
        { "name": "klen",  "type": "uint8" },
        { "name": "key",   "type": "string", "size_field": "klen" },
        { "name": "value", "type": "json" }
      ]
    },
    {
      "name": "kv-resp",
      "match": { "host": "*:7000", "from": "server" },
      "framing": { "type": "delimiter", "delimiter": "\n" },
      "fields": [ { "name": "reply", "type": "json" } ]
    }
  ]
}
```

Point the client at the proxy's SOCKS5 side (or an HTTP `CONNECT` tunnel),
open the tcp exchange, and the detail pane lists **Frames** (switch to
**Chunks** for the raw reads): `len=26 op=1 id=1 klen=6 key="user:7"
value={"name":"Ada"}`, then `reply={"id":1,"ok":true}`.

Variations of the same header:

- the length counts the whole frame: `"includes_header": true`;
- a 1-byte type before the length: `"offset": 1`, and a first field
  `{ "name": "type", "type": "uint8" }`;
- a 4-byte CRC after the payload that the length leaves out: `"adjust": 4`.
  To read the CRC as a field too, the payload before it needs a known size
  (`size` or `size_field`), since offsets from the end of a frame are not
  supported;
- little-endian throughout: `"endian": "little"` on the protocol.

## Example: newline-delimited JSON

A chat service on any port of `chat.internal` that sends one JSON message per
line, both ways:

```json
{
  "protocols": [
    {
      "name": "chat",
      "match": { "host": "chat.internal" },
      "framing": { "type": "delimiter", "delimiter": "\n" },
      "fields": [ { "name": "msg", "type": "json" } ]
    }
  ]
}
```

`\r\n` line endings: `"delimiter": "\r\n"`. A NUL-terminated protocol:
`"delimiter_hex": "00"`.

## Example: fixed-size records

A telemetry feed of 16-byte little-endian records:

```json
{
  "protocols": [
    {
      "name": "telemetry",
      "match": { "host": "10.0.0.9:9000", "from": "server" },
      "endian": "little",
      "framing": { "type": "fixed", "length": 16 },
      "fields": [
        { "name": "sensor", "type": "uint16" },
        { "name": "flags",  "type": "uint16" },
        { "name": "time",   "type": "uint64" },
        { "name": "value",  "type": "uint32" }
      ]
    }
  ]
}
```

## API

- `GET /api/exchanges/{id}?decode=1` adds `decoded` to a tcp exchange that a
  decoder matches: which protocol decoded each direction, and the frames with
  their fields ([api.md](api.md#decoded-frames)).
- `GET` / `PUT /api/protocols` read and replace the decoders, with a `version`
  check like the rewrite rules ([api.md](api.md#protocol-decoders)).
- The MCP tool `get_exchange` shows a decoded stream as frames and fields
  ([mcp.md](mcp.md)).

## Limits and what is not covered

- Only `tcp` exchanges are decoded. WebSocket and UDP messages are already
  framed (one message, one datagram); the same field descriptions would apply
  to each message as one frame, so the design extends to them without a
  framing step, but that is not built yet.
- TLS passthrough streams carry no captured bytes, so there is nothing to
  decode. Intercepted TLS is HTTP and decoded as such.
- No variable layouts (a type byte choosing between field lists), no signed or
  floating-point types, no bit fields, no offsets from the end of the frame.
- Decoded messages can be read, not edited or resent.
