---
title: "OSアップデートの状況：保留中の更新とセキュリティ更新を確認"
weight: 50
slug: supervising-update-status
source_hash: 1c6893d024d044c38ff6c43f1122d5223e435e69616da4e93b844987d1513e82
---
{{< toc >}}

Procyクライアントは、デバイスで保留中のOSアップデートを定期的に確認し、その概要をサーバーに報告します。各デバイスにサインインしなくても、すべてのデバイスのパッチレベルを1か所で確認できます。このページはホスト型Procyとセルフホストのサーバーの両方に当てはまります。

このページで扱うのはOSのアップデートです。Procyクライアント自体の最後のアップデートの結果を確認するには、デバイスで `procy service update --status` を実行してください（[クライアントのアップデート](/docs/devices/client-pairing/#updating-clients)をご覧ください）。

## 確認する場所 {#where-to-see-it}

デバイスを開き、**インベントリ** タブに移動します。**アップデートの状況** カードには、保留中のアップデートとセキュリティアップデートの数、再起動が保留されているかどうか、クライアントが最後に確認した日時が表示されます。保留中の各アップデートも一覧表示されます。

APIでは、各デバイスに `updates_status` オブジェクトがあります。

```json
{
  "updates_status": {
    "refreshed": "2026-11-16T06:45:56Z",
    "updates_available": 109,
    "security_updates_available": 41,
    "update_summaries": [
      {
        "title": "libatomic1",
        "description": "libatomic1 10.3.0-1ubuntu1~20.04 Ubuntu:20.04/focal-updates, Ubuntu:20.04/focal-security [amd64]",
        "reboot_required": false,
        "is_security_update": true
      }
    ],
    "reboot_pending": false
  }
}
```

状況の横にある **更新** をクリックすると、接続中のデバイスにすぐに確認し直させることができます。APIでは `POST /api/v1/clients/{client_id}/updates-status` で同じことができます。

アップデートをインストールするには、デバイスまたはクライアントグループで、**スクリプトライブラリ** にある組み込みの **OS updates** 項目を実行します。保留中のアップデートをすべてインストールし、必要に応じてデバイスを再起動します。終了すると、デバイスは状況を改めて報告します。それでも **再起動待ち** と表示されるデバイス（たとえば、OS updatesでは決して再起動されない、Procyサーバーを動かしているホスト）は、組み込みの **Restart** 項目で再起動できます。デバイスページでは **再起動待ち** で絞り込み、選択したデバイスを再起動できます。

## 対応しているシステム {#supported-systems}

- DebianとUbuntu（`apt-get`）
- Red Hat、CentOSとその派生ディストリビューション（`yum` または `dnf`）
- SUSE（`zypper`）
- Windows（Windows Update）

## 確認の頻度 {#how-often-it-checks}

クライアントは既定で4時間ごとに確認します。`rport.conf` の `[client]` セクションの `updates_interval` で、単位 `h`（時間）または `m`（分）を付けて変更します。

```toml
[client]
  updates_interval = '4h'
```

`updates_interval = '0'` にするとこの機能は無効になります。その場合、サーバーからの更新の要求も拒否されます。

## sudoのルール（Linux） {#sudo-rules-linux}

Debian、Ubuntu、SUSEでは、パッケージリストを更新できるのはrootだけですが、クライアントは非特権ユーザー `rport` として動作します。[インストーラー](/docs/devices/install-and-run-a-client/)は必要なsudoのルールを作成します。クライアントを手動でインストールした場合は、`/etc/sudoers.d/rport-update-status` を自分で作成してください。

DebianとUbuntu：

```text
rport ALL=NOPASSWD: SETENV: /usr/bin/apt-get update -o Debug\:\:NoLocking=true
```

SUSE：

```text
rport ALL=NOPASSWD: SETENV: /usr/bin/zypper refresh *
```
