---
title: "クライアントのペアリングとアップデート：1行のコマンドでインストール"
weight: 20
slug: client-pairing
source_hash: f2f4e567af02b26c57afb9d95002e04dfb62dead36c45e4afc6c975ba4eec33e
---
{{< toc >}}

ペアリングを使うと、1行のコマンドでクライアントをインストールできます。ペアリングコードを作成し、生成されたコマンドをデバイスで実行すると、インストーラーが正しいサーバーアドレス、フィンガープリント、認証情報で `rport` をセットアップします。同じサービスで、クライアントを安全にアップデートするためのスクリプトも提供されます。ホスト型Procyではペアリングは常に有効です。セルフホストのサーバーでは `rportd.conf` で有効にします。Webインターフェースでの手順については、[デバイスを追加する](/docs/devices/install-and-run-a-client/)をご覧ください。

![ペアリング：Web UIでコードを作成し、デバイスで1行のコマンドを実行すると、インストーラーがProcyクライアントをセットアップし、クライアントが接続します](/docs/images/procy-pairing.svg)

## ペアリングのしくみ {#how-pairing-works}

1. Webインターフェースがクライアントの認証情報を作成し、サーバーに預けます（`POST /pairing`）。サーバーは、ペアリングコードとLinux用・Windows用のコマンドを返します。
2. デバイスでは、コマンドが `<server>/pairing/<code>` をダウンロードします。サーバーは、認証情報、接続URL、サーバーのフィンガープリントを組み込んだインストーラーを返します。`curl` と `wget` 向けにはシェルスクリプト、`Invoke-WebRequest` 向けにはPowerShellスクリプトです。
3. インストーラーはクライアントのパッケージをダウンロードし、公開されているチェックサムと照合し、`rport.conf` を書き込み、サービスをインストールして起動します。その後、クライアントが接続します。

ホスト型Procyでは、サーバーのアドレスは `https://procy.sh` で、クライアントは `https://connect.procy.sh` に接続します。

### セキュリティ {#security}

- ペアリングコードがあれば、インストーラー内のクライアントの認証情報を入手できます。コードはランダムな20文字で、1回だけ使え、1時間で期限切れになります（セルフホストでは `code_ttl`）。
- コードはメモリ上に保持されます。セルフホストのサーバーでは、`rportd` を再起動すると、未使用のコードはすべて無効になります。
- コードの照会の失敗はIPアドレスごとにレート制限され、応答がキャッシュされることはありません。
- インストーラーは、チェックサムが一致しないパッケージを拒否します。

## ペアリングを有効にする（セルフホスト） {#enable-pairing-self-hosted}

`/etc/rport/rportd.conf` に `[pairing]` セクションを追加します。

```toml
[pairing]
  enabled = true
  ## コマンドで使うrportdの公開ベースURL。既定値は[api] base_url、
  ## それもない場合は各リクエストのスキームとホスト。
  url = "https://procy.example.com"
  ## インストーラーがクライアントのパッケージをダウンロードする場所。必須。
  downloads_url = "https://procy.example.com/downloads"
  ## コードの有効期間。既定値は1h。
  #code_ttl = "1h"
  ## コードは最初のダウンロード後に使えなくなります。期限切れまで再利用を許可するにはtrueにします。
  #allow_code_reuse = false
```

クライアントの接続先にするアドレスを `[server] url` に列挙します。最初のアドレスがWebインターフェースでの既定値になります。未指定アドレスとループバックアドレス（`0.0.0.0`、`127.0.0.1`、`localhost`）がクライアントに渡されることはありません。

```toml
[server]
  url = ["https://connect.example.com", "http://connect.example.com"]
```

`sudo systemctl restart rportd.service` でサーバーを再起動します。インストーラーには認証情報が含まれるので、`rportd` は[HTTPS](/docs/self-hosting/securing-rportd-with-https/)で提供してください。

ペアリングを有効にすると、`rportd` は次のルートを提供します。

| ルート | アクセス | 返すもの |
| --- | --- | --- |
| `POST /pairing` | APIの管理者 | ペアリングコードとLinux用・Windows用のコマンド |
| `GET /pairing/<code>` | コードを持つ人なら誰でも | インストーラー |
| `GET /pairing/update` | 誰でも | クライアントのアップデートスクリプト |

[ステータスAPI](/docs/api/)は `<url>/pairing` を `pairing_url` として報告するので、Webインターフェースは追加の設定なしでそれを見つけられます。

### クライアントのパッケージを提供する {#serve-the-client-packages}

インストーラーはGitHubからはダウンロードしません。クライアントのパッケージが、`downloads_url` の下に次の構成で置かれていることを前提とします。

```text
<downloads_url>/rport/stable/VERSION
<downloads_url>/rport/stable/SHA256SUMS
<downloads_url>/rport/stable/rport_linux_<arch>.tar.gz
<downloads_url>/rport/stable/rport_windows_x86_64.zip
```

`VERSION` にはバージョン番号が、`SHA256SUMS` にはアーカイブのチェックサムが入ります。`<arch>` は `uname -m` の出力で、`aarch64` は `arm64`、`armv6l`/`armv7l` は `armv6`/`armv7` とします。アーカイブは[リリースページ](https://github.com/pohcee/procy-server/releases/latest)から取得し、バージョンを除いた名前に変更してください。`-t`（unstable）オプション用には、同じ構成を `rport/unstable/` の下に公開します。Tacoscriptを提供するには、`<downloads_url>/tacoscript/stable/` の下に公開します。

静的なWebサーバーであれば何でも使えます。たとえば、`rportd` の `doc_root` の下のフォルダーでもかまいません。

### APIでコードを作成する {#create-a-code-through-the-api}

Webインターフェースを使わずにコードを作成できます。管理者と、サーバーが受け付けるクライアントの認証情報が必要です。認証情報は、たとえば[`/clients-auth` エンドポイント](/docs/self-hosting/client-authentication/)で用意します。

```shell
curl -s -u admin:$TOKEN https://procy.example.com/pairing \
  -H "Content-Type: application/json" \
  --data-raw '{
    "connect_url": "https://connect.example.com",
    "fingerprint": "<FINGERPRINT>",
    "client_id": "client7",
    "password": "<CLIENT_PASSWORD>"
  }'
```

応答には、`pairing_code`、`expires`、および `installers.linux` と `installers.windows` のコマンドが含まれます。フィンガープリントは **設定 → サーバー情報** に表示されます。

## クライアントのアップデート {#updating-clients}

`GET /pairing/update` は、クライアントのアップデートスクリプトを返します。Linuxではrootとして、Windowsでは管理者として、デバイス上で、またはリモートコマンドとして実行します。最も簡単なのは、**スクリプトライブラリ** にある組み込みの項目 **Client update** を使う方法です。1台のデバイス、クライアントグループ、またはすべてのデバイスで実行できます。

Linuxで手動で行う場合：

```shell
curl -fsSL https://procy.sh/pairing/update -o rport-update.sh && sudo sh rport-update.sh -n -m
```

Windowsの場合：

```powershell
Invoke-WebRequest -UseBasicParsing https://procy.sh/pairing/update -OutFile rport-update.ps1
powershell -ExecutionPolicy Bypass -File .\rport-update.ps1 -m
```

セルフホストのサーバーでは、`https://procy.sh` の代わりに自分のサーバーのアドレスを使ってください。

[`procy`](/docs/devices/procy-on-a-device/) があるデバイスでは、`procy service update` でも同じことができます。デバイスのインストール元のサーバーからアップデートスクリプトをダウンロードし、**Client update** 項目と同じように実行します。

```shell
procy service update
procy service update --status
```

Windowsでは、ターミナルで `procy service update` を実行すると管理者権限を求められます。`procy` が登場する前にインストールされたデバイスでは、最初のアップデートまで `--server https://procy.sh`（または自分のサーバーのアドレス）を付けてください。ライブラリの項目と上記のコマンドは、そのまま引き続き使えます。

デバイスページでは、デバイス群の中で最も新しいクライアントと、ダウンロードサイトのstableチャネルで公開されているバージョン（`<downloads_url>/rport/stable/VERSION`。アップデートスクリプトがインストールするバージョンです）のうち、新しいほうよりも古いクライアントを、古いクライアントとして数えます。サーバーはこのファイルを10分ごとに読み込みます。

アップデートはスーパーバイザーの監視下で行われるので、失敗してもデバイスに到達できなくなることはありません。

1. スクリプトは最新のクライアントをダウンロードして `SHA256SUMS` と照合し、現在のプログラム、`rport.conf`、`procy`（インストーラーまたはアップデートが配置した場合）をバックアップします。接続や一時的なサーバーエラーで失敗したダウンロードは、合計で最大100秒間再試行されます。ファイルがない場合やチェックサムが一致しない場合は、アップデートはすぐに終了し、クライアントは変更されないまま動作を続けます。
2. クライアントとは別に起動されたスーパーバイザー（Linuxでは `systemd-run` のユニット、WindowsではSYSTEMとして実行されるタスク）が、クライアントを停止し、新しいバージョンをインストールして、再び起動します。新しいパッケージに `procy` が含まれている場合、スーパーバイザーは同じ手順でそれをクライアントの隣（`/usr/local/bin/procy`、`C:\Program Files\rport\procy.exe`）にインストールします。ただし、同じ名前の別のプログラムがすでにある場合は除きます。
3. 新しいクライアントは、120秒以内にサーバーに接続し、その後さらに20秒間動作し続ける必要があります。そうならなかった場合、スーパーバイザーは以前のプログラムと設定を復元し、クライアントを再起動します。以前の `procy` も復元し、もともと `procy` がなかったデバイスでは削除します。

リモートコマンドとして実行した場合、スクリプトはスーパーバイザーが起動した時点で終了し、クライアントは数秒後に再起動します。結果は、Linuxでは `/var/lib/rport-update/status.json`、Windowsでは `C:\Program Files\rport\update\status.json` に、`update.log` とともに記録されます。Windowsでは、アプリケーションのイベントログ（ソース `rport-update`）にも記録されます。`status` は `success`、`rolled_back`、`rollback_failed` のいずれかです。`procy service update --status` でも同じ結果が表示され、その終了コードでそれぞれを区別できます（[終了コード](/docs/devices/procy-on-a-device/#exit-codes)をご覧ください）。

unstableチャネルには `-t` を使います。特定のパッケージをインストールするには、Linuxでは `-z <url or file>`（`tar.gz`、`deb`、`rpm`。チェックするには `PKG_SHA256` を設定します）、Windowsでは `-pkgUrl <url or file>` を指定します。すべてのオプションを確認するには、スクリプトを `-h` 付きで実行してください。

{{< hint type=note >}}
Windows 11およびServer 2022より前のWindowsでは、TLS 1.3を使えません。そのようなデバイスがあるセルフホストのサーバーでは、`[api]` の `tls_min` を既定値の `"1.2"` のままにしてください。`"1.3"` にすると、それらのデバイスはインストーラー、アップデートスクリプト、クライアントをダウンロードできません。
{{< /hint >}}

## クライアントを新しいサーバーアドレスに移行する（セルフホスト） {#moving-clients-to-a-new-server-address-self-hosted}

クライアントは `rport.conf` の `server` に接続し、そこに到達できない場合は `fallback_servers` を試します。ドメインの変更後などにクライアントを新しいアドレスに移行するには、すべてのクライアントが移行するまで古いアドレスを使える状態にしておきます。

1. 新しい名前をサーバーに向け、`rportd.conf` の `[server] url` に、クライアントが最初に使うべきものから順に列挙します。それ以外はクライアントのフォールバックサーバーになります。

   ```toml
   [server]
     url = ["http://connect.example.com", "http://eu.connect.example.com"]
   ```

   `rportd` を再起動します。新しいインストールコマンドでは最初のURLが使われるようになります。
2. 組み込みのライブラリ項目 **Switch server** を、まずいくつかのテスト用クライアントで、次に残りのクライアントで実行します。これは `[client]` セクションの `server` と `fallback_servers` だけを変更し、アップデートと同じスーパーバイザーのもとでクライアントを再起動します。クライアントが2分以内に再接続しない場合は、以前の `rport.conf` が復元されます。結果は同じ `status.json` に記録されます。
3. 進行状況を確認します。各デバイスには、接続に使ったホスト名が表示されます。デバイスの概要タブの **接続先サーバー**、APIでは `connected_host` です。

   ```text
   GET /api/v1/clients?fields[clients]=id,name,connected_host,disconnected_at
   ```

   クライアントの `connected_host` が新しい名前のいずれかになっていれば、移行は完了です。`connected_host` が空の場合は、サーバーが記録を始めてからクライアントが接続していないことを意味するので、移行していないものとして数えてください。オフラインのクライアントは、オンラインに戻って切り替えられるまで、最後に接続したときの名前のままです。
4. すべてのクライアントに新しい名前が表示され、さらに、めったにオンラインにならないデバイスのための猶予期間が過ぎるまでは、古い名前をサーバーに向けたままにしておきます。
