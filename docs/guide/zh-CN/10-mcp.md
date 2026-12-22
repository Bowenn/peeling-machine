# AI 智能体（MCP）

<!-- i18n-source: docs/guide/en/10-mcp.md sha256:be9976de6175 -->
> [!NOTE]
> 本文由 Claude 从英文翻译，内容以英文原文为准：[docs/guide/en/10-mcp.md](../en/10-mcp.md)（版本 `be9976de6175`，2026-12-21）。

`peeling-machine mcp` 是一个 [Model Context Protocol](https://modelcontextprotocol.io) 服务器。它让 AI 智能体（Claude Code、Claude Desktop、VS Code、Cursor 或任何其他 MCP 客户端）搜索和读取一个运行中的 Peeling Machine 捕获的内容，并且只有在你允许时，才能对这些流量采取操作。完整的工具参考、参数和安全说明见 [`docs/mcp.md`](../../mcp.md)。

## 设置

MCP 服务器是一个运行中实例的 API 的客户端：它不会启动代理。像平常一样启动 Peeling Machine（一次，在它自己的终端中），并确保二进制文件在你的 `PATH` 中（[构建](01-install.md#构建)）：

```bash
peeling-machine
```

然后在你的客户端中注册 MCP 服务器。在 Claude Code 中：

```bash
claude mcp add peeling-machine -- peeling-machine mcp
```

这只会为当前项目注册它；加上 `--scope user` 可以在每个项目中使用。使用 JSON 配置的客户端（Claude Desktop、Cursor、项目的 `.mcp.json`）使用通常的 stdio 条目：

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

GUI 应用通常不会继承你 shell 的 `PATH`；如果客户端找不到二进制文件，请把它的绝对路径用作 `command`。VS Code 的 `.vscode/mcp.json` 和其他客户端：[`docs/mcp.md`](../../mcp.md#other-mcp-clients)。

MCP 服务器在每次请求时从 `~/.peeling-machine/api-token` 读取 API token。对于使用其他 `--ca-dir` 或 `--api-addr` 的实例，请传入 `--ca-dir` 和 `--api-url`（或设置 `PEELING_MACHINE_CA_DIR` / `PEELING_MACHINE_API_URL`）。

然后就可以问诸如 *“过去五分钟里有什么失败了？”* 或 *“给我看最近一次对 /api/login 的 POST 的响应”* 之类的问题。

## 智能体能做什么

默认情况下，工具只能读取：

| 工具 | 作用 |
| --- | --- |
| `list_exchanges` | 按从新到旧排列的摘要，可按类型（http / ws / tcp / udp）、host 通配、方法、状态码 / 类别 / 范围、路径子串、内容类型、状态、是否有 body、仅错误、时间窗口或 GUI 查询字符串筛选；用 `limit` 和 `before_id` 分页。搜索由实例执行，因此使用 `--store=sqlite` 时它覆盖全部已保存的历史 |
| `get_exchange` | 单个请求：header 以及 body，其中 `gzip` / `br` / `zstd` / `deflate` 已还原，JSON 已格式化，二进制以 hex 预览显示，每个 body 都有上限（`max_body_bytes`）并附说明；对于 WebSocket、TCP 流或 UDP 流，则是它的消息（以及解码后的帧） |
| `get_stats` | 按状态类别、方法、类型和 host 统计的数量、错误、进行中、耗时，范围是全部捕获（最多最新的 20 000 个）或经过筛选的子集 |
| `wait_for_exchange` | 阻塞直到一个匹配的请求完成（或开始），带超时 |
| `list_breakpoints`, `list_held`, `get_rewrite_rules` | 哪些请求已暂停，以及哪些规则在影响流量 |

筛选与 GUI 的相同：同样的字段名，以及一个原样接受[查询语法](04-finding.md#查询语法)的 `query`。

## 允许它采取操作

使用 `--mcp-allow-write` 时，智能体还会获得 `replay_exchange`、`resend_exchange`（编辑后重新发送）、`create_breakpoint` / `update_breakpoint` / `delete_breakpoint`、`release_held`（可以编辑）、`abort_held`、`release_held_in_order` 和 `put_rewrite_rules`：

```bash
claude mcp add peeling-machine -- peeling-machine mcp --mcp-allow-write
```

**这会让智能体能用你捕获的凭据发送请求，并改变你应用的流量。** header 编辑会保留智能体从未看到的真实密钥值，但对于拥有写权限的智能体，脱敏并不是一道边界。没有清空捕获的工具。开启前请阅读 [`docs/mcp.md`](../../mcp.md#security)。

## 密钥

`Authorization`、`Proxy-Authorization`、`Cookie`、`Set-Cookie`、`X-Api-Key` 和 `X-Auth-Token` 的值默认会被脱敏（`Bearer [redacted]`、`sid=[redacted]`）。用 `--mcp-redact-header` 添加更多，或用 `--mcp-show-secrets` 关闭脱敏。

body 和 URL 不会被脱敏，而且智能体看到的是解密后的流量，因此只让你愿意与它分享的流量经由代理。
