# 查找请求

<!-- i18n-source: docs/guide/en/04-finding.md sha256:21fdea2d862b -->
> [!NOTE]
> 本文由 Claude 从英文翻译，内容以英文原文为准：[docs/guide/en/04-finding.md](../en/04-finding.md)（版本 `21fdea2d862b`，2026-12-21）。

工具栏下方的筛选栏会把每种视图缩小到你关心的请求。本章介绍筛选标签、输入式查询语法、分享和保存筛选，以及用同一筛选向前翻阅更早的历史。

## 筛选栏

点击标签（方法、`2xx` … `5xx`、进行中 / 已暂停 / 已完成、有 body、仅错误，以及出现非 HTTP 流量后的类型），输入 host glob 或路径，选择时间窗口，或输入查询。标签和查询保持同步：点击标签会重写查询，编辑查询会更新标签。按 `/` 跳到查询框，按 `Esc` 清除它。

## 查询语法

| 查询 | 匹配 |
| --- | --- |
| `host:*.api.dev,localhost:3000` | host glob，不区分大小写：`*.api.dev` 只匹配子域名，`*api.dev` 也包括 `api.dev`；带端口的模式匹配 `host:port`；`[...]` 字符类遵循 Go 的 `path.Match`（只有 `^` 表示取反） |
| `method:POST,PUT` | 这些方法中的任意一个 |
| `status:5xx,404,400-403` | 一个类别、一个确切的状态码或一个范围；还没有响应的请求永远不匹配 |
| `path:/users` | 路径和查询字符串包含此内容（不区分大小写） |
| `type:json` | 响应的 `Content-Type` 包含此内容 |
| `state:live,held,done`（或 `is:held`） | `live` 指尚未完成的任何请求：等待中、接收中或在断点处暂停 |
| `is:error` | 上游往返失败 |
| `has:body` | 捕获到了响应 body |
| `kind:ws,tcp` | 请求类型：`http`、`ws`、`tcp`、`udp` |
| `last:5m`、`since:2026-12-12T21:00:00Z`、`until:…` | 时间窗口（`s`、`m`、`h`、`d`，最多 `36500d`；RFC 3339，`until` 不含端点） |
| 其他任何词 | host、路径或状态码包含它 |

- 一个条件内的逗号表示 OR；分开的多个条件表示 AND：`host:*.api.dev status:5xx method:POST`。
- 包含空格的值要加引号：`path:"a b"`。
- 无法解析的条件会以红色下划线标出并被忽略。
- 字段名称和含义与 MCP 服务器的一致（`path_contains:`、`content_type:`、`errored_only:true`、`last_seconds:300` 也可以使用），因此你在这里构建的筛选在智能体那里描述的是同样的请求。

服务器理解同样的语法：API 的 `query` 参数、MCP 工具的 `query` 字段和 VS Code 扩展的筛选都原样接受它。在这里输入的搜索可以直接交给智能体或 `curl`：

```bash
curl -G -H "Authorization: Bearer $(peeling-machine api token)" \
     --data-urlencode 'query=host:*.api.dev status:5xx' \
     http://127.0.0.1:9090/api/exchanges
```

查询关键字（`host:`、`status:`……）是语法的一部分，无论 GUI 使用哪种语言都保持英文。

## 分享和保存筛选

查询保存在页面 URL 中（`/?q=status%3A5xx`）：复制地址栏，或使用 **★ 已保存 → 复制链接** 来分享一个视图。**★ 已保存** 还会列出最近的搜索，并允许你以一个名称保存当前筛选。两者都保存在此浏览器的 `localStorage` 中，因此另一个浏览器（或 VS Code 扩展）看不到它们。已保存的筛选还可以变成一个[快捷按钮](06-toolbox.md#快捷按钮)。

## 更早的请求

GUI 启动时加载最新的 500 个请求以及实时流量，并保留其中最新的 1000 个。每种视图底部的一行会显示有多少更早的请求匹配当前筛选（`显示 500 / 1,500 个 · 历史中还有 1,000 个更早的匹配`）；**加载更早的 200 个** 会按筛选从服务器的搜索中获取下一页。

- 使用 `--store=sqlite` 时，你可以向前翻阅整个已保存的历史（[用 SQLite 保留历史](07-storage.md#用-sqlite-保留历史)）。使用默认的内存存储时，这一行会说明环形缓冲区之外没有更早的记录。
- 更早的页面与实时列表分开保存：实时流量永远不会把它们挤出去，两者之间也不会缺失任何内容。
- 更改筛选或按下 **清空** 会丢弃它们。

列表和更早的页面不含 body；当你打开所选请求时，详情面板会获取它的 body。
