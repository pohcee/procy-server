---
title: "メール送信と2要素認証メッセージの設定（SMTP・Pushover）"
weight: 90
slug: 2fa-messaging
source_hash: 109dcda1e2965d7ce45d68d211f636b5dd278461961593a062820700ac308973
---
{{< toc >}}

セルフホストのサーバーがメッセージを送る方法を設定します。SMTPによるメール、Pushoverによるプッシュメッセージ、または独自のスクリプトやWebサービスを使えます。[procy.sh](https://procy.sh)では、これはあらかじめ設定されています。

サーバーは次の目的でメッセージを送ります。

* [2要素認証](/docs/self-hosting/user-authentication/#two-factor-auth): ログイン時に送る確認コード。`[api]` の `two_fa_token_delivery` で選んだ方法で送ります。
* [Postgres](/docs/self-hosting/postgres/)の場合: 登録とメールアドレス確認のリンク、[削除の通知](/docs/self-hosting/multi-tenancy/#leaving)、[請求の通知](/docs/self-hosting/payment-provider/)。これらは常にメールで送ります。

## SMTP {#smtp}

```text
[smtp]
  server = 'smtp.example.com:587'
  sender_email = 'procy@example.com'
  reply_to = 'support@example.com'
  auth_username = 'john.doe'
  auth_password = 'secret'
  secure = false
```

`server`
: SMTPサーバーとポートをコロンで区切ったもの。必須。

`sender_email`
: サーバーが送るメールの送信元アドレス。必須。

`reply_to`
: メールへの返信の宛先。たとえば、[運用者による変更](/docs/self-hosting/multi-tenancy/)を想定していなかった管理者が返信する先です。既定値は `sender_email` なので、そのメールボックスを誰も読まない場合は設定してください。2要素認証のコードにはこの設定は付きません。

`auth_username`、`auth_password`
: サーバーが必要とする場合の認証情報。

`secure`
: 暗黙的TLS（通常はポート465）の場合は `true`。`false` の場合は、サーバーが提供していれば常にSTARTTLSが使われます（通常はポート587）。

`rportd` は起動時にSMTPサーバーに接続して設定を確認するため、その時点でSMTPサーバーに到達できる必要があります。

SMTPサーバーが確実に受け付けなかったメール（到達できない、または一時的な4xxエラーを返した）は、約10秒後と約30秒後に再送され、4xxの応答だった場合はさらに約5分後にもう一度再送されます。それまでは通知ログに記録されません。登録リンクのように誰かが待っているメールは、代わりにすぐに2回目を1回だけ試します。2要素認証のコードは1回だけ送ります。メッセージの受け渡し中に接続が切れた場合は、二重に届く可能性があるため、再送しません。

2要素認証のコードをメールで送るには、`[api]` で `two_fa_token_delivery = 'smtp'` を設定します。

## Pushover {#pushover}

[Pushover](https://pushover.net)は、スマートフォンやデスクトップにプッシュメッセージを届けるサービスです。

1. アカウントを[登録](https://pushover.net/signup)し、[アプリケーションを作成](https://pushover.net/apps/build)してAPIトークンを取得します。
2. その両方を `rportd.conf` に追加します。

    ```text
    [pushover]
      api_token = "afapzrcv5801jeaw71b4odjyn1m2e5"
      user_key = "pgcjszdyures33k4m4e12e9ggc1syo"
    ```

3. `[api]` で `two_fa_token_delivery = 'pushover'` を設定します。
4. [Pushoverのアプリ](https://pushover.net/clients)のいずれかでメッセージを受け取ります。

## スクリプト {#script}

独自のスクリプトで、たとえばTelegramなどのメッセンジャーを通じて2要素認証のコードを送ります。`[api]` で、`two_fa_token_delivery` に実行ファイルのフルパスを設定します。

```text
two_fa_token_delivery = '/usr/local/bin/2fa-sender'
```

コードと受信者は環境変数で渡されます。それらを確認するには、`/usr/local/bin/2fa-sender` を作成し、`chmod +x` で実行可能にしてから、ログインします。

```bash
#!/bin/bash
date > /tmp/2fa-sender.txt
printenv >> /tmp/2fa-sender.txt
```

```text
RPORT_2FA_SENDTO=email@example.com
RPORT_2FA_TOKEN_TTL=600
RPORT_2FA_TOKEN=7SM7j2
RPORT_2FA_USER_AGENT='Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:99.0) Gecko/20100101 Firefox/99.0'
RPORT_2FA_REMOTE_ADDRESS=::1
```

`RPORT_2FA_SENDTO` は、ユーザーの2要素認証用のアドレス（ユーザーストアの `two_fa_send_to` フィールド）です。スクリプトが特定の形式を必要とする場合は、ユーザーがそれを変更するときにAPIで確認させます。`two_fa_send_to_type = 'email'` はメールアドレスだけを受け付け、`two_fa_send_to_type = 'regex'` と `two_fa_send_to_regex` を組み合わせると、その正規表現に一致するものを受け付けます。

スクリプトが `0` 以外のコードで終了した場合、ログインのリクエストには、スクリプトのSTDERR出力とともにHTTP 500が返されます。

{{< hint type=tip >}}
スクリプトがcurlでWebサービスにコードを渡す場合は、`curl -f` を使ってください。これにより、curlはどのHTTPエラーでも0以外で終了し、サーバーが失敗を報告します。
{{< /hint >}}

### Telegramの例 {#telegram-example}

まず[ボットを作成](https://core.telegram.org/bots#6-botfather)し、そのトークンをコピーします。ユーザーは、2要素認証用のアドレスとしてTelegramのチャットIDを入力します。

```bash
#!/bin/sh
BOT_TOKEN="<YOUR_BOT_TOKEN>"
URL="https://api.telegram.org/bot${BOT_TOKEN}/sendMessage"
curl -fs -X POST $URL \
  -d chat_id=$RPORT_2FA_SENDTO \
  -d text="Your Procy 2FA token: $RPORT_2FA_TOKEN (valid for $RPORT_2FA_TOKEN_TTL seconds)"
```

## URL {#url}

独自のWebサービスに2要素認証のコードを送ります。`[api]` で、`two_fa_token_delivery` にそのURLを設定します。`base_url` も設定されている必要があります。

```text
two_fa_token_delivery = 'https://2fa-sender.example.com/send'
```

サーバーは、フォームエンコードされた `POST` を、フィールド `email`（ユーザーの2要素認証用のアドレス。メールアドレスである必要があります）、`token`、`ttl`（秒）、`user_agent`、`remote_address`、`url`（サーバーの `base_url`）とともに送ります。2xx以外の応答では、ログインは失敗します。
