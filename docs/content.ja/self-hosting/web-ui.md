---
title: "Web UIのインストール（セルフホスト）"
weight: 20
slug: web-ui
source_hash: 8f5d0504f0acbb5357c22700ef98deac7c7d121f53070c34de411f70c0c47650
---
{{< toc >}}

ご自身のサーバーにProcyのWeb UIをインストールします。このページはセルフホスト専用です。[procy.sh](https://procy.sh)では、UIはすでに用意されています。

UIは静的なHTML、JavaScript、アセットのバンドルで、サーバーとは別にリリースされます。`rportd` はAPIのアドレスで、その `doc_root` からUIを提供するため、UIとAPIは1つのURLを共有し、ほかのWebサーバーは必要ありません。サーバーと同じく、AGPL-3.0のオープンソースで、コードは[procy-uiリポジトリ](https://github.com/pohcee/procy-ui)にあります。

## インストールする {#install-it}

1. `rportd.conf` の `[api]` セクションで、ブラウザーから到達できるアドレスで待ち受けるようにし、ドキュメントルートを設定します。

   ```text
   [api]
     address = "0.0.0.0:3000"
     doc_root = "/var/lib/rport/docroot"
   ```

2. [UIのリリース](https://github.com/pohcee/procy-ui/releases/latest)から最新の `procy-ui-<version>.zip` をダウンロードし、ドキュメントルートに展開します。

   ```shell
   sudo mkdir -p /var/lib/rport/docroot
   cd /var/lib/rport/docroot
   UI_TAG=$(curl -fsSL https://api.github.com/repos/pohcee/procy-ui/releases/latest \
     | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
   sudo curl -fsSL -o procy-ui.zip \
     "https://github.com/pohcee/procy-ui/releases/download/${UI_TAG}/procy-ui-${UI_TAG#v}.zip"
   sudo unzip -qq procy-ui.zip && sudo rm -f procy-ui.zip
   cd ~
   sudo chown -R rport:rport /var/lib/rport/docroot
   ```

3. `rportd` を再起動し、ブラウザーでAPIのURLを開いて、[APIユーザー](/docs/api-and-cli/api-authentication/)でログインします。

{{< hint type=caution >}}
サーバーは通常インターネットに面しています。APIとUIを平文のHTTPで提供しないでください。先に[HTTPSを有効にしてください](/docs/self-hosting/securing-rportd-with-https/)。
{{< /hint >}}

## 更新する {#update-it}

新しいリリースを同じ方法でドキュメントルートに上書きで展開します。再起動は必要ありません。きれいな状態にしたい場合は、先に古いファイルを削除してください。UIとサーバーは対応するリリースにそろえてください。新しいUIは、古いサーバーにないAPIのルートを呼び出すことがあります。

## 表示されるもの {#what-shows-up}

UIはサーバーに対応している機能を問い合わせ（`GET /api/v1/status`）、それに該当するページだけを表示します。SQLiteを使う単独のサーバーでは、デバイス、トンネル、コマンド、スクリプト、スケジュール、ライブラリ、保管庫、ユーザー、監査ログが表示されます。[Postgres](/docs/self-hosting/postgres/)を使うサーバーでは、有効にした内容に応じて、組織、メンバーと招待、使用量、請求、運用者コンソールも表示できます。[GoogleまたはMicrosoftでサインイン](/docs/self-hosting/oidc/)を使う場合、ログインページには、パスワードのフォームの横にプロバイダーごとのボタンが表示されます。

## アナリティクス（既定では無効） {#analytics-off-by-default}

UIは、有効にしない限り、第三者に何も送りません。ご自身の[Google Tag Manager](https://tagmanager.google.com/)コンテナーで公開ページへの訪問を計測するには、`[api]` セクションでそのIDを設定します。

```text
[api]
  gtm_container_id = "GTM-XXXXXXX"
```

これを設定した場合に限り、次のようになります。

* Tag Managerが読み込まれるのは、誰もサインインしていない間の公開ページだけです。ホームページ、サインインページ（とGoogleからの戻り先ページ）、登録ページです。サインイン後のページで読み込まれることはありません。Tag Managerを読み込んだページからサインイン後のページへ移るとき（たとえばサインインしたとき）はページ全体が読み込み直されるため、アプリから何かが送られることはありません。
* ページビューに含まれるのはページのパスだけで、サインインのコードやメールのリンクのトークンが含まれるクエリ文字列やフラグメントは含まれません。メールのリンクのように、クエリ文字列やフラグメント付きで開かれたページでは、Tag Managerは読み込まれません。唯一の例外は、登録が完了するページです。トークンやメールアドレスをアドレスバーから取り除き、登録が成功した後に、`procy_sign_up` を送信するためにTag Managerを読み込みます。対象は、以前に承諾した訪問者だけです。
* [Consent Mode v2](https://developers.google.com/tag-platform/security/guides/consent)の既定値では、コンテナーが読み込まれる前に、すべてのストレージ（`ad_storage`、`ad_user_data`、`ad_personalization`、`analytics_storage`）が拒否されます。バナーで分析用Cookieの同意を求め、*承諾* で許可されるのは `analytics_storage` だけで、広告への同意は拒否されたままです。ブラウザーはこの選択を12か月間保持し、ページのフッターにある *Cookie設定* で変更できます。
* `rportd` はContent-Security-Policyを送らないため、変更すべきものはありません。リバースプロキシがCSPを追加する場合は、UIのページで `https://www.googletagmanager.com`（script、img、connect）と、`https://*.google-analytics.com` と `https://*.analytics.google.com`（connect、img）を許可してください。

`analytics_storage` を必要とするGoogle アナリティクス 4のタグなど、タグそのものはTag Managerのコンテナーで設定します。最初のページビューを含め、公開ページのページビューのたびに、UIは `page_path`、`page_location`、`page_title` を含む `procy_page_view` イベントを `dataLayer` にプッシュします。

ほかに、キーイベントとして使うためのイベントが2つあります。どちらも *承諾* の後にのみ、同じ3つのページ項目とともに送信されます。

* `procy_sign_up`：登録が成功したとき（承認待ちの場合も含む）。`method` は `google`、`microsoft`、`generic`（その他のプロバイダー）、`email` のいずれかです。誰が登録したかは含まれません。
* `procy_generate_lead`：ホームページのプランの下にある連絡先アドレスのクリック。`lead_type` は `sales` です。
