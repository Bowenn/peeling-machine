# Peeling Machine user guide

English | [简体中文](../zh-CN/README.md) | [日本語](../ja/README.md) | [한국어](../ko/README.md) | [Español](../es/README.md)

Peeling Machine is a local HTTP/HTTPS debugging proxy: point a browser, a command-line tool, an app or a phone at it, and it shows every request and response, decrypted, in a GUI in your browser. It also records WebSockets, raw TCP streams and UDP datagrams, lets you replay, pause and rewrite traffic, and runs headless in CI, inside VS Code and for AI agents.

This guide is for developers using it. Each chapter starts from a task; the exact contracts (API endpoints, file schemas, every variable) live in the [developer docs](#developer-docs) it links to.

## Chapters

1. [Install and first run](01-install.md): build, the two ports, trusting the CA on each system and browser, removing it, every flag.
2. [Capturing traffic](02-capturing.md): command-line tools, browsers, SOCKS5, WebSockets, raw TCP and UDP, apps that pin certificates, phones, chaining through another proxy.
3. [Reading exchanges](03-reading.md): the List, Timeline and Domains views, the detail pane, body viewers, streams, custom protocols decoded into frames.
4. [Finding things](04-finding.md): the filter bar, the query syntax, sharing and saving filters, paging through older history.
5. [Changing traffic](05-changing.md): replay and edit & replay, breakpoints and releasing in order, rewrite rules and throttling.
6. [Toolbox, diff and shortcut buttons](06-toolbox.md): decoding base64, JWTs and timestamps, comparing two exchanges, one-click actions, keyboard keys.
7. [Storage, HAR and cURL](07-storage.md): keeping history in SQLite, HAR export and import, copy as cURL.
8. [CI and headless use](08-headless.md): `record`, a long-running instance, `env`, the container image, scripting the API.
9. [VS Code](09-vscode.md): the extension, the Exchanges view, routing debug sessions and terminals.
10. [AI agents (MCP)](10-mcp.md): giving an agent read or write access to the captures.
11. [Security and troubleshooting](11-security.md): what the CA and the token allow, the LAN opt-in, fixes for common problems.
12. [Languages](12-languages.md): picking a language, adding or correcting one.

## Developer docs

In English only, for contracts and details:

- [`docs/api.md`](../../api.md): the REST and live-stream API.
- [`docs/ci.md`](../../ci.md): headless and CI use, every variable, the container image.
- [`docs/mcp.md`](../../mcp.md): the MCP server's tools, flags and security notes.
- [`docs/rewrites.md`](../../rewrites.md): the rewrite rules file.
- [`docs/proxies.md`](../../proxies.md): per-host upstream proxy rules.
- [`docs/protocols.md`](../../protocols.md): protocol decoders.
- [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md): the VS Code extension.
