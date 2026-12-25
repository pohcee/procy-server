---
title: "procy.shを使い始める：登録から最初のデバイス接続まで"
weight: 10
slug: getting-started
source_hash: d55d6808fbcfa38dc04c19e1ee9648648cbf59bcbb035b64f40d0108bb19d713
---
{{< toc >}}

このページでは、[procy.sh](https://procy.sh) のホスト型Procyで、何もない状態から最初のデバイスを接続するまでを説明します。登録し、組織の審査を待ち、デバイスを追加して、チームを招待します。自分でサーバーを運用する場合は、代わりに[セルフホストのクイックスタート](/docs/self-hosting/quick-start/)から始めてください。

{{< hint type=note title="プレビュー" >}}
ホスト型Procyはプレビュー版です。機能やプランは変更される可能性があります。
{{< /hint >}}

## 1. 登録する {#1-sign-up}

1. [procy.sh](https://procy.sh) を開き、**無料トライアルを開始** を選びます。
2. **組織名** を入力します。通常は会社名やチーム名です。
3. **Googleで続行** または **Microsoftで続行** を選びます。メールアドレスはプロバイダーが確認するので、通常は確認メールは送信されません。GoogleはGmailとGoogle Workspaceのアドレスで、Microsoftは職場または学校のアカウントで利用できます。

あなたが組織の最初の管理者になります。どの組織も無料トライアルから始まり、開始時に支払い方法は必要ありません。トライアル終了後どうなるかは[請求と使用量](/docs/hosted/billing-and-usage/)をご覧ください。

{{< hint type=note >}}
新しい組織では[シングルサインオンが必須](/docs/hosted/organizations/#require-single-sign-on)です。メンバーはGoogleまたはMicrosoftでサインインし、Procyのパスワードを持つ人はいません。

Microsoftの場合：

- 個人用Microsoftアカウント（outlook.comやhotmail.comのアドレスなど）は使用できません。
- 組織のMicrosoft管理者が先にProcyを承認する必要がある場合があります。その場合は、管理者に送るためのリンクがページに表示されます。
- Microsoftがアドレスを保証しない場合は、確認のためにProcyからコードをメールでお送りします。
{{< /hint >}}

## 2. 審査を待つ {#2-wait-for-the-review}

新しい組織はすべて、開設前に担当者が確認します。これによりサービスの不正利用を防いでいます。組織の準備ができたらメールでお知らせします。それまでは組織にサインインできません。

メールが届いたら [procy.sh](https://procy.sh) を開いて **サインイン** を選び、登録したときと同じ方法でサインインします。

## 3. 最初のデバイスを追加する {#3-add-your-first-device}

始める前に、デバイスからProcyに接続できることを確認してください。通信はすべて外向きですが、厳しいファイアウォールやプロキシでは[ネットワーク要件](/docs/hosted/network-requirements/)のルールが必要になる場合があります。

1. Webインターフェースで **デバイス** を開き、**デバイスを追加** を選びます。
2. 生成されたIDとパスワードをそのまま使うか、わかりやすいIDを入力して確定します。
3. **クライアントをインストール** ダイアログが開きます。接続URLは `https://connect.procy.sh` のままにし、必要なインストーラーのオプションを選びます。[インストーラーのオプション](/docs/devices/install-and-run-a-client/#installer-options)をご覧ください。
4. LinuxまたはWindows用のコマンドをコピーしてデバイスで実行します。Linuxではrootとして、WindowsではPowerShellを管理者として実行します。

数秒後、デバイスが **デバイス** ページに表示されます。デバイスを選ぶと、詳細を確認したり、コマンドを実行したり、トンネルを開いたりできます。

インストールコマンドには、1時間で期限切れになる使い捨てのコードが含まれています。期限が切れた場合は、**設定 → デバイス認証情報** を開き、デバイスのIDを探して、操作メニューの **クライアントをインストール** を選ぶと新しいコマンドが表示されます。macOSなど、インストーラーが対応していないシステムについては[Procyクライアントのインストールと実行](/docs/devices/install-and-run-a-client/)をご覧ください。

## 4. チームを招待する {#4-invite-your-team}

1. **設定 → ユーザー** を開き、**メンバーを招待** を選びます。
2. 相手のメールアドレスを入力し、[ユーザーグループ](/docs/hosted/permissions-model/)を選びます。**管理者** グループのメンバーはすべての操作ができます。それ以外の人には、必要な権限だけを与えるグループを割り当ててください。
3. [procy.sh](https://procy.sh) でサインインするよう相手に伝えます。

すでにProcyのアカウントを持っている人には、サインインした後に承諾できる招待が届きます。新しいアドレスの場合は、すぐにアカウントが作成されます。詳しくは[組織とメンバー](/docs/hosted/organizations/)をご覧ください。

## 次のステップ {#next-steps}

- デバイスをグループにまとめ、アクセスできる人を管理する：[デバイスにアクセスできる人](/docs/devices/who-can-reach-a-device/)、[デバイスグループ](/docs/devices/client-groups/)、[権限モデル](/docs/hosted/permissions-model/)。
- デバイス上のSSH、リモートデスクトップ、Webページにアクセスする：[トンネルの管理](/docs/remote-access/managing-tunnels/)。
- 多数のデバイスで一度にコマンドを実行する：[コマンドの実行](/docs/automation/command-execution/)。
- スクリプトからProcyを自動化する：[API認証](/docs/api-and-cli/api-authentication/)。
