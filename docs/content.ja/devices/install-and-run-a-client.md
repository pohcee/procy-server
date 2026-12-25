---
title: "デバイスを追加する：Procyクライアントのインストール（Linux、Windows、macOS）"
weight: 10
slug: install-and-run-a-client
source_hash: f4bd826a95c2ea743ad085824be75d37e4df83397bb7639c96fb486a3668798f
---
{{< toc >}}

デバイスは、Procyクライアント（`rport`）がその上で動いてサーバーに接続すると、Procyに参加します。このページでは、クライアントのインストール方法を説明します。LinuxとWindowsではWebインターフェースの1行のインストーラーで、macOSやその他のシステムでは手動でインストールします。ホスト型Procyとセルフホストのサーバーの両方に当てはまります。

## インストーラーを使う（LinuxとWindows） {#with-the-installer-linux-and-windows}

Webインターフェースがデバイスの認証情報を作成し、クライアントをインストール・設定する1行のコマンドを表示します。これを[ペアリング](/docs/devices/client-pairing/)と呼びます。ホスト型Procyではそのまま使えます。セルフホストのサーバーでは、先に[ペアリングを有効に](/docs/devices/client-pairing/#enable-pairing-self-hosted)してください。

1. **デバイス** を開き、**デバイスを追加** を選びます。
2. デバイスの **ID** を入力するか生成されたものをそのまま使い、12文字以上の **パスワード**（英字、数字、`_ + - . :`）を入力して確定します。
3. **クライアントをインストール** ダイアログで、デバイスが使う接続URLを選びます。ホスト型Procyでは `https://connect.procy.sh` のままにします。
4. [インストーラーのオプション](#installer-options)を選びます。
5. デバイスのシステム用のコマンドをコピーし、デバイスで実行します。

Linuxでは、rootとして、または `sudo` を付けて実行します。

```shell
curl -fsSL https://procy.sh/pairing/<code> -o rport-installer.sh && sudo sh rport-installer.sh -x -r
```

Windowsでは、管理者として開いたPowerShellで実行します。

```powershell
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$url="https://procy.sh/pairing/<code>"
try {
  Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile "rport-installer.ps1"
} catch {
  Write-Warning "Download failed: $_"
  Remove-Item rport-installer.ps1 -ErrorAction SilentlyContinue
}
powershell -ExecutionPolicy Bypass -File .\rport-installer.ps1 -x -r
```

インストーラーは、デバイスがサーバーに到達できることを確認し、クライアントをダウンロードして検証し、設定を書き込み、サービスとしてインストールして起動します。接続の問題や一時的なサーバーエラーの場合は、しばらく再試行します。サーバーに到達できないままの場合、インストーラーは停止してその旨を表示します。数秒後、デバイスが **デバイス** ページに表示されます。

コマンドには、1回だけ使えて1時間で期限切れになるコードが含まれています。インストーラーのダウンロードに失敗した場合（たとえば、使用済みまたは期限切れのコードで「error: 404」となった場合）、何も実行されません。新しいコードを取得するには、**設定 → デバイス認証情報** を開き、デバイスのIDを探して、操作メニューの **クライアントをインストール** を選びます。

ホスト型ProcyとPostgresを使うサーバーでは、パスワードはハッシュとしてのみ保存されるため、**デバイスを追加** ダイアログを閉じると再び表示することはできません。その場合、**クライアントをインストール** に **新しいパスワードを生成** が表示されます。これは認証情報のパスワードを新しいものに置き換え、一度だけ表示し、そのパスワードでインストールコマンドを作成します。古いパスワードをすでに使っているデバイスは、次のログイン（再接続または再起動）まで接続されたままで、その後は、新しいコマンドでクライアントを再インストールするか、`auth` 設定に新しいパスワードを入れるまで接続できなくなります。[API](/docs/self-hosting/client-authentication/#manage-credentials-through-the-api)では `POST /clients-auth/{id}/password` で同じことができます。

{{< hint type=note >}}
1組の認証情報は1台のデバイス用です。別のデバイスを追加するには、もう一度 **デバイスを追加** を選んでください。
{{< /hint >}}

### インストーラーのオプション {#installer-options}

| オプション | フラグ | 内容 |
| --- | --- | --- |
| リモートのスクリプトとコマンドを有効にする | `-x` | Procyがデバイスで任意の[コマンドやスクリプト](/docs/automation/command-execution/)を実行できるようにします。指定しない場合、リモートコマンドは無効です。 |
| リモートのスクリプトとコマンドにsudo権限を与える | `-s` | Linuxのみ。クライアントのユーザーが `sudo` で何でも実行できるようにします（`/etc/sudoers.d/rport-all-cmd`）。 |
| ファイル転送を有効にする | `-r` | デバイスに[ファイルを送れる](/docs/automation/file-reception/)ようにします。 |
| ファイル転送のsudo権限を有効にする | `-b` | Linuxのみ。受信したファイルをどこにでも書き込めるようにします。`-r` が必要です。 |
| Procyクライアントと一緒にTacoscriptをインストールする | `-i` | スクリプトインタープリターのTacoscriptもインストールします。 |

{{< hint type=note >}}
Linuxでは、現在インストーラーは `-r` と `-b` を無視します。どのようにインストールしても、ファイルの受信はsudo権限なしで有効になります。[アップデートスクリプト](/docs/devices/client-pairing/#updating-clients)は両方のフラグを適用します。Windowsでは、ファイルの受信は `-r` を指定した場合にのみ有効です。
{{< /hint >}}

Linuxのインストーラーは、`-g <tag>`（タグを追加）、`-a <user>`（`rport` 以外のユーザーとしてクライアントを実行）、`-l`（SELinux）、`-d`（`/etc/machine-id` の代わりにランダムなID）、`-u`（アンインストール）も受け付けます。すべてのオプションを確認するには `sh rport-installer.sh -h` を実行してください。

### インストーラーがセットアップするもの {#what-the-installer-sets-up}

| | Linux | Windows |
| --- | --- | --- |
| プログラム | `/usr/local/bin/rport` | `C:\Program Files\rport\rport.exe` |
| 設定 | `/etc/rport/rport.conf` | `C:\Program Files\rport\rport.conf` |
| ログ | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| サービス | `rport`（systemdまたはOpenRC） | `rport` |
| 実行ユーザー | `rport` ユーザー | Local System |
| [`procy`](/docs/devices/procy-on-a-device/) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`（システムの `PATH` に追加） |
| その設定 | `/etc/rport/procy.json` | `C:\Program Files\rport\procy.json` |

`procy` を含むクライアントリリースのインストーラーは、`procy` もクライアントの隣に配置します。そのため、デバイス上で `procy service` を使ってクライアントの確認、再起動、アップデートができます（[デバイス上のprocy](/docs/devices/procy-on-a-device/)をご覧ください）。`procy.json` には `procy service update` が使うペアリングのアドレスが入っており、認証情報は含まれません。`/usr/local/bin/procy` がすでに別のプログラムの場合、インストーラーはそれに手を付けず、その旨を表示します。この方法で `procy` をインストールしても、誰もサインインした状態にはなりません。

インストーラーは、デバイスの市区町村と国をラベルとして含む[属性ファイル](/docs/devices/attributes/)も書き込みます。Debian、Ubuntu、SUSEでは、クライアントが[アップデートの状況](/docs/devices/supervising-update-status/)を読み取るのに必要なsudoのルールも書き込みます。

クライアントを最新の状態に保つ方法については、[クライアントのアップデート](/docs/devices/client-pairing/#updating-clients)をご覧ください。

## 手動でインストールする（macOSとその他のシステム） {#by-hand-macos-and-other-systems}

インストーラーが対応しているのはLinuxとWindowsです。macOS、FreeBSD、またはインストーラーのないシステムでは、クライアントを手動でインストールします。次のものが必要です。

- **接続URL**：ホスト型Procyでは `https://connect.procy.sh`、それ以外ではサーバーの `[server] url`。
- サーバーの **フィンガープリント**：**設定 → サーバー情報** に表示されます。
- **クライアントIDとパスワード**：**設定 → デバイス認証情報** で **認証情報を追加** を使って作成します。

すべてのシステム向けのクライアントパッケージは[リリースページ](https://github.com/pohcee/procy-server/releases/latest)にあります。

### macOS {#macos}

クライアントをダウンロードし、ディレクトリを作成します。

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
curl -L -o rport-mac.tar.gz \
  "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_darwin_$(uname -m).tar.gz"
test -e /usr/local/bin/ || sudo mkdir /usr/local/bin
sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ rport
rport --version
tar tzf rport-mac.tar.gz | grep -qx procy && sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ procy
sudo mkdir -p /etc/rport /private/var/log/rport /private/var/lib/rport
sudo tar xzf rport-mac.tar.gz -C /etc/rport rport.example.conf
sudo mv /etc/rport/rport.example.conf /etc/rport/rport.conf
```

設定ファイルにサーバー、認証情報、フィンガープリントを設定します。

```shell
CONNECT_URL="https://connect.procy.sh"
FINGERPRINT="<FINGERPRINT>"
CLIENT_ID="<CLIENT_ID>"
PASSWORD="<CLIENT_PASSWORD>"
CONFIG_FILE=/etc/rport/rport.conf
sudo sed -i '' "s|#*server = .*|server = \"${CONNECT_URL}\"|g" "$CONFIG_FILE"
sudo sed -i '' "s/#*auth = .*/auth = \"${CLIENT_ID}:${PASSWORD}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*fingerprint = .*/fingerprint = \"${FINGERPRINT}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = .*C.*Program Files.*/""/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = /log_file = /g" "$CONFIG_FILE"
```

まずフォアグラウンドでテストします。

```shell
sudo rport -c /etc/rport/rport.conf
```

正常に動作している場合は何も表示されず、デバイスがWebインターフェースに表示されます。Ctrl+Cで停止します。

クライアントは、rootでも組み込みの `daemon` ユーザーでもなく、専用のユーザーで実行してください。システムユーザー `rport` を作成します。

```shell
cat <<"EOF" | sudo bash
set -e
username="rport"
if id ${username} >/dev/null 2>&1; then echo "User ${username} exists"; exit 0; fi
for (( uid = 500;; --uid )); do
  if ! id -u $uid &>/dev/null && ! dscl /Local/Default -ls Groups gid | grep -q [^0-9]$uid\$; then
    dscl /Local/Default -create Groups/_$username
    dscl /Local/Default -create Groups/_$username Password \*
    dscl /Local/Default -create Groups/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Groups/_$username RealName "Procy client"
    dscl /Local/Default -create Groups/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username
    dscl /Local/Default -create Users/_$username NFSHomeDirectory /private/var/lib/rport
    dscl /Local/Default -create Users/_$username Password \*
    dscl /Local/Default -create Users/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Users/_$username RealName "Procy client"
    dscl /Local/Default -create Users/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username UniqueID $uid
    dscl /Local/Default -create Users/_$username UserShell /bin/sh
    dscl /Local/Default -delete /Users/_$username AuthenticationAuthority
    dscl /Local/Default -delete /Users/_$username PasswordPolicyOptions
    break
  fi
done
chown rport /private/var/log/rport /private/var/lib/rport
EOF
```

`procy` でサービスをインストールして起動します。`procy` は先に `rport.conf` にサーバーと認証情報があることを確認します。

```shell
procy service install --config /etc/rport/rport.conf
procy service status
```

`procy` が登場する前のリリースでは、アーカイブに `procy` が含まれていません。その場合は、`rport` 自体でサービスをインストールして起動します。

```shell
sudo rport --service install --service-user rport -c /etc/rport/rport.conf
sudo rport --service start
sudo launchctl list | grep "rport$"
```

クライアントが動作している場合、最初の列にはプロセスIDが表示されます（例：`9942 0 rport`）。代わりに `-` と表示される場合は、サービスはインストールされているもののクライアントが起動できていません。よくある原因は、`rport` ユーザーがログディレクトリに書き込めないことです。エラーを確認するには、`/Library/LaunchDaemons/rport.plist` の `StandardOutPath` と `StandardErrorPath` を `/tmp` の下のファイルに設定し、再読み込みします。

```shell
sudo launchctl unload /Library/LaunchDaemons/rport.plist
sudo launchctl load /Library/LaunchDaemons/rport.plist
sudo launchctl start rport
```

サービスは起動時に開始されます。`procy service restart` と `procy service logs` で、クライアントの再起動とログの表示ができます。macOSにはまだアップデートスクリプトがありません。クライアントをアップデートするには、`rport`（と `procy`）を新しいアーカイブのファイルに置き換えて、サービスを再起動します。

### その他のシステム {#other-systems}

その他のシステムでは、[リリースページ](https://github.com/pohcee/procy-server/releases/latest)から使っているシステムとアーキテクチャー用のアーカイブをダウンロードし、`rport` をパスの通ったディレクトリにコピーして、同梱の `rport.example.conf` をもとに設定します。`[client]` セクションで `server`、`auth`、`fingerprint` を設定してください。アーカイブに `procy` が含まれている場合（たとえばFreeBSD）は、それを `rport` の隣にコピーし、システムユーザー `rport` を作成して、`procy service install --config <config file>` を実行します。これにより、ユーザー `rport` として動作するサービスが登録され、起動されます。`procy` がない場合は、システムが対応していれば、`rport --service install -c <config file>` でサービスとして登録できます。

## デバイスが受け入れるもの {#what-the-device-accepts}

既定では、デバイスはProcyが行えるすべての接続を受け入れます。`rport.conf` の `[connections]` セクションで、2種類の接続を拒否できます。

```toml
[connections]
  ## Connections that the Procy server makes itself: terminal, desktop, files and web pages on the website, drives
  ## (procy mount), public ports, and older versions of procy. These can be read on the server.
  #accept_from_server = true
  ## People who use procy on their own computer. Their connections are encrypted to this device.
  #accept_people = true
```

変更した後はクライアントを再起動してください。

**`accept_from_server = false`** は、Procyサーバー自身が行うものを拒否します。Webサイトのターミナル、リモートデスクトップ、ファイル、[ドライブ](/docs/remote-access/drives/)、デバイス自身の `remotes` を含む[ポートトンネル](/docs/remote-access/managing-tunnels/)、デバイスまで暗号化されない `procy` の接続です。利用者は引き続き、自分のコンピューターからデバイスまで暗号化された `procy ssh`、`procy rdp`、`procy forward` で接続できます。

**`accept_people = false`** は、利用者のコンピューター上の [`procy`](/docs/remote-access/connecting-with-procy/) を拒否します。`forward`、`connect`、`ssh`、`scp`、`rsync`、`sshfs`、`rdp` で、APIトークンを使うスクリプトからの接続も含みます。`accept_from_server` も `false` でない限り、Webサイト、ドライブ、トンネルは引き続き使えます。

- **コマンド、スクリプト、ファイルの受信には影響しません。** これらはデバイスを管理するための手段であってデバイスへの接続ではなく、独自の設定があります。
- **`tunnel_allowed` は従来どおり両方に適用されます。** 受け入れられた接続でも、到達できるのは `tunnel_allowed` に列挙された宛先だけです。
- **デバイス自身の `remotes` には `accept_from_server` が必要です。** `accept_from_server = false` の場合、クライアントは `remotes` を無視し、`remotes are ignored: [connections] accept_from_server = false` とログに記録して、`remotes` なしで接続します。
- **デバイスが強制します。** サーバーが何をしても、デバイスは受け入れない接続を拒否します。サーバーもこの設定を把握しており、代わりに使える方法を示すメッセージとともに早い段階で拒否します。

デバイスのページには、デバイスが何を受け入れるかが表示されます。「接続を受け付ける相手：Procyサーバー」と「procyを使うユーザー」に、それぞれ「はい」または「いいえ」が表示されます。古いクライアントにはこれらの設定がなく両方を受け入れるので、ページには何も表示されません。

デバイスがサーバーを受け入れない場合、Webサイトには「NAMEはProcyサーバーからの接続を受け付けないため、Webサイトからターミナル、デスクトップ、ファイルを開けません。お使いのコンピューターから：…」と、使える方法（`procy ssh NAME`、Windowsデバイスでは `procy rdp NAME`）が表示されます。Windowsでは、どれもSSHを必要としません。

**他人が管理するProcyサーバーを締め出すには**、両方を `false` に設定します。そうしないと、サーバーが自分で選んだ鍵を利用者の鍵として保証できてしまいます。サーバーの判断にかかわらずデバイスが受け入れる利用者の鍵のリスト（`people_keys`）は、まだ利用できません。両方を `false` にすると、残るのはコマンド、スクリプト、ファイルの受信だけです。

### 中断しても途切れない接続 {#connections-that-survive-a-break}

利用者の `procy` の接続（`ssh`、`scp`、`rsync`、`rdp`、`forward`）は、経路が短時間途切れても続きます。Procyサーバーの再起動やアップデート、どちらかの側でのネットワークの変化などです。アプリケーションからは一時停止したように見え、その後そのまま続きます。何も失われず、何も繰り返されません。その間、デバイスはサービス（sshd、RDPなど）への接続を開いたままにします。`[connections]` の3つの設定でこれを制御します。

```toml
[connections]
  #resume = true
  #resume_hold = '90s'
  #resume_memory = '64MiB'
```

- **`resume`** を `false` にすると無効になります。その場合、接続は従来どおり中断時に終了します。
- **`resume_hold`** は、経路が途切れた接続をデバイスが保持する時間で、`10s` から `10m` まで指定できます。この時間が過ぎると、サービスへの接続を閉じます。
- **`resume_memory`** は、これらすべての接続のデータに使うメモリの上限で、`1MiB` から `4GiB` まで指定できます。上限を超えると、新しい接続は引き続き使えますが、次の中断時に終了します。小さなデバイスでは `'8MiB'` に設定してもかまいません。

使えない値を指定してもクライアントは停止しません。誤りをログに記録し、既定値を使います。変更した後はクライアントを再起動してください。

このような接続が開いている間、デバイスは5秒ごとにサーバーとの接続を確認し、20秒間何も届かなければ接続が失われたものとみなします。経路が途切れた接続を保持している間は、5秒以内に再接続します。保持している接続は、利用者がデバイスへのアクセス権を失った場合、約15秒以内に閉じられます。中断中に利用者がサインアウトした場合は、誰も接続を続けられないため、保持時間の終わりに閉じられます。

できないこと：クライアントや利用者の `procy` を再起動すると、従来どおり接続は終了します。この機能には、クライアント、サーバー、`procy` のすべてが対応している必要があります。古いものが1つでもあると、接続は従来どおりに動作します。

## 接続を確認する {#check-the-connection}

デバイスが表示されない場合：

- クライアントのログを確認します（上の表をご覧ください）。
- デバイスがサーバーに到達できることを確認します。ホスト型Procyについては[ネットワーク要件](/docs/hosted/network-requirements/#checking-from-a-device)をご覧ください。
- **設定 → デバイス認証情報** に認証情報がまだ存在し、ほかのデバイスがそれを使っていないことを確認します。

## デバイスを削除する {#remove-a-device}

1. デバイスでクライアントをアンインストールします。`procy service uninstall` を実行するか（Windowsでは管理者権限を求められます）、Linuxではインストーラーを `-u` 付きで実行します。`procy` のないその他のシステムでは、`rport --service uninstall` を実行してファイルを削除します。デバイス上での利用者の `procy` のサインインはそのまま残ります。
2. Webインターフェースで、デバイスを削除し、**設定 → デバイス認証情報** でその認証情報を削除します。認証情報が残っているデバイスは、再び接続できます。
