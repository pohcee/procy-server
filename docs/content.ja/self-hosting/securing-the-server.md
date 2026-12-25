---
title: "サーバーのセキュリティ強化（fail2ban・ブルートフォース対策）"
weight: 40
slug: securing-the-server
source_hash: 1ca2d0845c4b3c2eac486d5c598b399fa23531201739c77fdcde10b163335f14
---
{{< toc >}}

セルフホストのProcyサーバーを強化します。既定で何が保護されているか、そして何を追加すべきかを説明します。[procy.sh](https://procy.sh)では、これはあらかじめ対応済みです。

サーバーは通常、2つのTCPポートをインターネットに公開します。

* **クライアント用のリスナー**（`[server] address`、既定ではポート8080）。クライアントが接続する場所です。
* **API**（`[api] address`）。Web UIも提供します。

どちらも認証が必要なため、強力なパスワードを使えば安全です。それでもログインの試行はサーバーにいくらかの負荷をかけるため、サーバーはパスワードを推測しようとする相手を遅らせて締め出します。また、[fail2ban](https://www.fail2ban.org/)を使ってネットワークレベルで締め出すこともできます。

## シークレット {#secrets}

`rportd` は、`rportd.example.conf` とこのドキュメントにあるプレースホルダーとサンプル値（`<YOUR_SEED>`、`<YOUR_SECRET>`、ドキュメントに記載されたJWTシークレットの例、`admin:foobaz`、`clientAuth1:1234`）や、16文字より短い `jwt_secret` では起動を拒否します。

`jwt_secret` が空の場合、`rportd` は初回の起動時にシークレットを生成し、データディレクトリに `rportd-jwt-secret.txt`（モード0600）として保存します。このファイルは非公開にし、データディレクトリのほかの内容と一緒にバックアップしてください。`jwt_secret` をご自身で設定するのは、複数のサーバーが同じトークンを受け付ける必要がある場合だけです（たとえば `openssl rand -hex 32` で生成）。[Postgres](/docs/self-hosting/postgres/)では必須です。

## クライアント用のリスナー {#the-client-listener}

### 既定の保護 {#default-protection}

`[server]` の次の既定値が、パスワードの推測を防ぎます。

```text
  ## クライアント認証IDごとに、ログインの失敗の間にクライアントが待つ秒数。
  #client_login_wait = 2.0
  ## 連続してこの回数ログインに失敗すると、送信元IPがban_time秒間禁止される（HTTP 423）。
  #max_failed_login = 5
  #ban_time = 3600
```

カウンターがリセットされるのは、ログインに成功したときか再起動したときだけです。禁止はIPアドレス単位です。複数のクライアントが1つのインターネット接続を共有していて、そのうち1台のパスワードが間違っている場合、ほかのクライアントも再接続時に禁止されます。すべてのクライアントがロードバランサー経由で接続する場合は、そのアドレスを共有することになります。その場合は `max_failed_login = 0` にしてIPによる禁止を無効にしてください（IDごとの待機は引き続き適用されます）。

{{< hint type=note >}}
拒否されたログインはエラーではないため、`error` のログレベルでは記録されません。それらを確認するには、`[logging]` で `log_level = "info"` を設定してください。これはfail2banにも必要です。
{{< /hint >}}

### fail2banで締め出す {#ban-with-fail2ban}

クライアント用のポートで締め出す価値のある訪問者は、次の2種類です。

* **パスワードを推測する相手。** ログには `Failed login attempt for client auth id "abc", forcing to wait for 2s (<ip>)` と記録され、禁止されると `Maximum of 5 login attempts reached. Visitor (<ip>) banned.` と記録されます。
* **スキャナー。** インターネットには、脆弱なWebアプリケーションを探すスキャナーがあふれています。それらはクライアント用のポートでHTTP 404を受け取りますが、Procyクライアントは404を受け取ることがないため、404を引き起こしたIPはすべて禁止して構いません。`egrep " 404 [0-9]+\w+ \(.*\)" /var/log/rport/rportd.log` で見つけられます。

フィルター `/etc/fail2ban/filter.d/rportd-client-connect.conf` を作成します。

```text
# rportdのクライアント用リスナーのためのFail2Banフィルター
[Definition]
failregex = 404 [0-9]+\w+ \(<HOST>\)
            Failed login attempt for client auth id .* \(<HOST>\)$
            Visitor \(<HOST>\) banned
```

テストします。

```shell
fail2ban-regex /var/log/rport/rportd.log /etc/fail2ban/filter.d/rportd-client-connect.conf
```

出力には、一致した行、つまり禁止されるはずのリクエストの数が表示されます。次に、jail `/etc/fail2ban/jail.d/rportd-client-connect.conf` を作成します。`port` には、クライアント用リスナーのポートを設定します（`grep "address =" /etc/rport/rportd.conf`）。

```text
[rportd-client-connect]
enabled  = true
port     = 8080
filter   = rportd-client-connect
logpath  = /var/log/rport/rportd.log
# 20秒以内に2回一致したIPを1時間禁止する
maxretry = 2
findtime = 20
bantime  = 3600
```

`systemctl restart fail2ban` でfail2banを再起動し、`fail2ban-client status rportd-client-connect` でjailを確認します。

{{< hint type=caution >}}
fail2banには多数の既定のルールが付属しており、SSHのjailは既定で有効です。`rportd-client-connect` のjailだけを動かすには、`/etc/fail2ban/jail.d/` にそのファイルだけを残してください（Debianでは、`defaults-debian.conf` を削除するかコメントアウトします）。`fail2ban-client status` で、どのjailが有効かを確認できます。
{{< /hint >}}

## API {#the-api}

### HTTPSを使う {#use-https}

APIとWeb UIを平文のHTTPで公開しないでください。内蔵の[HTTPS対応またはACME](/docs/self-hosting/securing-rportd-with-https/)か、TLSリバースプロキシを使ってください。

### パスワードの推測 {#password-guessing}

APIには、`[api]` に独自の保護があります。

```text
  ## ユーザー名ごとに、ログインの失敗の間にユーザーが待つ秒数。
  #user_login_wait = 2.0
  ## この回数ログインに失敗すると、送信元IPがban_time秒間禁止される。
  #max_failed_login = 5
  #ban_time = 3600
```

禁止はIPアドレス単位です。リバースプロキシの背後で運用する場合は、そのプロキシを `trusted_proxies` に列挙してください。そうしないと、すべてのユーザーがプロキシのアドレスを共有し、1人のユーザーのログイン失敗で全員が締め出されます。[リバースプロキシの背後で使う](/docs/self-hosting/securing-rportd-with-https/#behind-a-reverse-proxy)を参照してください。

保護をさらに強化するには、[2要素認証](/docs/self-hosting/user-authentication/#two-factor-auth)を有効にするか、ユーザーが[GoogleまたはMicrosoftでサインイン](/docs/self-hosting/oidc/)できるようにしてください。これらは独自の第2要素（Googleの2段階認証プロセス、Microsoftの多要素認証）を適用します。

### ユーザーと権限 {#users-and-permissions}

* 管理者でないユーザーは、所属するユーザーグループが許可するものしか使えません。ユーザーストアがグループの権限を保持できない場合（JSONの `auth_file` または単一のユーザー）、コマンドやスクリプトの実行、トンネルの作成、保管庫・スケジューラー・アップロードの使用ができるのは管理者だけです。[権限モデル](/docs/hosted/permissions-model/)を参照してください。
* [委任認証](/docs/self-hosting/user-authentication/#delegated-authentication)では、`auth_header` は `trusted_proxies` からのものだけが受け付けられ、ユーザーがその場で作成されるのは `create_missing_users = true` の場合だけです。
* 新しいパスワードは、`password_min_length` 文字以上（既定は14）で、`password_zxcvbn_minscore` の確認に合格する必要があります。
* ユーザーを削除すると、そのセッションはただちに終了し、APIトークンは失効します。

### 監査ログ {#audit-log}

APIを通じたすべての操作は、監査ログに記録されます（`enable_audit_log`、既定で有効）。完全なIPアドレスを保存することがプライバシーの規則に反する場合は、`use_ip_obfuscation = true` を設定してください。

## トンネルのポート {#tunnel-ports}

[ポートトンネル](/docs/remote-access/managing-tunnels/)はどれも、サーバー上の `[server] used_ports` の範囲で公開ポートを開き、それを守るのはIPリストだけです。人が使うためにこれらは必要ありません。`procy` とWebサイトは、APIのポートを通じてサインインを使って接続します。

* **組織がこれらを無効にできるようにします。** 各組織は、組織ページで「オフ」、「IPリストあり」（各エントリーはIPv4では/8、IPv6では/32より広くできません）、「全員に公開」のいずれかを選びます。`rportd.conf` の `[public_ports] max` で、すべての組織の選択に上限を設けられます。[公開ポート](/docs/self-hosting/fine-tuning-the-server/#public-ports)を参照してください。`max = "off"` の場合は、ファイアウォールでもトンネルの範囲を閉じてください。
* **IPリストはアドレス単位で許可します。** 許可されたアドレスの背後にいる全員が接続できます。たとえば、オフィスのNATアドレスの背後にあるすべてのコンピューターです。
* [トンネルの接続履歴](/docs/remote-access/tunnel-activity/)で **監視してください**。誰がどこから接続したか、そしてすべてのアドレスに公開されているトンネルが分かります。

## デバイスが拒否するもの {#what-a-device-refuses}

デバイス自身の `rport.conf` で、サーバー自身が行う接続（`accept_from_server = false`: Webサイトのターミナル、デスクトップ、ファイル、ドライブ、ポートトンネル）と、人が使う `procy` からの接続（`accept_people = false`）を拒否できます。サーバーが何をしても、デバイスがこれを強制します。コマンド、スクリプト、ファイルの受信には影響しません。他者が管理するサーバーを締め出すには、拠点側で両方を `false` にします。[デバイスが受け付ける接続](/docs/devices/install-and-run-a-client/#what-the-device-accepts)を参照してください。
