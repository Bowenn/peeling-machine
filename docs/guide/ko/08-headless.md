# CI와 헤드리스 사용

<!-- i18n-source: docs/guide/en/08-headless.md sha256:413ce59dc707 -->
> [!NOTE]
> 이 문서는 Claude가 영어 원문을 번역한 것입니다. 내용은 영어 원문을 기준으로 합니다: [docs/guide/en/08-headless.md](../en/08-headless.md) (버전 `413ce59dc707`, 2026-12-21).

Peeling Machine은 GUI 없이도 실행됩니다. 테스트 명령을 감싸서 그 트래픽을 HAR 파일로 남기거나, CI 작업에서 비어 있는 포트로 오래 실행되는 인스턴스를 띄우거나, 어떤 셸에서든 프록시 변수를 출력하거나, 컨테이너 이미지를 빌드하거나, API를 스크립트로 다룰 수 있습니다. 전체 레퍼런스(시그널, 종료 순서, 주소 파일, 모든 변수, 추가 설정이 필요한 런타임, GitHub Actions 예제)는 [`docs/ci.md`](../../ci.md)에 있습니다.

## 명령 기록하기

```bash
peeling-machine record --ephemeral-ca --har artifacts/traffic.har -- npm test
```

`record`는:

1. 비어 있는 loopback 포트(`127.0.0.1:0`)에서 프록시와 API를 시작합니다.
2. [프록시와 CA 변수](#변수)를 설정한 채로 명령을 실행합니다.
3. `SIGTERM`, `SIGHUP`, `SIGINT`, `SIGQUIT`을 명령에 전달하고 명령이 종료될 때까지 계속 기록하므로, 테스트 러너의 정리 단계 트래픽도 캡처됩니다.
4. 프록시를 멈추고(진행 중인 요청은 끝까지 처리되고, 열린 스트림은 끊긴 것으로 기록됩니다) HAR을 쓰고, stderr에 요약을 출력하고, 자신이 만든 것을 지웁니다.
5. 명령의 종료 코드로 종료합니다.

HAR은 명령이 어떻게 되었든 기록되며, 명령이 실패하거나 시작조차 못 해도 마찬가지입니다. `--har`이 없으면(그리고 `--store=sqlite`도 없으면) 아무것도 남지 않지만, 요약은 여전히 무엇이 지나갔는지 알려 줍니다.

```text
peeling-machine: 12 exchanges (10 2xx, 1 4xx, 1 failed, 2 tcp); HAR out.har (11 entries)
```

`run`이 받는 모든 옵션은 `record`에서도 동작합니다(`--store=sqlite --store-path …`, `--rewrites`, `--tls-passthrough`, `--upstream-http`, …). `record` 자체의 플래그(`peeling-machine record --help`):

| 플래그 | 기본값 | 용도 |
| --- | --- | --- |
| `--har` | *(없음)* | 명령이 종료될 때 HTTP와 WebSocket 요청을 이 HAR 파일에 기록(`0600`, Windows에서는 폴더의 권한. 절반만 쓰인 파일은 남기지 않음) |
| `--ephemeral-ca` | 꺼짐 | 임시 디렉터리에 새 CA와 API token을 만들고 종료 시 삭제. `--store=sqlite`와 함께 쓰면 `--store-path`도 지정 |
| `--addr-file` | *(없음)* | 리스닝을 시작하면 바인딩된 주소를 JSON으로 기록. 종료 시 삭제 |
| `--no-api` | 꺼짐 | 명령이 실행되는 동안 API(와 GUI)를 띄우지 않음 |
| `--proxy-loopback` | 꺼짐 | 명령의 loopback 트래픽도 프록시를 거치게 함(기본적으로 `localhost`, `127.0.0.1`, `::1`은 `NO_PROXY`에 들어감) |
| `--with-token` | 꺼짐 | API token을 `PEELING_MACHINE_API_TOKEN`으로 명령에 전달 |
| `--summary` | 켜짐 | stderr의 요약 줄 |

`--`는 `record`의 플래그를 끝냅니다. 명령이 `-`로 시작하지 않으면 생략할 수 있습니다.

| 종료 코드 | 의미 |
| --- | --- |
| 명령의 종료 코드 | 명령이 실행됨. 시그널로 종료된 명령은 `128 + signal` |
| `125` | `record` 자체가 실패함: 잘못된 플래그, 바인딩할 수 없는 포트, 또는 명령이 성공한 뒤 HAR을 쓸 수 없음 |
| `126` | 명령을 찾았지만 실행할 수 없음 |
| `127` | 명령을 찾을 수 없음 |

터미널에서 입력한 `Ctrl-C`는 이미 명령에 전달되므로 `record`가 다시 보내지 않습니다. Windows에서도 명령에 전달됩니다. Windows에서 콘솔 창을 닫아도 HAR은 기록됩니다. Windows가 약 5초를 허용하므로 `record`는 명령에 잠깐 시간을 준 뒤 명령을 종료합니다([Windows에서 중지하기](#windows에서-중지하기)). 명령이 시작하는 컨테이너(`docker run`, Testcontainers)는 변수를 물려받지 않습니다. [`docs/ci.md`](../../ci.md#capturing-what-the-command-does-in-containers-it-starts)를 참고하세요.

## 오래 실행되는 인스턴스

트래픽이 명령 하나의 것이 아닐 때(서비스, 작업의 여러 단계)는 멈추라는 지시가 있을 때까지 인스턴스를 실행합니다.

```bash
# A long-running instance on free ports: the address file appears once it listens
peeling-machine run --ephemeral-ca --proxy-addr 127.0.0.1:0 --api-addr 127.0.0.1:0 \
  --addr-file pm.json --har traffic.har --summary &
until [ -s pm.json ]; do sleep 0.2; done
eval "$(peeling-machine env --addr-file pm.json)"   # route this shell through it
./integration-tests.sh
kill -TERM %1                                       # finishes in-flight requests, writes traffic.har
```

- 포트 `0`은 비어 있는 포트를 고릅니다. **주소 파일**(`--addr-file`)은 어떤 포트가 선택되었는지를 URL, CA 경로, 프로세스 id와 함께 알려 줍니다. token은 절대 들어가지 않습니다. `--addr-file -`는 대신 stdout에 JSON 한 줄로 출력합니다. 형식: [`docs/ci.md`](../../ci.md#the-address-file). 강제로 종료된 인스턴스는 이 파일을 지우지 못하므로, 파일이 이미 없는 인스턴스를 가리킬 수 있습니다. 믿기 전에 그 `pid`가 아직 실행 중인지 확인하거나, `peeling-machine env --addr-file`로 프록시에 연결되는지 확인하세요. 같은 `--addr-file`로 다음에 시작하면 파일이 교체됩니다.
- `SIGTERM` / `SIGINT`를 받으면 진행 중인 요청은 끝까지 처리되고(최대 5초), 유휴 터널은 닫히고, 열린 스트림은 끊기며 끊긴 것으로 기록됩니다(`cut: the proxy shut down`). 그다음 HAR이 기록되고, 요약이 출력되고, 저장소가 닫힙니다. 주소 파일과 임시 CA 디렉터리는 마지막에 삭제됩니다.

### Windows에서 중지하기

Windows에는 보낼 `SIGTERM`이 없습니다. 깔끔하게 멈추는 방법은 인스턴스의 콘솔에서 `Ctrl+C`를 누르거나 그 콘솔 창을 닫는 것입니다(이때 Windows는 약 5초를 허용하므로 진행 중인 요청에는 5초 대신 1초가 주어집니다). `Stop-Process`, `taskkill /F`, 작업 관리자는 프로세스를 즉시 끝냅니다. HAR은 기록되지 않고 주소 파일은 남습니다. 그렇게 남은 임시 CA 디렉터리(`%TEMP%\peeling-machine-ca-*`, CA 키와 API token이 들어 있음)는 다음에 어떤 인스턴스든 시작할 때 삭제됩니다.

인스턴스를 시작하는 프로그램은 `--exit-on-stdin-close`와 stdin으로 파이프를 주어 인스턴스를 시작했다면, 인스턴스의 표준 입력을 닫아 깔끔하게 멈출 수 있습니다. Node에서는 다음과 같습니다.

```js
const { spawn } = require('node:child_process');
const pm = spawn('peeling-machine', ['run', '--har', 'traffic.har', '--exit-on-stdin-close'],
  { stdio: ['pipe', 'inherit', 'inherit'] });
// ... later: a clean stop, traffic.har is written
pm.stdin.end();
```

파이프에 쓰인 내용은 무시됩니다. 인스턴스는 입력이 끝나면 멈추므로, 이미 끝에 도달한 stdin(`NUL`, `/dev/null`)이면 즉시 멈춥니다. 이 플래그는 모든 시스템에서 동작합니다. VS Code 확장은 Windows에서 이 방법으로 자신의 인스턴스를 멈춥니다.

## 변수

`peeling-machine env`는 셸이나 어떤 프로그램이든 실행 중인 인스턴스를 거치게 하는 변수를 출력합니다. `record`도 자신의 명령에 같은 변수를 설정합니다.

```bash
eval "$(peeling-machine env)"                                 # sh, bash, zsh: the default instance
peeling-machine env --shell fish | source                     # fish
peeling-machine env --shell powershell | Invoke-Expression    # PowerShell
peeling-machine env --addr-file pm.json --shell dotenv >> "$GITHUB_ENV"
peeling-machine env --addr-file pm.json --shell json          # {"HTTP_PROXY": "...", ...}
eval "$(peeling-machine env --unset)"                         # remove them again
```

- **프록시:** `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`를 대문자와 소문자로, 모두 `http://`로 설정합니다. `NODE_USE_ENV_PROXY=1`(Node 22.21+ / 24+).
- **CA:** `NODE_EXTRA_CA_CERTS`와 `DENO_CERT`는 `ca.crt`를 가리킵니다(런타임 자체의 루트에 추가됨). `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `GIT_SSL_CAINFO`, `AWS_CA_BUNDLE`, `CARGO_HTTP_CAINFO`는 신뢰 저장소를 대체하므로 `ca-bundle.pem`을 가리킵니다. 이 파일은 시스템 루트에 프록시의 CA를 더한 것이라, 프록시를 거치지 않고 접속하는 호스트도 여전히 검증됩니다. Windows에서는 루트를 인증서 저장소(신뢰할 수 있는 루트 인증 기관과 타사 루트 인증 기관)에서 가져옵니다.
- **`NO_PROXY`:** 사용자 자신의 항목 다음에 `localhost,127.0.0.1,::1`이 옵니다. 단 `--proxy-loopback`이면 빠집니다.
- **Peeling Machine:** `PEELING_MACHINE_CA_DIR`, `PEELING_MACHINE_API_URL`. `PEELING_MACHINE_API_TOKEN`은 `--with-token`일 때만.

`env`는 `--addr-file`로 인스턴스를 찾고, 없으면 `--proxy-addr`, `--api-addr`, `--ca-dir`(`run`의 기본값)로 찾습니다. 프록시 주소에서 아무것도 리스닝하지 않으면 실패합니다(`--no-check`로 이 확인을 건너뜁니다).

macOS / Windows의 Go와 .NET, Java, 22.21 이전의 Node는 변수만으로는 부족합니다. [`docs/ci.md`](../../ci.md#runtimes-that-need-more)를 참고하세요. 모든 변수와 그것을 읽는 프로그램: [`docs/ci.md`](../../ci.md#the-variables).

## 컨테이너 이미지

```bash
docker build -t peeling-machine .
docker run --rm --name pm -p 127.0.0.1:8080:8080 -p 127.0.0.1:9090:9090 peeling-machine
```

이미지는 distroless이며 root가 아닌 사용자로 실행됩니다. 기본 명령은 컨테이너 안에서 `0.0.0.0:8080` / `:9090`에서 리스닝하고, CA와 token을 `/data`에 보관하며, `docker stop` 시 `/data/capture.har`을 기록합니다. 배포된 이미지는 없으니 직접 빌드하세요. CA와 HAR을 꺼내는 방법, CI 서비스 컨테이너로 실행하는 방법: [`docs/ci.md`](../../ci.md#container-image).

## API 스크립팅

GUI가 하는 모든 일은 API 포트의 API를 거치므로 스크립트로도 할 수 있습니다. `/api/ca`와 `/api/health`를 제외한 모든 `/api/*` 경로에는 token이 필요합니다.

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

검색, 재전송, 중단점, 재작성 규칙, 프로토콜 디코더, HAR 파일에 대한 엔드포인트와 그 파라미터 및 응답은 [`docs/api.md`](../../api.md)에 있습니다.
