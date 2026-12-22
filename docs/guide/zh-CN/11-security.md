# 安全与故障排除

<!-- i18n-source: docs/guide/en/11-security.md sha256:3aa88b07e3a7 -->
> [!NOTE]
> 本文由 Claude 从英文翻译，内容以英文原文为准：[docs/guide/en/11-security.md](../en/11-security.md)（版本 `3aa88b07e3a7`，2026-12-21）。

Peeling Machine 会解密流量，因此它创建的东西（根 CA、API token、捕获数据库）都是敏感的。本章说明每一项允许做什么、API 如何被锁定、把它开放到你的网络会暴露什么，以及如何解决人们最常遇到的问题。

## 根 CA

Peeling Machine 的根 CA 是一种**攻击原语**。任何信任它的设备，都会接受这个进程为**任意**主机名伪造的证书，这让 Peeling Machine 能解密该设备上的每一个 TLS 连接，而不只是你有意经由代理的流量。

- **只在你自己的设备上安装它。** 在不属于你的机器上安装这个 CA，与攻击者植入 MITM 证书没有区别。
- **用完后卸载它**（[移除 CA](01-install.md#移除-ca)）。把它当作仅用于调试的后台通行证，而不是永久的信任锚。
- **保护好私钥。** 它位于 `~/.peeling-machine/ca.key`；任何拿到这个文件并能接入某台设备网络的人，都能解密任何信任该 CA 的设备的 TLS。启动时，其他用户可读的 `ca.key` 或 `api-token` 会被收紧为 `0600`，CA 文件夹收紧为 `0700`。与 `ca.crt` 不匹配的 `ca.key` 会被拒绝：删除两者以生成新的根 CA，然后安装新的 `ca.crt`。
- **GUI 会先询问。** **下载 CA** 会显示两个复选框，需要勾选确认后才下载，`peeling-machine ca export` 会在 stderr 上输出一条 `WARN:` 横幅。`/api/ca` 本身仍是无需认证的下载，因此 `curl --cacert "$(peeling-machine ca export)" …` 这样的脚本流程和手机仍能正常工作：阻力设在界面上，而不是端点上。

## 保存流量的文件

- **捕获数据库就是解密后的流量。** 使用 `--store=sqlite` 时，每个捕获的请求和响应（body 最多到 `--body-cap`，包括 cookie 和 `Authorization` header）都会以明文写入 `~/.peeling-machine/captures.db`，并一直保留到被保留策略删除（默认一周）。该文件（及其 `-wal` / `-shm` 附属文件）以 `0600` 创建，它创建的文件夹为 `0700`；已有的文件夹（例如 `/tmp`）保持原样，因此请把 `--store-path` 放在私有文件夹中。用完后删除该文件（或按 **清空**），也不要把它放在你无法控制的同步或备份文件夹中。它没有加密。
- **HAR 文件**（`--har`、**⤓ HAR**）包含同样的解密后流量。`--har` 以 `0600` 写入它们；Windows 上没有这种权限模式，文件会继承所写入文件夹的权限，因此请把它放在只有你能读取的文件夹里（你的用户目录就是）。
- **临时 CA 目录**（`--ephemeral-ca`：系统临时文件夹中的 `peeling-machine-ca-*`，`0700`）保存着该实例的 CA 私钥和 API token。它会在退出时删除；如果进程被直接杀死（`kill -9`；在 Windows 上为 `Stop-Process`、`taskkill /F` 或任务管理器），下一个启动的实例会删除它。没有 `owner.lock` 文件的目录不会被动，只会记录一行日志说明它的名字。

## API 访问

API 提供解密后的流量，因此它被锁定：

- **默认仅限 loopback。** `--proxy-addr` / `--api-addr` 默认是 `127.0.0.1`。其他网络接口需要显式开启，并会输出一条 `WARN:`（[在共享网络上](#在共享网络上)）。
- **API token。** 首次运行时在 `~/.peeling-machine/api-token`（权限 `0600`）中生成，访问 `/api/*` 时需要提供，`/api/ca` 和 `/api/health` 除外（在 `/api` 之外，手机用的页面 `/setup` 也是公开的）。脚本发送 `Authorization: Bearer $(peeling-machine api token)`。删除该文件即可轮换 token。
- **GUI 从不接触 token。** 同一台机器上的浏览器打开页面时，会得到一个 `HttpOnly`、`SameSite=Strict` 的会话 cookie，其中保存的是另一个随机密钥，只在服务器进程存活期间有效。其他设备通过打开一次 token 链接（`peeling-machine api url`）把 token 换成这个 cookie，每次重启后需要重新打开。
- **DNS 重绑定防护。** API 端口只响应 `Host` header 为 `localhost`、IP 地址或 `--api-addr` 主机的请求。
- **CORS。** 只允许完全匹配的 `localhost` / `127.0.0.1` / `[::1]` 源，且不带凭据。`http://localhost.evil.com` 不匹配。
- **CSRF。** cookie 只在同源请求上有效，因此另一个 `localhost` 端口上的页面无法借助它执行操作。
- **不代理到自身。** 代理会拒绝发往本机自身 API 或代理端口的请求（`502`），因此使用代理的设备无法通过它拿到 GUI cookie。其他机器上的客户端根本无法通过代理访问本机的 loopback，包括通过解析到 loopback 的名称以及通过上游代理链，这样只在本地的服务就不会暴露到网络上。

token *不*涵盖的范围：以你的身份在同一台机器上运行的程序可以读取 token 文件。任何本地程序（包括共享机器上其他用户的程序）都可以从 loopback 加载 GUI 并得到一个会话 cookie，该 cookie 在服务器退出前都能用于 API；它不会泄露 token。token 防的是网页和其他设备，而不是本地软件。

完整细节：[`docs/api.md`](../../api.md#authentication)。

## 在共享网络上

把端口绑定到 loopback 之外（为了手机，见[手机和其他设备](02-capturing.md#手机和其他设备)）会把它们暴露给该网络上的所有人。只在你信任的网络上这样做，用完后停止进程或恢复默认设置：

- 代理端口没有认证：任何能访问它的人都可以把它当作开放的 HTTP 和 SOCKS5 代理使用，而且他们的流量会被捕获。
- 空闲连接会被关闭，SOCKS5 UDP 关联数有上限（`--keepalive-timeout`、`--stream-idle-timeout`、`--max-udp-associations`；见[空闲连接与限制](02-capturing.md#空闲连接与限制)）。但 TCP 连接的数量没有上限：任何能访问该端口的人都可以打开系统所允许的任意多个连接。

来自其他设备的 API 访问仍然需要 token，配对页面也从不显示它。

## 故障排除

### HTTPS 因证书错误而失败

客户端不信任该 CA。依次检查：

- CA 已安装在这个客户端使用的存储中（[信任 CA](01-install.md#信任-ca)）：Linux 上的 Firefox 和 Chrome 有自己的存储；
- 在 iOS 上，已开启完全信任（设置 → 通用 → 关于本机 → 证书信任设置）；
- 你安装的 CA 是当前的 CA：删除 `ca.crt` / `ca.key` 后，或使用 `--ephemeral-ca` 或其他 `--ca-dir` 时，需要安装新的 CA；
- 在 macOS 上，`security verify-cert -c ~/.peeling-machine/ca.crt` 报告成功。

### HTTPS 在某个程序中失败

许多运行时不使用系统存储，或不读取代理变量：

- **Node** 需要 `NODE_EXTRA_CA_CERTS`，并且在 22.21 / 24 之前，`fetch` 和 `http` 会忽略代理变量（较新版本中 `NODE_USE_ENV_PROXY=1` 会启用它们）。
- **Python**（`requests`、`httpx`、`pip`）读取 `REQUESTS_CA_BUNDLE` / `SSL_CERT_FILE`。
- **macOS 和 Windows 上的 Go 和 .NET** 只使用系统存储；Go 从不代理 `localhost`。
- **Java** 既不读取代理变量，也不读取 PEM 文件；它需要 `-Dhttps.proxyHost` 和一个信任存储。
- **Windows 上的 `curl.exe`** 需要 `--ssl-no-revoke`（[见下文](#windowscurlexe-以退出码-60-失败)）。

`peeling-machine env`（或 `record`）会设置变量能设置的一切；其余内容见 [`docs/ci.md`](../../ci.md#runtimes-that-need-more)。

### Windows：`curl.exe` 以退出码 60 失败

Windows 内置的 `curl.exe` 使用 Schannel，它还会检查吊销状态，并且由于代理的证书不带吊销信息而失败（`CRYPT_E_NO_REVOCATION_CHECK`，退出码 60）。请加上 `--ssl-no-revoke`：

```powershell
curl.exe --ssl-no-revoke -x http://127.0.0.1:8080 https://example.com/
```

使用 OpenSSL 构建的 curl（Git for Windows、MSYS2）不检查吊销状态，并会读取 `CURL_CA_BUNDLE`，而 `peeling-machine env` 会设置它。

### macOS：导入 CA 时出现 `Error: -25294`

钥匙串访问把它导入到了 **iCloud** 或 **本地项目**。请使用 [macOS](01-install.md#macos) 中的 `security add-trusted-cert` 命令，或在导入前在边栏中选择 **登录**。

### 某个 Android 应用忽略 CA

从 Android 7 开始，只有当应用的网络安全配置允许时，应用才会信任用户安装的 CA：Chrome 和选择启用的 debug 构建（`<debug-overrides>` 中带有 `<certificates src="user"/>`）可以，其他大多数应用不行。把这类应用需要的 host 放入 [TLS 透传](02-capturing.md#tls-透传)列表，让它继续正常工作。

### 应用一经由代理就出问题

它很可能固定了证书。把它的 host 添加到 `--tls-passthrough`（[TLS 透传](02-capturing.md#tls-透传)）：它们会不经解密直接通过隧道转发，并且只显示字节数。

### 经由代理访问 `localhost:9090` 时出现 `502`

代理会拒绝发往它自身端口的请求（[API 访问](#api-访问)）。请直接访问 API，而不要经由代理：正因如此，`peeling-machine env` 会把 `localhost` 和 `127.0.0.1` 放入 `NO_PROXY`，使用 `--proxy-loopback` 时请用 `curl --noproxy '*'`。

### 来自 `localhost` 的流量没有显示

当 `NO_PROXY` 列出 loopback 时，客户端会对它跳过代理，而 Go 从不代理 `localhost`。在 `record` 或 `env` 中使用 `--proxy-loopback`，或使用一个解析到本机的名称。

### 另一台设备上显示“需要 token”

那台设备还没有会话 cookie。在电脑上运行 `peeling-machine api url --api-addr <your-ip>:9090`，然后在该设备上打开一次链接；每次重启 Peeling Machine 后需要再打开一次。

### 浏览器显示“the GUI isn't built”

页面显示“Peeling Machine is running, but the GUI isn't built”：二进制文件构建时没有包含 GUI。运行 `cd web && pnpm install && pnpm run build`，然后重新构建 Go 二进制文件（[构建](01-install.md#构建)）。

### 启动时出现“address already in use”

另一个程序或另一个 Peeling Machine 占用了端口 `8080` 或 `9090`。停止它，或选择其他端口：`--proxy-addr 127.0.0.1:18080 --api-addr 127.0.0.1:19090`，或用端口 `0` 选择一个空闲端口（地址文件会说明选中了哪个，见[长期运行的实例](08-headless.md#长期运行的实例)）。

### 流的重放提前结束，并被标记为截断

重放只读取响应到 `--body-cap` 为止，因此无尽的流（server-sent events）会在那里结束（[重放](05-changing.md#重放)）。

### 请求一直挂起

查看“断点”标签页：可能有一条断点规则暂停了它。每个暂停都会在 `--hold-timeout`（默认 2 分钟）后原样放行。`delay` 或 `bandwidth` 重写规则也可能让它变慢（**⇄ 规则**）。
