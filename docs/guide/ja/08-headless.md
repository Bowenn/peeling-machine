# CI とヘッドレスでの利用

<!-- i18n-source: docs/guide/en/08-headless.md sha256:413ce59dc707 -->
> [!NOTE]
> この文書は Claude が英語版から翻訳したものです。内容は英語の原文が優先されます：[docs/guide/en/08-headless.md](../en/08-headless.md)（バージョン `413ce59dc707`、2026-12-21）。

Peeling Machine は GUI なしでも動きます。テストコマンドをラップしてそのトラフィックを HAR ファイルに残す、CI ジョブで空いているポートに長時間動くインスタンスを立てる、任意のシェル向けにプロキシの変数を出力する、コンテナイメージをビルドする、API をスクリプトから操作する、といった使い方ができます。完全なリファレンス（シグナル、シャットダウンの順序、アドレスファイル、すべての変数、追加の設定が必要なランタイム、GitHub Actions の例）は [`docs/ci.md`](../../ci.md) にあります。

## コマンドを記録する

```bash
peeling-machine record --ephemeral-ca --har artifacts/traffic.har -- npm test
```

`record` は次のように動作します。

1. 空いている loopback ポート（`127.0.0.1:0`）でプロキシと API を起動します。
2. [プロキシと CA の変数](#変数) を設定してコマンドを実行します。
3. `SIGTERM`、`SIGHUP`、`SIGINT`、`SIGQUIT` をコマンドに転送し、コマンドが終了するまで記録を続けます。そのため、テストランナーの後片付けのトラフィックもキャプチャされます。
4. プロキシを停止し（処理中のリクエストは完了し、開いているストリームは切断されたものとして記録されます）、HAR を書き出し、stderr にサマリーを出力し、作成したものを削除します。
5. コマンドの終了コードで終了します。

HAR はコマンドがどうなっても書き出されます。コマンドが失敗した場合や起動できなかった場合も同じです。`--har` がない場合（かつ `--store=sqlite` もない場合）は何も残りませんが、サマリーには何が流れたかが表示されます。

```text
peeling-machine: 12 exchanges (10 2xx, 1 4xx, 1 failed, 2 tcp); HAR out.har (11 entries)
```

`run` が受け付けるものはすべて `record` でも使えます（`--store=sqlite --store-path …`、`--rewrites`、`--tls-passthrough`、`--upstream-http` など）。`record` 自体のフラグ（`peeling-machine record --help`）:

| フラグ | 既定値 | 用途 |
| --- | --- | --- |
| `--har` | *（なし）* | コマンドの終了時に HTTP と WebSocket の通信をこの HAR ファイルに書き出す（`0600`、Windows ではフォルダーのアクセス許可。中途半端なファイルは決して残さない） |
| `--ephemeral-ca` | オフ | 一時ディレクトリに新しい CA と API token を作り、終了時に削除する。`--store=sqlite` と併用する場合は `--store-path` も指定する |
| `--addr-file` | *（なし）* | 待ち受けを開始したら、バインドしたアドレスを JSON で書き出す。終了時に削除される |
| `--no-api` | オフ | コマンドの実行中、API（および GUI）を提供しない |
| `--proxy-loopback` | オフ | コマンドの loopback 宛てのトラフィックもプロキシ経由にする（既定では `localhost`、`127.0.0.1`、`::1` は `NO_PROXY` に入る） |
| `--with-token` | オフ | API token を `PEELING_MACHINE_API_TOKEN` としてコマンドに渡す |
| `--summary` | オン | stderr にサマリー行を出力する |

`--` は `record` のフラグの終わりを示します。コマンドが `-` で始まらない場合は省略できます。

| 終了コード | 意味 |
| --- | --- |
| コマンドの終了コード | コマンドが実行された。シグナルで終了したコマンドは `128 + signal` になる |
| `125` | `record` 自体が失敗した: 不正なフラグ、バインドできなかったポート、またはコマンドが成功した後に HAR を書き出せなかった |
| `126` | コマンドは見つかったが実行できなかった |
| `127` | コマンドが見つからなかった |

ターミナルで入力した `Ctrl-C` はすでにコマンドに届いているので、`record` が二重に送ることはありません。Windows でもコマンドに届きます。Windows でコンソールウィンドウを閉じた場合も HAR は書き出されます。Windows が与える猶予は約 5 秒なので、`record` はコマンドに少しだけ時間を与えてから終了させます（[Windows での停止](#windows-での停止)）。コマンドが起動するコンテナ（`docker run`、Testcontainers）は変数を引き継ぎません。[`docs/ci.md`](../../ci.md#capturing-what-the-command-does-in-containers-it-starts) を参照してください。

## 長時間動くインスタンス

トラフィックが 1 つのコマンドのものではない場合（サービス、ジョブの複数のステップ）は、停止を指示されるまで動き続けるインスタンスを実行します。

```bash
# A long-running instance on free ports: the address file appears once it listens
peeling-machine run --ephemeral-ca --proxy-addr 127.0.0.1:0 --api-addr 127.0.0.1:0 \
  --addr-file pm.json --har traffic.har --summary &
until [ -s pm.json ]; do sleep 0.2; done
eval "$(peeling-machine env --addr-file pm.json)"   # route this shell through it
./integration-tests.sh
kill -TERM %1                                       # finishes in-flight requests, writes traffic.har
```

- ポート `0` は空いているポートを選びます。**アドレスファイル**（`--addr-file`）には、選ばれたポートが URL、CA のパス、プロセス ID とともに記載されます。token は決して含まれません。`--addr-file -` を指定すると、代わりに stdout に 1 行の JSON として出力します。形式: [`docs/ci.md`](../../ci.md#the-address-file)。強制終了されたインスタンスはこのファイルを削除できないため、すでに存在しないインスタンスを指していることがあります。信頼する前に、その `pid` がまだ動いているか確認するか、`peeling-machine env --addr-file` にプロキシへの接続を確かめさせてください。同じ `--addr-file` で次に起動すると、ファイルは置き換えられます。
- `SIGTERM` / `SIGINT` を受けると、処理中のリクエストは完了し（最大 5 秒）、アイドル状態のトンネルは閉じられ、開いているストリームは切断されて切断として記録され（`cut: the proxy shut down`）、その後 HAR が書き出され、サマリーが出力され、ストアが閉じられます。アドレスファイルと一時 CA のディレクトリは最後に削除されます。

### Windows での停止

Windows には送るべき `SIGTERM` がありません。きれいに停止するには、インスタンスのコンソールで `Ctrl+C` を押すか、そのコンソールウィンドウを閉じます（その場合 Windows が与える猶予は約 5 秒なので、処理中のリクエストに与えられる時間は 5 秒ではなく 1 秒になります）。`Stop-Process`、`taskkill /F`、タスクマネージャーはプロセスを即座に終了させます。HAR は書き出されず、アドレスファイルも残ります。そうして残った一時 CA のディレクトリ（`%TEMP%\peeling-machine-ca-*`。CA の鍵と API token を含みます）は、次にいずれかのインスタンスが起動したときに削除されます。

インスタンスを起動するプログラムは、`--exit-on-stdin-close` を付け、stdin にパイプを渡して起動していれば、その標準入力を閉じることでインスタンスをきれいに停止できます。Node の場合:

```js
const { spawn } = require('node:child_process');
const pm = spawn('peeling-machine', ['run', '--har', 'traffic.har', '--exit-on-stdin-close'],
  { stdio: ['pipe', 'inherit', 'inherit'] });
// ... later: a clean stop, traffic.har is written
pm.stdin.end();
```

パイプに書き込まれた内容は無視され、インスタンスは入力の終わりで停止します。そのため、最初から終わりに達している stdin（`NUL`、`/dev/null`）では即座に停止します。このフラグはどのシステムでも使えます。VS Code 拡張機能は Windows でこの方法でインスタンスを停止します。

## 変数

`peeling-machine env` は、シェルや任意のプログラムを実行中のインスタンス経由にするための変数を出力します。`record` もコマンドに同じ変数を設定します。

```bash
eval "$(peeling-machine env)"                                 # sh, bash, zsh: the default instance
peeling-machine env --shell fish | source                     # fish
peeling-machine env --shell powershell | Invoke-Expression    # PowerShell
peeling-machine env --addr-file pm.json --shell dotenv >> "$GITHUB_ENV"
peeling-machine env --addr-file pm.json --shell json          # {"HTTP_PROXY": "...", ...}
eval "$(peeling-machine env --unset)"                         # remove them again
```

- **プロキシ:** `HTTP_PROXY`、`HTTPS_PROXY`、`ALL_PROXY` を大文字と小文字の両方で、すべて `http://` で設定します。`NODE_USE_ENV_PROXY=1`（Node 22.21+ / 24+）も設定します。
- **CA:** `NODE_EXTRA_CA_CERTS` と `DENO_CERT` は `ca.crt` を指します（ランタイム自身のルートに追加されます）。`SSL_CERT_FILE`、`REQUESTS_CA_BUNDLE`、`CURL_CA_BUNDLE`、`GIT_SSL_CAINFO`、`AWS_CA_BUNDLE`、`CARGO_HTTP_CAINFO` はトラストストアを置き換えるので、`ca-bundle.pem` を指します。これはシステムのルートにプロキシの CA を加えたもので、プロキシを通らずに到達するホストも引き続き検証できます。Windows では、ルートは証明書ストア（信頼されたルート証明機関とサードパーティのルート証明機関）から取得されます。
- **`NO_PROXY`:** あなた自身のエントリの後に `localhost,127.0.0.1,::1` が続きます（`--proxy-loopback` の場合を除く）。
- **Peeling Machine:** `PEELING_MACHINE_CA_DIR`、`PEELING_MACHINE_API_URL`。`PEELING_MACHINE_API_TOKEN` は `--with-token` を指定した場合のみです。

`env` はインスタンスを `--addr-file` から、なければ `--proxy-addr`、`--api-addr`、`--ca-dir`（`run` の既定値）から見つけます。プロキシのアドレスで何も待ち受けていない場合は失敗します（`--no-check` でこの確認を省略できます）。

macOS / Windows 上の Go と .NET、Java、22.21 より前の Node では、変数だけでは足りません。[`docs/ci.md`](../../ci.md#runtimes-that-need-more) を参照してください。すべての変数とそれを読むプログラム: [`docs/ci.md`](../../ci.md#the-variables)。

## コンテナイメージ

```bash
docker build -t peeling-machine .
docker run --rm --name pm -p 127.0.0.1:8080:8080 -p 127.0.0.1:9090:9090 peeling-machine
```

イメージは distroless で、root 以外のユーザーで実行されます。既定のコマンドはコンテナ内で `0.0.0.0:8080` / `:9090` で待ち受け、CA と token を `/data` に置き、`docker stop` で `/data/capture.har` を書き出します。イメージは公開されていないので、自分でビルドしてください。CA と HAR の取り出し方、CI のサービスコンテナとしての実行方法: [`docs/ci.md`](../../ci.md#container-image)。

## API をスクリプトから使う

GUI が行うことはすべて API ポートの API を通るので、スクリプトからも同じことができます。`/api/ca` と `/api/health` を除くすべての `/api/*` ルートには token が必要です。

```bash
TOKEN=$(peeling-machine api token)

# Search: 5xx from *.api.dev in the last hour, ten at a time
curl -H "Authorization: Bearer $TOKEN" \
  'http://127.0.0.1:9090/api/exchanges?host=*.api.dev&status_min=500&status_max=599&last_seconds=3600&limit=10'

# Follow new traffic live (Server-Sent Events):
curl -N -H "Authorization: Bearer $TOKEN" http://127.0.0.1:9090/api/stream

# ...including exchanges still in flight:
curl -N -H "Authorization: Bearer $TOKEN" 'http://127.0.0.1:9090/api/stream?live=1'
```

検索、リプレイ、ブレークポイント、書き換えルール、プロトコルデコーダー、HAR ファイルのエンドポイントと、そのパラメーターや応答は [`docs/api.md`](../../api.md) にあります。
