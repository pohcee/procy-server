---
title: "Erste Schritte mit procy.sh"
weight: 10
slug: getting-started
source_hash: d55d6808fbcfa38dc04c19e1ee9648648cbf59bcbb035b64f40d0108bb19d713
---
{{< toc >}}

Diese Seite führt Sie beim gehosteten Procy auf [procy.sh](https://procy.sh) von null bis zum ersten verbundenen Gerät:
registrieren, auf die Prüfung Ihrer Organisation warten, ein Gerät hinzufügen und Ihr Team einladen. Wenn Sie einen eigenen
Server betreiben, beginnen Sie stattdessen mit dem [Schnellstart für das Selbsthosting](/docs/self-hosting/quick-start/).

{{< hint type=note title="Vorschau" >}}
Gehostetes Procy befindet sich in der Vorschauphase. Funktionen und Tarife können sich ändern.
{{< /hint >}}

## 1. Registrieren {#1-sign-up}

1. Öffnen Sie [procy.sh](https://procy.sh) und wählen Sie **Kostenlos testen**.
2. Geben Sie unter **Name der Organisation** den Namen ein. In der Regel ist das Ihr Unternehmen oder Ihr Team.
3. Wählen Sie **Weiter mit Google** oder **Weiter mit Microsoft**. Der Anbieter bestätigt Ihre E-Mail-Adresse, daher
   wird in der Regel keine Bestätigungs-E-Mail verschickt. Google funktioniert mit Gmail- und Google-Workspace-Adressen,
   Microsoft mit Geschäfts-, Schul- oder Unikonten.

Sie werden der erste Administrator der Organisation. Jede Organisation beginnt mit einer kostenlosen Testphase, und für
den Start ist kein Zahlungsmittel nötig. Was nach dem Ende der Testphase geschieht, steht unter
[Abrechnung und Nutzung](/docs/hosted/billing-and-usage/).

{{< hint type=note >}}
Neue Organisationen [verlangen Single Sign-On](/docs/hosted/organizations/#require-single-sign-on): Mitglieder melden sich
mit Google oder Microsoft an, und niemand in diesen Organisationen hat ein Procy-Passwort.

Mit Microsoft gilt:

- Private Microsoft-Konten (etwa Adressen bei outlook.com oder hotmail.com) können nicht verwendet werden.
- Möglicherweise muss der Microsoft-Administrator Ihrer Organisation Procy zuerst genehmigen. Die Seite zeigt dann einen
  Link an, den Sie ihm schicken können.
- Wenn Microsoft Ihre Adresse nicht bestätigt, schickt Procy Ihnen per E-Mail einen Code, mit dem Sie sie bestätigen.
{{< /hint >}}

## 2. Auf die Prüfung warten {#2-wait-for-the-review}

Jede neue Organisation wird von einem Menschen geprüft, bevor sie freigeschaltet wird. So halten wir Missbrauch vom Dienst
fern. Wir benachrichtigen Sie per E-Mail, sobald Ihre Organisation bereit ist. Bis dahin können Sie sich nicht bei ihr anmelden.

Wenn die E-Mail eingetroffen ist, öffnen Sie [procy.sh](https://procy.sh), wählen Sie **Anmelden** und melden Sie sich auf
dieselbe Weise an, wie Sie sich registriert haben.

## 3. Das erste Gerät hinzufügen {#3-add-your-first-device}

Prüfen Sie vorab, ob das Gerät Procy erreichen kann. Alle Verbindungen sind ausgehend, aber strenge Firewalls und Proxys
benötigen eventuell die Regeln unter [Netzwerkanforderungen](/docs/hosted/network-requirements/).

1. Öffnen Sie in der Weboberfläche **Geräte** und wählen Sie **Gerät hinzufügen**.
2. Übernehmen Sie die erzeugte ID und das Passwort, oder geben Sie eine ID ein, die für Sie aussagekräftig ist, und bestätigen Sie.
3. Der Dialog **Client installieren** öffnet sich. Lassen Sie die Verbindungs-URL auf `https://connect.procy.sh` und wählen
   Sie die gewünschten Installationsoptionen. Siehe [Installationsoptionen](/docs/devices/install-and-run-a-client/#installer-options).
4. Kopieren Sie den Linux- oder Windows-Befehl und führen Sie ihn auf dem Gerät aus: unter Linux als root, unter Windows in
   PowerShell als Administrator.

Nach einigen Sekunden erscheint das Gerät auf der Seite **Geräte**. Wählen Sie es aus, um seine Details zu sehen, einen
Befehl auszuführen oder einen Tunnel zu öffnen.

Der Installationsbefehl enthält einen Einmalcode, der nach einer Stunde abläuft. Ist er abgelaufen, öffnen Sie
**Einstellungen → Gerätezugangsdaten**, suchen die ID des Geräts und wählen im Aktionsmenü **Client installieren**, um
einen neuen Befehl zu erhalten. Für macOS und andere Systeme, die das Installationsprogramm nicht abdeckt, siehe
[Einen Procy-Client installieren und ausführen](/docs/devices/install-and-run-a-client/).

## 4. Das Team einladen {#4-invite-your-team}

1. Öffnen Sie **Einstellungen → Benutzer** und wählen Sie **Mitglied einladen**.
2. Geben Sie die E-Mail-Adresse der Person ein und wählen Sie ihre [Benutzergruppen](/docs/hosted/permissions-model/).
   Mitglieder der Gruppe **Administratoren** dürfen alles. Geben Sie anderen eine Gruppe, die nur das erlaubt, was sie brauchen.
3. Bitten Sie die Eingeladenen, sich auf [procy.sh](https://procy.sh) anzumelden.

Wer bereits ein Procy-Konto hat, erhält nach der Anmeldung eine Einladung, die er annehmen kann. Für eine neue Adresse wird
sofort ein Konto angelegt. Einzelheiten stehen unter [Organisationen und Mitglieder](/docs/hosted/organizations/).

## Nächste Schritte {#next-steps}

- Geräte gruppieren und festlegen, wer sie erreichen kann: [Wer ein Gerät erreichen kann](/docs/devices/who-can-reach-a-device/),
  [Gerätegruppen](/docs/devices/client-groups/) und das [Berechtigungsmodell](/docs/hosted/permissions-model/).
- SSH, Remotedesktop oder eine Webseite auf einem Gerät erreichen: [Tunnel verwalten](/docs/remote-access/managing-tunnels/).
- Einen Befehl auf vielen Geräten gleichzeitig ausführen: [Befehlsausführung](/docs/automation/command-execution/).
- Procy aus Skripten automatisieren: [API-Authentifizierung](/docs/api-and-cli/api-authentication/).
