---
title: "APIトークンと認証：スクリプトからProcy APIを呼び出す"
weight: 10
slug: api-authentication
source_hash: ffdff20db7812a546278c2d3f8ec3d505822c9557a163eaae58dd81c5587b085
---
{{< toc >}}

スクリプトや連携機能は、個人用の **APIトークン** を使ってProcy APIを呼び出します。このページでは、トークンの作成方法、トークンを使ったAPIの呼び出し方、その他の認証方法を説明します。ホスト型Procyとセルフホストのサーバーの両方に当てはまります。セルフホストのサーバーがユーザーをどこに保存するか、2要素認証によるサインイン、認証の委任については、[ユーザー認証](/docs/self-hosting/user-authentication/)をご覧ください。

## APIトークンを作成する {#create-an-api-token}

1. Webインターフェースで **設定 → APIトークン** を開き、**APIトークンを追加** をクリックします。
2. 「backup script」のような **名前** を入力します。
3. **スコープ** を選びます。

   | スコープ | 許可される操作 |
   | --- | --- |
   | **読み取り** | `GET` リクエストのみ。WebSocketは不可。 |
   | **読み取り + 書き込み** | 自分でできることすべて。 |
   | **クライアント認証（管理者）** | クライアントの認証情報のエンドポイント（`/clients-auth`）のみ。管理者専用。 |

4. 必要に応じて **有効期限** を設定します。設定しない場合、トークンは削除するまで有効です。
5. **トークンを作成しました** からトークンをコピーします。トークンは一度しか表示されません。

トークンは `Ab3dE6gH_8f14e45f-ceea-467f-a0a6-1e6f2c7b3d9a` のような形式です。アンダースコアより前の部分が **プレフィックス** で、トークンの一覧に表示されるので、トークンを区別できます。**編集** でトークンの名前と有効期限を変更でき、**削除** でトークンをすぐに無効にできます。

トークンは、それを作成した組織で、あなたの権限であなたとして動作します。複数の組織に所属している場合は、スクリプトで操作したい組織ごとにトークンを作成してください。組織から外されると、その組織でのトークンは無効になります。

APIトークンはパスワードではないので、Google、Microsoft、その他のIDプロバイダーでサインインしている場合、組織がそのサインインを必須にしている場合、2要素認証を使っている場合でも、引き続き使えます。

## APIを呼び出す {#call-the-api}

ユーザー名とトークンをHTTPベーシック認証で送ります。ホスト型Procyでは、ユーザー名はサインインに使うメールアドレスで、APIは `https://procy.sh/api/v1` にあります。

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:Ab3dE6gH_8f14e45f-ceea-467f-a0a6-1e6f2c7b3d9a'

curl -s -u "$CREDS" "$PROCY/me" | jq
curl -s -u "$CREDS" "$PROCY/clients" | jq '.data[] | {id, name, connection_state}'
```

セルフホストのサーバーでは、そのサーバーのアドレス（例：`https://procy.example.com/api/v1`）を使います。

APIはJSONで応答します。[jq](https://jqlang.github.io/jq/)を使うと読みやすくなります。結果は `data` に入り、エラーは `errors` にリストとして入り、それぞれに `code`、`title`、`detail` があります。トークンが誤っているか期限切れの場合は `401` が返されます。トークンのスコープで許可されていないリクエストは、「the scope of the provided token is not authorized for this operation」として拒否されます。何度か失敗すると、サーバーはしばらくの間 `429` を返すので、スクリプトは再試行せずに最初の `401` で停止するようにしてください。

エンドポイントについては[APIリファレンス](/docs/api-and-cli/api-reference/)を、それをもとに作られたすぐに使えるコマンドについては[procy-cli](/docs/api-and-cli/cli/)をご覧ください。

{{< hint type=important >}}
トークンはパスワードと同じように扱ってください。バージョン管理下のスクリプトには書かず（環境変数やシークレットストアから読み込みます）、使える範囲で最小のスコープを与え、他のシステムに渡すトークンには有効期限を設定してください。
{{< /hint >}}

## APIでトークンを管理する {#manage-tokens-through-the-api}

| メソッドとパス | 内容 |
| --- | --- |
| `GET /me/tokens` | 自分のトークンを一覧表示します（プレフィックス、名前、スコープ、作成日時、有効期限。シークレットは決して含まれません）。 |
| `POST /me/tokens` | トークンを作成します：`{"name": "...", "scope": "read", "expires_at": "2027-01-01T00:00:00Z"}`。レスポンスにトークンが一度だけ含まれます。 |
| `PUT /me/tokens/{prefix}` | `name` と `expires_at` を変更します。 |
| `DELETE /me/tokens/{prefix}` | トークンを無効にします。 |

## サービスアカウント {#service-accounts}

スクリプトやCIのジョブには、個人のトークンを使うべきではありません。その人が辞めると使えなくなり、シングルサインオンが必須の組織では、ジョブにはサインインに使うGoogleアカウントやMicrosoftアカウントがありません。代わりに **サービスアカウント** を使ってください（ホスト型Procyなど、`[storage] backend = "postgres"` のサーバー）。

* サインイン方法が **service** のメンバーです。決してサインインしません。パスワードもシングルサインオンもセッションもありません。ログイン名は `ci-rollout` のような任意の名前でよく、メールアドレスである必要はありません。
* ほかのメンバーと同じく、所属するグループで何ができるかが決まります。使える範囲で最小のグループを与えてください。
* 管理者がAPIトークンを作成・無効化します。ジョブはベーシック認証で `<login>:<token>` としてトークンを送ります。トークンの変更は組織の監査ログに記録されます。

**ユーザー** ページで **サービスアカウントを追加** を選び、その行で **APIトークン** を選びます。APIでは次のようにします。

```shell
# create the service account (an administrator's session or token)
curl -s -u "$ADMIN:$ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"username": "ci-rollout", "sign_in": "service", "groups": ["ci-rollout"]}' \
  https://procy.example.com/api/v1/users
# give it a token (the response holds it, once)
curl -s -u "$ADMIN:$ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"name": "ci 2026-12", "scope": "read+write", "expires_at": "2027-12-01T00:00:00Z"}' \
  https://procy.example.com/api/v1/users/ci-rollout/tokens | jq -r .data.token
```

| メソッドとパス（管理者） | 内容 |
| --- | --- |
| `GET /users/{login}/tokens` | サービスアカウントのトークンを一覧表示します。 |
| `POST /users/{login}/tokens` | トークンを作成します（`POST /me/tokens` と同様）。 |
| `PUT /users/{login}/tokens/{prefix}` | `name` と `expires_at` を変更します。 |
| `DELETE /users/{login}/tokens/{prefix}` | トークンを無効にします。 |

これらのルートは、サービスアカウントでない人に対しては `409` を返します。人は自分のトークンを自分で管理します。

既存のメンバーは、`PUT /users/{login}` `{"sign_in": "service"}`（またはユーザーページの **編集**）でサービスアカウントになります。セッションはすぐに終了し、パスワードは使えなくなりますが、すでに持っているトークンは引き続き使えます。ほかの組織にも所属しているログイン名はサービスアカウントにできず、自分自身をサービスアカウントにすることもできません。

**トークンのローテーション：** 新しいトークンを作成し、ジョブをそのトークンに切り替えてから、古いトークンを無効にします。無効にしたトークンでのリクエストはサインインの失敗として数えられ、何度か続くとサーバーはしばらくの間そのログイン名全体に `429` を返すため、新しいトークンもブロックされてしまいます。

## セッショントークン {#session-tokens}

Webインターフェースは、有効期間の短いセッショントークン（JWT）を使います。スクリプトでも、**パスワード** で `/login` にサインインしてトークンを取得し、Bearerトークンとして送ることができます。

```shell
TOKEN=$(curl -s -u admin:$PASSWORD "https://procy.example.com/api/v1/login?token-lifetime=3600" | jq -r .data.token)
curl -s -H "Authorization: Bearer $TOKEN" https://procy.example.com/api/v1/clients | jq
```

`token-lifetime` の単位は秒で、既定値は10分、最大は90日です。`DELETE /logout` でセッションを終了します。

これにはパスワードが必要なので、主にセルフホストのサーバー向けです。ホスト型ProcyではGoogleまたはMicrosoftでサインインするためパスワードがありません。APIトークンを使ってください。

2要素認証が有効な場合、`/login` は `/verify-2fa` にしか使えないトークンを返します。そのトークンを使ってコードを `/verify-2fa` に送ると、完全なセッショントークンが得られます。[2要素認証](/docs/self-hosting/user-authentication/#two-factor-auth)をご覧ください。

### パスワードなしでCLI用のセッショントークンを取得する {#session-tokens-for-a-cli-without-a-password}

コマンドラインツールは、テレビがサインインするのと同じ方法（RFC 8628のようなデバイス認可）で、Google、Microsoft、またはパスワードを使い、2要素認証はブラウザーで済ませて、セッショントークンを取得できます。

1. `POST /cli-login`（認証不要、任意で `{"client_name": "laptop"}`）は、`device_code`、`ABCD-EFGH` のような短い `user_code`、`verification_uri`（Webインターフェースの `/cli-login` ページ）、`expires_in`（600秒）、`interval`（5秒）を返します。
2. ツールが使う組織にサインインした状態でそのページを開き、コードを確認して承認します。サインインがあなたとは別のネットワークから開始された場合（`same_ip`）、ページに警告が表示されます。自分のツールが表示したコードだけを承認してください。
3. ツールは `interval` 秒ごとに `{"device_code": "..."}` で `POST /cli-login/token` をポーリングします。承認されるまでは、コード `authorization_pending`（または `slow_down`、`expired_token`、`access_denied`）の400エラーを受け取ります。承認されると、一度だけ `{"token", "username", "organization", "expires_at"}` を受け取ります。セッションの有効期間を指定するには、秒単位の `"token_lifetime"` を加えます。既定値は30日、最大は90日です。

セッションは、承認したログイン名のもので、承認したセッションの組織で、同じ方法（同じプロバイダー、またはパスワード）でサインインしたものとして扱われるので、組織のサインインポリシーが適用されます。`POST /me/organization` で組織を切り替えられ、ほかのセッションと一緒に一覧表示され、`DELETE /logout` で終了します。ページのアドレスは `[oidc] ui_url`、なければ `[signup] public_url`、なければ `[api] base_url`、なければツールが呼び出したアドレスから取られます。

## パスワードによるベーシック認証 {#basic-authentication-with-a-password}

セルフホストのサーバーは、トークンと同じように、すべてのリクエストでユーザー名とパスワードも受け付けます。

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/clients | jq
```

これは、2要素認証が有効な場合、組織がIDプロバイダーを通じたサインインを必須にしている場合、複数の組織に所属するログイン名の場合には使えなくなります。そのような場合は（できれば常に）APIトークンを使い、スクリプトにパスワードを持たせないようにしてください。

**セルフホスト：** セッショントークンは `[api] jwt_secret` で署名されます。設定しない場合、最初の起動時にランダムなシークレットが作成され、データディレクトリに `rportd-jwt-secret.txt` として保存されます。互いのトークンを受け付ける必要があるサーバーには、同じシークレット（16文字以上。例：`openssl rand -hex 32`）が必要です。
