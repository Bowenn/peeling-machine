# AI agents (MCP)

`peeling-machine mcp` is a [Model Context Protocol](https://modelcontextprotocol.io) server. It lets an AI agent (Claude Code, Claude Desktop, VS Code, Cursor or any other MCP client) search and read what a running Peeling Machine has captured, and, only when you allow it, act on that traffic. The full tool reference, the flags and the security notes are in [`docs/mcp.md`](../../mcp.md).

## Set it up

The MCP server is a client of a running instance's API: it doesn't start a proxy. Start Peeling Machine as usual (once, in its own terminal), with the binary on your `PATH` ([Build](01-install.md#build)):

```bash
peeling-machine
```

Then register the MCP server with your client. In Claude Code:

```bash
claude mcp add peeling-machine -- peeling-machine mcp
```

That registers it for the current project only; add `--scope user` to have it in every project. Clients that take a JSON config (Claude Desktop, Cursor, a project `.mcp.json`) use the usual stdio entry:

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

GUI apps often don't inherit your shell's `PATH`; use the absolute path of the binary as `command` if the client can't find it. VS Code's `.vscode/mcp.json` and other clients: [`docs/mcp.md`](../../mcp.md#other-mcp-clients).

The MCP server reads the API token from `~/.peeling-machine/api-token` on every request. For an instance with another `--ca-dir` or `--api-addr`, pass `--ca-dir` and `--api-url` (or set `PEELING_MACHINE_CA_DIR` / `PEELING_MACHINE_API_URL`).

Then ask things like *"what failed in the last five minutes?"* or *"show me the response of the last POST to /api/login"*.

## What the agent can do

By default the tools only read:

| Tool | What it does |
| --- | --- |
| `list_exchanges` | newest-first summaries, filtered by kind (http / ws / tcp / udp), host glob, method, status codes / classes / ranges, path substring, content type, state, has body, errors only, time window, or a GUI query string; `limit` and `before_id` for paging. The instance runs the search, so with `--store=sqlite` it covers the whole saved history |
| `get_exchange` | one exchange: headers plus bodies with `gzip` / `br` / `zstd` / `deflate` undone, JSON pretty-printed, binary as a hex preview, each body capped (`max_body_bytes`) with a note; for a WebSocket, TCP stream or UDP flow its messages (and decoded frames) |
| `get_stats` | counts by status class, method, kind and host, errors, in-flight, durations, over everything captured (the newest 20 000 at most) or a filtered subset |
| `wait_for_exchange` | block until a matching exchange finishes (or starts), with a timeout |
| `list_breakpoints`, `list_held`, `get_rewrite_rules` | what is paused and what rules shape the traffic |

The filter is the GUI's: the same field names, and a `query` that takes the [query syntax](04-finding.md#query-syntax) verbatim.

## Letting it act

With `--mcp-allow-write` the agent also gets `replay_exchange`, `resend_exchange` (edit and resend), `create_breakpoint` / `update_breakpoint` / `delete_breakpoint`, `release_held` (optionally edited), `abort_held`, `release_held_in_order` and `put_rewrite_rules`:

```bash
claude mcp add peeling-machine -- peeling-machine mcp --mcp-allow-write
```

**That lets an agent send requests with your captured credentials and change your apps' traffic.** Header edits keep real secret values the agent never sees, but redaction is not a boundary against an agent with write access. There is no tool to clear captures. Read [`docs/mcp.md`](../../mcp.md#security) before you turn it on.

## Secrets

`Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key` and `X-Auth-Token` values are redacted by default (`Bearer [redacted]`, `sid=[redacted]`). Add more with `--mcp-redact-header`, or turn redaction off with `--mcp-show-secrets`.

Bodies and URLs are not redacted, and the agent sees decrypted traffic, so route only what you are willing to share with it.
