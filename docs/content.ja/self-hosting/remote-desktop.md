---
title: "セルフホストのサーバーでリモートデスクトップを使う（guacd）"
weight: 45
slug: remote-desktop
source_hash: d08dba2f335446cea9ae64f0751bca50a8412e513e4e61c40a3f0c3601f327ad
---
{{< toc >}}

[ブラウザーでのリモートデスクトップ](/docs/remote-access/remote-desktop/)には、サーバーにもう1つプログラムが必要です。[Apache Guacamole](https://guacamole.apache.org/)のうちRDPを扱う部分である、`guacd` 1.6以降です。Guacamoleのそれ以外の部分は必要ありません。`guacd` を設定するまで、Procyはリモートデスクトップを提供しません。

## 仕組み {#how-it-works}

{{< mermaid class="text-center">}}
flowchart LR
  0[ブラウザー] -->|HTTPS| 1[Procyサーバー] -->|ポート4822| 2[guacd] -->|デスクトップごとに1つのポート| 1 -->|既存の接続| 3[Procyクライアント] --> 4[RDP]
{{< /mermaid >}}

`guacd` がデバイスに接続することはありません。デスクトップごとに、`rportd` は `127.0.0.1` 上に1つの接続だけを受け付けるポートを開きます。その接続は、このデスクトップの `guacd` 接続にだけ渡されたシークレットを示す必要があります。マシン上のほかのプログラムがそのポートを使っても、何もできません。

`guacd` はリモートのマシンが送ってくるデータを読み、しかもC言語で書かれています。そのため、**囲い込んで** 動かしてください。つまり、特権なしで、`rportd` のポート以外には接続できないようにします。そうしないと、悪意のあるマシンが `guacd` に侵入した場合、そこからデータベース、内部ネットワーク、クラウドのメタデータサーバーに到達できてしまいます。以下の手順でこれを行います。

## guacdを1つにするか、デスクトップごとに用意するか {#one-guacd-or-one-for-each-desktop}

囲い込みによって `guacd` はほかのものから隔離されますが、デスクトップ同士は隔離されません。`guacd` にはデスクトップごとのプロセスがあり、各プロセスはほかのプロセスの開いている接続と、新しい接続が届くポートを引き継ぎます。そのため、`guacd` が1つの場合、**自分のデスクトップのプロセスに侵入したマシンは、そのサーバー上のすべてのデスクトップを手に入れたものとして扱う必要があります**。開いているデスクトップを見たり操作したりでき、その後に開かれるデスクトップのユーザー名とパスワードを入手できます。

* **`guacd` を1つ**（手順1～4）にするのは簡単です。すべてのユーザーがいずれにしてもすべてのデバイスを使ってよく、デバイスを信頼している場合に使ってください。
* **デスクトップごとに1つ**（[後述](#one-guacd-for-each-desktop)）にすると、それらを隔離できます。互いを信頼していない人々や、管理下にないマシンがサーバーを共有する場合に使ってください。

## 1. 囲い込みを設定する {#1-set-up-the-fence}

これは、ユーザーID 4822で動作する `guacd` に対して、`nftables`（`apt install nftables` または `dnf install nftables`）で行います。次の内容を `/etc/guacd.nft` として保存します。

```shell
#!/usr/sbin/nft -f
# guacdが接続できるもの: rportdのデスクトップ用ポート（[remote_desktop] bridge_ports）だけ。
table inet guacd_fence
delete table inet guacd_fence
table inet guacd_fence {
  chain output {
    type filter hook output priority filter; policy accept;
    meta skuid 4822 jump guacd
    oifname "lo" ip daddr 127.0.0.1 tcp dport 31000-31099 ct state new meta skuid != 4822 reject with tcp reset
  }
  chain guacd {
    ct state established accept
    oifname "lo" ip daddr 127.0.0.1 tcp dport 31000-31099 accept
    counter reject
  }
}
```

これを起動時に、何かが `guacd` を起動できるようになる前に読み込みます。次の内容を `/etc/systemd/system/guacd-fence.service` として保存します。

```ini
[Unit]
Description=What guacd may connect to
After=nftables.service
PartOf=nftables.service
Before=docker.service guacd.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f /etc/guacd.nft

[Install]
WantedBy=multi-user.target
```

```shell
systemctl daemon-reload
systemctl enable --now guacd-fence
```

`nftables.service` は、起動時と再読み込み時にすべてのルールを削除します。`systemctl edit nftables` で、囲い込みを再び読み込むか、それに失敗した場合は `guacd` を停止するようにしてください（パッケージの場合は、`docker stop guacd` の代わりに `systemctl stop guacd` と書きます）。

```ini
[Service]
ExecStartPost=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
ExecReload=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
```

ご自身の `nft flush ruleset` など、サーバー上の別のツールがすべてのルールを置き換える場合は、そこにもこのファイルを含めてください。

## 2. guacdをインストールする {#2-install-guacd}

### Dockerで {#with-docker}

```shell
docker run -d --name guacd --restart unless-stopped \
  --network host --user 4822:4822 \
  --read-only --tmpfs /tmp -e HOME=/tmp \
  --cap-drop ALL --security-opt no-new-privileges \
  --memory 1g --memory-swap 1g --pids-limit 1024 \
  guacamole/guacd:1.6.0 -b 127.0.0.1 -l 4822 -L warning
```

このまま使ってください。`--network host` と `--user 4822:4822` の組み合わせに囲い込みが適用され、`-b 127.0.0.1` でほかからの接続を防ぎます。`-p` でポートを公開しないでください。rootless Dockerやユーザー名前空間（`userns-remap`）では、サーバー上のユーザーIDが別のものになるため、囲い込みは適用されません。

### パッケージで {#as-a-package}

EPEL 9と10（RHEL、AlmaLinux、Rocky Linux）には `guacd` 1.6があります。DebianとUbuntuのパッケージは古いか存在しないため、そこではDockerを使ってください。

```shell
dnf install epel-release
dnf install guacd libguac-client-rdp
groupadd --system --gid 4822 procy-guacd
useradd --system --uid 4822 --gid 4822 --no-create-home --shell /sbin/nologin procy-guacd
```

`systemctl edit guacd` で、囲い込みのユーザーIDを与え、必要のないものを取り除きます。

```ini
[Service]
User=4822
Group=4822
ExecStart=
ExecStart=/usr/sbin/guacd -f -b 127.0.0.1 -l 4822 -L warning
Environment=HOME=/tmp
MemoryMax=1G
CapabilityBoundingSet=
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
```

そのあと `systemctl enable --now guacd` を実行します。

## 3. サーバーを設定する {#3-configure-the-server}

`rportd.conf` に次を追加し、`rportd` を再起動します。

```toml
[remote_desktop]
  guacd_address = "127.0.0.1:4822"
  ## 囲い込みが許可するポート
  bridge_ports = "31000-31099"
  ## 全ユーザー合計で同時に開けるデスクトップの数
  max_sessions = 10
  ## そのうち1つの組織が持てる数。指定しなければ、すべて
  # max_sessions_per_organization = 5
```

ほかの人を締め出すことがないよう、1人のユーザーが使えるのは最大で `max_sessions` の半分です。すべてが使用中の場合、30秒以上前に閉じられたタブのデスクトップが新しいデスクトップのために枠を空けます。同じユーザーの新しいデスクトップのためなら、3秒後に空けます。

`guacd` は `rportd` と同じマシンに置いてください。両者の間の接続は暗号化されておらず、パスワードがそこを通ります。

これで、`GET /api/v1/status` の `capabilities` に `"remote_desktop": true` が表示され、Windowsのデバイスには **リモートデスクトップ** ボタンが表示されます。表示されない場合は、`rportd` のログで `guacd` を探してください。

これは `[server]` セクションの `guacd_address` とは別のものです。そちらは[プロキシを使うRDPトンネル](/docs/remote-access/rdp-proxy/)用です。両者は同じ `guacd` を使えますが、この囲い込みを使うと、それらのトンネルは動作しません。

## 4. 囲い込みを確認する {#4-check-the-fence}

次のコマンドは、どれもすぐに失敗する必要があります。`4822` は `guacd` を実行するユーザーです。

```shell
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 https://example.com
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 http://127.0.0.1:3000   # ProcyのAPIのアドレス
```

`systemctl reload nftables` のあとにも、もう一度試してください。

## デスクトップごとにguacdを1つ {#one-guacd-for-each-desktop}

この場合、各 `guacd` は一度に1つのデスクトップだけを扱い、専用のユーザーと専用のネットワークを持ちます。そのネットワークには `rportd` 以外何もありません。別のデスクトップを扱う前に、`systemd` がそのすべてのプロセスとネットワークを終了し、新たに起動します。`rportd` はそれを待ち、以前にデスクトップを扱った `guacd` にパスワードを渡すことはありません。再起動は、`rportd` だけが使え、ほかのことは何もできないUnixソケットを通じて要求します。

`systemd` 252以降、`nftables`、`iproute2` のあるLinuxと、Dockerまたは `guacd` 1.6のパッケージが必要です。`rportd` はユーザー `rport` で動作している必要があります。ファイルは[opt/guacd/each](https://github.com/pohcee/procy-server/tree/main/opt/guacd/each)にあります。手順1～4の代わりに、次を実行します。

```shell
git clone --depth 1 https://github.com/pohcee/procy-server
cd procy-server/opt/guacd/each
./install.sh docker 3    # または: ./install.sh package 3
```

数字は、同時に開けるデスクトップの数です。`docker` の場合、イメージはダウンロードされて `/opt/guacd` に展開されるだけで、コンテナーは動きません。`--network host` のコンテナー同士は、開いている接続を互いに渡せてしまうからです。`guacd` は `guacd@4831`、`guacd@4832` などのサービスとして動作します。別の数にするには、スクリプトを再実行します。新しいイメージを使う場合は `GUACD_IMAGE` に指定して再実行します。

次に、`rportd.conf` に以下を追加し、`rportd` を再起動します。

```toml
[remote_desktop]
  ## これらの各ポートにguacdが1つずつ
  guacd_address = "127.0.0.1:4831-4833"
  guacd_restart_socket = "/run/guacd-restart.sock"
  ## 各guacdに1つのポート: 同じ番号の先頭に2を付けたもの
  bridge_ports = "24831-24833"
```

一組の `guacd` を使えるのは、1つの `rportd` だけです。

確認するには、誰もデスクトップを開いていないときに、rootで `./test.sh` を実行します。これは、データベースへの到達や、自分のポートを別の `guacd` に渡すことなど、侵入された `guacd` ができそうなことを試し、すべてのデスクトップを終了します。各行には `ok`、`WRONG`、またはマシンで確認できないものについては `SKIP` が表示されます。`python3` と、少なくとも3つの `guacd` が必要です。

サービスマネージャーが拒否したと `rportd` がログに記録した場合、その理由は `journalctl -u 'guacd-restart@*'` で分かります。`rportd` はその `guacd` を使わず、15秒ごとに再試行します。

## メモリー {#memory}

1920 × 1080のデスクトップには、約80 MBが必要です（`guacd` で75 MB、`rportd` で5 MB。`xrdp` で測定）。デスクトップのない `guacd` は10 MBです。デスクトップごとに `guacd` を用意する場合は、その接続用に3 MBを加えます。Windowsは、画像を一度だけ送るために相手側に保持しておくため、最大で100 MB多く使うことがあります。そのため、デスクトップ1つあたり200 MBを見込んでください。最大のデスクトップである3840 × 2160は、`xrdp` で約260 MBが必要です。ユーザーがそうした画面を使う場合は、400 MBを見込んでください。`max_sessions` にこれを掛けたものが `guacd` に必要な量です。上記のメモリーの上限もそれに合わせてください。

動きの少ないデスクトップでは、CPUはほとんど使いません。全画面の動画を表示するデスクトップは、CPUコアを1つ以上使います。デバイスも扱う小さなサーバーでは、`guacd` に上限（`--cpus 1.5`、パッケージでは `CPUQuota=150%`）を設定してください。

## リバースプロキシ {#reverse-proxy}

[ターミナル](/docs/remote-access/terminal/#self-hosted-settings)と同じく、`/api/v1/ws/` 以下のWebSocketを長時間開いたままにできるようにしてください。たとえば、nginxでは `proxy_read_timeout 24h;` です。APIプロセスが複数ある場合は、それぞれがそのマシン上に専用の `guacd` とポートを持つ必要があり、ロードバランサーはブラウザーを毎回同じプロセスに送る必要があります（Cookieによるアフィニティ）。そうしないと、接続が切れたデスクトップは改めて接続するよう求めます。

## 更新 {#updates}

`guacd` は、ユーザーが接続するすべてのマシンにさらされています。[Guacamoleのセキュリティ情報](https://guacamole.apache.org/security/)を確認し、修正が出たら速やかに更新してください。`guacd` が再起動すると、開いているデスクトップは終了します。ユーザーが再接続すると、プログラムは終了したときの状態のまま残っています。
