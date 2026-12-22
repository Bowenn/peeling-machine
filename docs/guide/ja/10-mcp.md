# AI エージェント（MCP）

<!-- i18n-source: docs/guide/en/10-mcp.md sha256:be9976de6175 -->
> [!NOTE]
> この文書は Claude が英語版から翻訳したものです。内容は英語の原文が優先されます：[docs/guide/en/10-mcp.md](../en/10-mcp.md)（バージョン `be9976de6175`、2026-12-21）。

`peeling-machine mcp` は [Model Context Protocol](https://modelcontextprotocol.io) サーバーです。AI エージェント（Claude Code、Claude Desktop、VS Code、Cursor、その他の MCP クライアント）が、実行中の Peeling Machine がキャプチャした内容を検索して読めるようにし、あなたが許可した場合に限り、そのトラフィックに対して操作もできるようにします。ツールの完全なリファレンス、フラグ、セキュリティに関する注意は [`docs/mcp.md`](../../mcp.md) にあります。

## セットアップ

MCP サーバーは実行中のインスタンスの API のクライアントであり、プロキシを起動することはありません。バイナリを `PATH` に置いた状態で（[ビルド](01-install.md#ビルド)）、いつもどおり Peeling Machine を起動します（専用のターミナルで 1 回）。

```bash
peeling-machine
```

次に、MCP サーバーをクライアントに登録します。Claude Code の場合:

```bash
claude mcp add peeling-machine -- peeling-machine mcp
```

これで登録されるのは現在のプロジェクトだけです。すべてのプロジェクトで使うには `--scope user` を追加します。JSON の設定を受け付けるクライアント（Claude Desktop、Cursor、プロジェクトの `.mcp.json`）では、通常の stdio エントリを使います。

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

GUI アプリはシェルの `PATH` を引き継がないことがよくあります。クライアントがバイナリを見つけられない場合は、`command` にバイナリの絶対パスを指定してください。VS Code の `.vscode/mcp.json` やその他のクライアント: [`docs/mcp.md`](../../mcp.md#other-mcp-clients)。

MCP サーバーはリクエストのたびに `~/.peeling-machine/api-token` から API token を読みます。別の `--ca-dir` や `--api-addr` で動いているインスタンスには、`--ca-dir` と `--api-url` を渡します（または `PEELING_MACHINE_CA_DIR` / `PEELING_MACHINE_API_URL` を設定します）。

あとは *「直近 5 分で何が失敗した？」* や *「/api/login への最後の POST のレスポンスを見せて」* のように尋ねます。

## エージェントにできること

既定では、ツールは読み取りのみです。

| ツール | 内容 |
| --- | --- |
| `list_exchanges` | 新しい順のサマリー。種類（http / ws / tcp / udp）、ホストの glob、メソッド、ステータスコード / クラス / 範囲、パスの部分文字列、コンテンツタイプ、状態、ボディの有無、エラーのみ、時間範囲、または GUI のクエリ文字列でフィルターでき、ページングには `limit` と `before_id` を使う。検索はインスタンスが実行するので、`--store=sqlite` では保存された履歴全体が対象になる |
| `get_exchange` | 1 つの通信。ヘッダーと、`gzip` / `br` / `zstd` / `deflate` を展開したボディ。JSON は整形、バイナリは hex のプレビュー、各ボディは上限（`max_body_bytes`）付きで注記が付く。WebSocket、TCP ストリーム、UDP フローではそのメッセージ（とデコードしたフレーム） |
| `get_stats` | ステータスクラス、メソッド、種類、ホストごとの件数、エラー、処理中、所要時間。キャプチャしたすべて（最大で最新 20 000 件）またはフィルターした部分集合が対象 |
| `wait_for_exchange` | 一致する通信が完了する（または開始する）まで、タイムアウト付きで待つ |
| `list_breakpoints`, `list_held`, `get_rewrite_rules` | 何が一時停止しているか、どのルールがトラフィックを変えているか |

フィルターは GUI のものと同じで、フィールド名も同じです。`query` は [クエリ構文](04-finding.md#クエリ構文) をそのまま受け付けます。

## 操作を許可する

`--mcp-allow-write` を付けると、エージェントは `replay_exchange`、`resend_exchange`（編集して再送）、`create_breakpoint` / `update_breakpoint` / `delete_breakpoint`、`release_held`（編集も可能）、`abort_held`、`release_held_in_order`、`put_rewrite_rules` も使えるようになります。

```bash
claude mcp add peeling-machine -- peeling-machine mcp --mcp-allow-write
```

**これにより、エージェントはキャプチャしたあなたの認証情報を使ってリクエストを送ったり、あなたのアプリのトラフィックを変えたりできるようになります。** ヘッダーの編集では、エージェントが見ることのない本物の秘密の値が保たれますが、マスクは書き込み権限を持つエージェントに対する境界にはなりません。キャプチャをクリアするツールはありません。有効にする前に [`docs/mcp.md`](../../mcp.md#security) を読んでください。

## 秘密情報

`Authorization`、`Proxy-Authorization`、`Cookie`、`Set-Cookie`、`X-Api-Key`、`X-Auth-Token` の値は既定でマスクされます（`Bearer [redacted]`、`sid=[redacted]`）。`--mcp-redact-header` で追加でき、`--mcp-show-secrets` でマスクをオフにできます。

ボディと URL はマスクされず、エージェントは復号されたトラフィックを見ます。エージェントと共有してもよいものだけをプロキシ経由にしてください。
