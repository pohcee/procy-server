---
title: "モニタリング：CPU、メモリ、ディスクの使用状況"
weight: 60
slug: monitoring
source_hash: f0c420584a82ad8fbd3af40b15eeafb00ccf8e7eaa17ab7c08b0f4ab8f13ef53
---
{{< toc >}}

Procyクライアントは、デバイスの基本的なパフォーマンスデータを収集してサーバーに送ります。デバイスがどれだけ忙しいか、何がディスクを埋めているかを確認するのに使えます。ホスト型Procyとセルフホストのサーバーの両方に当てはまります。モニタリングは既定で有効です。

クライアントが収集するもの：

- CPU使用率（パーセント）
- メモリ使用率（パーセント）
- IO使用率（パーセント）
- ディスクとマウントポイントの使用率
- オプションで、最大2枚のネットワークカードの帯域幅

## 確認する場所 {#where-to-see-it}

デバイスを開き、**モニタリング** タブに移動します。過去2～48時間のCPU、メモリ、ディスクの使用状況が表示されます。ユーザーには `monitoring` [権限](/docs/hosted/permissions-model/)が必要です。

APIでは、`/api/v1/clients/{client_id}/metrics`、`/graph-metrics`、`/mountpoints` がデータを返します。[APIリファレンス](/docs/api/)をご覧ください。

Procyはアラートを送りません。しきい値でアラートを出すには、APIでデータを取得し、独自のアラートの仕組みに渡してください。

## クライアントの設定 {#client-settings}

多数のデバイスにまとめて設定するには、[デバイスプロファイル](/docs/devices/device-profiles/)を使います（Procyクライアント0.47.0以降）。プロファイルやデバイスの **設定** タブで設定した内容が優先され、それ以外はファイルの設定が適用されます。

`rport.conf` の `[monitoring]` セクションで、クライアントが収集する内容を制御します。

```toml
[monitoring]
  ## falseにするとモニタリングデータの送信を停止します。
  enabled = true
  ## 収集する間隔（秒）。60未満の値は60に引き上げられます。
  #interval = 60
  ## 監視するファイルシステムとマウントポイント。
  #fs_type_include = ['ext3','ext4','xfs','jfs','ntfs','btrfs','hfs','apfs','exfat','smbfs','nfs']
  #fs_path_exclude = ['/mnt/*','h:']
  ## 2枚のネットワークカードの帯域幅：デバイス名と最大速度（Mbit/s）。
  #net_lan = ['eth0', '1000']
  #net_wan = ['', '1000']
```

帯域幅を節約するため、必要のないデバイスではモニタリングを無効にしてください。クライアントの設定に `[monitoring]` セクションがない場合は、すべてのオプションを説明している[rport.example.conf](https://github.com/pohcee/procy-server/blob/main/rport.example.conf)からコピーしてください。

## サーバーの設定（セルフホスト） {#server-settings-self-hosted}

`rportd.conf` の `[monitoring]` セクションでは、サーバー全体のモニタリングを無効にし（`enabled = false`）、データの保存期間を設定します。

```toml
[monitoring]
  #enabled = true
  ## 接尾辞 d（日）または h（時間）を使います。
  #data_storage_duration = "7d"
```

古いデータは自動的に削除されます。SQLiteの場合、データはサーバーのデータディレクトリの `monitoring.db` にあり、[Postgres](/docs/self-hosting/postgres/)の場合はデータベース内にあります。容量を計画しておいてください。数百台のデバイスがあると、データは10 GB以上になることがあります。`monitoring.db` を別のディスクに置くには、シンボリックリンクに置き換えます。
