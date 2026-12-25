---
title: "オンデマンドトンネル（必要なときだけポートを開く）"
weight: 20
slug: on-demand-tunnels
source_hash: 1feeebd4cc87b42d984cfe49fba34134f5d6378566bb04cf905243437ee89c60
---
{{< toc >}}

Procyは、[デバイスへのトンネル](/docs/remote-access/managing-tunnels/)を、要求されたときにだけ開き、アイドル状態になると閉じます。このページでは、その仕組みと、セルフホストのサーバーで必要なものを説明します。ホスト型Procyでは、設定なしですぐに使えます。クライアントをインストールして、[トンネルを作成](/docs/remote-access/managing-tunnels/)してください。

![オンデマンドトンネル：クライアントが外向きに接続して待機し、あなたがAPIでトンネルを要求すると、サーバーがポートを開いて既存の接続を通じてクライアントに伝え、あなたがそのポートに接続するとクライアントのポート22につながる](/docs/images/procy-on-demand-tunnel.svg)

## 仕組み {#how-it-works}

1. クライアントはサーバーへ外向きに接続し、その1つの接続を開いたままにします。この時点では、そのためにサーバーで開かれているポートはなく、クライアントのネットワークでも何も開かれていません。
2. WebインターフェースまたはAPIでトンネルを要求します。
3. サーバーはトンネル用の範囲からポートを開き、既存の接続を通じて、デバイス上（またはデバイスから到達できるホスト上）のどのポートに転送するかをクライアントに伝えます。
4. サーバーポートに接続します。通過できるのは、トンネルのアクセスリストにあるアドレスだけです。
5. トンネルがタイムアウト（既定では5分）の間アイドル状態だった場合、または決められた有効期間が終わった場合、サーバーはトンネルを閉じ、ポートは再び空きになります。

クライアントが起動時に開くトンネル（`rport.conf` の `remotes`）と比べて、オンデマンドトンネルは、誰もデバイスで作業していない間は何も公開せず、接続できる相手を毎回選べます。

デバイスへのトンネルはどれも公開ポートなので、組織の[公開ポート](/docs/remote-access/managing-tunnels/#public-ports-in-your-organization)の設定に従います。ポートがオフの場合、サーバーはポートを開かず、`ERR_CODE_PUBLIC_PORTS_OFF` を返します。IPリストが必須の場合は、すべてのトンネルにリストが必要で、各エントリーはIPv4では/8、IPv6では/32より広くできません（`ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED`、`ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE`）。トンネルのリストを変更すると、許可されなくなったアドレスからの開いている接続は終了します。[`procy forward`](/docs/remote-access/connecting-with-procy/) なら、公開ポートなしでデバイスのTCPポートに接続できます。UDPには公開ポートが必要です。

## セルフホストのサーバーで必要なもの {#what-a-self-hosted-server-needs}

**セルフホストのみ。**

* **API。** トンネルはAPIを通じて要求されるため、`rportd.conf` で `[api] address` を設定する必要があります（Webインターフェースも同じAPIを使います）。[クイックスタート](/docs/self-hosting/quick-start/)と[Webインターフェース](/docs/self-hosting/web-ui/)を参照してください。
* **トンネル用のポート範囲。** 作業する場所からクライアントに到達できる範囲が必要です。範囲は `[server]` の `used_ports` で設定し（既定は `20000-30000`）、`excluded_ports` でその範囲からポートを除外します（既定は `1-1024`）。接続元のアドレスに対して、サーバーのファイアウォールでその範囲を開いてください。
* **トンネル用のホスト。** APIが生のTCPを通せないリバースプロキシの背後にある場合に必要です。`[server] tunnel_host` に、`rportd` に直接到達できる名前を設定します。トンネルのリンクと接続コマンドには、その名前が使われます。

```toml
[server]
  used_ports = ['20000-30000']
  excluded_ports = ['1-1024']
  #tunnel_host = "tunnels.procy.example.com"
```

サーバーは `curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/status | jq` で確認できます。応答には、このサーバーが提供する機能を列挙した `capabilities` オブジェクトがあります。たとえば `"port_tunnels": true` や `"http_proxy_tunnels": false` です。Webインターフェースでは、利用できない機能は表示されません。

## トンネルなしでクライアントを接続する {#connect-a-client-without-a-tunnel}

Procyのインストーラーでインストールしたクライアントは、トンネルなしで接続して待機します。クライアントを手動で設定する場合は、`rport.conf` の `remotes` を設定しないでおくか、トンネルの引数なしで起動します。

```shell
rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> procy.example.com:8080
```

クライアントは、トンネルのない接続済みの状態で表示されます。必要になったら、[トンネルの管理](/docs/remote-access/managing-tunnels/)の説明に従ってトンネルを開いてください。

## 特権ポートでAPIを動かす {#running-the-api-on-a-privileged-port}

**セルフホストのみ。** `rportd` は特権のないユーザーで動作します。そのままにしておいてください。特権のないユーザーは1024未満のポートを開けませんが、`rportd` のバイナリにそのための権限（ケーパビリティ）を与えることができます。

```shell
sudo setcap CAP_NET_BIND_SERVICE=+eip /usr/local/bin/rportd
```

これで、APIのアドレスに `0.0.0.0:443` を使えます。`rportd` のバイナリが変わるたびに、たとえば更新のたびに、このコマンドを再実行してください。
