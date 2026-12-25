---
title: "ブラウザーでRDPトンネルを使う（Guacamole）"
weight: 30
slug: rdp-proxy
source_hash: 598a7d12fad82e32bdd12b6815da679826d69bb3c426b8cea215a652afc6290a
---
{{< toc >}}

**セルフホストのみ。** セルフホストのProcyサーバーでは、Windowsのリモートデスクトップをブラウザーに表示できるため、RDPクライアントは不要です。ホスト型Procyや、この設定のないサーバーでは、代わりにRDPトンネルを開いて任意のRDPクライアントで接続してください（[トンネルの管理](/docs/remote-access/managing-tunnels/#connect)を参照）。

{{< hint type=tip >}}
より新しい[ブラウザーでのリモートデスクトップ](/docs/remote-access/remote-desktop/)は、トンネルもログインページも不要で、保存された認証情報でサインインし、マシンの証明書を確認します。トンネルが必要な場合を除き、こちらを使ってください。両方を1台のサーバーに設定することもできます。
{{< /hint >}}

{{< hint type=note >}}
この機能はサーバーでポートを開くため、組織の[公開ポート](/docs/hosted/organizations/#public-ports)の設定に従います。公開ポートがオフの場合は使えません。[ブラウザーでのリモートデスクトップ](/docs/remote-access/remote-desktop/)はどちらの場合でも動作します。
{{< /hint >}}

## 仕組み {#how-it-works}

サーバーはデバイスへのRDPトンネルを開き、その前段にHTTPSプロキシを置きます。プロキシのアドレスを開くと、サーバーが小さなログインページ（ユーザー名、パスワード、ドメイン、セキュリティ、キーボード）を表示します。サインインすると、ブラウザーはWebSocketでサーバーと通信し、サーバーはApache Guacamoleのプロキシデーモン `guacd` を通じてRDPポートに接続します。

{{< mermaid class="text-center">}}
flowchart LR
  0[ブラウザー] -->|HTTPS、WebSocket| 1[Procyサーバー] --> 2[guacd] --> 3[RDPトンネル] --> 4[Procyクライアント] --> 5[WindowsのRDP]
{{< /mermaid >}}

## 前提条件 {#prerequisites}

* [HTTPSトンネルプロキシ](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages): `[server]` の `tunnel_proxy_cert_file` と `tunnel_proxy_key_file`。
* `rportd` から到達できる場所で動作している `guacd`（1.4.x）。Guacamoleを完全にインストールする必要はなく、デーモンだけで十分です。デーモンに設定は必要ありません。

## guacdをインストールする {#install-guacd}

次のいずれかを選びます。

* ディストリビューションに `guacd` パッケージがあれば、それをインストールします。
* [Guacamoleのインストールガイド](https://guacamole.apache.org/doc/gug/installing-guacamole.html)の説明に従って、Guacamoleサーバーをソースからビルドします。
* Dockerで動かします。`rportd` が `127.0.0.1` で開くトンネルに到達できるよう、ホストネットワークを使います。

  ```shell
  docker run -d --name=guacd --net=host --restart unless-stopped lscr.io/linuxserver/guacd
  ```

## サーバーを設定する {#configure-the-server}

`rportd.conf` の `[server]` セクションで `rportd` に `guacd` の場所を指定し、`rportd` を再起動します。

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
  guacd_address = "127.0.0.1:4822"
```

すると、`GET /api/v1/status` の `capabilities` に `"browser_rdp": true` が表示されます。

## デスクトップを開く {#open-a-desktop}

スキーム `rdp` で、プロキシを有効にしてトンネルを作成します。

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=3389 \
  -d scheme=rdp \
  -d http_proxy=1 \
  -d acl=203.0.113.7 | jq
```

`https://procy.example.com:<lport>/`（[サブドメイン](/docs/remote-access/tunnels-on-subdomains/)を使う場合は応答の `tunnel_url`）を開き、Windowsのアカウントでサインインします。

ログインページには、クエリパラメーターで値をあらかじめ入力できます。たとえば `/?username=Administrator&width=1280&height=800&security=nla&keyboard=en-us-qwerty` です。パスワードはこの方法では渡せません。

`username`
: サインインに使うアカウント。

`width`、`height`
: 画面サイズ（ピクセル）。既定は1024 × 768。

`security`
: `any`、`nla`、`nla-ext`、`tls`、`vmconnect`、`rdp` のいずれか。Windowsでは通常 `nla` を使います。[Guacamoleのドキュメント](https://guacamole.apache.org/doc/gug/configuring-guacamole.html#authentication-and-security)を参照してください。

`keyboard`
: *お使いの* キーボードの配列。`en-us-qwerty`、`en-gb-qwerty`、`de-de-qwertz`、`de-ch-qwertz`、`fr-fr-azerty`、`fr-be-azerty`、`fr-ch-qwertz`、`it-it-qwerty`、`es-es-qwerty`、`es-latam-qwerty`、`pt-br-qwerty`、`hu-hu-qwertz`、`ja-jp-qwerty`、`no-no-qwerty`、`sv-se-qwerty`、`tr-tr-qwerty` のいずれか。
