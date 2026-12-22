# Security and troubleshooting

Peeling Machine decrypts traffic, so the things it creates (the root CA, the API token, a capture database) are sensitive. This chapter says what each one allows, how the API is locked down, what opening it to your network exposes, and how to fix the problems people run into most.

## The root CA

Peeling Machine's root CA is an **attack primitive**. Any device that trusts it accepts forged certificates for **any** host name from this process, which lets Peeling Machine decrypt every TLS connection on that device, not just the traffic you route through the proxy on purpose.

- **Install it only on devices you own.** Installing this CA on a machine you don't own is indistinguishable from an attacker planting a MITM certificate.
- **Uninstall it when you are done** ([Removing the CA](01-install.md#removing-the-ca)). Treat it as a debug-only backstage pass, not a permanent trust anchor.
- **Guard the private key.** It lives in `~/.peeling-machine/ca.key`; anyone with that file and access to a device's network can decrypt TLS from any device that trusts the CA. On start, a `ca.key` or `api-token` readable by others is tightened to `0600` and the CA folder to `0700`. A `ca.key` that doesn't belong to `ca.crt` is refused: delete both to generate a new root CA, then install the new `ca.crt`.
- **The GUI asks first.** **Download CA** shows two checkboxes to confirm before the download, and `peeling-machine ca export` prints a `WARN:` banner on stderr. `/api/ca` itself stays an unauthenticated download, so scripted flows like `curl --cacert "$(peeling-machine ca export)" …` and phones keep working: the friction lives in the interface, not the endpoint.

## Files that hold traffic

- **The capture database is decrypted traffic.** With `--store=sqlite`, every captured request and response (bodies up to `--body-cap`, cookies and `Authorization` headers included) is written in the clear to `~/.peeling-machine/captures.db` and kept until retention removes it (a week by default). The file (and its `-wal` / `-shm` companions) is created `0600`, and a folder it creates `0700`; an existing folder such as `/tmp` is left as it is, so keep `--store-path` in a private one. Delete the file (or press **Clear**) when you are done, and don't put it in synced or backed-up folders you don't control. It is not encrypted.
- **HAR files** (`--har`, **⤓ HAR**) hold the same decrypted traffic. `--har` writes them `0600`; on Windows, where that mode doesn't exist, the file inherits the permissions of the folder it is written to, so keep it in a folder only you can read (your user profile is).
- **An ephemeral CA directory** (`--ephemeral-ca`: `peeling-machine-ca-*` in the system's temporary folder, `0700`) holds that instance's CA key and API token. It is removed on exit; when the process was killed outright (`kill -9`; on Windows `Stop-Process`, `taskkill /F` or Task Manager), the next instance to start removes it. A directory without an `owner.lock` file is left alone with a log line naming it.

## API access

The API serves decrypted traffic, so it is locked down:

- **Loopback by default.** `--proxy-addr` / `--api-addr` default to `127.0.0.1`. Other interfaces are an explicit opt-in that prints a `WARN:` ([On a shared network](#on-a-shared-network)).
- **API token.** Generated on first run in `~/.peeling-machine/api-token` (mode `0600`) and required on `/api/*`, except `/api/ca` and `/api/health` (outside `/api`, the phone's page `/setup` is public too). Scripts send `Authorization: Bearer $(peeling-machine api token)`. Delete the file to rotate the token.
- **The GUI never sees the token.** When a browser on the same machine opens a page, it gets an `HttpOnly`, `SameSite=Strict` session cookie holding a separate random secret that lives only as long as the server process. Other devices trade the token for that cookie by opening the token link (`peeling-machine api url`) once, again after each restart.
- **DNS-rebinding protection.** The API port only answers `Host` headers that are `localhost`, an IP address, or the `--api-addr` host.
- **CORS.** Only exact `localhost` / `127.0.0.1` / `[::1]` origins, without credentials. `http://localhost.evil.com` doesn't match.
- **CSRF.** The cookie only counts on same-origin requests, so a page on another `localhost` port can't act through it.
- **No proxying into itself.** The proxy refuses requests to its own API or proxy port on this machine (`502`), so a device using the proxy can't pick up the GUI cookie through it. Clients on other machines can't reach this machine's loopback through the proxy at all, including through names that resolve to loopback and through an upstream chain, which keeps local-only services off the network.

What the token does *not* cover: programs running as you on the same machine can read the token file. Any local program (including other users' on a shared machine) can load the GUI from loopback and receive a session cookie, which works on the API until the server exits; it does not reveal the token. The token keeps out web pages and other devices, not local software.

Full details: [`docs/api.md`](../../api.md#authentication).

## On a shared network

Binding the ports beyond loopback (for a phone, [Phones and other devices](02-capturing.md#phones-and-other-devices)) exposes them to everyone on that network. Only do it on a network you trust, and stop the process or go back to the defaults when you're done:

- The proxy port has no authentication: anyone who can reach it can use it as an open HTTP and SOCKS5 proxy, and their traffic is captured.
- Idle connections are closed and SOCKS5 UDP associations are capped (`--keepalive-timeout`, `--stream-idle-timeout`, `--max-udp-associations`; [Idle connections and limits](02-capturing.md#idle-connections-and-limits)). Nothing caps the number of TCP connections, though: anyone who can reach the port can open as many as your system allows.

The API still needs the token from other devices, and the pairing pages never show it.

## Troubleshooting

### HTTPS fails with a certificate error

The client doesn't trust the CA. Check, in order:

- the CA is installed in the store this client uses ([Trust the CA](01-install.md#trust-the-ca)): Firefox and Chrome on Linux have their own;
- on iOS, full trust is turned on (Settings → General → About → Certificate Trust Settings);
- the CA you installed is the current one: after deleting `ca.crt` / `ca.key` or using `--ephemeral-ca` or another `--ca-dir`, there is a new CA to install;
- on macOS, `security verify-cert -c ~/.peeling-machine/ca.crt` reports success.

### HTTPS fails in one program

Many runtimes don't use the system store, or don't read the proxy variables:

- **Node** needs `NODE_EXTRA_CA_CERTS`, and before 22.21 / 24 ignores the proxy variables for `fetch` and `http` (`NODE_USE_ENV_PROXY=1` turns them on in newer versions).
- **Python** (`requests`, `httpx`, `pip`) reads `REQUESTS_CA_BUNDLE` / `SSL_CERT_FILE`.
- **Go and .NET on macOS and Windows** use the system store only; Go never proxies `localhost`.
- **Java** reads neither the proxy variables nor PEM files; it needs `-Dhttps.proxyHost` and a trust store.
- **`curl.exe` on Windows** needs `--ssl-no-revoke` ([below](#windows-curlexe-fails-with-exit-code-60)).

`peeling-machine env` (or `record`) sets everything variables can; the rest is in [`docs/ci.md`](../../ci.md#runtimes-that-need-more).

### Windows: `curl.exe` fails with exit code 60

Windows' built-in `curl.exe` uses Schannel, which also checks revocation and fails (`CRYPT_E_NO_REVOCATION_CHECK`, exit code 60) because the proxy's certificates carry no revocation information. Pass `--ssl-no-revoke`:

```powershell
curl.exe --ssl-no-revoke -x http://127.0.0.1:8080 https://example.com/
```

A curl built with OpenSSL (Git for Windows, MSYS2) doesn't check revocation and reads `CURL_CA_BUNDLE`, which `peeling-machine env` sets.

### macOS: `Error: -25294` when importing the CA

Keychain Access imported into **iCloud** or **Local Items**. Use the `security add-trusted-cert` commands in [macOS](01-install.md#macos), or select **login** in the sidebar before importing.

### An Android app ignores the CA

Since Android 7 apps trust user-installed CAs only if their network security config allows it: Chrome and debug builds that opt in (`<debug-overrides>` with `<certificates src="user"/>`) work, most other apps don't. Put the hosts such an app needs on the [TLS passthrough](02-capturing.md#tls-passthrough) list so it keeps working.

### An app breaks as soon as it goes through the proxy

It probably pins its certificates. Add its hosts to `--tls-passthrough` ([TLS passthrough](02-capturing.md#tls-passthrough)): they are tunneled without decryption and show up with byte counts only.

### `502` for `localhost:9090` through the proxy

The proxy refuses requests to its own ports ([API access](#api-access)). Reach the API directly, not through the proxy: `peeling-machine env` puts `localhost` and `127.0.0.1` in `NO_PROXY` for this reason, and with `--proxy-loopback` use `curl --noproxy '*'`.

### Nothing from `localhost` shows up

Clients skip the proxy for loopback when `NO_PROXY` lists it, and Go never proxies `localhost`. Use `--proxy-loopback` with `record` or `env`, or a name that resolves to this machine.

### "Token required" on another device

That device has no session cookie yet. Run `peeling-machine api url --api-addr <your-ip>:9090` on the computer and open the link once on the device; again after every restart of Peeling Machine.

### The browser says "the GUI isn't built"

The page reads "Peeling Machine is running, but the GUI isn't built": the binary was built without the GUI. Run `cd web && pnpm install && pnpm run build`, then build the Go binary again ([Build](01-install.md#build)).

### "address already in use" at startup

Another program, or another Peeling Machine, has port `8080` or `9090`. Stop it, or pick other ports: `--proxy-addr 127.0.0.1:18080 --api-addr 127.0.0.1:19090`, or port `0` for a free one (the address file says which, [A long-running instance](08-headless.md#a-long-running-instance)).

### A replay of a stream ends early, marked truncated

A replay reads the response only up to `--body-cap`, so an endless stream (server-sent events) ends there ([Replay](05-changing.md#replay)).

### A request hangs

Check the Breakpoints tab: a breakpoint rule may be holding it. Every hold is released unchanged after `--hold-timeout` (2 minutes by default). A `delay` or `bandwidth` rewrite rule can slow it down too (**⇄ Rules**).
