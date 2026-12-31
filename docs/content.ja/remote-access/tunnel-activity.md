---
title: "トンネルの接続履歴（誰がいつどこから接続したか）"
weight: 60
slug: tunnel-activity
source_hash: a28cd848a9c943a9fa6ad485c114a73aeaa7ba0e3e85d589d59921babbbe9f87
---
{{< toc >}}

デバイスへのトンネルはサーバー上の公開ポートで、それを守るのはACL（利用を許可されたアドレス）だけです。トンネルの接続履歴には、誰がトンネルを使ったかが表示されます。すべての接続の試行について、どのアドレスから、どのデバイスとトンネルへ、ACLで許可されたかどうか、どれだけ続き、どれだけのデータを運んだか、どのサーバーが受けたかが分かります。また、[`procy`](/docs/remote-access/connecting-with-procy/) でサインインを使って行われた接続についても、誰が行ったか、デバイスまで暗号化されていたかが表示されます。ホスト型Procyとセルフホストのサーバーの両方に当てはまります。

## 記録される内容 {#what-is-recorded}

トンネルを保持しているサーバーが、そのトンネルの利用の試行をそれぞれ記録します。

* **TCPトンネル**: 接続ごとに1件。
* **UDPトンネル**: フロー（1つの送信元アドレスからのデータグラム）ごとに1件。フローは、データグラムがないまま2分経つと終了します。
* **ブラウザー経由のトンネル**（トンネルプロキシ経由のRDP、VNC、HTTP）: プロキシへの接続ごとに1件。ブラウザーの実際のアドレスとともに記録されます。
* **procyを通じた接続**（`procy forward`、`procy connect` と、それらを基にしたコマンド）: 接続ごとに1件。プロトコルは `connect` で、本人のユーザー名とともに記録され、公開ポートとトンネルはありません。
* **[デバイス間トンネル](/docs/remote-access/tunnels-between-devices/)を通じた接続**（ベータ版）: 接続ごとに1件。プロトコルは `door` です。デバイスは入口デバイス、`tunnel_id` はトンネルのID、`remote` は接続先と出口デバイス、`source_ip` は入口デバイスのネットワーク上のマシンです。`encryption` が `device` の場合は、入口デバイスから出口デバイスまで暗号化されていることを意味します。
* デバイス間と `procy` の **[直接接続](/docs/devices/direct-connections/)**（ベータ版）も、ほかと同じくエントリーになります。Webインターフェースでは、サーバーの代わりに **直接** と表示されます。サーバーは両端を引き合わせただけでデータは運んでおらず、そのバイト数は組織の転送量に含まれません。Webページからデバイスのプログラムへの接続は、ここには記録されません。
* **拒否された試行** はまとめられます。1つのアドレスから1つのトンネルへの1分間の試行がすべて1件になり、試行回数が記録されます。ポートスキャンでログがあふれることはありません。

各エントリーには次の項目があります。

| フィールド | 意味 |
| --- | --- |
| `id` | エントリーのID |
| `client_id`、`client_name` | デバイス（不明な場合 `client_name` は空） |
| `tunnel_id`、`scheme`、`protocol` | トンネル、そのサービス（ssh、rdpなど）、および `tcp`、`udp`、`proxy`、`connect`、`door` のいずれか |
| `local_port`、`remote` | サーバー上のトンネルの公開ポート（`connect` と `door` では0）と、デバイス側の接続先 |
| `username` | サインインを使って開いた人（`procy`、ブラウザーのターミナル、ドライブ）。公開ポートでは空 |
| `encryption` | `device`: デバイスまで暗号化。`server`: サーバー上で読み取り可能。公開ポートでは空 |
| `path` | `direct`: データは[両端の間で直接](/docs/devices/direct-connections/)送られました。空: サーバー経由 |
| `node_id` | 通信を運んだサーバー（クラスターの場合） |
| `source_ip`、`source_port` | 接続元（まとめられた拒否ではポートは0） |
| `status`、`reason`、`attempts` | 結果と、拒否または失敗の場合はその理由 |
| `started_at`、`ended_at` | 開始と終了の日時（開いている間は `null`） |
| `bytes_to_device`、`bytes_to_user` | それぞれの方向に運んだデータ量。直接接続では、両端が報告した値 |
| `state` | `active`、`closed`、`lost` のいずれか |
| `source_familiar` | そのアドレスから最近、組織へのサインインがあったかどうか |

### 結果 {#outcomes}

* `allowed`: ACLが接続を許可しました。まだ開いている可能性があります。
* `denied`: トンネルのACLがそのアドレスを拒否しました。デバイス間トンネルの場合は、そのアドレスが許可された接続元でないか、上限に達しました。
* `failed`: 接続は許可されましたが、サーバーがデバイスを通じてトンネルの接続先に到達できませんでした。デバイス間トンネルの場合は、[接続に失敗するとき](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails)を参照してください。

### 状態 {#states}

* `active`: 接続が開いていて、それを保持するサーバーが接続の開始以来ずっと稼働しています。
* `closed`: 接続が終了しました。拒否された試行と失敗した試行は、何も開いたままにしないため、常に `closed` です。
* `lost`: 接続の終了が一度も報告されないまま、それを保持していたサーバーがその後再起動したか、なくなりました。接続はその時点で切断されています。

### 接続が終了した理由 {#why-a-connection-ended}

許可されて開いていた接続をProcy自身が終了させた場合は、`reason` があります。

* `public_ports`（**終了：公開ポートの設定が引き下げられました** と表示）: 管理者が組織の[公開ポート](/docs/hosted/organizations/#public-ports)の設定を引き下げ、トンネルが許可されなくなりました。トンネルは、そのすべての接続とともに閉じられました。
* `acl_changed`（**終了：トンネルのIPリストに含まれなくなりました** と表示）: トンネルのIPリストが変更され、接続のアドレスが許可されなくなりました。リストに残っているアドレスからの接続は続きます。

### 見覚えのある接続元 {#familiar-sources}

過去30日以内に、あるアドレスから誰かが組織のAPIまたはWebインターフェースにサインインしていれば、そのアドレスは **見覚えのある** 接続元です。見覚えのないアドレスからの接続がそれだけで問題というわけではありませんが（たとえば、デバイスの管理者が新しいネットワークから作業している場合）、特にトンネルにACLがない場合は確認する価値があります。Postgresを使わないセルフホストのサーバーでは判断できないため、`null` が返されます。

### 人と暗号化 {#person-and-encryption}

新しいProcyクライアントを持つデバイスへの `procy` を通じた接続は、本人のコンピューターからデバイスまで暗号化されており、`encryption` は `device` です。Webインターフェースでは **デバイスまで暗号化** と表示されます。古いクライアントのデバイスへの接続、ブラウザーのターミナル、ドライブでは `encryption` が `server` で、**サーバー上で読み取り可能** と表示されます。公開ポートへの接続では、どちらのフィールドも設定されません。このバージョンより前のサーバーは、この2つのフィールドを送らないため、そのエントリーは以前と同じように表示されます。

## 保存期間 {#retention}

エントリーは、デバイスの接続イベントと同様に30日間保存され、その後削除されます。

## プライバシー {#privacy}

記録されるのは、アドレス、ポート、ユーザー名、数、時間だけです。トンネルを通過する内容が読まれたり保存されたりすることは一切ありません。

## Webインターフェースでは {#in-the-web-interface}

**監査ログ** 権限を持つユーザーは、メニューの **トンネル** に **トンネルの接続履歴** があります。直近24時間の状況（接続、拒否された試行、失敗、現在有効な接続、見覚えのない接続元）、サーバーごとの接続、そして接続の一覧が表示され、一覧はデバイス、トンネル、結果、状態、サーバー、接続元、人で絞り込めます。`procy` を通じた接続では、公開ポートの代わりに人が表示され、デバイスまで暗号化されていたかどうかも表示されます。見覚えのない接続元と拒否は目立つように表示されます。

**トンネル** ページと各デバイスのトンネル一覧では、ACLのないトンネルに **すべてのアドレスに公開** と表示されます。本当にどこからでも到達できる必要がある場合を除き、そうしたトンネルにはACLを設定してください（[トンネルの管理](/docs/remote-access/managing-tunnels/)を参照）。

## API {#api}

どちらのルートにも監査ログの権限が必要で、返されるのはあなたの組織の接続だけです。サーバーがこれらを提供している場合、`GET /api/v1/status` の `capabilities` に `"tunnel_activity": true` が含まれます。

### 接続の一覧 {#list-connections}

`GET /api/v1/tunnel-activity` は新しい順に返し、次のパラメーターを受け付けます。

* `filter[client_id]`、`filter[tunnel_id]`、`filter[node_id]`、`filter[source_ip]`、`filter[username]`: 完全一致。
* `filter[status]`: `allowed`、`denied`、`failed` のカンマ区切りのリスト。
* `filter[state]`: `active`、`closed`、`lost` のいずれか。
* `filter[since]`、`filter[until]`: RFC 3339形式の日時（接続の開始時刻）。
* `page[limit]`（既定は50、最大500）と `page[offset]`。

```bash
curl -s -u "$CREDS" "$PROCY/tunnel-activity?filter[status]=denied&page[limit]=20"
```

```json
{
  "data": [
    {
      "id": "8c1f...", "client_id": "a1b2c3", "client_name": "Office router", "tunnel_id": "1", "node_id": "node-1",
      "protocol": "tcp", "scheme": "ssh", "local_port": 20005, "remote": "127.0.0.1:22",
      "source_ip": "203.0.113.7", "source_port": 0, "status": "denied", "reason": "", "attempts": 12,
      "started_at": "2026-11-28T10:00:00Z", "ended_at": "2026-11-28T10:01:00Z", "state": "closed",
      "bytes_to_device": 0, "bytes_to_user": 0, "source_familiar": false, "username": "", "encryption": ""
    }
  ],
  "meta": {"count": 1}
}
```

### 概要 {#summary}

`GET /api/v1/tunnel-activity/summary?hours=24`（1～720、既定は24）は、期間内に開始した接続と、現在有効な接続を数えます。

```json
{
  "data": {
    "since": "2026-11-27T10:00:00Z", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1, "active": 2,
    "distinct_sources": 6, "unfamiliar_sources": 1,
    "by_node": [{"node_id": "node-1", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1}]
  }
}
```

`denied` はエントリーの数、`denied_attempts` はそれらに含まれる試行の数です。`unfamiliar_sources` は、許可された接続のうち見覚えのないアドレスの数です（サーバーが判断できない場合は `null`）。

無効なパラメーター（不明な状態や結果、RFC 3339形式でない日時、範囲外の上限や期間）には `400 Bad Request` が返されます。

## 運用者による確認 {#operator-checks}

クラスターのプラットフォーム運用者は、運用者コンソールで **Tunnel security** を使えます。これはすべての組織の接続履歴を読み、合計、組織ごと、サーバーごとの集計と、2つの分離チェックを表示します。

* **Cross-organization sources**: ある組織のトンネルへの許可された接続のうち、その期間にほかの組織（または運用者コンソール）にはサインインしていて、その組織には一度もサインインしていないアドレスからのもの。無害な場合もありますが（複数の組織の仕事をするコンサルタント、共有のオフィスネットワーク）、ある組織が別の組織のトンネルを使っている場合はこのように現れます。
* **Open tunnels**: オンラインのデバイス上にある、ACLのないトンネル。ポートを見つけたインターネット上の誰でも、それを使おうと試みることができます。

**Public-port use** には、組織ごとに、トンネルのために開かれた公開ポートが一覧表示されます。それぞれが開かれた回数と使われた回数、最後に開かれた・使われた日時です（`GET /api/v1/operator/port-use?org=&since=&limit=&offset=`）。組織からは見えません。

運用者の概要画面には、2つの分離チェックが0でない場合に表示されます。サーバーの詳細画面にはそのサーバーの最近のトンネル接続が、組織の詳細画面にはその組織のトンネルの接続履歴が表示されます。

運用者APIも同じ内容を提供します。

* `GET /api/v1/operator/tunnel-activity` は、`org`、`node`、`client_id`、`status`（カンマ区切りのリスト）、`state`、`source_ip`、`username`、`limit`（既定は50、最大500）、`offset` を受け付けます。各エントリーは上記と同じで、`org` と `org_name` が加わります。
* `GET /api/v1/operator/tunnel-activity/summary?days=7`（1～30）: 合計、組織（接続履歴または開いたトンネルのあるもの）、サーバー、`cross_org_signals`、`open_tunnels`。
* `GET /api/v1/operator/tunnel-activity/cross-org?days=30`（1～30）: 組織とアドレスの組ごとに1件。接続、その最初と最後の日時、使われたトンネルとデバイス、ほかの組織（`other_orgs`。運用者は「Operators」と表示）を含みます。
* `GET /api/v1/operator/tunnel-activity/open-tunnels`: 開いたトンネルと、その組織、デバイス、サーバー、公開ポート、接続先。

あるアドレスが組織のものとみなされるのは、そのメンバーの誰かがそのアドレスからAPIを使った場合です。つまり、APIセッション（期限切れまで保持）か、組織の監査ログにあるパスワードまたはOIDCによるサインインの成功です。過去30日以内のサインインは、セッションがなくなったあとも数えられます。セッションなしで使われたAPIトークンは数えられません。

## クラスターのアップグレード {#upgrading-a-cluster}

デバイスプロセスは、データベース関数 `ingest_tunnel_connections` を通じてトンネルの接続履歴を記録します。デバイスロールがこの関数を呼び出せるよう、このリリースをインストールしたあと、すべてのリリースと同じく `rportd migrate --grant-to <application role> --grant-device-to <device role>` を実行してください。ロールに権限が付与されていないデバイスプロセスも起動はします。警告を一度ログに記録し、権限が付与されるまで、トンネルの接続履歴を送信待ちのキュー（outbox）に保持します。

以前のリリースのデバイスプロセスは、そのロールが `ingest_tunnel_connections` を実行できる間は起動を拒否します（知らないSECURITY DEFINER関数を一切許可しないためです）。権限を付与する前にデバイスプロセスをアップグレードしてください。また、デバイスプロセスを以前のリリースに戻すには、先に権限を取り消してください: `REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>`。

デバイスプロセスをこのリリースより前に戻すには、先に権限を取り消してください。デバイスプロセスは、そのロールが知らないデータベース関数を実行できる場合、起動を拒否するためです。

```sql
REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>;
```
