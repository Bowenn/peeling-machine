# 설치와 첫 실행

<!-- i18n-source: docs/guide/en/01-install.md sha256:56b332856a56 -->
> [!NOTE]
> 이 문서는 Claude가 영어 원문을 번역한 것입니다. 내용은 영어 원문을 기준으로 합니다: [docs/guide/en/01-install.md](../en/01-install.md) (버전 `56b332856a56`, 2026-12-21).

이 장에서는 Peeling Machine을 설치하고(릴리스 다운로드 또는 소스에서 빌드) 실행하여 컴퓨터가 신뢰하도록 만듭니다. Peeling Machine이 여는 두 포트, HTTPS를 복호화하는 데 쓰는 루트 인증서(CA), 각 시스템과 브라우저에서 그 CA를 신뢰하는 방법, 그리고 다시 제거하는 방법을 다룹니다. 마지막으로 모든 명령줄 플래그를 정리합니다.

## 릴리스 다운로드

[GitHub Releases](https://github.com/Bowenn/peeling-machine/releases)의 각 릴리스에는 플랫폼마다 압축 파일이 하나씩 있습니다. 그 안의 바이너리가 GUI를 포함한 애플리케이션 전체이므로, 따로 설치할 것이 없습니다.

| 시스템 | 압축 파일 |
| --- | --- |
| macOS, Apple 실리콘 | `peeling-machine_<version>_darwin_arm64.tar.gz` |
| macOS, Intel | `peeling-machine_<version>_darwin_amd64.tar.gz` |
| Linux, x86-64 | `peeling-machine_<version>_linux_amd64.tar.gz` |
| Linux, ARM64 | `peeling-machine_<version>_linux_arm64.tar.gz` |
| Windows, x64 | `peeling-machine_<version>_windows_amd64.zip` |
| Windows, ARM64 | `peeling-machine_<version>_windows_arm64.zip` |

각 압축 파일에는 `peeling-machine` 바이너리(Windows에서는 `peeling-machine.exe`), 짧은 `README.txt`, `LICENSE`, `THIRD_PARTY_NOTICES.txt`(바이너리에 내장된 Go와 JavaScript 코드의 라이선스)가 들어 있습니다. 자신의 압축 파일과 `checksums.txt`를 같은 릴리스에서 다운로드하세요.

### 다운로드 검증

`checksums.txt`에는 모든 압축 파일의 SHA-256 체크섬이 있습니다. 다운로드한 폴더에서:

```bash
# macOS
shasum -a 256 --ignore-missing -c checksums.txt

# Linux
sha256sum --ignore-missing -c checksums.txt
```

자신의 압축 파일이 `OK`로 표시되어야 합니다. Windows에서는 PowerShell에서 체크섬을 출력하고 `checksums.txt`에 있는 해당 압축 파일의 줄과 비교합니다:

```powershell
Get-FileHash .\peeling-machine_0.1.0_windows_amd64.zip -Algorithm SHA256
```

일치하면 다운로드가 완전하고 릴리스가 게시한 바로 그 파일이라는 뜻입니다. 체크섬은 같은 페이지에서 오므로 누가 빌드했는지까지 증명하지는 못합니다. 바이너리에는 아직 서명이 없습니다.

### PATH에 두기

압축 파일 안에는 폴더가 없으므로 폴더를 만들어 그 안에 풉니다. macOS와 Linux에서(자신의 압축 파일 이름으로 바꾸세요):

```bash
mkdir peeling-machine && tar -xzf peeling-machine_0.1.0_darwin_arm64.tar.gz -C peeling-machine
mkdir -p ~/.local/bin && install -m 0755 peeling-machine/peeling-machine ~/.local/bin/
peeling-machine version
```

`~/.local/bin`이 아직 `PATH`에 없다면 셸 프로필(`~/.zshrc`, `~/.bashrc`)에 `export PATH="$HOME/.local/bin:$PATH"`를 추가하거나, 대신 `sudo`로 `/usr/local/bin`에 설치합니다.

Windows에서는 zip의 압축을 풀고(마우스 오른쪽 클릭 → **압축 풀기**), 압축을 푼 폴더에서 PowerShell을 사용합니다:

```powershell
$dir = "$env:LOCALAPPDATA\Programs\peeling-machine"
New-Item -ItemType Directory -Force $dir | Out-Null
Copy-Item .\peeling-machine.exe $dir
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$dir", "User")
```

새 `Path`를 읽도록 새 터미널을 열고 `peeling-machine version`을 실행합니다. 버전, commit, 빌드 날짜가 출력됩니다.

### macOS에서 서명되지 않은 바이너리 허용

릴리스 바이너리는 아직 Apple의 서명이나 공증을 받지 않았습니다. macOS는 브라우저로 다운로드한 파일에 격리(quarantine) 표시를 하고, 확인할 수 없는 격리된 바이너리의 실행을 거부합니다("Apple은 'peeling-machine'에 악성 코드가 없음을 확인할 수 없습니다"). 이 표시를 한 번 제거합니다:

```bash
xattr -d com.apple.quarantine ~/.local/bin/peeling-machine
```

(`No such xattr`가 나오면 표시가 없었다는 뜻입니다. 예를 들어 `curl`로 다운로드한 압축 파일은 격리되지 않습니다.) 또는 한 번 실행하고 대화상자를 닫은 뒤, 시스템 설정 → **개인정보 보호 및 보안**을 열고 `peeling-machine`에 관한 메시지 옆의 **그래도 열기**를 클릭합니다. 다음 실행 때 macOS가 한 번 더 묻습니다. macOS 14 이하에서는 Finder에서 바이너리를 Control-클릭 → **열기** → **열기**로도 같은 일을 할 수 있습니다.

### Windows의 SmartScreen

Windows는 인터넷에서 다운로드한 서명되지 않은 프로그램을 "Windows의 PC 보호"로 막을 수 있습니다. **추가 정보**를 클릭한 다음 **실행**을 클릭합니다. 이 메시지를 피하려면 압축을 풀기 전에 zip의 차단을 해제합니다. 마우스 오른쪽 클릭 → **속성** → **차단 해제** 선택 → **확인**, 또는 PowerShell에서:

```powershell
Unblock-File .\peeling-machine_0.1.0_windows_amd64.zip
```

## 요구 사항

릴리스를 다운로드하는 대신 소스에서 빌드하려면:

- Go 1.26.2 이상(`go.mod`의 버전).
- GUI를 한 번 빌드하려면: Node 20.19+ 또는 22.12+와 [pnpm](https://pnpm.io).

## 빌드

저장소를 클론한 위치에서:

```bash
# Build the React GUI once (produces web/dist, which the Go binary embeds).
cd web && pnpm install && pnpm run build && cd ..

# Build the single self-contained Go binary.
go build ./...
```

GUI는 바이너리에 내장되므로, 빌드 결과는 따로 설치할 것이 없는 파일 하나입니다. GUI를 빌드하지 않아도 바이너리는 동작하지만, 브라우저에는 GUI가 빌드되지 않았다는 페이지가 표시됩니다. GUI를 빌드할 때마다 Go 바이너리를 다시 빌드해야 새 번들이 반영됩니다.

`peeling-machine`을 `PATH`에 두려면(VS Code 확장, MCP 클라이언트, 이 가이드의 명령은 그곳에 있다고 가정합니다):

```bash
go build -o ~/.local/bin/peeling-machine ./cmd/peeling-machine
```

저장소에서는 이 가이드에 `peeling-machine`이라고 적힌 곳마다 `go run ./cmd/peeling-machine`을 사용할 수 있습니다.

## 첫 실행

```bash
peeling-machine
```

두 포트를 열며, 둘 다 loopback(이 컴퓨터 전용)에서 수신합니다.

| 포트 | 역할 |
| --- | --- |
| `127.0.0.1:8080` | **프록시**: 브라우저, 도구, 앱이 이곳을 거치도록 설정합니다. 같은 포트에서 HTTP 프록시와 SOCKS5를 모두 처리합니다 |
| `127.0.0.1:9090` | **API와 GUI**: 브라우저에서 `http://127.0.0.1:9090/`을 엽니다 |

프록시 포트는 GUI를 제공하지 않으며, API 포트는 프록시 역할을 하지 않습니다.

첫 실행 시 `~/.peeling-machine`(또는 `--ca-dir`로 지정한 폴더)을 만들고 다음 파일을 저장합니다.

- `ca.crt`와 `ca.key`: 루트 CA. 한 번 생성되어 계속 유지됩니다.
- `api-token`: 스크립트와 다른 기기가 API에 사용하는 token([API 접근](11-security.md#api-접근) 참고).

GUI를 엽니다.

```bash
open http://127.0.0.1:9090/        # macOS; xdg-open on Linux, start on Windows
```

붙여 넣을 token은 없습니다. 같은 컴퓨터의 브라우저는 페이지를 열 때 세션 cookie를 받습니다.

그다음 CA를 신뢰하고(다음 절) 트래픽을 프록시로 보내세요([트래픽 캡처](02-capturing.md)).

## CA 신뢰

HTTPS 트래픽을 보여 주기 위해 Peeling Machine은 자체 루트 CA인 `Peeling Machine Root CA`로 서명한 인증서로 트래픽을 복호화합니다. 클라이언트는 그 CA를 신뢰할 때만 이 인증서를 받아들입니다. **먼저 [루트 CA](11-security.md#루트-ca)를 읽으세요.** 이 CA를 신뢰하는 기기는 이 프로세스가 어떤 사이트에 대해서든 위조한 인증서를 받아들입니다.

CA 파일을 얻는 방법은 두 가지입니다.

- GUI에서 툴바의 **CA 다운로드**를 누릅니다. 다운로드가 시작되기 전에 두 개의 체크박스로 CA가 무엇을 허용하는지 이해했음을 확인합니다.
- 명령줄에서 `peeling-machine ca export`를 실행하면 `ca.crt`의 경로가 출력됩니다(stderr에 `WARN:` 배너와 함께).

  ```bash
  peeling-machine ca export
  ```

`http://127.0.0.1:9090/api/ca`는 같은 파일을 token 없이 제공하며, 스크립트와 휴대폰용입니다.

어디에도 설치하지 않고 명령 하나에서만 신뢰할 수도 있습니다.

```bash
curl --cacert "$(peeling-machine ca export)" -x http://127.0.0.1:8080 https://example.com/
```

휴대폰과 태블릿은 [휴대폰과 기타 기기](02-capturing.md#휴대폰과-기타-기기)에서 다룹니다.

### macOS

명령줄을 사용하세요. `.crt`를 더블클릭하면 키체인 접근 사이드바에서 선택된 키체인으로 가져오는데, 그것이 **iCloud**나 **로컬 항목**이면 `Error: -25294`("The specified keychain could not be found")로 가져오기가 실패합니다.

```bash
# All users (System keychain, asks for your admin password):
sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain ~/.peeling-machine/ca.crt

# Or only your user (login keychain, macOS shows a password prompt):
security add-trusted-cert -r trustRoot -k ~/Library/Keychains/login.keychain-db ~/.peeling-machine/ca.crt

# Verify: should report success, not CSSMERR_TP_NOT_TRUSTED
security verify-cert -c ~/.peeling-machine/ca.crt
```

GUI가 편하다면: 키체인 접근을 열고 먼저 사이드바에서 **로그인**을 선택합니다. 그다음 파일 → 항목 가져오기를 사용하고, 가져온 인증서를 더블클릭한 뒤 신뢰를 **항상 신뢰**로 설정합니다.

Safari, Chrome, Edge와 대부분의 명령줄 도구는 이 신뢰 저장소를 사용합니다. Firefox는 사용하지 않습니다([Firefox](#firefox) 참고).

### Windows

명령 프롬프트에서:

```bat
rem All users (run as Administrator):
certutil -addstore -f Root %USERPROFILE%\.peeling-machine\ca.crt

rem Or only your user:
certutil -user -addstore Root %USERPROFILE%\.peeling-machine\ca.crt
```

또는 `ca.crt`를 더블클릭 → **인증서 설치** → 저장소를 직접 선택 → **신뢰할 수 있는 루트 인증 기관**. Edge와 Chrome은 이 저장소를 사용하며, Firefox는 사용하지 않습니다.

PowerShell에서 확인하려면 Windows 자체의 `curl.exe`를 `--ssl-no-revoke`와 함께 쓰세요.

```powershell
curl.exe --ssl-no-revoke -x http://127.0.0.1:8080 https://example.com/
```

`curl.exe`는 Windows의 Schannel로 인증서를 검증하는데, Schannel은 프록시의 인증서에 들어 있지 않은 폐기(revocation) 정보도 요구합니다. 그래서 `--ssl-no-revoke` 없이 실행하면 CA를 신뢰하고 있어도 종료 코드 60으로 실패합니다. `curl`이 아니라 `curl.exe`라고 쓰세요. Windows PowerShell 5에서 `curl`은 `Invoke-WebRequest`의 별칭입니다.

### Linux

대부분의 명령줄 도구가 사용하는 시스템 저장소:

```bash
# Debian, Ubuntu
sudo cp ~/.peeling-machine/ca.crt /usr/local/share/ca-certificates/peeling-machine.crt
sudo update-ca-certificates

# RHEL, Fedora
sudo cp ~/.peeling-machine/ca.crt /etc/pki/ca-trust/source/anchors/peeling-machine.crt
sudo update-ca-trust
```

Linux의 Chrome과 Chromium은 자체 저장소(NSS)를 사용합니다. `libnss3-tools` / `nss-tools` 패키지의 `certutil`로 그곳에 가져오거나, Chrome의 설정 → 개인 정보 보호 및 보안 → 보안 → 인증서 관리에서 가져오세요.

```bash
certutil -d sql:$HOME/.pki/nssdb -A -t C,, -n "Peeling Machine Root CA" -i ~/.peeling-machine/ca.crt
```

### Firefox

Firefox는 모든 시스템에서 자체 인증서 저장소를 사용합니다. 설정 → 개인 정보 및 보안 → 인증서 → 인증서 보기 → 인증 기관 → 가져오기를 연 다음 "이 CA가 웹사이트를 식별하도록 신뢰"를 체크하세요. macOS와 Windows에서는 enterprise-roots 설정(`security.enterprise_roots.enabled`)을 켜면 Firefox가 대신 시스템 저장소를 사용할 수 있습니다.

### 자체 신뢰 저장소를 쓰는 프로그램

일부 런타임은 시스템 저장소를 무시하거나 변수가 필요합니다. Node(`NODE_EXTRA_CA_CERTS`), Python(`SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`), Java(자체 신뢰 저장소), macOS / Windows의 Go와 .NET(시스템 저장소만)이 그렇습니다. `peeling-machine env`는 실행 중인 인스턴스에 대해 이 변수들을 모두 출력합니다. [변수](08-headless.md#변수)와 [특정 프로그램에서만 HTTPS가 실패함](11-security.md#특정-프로그램에서만-https가-실패함)을 참고하세요.

## CA 제거

다 쓰고 나면 CA를 설치한 모든 곳에서 제거하세요.

| 플랫폼 | 방법 |
| --- | --- |
| macOS | `security delete-certificate -c "Peeling Machine Root CA"`(시스템 키체인에 설치했다면 앞에 `sudo`), 또는 키체인 접근 → 시스템/로그인 → `Peeling Machine` 인증서 삭제. [Apple 문서](https://support.apple.com/guide/keychain-access/remove-a-certificate-kyca3004/mac) |
| Windows | `certmgr.msc` → 신뢰할 수 있는 루트 인증 기관 → 인증서 → 삭제. [Microsoft 문서](https://learn.microsoft.com/en-us/windows-hardware/drivers/install/trusted-root-certification-authorities-certificate-store) |
| Linux | `/usr/local/share/ca-certificates/`(Debian/Ubuntu) 또는 `/etc/pki/ca-trust/source/anchors/`(RHEL/Fedora)에서 PEM을 지운 다음 `update-ca-certificates` / `update-ca-trust`. [Ubuntu 문서](https://ubuntu.com/server/docs/security-trust-store) |
| iOS | 설정 → 일반 → VPN 및 기기 관리 → 프로파일 제거. 설정 → 일반 → 정보 → 인증서 신뢰 설정에서 전체 신뢰도 끄세요. [Apple 문서](https://support.apple.com/guide/iphone/install-or-remove-configuration-profiles-iph6c493b19/ios) |
| Android | 설정 → 보안 → 암호화 및 사용자 인증 정보 → 사용자 인증 정보 → 삭제. [Google 문서](https://support.google.com/pixelphone/answer/2844832) |
| Firefox | 설정 → 개인 정보 및 보안 → 인증서 → 인증서 보기 → 인증 기관 → `Peeling Machine` 선택 → 삭제 또는 신뢰 안 함 |

새 CA로 다시 시작하려면 Peeling Machine을 멈추고, CA 폴더에서 `ca.crt`와 `ca.key`를 지운 다음, 다시 시작하고 새 `ca.crt`를 설치하세요.

## 플래그와 하위 명령

`peeling-machine --help`는 `run`의 플래그를, `peeling-machine record --help`, `env --help`, `ca export --help`, `api token --help`, `mcp --help`는 다른 명령의 플래그를 보여 줍니다.

| 플래그 | 기본값 | 용도 |
| --- | --- | --- |
| `--proxy-addr` | `127.0.0.1:8080` | 프록시 수신 주소. 같은 포트에서 HTTP 프록시와 SOCKS5(포트 `0`: 빈 포트). loopback 이외의 주소는 옵트인이며 `WARN:`을 출력합니다 |
| `--api-addr` | `127.0.0.1:9090` | API, 라이브 스트림, GUI의 수신 주소. 같은 옵트인 규칙이 적용됩니다 |
| `--ca-dir` | `~/.peeling-machine` | 루트 CA와 API token(`api-token`)이 있는 곳 |
| `--buffer-size` | `1000` | `--store=ring`일 때 캡처 링의 크기 |
| `--store` | `ring` | 캡처를 보관하는 곳: `ring`(메모리, 종료 시 사라짐) 또는 `sqlite`(재시작해도 유지). [저장소](07-storage.md#sqlite에-기록-보관하기) 참고 |
| `--store-path` | `<ca-dir>/captures.db` | `--store=sqlite`용 SQLite 데이터베이스. 복호화된 트래픽이 들어 있습니다 |
| `--store-max-rows` | `100000` | `--store=sqlite`: 최대 이만큼의 요청을 유지하고 가장 오래된 것부터 삭제(`0`: 제한 없음) |
| `--store-max-age` | `168h` | `--store=sqlite`: 이보다 오래된 요청을 삭제(`0`: 영구 보관) |
| `--body-cap` | `1048576` | 캡처할 본문 하나당 바이트 상한. 스트림 메시지의 바이트 상한이기도 합니다 |
| `--message-cap` | `10000` | WebSocket / TCP / UDP 요청 하나당 보관하는 메시지 수(나머지는 개수만 셉니다) |
| `--tls-passthrough` | *(없음)* | TLS를 복호화 없이 터널링할 호스트 glob의 쉼표 구분 목록(인증서를 고정하는 앱용). 예: `*.apple.com,pinned.example.com` |
| `--tls-passthrough-file` | *(없음)* | 그런 glob을 한 줄에 하나씩 적은 파일(`#` 주석). 변경되면 다시 불러오며, `--tls-passthrough`에 더해집니다 |
| `--upstream-http` | *(없음)* | HTTP 업스트림 프록시를 거침(예: `http://user:pass@host:8080`) |
| `--upstream-socks5` | *(없음)* | SOCKS5 프록시를 거침(예: `host:1080` 또는 `socks5://user:pass@host:1080`) |
| `--proxies-config` | *(없음)* | 호스트별 업스트림 분배를 위한 JSON 규칙 파일([`docs/proxies.md`](../../proxies.md)). 위의 두 플래그보다 우선합니다 |
| `--hold-timeout` | `2m` | 중단점 보류가 변경 없이 해제되기까지 기다리는 시간(규칙마다 따로 지정 가능) |
| `--keepalive-timeout` | `5m` | HTTP 연결(일반 연결, 또는 가로챈 / 일반 HTTP 터널)을 새 요청 없이 이만큼 지나면 닫습니다(`0`: 닫지 않음). [유휴 연결과 제한](02-capturing.md#유휴-연결과-제한) 참고 |
| `--stream-idle-timeout` | `1h` | 원시 TCP, TLS 패스스루, WebSocket / 업그레이드된 연결을 양방향 모두 바이트 없이 이만큼 지나면 닫습니다(`0`: 닫지 않음) |
| `--max-udp-associations` | `32` | 동시에 열 수 있는 SOCKS5 UDP 연결(association) 수. 넘는 것은 거부됩니다(`0`: 제한 없음) |
| `--rewrites` | *(없음)* | JSON 재작성 규칙 파일([`docs/rewrites.md`](../../rewrites.md)): 핫 리로드되며, GUI와 API에서의 편집이 저장되고, 첫 저장 시 생성됩니다. 없으면 규칙은 메모리에만 있습니다 |
| `--protocols` | *(없음)* | 원시 TCP 스트림용 JSON 프로토콜 디코더 파일([`docs/protocols.md`](../../protocols.md)): 핫 리로드되며, `PUT /api/protocols`가 저장하고, 첫 저장 시 생성됩니다. 없으면 디코더는 메모리에만 있습니다 |
| `--har` | *(없음)* | 종료 시(`SIGTERM` / `SIGINT`. Windows에서는 `Ctrl+C` 또는 콘솔 닫기) 캡처한 HTTP와 WebSocket 요청을 이 HAR 파일에 기록. `0600`(Windows에서는 폴더의 권한을 상속). [CI와 헤드리스 사용](08-headless.md) 참고 |
| `--addr-file` | *(없음)* | 수신을 시작하면 바인딩된 주소와 CA 경로를 JSON으로 기록(`-`: stdout에 한 줄). 종료 시 삭제됩니다. 포트 `0`과 함께 쓰면 유용합니다 |
| `--ephemeral-ca` | 꺼짐 | `--ca-dir` 대신 임시 디렉터리에 새 CA와 API token을 만들고 종료 시 삭제(강제 종료된 경우에는 다음 인스턴스가 시작할 때 삭제) |
| `--summary` | 꺼짐 | 종료 시 상태별 개수를 stderr에 출력 |
| `--exit-on-stdin-close` | 꺼짐 | `run` 전용: 표준 입력이 끝에 도달하면 `SIGTERM`을 받았을 때처럼 깔끔하게 종료합니다. 인스턴스를 시작한 프로그램이 Windows에서 파이프를 닫아 인스턴스를 멈출 수 있습니다([Windows에서 중지하기](08-headless.md#windows에서-중지하기)) |

| 명령 | 용도 |
| --- | --- |
| `peeling-machine [run] [flags]` | 프록시와 API를 실행(`run`은 생략 가능) |
| `peeling-machine record [flags] -- command [args…]` | 빈 포트에서 프록시를 거쳐 명령을 실행하고, 명령이 끝나면 HAR을 기록. 명령의 종료 코드로 종료합니다([명령 기록하기](08-headless.md#명령-기록하기)) |
| `peeling-machine env [--shell sh\|fish\|powershell\|dotenv\|json]` | 실행 중인 인스턴스의 프록시와 CA 변수를 출력(`eval "$(peeling-machine env)"`) |
| `peeling-machine ca export` | 루트 CA 경로를 출력하고 stderr에 `WARN:` 배너를 표시 |
| `peeling-machine api token` | API token을 출력하며, 필요하면 생성(curl, 스크립트, MCP 서버용) |
| `peeling-machine api url` | 다른 기기의 브라우저를 위해 token이 포함된 GUI 링크를 출력 |
| `peeling-machine version` | 버전, commit, 빌드 날짜를 출력(`--version`도 가능) |
| `peeling-machine mcp` | 실행 중인 인스턴스를 대상으로 하는 AI 에이전트용 stdio MCP 서버. `--mcp-allow-write`가 없으면 읽기 전용입니다([AI 에이전트](10-mcp.md)) |

`ca`와 `api`는 `--ca-dir`를 받고, `api url`은 `--api-addr`도 받습니다.
