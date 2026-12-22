# 修改流量

<!-- i18n-source: docs/guide/en/05-changing.md sha256:28a094b350fd -->
> [!NOTE]
> 本文由 Claude 从英文翻译，内容以英文原文为准：[docs/guide/en/05-changing.md](../en/05-changing.md)（版本 `28a094b350fd`，2026-12-21）。

Peeling Machine 不只能观察：它可以再次发送捕获的请求（原样或编辑后），在断点处暂停流量并按你选择的顺序放行，还可以用重写规则在途中修改匹配的流量，包括让它变慢。

这三项功能都可以在 GUI 中使用，也可以通过 API 用脚本调用（需要 [API token](11-security.md#api-访问)），以及由 AI 智能体通过 MCP 写入工具使用（[AI 智能体](10-mcp.md)）。

## 重放

在 GUI 中选择一个请求，然后：

- **↻ 重放** 原样再次发送捕获的请求。
- **编辑并重放** 打开一个编辑器，可编辑方法、URL、header（启用/停用、编辑、添加、删除）和 body，然后发送你的版本。⌘/Ctrl + Enter 发送。

无论哪种方式，结果都是列表中一个标有 **↻** 的新请求；它的详情面板会链接回原始请求（“#N 的重放”）。重放使用当前的上游设置（直连、`--upstream-*` 或 `--proxies-config`）和与实时流量相同的捕获上限，并且像实时流量一样经过重写规则和断点。

需要注意：

- 如果原始请求的 body 大于 `--body-cap`，则只保存了它的前一部分。重放在发送被截断的 body 前会先询问；编辑并重放会给出警告，并发送编辑器中的内容。
- 响应最多只读取到 `--body-cap`，因此重放一个无尽的流（server-sent events）会在达到上限后结束，并标记为已截断。
- WebSocket 升级不会作为隧道重放（握手作为普通 GET 发出），TCP 和 UDP 请求完全不能重放，二进制请求 body 可以重新发送但不能编辑。

在脚本中：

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

两者都以 JSON 返回新请求，其中设置了 `replay_of`。详见 [`docs/api.md`](../../api.md#post-apiexchangesidreplay)。

要将重放与原始请求进行比较，请使用 **与 #n 对比**（[对比](06-toolbox.md#对比)）。

## 断点

点击工具栏中的 **⏸ 断点**。抽屉的断点标签页包含规则和已暂停请求的队列。添加一条规则：一个阶段，加上可选的方法、host glob（`*.example.com`）和路径 glob（`/api/*`，其中 `*` 也可以跨越 `/`）：

- **请求** 阶段在请求被捕获之后、向上游发送任何内容之前暂停。
- **响应** 阶段在上游响应 header 到达时、任何内容到达客户端之前暂停。在此期间 body 会继续下载到缓冲区中（最多 `--body-cap`），所以你可以查看它。

匹配的请求会停在 **已暂停** 队列中（并在列表中获得一个 ⏸ 徽标）；第一个请求到达时，抽屉会自动打开。对每个请求，你可以：

- **放行**：原样放行。
- **编辑…** 然后放行：请求可编辑方法、URL、header 和 body；响应可编辑状态、header 和 body。只发送你修改的部分：只编辑了 header 就放行的响应仍会流式传输其真实的 body，而编辑过的 body 会替换原 body（与输入的内容完全一致，并附带新的 `Content-Length`）。
- **中止**：客户端的连接被断开且没有响应，就像网络故障一样，该请求会被记录为错误。

### 按顺序放行

要复现竞态，可以让几个请求堆积起来，把它们拖动（或使用 ↑ / ↓）成你想要的顺序，取消勾选你想继续暂停的请求，然后按 **按此顺序放行**。每个请求只有在前一个已经发到线路上之后才会放行：它的请求已写往上游，或它的响应已写给客户端。两个并发请求 A 和 B，先放行 B，它们就会按 B、A 的顺序到达你的服务器。

需要注意：

- **一个连接是串行的。** HTTP/1.1 每个连接一次只发送一个请求，因此你可以重新排序不同连接上的请求（分别运行的 `curl`、浏览器的并行连接），但不能重新排序同一 keep-alive 连接上排队的两个请求。
- **每次暂停都会超时**（`--hold-timeout`，默认 2 分钟，或规则自己的超时时间），然后原样放行，因此忘记的断点不会让你的应用挂起。
- **客户端离开会结束它的暂停。** 如果客户端在暂停期间关闭连接，无论是普通连接还是在 HTTPS、`CONNECT` 或 SOCKS5 隧道内，暂停都会以 `client_gone` 结束，被暂停的请求绝不会发往上游，该请求会记录 `client went away`。客户端在等待时关闭自己的发送方向也算离开。
- 断点也会拦截重放；重放会在其暂停结束后完成。WebSocket 升级永远不会在响应阶段暂停。
- 规则保存在内存中，重启后即消失。

在脚本中：

```bash
AUTH="Authorization: Bearer $(peeling-machine api token)"
# Hold every response from /api/* for up to 30 s
curl -H "$AUTH" -H 'Content-Type: application/json' http://localhost:9090/api/breakpoints \
     -d '{"enabled": true, "phase": "response", "path": "/api/*", "timeout_ms": 30000}'
curl -H "$AUTH" http://localhost:9090/api/held                    # what is held (hold ids)
curl -H "$AUTH" -X POST http://localhost:9090/api/held/release \
     -H 'Content-Type: application/json' -d '{"order": [7, 3]}'   # 7 goes first, then 3
```

编辑、结果和事件：[`docs/api.md`](../../api.md#breakpoints-and-the-hold-queue)。

## 重写规则与限速

点击工具栏中的 **⇄ 规则**，或用 `--rewrites ~/.peeling-machine/rewrites.json` 启动，将规则保存在文件中（热重载，GUI 会保存到其中；不使用该参数时，规则只保存在内存中）。每条规则由一个匹配条件（方法、host glob、路径 glob、请求 header）加上若干操作组成：

| 操作 | 作用 |
| --- | --- |
| `set-header` / `remove-header` | 修改请求 header（在发往上游之前）或响应 header（在客户端看到之前） |
| `rewrite-url` | 把请求发到别处：`"url": "http://127.0.0.1:3000"` 保留路径和查询字符串，或使用正则表达式 `from` / `to` |
| `delay` | 在请求发往上游之前，或在响应到达客户端之前增加延迟 |
| `bandwidth` | 以 kbps 限制下载（或上传）速度；流仍会立即送达其第一个事件 |
| `return-status` / `mock-body` | 在本地应答，不联系服务器 |

- 面板中的**限速配置**（Slow 3G、Fast 3G、DSL、+1 s latency）都只需点一下；某一行的启用/停用复选框也会立即保存。表格中的其他修改在点击 **保存** 之前都是草稿。
- 每条已启用且匹配的规则都会按顺序生效。
- 在每个暂停点，重写都在断点之前执行，因此断点显示的是重写后的请求，而你在那里所做的编辑拥有最终决定权。
- 客户端一离开，`delay` 或 `bandwidth` 的等待就会结束，也不会为已离开的客户端向上游发送任何内容。
- 被规则修改过的请求会在详情面板中显示 **⇄ 规则：操作**。
- 如果在你打开面板之后有其他人（另一个标签页、脚本、智能体、对文件的编辑）修改了规则，保存会被拒绝，面板会提示重新加载。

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

Schema、规则如何组合，以及重写和断点的完整顺序：[`docs/rewrites.md`](../../rewrites.md)。API 为 `GET` / `PUT /api/rewrites`（[`docs/api.md`](../../api.md#rewrite-rules)）。

限速配置或规则也可以通过[快捷按钮](06-toolbox.md#快捷按钮)切换。
