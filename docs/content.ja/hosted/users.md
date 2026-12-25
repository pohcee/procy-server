---
title: "ユーザーとユーザーグループの管理"
weight: 30
slug: users
source_hash: 1c3a08dd2de7f4a60f64e27118c1ef63b8c3f3ba49ad3af50b4199a3b084f286
---
{{< toc >}}

ユーザーとは、Procyにサインインする人のことです。このページでは、WebインターフェースとAPIで、ユーザー、そのグループ、セッションを管理する方法を説明します。ホスト型Procyとセルフホストのサーバーの両方に当てはまります。ホスト型Procyでは、ユーザーは組織のメンバーです。招待とサインイン方法については[組織とメンバー](/docs/hosted/organizations/)をご覧ください。

## Webインターフェースで {#in-the-web-interface}

管理者は **設定** でユーザーを管理します。

- **ユーザー** には、サインインできるすべての人がグループとともに一覧表示されます。ホスト型Procyでは **メンバーを招待** で、組織が1つだけのセルフホストのサーバーでは **ユーザーを追加** で人を追加します。各ユーザーの操作メニューには、**編集**、**セッションを管理**（サインインの確認と終了）、**サインイン方法**（ユーザーにリンクされたGoogleアカウントやMicrosoftアカウント。リンクを解除できます）、**組織から削除** または **削除** があります。
- **ユーザーグループ** には、グループ、各グループが与える権限、各グループがアクセスできるデバイスの数が一覧表示されます。ユーザーは、所属するすべてのグループのすべての権限を得ます。[権限モデル](/docs/hosted/permissions-model/)をご覧ください。グループを開くと、その **メンバー** と、アクセスを許可されている **デバイスグループ** を確認・変更でき、自身のリストにそのグループを載せているデバイスも確認できます。[デバイスにアクセスできる人](/docs/devices/who-can-reach-a-device/#the-user-groups-side)をご覧ください。

各ユーザーは、自分のパスワード、2要素認証、サインイン方法を **設定 → プロフィール** で管理します。

ユーザーを組織から削除するか削除すると、そのユーザーのセッションはすぐに終了し、APIトークンも即座に無効になります。

## パスワード {#passwords}

ユーザーがパスワードを持つ場合、サーバーはパスワードをハッシュ化してから保存します。新しいパスワードは14文字以上で、よく使われる単語やパターンに対するチェックに合格する必要があります。セルフホストのサーバーでは、`[api]` セクションの `password_min_length` と `password_zxcvbn_minscore` でこれらのルールを変更できます。

[シングルサインオンのみでサインインする](/docs/hosted/organizations/#require-single-sign-on)アカウントには、パスワードは不要です。

## APIで {#through-the-api}

`/users` と `/user-groups` のエンドポイントでユーザーとグループを管理します。管理者権限が必要です。すべてのフィールドは[APIリファレンス](/docs/api/)に記載しています。例では[APIトークン](/docs/api-and-cli/api-authentication/)を使っています。セルフホストの場合は、`https://procy.sh` を自分のサーバーのアドレスに置き換えてください。

### ユーザーを一覧表示する {#list-users}

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/users
```

```json
{
  "data": [
    { "username": "admin@example.com", "groups": ["Administrators"] },
    { "username": "ops@example.com", "groups": ["Operators"] }
  ]
}
```

一覧にパスワードのハッシュが含まれることはありません。

### ユーザーを作成する {#create-a-user}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/users \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "username": "ops@example.com",
    "password": "<NEW_PASSWORD>",
    "groups": ["Operators"]
  }'
```

ホスト型Procyでは、Webインターフェースの **メンバーを招待** を使うことをおすすめします。別の組織にすでにアカウントを持っている人にも対応できます。

### ユーザーを変更する {#change-a-user}

変更したいフィールドだけを送ります。`groups` はリスト全体を置き換えるので、ユーザーが引き続き所属するすべてのグループを含めてください。

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/users/ops@example.com \
  -H 'Content-Type: application/json' \
  --data-raw '{ "groups": ["Operators", "Support"] }'
```

グループの変更は、すでに開いているセッションも含めてすぐに反映されます。パスワードの変更は、ユーザーが次にサインインしたときに反映されます。すでに開いているセッションは、終了するまで使えます。すぐに終了させるには、ユーザーのセッションを削除する（`DELETE /api/v1/users/{user}/sessions`）か、Webインターフェースの **セッションを管理** を使います。

### ユーザーを削除する {#delete-a-user}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/users/ops@example.com
```

ホスト型Procyでは、ユーザーはあなたの組織からのみ削除されます。

### グループの権限を設定する {#set-a-groups-permissions}

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/Operators \
  -H 'Content-Type: application/json' \
  --data-raw '{ "permissions": { "commands": true, "tunnels": true, "monitoring": true } }'
```

### グループのメンバーを設定する {#set-a-groups-members}

この組織におけるグループのメンバーのリスト全体を送ります。リストに含まれない人はグループから外れます。

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/support/members \
  -H 'Content-Type: application/json' \
  --data-raw '{ "users": ["alice@example.com", "bob@example.com"] }'
```

ユーザーのグループを変更する場合と同じルールが適用されます。組織には少なくとも1人の管理者が残り、ユーザーを変更できない場合（単一の固定ユーザー）はサーバーが拒否します。

### グループがアクセスできるデバイスグループを設定する {#set-the-device-groups-a-group-is-allowed-on}

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/support/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{ "client_groups": ["ci-runners", "web-servers"] }'
```

これにより、どの[デバイスグループ](/docs/devices/client-groups/)がこのユーザーグループを許可するかを正確に設定します。リストにあるデバイスグループには追加され、それ以外からは削除されます。`GET /api/v1/user-groups/support/access` では、メンバー、デバイスグループ、そのグループをリストに載せているデバイス、アクセスできるデバイスの数を確認できます。

### グループを削除する {#delete-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/user-groups/support
```

これにより、そのグループはすべてのデバイスグループとすべてのデバイス自身のリストからも削除され、削除のたびに監査ログに記録されます。後から同じ名前で作成したグループには、アクセス権は何もありません。

## セルフホスト：ユーザーの保存場所 {#self-hosted-where-users-are-stored}

セルフホストのサーバーでは、[API認証](/docs/api-and-cli/api-authentication/)で説明しているとおり、ユーザーはデータベース、JSONファイル、または単一の固定ユーザーとして保存されます。これによってできることが変わります。

- **データベース：** このページのすべての操作ができます。グループの権限には `group_details` テーブル（`auth_group_details_table`）が必要です。
- **JSONファイル（`auth_file`）：** ユーザーAPIは動作しますが、API以外で行った変更は `rportd` の再起動時にしか読み込まれません。グループの権限を保存できないため、ほとんどの機能は `Administrators` しか使えません。
- **単一の固定ユーザー（`auth`）：** ユーザー管理はありません。

ユーザーAPIを使う前に、`Administrators` グループのユーザーを少なくとも1人作成してください。
