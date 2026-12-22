# Headless and CI use

Peeling Machine can record the traffic of a test run without a GUI and leave
a file behind: a HAR file (HTTP and WebSocket exchanges), or the SQLite
database (everything, raw TCP and UDP streams included). Three ways in:

| | When |
| --- | --- |
| [`peeling-machine record -- <command>`](#record-a-command) | the program under test runs as one command (a test suite, a script). Free ports, the variables set for you, the HAR written when it exits, its exit code passed through |
| [`peeling-machine run --har out.har`](#a-long-running-instance) | something else starts the traffic (a service, several steps of a job). Runs until `SIGTERM` / `SIGINT`, then writes the HAR |
| [the container image](#container-image) | a CI service container next to the job |

`peeling-machine env` prints the variables that route a shell (or any program)
through a running instance; the VS Code extension uses the same output.

## Record a command

```bash
peeling-machine record --ephemeral-ca --har artifacts/traffic.har -- npm test
```

`record`:

1. starts the proxy and the API on **free loopback ports** (`127.0.0.1:0`;
   `--proxy-addr` / `--api-addr` choose others, `--no-api` leaves the API
   off);
2. runs the command with the [proxy and CA variables](#the-variables) set;
3. passes `SIGTERM`, `SIGHUP`, `SIGINT` and `SIGQUIT` on to it (see
   [Signals](#signals)) and keeps recording until it exits;
4. stops the proxy (requests in flight finish, open streams are recorded as
   cut), writes the HAR, prints a summary to stderr, removes what it created;
5. exits with the command's exit code.

Without `--har` (and without `--store=sqlite`) nothing is kept; the summary
still says what went by.

Everything `run` takes works here too (`--store=sqlite --store-path …`,
`--rewrites`, `--tls-passthrough`, `--upstream-http`, …). Flags specific to
`record`:

| Flag | Default | Purpose |
| --- | --- | --- |
| `--har FILE` | *(none)* | write the HTTP and WebSocket exchanges to this HAR file when the command exits. Created `0600` (a missing directory `0700`; on Windows the file and the directory inherit the folder's permissions instead), written to a temporary file and renamed, so it is never half a file |
| `--ephemeral-ca` | off | a new CA and API token in a temporary directory (`0700`), removed on exit, instead of `--ca-dir`. With `--store=sqlite`, give `--store-path` (the default lives in that directory) |
| `--addr-file FILE` | *(none)* | write the bound addresses as JSON once listening ([format](#the-address-file)); removed on exit |
| `--no-api` | off | no API (and no GUI) while the command runs |
| `--proxy-loopback` | off | send loopback traffic through the proxy too (see [Loopback and NO_PROXY](#loopback-and-no_proxy)) |
| `--with-token` | off | pass the API token to the command as `PEELING_MACHINE_API_TOKEN` |
| `--summary` | on | the summary line on stderr: `peeling-machine: 12 exchanges (10 2xx, 1 4xx, 1 failed, 2 tcp); HAR out.har (11 entries)` |

`--` ends `record`'s flags; it can be left out when the command does not
start with `-`.

### Exit codes

| Code | Meaning |
| --- | --- |
| the command's | the command ran; a command killed by a signal gives `128 + signal` (as shells report it) |
| `125` | `record` itself failed: a bad flag, a port it could not bind, or the HAR could not be written after the command succeeded |
| `126` | the command was found but could not be run |
| `127` | the command was not found |

The HAR is written whatever the command did, also when it fails or cannot be
started. When the command failed and the HAR could not be written either,
`record` exits with the command's code and logs the HAR error.

### Signals

A signal to `record` goes to the command, and `record` waits for the command
to exit before it stops recording, so a test runner's cleanup traffic is
still captured. A second signal is forwarded too.

One exception: `Ctrl-C` and `Ctrl-\` typed in a terminal already reach the
command (it is in the terminal's foreground process group with `record`), so
`record` does not send them a second time; many tools take a second
interrupt as "quit now". From a script, CI runner or `kill`, every signal is
forwarded. On Windows the console sends `Ctrl-C` to both, and nothing is
forwarded. Closing the console window, logging off or shutting down reaches
`record` as `SIGTERM`; Windows ends the process about 5 s later, so `record`
waits at most 1.5 s for the command (which got the same event), kills it if
it is still running, and stops with a 1 s budget for requests in flight, so
the HAR is still written.

`record` cannot clean up after `SIGKILL` (or, on Windows, `Stop-Process`,
`taskkill /F` or Task Manager): the address file stays behind and no HAR is
written. The ephemeral CA directory (`$TMPDIR/peeling-machine-ca-*`,
`%TEMP%\peeling-machine-ca-*` on Windows) holds an `owner.lock` file its
instance keeps locked while it runs; the next `run` or `record` to start
removes every such directory whose lock is free, and leaves alone one
without that file (it logs its path: delete it yourself if no instance uses
it).

### Capturing what the command does in containers it starts

The variables reach the command and its children. Containers it starts
(`docker run`, Testcontainers) do not inherit them, and `127.0.0.1` inside a
container is not this machine. Pass `--proxy-addr 0.0.0.0:0` to listen
beyond loopback (it prints a `WARN:`) and hand the containers the proxy
address and the CA yourself.

## A long-running instance

For traffic that is not one command's, run the proxy until it is told to
stop:

```bash
peeling-machine run --ephemeral-ca \
  --proxy-addr 127.0.0.1:0 --api-addr 127.0.0.1:0 \
  --addr-file "$RUNNER_TEMP/pm.json" --har artifacts/traffic.har --summary &
PM_PID=$!

# Wait for the address file: it appears once both ports listen.
until [ -s "$RUNNER_TEMP/pm.json" ]; do sleep 0.2; done
eval "$(peeling-machine env --addr-file "$RUNNER_TEMP/pm.json")"

./run-the-tests.sh

kill -TERM "$PM_PID" && wait "$PM_PID"   # writes artifacts/traffic.har
```

On `SIGTERM` or `SIGINT` the instance shuts down in this order:

1. both ports stop accepting connections;
2. requests in flight finish, each port within 5 s; tunnels and SOCKS5
   connections waiting for their next request are closed at once;
3. when the 5 s are up, what is still open (a WebSocket, a raw TCP stream, a
   request that never ends) is cut, and its exchange is recorded with the
   error `cut: the proxy shut down`;
4. the HAR is written (`--har`), then the summary (`--summary`);
5. the store is closed: SQLite writes what is still queued;
6. the address file and an ephemeral CA directory are removed.

Exchanges still open when the HAR is written are in it with
`"comment": "still <state> when exported"`.

`--addr-file -` prints the addresses as one JSON line on stdout instead of a
file (the logs are on stderr), for a parent process that reads the instance's
output. `record` refuses it: stdout belongs to the command.

Free ports (port `0`) work for both ports and every command; the address
file, or the startup line on stderr, says which ports were chosen.

### Stopping on Windows

Windows has no `SIGTERM` to send another process. `Ctrl-C` in the
instance's console is the clean stop, and so is closing that console window
(Windows then allows about 5 s, so the servers get 1 s instead of 5 s for
requests in flight). `Stop-Process`, `taskkill /F` and Task Manager end the
process at once: no HAR, and the address file stays behind (the ephemeral CA
directory is removed by the next instance, see [Signals](#signals)).

A parent process can start the instance with `--exit-on-stdin-close` and a
stdin pipe, and stop it by closing the pipe: on end of file the instance
shuts down as on `SIGTERM`. Data written to stdin is ignored. The flag works
on every system; with stdin at end of file from the start (`< /dev/null`,
`NUL`) the instance stops at once. The VS Code extension stops the instances
it starts on Windows this way.

### The address file

Written atomically (`0644`) once both ports listen, removed on exit. It
names paths, never the token itself.

```json
{
  "proxy": "127.0.0.1:53211",
  "proxy_url": "http://127.0.0.1:53211",
  "socks5_url": "socks5h://127.0.0.1:53211",
  "api": "127.0.0.1:53212",
  "api_url": "http://127.0.0.1:53212",
  "ca_dir": "/tmp/peeling-machine-ca-1234",
  "ca_cert": "/tmp/peeling-machine-ca-1234/ca.crt",
  "ca_bundle": "/tmp/peeling-machine-ca-1234/ca-bundle.pem",
  "token_file": "/tmp/peeling-machine-ca-1234/api-token",
  "pid": 4242
}
```

`api`, `api_url` and `token_file` are left out with `--no-api`. A wildcard
listen address (`0.0.0.0`) is written as given in `proxy` / `api`; the URLs
use `127.0.0.1`. The GUI is at `api_url + "/"`.

An instance killed outright (`SIGKILL`; on Windows `Stop-Process`,
`taskkill /F`, Task Manager) can't remove its address file, so a file may
describe an instance that is gone. Before trusting one, check that `pid` is
still running or dial its `proxy`, as `peeling-machine env` does (it fails
when nothing listens there). The next instance started with the same
`--addr-file` replaces the file.

## The variables

`peeling-machine env` prints them for a running instance, `record` sets them
for its command:

```bash
eval "$(peeling-machine env)"                                 # sh, bash, zsh: the default instance
peeling-machine env --shell fish | source                     # fish
peeling-machine env --shell powershell | Invoke-Expression    # PowerShell
peeling-machine env --addr-file pm.json --shell dotenv >> "$GITHUB_ENV"
peeling-machine env --addr-file pm.json --shell json          # {"HTTP_PROXY": "...", ...}
eval "$(peeling-machine env --unset)"                         # remove them again
```

`env` finds the instance through `--addr-file`, or else through
`--proxy-addr`, `--api-addr` and `--ca-dir` (the defaults of `run`). It
fails when nothing listens on the proxy address (`--no-check` skips that) or
when the CA directory has no CA. The API token is printed only with
`--with-token`. `--shell dotenv` writes `NAME=value` lines (GitHub Actions'
`$GITHUB_ENV`, `docker --env-file`); `--shell json` one object, and with
`--unset` the names with `null` (the form VS Code's `env` settings use to
remove a variable). The default shell is `fish` when `$SHELL` is fish,
`powershell` on Windows, else `sh`.

| Variable | Value | Read by |
| --- | --- | --- |
| `HTTP_PROXY`, `HTTPS_PROXY`, `http_proxy`, `https_proxy` | `http://127.0.0.1:<port>` | curl (lower case for `http_proxy`), Python, Go, Ruby, git, Node with `NODE_USE_ENV_PROXY`, most CLIs |
| `ALL_PROXY`, `all_proxy` | `http://127.0.0.1:<port>` | tools that fall back to it (curl for other schemes, httpx). Not the port's SOCKS5 URL (`socks5_url` in the address file): some clients, httpx among them, set up every proxy variable when they start and fail on `socks5h://` without a SOCKS package |
| `NO_PROXY`, `no_proxy` | the environment's own entries, then `localhost,127.0.0.1,::1` | see below |
| `NODE_USE_ENV_PROXY` | `1` | Node 22.21+ / 24+: makes `fetch` and `http(s)` use the proxy variables |
| `NODE_EXTRA_CA_CERTS`, `DENO_CERT` | `ca.crt` | Node, Bun, Deno: added to their own roots |
| `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `GIT_SSL_CAINFO`, `AWS_CA_BUNDLE`, `CARGO_HTTP_CAINFO` | `ca-bundle.pem` | OpenSSL users (Python `ssl` / `urllib` / httpx, Ruby, PHP, .NET on Linux), Go on Linux, requests and pip, curl, git, the AWS CLI and SDKs, cargo |
| `PEELING_MACHINE_CA_DIR`, `PEELING_MACHINE_API_URL` | the instance's | `peeling-machine mcp`, the Vite dev server, your scripts |
| `PEELING_MACHINE_API_TOKEN` | the token, only with `--with-token` | `peeling-machine mcp`, scripts calling the API |

The second group of CA variables **replaces** a program's trust store, so
they point at `ca-bundle.pem` in the CA directory: the system's root
certificates followed by the proxy's CA. A program then still verifies the
hosts it reaches without the proxy (`NO_PROXY`, TLS passthrough). The roots
come from the environment's own `SSL_CERT_FILE` when it names another file (a
company bundle), else on Windows from the certificate store (Trusted Root
Certification Authorities and Third-Party Root Certification Authorities,
without certificates in the Disallowed store, those limited to other
purposes than server authentication, and those distrusted from a date),
else from the system's bundle (`/etc/ssl/certs/ca-certificates.crt`,
`/etc/pki/tls/certs/ca-bundle.crt`, `/etc/ssl/cert.pem`, …). Every `run` and
`record` rewrites the bundle when it changed. When no roots are found the
instance warns (with the certificate store's error on Windows) and the
bundle holds the proxy's CA only.

### Loopback and NO_PROXY

By default `localhost`, `127.0.0.1` and `::1` are added to `NO_PROXY`, after
the entries the environment already has (they are kept as they are):

- Go's `http.ProxyFromEnvironment` never proxies loopback anyway, so all
  runtimes agree;
- the API stays reachable: the proxy refuses requests to its own ports, so
  a test that calls `PEELING_MACHINE_API_URL` through the proxy would fail.

`--proxy-loopback` (on `record` and `env`) leaves them out, so a test's calls
to a server on `localhost` are captured too, by the clients that honour
`NO_PROXY` (curl, Python, Node, Ruby; not Go). Such a test must then reach
the API without the proxy itself (`curl --noproxy '*'`). Requests to the
proxy's own ports are refused either way.

### Runtimes that need more

- **Go** on macOS and Windows ignores `SSL_CERT_FILE` and uses the system's
  trust store: install the CA there ([guide: Trust the CA](guide/en/01-install.md#trust-the-ca)), or
  load `NODE_EXTRA_CA_CERTS`'s file into `tls.Config.RootCAs` in tests. Go
  never proxies `localhost` / `127.0.0.1` through `HTTP_PROXY`; use a name that
  resolves to the machine instead, or set the transport's `Proxy` yourself.
- **Java** reads neither the proxy variables nor PEM bundles. Pass
  `-Dhttp.proxyHost=127.0.0.1 -Dhttp.proxyPort=<port> -Dhttps.proxyHost=127.0.0.1 -Dhttps.proxyPort=<port>`
  and a trust store built from the CA:
  `keytool -importcert -noprompt -alias peeling-machine -file "$PEELING_MACHINE_CA_DIR/ca.crt" -keystore pm.p12 -storetype PKCS12 -storepass changeit`,
  then `-Djavax.net.ssl.trustStore=pm.p12 -Djavax.net.ssl.trustStorePassword=changeit`
  (in `JAVA_TOOL_OPTIONS` to reach every JVM). Without the JDK's own roots in
  `pm.p12`, other hosts then fail to verify: import the CA into a copy of
  `$JAVA_HOME/lib/security/cacerts` instead to keep them.
- **Node before 22.21 / 24** ignores the proxy variables for `fetch` and
  `http`; use `undici`'s `EnvHttpProxyAgent` (`setGlobalDispatcher(new EnvHttpProxyAgent())`)
  or `global-agent`. `NODE_EXTRA_CA_CERTS` works in every version.
- **Browsers** ignore all of this: give them the proxy and CA in their own
  settings or launch flags (Playwright: `proxy: {server}` plus
  `ignoreHTTPSErrors`, or the CA in the browser's trust store).
- **.NET** on Windows and macOS uses the system's trust store, like Go.

## Container image

The [`Dockerfile`](https://github.com/Bowenn/peeling-machine/blob/master/Dockerfile) builds the GUI with pnpm, the binary with
`CGO_ENABLED=0`, and copies it into `gcr.io/distroless/static-debian12:nonroot`
(no shell, user `65532`). Build it yourself; no image is published.

```bash
docker build -t peeling-machine .
docker run --rm --name pm -p 127.0.0.1:8080:8080 -p 127.0.0.1:9090:9090 peeling-machine
```

The default command is

```text
run --proxy-addr 0.0.0.0:8080 --api-addr 0.0.0.0:9090 --ca-dir /data --har /data/capture.har --summary
```

Inside the container both ports bind every interface (it prints the `WARN:`
lines), or nothing outside could reach them. Publish them on `127.0.0.1` as
above, or keep them on the CI network. `/data` holds the CA, the API token and,
after `docker stop` (`SIGTERM`), `capture.har`. Pass your own arguments after
the image name to change any of it (`--ephemeral-ca` instead of `--ca-dir /data`,
`--store=sqlite --store-path /data/captures.db`, …).

Getting things out:

```bash
curl -sf http://127.0.0.1:9090/api/ca -o pm-ca.crt                # the CA (no token needed)
TOKEN=$(docker exec pm /usr/local/bin/peeling-machine api token --ca-dir /data)
curl -sf -H "Authorization: Bearer $TOKEN" http://127.0.0.1:9090/api/export.har -o traffic.har
docker stop -t 30 pm && docker cp pm:/data/capture.har .         # or the HAR written on shutdown
```

(`docker cp` works on a stopped container, so drop `--rm` when you need it.)

A client in another container reaches the proxy as a client on another
machine: requests to loopback destinations are refused (the proxy's own
loopback is not the client's), and so are names that resolve to loopback.
Capture traffic to the services under test with `record` on the machine
that runs them.

## Examples

### GitHub Actions: record the test step

```yaml
- uses: actions/setup-go@v5
  with: { go-version-file: go.mod }
- name: Build peeling-machine
  run: |
    git clone --depth 1 https://github.com/Bowenn/peeling-machine.git "$RUNNER_TEMP/pm-src"
    (cd "$RUNNER_TEMP/pm-src" && go build -o "$RUNNER_TEMP/peeling-machine" ./cmd/peeling-machine)
- name: Test (traffic recorded)
  run: "$RUNNER_TEMP/peeling-machine" record --ephemeral-ca --no-api --har artifacts/traffic.har -- npm test
- uses: actions/upload-artifact@v4
  if: always()
  with: { name: traffic, path: artifacts/traffic.har }
```

The binary built without the GUI build serves a placeholder page on the API
port, which a CI run does not need.

### GitHub Actions: one instance for several steps

```yaml
- name: Start peeling-machine
  run: |
    "$RUNNER_TEMP/peeling-machine" run --ephemeral-ca --proxy-addr 127.0.0.1:0 --api-addr 127.0.0.1:0 \
      --addr-file "$RUNNER_TEMP/pm.json" --har artifacts/traffic.har --summary \
      2> "$RUNNER_TEMP/pm.log" &
    echo "PM_PID=$!" >> "$GITHUB_ENV"
    until [ -s "$RUNNER_TEMP/pm.json" ]; do sleep 0.2; done
    "$RUNNER_TEMP/peeling-machine" env --addr-file "$RUNNER_TEMP/pm.json" --shell dotenv >> "$GITHUB_ENV"
- run: npm run test:integration
- run: npm run test:e2e-api
- name: Stop peeling-machine
  if: always()
  run: kill -TERM "$PM_PID"; while kill -0 "$PM_PID" 2>/dev/null; do sleep 0.2; done; cat "$RUNNER_TEMP/pm.log"
- uses: actions/upload-artifact@v4
  if: always()
  with: { name: traffic, path: artifacts/traffic.har }
```

### GitHub Actions: a service container

Service containers take no arguments, so the image's default command applies.
The job runs on the runner (not in a container) and reaches the service on
`localhost`.

<!-- {% raw %} -->

```yaml
jobs:
  test:
    runs-on: ubuntu-latest
    services:
      pm:
        image: peeling-machine:ci   # built and loaded on the runner, or from your own registry
        ports: ["8080:8080", "9090:9090"]
    steps:
      - name: Route through peeling-machine
        run: |
          until curl -sf http://localhost:9090/api/health; do sleep 0.5; done
          curl -sf http://localhost:9090/api/ca -o "$RUNNER_TEMP/pm-ca.crt"
          cat /etc/ssl/certs/ca-certificates.crt "$RUNNER_TEMP/pm-ca.crt" > "$RUNNER_TEMP/pm-bundle.pem"
          {
            echo "HTTP_PROXY=http://localhost:8080"; echo "HTTPS_PROXY=http://localhost:8080"
            echo "http_proxy=http://localhost:8080"; echo "https_proxy=http://localhost:8080"
            echo "NODE_USE_ENV_PROXY=1"
            echo "NODE_EXTRA_CA_CERTS=$RUNNER_TEMP/pm-ca.crt"
            echo "SSL_CERT_FILE=$RUNNER_TEMP/pm-bundle.pem"
            echo "REQUESTS_CA_BUNDLE=$RUNNER_TEMP/pm-bundle.pem"
            echo "CURL_CA_BUNDLE=$RUNNER_TEMP/pm-bundle.pem"
          } >> "$GITHUB_ENV"
      - run: npm test
      - name: Collect the HAR
        if: always()
        run: |
          docker stop -t 30 ${{ job.services.pm.id }}      # SIGTERM: writes /data/capture.har
          docker cp ${{ job.services.pm.id }}:/data/capture.har traffic.har
      - uses: actions/upload-artifact@v4
        if: always()
        with: { name: traffic, path: traffic.har }
```

<!-- {% endraw %} -->

Stop the container in a step of your own, as above: the runner's own clean-up
at the end of the job comes after your last step (too late to upload the
file) and may not give the instance time to write it. Or export over the API
(`/api/export.har` with the token from `docker exec … api token --ca-dir /data`).

### A plain shell script

```sh
#!/bin/sh
set -eu
peeling-machine record --ephemeral-ca --har traffic.har -- sh -c '
  curl -sf https://api.example.com/health
  python3 smoke_test.py
'
echo "recorded: $(jq '.log.entries | length' traffic.har) exchanges"
```

## Not built (yet)

Proposals for later, not part of this mode:

- **Assertions** on the recording, so a run fails on traffic it should not
  have made: `--fail-on 'status:5xx'` or `--fail-on 'host:!*.internal'` in the
  GUI's query syntax, `--max-requests N`, "no request left unanswered". The
  summary already counts what they would check.
- A HAR filter (`--har-query 'host:api.example.com'`), reusing
  `capture.ParseQuery`; today the HAR holds every HTTP and WebSocket exchange
  and `GET /api/export.har` filters.
- A JUnit-style or JSON summary file for CI dashboards.
- A published image and release binaries.
