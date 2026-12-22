# 보안과 문제 해결

<!-- i18n-source: docs/guide/en/11-security.md sha256:3aa88b07e3a7 -->
> [!NOTE]
> 이 문서는 Claude가 영어 원문을 번역한 것입니다. 내용은 영어 원문을 기준으로 합니다: [docs/guide/en/11-security.md](../en/11-security.md) (버전 `3aa88b07e3a7`, 2026-12-21).

Peeling Machine은 트래픽을 복호화하므로, 이 프로그램이 만드는 것들(루트 CA, API token, 캡처 데이터베이스)은 민감한 자료입니다. 이 장에서는 각각이 무엇을 가능하게 하는지, API가 어떻게 잠겨 있는지, 네트워크에 열면 무엇이 노출되는지, 그리고 사람들이 가장 자주 겪는 문제를 어떻게 해결하는지 설명합니다.

## 루트 CA

Peeling Machine의 루트 CA는 **공격 도구**입니다. 이 CA를 신뢰하는 기기는 이 프로세스가 위조한 **모든** 호스트 이름의 인증서를 받아들이며, 이로써 Peeling Machine은 의도적으로 프록시를 거치게 한 트래픽뿐 아니라 그 기기의 모든 TLS 연결을 복호화할 수 있게 됩니다.

- **직접 소유한 기기에만 설치하세요.** 자신이 소유하지 않은 머신에 이 CA를 설치하는 것은 공격자가 MITM 인증서를 심는 것과 구별할 수 없습니다.
- **다 쓰면 제거하세요**([CA 제거](01-install.md#ca-제거)). 영구적인 신뢰 앵커가 아니라 디버깅 전용 임시 출입증으로 다루세요.
- **개인 키를 지키세요.** 개인 키는 `~/.peeling-machine/ca.key`에 있습니다. 이 파일과 기기의 네트워크에 대한 접근 권한을 가진 사람은 이 CA를 신뢰하는 모든 기기의 TLS를 복호화할 수 있습니다. 시작할 때 다른 사용자가 읽을 수 있는 `ca.key`나 `api-token`은 `0600`으로, CA 폴더는 `0700`으로 권한이 강화됩니다. `ca.crt`와 짝이 맞지 않는 `ca.key`는 거부됩니다. 둘 다 삭제하면 새 루트 CA가 생성되니, 그다음 새 `ca.crt`를 설치하세요.
- **GUI는 먼저 확인합니다.** **CA 다운로드**는 다운로드 전에 확인용 체크박스 두 개를 보여 주고, `peeling-machine ca export`는 stderr에 `WARN:` 배너를 출력합니다. `/api/ca` 자체는 인증 없이 다운로드할 수 있도록 남아 있으므로 `curl --cacert "$(peeling-machine ca export)" …` 같은 스크립트 흐름과 휴대폰은 계속 동작합니다. 마찰은 엔드포인트가 아니라 인터페이스에 있습니다.

## 트래픽을 담은 파일

- **캡처 데이터베이스는 복호화된 트래픽입니다.** `--store=sqlite`를 쓰면 캡처된 모든 요청과 응답(본문은 `--body-cap`까지, cookie와 `Authorization` 헤더 포함)이 평문으로 `~/.peeling-machine/captures.db`에 기록되고, 보존 정책이 지울 때까지(기본 1주) 남아 있습니다. 이 파일(과 그 `-wal` / `-shm` 파일)은 `0600`으로 만들어지고, 파일이 만드는 폴더는 `0700`입니다. `/tmp` 같은 기존 폴더는 그대로 두므로 `--store-path`는 비공개 폴더에 두세요. 다 쓰면 파일을 삭제하고(또는 **지우기**를 누르고), 직접 관리하지 않는 동기화 또는 백업 폴더에는 두지 마세요. 암호화되어 있지 않습니다.
- **HAR 파일**(`--har`, **⤓ HAR**)에도 같은 복호화된 트래픽이 담깁니다. `--har`은 파일을 `0600`으로 씁니다. 이 모드가 없는 Windows에서는 파일이 기록되는 폴더의 권한을 상속하므로, 나만 읽을 수 있는 폴더(사용자 프로필이 그렇습니다)에 두세요.
- **임시 CA 디렉터리**(`--ephemeral-ca`: 시스템 임시 폴더의 `peeling-machine-ca-*`, `0700`)에는 그 인스턴스의 CA 키와 API token이 들어 있습니다. 종료 시 삭제되며, 프로세스가 강제로 종료된 경우(`kill -9`. Windows에서는 `Stop-Process`, `taskkill /F` 또는 작업 관리자)에는 다음에 시작하는 인스턴스가 삭제합니다. `owner.lock` 파일이 없는 디렉터리는 건드리지 않고, 그 이름을 담은 로그 한 줄을 남깁니다.

## API 접근

API는 복호화된 트래픽을 제공하므로 잠겨 있습니다.

- **기본은 loopback입니다.** `--proxy-addr` / `--api-addr`의 기본값은 `127.0.0.1`입니다. 다른 인터페이스는 명시적으로 선택해야 하며, 선택하면 `WARN:`이 출력됩니다([공유 네트워크에서](#공유-네트워크에서)).
- **API token.** 첫 실행 시 `~/.peeling-machine/api-token`(모드 `0600`)에 생성되며, `/api/ca`와 `/api/health`를 제외한 `/api/*`에 필요합니다(`/api` 밖에서는 휴대폰용 페이지 `/setup`도 공개입니다). 스크립트는 `Authorization: Bearer $(peeling-machine api token)`을 보냅니다. 파일을 삭제하면 token이 교체됩니다.
- **GUI는 token을 보지 않습니다.** 같은 머신의 브라우저가 페이지를 열면 `HttpOnly`, `SameSite=Strict` 세션 cookie를 받는데, 여기에는 서버 프로세스가 살아 있는 동안만 유효한 별도의 무작위 비밀 값이 들어 있습니다. 다른 기기는 token 링크(`peeling-machine api url`)를 한 번 열어 token을 이 cookie로 교환하며, 재시작할 때마다 다시 해야 합니다.
- **DNS 리바인딩 방어.** API 포트는 `Host` 헤더가 `localhost`, IP 주소, 또는 `--api-addr`의 호스트일 때만 응답합니다.
- **CORS.** 정확히 `localhost` / `127.0.0.1` / `[::1]`인 오리진만 자격 증명 없이 허용합니다. `http://localhost.evil.com`은 일치하지 않습니다.
- **CSRF.** cookie는 같은 오리진의 요청에서만 인정되므로, 다른 `localhost` 포트의 페이지는 cookie를 통해 조작할 수 없습니다.
- **자기 자신으로의 프록시 금지.** 프록시는 이 머신에 있는 자신의 API 포트나 프록시 포트로 가는 요청을 거부하므로(`502`), 프록시를 쓰는 기기가 프록시를 통해 GUI cookie를 얻을 수 없습니다. 다른 머신의 클라이언트는 loopback으로 해석되는 이름이나 업스트림 체인을 통하는 경우를 포함해, 프록시를 통해 이 머신의 loopback에 전혀 접근할 수 없으므로 로컬 전용 서비스가 네트워크에 노출되지 않습니다.

token이 막지 *못하는* 것: 같은 머신에서 사용자 본인 권한으로 실행되는 프로그램은 token 파일을 읽을 수 있습니다. 모든 로컬 프로그램(공유 머신이라면 다른 사용자의 프로그램 포함)은 loopback에서 GUI를 불러와 세션 cookie를 받을 수 있고, 이 cookie는 서버가 종료될 때까지 API에서 동작합니다. 다만 token이 드러나지는 않습니다. token은 웹 페이지와 다른 기기를 막을 뿐, 로컬 소프트웨어를 막지는 않습니다.

자세한 내용: [`docs/api.md`](../../api.md#authentication).

## 공유 네트워크에서

포트를 loopback 밖으로 바인딩하면(휴대폰용, [휴대폰과 기타 기기](02-capturing.md#휴대폰과-기타-기기)) 그 네트워크의 모든 사람에게 노출됩니다. 신뢰하는 네트워크에서만 그렇게 하고, 다 쓰면 프로세스를 멈추거나 기본값으로 돌아가세요.

- 프록시 포트에는 인증이 없습니다. 접근할 수 있는 사람은 누구나 열린 HTTP 및 SOCKS5 프록시로 쓸 수 있고, 그들의 트래픽도 캡처됩니다.
- 유휴 연결은 닫히고 SOCKS5 UDP 연결(association) 수에는 상한이 있습니다(`--keepalive-timeout`, `--stream-idle-timeout`, `--max-udp-associations`, [유휴 연결과 제한](02-capturing.md#유휴-연결과-제한) 참고). 다만 TCP 연결 수에는 상한이 없습니다. 포트에 접근할 수 있는 사람은 시스템이 허용하는 만큼 얼마든지 열 수 있습니다.

API는 다른 기기에서 여전히 token을 요구하며, 연결 페이지는 token을 절대 보여 주지 않습니다.

## 문제 해결

### HTTPS가 인증서 오류로 실패함

클라이언트가 CA를 신뢰하지 않는 것입니다. 다음 순서로 확인하세요.

- 이 클라이언트가 사용하는 저장소에 CA가 설치되어 있는지([CA 신뢰](01-install.md#ca-신뢰)). Linux의 Firefox와 Chrome은 자체 저장소를 씁니다.
- iOS에서 전체 신뢰가 켜져 있는지(설정 → 일반 → 정보 → 인증서 신뢰 설정).
- 설치한 CA가 현재 CA인지. `ca.crt` / `ca.key`를 삭제했거나 `--ephemeral-ca` 또는 다른 `--ca-dir`을 썼다면 새로 설치해야 할 CA가 있습니다.
- macOS에서 `security verify-cert -c ~/.peeling-machine/ca.crt`가 성공을 보고하는지.

### 특정 프로그램에서만 HTTPS가 실패함

많은 런타임이 시스템 저장소를 쓰지 않거나 프록시 변수를 읽지 않습니다.

- **Node**는 `NODE_EXTRA_CA_CERTS`가 필요하고, 22.21 / 24 이전에는 `fetch`와 `http`에서 프록시 변수를 무시합니다(새 버전에서는 `NODE_USE_ENV_PROXY=1`로 켭니다).
- **Python**(`requests`, `httpx`, `pip`)은 `REQUESTS_CA_BUNDLE` / `SSL_CERT_FILE`을 읽습니다.
- **macOS와 Windows의 Go와 .NET**은 시스템 저장소만 씁니다. Go는 `localhost`를 절대 프록시로 보내지 않습니다.
- **Java**는 프록시 변수도 PEM 파일도 읽지 않습니다. `-Dhttps.proxyHost`와 신뢰 저장소가 필요합니다.
- **Windows의 `curl.exe`**는 `--ssl-no-revoke`가 필요합니다([아래](#windows-curlexe가-종료-코드-60으로-실패함)).

`peeling-machine env`(또는 `record`)는 변수로 할 수 있는 모든 것을 설정합니다. 나머지는 [`docs/ci.md`](../../ci.md#runtimes-that-need-more)에 있습니다.

### Windows: `curl.exe`가 종료 코드 60으로 실패함

Windows에 내장된 `curl.exe`는 Schannel을 쓰는데, Schannel은 폐기 여부도 확인하므로 프록시의 인증서에 폐기 정보가 없어 실패합니다(`CRYPT_E_NO_REVOCATION_CHECK`, 종료 코드 60). `--ssl-no-revoke`를 넘기세요.

```powershell
curl.exe --ssl-no-revoke -x http://127.0.0.1:8080 https://example.com/
```

OpenSSL로 빌드한 curl(Git for Windows, MSYS2)은 폐기 여부를 확인하지 않으며, `peeling-machine env`가 설정하는 `CURL_CA_BUNDLE`을 읽습니다.

### macOS: CA를 가져올 때 `Error: -25294`

키체인 접근이 **iCloud** 또는 **로컬 항목**(Local Items)으로 가져온 것입니다. [macOS](01-install.md#macos)의 `security add-trusted-cert` 명령을 쓰거나, 가져오기 전에 사이드바에서 **로그인**(login)을 선택하세요.

### Android 앱이 CA를 무시함

Android 7부터 앱은 네트워크 보안 구성(network security config)이 허용할 때만 사용자가 설치한 CA를 신뢰합니다. Chrome과 이를 허용하는 디버그 빌드(`<certificates src="user"/>`가 든 `<debug-overrides>`)는 동작하지만, 대부분의 다른 앱은 동작하지 않습니다. 그런 앱이 필요로 하는 호스트를 [TLS 패스스루](02-capturing.md#tls-패스스루) 목록에 넣으면 앱이 계속 동작합니다.

### 앱이 프록시를 거치자마자 망가짐

아마 인증서를 고정(pinning)하고 있을 것입니다. 그 호스트를 `--tls-passthrough`에 추가하세요([TLS 패스스루](02-capturing.md#tls-패스스루)). 복호화 없이 터널링되며 바이트 수만 표시됩니다.

### 프록시를 거친 `localhost:9090`에 `502`

프록시는 자신의 포트로 가는 요청을 거부합니다([API 접근](#api-접근)). 프록시를 거치지 말고 API에 직접 접속하세요. 이 때문에 `peeling-machine env`는 `localhost`와 `127.0.0.1`을 `NO_PROXY`에 넣으며, `--proxy-loopback`을 쓴다면 `curl --noproxy '*'`를 사용하세요.

### `localhost`의 트래픽이 하나도 보이지 않음

클라이언트는 `NO_PROXY`에 loopback이 있으면 프록시를 건너뛰고, Go는 `localhost`를 절대 프록시로 보내지 않습니다. `record`나 `env`에 `--proxy-loopback`을 쓰거나, 이 머신으로 해석되는 다른 이름을 쓰세요.

### 다른 기기에서 "토큰 필요"

그 기기에 아직 세션 cookie가 없는 것입니다. 컴퓨터에서 `peeling-machine api url --api-addr <your-ip>:9090`을 실행하고 그 링크를 기기에서 한 번 여세요. Peeling Machine을 재시작할 때마다 다시 해야 합니다.

### 브라우저에 "the GUI isn't built"가 표시됨

페이지에 "Peeling Machine is running, but the GUI isn't built"라고 나온다면 바이너리가 GUI 없이 빌드된 것입니다. `cd web && pnpm install && pnpm run build`를 실행한 뒤 Go 바이너리를 다시 빌드하세요([빌드](01-install.md#빌드)).

### 시작할 때 "address already in use"

다른 프로그램이나 다른 Peeling Machine이 포트 `8080` 또는 `9090`을 쓰고 있습니다. 그것을 멈추거나 다른 포트를 고르세요. `--proxy-addr 127.0.0.1:18080 --api-addr 127.0.0.1:19090`, 또는 비어 있는 포트를 쓰려면 포트 `0`(어느 포트인지는 주소 파일이 알려 줍니다, [오래 실행되는 인스턴스](08-headless.md#오래-실행되는-인스턴스)).

### 스트림의 재전송이 일찍 끝나고 잘림으로 표시됨

재전송은 응답을 `--body-cap`까지만 읽으므로, 끝없는 스트림(server-sent events)은 거기서 끝납니다([재전송](05-changing.md#재전송)).

### 요청이 멈춰 있음

중단점 탭을 확인하세요. 중단점 규칙이 요청을 보류하고 있을 수 있습니다. 모든 보류는 `--hold-timeout`(기본 2분)이 지나면 변경 없이 해제됩니다. `delay`나 `bandwidth` 재작성 규칙도 요청을 느리게 할 수 있습니다(**⇄ 규칙**).
