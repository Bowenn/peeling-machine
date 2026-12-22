# インストールと初回起動

<!-- i18n-source: docs/guide/en/01-install.md sha256:56b332856a56 -->
> [!NOTE]
> この文書は Claude が英語版から翻訳したものです。内容は英語の原文が優先されます：[docs/guide/en/01-install.md](../en/01-install.md)（バージョン `56b332856a56`、2026-12-21）。

この章では、Peeling Machine をインストールして（リリースのダウンロード、またはソースからのビルド）起動し、マシンに信頼させるまでを説明します。開く 2 つのポート、HTTPS の復号に使うルート証明書（CA）、各システムとブラウザでその CA を信頼する方法、そして再び削除する方法です。最後にすべてのコマンドラインフラグを載せています。

## リリースをダウンロードする

[GitHub Releases](https://github.com/Bowenn/peeling-machine/releases) の各リリースには、プラットフォームごとにアーカイブが 1 つあります。中のバイナリがアプリケーションのすべてで、GUI も含まれています。他にインストールするものはありません。

| システム | アーカイブ |
| --- | --- |
| macOS、Apple シリコン | `peeling-machine_<version>_darwin_arm64.tar.gz` |
| macOS、Intel | `peeling-machine_<version>_darwin_amd64.tar.gz` |
| Linux、x86-64 | `peeling-machine_<version>_linux_amd64.tar.gz` |
| Linux、ARM64 | `peeling-machine_<version>_linux_arm64.tar.gz` |
| Windows、x64 | `peeling-machine_<version>_windows_amd64.zip` |
| Windows、ARM64 | `peeling-machine_<version>_windows_arm64.zip` |

各アーカイブには、`peeling-machine` バイナリ（Windows では `peeling-machine.exe`）、短い `README.txt`、`LICENSE`、`THIRD_PARTY_NOTICES.txt`（バイナリに組み込まれた Go と JavaScript のコードのライセンス）が入っています。自分のアーカイブと `checksums.txt` を同じリリースからダウンロードしてください。

### ダウンロードを検証する

`checksums.txt` には、すべてのアーカイブの SHA-256 チェックサムが載っています。ダウンロードしたフォルダで:

```bash
# macOS
shasum -a 256 --ignore-missing -c checksums.txt

# Linux
sha256sum --ignore-missing -c checksums.txt
```

自分のアーカイブが `OK` と表示されれば問題ありません。Windows では PowerShell でチェックサムを表示し、`checksums.txt` のそのアーカイブの行と比べます:

```powershell
Get-FileHash .\peeling-machine_0.1.0_windows_amd64.zip -Algorithm SHA256
```

一致すれば、ダウンロードが完全で、リリースが公開したファイルそのものだとわかります。チェックサムは同じページから来ているので、誰がビルドしたかまでは証明できません。バイナリにはまだ署名がありません。

### PATH に置く

アーカイブの中にはフォルダがないので、フォルダを作ってそこに展開します。macOS と Linux では（自分のアーカイブ名に置き換えてください）:

```bash
mkdir peeling-machine && tar -xzf peeling-machine_0.1.0_darwin_arm64.tar.gz -C peeling-machine
mkdir -p ~/.local/bin && install -m 0755 peeling-machine/peeling-machine ~/.local/bin/
peeling-machine version
```

`~/.local/bin` がまだ `PATH` に入っていなければ、シェルのプロファイル（`~/.zshrc`、`~/.bashrc`）に `export PATH="$HOME/.local/bin:$PATH"` を追加するか、代わりに `sudo` で `/usr/local/bin` にインストールします。

Windows では zip を展開し（右クリック → **すべて展開**）、展開したフォルダで PowerShell を使います:

```powershell
$dir = "$env:LOCALAPPDATA\Programs\peeling-machine"
New-Item -ItemType Directory -Force $dir | Out-Null
Copy-Item .\peeling-machine.exe $dir
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$dir", "User")
```

新しい `Path` を読み込むために新しいターミナルを開き、`peeling-machine version` を実行します。バージョン、commit、ビルド日時が表示されます。

### macOS で署名なしのバイナリを許可する

リリースのバイナリは、まだ Apple による署名も公証もされていません。macOS はブラウザでダウンロードしたファイルを隔離（quarantine）としてマークし、検証できない隔離済みのバイナリの実行を拒否します（「“peeling-machine”にマルウェアが含まれていないことを Apple は検証できませんでした」）。このマークを一度削除します:

```bash
xattr -d com.apple.quarantine ~/.local/bin/peeling-machine
```

（`No such xattr` と出た場合はマークがなかったということです。たとえば `curl` でダウンロードしたアーカイブは隔離されません。）または一度実行してダイアログを閉じ、「システム設定」→ **プライバシーとセキュリティ** を開いて、`peeling-machine` についてのメッセージの横にある **このまま開く** をクリックします。次回の実行時に macOS がもう一度確認します。macOS 14 以前では、Finder でバイナリを Control キーを押しながらクリック → **開く** → **開く** でも同じことができます。

### Windows の SmartScreen

Windows は、インターネットからダウンロードした署名なしのプログラムを「Windows によって PC が保護されました」で止めることがあります。**詳細情報** をクリックし、**実行** をクリックします。このメッセージを避けるには、展開する前に zip のブロックを解除します。右クリック → **プロパティ** → **許可する** にチェック → **OK**、または PowerShell で:

```powershell
Unblock-File .\peeling-machine_0.1.0_windows_amd64.zip
```

## 必要なもの

リリースをダウンロードする代わりにソースからビルドする場合:

- Go 1.26.2 以降（`go.mod` のバージョン）。
- GUI（一度だけビルド）のために: Node 20.19+ または 22.12+ と [pnpm](https://pnpm.io)。

## ビルド

リポジトリのクローンから:

```bash
# Build the React GUI once (produces web/dist, which the Go binary embeds).
cd web && pnpm install && pnpm run build && cd ..

# Build the single self-contained Go binary.
go build ./...
```

GUI はバイナリに組み込まれるので、ビルド結果はファイル 1 つで、他にインストールするものはありません。GUI をビルドしなくてもバイナリは動きますが、ブラウザには GUI がビルドされていないことを示すページが表示されます。GUI をビルドするたびに Go バイナリもビルドし直して、新しいバンドルを取り込んでください。

`peeling-machine` を `PATH` に置くには（VS Code 拡張機能、MCP クライアント、このガイドのコマンドはそこにあることを前提にしています）:

```bash
go build -o ~/.local/bin/peeling-machine ./cmd/peeling-machine
```

リポジトリ内では、このガイドで `peeling-machine` と書いている箇所はすべて `go run ./cmd/peeling-machine` でも動きます。

## 初回起動

```bash
peeling-machine
```

2 つのポートを開きます。どちらも loopback（このマシンのみ）です。

| ポート | 内容 |
| --- | --- |
| `127.0.0.1:8080` | **プロキシ**: ブラウザ、ツール、アプリをここに向けます。同じポートで HTTP プロキシと SOCKS5 を話します |
| `127.0.0.1:9090` | **API と GUI**: ブラウザで `http://127.0.0.1:9090/` を開きます |

プロキシポートが GUI を提供することはなく、API ポートがプロキシとして動くこともありません。

初回起動時に `~/.peeling-machine`（または `--ca-dir` で指定したフォルダー）を作成し、次のものを置きます。

- `ca.crt` と `ca.key`: ルート CA。一度生成され、保持されます。
- `api-token`: スクリプトや他のデバイスが API に使う token（[API へのアクセス](11-security.md#api-へのアクセス)を参照）。

GUI を開きます。

```bash
open http://127.0.0.1:9090/        # macOS; xdg-open on Linux, start on Windows
```

貼り付ける token はありません。同じマシンのブラウザは、ページを開いたときにセッション cookie を受け取ります。

次に CA を信頼し（次の節）、プロキシ経由でトラフィックを送ります（[トラフィックのキャプチャ](02-capturing.md)）。

## CA を信頼する

HTTPS トラフィックを表示するために、Peeling Machine は独自のルート CA `Peeling Machine Root CA` で署名した証明書を使って復号します。クライアントがその証明書を受け入れるのは、その CA を信頼している場合だけです。**先に[ルート CA](11-security.md#ルート-ca) を読んでください:** この CA を信頼するデバイスは、このプロセスが任意のサイトに対して偽造した証明書を受け入れます。

CA ファイルの入手方法は 2 つあります。

- GUI では、ツールバーの **CA をダウンロード**。ダウンロードが始まる前に、CA で何ができるかを理解していることを 2 つのチェックボックスで確認します。
- コマンドラインでは、`peeling-machine ca export` が `ca.crt` のパスを表示します（stderr に `WARN:` バナーが出ます）:

  ```bash
  peeling-machine ca export
  ```

`http://127.0.0.1:9090/api/ca` は同じファイルを token なしで提供します。スクリプトやスマホ向けです。

どこにもインストールせず、1 つのコマンドだけで信頼することもできます。

```bash
curl --cacert "$(peeling-machine ca export)" -x http://127.0.0.1:8080 https://example.com/
```

スマホとタブレットについては[スマホとその他のデバイス](02-capturing.md#スマホとその他のデバイス)で説明しています。

### macOS

コマンドラインを使ってください。`.crt` をダブルクリックすると、キーチェーンアクセスのサイドバーで選択中のキーチェーンに読み込まれます。それが **iCloud** や **ローカル項目** だと、読み込みは `Error: -25294`（"The specified keychain could not be found"）で失敗します。

```bash
# All users (System keychain, asks for your admin password):
sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain ~/.peeling-machine/ca.crt

# Or only your user (login keychain, macOS shows a password prompt):
security add-trusted-cert -r trustRoot -k ~/Library/Keychains/login.keychain-db ~/.peeling-machine/ca.crt

# Verify: should report success, not CSSMERR_TP_NOT_TRUSTED
security verify-cert -c ~/.peeling-machine/ca.crt
```

GUI を使いたい場合: キーチェーンアクセスを開き、先にサイドバーで **ログイン** を選択します。次に「ファイル」→「項目を読み込む」を使い、読み込んだ証明書をダブルクリックして、「信頼」を **常に信頼** に設定します。

Safari、Chrome、Edge、ほとんどのコマンドラインツールはこのトラストストアを使います。Firefox は使いません（[Firefox](#firefox) を参照）。

### Windows

コマンドプロンプトで:

```bat
rem All users (run as Administrator):
certutil -addstore -f Root %USERPROFILE%\.peeling-machine\ca.crt

rem Or only your user:
certutil -user -addstore Root %USERPROFILE%\.peeling-machine\ca.crt
```

または `ca.crt` をダブルクリック → **証明書のインストール** → ストアを自分で選択 → **信頼されたルート証明機関**。Edge と Chrome はこのストアを使います。Firefox は使いません。

PowerShell から確認するには、Windows 標準の `curl.exe` を `--ssl-no-revoke` 付きで使います。

```powershell
curl.exe --ssl-no-revoke -x http://127.0.0.1:8080 https://example.com/
```

`curl.exe` は Windows の Schannel で証明書を検証し、その際にプロキシの証明書が持っていない失効情報も要求します。そのため `--ssl-no-revoke` を付けないと、CA を信頼していても終了コード 60 で失敗します。`curl` ではなく `curl.exe` と書いてください。Windows PowerShell 5 では `curl` は `Invoke-WebRequest` のエイリアスです。

### Linux

システムのストアで、ほとんどのコマンドラインツールが使います。

```bash
# Debian, Ubuntu
sudo cp ~/.peeling-machine/ca.crt /usr/local/share/ca-certificates/peeling-machine.crt
sudo update-ca-certificates

# RHEL, Fedora
sudo cp ~/.peeling-machine/ca.crt /etc/pki/ca-trust/source/anchors/peeling-machine.crt
sudo update-ca-trust
```

Linux の Chrome と Chromium は独自のストア（NSS）を持っています。`libnss3-tools` / `nss-tools` パッケージの `certutil` で、または Chrome の 設定 → プライバシーとセキュリティ → セキュリティ → 証明書の管理 で読み込みます。

```bash
certutil -d sql:$HOME/.pki/nssdb -A -t C,, -n "Peeling Machine Root CA" -i ~/.peeling-machine/ca.crt
```

### Firefox

Firefox はどのシステムでも独自の証明書ストアを持っています: 設定 → プライバシーとセキュリティ → 証明書 → 証明書を表示 → 認証局証明書 → インポート と進み、「この認証局によるウェブサイトの識別を信頼する」にチェックを入れます。macOS と Windows では、エンタープライズルートの設定（`security.enterprise_roots.enabled`）をオンにすると、Firefox は代わりにシステムのストアを使えます。

### 独自のトラストストアを持つプログラム

一部のランタイムはシステムのストアを無視するか、変数を必要とします: Node（`NODE_EXTRA_CA_CERTS`）、Python（`SSL_CERT_FILE`、`REQUESTS_CA_BUNDLE`）、Java（独自のトラストストア）、macOS / Windows 上の Go と .NET（システムのストアのみ）。`peeling-machine env` は実行中のインスタンスについてこれらの変数をすべて表示します。[変数](08-headless.md#変数)と[1 つのプログラムでだけ HTTPS が失敗する](11-security.md#1-つのプログラムでだけ-https-が失敗する)を参照してください。

## CA の削除

使い終わったら、インストールしたすべての場所から CA を削除してください。

| プラットフォーム | 方法 |
| --- | --- |
| macOS | `security delete-certificate -c "Peeling Machine Root CA"`（システムキーチェーンにインストールした場合は先頭に `sudo`）、またはキーチェーンアクセス → システム / ログイン → `Peeling Machine` の証明書を削除。[Apple のドキュメント](https://support.apple.com/guide/keychain-access/remove-a-certificate-kyca3004/mac) |
| Windows | `certmgr.msc` → 信頼されたルート証明機関 → 証明書 → 削除。[Microsoft のドキュメント](https://learn.microsoft.com/en-us/windows-hardware/drivers/install/trusted-root-certification-authorities-certificate-store) |
| Linux | `/usr/local/share/ca-certificates/`（Debian/Ubuntu）または `/etc/pki/ca-trust/source/anchors/`（RHEL/Fedora）から PEM を削除し、`update-ca-certificates` / `update-ca-trust` を実行。[Ubuntu のドキュメント](https://ubuntu.com/server/docs/security-trust-store) |
| iOS | 設定 → 一般 → VPN とデバイス管理 → プロファイルを削除。さらに 設定 → 一般 → 情報 → 証明書信頼設定 で完全な信頼をオフにします。[Apple のドキュメント](https://support.apple.com/guide/iphone/install-or-remove-configuration-profiles-iph6c493b19/ios) |
| Android | 設定 → セキュリティ → 暗号化と認証情報 → ユーザー認証情報 → 削除。[Google のドキュメント](https://support.google.com/pixelphone/answer/2844832) |
| Firefox | 設定 → プライバシーとセキュリティ → 証明書 → 証明書を表示 → 認証局証明書 → `Peeling Machine` を選択 → 削除または信頼しない |

新しい CA でやり直すには、Peeling Machine を停止し、CA フォルダーから `ca.crt` と `ca.key` を削除して再び起動し、新しい `ca.crt` をインストールします。

## フラグとサブコマンド

`peeling-machine --help` は `run` のフラグを表示し、`peeling-machine record --help`、`env --help`、`ca export --help`、`api token --help`、`mcp --help` は他のコマンドのフラグを表示します。

| フラグ | 既定値 | 用途 |
| --- | --- | --- |
| `--proxy-addr` | `127.0.0.1:8080` | プロキシの待ち受けアドレス。同じポートで HTTP プロキシと SOCKS5（ポート `0`: 空いているポート）。loopback 以外はオプトインで、`WARN:` が表示されます |
| `--api-addr` | `127.0.0.1:9090` | API、ライブストリーム、GUI の待ち受けアドレス。同じオプトインのルール |
| `--ca-dir` | `~/.peeling-machine` | ルート CA と API token（`api-token`）の置き場所 |
| `--buffer-size` | `1000` | `--store=ring` のときのキャプチャのリングサイズ |
| `--store` | `ring` | キャプチャの保存先: `ring`（メモリ内、終了時に消える）または `sqlite`（再起動をまたいで保持）。[ストレージ](07-storage.md#sqlite-に履歴を残す)を参照 |
| `--store-path` | `<ca-dir>/captures.db` | `--store=sqlite` の SQLite データベース。復号されたトラフィックを含みます |
| `--store-max-rows` | `100000` | `--store=sqlite`: 保持する通信の最大数。古いものから削除（`0`: 制限なし） |
| `--store-max-age` | `168h` | `--store=sqlite`: これより古い通信を削除（`0`: 永久に保持） |
| `--body-cap` | `1048576` | キャプチャのボディごとのバイト上限。ストリームのメッセージのバイト上限でもあります |
| `--message-cap` | `10000` | WebSocket / TCP / UDP の通信ごとに保持するメッセージ数（残りは数だけ数えます） |
| `--tls-passthrough` | *（なし）* | 復号せずに TLS をトンネルするホストの glob をカンマ区切りで指定（証明書をピン留めするアプリ）。例: `*.apple.com,pinned.example.com` |
| `--tls-passthrough-file` | *（なし）* | そうした glob を 1 行に 1 つ書いたファイル（`#` でコメント）。変更されると再読み込みされ、`--tls-passthrough` に追加されます |
| `--upstream-http` | *（なし）* | HTTP の上流プロキシを経由する（例: `http://user:pass@host:8080`） |
| `--upstream-socks5` | *（なし）* | SOCKS5 プロキシを経由する（例: `host:1080` または `socks5://user:pass@host:1080`） |
| `--proxies-config` | *（なし）* | ホストごとに上流を振り分ける JSON ルールファイル（[`docs/proxies.md`](../../proxies.md)）。上の 2 つのフラグより優先されます |
| `--hold-timeout` | `2m` | ブレークポイントの保留が、変更なしで解放されるまで待つ時間（ルールごとに設定することもできます） |
| `--keepalive-timeout` | `5m` | HTTP 接続（通常の接続、またはインターセプトした / 平文 HTTP のトンネル）を、新しいリクエストがないままこの時間が経つと閉じます（`0`：閉じない）。[アイドル接続と上限](02-capturing.md#アイドル接続と上限)を参照 |
| `--stream-idle-timeout` | `1h` | 生の TCP、TLS パススルー、WebSocket / アップグレードされた接続を、どちらの方向にもバイトがないままこの時間が経つと閉じます（`0`：閉じない） |
| `--max-udp-associations` | `32` | 同時に開ける SOCKS5 UDP アソシエーションの数。超えた分は拒否されます（`0`：無制限） |
| `--rewrites` | *（なし）* | JSON の書き換えルールファイル（[`docs/rewrites.md`](../../rewrites.md)）: ホットリロードされ、GUI や API での編集はここに保存され、最初の保存時に作成されます。指定しない場合、ルールはメモリ内にのみ存在します |
| `--protocols` | *（なし）* | 生の TCP ストリーム用の JSON プロトコルデコーダーファイル（[`docs/protocols.md`](../../protocols.md)）: ホットリロードされ、`PUT /api/protocols` はここに保存し、最初の保存時に作成されます。指定しない場合、デコーダーはメモリ内にのみ存在します |
| `--har` | *（なし）* | 終了時（`SIGTERM` / `SIGINT`。Windows では `Ctrl+C` またはコンソールを閉じたとき）に、キャプチャした HTTP と WebSocket の通信をこの HAR ファイルに書き出します。`0600`（Windows ではフォルダーのアクセス許可を継承）。[CI とヘッドレスでの利用](08-headless.md)を参照 |
| `--addr-file` | *（なし）* | 待ち受け開始後、バインドしたアドレスと CA のパスを JSON で書き出します（`-`: stdout に 1 行）。終了時に削除されます。ポート `0` と組み合わせると便利です |
| `--ephemeral-ca` | オフ | `--ca-dir` の代わりに、一時ディレクトリに新しい CA と API token を作り、終了時（強制終了された場合は次のインスタンスの起動時）に削除します |
| `--summary` | オフ | 終了時に、ステータスごとの件数を stderr に表示します |
| `--exit-on-stdin-close` | オフ | `run` のみ: 標準入力が終わりに達したとき、`SIGTERM` と同じようにきれいに停止します。インスタンスを起動したプログラムが、Windows でパイプを閉じて停止できるようにするためです（[Windows での停止](08-headless.md#windows-での停止)） |

| コマンド | 用途 |
| --- | --- |
| `peeling-machine [run] [flags]` | プロキシと API を起動します（`run` は省略可） |
| `peeling-machine record [flags] -- command [args…]` | 空いているポートでプロキシ経由でコマンドを実行し、終了時に HAR を書き出します。コマンドの終了コードで終了します（[コマンドを記録する](08-headless.md#コマンドを記録する)） |
| `peeling-machine env [--shell sh\|fish\|powershell\|dotenv\|json]` | 実行中のインスタンスについてプロキシと CA の変数を表示します（`eval "$(peeling-machine env)"`） |
| `peeling-machine ca export` | ルート CA のパスを表示します。stderr に `WARN:` バナーが出ます |
| `peeling-machine api token` | API token を表示します。必要なら作成します（curl、スクリプト、MCP サーバー用） |
| `peeling-machine api url` | 別のデバイスのブラウザ用に、token 付きの GUI のリンクを表示します |
| `peeling-machine version` | バージョン、commit、ビルド日時を表示します（`--version` も可） |
| `peeling-machine mcp` | 実行中のインスタンスに対する、AI エージェント向けの stdio 上の MCP サーバー。`--mcp-allow-write` を付けない限り読み取り専用です（[AI エージェント](10-mcp.md)） |

`ca` と `api` は `--ca-dir` を受け付けます。`api url` は `--api-addr` も受け付けます。
