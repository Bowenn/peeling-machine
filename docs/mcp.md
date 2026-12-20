# MCP server

`peeling-machine mcp` is a [Model Context Protocol](https://modelcontextprotocol.io)
server on stdio. It lets an AI agent (Claude Code, Claude Desktop, VS Code,
Cursor, or any other MCP client) search and read the traffic a running
Peeling Machine has captured, and, only when you allow it, act on that
traffic: replay requests, set breakpoints, release held requests and change
rewrite rules.

- It is a client of the HTTP API in [`api.md`](api.md). It does **not** start
  a proxy: run `peeling-machine` as usual, and the MCP client starts
  `peeling-machine mcp` next to it.
- It is **read-only by default**. Its tools list, read and summarize captures,
  wait for new ones and show breakpoints, held requests and rewrite rules;
  they cannot send or change anything. The
  [write tools](#write-tools---mcp-allow-write) are listed only when the
  server runs with `--mcp-allow-write`; read [Security](#security) first.
- It authenticates with the API token, the same one `peeling-machine api token`
  prints.

## Setup

Install the binary somewhere on your `PATH` (MCP clients start it on their own,
so `go run` is too slow and depends on the working directory):

```bash
go build -o ~/.local/bin/peeling-machine ./cmd/peeling-machine
```

Start Peeling Machine (once, in its own terminal), and send some traffic
through it:

```bash
peeling-machine
curl -x http://127.0.0.1:8080 http://example.com/
```

### Claude Code

```bash
claude mcp add peeling-machine -- peeling-machine mcp
```

That registers it for the current project only. Add `--scope user` to have it
in every project. Everything after `--` is the command line, so flags go there:

```bash
claude mcp add --scope user peeling-machine -- \
  peeling-machine mcp --api-url http://127.0.0.1:9091 --ca-dir ~/.peeling-machine-2
```

To let the agent act on traffic too (replay, breakpoints, rewrite rules):

```bash
claude mcp add peeling-machine -- peeling-machine mcp --mcp-allow-write
```

Check it with `claude mcp get peeling-machine`, or `/mcp` inside a session.
Then ask things like *"what failed in the last five minutes?"* or *"show me the
response of the last POST to /api/login"*.

### Other MCP clients

Clients that take a JSON config (Claude Desktop's
`claude_desktop_config.json`, Cursor's `.cursor/mcp.json`, a project
`.mcp.json`, …) use the usual stdio entry:

```json
{
  "mcpServers": {
    "peeling-machine": {
      "command": "peeling-machine",
      "args": ["mcp"]
    }
  }
}
```

VS Code (`.vscode/mcp.json`) names the top-level key `servers` and wants a
`type`:

```json
{
  "servers": {
    "peeling-machine": {
      "type": "stdio",
      "command": "peeling-machine",
      "args": ["mcp"]
    }
  }
}
```

GUI apps often don't inherit your shell's `PATH`; use the absolute path of the
binary as `command` if the client can't find it.

## Flags and environment

| Flag | Env | Default | Purpose |
| --- | --- | --- | --- |
| `--api-url` | `PEELING_MACHINE_API_URL` | `http://127.0.0.1:9090` | the running instance's API (`--api-addr` there); a bare `host:port` works too. The MCP server talks to it directly, ignoring `HTTP_PROXY` / `HTTPS_PROXY` |
| `--ca-dir` | `PEELING_MACHINE_CA_DIR` | `~/.peeling-machine` | where to read `api-token`: the `--ca-dir` the running instance uses |
| | `PEELING_MACHINE_API_TOKEN` | *(none)* | the token itself, instead of reading the file |
| `--mcp-allow-write` | | off | also list the [write tools](#write-tools---mcp-allow-write): the agent can send requests and change breakpoints, held requests and rewrite rules. Logs a warning on start |
| `--mcp-show-secrets` | | off | show sensitive header values instead of redacting them (see [Security](#security)) |
| `--mcp-redact-header` | | *(none)* | another header to redact; repeat it or comma-separate names |

The flag wins over its environment variable. `PEELING_MACHINE_API_TOKEN`, when
set, wins over the token file, also over the file of an explicit `--ca-dir`
(unset it when pointing at a second instance). The token file is read on every
request, so rotating the token (delete the file, restart Peeling Machine) needs
no restart of the MCP server.

If Peeling Machine isn't running when the client starts the MCP server, the
server starts anyway and logs a warning on stderr; each tool call then returns
an error that says what is wrong:

| Situation | Tool error |
| --- | --- |
| Nothing at `--api-url` | `cannot reach Peeling Machine at … is it running …` |
| Token doesn't match the instance | `… rejected the API token (401). The token must come from the --ca-dir the running instance uses …` |
| No token file | `no API token at …/api-token: start Peeling Machine once …` |
| Id evicted or never captured | `exchange N: exchange not found …` |

Stdout carries the protocol; all logs go to stderr.

## Tools

Without `--mcp-allow-write` every tool is marked read-only. They search what
the running instance keeps: its in-memory ring (the most recent
`--buffer-size` exchanges, 1000 by default) or, when it runs with
`--store=sqlite`, its whole saved history.

### Filters

`list_exchanges`, `get_stats` and `wait_for_exchange` take the same optional
filters. Every filter that is set must match.

| Argument | Type | Matches |
| --- | --- | --- |
| `kind` | string | exchange kind, comma-separated, any matches: `http`, `ws` (WebSocket, with its frames), `tcp` (raw TCP stream or TLS passthrough), `udp` (datagrams) — see [`api.md`](api.md#stream-exchanges) |
| `host` | string | host glob, case-insensitive, against the hostname without port: `api.example.com`, `*.example.com` (subdomains only), `*example.com` (the domain and its subdomains). With a port (`localhost:3000`) it matches `host:port`. Comma-separate several globs to match any of them. Same glob rules as [`proxies.md`](proxies.md) |
| `method` | string | method, case-insensitive; comma-separated list allowed (`POST,PUT`) |
| `status` | string or integer | status codes, comma-separated, any matches: exact codes, classes and inclusive ranges (`"404,5xx,400-403"`). A plain number (`404`) still works |
| `status_min`, `status_max` | integer | status range, inclusive (`400`–`499` for all 4xx), ANDed with `status`. An exchange with no status (in flight, or failed) never matches a status filter |
| `path_contains` | string | case-insensitive substring of the path and query string |
| `content_type` | string | case-insensitive substring of the response `Content-Type` |
| `state` | string | lifecycle state, comma-separated, any matches: `pending`, `receiving`, `held`, `done`, or `live` (not `done` yet) |
| `has_body` | boolean | only exchanges with a non-empty captured response body |
| `errored_only` | boolean | only exchanges whose upstream round trip failed (`error` set, status 0) |
| `since`, `until` | string | RFC 3339 times; started at or after `since`, before `until` |
| `last_seconds` | integer | started within the last N seconds (at most 100 years) |
| `query` | string | a filter in the GUI's query syntax, ANDed with the rest: `kind:ws host:*.api.dev method:POST status:4xx,5xx path:/users type:json state:live is:error has:body last:5m` plus bare words (substring of host, path or status). A search typed in the GUI's filter bar can be passed verbatim. A term that doesn't parse is a tool error. A `last:` inside `query` is evaluated on the instance's clock |

These are the API's search parameters ([`api.md`](api.md#get-apiexchanges))
and the GUI's filter fields: one model (`capture.Filter`) for all three. The
search runs on the instance (`GET /api/exchanges` with the filter as query
parameters), so only the page crosses the wire; `last_seconds` is turned into
`since` on the MCP server's clock first. Against an instance from before
server-side search (no `total` in its answer), the MCP server fetches the
list and filters it itself.

### `list_exchanges`

Newest-first summaries of matching exchanges.

| Argument | Default | |
| --- | --- | --- |
| *filters* | | see above |
| `limit` | 50 | at most 1000 |
| `before_id` | | only ids below this; pass the smallest id of the last page to get the next one |

Returns `total` (all matches), `returned`, and `exchanges`: `id`, `kind`,
`started_at`, `method`, `url`, `status`, `state` (`pending` / `receiving` / `held` /
`done`), `duration_ms`, `content_type`, `req_bytes` / `resp_bytes` (captured
sizes; the list is fetched without bodies, `bodies=0`, which reports them), `req_truncated` / `resp_truncated`, `error`, `replay_of`, and for streams
`messages` (both ways, captured or not), `stream_bytes` and `passthrough`.

### `get_exchange`

One exchange as readable text: request line, status, timing, error, the current breakpoint hold (if any), the
rewrite rules that changed it (if any: a mocked response says so here), request
and response headers (sorted by name), and bodies.

| Argument | Default | |
| --- | --- | --- |
| `id` | *(required)* | from `list_exchanges` |
| `body` | `both` | `both`, `request`, `response`, or `none` (headers only) |
| `max_body_bytes` | 16384 | cap on each shown body, at most 1048576 |

Bodies are fetched with `?decode=1`, so `gzip`, `deflate`, `br` and `zstd` are
undone. UTF-8 bodies are shown as text, JSON pretty-printed; binary bodies as a
hex dump of the first 256 bytes. A body longer than `max_body_bytes` is cut,
with a note giving the shown and full size. A separate note says when
Peeling Machine's own capture was cut by `--body-cap` (the real body was
longer than what was stored), and when decoding failed or stopped early.

A WebSocket (`kind: ws`) adds a **Messages** section after its handshake's
headers; a TCP stream or UDP flow is only its destination, counts and
messages (no HTTP sections). Each message is listed as `#n +time sender
type, size` and its payload rendered like a body (text, pretty JSON, or a hex
dump). `body` picks the messages too: `request` shows the client's,
`response` the server's, `none` only the counts. At most 200 messages are
listed, and their payloads together stay within `max_body_bytes`; a note
says how many more there are. A TLS passthrough shows the SNI and byte
counts only. Headers of a WebSocket handshake are redacted like any other;
message payloads, like bodies, are not.

A TCP stream that one of the instance's protocol decoders matches
([`protocols.md`](protocols.md), `--protocols`) adds a **Decoded frames**
section before the messages: which protocol decoded each direction, then
`Frame n +time sender, size at offset (message #m)` with one line per field
(`name (type) = value`: numbers as is, `uint64` exact, strings quoted, JSON
compact, bytes as hex). A frame that failed to decode, or that the stream or
the capture cut short, shows the error and its raw bytes. `body` and
`max_body_bytes` apply to frames as to messages; the raw messages of a
decoded direction are then left out (the frames show their bytes).

### `get_stats`

A summary of what is captured, or of the exchanges matching the filters
(the newest 20 000 at most; `matched` gives the full count when more matched):
`total`, `in_flight`, `held` (paused at a breakpoint), `errors`, `replays`, `by_status_class` (`1xx`–`5xx` and
`no_response`), `by_method`, `by_kind` (`http` / `ws` / `tcp` / `udp`), `avg_duration_ms` / `max_duration_ms` /
`slowest_id` over finished exchanges, `oldest` / `newest` start times, and
`hosts` (busiest first, each with `count`, `errors`, `status_4xx`,
`status_5xx`). `top_hosts` (default 20, at most 200) limits the host list;
`other_hosts` counts the rest.

### `wait_for_exchange`

Blocks until a matching exchange is captured and returns its summary (call
`get_exchange` for the rest). Use it to catch a request the user is about to
trigger.

| Argument | Default | |
| --- | --- | --- |
| *filters* | | see above |
| `event` | `finished` | `finished`: the response is complete. `started`: as soon as an in-flight exchange matches (for long streams). Status and content-type filters can only match once the response headers are in |
| `after_id` | | only ids above this. A match already captured is returned at once, so nothing is lost between a `list_exchanges` call and this one. Without it, only exchanges seen after the call count |
| `timeout_seconds` | 30 | at most 300 |

Returns `matched` and `exchange`, or `matched: false` with a `message` on
timeout (not an error). It follows `GET /api/stream?live=1`.

### `list_breakpoints`, `list_held`, `get_rewrite_rules`

Read-only, always listed. They show what shapes the traffic, so an agent can
tell why a request is stuck or answered by a mock:

- `list_breakpoints`: the breakpoint rules and the default hold timeout.
- `list_held`: exchanges paused at a breakpoint right now, oldest first:
  hold id, exchange id (for `get_exchange`), the rule that made it, phase,
  method, URL, status, the headers as they will be forwarded (redacted), body
  size and whether the body is complete, truncated or not allowed for the
  status, when it was held and when it expires.
- `get_rewrite_rules`: the rewrite rules (see [`rewrites.md`](rewrites.md))
  and their `version`. Values of redacted headers in `set-header` actions
  and header matches are masked.

### Write tools (`--mcp-allow-write`)

Listed only with `--mcp-allow-write`; without it they do not exist for the
agent. They call the same API endpoints as the GUI
([`api.md`](api.md)), so everything they do shows up there at once.

| Tool | Arguments | What it does |
| --- | --- | --- |
| `replay_exchange` | `id`, `allow_truncated` | send a captured request again, unchanged (except redacted headers a redirecting rewrite rule would carry elsewhere, see below); shows the new exchange's response |
| `resend_exchange` | `id`, `method`, `url`, `set_headers`, `remove_headers`, `body` / `body_base64`, `allow_truncated` | edit and resend: only what you give changes. Both tools refuse `tcp` / `udp` exchanges |
| `create_breakpoint` | `phase`, `host`, `path`, `method`, `timeout_ms`, `name`, `enabled` | add a breakpoint rule |
| `update_breakpoint` | `id` + any rule field | change only the given fields |
| `delete_breakpoint` | `id` | remove a rule (its holds stay held) |
| `release_held` | `id`, `method`, `url`, `status`, `set_headers`, `remove_headers`, `body` / `body_base64` | release one hold, optionally edited; returns after the hand-off (≤ 10 s) |
| `abort_held` | `id` | drop the client's connection |
| `release_held_in_order` | `order` | release holds one after the other, each handed on before the next: the order is real at the wire |
| `put_rewrite_rules` | `rules`, `version` | replace the whole rule list; fails if the rules changed since `version` |

Write results are redacted like reads: a replay shows its response as
`get_exchange` would, and `put_rewrite_rules` masks the same headers as
`get_rewrite_rules` (`release_held` returns no headers).

**Edits keep secrets the agent never saw.** Header edits are merged on the
MCP server against the real captured or held headers, so a header the agent
leaves alone keeps its real value even though the agent only saw
`Bearer [redacted]`. Sending a mask back as a value is refused rather than
sent literally. Two limits keep this from becoming a way to read secrets:

- When `url` moves a resend or a held request to **another origin** (scheme,
  host or port), the redacted headers are left out unless the agent sets
  them itself; the result says which (`dropped_headers` for `release_held`).
  A `Host` in `set_headers` that names another host counts the same: the
  request still goes to the URL's address, but another site there would
  answer it. With a `url` on another origin, the captured or held `Host`
  header is left out too (unless the agent sets `Host`), so it can't keep
  the old site.
- A **rewrite rule** can move a request just as well, so before
  `replay_exchange` and `resend_exchange` send anything the MCP server reads
  the rules (`GET /api/rewrites`). If an enabled rule may match the request
  and may send it to another origin or Host (`rewrite-url` other than a fixed
  `url` on the same origin, a request-phase `Host` set to another value, or a
  type this side does not know), the redacted headers are left out the same
  way and the result names the rule. The check leans to leaving them out:
  only a rule's method and host are compared, not its path or header match.
  Neither tool sends while this MCP server's `put_rewrite_rules` is running,
  so the agent cannot change a rule between the check and the send. The GUI,
  another MCP server or an edit of the `--rewrites` file still can: the check
  only covers this server's own calls. (`replay_exchange` therefore sends
  through `POST /api/replay` when redaction is on.)
- `put_rewrite_rules` puts a masked value back only for an existing rule
  (same id, header name, phase and mask) whose match is unchanged, and only when no
  rule's `rewrite-url` or `Host` actions changed. Otherwise the agent must
  give the real value.

**No clear tool.** There is deliberately no tool to clear the captures:
`DELETE /api/exchanges` is irreversible, with `--store=sqlite` it erases the
saved history of every run, and an agent gains nothing from it (it can scope
its own work with `after_id`). Clear from the GUI or the API yourself.

## Security

**An agent with this server sees decrypted traffic.** Everything the proxy
captured (URLs, headers, request and response bodies from every app routed
through it) can end up in the agent's context and, from there, with the
model provider. With `--store=sqlite` that includes everything still in the
database from earlier runs. Route only traffic you are willing to share, and
clear the captures (`DELETE /api/exchanges`, or the GUI's clear button) before connecting
an agent if it holds something sensitive.

**Header redaction is on by default.** These request and response headers are
masked before the agent sees them:

`Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key`,
`X-Auth-Token`, plus every `--mcp-redact-header`.

The masking keeps what helps debugging and hides the secret:
`Authorization: Bearer [redacted]` (the scheme stays),
`Cookie: sid=[redacted]; theme=[redacted]` (cookie names stay),
`Set-Cookie: sid=[redacted]; Path=/; HttpOnly` (attributes stay).
`--mcp-show-secrets` turns all of this off and logs a warning; use it only when
the agent really needs a token's value.

**Redaction does not cover** bodies (a login form or a JSON response can
contain passwords and tokens), URLs and query strings (`?access_token=…`), or
headers not on the list. Add custom auth headers with `--mcp-redact-header`.

**Captured content is untrusted input.** Response bodies come from arbitrary
servers and can contain text written to steer an agent ("ignore previous
instructions…"). Without `--mcp-allow-write` the tools are read-only, so such text can't make
this server do anything; with it, a page the agent reads could try to talk
it into replaying a request or changing a rule. An agent should treat what it
reads here as data.

**`--mcp-allow-write` lets an agent send requests and change your traffic.**
With it, an agent can:

- send requests through the proxy, replayed or edited, with your captured
  cookies and tokens (to the original origin), to anything the proxy can
  reach;
- pause your apps' requests at breakpoints (they wait until released or
  timed out), release them edited or in another order, or abort them;
- rewrite, redirect, delay, throttle or mock any traffic through rewrite
  rules, which with `--rewrites` are also saved to the rules file.

Redaction keeps secrets out of the agent's context; it is **not** a boundary
against an agent with write access. A rewrite rule that redirects a host
sends your apps' own requests, with their real cookies, wherever it points.
Enable it only for an agent and session you would trust with that traffic,
watch what it changes (breakpoints, held requests and rules all show in the
GUI), and remove what it added when you are done. Requests it sends go
through the same guarded upstream as the GUI's replays, so they cannot reach
Peeling Machine's own API or proxy port.

**Access.** The MCP server reads the token file, so it can only be used by
someone who can already read `~/.peeling-machine/api-token`. It talks to the
API over loopback by default and holds no state of its own.
