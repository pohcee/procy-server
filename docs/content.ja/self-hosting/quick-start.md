---
title: 'クイックスタート：Procyサーバーを自分でインストールする'
weight: 10
slug: quick-start
source_hash: 41385600a792bab695279d4bc236f052f08d0d17d9ee54b4dfc702a0c52d9b2a
---

{{< toc >}}

ご自身のマシンにProcyサーバー（`rportd`）をインストールし、最初のクライアント（`rport`）を手動で接続します。このページはセルフホスト向けです。サーバーを運用したくない場合は、ホスト型Procyを使ってください。[procy.sh](https://procy.sh)で私たちが運用しており、[登録](/docs/hosted/getting-started/)から始められます。

一度手動で行うと、裏側で何が起きているかが分かります。その後は通常、Web UIから[ペアリング](/docs/devices/client-pairing/)でクライアントを追加します。

![クイックスタート：サーバーをインストールし、起動してフィンガープリントをコピーし、クライアントを接続して、トンネル経由でSSH接続する](/docs/images/procy-quick-start.svg)

## バイナリを入手する {#get-the-binaries}

[最新のリリース](https://github.com/pohcee/procy-server/releases/latest)からダウンロードします。

* サーバー: `rportd_<version>_linux_x86_64.tar.gz`
* クライアント: さまざまなアーキテクチャ向けのLinux、macOS、FreeBSD用の `tar.gz` アーカイブ、Windows用の `zip` と `msi`、そしてDEBとRPMのパッケージ。

ソースからビルドするには、`make build` を実行します。カレントディレクトリに `rport` と `rportd` のバイナリができます。

以下のコマンドは、まず最新のバージョンを調べます。

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
```

## インストールせずに試す {#try-it-without-installing}

Procyの動作を確かめるには、特権のない任意のアカウントからサーバーを実行します。

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rportd_${VERSION}_linux_x86_64.tar.gz"
tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz rportd
KEY=$(openssl rand -hex 18)
CLIENT_PASSWORD=$(openssl rand -hex 12)
./rportd --log-level info --data-dir /var/tmp/ --key $KEY --auth client1:$CLIENT_PASSWORD
```

`rportd` はポート8080でクライアントからの接続を待ち受け、フィンガープリントを `/var/tmp/rportd-fingerprint.txt` に書き込みます。クライアントは、このフィンガープリントで、接続先がご自身のサーバーであることを確認します。

別のマシンでクライアントを接続し、サーバーのポート2222をクライアントのポート22に割り当てます。

```shell
./rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> <SERVER_IP>:8080 2222:22
```

これで、`ssh -p 2222 <SERVER_IP>` でクライアントに接続できます。サーバーのポートを省略すると（`./rport ... 22`）、サーバーが空いているポートを選びます。`./rportd --help` と `./rport --help` で、すべてのオプションを一覧表示できます。

## サーバーをインストールする {#install-the-server}

公開インターネット上の、できればDNS名を持つマシンを使ってください。以下では `procy.example.com` と呼びます。

{{< hint type=caution >}}
**サーバーをrootで実行しないでください。** root権限は必要なく、`rportd` は `allow_root` を設定しない限りrootでの起動を拒否します。特権のないユーザー、通常は `rport` を使ってください。
{{< /hint >}}

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rportd_${VERSION}_linux_x86_64.tar.gz"
sudo tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rportd
sudo useradd -d /var/lib/rport -m -U -r -s /bin/false rport
sudo mkdir /etc/rport/ /var/log/rport/
sudo chown rport /var/log/rport/
sudo tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz -C /etc/rport/ rportd.example.conf
sudo cp /etc/rport/rportd.example.conf /etc/rport/rportd.conf
```

### 独自のシークレットを設定する {#set-your-own-secrets}

`rportd` は、`rportd.example.conf` のプレースホルダーとサンプル値（`<YOUR_SEED>`、`<YOUR_SECRET>`、`admin:foobaz`、`clientAuth1:1234`）では起動を拒否します。`/etc/rport/rportd.conf` を開いて、次を設定してください。

* `[server]` の `key_seed`: サーバーの鍵ペアの元になるランダムな文字列。クライアントは、そこから得られるフィンガープリントを固定して使うため、この値は保管し、決して変更しないでください。
* `[server]` のクライアントの認証情報。たとえば `auth = "client1:<a strong password>"`。クライアントごとの認証情報については、[クライアント認証](/docs/self-hosting/client-authentication/)を参照してください。
* `[api]` のAPIの認証情報。たとえば `auth = "admin:<a strong password>"`。設定例ではAPIがポート3000で有効になっており、`rportd` は認証なしではAPIを起動しません。複数のユーザーについては、[APIの認証](/docs/api-and-cli/api-authentication/)を参照してください。

`key_seed` をコマンドラインで設定するには:

```shell
KEY_SEED=$(openssl rand -hex 18)
sudo sed -i "s/key_seed = .*/key_seed = \"${KEY_SEED}\"/g" /etc/rport/rportd.conf
```

`jwt_secret` は空のままにしてください。`rportd` が初回の起動時にシークレットを生成し、データディレクトリに `rportd-jwt-secret.txt` として保存するため、再起動してもログインが維持されます。

### 起動することを確認する {#check-that-it-starts}

`rport` ユーザーとして、サーバーをフォアグラウンドで起動します。

```shell
sudo -u rport rportd -c /etc/rport/rportd.conf --log-level info
```

`tail -f /var/log/rport/rportd.log` でログを確認し、`/var/lib/rport/rportd-fingerprint.txt` からフィンガープリントをコピーしてください。クライアントに必要です。

### systemdで動かす {#run-it-with-systemd}

`rportd` を停止し、サービスとして登録します。

```shell
sudo rportd --service install --service-user rport --config /etc/rport/rportd.conf
sudo systemctl enable --now rportd
```

これで `/etc/systemd/system/rportd.service` が作成されます。

{{< hint type=note title="接続は暗号化されていますか？" >}}
常に暗号化されています。クライアントは、サーバーのECDSA鍵ペアを使い、HTTPの中のSSHでサーバーと通信します。フィンガープリントにより、クライアントはご自身のサーバーにだけ接続します。フィンガープリントがなければ、中間者がサーバーになりすまし、トンネルを乗っ取ることができてしまいます。前段にTLSリバースプロキシを置くと、SSH over HTTPSになります。
{{< /hint >}}

## クライアントを接続する {#connect-a-client}

### コマンドラインで試す {#try-it-on-the-command-line}

クライアント（ここでは `client1.example.com`）に、バイナリをインストールします。

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_linux_x86_64.tar.gz"
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rport
```

`procy.example.com` のポート2222を、クライアントのポート22に転送します。

```shell
rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> --data-dir=/tmp \
  procy.example.com:8080 2222:0.0.0.0:22
```

サーバーのログに新しいトンネルが表示されます。これで、クライアントがファイアウォールの内側にあっても、`ssh -p 2222 procy.example.com` でクライアントに接続できます。

### Linuxのクライアントをsystemdで動かす {#run-a-linux-client-with-systemd}

```shell
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rport
sudo useradd -d /var/lib/rport -U -m -r -s /bin/false rport
sudo mkdir /etc/rport/ /var/log/rport/
sudo chown rport /var/log/rport/
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /etc/rport/ rport.example.conf
sudo cp /etc/rport/rport.example.conf /etc/rport/rport.conf
sudo rport --service install --service-user rport --config /etc/rport/rport.conf
```

`/etc/rport/rport.conf` を編集します。最小限の設定は次のとおりです。

```text
[client]
server = "procy.example.com:8080"
fingerprint = "<FINGERPRINT>"
auth = "client1:<CLIENT_PASSWORD>"
remotes = ['2222:22']
```

`remotes` は常設のトンネルを設定します。クライアントのポート22が、サーバーのポート2222になります。省略すると、トンネルなしで接続し、[必要に応じて](/docs/remote-access/on-demand-tunnels/)トンネルを開けます。

```shell
sudo systemctl enable --now rport
```

### Windowsのクライアントを動かす {#run-a-windows-client}

[最新のリリース](https://github.com/pohcee/procy-server/releases/latest)から `rport_<version>_windows_x86_64.zip` をダウンロードし、`C:\Program Files\rport` に展開します。`rport.example.conf` の名前を `rport.conf` に変更し、編集します。

```text
[client]
server = "procy.example.com:8080"
fingerprint = "<FINGERPRINT>"
auth = "client1:<CLIENT_PASSWORD>"
remotes = ['3300:3389']
```

これで、クライアントのポート3389（リモートデスクトップ）が、サーバーのポート3300で利用できるようになります。管理者権限のあるコマンドプロンプトでテストします。

```shell
cd "C:\Program Files\rport"
rport.exe -c rport.conf
```

エラーがなければ、`procy.example.com:3300` へのリモートデスクトップ接続を試してください。そのあと、CTRL-Cでクライアントを止め、サービスとして登録して起動します。

```shell
rport.exe --service install -c rport.conf
sc start rport
```

サービスは起動時に自動で開始します。これを変えるには、`sc config rport start=disabled` を実行します。

### その他のシステム {#other-systems}

macOSとその他のインストーラーについては、[クライアントのインストールと実行](/docs/devices/install-and-run-a-client/)を参照してください。

## 設定ファイル {#configuration-files}

どちらのプログラムも、`--config`（または `-c`）で指定した設定ファイルを読み込みます。コメント付きの例である[`rportd.example.conf`](https://github.com/pohcee/procy-server/blob/main/rportd.example.conf)と[`rport.example.conf`](https://github.com/pohcee/procy-server/blob/main/rport.example.conf)はリリースのアーカイブに含まれており、すべての設定が列挙されています。コマンドラインのオプションと環境変数は、設定ファイルより優先されます。

## アップグレード {#upgrades}

`rportd` を停止し、データディレクトリ（`/var/lib/rport`）を安全な場所にコピーしてから、新しいリリースをインストールして再び起動します。起動時にデータベースが移行されます。Postgresの場合は、代わりに[Postgresのアップグレード](/docs/self-hosting/postgres/#upgrades)に従ってください。

### 0.38から0.37に戻す {#going-back-from-038-to-037}

0.37は、0.38が移行したデータベースでは起動しません。0.38がインストールされている状態で、サーバーを停止し、データディレクトリをコピーして、データベースを0.37に戻します。

```shell
sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.37
```

そのあと0.37をインストールして起動します。[デスクトップの録画](/docs/remote-access/session-recording/#remote-desktops)は `recordings.db` から削除され、デスクトップの設定も削除されます。ターミナルの録画は残ります。デスクトップの録画の画像は、データディレクトリの `desktop-recordings`（または設定した `desktop_directory`）に残ります。削除するには、そのディレクトリを削除してください。0.37はリモートデスクトップを録画せずに開きます。

[録画されるリモートデスクトップ](/docs/remote-access/access-requests/#recorded-remote-desktop-only)の承認と、両方を対象とする承認は終了し、その申請は取り消されます。録画されるデスクトップ、またはその両方を許可していたクライアントグループは、0.37が知る最も狭い設定である、録画されるターミナルのみを許可するようになります。録画されるデスクトップのみのグループがある組織では、デバイスの承認と録画されるターミナルの承認も終了し、その申請は取り消されます。これは、デスクトップだけが許可されていた場所でターミナルを許可する承認が残らないようにするためです。改めて申請してもらってください。

### 0.36から0.35に戻す {#going-back-from-036-to-035}

0.35は、0.36が移行したデータベースでは起動しません。0.36がインストールされている状態で、サーバーを停止し、以下のようにデータディレクトリをコピーして、データベースを0.35に戻します。

```shell
sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

そのあと0.35をインストールして起動します。0.36にしかないものは失われます。[デバイス間トンネル](/docs/remote-access/tunnels-between-devices/)の2台目以降の入口デバイスと出口デバイス（各トンネルは最初のものを保持します）、[録画されるターミナルのみ](/docs/remote-access/access-requests/#recorded-terminal-only)を必須にするクライアントグループの設定とその承認、そして[エージェントのアクセス](/docs/automation/agent-access/)です。以前より多くを通す承認が残ることはありません。クライアントグループが録画されるターミナルのみを必須にしていた組織では、デバイスの有効な承認が終了し、エージェントの承認も終了します。改めて申請してもらってください。

さらに0.34まで戻すには、代わりに同じ方法でデータベースを0.34に戻します。

### 0.35から0.34に戻す {#going-back-from-035-to-034}

0.34は、0.35が移行したデータベースでは起動せず、`failed to open …: failed to migrate DB to the latest version: file does not exist` で停止します。0.35がインストールされている状態で、まずデータベースを戻します。

1. `[oidc]` に複数のプロバイダーが列挙されている場合は、[ロールバック](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster)の説明に従って、単一プロバイダーの設定に戻します。
2. サーバーを停止し、データディレクトリをコピーします。

   ```shell
   sudo systemctl stop rportd
   sudo cp -a /var/lib/rport /var/lib/rport.0.35
   ```

3. データベースを0.34に戻します。ファイルごとに1行が出力されます。

   ```shell
   sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
   ```

4. 0.34をインストールして起動します。

デバイス、ユーザーとそのセッション、クライアントグループ、デバイス間トンネルは残ります。0.35にしかないものは失われます。[アクセス申請](/docs/remote-access/access-requests/)とその設定、そしてほかのプロバイダーによるサインインです。0.34はターミナルを録画しません。`recordings.db` と `recording-modes.json` は使われないままデータディレクトリに残り、録画を必須にしている組織でも、録画なしでターミナルが使えます。

再び新しいバージョンに進むには、0.35をインストールして起動します。データベースが再び移行され、録画も戻ります。アクセス申請は設定し直してください。

## 次のステップ {#next-steps}

* [Web UI](/docs/self-hosting/web-ui/)をインストールし、[HTTPSを有効にします](/docs/self-hosting/securing-rportd-with-https/)。
* [サーバーのセキュリティを強化する](/docs/self-hosting/securing-the-server/)方法を読みます。
* クライアントをトンネルなしで待機させ、[オンデマンドでトンネル](/docs/remote-access/on-demand-tunnels/)を開きます。
* 複数のサーバーを運用する場合や、1台のサーバーで複数の組織を扱う場合は、[Postgres](/docs/self-hosting/postgres/)に移行します。
