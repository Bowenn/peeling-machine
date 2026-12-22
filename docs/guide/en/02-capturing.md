# Capturing traffic

Peeling Machine sees what you send through its proxy port, `127.0.0.1:8080`. This chapter shows how to point command-line tools, browsers, apps and phones at it, what kinds of traffic it records besides HTTP, how to leave apps that pin their certificates alone, and how to chain it behind another proxy.

HTTPS traffic needs the CA trusted first: see [Trust the CA](01-install.md#trust-the-ca).

## Command-line tools

```bash
# Plain HTTP
curl -x http://127.0.0.1:8080 http://example.com/

# HTTPS (after trusting the CA, or pass --cacert)
curl --cacert "$(peeling-machine ca export)" \
     -x http://127.0.0.1:8080 https://example.com/
```

Most tools read the proxy from environment variables. `peeling-machine env` prints them for a running instance, with the CA variables (`NODE_EXTRA_CA_CERTS`, `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, …) so the tools also trust the CA:

```bash
eval "$(peeling-machine env)"          # this shell now goes through the proxy
curl https://example.com/
eval "$(peeling-machine env --unset)"  # and back
```

`--shell fish`, `powershell`, `dotenv` and `json` print other syntaxes. To run one command through a fresh instance and keep a HAR file of what it did, use `peeling-machine record`: see [CI and headless use](08-headless.md).

## Browsers

Set the browser's (or the system's) HTTP and HTTPS proxy to `127.0.0.1`, port `8080`, and trust the CA ([Trust the CA](01-install.md#trust-the-ca)). Firefox has its own proxy settings (Settings → Network Settings) and its own certificate store. Chrome and Edge use the system's proxy settings, or take `--proxy-server=127.0.0.1:8080` on their command line.

Requests from the browser now show up in the GUI as they happen ([Reading exchanges](03-reading.md)).

## SOCKS5

The same port is also a SOCKS5 proxy: a connection whose first byte is `0x05` (the SOCKS version) is SOCKS5, anything else is HTTP. So apps and tools that only know SOCKS use the same `127.0.0.1:8080`, with the same loopback default:

```bash
curl --cacert ~/.peeling-machine/ca.crt --socks5-hostname 127.0.0.1:8080 https://example.com/
```

Other examples: `ssh -o ProxyCommand='nc -X 5 -x 127.0.0.1:8080 %h %p'`, `ALL_PROXY=socks5h://127.0.0.1:8080`, and the SOCKS settings of many mobile apps. Only "no authentication" is offered, as for the HTTP side.

## What gets recorded

Every request, response, stream or datagram that goes through the port becomes an **exchange** in the GUI. There are four kinds:

- **http**: an HTTP request and its response, with headers and bodies. Plain HTTP, HTTPS (decrypted with the CA) and plain HTTP inside a tunnel.
- **ws**: a WebSocket (`ws://`, `wss://`, through any route below): the handshake plus every frame, fragments reassembled, unmasked, and inflated when `permessage-deflate` is on. The exchange stays live until the socket closes.
- **tcp**: a raw TCP stream. A SOCKS5 `CONNECT` or an HTTP `CONNECT` tunnel is routed by what the client sends first: a TLS ClientHello is decrypted as HTTPS, a plain HTTP request goes through the HTTP path (rewrite rules and breakpoints included), and anything else, or nothing within half a second (a protocol where the server speaks first, like SMTP or MySQL), becomes a tcp exchange: forwarded as is, each read recorded as a message.
- **udp**: SOCKS5 `UDP ASSOCIATE` relays datagrams. Each destination is a udp exchange whose messages are the datagrams both ways; it ends after a minute without traffic or when the client drops the association. UDP only goes direct, not through an upstream proxy, and at most `--max-udp-associations` associations are open at once ([Idle connections and limits](#idle-connections-and-limits)).

```bash
# A raw TCP stream (here an echo server) and a server-first protocol through SOCKS5
printf 'hello\n' | nc -X 5 -x 127.0.0.1:8080 echo.example 7
nc -X 5 -x 127.0.0.1:8080 smtp.example 25
```

What is forwarded is never cut or changed. Only the captured copy is capped: a body at `--body-cap` bytes (1 MiB by default, marked `truncated` when longer), a stream at `--message-cap` messages and `--body-cap` bytes; the counts always cover everything. Server-sent events, long polls and large downloads reach the client as they arrive, whatever the cap.

Reading streams in the GUI is covered in [Streams](03-reading.md#streams).

## Idle connections and limits

Connections nobody uses are closed, so a device that forgot one doesn't keep it open forever. This matters most once the proxy is [open to your network](#phones-and-other-devices).

- `--keepalive-timeout` (5 minutes by default): an HTTP connection waiting for its next request, whether a plain proxy connection kept alive or a tunnel carrying HTTPS or plain HTTP. A request in flight is never idle, however long it takes: long polls, server-sent events and slow downloads are not affected. Clients simply reconnect.
- `--stream-idle-timeout` (1 hour by default): a raw TCP stream, a TLS passthrough tunnel, or a WebSocket or other upgraded connection, after that long with no bytes in either direction. Traffic either way keeps it open, so a stream that still moves is never cut. The exchange ends with the error `closed: idle timeout: no bytes either way for 1h0m0s`.
- `--max-udp-associations` (32 by default): SOCKS5 `UDP ASSOCIATE`s open at once, counted over all clients. More are refused with the SOCKS5 failure reply until one ends.

`0` turns any of them off.

```bash
# Quiet WebSockets that must survive a lunch break; keep-alive connections never closed
peeling-machine --stream-idle-timeout 3h --keepalive-timeout 0
```

## TLS passthrough

Some apps pin their certificates and refuse the proxy's. Put their hosts on the passthrough list and they are tunneled without decryption:

```bash
peeling-machine --tls-passthrough '*.apple.com,pinned.example.com'

# or a file, one glob per line ('#' comments), reloaded when it changes; adds to --tls-passthrough
peeling-machine --tls-passthrough-file ~/.peeling-machine/passthrough.txt
```

The globs are matched against the tunnel's host and the TLS SNI. Such connections show up as tcp exchanges with the SNI and byte counts only.

## Phones and other devices

Both ports listen on loopback only, so other devices can't reach them by default. To capture a phone's traffic, bind them to your LAN explicitly:

```bash
peeling-machine --proxy-addr 0.0.0.0:8080 --api-addr 0.0.0.0:9090
```

Startup prints a `WARN:` for each port, the pairing page's address and, in a terminal, one GUI link per LAN address, like `http://192.168.1.5:9090/?token=…` (when stderr is not a terminal, a log would keep the token, so it points to `peeling-machine api url` instead).

Read [On a shared network](11-security.md#on-a-shared-network) before you do this: the proxy port then is an open proxy for everyone on the network.

### The pairing page

Click **Pair phone** in the GUI's toolbar, or open `http://127.0.0.1:9090/pair` on this computer. It works without the GUI bundle, needs the same access as the GUI (free on this machine, the token from other devices) and changes no setting. While a port is still on loopback it shows the command above instead. Otherwise it shows:

- a QR code for the phone's camera, which opens `http://<your-ip>:9090/setup` on the phone. With several network interfaces, pick the address on the phone's network;
- the proxy server and port to enter in the phone's Wi-Fi settings;
- the CA's SHA-256 fingerprint, to compare on the phone and with `openssl x509 -noout -fingerprint -sha256 -in ~/.peeling-machine/ca.crt`;
- the steps for iOS, Android and desktop browsers, and what the LAN opt-in exposes.

`/setup` is the phone's page: the CA download, its fingerprint, the iOS and Android steps and the proxy to enter. It needs no token, since the phone has none yet, and shows nothing that `/api/ca` and the open proxy port don't already give away (no token, no traffic, no list of your addresses). It works before or after the phone's proxy is set.

### By hand

On the phone:

1. Download the CA from `http://<your-ip>:9090/api/ca` (no token needed) and install it. Read [The root CA](11-security.md#the-root-ca) first.
   - **iOS:** open it in Safari and allow the download, then Settings → General → VPN & Device Management → install the profile, then Settings → General → About → Certificate Trust Settings → turn on full trust. Without the last step HTTPS still fails.
   - **Android:** Settings → Security & privacy → More security settings → Encryption & credentials → Install a certificate → CA certificate → pick the downloaded `peeling-machine-ca.crt` (menus differ between makers; search Settings for "CA certificate"). Since Android 7, apps trust user-installed CAs only if their network security config allows it: Chrome and debug builds that opt in (`<debug-overrides>` with `<certificates src="user"/>`) work, most other apps don't, and some pin certificates. Use [TLS passthrough](#tls-passthrough) for hosts that must keep working. Firefox for Android has its own store.
2. Set the Wi-Fi HTTP proxy to your computer's LAN address, port `8080`, no authentication.
3. To use the GUI on the phone, run `peeling-machine api url --api-addr <your-ip>:9090` and open the link once on the phone. It swaps the token for a session cookie and drops it from the URL; after restarting Peeling Machine, open the link again. Without it the phone sees a "Token required" page. The pairing page doesn't show the token on purpose.

`/api/ca` is served as `application/x-x509-ca-cert` (a PEM file named `peeling-machine-ca.crt`), the type iOS offers to install as a profile and Android's certificate installer accepts.

When you are done, stop the process or start it again with the default addresses, and remove the CA from the phone ([Removing the CA](01-install.md#removing-the-ca)).

## Going through another proxy

By default Peeling Machine connects straight to the servers. To send its upstream traffic through another proxy (a company HTTP proxy, a SOCKS5 tunnel), pass exactly one of:

```bash
# HTTP (or HTTPS) upstream proxy. Basic auth in the URL becomes Proxy-Authorization.
peeling-machine --upstream-http=http://user:pass@corp-proxy.local:8080

# SOCKS5 upstream. Accepts bare host:port or a full socks5:// URL.
peeling-machine --upstream-socks5=socks5://user:pass@127.0.0.1:1080
```

If both are set, `--upstream-http` wins and a warning is logged. The selected upstream is logged at startup with credentials redacted.

### Per-host rules

For finer control, point `--proxies-config` at a JSON file that maps host globs to upstreams:

```json
{
  "rules": [
    { "match": { "host": "*.corp.internal" }, "via": "http://corp-proxy:8080" },
    { "match": { "host": "api.example.com" }, "via": "direct" },
    { "match": { "host": "*" },                "via": "socks5://127.0.0.1:1080" }
  ]
}
```

Rules are evaluated top to bottom, first match wins, and edits to the file are picked up within a couple of seconds, without a restart. A broken edit keeps the previous rules serving. The file overrides `--upstream-http` and `--upstream-socks5`. Full schema: [`docs/proxies.md`](../../proxies.md).

Every destination, through SOCKS5 or not, and replays too, go through the same upstream chain. A client cannot reach Peeling Machine's own ports through the proxy, and a client on another machine cannot reach this machine's loopback ([API access](11-security.md#api-access)).
