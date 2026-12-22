# CI and headless use

Peeling Machine runs without the GUI too: wrap a test command and keep a HAR file of its traffic, run a long-lived instance on free ports in a CI job, print the proxy variables for any shell, build a container image, or script the API. The full reference (signals, shutdown order, the address file, every variable, runtimes that need more, GitHub Actions examples) is [`docs/ci.md`](../../ci.md).

## Record a command

```bash
peeling-machine record --ephemeral-ca --har artifacts/traffic.har -- npm test
```

`record`:

1. starts the proxy and the API on free loopback ports (`127.0.0.1:0`);
2. runs the command with the [proxy and CA variables](#the-variables) set;
3. passes `SIGTERM`, `SIGHUP`, `SIGINT` and `SIGQUIT` on to it and keeps recording until it exits, so a test runner's cleanup traffic is still captured;
4. stops the proxy (requests in flight finish, open streams are recorded as cut), writes the HAR, prints a summary to stderr and removes what it created;
5. exits with the command's exit code.

The HAR is written whatever the command did, also when it fails or cannot be started. Without `--har` (and without `--store=sqlite`) nothing is kept; the summary still says what went by:

```text
peeling-machine: 12 exchanges (10 2xx, 1 4xx, 1 failed, 2 tcp); HAR out.har (11 entries)
```

Everything `run` takes works with `record` too (`--store=sqlite --store-path …`, `--rewrites`, `--tls-passthrough`, `--upstream-http`, …). Flags of `record` itself (`peeling-machine record --help`):

| Flag | Default | Purpose |
| --- | --- | --- |
| `--har` | *(none)* | write the HTTP and WebSocket exchanges to this HAR file when the command exits (`0600`, on Windows the folder's permissions; never half a file) |
| `--ephemeral-ca` | off | a new CA and API token in a temporary directory, removed on exit. With `--store=sqlite`, give `--store-path` too |
| `--addr-file` | *(none)* | write the bound addresses as JSON once listening; removed on exit |
| `--no-api` | off | no API (and no GUI) while the command runs |
| `--proxy-loopback` | off | send the command's loopback traffic through the proxy too (by default `localhost`, `127.0.0.1` and `::1` go in `NO_PROXY`) |
| `--with-token` | off | pass the API token to the command as `PEELING_MACHINE_API_TOKEN` |
| `--summary` | on | the summary line on stderr |

`--` ends `record`'s flags; it can be left out when the command does not start with `-`.

| Exit code | Meaning |
| --- | --- |
| the command's | the command ran; a command killed by a signal gives `128 + signal` |
| `125` | `record` itself failed: a bad flag, a port it could not bind, or the HAR could not be written after the command succeeded |
| `126` | the command was found but could not be run |
| `127` | the command was not found |

`Ctrl-C` typed in a terminal already reaches the command, so `record` doesn't send it a second time; on Windows it reaches the command too. Closing the console window on Windows still writes the HAR: Windows allows about 5 seconds, so `record` gives the command a moment, then ends it ([Stopping on Windows](#stopping-on-windows)). Containers the command starts (`docker run`, Testcontainers) don't inherit the variables: see [`docs/ci.md`](../../ci.md#capturing-what-the-command-does-in-containers-it-starts).

## A long-running instance

When the traffic isn't one command's (a service, several steps of a job), run an instance until it is told to stop:

```bash
# A long-running instance on free ports: the address file appears once it listens
peeling-machine run --ephemeral-ca --proxy-addr 127.0.0.1:0 --api-addr 127.0.0.1:0 \
  --addr-file pm.json --har traffic.har --summary &
until [ -s pm.json ]; do sleep 0.2; done
eval "$(peeling-machine env --addr-file pm.json)"   # route this shell through it
./integration-tests.sh
kill -TERM %1                                       # finishes in-flight requests, writes traffic.har
```

- Port `0` picks a free port. The **address file** (`--addr-file`) says which ports were chosen, with the URLs, the CA paths and the process id; never the token. `--addr-file -` prints it as one JSON line on stdout instead. Its format: [`docs/ci.md`](../../ci.md#the-address-file). An instance that was killed outright can't remove the file, so it may describe an instance that is gone: check that its `pid` still runs, or let `peeling-machine env --addr-file` dial the proxy for you, before trusting it. The next start with the same `--addr-file` replaces it.
- On `SIGTERM` / `SIGINT`, requests in flight finish (up to 5 s), idle tunnels close, open streams are cut and recorded as cut (`cut: the proxy shut down`), then the HAR is written, the summary printed and the store closed. The address file and an ephemeral CA directory are removed last.

### Stopping on Windows

Windows has no `SIGTERM` to send. The clean stop is `Ctrl+C` in the instance's console, or closing that console window (Windows allows about 5 seconds then, so requests in flight get 1 second instead of 5). `Stop-Process`, `taskkill /F` and Task Manager end the process at once: no HAR is written and the address file stays. An ephemeral CA directory left that way (`%TEMP%\peeling-machine-ca-*`, holding a CA key and the API token) is removed the next time any instance starts.

A program that starts an instance can stop it cleanly by closing its standard input, when it starts the instance with `--exit-on-stdin-close` and a pipe as stdin. In Node:

```js
const { spawn } = require('node:child_process');
const pm = spawn('peeling-machine', ['run', '--har', 'traffic.har', '--exit-on-stdin-close'],
  { stdio: ['pipe', 'inherit', 'inherit'] });
// ... later: a clean stop, traffic.har is written
pm.stdin.end();
```

Whatever is written to the pipe is ignored; the instance stops at its end, so stdin that is already at its end (`NUL`, `/dev/null`) stops it at once. The flag works on every system. The VS Code extension stops its instances on Windows this way.

## The variables

`peeling-machine env` prints the variables that route a shell, or any program, through a running instance; `record` sets the same ones for its command.

```bash
eval "$(peeling-machine env)"                                 # sh, bash, zsh: the default instance
peeling-machine env --shell fish | source                     # fish
peeling-machine env --shell powershell | Invoke-Expression    # PowerShell
peeling-machine env --addr-file pm.json --shell dotenv >> "$GITHUB_ENV"
peeling-machine env --addr-file pm.json --shell json          # {"HTTP_PROXY": "...", ...}
eval "$(peeling-machine env --unset)"                         # remove them again
```

- **Proxy:** `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, in upper and lower case, all `http://`; `NODE_USE_ENV_PROXY=1` (Node 22.21+ / 24+).
- **CA:** `NODE_EXTRA_CA_CERTS` and `DENO_CERT` point at `ca.crt` (added to the runtime's own roots). `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `GIT_SSL_CAINFO`, `AWS_CA_BUNDLE` and `CARGO_HTTP_CAINFO` replace a trust store, so they point at `ca-bundle.pem`: the system's roots plus the proxy's CA, and hosts reached without the proxy still verify. On Windows the roots come from the certificate store (Trusted Root and Third-Party Root Certification Authorities).
- **`NO_PROXY`:** your own entries, then `localhost,127.0.0.1,::1`, unless `--proxy-loopback`.
- **Peeling Machine:** `PEELING_MACHINE_CA_DIR`, `PEELING_MACHINE_API_URL`; `PEELING_MACHINE_API_TOKEN` only with `--with-token`.

`env` finds the instance through `--addr-file`, else through `--proxy-addr`, `--api-addr` and `--ca-dir` (the defaults of `run`). It fails when nothing listens on the proxy address (`--no-check` skips that).

Go and .NET on macOS / Windows, Java, and Node before 22.21 need more than variables: see [`docs/ci.md`](../../ci.md#runtimes-that-need-more). Every variable and who reads it: [`docs/ci.md`](../../ci.md#the-variables).

## Container image

```bash
docker build -t peeling-machine .
docker run --rm --name pm -p 127.0.0.1:8080:8080 -p 127.0.0.1:9090:9090 peeling-machine
```

The image is distroless and runs as a non-root user. Its default command listens on `0.0.0.0:8080` / `:9090` inside the container, keeps the CA and the token in `/data` and writes `/data/capture.har` on `docker stop`. No image is published; build it yourself. Getting the CA and the HAR out, and running it as a CI service container: [`docs/ci.md`](../../ci.md#container-image).

## Scripting the API

Everything the GUI does goes through the API on the API port, so scripts can do it too. Every `/api/*` route except `/api/ca` and `/api/health` needs the token:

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

The endpoints for searching, replaying, breakpoints, rewrite rules, protocol decoders and HAR files, with their parameters and answers, are in [`docs/api.md`](../../api.md).
