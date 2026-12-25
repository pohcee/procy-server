---
title: "保管庫：パスワードと鍵をチームで安全に共有"
weight: 50
slug: vault
source_hash: 74aebd628918ca65a5988a008773f81d6cb5a48e0e37a6f69087cfa5e1b56730
---
{{< toc >}}

保管庫は、パスワード、鍵、メモをサーバー上に暗号化して保存するので、チームはそれらをあちこちにコピーせずに共有できます。項目は1台のデバイスに属することも、グローバルにすることもでき、特定のユーザーグループに制限することもできます。このページはホスト型Procyとセルフホストのサーバーの両方に当てはまります。違うのは[ロックの解除](#self-hosted-initialize-unlock-and-lock)だけです。

* **ホスト型Procy：** 保管庫はすぐに使えます。各組織の項目は組織独自の鍵で暗号化されます。パスフレーズはなく、保管庫がロックされることはありません。
* **セルフホスト：** 管理者がパスフレーズを一度設定し、サーバーを再起動するたびにそのパスフレーズで保管庫のロックを解除します（サーバーが鍵プロバイダーを使う場合を除きます。後述）。

ユーザーグループには **vault** 権限が必要です（[権限](/docs/hosted/permissions-model/)をご覧ください）。

## Webインターフェースで保管庫を使う {#use-the-vault-in-the-web-interface}

**設定 → 保管庫** を開きます。項目は、グローバルな項目とデバイスごとの項目に分けて表示されます。

**エントリを追加** をクリックし、次の項目を入力します。

**鍵**
: 項目の名前。例：`router admin password`。

**種類**
: `secret`（既定値）、`text`、`string`、`markdown`。種類によって、インターフェースでの値の表示方法が決まります。

**クライアントID（任意）**
: 項目が属するデバイス。グローバルな項目にする場合は空欄のままにします。

**必要なユーザーグループ（任意）**
: 設定すると、このユーザーグループのメンバーだけが値を読み取り、変更、削除できます。

**値**
: シークレットそのもの。暗号化されるのはこのフィールドだけです。鍵（名前）、クライアントID、その他のフィールドは平文で保存されるので、そこにシークレットを入れないでください。

項目の横にあるメニューで、表示、編集、削除ができます。

{{< hint type=tip >}}
SSHとリモートデスクトップのサインインには、保管庫の項目ではなく、デバイスの[認証情報](/docs/remote-access/terminal/#credentials)を使ってください。そうすれば、パスワードを見せずに使ってもらえます。自分だけが使う鍵については、保管庫の鍵で同じく暗号化される[自分のSSH鍵](/docs/remote-access/terminal/#your-own-ssh-keys)をご覧ください。SSHの認証情報がないデバイスでは、`ssh-user` 項目も引き続き使えます。`procy-metadata` は、デバイスのすべての保管庫の項目を出力します。
{{< /hint >}}

## APIで保管庫を使う {#use-the-vault-through-the-api}

例では[APIトークン](/docs/api-and-cli/api-authentication/)とホスト型Procyを使っています。

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

項目を追加します。

```shell
curl -s -u "$CREDS" -X POST "$PROCY/vault" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "client_id": "client123",
    "required_group": "",
    "key": "asset-tag",
    "value": "A-1042",
    "type": "string"
  }' | jq
```

レスポンスには新しい項目の `id` が含まれます。

項目を一覧表示します（値は含まれません）。

```shell
curl -s -g -u "$CREDS" "$PROCY/vault?filter[client_id]=client123&sort=key" | jq
```

1つの項目を、復号された値とともに読み取ります。

```shell
curl -s -u "$CREDS" "$PROCY/vault/5" | jq
```

```json
{
  "data": {
    "id": 5,
    "client_id": "client123",
    "required_group": "",
    "key": "asset-tag",
    "value": "A-1042",
    "type": "string",
    "created_at": "2026-11-25T09:46:07Z",
    "created_by": "you@example.com",
    "updated_at": "2026-11-25T09:46:07Z",
    "updated_by": "you@example.com"
  }
}
```

項目を変更するには `PUT /vault/{id}` に本文全体（追加するときと同じくすべてのフィールド）を送り、削除するには `DELETE /vault/{id}` を使います。

一覧は、`id`、`client_id`、`created_by`、`created_at`、`key` で並べ替えと絞り込みができます。たとえば `?sort=-created_at`（新しい順）や `?filter[key]=one,two`（どちらかの鍵）です。curlでは、角かっこがパターンとして扱われないように `-g` を指定してください。

## 保管庫をバックアップする {#back-up-the-vault}

保管庫の鍵（セルフホストのサーバーではパスフレーズ）を失うと、値を読み取れなくなります。たとえば次のスクリプトで、値のバックアップを取っておいてください。すべての項目を読み取れるグループのメンバーのAPIトークンが必要です。

```bash
#!/bin/sh
set -e
PROCY=https://procy.sh/api/v1
CREDS='you@example.com:<api-token>'
DIR=./vault-backup
mkdir -p "$DIR"
for ID in $(curl -sf -u "$CREDS" "$PROCY/vault" | jq -r '.data[].id'); do
  curl -sf -u "$CREDS" "$PROCY/vault/$ID" -o "$DIR/$ID.json"
done
tar czf vault-backup.tar.gz "$DIR"
# remove the clear-text copies
find "$DIR" -type f -exec shred -u {} \;
rm -rf "$DIR"
```

アーカイブには値が平文で含まれます。暗号化して保存してください。

## セルフホスト：初期化、ロック解除、ロック {#self-hosted-initialize-unlock-and-lock}

**セルフホストのみ。** スタンドアロンのサーバーでは、保管庫は4～32バイトのパスフレーズで保護されます。サーバーはパスフレーズをメモリ上にしか保持しないため、再起動のたびに、管理者がロックを解除するまで保管庫は **ロック** されます。パスフレーズを失うと、値も一緒に失われます。

Webインターフェースの **設定 → 保管庫** には、初回は **保管庫を初期化**（パスフレーズを入力して再入力）、ロックされているときは **保管庫のロックを解除**、ロックが解除されている間は **保管庫をロック** が表示されます。APIでは次のようにします（管理者のみ）。

```shell
# status: "init" is "uninitialized" or "setup-completed", "status" is "locked" or "unlocked"
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/vault-admin | jq

# initialize, once
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/vault-admin/init \
  -H 'Content-Type: application/json' --data-raw '{"password": "<VAULT_PASSPHRASE>"}'

# unlock after a restart
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/vault-admin/sesame \
  -H 'Content-Type: application/json' --data-raw '{"password": "<VAULT_PASSPHRASE>"}'

# lock
curl -s -u admin:$PASSWORD -X DELETE https://procy.example.com/api/v1/vault-admin/sesame
```

サーバーのデータディレクトリにある保管庫のデータベースを、パスフレーズと一緒にバックアップしてください。

Postgresを使うサーバーでは、代わりに鍵プロバイダー `[vault] key_provider = "kms"`（Cloud KMS）または `"local"`（鍵ファイル）で保管庫を保護できます。各テナントが独自の鍵を持ち、パスフレーズはなく、保管庫がロックされることはありません。その場合、Webインターフェースにパスフレーズのフォームは表示されません。[Postgresでの保管庫](/docs/self-hosting/postgres/#the-vault)をご覧ください。
