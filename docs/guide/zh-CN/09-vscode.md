# VS Code

<!-- i18n-source: docs/guide/en/09-vscode.md sha256:af50a5b983c3 -->
> [!NOTE]
> 本文由 Claude 从英文翻译，内容以英文原文为准：[docs/guide/en/09-vscode.md](../en/09-vscode.md)（版本 `af50a5b983c3`，2026-12-21）。

适用于 VS Code 的 Peeling Machine 扩展可以启动一个实例或连接到正在运行的实例，在它自己的视图中列出并筛选请求，打开并重放请求，在浏览器中打开 GUI，还可以让调试会话和新终端经由代理并信任 CA。它自己的参考文档（包括每个设置和安全细节）见 [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md)。

## 安装

该扩展未上架 Marketplace；请从仓库构建（需要 Node 和 pnpm）：

```bash
cd vscode && pnpm install && pnpm run package      # peeling-machine.vsix
code --install-extension peeling-machine.vsix
```

它运行你 `PATH` 中的 `peeling-machine` 二进制文件，或 `peelingMachine.binaryPath` 指定的那个（[构建](01-install.md#构建)）。

## 启动、连接、停止

**Peeling Machine: 启动或连接**（也可以通过状态栏项和 Peeling Machine 视图）使用以下第一个有响应的实例：

1. `peelingMachine.addrFile` 所指地址文件对应的实例（你用 `run --addr-file` 启动的实例）；
2. 扩展启动的实例，无论是在这个还是另一个 VS Code 窗口中；
3. 使用默认地址 `127.0.0.1:8080` / `127.0.0.1:9090` 的实例（`peelingMachine.attachDefault`，默认开启）；
4. 否则它会启动一个：在空闲的 loopback 端口上运行 `peeling-machine run`，再加上 `peelingMachine.extraArgs`（例如 `["--store=sqlite"]`）。它的输出会进入 **Peeling Machine** 输出通道。

**停止** 会向扩展启动的实例发送 `SIGTERM`，使其干净地关闭：进行中的请求会完成，并写入 `--har` 文件。在 VS Code 之外启动的实例只会被断开连接，并继续运行。在没有 `SIGTERM` 的 Windows 上，扩展会以 `--exit-on-stdin-close` 启动实例，“停止”会关闭实例的输入，使其同样干净地关闭。由另一个 VS Code 窗口启动的实例在 Windows 上仍会被终止，且不会写入 HAR：请从那个窗口停止它，或者先从 GUI 导出 HAR。

`peelingMachine.autoStart` 会在 VS Code 启动时启动或连接。状态栏显示代理端口和请求数量。

## “请求”视图

最新的请求（`peelingMachine.listLimit`，默认 200），实时更新。

- 点击一个请求，会以只读文档的形式打开它：包含 header 和 body 的请求与响应（压缩的 body 已解码，JSON 已格式化，二进制以 hex dump 显示），或一个流的消息。仍在进行中的请求的文档会随之更新。
- **筛选**（漏斗图标，或 *Peeling Machine: 筛选请求…*）接受 GUI 的查询语法（[查询语法](04-finding.md#查询语法)），由服务器检查。GUI 的已保存筛选保存在浏览器中，在这里不可见。
- **重放**（在某一行上）经由代理重新发送请求；body 在捕获上限处被截断的请求会先询问。
- **在浏览器中打开 GUI** 会带着视图的筛选打开 GUI。GUI 不会嵌入 VS Code 标签页：API 的会话 cookie 在标签页的跨站框架中不起作用，而且扩展绝不会把 token 交给页面。

## 让调试会话和终端经由代理

默认关闭。用 *Peeling Machine: 切换调试会话是否经由代理*（`peelingMachine.routeDebugSessions`）开启，新终端则用针对它们的同一命令（`peelingMachine.routeTerminals`）。

这些变量就是 `peeling-machine env --shell json` 输出的变量（[变量](08-headless.md#变量)）：代理、`NO_PROXY` 和 CA。绝不包含 API token。

- **调试会话：** 实例运行期间，任何调试器的每个 `launch` 配置都会获得这些变量，合并到其环境中。配置自己设置的变量保留其值；`NO_PROXY` 条目会合并。`attach` 配置不受影响，带有 `"peelingMachine": false` 的配置也不受影响。
- **终端：** 实例运行期间，新的集成终端会获得这些变量。已经打开的终端保留它们的环境。
- 两者都会在实例停止时停止。`peelingMachine.proxyLoopback` 还会让 `localhost` / `127.0.0.1` 经由代理。

**复制代理环境变量…** 以某种 shell 的语法（sh、fish、PowerShell、dotenv、JSON）复制同样的变量，供 VS Code 之外的终端使用。**打开 CA 证书** 会打开、显示或复制 CA 的路径，以便把它安装到信任存储中。

## 安全

- 扩展在每次请求时从实例的 token 文件读取 API token，并且只把它发送给 loopback 上的 API，而且要在实例证明它持有 CA 的私钥之后。
- 只连接 loopback 实例，除非设置了 `peelingMachine.allowNonLoopback`。
- 选择二进制文件、其参数或实例的设置是机器范围的，因此工作区的 `.vscode/settings.json` 无法设置它们：打开一个仓库不会让扩展运行某个程序或把 token 发送到别处。

在与其他用户共享的机器上，请阅读 [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md#start-attach-stop) 中的说明。

## 语言

扩展支持哪些语言以及如何选择语言：[VS Code 中的语言](12-languages.md#vs-code)。
