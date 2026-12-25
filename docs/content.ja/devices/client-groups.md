---
title: "デバイスグループ：ルールでデバイスをまとめる"
weight: 30
slug: client-groups
source_hash: 9a8e4d1e7db9a1b8094e2ae2ace91dacba14b11018dd0bcca61470483d13c0fa
---
{{< toc >}}

デバイスグループは、名前の付いたデバイスの集まりです。APIと設定では **client group**（`/client-groups`）と呼ばれます。グループを使うと、多数のデバイスへの[アクセスをユーザーグループに一度に与え](/docs/devices/who-can-reach-a-device/)たり、多数のデバイスでコマンドやスケジュールを実行したり、デバイスの一覧を絞り込んだりできます。グループには、選んだデバイスを載せることも、タグの付いたすべてのLinuxデバイスのようにルールで選ぶこともできます。ルールに一致するデバイスは自動的にグループに加わります。このページはホスト型Procyとセルフホストのサーバーの両方に当てはまります。

## グループを管理する {#manage-groups}

管理者は **設定 → デバイスグループ** でグループを確認できます。各グループのデバイス数、そのうちオンラインの台数、ルールの説明、**許可されたユーザーグループ** が表示されます。許可されたユーザーグループがないグループには **管理者のみ** と表示され、管理者以外の誰もこのグループを通じてデバイスにアクセスできません。**デバイス** ページでは、グループの選択欄で一覧をグループごとに絞り込めます。

**グループを追加** でエディターが開きます。グループにIDと説明を付けてから、デバイスを選びます。

- **選択したデバイス**：一覧からデバイスを選びます。グループに含まれるのは選んだデバイスだけで、1台ずつ追加・削除できます。デバイスの **アクセス** カード（**グループに追加**）からも追加できます。
- **タグ付きのデバイス**：特定のタグ（たとえば `ci`）を持つすべてのデバイス。
- **カスタムルール**：OSファミリー、名前、ラベルなど、1行に1つのルールを指定し、「これらのルールの **すべて** に一致するデバイス」を選びます。値はチップで指定し、`*` はワイルドカードです。タグのルールでは、タグの **いずれか** または **すべて** を必須にできます。

編集中は、**プレビュー** に一致するデバイスと、それぞれに一致したルールの値が表示されます。変更によってグループから外れるデバイスがある場合は、プレビューにそれらも表示されます。どのデバイスにも一致しないグループを保存しようとすると、確認を求められます。

**許可されたユーザーグループ** では、既存のユーザーグループから選びます。そのメンバーはグループ内のすべてのデバイスにアクセスできます。ユーザーグループの側から設定することもできます。[デバイスにアクセスできる人](/docs/devices/who-can-reach-a-device/#the-user-groups-side)をご覧ください。

エディターでグループのルールを変更すると、新しいルールが送信されます。説明や許可されたユーザーグループだけを変更した場合、ルールはそのまま維持されます。

## ルール {#rules}

グループの `params` によって、どのデバイスがグループに属するかが決まります。各パラメーターには値のリストを指定します。

- 完全一致の値（大文字と小文字は区別しません）：`"client_id": ["web-01", "web-02"]` はこの2台のデバイスを選びます。
- ワイルドカード `*` を含む値（大文字と小文字は区別しません）：`"os_family": ["linux*", "*win*"]` は、OSファミリーが `linux` で始まるか、`win` を含むデバイスを選びます。

デバイスは、パラメーターの値のいずれかに一致すれば、そのパラメーターに一致します。パラメーターが複数ある場合、デバイスはそのすべてに一致する必要があります。

```json
"params": {
  "tag": ["QA", "my-tag*"],
  "os_family": ["linux*", "ubuntu*"]
}
```

これは、`QA` タグまたは `my-tag` で始まるタグを持ち、**かつ** OSファミリーが `linux` または `ubuntu` で始まるデバイスを選びます。タグやIPアドレスのように、デバイス側に複数の値があるパラメーターでは、1つの値が一致すれば十分です。

複数のタグを同時に必須にするには、`and` を使います。

```json
"params": {
  "tag": { "and": ["Linux", "Datacenter 3"] }
}
```

`or` も同じように使え、単純なリストの場合の既定値です。

ラベルのルールでは、ラベルのキーと、それぞれが取りうる値を列挙します。

```json
"params": {
  "label": { "site": ["lab-*"], "role": ["web", "db"] }
}
```

これは、`lab-` で始まる `site` ラベル **と**、`web` または `db` の `role` ラベルを持つデバイスを選びます。列挙したすべてのキーがデバイスにある必要があります。

注意すべき点が3つあります。

- **ルールのない** グループ（`"params": {}`）は、どのデバイスにも一致しません。
- 省略したルールはグループを制限しないので、**ルールを削除するとグループは広がります**。空のリストを持つルール（`"client_id": []`）は、どのデバイスにも一致しません。
- タグとラベルは[Procyが保持する](/docs/devices/attributes/)もので、デバイス側からは変更できません。名前、ホスト名、OS、アドレス、バージョンは、デバイスが接続するたびにデバイスから送られてきます。

パラメーターは、`client_id`、`name`、`hostname`、`os`、`os_arch`、`os_family`、`os_kernel`、`ipv4`、`ipv6`、`tag`、`label`、`version`（クライアントのバージョン）、`address`、`client_auth_id`（デバイスが接続に使う[デバイス認証情報](/docs/devices/who-can-reach-a-device/#device-credentials-are-not-access)）、`connection_state` です。

グループの `client_ids` には、グループに属するデバイスが一覧表示されます。これは読み取り専用です。

## APIでグループを管理する {#manage-groups-through-the-api}

`/client-groups` のエンドポイントで、デバイスグループの作成、変更、一覧表示、削除を行います。グループの変更には管理者権限が必要です。セルフホストの場合は `https://procy.sh` を自分のサーバーのアドレスに置き換えてください。トークンについては[API認証](/docs/api-and-cli/api-authentication/)をご覧ください。

### グループを作成する {#create-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### グループを変更する {#change-a-group}

変更すると、説明と許可されたユーザーグループが置き換えられます。グループのルールをそのまま維持するには `params` を省略し、ルールを削除するには `"params": {}` を送ります。次の変更では3つすべてを設定しています。

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/client-groups/qa-linux \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA", "my-tag*"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### グループを表示する {#show-a-group}

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/client-groups/qa-linux
```

```json
{
  "data": {
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "os_family": ["linux*", "ubuntu*"],
      "tag": ["QA", "my-tag*"]
    },
    "allowed_user_groups": ["QA"],
    "client_ids": ["qa-ubuntu-16", "qa-ubuntu-20"]
  }
}
```

応答にはすべてのパラメーターが含まれ、設定されていないものは `null` になります（上の例では省略しています）。`GET /api/v1/client-groups` はすべてのグループを一覧表示します。

### グループのルールをプレビューする {#preview-a-groups-rules}

`POST /api/v1/client-groups/preview` は、何も保存せずに、ルールに一致するデバイスを返します。グループを編集するときに `group_id` を加えると、グループから外れるデバイスも確認できます。

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/preview \
  -H 'Content-Type: application/json' \
  --data-raw '{"params": {"tag": ["ci"]}, "group_id": "ci-runners"}'
```

```json
{
  "data": {
    "total": 2,
    "connected": 1,
    "clients": [
      { "id": "runner-01", "name": "runner-01", "hostname": "runner-01", "connection_state": "connected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci", "linux"],
                    "matched": true, "matched_values": ["ci"] }] },
      { "id": "runner-02", "name": "runner-02", "hostname": "runner-02", "connection_state": "disconnected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci"],
                    "matched": true, "matched_values": ["ci"] }] }
    ],
    "truncated": false,
    "leaving": [{ "id": "web-01", "name": "web-01" }]
  }
}
```

`clients` には名前順に最大200台のデバイスが表示され、`total` はその総数です。保存時に拒否されるルールの場合は、同じメッセージとともに400が返されます。

### デバイスを1台追加・削除する {#add-or-remove-one-device}

選択したデバイスのグループ（ルールが `client_id` だけか、ルールがないグループ）では、グループ全体を送らずにデバイスを1台追加・削除できます。

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/ci-runners/clients \
  -H 'Content-Type: application/json' \
  --data-raw '{"client_id": "web-01"}'

curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/ci-runners/clients/web-01
```

ほかのルールでデバイスを選ぶグループでは、409（`group_has_rules`）が返されます。最後のデバイスを削除すると `"client_id": []` が残り、どのデバイスにも一致しなくなります。

### グループを削除する {#delete-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/qa-linux
```

デバイス自体には影響しません。
