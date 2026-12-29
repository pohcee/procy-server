---
title: "スクリプトとスクリプトライブラリ：Linux、Windows、macOS用のスクリプトを管理"
weight: 20
slug: scripts
source_hash: 954cdddf1b75c9be00b6c996660b9bc6f8b3b235fd2c5ef414de4083476fd6b4
---
{{< toc >}}

スクリプトライブラリには、よく実行するコマンドやスクリプトを、それぞれLinux、Windows、macOS用のバージョン、変更の完全な履歴とともに保存します。Procyが管理する組み込みの項目もあります。さまざまなデバイスに対して項目を実行すると、各デバイスは自分のOS用のバージョンを実行します。このページでは、デバイス上でスクリプトがどのように実行されるかも説明します。ホスト型Procyとセルフホストのサーバーの両方に当てはまります。

## ライブラリ項目 {#library-entries}

**ライブラリ項目** には、名前、説明、タグと、OS（Linux、Windows、macOS）ごとに1つの **実装** があります。各実装には、独自のコード、**実行方法** の選択（自動、コマンド、スクリプト）、インタープリター、作業ディレクトリ、タイムアウト、sudoの設定があります。項目には少なくとも1つの実装が必要です。

項目を実行すると、各デバイスは自分のOS用の実装を実行します。OS用の実装がないデバイスは **スキップ** されます。そのデバイスには何も送られず、結果ではスキップとして表示され、失敗には数えられません。一致する実装を持つターゲットが1つもない場合、実行は拒否されます。

メニューで **コマンド → スクリプトライブラリ** を開くと、すべての項目が、OSのバッジ、タグ、バージョンとともに表示されます。検索ボックスで、名前、タグ、種類による絞り込みができます。

### 項目を作成・編集する {#create-and-edit-an-entry}

1. **新しい項目** をクリックします。
2. **名前**（一意）を入力し、必要に応じて **説明** とタグを入力します。
3. 対応する **オペレーティングシステム** ごとにタブを追加し、そのコードを書きます。そのOS用の **インタープリター**、**作業ディレクトリ**、**タイムアウト（秒）**、sudoを設定します。**このOSを削除** で実装を削除します。
4. 必要に応じて **変更内容** に変更の説明を書きます。履歴に表示されます。
5. 保存します。

実行ページやデバイスの実行タブのコードを、**ライブラリに保存** で保存することもできます。その場合、**保存先のOS** で選んだOS用の実装として保存されます。

### バージョンと履歴 {#versions-and-history}

保存するたびに新しい **バージョン**（1、2、3、…）が作成されます。実行されるのは最新のバージョン、つまり **有効なバージョン** だけで、古いバージョンは読み取り専用の履歴として保持されます。項目のエディターの **履歴** には、すべてのバージョンが、誰がいつ保存し何を変更したかとともに一覧表示されます。バージョンを選ぶと、その変更内容を確認したり、別のバージョンと比較したりでき、**このバージョンを復元** で再び有効にできます。復元すると古い内容で新しいバージョンが保存されるので、何も失われません。

あなたが編集している間に別の人が項目を保存した場合、あなたの保存は拒否され、新しいバージョンが表示されます。そのため、誤って相手の変更を上書きすることはありません。

**セルフホスト：** 保持するバージョンの数は、`rportd.conf` の `[library]` セクションで制限できます。どちらも既定値は `0`（すべて保持）です。有効なバージョンとバージョン1が削除されることはありません。

```toml
[library]
  ## Keep only the newest N versions of each entry.
  keep_versions = 20
  ## Remove versions older than N days.
  keep_versions_days = 365
```

### 削除と復元 {#delete-and-undelete}

項目を削除すると非表示になりますが、履歴は保持されます。スクリプトライブラリのページで **削除済みを表示** にチェックを入れると、削除された項目が表示され、**復元** で元に戻せます。[スケジュール](/docs/automation/schedules/)が実行している項目は削除できません。エディターの **使用しているスケジュール** にそれらのスケジュールが表示されるので、先に変更または削除してください。

### 組み込みの項目 {#built-in-entries}

Procyには、**組み込み** と示されたいくつかの項目が付属しています。これらは読み取り専用で、Procyのリリースごとに更新されます（履歴には「Updated with Procy *version*」と表示されます）。**複製** をクリックすると、編集可能な自分用のコピーを作成できます。

| 項目 | 内容 | Linux | Windows |
| --- | --- | --- | --- |
| **Client update** | 新しいバージョンがあれば、クライアントを最新の安定版にアップデートします。再接続しない場合はロールバックします。 | sh、sudo | PowerShell |
| **OS updates** | 保留中のOSアップデートをすべてインストールし、必要に応じてホストを再起動します。 | sh、sudo、30分 | PowerShell、60分 |
| **Restart** | 報告の1分後にホストを再起動します。Procyサーバーを動かしているホストでは拒否します。 | sh、sudo | PowerShell |
| **Switch server** | クライアントの接続先をサーバーの接続用アドレスに切り替えます。再接続しない場合はロールバックします。 | sh、sudo | PowerShell |

Linuxでの **OS updates** は、apt（Debian、Ubuntu、Proxmox VE）、dnfまたはyum（RHEL系）、zypper（SUSE）で動作します。すでに実行中の自動アップデートを最大10分間待ち、パッケージの固定（hold）を尊重し、ローカルの設定ファイルを維持します。パッケージリストのロックを1時間以上保持している `apt-get update` は、ハングしたものとみなされて停止されます。ミラーに一部のパッケージがもうない場合（404。OSのリリースのサポートが終了するとよく起こります）、実行はパッケージリストを更新してもう一度試し、それでもだめなら、その理由で失敗します。OSをアップグレードしてください。ネットワークやサーバーの問題でパッケージリストを更新できない場合、実行は30～90秒待ってから再試行し、合計で最大3回試します。それでもだめなら失敗しますが、aptがリストの一部だけでも更新できた場合は、それらにあるものをインストールし、結果にその旨を示します。Procyサーバーを動かしているホストが自動的に再起動されることはありません。結果はデバイスの `/var/lib/procy-os-updates/last.json` に書き込まれます。Windowsでも、アップデートの検索とダウンロードは、ネットワークやサーバーのエラーの後に最大3回試されます。インストールは、どのシステムでも、そのようなエラーの後に繰り返されることはありません。実行が終わると、サーバーはデバイスにOSアップデートの状況をもう一度報告するよう求めるので、クライアントの次の確認を待たずに、デバイスの一覧に結果が表示されます。

**Client update** と **Switch server** は、まずクライアントのアップデートスクリプトをダウンロードします。接続に失敗した場合やサーバーが一時的なエラーを返した場合は、間隔を徐々に延ばしたランダムな待ち時間を挟みながら、最大75秒間再試行し、出力にその旨を示します。アップデートスクリプトも、クライアントのパッケージについて同じことを行います（[クライアントのアップデート](/docs/devices/client-pairing/#updating-clients)をご覧ください）。

**Restart** は再起動を1分後に予約するので、実行結果が先に報告されます。**再起動待ち** と表示されているデバイスで実行してください。デバイスページで **再起動待ち** で絞り込み、デバイスを選択して **Restart** をクリックします。Procyサーバーを動かしているホストは再起動されません。本当に再起動したい場合は、項目を複製して `FORCE=yes`（Linux）または `$Force = $true`（Windows）を設定してください。Linuxでは、結果は `/var/lib/procy-restart/last.json` に書き込まれます。

組み込みの項目はスクリプトとして実行され、Linuxではsudoを使うので、デバイスでは **リモートのスクリプトとコマンドを有効にする** と **リモートのスクリプトとコマンドにsudo権限を与える**（インストーラーのオプション `-x` と `-s`）が必要です。

**セルフホスト：** **Client update** と **Switch server** は、サーバーに組み込まれたペアリングサービスからクライアントのアップデートスクリプトをダウンロードします。そのため、`[pairing] enabled` を有効にし、サーバーの公開アドレス（`[pairing] url`、なければ `[api] base_url`）を設定する必要があります。これらがない場合、実行は「enable [pairing] and set its url (or api.base_url)」として拒否されます。**Switch server** は、`[server] url` に列挙されたアドレスを設定します。[クライアントのペアリング](/docs/devices/client-pairing/)をご覧ください。

### 項目を実行する {#run-an-entry}

* **実行** ページまたはデバイスの **コマンド → 実行** タブ：**ライブラリ項目** を選び、項目とターゲットを選んで、**実行** をクリックします。ページには、有効なバージョン、**対応OS**、ターゲットの内訳（例：「3 Linux, 1 Windows, 1 macOS skipped」）が表示されます。入力したコードと同じように、出力はリアルタイムで届きます。
* コードエディターの **ライブラリから挿入** は、代わりに1つの実装をエディターにコピーし、実行前に変更できるようにします。コピーを変更しても項目は変わりません。
* **スケジュール**：スケジュールで項目を実行できます。各実行では、その時点での項目の有効なバージョンが使われます。[スケジュール](/docs/automation/schedules/)をご覧ください。

各ジョブには、実行された項目、バージョン、OSの実装が記録されます。

### APIでライブラリ項目を扱う {#library-entries-through-the-api}

例では[APIトークン](/docs/api-and-cli/api-authentication/)とホスト型Procyを使っています。

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

項目を作成します。

```shell
curl -s -u "$CREDS" -X POST "$PROCY/library/entries" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Disk usage",
    "description": "Shows free space",
    "tags": ["diagnostics"],
    "implementations": {
      "linux":   {"kind": "command", "code": "/usr/bin/df -h", "interpreter": "",
                  "is_sudo": false, "cwd": "", "timeout_sec": 60},
      "windows": {"kind": "script", "code": "Get-PSDrive -PSProvider FileSystem", "interpreter": "powershell",
                  "is_sudo": false, "cwd": "", "timeout_sec": 60}
    }
  }' | jq
```

OSのキーは `linux`、`windows`、`darwin`（macOS）です。`kind` は `auto`、`command`、`script` のいずれかです。

実行します。本文には[複数デバイスでのコマンド](/docs/automation/command-execution/#several-devices)と同じターゲットとオプション（`client_ids`、`group_ids`、`tags`、`execute_concurrently`、`abort_on_error`）を指定し、マルチジョブが返されます。

```shell
ENTRY_ID=4943d682-7874-4f7a-999c-b4ff5493fc3f
curl -s -u "$CREDS" -X POST "$PROCY/library/entries/$ENTRY_ID/run" \
  -H 'Content-Type: application/json' \
  --data-raw '{"group_ids": ["web-servers"], "execute_concurrently": true}' | jq
```

| メソッドとパス | 内容 |
| --- | --- |
| `GET /library/entries` | 項目を一覧表示します。フィルターは `filter[name]`、`filter[tags]`、`filter[os]`、`filter[builtin]`、`filter[deleted]=true`。`sort` とページングも使えます。 |
| `POST /library/entries` | 項目を作成します（バージョン1）。 |
| `GET /library/entries/{id}` | 1つの項目とその実装。 |
| `PUT /library/entries/{id}` | 新しいバージョンを保存します。項目全体と `base_version` を送ります。それが有効なバージョンでない場合は `409 Conflict`。`message` は任意。 |
| `DELETE /library/entries/{id}` | 削除します。項目を使うスケジュールがある場合は、それらとともに `409` を返します。 |
| `POST /library/entries/{id}/undelete` | 復元します。 |
| `GET /library/entries/{id}/used-by` | 項目を実行するスケジュール。 |
| `GET /library/entries/{id}/versions` | バージョン（メタデータ）。 |
| `GET /library/entries/{id}/versions/{n}` | 1つのバージョンの内容。 |
| `POST /library/entries/{id}/versions/{n}/restore` | バージョン `n` を新しいバージョンとして復元します（`base_version` を送ります）。 |
| `POST /library/entries/{id}/run` | デバイスで実行します。 |

古い `/library/scripts` と `/library/commands` のエンドポイントも、主な実装が1つの項目のビューとして引き続き使えますが、非推奨です。新しいスクリプトには `/library/entries` を使ってください。

## デバイス上でのスクリプトの実行のしかた {#how-scripts-run-on-a-device}

スクリプトを選んだ場合、または自動で複数行や `#!` 行が検出された場合、コードは **スクリプト** として実行されます。デバイスは次のように処理します。

1. スクリプトを、`{data_dir}/scripts`（Linuxでは通常 `/var/lib/rport/scripts`）にランダムな名前の一時ファイルとして書き込みます。
2. インタープリターで実行します。たとえば `sh /var/lib/rport/scripts/f68a779d-....sh`、Windowsでは `powershell -executionpolicy bypass -file C:\...\f68a779d-....ps1` です。
3. スクリプトが成功したかどうかにかかわらず、ファイルを削除します。

### スクリプトの実行 {#scripts-execution}

スクリプトを実行するには、デバイスの `rport.conf` でリモートコマンドとリモートスクリプトの両方が有効になっている必要があります。インストーラーのオプション **リモートのスクリプトとコマンドを有効にする**（`-x`）は両方を有効にします。

```toml
[remote-commands]
  enabled = true

[remote-scripts]
  enabled = true
```

スクリプトはコマンドの許可リストと照合されないので（[環境の保護](/docs/automation/command-execution/#securing-your-environment)をご覧ください）、許可されたコマンドだけを実行させるデバイスでは `[remote-scripts]` を無効にしてください。

### インタープリターのカスタマイズ {#customizing-an-interpreter}

既定のインタープリターは、LinuxとmacOSでは `/bin/sh`（またはスクリプトの `#!` 行のインタープリター）、Windowsでは `cmd` です。そのほかの値：

* Windowsでは `powershell`。
* LinuxとWindowsでは `tacoscript`（[後述](#tacoscript)）。
* 任意のインタープリターの絶対パス。例：`/usr/local/bin/zsh`、`C:\Program Files\PowerShell\7\pwsh.exe`。LinuxとmacOSでは `-c` を受け付ける必要があります。Windowsでは、パスに「powershell」が含まれていれば（大文字・小文字は問いません）、`-Noninteractive -executionpolicy bypass -File` が自動的に追加されます。
* デバイスの `rport.conf` の `[interpreter-aliases]` セクションで定義した **エイリアス**。エイリアスでは入出力のエンコーディングも設定できます。

  ```toml
  [interpreter-aliases]
    pwsh7 = 'C:\Program Files\PowerShell\7\pwsh.exe'
    pwsh7enc = ['C:\Program Files\PowerShell\7\pwsh.exe', 'windows-1252', 'cp437']
    bash = 'C:\Program Files\Git\bin\bash.exe'
  ```

  その後、インタープリターとして `pwsh7` を送ります。

### APIでスクリプトを実行する {#run-a-script-through-the-api}

スクリプトはbase64でエンコードして送ります。1台のデバイスの場合：

```shell
CLIENT_ID=my-client
curl -s -u "$CREDS" -X POST "$PROCY/clients/$CLIENT_ID/scripts" \
  -H 'Content-Type: application/json' \
  --data-raw "{
    \"script\": \"$(base64 -w0 ./check.sh)\",
    \"interpreter\": \"/bin/bash\",
    \"cwd\": \"/tmp\",
    \"is_sudo\": false,
    \"timeout_sec\": 60
  }" | jq
```

レスポンスにはジョブIDが含まれます。[コマンド](/docs/automation/command-execution/#one-device)と同じように、`GET /clients/{client_id}/commands/{job_id}` で結果を取得します。

複数のデバイスの場合、`POST /scripts` は同じフィールドに加えて、`client_ids`、`group_ids` または `tags`、`execute_concurrently`、`abort_on_error` を受け取り、マルチジョブを返します（`GET /commands/{job_id}`）。リアルタイムの出力には、WebSocketのエンドポイント `/api/v1/ws/scripts` を使います。

APIリクエストは、既定で10 KBに制限されています（セルフホストのサーバーでは `[api] max_request_bytes`）。長いスクリプトは、ライブラリ項目として保存してその項目を実行してください。スクリプトがどれだけ長くても、リクエストは小さいままです。

### Tacoscript {#tacoscript}

[Tacoscript](https://github.com/openrport/tacoscript)は、SaltStackのステートに似た形式のスクリプトを、ほかのツールなしでLinuxとWindowsで実行します。終了コード、ファイル、ホストの情報に基づく条件、パッケージのインストール、ファイルの作成、タスク間の依存関係、変数を扱えます。デバイスにインストールし（インストーラーのオプション **Procyクライアントと一緒にTacoscriptをインストールする**、`-i`）、インタープリターとして `tacoscript` を使います。

```yaml
# Prints the current date.
date command:
  cmd.run:
    - names:
      - date
```
