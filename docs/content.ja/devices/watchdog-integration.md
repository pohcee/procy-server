---
title: "ウォッチドッグとの連携：止まったクライアントを自動で再起動"
weight: 70
slug: watchdog-integration
source_hash: 077f027fd58e6ba99ddfdfd67d28c8331e57c4241021ef5858facff2111021c8
---
{{< toc >}}

Procyクライアントは、接続が切れても自動的に再接続するので、ほとんどのデバイスにはウォッチドッグは必要ありません。ウォッチドッグとの連携を有効にするのは、クライアントのプロセスが動き続けているのに接続を試みなくなる現象が見られた場合だけにしてください。その場合、ウォッチドッグ（Linuxではsystemdのウォッチドッグ、Windowsでは独自のスクリプト）がクライアントを再起動できます。このページはホスト型Procyとセルフホストのサーバーの両方に当てはまります。

## 有効にする {#turn-it-on}

`rport.conf` の `[connection]` セクションで設定します。

```toml
[connection]
  watchdog_integration = true
  ## 必須：keep_aliveを有効にし、max_retry_countを無制限（-1、既定値）にする必要があります。
  keep_alive = '3m'
  max_retry_interval = '3m'
```

クライアントを再起動します。

## 状態ファイル {#the-state-file}

連携を有効にすると、クライアントはデータディレクトリ（Linuxでは `/var/lib/rport`、インストーラーでインストールしたWindowsでは `C:\Program Files\rport\data`）に `state.json` を書き込みます。

```json
{
  "last_update": "2026-11-15T10:37:25.643839+02:00",
  "last_update_ts": 1763195845,
  "last_state": "connected",
  "last_message": "ping to 203.0.113.10:80 succeeded within 14.682823ms"
}
```

`last_update` と `last_update_ts`（Unixタイムスタンプ）は、ファイルが最後に書き込まれた日時を示します。ウォッチドッグはこれらをもとにしてください。値が進み続けている間は、クライアントは正常に動作しています。

`last_state` は次のいずれかです。

- `initialized`：連携は開始されましたが、クライアントの状態はまだわかりません。
- `connected`：クライアントはサーバーに接続しています。
- `reconnecting`：クライアントは接続しておらず、再接続を試みています。

`last_message` は、`ping to {server} succeeded within {latency}`、`Connected to {server} within {latency}`、`Retrying in {time}...` のいずれかです。

ファイルは、クライアントが接続したとき、サーバーへのpingのたび（`keep_alive` ごと）、再接続を試みるたび（最大で `max_retry_interval` ごと）に書き込まれます。ファイルがこの2つの間隔のうち長いほうよりも古い場合、クライアントは停止しているので、再起動する必要があります。

## Linux：systemdのウォッチドッグ {#linux-the-systemd-watchdog}

Linuxでは、systemdにウォッチドッグが組み込まれています。連携を有効にすると、クライアントはsystemdがウォッチドッグのソケットを提供していることを検知し、同じイベントのたびにそこへ報告します。クライアントのサービスに `WatchdogSec` を追加します。

```shell
sudo systemctl edit rport
```

```text
[Service]
WatchdogSec=200
```

その後、`sudo systemctl restart rport` で再起動します。`WatchdogSec` の間に報告がなければ、systemdはクライアントを再起動します。`WatchdogSec` は、`keep_alive` と `max_retry_interval` より少し長めに設定してください。どちらも3分の場合は、200秒が適しています。間隔を短くするとウォッチドッグはより早く対応できますが、アイドル時のクライアントの通信量が増えます。

`log_level = "debug"` にすると、クライアントはソケットを見つけたときに `Using NOTIFY_SOCKET ... for systemd watchdog integration` とログに記録します。`state.json` も書き込むので、何が起きているかを確認できます。

## Windows：タスクスケジューラのタスク {#windows-a-scheduled-task}

Windowsのサービスにはウォッチドッグが組み込まれていません。次のようなチェックを数分ごとに実行するタスクをタスクスケジューラに作成します。

```powershell
$stateFile = 'C:\Program Files\rport\data\state.json'
$thresholdSec = 600

$now = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$lastUpdate = (Get-Content $stateFile | ConvertFrom-Json).last_update_ts
$diff = $now - $lastUpdate
if ($diff -gt $thresholdSec) {
    Write-Output "Procy client hangs. No activity for $diff seconds."
    Restart-Service rport
} else {
    Write-Output "Procy client is running fine. Last activity $diff seconds ago."
}
```
