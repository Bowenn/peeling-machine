# AI 에이전트(MCP)

<!-- i18n-source: docs/guide/en/10-mcp.md sha256:be9976de6175 -->
> [!NOTE]
> 이 문서는 Claude가 영어 원문을 번역한 것입니다. 내용은 영어 원문을 기준으로 합니다: [docs/guide/en/10-mcp.md](../en/10-mcp.md) (버전 `be9976de6175`, 2026-12-21).

`peeling-machine mcp`는 [Model Context Protocol](https://modelcontextprotocol.io) 서버입니다. AI 에이전트(Claude Code, Claude Desktop, VS Code, Cursor 또는 다른 MCP 클라이언트)가 실행 중인 Peeling Machine이 캡처한 내용을 검색하고 읽을 수 있게 하며, 사용자가 허용할 때만 그 트래픽에 조치를 취할 수 있게 합니다. 전체 도구 레퍼런스, 플래그, 보안 참고 사항은 [`docs/mcp.md`](../../mcp.md)에 있습니다.

## 설정하기

MCP 서버는 실행 중인 인스턴스 API의 클라이언트이며, 프록시를 시작하지 않습니다. 바이너리를 `PATH`에 둔 채([빌드](01-install.md#빌드)) 평소처럼 Peeling Machine을 시작하세요(한 번, 별도의 터미널에서).

```bash
peeling-machine
```

그런 다음 클라이언트에 MCP 서버를 등록합니다. Claude Code에서는:

```bash
claude mcp add peeling-machine -- peeling-machine mcp
```

이렇게 하면 현재 프로젝트에만 등록됩니다. 모든 프로젝트에서 쓰려면 `--scope user`를 추가하세요. JSON 설정을 받는 클라이언트(Claude Desktop, Cursor, 프로젝트의 `.mcp.json`)는 일반적인 stdio 항목을 사용합니다.

```json
{
  "mcpServers": {
    "peeling-machine": {
      "command": "peeling-machine",
      "args": ["mcp"]
    }
  }
}
```

GUI 앱은 셸의 `PATH`를 물려받지 않는 경우가 많습니다. 클라이언트가 바이너리를 찾지 못하면 `command`에 바이너리의 절대 경로를 쓰세요. VS Code의 `.vscode/mcp.json`과 다른 클라이언트: [`docs/mcp.md`](../../mcp.md#other-mcp-clients).

MCP 서버는 요청마다 `~/.peeling-machine/api-token`에서 API token을 읽습니다. 다른 `--ca-dir`이나 `--api-addr`을 쓰는 인스턴스라면 `--ca-dir`과 `--api-url`을 넘기세요(또는 `PEELING_MACHINE_CA_DIR` / `PEELING_MACHINE_API_URL`을 설정하세요).

그러고 나서 *"지난 5분 동안 무엇이 실패했어?"*나 *"/api/login에 대한 마지막 POST의 응답을 보여 줘"* 같은 질문을 해 보세요.

## 에이전트가 할 수 있는 일

기본적으로 도구는 읽기만 합니다.

| 도구 | 하는 일 |
| --- | --- |
| `list_exchanges` | 최신순 요약. 종류(http / ws / tcp / udp), 호스트 glob, 메서드, 상태 코드 / 클래스 / 범위, 경로 부분 문자열, 콘텐츠 유형, 상태, 본문 유무, 오류만, 시간 범위, 또는 GUI 쿼리 문자열로 필터링하며, 페이지 넘김에는 `limit`과 `before_id`를 씁니다. 검색은 인스턴스가 실행하므로 `--store=sqlite`를 쓰면 저장된 전체 기록이 대상입니다 |
| `get_exchange` | 요청 하나: 헤더와 본문(`gzip` / `br` / `zstd` / `deflate`는 풀고, JSON은 보기 좋게 정렬하고, 바이너리는 hex 미리 보기로, 각 본문은 안내와 함께 상한(`max_body_bytes`)까지). WebSocket, TCP 스트림, UDP 흐름이면 그 메시지(와 디코딩된 프레임) |
| `get_stats` | 상태 클래스, 메서드, 종류, 호스트별 개수, 오류, 진행 중, 소요 시간. 캡처된 전체(최대 최신 20 000개) 또는 필터링된 일부가 대상입니다 |
| `wait_for_exchange` | 일치하는 요청이 끝날 때(또는 시작될 때)까지 타임아웃과 함께 대기 |
| `list_breakpoints`, `list_held`, `get_rewrite_rules` | 무엇이 멈춰 있고 어떤 규칙이 트래픽을 바꾸고 있는지 |

필터는 GUI의 것과 같습니다. 필드 이름이 같고, `query`는 [쿼리 문법](04-finding.md#쿼리-문법)을 그대로 받습니다.

## 조치를 허용하기

`--mcp-allow-write`를 쓰면 에이전트는 `replay_exchange`, `resend_exchange`(편집 후 다시 보내기), `create_breakpoint` / `update_breakpoint` / `delete_breakpoint`, `release_held`(선택적으로 편집), `abort_held`, `release_held_in_order`, `put_rewrite_rules`도 받습니다.

```bash
claude mcp add peeling-machine -- peeling-machine mcp --mcp-allow-write
```

**이렇게 하면 에이전트가 캡처된 자격 증명으로 요청을 보내고 앱의 트래픽을 바꿀 수 있게 됩니다.** 헤더 편집은 에이전트가 보지 못하는 실제 비밀 값을 유지하지만, 마스킹은 쓰기 권한이 있는 에이전트에 대한 방어선이 아닙니다. 캡처를 지우는 도구는 없습니다. 켜기 전에 [`docs/mcp.md`](../../mcp.md#security)를 읽어 보세요.

## 비밀 값

`Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key`, `X-Auth-Token` 값은 기본적으로 마스킹됩니다(`Bearer [redacted]`, `sid=[redacted]`). `--mcp-redact-header`로 더 추가하거나, `--mcp-show-secrets`로 마스킹을 끌 수 있습니다.

본문과 URL은 마스킹되지 않으며 에이전트는 복호화된 트래픽을 보므로, 에이전트와 공유해도 괜찮은 트래픽만 프록시를 거치게 하세요.
