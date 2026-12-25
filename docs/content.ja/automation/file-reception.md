---
title: "ファイルの送信：複数のデバイスにファイルを配布"
weight: 40
slug: file-reception
source_hash: f0d396d8264b48110e196f82c723ea1f35910e3c659eebc2ad81f051d3378071
---
{{< toc >}}

Procyサーバーを通じて、自分のコンピューターから1台または多数のデバイスにファイルをコピーします。たとえば、ソフトウェアや設定ファイルの配布に使います。ホスト型Procyとセルフホストのサーバーの両方で使えます。

{{< mermaid class="text-center">}}
flowchart TD
    1[ブラウザー、procy-cli、curl]-->|HTTPSでアップロード|2[Procyサーバー]
    2-->|デバイスの接続上のSFTP|3[デバイス]
    2-->|デバイスの接続上のSFTP|4[デバイス]
    2-->|デバイスの接続上のSFTP|5[デバイス]
{{< /mermaid >}}

ファイルのアップロードは1回だけです。サーバーはファイルを一時フォルダーに保持し、デバイスがすでに維持している接続を通じて各デバイスに知らせます。各デバイスは、その接続上のSFTPでファイルをダウンロードし、MD5チェックサムを確認し、指定があればモードと所有者を設定して、宛先に移動します。その後、サーバーは自分のコピーを削除します。

## 始める前に {#before-you-start}

* デバイスがファイルを受け入れる必要があります。Webインターフェースからクライアントをインストールするときに、**ファイル転送を有効にする**（インストーラーのオプション `-r`）にチェックを入れてください。Linuxでデバイスがどこにでも書き込め、ファイルの所有者を変更できるようにするには、**ファイル転送のsudo権限を有効にする**（`-b`）にもチェックを入れます。[ファイルを置ける場所](#where-files-may-go)をご覧ください。
* ユーザーグループには **uploads** 権限が必要です（[権限](/docs/hosted/permissions-model/)をご覧ください）。
* ファイルのサイズは、既定で10 MBに制限されています（セルフホストのサーバーでは `[api] max_filepush_size`）。ホスト型Procyでは、アップロードは組織の転送量に含まれ、[転送量のハードリミット](/docs/hosted/billing-and-usage/#when-you-reach-the-transfer-allowance)に達すると新しいアップロードは拒否されます。

## Webインターフェースからファイルを送る {#send-a-file-from-the-web-interface}

デバイスのページの **ファイル** タブを開き、**ファイルをアップロード** を選びます。

1. **ローカルファイル**：ファイルを選びます。
2. **リモートパス**：デバイス上のフォルダーとファイル名。例：`/tmp/test.txt`、`C:\Windows\temp\test.txt`。
3. 必要に応じて：
   * **強制的に上書き**：ファイルがすでに存在する場合に置き換えます。指定しない場合、既存のファイルはそのままです。
   * **同期**：ファイルが存在する場合、内容が異なるときだけ置き換え、下記のモードと所有者を適用します。
   * **モード（任意）**、**ユーザー（任意）**、**グループ（任意）**（Unixのみ）：ファイルのパーミッション（例：`0644`）と所有者。既定では、ファイルはProcyクライアントを実行しているユーザーとグループのものになります。
4. アップロードします。

## APIでファイルを送る {#send-a-file-through-the-api}

`POST /files` は、（JSONではなく）マルチパートフォームを受け取ります。ファイルは `upload` パートに入れ、ほかのパートでターゲットとオプションを設定します。

```shell
curl -s -u 'you@example.com:<api-token>' -X POST https://procy.sh/api/v1/files \
  -F 'upload=@./nginx.conf' \
  -F 'client_id=89C4AB76-D90A-555C-85BF-9F8770A3036F' \
  -F 'client_id=b4f795ef-718f-4f69-8f6f-b304b38a904f' \
  -F 'dest=/etc/nginx/nginx.conf' \
  -F 'sync=true' \
  -F 'mode=0644' \
  -F 'user=root' \
  -F 'group=root'
```

`upload`（必須）
: ファイル。

`dest`（必須）
: デバイス上の、ファイル名を含む絶対パス。`/proc/`、`/sys/`、`/dev/`、`/run/` の下のパスは拒否されます。

`client_id`、`group_id`
: 送信先のデバイスまたは[クライアントグループ](/docs/devices/client-groups/)。複数指定するにはパートを繰り返します。

`tags`
: IDの代わりに、タグでデバイスを指定して送信します。JSONで指定します：`{"tags": ["linux"], "operator": "AND"}`。

`force`
: `true` にすると既存のファイルを上書きします。既定値は `false` で、既存のファイルはスキップされます。

`sync`
: `true`：ファイルが存在する場合、MD5チェックサムが異なるときだけ上書きし、`mode`、`user`、`group` を適用します。ファイルがない場合は通常どおり作成されます。

`mode`（Unixのみ）
: 8進数のファイルモード。例：`0644`。既定値は `0764`。

`user`、`group`（Unixのみ）
: 所有者とグループ。既定値は、Procyクライアントを実行しているユーザーとそのグループ。

サーバーは、ファイルを受け取った時点で応答します。すべてのデバイスにファイルが届いたことを意味するわけではありません。

### 結果を追う {#follow-the-results}

各デバイスは成功または失敗を報告します。リアルタイムで追うには、WebSocket `/api/v1/ws/uploads` を開きます。開いている間に行われたすべてのアップロードについて、たとえば次のようなメッセージが届きます。

```json
{
  "client_id": "89C4AB76-D90A-555C-85BF-9F8770A3036F",
  "uuid": "482ae29e-d372-4d21-8cb4-58d75482b7e1",
  "filepath": "/etc/nginx/nginx.conf",
  "size": 17118,
  "message": "file successfully copied to destination",
  "status": "success"
}
```

`uuid` は、アップロードのリクエストが返したIDと一致します。エラーも同じ形式で、`"status": "error"` と、`message` に理由が入って届きます。サーバーはこれらのメッセージを保持しませんが、**監査ログ** には各アップロードとデバイスごとの結果が記録されます。

**セルフホスト：** ブラウザーでWebSocketを試すには、`[server]` で `enable_ws_test_endpoints = true` を設定し、`rportd` を再起動して、`/api/v1/test/uploads/ui` を開きます。

## ファイルを置ける場所 {#where-files-may-go}

Linuxでは、Procyクライアントは非特権ユーザー `rport` として動作するため、そのユーザーが書き込める場所にしか書き込めません。保護されたフォルダーにファイルを移動したり、所有者を変更したりするには、sudoのルールが必要です。インストーラーのオプション **ファイル転送のsudo権限を有効にする**（`-b`）は、次のルールを作成します。

```text
# /etc/sudoers.d/rport-filereception
# Lets the Procy client change the owner of files it received from the server
rport ALL=NOPASSWD: /usr/bin/chown * /var/lib/rport/filepush/*_rport_filepush
# Lets the Procy client move received files to any folder
rport ALL=NOPASSWD: /usr/bin/mv /var/lib/rport/filepush/*_rport_filepush *
```

デバイスに特定のフォルダーにだけファイルを受け取らせる場合は、これらを絞り込んでください。

sudoのルールで何が許可されていても、クライアントは `rport.conf` の `[file-reception] protected` にあるフォルダーへの書き込みを拒否します。このリストには[globパターン](https://en.wikipedia.org/wiki/Glob_(programming))を指定し、フォルダーとファイルのパスの両方に適用されます。

```toml
[file-reception]
  ## Receive files pushed by the server.
  enabled = true
  ## Linux default
  protected = ['/bin', '/sbin', '/boot', '/usr/bin', '/usr/sbin', '/dev', '/lib*', '/run']
  ## Windows default
  #protected = ['C:\Windows\', 'C:\ProgramData']
```

たとえば、`/bin` は `/bin/yourfile.txt` を拒否しますが、`/etc/bin/yourfile.txt` は拒否しません。また、`C:\Windows\*.exe` は `C:\Windows\program.exe` を拒否しますが、`C:\Windows\program.txt` は拒否しません。

デバイスがファイルを受け取らないようにするには、`[file-reception] enabled = false` を設定してクライアントを再起動します。
