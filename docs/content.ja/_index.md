---
title: Procy：VPN不要のリモートアクセスとデバイス管理
draft: false
source_hash: 40a664ca5bad42d86650a2490fe423f79187cfe8dfc335f6a84bc463ed239e2b
---

![Procy：ファイアウォールの下をくぐって安全なトンネルをサーバーまで通す賢いアライグマ](/docs/images/procy-hero.svg)

Procyを使うと、VPNや踏み台サーバー、ポートフォワーディングなしで、サーバー、ルーター、ワークステーションにリモートアクセスして管理できます。各デバイスで動く小さなクライアント（`rport`）がProcyサーバー（`rportd`）へ外向きに接続し、その接続を維持します。この接続を通じて、デバイス群の状態を確認し、コマンドやスクリプトを実行し、ジョブをスケジュールし、ブラウザーからSSH、リモートデスクトップ、Webのトンネルを開き、共有のシークレットを保管庫に保存できます。

![Procyのしくみ：管理者とユーザーはHTTPSでProcyサーバーにアクセスし、プライベートネットワーク上のクライアントはファイアウォール越しにサーバーへ外向きに接続します。トンネルはその接続の上を通ります](/docs/images/procy-principle.svg)

接続はすべてデバイス側から始まります。デバイスのネットワーク上で、外部からの着信接続を受け付ける必要があるものは何もありません。利用者はWebサイトまたは [`procy`](/docs/api-and-cli/cli/) コマンドからProcyにサインインしてデバイスにアクセスするので、インターネットにポートを開く必要はありません。トンネルで2台のデバイスを直接つなぐこともできます。たとえば、別々の拠点にある倉庫の端末とERPサーバーをつなぐといった使い方です。

**2026年12月の新機能：** サインインを通じた接続が標準になり、組織ごとの公開ポート設定、デバイス間のトンネル、すべてのシステムで使える1つの `procy` プログラムが加わりました。詳しくは[新機能](/docs/whats-new/)をご覧ください。

## 利用方法を選ぶ {#choose-your-path}

**ホスト型Procy。** サーバーの運用は、私たちが [procy.sh](https://procy.sh) で行います。GoogleまたはMicrosoftで登録すれば無料トライアルが始まり、数分でチームを招待してデバイスを追加できます。
{{< button relref="/hosted/getting-started" >}}procy.shを使い始める{{< /button >}}

**セルフホスト。** 同じオープンソースのサーバーを自分のマシンで動かします。データベースはSQLiteまたはPostgresで、必要なら複数のノードで運用できます。
{{< button relref="/self-hosting/quick-start" >}}セルフホストのクイックスタート{{< /button >}}

どちらも同じソフトウェアで動いています。ほとんどのページは両方に当てはまります。一方にしか当てはまらないページやセクションには、冒頭にその旨を記載しています。

## このドキュメントの内容 {#whats-in-these-docs}

| セクション | 扱う内容 |
| --- | --- |
| [ホスト型Procy](/docs/hosted/) | 登録、組織、メンバー、権限、請求、procy.sh用のファイアウォールルール。 |
| [デバイス](/docs/devices/) | クライアントのインストールとペアリング、デバイスにアクセスできる人、デバイスグループ、タグとラベル、アップデートの状況、モニタリング。 |
| [トンネルとリモートアクセス](/docs/remote-access/) | SSH、RDP、VNC、Webのトンネル（オンデマンドまたは常設）と、ブラウザー用プロキシ。 |
| [コマンドと自動化](/docs/automation/) | コマンド、スクリプトとスクリプトライブラリ、スケジュール、ファイル送信、保管庫。 |
| [APIとCLI](/docs/api-and-cli/) | APIトークンと認証、REST API、`procy` コマンドライン。 |
| [セルフホスト](/docs/self-hosting/) | 自前のサーバーのインストール、保護、スケールアウト：HTTPS、Postgres、GoogleまたはMicrosoftでのサインイン、2要素認証。 |

REST APIについては[APIリファレンス](/docs/api/)で説明しています。

{{< hint type=note >}}
プログラム、パッケージ、設定ファイルは現在も `rport` の名前を使っています：`rportd`（サーバー）、`rport`（クライアント）、`/etc/rport/rportd.conf`、`/etc/rport/rport.conf`。
{{< /hint >}}

## ヘルプとフィードバック {#help-and-feedback}

- **バグ報告と機能リクエスト：** GitHubで[Issueを作成](https://github.com/pohcee/procy-server/issues)してください。
- **質問と雑談：** [ProcyのDiscord](https://discord.gg/uyTU7WkCrx)に参加してください。
- **ホスト型Procyのサポート：** [support@procy.sh](mailto:support@procy.sh)。
- **セキュリティに関する報告：** [security@procy.sh](mailto:security@procy.sh)。公開のIssueは作成しないでください。

## なぜProcyという名前なのか {#why-procy}

どのプロジェクトにもマスコットが必要です。私たちのマスコットはアライグマです。手先が器用で、夜に活動し、本来入れないはずの場所に入り込むのがとても得意です。それこそがリモートトンネルの仕事です。

最初の候補は **Cannie** でした。英語の *canny*（抜け目のない）のように聞こえ、まさにアライグマそのものです。さらに *can*、つまりどのアライグマも開け方を知っているゴミ箱（garbage can）にも聞こえます。残念ながら、インターネットの半分が同じことを思いついていました。

そこでラテン語に目を向けました。アライグマの属名は *Procyon* で、*callidus* は「賢い」「巧みな」という意味です。合わせて ***Procyon callidus***、賢いアライグマです。おまけに、プロキオン（Procyon）はこいぬ座（*Canis Minor*）で最も明るい星でもあるので、Cannieの面影が少しだけ夜空に残っています。

*Procyon callidus* では長すぎるので、**Procy**（「プロシー」と発音します）になりました。*proxy*（プロキシ）によく似た響きですが、トンネルとリモートアクセスのツールにとって、これはバグではなく機能だと考えることにしました。

## ライセンスとクレジット {#license-and-credits}

Procyは[GNU Affero General Public License v3.0](https://github.com/pohcee/procy-server/blob/main/LICENSE)（AGPL-3.0-only）のもとで公開されているオープンソースソフトウェアです。改変したバージョンをネットワークサービスとして運用する場合は、そのサービスの利用者にソースコードを提供する必要があります。

Procyは、オープンソースのrportおよびOpenRPortプロジェクトを引き継いでいます。それらのコードはMITライセンスのもとで公開されており、元のライセンス条件に従って含まれています。ライセンス表示は[LICENSES/MIT-rport-openrport.txt](https://github.com/pohcee/procy-server/blob/main/LICENSES/MIT-rport-openrport.txt)にあり、詳細は[NOTICE](https://github.com/pohcee/procy-server/blob/main/NOTICE)ファイルに記載しています。トンネルの土台を築いてくれた[jpillora/chisel](https://github.com/jpillora/chisel)に感謝します。
