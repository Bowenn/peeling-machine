# Rewrite rules and throttling

Rewrite rules change traffic as it passes through Peeling Machine: add or
remove headers, send a request somewhere else, add latency, limit bandwidth,
or answer a request locally without contacting the server. They apply to
plain HTTP, to every request inside an intercepted HTTPS tunnel, and to
replays.

Rules live in a JSON file given by `--rewrites=<path>`, or in memory when the
flag is not set. You can edit them in three ways:

- In the GUI: click **⇄ Rules** in the toolbar.
- Through the API: `GET` / `PUT /api/rewrites` (see [`api.md`](api.md#rewrite-rules)).
- By editing the file. It is reloaded within about 2 seconds, with no restart.

When a file is configured, the GUI and the API write their changes back to it,
so the file always holds the active rules. A file that doesn't exist yet
means "no rules"; the first save creates it (mode `0600`, and its directory
if needed). Without
`--rewrites`, rules are kept in memory and are lost on restart.

A broken edit (invalid JSON, an unknown field, a bad rule) is rejected as a
whole. The previous rules stay in effect, and one warning is logged per broken
version. If the file disappears, the rules stay in effect and one warning is
logged. A broken file at startup is an error.

## Schema

```jsonc
{
  "rules": [
    {
      "id": "api-down",              // optional; assigned as "rule-<n>" when missing
      "name": "Maintenance mode",    // optional, shown in the GUI and in exchange records
      "enabled": true,               // optional, default true
      "match": {                     // empty fields match anything; all set fields must match
        "method": "GET",
        "host": "*.example.com",
        "path": "/api/*",
        "headers": [{ "name": "Accept", "value": "*json*" }]
      },
      "actions": [                   // at least one, applied in order
        { "type": "return-status", "status": 503 },
        { "type": "mock-body", "body": "{\"error\":\"maintenance\"}", "content_type": "application/json" }
      ]
    },
    {
      "name": "Slow 3G everywhere",
      "match": {},
      "actions": [
        { "type": "delay", "ms": 400 },
        { "type": "bandwidth", "kbps": 400 },
        { "type": "bandwidth", "phase": "request", "kbps": 400 }
      ]
    }
  ]
}
```

Unknown fields are an error everywhere, including fields that don't belong to
an action's type (for example `status` on a `delay`). The check looks at
values, so a foreign field set to its zero value (`"status": 0`, `"body": ""`)
is accepted and ignored.

### Match

| Field | Matches |
|---|---|
| `method` | the method, exactly, case-insensitive |
| `host` | a glob on the hostname (no port), case-insensitive. `*` matches any run of characters except `/`, so `*.example.com` matches `api.example.com` but not `example.com`. |
| `path` | a glob on the URL path (no query). `*` also crosses `/`, so `/api/*` matches `/api/users/7`. |
| `headers` | a list; every entry must match a request header. `name` is the header name (any case). `value`, when set, is a case-insensitive glob (`*` crosses `/`) that one of the header's values must match; without `value` the header only has to be present. `Host` matches the request's Host header. |

Globs also support `?` (one character) and `[...]` classes, as in Go's
`path.Match`.

Rules are matched **once per exchange, against the request as the client sent
it**, after the proxy has removed hop-by-hop headers: a header match on
`Connection`, `Keep-Alive`, `Proxy-Authorization`, `TE` or `Upgrade` (on a
request that is not an upgrade) never matches. A `rewrite-url` or `set-header` in one rule does not change what later
rules match, and an edit made at a breakpoint does not change which rules
apply.

### Actions

| `type` | Fields | Phase | Does |
|---|---|---|---|
| `set-header` | `name`, `value` | `request` (default) or `response` | Sets the header, replacing any values it had. `Host` on the request sets the Host header the server sees (virtual-host override) without changing where the request goes. |
| `remove-header` | `name` | `request` (default) or `response` | Removes the header. The request's `Host` can't be removed. |
| `rewrite-url` | `url`, or `from` + `to` | `request` only | Sends the request somewhere else (see below). |
| `delay` | `ms` (1 to 300000) | `request` (default) or `response` | Waits before the request goes upstream, or after the response head arrives and before anything reaches the client. |
| `bandwidth` | `kbps` (1 to 10000000) | `response` (default: download) or `request` (upload) | Limits how fast the body flows. 1 kbps = 1000 bits/s = 125 bytes/s. |
| `return-status` | `status` (200 to 599) | `request` only | Answers locally with this status. Nothing is sent upstream. |
| `mock-body` | `body`, `content_type` | `request` only | Answers locally with this body (a string, up to 16 MiB). Nothing is sent upstream. |

Header actions can't touch the headers the proxy manages: the hop-by-hop
headers (`Connection`, `Proxy-Connection`, `Keep-Alive`, `Proxy-Authenticate`,
`Proxy-Authorization`, `TE`, `Trailer`, `Transfer-Encoding`, `Upgrade`) and
`Content-Length`. Header values may not contain control characters, so a rule
can't inject extra header lines.

**`rewrite-url`.** There are two forms:

- `url`: an absolute `http://` or `https://` URL. Its scheme and host (with
  port) replace the request's. Its path replaces the request's path only if it
  has one, and the same goes for its query. So `"url": "http://127.0.0.1:3000"`
  sends `https://api.example.com/v1/users?id=7` to
  `http://127.0.0.1:3000/v1/users?id=7`. A trailing slash is a path:
  `"url": "http://127.0.0.1:3000/"` sends every request to `/`.
- `from` + `to`: a Go regular expression run on the full URL, then replaced by
  `to` (`$1`, `${name}` expand). The URL the pattern sees has the scheme's
  default port dropped, so a tunneled request looks like
  `https://api.example.com/v1/users`, not `…:443/…`. If the result is not an
  absolute http(s) URL, the action does nothing.

Either way the Host header follows the new URL. Upstream chaining
(`--proxies-config` etc.) applies to the new destination, and so does the
proxy's guard against forwarding to its own ports (and, for clients on other
machines, to this machine's loopback).

**Local answers.** `return-status` and `mock-body` answer without contacting
upstream. They can be used alone or together: `mock-body` alone answers
`200`, and `return-status` alone answers with an empty body. When several
matching rules answer, the first `status` and the first `body` win. A body
without `content_type` is sent as `text/plain; charset=utf-8`. Statuses that
carry no body (`204`, `304`) are sent without one. Response-phase actions
(headers, delay, bandwidth) still apply to a local answer.

### Several rules

**Every** enabled rule that matches applies, in file order, and within a rule
its actions apply in order. Combined effects:

- **Headers:** a later `set-header` of the same header wins.
- **Delays:** the delays of one phase add up, to at most 5 minutes.
- **Bandwidth:** the lowest limit per direction wins.
- **Local answers:** the first `status` and the first `body` win.
- **URL rewrites:** they apply one after the other.

## Order of rewrites and breakpoints

Rewrites and breakpoints share the same two pause points in the proxy (shared
by plain HTTP, HTTPS tunnels and replays). The order is fixed:

```text
request:   rules matched → request header / URL rewrites → request breakpoint
           → request delay → upload throttle → upstream
                                             (or the local answer, instead of upstream)

response:  response head (from upstream, or the local answer)
           → response header rewrites → response breakpoint
           → response delay → body streams to the client through the download throttle
```

So a breakpoint shows the exchange **as rewritten**, and an edit made at a
breakpoint has the last word. A request that a rule answers locally still
stops at a request breakpoint (where it can be aborted) and at a response
breakpoint (showing the made-up response).

## Throttling and streaming

`bandwidth` shapes real transfer speed: the proxy reads the body no faster
than the limit and writes each chunk on as soon as it is read, so TCP
backpressure slows the sender too. It is a token bucket holding 50 ms of
transfer (at least 64 bytes). A quiet stream is not held back: after an idle
spell the next chunk goes through at once, so the first event of an SSE or
long-poll response arrives as early as it would without the limit, and a busy
stream settles at the rate. The forwarding guarantees all hold with a throttle
on:

- Bodies of any size are forwarded intact. Only the capture is capped.
- If the upstream body fails mid-way, the client's connection is aborted.
- A request without a body is forwarded with no body (the upload throttle
  never wraps an empty body).
- Protocol upgrades (`101`, WebSocket) are tunneled. Only request-phase
  rewrites apply to their handshake; response rewrites, delays and throttles
  don't apply to the 101 or to the tunneled bytes.

A phase waits at most 5 minutes in total, however many delays add up. On plain HTTP and replays,
a client that goes away cuts it short; inside a CONNECT tunnel (HTTPS or plain
HTTP) or a SOCKS5 connection it runs out.

## Exchange records

An exchange changed by rules lists them in `rewrites` (see
[`api.md`](api.md#exchange)):

```json
"rewrites": [
  { "rule_id": "api-down", "name": "Maintenance mode", "actions": ["return-status", "mock-body"] }
]
```

Only actions that took effect are listed, as types, in the order they first
applied. For example, a `remove-header` for a header that wasn't there is not
listed, and neither is a `bandwidth` with nothing to shape: an upload limit on
a request without a body or one answered locally, or a download limit on a
response without a body (HEAD, `204`, `304`). A
rule that matched but changed nothing is not listed. After a request rewrite,
the recorded `method`, `host`, `path` and `req_headers` show what was
forwarded; `status`, `resp_headers` and `resp_body` show what the client
received.

## Throttle profiles in the GUI

The **⇄ Rules** panel has one-click toggles for throttle profiles. These are
rules with an empty match whose actions are only `delay` and `bandwidth`. The
built-in presets are added to the rule list the first time they are turned
on, with these IDs:

| Preset | ID | Actions |
|---|---|---|
| Slow 3G | `throttle-slow-3g` | +400 ms, 400 kbps down, 400 kbps up |
| Fast 3G | `throttle-fast-3g` | +150 ms, 1600 kbps down, 750 kbps up |
| DSL | `throttle-dsl` | +40 ms, 5000 kbps down, 1000 kbps up |
| +1 s latency | `throttle-latency-1s` | +1000 ms |

Turning one preset on turns the other presets off. Toggles save at once. Edits
in the table are a draft until **Save**. Every save sends the `version` it was
read at, so a change made elsewhere meanwhile (another tab, or an edit of the
file) is reported instead of overwritten.
