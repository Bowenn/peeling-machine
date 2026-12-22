# peeling-machine

[English](README.md) | 简体中文 | [日本語](README.ja.md) | [한국어](README.ko.md) | [Español](README.es.md)

<!-- i18n-source: README.md sha256:5447324c53f6 -->
> [!NOTE]
> 本文由 Claude 从英文翻译，内容以英文原文为准：[README.md](README.md)（版本 `5447324c53f6`，2026-12-21）。

Peeling Machine 是一款用于捕获和检查本地 HTTP/HTTPS 网络流量的开发者工具。它作为本地 MITM 代理运行，使用自己的证书颁发机构（CA），拦截、解密并记录来自浏览器和移动设备的请求，方便调试 API 和分析网络。

它是一个自包含的 Go 二进制文件，内嵌 React GUI，在浏览器中使用。除 HTTP 外，它还记录 WebSocket、原始 TCP 流和 UDP 数据报；它能重放、暂停和重写流量；它还能在 CI 中无界面运行、在 VS Code 中使用，并通过 MCP 供 AI 智能体使用。

**详细内容见[用户指南](docs/guide/zh-CN/README.md)**；本页只是概览。

## 安装

从 [GitHub Releases](https://github.com/Bowenn/peeling-machine/releases) 下载适合你系统的压缩包，用 `checksums.txt` 校验它，然后把二进制文件放到你的 `PATH` 中：

```bash
# macOS on Apple silicon; the guide lists the other archives
shasum -a 256 --ignore-missing -c checksums.txt
mkdir peeling-machine && tar -xzf peeling-machine_0.1.0_darwin_arm64.tar.gz -C peeling-machine
install -m 0755 peeling-machine/peeling-machine ~/.local/bin/
peeling-machine version
```

这些二进制文件目前还没有签名，所以 macOS 和 Windows 在首次运行前会询问：见 [macOS](docs/guide/zh-CN/01-install.md#在-macos-上允许未签名的二进制文件) 和 [Windows](docs/guide/zh-CN/01-install.md#windows-上的-smartscreen)。

如果要改为从源码构建，需要 Go 1.26.2+（`go.mod` 中的版本）；构建 GUI 还需要 Node 20.19+ 或 22.12+ 以及 [pnpm](https://pnpm.io)。

```bash
# Build the React GUI once (produces web/dist, which the Go binary embeds).
cd web && pnpm install && pnpm run build && cd ..

# Build the binary and put it on your PATH.
go build -o ~/.local/bin/peeling-machine ./cmd/peeling-machine
```

在仓库中，凡是本页写 `peeling-machine` 的地方都可以用 `go run ./cmd/peeling-machine` 代替。更多内容见[安装与首次运行](docs/guide/zh-CN/01-install.md)。

## 快速开始

```bash
# Run (proxy on 127.0.0.1:8080, API + GUI on 127.0.0.1:9090, CA and API token stored in ~/.peeling-machine)
peeling-machine

# Open the GUI (no token to paste: the page gives this machine's browser a session cookie)
open http://127.0.0.1:9090/

# Print the root CA path so you can install it into your OS / browser trust store
peeling-machine ca export

# Send a request through the proxy
curl --cacert "$(peeling-machine ca export)" -x http://127.0.0.1:8080 https://example.com/
```

在 macOS、Windows、Linux、Firefox 和手机上信任 CA，以及之后将其移除：见[信任 CA](docs/guide/zh-CN/01-install.md#信任-ca)。请先阅读[安全](#安全)。浏览器请将 HTTP/HTTPS 代理设为 `127.0.0.1:8080`；shell 请使用 `eval "$(peeling-machine env)"`（[捕获流量](docs/guide/zh-CN/02-capturing.md)）。

## 功能

- **HTTP 和 HTTPS**：在流式传输的同时捕获完整的 header 和 body；转发的 body 从不截断，保存的副本上限为 1 MiB（[捕获流量](docs/guide/zh-CN/02-capturing.md)）。
- 同一端口上的 **SOCKS5**、逐帧记录的 **WebSocket**、**原始 TCP** 流、**UDP** 数据报，以及为固定证书的应用提供的 **TLS 透传**（[记录哪些内容](docs/guide/zh-CN/02-capturing.md#记录哪些内容)）。
- **手机配对**：一个包含二维码、CA 指纹和各平台步骤的页面（[手机和其他设备](docs/guide/zh-CN/02-capturing.md#手机和其他设备)）。
- **上游代理**：经由 HTTP 或 SOCKS5 代理链式转发，或按规则文件逐 host 转发（[经由另一个代理](docs/guide/zh-CN/02-capturing.md#经由另一个代理)）。
- **三种视图**：列表、时间线和域名，流量到达时实时更新（[视图](docs/guide/zh-CN/03-reading.md#视图)）。
- **Body 查看器**：JSON 树、server-sent events、媒体、文本、hex；压缩的 body 会被解码（[Body 查看器](docs/guide/zh-CN/03-reading.md#body-查看器)）。
- **协议解码器**：根据 JSON 文件将自定义 TCP 协议拆分为帧和字段（[解码帧](docs/guide/zh-CN/03-reading.md#解码帧)）。
- **筛选**：点选标签或输入查询（`host:*.api.dev status:5xx method:POST`），可作为链接分享、按名称保存，并可向前翻阅更早的历史（[查找请求](docs/guide/zh-CN/04-finding.md)）。
- **重放**任意请求，原样或编辑后（[重放](docs/guide/zh-CN/05-changing.md#重放)）。
- **断点**：暂停请求或响应，编辑它们，并按你选择的顺序放行以复现竞态（[断点](docs/guide/zh-CN/05-changing.md#断点)）。
- **重写规则与限速**：修改 header、重定向、模拟响应、增加延迟、限制带宽（[重写规则与限速](docs/guide/zh-CN/05-changing.md#重写规则与限速)）。
- **工具箱**：在页面内进行 base64 / URL / hex、JWT 和时间戳解码；两个请求的**对比**；**快捷按钮**（[工具箱、对比和快捷按钮](docs/guide/zh-CN/06-toolbox.md)）。
- **SQLite 历史**：跨重启保留，并支持保留策略（[用 SQLite 保留历史](docs/guide/zh-CN/07-storage.md#用-sqlite-保留历史)）。
- **HAR** 导出与导入，**复制为 cURL**（[HAR](docs/guide/zh-CN/07-storage.md#har)、[复制为 cURL](docs/guide/zh-CN/07-storage.md#复制为-curl)）。
- **无界面与 CI**：`peeling-machine record --har traffic.har -- npm test`、`env`、容器镜像（[CI 和无界面使用](docs/guide/zh-CN/08-headless.md)）。
- **VS Code 扩展**：启动或连接、浏览和重放请求、让调试会话和终端经由代理（[VS Code](docs/guide/zh-CN/09-vscode.md)）。
- **AI 智能体（MCP）**：默认只读，写入工具需要开关启用，密钥会被脱敏（[AI 智能体](docs/guide/zh-CN/10-mcp.md)）。
- **语言**：GUI、配对页面和扩展提供英语、简体中文、日语、韩语和西班牙语，还可以从文件夹加载你自己的语言（[语言](docs/guide/zh-CN/12-languages.md)）。

仍在计划中的内容：见路线图 [`docs/plan.md`](docs/plan.md)。

## 安全

Peeling Machine 的根 CA 是一种**攻击原语**：信任它的设备会接受此进程为**任意** host 名伪造的证书。要点如下（详见[安全与故障排除](docs/guide/zh-CN/11-security.md)）：

- **只在你自己的设备上安装 CA，并在用完后将其移除**（[移除 CA](docs/guide/zh-CN/01-install.md#移除-ca)）。它的私钥是 `~/.peeling-machine/ca.key`。
- **默认仅限 loopback。** 两个端口都监听在 `127.0.0.1`。将它们绑定到你的网络（`--proxy-addr 0.0.0.0:8080 --api-addr 0.0.0.0:9090`，供手机使用）需要显式开启，会打印一条 `WARN:`，并使代理端口成为该网络上的开放代理（[在共享网络上](docs/guide/zh-CN/11-security.md#在共享网络上)）。
- **API 需要 token**（`~/.peeling-machine/api-token`、`peeling-machine api token`），`/api/ca` 和 `/api/health` 除外。本机的浏览器改为获得一个会话 cookie；其他设备需打开一次 `peeling-machine api url` 链接（[API 访问](docs/guide/zh-CN/11-security.md#api-访问)）。
- **捕获内容是解密后的流量。** `--store=sqlite` 数据库和 HAR 文件以明文保存 cookie 和 `Authorization` header（[保存流量的文件](docs/guide/zh-CN/11-security.md#保存流量的文件)）。

## 文档

- [用户指南](docs/guide/zh-CN/README.md)：安装、捕获、查看、查找、修改流量、CI、VS Code、MCP、安全、语言。
- 开发者文档（英文）：[`docs/api.md`](docs/api.md)（API 契约）、[`docs/ci.md`](docs/ci.md)（无界面与 CI）、[`docs/mcp.md`](docs/mcp.md)（MCP 工具）、[`docs/rewrites.md`](docs/rewrites.md)（重写规则）、[`docs/proxies.md`](docs/proxies.md)（上游规则）、[`docs/protocols.md`](docs/protocols.md)（协议解码器）、[`vscode/README.md`](vscode/README.md)（扩展）。
- [`docs/plan.md`](docs/plan.md)（路线图）和 [`CLAUDE.md`](CLAUDE.md)（架构说明与不变量）。

## 开发

```bash
go build ./...
go test -race ./...                                    # full Go suite (keep it race-clean)
go test ./internal/proxy -run TestHTTPSConnectIntercept  # one test
go vet ./...

cd web && pnpm run dev       # GUI dev loop: Vite on :5173, /api proxied to the Go server on 127.0.0.1:9090
cd web && pnpm test          # GUI unit tests (Vitest)

cd vscode && pnpm install && pnpm test    # VS Code extension: type-check + unit tests (Vitest)
cd vscode && pnpm run test:integration    # ...in VS Code against a freshly built binary (opens a window)
cd vscode && pnpm run package             # peeling-machine.vsix
```

- 仓库附带一个占位文件 `web/dist/index.html`，使 `go build ./...` 在第一次 `pnpm run build` 之前也能成功。构建会覆盖它：提交前请运行 `git checkout web/dist/index.html`，并在每次构建 GUI 后重新构建 Go 二进制文件以嵌入新的 bundle。
- Vite 开发服务器将 `/api/*` 代理到 `127.0.0.1:9090`，并把 `~/.peeling-machine/api-token` 中的 API token 作为 bearer header 添加，因此 Go 二进制文件和 `pnpm run dev` 可以并行运行，无需粘贴任何内容。使用非默认的 `--ca-dir` 或 `--api-addr` 时，请为 Vite 设置 `PEELING_MACHINE_CA_DIR` / `PEELING_MACHINE_API_URL`（例如 `http://127.0.0.1:19090`）。只有 Vite 和 `peeling-machine mcp` 读取这些变量。

两个监听端口，一个进程：`127.0.0.1:8080` 是代理（HTTP 和 SOCKS5，按第一个字节区分；`CONNECT` 隧道按其开头的字节分流到 TLS 拦截、普通 HTTP 或原始流），`127.0.0.1:9090` 提供 API 和 GUI，因此代理端口只会说代理协议。

```
cmd/peeling-machine   CLI entrypoint and wiring; record, env, the instance lifecycle (free ports, HAR on exit)
internal/ca           root CA generate-or-load + on-demand leaf certs
internal/proxy        HTTP + HTTPS MITM proxy, SOCKS5, tunnels, raw TCP / UDP / WebSocket capture, TLS passthrough, pause points
internal/breakpoint   breakpoint rules and the hold queue
internal/rewrite      rewrite rules, the bandwidth throttle, the rules file
internal/decode       protocol decoders for raw TCP streams
internal/filewatch    poll-based hot reload of the rules, passthrough and protocols files
internal/transport    pluggable upstream (direct, HTTP / SOCKS5 chains, per-host rules)
internal/capture      Store interface: in-memory ring or SQLite, search, fan-out of exchanges
internal/api          REST + SSE API, HAR export / import, pairing pages; serves the embedded GUI
internal/har          HAR 1.2 conversion, streaming writer, structure check
internal/mcp          MCP server, a client of the API
internal/proxyenv     the address file, the proxy / CA variables, the CA bundle
internal/config       flag defaults
web/                  Vite + React + TypeScript GUI; web/dist is //go:embed-ed
vscode/               VS Code extension (its own pnpm project)
docs/guide/           the user guide
Dockerfile            multi-stage build of a minimal, non-root image
```

## 许可证

见 [`LICENSE`](LICENSE)。
