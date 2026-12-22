# Changing traffic

Peeling Machine can do more than watch: send a captured request again (as is or edited), pause traffic at a breakpoint and release it in the order you choose, and change matching traffic on the way through with rewrite rules, including slowing it down.

All three work from the GUI, from scripts through the API (with the [API token](11-security.md#api-access)) and from AI agents with the MCP write tools ([AI agents](10-mcp.md)).

## Replay

Select an exchange in the GUI, then:

- **↻ Replay** sends the captured request again, unchanged.
- **Edit & Replay** opens an editor for the method, URL, headers (toggle, edit, add, remove) and body, then sends your version. ⌘/Ctrl + Enter sends.

Either way the result is a new exchange marked **↻** in the list; its detail pane links back to the original ("replay of #N"). Replays use the current upstream setting (direct, `--upstream-*` or `--proxies-config`), the same capture cap as live traffic, and pass through rewrite rules and breakpoints like live traffic.

Things to know:

- If the original request body was larger than `--body-cap`, only its first part was stored. Replay asks before sending that truncated body; Edit & Replay warns and sends what is in the editor.
- The response is read only up to `--body-cap`, so replaying an endless stream (server-sent events) finishes once the cap is reached and is marked truncated.
- WebSocket upgrades are not replayed as tunnels (the handshake goes out as a plain GET), TCP and UDP exchanges can't be replayed at all, and binary request bodies can be resent but not edited.

From a script:

```bash
AUTH="Authorization: Bearer $(peeling-machine api token)"

# Re-send exchange 42 unchanged
curl -X POST -H "$AUTH" http://localhost:9090/api/exchanges/42/replay

# Send an edited request (body is base64) and link it to exchange 42
curl -X POST -H "$AUTH" -H 'Content-Type: application/json' http://localhost:9090/api/replay -d '{
  "method": "PUT",
  "url": "https://api.example.com/items/1",
  "headers": [["Content-Type", "application/json"]],
  "body": "'"$(printf '{"n":2}' | base64)"'",
  "replay_of": 42
}'
```

Both return the new exchange as JSON, with `replay_of` set. Details in [`docs/api.md`](../../api.md#post-apiexchangesidreplay).

To compare a replay with its original, use **Diff with #n** ([Diff](06-toolbox.md#diff)).

## Breakpoints

Click **⏸ Breakpoints** in the toolbar. The drawer's Breakpoints tab holds the rules and the queue of held exchanges. Add a rule: a phase, plus optional method, host glob (`*.example.com`) and path glob (`/api/*`, where `*` also crosses `/`):

- **Request** phase pauses after the request is captured, before anything is sent upstream.
- **Response** phase pauses when the upstream response headers arrive, before anything reaches the client. The body keeps downloading into a buffer meanwhile (up to `--body-cap`), so you can look at it.

Matching exchanges stop in the **Held** queue (and get a ⏸ badge in the list); the drawer opens by itself when the first one arrives. For each one you can:

- **Release** it unchanged.
- **Edit…** then release: method, URL, headers and body for a request; status, headers and body for a response. Only what you change is sent: a response released with header edits still streams its real body, while an edited body replaces it (exactly as typed, with a fresh `Content-Length`).
- **Abort**: the client's connection is dropped with no response, as if the network failed, and the exchange is recorded with an error.

### Releasing in order

To reproduce a race, let several requests pile up, drag them (or use ↑ / ↓) into the order you want, untick any you want to keep holding, and press **Release in this order**. Each one is let go only after the previous one is on the wire: its request written upstream, or its response written to the client. Two concurrent requests A and B, released B first, reach your server as B then A.

Things to know:

- **One connection is serial.** HTTP/1.1 sends one request at a time per connection, so you can reorder requests on different connections (separate `curl` runs, a browser's parallel connections), not two requests queued on the same keep-alive connection.
- **Every hold times out** (`--hold-timeout`, default 2 minutes, or the rule's own timeout) and is then released unchanged, so a forgotten breakpoint can't hang your app.
- **A client that leaves ends its hold.** If the client closes its connection while held, plain or inside an HTTPS, `CONNECT` or SOCKS5 tunnel, the hold ends as `client_gone`, a held request is never sent upstream, and the exchange records `client went away`. A client that shuts its sending side while it waits counts as gone too.
- Breakpoints also catch replays; the replay finishes once its hold ends. WebSocket upgrades are never held at the response phase.
- Rules live in memory and are gone after a restart.

From a script:

```bash
AUTH="Authorization: Bearer $(peeling-machine api token)"
# Hold every response from /api/* for up to 30 s
curl -H "$AUTH" -H 'Content-Type: application/json' http://localhost:9090/api/breakpoints \
     -d '{"enabled": true, "phase": "response", "path": "/api/*", "timeout_ms": 30000}'
curl -H "$AUTH" http://localhost:9090/api/held                    # what is held (hold ids)
curl -H "$AUTH" -X POST http://localhost:9090/api/held/release \
     -H 'Content-Type: application/json' -d '{"order": [7, 3]}'   # 7 goes first, then 3
```

Edits, results and events: [`docs/api.md`](../../api.md#breakpoints-and-the-hold-queue).

## Rewrite rules and throttling

Click **⇄ Rules** in the toolbar, or start with `--rewrites ~/.peeling-machine/rewrites.json` to keep rules in a file (hot-reloaded, and the GUI saves to it; without the flag, rules live in memory only). Each rule is a match (method, host glob, path glob, request headers) plus actions:

| Action | Does |
| --- | --- |
| `set-header` / `remove-header` | change a request header (before it goes upstream) or a response header (before the client sees it) |
| `rewrite-url` | send the request elsewhere: `"url": "http://127.0.0.1:3000"` keeps path and query, or a regexp `from` / `to` |
| `delay` | add latency before the request goes upstream, or before the response reaches the client |
| `bandwidth` | limit download (or upload) speed in kbps; streams still deliver their first event at once |
| `return-status` / `mock-body` | answer locally, without contacting the server |

- The panel's **throttle profiles** (Slow 3G, Fast 3G, DSL, +1 s latency) are one click each; the on/off checkbox of a row also saves at once. Other edits in the table are a draft until **Save**.
- Every enabled matching rule applies, in order.
- Rewrites run before breakpoints at each pause point, so a breakpoint shows the rewritten exchange and your edit there has the last word.
- A `delay` or `bandwidth` wait ends as soon as the client goes away, and nothing is sent upstream for a client that left.
- Exchanges changed by a rule show **⇄ rule: actions** in the detail pane.
- If someone else (another tab, a script, an agent, an edit of the file) changed the rules since you opened the panel, saving is refused and the panel offers to reload.

```bash
cat > ~/.peeling-machine/rewrites.json <<'JSON'
{"rules": [
  {"name": "API down", "match": {"host": "api.example.com", "path": "/v1/*"},
   "actions": [{"type": "return-status", "status": 503},
               {"type": "mock-body", "body": "{\"error\":\"maintenance\"}", "content_type": "application/json"}]},
  {"name": "Slow downloads", "match": {"path": "*.zip"}, "actions": [{"type": "bandwidth", "kbps": 800}]}
]}
JSON
peeling-machine --rewrites ~/.peeling-machine/rewrites.json
```

The schema, how rules combine and the full order of rewrites and breakpoints: [`docs/rewrites.md`](../../rewrites.md). The API is `GET` / `PUT /api/rewrites` ([`docs/api.md`](../../api.md#rewrite-rules)).

A throttle profile or a rule can also be toggled from a [shortcut button](06-toolbox.md#shortcut-buttons).
