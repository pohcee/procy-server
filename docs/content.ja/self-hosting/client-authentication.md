---
title: 'クライアント認証（クライアントの認証情報の保存先）'
weight: 50
slug: client-authentication
source_hash: 92ca97f96e69a5532e7bb4cec7e392172ae799c14ab265c818c6329442672eaf
---

{{< toc >}}

セルフホストのサーバーが、クライアントのログインに使う認証情報（クライアント認証IDとパスワード）をどこに保存するかを選びます。[procy.sh](https://procy.sh)や、[Postgres](/docs/self-hosting/postgres/)を使うサーバーでは、認証情報はデータベースに保存され、Web UIの **デバイス認証情報** ページかAPIで管理します。その場合、このページは読み飛ばして構いません。

単独のサーバーは、次の3つのいずれかからクライアントの認証情報を読み込みます。

1. 設定ファイル内の単一の認証情報
2. JSONファイル
3. データベースのテーブル

使えるのは1つだけで、組み合わせることはできません。ファイルかテーブルを使えば、APIとUIで認証情報を管理できます。

## 単一の認証情報 {#a-single-credential}

{{< hint type=caution >}}
本番環境向けではありません。すべてのクライアントが1つの認証情報を共有すると、1台のクライアントだけを締め出すことができず、パスワードが漏れた場合はすべてのクライアントを設定し直す必要があります。
{{< /hint >}}

`rportd.conf` の `[server]` セクションで:

```text
auth = "rport:a-strong-password12345"
```

`rportd` は、`rportd.example.conf` にあるサンプルの認証情報 `clientAuth1:1234` では起動を拒否します。変更を反映するには、`rportd` を再起動します。

クライアントは、次の3つのいずれかの方法で認証情報を渡します。最初に見つかったものが使われます。

1. コマンドライン: `--auth rport:a-strong-password12345`
2. クライアントの設定ファイルの `[client]` セクション: `auth = "rport:a-strong-password12345"`
3. 環境変数 `RPORT_AUTH`

## ファイル {#a-file}

クライアントごとに認証情報を用意するには、JSONファイルを作成します。たとえば `/var/lib/rport/client-auth.json` です。

```json
{
    "client1": "yienei5Ch-quoo3Eiv",
    "client2": "ieRi1Noo2-Thaech4u",
    "client3": "Oow8ooqu-ahGh2iet"
}
```

そして、`[server]` セクションでそのファイルを指定します。

```text
auth_file = "/var/lib/rport/client-auth.json"
```

`rportd` がファイルを読むのは起動時だけです。動作中に行った編集は、再起動するまで反映されません。APIとUIで認証情報を管理するには、`rport` ユーザーがファイルに書き込めるようにしてください（`chown rport /var/lib/rport/client-auth.json`）。

## データベースのテーブルを使う {#using-a-database-table}

まず、`rportd.conf` の `[database]` セクションでデータベースへの接続を設定します。MySQL/MariaDBとSQLiteに対応しています。設定については[設定例](https://github.com/pohcee/procy-server/blob/main/rportd.example.conf)を参照してください。テーブルはご自身で作成します。

{{< tabs "create-table" >}}
{{< tab "MySQL/MariaDB" >}}

```sql
CREATE TABLE `clients_auth` (
  `id` varchar(100) PRIMARY KEY,
  `password` varchar(100) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
```

{{< /tab >}}
{{< tab "SQLite" >}}

```sql
CREATE TABLE `clients_auth` (
  `id` varchar(100) PRIMARY KEY,
  `password` varchar(100) NOT NULL
);
```

{{< /tab >}}
{{< /tabs >}}

次に、`[server]` セクションでテーブル名を指定し、`rportd` を再起動します。

```text
auth_table = "clients_auth"
```

## Postgresの場合 {#on-postgres}

`[storage] backend = "postgres"` のサーバーでは、`auth`、`auth_file`、`auth_table` の設定は拒否されます。認証情報はPostgresにargon2idのハッシュとして保存されます。認証情報を作成すると、パスワードが一度だけ表示されます（空のままにするとサーバーが生成します）。その後は、管理者を含め誰も読むことはできません。クライアント認証IDは、サーバー上のすべての組織を通じて一意です。IDによって、クライアントがどの組織に属するかをサーバーが判断するからです。[Postgresへの移行](/docs/self-hosting/postgres/#move-a-standalone-server-to-postgres)では既存のIDとパスワードが保持されるため、クライアントは変更なしで動作し続けます。

## APIで認証情報を管理する {#manage-credentials-through-the-api}

[API](/docs/api/)の `/clients-auth` エンドポイントで、認証情報の一覧表示、追加、削除、新しいパスワードの設定ができます（管理者のみ）。単一の認証情報の場合は使えません。

認証情報を一覧表示します（単独のサーバーではパスワードが表示され、Postgresのサーバーでは表示されません）。

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/clients-auth | jq
```

認証情報を追加します。

```shell
curl -X POST https://procy.example.com/api/v1/clients-auth \
  -u admin:$PASSWORD \
  -H 'Content-Type: application/json' \
  --data-raw '{"id": "client4", "password": "<CLIENT_PASSWORD>"}'
```

IDとパスワードは3文字以上が必要です。APIはフィルタリングとページ分割に対応しています。

既存の認証情報に新しいパスワードを設定します（本文を空にするか `{}` にするとサーバーが生成します。または `{"password": "<NEW_PASSWORD>"}` を送ります）。応答には新しいパスワードが一度だけ含まれます。

```shell
curl -X POST https://procy.example.com/api/v1/clients-auth/client4/password \
  -u admin:$PASSWORD
```

```json
{"data": {"id": "client4", "password": "<NEW_PASSWORD>"}}
```

新しいパスワードは古いパスワードを置き換えます。古いパスワードを読めないPostgresでは、これがパスワードを再び表示させる方法です。古いパスワードで接続しているデバイスは接続したままですが、サーバーはデバイスの次回のログイン（再接続または再起動）で古いパスワードを拒否します。そのため、デバイスの `auth` 設定を更新するか、新しいパスワードでクライアントを再インストールしてください。不明なIDにはHTTP 404が返されます。変更は、パスワードを含めずに監査ログに記録されます。

サードパーティーのツールがファイルやテーブルに直接書き込む場合は、`[server]` でAPIの書き込みアクセスを無効にします。その場合、書き込みにはHTTP 403が返されます。

```text
auth_write = false
```
