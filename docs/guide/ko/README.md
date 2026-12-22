# Peeling Machine 사용자 가이드

[English](../en/README.md) | [简体中文](../zh-CN/README.md) | [日本語](../ja/README.md) | 한국어 | [Español](../es/README.md)

<!-- i18n-source: docs/guide/en/README.md sha256:650613977c45 -->
> [!NOTE]
> 이 문서는 Claude가 영어 원문을 번역한 것입니다. 내용은 영어 원문을 기준으로 합니다: [docs/guide/en/README.md](../en/README.md) (버전 `650613977c45`, 2026-12-21).

Peeling Machine은 로컬 HTTP/HTTPS 디버깅 프록시입니다. 브라우저, 명령줄 도구, 앱 또는 휴대폰이 이 프록시를 거치도록 설정하면, 모든 요청과 응답을 복호화하여 브라우저의 GUI에 보여 줍니다. 또한 WebSocket, 원시 TCP 스트림, UDP 데이터그램을 기록하고, 트래픽을 재전송·보류·재작성할 수 있으며, CI에서 헤드리스로, VS Code 안에서, 그리고 AI 에이전트용으로 실행됩니다.

이 가이드는 Peeling Machine을 사용하는 개발자를 위한 것입니다. 각 장은 하나의 작업에서 출발하며, 정확한 계약(API 엔드포인트, 파일 스키마, 모든 변수)은 가이드가 링크하는 [개발자 문서](#개발자-문서)에 있습니다.

## 장

1. [설치와 첫 실행](01-install.md): 빌드, 두 개의 포트, 각 시스템과 브라우저에서 CA 신뢰, CA 제거, 모든 플래그.
2. [트래픽 캡처](02-capturing.md): 명령줄 도구, 브라우저, SOCKS5, WebSocket, 원시 TCP와 UDP, 인증서를 고정하는 앱, 휴대폰, 다른 프록시를 거치는 연결.
3. [요청 읽기](03-reading.md): 목록, 타임라인, 도메인 보기, 상세 패널, 본문 뷰어, 스트림, 프레임으로 디코딩되는 사용자 정의 프로토콜.
4. [찾기](04-finding.md): 필터 바, 쿼리 문법, 필터 공유와 저장, 오래된 기록 페이지 단위로 불러오기.
5. [트래픽 변경](05-changing.md): 재전송과 편집 후 재전송, 중단점과 순서대로 해제, 재작성 규칙과 스로틀링.
6. [도구 상자, 비교, 단축키 버튼](06-toolbox.md): base64, JWT, 타임스탬프 디코딩, 두 요청 비교, 원클릭 작업, 키보드 키.
7. [저장소, HAR, cURL](07-storage.md): SQLite에 기록 보관하기, HAR 내보내기와 가져오기, cURL로 복사.
8. [CI와 헤드리스 사용](08-headless.md): `record`, 오래 실행되는 인스턴스, `env`, 컨테이너 이미지, API 스크립팅.
9. [VS Code](09-vscode.md): 확장, 요청 보기, 디버그 세션과 터미널 라우팅.
10. [AI 에이전트(MCP)](10-mcp.md): 에이전트에게 캡처에 대한 읽기 또는 쓰기 권한 부여.
11. [보안과 문제 해결](11-security.md): CA와 token이 허용하는 것, LAN 옵트인, 흔한 문제의 해결 방법.
12. [언어](12-languages.md): 언어 선택, 언어 추가 또는 수정.

## 개발자 문서

계약과 세부 사항을 다루며, 영어로만 제공됩니다.

- [`docs/api.md`](../../api.md): REST 및 라이브 스트림 API.
- [`docs/ci.md`](../../ci.md): 헤드리스와 CI 사용, 모든 변수, 컨테이너 이미지.
- [`docs/mcp.md`](../../mcp.md): MCP 서버의 도구, 플래그, 보안 참고 사항.
- [`docs/rewrites.md`](../../rewrites.md): 재작성 규칙 파일.
- [`docs/proxies.md`](../../proxies.md): 호스트별 업스트림 프록시 규칙.
- [`docs/protocols.md`](../../protocols.md): 프로토콜 디코더.
- [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md): VS Code 확장.
