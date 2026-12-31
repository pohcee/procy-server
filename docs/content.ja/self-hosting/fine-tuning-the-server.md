---
title: "サーバーのチューニング（再接続・公開ポート・デバイス間トンネル）"
weight: 110
slug: fine-tuning-the-server
source_hash: 206e4e39099d0489a783f5d95ddea898e4f5030d3c42a496ef00332037e96784
---
{{< toc >}}

セルフホストのサーバーの設定です。再起動後に同時に再接続するクライアントの数（`max_concurrent_ssh_handshakes`）、組織が許可できる[公開ポート](#public-ports)の範囲、[デバイス間トンネル](#tunnels-between-devices)、そして[クラウドストレージ](#cloud-storage)を扱います。

## クライアントの再接続 {#reconnecting-clients}

多数のクライアントを持つサーバーを、再起動後にすべてのクライアントがすばやく再接続できるように調整します。設定は、`rportd.conf` の `[server]` セクションの `max_concurrent_ssh_handshakes` です。

### 何をするものか {#what-it-does}

停止していたサーバーが復帰すると、すべてのクライアントが一斉に再接続しようとします（いわゆる「サンダリングハード」）。各接続はSSHハンドシェイクから始まり、これにはCPU時間がかかります。同時に実行されるハンドシェイクが多すぎると、どれも遅くなり、タイムアウトして最初からやり直すことになります。

`max_concurrent_ssh_handshakes` は、同時に実行するハンドシェイクの数に上限を設けます。それ以外はキューで待機します。既定値はCPUコア数の半分（最低1）です。コア数の2倍を超える値を設定すると、`rportd` は警告をログに記録します。

```text
[server]
  ## 既定値はCPUコア数の半分。
  #max_concurrent_ssh_handshakes = 4
```

### よくある質問 {#questions}

#### 上限をなくせますか？ {#can-i-remove-the-limit}

いいえ。上限がないと、サーバーのリソースが最も必要なとき、つまり大量の再接続の最中に、まさにサーバーが過負荷になります。

#### 値を上げるとどうなりますか？ {#what-happens-if-i-raise-it}

同時に実行されるハンドシェイクが増えます。これが役に立つのは、クライアントがタイムアウトする前にそれらを完了できるだけのCPUがサーバーにある場合だけです。低速なコアが2つのマシンでは、100個のハンドシェイクがCPU時間を奪い合い、すべてタイムアウトして、どのクライアントも接続できません。256コアのマシンなら、100は控えめな値です。

#### 値を低くしすぎるとどうなりますか？ {#what-happens-if-i-set-it-too-low}

クライアントはキューに並んで長く待つことになり、長い待ち時間はクライアント側のタイムアウトにつながります。クライアントは間隔を徐々に延ばしながら（`max_retry_interval` まで）再試行するため、タイムアウトのたびに次の試行が遅れ、すべてのクライアントが戻るまでの時間が長くなります。

#### どのように調整すればよいですか？ {#how-should-i-tune-it}

* **既定値から始めてください。** 通常はCPUがボトルネックで、コア数の半分が最も安定した結果を出しています。
* 停止後のピークに合わせて **サーバーの規模を決めてください**（CPU、メモリー、ネットワーク）。
* CPU使用率、帯域幅、再起動後にすべてのクライアントが戻るまでの時間を **測定し**、少しずつ調整してください。

### その他の推奨事項 {#further-recommendations}

* **停止は計画的に行ってください。** 再起動は短時間で済ませ、混雑する時間帯を避けてください。
* 特に再起動の直後は、CPU、帯域幅、接続の成功率を **監視してください**。
* 本番環境で値を変更する前に、テスト環境で再接続の集中を **テストしてください**。
* **負荷を分散してください。** [Postgres上の複数のノード](/docs/self-hosting/postgres/#run-several-nodes)とノード間の呼び出しを使えば、任意の数のノードでクライアントを受け付けられ、この設定はノードごとに適用されます。

## 公開ポート {#public-ports}

各組織は、公開ポートを持つかどうかを選びます。**オフ**、**IPリストあり**、**全員に公開**
のいずれかです（[組織](/docs/hosted/organizations/#public-ports)を参照）。SQLiteを使う、組織が1つのサーバーでも、組織ページに同じ設定があります。`rportd.conf` では、組織が選べる最大の範囲と、新しい組織の初期値を設定します。

```toml
[public_ports]
  ## 組織が選べる最大の範囲: "open"（既定）、"list"、"off"。
  #max = "open"
  ## 新しい組織の初期値: "open"（既定）、"list"、"off"。maxを超えないこと。
  #new_organizations = "open"
```

* **`max`** は、組織が選べる範囲の上限です。組織には、自身の選択と `max` のうち低いほうが適用されます。組織自身の選択は保持されるため、`max` を再び上げればその選択に戻ります。それまでは、組織ページにサーバーが許可する範囲が狭いことが表示され、上位の選択肢は選べません。`max` を超える選択は
  `ERR_CODE_PUBLIC_PORTS_ABOVE_MAX` で拒否されます。
* **`new_organizations`** は、組織が作成されたときの初期値です。`rportd org add`、登録、運用者コンソールで作成された組織と、新しいSQLiteデータベースの `default` 組織に適用されます。現時点では `open` です。`rportd`
  は、知らない値が設定されている場合や、`new_organizations` が `max` を超えている場合は起動しません。
* **アップグレードしても何も変わりません。** この設定ができる前から存在していた組織はすべて、SQLiteでもPostgresでも、管理者が変更するまで「全員に公開」のままです。
* **`max` を下げると、許可されなくなったものは閉じられます。** 起動時、各サーバーはデバイスが戻ったあとで、組織の設定と `max` で許可されなくなったトンネルを、その開いている接続とともに閉じます。デバイス自身のトンネル（`remotes`）と、再接続時に復元されるトンネルは、開く時点で確認されます。

クラスターでは、すべてのノードで同じ `max` を設定してください。各ノードは、自分が保持しているデバイスのトンネルを確認します。組織の設定の変更は、数秒以内にすべてのノードに届きます。古いリリースを実行しているノードがある間は、設定を下げる操作は
`ERR_CODE_PUBLIC_PORTS_NODES_UPDATING`（「Try again when the update is finished.」）で拒否されます。上げる操作はできます。

たとえばPostgresが停止している間など、ノードが組織の設定を読めない場合は、その組織に新しい公開ポートを開かず（`ERR_CODE_PUBLIC_PORTS_UNKNOWN`）、開いているポートも閉じません。デバイスは引き続き接続します。

## デバイス間トンネル {#tunnels-between-devices}

{{< anchor "local-doors" >}}

[デバイス間トンネル](/docs/remote-access/tunnels-between-devices/)（ベータ版、バージョン0.33.0から）を使うと、あるネットワーク上のマシンから、別のデバイスの背後にある1つのサービスに接続できます。バージョン0.34.0からは有効になっています。それより前は
`enabled = true` が必要でした。`rportd.conf` では、これらをdoorと呼びます。無効にするには、次のように設定して `rportd` を再起動します。

```toml
[doors]
  enabled = false
```

ほかの設定は上限です。既定値は次のとおりです。

```toml
[doors]
  ## 1つのトンネルが同時に開ける接続の数
  #max_connections = 100
  ## 1つのトンネルが1秒あたり、およびバーストで受け付ける新しい接続の数
  #new_per_second = 20
  #burst = 100
  ## 1台の入口デバイスが持てるトンネルの数
  #max_per_client = 50
  ## 接続の確立にかけられる最長の時間
  #setup_timeout = '30s'
```

* どれも0より大きい必要があります。ファイルに `enabled = true` がある場合、そうでなければ `rportd` は起動しません。`enabled = true` がない場合は、デバイス間トンネルが無効になり、ログにその理由が記録されます。
* 上限はサーバー全体ではなく、トンネルごとに適用されます。
* 有効になっているだけでは何も開きません。管理者が各トンネルを作成する必要があります。
* デバイス間トンネルは、サーバーのポートを使いません。
* 無効にすると、サーバーはその接続を拒否し、`/doors` APIは `404` を返します。作成したトンネルは保持されます。

クラスターでは、すべてのノードで同じ設定を使ってください。

## 直接接続 {#direct-connections}

[直接接続](/docs/devices/direct-connections/)（バージョン0.52.0以降）には、`[direct]` にSTUNサーバーを指定します。このサーバー自体をSTUNサーバーにすることもできます。[ご自身のサーバーで](/docs/devices/direct-connections/#on-your-own-server)をご覧ください。

## クラウドストレージ {#cloud-storage}

[クラウドストレージ](/docs/remote-access/cloud-storage/)（ベータ版、バージョン0.44.0から）は既定でオンです。ファイルの内容はデバイスとGoogleの間で直接やり取りされます。サーバーは設定を保持し、各デバイスに短期間だけ有効なトークンを送り、デバイスが報告する内容を表示します。`[storage]`
はサーバーが自身のデータを保存する場所を指すため、`rportd.conf` ではこのセクションを `[cloud_storage]` と呼びます。オフにするには、次を設定して `rportd` を再起動します。

```toml
[cloud_storage]
  enabled = false
```

その他の設定と既定値は次のとおりです。

```toml
[cloud_storage]
  ## デバイスが新しいトークンを求めるまでに、1つのトークンを使える最長の時間。10分～1時間
  #token_lifetime = '1h'
  ## コピーやクラウドドライブを持つ各デバイスに、新しいトークンとともに設定を送り直す間隔。
  ## token_lifetimeより短くすること。
  #push_interval = '30m'
  ## 何の報告もないコピーやクラウドドライブについて、最後の状態を保持する期間
  #status_retention = '720h'
```

* **オフにした場合**、`/storage` と `/clients/{id}/storage` のAPIは `404` を返し、デバイスには何も送られず、Webサイトにはクラウドストレージが表示されなくなります。保存先、コピー、ドライブは保持されます。0.44のデバイスは、再起動したサーバーに接続すると、デバイス自身のGoogleアクセスを使うものも含め、すべてのコピーとクラウドドライブを停止します。何も削除されません。デバイスはコピーのインデックスとドライブのキャッシュを保持し、再びオンになると開始します。
* **外向きの通信。** サービスアカウントキーを使う保存先では、サーバーは `oauth2.googleapis.com` でサインインし、`sts.googleapis.com` で各トークンを制限します。**アクセスを確認** では `storage.googleapis.com`
  にも接続します。[共有ストレージ](/docs/remote-access/shared-storage/)の人々のトークンのために、`iamcredentials.googleapis.com` にも接続します。いずれもTCP 443で、環境変数 `HTTPS_PROXY` が設定されていればそれを使います。デバイス自身のアクセスを使う保存先では、どれも必要ありません。
* **保管庫。** キーは組織の[保管庫](/docs/automation/vault/)に保存されます。キーの追加や置き換え、トークンの作成には、保管庫のロックが解除されている必要があります。
* **Postgres。** `rportd migrate` は、クラウドストレージのテーブル（マイグレーション2600）を追加し、デバイスプロセスがデバイスの報告を保存するための2つの関数を、デバイスロールに付与します。付与されるまでは、デバイスプロセスは状態を保持せず、デバイスはAPIプロセスからしか設定を受け取りません。0.44と並んで動く0.43のノードには何も必要なく、0.43は0.44のデータベースで動作します（0.43に接続したデバイスは、クラウドストレージをオフにしたときと同様に、コピーとクラウドドライブを停止します）。[Postgres](/docs/self-hosting/postgres/#upgrades)を参照してください。
* **クラスター。** すべてのノードで同じ `[cloud_storage]` 設定を使ってください。トークンを作るのは、保管庫を持つAPIプロセスだけです。デバイスプロセスはそれを暗号化されたまま中継し、中身を読み取ることはできません。

デバイスには、バージョン0.44.0以降のクライアントが必要です。古いクライアントには何も新しく送られず、何も変わりません。

### Procyストレージ {#procy-storage}

[共有ストレージ](/docs/remote-access/shared-storage/)の保存場所は、組織自身のバケット（追加で必要なものはありません）か、**Procyストレージ** です。Procyストレージは、サーバーの運用者であるあなたが、自分のGoogle
Cloudアカウントを持たない組織のために運用するバケットです。各組織はその中にフォルダーを1つ持ち、容量の上限があります。ファイルは、デバイスや人々のコンピューターとGoogleの間で直接やり取りされます。その際に使う短期間のトークンは、サーバーが組織のフォルダー（人の場合は、さらにルールで与えられたフォルダー）に限定します。サーバー0.45.0以降です。`procy_bucket`
がない場合、Procyストレージは提供されません。

```toml
[cloud_storage]
  ## Procyストレージのバケット。既定値: ''（提供しない）
  #procy_bucket = 'example-procy-storage'
  ## 組織のフォルダーを置くフォルダー。各組織は <procy_prefix><組織ID>/ を持つ。既定値: 'orgs/'
  #procy_prefix = 'orgs/'
  ## 運用者がほかの値を設定しない場合の、組織の容量の上限（GB = 10^9バイト、GiB = 2^30）。既定値: '10GB'
  #procy_default_limit = '10GB'
  ## Googleがprocy_bucketの使用状況ログを書き込むバケット。各組織のダウンロードとリクエストを数えるため。
  ## 既定値: ''（保存されたバイト数だけを数える）
  #procy_usage_logs_bucket = 'example-procy-storage-logs'
  ## procy_bucketを管理できるアカウントのGoogle認証情報ファイル。既定値: ''（アプリケーションのデフォルト
  ## 認証情報。Google Cloudではマシンのサービスアカウント）
  #procy_credentials = ''
  ## 人々のトークンの作成元となるサービスアカウント。コンピューターからコピーされたトークンは15分後に使えなく
  ## なります。既定値: ''（人々のトークンはサーバー自身のトークンから作られ、最大1時間使えます）
  #procy_token_account = 'procy-storage-tokens@example-project.iam.gserviceaccount.com'
```

バケットは、[`gcloud`](https://cloud.google.com/sdk/docs/install) コマンドで一度だけ設定します。例では、プロジェクト `example-project` と上記のバケットを使います。

```shell
# バケット: 非公開。削除・上書きされたファイルを7日間保持（管理者がWebサイトから復元）
gcloud storage buckets create gs://example-procy-storage --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention --soft-delete-duration=7d

# 使用状況ログ: Googleが1時間ごとに書き込む。30日後に削除（サーバーは読んだ内容を40日間覚えている）
gcloud storage buckets create gs://example-procy-storage-logs --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention
gcloud storage buckets update gs://example-procy-storage-logs --clear-soft-delete \
  --lifecycle-file=logs-lifecycle.json   # {"rule": [{"action": {"type": "Delete"}, "condition": {"age": 30}}]}
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=group:cloud-storage-analytics@google.com --role=roles/storage.objectCreator
gcloud storage buckets update gs://example-procy-storage \
  --log-bucket=gs://example-procy-storage-logs --log-object-prefix=example-procy-storage

# サーバーのアカウント（ここではノードのサービスアカウント）がファイルを管理し、ログを読む
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectViewer
```

オブジェクトのバージョニングはオフにしてください。上書きされたものは、ソフト削除がすでに保持します。バケット内のファイルを削除するライフサイクルルールは追加しないでください。組織のフォルダーは、期限が来たときにサーバー自身が削除します。数日後に未完了のマルチパートアップロードを中止するルールは問題ありません。

人々のトークンは、`procy_token_account` の15分間のトークンから作られ、その人のフォルダーに限定されます。そのため、コンピューターからコピーされたトークンは15分後に使えなくなります。このアカウントにはバケットに対する `roles/storage.objectAdmin` が必要で、サーバーのアカウント（`procy_credentials` のアカウント）には、このアカウントに対するサービスアカウントトークン作成者ロールが必要です。サーバー自身のアカウントでもかまいません。その場合は、自分自身に対するロールが必要です。アカウントのプロジェクトで、IAM Service Account Credentials APIが有効になっている必要があります。

```shell
# 人々のトークンの作成元となるアカウント（procy_token_account）
gcloud iam service-accounts create procy-storage-tokens --project=example-project
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-storage-tokens@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud iam service-accounts add-iam-policy-binding procy-storage-tokens@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

`procy_token_account` がない場合、人々のトークンはサーバー自身のトークンから作られ、作成後最大1時間使えます。サーバーは起動時にそのことを示します。サーバーがこのアカウントのトークンを作れない場合、人々はProcyストレージにある共有ストレージを開けず、サーバーはその理由をログに記録します。

組織があなたのアカウントやGoogleのメッセージを目にすることはありません。Procyストレージの失敗（トークンの作成、削除されたファイルの一覧表示や復元）には、一般的な言葉で503 `shared_storage_unavailable` が返され、デバイスでのそれに関する問題も一般的な言葉で伝えられます。原因はサーバーのログにだけ記録されます。

* **使える組織。** [プラットフォーム運用者](/docs/self-hosting/multi-tenancy/#operator-enabled-features)のいるサーバーでは、運用者が組織ごとにProcyストレージを有効にし、上限を設定できます。組織はそれをリクエストできます。運用者のいないサーバーでは、すべての組織が選べます。
* **上限は厳密ではありません。** サーバーは各組織のフォルダーを1時間ごとに数えます。その間も、`procy` と、デバイスのコピーとクラウドドライブが書き込んだと報告した量は、すぐに上限に数えられます。そのため、組織が上限を超えてから数分以内に、遅くとも1時間以内には、書き込みのアクセスを渡すのをやめます。80%と100%に達したときに管理者にメールが送信されます。数えるのは現在あるファイルだけです。ソフト削除されたファイルはGoogleからあなたに請求されますが、上限には数えられません。デバイスが別の[デバイスプロセス](/docs/self-hosting/postgres/#node-roles)に接続する場合、デバイスがアップロードした量は1時間ごとの集計でのみ数えられます。
* **使用量。** 1時間ごとの集計と、使用状況ログから読んだダウンロードとリクエストは、[使用量の計測](/docs/self-hosting/payment-provider/)の指標
  `shared_storage_bytes`、`shared_storage_download_bytes`、`shared_storage_requests` になり、使用量のページとコストの見積もりに表示されます。`procy_usage_logs_bucket` がない場合は、保存されたバイト数だけが数えられます。
* **削除。** 組織のフォルダーは、組織が削除されたとき、Procyストレージを無効にしたとき、共有ストレージをそこから移動したとき、または運用者がその組織のProcyストレージを無効にしたときから、30日後に削除されます。それまでに再び選ぶと、削除は取り消されます。空のフォルダーも削除が予定されます。以前に渡されたトークンがまだそこに書き込めるためです。組織がProcyストレージを使っている間、つまりあなたのスイッチがその組織に対して有効で、その共有ストレージがProcyストレージで有効な間は、フォルダーが削除されることはありません。1時間ごとのジョブがこれに従います。ファイルがあり誰も使っていないフォルダーの削除を予定し、使われているフォルダーの削除を取り消します。そのため、組織がProcyストレージから離れる変更は、その時点で削除を予定できなくても成功し、1時間ごとのジョブが後から追いつきます。各手順は監査ログに記録されます。
* **ジョブ。** 集計、ログの読み取り、削除は、クラスターでは一度に1つのノードだけで実行されます。
* **外向きの通信。** サーバーは `sts.googleapis.com` と `iamcredentials.googleapis.com` でトークンを作り、`oauth2.googleapis.com`（Google Cloudではメタデータサーバー。VMにはアクセススコープ `cloud-platform`
  が必要ですが、制限はIAMで行われます）でサインインし、`storage.googleapis.com` で一覧表示、復元、削除を行います。いずれもTCP 443です。人々のコンピューターとデバイスは、自分で `storage.googleapis.com` に接続します。
* **料金。** Googleからは、保存されているもの（ソフト削除されたファイルも7日間）、リクエスト、インターネットへダウンロードされたデータについて請求されます。[Googleの料金](https://cloud.google.com/storage/pricing)を参照してください。
* **プライバシー。** あなたはProcyストレージのファイルを読むことができ、Procyはそれを暗号化しません。procy.shが[プライバシーポリシー](https://procy.sh/privacy)でそうしているように、組織にそのことを伝えてください。

### キーなしの保存先 {#locations-without-a-key}

組織は、自分のキーの代わりに **ProcyのGoogleアカウント**
で、保存先にアクセス権を与えられます（[バックアップ](/docs/devices/backups/#access-without-a-key)を参照してください）。このアカウントは、運用者であるあなたのサービスアカウントです。サーバー0.50.0以降で使えます。`customer_account` がない場合、この選択肢は表示されず、既存のそのような保存先にはトークンが作られません。

```toml
[cloud_storage]
  ## The service account of storage locations without a key. Default: '' (not offered)
  #customer_account = 'procy-customers@example-project.iam.gserviceaccount.com'
```

一度だけ設定します。

```shell
# The account that organizations give access to their buckets
gcloud iam service-accounts create procy-customers --project=example-project \
  --display-name="Procy for customers"

# The server's account (of procy_credentials, here the nodes' service account) makes its tokens
gcloud iam service-accounts add-iam-policy-binding procy-customers@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

* **アカウント自体にはロールを与えないでください。** 組織が自分のバケットに対するロールを与えます。Storage Object Adminと、バケットのラベルを読むためのStorage Legacy Bucket
  Readerです。あなたのバケットへのアクセス権は決して与えないでください。いずれにしても、サーバーは `procy_bucket`、`procy_usage_logs_bucket`、デスクトップ録画のバケットを拒否します。
* **ラベル。** そのような保存先を追加する前と、新しいトークンを作るたびに、サーバーはこのアカウントでバケットのラベル `procy-organization` を読み取ります。ラベルが組織のIDである場合にだけ、バケットを使います。そのため、アカウントはすべての組織で同じでも、組織が他の組織のバケットを指定することはできません。
* **トークン。** サーバーは `procy_credentials`（またはアプリケーションのデフォルト認証情報）でアカウントのトークンを作り、キーの場合と同じように、保存先のバケットとフォルダーに限定します。デバイスからは、このような保存先はキーを使う保存先と同じに見えます。クライアントには新しいものは何も必要ありません。
* **外向きの通信。** `iamcredentials.googleapis.com`、`sts.googleapis.com`、`storage.googleapis.com`、いずれもTCP 443です。
* **クラスター。** すべてのノードで同じ `customer_account` を設定してください。

[バックアップ](/docs/devices/backups/)は、バックアップが届かなくなったときに組織の管理者にメールも送ります。メールは[`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp)を通じて送られます。
