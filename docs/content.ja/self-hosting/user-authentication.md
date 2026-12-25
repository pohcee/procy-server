---
title: "ユーザー認証と2要素認証（セルフホスト）"
weight: 25
slug: user-authentication
source_hash: b621a46097ccca8dd36c3ff08282d7305534dcab42b0059f709c8508fb1d3cf2
---
{{< toc >}}

**セルフホストのみ。** このページでは、セルフホストの `rportd` がユーザーとパスワードを保存する場所、2要素認証によるサインイン、そしてリバースプロキシへの認証の委任について説明します。ホスト型Procyでは、ユーザーはGoogleまたはMicrosoftでサインインし、メンバーは[組織](/docs/hosted/organizations/)で管理します。APIトークンとAPIの呼び出しについては、[APIトークンと認証](/docs/api-and-cli/api-authentication/)を参照してください。

{{< hint type=tip >}}
可能であれば、サーバーにパスワードを保存するのではなく、[OIDC](/docs/self-hosting/oidc/)を使ってお使いのIDプロバイダーでサインインできるようにしてください。その場合、スクリプトは[APIトークン](/docs/api-and-cli/api-authentication/)を使います。
{{< /hint >}}

## 認証情報の保存とユーザーの管理 {#storing-credentials-managing-users}

`rportd` は、次の3か所のいずれかからユーザーを読み込みます。

1. `rportd.conf` 内の、平文のパスワードを持つ単一のユーザー
2. bcryptでハッシュ化したパスワードを持つユーザーファイル
3. bcryptでハッシュ化したパスワードを持つデータベースのテーブル

使うのは1つだけにしてください。2つ以上あると `rportd` は起動を拒否します。WebインターフェースやAPIでユーザーを管理するには、データベースに保存してください。[Postgres](/docs/self-hosting/postgres/)を使うサーバーはPostgresにユーザーを保存するため、以下のどれも必要ありません。

{{< hint type=important title="権限にはデータベースが必要です" >}}
[ユーザーグループの権限](/docs/hosted/permissions-model/)を保存できるのは、`group_details` テーブル（`auth_group_details_table`）を持つデータベースだけです。単一のユーザーやユーザーファイルでは権限を評価できないため、コマンドやスクリプトの実行、トンネルの作成、保管庫・スケジューラー・アップロードの使用ができるのは `Administrators` のメンバーだけで、それ以外のユーザーには「403 Forbidden」が返されます。`rportd` は起動時にこのことをログに記録します。
{{< /hint >}}

### 固定の単一ユーザー {#hardcoded-single-user}

`rportd.conf` の `[api]` セクションで:

```toml
[api]
  auth = "admin:<your-password>"
```

`rportd` は、`rportd.example.conf` のサンプルの認証情報では起動を拒否します。単一のユーザーでは、2要素認証によるサインインは使えません。

### ユーザーファイル {#user-file}

複数のユーザーには、bcryptでハッシュ化したパスワードを持つJSONファイルを作成します。

{{< tabs "user-file" >}}
{{< tab "2要素認証なし" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"]
  },
  {
    "username": "bunny",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Bunnies"]
  }
]
```

{{< /tab >}}
{{< tab "メールまたはPushoverによる2要素認証" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"],
    "two_fa_send_to": "admin@example.com"
  }
]
```

{{< /tab >}}
{{< tab "認証アプリ（TOTP）" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"],
    "totp_secret": ""
  }
]
```

`totp_secret` は、ユーザーが `/me/totp-secret` でシークレットを作成したときに入力されます。

{{< /tab >}}
{{< /tabs >}}

`rportd` にそのファイル（たとえば `/var/lib/rport/api-auth.json`）を指定し、ほかの認証オプションが設定されていないことを確認します。

```toml
[api]
  auth_file = "/var/lib/rport/api-auth.json"
```

ファイルは、起動時と再読み込み時（`kill -SIGUSR1 <pid>`）に読み込まれます。`rportd` の動作中に行った変更は、それまで反映されません。bcryptのハッシュは、Apacheのユーティリティに含まれる `htpasswd` で作成し、コロンの後ろの部分をコピーします。

```shell
htpasswd -nbB admin 'Super-Secret$Passw0rD'
admin:$2y$05$Wgzg0fwtiCNYfP69k2uYKuYbmmFtd5RPK7W7mkgemuGkfXB2kgcdW
```

### データベース {#database}

ユーザーをデータベースに保存するには（たとえばほかのソフトウェアと共有するため）、`rportd.conf` の `[database]` セクションで全体共通のデータベース接続を設定し（MySQL/MariaDBまたはSQLite。`rportd.example.conf` を参照）、`[api]` でテーブル名を指定します。

```toml
[api]
  #auth = ... と auth_file = ... は設定しないこと
  auth_user_table = "users"
  auth_group_table = "groups"
  auth_group_details_table = "group_details"
```

テーブルを作成します。パスワードはbcryptでハッシュ化します。`two_fa_send_to` と `totp_secret` は、2要素認証によるサインインに必要です。

{{< tabs "db-tables" >}}
{{< tab "MySQL/MariaDB" >}}

```toml
[database]
  db_type = "mysql"
  db_host = "localhost:3306"
  #db_host = "socket:/var/run/mysqld/mysqld.sock"
  db_user = "rport"
  db_password = "<password>"
  db_name = "rport"
```

```sql
CREATE TABLE `users` (
  `username` varchar(150) NOT NULL,
  `password` varchar(255) NOT NULL,
  `password_expired` bool NOT NULL default false,
  `two_fa_send_to` varchar(150),
  `token` varchar(128) default NULL,
  `totp_secret` longtext,
  UNIQUE KEY `username` (`username`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
CREATE TABLE `groups` (
  `username` varchar(150) NOT NULL,
  `group` varchar(150) NOT NULL,
  UNIQUE KEY `username_group` (`username`,`group`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
CREATE TABLE `group_details` (
  `name` varchar(150) NOT NULL,
  `permissions` longtext DEFAULT '{}',
  UNIQUE KEY `name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
```

{{< /tab >}}
{{< tab "SQLite" >}}

```toml
[database]
  db_type = "sqlite"
  db_name = "/var/lib/rport/database.sqlite3"
```

`rport` ユーザーが所有するファイルと、テーブルを作成します。

```shell
sudo -u rport sqlite3 /var/lib/rport/database.sqlite3
```

```sql
CREATE TABLE "users" (
  "username" TEXT(150) NOT NULL,
  "password" TEXT(255) NOT NULL,
  "password_expired" BOOLEAN NOT NULL CHECK (password_expired IN (0, 1)) DEFAULT 0,
  "token" TEXT(36) DEFAULT NULL,
  "two_fa_send_to" TEXT(150),
  "totp_secret" TEXT
);
CREATE UNIQUE INDEX "main"."username" ON "users" ("username" ASC);
CREATE TABLE "groups" (
  "username" TEXT(150) NOT NULL,
  "group" TEXT(150) NOT NULL
);
CREATE UNIQUE INDEX "main"."username_group" ON "groups" ("username" ASC, "group" ASC);
CREATE TABLE "group_details" (
  "name" TEXT(150) NOT NULL,
  "permissions" TEXT DEFAULT "{}"
);
CREATE UNIQUE INDEX "main"."group_details_name" ON "group_details" ("name" ASC);
```

{{< /tab >}}
{{< /tabs >}}

`rportd` を再起動し、最初の管理者を追加します。`htpasswd -nbB admin '<password>'` で強力なパスワードをハッシュ化し、挿入します。

```sql
INSERT INTO users (username, password) VALUES ('admin', '<bcrypt hash>');
INSERT INTO groups VALUES ('admin', 'Administrators');
```

メールまたはPushoverによる2要素認証を使う場合は、ユーザーの `two_fa_send_to` も設定してください。

### ユーザーを管理する {#manage-users}

ユーザーがデータベースにある場合、管理者はWebインターフェース（**設定 → ユーザー** と **ユーザーグループ**）かAPIでユーザーを管理します。

```shell
# 一覧
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/users | jq
# 追加
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/users \
  -H 'Content-Type: application/json' \
  --data-raw '{"username": "willy", "password": "<NEW_PASSWORD>", "groups": ["Administrators"]}'
# パスワードの変更
curl -s -u admin:$PASSWORD -X PUT https://procy.example.com/api/v1/users/willy \
  -H 'Content-Type: application/json' \
  --data-raw '{"password": "<NEW_PASSWORD>"}'
```

新しいパスワードは14文字以上（`password_min_length`）で、よく使われる単語やパターンに対する確認（`password_zxcvbn_minscore`）に合格する必要があります。

### コマンドラインでユーザーを管理する {#manage-users-from-the-command-line}

`rportd user` は、設定されているユーザーファイルまたはデータベース（使っているほう）で、ユーザーを直接追加、変更、削除します。ファイルのパーミッションが正しく保たれるよう、rootではなく、`rportd` を実行するユーザー（通常は `rport`）で実行してください。

```shell
sudo -u rport rportd user change -u <USERNAME> -p -c /etc/rport/rportd.conf
```

`rportd user help` で、コマンド（`add`、`change`、`delete`）とそのオプションを一覧表示できます。

## 2要素認証 {#two-factor-auth}

2要素認証によるサインインでは、ユーザーに **送信される** コード（メール、Pushover、独自のスクリプトまたはURL）か、**認証アプリ**（TOTP）が生成するコードで、サインインのたびに確認を行います。どちらか一方を使い、両方は使いません。2要素認証によるサインインには、ユーザーファイルかデータベースが必要です（`rportd.conf` の単一のユーザーでは使えません）。有効にすると、`/login` 以外のすべてのエンドポイントで、パスワードによるベーシック認証が使えなくなります。スクリプトでは[APIトークン](/docs/api-and-cli/api-authentication/)を使ってください。

### ユーザーに送信するコード {#codes-sent-to-the-user}

1. `[api]` で送信方法を選びます。

   ```toml
   [api]
     two_fa_token_delivery = 'smtp'   # または 'pushover'、URL、スクリプトのパス
     two_fa_token_ttl_seconds = 600
   ```

2. 送信方法を設定します。[SMTP](/docs/self-hosting/2fa-messaging/#smtp)、[Pushover](/docs/self-hosting/2fa-messaging/#pushover)、または[2要素認証のメッセージ](/docs/self-hosting/2fa-messaging/)の説明に従ってスクリプトかURLを設定します。
3. 各ユーザーに `two_fa_send_to`（メールアドレスまたはPushoverのユーザーキー）を設定します。スクリプトやURLの場合は、`two_fa_send_to_type` で変更時の確認方法を設定します。`'email'`、または `'regex'` と `two_fa_send_to_regex` の組み合わせです。
4. `rportd` を再起動します。

サインインは2段階になります。`/login` はコードを送信し、`/verify-2fa` にだけ使えるログイントークンを返します。

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/login | jq
```

```json
{
  "data": {
    "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
    "two_fa": {"send_to": "admin@example.com", "delivery_method": "email"}
  }
}
```

そのトークンとともにコードを送ると、完全なセッショントークンが得られます。

```shell
curl -s https://procy.example.com/api/v1/verify-2fa -X POST \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $LOGIN_TOKEN" \
  --data-raw '{"username": "admin", "token": "05Nfqm"}' | jq
```

コードは1回だけ、そのコードが送信された対象のログイントークンでのみ使えます。

### 認証アプリ（TOTP） {#authenticator-app-totp}

1. `[api]` で `totp_enabled = true` を設定します（`two_fa_token_delivery` は設定しないでください）。ユーザーファイルまたはデータベースに、ユーザーの `totp_secret` フィールドが必要です。
2. `rportd` を再起動します。

初回のサインインでは、`/login` は `"delivery_method": "totp_authenticator_app"` と `"totp_key_status": "pending"` を返します。Webインターフェースでは、ユーザーは **設定 → プロフィール** でアプリを設定します。そこにはスキャンするためのQRコードが表示されます。APIでは、ログイントークンを使ってシークレットを作成します。

```shell
curl -s -X POST -H "Authorization: Bearer $LOGIN_TOKEN" https://procy.example.com/api/v1/me/totp-secret
```

応答には、`secret` と `qr` コード（base64のPNG）が含まれます。それを認証アプリに追加し、上記と同様に、アプリの現在のコードを `/verify-2fa` に送ります。シークレットは一度しか作成できません。安全に保管してください。

`[api]` の設定:

* `totp_login_session_ttl`（既定は `600s`）: `/login` のあと、コードを受け付ける時間。
* `totp_account_name`: 認証アプリに表示されるアカウント名。サーバーごとに別の名前を付けてください。

ユーザーがシークレットを失った場合:

* ほかの管理者が削除できます: `DELETE /api/v1/users/{username}/totp-secret`
* ユーザー自身が、完全なセッショントークンを使って自分のシークレットを削除できます: `DELETE /api/v1/me/totp-secret`
* または、ユーザーファイルやデータベースで、そのユーザーの `totp_secret` を空にします。

その後、ユーザーは次回のサインイン時に新しいシークレットを作成します。

## 委任認証 {#delegated-authentication}

ユーザーの認証をリバースプロキシに任せることができます。たとえば、Keycloak、Apacheの認証モジュール、Caddyの認証ポータルなどです。プロキシが設定されたヘッダーを送ると、`rportd` はそのリクエストを認証済みとして扱い、ヘッダーからユーザー名を取得します。`rportd` がこれらのヘッダーを受け付けるのは `trusted_proxies` に列挙されたプロキシからだけで、`auth_header` があって `trusted_proxies` がない場合は起動を拒否します。そうでなければ、`rportd` に直接到達できる人なら誰でも、任意のユーザーとしてサインインできてしまうからです。委任認証はPostgresでは使えません。Postgresでは[OIDC](/docs/self-hosting/oidc/)を使ってください。

```toml
[api]
  ## このヘッダーがあれば、リクエストは認証済みとみなされる。
  auth_header = "Authentication-IsAuthenticated"
  ## ユーザー名を含むヘッダー（同じヘッダーでもよい）。
  user_header = "Authentication-User"
  ## ヘッダー認証はこれらのプロキシからのものだけ受け付ける。必須。
  trusted_proxies = ["127.0.0.1/32"]
  ## まだ存在しないユーザーを、このグループに作成する。
  create_missing_users = true
  default_user_group = "Users"
```

クライアントは引き続き `/api/v1/login` を呼び出してセッショントークンを取得し、それをすべてのリクエストとともに送ります。Webインターフェースにすぐにサインインさせるには、ユーザーを `https://<SERVER>/auth/?auto-login=1&remember-me=24h` に送ってください。

プロキシが独自の認証を要求するのは、`/api/v1/login` だけにする必要があります。すべてのパスでベーシック認証を要求すると、Webインターフェースが動作しなくなります。Webインターフェースのバックグラウンドのリクエストは、代わりにBearerトークンを使うからです。

Caddyの例です。`/api/v1/login` でパスワードを確認し、固定のユーザー名を渡します。

```text
https://procy.example.com {
  reverse_proxy * 127.0.0.1:3000 {
    header_up Authentication-IsAuthenticated 1
    header_up Authentication-User jopapa
  }
  basicauth /api/v1/login {
    jomama <hash from caddy hash-password>
  }
}
```

この例では、プロキシのパスワードで `jomama` としてサインインし、Procyはあなたを `jopapa` として扱います。実際には、プロキシはIDプロバイダーのセッションからユーザーを設定することになります。
