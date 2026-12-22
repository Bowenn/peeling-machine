# トラフィックを変更する

<!-- i18n-source: docs/guide/en/05-changing.md sha256:13e6788f1b2b -->
> [!NOTE]
> この文書は Claude が英語版から翻訳したものです。内容は英語の原文が優先されます：[docs/guide/en/05-changing.md](../en/05-changing.md)（バージョン `13e6788f1b2b`、2026-12-21）。

Peeling Machine は見るだけではありません。キャプチャしたリクエストを（そのまま、または編集して）もう一度送り、ブレークポイントでトラフィックを一時停止して選んだ順序で解放し、一致するトラフィックを通過中に書き換えルールで変更できます。遅くすることもできます。

3 つとも GUI から、API を通じたスクリプトから（[API token](11-security.md#api-へのアクセス) が必要）、MCP の書き込みツールを使う AI エージェントから使えます（[AI エージェント](10-mcp.md)）。

## リプレイ

GUI で通信を選択してから:

- **↻ リプレイ** は、キャプチャしたリクエストを変更せずにもう一度送ります。
- **編集してリプレイ** は、メソッド、URL、ヘッダー（オン / オフ、編集、追加、削除）、ボディのエディターを開き、あなたの版を送ります。⌘/Ctrl + Enter で送信します。

どちらの場合も、結果は一覧で **↻** の付いた新しい通信になります。その詳細ペインは元の通信へのリンク（「#N のリプレイ」）を持ちます。リプレイは現在の上流の設定（直接、`--upstream-*`、または `--proxies-config`）とライブのトラフィックと同じキャプチャの上限を使い、ライブのトラフィックと同じように書き換えルールとブレークポイントを通ります。

知っておくべきこと:

- 元のリクエストボディが `--body-cap` より大きかった場合、保存されているのは先頭部分だけです。リプレイはその切り詰められたボディを送る前に確認し、編集してリプレイは警告を出してエディターの内容を送ります。
- レスポンスは `--body-cap` までしか読まないので、終わりのないストリーム（Server-Sent Events）をリプレイすると上限に達した時点で終了し、切り詰められたと表示されます。
- WebSocket のアップグレードはトンネルとしてはリプレイされず（ハンドシェイクは通常の GET として送られます）、TCP と UDP の通信はまったくリプレイできず、バイナリのリクエストボディは再送できても編集はできません。

スクリプトから:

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

どちらも新しい通信を JSON で返し、`replay_of` が設定されています。詳細は [`docs/api.md`](../../api.md#post-apiexchangesidreplay) にあります。

リプレイを元の通信と比較するには、**#n と比較** を使います（[差分](06-toolbox.md#差分)）。

## ブレークポイント

ツールバーの **⏸ ブレークポイント** をクリックします。ドロワーのブレークポイントタブには、ルールと保留中の通信のキューがあります。ルールを追加します: フェーズと、任意でメソッド、ホストの glob（`*.example.com`）、パスの glob（`/api/*`、`*` は `/` もまたぎます）。

- **リクエスト** フェーズは、リクエストがキャプチャされた後、上流に何かが送られる前に一時停止します。
- **レスポンス** フェーズは、上流のレスポンスヘッダーが届いたとき、クライアントに何かが届く前に一時停止します。その間もボディはバッファーへダウンロードされ続ける（`--body-cap` まで）ので、中身を確認できます。

一致した通信は **保留中** のキューで止まります（一覧では ⏸ のバッジが付きます）。最初の 1 件が届くと、ドロワーが自動的に開きます。それぞれについて次の操作ができます。

- **解放**: 変更せずに解放します。
- **編集…** してから解放: リクエストならメソッド、URL、ヘッダー、ボディ、レスポンスならステータス、ヘッダー、ボディ。送られるのは変更した部分だけです。ヘッダーだけを編集して解放したレスポンスは実際のボディをストリーミングし続け、ボディを編集した場合はそれに置き換わります（入力したとおりに、新しい `Content-Length` で）。
- **中止**: クライアントの接続はレスポンスなしで切断され、ネットワークが失敗したかのようになり、通信はエラーとして記録されます。

### 順序を指定して解放する

競合状態を再現するには、複数のリクエストを溜めておき、ドラッグで（または ↑ / ↓ で）望む順序に並べ、保留し続けたいもののチェックを外して、**この順序で解放** を押します。それぞれは前のものが送出されてから解放されます。つまりリクエストが上流に書き込まれるか、レスポンスがクライアントに書き込まれた後です。並行する 2 つのリクエスト A と B を B から解放すると、サーバーには B、A の順に届きます。

知っておくべきこと:

- **1 つの接続は直列です。** HTTP/1.1 は 1 つの接続で一度に 1 つのリクエストしか送らないため、並べ替えられるのは別々の接続上のリクエスト（別々の `curl` の実行、ブラウザの並列接続）で、同じ keep-alive 接続に並んだ 2 つのリクエストは並べ替えられません。
- **すべての保留はタイムアウトします**（`--hold-timeout`、既定は 2 分、またはルール独自のタイムアウト）。その後は変更なしで解放されるので、ブレークポイントを忘れてもアプリが止まったままにはなりません。
- ブレークポイントはリプレイも捕まえます。リプレイはその保留が終わると完了します。WebSocket のアップグレードがレスポンスフェーズで保留されることはありません。
- ルールはメモリ内にあり、再起動すると消えます。

スクリプトから:

```bash
AUTH="Authorization: Bearer $(peeling-machine api token)"
# Hold every response from /api/* for up to 30 s
curl -H "$AUTH" -H 'Content-Type: application/json' http://localhost:9090/api/breakpoints \
     -d '{"enabled": true, "phase": "response", "path": "/api/*", "timeout_ms": 30000}'
curl -H "$AUTH" http://localhost:9090/api/held                    # what is held (hold ids)
curl -H "$AUTH" -X POST http://localhost:9090/api/held/release \
     -H 'Content-Type: application/json' -d '{"order": [7, 3]}'   # 7 goes first, then 3
```

編集、結果、イベント: [`docs/api.md`](../../api.md#breakpoints-and-the-hold-queue)。

## 書き換えルールとスロットリング

ツールバーの **⇄ ルール** をクリックするか、`--rewrites ~/.peeling-machine/rewrites.json` で起動してルールをファイルに保持します（ホットリロードされ、GUI はそこに保存します。フラグがなければ、ルールはメモリ内にのみ存在します）。各ルールは一致条件（メソッド、ホストの glob、パスの glob、リクエストヘッダー）とアクションからなります。

| アクション | 動作 |
| --- | --- |
| `set-header` / `remove-header` | リクエストヘッダー（上流に送られる前）またはレスポンスヘッダー（クライアントが見る前）を変更する |
| `rewrite-url` | リクエストを別の場所に送る: `"url": "http://127.0.0.1:3000"` はパスとクエリを保つ。または正規表現の `from` / `to` |
| `delay` | リクエストが上流に送られる前、またはレスポンスがクライアントに届く前に遅延を加える |
| `bandwidth` | ダウンロード（またはアップロード）の速度を kbps で制限する。ストリームは最初のイベントをすぐに届ける |
| `return-status` / `mock-body` | サーバーに接続せずにローカルで応答する |

- パネルの **スロットルプロファイル**（Slow 3G、Fast 3G、DSL、+1 s latency）はそれぞれワンクリックです。行のオン / オフのチェックボックスもすぐに保存されます。表でのその他の編集は、**保存** するまで下書きです。
- 有効で一致するルールはすべて、順番に適用されます。
- 各一時停止ポイントでは書き換えがブレークポイントより先に実行されるので、ブレークポイントには書き換え後の通信が表示され、そこでの編集が最終的に優先されます。
- ルールによって変更された通信は、詳細ペインに **⇄ ルール: アクション** と表示されます。
- パネルを開いてから他の誰か（別のタブ、スクリプト、エージェント、ファイルの編集）がルールを変更した場合、保存は拒否され、パネルは再読み込みを提案します。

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

スキーマ、ルールの組み合わさり方、書き換えとブレークポイントの完全な順序: [`docs/rewrites.md`](../../rewrites.md)。API は `GET` / `PUT /api/rewrites` です（[`docs/api.md`](../../api.md#rewrite-rules)）。

スロットルプロファイルやルールは、[ショートカットボタン](06-toolbox.md#ショートカットボタン)からオン / オフすることもできます。
