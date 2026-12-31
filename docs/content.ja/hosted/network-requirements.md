---
title: "ネットワーク要件：ファイアウォールとプロキシで許可する通信"
weight: 60
slug: network-requirements
source_hash: 7f59239a2a6d1921228f3b74918d8efec93ae3f7e55a4928eb04472dc025a9f3
---
{{< toc >}}

このページでは、`procy.sh` のホスト型Procyを使うために、ファイアウォール、プロキシ、許可リストで通す必要がある通信を示します。デバイスや利用者がいる拠点のIT管理者・ネットワーク管理者向けです。自分でProcyサーバーを運用している場合も、自分のサーバーの名前とポートに置き換えれば同じルールが当てはまります。

通信はすべてネットワークからの **外向き** です。Procyのために、あなたの側で受信ポートやポートフォワーディングを用意する必要はありません。デバイスが外向きに接続し、その接続を維持します。唯一の例外は任意のものです。[直接接続](/docs/devices/direct-connections/)のために、制限の厳しいルーターがある拠点では、UDPポート1つをデバイスに転送できます。

## デバイス（Procyクライアント） {#devices-the-procy-client}

クライアントを動かす各デバイスには、次の通信が必要です。

| 宛先 | ポート | 用途 |
| --- | --- | --- |
| `connect.procy.sh` | TCP 80（または443） | デバイスとProcyの接続（長時間維持されるWebSocket）。 |
| `us-central1.connect.procy.sh` | TCP 80 | リージョンのフォールバック。`connect.procy.sh` に到達できない場合に使用（フォールバックサーバーとして設定した場合）。 |
| `us-east1.connect.procy.sh` | TCP 80 | リージョンのフォールバック（フォールバックサーバーとして設定した場合）。 |
| `procy.sh` | TCP 443 | クライアントのインストールと更新（`https://procy.sh/downloads/...`）、およびペアリング。 |

インストール中、LinuxとWindowsのインストーラーは、デバイスの市区町村と国を[ラベル](/docs/devices/attributes/)として設定するために `ip-api.com`（TCP 80）にも問い合わせます。これに失敗しても、デバイスに所在地のラベルが付かないだけです。

**ポート80と443：** クライアントは通常 `connect.procy.sh:80` に接続します。外向きにHTTPSしか許可されていない環境では、クライアントの接続先サーバーを `https://connect.procy.sh`（ポート443）に設定してください。どちらの場合もクライアントはサーバー自身の鍵のフィンガープリントを確認するので、実際にはポート80の安全性が劣ることはありません。

**WebプロキシとTLSインスペクション：** 接続はWebSocketです。プロキシはWebSocketへのHTTP `Upgrade`
を許可し、長時間の接続を切断しないようにする必要があります。切断されてもクライアントは自動的に再接続しますが、切断のたびに実行中のセッションは失われます。プロキシでTLSインスペクションを行っている場合は、`connect.procy.sh` を対象外にするか、ポート80を使用してください。

### クラウドストレージ {#cloud-storage}

[コピーやクラウドドライブ](/docs/remote-access/cloud-storage/)を持つデバイスは、自分でGoogleに接続します。ファイルの内容は、Procyを経由せず、デバイスとバケットの間で直接やり取りされます。

| 宛先 | ポート | 用途 |
| --- | --- | --- |
| `storage.googleapis.com` | TCP 443 | バケットの読み書き。 |
| `oauth2.googleapis.com` | TCP 443 | デバイス自身のアクセスを使う保存先で、キーファイルまたはgcloudの認証情報でサインインする場合のみ。 |
| `169.254.169.254` | TCP 80 | 自身のサービスアカウントを使うGoogle Cloud VMの場合のみ（メタデータサーバー。プロキシは経由しません）。 |
| 共有ドライブのファイルサーバー | TCP 445 | Procyに保存された共有ドライブのコピーで、デバイスがSMBで読み取る場合のみ。 |

コピーは、クライアントにプロキシ設定（`[client] proxy`）があればそれを経由します。プロキシでTLSインスペクションを行っている場合は、`storage.googleapis.com` を対象外にしてください。

## WebインターフェースとProcyを使う人 {#people-using-the-web-interface-and-procy}

デバイスを管理する人のコンピューターには、次の通信が必要です。

| 宛先 | ポート | 用途 |
| --- | --- | --- |
| `procy.sh` | TCP 443 | Webインターフェース、API、このドキュメント、`procy` コマンド。 |
| `accounts.google.com` | TCP 443 | Googleでサインインする場合のみ。 |
| `login.microsoftonline.com` | TCP 443 | Microsoftでサインインする場合のみ。 |
| `usc1-1.connect.procy.sh`、`use1-1.connect.procy.sh` | TCP 20000–30000 | ポートトンネルの場合のみ（後述）。 |
| `storage.googleapis.com` | TCP 443 | [共有ストレージ](/docs/remote-access/shared-storage/)をドライブとして使う場合（`procy mount shared`）のみ。ファイルはコンピューターとGoogleの間で直接やり取りされます。 |

Webインターフェースと [`procy` コマンド](/docs/remote-access/connecting-with-procy/)（`procy forward`、`procy connect`、`procy ssh`、`scp`、`rsync`、`sshfs`、`rdp`）に必要なのは外向きのポート443だけです。WebSocketを許可するHTTPSプロキシ経由でも動作します。[プロキシ](/docs/remote-access/connecting-with-procy/#proxies)をご覧ください。

ポート20000～30000が必要なのは[ポートトンネル](/docs/remote-access/managing-tunnels/)の場合だけです。トンネルは、デバイスが接続しているサーバー上の、この範囲のいずれかのポートで開きます。どのポートかはトンネルのリンクでわかります。トンネルを開くときに、アクセスを自分のアドレスだけに制限できます（トンネルのアクセスリスト）。機密性の高いものには必ず制限をかけてください。

組織で[公開ポート](/docs/hosted/organizations/#public-ports)がオフになっている場合、この範囲は誰にも必要ありません。ポートトンネルは使われず、すべての通信がポート443を通ります。デバイスへのUDP通信だけは、ポートトンネルが必要です。

ここで説明したのは利用者のコンピューターについてです。デバイス自体は、[前述](#devices-the-procy-client)のとおりポート80または443で接続します。

## 直接接続 {#direct-connections}

[直接接続](/docs/devices/direct-connections/)は、2台のデバイスの間、または利用者のコンピューターやブラウザーとデバイスの間を、Procyを経由せずに直接つなぎます。直接接続は任意で、組織の管理者がトンネルや `procy` に対して有効にしない限りオフです。有効にした場合、両端には次の外向きの通信も必要です。

| 宛先 | ポート | 用途 |
| --- | --- | --- |
| `us-central1.connect.procy.sh`、`us-east1.connect.procy.sh` | UDP 3478 | 自分の外部アドレスの確認（STUN）。データは運びません。 |
| 相手側の端末、つまり任意のアドレス | UDP、任意のポート | 接続そのもの。エンドツーエンドで暗号化されます。 |

これが許可されていない場所や、両端のルーターの制限が厳しい場合は、UDPポート1つを[デバイスに転送](/docs/devices/direct-connections/#forward-a-port)できます。直接の経路がなくても、デバイス間トンネルと `procy` はこれまでどおりProcyを経由できます。

## ファイアウォールでIPアドレスしか許可できない場合 {#if-your-firewall-allows-ip-addresses-only}

できればホスト名でルールを設定してください。Procyがリージョンを追加するとアドレスが変わる可能性があります。機器がアドレスでしか許可できない場合、現在のアドレスは次のとおりです。

| 名前 | アドレス |
| --- | --- |
| `connect.procy.sh`、`procy.sh` | `34.149.36.189`（Googleのグローバルロードバランサー。全世界で1つのアドレス） |
| `us-central1.connect.procy.sh`、`usc1-1.connect.procy.sh` | `35.232.37.46` |
| `us-east1.connect.procy.sh`、`use1-1.connect.procy.sh` | `34.26.223.147` |

これらのアドレスは固定です。ファイアウォールを変更した後にデバイスが接続できなくなった場合は、このページを確認してください。

## Procyからのメール {#email-from-procy}

登録、招待、通知のメールは、Google Workspaceを通じて `procy@procy.sh` から送信されます（`procy.sh` にはSPF、DKIM、DMARCを設定済みです）。メールフィルターで保留される場合は、この送信元を許可してください。お問い合わせは
[support@procy.sh](mailto:support@procy.sh) へ、セキュリティに関する報告は [security@procy.sh](mailto:security@procy.sh) へお送りください。

## デバイスから確認する {#checking-from-a-device}

デバイスのネットワークから次を実行します。

```sh
# Linux / macOS：404が返れば接続できています（サーバーは通常のWebリクエストに404で応答します）。
curl -s -o /dev/null -w '%{http_code}\n' http://connect.procy.sh/
curl -s -o /dev/null -w '%{http_code}\n' https://connect.procy.sh/
```

```powershell
# Windows
Test-NetConnection connect.procy.sh -Port 80
Test-NetConnection connect.procy.sh -Port 443
```

他のWebサイトには接続できるのにこれらが失敗する場合は、ファイアウォールかプロキシがProcyをブロックしています。上記の宛先を許可してください。
