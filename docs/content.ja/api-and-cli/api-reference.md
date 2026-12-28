---
title: "APIリファレンス：Procy REST API"
weight: 30
slug: api-reference
source_hash: fb07f91e4f08aaca48907d9d4b36ea4b127db108f9731ab6e0870ef61738603e
---

Webインターフェースが行うことはすべてProcyのREST APIを通じて行われるので、同じことを自動化できます。エンドポイント、パラメーター、レスポンスの完全なリファレンスは、OpenAPIの記述から生成されています。

{{< button href="/docs/api/" >}}APIリファレンスを開く{{< /button >}}

## 基本 {#basics}

**ベースURL**
: ホスト型Procyでは `https://procy.sh/api/v1`。セルフホストのサーバーでは `https://<your server>/api/v1`。

**認証**
: ユーザー名と[APIトークン](/docs/api-and-cli/api-authentication/)によるHTTPベーシック認証。ホスト型Procyでは、ユーザー名はサインインに使うメールアドレスです。トークンは、それを作成した組織で動作します。

**形式**
: リクエストとレスポンスはJSONです。ただし、ファイルのアップロードはマルチパートフォームです。結果は `data` に入り、一覧には `meta.count` も含まれます。エラーは `errors` にリストとして入り、それぞれに `code`、`title`、`detail` があります。

**一覧**
: ほとんどの一覧のエンドポイントは、`sort=<field>`（降順は `-<field>`）、`filter[<field>]=<value>`（カンマ区切りで値を並べると、いずれかに一致するものを返します）、`page[limit]` / `page[offset]`
を受け付けます。curlでは、角かっこがそのまま送られるように `-g` を指定してください。

**リアルタイム出力**
: コマンド、スクリプト、ライブラリの項目、アップロードには、`/api/v1/ws/` の下にWebSocketのエンドポイントもあり、デバイスから報告されるたびに結果をストリーミングします。

**制限**
: リクエストの本文は、既定で10 KB（ファイルのアップロードは10 MB）に制限されています。サインインに何度か失敗すると、サーバーはしばらくの間 `429` を返します。

```shell
curl -s -u 'you@example.com:<api-token>' https://procy.sh/api/v1/clients | jq '.data[].name'
```

## どこから始めるか {#where-to-start}

| 作業 | ガイド |
| --- | --- |
| トンネルを開く、一覧表示する、閉じる | [トンネルの管理](/docs/remote-access/managing-tunnels/#manage-tunnels-through-the-api) |
| デバイスでコマンドを実行する | [コマンドの実行](/docs/automation/command-execution/#run-through-the-api) |
| ライブラリの項目とスクリプト | [スクリプトとライブラリ](/docs/automation/scripts/#library-entries-through-the-api) |
| スケジュール | [スケジュール](/docs/automation/schedules/#schedules-through-the-api) |
| ファイルを送る | [ファイルの送信](/docs/automation/file-reception/#send-a-file-through-the-api) |
| 保管庫の項目 | [保管庫](/docs/automation/vault/#use-the-vault-through-the-api) |
| クラウドストレージへのコピーとクラウドドライブ | [クラウドストレージ](/docs/remote-access/cloud-storage/#through-the-api) |
| デバイスのバックアップ | [バックアップ](/docs/devices/backups/#through-the-api) |
| 共有ストレージと、運用者が有効にする機能のリクエスト | [共有ストレージ](/docs/remote-access/shared-storage/#through-the-api) |
| シェルから | [procy-cli](/docs/api-and-cli/cli/) |
