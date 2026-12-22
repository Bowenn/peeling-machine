# peeling-machine

[English](README.md) | [简体中文](README.zh-CN.md) | [日本語](README.ja.md) | 한국어 | [Español](README.es.md)

<!-- i18n-source: README.md sha256:5447324c53f6 -->
> [!NOTE]
> 이 문서는 Claude가 영어 원문을 번역한 것입니다. 내용은 영어 원문을 기준으로 합니다: [README.md](README.md) (버전 `5447324c53f6`, 2026-12-21).

Peeling Machine은 로컬 HTTP/HTTPS 네트워크 트래픽을 캡처하고 살펴보기 위한 개발자 도구입니다. 자체 인증 기관(CA)을 갖춘 로컬 MITM 프록시로 동작하며, 브라우저와 모바일 기기의 요청을 가로채고 복호화하여 기록하므로 API 디버깅과 네트워크 분석이 쉬워집니다.

React GUI가 내장된 하나의 독립 실행형 Go 바이너리이며, GUI는 브라우저에서 사용합니다. HTTP 외에도 WebSocket, 원시 TCP 스트림, UDP 데이터그램을 기록하고, 트래픽을 재전송·보류·재작성하며, CI에서 헤드리스로, VS Code에서, 그리고 MCP를 통해 AI 에이전트용으로 실행됩니다.

**자세한 내용은 [사용자 가이드](docs/guide/ko/README.md)에 있습니다**. 이 페이지는 개요입니다.

## 설치

[GitHub Releases](https://github.com/Bowenn/peeling-machine/releases)에서 자신의 시스템에 맞는 압축 파일을 다운로드하고, `checksums.txt`로 검증한 뒤, 바이너리를 `PATH`에 둡니다:

```bash
# macOS on Apple silicon; the guide lists the other archives
shasum -a 256 --ignore-missing -c checksums.txt
mkdir peeling-machine && tar -xzf peeling-machine_0.1.0_darwin_arm64.tar.gz -C peeling-machine
install -m 0755 peeling-machine/peeling-machine ~/.local/bin/
peeling-machine version
```

바이너리에 아직 서명이 없으므로 macOS와 Windows는 처음 실행하기 전에 확인을 요청합니다: [macOS](docs/guide/ko/01-install.md#macos에서-서명되지-않은-바이너리-허용)와 [Windows](docs/guide/ko/01-install.md#windows의-smartscreen)를 참고하세요.

대신 소스에서 빌드하려면 Go 1.26.2+(`go.mod`의 버전)가 필요하며, GUI를 빌드하려면 Node 20.19+ 또는 22.12+와 [pnpm](https://pnpm.io)이 필요합니다.

```bash
# Build the React GUI once (produces web/dist, which the Go binary embeds).
cd web && pnpm install && pnpm run build && cd ..

# Build the binary and put it on your PATH.
go build -o ~/.local/bin/peeling-machine ./cmd/peeling-machine
```

저장소에서는 이 페이지에 `peeling-machine`이라고 적힌 곳마다 `go run ./cmd/peeling-machine`을 사용할 수 있습니다. 자세한 내용은 [설치와 첫 실행](docs/guide/ko/01-install.md)을 참고하세요.

## 빠른 시작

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

macOS, Windows, Linux, Firefox, 휴대폰에서 CA를 신뢰하는 방법과 다시 제거하는 방법: [CA 신뢰](docs/guide/ko/01-install.md#ca-신뢰). 먼저 [보안](#보안)을 읽으세요. 브라우저는 HTTP/HTTPS 프록시를 `127.0.0.1:8080`으로 설정하고, 셸에서는 `eval "$(peeling-machine env)"`를 실행합니다([트래픽 캡처](docs/guide/ko/02-capturing.md)).

## 기능

- **HTTP와 HTTPS**: 스트리밍되는 그대로 전체 헤더와 본문을 캡처합니다. 전달되는 본문은 절대 잘리지 않으며, 저장되는 사본은 1 MiB로 제한됩니다([트래픽 캡처](docs/guide/ko/02-capturing.md)).
- 같은 포트의 **SOCKS5**, 프레임 단위의 **WebSocket**, **원시 TCP** 스트림, **UDP** 데이터그램, 그리고 인증서를 고정(pinning)하는 앱을 위한 **TLS 패스스루**([기록되는 항목](docs/guide/ko/02-capturing.md#기록되는-항목)).
- **휴대폰 연결**: QR 코드, CA 지문, 플랫폼별 단계가 담긴 페이지([휴대폰과 기타 기기](docs/guide/ko/02-capturing.md#휴대폰과-기타-기기)).
- **업스트림 프록시**: HTTP 또는 SOCKS5 프록시를 거치거나, 규칙 파일로 호스트별로 지정합니다([다른 프록시 경유](docs/guide/ko/02-capturing.md#다른-프록시-경유)).
- **세 가지 보기**: 목록, 타임라인, 도메인. 트래픽이 도착하는 대로 실시간으로 갱신됩니다([보기](docs/guide/ko/03-reading.md#보기)).
- **본문 뷰어**: JSON 트리, server-sent events, 미디어, 텍스트, hex. 압축된 본문은 디코딩됩니다([본문 뷰어](docs/guide/ko/03-reading.md#본문-뷰어)).
- **프로토콜 디코더**: JSON 파일에 정의한 대로 사용자 정의 TCP 프로토콜을 프레임과 필드로 나눕니다([디코딩된 프레임](docs/guide/ko/03-reading.md#디코딩된-프레임)).
- **필터**: 칩 또는 입력하는 쿼리(`host:*.api.dev status:5xx method:POST`). 링크로 공유하고, 이름을 붙여 저장하고, 오래된 기록을 페이지 단위로 불러올 수 있습니다([찾기](docs/guide/ko/04-finding.md)).
- 어떤 요청이든 그대로 또는 편집해서 **재전송**합니다([재전송](docs/guide/ko/05-changing.md#재전송)).
- **중단점**: 요청이나 응답을 보류하고, 편집하고, 원하는 순서대로 해제하여 경쟁 상태를 재현합니다([중단점](docs/guide/ko/05-changing.md#중단점)).
- **재작성 규칙과 스로틀링**: 헤더 변경, 리디렉션, 모의 응답, 지연 추가, 대역폭 제한([재작성 규칙과 스로틀링](docs/guide/ko/05-changing.md#재작성-규칙과-스로틀링)).
- **도구 상자**: 페이지 안에서 base64 / URL / hex, JWT, 타임스탬프 디코딩. 두 요청의 **비교**. **단축키 버튼**([도구 상자, 비교, 단축키 버튼](docs/guide/ko/06-toolbox.md)).
- 재시작해도 유지되는 **SQLite 기록**, 보존 기간 설정 포함([SQLite에 기록 보관하기](docs/guide/ko/07-storage.md#sqlite에-기록-보관하기)).
- **HAR** 내보내기와 가져오기, **cURL로 복사**([HAR](docs/guide/ko/07-storage.md#har), [cURL로 복사](docs/guide/ko/07-storage.md#curl로-복사)).
- **헤드리스와 CI**: `peeling-machine record --har traffic.har -- npm test`, `env`, 컨테이너 이미지([CI와 헤드리스 사용](docs/guide/ko/08-headless.md)).
- **VS Code 확장**: 시작 또는 연결, 요청 탐색과 재전송, 디버그 세션과 터미널을 프록시 경유로 라우팅([VS Code](docs/guide/ko/09-vscode.md)).
- **AI 에이전트(MCP)**: 기본적으로 읽기 전용이며, 쓰기 도구는 플래그 뒤에 있고, 비밀 정보는 마스킹됩니다([AI 에이전트](docs/guide/ko/10-mcp.md)).
- **언어**: GUI, 연결 페이지, 확장을 영어, 중국어 간체, 일본어, 한국어, 스페인어로 제공하며, 폴더에서 직접 만든 언어도 사용할 수 있습니다([언어](docs/guide/ko/12-languages.md)).

아직 계획 중인 항목: 로드맵 [`docs/plan.md`](docs/plan.md)를 참고하세요.

## 보안

Peeling Machine의 루트 CA는 **공격 수단**입니다. 이 CA를 신뢰하는 기기는 이 프로세스가 **어떤** 호스트 이름에 대해서든 위조한 인증서를 받아들입니다. 핵심 사항은 다음과 같습니다(자세한 내용은 [보안과 문제 해결](docs/guide/ko/11-security.md)):

- **CA는 본인 소유의 기기에만 설치하고, 다 쓰고 나면 제거하세요**([CA 제거](docs/guide/ko/01-install.md#ca-제거)). 개인 키는 `~/.peeling-machine/ca.key`입니다.
- **기본값은 loopback입니다.** 두 포트 모두 `127.0.0.1`에서 수신합니다. 휴대폰을 위해 네트워크에 바인딩하는 것(`--proxy-addr 0.0.0.0:8080 --api-addr 0.0.0.0:9090`)은 명시적인 옵트인이며, `WARN:`을 출력하고 프록시 포트를 해당 네트워크의 개방형 프록시로 만듭니다([공유 네트워크에서](docs/guide/ko/11-security.md#공유-네트워크에서)).
- **API에는 token이 필요합니다**(`~/.peeling-machine/api-token`, `peeling-machine api token`). `/api/ca`와 `/api/health`는 예외입니다. 이 컴퓨터의 브라우저는 대신 세션 cookie를 받고, 다른 기기는 `peeling-machine api url` 링크를 한 번 엽니다([API 접근](docs/guide/ko/11-security.md#api-접근)).
- **캡처는 복호화된 트래픽입니다.** `--store=sqlite` 데이터베이스와 HAR 파일에는 cookie와 `Authorization` 헤더가 평문으로 들어 있습니다([트래픽을 담은 파일](docs/guide/ko/11-security.md#트래픽을-담은-파일)).

## 문서

- [사용자 가이드](docs/guide/ko/README.md): 설치, 캡처, 읽기, 찾기, 트래픽 변경, CI, VS Code, MCP, 보안, 언어.
- 개발자 문서(영어): [`docs/api.md`](docs/api.md)(API 계약), [`docs/ci.md`](docs/ci.md)(헤드리스와 CI), [`docs/mcp.md`](docs/mcp.md)(MCP 도구), [`docs/rewrites.md`](docs/rewrites.md)(재작성 규칙), [`docs/proxies.md`](docs/proxies.md)(업스트림 규칙), [`docs/protocols.md`](docs/protocols.md)(프로토콜 디코더), [`vscode/README.md`](vscode/README.md)(확장).
- [`docs/plan.md`](docs/plan.md)(로드맵)와 [`CLAUDE.md`](CLAUDE.md)(아키텍처 노트와 불변 조건).

## 개발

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

- 저장소에는 자리 표시용 `web/dist/index.html`이 포함되어 있어 첫 `pnpm run build` 전에도 `go build ./...`가 동작합니다. 빌드가 이 파일을 덮어쓰므로, 커밋하기 전에 `git checkout web/dist/index.html`을 실행하고, GUI를 빌드할 때마다 Go 바이너리를 다시 빌드해 새 번들을 내장하세요.
- Vite 개발 서버는 `/api/*`를 `127.0.0.1:9090`으로 프록시하고 `~/.peeling-machine/api-token`의 API token을 bearer 헤더로 추가하므로, Go 바이너리와 `pnpm run dev`를 아무것도 붙여 넣지 않고 나란히 실행할 수 있습니다. 기본값이 아닌 `--ca-dir`나 `--api-addr`를 쓴다면 Vite에 `PEELING_MACHINE_CA_DIR` / `PEELING_MACHINE_API_URL`(예: `http://127.0.0.1:19090`)을 설정하세요. 이 변수는 Vite와 `peeling-machine mcp`만 읽습니다.

리스너 두 개, 프로세스 하나: `127.0.0.1:8080`은 프록시(HTTP와 SOCKS5, 첫 바이트로 구분. `CONNECT` 터널은 첫 바이트에 따라 TLS 가로채기, 평문 HTTP, 원시 스트림으로 라우팅)이고, `127.0.0.1:9090`은 API와 GUI를 제공하므로 프록시 포트는 오직 프록시 프로토콜만 사용합니다.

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

## 라이선스

[`LICENSE`](LICENSE)를 참고하세요.
