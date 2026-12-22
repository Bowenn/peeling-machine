# Reading exchanges

This chapter walks through the GUI at `http://127.0.0.1:9090/`: the three views of the captured traffic, the detail pane, the body viewers, WebSocket / TCP / UDP streams, and custom TCP protocols decoded into frames and fields.

## The window

From top to bottom and left to right:

- the **toolbar**: the exchange count and the live-stream status, the view switcher, **Tools**, **⏸ Breakpoints**, **⇄ Rules**, **⤓ HAR** / **⤒ Import**, **Pair phone**, **Download CA** and **Clear**;
- the **filter bar**, with the shortcut buttons on its right ([Finding things](04-finding.md), [Shortcut buttons](06-toolbox.md#shortcut-buttons));
- the **view** of the filtered exchanges (List, Timeline or Domains);
- the **detail pane** of the selected exchange;
- a right-hand **drawer** with two tabs, Breakpoints and Tools. It is docked from 1200 px wide and floats over the detail pane below that.

Exchanges show up the moment they start and update while they run: an open server-sent-events stream or a long download shows its status, headers, the body so far and the elapsed time before it ends.

## Views

The switcher in the toolbar (or the keys `1`, `2`, `3`) picks how the filtered exchanges are shown. All three share the filter bar, the selection and the detail pane: switching keeps the selected exchange and scrolls it into view. If the filter hides the selected exchange, the detail pane keeps it and says so, with a link to clear the filter. The view is kept in the URL (`?view=timeline`, next to `?q=`), so a link opens the same view.

### List

Newest first, one row per exchange. `↑` / `↓` move the selection. Markers in the rows: **↻** a replay, **⏸** held at a breakpoint, and the kind (`WS`, `TCP`, `UDP`) in the method column for streams.

### Timeline

One lane per host (`host:port`), each exchange a bar from its start, as long as it took; overlapping calls stack into sub-rows.

- The colour is the status class. Transport errors are outlined in red, a pending request is hollow, a streaming response has moving stripes with a tick per chunk, a held exchange is hatched (yellow at the request, purple at the response) with a dotted line to its automatic release, a mocked answer has a dashed orange outline, and a replay is linked to its original on hover.
- By default the timeline follows "now" over a 2-minute window. Dragging, scrolling sideways or zooming pins it; **Live** (or `End` / `F`) resumes.
- Zoom with `Ctrl`/`⌘` + wheel, `+` / `−`, the window menu or the overview at the bottom. `0` fits everything, `Z` zooms to the selection, `R` switches the axis between clock time and time relative to the selection.
- Silences of 20 s or more are compressed to a short break: click it to show the gap at true scale, and click the dashed mark it leaves on the axis to compress it again.
- `←` / `→` and `↑` / `↓` move between bars, `[` / `]` by id. Click a lane header to fold it (`Alt`-click folds the others).

### Domains

A tree of host → path (without the query string) → exchanges. Each node shows its count, 4xx / 5xx / ERR badges, live / held / rewritten / replay counters, the slowest finished call and the last activity.

- Rows never move under live traffic; new hosts and paths are added at the end.
- **Focus errors** (`E`) opens the paths with errors and folds the rest.
- **Collapse IDs** groups `/users/1` and `/users/2` as `/users/:id`.
- **Nest subdomains** puts `api.github.com` under `github.com` (IPs and `localhost` stay apart, and ports are never merged).
- Arrow keys walk the tree; `Shift` + `→` / `←` open or fold a whole subtree.

Drag the edge between the view and the detail pane to resize it (double-click to reset). The width, the timeline zoom and the tree's folding are remembered in the browser.

## The detail pane

For an HTTP exchange the detail pane has **Request** and **Response** tabs: the request line or status, a headers table and the body. Its header holds the actions: **↻ Replay** and **Edit & Replay** ([Replay](05-changing.md#replay)), **Copy as cURL** ([Copy as cURL](07-storage.md#copy-as-curl)) and **Diff…** ([Diff](06-toolbox.md#diff)).

It also says how the exchange came about: "replay of #N" for a replay, **⇄ rule: actions** when a rewrite rule changed it, the holds it went through, an error when the upstream round trip failed, and `imported` for an exchange from a HAR file.

Lists and older pages are loaded without bodies; the detail pane fetches the selected exchange's bodies when you open it ("Loading body…"), and Edit & Replay waits until they are there.

## Body viewers

A body opens in a viewer picked from its content type and bytes, with a switch to override it:

- **JSON**: a collapsible tree with search, copy path and copy value. Timestamps in it get a hover card with the date.
- **Events**: server-sent events and NDJSON as a list of events with each one's arrival time.
- **Media**: images, audio and video inline, with a notice when the capture was truncated.
- **Text** and **Hex** as fallbacks.

`gzip`, `deflate`, `br` and `zstd` bodies are shown decoded, with a toggle back to the raw bytes. A body longer than `--body-cap` (1 MiB by default) is stored and shown up to the cap and marked truncated; the client still received all of it.

## Streams

WebSockets, raw TCP streams and UDP flows ([What gets recorded](02-capturing.md#what-gets-recorded)) are lists of messages.

- A **WebSocket** has a **Messages** tab next to Request and Response (the handshake), and opens on it.
- A **TCP** or **UDP** exchange shows the messages directly, without tabs; it can't be replayed or diffed.

Each row has the direction (↑ client → server, ↓ server → client), the number, the time since the start, the WebSocket frame type, the size (`z` when it was inflated, `✂` when the capture cut it) and a preview. **All / ↑ Client / ↓ Server** filters by direction, and WebSocket pings and pongs can be hidden. Selecting a message opens it in the body viewer. While the stream is open the list follows its end.

The kind shows in the method column of every view (`WS`, `TCP`, `UDP`), and the filter bar gets **Kind** chips (`kind:ws,tcp` in the query) once there is non-HTTP traffic.

From a script, the search takes the same kinds:

```bash
# Only TCP and UDP exchanges
curl -H "Authorization: Bearer $(peeling-machine api token)" 'http://127.0.0.1:9090/api/exchanges?kind=tcp,udp'
```

A tcp exchange of a [TLS passthrough](02-capturing.md#tls-passthrough) host has no messages, only the SNI and byte counts.

## Decoded frames

A raw TCP stream is recorded as the chunks the network delivered. To read a custom protocol in it, describe the protocol in a JSON file and start with `--protocols`:

```bash
cat > ~/.peeling-machine/protocols.json <<'JSON'
{"protocols": [
  {"name": "kv", "match": {"host": "*:7000"},
   "framing": {"type": "length-prefixed", "size": 2},
   "fields": [
     {"name": "len", "type": "uint16"},
     {"name": "op", "type": "uint8"},
     {"name": "key", "type": "string", "size": 6},
     {"name": "value", "type": "json"}]}
]}
JSON
peeling-machine --protocols ~/.peeling-machine/protocols.json
```

Each entry matches streams by destination (a host glob, with or without a port, optionally one direction only) and gives:

- the **framing**: `fixed` length; `length-prefixed` with offset, size, endianness, whether the length counts the header, and an adjustment; or a `delimiter`;
- the **fields**: `uint8`–`uint64`, `bytes`, `string`, `json`, each at an offset, sized by its type, a number, another field, or to the end of the frame.

The file is checked strictly (a bad entry is refused with a path to it) and reloaded when it changes; a broken edit keeps the previous decoders.

Open a matching tcp exchange and the detail pane shows **Frames** instead of the raw **Chunks** (a switch goes back), and says which protocol decoded it: one row per frame with its fields, and the selected frame's fields as a table above its bytes. Frames split over many reads decode the same as whole ones. A frame that fails to decode is shown raw with the error; bytes after the last whole frame are marked incomplete (still arriving, cut off, or past the capture cap).

Decoding is read-only and runs when you look, on the captured copy, never on the forwarded bytes, so editing the file re-decodes earlier captures (on the next fetch: open another exchange and come back). The same frames are in the API (`GET /api/exchanges/{id}?decode=1`, field `decoded`) and in the MCP tool `get_exchange`; the decoders themselves are at `GET` / `PUT /api/protocols`. Schema, limits and worked examples: [`docs/protocols.md`](../../protocols.md).
