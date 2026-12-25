---
title: "外部IPアドレス：デバイスのパブリックIPを表示する"
weight: 80
slug: "ip-address-determination"
source_hash: 5257d5068a329c2a481f3315eb535cdfba2bc6f726e30d0179717e3c77c7b19f
---
{{< toc >}}

Procyは、各デバイスがインターネット上で使っているパブリックなIPv4アドレスとIPv6アドレスを表示できます。クライアントは、外部の「what is my IP」サービスに問い合わせてアドレスを調べます。この方法は、ホスト型Procyのようにサーバーがロードバランサーやリバースプロキシの背後にあり、プロキシのアドレスしか見えない場合でも機能します。ホスト型Procyとセルフホストのサーバーの両方に当てはまります。

プライバシーのため、この機能は既定でオフです。

- 余分な通信が多少発生します。
- 問い合わせ先のサービスがリクエストを記録し、デバイスの所在地を知る可能性があります。クライアントはユーザーエージェントを送らないので、リクエストからすぐにProcyだとわかることはありません。

## 有効にする {#turn-it-on}

`rport.conf` の `[client]` セクションで `ip_api_url` を設定し、クライアントを再起動します。

```toml
[client]
  ip_api_url = "https://api.seeip.org/jsonip"
  ## 確認する間隔（分）。既定値は30。
  #ip_refresh_min = 30
```

アドレスは、APIのデバイスのデータに `ext_ip_addresses` として表示されます。Webインターフェースにはまだ表示されません。

## 使えるサービス {#which-services-work}

IPv4とIPv6の両方のリクエストに、次のようなJSONで応答するサービスであれば使えます。

```json
{"ip": "<IP ADDRESS>"}
```

応答に含まれるほかのフィールドは無視されます。次のサービスは動作が確認されています。

- `https://api.seeip.org/jsonip`
- `https://api64.ipify.org?format=json`

{{< hint type=note title="IPv4とIPv6" >}}
使う前に、サービスが両方で応答することを確認してください：`curl -4 <URL>` と `curl -6 <URL>`。
{{< /hint >}}

## 独自のサービスを運用する {#run-your-own-service}

公開サービスは、なくなったり、リクエストが多すぎるとブロックしたりすることがあります。どちらも避けるには、任意のWebサーバーで独自のサービスを運用します。必要なのは次のPHPスクリプトだけです。

```php
<?php
header('Content-Type: application/json; charset=utf-8');
echo json_encode(['ip' => $_SERVER['REMOTE_ADDR']]);
```

HTTPベーシック認証で保護するには、URLにユーザー名とパスワードを含めます：`ip_api_url = "https://user:password@ip.example.com"`。
