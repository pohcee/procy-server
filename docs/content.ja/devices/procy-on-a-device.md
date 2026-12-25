---
title: "デバイス上のprocy：procy serviceでクライアントを管理"
weight: 25
slug: procy-on-a-device
source_hash: ad645f2b64741c3d4720aa09f6efbee97b152be057b8a5116180e0443a3d8456
---
{{< toc >}}

`procy` は、2つの役割を持つ1つのプログラムです。利用者は[デバイスへの接続](/docs/remote-access/connecting-with-procy/)に使います。デバイス上では、同じ `procy` が `procy service` でProcyクライアントを管理します。クライアントが動いているかどうかの表示、起動と停止、ログの表示、アップデートです。クライアント自体は、従来と同じファイルを使う独立したプログラム兼サービス `rport` のままです。

`procy` を含むクライアントのアーカイブとインストーラーは、`procy` をクライアントの隣に配置します。

| | Linux | Windows |
| --- | --- | --- |
| インストーラー（ペアリング） | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`（システムの `PATH` に追加） |
| debまたはrpmパッケージ | `/usr/bin/procy` | |
| MSI | | `C:\Program Files\rport\procy.exe`（システムの `PATH` に追加） |

[クライアントのアップデート](/docs/devices/client-pairing/#updating-clients)では、`procy` もクライアントと一緒にインストールまたはアップデートされ、ロールバックも一緒に行われます。`procy` の登場前にインストールされたデバイスには、次のアップデートで `procy` が入り、それまでは従来どおりに動作します。`/usr/local/bin/procy` がすでに別のプログラムの場合、インストーラーとアップデートはそれに手を付けず、その旨を表示します。クライアントはいずれにしてもインストールまたはアップデートされます。

macOSとFreeBSDにはインストーラーがありません。クライアントのアーカイブには `rport` の隣に `procy` が入っているので、両方を手動でコピーします（[デバイスを追加する](/docs/devices/install-and-run-a-client/#by-hand-macos-and-other-systems)をご覧ください）。

デバイスに `procy` があるかどうかを確認するには、`procy service status` を実行します。`procy` が見つからない場合や、`service` コマンドがない場合は、そのデバイスにはまだ入っていません。[クライアントをアップデートする](/docs/devices/client-pairing/#updating-clients)か、[procyがない場合](#without-procy)のコマンドを使ってください。

## procyをインストールしてもデバイスにはならない {#installing-procy-doesnt-make-a-device}

`procy` をインストールしてProcyにサインインしても、そのコンピューターがデバイスになることはなく、誰かがそこにアクセスできるようになることもありません。それができるのはペアリングだけです。**デバイス → デバイスを追加** で表示されるインストールコマンドが、デバイスの認証情報を含むクライアントの設定を書き込み、クライアントを起動します。

## 3つのスイッチ {#three-switches}

`procy` のあるすべてのコンピューターには、3つのスイッチがあります。

| スイッチ | 意味 | `procy login` 後のノートPC | ペアリング後のデバイス |
| --- | --- | --- | --- |
| **Connect out**（外向きの接続） | 他のデバイス上のサービスを使う | オン | 誰かがサインインするまでオフ |
| **Accept connections**（接続の受け入れ） | Procyがこのコンピューター上のサービスにアクセスできるようにする | オフ | オン |
| **Be managed**（管理される） | リモートコマンド、スクリプト、ファイルの受信 | オフ | [インストーラーのオプション](/docs/devices/install-and-run-a-client/#installer-options)での選択による |

- **Connect out** は、`procy login` でサインインしたユーザー、またはAPIトークンを使うユーザーに対してオンになります。ユーザーごとの設定で、デバイスで1人がサインインした場合、オンになるのはその人だけです。
- **Accept connections** は、クライアントがペアリングされて動いているときにオンになります。`rport.conf` の `[client]` セクションの `tunnel_allowed` で、Procyがアクセスできるサービスを制限します。
- **Be managed** は、デバイスがペアリングされ、`rport.conf` でリモートコマンド（`[remote-commands]`）、リモートスクリプト（`[remote-scripts]`）、ファイルの受信（`[file-reception]`）のうち少なくとも1つが有効になっているときにオンになります。変更するには、`rport.conf` を編集して `procy service restart` を実行します。

Be managedがオフでも、Accept connectionsはオンにできます。

### スイッチを確認する {#see-the-switches}

```text
$ sudo "$(command -v procy)" status --switches
This computer: erp-gateway
  Connect out          off   Nobody is signed in to Procy here.
  Accept connections   on    Device erp-gateway on connect.procy.sh. The client is running.
                             Only these services: 127.0.0.1:22, 127.0.0.1:11112
  Be managed           on    Commands on, scripts off, file reception on.
Client: rport 0.31.0 (/usr/local/bin/rport, systemd). Last update: success, 0.30.3 to 0.31.0, 2026-12-20 10:04 UTC.
```

誰かがサインインしたノートPCの場合：

```text
$ procy status --switches
This computer: alex-laptop
  Connect out          on    Signed in to procy.sh as alex (Example Org) until 2027-01-18.
  Accept connections   off   This computer isn't a device. Pairing makes it one.
  Be managed           off   This computer isn't a device.
```

`--switches` を付けない `procy status` の出力は従来と同じです。`procy service` と `procy status --switches` は、利用者のコンピューター上のBash版の `procy` でも動作します。Bash版は代わりに `procy` プログラムを実行します。Linuxでは、一般ユーザーは `rport.conf` を読めません。`sudo` なしの `procy status --switches` は、クライアントが動いているかどうかを表示し、詳細を見るには `sudo` 付きで実行するよう案内します。一部のシステムでは `sudo` が `/usr/local/bin` を検索しないため、例では `sudo` にフルパスを渡しています。`--json` を付けると同じ内容をJSONで出力します。どちらもクライアントのパスワードを表示することはありません。

### クライアント自身が示す内容 {#what-the-client-says-itself}

`rport --print-switches` は、後半の2つのスイッチをJSONで出力して終了します。設定ファイルを読むだけで、接続も変更も行いません。

```shell
sudo rport --print-switches -c /etc/rport/rport.conf
```

Windowsの場合：

```powershell
& 'C:\Program Files\rport\rport.exe' --print-switches -c 'C:\Program Files\rport\rport.conf'
```

```json
{
  "v": 1,
  "accept_connections": {
    "on": true,
    "device": {
      "id": "",
      "name": "erp-gateway",
      "server": "https://connect.procy.sh"
    },
    "tunnel_allowed": ["127.0.0.1:22", "127.0.0.1:11112"],
    "accept_from_server": null,
    "accept_people": null
  },
  "be_managed": {
    "on": true,
    "commands": true,
    "scripts": false,
    "file_reception": true
  },
  "client": {
    "version": "0.32.0"
  }
}
```

- `v` は形式のバージョンです。
- `id` または `name` が空の場合、クライアントはシステムのIDまたはホスト名を使います。
- すべてのサービスが許可されている場合、`tunnel_allowed` は `null` です。
- `rport.conf` で設定されていない場合、`accept_from_server` と `accept_people` は `null` で、両方とも受け入れることを意味します。

クライアントは起動するたびに、同じJSONをデータディレクトリ（Linuxでは `/var/lib/rport`、インストーラーでインストールしたWindowsでは `C:\Program Files\rport\data`）の `switches.json` に書き込みます。`rport.conf` を変更した後は、クライアントを再起動してください。

デバイスのどのユーザーも、データディレクトリを開ければこのファイルを読めます。一部のLinuxシステムでは、このディレクトリがクライアントのユーザー専用に作成されるため、読むには `sudo` が必要です。このファイルにパスワードやその他の認証情報が含まれることはありません。クライアントがファイルを書き込めない場合は、その旨をログに記録し、通常どおり動作します。古いクライアントはこのファイルを書き込みません。

## procy service {#procy-service}

```shell
procy service status [--json]
procy service start | stop | restart [--yes]
procy service logs [-f] [-n LINES]
procy service install --pairing-code CODE --server URL [-- INSTALLER FLAGS]
procy service install --config FILE
procy service update [--unstable] [--server URL] [--wait | --no-wait] [-- UPDATE SCRIPT FLAGS]
procy service update --status [--json]
procy service uninstall [--server URL] [--yes]
```

| コマンド | 内容 |
| --- | --- |
| `status` | クライアントのバージョン、パス、サービスマネージャー、動作しているかどうか、設定ファイル、最後のアップデートの結果。 |
| `start`、`stop`、`restart` | システムのサービスマネージャーでクライアントを起動、停止、再起動し、その後動作しているか停止しているかを確認します。 |
| `logs` | クライアントのログ：`rport.conf` の `log_file`、なければsystemdのジャーナル。`-f` で追跡し、`-n` で行数を指定します。 |
| `install --pairing-code` | **デバイスを追加** のコマンドと同じように、ペアリングコードのインストーラーをダウンロードして実行します。インストーラーのフラグは `--` の後に指定します。 |
| `install --config` | 手動でインストールしたクライアント用：ペアリング済みの `rport.conf` のサービスを登録して起動します。 |
| `update` | **Client update** と同じように[アップデートスクリプト](/docs/devices/client-pairing/#updating-clients)を実行します。スクリプトのフラグは `--` の後に指定し、unstableチャネルには `--unstable` を使います。ターミナルでは結果を待ち、スクリプトからは `--wait` を付けた場合だけ待ちます。`--no-wait` では決して待ちません。 |
| `update --status` | 最後のアップデートの結果：`success`、`rolled_back`、`rollback_failed`、`running` のいずれかと、バージョンと日時。 |
| `uninstall` | インストーラーのアンインストールと同じように、クライアントを削除します。利用者のサインインは残ります。最初に確認を求めます。`--yes` で確認に答えます。 |

`--config FILE` は、別の場所にある設定ファイル用です。`status`、`logs`、`install` で使えます。ほかのコマンドは常にインストール済みのサービスを使います。

`status`、`logs`（ログが読める場合）、`update --status` は一般ユーザーで使えます。それ以外にはrootまたは管理者が必要です。Linux、macOS、FreeBSDでは、ターミナルから `sudo` なしで実行すると、`procy` はその旨を表示して `sudo` で自分自身を実行し直します。スクリプトから実行した場合は、実行すべきコマンドを表示して1で終了します。Windowsでは、ターミナルでは昇格を求めます。スクリプトからは、管理者として開いたターミナルで実行してください。

`sudo` のないシステムでは、`procy` はrootとして実行すべきコマンドを表示します。

`procy service update` と、Linuxでの `procy service uninstall` は、サーバーを知っている必要があります。`--server`、またはインストーラーや最後のアップデートが `procy.json` に保存したアドレスを使います。`procy` の登場前にインストールされたデバイスには、最初のアップデートまで `procy.json` がありません。それまでは `--server https://procy.sh`（または自分のサーバーのアドレス）を付けてください。`https` を使ってください。平文の `http` では、経路上の誰でも、その後管理者として実行されるスクリプトを改ざんできます。`procy` はそれについて警告します。

自分で `sudo procy` と入力した場合、RHEL、Rockyなど `sudo` が `/usr/local/bin` を検索しないシステムでは、「command not found」と表示されます。その場合は `sudo "$(command -v procy)"` を使ってください。

macOSとFreeBSDには、まだインストーラーもアップデートスクリプトもありません。そこでは `install --pairing-code` と `update` はその旨を表示して1で終了します。`install --config` とほかのコマンドは動作します。

### Procy経由で操作する場合 {#over-procy-itself}

停止しようとしているクライアントそのものを通じてデバイスに接続している場合があります。たとえば、`procy ssh` やリモートコマンドで接続している場合です。`procy` はそれを考慮します。

- **`restart`** はバックグラウンドで実行されます。接続は切れますが、クライアントは再び起動されます。接続し直して `procy service status` を確認してください。
- **`stop` と `uninstall`** はデバイスをオフラインにし、誰もProcy経由で元に戻せなくなります。クライアント自身の接続を通じて実行した場合、`procy` はその旨を表示して確認を求めます。スクリプトからは、`--yes` がなければ何も変更しません。その後、バックグラウンドで処理を完了します。

`procy` は、このデバイスのクライアントを通じて来たリモートコマンドとSSHセッションを認識します。別のデバイスを経由してこのデバイスに届いた接続は認識できません。Windowsのリモートデスクトップセッションでは判別できないため、常に確認を求めます。

### Windowsでのアンインストール {#uninstalling-on-windows}

`procy service uninstall` は、インストーラー（ペアリング）がセットアップしたクライアントを削除します。MSIでインストールしたクライアントは **設定 → アプリ** から削除します。`procy` はその旨を表示します。Windowsは実行中のプログラムを削除できないため、`procy` は、管理者しか開けない `C:\Windows\Temp` 内のフォルダーにある自分のコピーからアンインストールを実行します。Windowsは次の再起動時にそのコピーを削除します。

### 終了コード {#exit-codes}

| コード | 意味 |
| --- | --- |
| 0 | 完了。`update --status` の場合：最後のアップデートは成功しました |
| 1 | エラー |
| 2 | 使い方の誤り |
| 10 | アップデートを実行中 |
| 11 | アップデートはロールバックされました：古いバージョンが再び動作しています |
| 12 | アップデートに失敗し、ロールバックにも失敗しました |
| 13 | アップデートの記録がありません |

`procy service update` は、結果を待つ場合にも11と12で終了します。

## 2つのID {#two-identities}

デバイスには2種類の認証情報があり、`procy` が一方をもう一方の代わりに使うことはありません。

| | 利用者のサインイン | デバイスの認証情報 |
| --- | --- | --- |
| 作成するもの | `procy login` | ペアリング |
| 保存場所 | そのユーザーの `~/.config/procy`（Windows：`%APPDATA%\Procy`） | `/etc/rport/rport.conf`（Windows：`C:\Program Files\rport\rport.conf`） |
| 与えるもの | 期限が切れるまで、その人に許可されていること | このデバイスとサーバーの接続だけ |

- `procy service` と `procy status` は、デバイスの認証情報をどこにも送らず、表示もしません。
- `procy login` は `/etc/rport` や `C:\Program Files\rport` の下には決して書き込まず、クライアント自身のアカウント（`rport`、WindowsではLocal System）として実行されることを拒否します。
- rootとして実行した場合、`procy service` はサーバーのアドレスを、コマンドライン、`/etc/rport/procy.json`、`rport.conf` からのみ取得し、ユーザーのサインインや環境変数からは取得しません。

`procy.json`（`/etc/rport/procy.json`、`C:\Program Files\rport\procy.json`）には、ペアリングのアドレスと `procy` のインストール場所が入っています。認証情報が含まれることはありません。

## WindowsではSSHは不要 {#windows-needs-no-ssh}

インストーラー、アップデート、MSI、`procy service` のどれも、SSHを求めたりインストールしたりしません。リモートデスクトップはSSHなしで動作します。

## procyがない場合 {#without-procy}

`procy` のないデバイスでは、同じ作業を従来どおりの方法で行えます。

| 作業 | Linux | Windows |
| --- | --- | --- |
| ステータス | `systemctl status rport` | `Get-Service rport` |
| 再起動 | `sudo systemctl restart rport` | `Restart-Service rport`（管理者として） |
| ログ | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| アップデート | [アップデートスクリプト](/docs/devices/client-pairing/#updating-clients) | [アップデートスクリプト](/docs/devices/client-pairing/#updating-clients) |
| 最後のアップデート | `/var/lib/rport-update/status.json` | `C:\Program Files\rport\update\status.json` |

systemdのないLinuxでは、`sudo rc-service rport restart`（OpenRC）または `sudo service rport restart` を使います。
