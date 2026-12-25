---
title: "ブラウザーでVNCを使う（noVNC）"
weight: 40
slug: novnc-proxy
source_hash: 77cbd222d0900703ae9997527c7fa1533ebeb43ad1e0392960505dba391b3eb5
---
{{< toc >}}

**セルフホストのみ。** セルフホストのProcyサーバーでは、[noVNC](https://novnc.com/)を使ってVNCデスクトップをブラウザーに表示できます。VNCビューアーは不要で、セッションは暗号化されないVNCプロトコルではなくHTTPSで送られます。ホスト型Procyや、この設定のないサーバーでは、VNCトンネルを開いてVNCビューアーを使ってください（[トンネルの管理](/docs/remote-access/managing-tunnels/#connect)を参照）。

{{< hint type=note >}}
この機能はサーバーでポートを開くため、組織の[公開ポート](/docs/hosted/organizations/#public-ports)の設定に従います。公開ポートがオフの場合は使えません。代わりに[ブラウザーでのリモートデスクトップ](/docs/remote-access/remote-desktop/)か、`procy forward` とVNCビューアーを使ってください。
{{< /hint >}}

## 仕組み {#how-it-works}

サーバーはデバイスのVNCポートへのトンネルを開き、それをlocalhostだけで利用できるようにします。その前段で、サーバーのHTTPSプロキシが、トンネルのサーバーポートでnoVNCアプリを提供し、VNCの通信をWebSocketで中継します。そのアドレスをブラウザーで開くと、セッションが始まります。

## 前提条件 {#prerequisites}

* [HTTPSトンネルプロキシ](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages): `[server]` の `tunnel_proxy_cert_file` と `tunnel_proxy_key_file`。
* サーバーのファイルシステム上のnoVNCアプリ。ProcyはnoVNC 1.3.0で動作確認されています。

## noVNCをインストールする {#install-novnc}

noVNCをダウンロードし、`rportd` が読み取れる場所に展開します。たとえば次のようにします。

```shell
cd /tmp
curl -LO https://github.com/novnc/noVNC/archive/refs/tags/v1.3.0.zip
sudo unzip -d /var/lib/rport v1.3.0.zip
rm -f v1.3.0.zip
```

これで、アプリが `/var/lib/rport/noVNC-1.3.0` に置かれます。

## サーバーを設定する {#configure-the-server}

`rportd.conf` の `[server]` セクションで `novnc_root` にそのディレクトリを指定し、`rportd` を再起動します。

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
  novnc_root = "/var/lib/rport/noVNC-1.3.0"
```

すると、`GET /api/v1/status` の `capabilities` に `"browser_vnc": true` が表示されます。

## デスクトップを開く {#open-a-desktop}

スキーム `vnc` で、プロキシを有効にしてトンネルを作成します。

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=5900 \
  -d scheme=vnc \
  -d http_proxy=1 \
  -d acl=203.0.113.7 | jq
```

`https://procy.example.com:<lport>/`（[サブドメイン](/docs/remote-access/tunnels-on-subdomains/)を使う場合は応答の `tunnel_url`）を開き、デバイスのVNCパスワードを入力します。
