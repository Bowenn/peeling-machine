# 存储、HAR 和 cURL

<!-- i18n-source: docs/guide/en/07-storage.md sha256:79ce11d2b0e7 -->
> [!NOTE]
> 本文由 Claude 从英文翻译，内容以英文原文为准：[docs/guide/en/07-storage.md](../en/07-storage.md)（版本 `79ce11d2b0e7`，2026-12-21）。

捕获保存在哪里（内存中，或一个重启后依然保留的 SQLite 文件中），如何把它们导出为 HAR 文件再导入回来，以及如何把一个请求复制为 `curl` 命令。

## 在内存中（默认）

默认情况下，捕获保存在一个环形缓冲区中，只保留最新的 `--buffer-size` 个请求（1000），进程退出时就会消失。工具栏中的 **清空** 会清空它。

## 用 SQLite 保留历史

使用 `--store=sqlite` 时，捕获会写入一个 SQLite 数据库（`~/.peeling-machine/captures.db`，或 `--store-path`），重启后依然存在：

```bash
peeling-machine --store=sqlite                                   # keep a week, at most 100 000 exchanges
peeling-machine --store=sqlite --store-max-age 24h --store-max-rows 0
```

- **保留策略** 在每批写入后以及每分钟运行一次：`--store-max-rows` 保留最新的 N 个（默认 100 000，`0`：不限），`--store-max-age` 删除开始时间早于该时长的请求（默认 `168h`，即一周；`0`：永久保留）。
- **清空**（`DELETE /api/exchanges`）也会删除数据库中的所有内容。
- **流量永远不会被磁盘拖慢。** 请求在进行中时保存在内存里（因此进行中和已暂停的请求照常显示），完成后分批写入。如果磁盘跟不上，最多 10 000 个已完成的请求（256 MiB）会在内存中排队；超过后最早排队的请求会被丢弃，并给出警告。进程停止时仍在进行中的请求不会被保存。
- 它仍然是单个二进制文件：SQLite 引擎是纯 Go 实现，不需要 C 编译器。
- GUI、API、MCP 工具和 VS Code 扩展在两种存储下的使用方式相同。搜索在服务器上运行，因此 GUI 的 **加载更早的** 行（[更早的请求](04-finding.md#更早的请求)）和 AI 智能体都能访问全部历史。
- 不支持从内存环形缓冲区迁移到 SQLite。

**数据库中是解密后的流量**，未加密，其中包括 cookie 和 `Authorization` header：参见[保存流量的文件](11-security.md#保存流量的文件)。

## HAR

HAR（[1.2](http://www.softwareishard.com/blog/har-12-spec/)）是浏览器开发者工具读写的文件格式。

- 工具栏中的 **⤓ HAR** 会下载匹配当前筛选的请求。服务器会应用整个筛选，包括查询语法，因此文件中包含列表所显示的内容（以及列表尚未加载的更早的匹配项）。较大的 SQLite 历史以流式方式输出，而不是一次性加载。
- **⤒ 导入** 会把 HAR 文件中的条目作为新请求加入，标记为 `imported`，并分配新的 id。它们会实时出现，使用 `--store=sqlite` 时会像捕获一样被保存（保留策略按它们原来的日期生效）。限制：256 MiB、100 000 个条目；非 HTTP 条目（`data:`、没有帧的 `ws:` 条目）会被跳过并报告。
- WebSocket 的写入（和读回）方式与 Chrome 开发者工具相同：一个 `wss://` 条目，其帧放在 `_webSocketMessages` 中。原始 TCP 和 UDP 请求没有可描述的 HTTP，因此不会写入文件；下载响应的 `X-Skipped-Count` header 和文件的注释会说明数量。
- 文件中的 body 是解码后的（gzip 等压缩已还原），二进制 body 使用 base64，被截断的捕获会被标记（`_truncated` 加一条注释）。

在脚本中：

```bash
TOKEN=$(peeling-machine api token)
curl -H "Authorization: Bearer $TOKEN" -o errors.har 'http://127.0.0.1:9090/api/export.har?status_min=500'
curl -H "Authorization: Bearer $TOKEN" --data-binary @errors.har http://127.0.0.1:9090/api/import.har
```

导出接受与搜索相同的筛选参数；详情见 [`docs/api.md`](../../api.md#har)。若要在一次运行结束时不通过 GUI 得到 HAR 文件，请使用 `--har`（[CI 和无界面使用](08-headless.md)）。

## 复制为 cURL

详情面板中的 **复制为 cURL** 会把请求复制为一条 bash / zsh 命令：方法、URL、header（不含逐跳 header、`Content-Length` 和 `Host`）以及 body，并经过引号处理，使引号和换行得以保留。

- 二进制 body 通过 `printf` 管道输入。
- 超过 64 KiB 的 body 改为从 `body.bin` 读取，按钮的提示会说明这一点，对被截断的 body 也是如此。

要再次经由代理发送它，请加上：

```bash
-x http://127.0.0.1:8080 --cacert "$(peeling-machine ca export)"
```
