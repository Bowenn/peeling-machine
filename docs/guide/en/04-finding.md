# Finding things

The filter bar under the toolbar narrows every view to the exchanges you care about. This chapter covers the chips, the typed query syntax, sharing and saving a filter, and paging back through older history with the same filter.

## The filter bar

Click chips (method, `2xx` … `5xx`, Live / Held / Done, Has body, Errors only, and Kind once there is non-HTTP traffic), type a host glob or a path, pick a time window, or type a query. Chips and query stay in sync: clicking a chip rewrites the query, and editing the query moves the chips. Press `/` to jump to the query, `Esc` to clear it.

## Query syntax

| Query | Matches |
| --- | --- |
| `host:*.api.dev,localhost:3000` | host glob, case-insensitive: `*.api.dev` is subdomains only, `*api.dev` includes `api.dev`; a pattern with a port matches `host:port`; `[...]` classes follow Go's `path.Match` (only `^` negates) |
| `method:POST,PUT` | any of these methods |
| `status:5xx,404,400-403` | a class, an exact code or a range; an exchange with no response yet never matches |
| `path:/users` | path and query string contain this (case-insensitive) |
| `type:json` | response `Content-Type` contains this |
| `state:live,held,done` (or `is:held`) | `live` is anything not finished yet: pending, receiving or held at a breakpoint |
| `is:error` | the upstream round trip failed |
| `has:body` | a response body was captured |
| `kind:ws,tcp` | exchange kind: `http`, `ws`, `tcp`, `udp` |
| `last:5m`, `since:2026-12-12T21:00:00Z`, `until:…` | time window (`s`, `m`, `h`, `d`, at most `36500d`; RFC 3339, `until` exclusive) |
| any other word | host, path or status contains it |

- Commas inside one term mean OR; separate terms mean AND: `host:*.api.dev status:5xx method:POST`.
- Quote values with spaces: `path:"a b"`.
- A term that doesn't parse is underlined in red and ignored.
- The field names and meanings are the MCP server's (`path_contains:`, `content_type:`, `errored_only:true`, `last_seconds:300` work too), so a filter you build here describes the same exchanges to an agent.

The server understands the same syntax: the API's `query` parameter, the MCP tools' `query` field and the VS Code extension's filter take it verbatim. A search typed here can be handed to an agent or `curl` as is:

```bash
curl -G -H "Authorization: Bearer $(peeling-machine api token)" \
     --data-urlencode 'query=host:*.api.dev status:5xx' \
     http://127.0.0.1:9090/api/exchanges
```

The query keywords (`host:`, `status:`, …) are part of the syntax and stay in English whatever the GUI's language.

## Sharing and saving a filter

The query is kept in the page URL (`/?q=status%3A5xx`): copy the address bar, or **★ Saved → Copy link**, to share a view. **★ Saved** also lists recent searches and lets you save the current filter under a name. Both live in this browser's `localStorage`, so another browser (or the VS Code extension) doesn't see them. A saved filter can also become a [shortcut button](06-toolbox.md#shortcut-buttons).

## Older exchanges

The GUI starts with the newest 500 exchanges plus live traffic, and keeps the newest 1000 of those. The row at the foot of every view says how many older exchanges match the current filter (`500 of 1,500 shown · 1,000 older matches in history`); **Load 200 older** fetches the next page from the server's search, with the filter.

- With `--store=sqlite` you can page back through the whole saved history ([Keeping history in SQLite](07-storage.md#keeping-history-in-sqlite)). With the default in-memory store, the row says when there is nothing older than the ring.
- Older pages are kept apart from the live list: live traffic never pushes them out, and nothing goes missing between the two.
- Changing the filter or pressing **Clear** drops them.

The list and the older pages come without bodies; the detail pane fetches the selected exchange's bodies when you open it.
