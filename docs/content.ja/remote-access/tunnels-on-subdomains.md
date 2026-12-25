---
title: "サブドメインでトンネルを公開する（ポート443・Caddy）"
weight: 50
slug: tunnels-on-subdomains
source_hash: 6c0d47bbc17e80110604e09c075ae2f66254f7484694bd9e54c94d067e0bba73
---
{{< toc >}}

**セルフホストのみ。** セルフホストのサーバーでは、ブラウザー用のトンネルを、`https://procy.example.com:34567` のようなランダムなポートではなく、`https://pio0toazivaeGheif2.tunnels.example.com` のようなランダムなサブドメインでポート443に公開できます。ファイアウォールが通常とは異なるポートへの外向きの接続をブロックしている場合に使ってください。

サブドメインは、サーバーのHTTPSプロキシを通るトンネル向けのものです。[リバースプロキシ](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages)を使うWebページ、[ブラウザーでのVNC](/docs/remote-access/novnc-proxy/)、[ブラウザーでのRDP](/docs/remote-access/rdp-proxy/)が該当します。通常のポートトンネル（SSHなど）は、ポートのままです。

サブドメインのトンネルも公開ポートであり、名前を見つけた人なら誰でも到達できます。ほかのトンネルと同様に、組織の[公開ポート](/docs/remote-access/managing-tunnels/#public-ports-in-your-organization)の設定に従います。ポートがオフの場合は開かれず、IPリストが必須の場合はプロキシにリストが必要で、各エントリーはIPv4では/8、IPv6では/32より広くできません。リストを変更すると、許可されなくなったアドレスから開かれているページとWebSocketが終了します。

`rportd` は[Caddy](https://caddyserver.com/)を使ってサブドメインをルーティングします。Caddyの起動、設定、停止は `rportd` 自身が行うため、Caddyの設定を書く必要はありません。

## 前提条件 {#prerequisites}

* [HTTPSトンネルプロキシ](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages)が有効になっていること。
* `rportd` と同じホストにCaddyがインストールされていること（別のコンテナーではなく。`rportd` はUnixソケットでCaddyと通信します）。
* サブドメイン用のワイルドカードDNSレコードとワイルドカード証明書。

### Caddyをインストールする {#install-caddy}

OSと一緒に更新されるよう、[パッケージマネージャーで](https://caddyserver.com/docs/install#debian-ubuntu-raspbian)Caddyをインストールするか、バイナリをダウンロードします。

```bash
sudo curl -L "https://caddyserver.com/api/download?os=linux&arch=amd64" -o /usr/local/bin/caddy
sudo chmod +x /usr/local/bin/caddy
```

次に:

* **ポート443へのバインドを許可します。** `rportd` もCaddyもrootでは動作しないため、Caddyに権限（ケーパビリティ）を与えます: `sudo setcap 'cap_net_bind_service=+ep' $(which caddy)`。`setcap` がない場合は、`libcap2-bin` をインストールしてください。
* パッケージがCaddy独自のサービスをインストールした場合は、`rportd` が起動するCaddyと競合しないよう、**そのサービスを無効にします**: `sudo systemctl disable --now caddy`。

### ワイルドカードDNSレコード {#wildcard-dns-record}

サブドメイン用のワイルドカードレコードを作成します。たとえば、`*.tunnels.example.com` がサーバーを指すようにします。APIとWebインターフェースは同じワイルドカードの中にあっても構いません（たとえば、トンネルに `*.example.com`、APIに `procy.example.com`）。その場合、2つ目のレコードは必要ありません。

### ワイルドカード証明書 {#wildcard-certificate}

`*.tunnels.example.com` の証明書が必要です。Let's Encryptでは、ワイルドカード証明書にDNSチャレンジが必要です。

```bash
sudo certbot certonly --manual --preferred-challenges dns -d '*.tunnels.example.com'
```

certbotは作成すべきTXTレコードを表示し、待機します。続行する前に、レコードが見えることを確認してください。

```shell
dig -t txt _acme-challenge.tunnels.example.com
```

結果がワイルドカード証明書であることを確認します。

```bash
openssl x509 -noout -subject -in /etc/letsencrypt/live/tunnels.example.com/fullchain.pem
```

`rportd` を実行するユーザー（通常は `rport`）が、証明書と鍵を読めなければなりません。Let's Encryptはそれらをrootだけが読めるように作成するため、たとえばグループを使って、`rport` ユーザーに読み取りの権限を与えてください。

## サーバーを設定する {#configure-the-server}

構成は2通りあります。

1. **ポートを分ける:** サブドメインは443で待ち受け、APIとWebインターフェースは、独自の内蔵Webサーバーで別のポート（8443など）を使います。
2. **ポートを共有する:** サブドメイン、API、Webインターフェースのすべてが443を使います。Caddyがすべてをルーティングし、APIはその背後でTLSなしで動作します。

### ポートを分ける {#split-ports}

`rportd.conf` に `[caddy-integration]` セクションを追加します。

```toml
[caddy-integration]
  ## caddyバイナリのパス。
  caddy = "/usr/bin/caddy"
  ## caddyがサブドメインのトンネルを待ち受けるアドレス。
  address = "0.0.0.0:443"
  ## ランダムなサブドメインを作るドメイン（"*." を除く）。
  subdomain_prefix = "tunnels.example.com"
  ## そのドメインのワイルドカード証明書。
  cert_file = "/etc/letsencrypt/live/tunnels.example.com/fullchain.pem"
  key_file = "/etc/letsencrypt/live/tunnels.example.com/privkey.pem"
```

`address` のポートは、`[api] address` のポートと異なる必要があります。`rportd` を再起動します。

### ポートを共有する {#shared-port}

同じセクションに、APIのホスト名と証明書を追加します。

```toml
  ## APIとWebインターフェースのホスト名。
  api_hostname = "procy.example.com"
  ## その証明書（ワイルドカード証明書でカバーされる場合も必要）。
  api_cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  api_key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
  ## [api] addressのポート。APIはTLSなしで動作させる必要がある。
  api_port = "3000"
```

そして、APIをそのポートでTLSなしで動作させます（`[api]` の `cert_file` と `key_file` をコメントアウトします）。

```toml
[api]
  address = "127.0.0.1:3000"
  #cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  #key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
```

`rportd` を再起動します。

## 使う {#use-it}

ブラウザー用プロキシを使うトンネルを作成します（APIでは `http_proxy=1`、トンネルのフォームでは **内蔵HTTPプロキシ経由でブラウザーで開く**）。応答にはサブドメインを含む `tunnel_url` があり、Webインターフェースはポートの代わりにそのURLを開きます。`GET /api/v1/status` の `capabilities` に `"subdomain_tunnels": true` が表示されます。

## トラブルシューティング {#troubleshooting}

1. `rportd` が起動しない場合は、`journalctl -u rportd.service --no-pager -e` で理由を確認し、`/var/log/rport/rportd.log` も確認してください。
2. 詳しい情報を得るには、`rportd.conf` で `log_level = "debug"` を設定します。
3. Caddyの現在のルートと有効なサブドメインを一覧表示します（ソケットはサーバーの `data_dir` にあります）。

    ```bash
    curl -s http://localhost/config/apps/http/servers/srv0/routes \
      --unix-socket /var/lib/rport/caddy-admin.sock -H "host:unix" | jq
    ```
