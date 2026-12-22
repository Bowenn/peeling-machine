# 트래픽 캡처

<!-- i18n-source: docs/guide/en/02-capturing.md sha256:014b79fde244 -->
> [!NOTE]
> 이 문서는 Claude가 영어 원문을 번역한 것입니다. 내용은 영어 원문을 기준으로 합니다: [docs/guide/en/02-capturing.md](../en/02-capturing.md) (버전 `014b79fde244`, 2026-12-21).

Peeling Machine은 프록시 포트 `127.0.0.1:8080`을 거쳐 보낸 것을 봅니다. 이 장에서는 명령줄 도구, 브라우저, 앱, 휴대폰이 이 포트를 거치도록 설정하는 방법, HTTP 외에 어떤 종류의 트래픽을 기록하는지, 인증서를 고정하는 앱을 건드리지 않는 방법, 그리고 다른 프록시 뒤에 연결하는 방법을 설명합니다.

HTTPS 트래픽을 보려면 먼저 CA를 신뢰해야 합니다. [CA 신뢰](01-install.md#ca-신뢰)를 참고하세요.

## 명령줄 도구

```bash
# Plain HTTP
curl -x http://127.0.0.1:8080 http://example.com/

# HTTPS (after trusting the CA, or pass --cacert)
curl --cacert "$(peeling-machine ca export)" \
     -x http://127.0.0.1:8080 https://example.com/
```

대부분의 도구는 환경 변수에서 프록시를 읽습니다. `peeling-machine env`는 실행 중인 인스턴스에 대해 이 변수들을 CA 변수(`NODE_EXTRA_CA_CERTS`, `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, …)와 함께 출력하므로, 도구가 CA도 신뢰하게 됩니다.

```bash
eval "$(peeling-machine env)"          # this shell now goes through the proxy
curl https://example.com/
eval "$(peeling-machine env --unset)"  # and back
```

`--shell fish`, `powershell`, `dotenv`, `json`은 다른 문법으로 출력합니다. 새 인스턴스를 통해 명령 하나를 실행하고 그 동작을 HAR 파일로 남기려면 `peeling-machine record`를 사용하세요. [CI와 헤드리스 사용](08-headless.md)을 참고하세요.

## 브라우저

브라우저(또는 시스템)의 HTTP와 HTTPS 프록시를 `127.0.0.1`, 포트 `8080`으로 설정하고 CA를 신뢰하세요([CA 신뢰](01-install.md#ca-신뢰)). Firefox는 자체 프록시 설정(설정 → 네트워크 설정)과 자체 인증서 저장소를 가지고 있습니다. Chrome과 Edge는 시스템의 프록시 설정을 사용하거나, 명령줄에서 `--proxy-server=127.0.0.1:8080`을 받습니다.

이제 브라우저의 요청이 발생하는 즉시 GUI에 표시됩니다([요청 읽기](03-reading.md)).

## SOCKS5

같은 포트는 SOCKS5 프록시이기도 합니다. 첫 바이트가 `0x05`(SOCKS 버전)인 연결은 SOCKS5이고, 그 밖의 연결은 HTTP입니다. 따라서 SOCKS만 아는 앱과 도구도 같은 `127.0.0.1:8080`을 같은 loopback 기본값으로 사용합니다.

```bash
curl --cacert ~/.peeling-machine/ca.crt --socks5-hostname 127.0.0.1:8080 https://example.com/
```

다른 예: `ssh -o ProxyCommand='nc -X 5 -x 127.0.0.1:8080 %h %p'`, `ALL_PROXY=socks5h://127.0.0.1:8080`, 그리고 많은 모바일 앱의 SOCKS 설정. HTTP 쪽과 마찬가지로 "인증 없음"만 제공합니다.

## 기록되는 항목

포트를 지나가는 모든 요청, 응답, 스트림, 데이터그램은 GUI에서 하나의 **요청**이 됩니다. 종류는 네 가지입니다.

- **http**: HTTP 요청과 그 응답(헤더와 본문 포함). 평문 HTTP, HTTPS(CA로 복호화), 터널 안의 평문 HTTP.
- **ws**: WebSocket(`ws://`, `wss://`, 아래의 어떤 경로로든): 핸드셰이크와 모든 프레임. 조각은 재조립되고, 마스크가 해제되며, `permessage-deflate`가 켜져 있으면 압축이 풀립니다. 요청은 소켓이 닫힐 때까지 실시간 상태로 유지됩니다.
- **tcp**: 원시 TCP 스트림. SOCKS5 `CONNECT`나 HTTP `CONNECT` 터널은 클라이언트가 처음 보내는 내용에 따라 라우팅됩니다. TLS ClientHello는 HTTPS로 복호화되고, 평문 HTTP 요청은 HTTP 경로(재작성 규칙과 중단점 포함)를 거치며, 그 밖의 것이나 0.5초 안에 아무것도 오지 않는 경우(SMTP나 MySQL처럼 서버가 먼저 말하는 프로토콜)는 tcp 요청이 됩니다. 이 경우 그대로 전달되며, 읽을 때마다 메시지 하나로 기록됩니다.
- **udp**: SOCKS5 `UDP ASSOCIATE`가 데이터그램을 중계합니다. 목적지마다 하나의 udp 요청이 되며, 그 메시지는 양방향의 데이터그램입니다. 1분 동안 트래픽이 없거나 클라이언트가 연결(association)을 끊으면 끝납니다. UDP는 업스트림 프록시를 거치지 않고 직접 연결로만 나가며, 동시에 열 수 있는 연결(association)은 최대 `--max-udp-associations`개입니다([유휴 연결과 제한](#유휴-연결과-제한)).

```bash
# A raw TCP stream (here an echo server) and a server-first protocol through SOCKS5
printf 'hello\n' | nc -X 5 -x 127.0.0.1:8080 echo.example 7
nc -X 5 -x 127.0.0.1:8080 smtp.example 25
```

전달되는 내용은 절대 잘리거나 바뀌지 않습니다. 캡처된 사본만 제한됩니다. 본문은 `--body-cap` 바이트(기본 1 MiB, 더 길면 `truncated`로 표시), 스트림은 `--message-cap`개의 메시지와 `--body-cap` 바이트까지이며, 개수는 항상 전체를 셉니다. server-sent events, 롱 폴링, 대용량 다운로드는 상한과 관계없이 도착하는 대로 클라이언트에 전달됩니다.

GUI에서 스트림을 읽는 방법은 [스트림](03-reading.md#스트림)에서 다룹니다.

## 유휴 연결과 제한

아무도 쓰지 않는 연결은 닫히므로, 기기가 잊어버린 연결이 영원히 열려 있지 않습니다. 프록시를 [네트워크에 열어 둔](#휴대폰과-기타-기기) 뒤에 특히 중요합니다.

- `--keepalive-timeout`(기본 5분): 다음 요청을 기다리는 HTTP 연결입니다. keep-alive로 유지되는 일반 프록시 연결이든, HTTPS나 일반 HTTP를 실어 나르는 터널이든 같습니다. 진행 중인 요청은 아무리 오래 걸려도 유휴 상태가 아닙니다. 롱 폴링, server-sent events, 느린 다운로드는 영향을 받지 않습니다. 클라이언트는 알아서 다시 연결합니다.
- `--stream-idle-timeout`(기본 1시간): 원시 TCP 스트림, TLS 패스스루 터널, WebSocket이나 그 밖의 업그레이드된 연결이 양방향 모두 바이트 없이 이만큼 지나면 닫힙니다. 어느 방향이든 트래픽이 있으면 열린 채로 남으므로, 아직 흐르는 스트림은 절대 끊기지 않습니다. 해당 요청은 `closed: idle timeout: no bytes either way for 1h0m0s` 오류로 끝납니다.
- `--max-udp-associations`(기본 32): 동시에 열린 SOCKS5 `UDP ASSOCIATE` 수로, 모든 클라이언트를 합쳐 셉니다. 이를 넘는 요청은 하나가 끝날 때까지 SOCKS5 실패 응답으로 거부됩니다.

`0`으로 각각을 끌 수 있습니다.

```bash
# Quiet WebSockets that must survive a lunch break; keep-alive connections never closed
peeling-machine --stream-idle-timeout 3h --keepalive-timeout 0
```

## TLS 패스스루

일부 앱은 인증서를 고정하여 프록시의 인증서를 거부합니다. 그런 앱의 호스트를 패스스루 목록에 넣으면 복호화 없이 터널링됩니다.

```bash
peeling-machine --tls-passthrough '*.apple.com,pinned.example.com'

# or a file, one glob per line ('#' comments), reloaded when it changes; adds to --tls-passthrough
peeling-machine --tls-passthrough-file ~/.peeling-machine/passthrough.txt
```

glob은 터널의 호스트와 TLS SNI에 대해 비교됩니다. 이런 연결은 SNI와 바이트 수만 있는 tcp 요청으로 표시됩니다.

## 휴대폰과 기타 기기

두 포트 모두 loopback에서만 수신하므로, 기본적으로 다른 기기는 접속할 수 없습니다. 휴대폰의 트래픽을 캡처하려면 포트를 LAN에 명시적으로 바인딩하세요.

```bash
peeling-machine --proxy-addr 0.0.0.0:8080 --api-addr 0.0.0.0:9090
```

시작할 때 포트마다 `WARN:`을, 연결 페이지의 주소를, 그리고 터미널에서는 LAN 주소마다 `http://192.168.1.5:9090/?token=…` 같은 GUI 링크를 하나씩 출력합니다(stderr가 터미널이 아니면 로그에 token이 남을 수 있으므로 대신 `peeling-machine api url`을 안내합니다).

이렇게 하기 전에 [공유 네트워크에서](11-security.md#공유-네트워크에서)를 읽으세요. 이때 프록시 포트는 네트워크의 모든 사람에게 개방형 프록시가 됩니다.

### 연결 페이지

GUI 툴바의 **휴대폰 연결**을 클릭하거나, 이 컴퓨터에서 `http://127.0.0.1:9090/pair`를 엽니다. GUI 번들 없이도 동작하며, GUI와 같은 접근 권한(이 컴퓨터에서는 자유롭게, 다른 기기에서는 token)이 필요하고, 아무 설정도 변경하지 않습니다. 포트가 아직 loopback에 있는 동안에는 대신 위의 명령을 보여 줍니다. 그렇지 않으면 다음을 보여 줍니다.

- 휴대폰 카메라용 QR 코드. 휴대폰에서 `http://<your-ip>:9090/setup`을 엽니다. 네트워크 인터페이스가 여러 개라면 휴대폰과 같은 네트워크의 주소를 고르세요.
- 휴대폰의 Wi-Fi 설정에 입력할 프록시 서버와 포트.
- 휴대폰에서, 그리고 `openssl x509 -noout -fingerprint -sha256 -in ~/.peeling-machine/ca.crt`의 결과와 비교할 CA의 SHA-256 지문.
- iOS, Android, 데스크톱 브라우저용 단계와 LAN 옵트인이 무엇을 노출하는지.

`/setup`은 휴대폰용 페이지입니다. CA 다운로드, 그 지문, iOS와 Android 단계, 입력할 프록시를 보여 줍니다. 휴대폰에는 아직 token이 없으므로 token이 필요 없으며, `/api/ca`와 열린 프록시 포트가 이미 드러내는 것 외에는 아무것도 보여 주지 않습니다(token도, 트래픽도, 주소 목록도 없음). 휴대폰의 프록시를 설정하기 전이나 후 어느 때나 동작합니다.

### 수동으로

휴대폰에서:

1. `http://<your-ip>:9090/api/ca`에서 CA를 다운로드하여(token 불필요) 설치합니다. 먼저 [루트 CA](11-security.md#루트-ca)를 읽으세요.
   - **iOS:** Safari에서 열고 다운로드를 허용한 다음, 설정 → 일반 → VPN 및 기기 관리 → 프로파일 설치, 그다음 설정 → 일반 → 정보 → 인증서 신뢰 설정 → 전체 신뢰를 켭니다. 마지막 단계를 건너뛰면 HTTPS는 여전히 실패합니다.
   - **Android:** 설정 → 보안 및 개인 정보 보호 → 기타 보안 설정 → 암호화 및 사용자 인증 정보 → 인증서 설치 → CA 인증서 → 다운로드한 `peeling-machine-ca.crt` 선택(메뉴는 제조사마다 다르므로 설정에서 "CA 인증서"를 검색하세요). Android 7부터 앱은 네트워크 보안 구성에서 허용하는 경우에만 사용자가 설치한 CA를 신뢰합니다. Chrome과 이를 허용한 디버그 빌드(`<certificates src="user"/>`가 있는 `<debug-overrides>`)는 동작하지만, 대부분의 다른 앱은 동작하지 않으며 일부는 인증서를 고정합니다. 계속 동작해야 하는 호스트에는 [TLS 패스스루](#tls-패스스루)를 사용하세요. Android용 Firefox는 자체 저장소를 사용합니다.
2. Wi-Fi HTTP 프록시를 컴퓨터의 LAN 주소, 포트 `8080`, 인증 없음으로 설정합니다.
3. 휴대폰에서 GUI를 사용하려면 `peeling-machine api url --api-addr <your-ip>:9090`을 실행하고 출력된 링크를 휴대폰에서 한 번 엽니다. 이 링크는 token을 세션 cookie로 교환하고 URL에서 token을 지웁니다. Peeling Machine을 재시작한 뒤에는 링크를 다시 여세요. 이 링크 없이는 휴대폰에 "토큰 필요" 페이지가 표시됩니다. 연결 페이지는 의도적으로 token을 보여 주지 않습니다.

`/api/ca`는 `application/x-x509-ca-cert`(`peeling-machine-ca.crt`라는 이름의 PEM 파일)로 제공됩니다. iOS가 프로파일로 설치하도록 제안하고 Android의 인증서 설치 프로그램이 받아들이는 형식입니다.

작업이 끝나면 프로세스를 멈추거나 기본 주소로 다시 시작하고, 휴대폰에서 CA를 제거하세요([CA 제거](01-install.md#ca-제거)).

## 다른 프록시 경유

기본적으로 Peeling Machine은 서버에 직접 연결합니다. 업스트림 트래픽을 다른 프록시(회사 HTTP 프록시, SOCKS5 터널)로 보내려면 다음 중 정확히 하나를 지정하세요.

```bash
# HTTP (or HTTPS) upstream proxy. Basic auth in the URL becomes Proxy-Authorization.
peeling-machine --upstream-http=http://user:pass@corp-proxy.local:8080

# SOCKS5 upstream. Accepts bare host:port or a full socks5:// URL.
peeling-machine --upstream-socks5=socks5://user:pass@127.0.0.1:1080
```

둘 다 지정하면 `--upstream-http`가 우선하고 경고가 로그에 남습니다. 선택된 업스트림은 시작할 때 자격 증명을 가린 채로 로그에 기록됩니다.

### 호스트별 규칙

더 세밀하게 제어하려면 `--proxies-config`로 호스트 glob을 업스트림에 대응시키는 JSON 파일을 지정하세요.

```json
{
  "rules": [
    { "match": { "host": "*.corp.internal" }, "via": "http://corp-proxy:8080" },
    { "match": { "host": "api.example.com" }, "via": "direct" },
    { "match": { "host": "*" },                "via": "socks5://127.0.0.1:1080" }
  ]
}
```

규칙은 위에서 아래로 평가되며 처음 일치하는 규칙이 적용됩니다. 파일을 편집하면 재시작 없이 몇 초 안에 반영됩니다. 잘못된 편집이 있으면 이전 규칙이 계속 사용됩니다. 이 파일은 `--upstream-http`와 `--upstream-socks5`보다 우선합니다. 전체 스키마: [`docs/proxies.md`](../../proxies.md).

SOCKS5를 거치든 아니든 모든 목적지, 그리고 재전송도 같은 업스트림 체인을 거칩니다. 클라이언트는 프록시를 통해 Peeling Machine 자신의 포트에 접속할 수 없고, 다른 컴퓨터의 클라이언트는 이 컴퓨터의 loopback에 접속할 수 없습니다([API 접근](11-security.md#api-접근)).
