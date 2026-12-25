---
title: "APIとWeb UIをHTTPSにする（Let's Encrypt・証明書）"
weight: 30
slug: securing-rportd-with-https
source_hash: 0cb09d5b448e9ceb70f5c037d282d5ea261937de5f2575fbce37cba9c2433740
---
{{< toc >}}

セルフホストのサーバーのAPIとWeb UIをHTTPSで提供します。`rportd` は、リバースプロキシなしで自身でこれを行えます。内蔵のACMEクライアントによるLet's Encryptの証明書か、ご自身で管理する証明書ファイルを使います。[procy.sh](https://procy.sh)では、これはあらかじめ設定されています。

{{< hint type=caution title="常に暗号化を使ってください" >}}
イントラネット内でも同様です。平文のHTTPは簡単に盗聴でき、パスワードやトークンはすべてのリクエストとともに送られます。
{{< /hint >}}

## 内蔵のACMEを使う {#use-the-built-in-acme}

内蔵のACMEクライアントは、サーバーの動作中に、再起動なしでLet's Encryptの証明書を取得・更新します。サーバーを指す公開DNSレコードを持つホスト名が必要です。`rportd.conf` で次のように設定します。

```text
[api]
  address = "0.0.0.0:443"
  ## サーバーを起動する前に、ホスト名に公開DNSレコードが必要。
  base_url = "https://procy.example.com"
  enable_acme = true
```

Let's Encryptは、ポート443またはポート80でリクエストを検証します。ほかのポートは使えません。APIが443で待ち受けていない場合は、`[server]` セクションで、ポート80で検証に応答するように設定します。

```text
[server]
  acme_http_port = 80
```

`acme_http_port` には別のローカルポートも指定できますが、その場合は、ファイアウォールかプロキシで公開ポート80をそのポートに転送する必要があります。ポート80も443もインターネットに公開できない場合は、内蔵のACMEも `certbot` も使えません。ほかの方法で入手した証明書を使ってください（後述）。

[noVNC](/docs/remote-access/novnc-proxy/)、[RDP](/docs/remote-access/rdp-proxy/)、その他のHTTPトンネル用の **トンネルプロキシ** には、`[server]` で `tunnel_enable_acme = true` と、公開DNSレコードを持つ `tunnel_host` を設定します。証明書は `tunnel_host` について要求されます。

証明書は `<data_dir>/acme`、通常は `/var/lib/rport/acme` に保存されます。問題が起きた場合は、`[logging]` で `log_level = "debug"` を設定してサーバーを動かすと、詳細が分かります。

## 独自の証明書ファイルを使う {#use-your-own-certificate-files}

`rportd` に証明書（またはチェーン）とその鍵を指定します。鍵はパスワードで保護されていてはなりません。両方を設定すると、APIはHTTPからHTTPSに切り替わります。

```text
[api]
  address = "0.0.0.0:3000"
  ## 中間証明書はcert_fileに含める。
  cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
```

設定でファイルを変更したら `rportd` を再起動し、設定を確認します。

```shell
curl -Iv -u admin:$PASSWORD https://procy.example.com:3000/api/v1/status
```

### certbotで証明書を取得する {#get-certificates-with-certbot}

certbotの実行中は、ポート80が空いていて、インターネットから到達できる必要があります。`rportd` がポート80を使っている場合は、先に停止してください。

```shell
DOMAIN=procy.example.com
sudo apt install certbot
sudo certbot certonly -d $DOMAIN -n --agree-tos --standalone -m <YOUR_EMAIL>
# certbotのファイルはrootしか読めないため、rportグループが読めるようにする
sudo chgrp -R rport /etc/letsencrypt/live/ /etc/letsencrypt/archive/
sudo chmod -R g+rX /etc/letsencrypt/live/ /etc/letsencrypt/archive/
```

これで、鍵、証明書、チェーンが `/etc/letsencrypt/live/$DOMAIN/` に置かれます。

### 証明書を更新する {#renew-them}

UbuntuとDebianでは、certbotパッケージが証明書を更新するsystemdタイマーをインストールします（`systemctl list-timers certbot*` を参照）。それ以外の環境では、cronで1日2回 `certbot -q renew` を実行してください。

{{< hint type=important title="デプロイフックを追加してください" >}}
フックがないと、`rportd` は古い証明書を提供し続け、新しいファイルを読めない場合もあります。上記の `chgrp`/`chmod` を繰り返して `systemctl restart rportd` を実行するスクリプトを、`/etc/letsencrypt/renewal-hooks/deploy/` に追加してください。
{{< /hint >}}

## リバースプロキシの背後で使う {#behind-a-reverse-proxy}

リバースプロキシ（Caddy、nginx、クラウドのロードバランサー）がAPIの前段でTLSを終端する場合は、そのアドレスを `trusted_proxies` に列挙します。

```text
[api]
  ## rportdの前段にあるリバースプロキシ（IPアドレスまたはCIDR範囲）。
  trusted_proxies = ["127.0.0.1/32"]
```

`rportd` がクライアントのIPアドレスを `X-Forwarded-For` から取得するのは、リクエストがこれらのアドレスのいずれかから来た場合だけです。それ以外の場合は、接続のアドレスを使います。このIPは、ログインの禁止、監査ログ、セッション、ペアリングに使われます。`trusted_proxies` がないと、すべてのリクエストがプロキシから来たように見えるため、1人のユーザーのログイン失敗で全員が締め出されます。プロキシでないアドレスは列挙しないでください。そのアドレスから接続する人は誰でもIPを偽装できてしまいます。

サーバーが生成するリンク（ペアリング、メール）がプロキシを指すよう、`base_url` を公開の `https://` URLに設定してください。クライアントは、TLSプロキシ経由でクライアント用のリスナーに接続することもできます（SSH over HTTPS）。その場合は、クライアントに `https://` のサーバーURLを指定してください。
