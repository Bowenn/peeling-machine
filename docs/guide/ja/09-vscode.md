# VS Code

<!-- i18n-source: docs/guide/en/09-vscode.md sha256:af50a5b983c3 -->
> [!NOTE]
> この文書は Claude が英語版から翻訳したものです。内容は英語の原文が優先されます：[docs/guide/en/09-vscode.md](../en/09-vscode.md)（バージョン `af50a5b983c3`、2026-12-21）。

VS Code 用の Peeling Machine 拡張機能は、インスタンスを起動するか実行中のインスタンスにアタッチし、その通信を専用のビューで一覧・フィルターし、開いたりリプレイしたりでき、GUI をブラウザーで開き、デバッグセッションや新しいターミナルを CA を信頼した状態でプロキシ経由にできます。すべての設定とセキュリティの詳細を含む拡張機能自身のリファレンスは [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md) です。

## インストール

この拡張機能は Marketplace にはありません。リポジトリからビルドしてください（Node と pnpm が必要です）。

```bash
cd vscode && pnpm install && pnpm run package      # peeling-machine.vsix
code --install-extension peeling-machine.vsix
```

拡張機能は `PATH` 上の `peeling-machine` バイナリ、または `peelingMachine.binaryPath` で指定したバイナリを実行します（[ビルド](01-install.md#ビルド)）。

## 起動、アタッチ、停止

**Peeling Machine: 起動またはアタッチ**（ステータスバー項目や Peeling Machine ビューからも実行できます）は、次のうち最初に応答したものを使います。

1. `peelingMachine.addrFile` で指定したアドレスファイルのインスタンス（`run --addr-file` で起動したもの）。
2. この VS Code ウィンドウまたは別のウィンドウで拡張機能が起動したインスタンス。
3. 既定のアドレス `127.0.0.1:8080` / `127.0.0.1:9090` のインスタンス（`peelingMachine.attachDefault`、既定でオン）。
4. どれもなければ、空いている loopback ポートで `peeling-machine run` を `peelingMachine.extraArgs`（例: `["--store=sqlite"]`）付きで起動します。その出力は **Peeling Machine** 出力チャネルに表示されます。

**停止** は拡張機能が起動したインスタンスに `SIGTERM` を送るので、インスタンスはきれいにシャットダウンします。処理中のリクエストは完了し、`--har` ファイルが書き出されます。VS Code の外で起動したインスタンスはデタッチされるだけで、動き続けます。`SIGTERM` のない Windows では、拡張機能はインスタンスを `--exit-on-stdin-close` 付きで起動し、停止はインスタンスの入力を閉じます。これで同じようにきれいにシャットダウンします。別の VS Code ウィンドウが起動したインスタンスは、Windows では引き続きプロセスごと終了され、HAR は書き出されません。そのウィンドウから停止するか、先に GUI から HAR をエクスポートしてください。

`peelingMachine.autoStart` を有効にすると、VS Code の起動時に起動またはアタッチします。ステータスバーにはプロキシのポートと通信の数が表示されます。

## 通信ビュー

最新の通信（`peelingMachine.listLimit`、既定 200）がライブで更新されて表示されます。

- 通信をクリックすると、読み取り専用のドキュメントとして開きます。リクエストとレスポンスのヘッダーとボディ（圧縮されたボディはデコード済み、JSON は整形済み、バイナリは hex ダンプ）、またはストリームのメッセージが表示されます。処理中の通信のドキュメントは、進行に合わせて更新されます。
- **フィルター**（じょうごのアイコン、または *Peeling Machine: 通信をフィルター…*）は GUI のクエリ構文（[クエリ構文](04-finding.md#クエリ構文)）を受け付け、サーバーが検証します。GUI の保存したフィルターはブラウザー内にあるため、ここでは見えません。
- **リプレイ**（行の上）はリクエストをプロキシ経由で再送します。ボディがキャプチャ上限で切り詰められたリクエストは、先に確認を求めます。
- **GUI をブラウザーで開く** は、ビューのフィルターを付けて GUI を開きます。GUI は VS Code のタブには埋め込まれません。API のセッション cookie はタブのクロスサイトフレーム内では機能せず、拡張機能は token をページに渡すことがないためです。

## デバッグセッションとターミナルをプロキシ経由にする

既定ではオフです。*Peeling Machine: デバッグセッションのプロキシ経由を切り替え*（`peelingMachine.routeDebugSessions`）でオンにし、新しいターミナルには同様のコマンド（`peelingMachine.routeTerminals`）を使います。

変数は `peeling-machine env --shell json` のもの（[変数](08-headless.md#変数)）で、プロキシ、`NO_PROXY`、CA です。API token は決して含まれません。

- **デバッグセッション:** インスタンスの実行中、あらゆるデバッガーのすべての `launch` 構成がこれらの変数を受け取り、その環境にマージされます。構成自身が設定している変数はその値が保たれ、`NO_PROXY` のエントリはマージされます。`attach` 構成と、`"peelingMachine": false` を持つ構成は対象外です。
- **ターミナル:** インスタンスの実行中に開いた新しい統合ターミナルがこれらの変数を受け取ります。すでに開いているターミナルの環境は変わりません。
- どちらもインスタンスの停止とともに解除されます。`peelingMachine.proxyLoopback` を有効にすると `localhost` / `127.0.0.1` もプロキシ経由になります。

**プロキシの環境変数をコピー…** は、VS Code の外のターミナル向けに、同じ変数をシェルの構文（sh、fish、PowerShell、dotenv、JSON）でコピーします。**CA 証明書を開く** は、CA を開く、その場所を表示する、またはパスをコピーするので、トラストストアへのインストールに使えます。

## セキュリティ

- 拡張機能はリクエストのたびにインスタンスの token ファイルから API token を読み、インスタンスが CA の秘密鍵を持っていることを証明した後でのみ、loopback の API にだけ送ります。
- `peelingMachine.allowNonLoopback` を設定しない限り、loopback のインスタンスだけを扱います。
- バイナリ、その引数、インスタンスを選ぶ設定はマシンスコープなので、ワークスペースの `.vscode/settings.json` からは設定できません。リポジトリを開いただけで、拡張機能にプログラムを実行させたり token をどこかに送らせたりすることはできません。

ほかのユーザーと共有しているマシンでは、[`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md#start-attach-stop) の注意事項を読んでください。

## 言語

拡張機能が対応する言語とその選び方: [VS Code での言語](12-languages.md#vs-code)。
