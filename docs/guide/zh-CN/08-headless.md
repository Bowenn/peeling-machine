# CI 和无界面使用

<!-- i18n-source: docs/guide/en/08-headless.md sha256:413ce59dc707 -->
> [!NOTE]
> 本文由 Claude 从英文翻译，内容以英文原文为准：[docs/guide/en/08-headless.md](../en/08-headless.md)（版本 `413ce59dc707`，2026-12-21）。

Peeling Machine 也可以不带 GUI 运行：包装一条测试命令并保留其流量的 HAR 文件，在 CI 任务中于空闲端口上运行一个长期实例，为任意 shell 输出代理变量，构建容器镜像，或通过脚本调用 API。完整参考（信号、关闭顺序、地址文件、每个变量、需要额外设置的运行时、GitHub Actions 示例）见 [`docs/ci.md`](../../ci.md)。

## 记录一条命令

```bash
peeling-machine record --ephemeral-ca --har artifacts/traffic.har -- npm test
```

`record`：

1. 在空闲的 loopback 端口（`127.0.0.1:0`）上启动代理和 API；
2. 设置好[代理和 CA 变量](#变量)后运行命令；
3. 把 `SIGTERM`、`SIGHUP`、`SIGINT` 和 `SIGQUIT` 转发给命令，并一直记录到它退出，因此测试运行器清理阶段的流量也会被捕获；
4. 停止代理（进行中的请求会完成，打开的流记录为已切断），写入 HAR，向 stderr 输出摘要，并删除它创建的内容；
5. 以命令的退出码退出。

无论命令结果如何，HAR 都会被写入，命令失败或无法启动时也是如此。没有 `--har`（也没有 `--store=sqlite`）时什么都不会保留；摘要仍会说明经过了哪些流量：

```text
peeling-machine: 12 exchanges (10 2xx, 1 4xx, 1 failed, 2 tcp); HAR out.har (11 entries)
```

`run` 接受的所有参数也都适用于 `record`（`--store=sqlite --store-path …`、`--rewrites`、`--tls-passthrough`、`--upstream-http` 等）。`record` 自己的参数（`peeling-machine record --help`）：

| 参数 | 默认值 | 用途 |
| --- | --- | --- |
| `--har` | *（无）* | 命令退出时把 HTTP 和 WebSocket 请求写入这个 HAR 文件（`0600`，在 Windows 上为所在文件夹的权限；绝不会只写一半） |
| `--ephemeral-ca` | 关 | 在临时目录中生成新的 CA 和 API token，退出时删除。与 `--store=sqlite` 一起使用时，也要指定 `--store-path` |
| `--addr-file` | *（无）* | 开始监听后把绑定的地址以 JSON 写入；退出时删除 |
| `--no-api` | 关 | 命令运行期间不提供 API（也没有 GUI） |
| `--proxy-loopback` | 关 | 命令的 loopback 流量也经由代理（默认 `localhost`、`127.0.0.1` 和 `::1` 会放入 `NO_PROXY`） |
| `--with-token` | 关 | 以 `PEELING_MACHINE_API_TOKEN` 把 API token 传给命令 |
| `--summary` | 开 | 在 stderr 输出摘要行 |

`--` 结束 `record` 的参数；命令不以 `-` 开头时可以省略。

| 退出码 | 含义 |
| --- | --- |
| 命令的退出码 | 命令已运行；被信号终止的命令给出 `128 + signal` |
| `125` | `record` 本身失败：参数错误、无法绑定端口，或命令成功后无法写入 HAR |
| `126` | 找到了命令但无法运行 |
| `127` | 找不到命令 |

在终端中按下的 `Ctrl-C` 已经会传给命令，因此 `record` 不会再发送一次；在 Windows 上它同样会传给命令。在 Windows 上关闭控制台窗口仍会写入 HAR：Windows 只留出大约 5 秒，因此 `record` 会给命令片刻时间，然后结束它（[在 Windows 上停止](#在-windows-上停止)）。命令启动的容器（`docker run`、Testcontainers）不会继承这些变量：参见 [`docs/ci.md`](../../ci.md#capturing-what-the-command-does-in-containers-it-starts)。

## 长期运行的实例

当流量不属于单条命令时（一个服务、一个任务的多个步骤），运行一个实例，直到通知它停止：

```bash
# A long-running instance on free ports: the address file appears once it listens
peeling-machine run --ephemeral-ca --proxy-addr 127.0.0.1:0 --api-addr 127.0.0.1:0 \
  --addr-file pm.json --har traffic.har --summary &
until [ -s pm.json ]; do sleep 0.2; done
eval "$(peeling-machine env --addr-file pm.json)"   # route this shell through it
./integration-tests.sh
kill -TERM %1                                       # finishes in-flight requests, writes traffic.har
```

- 端口 `0` 会选择一个空闲端口。**地址文件**（`--addr-file`）说明选中了哪些端口，并包含 URL、CA 路径和进程 id；绝不包含 token。`--addr-file -` 改为在 stdout 上把它输出为一行 JSON。其格式：[`docs/ci.md`](../../ci.md#the-address-file)。被直接强制结束的实例无法删除这个文件，所以它描述的实例可能已经不在了：信任它之前，先检查其中的 `pid` 是否仍在运行，或者让 `peeling-machine env --addr-file` 替你连一下代理。下次用同一个 `--addr-file` 启动时会替换它。
- 收到 `SIGTERM` / `SIGINT` 时，进行中的请求会完成（最多 5 秒），空闲的隧道会关闭，打开的流会被切断并记录为已切断（`cut: the proxy shut down`），然后写入 HAR、输出摘要并关闭存储。地址文件和临时 CA 目录最后删除。

### 在 Windows 上停止

Windows 没有可以发送的 `SIGTERM`。干净的停止方式是在实例的控制台中按 `Ctrl+C`，或者关闭该控制台窗口（此时 Windows 只留出大约 5 秒，因此进行中的请求只有 1 秒而不是 5 秒）。`Stop-Process`、`taskkill /F` 和任务管理器会立即结束进程：不会写入 HAR，地址文件也会留下。以这种方式留下的临时 CA 目录（`%TEMP%\peeling-machine-ca-*`，其中有 CA 私钥和 API token）会在下一次任意实例启动时删除。

启动实例的程序如果以 `--exit-on-stdin-close` 启动实例并把管道作为其 stdin，就可以通过关闭它的标准输入来干净地停止它。在 Node 中：

```js
const { spawn } = require('node:child_process');
const pm = spawn('peeling-machine', ['run', '--har', 'traffic.har', '--exit-on-stdin-close'],
  { stdio: ['pipe', 'inherit', 'inherit'] });
// ... later: a clean stop, traffic.har is written
pm.stdin.end();
```

写入管道的内容都会被忽略；实例在读到末尾时停止，因此已经处于末尾的 stdin（`NUL`、`/dev/null`）会让它立即停止。这个参数在所有系统上都有效。VS Code 扩展在 Windows 上就是这样停止它的实例的。

## 变量

`peeling-machine env` 输出让 shell 或任意程序经由某个运行中实例的变量；`record` 为它的命令设置的也是这些变量。

```bash
eval "$(peeling-machine env)"                                 # sh, bash, zsh: the default instance
peeling-machine env --shell fish | source                     # fish
peeling-machine env --shell powershell | Invoke-Expression    # PowerShell
peeling-machine env --addr-file pm.json --shell dotenv >> "$GITHUB_ENV"
peeling-machine env --addr-file pm.json --shell json          # {"HTTP_PROXY": "...", ...}
eval "$(peeling-machine env --unset)"                         # remove them again
```

- **代理：** `HTTP_PROXY`、`HTTPS_PROXY`、`ALL_PROXY`，大写和小写各一份，全部是 `http://`；`NODE_USE_ENV_PROXY=1`（Node 22.21+ / 24+）。
- **CA：** `NODE_EXTRA_CA_CERTS` 和 `DENO_CERT` 指向 `ca.crt`（添加到运行时自己的根证书中）。`SSL_CERT_FILE`、`REQUESTS_CA_BUNDLE`、`CURL_CA_BUNDLE`、`GIT_SSL_CAINFO`、`AWS_CA_BUNDLE` 和 `CARGO_HTTP_CAINFO` 会替换信任存储，因此它们指向 `ca-bundle.pem`：系统的根证书加上代理的 CA，这样不经由代理访问的 host 仍能通过验证。在 Windows 上，根证书来自证书存储（受信任的根证书颁发机构和第三方根证书颁发机构）。
- **`NO_PROXY`：** 你自己的条目，然后是 `localhost,127.0.0.1,::1`，除非使用 `--proxy-loopback`。
- **Peeling Machine：** `PEELING_MACHINE_CA_DIR`、`PEELING_MACHINE_API_URL`；`PEELING_MACHINE_API_TOKEN` 仅在使用 `--with-token` 时提供。

`env` 通过 `--addr-file` 找到实例，否则通过 `--proxy-addr`、`--api-addr` 和 `--ca-dir`（`run` 的默认值）。代理地址上没有任何程序监听时它会失败（`--no-check` 跳过这项检查）。

macOS / Windows 上的 Go 和 .NET、Java，以及 22.21 之前的 Node，仅靠变量还不够：参见 [`docs/ci.md`](../../ci.md#runtimes-that-need-more)。每个变量及其读取方：[`docs/ci.md`](../../ci.md#the-variables)。

## 容器镜像

```bash
docker build -t peeling-machine .
docker run --rm --name pm -p 127.0.0.1:8080:8080 -p 127.0.0.1:9090:9090 peeling-machine
```

镜像基于 distroless，以非 root 用户运行。它的默认命令在容器内监听 `0.0.0.0:8080` / `:9090`，把 CA 和 token 保存在 `/data` 中，并在 `docker stop` 时写入 `/data/capture.har`。不提供已发布的镜像；请自行构建。如何取出 CA 和 HAR，以及如何把它作为 CI 服务容器运行：[`docs/ci.md`](../../ci.md#container-image)。

## 通过脚本调用 API

GUI 所做的一切都通过 API 端口上的 API 完成，因此脚本也能做到。除 `/api/ca` 和 `/api/health` 之外，每个 `/api/*` 路由都需要 token：

```bash
TOKEN=$(peeling-machine api token)

# Search: 5xx from *.api.dev in the last hour, ten at a time
curl -H "Authorization: Bearer $TOKEN" \
  'http://127.0.0.1:9090/api/exchanges?host=*.api.dev&status_min=500&status_max=599&last_seconds=3600&limit=10'

# Follow new traffic live (Server-Sent Events):
curl -N -H "Authorization: Bearer $TOKEN" http://127.0.0.1:9090/api/stream

# ...including exchanges still in flight:
curl -N -H "Authorization: Bearer $TOKEN" 'http://127.0.0.1:9090/api/stream?live=1'
```

用于搜索、重放、断点、重写规则、协议解码器和 HAR 文件的端点及其参数和响应，见 [`docs/api.md`](../../api.md)。
