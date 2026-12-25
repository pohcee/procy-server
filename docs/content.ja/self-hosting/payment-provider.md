---
title: "使用量の計測、プランと支払い（Stripe連携・プレビュー）"
weight: 100
slug: payment-provider
source_hash: 12dcccded15187600560aabf44481f37340b92e4dd4011473e200cc4d09e41ce
---
{{< toc >}}

[組織](/docs/self-hosting/multi-tenancy/)を持つセルフホストのサーバーで、各組織の使用量を計測し、上限のあるプランに組織を割り当て、Stripeで支払いを受け取ります。これは[procy.sh](https://procy.sh)が請求に使っている仕組みです（そのプランについては[請求と使用量](/docs/hosted/billing-and-usage/)を参照してください）。ご自身のチーム向けのサーバーには必要ありません。

{{< hint type=caution title="プレビュー" >}}
[Postgres](/docs/self-hosting/postgres/)でのみ使えます。各部分は既定では無効で、前の部分の上に成り立っています。`[metering]` は使用量を数え、`[billing]`（`[metering]` が必要）はプラン、上限、月ごとの期間を加え、`[billing]
provider = "stripe"` は支払いを加えます。これらのないサーバーでは、請求用のルート、ジョブ、テーブルは使われません。
{{< /hint >}}

これらのいずれかを有効にしたあと、もう一度 `rportd migrate --grant-to <application role> --grant-device-to <device role>` を実行してください。使用量と請求の書き込みに使う関数に対して、ロールに権限が必要です。ロールに権限がないプロセスは起動を拒否します。

[クラスター](/docs/self-hosting/postgres/#run-several-nodes)では、デバイスプロセスを含むすべてのプロセスで `[metering]` と `[billing]` を設定してください。デバイスプロセスは、トンネルのバイト数を数え、転送量の上限を適用します。バックグラウンドのジョブは、一度に1つのノードで実行されます。

## 使用量の計測 {#usage-metering}

```toml
[metering]
  enabled = true
  flush_interval = "60s"          # 各プロセスがカウントを書き込む間隔（5秒～30分）
  # hourly_retention = "2160h"    # 1時間ごとの使用量とデバイスごとの1日の転送量。既定は90日（10日以上）
  # daily_retention = "18600h"    # 1日ごとの使用量とデバイス日数。既定は25か月（hourly_retention以上）
```

各プロセスは、組織ごと、UTCの1時間ごとに数えます。

| 指標 | 内容 |
| --- | --- |
| `tunnel_bytes_to_user`、`tunnel_bytes_to_device` | 双方向のトンネルの通信量（ポート、HTTPプロキシ、RDP/VNC、UDP） |
| `upload_bytes_to_devices` | 各デバイスがアップロードから読み取ったバイト数（100台に送れば100回数える） |
| `api_bytes_out` | 組織のリクエストに対するAPIの応答（WebSocketを含む。静的ファイルは含まない） |
| `jobs_command`、`jobs_script`、`jobs_library` | デバイスが開始したジョブ（複数のデバイス向けのジョブは、デバイスごとに1回数える） |
| `device_seconds`、`devices_peak` | 接続しているデバイス。15秒ごとに取得し、1時間あたりのデバイス秒数と同時接続数の最大値を記録 |
| デバイス日数 | UTCの各日にセッションのあったデバイス。何台のノードが見ていても、デバイスごとに1回 |
| `monitoring_rows` | 保存された測定値。1日1回数える |
| `stream_bytes_to_user` | `tunnel_bytes_to_user` のうち、サーバーで終端して `api_bytes_out` として送られた部分（後述） |
| `desktop_seconds` | Webサイトで開かれたリモートデスクトップ（録画の有無を問わない） |
| `recording_terminal_seconds`、`recording_desktop_seconds` | 録画された時間 |
| `agent_calls` | 実行されたAIエージェントのツール呼び出し |
| `recording_terminal_bytes`、`recording_desktop_bytes` | 保存された録画。1時間ごとの保守処理で取得し、その日の最大値を記録 |
| `shared_storage_bytes` | [Procyストレージ](/docs/self-hosting/fine-tuning-the-server/#procy-storage)に保存されたバイト数。1時間ごとに測定し、その日の最大値を記録 |
| `shared_storage_download_bytes`、`shared_storage_requests` | Procyストレージからダウンロードされたバイト数とリクエスト数。バケットの使用状況ログから取得 |

各プロセスは、`flush_interval` ごとに一意のキーとともにカウントを書き込むため、再試行で二重に数えられることはありません。デバイスプロセスは、送信待ちのキュー（outbox）を通じてカウントを送ります。

管理者は、組織の使用量を **使用量** ページで確認できます（`GET /api/v1/usage?from&to&granularity=hour|day|month`）。運用者は、コンソールですべての組織の使用量を確認できます（`GET /api/v1/operator/usage` と `/operator/organizations/{id}/usage`）。計測が有効な場合、APIの各トンネルにはそれまでのバイト数も表示されます。

精度について:

* バイト数はペイロードのバイト数です。TLS、WebSocket、SSHのフレーミング（約5～10%）は数えません。
* 停止したプロセスが失うのは、最大で1回分のフラッシュ間隔のカウントと、送信待ちのキューから送られなかった分です。損失は少なく数える方向にしか働きません。
* `devices_peak` は、クラスター全体ではなく1つのノードでの最大値です。デバイス日数と `device_seconds` は、ノードをまたいで正しく合算されます。
* 保存されたバイト数は、バイト月で報告されます。各日の最大値をその月の日数で割り、合計したものです。1か月間ずっと保存された1 GiBは、その月の最大値にかかわらず1 GiB月です。保守処理が実行されなかった日は、何も保存されていないものとして数えます。
* クラスター内の0.37のノードは、新しい指標を一切数えません。そのノードを通るストリームは、すべてのノードが更新されるまで、送信量の見積もりで二重に数えられます。

### 運用者向けのコスト見積もり {#cost-estimates-for-operators}

運用者向けの使用量のページでは、価格設定の基礎として、各組織にかかるコストを見積もります。これはプラットフォーム運用者のためだけの見積もりです。これを使って何かが請求されることはなく、組織が料率やコストを見ることもありません。

```toml
[metering]
  enabled = true
  egress_cost_per_gib = 0.12              # サーバーが外部に送る1 GiBあたりのUSD
  database_cost_per_gib_month = 0.17      # データベース内の1 GiB月あたりのUSD: ターミナルの録画
  object_cost_per_gib_month = 0.02        # データベース外の1 GiB月あたりのUSD: デスクトップの録画、Procyストレージ
  [metering.fixed_monthly_costs]          # どの組織単独でも生じない月額（USD）。別に表示する
    servers = 26.00
    database = 30.00
    load_balancer = 18.00
```

料率には既定値がありません。価格はプロバイダーやリージョンによって異なり、推測した料率では誤ったコストが表示されてしまうからです。料率を設定していない部分にはコストが表示されず、料率を設定するまでは合計も表示されません。ページ上でほかの料率を試すこともできます。`egress_cost_per_gib`
が設定されていなければ、`[billing] egress_cost_per_gib` が使われます。プロバイダーの現在の定価を、USDで0～1000の範囲で使ってください。固定費の名前には、小文字、数字、スペース、`.`、`_`、`-` を使え、最大20個までです。

各部分が数えるもの:

* **送信量（egress）** は、サーバーが外部に送るすべてのものを1回ずつ数えます。双方向のトンネルのバイト数、デバイスが読み取ったアップロード、APIのバイト数（Webサイト、API、`procy connect`）で、`stream_bytes_to_user`
  は除きます。Webサイトのターミナル、デスクトップ、ドライブ、`procy connect`、エージェントのHTTPツールのバイト数はデバイスから届き、サーバーがAPIのバイト数として送り出すため、両方を足すと二重に数えることになるからです。ノード間の通信と無料枠は考慮されません。
* **データベース** は、保存されたターミナルの録画をGiB月で数えます。
* **オブジェクトストレージ** は、保存されたデスクトップの録画とProcyストレージのファイルをGiB月で数えます。Procyストレージのダウンロードとリクエストは計測されますが、ここでは料率がありません。

固定費は別に一覧表示され、組織に配分されることはありません。ページでは数値をCSVでエクスポートできます。

0.37に戻す場合、計測について必要な作業はありません。データベース関数は0.37が知るすべての指標について以前と同じように応答し、0.37は新しい指標とコストの設定を無視します。

## プランと上限 {#plans-and-limits}

```toml
[billing]
  enabled = true
  provider = "none"                      # 支払いなしのプラン、上限、期間
  plans_file = "/etc/rport/plans.toml"   # 非公開: 名前、価格、許容量、料率
  overage_review_above = 100.00          # これを超える超過分（USD）のある締めた月は運用者の確認まで保留
  # implausible_growth_factor = 20       # 月の平均の1時間のこの倍数を超える1時間では上限を適用しない
  # egress_cost_per_gib = 0.13           # [metering] egress_cost_per_gibの代わりに使う値
```

請求を有効にすると、請求の記録を持たないすべての組織に、無料プランで記録が作成されますが、プランは選択されていない状態になります。計測と表示は行われますが、転送量の上限はなく、デバイス数の上限もそのままです。運用者がプランを設定すると、そのプランの上限が適用され、デバイス数の上限もプランに従います。その後に手動で設定したデバイス数の上限（`rportd
org set-limit`）は、プランが変わるまで保持されます。登録で作成された新しい組織は、トライアルから始まります。

### プランファイル {#the-plans-file}

数値はプレースホルダーです。サイズは `B`、`KiB` … `TiB`（または `KB` … `TB`）、速度はビット毎秒（`kbit`、`Mbit`、`Gbit`）、価格はUSDです。未知のキーは拒否されます。

```toml
free_plan = "free"            # 記録のない組織はこのプラン。価格なし、overage = "cap"

[trial]                       # 新しい組織のトライアル。支払い方法が登録されるまでこの上限
  plan = "team"
  days = 14
  max_clients = 25
  transfer = "25GiB"

[[plan]]
  id = "free"
  name = "Free"
  max_clients = 10            # デバイス数の上限はプランに従う
  transfer_base = "10GiB"
  overage = "cap"             # hard_capパーセント（既定は100）でハードキャップを適用
  tunnel_rate_limit = "2Mbit" # トンネルの各接続、各方向
  throttle_rate = "256kbit"   # ハードキャップを超えたあと

[[plan]]
  id = "team"
  name = "Team"
  base_price = 49.00          # 月額。included_devicesを含む
  included_devices = 50
  price_per_device = 0.80     # それを超える課金対象デバイス1台ごと
  transfer_base = "250GiB"    # 許容量 = 基本 + デバイスごと × 課金対象デバイス
  transfer_per_device = "5GiB"
  overage = "bill"            # 許容量を超えた分はoverage_price_per_gib。支出上限がなければハードキャップなし
  overage_price_per_gib = 0.20
  soft_cap = 80               # パーセント: 管理者に通知
  provider_prices = { base = "price_…", devices = "price_…", overage = "price_…" }   # Stripeのみ
```

ホームページ用の公開プランカタログは `GET /api/v1/plans` です（プロバイダーのIDは含みません）。

### 請求のステータス {#billing-status}

| ステータス | 課金 | 備考 |
| --- | --- | --- |
| `paying` | あり | 既定値。無料プランでは課金額はゼロ |
| `trial` | `trial_ends_at` まではなし | その後、支払い方法があれば同じプランで `paying`、なければ無料プラン |
| `exempt` | なし | 理由が必要。`exempt_limits = "plan"` でプランの上限を維持、`"none"` で上限を解除 |
| `comped` | `comped_until`（最後の無料日）まではなし | その後は終了するトライアルと同じ扱い |

運用者は、コンソールまたはCLIでプランとステータスを設定します。変更はそのたびに、`_system` と組織の監査ログに記録されます。

```shell
rportd org set-plan acme team
rportd org set-billing acme trial --trial-ends 2026-12-08
rportd org set-billing partner exempt --reason "reseller partner" --exempt-limits none
rportd org set-billing acme comped --comped-until 2027-03-31 --reason "launch customer"
rportd org lift-cap acme --until 2026-12-01      # または --end、--extra-transfer 50GiB、--clear-fail-open
rportd org billing [acme]                        # すべての組織、または1つの組織とその締めた期間
rportd org approve-period acme 2026-11           # 保留中の期間を解除する
```

### 転送量の上限 {#transfer-limits}

5分ごとに1つのノードが、各組織の今月の転送量（双方向のトンネルのバイト数とアップロードのバイト数）を許容量と比較します。

| 状態 | 条件 | 影響 |
| --- | --- | --- |
| `normal` | ソフトキャップ未満 | なし |
| `soft` | `soft_cap` パーセントに到達 | 管理者に通知 |
| `over` | 超過分を請求するプランで100%を超過 | 通知。超過分が加算される |
| `capped` | ハードキャップに到達 | 通知。トンネルは `throttle_rate` に制限され、新しいトンネルとアップロードには403 `ERR_CODE_TRANSFER_LIMIT` が返される |

ハードキャップは、`cap` プラン（無料プランと、支払い方法のないトライアル）では `hard_cap` パーセント、超過分を請求するプランでは組織の支出上限です。管理者は **請求** ページで支出上限を設定します（`PUT /api/v1/billing/spending-limit`）。

デバイスのセッションが閉じられたり、開いているトンネルが切断されたりすることはありません。コマンド、スクリプト、スケジュール、監視、更新は引き続き動作します。トンネルの各接続には、方向ごと、ノードごとに、プランの `tunnel_rate_limit` も適用されます。通知のメールは、種類と月ごとに1回送られます。支払い方法のないトライアルと無償提供期間は、終了の14日前と3日前に知らされます。

**フェイルオープンで動作します。** 計測が止まっている場合（組織の最新の使用量が2時間以上前のもの）や、組織の直近の1時間の転送量が、平均の1時間の `implausible_growth_factor` 倍（10 GiB以上）を超えた場合は、ハードキャップは適用されません。その場合の状態は `over`
で、`fail_open` に理由が示されます。フェイルオープンになった月は、運用者が確認して `rportd org lift-cap <id> --clear-fail-open` を実行するまで、その状態のままです。運用者には、組織と月ごとに1回メールが送られます。上限を読めないプロセスは、1時間は最後の上限を使い続け、その後はトンネルごとの速度制限だけを適用します。

### 請求期間 {#billing-periods}

月が終わってから（UTC）2時間後、すべての組織についてその月が締められ、数量が確定されます。課金対象デバイス（1日ごとのデバイス数の平均、切り上げ）とピークの日、種類ごとの転送量、許容量と超過分（GiB単位、切り上げ）、そしてプランの価格での金額です。最初の月は、請求が始まった日から日割りされます。締めたあとに届いた使用量は表示されますが、請求されることはありません。月は、その終了時点で適用されていたステータスとプランで締められます。

| 期間の状態 | 意味 |
| --- | --- |
| `ready` | 課金予定 |
| `held` | 超過分が `overage_review_above` を超えている。運用者の承認待ち |
| `not_charged` | 1か月を通じてトライアルまたは無償提供、または課金するものがない |
| `never_charged` | 免除 |
| `reported` | 決済プロバイダーに送信済み |

管理者は、**請求** ページで、プラン、許容量に対する使用量、締めた期間を確認できます（`GET /api/v1/billing`、`/billing/periods`）。運用者は、コンソールですべての組織のものを確認できます（`/api/v1/operator/billing…`）。削除された組織の請求記録は、会計のために切り離された状態で保持されます。

## Stripeによる支払い {#payments-with-stripe}

`provider = "stripe"` の場合、有料プランの組織はStripeで支払います。正となるのはサーバー自身の使用量です。サーバーは締めた月をそれぞれStripeに報告し、Stripeがそれを請求書にして、代金を回収し、売上税を計算します。免除された組織がStripeに送られることはありません。

```toml
[billing]
  enabled = true
  provider = "stripe"
  plans_file = "/etc/rport/plans.toml"
  stripe_secret_key_file = "/run/secrets/stripe-key"          # シークレットキーまたは制限付きキー
  stripe_webhook_secret_file = "/run/secrets/stripe-webhook"   # エンドポイントの署名シークレット、whsec_…
  return_url = "https://procy.example.com/billing"             # チェックアウトとポータルからの戻り先
  # stripe_automatic_tax = true                                # チェックアウトでのStripe Tax（既定で有効）
  # grace_days = 14                                            # 支払い失敗後もすべての機能を使える日数
  # read_only_days = 14                                        # その後は読み取り専用、その後に停止を提案
```

シークレットはファイルからのみ読み込まれ、設定ファイル、データベース、UIから読み込まれることはなく、ログに記録されることもありません。クラスターでは、Stripeの設定が必要なのはAPIプロセスだけです。デバイスプロセスは `provider = "none"` のままにします。

### Stripeを設定する {#set-up-stripe}

サーバーが作成するのは、顧客、チェックアウトセッション、ポータルセッション、メーターイベントです。商品、価格、メーターは作成しないため、ご自身で設定してください。

1. **メーター**: 指標ごとに1つ。集計は *sum*、ペイロードのキーは既定のもの（`stripe_customer_id`、`value`）。追加のデバイス（プランに含まれる台数を超える課金対象デバイス）と超過分のGiBです。すべてのプランで共有できます。
2. **価格**: プランごとに、月額の基本料金（ライセンス型）と、メーターに基づく追加デバイスと超過分の従量課金の価格。それらのIDをプランの `provider_prices` に設定します。
3. **Webhookエンドポイント**: `https://<server>/api/v1/billing/webhook` に、イベント
   `checkout.session.completed`、`customer.subscription.created`、`customer.subscription.updated`、`customer.subscription.deleted`、`customer.subscription.trial_will_end`、`invoice.paid`、`invoice.payment_failed`
   を設定します。APIのバージョンは、サーバーのリリーストレイン（`2026-10-28.endive` またはそれ以降の `.endive` のバージョン）に固定してください。ほかのトレインのイベントは400で拒否され、Stripeによって再試行されます。
4. **請求書確定の猶予期間**（Billing → Invoice settings）を、従量課金の価格を含むサブスクリプションのサイクル請求書について **6時間以上**（最大72時間）にします。使用量が月次の請求書に含まれるのは、請求書が確定する前（既定では月の終わりから1時間後）に届いた場合だけです。サーバーは月の終わりから2時間後に月を締め、その後15分以内に報告します。猶予期間がないと、使用量はStripeに記録されますが、請求されません。
5. 税を徴収する地域の **Stripe Tax** の登録と、**カスタマーポータル**（支払い方法、請求書、税ID、解約）。プランの変更はサーバーを通じて行うため、上限は価格とともに変わります。

### 仕組み {#how-it-works}

* **チェックアウト。** 組織の管理者が **請求** ページでプランを選びます。サーバーはStripeの顧客と、サブスクリプションのチェックアウトを作成します。請求サイクルは翌月1日（UTC）を基準とし、最初の部分的な月は日割りされます。Stripe Taxは有効で、請求先住所と税IDを収集します。有効なサブスクリプションがある場合は、新しいプランがすぐにサブスクリプションの価格を置き換えます。
* **後払いの使用量。** 課金予定の締めた期間ごとに、組織と指標（追加デバイス、超過分のGiB）ごとに1件のメーターイベントを、識別子 `procy:<organization>:<metric>:<YYYY-MM-01>` で送ります。数量がゼロのものは送りません。保留中の期間は運用者を待ちます。
* **照合。** 毎日、各報告をStripeのメーターイベントの集計と比較します。一致すれば `confirmed`、6時間経っても何もなければ同じ識別子で再送し、それ以外は運用者向けの `mismatch` とし、自動で修正することはありません。
* **Webhook** にはセッションがありません。何かを解析する前に、`Stripe-Signature`
  ヘッダーが検証されます（許容誤差5分）。各イベントIDは、それを適用するのと同じトランザクションで記録されるため、再送しても何も変わらず、失敗した場合はStripeが再試行します。順序が入れ替わったサブスクリプションのイベントは無視されます。変更は、実行者 `billing:stripe` とイベントIDとともに監査されます。
* **督促。** 支払いに失敗すると、`grace_days` の間すべての機能が使える状態が始まり、組織の管理者にメールが送られます。その後、組織は **読み取り専用** になります。ユーザーはサインインしてすべてを見られますが、変更はすべて403 `ERR_CODE_BILLING_READ_ONLY`
  で拒否されます（新しいジョブ、トンネル、アップロード、設定の変更はできず、スケジュールの実行は一時停止します）。デバイスは接続したままで、開いているトンネルも維持され、カスタマーポータルも引き続き使えます。さらに `read_only_days` が経過すると、運用者に **停止が提案** され、運用者がそれを確定します。支払いに成功すると、すぐにすべてが元に戻ります。サブスクリプションが解約された組織は無料プランに移り、停止されることはありません。

### API {#api}

| メソッド | パス | 対象 |
| --- | --- | --- |
| `POST` | `/billing/webhook` | Stripe（署名を検証、セッションなし） |
| `GET` | `/billing/payment` | 管理者: サブスクリプション、支払い方法、延滞の状態 |
| `GET` | `/billing/invoices?limit` | 管理者: 最新の請求書とStripeのページへのリンク |
| `POST` | `/billing/portal` | 管理者: Stripeのカスタマーポータルへのリンク |
| `POST` | `/billing/checkout` `{"plan": "team"}` | 管理者: チェックアウトのリンク、またはその場でのプラン変更 |
| `GET` | `/operator/billing/provider/accounts` | 運用者: すべての組織の顧客、サブスクリプション、督促の状態 |
| `GET` | `/operator/billing/provider/reports?period=YYYY-MM` | 運用者: 報告した使用量とその照合 |
| `GET` | `/operator/billing/provider/stats` | 運用者: このノードのWebhookと報告のカウンター |
| `POST` | `/operator/billing/provider/accounts/{id}/restore` | 運用者: 支払いなしで読み取り専用を解除 |
| `POST` | `/operator/billing/provider/accounts/{id}/confirm-suspension` | 運用者: 停止が提案されている組織を停止 |
