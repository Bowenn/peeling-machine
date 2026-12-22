# Install and first run

This chapter gets Peeling Machine installed (a release download, or a build from source), running and trusted by your machine: the two ports it opens, the root certificate (CA) it uses to decrypt HTTPS, how to trust that CA on each system and browser, and how to remove it again. It ends with every command-line flag.

## Download a release

Each release on [GitHub Releases](https://github.com/Bowenn/peeling-machine/releases) has one archive per platform. The binary inside is the whole application, GUI included: there is nothing else to install.

| System | Archive |
| --- | --- |
| macOS, Apple silicon | `peeling-machine_<version>_darwin_arm64.tar.gz` |
| macOS, Intel | `peeling-machine_<version>_darwin_amd64.tar.gz` |
| Linux, x86-64 | `peeling-machine_<version>_linux_amd64.tar.gz` |
| Linux, ARM64 | `peeling-machine_<version>_linux_arm64.tar.gz` |
| Windows, x64 | `peeling-machine_<version>_windows_amd64.zip` |
| Windows, ARM64 | `peeling-machine_<version>_windows_arm64.zip` |

Each archive holds the `peeling-machine` binary (`peeling-machine.exe` on Windows), a short `README.txt`, `LICENSE` and `THIRD_PARTY_NOTICES.txt` (the licences of the Go and JavaScript code built into the binary). Download your archive and `checksums.txt` from the same release.

### Verify the download

`checksums.txt` lists the SHA-256 checksum of every archive. In the folder you downloaded to:

```bash
# macOS
shasum -a 256 --ignore-missing -c checksums.txt

# Linux
sha256sum --ignore-missing -c checksums.txt
```

Your archive should be reported `OK`. On Windows, in PowerShell, print the checksum and compare it with the archive's line in `checksums.txt`:

```powershell
Get-FileHash .\peeling-machine_0.1.0_windows_amd64.zip -Algorithm SHA256
```

A match shows the download is complete and is the file the release published. The checksums come from the same page, so they don't prove who built it: the binaries aren't signed yet.

### Put it on your PATH

The archive has no folder inside, so extract it into one. On macOS and Linux (use your archive's name):

```bash
mkdir peeling-machine && tar -xzf peeling-machine_0.1.0_darwin_arm64.tar.gz -C peeling-machine
mkdir -p ~/.local/bin && install -m 0755 peeling-machine/peeling-machine ~/.local/bin/
peeling-machine version
```

If `~/.local/bin` isn't on your `PATH` yet, add `export PATH="$HOME/.local/bin:$PATH"` to your shell's profile (`~/.zshrc`, `~/.bashrc`), or install into `/usr/local/bin` with `sudo` instead.

On Windows, extract the zip (right-click → **Extract All**), then in PowerShell, in the extracted folder:

```powershell
$dir = "$env:LOCALAPPDATA\Programs\peeling-machine"
New-Item -ItemType Directory -Force $dir | Out-Null
Copy-Item .\peeling-machine.exe $dir
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$dir", "User")
```

Open a new terminal, so it reads the new `Path`, and run `peeling-machine version`. It prints the version, the commit and the build date.

### Allow the unsigned binary on macOS

The release binaries aren't signed or notarized by Apple yet. macOS marks files downloaded with a browser as quarantined, and refuses to run a quarantined binary it can't verify ("Apple could not verify “peeling-machine” is free of malware"). Remove the mark once:

```bash
xattr -d com.apple.quarantine ~/.local/bin/peeling-machine
```

(`No such xattr` means there was no mark: an archive downloaded with `curl`, for example, isn't quarantined.) Or run it once, close the dialog, open System Settings → **Privacy & Security**, and click **Open Anyway** next to the message about `peeling-machine`; macOS asks once more on the next run. On macOS 14 and earlier, Control-click the binary in Finder → **Open** → **Open** does the same.

### SmartScreen on Windows

Windows may stop an unsigned program downloaded from the internet with "Windows protected your PC". Click **More info**, then **Run anyway**. To avoid the prompt, unblock the zip before you extract it: right-click it → **Properties** → tick **Unblock** → **OK**, or in PowerShell:

```powershell
Unblock-File .\peeling-machine_0.1.0_windows_amd64.zip
```

## Requirements

To build from source instead of downloading a release:

- Go 1.26.2 or newer (the version in `go.mod`).
- For the GUI, built once: Node 20.19+ or 22.12+ with [pnpm](https://pnpm.io).

## Build

From a clone of the repository:

```bash
# Build the React GUI once (produces web/dist, which the Go binary embeds).
cd web && pnpm install && pnpm run build && cd ..

# Build the single self-contained Go binary.
go build ./...
```

The GUI is embedded into the binary, so a build is one file with nothing else to install. Without the GUI build, the binary still works, but the browser shows a page saying the GUI isn't built; rebuild the Go binary after every GUI build to pick up the new bundle.

To have `peeling-machine` on your `PATH` (the VS Code extension, MCP clients and the commands in this guide expect it there):

```bash
go build -o ~/.local/bin/peeling-machine ./cmd/peeling-machine
```

From the repository, `go run ./cmd/peeling-machine` works wherever this guide writes `peeling-machine`.

## First run

```bash
peeling-machine
```

It opens two ports, both on loopback (this machine only):

| Port | What it is |
| --- | --- |
| `127.0.0.1:8080` | the **proxy**: point your browser, tools and apps here. It speaks HTTP proxy and SOCKS5 on the same port |
| `127.0.0.1:9090` | the **API and the GUI**: open `http://127.0.0.1:9090/` in a browser |

The proxy port never serves the GUI, and the API port never proxies.

On the first run it creates `~/.peeling-machine` (or the folder you pass with `--ca-dir`) holding:

- `ca.crt` and `ca.key`: the root CA, generated once and kept;
- `api-token`: the token scripts and other devices use for the API (see [API access](11-security.md#api-access)).

Open the GUI:

```bash
open http://127.0.0.1:9090/        # macOS; xdg-open on Linux, start on Windows
```

There is no token to paste: a browser on the same machine gets a session cookie when it opens the page.

Then trust the CA (next section) and send traffic through the proxy ([Capturing traffic](02-capturing.md)).

## Trust the CA

To show HTTPS traffic, Peeling Machine decrypts it with certificates signed by its own root CA, `Peeling Machine Root CA`. A client accepts them only if it trusts that CA. **Read [The root CA](11-security.md#the-root-ca) first:** a device that trusts this CA accepts certificates this process forges for any site.

Two ways to get the CA file:

- In the GUI, **Download CA** in the toolbar. Two checkboxes ask you to confirm that you understand what the CA allows before the download starts.
- On the command line, `peeling-machine ca export` prints the path of `ca.crt` (with a `WARN:` banner on stderr):

  ```bash
  peeling-machine ca export
  ```

`http://127.0.0.1:9090/api/ca` serves the same file without a token, for scripts and phones.

You can also trust it for one command only, without installing it anywhere:

```bash
curl --cacert "$(peeling-machine ca export)" -x http://127.0.0.1:8080 https://example.com/
```

Phones and tablets are covered in [Phones and other devices](02-capturing.md#phones-and-other-devices).

### macOS

Use the command line. Double-clicking the `.crt` imports it into whatever keychain is selected in the Keychain Access sidebar; if that is **iCloud** or **Local Items**, the import fails with `Error: -25294` ("The specified keychain could not be found").

```bash
# All users (System keychain, asks for your admin password):
sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain ~/.peeling-machine/ca.crt

# Or only your user (login keychain, macOS shows a password prompt):
security add-trusted-cert -r trustRoot -k ~/Library/Keychains/login.keychain-db ~/.peeling-machine/ca.crt

# Verify: should report success, not CSSMERR_TP_NOT_TRUSTED
security verify-cert -c ~/.peeling-machine/ca.crt
```

If you prefer the GUI: open Keychain Access and select **login** in the sidebar first. Then use File → Import Items, double-click the imported certificate, and set Trust to **Always Trust**.

Safari, Chrome, Edge and most command-line tools use this trust store. Firefox doesn't (see [Firefox](#firefox)).

### Windows

In a Command Prompt:

```bat
rem All users (run as Administrator):
certutil -addstore -f Root %USERPROFILE%\.peeling-machine\ca.crt

rem Or only your user:
certutil -user -addstore Root %USERPROFILE%\.peeling-machine\ca.crt
```

Or double-click `ca.crt` → **Install Certificate** → choose the store yourself → **Trusted Root Certification Authorities**. Edge and Chrome use this store; Firefox doesn't.

To check it from PowerShell, use Windows' own `curl.exe` with `--ssl-no-revoke`:

```powershell
curl.exe --ssl-no-revoke -x http://127.0.0.1:8080 https://example.com/
```

`curl.exe` verifies certificates with Windows' Schannel, which also asks for revocation information the proxy's certificates don't carry, so without `--ssl-no-revoke` it fails with exit code 60 even though the CA is trusted. Write `curl.exe`, not `curl`: in Windows PowerShell 5, `curl` is an alias of `Invoke-WebRequest`.

### Linux

The system store, used by most command-line tools:

```bash
# Debian, Ubuntu
sudo cp ~/.peeling-machine/ca.crt /usr/local/share/ca-certificates/peeling-machine.crt
sudo update-ca-certificates

# RHEL, Fedora
sudo cp ~/.peeling-machine/ca.crt /etc/pki/ca-trust/source/anchors/peeling-machine.crt
sudo update-ca-trust
```

Chrome and Chromium on Linux keep their own store (NSS). Import it there with `certutil` from the `libnss3-tools` / `nss-tools` package, or in Chrome's Settings → Privacy and security → Security → Manage certificates:

```bash
certutil -d sql:$HOME/.pki/nssdb -A -t C,, -n "Peeling Machine Root CA" -i ~/.peeling-machine/ca.crt
```

### Firefox

Firefox keeps its own certificate store on every system: Settings → Privacy & Security → Certificates → View Certificates → Authorities → Import, then tick "Trust this CA to identify websites". On macOS and Windows, Firefox can use the system store instead when its enterprise-roots setting (`security.enterprise_roots.enabled`) is on.

### Programs with their own trust store

Some runtimes ignore the system store or need a variable: Node (`NODE_EXTRA_CA_CERTS`), Python (`SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`), Java (a trust store of its own), Go and .NET on macOS / Windows (the system store only). `peeling-machine env` prints all these variables for a running instance; see [The variables](08-headless.md#the-variables) and [HTTPS fails in one program](11-security.md#https-fails-in-one-program).

## Removing the CA

When you are done, remove the CA from every place you installed it.

| Platform | How |
| --- | --- |
| macOS | `security delete-certificate -c "Peeling Machine Root CA"` (prefix `sudo` if installed in the System keychain), or Keychain Access → System/login → delete the `Peeling Machine` certificate. [Apple docs](https://support.apple.com/guide/keychain-access/remove-a-certificate-kyca3004/mac) |
| Windows | `certmgr.msc` → Trusted Root Certification Authorities → Certificates → delete. [Microsoft docs](https://learn.microsoft.com/en-us/windows-hardware/drivers/install/trusted-root-certification-authorities-certificate-store) |
| Linux | Remove the PEM from `/usr/local/share/ca-certificates/` (Debian/Ubuntu) or `/etc/pki/ca-trust/source/anchors/` (RHEL/Fedora), then `update-ca-certificates` / `update-ca-trust`. [Ubuntu docs](https://ubuntu.com/server/docs/security-trust-store) |
| iOS | Settings → General → VPN & Device Management → remove the profile; also turn off full trust in Settings → General → About → Certificate Trust Settings. [Apple docs](https://support.apple.com/guide/iphone/install-or-remove-configuration-profiles-iph6c493b19/ios) |
| Android | Settings → Security → Encryption & credentials → User credentials → remove. [Google docs](https://support.google.com/pixelphone/answer/2844832) |
| Firefox | Settings → Privacy & Security → Certificates → View Certificates → Authorities → select `Peeling Machine` → Delete or Distrust |

To start over with a new CA, stop Peeling Machine, delete `ca.crt` and `ca.key` from the CA folder, start it again and install the new `ca.crt`.

## Flags and subcommands

`peeling-machine --help` lists the flags of `run`; `peeling-machine record --help`, `env --help`, `ca export --help`, `api token --help` and `mcp --help` those of the other commands.

| Flag | Default | Purpose |
| --- | --- | --- |
| `--proxy-addr` | `127.0.0.1:8080` | proxy listen address, HTTP proxy and SOCKS5 on the same port (port `0`: a free port). Anything beyond loopback is an opt-in and prints a `WARN:` |
| `--api-addr` | `127.0.0.1:9090` | API, live stream and GUI listen address. Same opt-in rule |
| `--ca-dir` | `~/.peeling-machine` | where the root CA and the API token (`api-token`) live |
| `--buffer-size` | `1000` | capture ring size, with `--store=ring` |
| `--store` | `ring` | where captures live: `ring` (in memory, lost on exit) or `sqlite` (kept across restarts); see [Storage](07-storage.md#keeping-history-in-sqlite) |
| `--store-path` | `<ca-dir>/captures.db` | the SQLite database for `--store=sqlite`. It holds decrypted traffic |
| `--store-max-rows` | `100000` | `--store=sqlite`: keep at most this many exchanges, dropping the oldest (`0`: no limit) |
| `--store-max-age` | `168h` | `--store=sqlite`: drop exchanges older than this (`0`: keep forever) |
| `--body-cap` | `1048576` | per-body byte cap for captures; also the byte cap of a stream's messages |
| `--message-cap` | `10000` | messages kept per WebSocket / TCP / UDP exchange (the rest are counted) |
| `--tls-passthrough` | *(none)* | comma-separated host globs whose TLS is tunneled without decryption (apps that pin certificates), e.g. `*.apple.com,pinned.example.com` |
| `--tls-passthrough-file` | *(none)* | a file of such globs, one per line (`#` comments), reloaded when it changes; adds to `--tls-passthrough` |
| `--upstream-http` | *(none)* | chain through an HTTP upstream proxy (e.g. `http://user:pass@host:8080`) |
| `--upstream-socks5` | *(none)* | chain through a SOCKS5 proxy (e.g. `host:1080` or `socks5://user:pass@host:1080`) |
| `--proxies-config` | *(none)* | JSON rules file for per-host upstream dispatch ([`docs/proxies.md`](../../proxies.md)); overrides the two flags above |
| `--hold-timeout` | `2m` | how long a breakpoint hold waits before it is released unchanged (rules can set their own) |
| `--keepalive-timeout` | `5m` | close an HTTP connection (plain, or an intercepted / plain-HTTP tunnel) after this long without a new request (`0`: never); see [Idle connections and limits](02-capturing.md#idle-connections-and-limits) |
| `--stream-idle-timeout` | `1h` | close a raw TCP, TLS passthrough or WebSocket / upgraded connection after this long with no bytes either way (`0`: never) |
| `--max-udp-associations` | `32` | concurrent SOCKS5 UDP associations; more are refused (`0`: no limit) |
| `--rewrites` | *(none)* | JSON rewrite rules file ([`docs/rewrites.md`](../../rewrites.md)): hot-reloaded, GUI and API edits are saved to it, created on first save. Without it, rules live in memory only |
| `--protocols` | *(none)* | JSON protocol decoders file for raw TCP streams ([`docs/protocols.md`](../../protocols.md)): hot-reloaded, `PUT /api/protocols` saves to it, created on first save. Without it, decoders live in memory only |
| `--har` | *(none)* | write the captured HTTP and WebSocket exchanges to this HAR file on exit (`SIGTERM` / `SIGINT`; on Windows `Ctrl+C` or closing the console); `0600` (on Windows it inherits the folder's permissions). See [CI and headless use](08-headless.md) |
| `--addr-file` | *(none)* | once listening, write the bound addresses and CA paths as JSON (`-`: one line on stdout); removed on exit. Useful with port `0` |
| `--ephemeral-ca` | off | a new CA and API token in a temporary directory, removed on exit (or, after a hard kill, when the next instance starts), instead of `--ca-dir` |
| `--summary` | off | on exit, print counts by status to stderr |
| `--exit-on-stdin-close` | off | `run` only: stop cleanly, as on `SIGTERM`, when standard input reaches its end, so a program that started the instance can stop it on Windows by closing the pipe ([Stopping on Windows](08-headless.md#stopping-on-windows)) |

| Command | Purpose |
| --- | --- |
| `peeling-machine [run] [flags]` | run the proxy and the API (`run` is optional) |
| `peeling-machine record [flags] -- command [args…]` | run a command through the proxy on free ports and write a HAR when it exits; exits with the command's code ([Record a command](08-headless.md#record-a-command)) |
| `peeling-machine env [--shell sh\|fish\|powershell\|dotenv\|json]` | print the proxy and CA variables for a running instance (`eval "$(peeling-machine env)"`) |
| `peeling-machine ca export` | print the root CA path, with a `WARN:` banner on stderr |
| `peeling-machine api token` | print the API token, creating it if needed (for curl, scripts, the MCP server) |
| `peeling-machine api url` | print the GUI link with the token, for a browser on another device |
| `peeling-machine version` | print the version, the commit and the build date (also `--version`) |
| `peeling-machine mcp` | MCP server on stdio for AI agents against a running instance; read-only unless `--mcp-allow-write` ([AI agents](10-mcp.md)) |

`ca` and `api` take `--ca-dir`; `api url` also takes `--api-addr`.
