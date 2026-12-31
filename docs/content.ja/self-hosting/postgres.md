---
title: "Postgresとクラスター（プレビュー）：複数ノードでのセルフホスト"
weight: 60
slug: postgres
source_hash: 59d229e863dce55e00b25760e45a42fd429e7e61265d1507aed0927edc4401e6
---
{{< toc >}}

セルフホストのサーバーのデータをSQLiteではなくPostgresに保存し、1つの共有データベースで複数のサーバー（*ノード*）を動かします。[procy.sh](https://procy.sh)
もこの構成で動いています。[組織](/docs/self-hosting/multi-tenancy/)、セルフサービスの登録、[シングルサインオンのポリシー](/docs/self-hosting/oidc/)、[使用量と請求](/docs/self-hosting/payment-provider/)、クラスター構成にはこれが必要です。1つのチーム向けの単一のサーバーには、どれも必要ありません。`[storage]`
セクションがなければ、サーバーは引き続きSQLiteのファイルを使います。

{{< hint type=caution title="プレビュー" >}}
Postgresのストレージとクラスター構成は新しい機能です。アップグレードは、まずデータベースのコピーでテストしてください。
{{< /hint >}}

## 何が変わるか {#what-changes}

`[storage] backend = "postgres"` にすると、すべてのデータがPostgresに保存されます。ユーザー、APIトークン、セッション、クライアントの認証情報、クライアント、ジョブ、スケジュール、ライブラリ、保管庫、監査ログ、モニタリングのデータ、通知です。データディレクトリには、アップロード（デバイスプロセスではそのアウトボックスも）などの実行時のファイルが引き続き置かれます。

* **テナント。** すべての行はテナント（組織）に属します。1つの組織向けのサーバーは、すべてをテナント `default` に保存します。サーバー自身の確認に加えて、Postgresの行レベルセキュリティがテナントどうしを分離します。
* **ユーザーとクライアントの認証情報** はPostgresに保存されます。`[server]` の `auth`、`auth_file`、`auth_table` の設定、`[api]` の
  `auth`、`auth_file`、`auth_user_table`、`auth_group_table`、`auth_group_details_table` の設定、`[database]` セクションは拒否されます。プロキシヘッダーによるログイン（`auth_header`）と
  `[plus-oauth]` はサポートされません。ユーザーは、`rportd user`、`rportd org`、UI、またはAPIで管理します。
* **クライアントの認証情報はハッシュ化されます**（argon2id）。パスワードは作成時に一度だけ表示されます。
* **最小権限。** サーバーは、テーブルを所有せずスーパーユーザーでもない *アプリケーションロール* として接続します。そうでない場合は、行レベルセキュリティが適用されないため、起動を拒否します。マイグレーションは別の *スキーマオーナー* が実行します。
* **自動マイグレーションはありません。** アップグレードのたびに `rportd migrate` を実行してください。
* **共有シークレット。** APIを有効にする場合、`[api] jwt_secret` が必要です（すべてのノードが同じシークレットでトークンに署名・検証する必要があるため、`data_dir` に生成されることはありません）。`[server] key_seed` も設定してください。設定しないと、起動のたびにフィンガープリントが変わります。
* **保管庫。** パスフレーズの保管庫は拒否されます。`kms` または `local` の鍵を使ってください（[保管庫](#the-vault)をご覧ください）。

## データベースをセットアップする {#set-up-the-database}

サーバーはPostgres 17でテストされています。スキーマオーナー、アプリケーションロール、データベースを作成します。

```sql
CREATE ROLE rport_owner LOGIN PASSWORD '…';
CREATE ROLE rport_app LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
CREATE DATABASE rport OWNER rport_owner;
```

[デバイスプロセス](#node-roles)を動かす場合は、デバイス用のログインも作成します。このログインは、どのロールのメンバーにもしてはいけません。

```sql
CREATE ROLE rport_device LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
```

次にサーバーを設定します。

```toml
[storage]
  backend = "postgres"
  ## The application role. Or dsn_file = "/etc/rport/postgres-dsn", a file holding the URL.
  dsn = "postgres://rport_app:…@db.example.com:5432/rport?sslmode=require"
  ## "all" (default): API and client listener; "api": API only; "device": client listener only.
  role = "all"
  ## Connections this process opens at most (default 20). The sum over all processes has to stay below the
  ## database's max_connections, with a few to spare for migrations.
  max_open_conns = 20

[server]
  key_seed = "…"

[api]
  ## Required on Postgres; the same on every node (openssl rand -hex 32).
  jwt_secret = "…"

[vault]
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"

[cluster]
  ## This node's name among the nodes sharing the database. Default: the hostname.
  #node_id = "node-1"
```

`node_id` は、英字、数字、`.`、`_`、`-` からなる最大63文字で、英字または数字で始まります。ホスト名が有効なノードIDでない場合（または読み取れない場合）は設定してください。設定しないと、サーバーは起動を拒否します。

オーナーとしてスキーマを作成し、ロールに必要な権限を付与します。

```shell
rportd migrate -c /etc/rport/rportd.conf \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport?sslmode=require' \
  --grant-to rport_app --grant-device-to rport_device
```

デバイス用のログインがない場合は `--grant-device-to` を省略します。`rportd migrate` をもう一度実行すると、`nothing to migrate` と表示されます。

最初のユーザーを追加し、サーバーを起動します。

```shell
rportd user add -c /etc/rport/rportd.conf -u admin -g Administrators
rportd -c /etc/rport/rportd.conf
```

複数の組織を運用するには、代わりに `rportd org` で組織とその管理者を作成します。[組織](/docs/self-hosting/multi-tenancy/)をご覧ください。

## アップグレード {#upgrades}

新しいリリースをインストールした後、新しいバージョンを起動する前に、`--grant-to` と `--grant-device-to` を付けて同じ `rportd migrate` コマンドを実行します。新しいリリースでは、ロールに権限が必要なテーブルや関数が追加されます。ロールにその権限がないノードは、対処方法を示すメッセージとともに起動を拒否します（または機能が失敗します）。2回実行しても害はありません。

クラスターでは、APIプロセスより先にデバイスプロセスをアップグレードしてください。APIプロセスは、[ブラウザーのターミナル](/docs/remote-access/terminal/)や[リモートデスクトップ](/docs/remote-access/remote-desktop/)の接続など、古いデバイスプロセスが提供しないものを必要とする場合があります。

0.34以降、[デバイス間のトンネル](/docs/remote-access/tunnels-between-devices/)は設定なしで有効です。デバイスロールには、0.33でそれとともに追加された関数に対する権限が必要で、同じ `rportd migrate` コマンドで付与されます。権限がない場合、デバイスプロセスは起動しますが、デバイス間のトンネルを提供せず、ログに一度その旨を記録します。一部のノードがまだ古いリリースを実行しているか、この機能をオフにしている間、それらのノードに接続しているデバイスではこれらのトンネルは動作しません。それ以外はすべて動作します。

[アクセス申請](/docs/remote-access/access-requests/)には、すべてのノードが新しいリリースであることと、`device_access_policies(text)` と `device_access_gating(text, text, text[])`
に対するデバイスロールの権限が必要です。権限は同じ `rportd migrate` コマンドで付与されます。デバイスプロセスはこれらを通じて、どのデバイスに承認が必要かを読み取って公開ポートを拒否し、各デバイスが接続時に、承認が必要などのクライアントグループに一致するかを記録します。それまでは、サーバーはアクセス申請を有効にすることを拒否します。

### 0.52へのアップグレード {#upgrading-to-052}

0.52では、[直接接続](/docs/devices/direct-connections/)が追加されます。`rportd migrate` は、テーブル `direct_connections`、`direct_devices`、`direct_reports` を、`doors` と `tunnel_connections` に列 `path` を、そして `ingest_tunnel_connections` の新しいバージョンを追加します。デバイスロールには、2つの新しい関数 `device_entry_doors_path(text, text)` と `device_door_path(text, text)` の権限が必要です。いつもどおり `--grant-device-to` を付けてコマンドを実行してください。

デバイスプロセスを先にアップグレードしてください。すべてのノードが0.52を実行するまで、それより前のバージョンのノードは、デバイス間トンネルの接続をサーバー経由で送り、「直接のみ」のトンネルの接続は一切送りません。直接接続には、すべてのノードの[`[direct]` セクション](/docs/devices/direct-connections/#on-your-own-server)に `stun_servers` が必要です。

### 0.52から0.51に戻す {#going-back-from-052-to-051}

0.51のデバイスプロセスは、データベースロールが知らない関数を実行できる間は起動を拒否し、それらの関数名をメッセージに示します。最初のノードを戻す前に、関数のオーナーまたはスーパーユーザーとして、その権限を取り消してください。`procy_device` の代わりに、自分のデバイスロールの名前を入れてください。

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors_path(text, text), device_door_path(text, text) FROM procy_device;
```

その後、ノードを1つずつ古いバージョンにします。再び先に進むには、`--grant-device-to` を付けて `rportd migrate` を実行します。

戻した後、「可能な場合は直接」のトンネルはサーバーを経由します。「直接のみ」のトンネルと、Webページからのトンネルは停止します。設定は残り、0.52に戻ると再び動作します。

### 0.50へのアップグレード {#upgrading-to-050}

0.50では、[バックアップ](/docs/devices/backups/)、追加専用の保存先、キーなしの保存先が追加されます。`rportd migrate` は、`storage_locations` に列 `add_only` と `keyless` を、テーブル
`storage_backups`、`storage_backup_runs`、`storage_backup_sets`、`storage_backup_objects`、`storage_backup_alerts`、`storage_backup_reports` を、そして
`device_storage_report` の新しいバージョンを追加します。デバイスロールには新しいものはありません。

0.50と並んで動く0.49のノードは、新しいテーブルを一切読みません。追加専用の保存先を知らないため、そのノードが作るトークンでは、デバイスがファイルを変更、削除できてしまいます。また、キーなしの保存先にはトークンを作りません。**デバイスはファイルの追加のみ可能** をオンにする前、またはバックアップを追加する前に、すべてのノードをアップグレードしてください。

### 0.50から0.49に戻す {#going-back-from-050-to-049}

0.49は、0.50のデータベースでSQLなしに起動します。ノードを1つずつ古いバージョンに戻してください。バックアップは停止し、追加専用の保存先は、上記のとおり通常の保存先として動作します。これまでにコピーしたバックアップはバケットに残ります。

### 0.49へのアップグレード {#upgrading-to-049}

0.49では、[デバイスプロファイルのコピーとクラウドドライブ](/docs/devices/device-profiles/#cloud-storage)が追加されます。`rportd migrate` は、`device_profiles` に列 `storage` を、`storage_copies` と `storage_drives` に `profile_id`、`profile_item_id`、`profile_folder` を追加します。デバイスロールには新しいものはありません。

すべてのノードが0.49になるまでは、0.48のノードではプロファイルのコピーとクラウドドライブをデバイス側で変更または削除できてしまいます。その場合は、0.49のノードがプロファイルのとおりに設定し直します。

### 0.49から0.48に戻す {#going-back-from-049-to-048}

0.48は、0.49のデータベースでSQLなしに起動します。ノードを1つずつ古いバージョンに戻してください。プロファイルが作成したコピーとクラウドドライブは残って動作しますが、0.49に戻るまではプロファイルの変更に追従しません。

### 0.48へのアップグレード {#upgrading-to-048}

0.48では、[デバイスプロファイルのトンネル](/docs/devices/device-profiles/#tunnels)が追加されます。`rportd migrate` は、`device_profiles` に列 `tunnels` を、`doors` に `profile_id`、`profile_tunnel_id`、`profile_client_id` を追加します。デバイスロールには新しいものはありません。

0.47のノードが0.48のノードと並んでいても問題ありません。0.47のノードはほかのトンネルと同じようにこれらのトンネルを中継し、プロファイルを変更するときもプロファイルのトンネルには手を加えません。

### 0.48から0.47に戻す {#going-back-from-048-to-047}

0.47は、0.48のデータベースでSQLなしに起動します。ノードを1つずつ古いバージョンに戻してください。プロファイルが作成したトンネルは残って動作しますが、0.48に戻るまではプロファイルの変更に追従しません。

### 0.47へのアップグレード {#upgrading-to-047}

0.47では、[デバイスプロファイル](/docs/devices/device-profiles/)が追加されます。`rportd migrate` は、そのテーブル（`device_profiles`、`device_profile_groups`、`device_profile_clients`、`device_settings`、`device_settings_status`）を追加します。デバイスロールには新しいものはありません。これらのテーブルを使うのはAPIプロセスだけです。0.46のデバイスプロセスに接続しているデバイスは、0.47のデバイスプロセスに再接続するまで、サーバーから設定を受け取りません。

### 0.47から0.46に戻す {#going-back-from-047-to-046}

0.46は、0.47のデータベースでSQLなしに起動します。ノードを1つずつ古いバージョンに戻してください。0.46に接続したデバイスは、設定ファイルの内容で動作します。テーブルは、0.47に戻るときのために残ります。

### 0.45へのアップグレード {#upgrading-to-045}

0.45では、[共有ストレージ](/docs/remote-access/shared-storage/)、[Procyストレージ](/docs/self-hosting/fine-tuning-the-server/#procy-storage)、[運用者が有効にする機能](/docs/self-hosting/multi-tenancy/#operator-enabled-features)が追加されます。`rportd
migrate`
は、そのテーブル（`organization_features`、`feature_requests`、`shared_storage`、`shared_storage_rules`、`shared_storage_sessions`、`procy_storage_orgs`、`procy_storage_logs`）と、運用者コンソール用の関数
`rport_operator_feature_requests(text)` を追加し、この関数を、すでに運用者の読み取りを実行しているロールに付与します。デバイスロールには新しいものはありません。これらのテーブルを使うのはAPIプロセスだけです。

同じマイグレーションで、現在リモートデスクトップを録画しているすべての組織でデスクトップの録画が有効になるため、これまでどおり録画が続きます。ほかの組織では、運用者が有効にする必要があります。

0.45と並んで動く0.44のノードは、新しいテーブルを一切読みません。共有ストレージを提供せず、運用者なしで管理者がデスクトップの録画を有効にできてしまいます。共有ストレージを提供する前に、すべてのノードを更新してください。

### 0.45から0.44に戻す {#going-back-from-045-to-044}

0.44は、SQLなしで0.45のデータベース上で起動します。ノードを1つずつ古いバージョンにしてください。共有ストレージは停止します。人々のドライブは新しいアクセスを得られなくなり、共有ストレージへのコピーとクラウドドライブは停止します。デバイスが共有ストレージにコピーしていた場合、0.44にはバケットのない保存先
**Shared
storage**（ID `shared`）が表示されます。そのままにしておいてください。何も削除されません。Procyストレージでも同様で、その削除は0.45を待ちます。テーブルは、0.45に戻したときのために残ります。

### 0.44へのアップグレード {#upgrading-to-044}

0.44では[クラウドストレージ](/docs/remote-access/cloud-storage/)が追加されます。`rportd migrate`
は、そのテーブル（`storage_locations`、`storage_copies`、`storage_drives`、`storage_status`、`storage_pushes`）と、デバイスロール用の2つの関数 `device_storage_report(text, text, jsonb)` と
`device_storage_request_push(text, text, text)` を追加します。関数は、同じコマンドが `--grant-device-to` で付与します。付与されるまでは、デバイスプロセスは起動しますが、デバイスが報告する状態を保持せず、APIプロセスに設定を求めることもありません。その場合、デバイスが設定を受け取るのは、APIプロセスが送ったとき（変更時と30分ごと）だけです。サービスアカウントキーからトークンを作るのは、保管庫を持つAPIプロセスだけです。

0.44と並んで動く0.43のノードは害を与えません。新しいテーブルを一切読まないためです。0.43のデバイスプロセスに接続したデバイスは、0.44のデバイスプロセスに再接続するまで、コピーとクラウドドライブを停止します（何も削除されません）。

### 0.38へのアップグレード {#upgrading-to-038}

0.38では[リモートデスクトップを録画](/docs/remote-access/session-recording/#remote-desktops)できます。`rportd migrate` は、テーブル `desktop_recording_parts` と
`desktop_stores`（各ノードから見えるストア）と、録画のテーブルの列を追加します。新しい関数も、デバイスロールの新しい権限もありません。録画の画像はデータベースの外、`[recordings] desktop_store` で設定する[ストア](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept)に保存され、すべてのノードがこれを共有する必要があります。管理者がデスクトップの録画を有効にする前に、すべてのノードを更新してください。以前のリリースのノードが動いている間、またはノードが別のストアを見ている間は、サーバーは録画を有効にすることを拒否します。

0.38と並んで動く0.37のノードは、デスクトップの録画に害を与えません。それらを出力のない録画として一覧表示し、何も再生せず、ターミナルの上限にも数えず、保持期間に従ってその行を削除します（残ったファイルは0.38が1日後に削除します）。ただし、デスクトップを録画しなければならない場合でも、録画せずにデスクトップを開いてしまいます。そのため、すべてのノードがそろうまで設定は有効にできません。

0.38では、[録画されるリモートデスクトップ](/docs/remote-access/access-requests/#recorded-remote-desktop-only)の承認、または両方（録画されるセッション）の承認も追加されます。クライアントグループのポリシーの列 `recorded_kind`
と、`recorded_terminal_only` がオフにされたときにそれを消去するトリガーです。これらを選べるのは、すべてのノードが0.38を実行するようになってからです。0.37のノードは、それらについて何も通さず、録画されるデスクトップまたは両方のグループを、録画されるターミナルのみのグループとして読み取ります。そのようなグループを変更する場合、設定をオフにしない限り、種類はそのまま残ります。デバイスのグループで録画されるターミナルが許可されていない場合（録画されるデスクトップのみ、または合わせて何もない場合）、0.38は、0.37のノードが作成したものも含め、録画されるターミナルの承認を1分以内に終了し、その申請を取り消します。

### 0.44から0.43に戻す {#going-back-from-044-to-043}

デバイスロールが0.44のクラウドストレージの関数を実行できなくなれば、0.43は0.44のデータベースで起動します（0.43のデバイスプロセスは、知らない関数があると起動を拒否します）。

```sql
-- Going back from 0.44 to 0.43: run as the owner of the schema
REVOKE EXECUTE ON FUNCTION device_storage_report(text, text, jsonb),
  device_storage_request_push(text, text, text) FROM procy_device;
```

その後、アップグレードと同じように、ノードを1つずつ古いバージョンにします。0.43のノードに接続した0.44のデバイスは、デバイス自身のGoogleアクセスを使うものも含め、クラウドストレージへのすべてのコピーとクラウドドライブを停止します。何も削除されません。すでにコピーされたファイルはそのまま残り、デバイスはコピーのインデックスと、まだアップロードされていないファイルを含むドライブのキャッシュを保持します。ストレージのテーブルは、0.44に戻るときのために残ります（`rportd
migrate --grant-device-to procy_device` で関数が再び付与されます）。その後、デバイスは停止したところから再開します。

### 0.42から0.41に戻す {#going-back-from-042-to-041}

0.41は、SQLなしで0.42のデータベースで起動・動作します。アップグレードと同じように、ノードを1台ずつ古いバージョンにしてください。`[connect]` セクションで `resume` を設定している場合は、先に削除してください。0.41はこの設定を知らないため、あると起動しません。接続は再び中断時に終了するようになり、WebサイトやAPIで開いたトンネルは、デバイスプロセスが再起動すると失われます。

### 0.41から0.40に戻す {#going-back-from-041-to-040}

0.40は、SQLなしで0.41のデータベースで起動・動作します。アップグレードと同じように、ノードを1台ずつ古いバージョンにしてください。0.40を再び実行している間、すべてのメールは英語になり、組織の言語は表示も変更もできません。言語は0.41に戻ったときのために保持されます。

### 0.40から0.39に戻す {#going-back-from-040-to-039}

0.40はデバイスのタグとラベルをサーバー上で保持し、そのマイグレーションによってデータベースもそれらを保持するようになります。0.39は、SQLなしでそのデータベースで起動・動作します。アップグレードと同じように、ノードを1台ずつ古いバージョンにしてください。0.39を再び実行している間に異なる点：

* タグとラベルは、Procyが保持している状態のままです。デバイスはそれらを変更できず、WebサイトやAPIで編集しても「ok」と返されますが、何も変わりません。タグの変更は、0.40に戻った後に予定してください。
* 0.39は `label` ルールを知りません。それを含むクライアントグループはどのデバイスにも一致せず、0.39でそのようなグループを保存するとルールが削除されます。戻す前にそれらのグループを控えておき、0.40でルールを設定し直してください。
* 新しいエンドポイント（`/clients/{id}/access`、`/client-groups/preview`、グループへのデバイス1台の追加、ユーザーグループのメンバーとクライアントグループ）は404を返し、Webサイトはそれらを必要とするものを表示しません。

再び先に進む場合も、何も必要ありません。アップグレード中の1分間、ノードが混在している場合も同じように動作します。0.39のノードが応答したタグの変更は失われます。

### 0.38から0.37に戻す {#going-back-from-038-to-037}

1. 最初のノードを戻す前に、デスクトップの録画を有効にしているすべての組織で録画を **オフ** にするか、その管理者に伝えてください。0.37はデスクトップを録画せず、設定にかかわらず録画せずにデスクトップを開きます。
2. 0.38のノードをすべて停止し、0.37のノードを起動する前に、スキーマのオーナー（`rportd migrate` を実行するロール）として、すべての組織に対して一度に次を実行します。ノードを停止しているので、SQLと0.37の間に誰かが何かを申請したり承認したりすることはありません。0.37は、録画されるデスクトップや録画されるセッションの承認を知りません。SQLは実行中の承認を終了し、待機中の承認を取り消します。録画されるデスクトップ、または両方を許可していたクライアントグループは、0.37が知る最も狭い設定である、録画されるターミナルのみを許可するグループになります。デスクトップだけが許可されていた場所でターミナルを許可する承認が残らないよう、録画されるデスクトップのみのグループがある組織では、デバイスの承認と録画されるターミナルの承認のうち実行中のものも終了し、その待機中の申請を取り消します。利用者は改めて申請します。テーブルはオーナーにも行レベルセキュリティを適用するので、トランザクションは自身のステートメントについてそれを解除し、元に戻します。

   ```sql
   -- Going back from 0.38 to 0.37: run as the owner of the schema
   BEGIN;
   ALTER TABLE access_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies NO FORCE ROW LEVEL SECURITY;
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.37', end_reason = 'revoked'
    WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'approved' AND ended_at IS NULL
      AND ends_at > now();
   UPDATE access_requests SET state = 'cancelled', ended_at = now(), ended_by = 'going back to 0.37'
    WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'pending';
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.37', end_reason = 'revoked'
    WHERE kind IN ('device', 'recorded_terminal') AND state = 'approved' AND ended_at IS NULL AND ends_at > now()
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies
                         WHERE recorded_terminal_only AND recorded_kind = 'recorded_desktop');
   UPDATE access_requests SET state = 'cancelled', ended_at = now(), ended_by = 'going back to 0.37'
    WHERE kind IN ('device', 'recorded_terminal') AND state = 'pending'
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies
                         WHERE recorded_terminal_only AND recorded_kind = 'recorded_desktop');
   UPDATE access_request_policies SET recorded_kind = '' WHERE recorded_kind <> '';
   ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies FORCE ROW LEVEL SECURITY;
   COMMIT;
   ```

   再び先に進むまでは、クライアントグループで録画されるデスクトップを選び直さないでください。

3. 各ノードに0.37をインストールし、起動します。上記のSQLを実行する前に、0.38のデータベースで0.37のノードを決して起動しないでください。0.37は録画されるデスクトップのみのグループを録画されるターミナルのみのグループとして読み取り、そこでターミナルを通してしまいます。Postgresでほかに変更が必要なものはありません。0.37は新しい列とテーブルを無視し、管理者がターミナルの設定を変更してもデスクトップの設定はそのまま維持し、デスクトップの録画を出力のない録画として表示します。保持期間に達すると、その行を削除します。
4. 画像はストアに残ります。0.37はそれらを読み取りも削除もしません。削除するには、ストア（ディレクトリまたはバケット）の `desktop/` を削除します。再び先に進むときのために残しておく場合は、そのままにします。0.38に戻ると、行のないファイルは1日後に削除され、それ以外は従来どおり再生されます。

### 0.36へのアップグレード {#upgrading-to-036}

0.36では、[デバイス間のトンネルのフェイルオーバー](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices)、[録画されるターミナルのみの承認](/docs/remote-access/access-requests/#recorded-terminal-only)、[エージェントアクセス](/docs/automation/agent-access/)が追加されます。`rportd
migrate` は、それらのテーブル、アクセス申請の列 `kind`、クライアントグループの設定 `recorded_terminal_only` を追加します。デバイスプロセスには2つの新しい関数 `device_door_members` と `device_member_entry_doors`
が加わり、`--grant-device-to` で付与されます。これらは任意で、ない場合、デバイスプロセスは各トンネルを最初の入口デバイスと出口デバイスだけで提供し、ログに一度その旨を記録します。順序は次のとおりです。

1. 新しいリリースで `rportd migrate --grant-device-to ROLE` を実行します。
2. ブートストラップノードから順に、すべてのノードを更新します。その間に古いリリースのノードを再起動しないでください。関数が付与されると、古いリリースのデバイスプロセスは更新されるまで起動を拒否します。
3. その後で初めて、トンネルに2台目の入口デバイスや出口デバイスを設定したり、クライアントグループで録画されるターミナルを必須にしたり、エージェントアクセスを有効にしたりします。0.35のノードは、トンネルの最初の入口デバイスと出口デバイスしか提供せず、クライアントグループの設定を知らず（そこではデバイスの承認を通してしまいます）、エージェントアクセスもありません。

プラットフォーム運用者が組織のエージェント、そのトークン、エージェントに公開されたツールを変更すると、サービスアカウントのAPIトークンの場合と同じく、組織の管理者にメールで通知されます。

### 0.36から0.35に戻す {#going-back-from-036-to-035}

次の手順をこの順序で行ってください。

1. 最初のノードを戻す前に、スキーマのオーナー（`rportd migrate` を実行するロール）として、すべての組織に対して一度に次を実行します。0.35はすべてのデバイスでデバイスの承認を通してしまい、AIエージェントもないため、このSQLは、クライアントグループが録画されるターミナルのみを必須にしている組織で、実行中のデバイスの承認（録画されるターミナルとして数えられていた承認）を終了し、その設定をオフにし、エージェントの承認を終了し、その申請を取り消し、エージェントアクセスをオフにします。録画されるターミナルの承認は保持されますが、0.35では何も通しません。エージェント、そのトークンとツールは、再び先に進むときのために残ります。テーブルはオーナーにも行レベルセキュリティを適用するので、トランザクションは自身のステートメントについてそれを解除し、元に戻します。

   ```sql
   -- Going back from 0.36 to 0.35: run as the owner of the schema
   BEGIN;
   ALTER TABLE access_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_settings NO FORCE ROW LEVEL SECURITY;
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.35', end_reason = 'revoked'
    WHERE kind = 'device' AND state = 'approved' AND ended_at IS NULL AND ends_at > now()
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies WHERE recorded_terminal_only);
   UPDATE access_request_policies SET recorded_terminal_only = false WHERE recorded_terminal_only;
   UPDATE access_requests r SET ended_at = now(), ended_by = 'going back to 0.35', end_reason = 'revoked'
    WHERE r.state = 'approved' AND r.ended_at IS NULL AND r.ends_at > now()
      AND (r.requested_by LIKE 'agent:%/%'
           OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = r.tenant_id AND a.request_id = r.id));
   UPDATE access_requests r SET state = 'cancelled'
    WHERE r.state = 'pending'
      AND (r.requested_by LIKE 'agent:%/%'
           OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = r.tenant_id AND a.request_id = r.id));
   UPDATE agent_settings SET enabled = false, updated_at = now(), updated_by = 'going back to 0.35' WHERE enabled;
   ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_settings FORCE ROW LEVEL SECURITY;
   COMMIT;
   ```

   ノードが0.35を実行するまでは、エージェントアクセスやその設定を再びオンにしないでください。

2. 最初のノードを戻す前に、関数のオーナーまたはスーパーユーザーとして、フェイルオーバーとともに追加された関数に対するデバイスロールの権限を取り消します。0.35のデバイスプロセスは、ロールがそれらを実行できる間は起動を拒否します。`procy_device` の代わりに、自分のデバイスロールの名前を入れてください。

   ```sql
   REVOKE EXECUTE ON FUNCTION device_door_members(text, text[]), device_member_entry_doors(text, text) FROM procy_device;
   ```

   それ以降、まだ動いている0.36のデバイスプロセスは、デバイス間の各トンネルの最初の入口デバイスしか提供しないので、すぐに次の手順に進んでください。

3. 各ノードに、間を空けずに次々と0.35をインストールします。

トンネルは最初の入口デバイスと出口デバイスを維持します。それ以外は `door_members` に保持され、無視されます。各ノードで、0.36がインストールされたまま、データディレクトリのSQLiteファイルも元に戻してください（Postgresでは何も変更しません）。

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

ノードでAPIプロセスとデバイスプロセスを分けて動かしている場合は、デバイスプロセスの設定ファイルを使ってください。そのデータディレクトリにファイルがあります。

先に進むには、0.36を起動する前に、もう一度 `--grant-device-to` を付けて `rportd migrate` を実行し、オフにしたものを設定し直します。

SQLiteについては、[0.36から0.35に戻す](/docs/self-hosting/quick-start/#going-back-from-036-to-035)をご覧ください。

### 0.35から0.34に戻す {#going-back-from-035-to-034}

次の手順をこの順序で行ってください。

1. すべてのクライアントグループでアクセス申請をオフにします。Web UIで、または `DELETE /api/v1/access-requests/policies/{group_id}` で、すべてのアクセス申請ポリシーを削除します。0.34は承認を確認せず、ポリシーは再び先に進むときのために保持されません。
2. `[oidc]` に複数のプロバイダーが列挙されている場合は、[クラスターのロールバック](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster)で説明しているとおり、先に単一プロバイダーの設定に戻します。
3. 最初のノードを戻す前に、関数のオーナーまたはスーパーユーザーとして、アクセス申請とともに追加された関数に対するデバイスロールの権限を取り消します。`procy_device` の代わりに、自分のデバイスロールの名前を入れてください。

   ```sql
   REVOKE EXECUTE ON FUNCTION device_access_policies(text) FROM procy_device;
   REVOKE EXECUTE ON FUNCTION device_access_gating(text, text, text[]) FROM procy_device;
   ```

4. 各ノードに、間を空けずに次々と0.34をインストールします。

0.35.0のデバイスプロセスは、データディレクトリのSQLiteファイルを0.34が開ける状態のままにします。0.35.0-rc.1のデバイスプロセスは `api_sessions.db` をマイグレーションしているため、0.34は起動時に `failed to open …/api_sessions.db:
failed to migrate DB to the latest version: file does not exist` で停止します。そのようなノードでは、0.34を起動する前に、0.35がインストールされたまま次を実行します。

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
```

これはデータディレクトリのSQLiteファイルだけを変更し、Postgresは変更しません。デバイスプロセスはこのファイルにセッションを保持しないので、`api_sessions.db` とその `-wal` と `-shm` のファイルを削除してもかまいません。

再び先に進むには、0.35を起動する前に `--grant-device-to` を付けて `rportd migrate` を実行し、ノードを間を空けずに次々と更新します。それを実行した時点から、再起動した0.34のデバイスプロセスは、そのノードが0.35を実行するまで起動を拒否します。アクセス申請ポリシーを設定し直してください。

SQLiteについては、[0.35から0.34に戻す](/docs/self-hosting/quick-start/#going-back-from-035-to-034)をご覧ください。

### 0.34から0.33に戻す {#going-back-from-034-to-033}

0.33では、`rportd.conf` で指定しない限り、デバイス間のトンネルはオフです。使っている場合は、まずすべてのノードで `[doors]` に `enabled = true` を設定してください。クライアントを0.33に戻すデバイスの `rport.conf` についても同じです。作成したトンネルは、いずれにしても保持されます。

### 0.33以降から0.32に戻す {#going-back-from-033-or-later-to-032}

`rportd.conf` の `[doors]` に `enabled = true` がある場合は、まずすべてのノードで削除してください。Postgresでは、0.32はそれがあると起動しません。一度も設定していなければ、変更するものはありません。0.32では、デバイス間のトンネルはオフです。

0.32のデバイスプロセスは、データベースのロールが自分の知らない関数を実行できる間は、それらの関数を示すメッセージとともに起動を拒否します。最初のノードを戻す前に、関数のオーナーまたはスーパーユーザーとして、それらの権限を取り消してください。`procy_device` の代わりに、自分のデバイスロールの名前を入れてください。

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors(text, text), device_door(text, text), device_client_node(text, text)
  FROM procy_device;
```

0.36以降から戻す場合は、[0.35に戻す](#going-back-from-036-to-035)の権限も取り消してください。

先に進むには、0.33を起動する前に、もう一度 `--grant-device-to` を付けて `rportd migrate` を実行します。

### 0.32から0.31に戻す {#going-back-from-032-to-031}

0.31のデバイスプロセスは、データベースのロールが自分の知らない関数を実行できる間は、それらの関数を示すメッセージとともに起動を拒否します。最初のノードを戻す前に、関数のオーナーまたはスーパーユーザーとして、それらの権限を取り消してください。`procy_device` の代わりに、自分のデバイスロールの名前を入れてください。

```sql
REVOKE EXECUTE ON FUNCTION device_public_ports(text), ingest_port_openers(jsonb) FROM procy_device;
```

0.31は[公開ポート](/docs/self-hosting/fine-tuning-the-server/#public-ports)の設定を知りません。オフまたはIPリストありに設定された組織のポートが、再び全員に公開されることがあります。先に進むには、0.32を起動する前に、もう一度
`--grant-device-to` を付けて `rportd migrate` を実行します。

SQLiteでは、0.32が変更したデータベースで0.31は起動しません。アップグレード前に取ったバックアップからデータディレクトリを復元してください。

## 保管庫 {#the-vault}

```toml
[vault]
  ## "kms" or "local" (required on Postgres)
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"
  ## for "kms":
  #kms_key = "projects/<project>/locations/<location>/keyRings/<ring>/cryptoKeys/<key>"
```

各テナントは独自のランダムな保管庫の鍵を持ちます。この鍵はPostgresに保存され、ローカルファイルの32バイトの鍵（`local`：16進数またはbase64。`openssl rand -hex 32` で作成します）、またはGoogle Cloud KMSの鍵（`kms`。Googleのアプリケーションのデフォルト認証情報を使い、その鍵に対する暗号化と復号の権限が必要です）でラップされます。保管庫にパスフレーズは不要で、ロックすることもできません。

{{< hint type=important >}}
**ラップ用の鍵をバックアップしてください。** 鍵ファイルやKMSの鍵を失うと、すべてのテナントの保管庫が失われます。
{{< /hint >}}

## スタンドアロンのサーバーをPostgresに移行する {#move-a-standalone-server-to-postgres}

`rportd import` は、**停止した** スタンドアロンのサーバーのデータをテナントにコピーします。コピー元は読み取るだけで、動いているサーバーがまだ使っているデータディレクトリは拒否します。インポートは、Postgresのサーバーを起動する前に（またはそれらが停止している間に）行ってください。インポート中のログインや保管庫への書き込みは、インポートされたIDと衝突する可能性があります。

```shell
rportd import -c /etc/rport/rportd.conf \
  --from /var/lib/rport --from-config /etc/rport/rportd.conf.sqlite \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport' \
  --with-history --dry-run
```

* `-c` はPostgresのサーバーの設定、`--from` は古いデータディレクトリ、`--from-config` は古い設定ファイルです。ユーザーとクライアントの認証情報は、古い認証の設定（認証ファイル、`auth`、SQLiteの `[database]` テーブル）から読み取られます。
* `--tenant`（既定値は `default`）は、インポート先のテナントです。`--dsn`（スキーマオーナー）を指定すると、存在しない場合は作成されます。
* `--with-history` は、ジョブ、監査ログ、モニタリングのデータ、通知もコピーします。
* `--dry-run` は、すべてを読み取って確認し、件数を表示しますが、何も書き込みません。
* 保管庫の値は、古いパスフレーズで復号され、テナントの新しい鍵で暗号化されます。パスフレーズは `RPORT_VAULT_PASSPHRASE` で渡すか、`--vault-passphrase-stdin` を指定して標準入力の1行目で渡します。

インポートは1つのトランザクションで実行され、データの種類ごとに、読み取った行、追加した行、既存だった行、スキップした行の数を、理由とともに表示します。もう一度実行しても、新しく追加されるものはありません。クライアントID、認証情報、パスワード、APIトークン、ジョブIDは維持されるので、クライアントとユーザーは何も変更せずにそのまま使えます。テナントに同じ名前の別のユーザーがすでにいない限り、ユーザーは自分のSSH鍵も維持します。

組み込みのライブラリ項目（`client-update` や `os-updates` など）は、テナントごとに1つずつ存在します。インポートは、テナントがすでに持っている組み込みの項目をコピーしません。それを使うスケジュールとジョブの参照先をテナントの項目に変更し、対応付けたIDを一覧表示します。独自のライブラリ項目はIDを維持します。

## 複数のノードを動かす {#run-several-nodes}

複数のノードが1つのデータベースを共有し、ロードバランサーの背後で、同じユーザー、組織、デバイス、データを扱えます。ノードどうしでデータを複製することはありません。共有される状態はデータベースだけで、すべてのノードは同じバイナリです。

### ノード間で共有するもの {#what-the-nodes-share}

すべてのノードに次を与えます。

* 同じ `[api] jwt_secret`。あるノードが発行したトークンを、ほかのノードが受け付けられるようにします。
* 同じ `[server] key_seed`。どのノードに到達しても、デバイスに同じフィンガープリントが見えるようにします。
* 同じ保管庫のラップ用の鍵（同じ `kms_key`、または同じ鍵ファイル）。
* 同じ `[server] url`。ペアリングで渡される、デバイス用の公開アドレスです。
* 同じ `purge_disconnected_clients` と `keep_disconnected_clients`（デバイス数の上限はこれらを使って数えられます）。
* 同じタイムゾーン（`TZ`）。スケジュールは、ノードのタイムゾーンでのcronの時刻に実行されます。
* 同じデスクトップの録画のストア（サーバー0.38.0以降）。同じ `[recordings] desktop_bucket`、またはすべてのノードで共有する1つのディレクトリである `desktop_directory` です（[デスクトップの録画の保存場所](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept)をご覧ください）。
* **それぞれ独自の** `[cluster] node_id`。同じIDのノードが2台あると、両方が同じクライアントを自分のものと主張してしまいます。

### ノードのロール {#node-roles}

`[storage] role` で、プロセスが何を提供するかを設定します。

| ロール | 提供するもの | データベースのログイン |
| --- | --- | --- |
| `all`（既定値） | API、UI、クライアントのリスナー | アプリケーションロール |
| `api` | APIとUI。クライアントのリスナーなし | アプリケーションロール |
| `device` | クライアントのリスナーのみ（`[api] address` は空である必要があります） | デバイスロール |

**デバイスプロセス** は、権限の狭いデバイスロールで接続します。デバイスに必要な関数（認証情報の確認、クライアントの記録、トンネルのルール、取り込み用の関数）しか呼び出せず、ユーザー、トークン、セッション、保管庫を読むことは決してできません。デバイスが報告する内容はローカルのアウトボックス（データディレクトリの
`outbox.db`）に入れられ、まとめてデータベースに送られるので、データベースに一時的に到達できなくても何も失われません。デバイスプロセスには `jwt_secret` も `[vault]` も不要です。クライアントのリスナーを通じて侵入されても、たどり着くのはアカウントを読めないプロセスです。

小規模なクラスターでは、ノードごとに1つの `all` プロセスを動かせます。分離を最も強くするには、各ノードで同じバイナリの2つのプロセスを、異なるシステムユーザーと異なるデータベースのログインで動かします。`api` プロセスと `device` プロセスで、どちらも同じ `node_id` を使います。

### ピア呼び出し {#peer-calls}

ピア呼び出しがない場合、クライアントの接続を受け付けられるのは **1台** のノードだけです。そのノードを `role = "all"` で、ほかのすべてのノードを `role = "api"` で動かします。`all` ノードはデータベースでリースを保持します。2台目の `all`
ノードは、1台目が停止してから1分経つまで起動を拒否します（「node … accepts the client connections of this database」）。APIノードは、クライアントに対する作業（コマンド、スクリプト、トンネル）には「client is not
connected」と応答するので、そのような作業は `all` ノードに送ってください。

ピア呼び出しを使うと、任意の数のノードがクライアントを受け付け、すべてのAPIプロセスがすべてのクライアントに対して作業できます。APIプロセスは、クライアントの接続を保持しているノードをデータベースで調べ、作業を引き渡します（リアルタイムの出力を伴うコマンドとスクリプト、アップロード、トンネル、ポートの確認、アップデートの状況、タグとラベル）。ノードどうしは、相互TLSを使ったHTTPSで互いを呼び出します。

```toml
[cluster]
  node_id = "node-1"
  region = "us-central1"            # informational
  ## Where other nodes reach this process (processes with a client listener only).
  peer_address = "10.20.0.5:7443"
  #peer_listen = "0.0.0.0:7443"     # the address to bind, if not peer_address
  trust_domain = "rport"            # default
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/node.crt"
  key_file = "/etc/rport/peer/node.key"
```

証明書のファイルを設定すると、ピア呼び出しが有効になります。すべての証明書は1つのCAから発行され、ノードIDとプロセスのロールをURI `spiffe://<trust_domain>/role/<role>/node/<node_id>` として持ちます。呼び出しを行うプロセスはロール
`api`、呼び出しに応答するプロセスは `device`、`all` プロセスはその両方です。プロセスは `api` ロールの呼び出し元にしか応答しないので、デバイスプロセスがほかのノードにコマンドを実行させることはできません。呼び出し元は、応答する証明書が、データベースが示すノードの `device` であることを確認します。証明書のファイルは変更されると読み込み直されるので、有効期間の短い証明書を再起動なしでローテーションできます。

証明書の発行は、デプロイメント側で行います。開発とテスト用には、`rportd cluster ca` と `rportd cluster cert` でCAとノードの証明書を作成できます。同じく開発専用として、`peer_secret_file`（16文字以上の共有シークレット）と `insecure_dev =
true` で証明書の代わりにできます。この場合は平文のHTTPで、シークレットを持つ人は誰でも任意のロールになりすませます。ピア用のポートには、クラスター自身のノードからしか到達できないようにしてください。

### APIプロセスとデバイスプロセス {#an-api-process-and-a-device-process}

`node_id`、`key_seed`、CAを共有する、1台のノードの2つの部分です。APIプロセス：

```toml
[server]
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-api"

[api]
  address = "0.0.0.0:3000"
  base_url = "https://procy.example.com"
  jwt_secret = "…"
  doc_root = "/opt/procy/docroot"
  trusted_proxies = ["10.0.0.0/8"]

[storage]
  backend = "postgres"
  dsn_file = "/etc/rport/api-dsn"
  role = "api"

[vault]
  key_provider = "kms"
  kms_key = "projects/…/cryptoKeys/…"

[cluster]
  node_id = "node-1"
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/api.crt"
  key_file = "/etc/rport/peer/api.key"
```

デバイスプロセス：

```toml
[server]
  address = "0.0.0.0:8080"
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-device"
  ## this node's own public name: tunnels opened here are reached through it
  tunnel_host = "node-1.connect.example.com"
  used_ports = ['20000-30000']

[api]
  address = ""

[storage]
  backend = "postgres"
  dsn_file = "/etc/rport/device-dsn"
  role = "device"

[cluster]
  node_id = "node-1"
  peer_address = "10.20.0.5:7443"
  peer_listen = "0.0.0.0:7443"
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/device.crt"
  key_file = "/etc/rport/peer/device.key"
```

[メータリングや請求](/docs/self-hosting/payment-provider/)を有効にする場合は、両方のプロセスで `[metering]` と `[billing]` を設定してください。デバイスプロセスもトンネルのバイト数を数え、転送量の上限を適用します。

### ロードバランサー {#load-balancer}

2つのホスト名を使います。たとえば、UIとAPI用に `procy.example.com`、デバイス用に `connect.example.com` です。

* **UIとAPI** は、APIプロセス（または `all` プロセス）に送ります。データベースの近くに置いてください。APIリクエストは多数のクエリを連続して実行するので、1リージョン離れたAPIプロセスはずっと遅くなります。
* **デバイス** は、すべてのリージョンのデバイスプロセス（または `all` プロセス）に送ります。デバイスの接続は長時間維持されるWebSocketです。バックエンドのタイムアウトはクライアントのキープアライブより十分長く設定し、ノードを外すときは接続をゆっくりドレインしてください。デバイスは自動的に別のノードに再接続します。
* **TLS** はロードバランサーで終端します。そのアドレスをAPIプロセスの `trusted_proxies` に列挙してください。ロードバランサーの背後では、すべてのデバイスがそのアドレスから来ているように見えるので、デバイスプロセスの `[server]` で `max_failed_login =
  0` を設定してください。そうしないと、1台のデバイスのパスワードの誤りで全員が禁止されてしまいます（[サーバーの保護](/docs/self-hosting/securing-the-server/)をご覧ください）。
* **トンネル** はロードバランサーを経由しません。ポートトンネルには、それを保持しているノードの `tunnel_host` とそのポートで到達するので、各デバイスノードに独自の公開名を与え、ファイアウォールでその `used_ports` を開けてください。ポートはノードごとに割り当てられます。[サブドメインでのトンネル](/docs/remote-access/tunnels-on-subdomains/)は、まだノードごとには設定できません。

一部の状態は、それを作成したAPIプロセスにとどまります。複数のAPIプロセスがUIを提供する場合、次のものについて、ロードバランサーはユーザーのリクエストを同じプロセスに送る必要があります（セッションアフィニティ）。

* 2要素認証でのログイン：ログイン時に送られたコードを知っているのは、それを送ったプロセスだけです。
* ログインの試行と禁止：各プロセスは、失敗したログインをそれぞれ独自に数えます。
* デバイスのペアリングコード。
* UIでのジョブのリアルタイム出力（WebSocket）と進行中のアップロード。

### ノードの同期のしくみ {#how-the-nodes-stay-in-sync}

* **キャッシュ。** 各ノードは、クライアントとAPIセッションをキャッシュします。あるノードでの変更は、データベースの変更フィード（`NOTIFY` とポーリング）を通じて、約1秒以内にほかのノードに届きます。あるノードで取り消されたセッション（ログアウト、パスワードの変更、ユーザーの削除）は、ほかのノードでも拒否されます。変更されたクライアントやスケジュールを読めないノードは、読めるようになるまで数秒ごとに再試行します。
* **バックグラウンドの作業。** クリーンアップ、ライブラリの整理、メータリングの集計、請求のジョブは、一度に1台のノードで実行されます。ノードはデータベースでリースを取得して更新し続け、そのノードが停止すると、約1.5間隔以内に別のノードが引き継ぎます。
* **スケジュール。** すべてのノードがすべてのスケジュールを知っています。各実行は開始前にデータベースに記録されるので、何台のノードが開始しようとしても、実行は1回だけ開始されます。ピア呼び出しがない場合、実行を開始するのは `all` ノードだけです。
* **接続中のデバイス。** デバイスプロセスは各接続をデータベースに記録し、20秒ごとに更新します。2台目のノードに接続したデバイスは、古いセッションを置き換えます。ノードが何も告げずに停止した場合、そのデバイスは約1分以内に切断済みとして表示されます。
* **ノードの再起動。** そのデバイスは約5～16秒後に、場合によっては別のノードに再接続します。接続を失ってから約30秒未満のデバイスに対する作業（コマンド、スクリプト、トンネル、アップロード、ターミナル）は、最大で約20秒間デバイスを待ち、それ以上かかると「client is not connected」として失敗します。デバイスに届いた可能性のあるコマンドが2回送られることはありません。応答の前にノード間の接続が切れた場合、エラーはコマンドが実行されたかどうか不明であることを示します。
* **再起動後のトンネル。** デバイスのトンネルは、デバイスが再起動したノードまたは別のノードに再接続すると復元されます。ノードはトンネルをデータベースから読み取り、デバイスプロセスはアウトボックスからも読み取るので、再起動の直前に閉じられたトンネルは閉じたままです。それぞれ、今開いたものとして改めて確認されます（[デバイスが再接続したとき](/docs/remote-access/managing-tunnels/#when-the-device-reconnects)をご覧ください）。0.41以前のノードはこれを行いません。両方のバージョンが混在するクラスターでは、新しいノードでだけトンネルが復元されます。マイグレーションもデバイスロールの新しい権限も不要です。デバイスプロセスは停止する前にアウトボックスを送り、トンネルを閉じる要求には、データベースに記録されてから応答します。アウトボックスのファイルには、最初の起動時にクライアントの状態のインデックスが作成されます。0.41でも引き続きこのファイルを使えます。クラスターに両方のバージョンのノードがある間は、デバイスを組織間で移動しないでください。0.41が書き込んだトンネルは組織を記録していないため、新しいノードがデバイスの新しい組織でそれを再び開始してしまう可能性があります。

### クラスターの運用 {#operating-a-cluster}

* **長いトランザクションはすべてのノードを遅らせます。** データベースで開いたままのトランザクション（何かを変更したままアイドル状態の `psql` セッション、長いインポート）は、終了するまで変更フィードを遅らせます。ノードは警告をログに記録します。データベースで
  `idle_in_transaction_session_timeout` を設定し、ほかのアプリケーションの長いトランザクションも実行しているデータベースサーバーはできるだけ避けてください。
* **変更フィードは3日間保持されます。** それより長く停止していた（またはデータベースから切り離されていた）ノードは、キャッシュしている内容を読み込み直します。
* **ダンプを別のPostgresサーバーに復元した後は**、ノードを起動する前に `rportd migrate` を実行してください。トランザクションIDが古いサーバーのものである変更フィードをリセットします。それまでは、ノードは起動を拒否します。
* **データベースが停止しているとき**、接続中のデバイスはセッションとトンネルを維持し、デバイスプロセスは結果をアウトボックスにためます。新しいデバイスの接続は拒否されて再試行され、UIとAPIはエラーを返します。
* **どのノードが何を提供しているか。** 運用者コンソールの **Servers** ページには、クライアントのリスナーを持つノードが、ステータス、バージョン、オンラインのデバイス、通信量とともに一覧表示されます（[組織](/docs/self-hosting/multi-tenancy/)）。

## 組織、登録、請求 {#organizations-signup-and-billing}

これらにはPostgresが必要で、それぞれ専用のページがあります。

* [組織](/docs/self-hosting/multi-tenancy/)：プラットフォーム運用者、組織、複数の組織のメンバー、デバイス数の上限、セルフサービスの登録。
* [使用量、プラン、支払い](/docs/self-hosting/payment-provider/)：メータリング、請求プラン、転送量の上限、Stripe。
* [GoogleまたはMicrosoftでサインイン](/docs/self-hosting/oidc/)：プラットフォーム運用者に必要です。

## 開発 {#developing}

`go run ./server/storage/postgres/pgtest/devdb` は、Dockerなしで使い捨てのPostgresを起動し、そのための `[storage]` セクションを出力します。Postgresのテストは、`make test-postgres` で、または
`RPORT_TEST_POSTGRES_URL` にスーパーユーザーのURLを設定して実行します。設定しない場合、テストはスキップされます。
