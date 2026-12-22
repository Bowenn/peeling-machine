# 捕获流量

<!-- i18n-source: docs/guide/en/02-capturing.md sha256:014b79fde244 -->
> [!NOTE]
> 本文由 Claude 从英文翻译，内容以英文原文为准：[docs/guide/en/02-capturing.md](../en/02-capturing.md)（版本 `014b79fde244`，2026-12-21）。

Peeling Machine 能看到你经由其代理端口 `127.0.0.1:8080` 发送的内容。本章介绍如何让命令行工具、浏览器、应用和手机指向它，除 HTTP 外它还记录哪些类型的流量，如何放过固定证书的应用，以及如何把它串联在另一个代理之后。

HTTPS 流量需要先信任 CA：见[信任 CA](01-install.md#信任-ca)。

## 命令行工具

```bash
# Plain HTTP
curl -x http://127.0.0.1:8080 http://example.com/

# HTTPS (after trusting the CA, or pass --cacert)
curl --cacert "$(peeling-machine ca export)" \
     -x http://127.0.0.1:8080 https://example.com/
```

大多数工具从环境变量中读取代理。`peeling-machine env` 会为正在运行的实例打印这些变量，同时附带 CA 变量（`NODE_EXTRA_CA_CERTS`、`SSL_CERT_FILE`、`REQUESTS_CA_BUNDLE`……），让这些工具也信任 CA：

```bash
eval "$(peeling-machine env)"          # this shell now goes through the proxy
curl https://example.com/
eval "$(peeling-machine env --unset)"  # and back
```

`--shell fish`、`powershell`、`dotenv` 和 `json` 会打印其他语法。要让一条命令经由一个全新的实例运行，并把它的所作所为保存为 HAR 文件，请使用 `peeling-machine record`：见 [CI 和无界面使用](08-headless.md)。

## 浏览器

将浏览器（或系统）的 HTTP 和 HTTPS 代理设为 `127.0.0.1`、端口 `8080`，并信任 CA（[信任 CA](01-install.md#信任-ca)）。Firefox 有自己的代理设置（设置 → 网络设置）和自己的证书存储。Chrome 和 Edge 使用系统的代理设置，也可以在命令行中传入 `--proxy-server=127.0.0.1:8080`。

现在，浏览器发出的请求会实时出现在 GUI 中（[查看请求](03-reading.md)）。

## SOCKS5

同一端口也是 SOCKS5 代理：第一个字节为 `0x05`（SOCKS 版本号）的连接是 SOCKS5，其余的都是 HTTP。因此只支持 SOCKS 的应用和工具也使用同一个 `127.0.0.1:8080`，默认同样仅限 loopback：

```bash
curl --cacert ~/.peeling-machine/ca.crt --socks5-hostname 127.0.0.1:8080 https://example.com/
```

其他示例：`ssh -o ProxyCommand='nc -X 5 -x 127.0.0.1:8080 %h %p'`、`ALL_PROXY=socks5h://127.0.0.1:8080`，以及许多移动应用的 SOCKS 设置。与 HTTP 一侧相同，只提供“无认证”方式。

## 记录哪些内容

经过该端口的每个请求、响应、流或数据报都会在 GUI 中成为一个**请求**。共有四种类型：

- **http**：一个 HTTP 请求及其响应，包含 header 和 body。包括普通 HTTP、HTTPS（用 CA 解密）以及隧道内的普通 HTTP。
- **ws**：一个 WebSocket（`ws://`、`wss://`，经由下面任意一种路径）：握手以及每一帧，分片会被重组、去掩码，开启 `permessage-deflate` 时还会解压。该请求会一直保持进行中，直到 socket 关闭。
- **tcp**：一个原始 TCP 流。SOCKS5 `CONNECT` 或 HTTP `CONNECT` 隧道按客户端首先发送的内容分流：TLS ClientHello 会作为 HTTPS 解密，普通 HTTP 请求走 HTTP 路径（包括重写规则和断点），其他任何内容，或者半秒内什么都没发送（服务器先说话的协议，如 SMTP 或 MySQL），都会成为一个 tcp 请求：原样转发，每次读取记录为一条消息。
- **udp**：SOCKS5 `UDP ASSOCIATE` 中继数据报。每个目标地址是一个 udp 请求，其消息是双向的数据报；它在一分钟没有流量后，或客户端断开关联时结束。UDP 只能直连，不经过上游代理；同时最多打开 `--max-udp-associations` 个关联（[空闲连接与限制](#空闲连接与限制)）。

```bash
# A raw TCP stream (here an echo server) and a server-first protocol through SOCKS5
printf 'hello\n' | nc -X 5 -x 127.0.0.1:8080 echo.example 7
nc -X 5 -x 127.0.0.1:8080 smtp.example 25
```

转发的内容从不截断或修改。只有捕获的副本有上限：body 为 `--body-cap` 字节（默认 1 MiB，更长时标记为 `truncated`），流为 `--message-cap` 条消息和 `--body-cap` 字节；计数始终涵盖全部内容。无论上限如何，server-sent events、长轮询和大文件下载都会随到随达客户端。

在 GUI 中查看流见[流](03-reading.md#流)。

## 空闲连接与限制

没人使用的连接会被关闭，这样某台设备忘掉的连接不会一直开着。代理[对你的网络开放](#手机和其他设备)之后，这一点最为重要。

- `--keepalive-timeout`（默认 5 分钟）：等待下一个请求的 HTTP 连接，无论是保持连接的普通代理连接，还是承载 HTTPS 或普通 HTTP 的隧道。正在进行的请求不论多久都不算空闲：长轮询、server-sent events 和缓慢的下载都不受影响。客户端会自行重新连接。
- `--stream-idle-timeout`（默认 1 小时）：原始 TCP 流、TLS 透传隧道，或 WebSocket 及其他升级后的连接，在两个方向都没有字节传输这么久之后关闭。任一方向有流量都会让它保持打开，所以仍在流动的流绝不会被切断。该请求以错误 `closed: idle timeout: no bytes either way for 1h0m0s` 结束。
- `--max-udp-associations`（默认 32）：同时打开的 SOCKS5 `UDP ASSOCIATE` 数量，按所有客户端合计。超出的会收到 SOCKS5 失败回复，直到有一个结束。

`0` 关闭其中任意一项。

```bash
# Quiet WebSockets that must survive a lunch break; keep-alive connections never closed
peeling-machine --stream-idle-timeout 3h --keepalive-timeout 0
```

## TLS 透传

有些应用固定了自己的证书，拒绝代理的证书。把它们的 host 加入透传列表，它们就会不经解密直接隧道转发：

```bash
peeling-machine --tls-passthrough '*.apple.com,pinned.example.com'

# or a file, one glob per line ('#' comments), reloaded when it changes; adds to --tls-passthrough
peeling-machine --tls-passthrough-file ~/.peeling-machine/passthrough.txt
```

这些 glob 与隧道的 host 和 TLS SNI 进行匹配。这样的连接会显示为 tcp 请求，只有 SNI 和字节数。

## 手机和其他设备

两个端口都只监听 loopback，所以默认情况下其他设备无法访问。要捕获手机的流量，请显式将它们绑定到你的局域网：

```bash
peeling-machine --proxy-addr 0.0.0.0:8080 --api-addr 0.0.0.0:9090
```

启动时会为每个端口打印一条 `WARN:`、配对页面的地址，并且在终端中为每个局域网地址打印一个 GUI 链接，例如 `http://192.168.1.5:9090/?token=…`（当 stderr 不是终端时，日志会留存 token，因此改为提示使用 `peeling-machine api url`）。

这样做之前请阅读[在共享网络上](11-security.md#在共享网络上)：此时代理端口对网络上的所有人都是开放代理。

### 配对页面

点击 GUI 工具栏中的 **配对手机**，或在这台电脑上打开 `http://127.0.0.1:9090/pair`。它不依赖 GUI bundle 也能工作，所需的访问权限与 GUI 相同（在本机上无需 token，其他设备需要 token），并且不会更改任何设置。只要还有端口在 loopback 上，它就会显示上面的命令。否则它会显示：

- 一个供手机相机扫描的二维码，会在手机上打开 `http://<your-ip>:9090/setup`。有多个网络接口时，请选择手机所在网络上的地址；
- 要在手机 Wi-Fi 设置中填写的代理服务器和端口；
- CA 的 SHA-256 指纹，用于在手机上比对，也可与 `openssl x509 -noout -fingerprint -sha256 -in ~/.peeling-machine/ca.crt` 的结果比对；
- iOS、Android 和桌面浏览器的设置步骤，以及开启局域网访问会暴露什么。

`/setup` 是手机用的页面：CA 下载、它的指纹、iOS 和 Android 的步骤以及要填写的代理。它不需要 token，因为手机此时还没有 token；它显示的内容不会超出 `/api/ca` 和开放的代理端口本来就会暴露的范围（没有 token、没有流量、没有你的地址列表）。无论手机的代理设置之前还是之后，它都能使用。

### 手动设置

在手机上：

1. 从 `http://<your-ip>:9090/api/ca` 下载 CA（无需 token）并安装。请先阅读[根 CA](11-security.md#根-ca)。
   - **iOS：** 在 Safari 中打开并允许下载，然后在设置 → 通用 → VPN与设备管理中安装描述文件，再到设置 → 通用 → 关于本机 → 证书信任设置中启用完全信任。缺少最后一步，HTTPS 仍会失败。
   - **Android：** 设置 → 安全和隐私 → 更多安全设置 → 加密与凭据 → 安装证书 → CA 证书 → 选择下载的 `peeling-machine-ca.crt`（不同厂商的菜单有所不同：可在设置中搜索“CA 证书”）。从 Android 7 开始，只有当应用的网络安全配置允许时，应用才会信任用户安装的 CA：Chrome 和选择启用的 debug 构建（`<debug-overrides>` 中带 `<certificates src="user"/>`）可以，其他大多数应用不行，有些还固定了证书。对必须保持正常工作的 host，请使用 [TLS 透传](#tls-透传)。Android 版 Firefox 有自己的证书存储。
2. 将 Wi-Fi 的 HTTP 代理设为你电脑的局域网地址、端口 `8080`、无认证。
3. 要在手机上使用 GUI，请运行 `peeling-machine api url --api-addr <your-ip>:9090`，并在手机上打开一次该链接。它会把 token 换成会话 cookie，并从 URL 中去掉 token；重启 Peeling Machine 后需要再次打开该链接。没有它，手机会看到“需要 token”页面。配对页面有意不显示 token。

`/api/ca` 以 `application/x-x509-ca-cert` 类型提供（一个名为 `peeling-machine-ca.crt` 的 PEM 文件），iOS 会将这种类型作为描述文件提供安装，Android 的证书安装程序也接受它。

用完后，停止该进程或以默认地址重新启动它，并从手机上移除 CA（[移除 CA](01-install.md#移除-ca)）。

## 经由另一个代理

默认情况下，Peeling Machine 直接连接服务器。要让它的上游流量经由另一个代理（公司的 HTTP 代理、SOCKS5 隧道），请只传入以下其中一个：

```bash
# HTTP (or HTTPS) upstream proxy. Basic auth in the URL becomes Proxy-Authorization.
peeling-machine --upstream-http=http://user:pass@corp-proxy.local:8080

# SOCKS5 upstream. Accepts bare host:port or a full socks5:// URL.
peeling-machine --upstream-socks5=socks5://user:pass@127.0.0.1:1080
```

如果两者都设置了，`--upstream-http` 优先，并会记录一条警告。启动时会记录所选的上游，其中的凭据会被脱敏。

### 逐 host 规则

要更精细地控制，请让 `--proxies-config` 指向一个将 host glob 映射到上游的 JSON 文件：

```json
{
  "rules": [
    { "match": { "host": "*.corp.internal" }, "via": "http://corp-proxy:8080" },
    { "match": { "host": "api.example.com" }, "via": "direct" },
    { "match": { "host": "*" },                "via": "socks5://127.0.0.1:1080" }
  ]
}
```

规则从上到下求值，第一条匹配的生效；对文件的修改会在几秒内生效，无需重启。有错误的修改会让之前的规则继续生效。该文件优先于 `--upstream-http` 和 `--upstream-socks5`。完整 schema：[`docs/proxies.md`](../../proxies.md)。

每个目标地址，无论是否经由 SOCKS5，以及重放，都走同一条上游链。客户端无法经由代理访问 Peeling Machine 自己的端口，另一台机器上的客户端也无法访问本机的 loopback（[API 访问](11-security.md#api-访问)）。
