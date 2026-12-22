# トラフィックのキャプチャ

<!-- i18n-source: docs/guide/en/02-capturing.md sha256:014b79fde244 -->
> [!NOTE]
> この文書は Claude が英語版から翻訳したものです。内容は英語の原文が優先されます：[docs/guide/en/02-capturing.md](../en/02-capturing.md)（バージョン `014b79fde244`、2026-12-21）。

Peeling Machine に見えるのは、プロキシポート `127.0.0.1:8080` を通して送ったものです。この章では、コマンドラインツール、ブラウザ、アプリ、スマホをそこへ向ける方法、HTTP 以外に記録するトラフィックの種類、証明書をピン留めするアプリをそのまま通す方法、別のプロキシの背後に連結する方法を説明します。

HTTPS トラフィックには、先に CA を信頼しておく必要があります: [CA を信頼する](01-install.md#ca-を信頼する)を参照してください。

## コマンドラインツール

```bash
# Plain HTTP
curl -x http://127.0.0.1:8080 http://example.com/

# HTTPS (after trusting the CA, or pass --cacert)
curl --cacert "$(peeling-machine ca export)" \
     -x http://127.0.0.1:8080 https://example.com/
```

ほとんどのツールは環境変数からプロキシを読み取ります。`peeling-machine env` は実行中のインスタンスについてそれらを表示し、ツールが CA も信頼するように CA の変数（`NODE_EXTRA_CA_CERTS`、`SSL_CERT_FILE`、`REQUESTS_CA_BUNDLE` など）も含めます。

```bash
eval "$(peeling-machine env)"          # this shell now goes through the proxy
curl https://example.com/
eval "$(peeling-machine env --unset)"  # and back
```

`--shell fish`、`powershell`、`dotenv`、`json` は別の構文で表示します。新しいインスタンスを通して 1 つのコマンドを実行し、その動作を HAR ファイルに残すには、`peeling-machine record` を使います: [CI とヘッドレスでの利用](08-headless.md)を参照してください。

## ブラウザ

ブラウザ（またはシステム）の HTTP と HTTPS のプロキシを `127.0.0.1`、ポート `8080` に設定し、CA を信頼します（[CA を信頼する](01-install.md#ca-を信頼する)）。Firefox は独自のプロキシ設定（設定 → ネットワーク設定）と独自の証明書ストアを持っています。Chrome と Edge はシステムのプロキシ設定を使うか、コマンドラインで `--proxy-server=127.0.0.1:8080` を受け付けます。

これでブラウザからのリクエストが、発生したそばから GUI に表示されます（[通信を読む](03-reading.md)）。

## SOCKS5

同じポートは SOCKS5 プロキシでもあります。最初のバイトが `0x05`（SOCKS のバージョン）の接続は SOCKS5、それ以外は HTTP です。そのため SOCKS しか知らないアプリやツールも、同じ `127.0.0.1:8080` を同じ loopback の既定のまま使えます。

```bash
curl --cacert ~/.peeling-machine/ca.crt --socks5-hostname 127.0.0.1:8080 https://example.com/
```

他の例: `ssh -o ProxyCommand='nc -X 5 -x 127.0.0.1:8080 %h %p'`、`ALL_PROXY=socks5h://127.0.0.1:8080`、多くのモバイルアプリの SOCKS 設定。HTTP 側と同じく、提供するのは「認証なし」だけです。

## 記録されるもの

ポートを通るリクエスト、レスポンス、ストリーム、データグラムはすべて、GUI で 1 つの**通信**になります。種類は 4 つあります。

- **http**: HTTP リクエストとそのレスポンス。ヘッダーとボディを含みます。平文の HTTP、HTTPS（CA で復号）、トンネル内の平文の HTTP。
- **ws**: WebSocket（`ws://`、`wss://`、以下のどの経路でも）: ハンドシェイクとすべてのフレーム。フラグメントは再構成し、マスクを外し、`permessage-deflate` が有効なら展開します。ソケットが閉じるまで通信は進行中のままです。
- **tcp**: 生の TCP ストリーム。SOCKS5 の `CONNECT` や HTTP の `CONNECT` トンネルは、クライアントが最初に送るものによって振り分けられます。TLS の ClientHello は HTTPS として復号し、平文の HTTP リクエストは HTTP の経路（書き換えルールとブレークポイントを含む）を通り、それ以外、または 0.5 秒以内に何も来ない場合（SMTP や MySQL のようにサーバーが先に話すプロトコル）は tcp の通信になります。そのまま転送され、読み取りごとにメッセージとして記録されます。
- **udp**: SOCKS5 の `UDP ASSOCIATE` がデータグラムを中継します。宛先ごとに 1 つの udp の通信になり、そのメッセージは双方向のデータグラムです。トラフィックのないまま 1 分経つか、クライアントがアソシエーションを切ると終了します。UDP は直接接続のみで、上流プロキシは通りません。同時に開けるアソシエーションは `--max-udp-associations` 個までです（[アイドル接続と上限](#アイドル接続と上限)）。

```bash
# A raw TCP stream (here an echo server) and a server-first protocol through SOCKS5
printf 'hello\n' | nc -X 5 -x 127.0.0.1:8080 echo.example 7
nc -X 5 -x 127.0.0.1:8080 smtp.example 25
```

転送されるものが切り詰められたり変更されたりすることは決してありません。上限があるのはキャプチャしたコピーだけです。ボディは `--body-cap` バイトまで（既定は 1 MiB、それより長ければ `truncated` と表示）、ストリームは `--message-cap` メッセージと `--body-cap` バイトまでです。件数は常にすべてを数えます。Server-Sent Events、ロングポーリング、大きなダウンロードは、上限に関係なく届いたそばからクライアントに渡ります。

GUI でのストリームの読み方は[ストリーム](03-reading.md#ストリーム)で説明しています。

## アイドル接続と上限

誰も使っていない接続は閉じられるので、デバイスが忘れた接続がいつまでも開いたままになることはありません。これはプロキシを[ネットワークに公開](#スマホとその他のデバイス)したときに特に重要です。

- `--keepalive-timeout`（既定 5 分）：次のリクエストを待っている HTTP 接続。キープアライブ中の通常のプロキシ接続でも、HTTPS や平文 HTTP を運ぶトンネルでも同じです。処理中のリクエストは、どれだけ長くかかってもアイドルにはなりません。ロングポーリング、server-sent events、遅いダウンロードは影響を受けません。クライアントは自分で接続し直します。
- `--stream-idle-timeout`（既定 1 時間）：生の TCP ストリーム、TLS パススルーのトンネル、WebSocket やその他のアップグレードされた接続が、どちらの方向にもバイトが流れないままこの時間が経つと閉じられます。どちらかの方向に通信があれば開いたままなので、まだ流れているストリームが切られることはありません。通信はエラー `closed: idle timeout: no bytes either way for 1h0m0s` で終わります。
- `--max-udp-associations`（既定 32）：同時に開いている SOCKS5 の `UDP ASSOCIATE` の数で、すべてのクライアントの合計です。それを超えるものは、どれかが終わるまで SOCKS5 の失敗応答で拒否されます。

`0` でそれぞれを無効にできます。

```bash
# Quiet WebSockets that must survive a lunch break; keep-alive connections never closed
peeling-machine --stream-idle-timeout 3h --keepalive-timeout 0
```

## TLS パススルー

一部のアプリは証明書をピン留めしていて、プロキシの証明書を拒否します。そうしたホストをパススルーリストに入れると、復号せずにトンネルされます。

```bash
peeling-machine --tls-passthrough '*.apple.com,pinned.example.com'

# or a file, one glob per line ('#' comments), reloaded when it changes; adds to --tls-passthrough
peeling-machine --tls-passthrough-file ~/.peeling-machine/passthrough.txt
```

glob はトンネルのホストと TLS の SNI に対して照合されます。そうした接続は、SNI とバイト数だけを持つ tcp の通信として表示されます。

## スマホとその他のデバイス

両方のポートは loopback でのみ待ち受けるため、既定では他のデバイスから到達できません。スマホのトラフィックをキャプチャするには、明示的に LAN にバインドします。

```bash
peeling-machine --proxy-addr 0.0.0.0:8080 --api-addr 0.0.0.0:9090
```

起動時に、ポートごとの `WARN:`、ペアリングページのアドレス、そしてターミナルでは LAN アドレスごとに GUI のリンク（`http://192.168.1.5:9090/?token=…` のような形）が表示されます（stderr がターミナルでない場合は、ログに token が残ってしまうため、代わりに `peeling-machine api url` を案内します）。

これを行う前に[共有ネットワークでは](11-security.md#共有ネットワークでは)を読んでください。プロキシポートが、ネットワーク上の誰にとってもオープンプロキシになります。

### ペアリングページ

GUI のツールバーの **スマホとペアリング** をクリックするか、このコンピューターで `http://127.0.0.1:9090/pair` を開きます。GUI のバンドルがなくても動作し、GUI と同じアクセス権（このマシンからは自由、他のデバイスからは token）が必要で、設定は何も変更しません。ポートがまだ loopback にある間は、代わりに上のコマンドを表示します。そうでなければ次のものを表示します。

- スマホのカメラ用の QR コード。スマホで `http://<your-ip>:9090/setup` を開きます。ネットワークインターフェースが複数ある場合は、スマホと同じネットワークのアドレスを選んでください。
- スマホの Wi-Fi 設定に入力するプロキシサーバーとポート。
- CA の SHA-256 フィンガープリント。スマホ上の表示や `openssl x509 -noout -fingerprint -sha256 -in ~/.peeling-machine/ca.crt` と比較するためのものです。
- iOS、Android、デスクトップブラウザの手順と、LAN のオプトインで何が公開されるか。

`/setup` はスマホ用のページです: CA のダウンロード、そのフィンガープリント、iOS と Android の手順、入力するプロキシ。スマホはまだ token を持っていないので token は不要で、`/api/ca` とオープンなプロキシポートがすでに明かしている以上のものは何も表示しません（token も、トラフィックも、あなたのアドレスの一覧もありません）。スマホのプロキシを設定する前でも後でも動作します。

### 手動で

スマホで:

1. `http://<your-ip>:9090/api/ca`（token 不要）から CA をダウンロードしてインストールします。先に[ルート CA](11-security.md#ルート-ca) を読んでください。
   - **iOS:** Safari で開いてダウンロードを許可し、設定 → 一般 → VPN とデバイス管理 → プロファイルをインストール、続いて 設定 → 一般 → 情報 → 証明書信頼設定 → 完全な信頼をオンにします。最後の手順を省くと HTTPS は失敗したままです。
   - **Android:** 設定 → セキュリティとプライバシー → その他のセキュリティ設定 → 暗号化と認証情報 → 証明書のインストール → CA 証明書 → ダウンロードした `peeling-machine-ca.crt` を選択（メニューはメーカーによって異なります。設定で「CA 証明書」を検索してください）。Android 7 以降、アプリはネットワークセキュリティ構成で許可している場合にのみ、ユーザーがインストールした CA を信頼します。Chrome と、オプトインしたデバッグビルド（`<debug-overrides>` に `<certificates src="user"/>`）は動作しますが、他のほとんどのアプリは動作せず、証明書をピン留めしているものもあります。動作し続ける必要があるホストには [TLS パススルー](#tls-パススルー)を使ってください。Firefox for Android は独自のストアを持っています。
2. Wi-Fi の HTTP プロキシを、コンピューターの LAN アドレス、ポート `8080`、認証なしに設定します。
3. スマホで GUI を使うには、`peeling-machine api url --api-addr <your-ip>:9090` を実行し、そのリンクをスマホで一度開きます。token はセッション cookie に交換され、URL から消えます。Peeling Machine を再起動したら、もう一度リンクを開いてください。開かないと、スマホには「トークンが必要です」のページが表示されます。ペアリングページが token を表示しないのは意図的です。

`/api/ca` は `application/x-x509-ca-cert`（`peeling-machine-ca.crt` という名前の PEM ファイル）として提供されます。これは iOS がプロファイルとしてのインストールを提案し、Android の証明書インストーラーが受け付けるタイプです。

使い終わったら、プロセスを停止するか既定のアドレスで起動し直し、スマホから CA を削除してください（[CA の削除](01-install.md#ca-の削除)）。

## 別のプロキシを経由する

既定では Peeling Machine はサーバーに直接接続します。上流へのトラフィックを別のプロキシ（社内の HTTP プロキシ、SOCKS5 トンネル）経由で送るには、次のどちらか 1 つだけを指定します。

```bash
# HTTP (or HTTPS) upstream proxy. Basic auth in the URL becomes Proxy-Authorization.
peeling-machine --upstream-http=http://user:pass@corp-proxy.local:8080

# SOCKS5 upstream. Accepts bare host:port or a full socks5:// URL.
peeling-machine --upstream-socks5=socks5://user:pass@127.0.0.1:1080
```

両方を指定すると `--upstream-http` が優先され、警告がログに出ます。選択された上流は、認証情報をマスクした状態で起動時にログに出ます。

### ホストごとのルール

より細かく制御するには、ホストの glob を上流に対応づける JSON ファイルを `--proxies-config` で指定します。

```json
{
  "rules": [
    { "match": { "host": "*.corp.internal" }, "via": "http://corp-proxy:8080" },
    { "match": { "host": "api.example.com" }, "via": "direct" },
    { "match": { "host": "*" },                "via": "socks5://127.0.0.1:1080" }
  ]
}
```

ルールは上から順に評価され、最初に一致したものが使われます。ファイルの編集は再起動なしで数秒以内に反映されます。壊れた編集をした場合は、前のルールが使われ続けます。このファイルは `--upstream-http` と `--upstream-socks5` より優先されます。完全なスキーマ: [`docs/proxies.md`](../../proxies.md)。

SOCKS5 経由かどうかにかかわらず、すべての宛先も、リプレイも、同じ上流の連結を通ります。クライアントはプロキシ経由で Peeling Machine 自身のポートに到達できず、別のマシンのクライアントはこのマシンの loopback に到達できません（[API へのアクセス](11-security.md#api-へのアクセス)）。
