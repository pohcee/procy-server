---
title: "OpenRPortからのアップグレード"
weight: 120
slug: upgrading-from-openrport
source_hash: 36fd4a27c2e96580b0b51044ff23bc0feef5dca92aade34ad457d11f93e5d4b6
---

{{< toc >}}

[OpenRPort](https://github.com/openrport/openrport)のサーバーは、そのままの場所でProcyにアップグレードできます。バイナリ、設定ファイル、データディレクトリの名前は変わらず（`rportd`、`rport`、`/etc/rport/rportd.conf`）、Procyは初回の起動時にSQLiteデータベースを移行します。

## 互換性が保たれるもの {#what-stays-compatible}

* **クライアント。** OpenRPortのクライアント（0.9.14で動作確認済み）は、変更なしでProcyサーバーに接続でき、トンネル、コマンド、スクリプト、ファイルのアップロードも引き続き動作します。クライアントをサーバーと同時にアップグレードする必要はありません。ProcyのクライアントもOpenRPortのサーバーに接続できます。
* **データ。** クライアント、クライアントの認証情報、ユーザーとグループ、保存済みのトンネル、スケジュール、クライアントグループ、ジョブの履歴、保存したコマンドとスクリプト、保管庫は、すべて引き継がれます。APIトークンとログインセッションも有効なままです。
* **設定。** OpenRPortのすべての設定は引き続き受け付けられます。一部の値は拒否されるようになったか、追加の設定が必要です。[設定の変更点](#config-changes)を参照してください。

## サーバーをアップグレードする {#upgrade-the-server}

1. サーバーを停止します: `sudo systemctl stop rportd`。
2. **データディレクトリをバックアップします**（`rportd.conf` の `data_dir`、通常は `/var/lib/rport`）。Procyはデータベースを移行し、その後はOpenRPortで開けなくなるため、バックアップが唯一の戻る手段です。
3. [最新のリリース](https://github.com/pohcee/procy-server/releases/latest)から `rportd_<version>_linux_x86_64.tar.gz` をダウンロードし、`rportd` のバイナリ（通常は `/usr/local/bin/rportd`）を置き換えます。
4. サーバーを起動します: `sudo systemctl start rportd`。クライアントは自動で再接続し、そのトンネルも復元されます。
5. 起動しない場合は、ログ（`journalctl -u rportd`）を確認してください。設定のエラーには、それぞれ対象の設定名が示されます。[設定の変更点](#config-changes)を参照してください。

OpenRPortのWeb UIは、Procyでの動作確認はされていません。代わりに[ProcyのWeb UI](/docs/self-hosting/web-ui/)をインストールしてください。

## 設定の変更点 {#config-changes}

### 例の値は拒否される {#example-values-are-refused}

Procyは、設定例にあるプレースホルダーの値では起動しません。

| 設定 | 拒否される値 |
| ------- | ------------- |
| `[server] key_seed` | `<YOUR_SEED>` |
| `[server] auth` | `clientAuth1:1234` |
| `[api] auth` | `admin:foobaz` |
| `[api] jwt_secret` | `<YOUR_SECRET>`、ドキュメントの例の値、または16文字より短いもの |

サーバーがまだこれらのいずれかを使っている場合は新しい値が必要で、そのうち2つの変更はクライアントに影響します。

* **新しい `key_seed` にすると、サーバーのフィンガープリントが変わります。** すべてのクライアントの `rport.conf` の `fingerprint` を更新してください。更新しないと、クライアントは `ssh: handshake failed: invalid fingerprint` で接続を拒否します。
* `[server] auth` の **新しいクライアント認証情報** を使う場合は、すべてのクライアントの `rport.conf` の `auth` を更新する必要があります。

`jwt_secret` については、その行を削除することもできます。その場合、Procyはシークレットを生成してデータディレクトリに保存します。これにより、全員が一度サインアウトされます。

### ヘッダー認証には信頼するプロキシが必要 {#header-authentication-needs-trusted-proxies}

`[api] auth_header` を使ってリバースプロキシ経由でユーザーをサインインさせている場合は、`[api] trusted_proxies` にプロキシのアドレスを列挙してください。たとえば `trusted_proxies = ["127.0.0.1"]` です。これがないとProcyは起動しません。さらに:

* 未知のユーザーは、`create_missing_users = true` を設定しない限り、初回のサインイン時に作成されません。OpenRPortでは、ヘッダー認証が有効なら常に作成されていました。
* そのようにして作成されたユーザーは、`default_user_group` を設定しない限り、どのグループにも属しません。OpenRPortでは、Administratorsグループに入れられていました。

### リバースプロキシの背後でのクライアントのIPアドレス {#client-ip-addresses-behind-a-reverse-proxy}

Procyが `X-Forwarded-For` を読むのは、`[api] trusted_proxies` にあるアドレスからの場合だけです。APIがリバースプロキシの背後にあり、この設定が空の場合、サーバーは起動しますが、監査ログ、セッション、ログインの禁止には、ユーザーのアドレスではなくプロキシのアドレスが記録されます。プロキシを `trusted_proxies` に追加してください。

## 権限の変更点 {#permission-changes}

### `auth` や `auth_file` のユーザーは管理者専用に {#users-from-auth-or-auth_file-are-now-admin-only}

OpenRPortでは、ユーザーが `[api] auth` や `auth_file`（グループの権限を保存できないもの）から来ている場合、Administratorsグループ以外のユーザーでもコマンドの実行、トンネルの作成、保管庫の読み取りができました。Procyはこれを拒否します。コマンド、スクリプト、トンネル、保管庫、スケジュールを使えるのはAdministratorsだけになり、サーバーは起動時に警告をログに記録します。

管理者以外のユーザーがいる場合は、`auth_group_details_table` を使う[ユーザーデータベース](/docs/self-hosting/user-authentication/)に移してください。そこでは、グループに必要な権限を与えられます。もう1つの方法は、そのユーザーをAdministratorsに追加することです。

### コマンドとスクリプトは1つの権限を共有する {#commands-and-scripts-share-one-permission}

独立した `scripts` 権限はなくなりました。コマンドを実行できるグループは、スクリプトも実行できます。クライアントは引き続き自身の設定を強制するため、リモートスクリプトを無効にしたクライアントは、引き続きスクリプトを拒否します。

## その他の違い {#other-differences}

* **ペアリングは内蔵されています。** 「クライアントをインストール」のワンライナーは、もうpairing.openrport.ioを使いません。`[pairing]` セクションで、Procy独自の[ペアリング](/docs/devices/client-pairing/)を有効にしてください。
* **組み込みのライブラリ項目。** Procyは初回の起動時に、クライアントの更新やOSの更新など、いくつかの項目をコマンドとスクリプトのライブラリに追加します。
* **Postgres。** 既定は引き続きSQLiteです。あとでPostgresに移行するには、[Postgresとクラスター](/docs/self-hosting/postgres/)を参照してください。
