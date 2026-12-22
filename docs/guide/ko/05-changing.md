# 트래픽 변경

<!-- i18n-source: docs/guide/en/05-changing.md sha256:28a094b350fd -->
> [!NOTE]
> 이 문서는 Claude가 영어 원문을 번역한 것입니다. 내용은 영어 원문을 기준으로 합니다: [docs/guide/en/05-changing.md](../en/05-changing.md) (버전 `28a094b350fd`, 2026-12-21).

Peeling Machine은 지켜보는 것 이상을 할 수 있습니다. 캡처한 요청을 (그대로 또는 편집하여) 다시 보내고, 트래픽을 중단점에서 보류했다가 원하는 순서대로 해제하고, 재작성 규칙으로 일치하는 트래픽을 지나가는 도중에 바꿀 수 있으며, 속도를 늦추는 것도 가능합니다.

세 가지 모두 GUI에서, API를 통한 스크립트에서([API token](11-security.md#api-접근) 사용), 그리고 MCP 쓰기 도구를 쓰는 AI 에이전트에서([AI 에이전트](10-mcp.md)) 사용할 수 있습니다.

## 재전송

GUI에서 요청을 선택한 다음:

- **↻ 재전송**은 캡처한 요청을 변경 없이 다시 보냅니다.
- **편집 후 재전송**은 메서드, URL, 헤더(켜기/끄기, 편집, 추가, 삭제), 본문을 고칠 수 있는 편집기를 연 다음, 수정한 버전을 보냅니다. ⌘/Ctrl + Enter로 보냅니다.

어느 쪽이든 결과는 목록에서 **↻**로 표시되는 새 요청이며, 그 상세 패널은 원본으로 연결됩니다("#N의 재전송"). 재전송은 현재의 업스트림 설정(직접, `--upstream-*` 또는 `--proxies-config`)과 실시간 트래픽과 같은 캡처 상한을 사용하며, 실시간 트래픽처럼 재작성 규칙과 중단점을 거칩니다.

알아 둘 점:

- 원래 요청 본문이 `--body-cap`보다 컸다면 앞부분만 저장되어 있습니다. 재전송은 잘린 본문을 보내기 전에 확인을 요청하고, 편집 후 재전송은 경고한 뒤 편집기에 있는 내용을 보냅니다.
- 응답은 `--body-cap`까지만 읽으므로, 끝없는 스트림(server-sent events)을 재전송하면 상한에 도달했을 때 끝나고 잘림으로 표시됩니다.
- WebSocket 업그레이드는 터널로 재전송되지 않으며(핸드셰이크가 일반 GET으로 나감), TCP와 UDP 요청은 아예 재전송할 수 없고, 바이너리 요청 본문은 다시 보낼 수는 있지만 편집할 수는 없습니다.

스크립트에서:

```bash
AUTH="Authorization: Bearer $(peeling-machine api token)"

# Re-send exchange 42 unchanged
curl -X POST -H "$AUTH" http://localhost:9090/api/exchanges/42/replay

# Send an edited request (body is base64) and link it to exchange 42
curl -X POST -H "$AUTH" -H 'Content-Type: application/json' http://localhost:9090/api/replay -d '{
  "method": "PUT",
  "url": "https://api.example.com/items/1",
  "headers": [["Content-Type", "application/json"]],
  "body": "'"$(printf '{"n":2}' | base64)"'",
  "replay_of": 42
}'
```

둘 다 `replay_of`가 설정된 새 요청을 JSON으로 반환합니다. 자세한 내용은 [`docs/api.md`](../../api.md#post-apiexchangesidreplay)에 있습니다.

재전송을 원본과 비교하려면 **#n와(과) 비교**를 사용하세요([비교](06-toolbox.md#비교)).

## 중단점

툴바의 **⏸ 중단점**을 클릭합니다. 서랍의 중단점 탭에는 규칙과 보류된 요청의 대기열이 있습니다. 규칙을 추가하세요. 단계 하나와 선택적인 메서드, 호스트 glob(`*.example.com`), 경로 glob(`/api/*`, 여기서 `*`는 `/`도 넘어감)으로 이루어집니다.

- **요청** 단계는 요청이 캡처된 뒤, 업스트림으로 무엇이든 보내기 전에 보류합니다.
- **응답** 단계는 업스트림 응답 헤더가 도착했을 때, 클라이언트에 무엇이든 전달되기 전에 보류합니다. 그동안 본문은 버퍼로 계속 다운로드되므로(`--body-cap`까지) 내용을 살펴볼 수 있습니다.

일치하는 요청은 **보류** 대기열에서 멈추며(목록에는 ⏸ 배지가 붙음), 첫 요청이 도착하면 서랍이 저절로 열립니다. 각 요청에 대해 다음을 할 수 있습니다.

- **해제**: 변경 없이 해제합니다.
- **편집…** 후 해제: 요청은 메서드, URL, 헤더, 본문을, 응답은 상태, 헤더, 본문을 편집합니다. 바꾼 것만 보냅니다. 헤더만 편집해서 해제한 응답은 실제 본문을 계속 스트리밍하고, 본문을 편집하면 그 본문으로 대체됩니다(입력한 그대로, 새 `Content-Length`와 함께).
- **중단**: 네트워크가 실패한 것처럼 응답 없이 클라이언트 연결을 끊고, 요청은 오류와 함께 기록됩니다.

### 순서대로 해제

경쟁 상태를 재현하려면 요청 여러 개가 쌓이게 두고, 원하는 순서로 드래그하고(또는 ↑ / ↓ 사용), 계속 보류할 요청은 체크를 해제한 뒤 **이 순서로 해제**를 누르세요. 각 요청은 앞의 요청이 전송된 뒤에야, 즉 그 요청이 업스트림에 쓰이거나 그 응답이 클라이언트에 쓰인 뒤에야 풀려납니다. 동시에 보낸 두 요청 A와 B를 B부터 해제하면 서버에는 B, A 순서로 도착합니다.

알아 둘 점:

- **하나의 연결은 직렬입니다.** HTTP/1.1은 연결 하나에서 한 번에 요청 하나만 보내므로, 서로 다른 연결의 요청(별도의 `curl` 실행, 브라우저의 병렬 연결)은 순서를 바꿀 수 있지만, 같은 keep-alive 연결에 대기 중인 두 요청은 바꿀 수 없습니다.
- **모든 보류에는 시간 제한이 있으며**(`--hold-timeout`, 기본 2분, 또는 규칙 자체의 시간 제한), 시간이 지나면 변경 없이 해제되므로 잊어버린 중단점 때문에 앱이 멈추는 일은 없습니다.
- **클라이언트가 떠나면 보류가 끝납니다.** 보류 중에 클라이언트가 연결을 닫으면, 일반 연결이든 HTTPS, `CONNECT`, SOCKS5 터널 안이든 보류는 `client_gone`으로 끝나고, 보류된 요청은 절대 업스트림으로 보내지지 않으며, 해당 요청에는 `client went away`가 기록됩니다. 기다리는 동안 자신의 송신 방향을 닫은 클라이언트도 떠난 것으로 봅니다.
- 중단점은 재전송도 잡으며, 재전송은 보류가 끝나면 완료됩니다. WebSocket 업그레이드는 응답 단계에서 절대 보류되지 않습니다.
- 규칙은 메모리에 있으며 재시작하면 사라집니다.

스크립트에서:

```bash
AUTH="Authorization: Bearer $(peeling-machine api token)"
# Hold every response from /api/* for up to 30 s
curl -H "$AUTH" -H 'Content-Type: application/json' http://localhost:9090/api/breakpoints \
     -d '{"enabled": true, "phase": "response", "path": "/api/*", "timeout_ms": 30000}'
curl -H "$AUTH" http://localhost:9090/api/held                    # what is held (hold ids)
curl -H "$AUTH" -X POST http://localhost:9090/api/held/release \
     -H 'Content-Type: application/json' -d '{"order": [7, 3]}'   # 7 goes first, then 3
```

편집, 결과, 이벤트: [`docs/api.md`](../../api.md#breakpoints-and-the-hold-queue).

## 재작성 규칙과 스로틀링

툴바의 **⇄ 규칙**을 클릭하거나, `--rewrites ~/.peeling-machine/rewrites.json`으로 시작하여 규칙을 파일에 보관하세요(핫 리로드되며 GUI가 이 파일에 저장합니다. 플래그가 없으면 규칙은 메모리에만 있습니다). 각 규칙은 조건(메서드, 호스트 glob, 경로 glob, 요청 헤더)과 동작으로 이루어집니다.

| 동작 | 하는 일 |
| --- | --- |
| `set-header` / `remove-header` | 요청 헤더(업스트림으로 가기 전) 또는 응답 헤더(클라이언트가 보기 전)를 변경 |
| `rewrite-url` | 요청을 다른 곳으로 보냄: `"url": "http://127.0.0.1:3000"`은 경로와 쿼리를 유지하며, 또는 정규식 `from` / `to` |
| `delay` | 요청이 업스트림으로 가기 전, 또는 응답이 클라이언트에 도달하기 전에 지연을 추가 |
| `bandwidth` | 다운로드(또는 업로드) 속도를 kbps로 제한. 스트림의 첫 이벤트는 여전히 즉시 전달됨 |
| `return-status` / `mock-body` | 서버에 연결하지 않고 로컬에서 응답 |

- 패널의 **스로틀링 프로필**(Slow 3G, Fast 3G, DSL, +1 s latency)은 각각 클릭 한 번으로 적용되며, 행의 켬/끔 체크박스도 즉시 저장됩니다. 표의 다른 편집은 **저장**할 때까지 초안입니다.
- 활성화되어 있고 일치하는 모든 규칙이 순서대로 적용됩니다.
- 각 보류 지점에서 재작성이 중단점보다 먼저 실행되므로, 중단점은 재작성된 요청을 보여 주고 그곳에서의 편집이 최종 결정권을 가집니다.
- `delay`나 `bandwidth` 대기는 클라이언트가 떠나는 즉시 끝나며, 떠난 클라이언트를 위해 업스트림으로 아무것도 보내지 않습니다.
- 규칙이 바꾼 요청은 상세 패널에 **⇄ 규칙: 동작**이 표시됩니다.
- 패널을 연 뒤 다른 누군가(다른 탭, 스크립트, 에이전트, 파일 편집)가 규칙을 바꿨다면 저장이 거부되고 패널이 다시 불러오기를 제안합니다.

```bash
cat > ~/.peeling-machine/rewrites.json <<'JSON'
{"rules": [
  {"name": "API down", "match": {"host": "api.example.com", "path": "/v1/*"},
   "actions": [{"type": "return-status", "status": 503},
               {"type": "mock-body", "body": "{\"error\":\"maintenance\"}", "content_type": "application/json"}]},
  {"name": "Slow downloads", "match": {"path": "*.zip"}, "actions": [{"type": "bandwidth", "kbps": 800}]}
]}
JSON
peeling-machine --rewrites ~/.peeling-machine/rewrites.json
```

스키마, 규칙의 결합 방식, 재작성과 중단점의 전체 순서: [`docs/rewrites.md`](../../rewrites.md). API는 `GET` / `PUT /api/rewrites`입니다([`docs/api.md`](../../api.md#rewrite-rules)).

스로틀링 프로필이나 규칙은 [단축키 버튼](06-toolbox.md#단축키-버튼)으로도 켜고 끌 수 있습니다.
