# 安装与首次运行

<!-- i18n-source: docs/guide/en/01-install.md sha256:56b332856a56 -->
> [!NOTE]
> 本文由 Claude 从英文翻译，内容以英文原文为准：[docs/guide/en/01-install.md](../en/01-install.md)（版本 `56b332856a56`，2026-12-21）。

本章介绍如何安装（下载发布版本，或从源码构建）、运行 Peeling Machine 并让你的电脑信任它：它打开的两个端口、它用来解密 HTTPS 的根证书（CA）、如何在各个系统和浏览器上信任这个 CA，以及如何再将其移除。本章最后列出所有命令行参数。

## 下载发布版本

[GitHub Releases](https://github.com/Bowenn/peeling-machine/releases) 上的每个发布版本都为每个平台提供一个压缩包。里面的二进制文件就是整个应用，GUI 也包含在内：无需安装其他任何东西。

| 系统 | 压缩包 |
| --- | --- |
| macOS，Apple 芯片 | `peeling-machine_<version>_darwin_arm64.tar.gz` |
| macOS，Intel | `peeling-machine_<version>_darwin_amd64.tar.gz` |
| Linux，x86-64 | `peeling-machine_<version>_linux_amd64.tar.gz` |
| Linux，ARM64 | `peeling-machine_<version>_linux_arm64.tar.gz` |
| Windows，x64 | `peeling-machine_<version>_windows_amd64.zip` |
| Windows，ARM64 | `peeling-machine_<version>_windows_arm64.zip` |

每个压缩包包含 `peeling-machine` 二进制文件（Windows 上是 `peeling-machine.exe`）、一个简短的 `README.txt`、`LICENSE` 和 `THIRD_PARTY_NOTICES.txt`（二进制文件中内置的 Go 和 JavaScript 代码的许可证）。从同一个发布版本下载你的压缩包和 `checksums.txt`。

### 校验下载的文件

`checksums.txt` 列出了每个压缩包的 SHA-256 校验和。在下载所在的文件夹中：

```bash
# macOS
shasum -a 256 --ignore-missing -c checksums.txt

# Linux
sha256sum --ignore-missing -c checksums.txt
```

你的压缩包应显示为 `OK`。在 Windows 上，在 PowerShell 中打印校验和，并与 `checksums.txt` 中该压缩包的那一行比较：

```powershell
Get-FileHash .\peeling-machine_0.1.0_windows_amd64.zip -Algorithm SHA256
```

校验和一致，说明下载完整，并且就是该发布版本发布的文件。校验和来自同一个页面，因此无法证明是谁构建了它：这些二进制文件目前还没有签名。

### 放到 PATH 中

压缩包内没有文件夹，所以请解压到一个文件夹中。在 macOS 和 Linux 上（换成你的压缩包名称）：

```bash
mkdir peeling-machine && tar -xzf peeling-machine_0.1.0_darwin_arm64.tar.gz -C peeling-machine
mkdir -p ~/.local/bin && install -m 0755 peeling-machine/peeling-machine ~/.local/bin/
peeling-machine version
```

如果 `~/.local/bin` 还不在你的 `PATH` 中，请把 `export PATH="$HOME/.local/bin:$PATH"` 加入你的 shell 配置文件（`~/.zshrc`、`~/.bashrc`），或者改用 `sudo` 安装到 `/usr/local/bin`。

在 Windows 上，解压 zip（右键 → **全部解压缩**），然后在解压出的文件夹中打开 PowerShell：

```powershell
$dir = "$env:LOCALAPPDATA\Programs\peeling-machine"
New-Item -ItemType Directory -Force $dir | Out-Null
Copy-Item .\peeling-machine.exe $dir
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$dir", "User")
```

打开一个新的终端，让它读取新的 `Path`，然后运行 `peeling-machine version`。它会打印版本、commit 和构建日期。

### 在 macOS 上允许未签名的二进制文件

发布的二进制文件目前还没有经过 Apple 签名或公证。macOS 会把用浏览器下载的文件标记为隔离，并拒绝运行它无法验证的隔离二进制文件（“Apple 无法验证“peeling-machine”是否包含恶意软件”）。移除一次这个标记即可：

```bash
xattr -d com.apple.quarantine ~/.local/bin/peeling-machine
```

（出现 `No such xattr` 表示原本就没有标记：例如用 `curl` 下载的压缩包不会被隔离。）或者先运行一次，关闭对话框，打开“系统设置”→ **隐私与安全性**，在关于 `peeling-machine` 的提示旁点击 **仍要打开**；下次运行时 macOS 还会再确认一次。在 macOS 14 及更早版本上，在访达中按住 Control 点按该二进制文件 → **打开** → **打开**，效果相同。

### Windows 上的 SmartScreen

Windows 可能会用“Windows 已保护你的电脑”拦截从互联网下载的未签名程序。点击 **更多信息**，然后点击 **仍要运行**。要避免这个提示，请在解压之前解除 zip 的锁定：右键点击它 → **属性** → 勾选 **解除锁定** → **确定**，或者在 PowerShell 中：

```powershell
Unblock-File .\peeling-machine_0.1.0_windows_amd64.zip
```

## 要求

如果不下载发布版本，而是从源码构建：

- Go 1.26.2 或更新版本（`go.mod` 中的版本）。
- GUI 需要构建一次：Node 20.19+ 或 22.12+，以及 [pnpm](https://pnpm.io)。

## 构建

在仓库的克隆中：

```bash
# Build the React GUI once (produces web/dist, which the Go binary embeds).
cd web && pnpm install && pnpm run build && cd ..

# Build the single self-contained Go binary.
go build ./...
```

GUI 嵌入在二进制文件中，所以构建产物只有一个文件，无需安装其他任何东西。没有构建 GUI 时，二进制文件仍然可以工作，但浏览器会显示一个页面，提示 GUI 尚未构建；每次构建 GUI 后，请重新构建 Go 二进制文件以包含新的 bundle。

要让 `peeling-machine` 位于你的 `PATH` 中（VS Code 扩展、MCP 客户端和本指南中的命令都期望它在那里）：

```bash
go build -o ~/.local/bin/peeling-machine ./cmd/peeling-machine
```

在仓库中，凡是本指南写 `peeling-machine` 的地方都可以用 `go run ./cmd/peeling-machine` 代替。

## 首次运行

```bash
peeling-machine
```

它会打开两个端口，都在 loopback 上（仅限本机）：

| 端口 | 用途 |
| --- | --- |
| `127.0.0.1:8080` | **代理**：让你的浏览器、工具和应用指向这里。同一端口同时支持 HTTP 代理和 SOCKS5 |
| `127.0.0.1:9090` | **API 和 GUI**：在浏览器中打开 `http://127.0.0.1:9090/` |

代理端口从不提供 GUI，API 端口从不做代理。

首次运行时，它会创建 `~/.peeling-machine`（或你用 `--ca-dir` 指定的文件夹），其中包含：

- `ca.crt` 和 `ca.key`：根 CA，只生成一次并一直保留；
- `api-token`：脚本和其他设备访问 API 所用的 token（见 [API 访问](11-security.md#api-访问)）。

打开 GUI：

```bash
open http://127.0.0.1:9090/        # macOS; xdg-open on Linux, start on Windows
```

无需粘贴 token：同一台电脑上的浏览器打开页面时会获得一个会话 cookie。

然后信任 CA（下一节），并让流量经由代理（[捕获流量](02-capturing.md)）。

## 信任 CA

为了显示 HTTPS 流量，Peeling Machine 使用由它自己的根 CA `Peeling Machine Root CA` 签发的证书来解密流量。客户端只有在信任该 CA 时才会接受这些证书。**请先阅读[根 CA](11-security.md#根-ca)：** 信任此 CA 的设备会接受此进程为任意网站伪造的证书。

获取 CA 文件有两种方式：

- 在 GUI 中，点击工具栏中的 **下载 CA**。下载开始前，会有两个复选框请你确认已了解该 CA 能做什么。
- 在命令行中，`peeling-machine ca export` 会打印 `ca.crt` 的路径（并在 stderr 上输出一条 `WARN:` 横幅）：

  ```bash
  peeling-machine ca export
  ```

`http://127.0.0.1:9090/api/ca` 无需 token 即可提供同一个文件，供脚本和手机使用。

你也可以只为一条命令信任它，而不在任何地方安装：

```bash
curl --cacert "$(peeling-machine ca export)" -x http://127.0.0.1:8080 https://example.com/
```

手机和平板见[手机和其他设备](02-capturing.md#手机和其他设备)。

### macOS

请使用命令行。双击 `.crt` 会把它导入到“钥匙串访问”边栏中当前选中的钥匙串；如果选中的是 **iCloud** 或 **本地项目**，导入会失败并显示 `Error: -25294`（“找不到指定的钥匙串”）。

```bash
# All users (System keychain, asks for your admin password):
sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain ~/.peeling-machine/ca.crt

# Or only your user (login keychain, macOS shows a password prompt):
security add-trusted-cert -r trustRoot -k ~/Library/Keychains/login.keychain-db ~/.peeling-machine/ca.crt

# Verify: should report success, not CSSMERR_TP_NOT_TRUSTED
security verify-cert -c ~/.peeling-machine/ca.crt
```

如果你更喜欢图形界面：打开“钥匙串访问”，先在边栏中选择 **登录**。然后使用“文件”→“导入项目”，双击导入的证书，将“信任”设为 **始终信任**。

Safari、Chrome、Edge 和大多数命令行工具使用这个信任存储。Firefox 不使用（见 [Firefox](#firefox)）。

### Windows

在命令提示符中：

```bat
rem All users (run as Administrator):
certutil -addstore -f Root %USERPROFILE%\.peeling-machine\ca.crt

rem Or only your user:
certutil -user -addstore Root %USERPROFILE%\.peeling-machine\ca.crt
```

或者双击 `ca.crt` → **安装证书** → 自己选择存储 → **受信任的根证书颁发机构**。Edge 和 Chrome 使用这个存储；Firefox 不使用。

要在 PowerShell 中验证，请使用 Windows 自带的 `curl.exe` 并加上 `--ssl-no-revoke`：

```powershell
curl.exe --ssl-no-revoke -x http://127.0.0.1:8080 https://example.com/
```

`curl.exe` 通过 Windows 的 Schannel 验证证书，而 Schannel 还会索取代理证书中没有的吊销信息，因此即使 CA 已被信任，不加 `--ssl-no-revoke` 也会以退出码 60 失败。请写 `curl.exe` 而不是 `curl`：在 Windows PowerShell 5 中，`curl` 是 `Invoke-WebRequest` 的别名。

### Linux

系统存储，大多数命令行工具使用它：

```bash
# Debian, Ubuntu
sudo cp ~/.peeling-machine/ca.crt /usr/local/share/ca-certificates/peeling-machine.crt
sudo update-ca-certificates

# RHEL, Fedora
sudo cp ~/.peeling-machine/ca.crt /etc/pki/ca-trust/source/anchors/peeling-machine.crt
sudo update-ca-trust
```

Linux 上的 Chrome 和 Chromium 有自己的存储（NSS）。可以用 `libnss3-tools` / `nss-tools` 软件包中的 `certutil` 导入，或在 Chrome 的“设置”→“隐私和安全”→“安全”→“管理证书”中导入：

```bash
certutil -d sql:$HOME/.pki/nssdb -A -t C,, -n "Peeling Machine Root CA" -i ~/.peeling-machine/ca.crt
```

### Firefox

Firefox 在每个系统上都有自己的证书存储：设置 → 隐私与安全 → 证书 → 查看证书 → 证书颁发机构 → 导入，然后勾选“信任由此证书颁发机构来标识网站”。在 macOS 和 Windows 上，开启 Firefox 的企业根证书设置（`security.enterprise_roots.enabled`）后，它可以改用系统存储。

### 有自己信任存储的程序

有些运行时会忽略系统存储，或需要设置变量：Node（`NODE_EXTRA_CA_CERTS`）、Python（`SSL_CERT_FILE`、`REQUESTS_CA_BUNDLE`）、Java（有自己的信任存储）、macOS / Windows 上的 Go 和 .NET（只用系统存储）。`peeling-machine env` 会为正在运行的实例打印所有这些变量；见[变量](08-headless.md#变量)和[HTTPS 在某个程序中失败](11-security.md#https-在某个程序中失败)。

## 移除 CA

用完后，请从安装过的每个地方移除 CA。

| 平台 | 方法 |
| --- | --- |
| macOS | `security delete-certificate -c "Peeling Machine Root CA"`（如果安装在系统钥匙串中，请加上 `sudo` 前缀），或在“钥匙串访问”→ 系统/登录 → 删除 `Peeling Machine` 证书。[Apple 文档](https://support.apple.com/guide/keychain-access/remove-a-certificate-kyca3004/mac) |
| Windows | `certmgr.msc` → 受信任的根证书颁发机构 → 证书 → 删除。[Microsoft 文档](https://learn.microsoft.com/en-us/windows-hardware/drivers/install/trusted-root-certification-authorities-certificate-store) |
| Linux | 从 `/usr/local/share/ca-certificates/`（Debian/Ubuntu）或 `/etc/pki/ca-trust/source/anchors/`（RHEL/Fedora）中删除该 PEM 文件，然后运行 `update-ca-certificates` / `update-ca-trust`。[Ubuntu 文档](https://ubuntu.com/server/docs/security-trust-store) |
| iOS | 设置 → 通用 → VPN与设备管理 → 移除描述文件；同时在设置 → 通用 → 关于本机 → 证书信任设置中关闭完全信任。[Apple 文档](https://support.apple.com/guide/iphone/install-or-remove-configuration-profiles-iph6c493b19/ios) |
| Android | 设置 → 安全 → 加密与凭据 → 用户凭据 → 移除。[Google 文档](https://support.google.com/pixelphone/answer/2844832) |
| Firefox | 设置 → 隐私与安全 → 证书 → 查看证书 → 证书颁发机构 → 选择 `Peeling Machine` → 删除或不信任 |

要换用新的 CA 重新开始：停止 Peeling Machine，从 CA 文件夹中删除 `ca.crt` 和 `ca.key`，再次启动它，然后安装新的 `ca.crt`。

## 参数与子命令

`peeling-machine --help` 列出 `run` 的参数；`peeling-machine record --help`、`env --help`、`ca export --help`、`api token --help` 和 `mcp --help` 列出其他命令的参数。

| 参数 | 默认值 | 用途 |
| --- | --- | --- |
| `--proxy-addr` | `127.0.0.1:8080` | 代理监听地址，同一端口同时支持 HTTP 代理和 SOCKS5（端口 `0`：任一空闲端口）。loopback 以外的地址都需要显式开启，并会打印一条 `WARN:` |
| `--api-addr` | `127.0.0.1:9090` | API、实时流和 GUI 的监听地址。开启规则相同 |
| `--ca-dir` | `~/.peeling-machine` | 根 CA 和 API token（`api-token`）所在的位置 |
| `--buffer-size` | `1000` | 捕获环形缓冲区的大小，用于 `--store=ring` |
| `--store` | `ring` | 捕获内容的存放位置：`ring`（在内存中，退出即丢失）或 `sqlite`（跨重启保留）；见[存储](07-storage.md#用-sqlite-保留历史) |
| `--store-path` | `<ca-dir>/captures.db` | `--store=sqlite` 使用的 SQLite 数据库。其中保存的是解密后的流量 |
| `--store-max-rows` | `100000` | `--store=sqlite`：最多保留这么多请求，超出时丢弃最旧的（`0`：不限制） |
| `--store-max-age` | `168h` | `--store=sqlite`：丢弃早于此时长的请求（`0`：永久保留） |
| `--body-cap` | `1048576` | 每个 body 捕获的字节上限；也是一个流的消息的字节上限 |
| `--message-cap` | `10000` | 每个 WebSocket / TCP / UDP 请求保留的消息数（其余的只计数） |
| `--tls-passthrough` | *（无）* | 以逗号分隔的 host glob，匹配的 TLS 不解密、直接隧道转发（固定证书的应用），例如 `*.apple.com,pinned.example.com` |
| `--tls-passthrough-file` | *（无）* | 包含此类 glob 的文件，每行一个（`#` 为注释），文件变化时重新加载；与 `--tls-passthrough` 叠加 |
| `--upstream-http` | *（无）* | 经由 HTTP 上游代理链式转发（例如 `http://user:pass@host:8080`） |
| `--upstream-socks5` | *（无）* | 经由 SOCKS5 代理链式转发（例如 `host:1080` 或 `socks5://user:pass@host:1080`） |
| `--proxies-config` | *（无）* | 按 host 分派上游的 JSON 规则文件（[`docs/proxies.md`](../../proxies.md)）；优先于上面两个参数 |
| `--hold-timeout` | `2m` | 断点暂停在原样放行前等待的时长（规则可以设置自己的时长） |
| `--keepalive-timeout` | `5m` | HTTP 连接（普通连接，或被拦截的 / 普通 HTTP 隧道）在这么久没有新请求后关闭（`0`：永不）；见[空闲连接与限制](02-capturing.md#空闲连接与限制) |
| `--stream-idle-timeout` | `1h` | 原始 TCP、TLS 透传或 WebSocket / 升级后的连接在两个方向都没有字节传输这么久后关闭（`0`：永不） |
| `--max-udp-associations` | `32` | 同时存在的 SOCKS5 UDP 关联数；超出的会被拒绝（`0`：不限） |
| `--rewrites` | *（无）* | JSON 重写规则文件（[`docs/rewrites.md`](../../rewrites.md)）：热重载，GUI 和 API 的修改会保存到其中，首次保存时创建。不指定时，规则只保存在内存中 |
| `--protocols` | *（无）* | 用于原始 TCP 流的 JSON 协议解码器文件（[`docs/protocols.md`](../../protocols.md)）：热重载，`PUT /api/protocols` 会保存到其中，首次保存时创建。不指定时，解码器只保存在内存中 |
| `--har` | *（无）* | 退出时（`SIGTERM` / `SIGINT`；在 Windows 上为 `Ctrl+C` 或关闭控制台）将捕获的 HTTP 和 WebSocket 请求写入此 HAR 文件；`0600`（在 Windows 上继承所在文件夹的权限）。见 [CI 和无界面使用](08-headless.md) |
| `--addr-file` | *（无）* | 开始监听后，以 JSON 写入绑定的地址和 CA 路径（`-`：在 stdout 上输出一行）；退出时删除。与端口 `0` 搭配使用很方便 |
| `--ephemeral-ca` | 关 | 在临时目录中使用新的 CA 和 API token，退出时删除（或者在被强制结束后，于下一个实例启动时删除），代替 `--ca-dir` |
| `--summary` | 关 | 退出时在 stderr 上打印按状态统计的数量 |
| `--exit-on-stdin-close` | 关 | 仅限 `run`：标准输入读到末尾时，像收到 `SIGTERM` 一样干净地停止，这样启动该实例的程序在 Windows 上可以通过关闭管道来停止它（[在 Windows 上停止](08-headless.md#在-windows-上停止)） |

| 命令 | 用途 |
| --- | --- |
| `peeling-machine [run] [flags]` | 运行代理和 API（`run` 可省略） |
| `peeling-machine record [flags] -- command [args…]` | 在空闲端口上让一条命令经由代理运行，并在它退出时写入 HAR；以该命令的退出码退出（[记录一条命令](08-headless.md#记录一条命令)） |
| `peeling-machine env [--shell sh\|fish\|powershell\|dotenv\|json]` | 为正在运行的实例打印代理和 CA 变量（`eval "$(peeling-machine env)"`） |
| `peeling-machine ca export` | 打印根 CA 路径，并在 stderr 上输出一条 `WARN:` 横幅 |
| `peeling-machine api token` | 打印 API token，必要时创建它（供 curl、脚本和 MCP 服务器使用） |
| `peeling-machine api url` | 打印带 token 的 GUI 链接，供另一台设备上的浏览器使用 |
| `peeling-machine version` | 打印版本、commit 和构建日期（也可用 `--version`） |
| `peeling-machine mcp` | 面向正在运行的实例、在 stdio 上为 AI 智能体提供的 MCP 服务器；除非使用 `--mcp-allow-write`，否则只读（[AI 智能体](10-mcp.md)） |

`ca` 和 `api` 接受 `--ca-dir`；`api url` 还接受 `--api-addr`。
