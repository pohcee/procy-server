---
title: "コマンドの実行：複数のデバイスでリモートコマンドを実行"
weight: 10
slug: command-execution
source_hash: f8b29aa28f00e184db3b731c9da5e8ccb46f0ded55913811305bb2f859661699
---
{{< toc >}}

1台または多数のデバイスでコマンドやスクリプトを実行し、各デバイスの出力を届いた順に確認できます。ホスト型Procyとセルフホストのサーバーの両方で使えます。コマンドとその出力は、デバイスがすでに維持している接続を通るので、トンネルは必要ありません。

![コマンドの実行：クライアントグループに対してコマンドを送信すると、サーバーはクライアントごとにジョブを作成します。各クライアントは自身のルールでコマンドを確認し、実行して結果を返します](/docs/images/procy-commands.svg)

各実行は **マルチジョブ** です。サーバーはデバイスごとに1つの **ジョブ** を作成し、各デバイスは自身のルールでコマンドを確認し、実行して、終了コード、標準出力、標準エラー出力を返します。

## 始める前に {#before-you-start}

* デバイスがリモートコマンドを許可している必要があります。Webインターフェースからクライアントをインストールするときに、**リモートのスクリプトとコマンドを有効にする**（インストーラーのオプション `-x`）にチェックを入れてください。チェックを入れないと、デバイスは「remote commands execution is disabled」としてコマンドを拒否します。Linuxでrootとして実行するには、**リモートのスクリプトとコマンドにsudo権限を与える**（`-s`）にもチェックを入れます。後から変更するには、[環境の保護](#securing-your-environment)をご覧ください。
* ユーザーグループには **commands** 権限が必要です（[権限](/docs/hosted/permissions-model/)をご覧ください）。

## Webインターフェースから実行する {#run-from-the-web-interface}

複数のデバイスで実行するにはメニューの **コマンド → 実行** を開き、1台のデバイスで実行するにはそのデバイスのページの **コマンド → 実行** タブを開きます。

1. **ターゲット**（実行ページのみ）：**デバイス**、**グループ**、**タグ** を選び、ターゲットを追加します。タグの場合は、デバイスが **すべてのタグ** を持つ必要があるか、**いずれかのタグ** でよいかを選びます。ターゲットの横の数字は、一致するデバイスの台数です。
2. 入力して実行するには **コード** を、保存済みの[ライブラリ項目](/docs/automation/scripts/)を実行するには **ライブラリ項目** を選びます。
3. コマンドまたはスクリプトを入力します。**実行方法** で送信方法が決まります。
   * **自動**（既定値）：1行の場合はコマンドとして、複数行の場合や1行目が `#!` で始まる場合はスクリプトとして実行されます。
   * **コマンド**：1行のコマンドラインとして送信されます。デバイスはコマンドの許可リストと照合します。
   * **スクリプト**：デバイス上の一時ファイルに書き込まれ、インタープリターで実行されます。スクリプトはコマンドの許可リストの対象になりません。
4. **オプション**：
   * **インタープリター**：**デフォルト**（`/bin/sh`、またはスクリプトの `#!` 行。Windowsでは `cmd.exe`）、**Bash**、**PowerShell (Windows)**、**cmd.exe (Windows)**、**Tacoscript**。インタープリターのパスや[インタープリターのエイリアス](/docs/automation/scripts/#customizing-an-interpreter)を入力することもできます。
   * **作業ディレクトリ**：実行する場所。例：`/var/www`。
   * **タイムアウト（秒）**：デバイスがコマンドを監視する時間（Webインターフェースでの既定値は300）。タイムアウト後、結果は `unknown` として報告されますが、コマンドはデバイス上で実行され続けます。
   * **sudoで実行**（Unixのみ）：`sudo -n` を通じて実行します。デバイスに対応するsudoのルールが必要です。
   * **エラー時に中止**：デバイスを1台ずつ実行する場合に、最初に失敗したデバイスで停止します。
5. **N台のデバイスで実行**（デバイスのページでは **実行**）をクリックします。

結果は、届いた順にデバイスごとに、ステータス、終了コード、出力とともに表示されます。**失敗したものを再実行** は、失敗したデバイスで同じものをもう一度実行し、**出力をダウンロード** はすべての出力をファイルに保存します。許可リストのためにコマンドとしての実行を拒否したデバイスがある場合、ページにはそれらのデバイスで **スクリプトとして実行** するための選択肢が表示されます。

**ライブラリに保存** は、コードを[ライブラリ項目](/docs/automation/scripts/)として保存します（先に名前を付けてください）。デバイスの実行タブでは、**スケジュール** でコードをそのデバイス用の[スケジュール](/docs/automation/schedules/)にできます。

以前の実行は、実行ページの **最近の実行** に一覧表示されます。開くと各デバイスの結果を確認できます。

## APIで実行する {#run-through-the-api}

例では[APIトークン](/docs/api-and-cli/api-authentication/)とホスト型Procyを使っています。

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

### 1台のデバイス {#one-device}

```shell
CLIENT_ID=my-client
curl -s -u "$CREDS" -X POST "$PROCY/clients/$CLIENT_ID/commands" \
  -H 'Content-Type: application/json' \
  --data-raw '{"command": "/usr/bin/uptime", "timeout_sec": 30}' | jq
```

レスポンスにはジョブID（`jid`）が含まれます。それを使って結果を取得します。

```shell
JOB_ID=f72b69fd-f418-40c3-ab62-4ce2c2022c58
curl -s -u "$CREDS" "$PROCY/clients/$CLIENT_ID/commands/$JOB_ID" | jq
```

```json
{
  "data": {
    "jid": "f72b69fd-f418-40c3-ab62-4ce2c2022c58",
    "status": "successful",
    "client_id": "my-client",
    "command": "/usr/bin/uptime",
    "interpreter": "/bin/sh",
    "started_at": "2026-11-25T15:30:12.934238782Z",
    "finished_at": "2026-11-25T15:30:12.937267522Z",
    "created_by": "you@example.com",
    "timeout_sec": 30,
    "result": {
      "stdout": " 15:30:12 up 12 days,  3:04,  0 users,  load average: 0.01, 0.03, 0.00\n",
      "stderr": ""
    }
  }
}
```

`GET /clients/{client_id}/commands` は、デバイスの以前のジョブを一覧表示します。

### 複数のデバイス {#several-devices}

`POST /commands` は、本文でターゲットとオプションを受け取ります。

```shell
curl -s -u "$CREDS" -X POST "$PROCY/commands" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "command": "/usr/bin/uptime",
    "client_ids": ["client-1", "client-2"],
    "group_ids": ["web-servers"],
    "timeout_sec": 30,
    "execute_concurrently": true
  }' | jq
```

レスポンスにはマルチジョブのIDが含まれます。`GET /commands/{job_id}` は、すべてのデバイスのジョブを `jobs` に含めてマルチジョブを返します。`GET /commands/{job_id}/jobs` はジョブだけを一覧表示します。`GET /commands` は以前のマルチジョブを一覧表示します。

本文のフィールド：

`command`（必須）
: コマンドライン。

`client_ids`、`group_ids`
: 実行するデバイスと[クライアントグループ](/docs/devices/client-groups/)。組み合わせることもできます。

`tags`
: IDの代わりに、タグでデバイスを指定して実行します：`{"tags": ["linux", "berlin"], "operator": "AND"}`（`AND` または `OR`）。`client_ids` や `group_ids` とは組み合わせないでください。

`interpreter`、`cwd`、`is_sudo`
: Webインターフェースと同じです。

`timeout_sec`
: 各デバイスがコマンドを監視する時間。既定値はサーバーの `run_remote_cmd_timeout_sec`（60秒）です。

`execute_concurrently`
: `true` にすると、すべてのデバイスで同時に実行します。既定値の `false` では、1台ずつ順番に実行します。

`abort_on_error`
: 順番に実行する場合に、最初に失敗したデバイスで停止します（既定値は `true`）。`execute_concurrently: true` の場合は効果がありません。

コマンドではなくスクリプトを実行するには、[スクリプトとライブラリ](/docs/automation/scripts/#run-a-script-through-the-api)で説明しているスクリプト用のエンドポイントを使います。出力をリアルタイムで追うには、WebSocketのエンドポイント `/api/v1/ws/commands` を使います。[APIリファレンス](/docs/api/)をご覧ください。

## 環境の保護 {#securing-your-environment}

コマンドは、Procyクライアントを実行しているユーザーとして実行されます。Linuxでは非特権ユーザー `rport` です（クライアントをrootで実行しないでください）。Windowsでは、クライアントは管理者権限を持つサービスアカウントとして実行されます。

デバイスが何を受け入れるかはデバイス自身の `rport.conf` で設定されるので、侵害されたサーバーアカウントや不注意なサーバーアカウントがそれを上書きすることはできません。`[remote-commands]` セクション：

```toml
[remote-commands]
  ## Turn remote commands (and scripts) on or off.
  enabled = true

  ## Commands matching one of these regular expressions are allowed. Use full paths.
  allow = ['^/usr/bin/.*', '^/usr/local/bin/.*', '^C:\\Windows\\System32\\.*']

  ## Commands matching one of these are refused. The default refuses pipes, redirects and command chains.
  deny = ['(\||<|>|;|,|\n|&)']

  ## Which list is applied first.
  order = ['allow', 'deny']

  ## The most output read, for stdout and stderr each, in bytes (default 4 MB).
  send_back_limit = 4194304
```

`send_back_limit` の値にかかわらず、保存されるコマンドの結果は最大で約240 KBです。それより長い出力は切り詰められ、結果にその旨が示されます。それ以上が必要な場合は、出力をファイルに書き込み、そのファイルをダウンロードしてください。

`order` は次のように動作します。

* `['allow', 'deny']`（既定値）：コマンドは `allow` の項目に一致し、かつ `deny` の項目に一致しない必要があります。
* `['deny', 'allow']`：`deny` の項目に一致するコマンドは、`allow` の項目にも一致しない限り拒否されます。どちらにも一致しないものは許可されます。たとえば、`deny = ['.*']` と `allow = ['zip$']` を組み合わせると、`zip` で終わるコマンドだけが許可されます。

インストーラーの **リモートのスクリプトとコマンドを有効にする** オプションは、`allow = ['.*']` と `deny = []` を設定し、すべてを許可します。デバイスに既知のコマンドだけを実行させる場合は、たとえば次のように絞り込んでください。

```toml
allow = [
  '^/usr/bin/.*',
  '^/usr/local/bin/.*',
  '^sudo -n .*'
]
```

Windowsの場合の例：

```toml
allow = [
  '^C:\\Windows\\System32\\.*',
  '^C:\\Users\\Administrator\\scripts\\.*\.bat'
]
```

このような許可リストを使う場合は、コマンドをフルパスで送ってください。スクリプトは許可リストと照合されません。デバイスに許可されたコマンドだけを実行させる場合は、`[remote-scripts] enabled = false` でスクリプトを無効にしてください。`rport.conf` を変更した後は、クライアントを再起動してください。
