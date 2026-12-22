# VS Code

<!-- i18n-source: docs/guide/en/09-vscode.md sha256:af50a5b983c3 -->
> [!NOTE]
> 이 문서는 Claude가 영어 원문을 번역한 것입니다. 내용은 영어 원문을 기준으로 합니다: [docs/guide/en/09-vscode.md](../en/09-vscode.md) (버전 `af50a5b983c3`, 2026-12-21).

VS Code용 Peeling Machine 확장은 인스턴스를 시작하거나 실행 중인 인스턴스에 연결하고, 그 요청을 자체 보기에 나열하고 필터링하며, 요청을 열고 재전송하고, 브라우저에서 GUI를 열고, CA를 신뢰하도록 설정한 채로 디버그 세션과 새 터미널이 프록시를 경유하게 할 수 있습니다. 모든 설정과 보안 세부 사항을 담은 확장 자체의 레퍼런스는 [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md)입니다.

## 설치

이 확장은 Marketplace에 없습니다. 저장소에서 빌드하세요(Node와 pnpm 필요).

```bash
cd vscode && pnpm install && pnpm run package      # peeling-machine.vsix
code --install-extension peeling-machine.vsix
```

확장은 `PATH`에 있는 `peeling-machine` 바이너리, 또는 `peelingMachine.binaryPath`가 지정한 바이너리를 실행합니다([빌드](01-install.md#빌드)).

## 시작, 연결, 중지

**Peeling Machine: 시작 또는 연결**(상태 표시줄 항목과 Peeling Machine 보기에서도 가능)은 다음 중 처음으로 응답하는 것을 사용합니다.

1. `peelingMachine.addrFile`이 가리키는 주소 파일의 인스턴스(`run --addr-file`로 직접 시작한 인스턴스)
2. 이 VS Code 창이나 다른 창에서 확장이 시작한 인스턴스
3. 기본 주소 `127.0.0.1:8080` / `127.0.0.1:9090`의 인스턴스(`peelingMachine.attachDefault`, 기본적으로 켜짐)
4. 그 밖의 경우에는 비어 있는 loopback 포트에서 `peeling-machine run`에 `peelingMachine.extraArgs`(예: `["--store=sqlite"]`)를 더해 새로 시작합니다. 그 출력은 **Peeling Machine** 출력 채널로 갑니다.

**중지**는 확장이 시작한 인스턴스에 `SIGTERM`을 보내므로 인스턴스가 깔끔하게 종료됩니다. 진행 중인 요청은 끝까지 처리되고 `--har` 파일이 기록됩니다. VS Code 밖에서 시작한 인스턴스는 연결만 끊기고 계속 실행됩니다. `SIGTERM`이 없는 Windows에서는 확장이 인스턴스를 `--exit-on-stdin-close`로 시작하고, 중지는 인스턴스의 입력을 닫아 똑같이 깔끔하게 종료합니다. 다른 VS Code 창이 시작한 인스턴스는 Windows에서 여전히 강제 종료되며 HAR이 기록되지 않습니다. 그 창에서 중지하거나, 먼저 GUI에서 HAR을 내보내세요.

`peelingMachine.autoStart`는 VS Code가 시작될 때 시작하거나 연결합니다. 상태 표시줄에는 프록시 포트와 요청 수가 표시됩니다.

## 요청 보기

가장 최근의 요청(`peelingMachine.listLimit`, 기본값 200)이 실시간으로 갱신됩니다.

- 하나를 클릭하면 읽기 전용 문서로 열립니다. 헤더와 본문을 포함한 요청과 응답(압축된 본문은 디코딩, JSON은 보기 좋게 정렬, 바이너리는 hex 덤프), 또는 스트림의 메시지가 표시됩니다. 아직 진행 중인 요청의 문서는 진행에 따라 갱신됩니다.
- **필터**(깔때기 아이콘, 또는 *Peeling Machine: 요청 필터…*)는 GUI의 쿼리 문법([쿼리 문법](04-finding.md#쿼리-문법))을 받으며, 서버가 검사합니다. GUI의 저장된 필터는 브라우저에 있으므로 여기서는 보이지 않습니다.
- **재전송**(행에 있음)은 요청을 프록시를 통해 다시 보냅니다. 본문이 캡처 상한에서 잘린 요청은 먼저 확인을 묻습니다.
- **브라우저에서 GUI 열기**는 보기의 필터를 적용한 GUI를 엽니다. GUI는 VS Code 탭 안에 내장되지 않습니다. API의 세션 cookie가 탭의 cross-site 프레임에서는 동작하지 않고, 확장은 token을 페이지에 절대 넘기지 않기 때문입니다.

## 디버그 세션과 터미널의 프록시 경유

기본적으로 꺼져 있습니다. *Peeling Machine: 디버그 세션의 프록시 경유 전환*(`peelingMachine.routeDebugSessions`)으로 켜고, 새 터미널도 같은 명령(`peelingMachine.routeTerminals`)으로 켭니다.

변수는 `peeling-machine env --shell json`의 것과 같습니다([변수](08-headless.md#변수)). 프록시, `NO_PROXY`, CA이며, API token은 절대 포함되지 않습니다.

- **디버그 세션:** 인스턴스가 실행 중인 동안 모든 디버거의 모든 `launch` 구성이 이 변수를 받아 환경에 병합합니다. 구성이 직접 설정한 변수는 그 값을 유지하고, `NO_PROXY` 항목은 병합됩니다. `attach` 구성은 건드리지 않으며, `"peelingMachine": false`가 있는 구성도 마찬가지입니다.
- **터미널:** 인스턴스가 실행 중인 동안 새로 여는 통합 터미널이 이 변수를 받습니다. 이미 열려 있는 터미널은 자신의 환경을 유지합니다.
- 둘 다 인스턴스가 멈추면 중단됩니다. `peelingMachine.proxyLoopback`은 `localhost` / `127.0.0.1`도 프록시를 경유하게 합니다.

**프록시 환경 변수 복사…**는 같은 변수를 셸 문법(sh, fish, PowerShell, dotenv, JSON)으로 복사하므로 VS Code 밖의 터미널에서 쓸 수 있습니다. **CA 인증서 열기**는 신뢰 저장소에 설치할 수 있도록 CA를 열거나, 파일 위치를 보여 주거나, 경로를 복사합니다.

## 보안

- 확장은 요청마다 인스턴스의 token 파일에서 API token을 읽고, 인스턴스가 CA의 개인 키를 갖고 있음을 증명한 뒤에만 loopback API로만 보냅니다.
- `peelingMachine.allowNonLoopback`을 설정하지 않으면 loopback 인스턴스만 사용합니다.
- 바이너리, 그 인수, 인스턴스를 고르는 설정은 머신 범위이므로 워크스페이스의 `.vscode/settings.json`으로는 설정할 수 없습니다. 저장소를 여는 것만으로 확장이 프로그램을 실행하거나 token을 다른 곳으로 보내게 만들 수는 없습니다.

다른 사용자와 함께 쓰는 머신이라면 [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md#start-attach-stop)의 안내를 읽어 보세요.

## 언어

확장이 지원하는 언어와 언어를 고르는 방식: [VS Code의 언어](12-languages.md#vs-code).
