---
title: "procyコマンドでデバイスに接続する（SSH・リモートデスクトップ・ポート転送）"
weight: 9
slug: connecting-with-procy
source_hash: 212a00994d2642fe41a39831ddeb4a0ba19bc4cbdd61aac0f6bdb8eb599cb69d
---
{{< toc >}}

`procy` コマンドは、あなたのサインインを使って、お使いのコンピューターをデバイス上のサービス（SSH、リモートデスクトップ、Webページ、データベース、任意のTCPポート）に接続します。そのためにProcyサーバーでポートが開かれることはなく、お使いのコンピューターに必要なのはProcyサーバーへの送信方向のHTTPS（ポート443）だけです。ホスト型Procyでもセルフホストのサーバーでも、Linux、macOS、Windowsで動作します。

```shell
procy ssh web-01                    # SSHセッション
procy rdp office-pc                 # リモートデスクトップアプリ
procy forward erp-gateway 11112     # デバイスのポートをlocalhost:11112で
```

## インストール {#install}

LinuxとmacOSのターミナルでは、次のコマンドを実行します（更新するときも同じコマンドを再実行します）。

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

macOSでは、足りないプログラムをインストーラーが自動で追加することはできません。`jq` などのプログラム名が表示されたら、それを（たとえばHomebrewで）インストールしてから、インストーラーをもう一度実行してください。

Windowsでは、PowerShellで次のコマンドを実行します（更新するときも同じコマンドを再実行します）。

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

次にサインインします。セルフホストの場合は、ご自身のサーバー名を指定してください。

```shell
procy login --host procy.sh
```

接続は、procy-cliに付属する小さなプログラムが行います。Windowsでは `procy.exe`、LinuxとmacOSでは `procy-drive` です。`procy-drive` は、初回に `procy` が自身のバージョンの[リリース](https://github.com/pohcee/procy-cli/releases)からダウンロードし、検証します。Linux（64ビットと32ビット、IntelとARM）、macOS（IntelとAppleシリコン）、Windowsで動作します。すべてのコマンドについては [procy-cli](/docs/api-and-cli/cli/) を参照してください。

Webインターフェースでトンネルを使う場合と同じく、**トンネル** 権限と、そのデバイスへのアクセス権が必要です。

`procy` は人が使うためのものです。倉庫の端末のように、`procy` を実行できない、またはサインインできないマシンには、[デバイス間トンネル](/docs/remote-access/tunnels-between-devices/)（ベータ版）を使ってください。

## ポートを転送する {#forward-a-port}

```shell
procy forward erp-gateway 11112
procy forward --local 8443 web-01 443
procy forward web-01 192.168.1.50:80
```

`procy forward DEVICE [HOST:]PORT` は、お使いのコンピューターの `localhost` だけ（`127.0.0.1` と `::1`）で待ち受け、そのポートへの接続を1つずつデバイスに渡します。デバイスのネットワーク上にある別のマシンに接続するには、ホストを指定します。指定しなければ、接続先はデバイス自身です。次のように表示されます。

```text
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
```

* ローカルのポートは、`--local` で別のポートを指定しない限り、デバイスのポートと同じです。そのポートが使用中なら、`procy` はその旨を表示して終了します。自動で別のポートを選ぶことはありません。
* Ctrl+Cを押すまで動作し続けます。アイドル時間の上限はありません。サインアウトしたとき、デバイスへのアクセス権を失ったとき、またはデバイスやその設定が接続を拒否したときに終了します。サーバーやデバイスが一時的に応答しなくなっても、待ち受けは続けます（[後述](#when-the-server-or-the-device-is-away-for-a-moment)）。
* お使いのプログラムの接続先を `localhost:11112` にしてください。

## SSH、ファイル、リモートデスクトップ {#ssh-files-and-remote-desktop}

以下のコマンドも同じ接続を使い、サーバーのポートは必要ありません。

```shell
procy ssh web-01
procy ssh web-01 "uptime"
procy scp ./backup.tar web-01:/tmp/
procy rsync ./site/ web-01:/var/www/site/
procy sshfs web-01:/home/admin ~/web-01
procy rdp office-pc
```

`procy rdp` は空いているローカルポートで待ち受け、そのポートに向けてリモートデスクトップアプリを開き、アプリが閉じられると終了します。

**Windowsでは**、`procy rdp`、`procy forward`、`procy clients` に追加のものは何も必要ありません。お使いのコンピューターにもデバイスにもSSHは不要です。WindowsのOpenSSHクライアントを使うのは `procy ssh` と `procy scp` だけです。OpenSSHクライアントがない場合は、追加の方法が表示されます（設定 → システム → オプション機能 → OpenSSHクライアント）。

`procy rsync` と `procy sshfs` はLinuxとmacOSで使えます。

## デバイスへ直接 {#straight-to-the-device}

通常、データはデバイスまで暗号化された状態でProcyサーバーを経由します。データをサーバーを介さずに、お使いのコンピューターからデバイスへ直接送ることもできます。暗号化には同じ鍵を使います。その場合、組織の転送量には含まれません。

```shell
procy scp --path direct-first backup.tar web-01:/srv/
procy --path direct forward web-01 8443
export PROCY_PATH=direct-first
```

| `--path` | 動作 |
| --- | --- |
| `relay` | Procyサーバーを経由します。 |
| `direct-first` | ネットワークが許す場合は直接、そうでなければサーバー経由です。 |
| `direct` | 直接のみです。直接つながらない場合、`procy` は遅くとも15秒後に終了コード5で終了します。 |

* `direct-first` では、最初の接続は直接の経路を最大4秒、最近デバイスに直接つながらなかった場合は1秒待ちます。失敗した後は、そのデバイスへの接続は2分間、直接を試さずにサーバーを経由します。
* `ssh`、`scp`、`rsync`、`sshfs`、`rdp`、`forward`、`connect` で使えます。`--path` はオプションの先頭か、コマンドの前に置いてください。`PROCY_PATH` はすべてのコマンドに適用されます。
* どちらも指定しない場合は、組織の設定が使われます。**設定 → 組織 → 直接接続 → 利用者の接続**、または管理者向けの `procy direct path` です。管理者が変更していなければ `relay` です。これは既定値であり、強制ではありません。コマンドごとに別の経路を選べます。また、1.17.0より前の `procy` は常にサーバーを経由します。
* コマンドの最初の行に、どの経路を使ったかが表示されます。
* `procy` 1.17.0と、デバイスのProcyクライアント0.52.0、セルフホストの場合はサーバー0.52.0が必要です。接続は、デバイスまで暗号化されるものでなければなりません。
* アクセス権はいつもどおり適用されます。サーバーが両端を引き合わせ、サインインやアクセス権が切れると直接接続も終了します。
* 直接接続も、ほかの接続と同じく[途切れても続きます](#connections-that-go-on-after-a-break)。再び直接つながるか、`direct-first` の場合は直接の経路がなくなっていればサーバー経由で続きます。
* `procy mount` は常にサーバーを経由します。サーバーがデバイスにサインインするためです。

ネットワークで何を許可する必要があるかは、[直接接続](/docs/devices/direct-connections/#what-the-network-must-allow)にあります。

## 独自のSSH設定 {#your-own-ssh-configuration}

`procy connect --stdio DEVICE [HOST:]PORT` は、標準入力と標準出力をデバイスのポートにつなぎます。たとえば `~/.ssh/config` の `ProxyCommand` として使います。

```text
Host web-01.procy
    User admin
    HostKeyAlias procy-web-01
    ProxyCommand procy connect --stdio --scheme ssh -- web-01 22
```

これで `ssh web-01.procy`、`scp`、`rsync -e ssh`、Git、VS Code Remoteなど、このファイルを読むあらゆるプログラムがProcy経由で動作します。`--scheme` は、[トンネルの接続履歴](/docs/remote-access/tunnel-activity/)に表示するサービス名を指定するだけです。

`procy connect --check DEVICE PORT` は、接続してよいかをサーバーに問い合わせるだけで、その回答をJSONで出力します。

`procy connect` は次のいずれかの終了コードで終わります。

| コード | 意味 |
| --- | --- |
| `0` | 完了 |
| `1` | エラー（ネットワーク、プロキシ、サインインの期限切れ） |
| `2` | サーバーまたはデバイスが接続を拒否した。`procy` は別の方法を試さない |
| `3` | Procyサーバーが古く、この機能に対応していない（[古いサーバー](#older-servers-and-devices)を参照） |
| `4` | `--end-to-end` が指定されたが、デバイスまで暗号化された接続にならない |
| `5` | `--path direct` が指定されたが、直接接続できない |

`procy ssh`、`scp`、`rsync`、`sshfs` は、接続できないときは同じコード `2`、`4`、`5` で終了します。それ以外の場合は、`ssh`、`scp`、`rsync`、`sshfs` の終了コードで終わります。

## サーバーやデバイスが一時的に応答しないとき {#when-the-server-or-the-device-is-away-for-a-moment}

Procyサーバーは更新のために再起動しますし、デバイスもときどき再接続します。`procy ssh`、`scp`、`rsync`、`sshfs`、`rdp`、`forward`、`connect --stdio` は、接続中にこれを待ち、その旨を1行で表示します。

```text
The Procy server is stopping. Trying again for up to 60 s (Ctrl+C to stop).
```

* 最大60秒待ちます。再試行の間隔は1～8秒で、コンピューターごとに異なります。これは、組織のコンピューターが一斉に戻ってこないようにするためです。再試行するのは接続だけで、何かを二重に送ることはありません。
* 2分を超えてオフラインになっているデバイスは待ちません。
* 拒否は決して再試行しません。サインイン、アクセス権、組織のルール、デバイスの設定による拒否がこれに当たります。待機によって `--end-to-end` が緩められたり、代わりにポートトンネルが開かれたりすることはありません。
* `PROCY_CONNECT_WAIT=SECONDS` で待ち時間を設定し、`PROCY_CONNECT_WAIT=0` で無効にします。`procy connect` と `procy forward` では `--wait SECONDS` も使えます。`procy connect --check` は、これらのどちらかが指定されない限り、すぐに回答します。

### 途切れても続く接続 {#connections-that-go-on-after-a-break}

お使いのコンピューターからデバイスまで暗号化された接続は、経路上の短い途切れがあっても続きます。たとえば、Procyサーバーの再起動や更新、ロードバランサーによる長時間接続の切断、デバイスやお使いのコンピューターのネットワーク、お使いのコンピューターの短いスリープなどです。`procy` が自動で（どのサーバー経由でも）再接続する間、デバイスはサービス（sshd、リモートデスクトップ、データベース）への接続を開いたままにし、両端は相手が受け取れなかった分を送り直します。プログラムからは一時的に止まったように見えるだけで、データが欠けたり重複したりすることはありません。シェルは同じシェルのままで、コピーは中断したところから続きます。

```text
Connection to web-01 paused (server restarting); continuing…
Connection to web-01 continued after 7 s.
```

* 3秒未満の中断については何も表示しません。`--quiet` を付けると、中断について何も表示しません。
* サーバー0.42.0、デバイスのProcyクライアント0.42.0、`procy` 1.13.0以降が必要です。それより古い場合や、デバイスでこの機能が無効になっている場合は、接続はこれまでどおりに動作します。`procy` 側では `PROCY_RESUME=0` で無効にできます。`PROCY_CONNECT_WAIT` はこの機能には影響しません。
* デバイスは、設定で別の値が指定されていない限り、中断された接続を90秒間保持します。`procy` はその時間にさらに15秒を加えた間再試行し、多数のコンピューターが一斉に戻ってこないよう、試行のタイミングを分散させます。
* 再試行のたびに、新しい接続として確認が行われます（サインイン、アクセス権、デバイスが一時停止されていないこと）。拒否されると接続は終了します。サーバーが接続を終了した場合（サインアウト、アクセス権の喪失、転送量の上限）も同様です。デバイスは以前と同じ鍵を証明する必要があり、接続を再開できるのはあなたの `procy` だけです。再開には、お使いのコンピューターの鍵と、サーバーが一切知ることのないシークレットが必要です。別の鍵に当たった試行は何も送らず、失敗として扱われます。次の試行は続けられ、時間内にどれも成功しなければ、`procy` は鍵が一致しなかったことを表示します。
* 接続が中断している間にアクセス権を失うと、デバイスが接続を終了します。Procyサーバーが誰かのために接続を再開することはできません。
* セルフホストのサーバーでは、`rportd.conf` の `[connect]` セクションに `resume = false` と書くと、この機能を無効にできます。
* Ctrl+Cを押すか、プログラムが終了すると、中断中の接続はすぐに終了します。`procy` はデバイスに到達できればデバイス側も閉じるよう伝え、到達できなければ、デバイスは保持時間の終わりに接続を閉じます。
* デバイスのProcyクライアント、または `procy` 自体を再起動すると、接続は終了します。その場合、接続は失われ、以下のようになります。

いったん開いた接続が失われたとき（続けられなかった場合や、続けられる種類の接続でない場合）:

* ターミナルでコマンドなしに実行した `procy ssh` は、再接続して新しいシェルを開き、新しいシェルであることを表示します。これは連続して最大3回までです。Ctrl+Cで止められます。
* コマンド付きの `procy ssh` は、そのコマンドを二度実行することはありません。接続が失われたこと、コマンドが完了したかどうかは分からないことを表示し、`ssh` の終了コード（`255`）で終わります。
* `procy scp` と `procy rsync` は、どちらかの側が標準入力・標準出力、パイプ、特殊ファイルでない限り、最初からコピーし直します（最大3回）。
* `procy forward` と `procy rdp` は待ち受けを続けます。開いていた接続は終了し、新しい接続はサーバーまたはデバイスを待ちます。待機中の接続は、そのプログラムが接続を閉じるとすぐに終了します。
* `procy sshfs` は自動で再接続し、新しい接続はそれぞれ上記のように待機します。

## メッセージの意味 {#what-the-messages-mean}

接続時に `procy` は、その接続がどのような経路で暗号化されているかを表示します。表示するのは、その接続について事実であることだけです。

* **「Encrypted from this computer to DEVICE.」** デバイスのProcyクライアントが十分に新しく、接続はお使いのコンピューター上の `procy` からデバイスまで暗号化されています。Procyのサーバーはこの通信を暗号化されたまま中継し、その内容を見ることはありません。
* **「Encrypted to Procy, and from Procy to DEVICE.」** デバイスのProcyクライアントが古いバージョンです。接続はお使いのコンピューターからProcyサーバーまで、そしてそこからデバイスまで暗号化されています。その途中では、トンネルの場合と同じく、サーバーは内容を読むことができます。
* **「Not encrypted between this computer and Procy.」** セルフホストのサーバーに `http://` で接続している場合に、2番目の文の代わりに表示されます。`https://` で使えるように設定してください。

1つ目のケースが当てはまるのは、`procy forward`、`procy connect` と、それらを基にしたコマンドで、新しいクライアントを持つデバイスに接続する場合だけです。Webサイト（ブラウザーのターミナルとリモートデスクトップ）、[ドライブ](/docs/remote-access/drives/)、ポートトンネル、古いクライアントのデバイスには当てはまりません。

[トンネルの接続履歴](/docs/remote-access/tunnel-activity/)には、接続ごとに、誰が開いたか、そして最初の2つのケースのどちらだったかが表示されます。

### デバイスまで暗号化された接続だけを許可する {#only-encrypted-to-the-device}

デバイスまで暗号化されない接続をすべて拒否するには、`--end-to-end` を付けるか、すべてのコマンドに適用するよう `PROCY_END_TO_END=1` を設定します。

```shell
procy forward --end-to-end erp-gateway 11112
PROCY_END_TO_END=1 procy ssh web-01
```

この場合 `procy` は、何も送らずに終了コード4で終了し、ポートトンネルに切り替えることもありません。

## 古いサーバーとデバイス {#older-servers-and-devices}

* **古いProcyクライアントのデバイス** も引き続き使えます。接続はトンネルと同じ方法で行われ、`procy` は「Encrypted to Procy, and from Procy to DEVICE.」と表示します。これを変えるには、デバイスのクライアントを更新してください。トンネル経由の場合と同様に、こうした接続で手元側の送信が止まると、デバイスは接続を双方向とも終了します。送信を止めたあとで応答の残りを待つプログラムは、応答を最後まで受け取れないことがあります。SSH、`scp`、`rsync` は影響を受けません。
* **Procyサーバーの更新中** は、数分間、接続が「Encrypted to Procy, and from Procy to DEVICE.」になることがあります。また、`--end-to-end` は「The Procy server is being updated. Try again in a few minutes.」と表示して終了します。
* **古いProcyサーバー** では、サインインを使った接続ができません。その場合 `procy forward`、`ssh`、`scp`、`rsync`、`sshfs`、`rdp` は、以前と同じように、あなたのアドレスからだけ利用できる[オンデマンドトンネル](/docs/remote-access/on-demand-tunnels/)を開き、その旨を「This Procy server can't connect through a sign-in yet; using a tunnel.」と表示します。`--end-to-end` を付けた場合は、代わりに終了します。組織で公開ポートが無効になっている場合は、そうしたトンネルは開けないため、「This Procy server can't connect through a sign-in, and public ports are off in your organization. Ask an administrator.」と表示して終了します。
* **拒否された接続**（アクセス権がない、デバイスがオフライン、デバイスの `tunnel_allowed` にそのポートが含まれていない）は、別の方法で再試行されることはありません。

## 公開ポートが無効な場合 {#with-public-ports-off}

`procy` には公開ポートが必要ありません。組織で[公開ポート](/docs/hosted/organizations/#public-ports)を無効にしても、`procy forward`、`connect`、`ssh`、`scp`、`rsync`、`sshfs`、`rdp` はこれまでどおり動作し、[`procy mount`](/docs/remote-access/drives/) とWebサイトも同様です。

公開ポートを開くのは `procy tunnel` だけです。ポートが無効な場合、`procy tunnel` は終了コード2で終了し、代わりに使うべきものを表示します。

```text
$ procy tunnel web-01 443
Public ports are off in your organization. Use procy forward DEVICE PORT instead.
```

組織がIPリストを必須にしている場合や、IPリストの範囲が広すぎる場合は、サーバーのメッセージを表示します。UDPには公開ポートが必要です。`procy forward` が扱うのはTCPだけです。

## 接続を拒否するデバイス {#devices-that-refuse}

デバイスは、`rport.conf` で一部の接続を拒否できます（[デバイスが受け付ける接続](/docs/devices/install-and-run-a-client/#what-the-device-accepts)を参照）。その場合 `procy` は、終了コード2とサーバーのメッセージで終了し、別の方法は試しません。

* **人が使う `procy` からの接続を受け付けないデバイス:** 「NAME doesn't accept connections from people's procy (its [connections] accept_people setting).」と表示されます。`procy` のどのコマンドでも接続できません。デバイスが受け付けていれば、Webサイトを使ってください。
* **サーバーが行う接続を受け付けないデバイス** でも、`procy forward`、`ssh`、`rdp` は、お使いのコンピューターからデバイスまで暗号化された形で使えます。デバイスまで暗号化できない接続は拒否されます。

## プロキシ {#proxies}

プロキシを設定すると、`procy` はHTTPSプロキシ経由でサーバーに接続します。

* `HTTPS_PROXY`（または `HTTP_PROXY`）に、たとえば `http://proxy.example.com:3128` を指定します。プロキシで認証が必要なら `user:password@` を付けます。`NO_PROXY` には、プロキシを使わずに接続するホストを列挙します。大文字・小文字のどちらでも使えます。
* Windowsでは、これらの変数がなければ、インターネットオプションで設定されたプロキシが使われます。自動構成（PACスクリプト、WPAD）には対応していないため、代わりに `HTTPS_PROXY` を設定してください。
* プロキシは、ProcyサーバーへのWebSocket接続を許可している必要があります。
* TLSを検査するプロキシは、独自の証明書を提示します。そのCA証明書をお使いのコンピューターの証明書ストアに追加するか、`PROCY_CA_FILE` でその証明書（1つ以上の証明書を含むPEMファイル）を指定してください。

## スクリプトとAPIトークン {#scripts-and-api-tokens}

サインインの代わりに[APIトークン](/docs/api-and-cli/api-authentication/)を使う場合は、[procy-cli](/docs/api-and-cli/cli/#with-an-api-token) の説明に従って `PROCY_HOST` と `PROCY_CREDENTIALS` を設定します。トークンにはスコープ **読み取り + 書き込み** が必要です。読み取り専用のトークンでは接続できません。

## 制限 {#limits}

* 1つの接続は、サーバーへの1つのHTTPS接続（WebSocket）です。ホスト型Procyでは、ロードバランサーが24時間後にこの接続を終了します。`procy forward` は待ち受けを続け、次の接続は新しい接続になります。
* TCPのみです。UDPには、組織で公開ポートが許可されていれば、[ポートトンネル](/docs/remote-access/managing-tunnels/)を使ってください。
* お使いのコンピューターに必要なのは、Procyサーバーへの送信方向のポート443だけです。ただし、データを[デバイスへ直接](#straight-to-the-device)送る場合は別です。[ネットワーク要件](/docs/hosted/network-requirements/)を参照してください。
