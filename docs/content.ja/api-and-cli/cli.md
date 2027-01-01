---
title: "procy-cli：ターミナルからデバイスに接続するコマンドラインツール"
weight: 20
slug: cli
source_hash: 00a0a0ede4f7e9a655c1b264f3bb0903a862091199886110f9cd924b48a513b3
---
{{< toc >}}

`procy`
は、ターミナルからデバイスを操作するための1つのプログラムです。デバイスの一覧表示、SSHセッションとリモートデスクトップの起動、ファイルのコピーと同期、ドライブのマウント、ポートフォワーディング、トンネルの作成を、すべてProcyへのサインインを通じて行えます。Linux、macOS、FreeBSD、Windowsで動作し、ホスト型Procyとセルフホストのサーバーの両方で使えます。ソースコードは
[github.com/pohcee/procy-cli](https://github.com/pohcee/procy-cli) にあります。

## インストール {#install}

Linux、macOS、FreeBSDの場合（もう一度実行するとアップデートされます）：

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

WindowsのPowerShellの場合（もう一度実行するとアップデートされます）：

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

次にサインインします。サーバーを自分で運用している場合は、そのサーバーの名前を指定します。

```shell
procy login --host procy.sh
```

インストーラーは、管理者権限なしで、あなた専用に最新のリリースをインストールします。Linux、macOS、FreeBSDでは、`~/.local/bin`
にあるコマンドはすべて同じ1つのプログラムを指し、bashとzshの補完も付いています。一部のコマンドはシステムのプログラムを使います。`ssh`、`scp`、`rsync`、`sshfs`、そして[ドライブ](#procy-mount)用のFUSE
3です。インストーラーは不足しているものを知らせますが、それ以外は何もインストールしません。`PROCY_INSTALL_PACKAGES=yes`
を指定すると、パッケージマネージャー（Debian、Ubuntu、Fedora、openSUSE、Archとその派生ディストリビューション）でそれらをインストールします。その際、`sudo` がパスワードを求めることがあります。

Windowsでは、`procy.exe` に `rsync` と `sshfs` 以外の同じコマンドがあります。インストーラーはドライブ用のドライバーもインストールするため、Windowsが管理者権限を求めます。

コマンドは `HTTPS_PROXY` または `ALL_PROXY`（SOCKS5も可）のプロキシを使い、`NO_PROXY` に従います。HTTPSを検査するプロキシの背後では、`PROCY_CA_FILE` にその証明書を設定してください。

Linuxからコマンドを削除するには、`~/.local/share/procy/cli/uninstall.sh` を実行します。

### APIトークンを使う {#with-an-api-token}

自動化のため、またはサインインの代わりに、[APIトークン](/docs/api-and-cli/api-authentication/)を作成し（コマンドはトンネルを作成するので、スコープは **読み取り + 書き込み**）、シェルのプロファイルで次の変数を設定します。

```bash
export PROCY_HOST=procy.sh                          # the server; the API is https://$PROCY_HOST/api/v1
export PROCY_CREDENTIALS='you@example.com:<api-token>'
```

セルフホストのサーバーの場合は、`PROCY_HOST` にそのホスト名を設定します。サーバーにはHTTPSで到達できる必要があります。

{{< hint type=note >}}
以前、コマンドは `rport-*` という名前でした。`rport-clients`、`rport-ssh` などは、対応する `procy-*` コマンドを実行するラッパーとして今もインストールされます。また、`PROCY_*` の変数が設定されていない場合は、`RPORT_HOST` /
`RPORT_CREDENTIALS` も引き続き読み込まれます。新しい名前に移行してください。古い名前は将来のメジャーリリースで削除されます。
{{< /hint >}}

## デバイスの見つけ方と接続のしかた {#how-it-finds-and-reaches-devices}

コマンドはデバイスを **名前** で指定します。名前はちょうど1台のデバイスに一致する必要があります。

デバイスに接続するために、`procy ssh`、`scp`、`rsync`、`sshfs`、`rdp` は、[`procy connect`](#procy-connect) を使い、サインインを通じて接続します。サーバーではポートは開かれず、コンピューターに必要なのは外向きのポート443だけです。暗号化に関するメッセージの意味については、[procyで接続する](/docs/remote-access/connecting-with-procy/)をご覧ください。

サーバーがまだこれに対応していない場合は、代わりにデバイスのポートへの[オンデマンドトンネル](/docs/remote-access/on-demand-tunnels/)を開き（または再利用し）、その旨を表示します。このトンネルは現在のパブリックIPアドレスからのみ許可され、5分間アイドル状態が続くと閉じられます。`--end-to-end`
または `PROCY_END_TO_END=1` を指定すると、代わりに停止します。組織で[公開ポート](/docs/hosted/organizations/#public-ports)がオフの場合も、終了コード2で停止し、「This Procy server can't connect through a
sign-in, and public ports are off in your organization. Ask an administrator.」と表示します。

デバイスは接続を拒否できます（[デバイスが受け入れるもの](/docs/devices/install-and-run-a-client/#what-the-device-accepts)をご覧ください）。その場合、コマンドは「NAME doesn't accept connections from people's
procy (its [connections] accept_people setting).」のようなサーバーのメッセージを表示し、終了コード2で停止します。ほかの方法は試しません。

SSHのユーザー名は、デバイスの既定のSSH[認証情報](/docs/remote-access/terminal/#credentials)から取得されます。デバイスの **設定 → 認証情報とメタデータ** タブで追加してください。ない場合は、デバイスの保管庫の `ssh-user` 項目、次にRDPの認証情報のユーザー名が使われます。WindowsデバイスにはSSHの認証情報は不要です。読み取られるのはユーザー名だけです。SSHへの認証は、SSH鍵など通常の方法で行います。

`--path direct-first` や `--path direct`、または `PROCY_PATH` を指定すると、データはProcyサーバーを経由せずにデバイスへ直接送られます。[デバイスへ直接](/docs/remote-access/connecting-with-procy/#straight-to-the-device)をご覧ください。

## コマンド {#commands}

すべてのコマンドは、`-h` または `--help` でヘルプを表示します。

### procy-clients {#procy-clients}

デバイスを、ステータス、ホスト名、トンネルの数とともに一覧表示します。

```text
$ procy-clients
CLIENT_NAME   CLIENT_ID                              STATUS   HOSTNAME    TUNNELS
client-01     e0668077-d9b8-40aa-b5e6-420f38b05637   online   10.2.20.10  1
client-02     e0668077-d9b8-40aa-b5e6-420f38b05638   offline  10.2.20.11  0
```

* `--status=online` または `--status=offline`（`-o` はonlineの短縮形）でステータスごとに絞り込みます。
* `--json` は、スクリプト用にAPIのレスポンスをそのまま出力します。

### procy forward {#procy-forward}

デバイスのポート、またはデバイスのネットワーク上のホストのポートを、自分のコンピューターの `localhost` にフォワードします。

```text
$ procy forward erp-gateway 11112
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
$ procy forward --local 8443 web-01 192.168.1.50:443
```

* `--local PORT` で、デバイスのポートとは別のローカルポートで待ち受けます。使用中のポートはエラーになります。
* `--end-to-end` は、デバイスまで暗号化されない接続を拒否します。
* `--path` は接続の経路を指定します。`relay`、`direct-first`、`direct` のいずれかです。
* `--wait SECONDS` は、一時的に応答しないサーバーやデバイスを待つ時間です（`PROCY_CONNECT_WAIT` で別の時間を指定しない限り60。`0` は待ちません）。

`127.0.0.1` と `::1` でのみ待ち受け、Ctrl+C、サインアウト、アクセス権の喪失、またはデバイスによる拒否があるまで続けます。サーバーやデバイスが一時的に応答しない場合も待ち受けを続け、新しい接続は待機します。詳しくは[procyで接続する](/docs/remote-access/connecting-with-procy/#forward-a-port)をご覧ください。

### procy connect {#procy-connect}

標準入力と標準出力をデバイスのポートにつなぎます。SSH設定の `ProxyCommand` やスクリプトで使います。

```text
procy connect --stdio --scheme ssh -- web-01 22
procy connect --check -- web-01 22
```

* `--stdio` はバイト列をそのまま渡し、メッセージは標準エラー出力に出します。`--quiet` は最初のメッセージを省きますが、接続がデバイスまで暗号化されていないことを伝える文は決して省きません。
* `--check` は、接続してよいかをサーバーに問い合わせるだけで、その答えをJSONで出力します。`--wait` または `PROCY_CONNECT_WAIT` を指定しない限り、すぐに答えます。
* `--wait SECONDS`：サーバーやデバイスが一時的に応答しないときに、接続中に待つ時間（既定値は60、`0` は待ちません）。[サーバーやデバイスが一時的に応答しないとき](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment)をご覧ください。
* `--scheme` は、トンネルのアクティビティでのサービス名（`ssh`、`rdp`、`scp`、`rsync`、`sshfs`、`forward`）を指定します。
* デバイスまで暗号化された接続は、サーバーとデバイスが対応していれば、経路が短時間途切れても続きます。`PROCY_RESUME=0` で無効になります。[中断後も続く接続](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break)をご覧ください。
* `--end-to-end` は、デバイスまで暗号化されない接続を拒否します。
* `--path` は接続の経路を指定します。`relay`、`direct-first`、`direct` のいずれかです。

| 終了コード | 意味 |
| --- | --- |
| `0` | 完了 |
| `1` | エラー：ネットワーク、プロキシ、サインインの終了 |
| `2` | 拒否された（アクセス権なし、デバイスがオフライン、デバイスで許可されていない、など）。ほかの方法は試しません |
| `3` | Procyサーバーが古く、これに対応していない。呼び出し側は代わりにトンネルを開いてもかまいません |
| `4` | `--end-to-end` が指定されているが、接続がデバイスまで暗号化されない |
| `5` | `--path direct` が指定されているが、直接接続できない |

`ssh_config` の例は[procyで接続する](/docs/remote-access/connecting-with-procy/#your-own-ssh-configuration)にあります。

### procy-status {#procy-status}

サーバーのステータスをJSONで出力します（`GET /status`）。

### procy-ssh {#procy-ssh}

デバイスでSSHセッションを開くか、コマンドを1つ実行します。

```text
procy-ssh client-01
procy-ssh client-01 "ls -l /tmp"
```

`-v` は、トラブルシューティングのために、SSHに渡す `ProxyCommand` を含め、何をしているかを表示します。ホスト鍵の確認は従来どおり省略されます。

Windowsでは、`procy ssh` はWindowsのOpenSSHクライアント（設定 → システム → オプション機能 → OpenSSHクライアント）を使います。procyのほかの部分では必要ありません。

### procy-rdp {#procy-rdp}

コンピューターのリモートデスクトッププログラムで、デバイスに接続します。

```text
procy rdp client-01
procy rdp -u 'CORP\jo' client-01
procy rdp client-01 3389 192.168.1.50
```

別のポートを指定しない限り、デバイスのポートは `3389` です。3つ目の引数を指定すると、デバイスを経由して、そのネットワーク上の別のホストに接続します。

空いているローカルポートをデバイスにフォワードし（[`procy forward`](#procy-forward)
と同様）、そのポートでリモートデスクトッププログラムを起動し、プログラムが閉じられると停止します。最初に見つかったプログラムを起動します。リモートデスクトップ接続（Windows）、FreeRDP、Remmina、KRDC、rdesktop、またはmacOSで `.rdp` ファイルを開くアプリ（Windows App）です。どれもない場合は、その旨を表示して何も接続しません。

ユーザー名は、デバイスの既定のリモートデスクトップ[認証情報](/docs/remote-access/terminal/#credentials)のもの、または `-u` で指定したものです。パスワードはプログラムが求めます。保存されたパスワードは使われません。`procy rdp` にはprocy-cli 1.3.0以降が必要です。

### procy-scp {#procy-scp}

デバイスとの間でファイルをコピーします。リモート側は `<device name>:<path>` と書きます。

```text
procy-scp local-file.txt client-01:/tmp/remote-file.txt
procy-scp client-01:/var/log/syslog ./
```

### procy-rsync {#procy-rsync}

SSH経由のrsyncでファイルやフォルダーを同期します。`-d` を指定すると、コピー元にないファイルをコピー先から削除します（`rsync --delete`）。

```text
procy-rsync ./site/ client-01:/var/www/site/
procy-rsync -d client-01:/etc/nginx/ ./nginx-backup/
```

### procy-sshfs {#procy-sshfs}

SSHFSでデバイスのフォルダーをローカルにマウントします。

```text
procy-sshfs client-01:/home/admin /mnt/client-01
```

### procy mount {#procy-mount}

{{< hint type=note >}}
procy-cli 1.4.0からのベータ版です。重要なファイルはバックアップを取っておいてください。
{{< /hint >}}

[デバイスのフォルダー](/docs/remote-access/drives/)、またはそのネットワーク上の共有フォルダーを、このコンピューターのドライブとしてマウントします。コンピューター側でSSHを使わず、WindowsデバイスでもSSHは不要です。

```bash
procy mount web-01:/var/www ~/www               # a folder of a device
procy mount web-01://nas/projects ~/projects    # a share that the device can reach
procy mount 'office-pc:C:\Data' ~/data          # a folder of a Windows device
procy mounts                                    # your drives, and what isn't saved yet
procy mount                                     # the same, and how to mount shared storage if you can
procy unmount ~/www
```

| オプション | 内容 |
| --- | --- |
| `--as 'DOMAIN\user'` | このアカウントでサインインします。Procyに保存されたパスワードを使うか、入力を求められます |
| `--read-only` | デバイス上のものを何も変更しません |
| `--at-login` | このコンピューターにサインインするたびに、ドライブを再びマウントします |
| `procy unmount --now` | まだ保存されていないファイルを待ちません。それらは次にドライブをマウントしたときに送られます |
| `procy unmount --forget` | `--at-login` も終了し、このコンピューターにドライブ用に保持されているものを削除します |
| `procy unmount --all` | すべてのドライブのマウントを解除します |

`--now` を加えた場合、またはドライブがマウントされていない場合、`--forget` はまだ保存されていないファイルも削除します。

**Linuxでは**、amd64またはarm64上でFUSE 3（パッケージ `fuse3`）が必要です。初回は、コマンドがそのバージョンの[リリース](https://github.com/pohcee/procy-cli/releases)からプログラム `procy-drive` をダウンロードして検証します。

**Windowsでは**、Bashやほかのコマンドは必要ありません。PowerShellで次を実行します。`procy.exe` とドライブ用ドライバー[WinFsp](https://winfsp.dev)がインストールされ、Windowsが管理者権限を求めます。

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

次に、サーバーにサインインし、ドライブをドライブ文字にマウントします。

```shell
procy login --host procy.sh
procy mount office-pc:C:/ P:
```

`accept_from_server = false` のデバイスでは、ドライブを使えません。その場合、`procy mount` は「NAME doesn't accept connections made by the Procy server (its [connections]
accept_from_server setting).」と表示し、LinuxとmacOSでは「Use procy sshfs DEVICE instead.」とも表示して、終了コード2で停止します。

### procy mount shared {#procy-mount-shared}

{{< hint type=note >}}
procy-cli 1.16.0からのベータ版です。共有ストレージのあるサーバー（0.45.0以降）が必要です。
{{< /hint >}}

組織の[共有ストレージ](/docs/remote-access/shared-storage/)を、このコンピューターのドライブとして開きます。管理者がWebサイト（**設定 → クラウドストレージ → 共有ストレージ**）で有効にし、ユーザーグループにアクセスを与えます。

```shell
procy mount shared S:                     # Windows: a drive letter
procy mount shared ~/shared               # Linux: an empty folder
procy mount shared S: --read-only
procy mount shared S: --cache-size 20GB   # how much of what was only read is kept here (default 10 GiB)
procy unmount shared
```

ファイルはこのコンピューターとGoogleの間で直接やり取りされます。サーバーが与えるのはアクセスだけで、1回につき15分間、ユーザーグループが使えるフォルダーに限られます。読み取りしかできないフォルダーはドライブ上で読み取り専用になり、見ることのできないフォルダーは表示されません。`--at-login`
を付けると、ほかのドライブと同様に、サインインするたびに再びマウントします。`--as` は共有ストレージには使えません。共有ストレージはProcyのサインインを使います。`procy mount` と同様に、Linux（amd64とarm64）とWindowsで動作します。

| メッセージ | 意味 |
| --- | --- |
| 「shared storage isn't turned on in this organization」 | 管理者がWebサイトで有効にします |
| 「you have no access to shared storage」 | ユーザーグループにアクセスを与えるルールがありません |
| プログラムが保存できない：読み取り専用 | このフォルダーは読み取りしかできません。そのとき待機していた保存は、`procy mounts` に「Read only: …」と表示されます |
| プログラムが保存できない：ディスクがいっぱい | Procyストレージが容量の上限を超えています。待機していた保存はここに残り（`procy mounts`）、あとでアップロードされます |
| 「Shared storage can't be used: …」 | 共有ストレージが無効にされたか、その保存場所が今は使えません |
| 「An administrator ended this session of shared storage.」 | Webサイトでドライブが切断されました。まだ保存されていないファイルはこのコンピューターに残ります |
| 「An administrator moved shared storage to another place.」 | もう一度マウントしてください：`procy mount shared` |
| 「this Procy server has no shared storage」 | サーバーが0.45.0より古いです |

### procy storage {#procy-storage}

{{< hint type=note >}}
procy-cli 1.15.0からのベータ版です。クラウドストレージのあるサーバー（0.44.0以降）が必要です。
{{< /hint >}}

組織の[クラウドストレージ](/docs/remote-access/cloud-storage/)を表示し、実行します。デバイスのフォルダーをGoogle Cloud Storageのバケットにコピーするものと、クラウドドライブです。設定はWebサイトで行います。これらのコマンドは、それらを表示し、コピーを開始、一時停止、再開します。

```shell
procy storage locations          # the storage locations (buckets), and how devices reach them
procy storage list               # every copy and cloud drive, with its state
procy storage list file-server   # those of one device
procy storage run COPY           # start a copy now, not at its next check
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # let a held copy go on that would delete many files
```

`COPY` は、`procy storage list` に表示されるIDです。`--json` を付けると、サーバーの応答をそのまま出力します。コピーの実行、一時停止、再開、続行は管理者向けです。クラウドストレージのないサーバーでは、コマンドがその旨を表示します。

`procy storage drive` と `procy storage capabilities` は、デバイス上のProcyクライアントがクラウドドライブの実行に使うものです。人が使うためのものではありません。

### procy operator {#procy-operator}

プラットフォーム運用者（組織 `_system` の管理者）向けです。運用者が組織ごとに有効にする[機能](/docs/self-hosting/multi-tenancy/#operator-enabled-features)と、それに対する組織のリクエストを扱います。procy-cli 1.16.0以降で、0.45.0以降のサーバーが必要です。

```shell
procy operator org show ORG                                # an organization's features and open requests
procy operator org set ORG procy-storage on --limit 50GB   # Procy storage, with the organization's size limit
procy operator org set ORG desktop-recordings off
procy operator requests                                    # the open requests of all organizations
procy operator requests --decline ID --answer "TEXT"       # the administrators are emailed the answer
```

`ORG` は組織のIDまたは名前です。機能を有効にすると、その未処理のリクエストも閉じられます。`--limit`
を付けない場合、組織はそれまでの上限、またはサーバーの既定値のままです。Procyストレージを無効にすると、そのアクセスはすぐに止まり、それまでに再び有効にしない限り、ファイルは30日後に削除されます。`--json` を付けると、サーバーの応答をそのまま出力します。ほかの人には「Only Procy's
operators (administrators of the organization _system) may do this.」と表示されます。

### procy direct {#procy-direct}

管理者向けです。[直接接続](/docs/devices/direct-connections/)を扱います。

```text
procy direct                                      # what is set for the organization
procy direct path direct-first                    # how procy connects unless a command says otherwise
procy direct key add 2026-a public.pem            # the key that your web application signs with
procy direct page add https://app.example.com     # its pages
procy direct tunnel DEVICE 8090                   # let the pages reach this one port of the device
procy direct tunnel DEVICE 8090 --path direct     # the same, but never through the Procy server
procy direct port DEVICE 7651                     # a UDP port that the site's router forwards to the device
procy direct check DEVICE                         # whether direct connections can work there
```

`procy direct --help` ですべてのコマンドが表示されます。`--json` を付けると、サーバーの応答をそのまま出力します。

### procy-tunnel {#procy-tunnel}

トンネルを開いて（または再利用して）、そこへの到達方法を出力します。独自のスクリプトで使うためのものです。サーバーでポートを開かずにポートに到達するには、代わりに [`procy forward`](#procy-forward) を使ってください。2つ目の引数はデバイスのポートです（既定値は `22`）。

```text
$ procy-tunnel client-01
admin|usc1-1.connect.procy.sh|20417
$ procy-tunnel client-01 3389
|usc1-1.connect.procy.sh|20533
```

出力は `<ssh-user>|<host>|<port>` です。リモートデスクトップ（ポート3389）の場合はSSHのユーザー名が不要なので、空になります。3つ目の引数を指定すると、代わりにデバイスを経由してそのネットワーク上の別のホストにフォワードします。その場合、出力は `<host>|<port>` で、トンネルは60分間アイドル状態が続くと閉じられます。

```text
$ procy-tunnel client-01 80 192.168.1.50
usc1-1.connect.procy.sh|20871
```

トンネルは公開ポートなので、組織の[公開ポート](/docs/hosted/organizations/#public-ports)で許可されている必要があります。許可されていない場合、`procy tunnel` は標準エラー出力に理由を表示し、終了コード2で停止します。

* **公開ポートがオフ：** 「Public ports are off in your organization. Use procy forward DEVICE PORT instead.」SSHとリモートデスクトップの場合は「(procy ssh DEVICE / procy rdp DEVICE
  connect without a port.)」も表示されます。
* **IPリストが必須、またはリストの範囲が広すぎる：** 「This organization allows public ports only with an IP list. Add the addresses that may connect.」のようなサーバーのメッセージ。

### procy-metadata {#procy-metadata}

デバイスのすべての[保管庫](/docs/automation/vault/)の項目を、1つのJSONオブジェクトとして出力します。

```text
$ procy-metadata client-01
{
  "ssh-user": "admin"
}
```

### procy credentials {#procy-credentials}

デバイスに保存された認証情報を、パスワードや鍵を除いて一覧表示します。`--json` でJSONとして出力します。

```shell
procy credentials client-01
```

## トラブルシューティング {#troubleshooting}

* **認証に失敗した（HTTP 401）：** `PROCY_CREDENTIALS`（ユーザー名とトークン）を確認してください。失敗を繰り返すと一時的にアクセスを禁止されるため、コマンドは最初の `401` で停止します。
* **レート制限（HTTP 429）：** 失敗した試行が多すぎます。しばらく待ってから再試行してください。
* **Unable to find exact match for client：** 名前がどのデバイスにも一致しないか、複数のデバイスに一致します。`procy-clients` で確認してください。
* **Client is not connected：** デバイスがオフラインです。
* **プロキシ、またはTLSインスペクション：** `HTTPS_PROXY` を設定し、独自の証明書を持つプロキシの場合は `PROCY_CA_FILE` も設定します。[プロキシ](/docs/remote-access/connecting-with-procy/#proxies)をご覧ください。
* **デバイスにSSHのユーザー名がない：** デバイスの **設定 → 認証情報とメタデータ** タブで、SSHの認証情報（WindowsではRDPの認証情報）を追加してください。
