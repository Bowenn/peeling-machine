# peeling-machine

[English](README.md) | [简体中文](README.zh-CN.md) | 日本語 | [한국어](README.ko.md) | [Español](README.es.md)

<!-- i18n-source: README.md sha256:5447324c53f6 -->
> [!NOTE]
> この文書は Claude が英語版から翻訳したものです。内容は英語の原文が優先されます：[README.md](README.md)（バージョン `5447324c53f6`、2026-12-21）。

Peeling Machine は、ローカルの HTTP/HTTPS ネットワークトラフィックをキャプチャして調べるための開発者ツールです。独自の認証局（CA）を持つローカルの MITM プロキシとして動作し、ブラウザやモバイルデバイスからのリクエストを傍受・復号・記録するので、API のデバッグやネットワーク解析が簡単になります。

React GUI を組み込んだ自己完結型の Go バイナリ 1 つで、GUI はブラウザで使います。HTTP のほかに WebSocket、生の TCP ストリーム、UDP データグラムも記録し、トラフィックのリプレイ、一時停止、書き換えができます。CI ではヘッドレスで動き、VS Code からも、MCP 経由で AI エージェントからも使えます。

**詳細は[ユーザーガイド](docs/guide/ja/README.md)にあります**。このページは概要です。

## インストール

[GitHub Releases](https://github.com/Bowenn/peeling-machine/releases) から自分のシステム用のアーカイブをダウンロードし、`checksums.txt` で検証して、バイナリを `PATH` に置きます:

```bash
# macOS on Apple silicon; the guide lists the other archives
shasum -a 256 --ignore-missing -c checksums.txt
mkdir peeling-machine && tar -xzf peeling-machine_0.1.0_darwin_arm64.tar.gz -C peeling-machine
install -m 0755 peeling-machine/peeling-machine ~/.local/bin/
peeling-machine version
```

バイナリにはまだ署名がないため、macOS と Windows では初回実行の前に確認が出ます。[macOS](docs/guide/ja/01-install.md#macos-で署名なしのバイナリを許可する) と [Windows](docs/guide/ja/01-install.md#windows-の-smartscreen) を参照してください。

代わりにソースからビルドするには、Go 1.26.2+（`go.mod` のバージョン）が必要です。GUI のビルドには Node 20.19+ または 22.12+ と [pnpm](https://pnpm.io) も必要です。

```bash
# Build the React GUI once (produces web/dist, which the Go binary embeds).
cd web && pnpm install && pnpm run build && cd ..

# Build the binary and put it on your PATH.
go build -o ~/.local/bin/peeling-machine ./cmd/peeling-machine
```

リポジトリ内では、このページで `peeling-machine` と書いている箇所はすべて `go run ./cmd/peeling-machine` でも動きます。詳しくは[インストールと初回起動](docs/guide/ja/01-install.md)を参照してください。

## クイックスタート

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

macOS、Windows、Linux、Firefox、スマホで CA を信頼する方法と、それを再び削除する方法: [CA を信頼する](docs/guide/ja/01-install.md#ca-を信頼する)。先に[セキュリティ](#セキュリティ)を読んでください。ブラウザでは HTTP/HTTPS プロキシを `127.0.0.1:8080` に設定し、シェルでは `eval "$(peeling-machine env)"` を使います（[トラフィックのキャプチャ](docs/guide/ja/02-capturing.md)）。

## 機能

- **HTTP と HTTPS** を、ストリーミング中のままヘッダーとボディごとキャプチャします。転送されるボディは決して切り詰められず、保存されるコピーは 1 MiB までです（[トラフィックのキャプチャ](docs/guide/ja/02-capturing.md)）。
- 同じポートで **SOCKS5**、フレーム単位の **WebSocket**、**生の TCP** ストリーム、**UDP** データグラム、証明書をピン留めするアプリ向けの **TLS パススルー**（[記録されるもの](docs/guide/ja/02-capturing.md#記録されるもの)）。
- **スマホのペアリング**: QR コード、CA のフィンガープリント、プラットフォームごとの手順を載せたページ（[スマホとその他のデバイス](docs/guide/ja/02-capturing.md#スマホとその他のデバイス)）。
- **上流プロキシ**: HTTP または SOCKS5 プロキシを経由するか、ルールファイルでホストごとに切り替えます（[別のプロキシを経由する](docs/guide/ja/02-capturing.md#別のプロキシを経由する)）。
- **3 つのビュー**（リスト、タイムライン、ドメイン）が、トラフィックの到着に合わせてリアルタイムに更新されます（[ビュー](docs/guide/ja/03-reading.md#ビュー)）。
- **ボディビューアー**: JSON ツリー、Server-Sent Events、メディア、テキスト、hex。圧縮されたボディはデコードして表示します（[ボディビューアー](docs/guide/ja/03-reading.md#ボディビューアー)）。
- **プロトコルデコーダー**: 独自の TCP プロトコルを、JSON ファイルの定義に従ってフレームとフィールドに分解します（[デコードされたフレーム](docs/guide/ja/03-reading.md#デコードされたフレーム)）。
- **フィルター**: チップまたは入力したクエリ（`host:*.api.dev status:5xx method:POST`）。リンクで共有でき、名前を付けて保存でき、古い履歴もページ送りで遡れます（[通信を探す](docs/guide/ja/04-finding.md)）。
- どのリクエストも、そのまま、または編集して**リプレイ**できます（[リプレイ](docs/guide/ja/05-changing.md#リプレイ)）。
- **ブレークポイント**: リクエストやレスポンスを一時停止して編集し、選んだ順序で解放して競合状態を再現します（[ブレークポイント](docs/guide/ja/05-changing.md#ブレークポイント)）。
- **書き換えルールとスロットリング**: ヘッダーの変更、リダイレクト、応答のモック、遅延の追加、帯域幅の制限（[書き換えルールとスロットリング](docs/guide/ja/05-changing.md#書き換えルールとスロットリング)）。
- **ツールボックス**: ページ内での base64 / URL / hex、JWT、タイムスタンプのデコード。2 つの通信の**差分**。**ショートカットボタン**（[ツールボックス、差分、ショートカットボタン](docs/guide/ja/06-toolbox.md)）。
- 再起動をまたいで **SQLite に履歴**を保持し、保持期間も設定できます（[SQLite に履歴を残す](docs/guide/ja/07-storage.md#sqlite-に履歴を残す)）。
- **HAR** のエクスポートとインポート、**cURL としてコピー**（[HAR](docs/guide/ja/07-storage.md#har)、[cURL としてコピー](docs/guide/ja/07-storage.md#curl-としてコピー)）。
- **ヘッドレスと CI**: `peeling-machine record --har traffic.har -- npm test`、`env`、コンテナイメージ（[CI とヘッドレスでの利用](docs/guide/ja/08-headless.md)）。
- **VS Code 拡張機能**: 起動またはアタッチ、通信の閲覧とリプレイ、デバッグセッションとターミナルのプロキシ経由化（[VS Code](docs/guide/ja/09-vscode.md)）。
- **AI エージェント（MCP）**: 既定では読み取り専用、書き込みツールはフラグで有効化、シークレットはマスク（[AI エージェント](docs/guide/ja/10-mcp.md)）。
- **言語**: GUI、ペアリングページ、拡張機能を英語、簡体字中国語、日本語、韓国語、スペイン語で利用でき、フォルダーから独自の言語も追加できます（[言語](docs/guide/ja/12-languages.md)）。

今後の予定: ロードマップ [`docs/plan.md`](docs/plan.md) を参照してください。

## セキュリティ

Peeling Machine のルート CA は**攻撃の道具**になり得ます。これを信頼するデバイスは、このプロセスが**任意の**ホスト名に対して偽造した証明書を受け入れます。要点は次のとおりです（詳細は[セキュリティとトラブルシューティング](docs/guide/ja/11-security.md)）。

- **CA は自分が所有するデバイスにだけインストールし、使い終わったら削除してください**（[CA の削除](docs/guide/ja/01-install.md#ca-の削除)）。秘密鍵は `~/.peeling-machine/ca.key` です。
- **既定は loopback です。** 両方のポートは `127.0.0.1` で待ち受けます。ネットワークにバインドする（スマホ用の `--proxy-addr 0.0.0.0:8080 --api-addr 0.0.0.0:9090`）のは明示的なオプトインで、`WARN:` が表示され、プロキシポートはそのネットワークに対するオープンプロキシになります（[共有ネットワークでは](docs/guide/ja/11-security.md#共有ネットワークでは)）。
- **API には token が必要です**（`~/.peeling-machine/api-token`、`peeling-machine api token`）。例外は `/api/ca` と `/api/health` です。このマシンのブラウザは代わりにセッション cookie を受け取り、他のデバイスは `peeling-machine api url` のリンクを一度開きます（[API へのアクセス](docs/guide/ja/11-security.md#api-へのアクセス)）。
- **キャプチャは復号されたトラフィックです。** `--store=sqlite` のデータベースや HAR ファイルには cookie や `Authorization` ヘッダーが平文で含まれます（[トラフィックを含むファイル](docs/guide/ja/11-security.md#トラフィックを含むファイル)）。

## ドキュメント

- [ユーザーガイド](docs/guide/ja/README.md): インストール、キャプチャ、閲覧、検索、トラフィックの変更、CI、VS Code、MCP、セキュリティ、言語。
- 開発者向けドキュメント（英語）: [`docs/api.md`](docs/api.md)（API の仕様）、[`docs/ci.md`](docs/ci.md)（ヘッドレスと CI）、[`docs/mcp.md`](docs/mcp.md)（MCP ツール）、[`docs/rewrites.md`](docs/rewrites.md)（書き換えルール）、[`docs/proxies.md`](docs/proxies.md)（上流ルール）、[`docs/protocols.md`](docs/protocols.md)（プロトコルデコーダー）、[`vscode/README.md`](vscode/README.md)（拡張機能）。
- [`docs/plan.md`](docs/plan.md)（ロードマップ）と [`CLAUDE.md`](CLAUDE.md)（アーキテクチャのメモと不変条件）。

## 開発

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

- リポジトリにはプレースホルダーの `web/dist/index.html` が含まれているので、最初の `pnpm run build` の前でも `go build ./...` が通ります。ビルドはこれを上書きします。コミット前に `git checkout web/dist/index.html` を実行し、GUI をビルドするたびに Go バイナリもビルドし直して新しいバンドルを組み込んでください。
- Vite の開発サーバーは `/api/*` を `127.0.0.1:9090` へプロキシし、`~/.peeling-machine/api-token` の API token を bearer ヘッダーとして付けるので、Go バイナリと `pnpm run dev` を何も貼り付けずに並行して動かせます。既定以外の `--ca-dir` や `--api-addr` を使う場合は、Vite 用に `PEELING_MACHINE_CA_DIR` / `PEELING_MACHINE_API_URL`（例: `http://127.0.0.1:19090`）を設定してください。これらの変数を読むのは Vite と `peeling-machine mcp` だけです。

1 つのプロセスに 2 つのリスナーがあります。`127.0.0.1:8080` はプロキシ（HTTP と SOCKS5 を最初のバイトで区別し、`CONNECT` トンネルは最初のバイト列によって TLS の傍受、平文の HTTP、生のストリームに振り分けます）で、`127.0.0.1:9090` は API と GUI を提供します。そのためプロキシポートはプロキシのプロトコルしか話しません。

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

## ライセンス

[`LICENSE`](LICENSE) を参照してください。
