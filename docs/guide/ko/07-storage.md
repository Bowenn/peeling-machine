# 저장소, HAR, cURL

<!-- i18n-source: docs/guide/en/07-storage.md sha256:79ce11d2b0e7 -->
> [!NOTE]
> 이 문서는 Claude가 영어 원문을 번역한 것입니다. 내용은 영어 원문을 기준으로 합니다: [docs/guide/en/07-storage.md](../en/07-storage.md) (버전 `79ce11d2b0e7`, 2026-12-21).

캡처가 어디에 보관되는지(메모리, 또는 재시작해도 남는 SQLite 파일), HAR 파일로 내보내고 다시 가져오는 방법, 그리고 요청을 `curl` 명령으로 복사하는 방법을 설명합니다.

## 메모리(기본값)

기본적으로 캡처는 가장 최근의 요청 `--buffer-size`개(1000)를 담는 링 버퍼에 보관되며, 프로세스가 종료되면 사라집니다. 툴바의 **지우기**를 누르면 비워집니다.

## SQLite에 기록 보관하기

`--store=sqlite`를 쓰면 캡처가 SQLite 데이터베이스(`~/.peeling-machine/captures.db`, 또는 `--store-path`)에 기록되어 재시작한 뒤에도 남아 있습니다.

```bash
peeling-machine --store=sqlite                                   # keep a week, at most 100 000 exchanges
peeling-machine --store=sqlite --store-max-age 24h --store-max-rows 0
```

- **보존 정책**은 배치를 기록할 때마다, 그리고 1분에 한 번 실행됩니다. `--store-max-rows`는 가장 최근의 N개를 남기고(기본값 100 000, `0`: 제한 없음), `--store-max-age`는 그보다 오래전에 시작된 요청을 지웁니다(기본값 `168h`, 1주; `0`: 영구 보관).
- **지우기**(`DELETE /api/exchanges`)는 데이터베이스의 내용까지 모두 삭제합니다.
- **트래픽은 디스크 때문에 느려지지 않습니다.** 요청은 진행 중인 동안 메모리에 머물고(그래서 진행 중인 요청과 보류된 요청이 평소처럼 보입니다) 끝나면 배치로 기록됩니다. 디스크가 따라가지 못하면 끝난 요청이 최대 10 000개(256 MiB)까지 메모리에 대기하며, 그 이상이 되면 가장 오래 대기한 것부터 경고와 함께 버려집니다. 프로세스가 멈출 때 아직 진행 중인 요청은 저장되지 않습니다.
- 여전히 바이너리 하나입니다. SQLite 엔진이 순수 Go로 되어 있어 C 컴파일러가 필요 없습니다.
- GUI, API, MCP 도구, VS Code 확장은 어느 저장소에서든 똑같이 동작합니다. 검색은 서버에서 실행되므로 GUI의 **이전 항목 불러오기** 행([이전 요청](04-finding.md#이전-요청))과 에이전트가 전체 기록에 접근할 수 있습니다.
- 메모리 링 버퍼에서 SQLite로의 마이그레이션은 없습니다.

**데이터베이스는 복호화된 트래픽입니다.** 암호화되어 있지 않으며 cookie와 `Authorization` 헤더도 포함됩니다. [트래픽을 담은 파일](11-security.md#트래픽을-담은-파일)을 참고하세요.

## HAR

HAR([1.2](http://www.softwareishard.com/blog/har-12-spec/))는 브라우저 개발자 도구가 읽고 쓰는 파일 형식입니다.

- 툴바의 **⤓ HAR**은 현재 필터와 일치하는 요청을 다운로드합니다. 서버가 쿼리 문법을 포함한 필터 전체를 적용하므로, 파일에는 목록에 보이는 것(그리고 목록이 아직 불러오지 않은 이전 일치 항목)이 담깁니다. SQLite의 큰 기록은 한꺼번에 불러오지 않고 스트리밍됩니다.
- **⤒ 가져오기**는 HAR 파일의 항목을 새 요청으로 추가하며, `imported`로 표시하고 새 id를 부여합니다. 추가된 요청은 실시간으로 나타나고, `--store=sqlite`를 쓰면 캡처처럼 저장됩니다(보존 정책은 원래 날짜를 기준으로 적용됩니다). 제한: 256 MiB, 항목 100 000개. HTTP가 아닌 항목(`data:`, 프레임이 없는 `ws:` 항목)은 건너뛰고 보고합니다.
- WebSocket은 Chrome 개발자 도구와 같은 방식으로 기록되고(다시 읽힙니다), 프레임이 `_webSocketMessages`에 담긴 `wss://` 항목입니다. 원시 TCP와 UDP 요청은 설명할 HTTP가 없으므로 파일에서 빠지며, 다운로드의 `X-Skipped-Count` 헤더와 파일의 주석이 몇 개인지 알려 줍니다.
- 파일 안의 본문은 디코딩되어 있고(gzip 등은 풀려 있음), 바이너리 본문은 base64이며, 잘린 캡처는 표시됩니다(`_truncated`와 주석).

스크립트에서는:

```bash
TOKEN=$(peeling-machine api token)
curl -H "Authorization: Bearer $TOKEN" -o errors.har 'http://127.0.0.1:9090/api/export.har?status_min=500'
curl -H "Authorization: Bearer $TOKEN" --data-binary @errors.har http://127.0.0.1:9090/api/import.har
```

내보내기는 검색과 같은 필터 파라미터를 받습니다. 자세한 내용은 [`docs/api.md`](../../api.md#har)에 있습니다. 실행이 끝날 때 GUI 없이 HAR 파일을 얻으려면 `--har`를 쓰세요([CI와 헤드리스 사용](08-headless.md)).

## cURL로 복사

상세 패널의 **cURL로 복사**는 요청을 bash / zsh 명령으로 복사합니다. 메서드, URL, 헤더(hop-by-hop 헤더, `Content-Length`, `Host`는 제외), 본문이 들어가며, 따옴표와 줄바꿈이 보존되도록 인용 처리됩니다.

- 바이너리 본문은 `printf`로 파이프됩니다.
- 64 KiB를 넘는 본문은 대신 `body.bin`에서 읽으며, 잘린 본문일 때와 마찬가지로 버튼의 툴팁이 그 사실을 알려 줍니다.

다시 프록시를 거쳐 보내려면 다음을 덧붙입니다.

```bash
-x http://127.0.0.1:8080 --cacert "$(peeling-machine ca export)"
```
