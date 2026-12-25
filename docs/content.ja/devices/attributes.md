---
title: "タグとラベル：デバイスの分類と絞り込み"
weight: 40
slug: attributes
source_hash: bc1548440a0db43a45b53070c983a003550cd85e9b8a78477580df53f636cd19
---
{{< toc >}}

タグとラベルはデバイスを説明するもので、デバイスの検索、絞り込み、グループ分けに使います。このページでは、Webインターフェース、デバイス上、APIでタグとラベルを設定する方法を説明します。ホスト型Procyとセルフホストのサーバーの両方に当てはまります。

- **タグ** は単語です：`["win", "server", "vm"]`。
- **ラベル** はキーと値のペアです：`{"country": "France", "city": "Lille", "datacenter": "OVH"}`。

Procyは、デバイスのタグとラベルをサーバー上で保持します。新しいデバイスの属性ファイルは、最初に接続したときにタグとラベルを設定します。それ以降は、デバイスがオンラインかどうかにかかわらず、WebサイトまたはAPIで変更します。タグとラベルは[デバイスグループ](/docs/devices/client-groups/)のルールで使えます。たとえば、`workstation` タグの付いたすべてのデバイスへのアクセスをチームに与えることができます。[デバイスにアクセスできる人](/docs/devices/who-can-reach-a-device/)をご覧ください。

## Webインターフェースで {#in-the-web-interface}

デバイスを開いて **インベントリ** タブに移動し、**タグとラベル** カードで **編集** を選びます。そこでタグとラベルを追加、変更、削除できます。デバイスがオフラインの間でもかまいません。

変更はすぐに反映されます。たとえば、デバイスがどのデバイスグループに属するかにも反映されます。デバイスがオンラインの場合、Procyはその変更をデバイスの属性ファイルにも書き込みます。これはベストエフォートで、失敗してもサーバー上の変更は有効です。

## デバイス上で {#on-the-device}

新しいデバイスの属性ファイルは、そのデバイスの最初のタグとラベルを設定します。このファイルはJSONファイルで、`rport.conf` の `[client]` セクションの `attributes_file_path` で指定します。インストーラーは、Linuxでは `/var/lib/rport/client_attributes.json`、Windowsでは `C:\Program Files\rport\client_attributes.json` を使い、デバイスの市区町村と国を調べられた場合はラベルとして書き込みます。

```toml
[client]
  attributes_file_path = "/var/lib/rport/client_attributes.json"
```

```json
{
  "tags": ["win", "server", "vm"],
  "labels": {
    "country": "France",
    "city": "Lille",
    "datacenter": "OVH"
  }
}
```

属性ファイルがない場合でも、`rport.conf` の `[client]` セクションに `tags = ['win', 'server']` と書けば最初のタグを設定できます。ただしラベルは設定できません。両方が設定されている場合は `attributes_file_path` が優先されます。

{{< hint type=important title="最初の接続時のみ" >}}
Procyがデバイスから報告されたタグとラベルを読み込むのは、そのデバイスを初めて認識したときだけです。それ以降は、デバイス上の属性ファイルや `tags =` を編集しても、再起動した後でも、タグとラベルは変わりません。WebサイトまたはAPIで変更してください。デバイス側から変更できないため、タグとラベルは、アクセスを与えるデバイスグループや[承認が必要な](/docs/remote-access/access-requests/)デバイスグループでも安全に使えます。
{{< /hint >}}

サーバー上で削除された後に再び接続したデバイスは、新しいデバイスとして扱われます。そのファイルによってタグとラベルが再び設定されます。Procyは、デバイスがオンラインの間に変更をファイルに書き込むことで、ファイルの内容をサーバーの値に近い状態に保ちます。

## APIで {#through-the-api}

新しいタグとラベルの全体を `PUT /api/v1/clients/{client_id}/attributes` に送ります。部分的な更新はサポートされていません。

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/clients/web-01/attributes \
  -H 'Content-Type: application/json' \
  --data-raw '{"tags": ["linux", "web"], "labels": {"city": "Lille"}}'
```

`GET /api/v1/clients/{client_id}/attributes` はタグとラベルを返します。どちらもデバイスがオンラインかどうかにかかわらず動作します。サーバーは変更を保存し、デバイスが接続していればデバイスに送ります。

## 絞り込み {#filtering}

デバイスの一覧は、`filter[tags]` と `filter[labels]` でタグとラベルによって絞り込めます。ラベルは `key: value` の形式で照合されます。`*` はワイルドカードとして使えます。

```text
GET /api/v1/clients?filter[tags]=server
GET /api/v1/clients?filter[tags]=ser*
GET /api/v1/clients?filter[tags]=and(Linux,Datacenter 4)
GET /api/v1/clients?filter[labels]=city: Cologne
GET /api/v1/clients?filter[labels]=*: Cologne
```

スペースは `%20` としてURLエンコードしてください。`GET /api/v1/client-tags` は、すべてのタグとそのタグを持つデバイスを一覧表示します。すべてのフィルターについては[APIリファレンス](/docs/api/)をご覧ください。
