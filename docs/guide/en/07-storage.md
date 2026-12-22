# Storage, HAR and cURL

Where captures live (in memory or in a SQLite file that survives restarts), how to take them out and bring them back as HAR files, and how to copy a request as a `curl` command.

## In memory (the default)

By default captures live in a ring of the newest `--buffer-size` exchanges (1000) and disappear when the process exits. **Clear** in the toolbar empties it.

## Keeping history in SQLite

With `--store=sqlite` captures are written to a SQLite database (`~/.peeling-machine/captures.db`, or `--store-path`) and are still there after a restart:

```bash
peeling-machine --store=sqlite                                   # keep a week, at most 100 000 exchanges
peeling-machine --store=sqlite --store-max-age 24h --store-max-rows 0
```

- **Retention** runs after every batch and once a minute: `--store-max-rows` keeps the newest N (default 100 000, `0`: no limit), `--store-max-age` drops what started longer ago (default `168h`, a week; `0`: keep forever).
- **Clear** (`DELETE /api/exchanges`) deletes everything in the database too.
- **Traffic is never slowed down by the disk.** Exchanges stay in memory while in flight (so live and held exchanges show as usual) and are written when they finish, in batches. If the disk can't keep up, up to 10 000 finished exchanges (256 MiB) queue in memory; past that the oldest queued ones are dropped with a warning. Exchanges still in flight when the process stops are not saved.
- It is still one binary: the SQLite engine is pure Go, no C compiler needed.
- The GUI, the API, the MCP tools and the VS Code extension work the same with either store. Searches run on the server, so the GUI's **Load older** row ([Older exchanges](04-finding.md#older-exchanges)) and an agent can reach the whole history.
- There is no migration from the in-memory ring to SQLite.

**The database is decrypted traffic**, not encrypted, cookies and `Authorization` headers included: see [Files that hold traffic](11-security.md#files-that-hold-traffic).

## HAR

HAR ([1.2](http://www.softwareishard.com/blog/har-12-spec/)) is the file format browser devtools read and write.

- **⤓ HAR** in the toolbar downloads the exchanges matching the current filter. The server applies the whole filter, the query syntax included, so the file holds what the list shows (plus older matches the list hasn't loaded). Large SQLite histories are streamed, not loaded at once.
- **⤒ Import** adds a HAR file's entries as new exchanges, marked `imported`, with fresh ids. They show up live, and with `--store=sqlite` they are saved like captures (and retention applies to their original dates). Limits: 256 MiB, 100 000 entries; non-HTTP entries (`data:`, a `ws:` entry without frames) are skipped and reported.
- WebSockets are written (and read back) the way Chrome's devtools write them: a `wss://` entry with its frames in `_webSocketMessages`. Raw TCP and UDP exchanges have no HTTP to describe and are left out of the file; the download's `X-Skipped-Count` header and the file's comment say how many.
- Bodies are decoded in the file (gzip and friends undone), binary ones are base64, and truncated captures are marked (`_truncated` plus a comment).

From a script:

```bash
TOKEN=$(peeling-machine api token)
curl -H "Authorization: Bearer $TOKEN" -o errors.har 'http://127.0.0.1:9090/api/export.har?status_min=500'
curl -H "Authorization: Bearer $TOKEN" --data-binary @errors.har http://127.0.0.1:9090/api/import.har
```

The export takes the same filter parameters as the search; details in [`docs/api.md`](../../api.md#har). To get a HAR file without the GUI when a run ends, use `--har` ([CI and headless use](08-headless.md)).

## Copy as cURL

**Copy as cURL** in the detail pane copies the request as a bash / zsh command: method, URL, headers (hop-by-hop ones, `Content-Length` and `Host` left out) and the body, quoted so quotes and newlines survive.

- A binary body is piped in with `printf`.
- A body over 64 KiB is read from `body.bin` instead, and the button's tooltip says so, as it does for a truncated body.

To send it through the proxy again, add:

```bash
-x http://127.0.0.1:8080 --cacert "$(peeling-machine ca export)"
```
