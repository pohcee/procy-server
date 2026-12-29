---
title: "Terminal im Browser: SSH ohne Client"
weight: 5
slug: terminal
source_hash: e49020e767853b84725760de4a11215920a95751cf32ef572b29b4666905ee09
---
{{< toc >}}

Öffnen Sie ein Terminal auf einem Gerät in jedem Browser, auch auf dem Smartphone. Sie brauchen keinen SSH-Client, keine Erweiterung, keine App und keinen offenen Port: Die Verbindung nutzt die, die der Procy-Client ohnehin offen hält.

## Ein Terminal öffnen {#open-a-terminal}

Öffnen Sie das Gerät und klicken Sie auf **Terminal**. Die Sitzung öffnet sich in einem neuen Browser-Tab, auf dem Smartphone im Vollbild im selben Tab. Funktioniert einer [Ihrer SSH-Schlüssel](#your-own-ssh-keys) oder gespeicherte Zugangsdaten, sind Sie sofort angemeldet. Andernfalls fragt Procy nach Benutzername und Passwort und bietet **Für dieses Gerät speichern** an, wenn Sie die Berechtigung `vault` haben.

Verlangt der SSH-Server mehr, etwa einen Einmalcode oder ein neues Passwort anstelle eines abgelaufenen, zeigt Procy seine Frage an. Ein gespeichertes Passwort wird nur als Antwort auf die Frage nach dem Passwort übermittelt.

Das Menü neben der Schaltfläche enthält **Andere Verbindung…** für einen anderen Port, einen anderen Benutzernamen, einen Ihrer SSH-Schlüssel oder einen anderen Rechner im Netzwerk des Geräts.

Windows-Geräte haben [**Remotedesktop**](/docs/remote-access/remote-desktop/) als Hauptschaltfläche. Die meisten haben keinen SSH-Server, daher steht **Terminal** nur dann im Menü daneben, wenn für das Gerät SSH-Zugangsdaten gespeichert sind.

**Sie brauchen:** die Berechtigung `tunnels` und Zugriff auf das Gerät (siehe [Berechtigungen](/docs/hosted/permissions-model/)). **Das Gerät braucht** einen laufenden SSH-Server. Unter Windows ist das das optionale Feature „OpenSSH-Server“. Der Procy-Client muss die Verbindung zulassen: Seine Einstellung `tunnel_allowed` gilt für Terminals genauso wie für Tunnel.

Ein Gerät, dessen `rport.conf` `accept_from_server = false` enthält, lässt die Website nicht herein (siehe [was das Gerät annimmt](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Seine Seite zeigt dann **Terminal** und **Dateien** deaktiviert, und dazu den Weg von Ihrem Computer aus zum Kopieren: `procy ssh NAME` oder für ein Windows-Gerät `procy rdp NAME`. Ein trotzdem abgelehntes Terminal meldet "NAME doesn't accept connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your computer: …" und wird nicht erneut versucht. Siehe [Mit procy verbinden](/docs/remote-access/connecting-with-procy/).

Sehr alte SSH-Server, etwa solche, die nur `diffie-hellman-group1-sha1` oder CBC-Verschlüsselungen kennen, werden abgelehnt, weil ihre Verschlüsselung gebrochen werden kann. Aktualisieren Sie sie oder erreichen Sie sie von einem anderen Rechner aus.

### Stattdessen Ihren eigenen SSH-Client verwenden {#use-your-own-ssh-client-instead}

Wählen Sie im selben Menü **In meiner SSH-App öffnen**. Procy öffnet einen Tunnel für Ihre IP-Adresse und startet Ihren SSH-Client mit dem gespeicherten Benutzernamen; siehe [ein Gerät in Ihrer eigenen App öffnen](/docs/remote-access/managing-tunnels/#open-a-device-in-your-own-app). Damit **Terminal** genau das tut, stellen Sie **Sitzungen öffnen in** unter **Einstellungen → Profil → Einstellungen** ein.

## Zugangsdaten {#credentials}

Die Anmeldedaten eines Geräts stehen auf seinem Tab **Einstellungen → Zugangsdaten und Metadaten** in der Karte **Zugangsdaten**: ein Benutzername mit Passwort oder privatem Schlüssel oder nur ein Benutzername.

| Sie möchten | Sie brauchen |
| --- | --- |
| ein Terminal mit gespeicherten Zugangsdaten öffnen | `tunnels`, Zugriff auf das Gerät und, falls die Zugangsdaten eine Benutzergruppe haben, die Mitgliedschaft darin |
| ein gespeichertes Passwort sehen oder Zugangsdaten hinzufügen, ändern oder löschen | `vault` und, falls vorhanden, die Benutzergruppe der Zugangsdaten |

* **Verwenden heißt nicht sehen.** Wer `tunnels` hat, kann sich mit einem gespeicherten Passwort anmelden, ohne dass es ihm angezeigt wird.
* **Jedes Mal, wenn ein Passwort angezeigt wird**, wird das im Audit-Protokoll festgehalten. Private Schlüssel können ersetzt, aber nie angezeigt werden.
* **Ein gespeichertes Passwort wird nur an seine eigene Adresse gesendet:** an das Gerät selbst oder an Host und Port, die mit den Zugangsdaten gespeichert sind. Das Passwort für eine andere Adresse wird immer abgefragt.
* **Die Standard-Zugangsdaten werden zuerst versucht**, dann die anderen, höchstens drei Versuche. Ihre eigenen SSH-Schlüssel kommen davor und zählen nicht als Versuche. Wählen Sie selbst Zugangsdaten oder einen Schlüssel, wird nur dieser versucht.
* **Ein erster Befehl**, der mit Zugangsdaten gespeichert ist (über die API: `first_command`), wird nur dann in die Shell eingegeben, wenn das Gerät nach nichts anderem gefragt hat als nach dem eigenen Passwort oder privaten Schlüssel der Zugangsdaten. Er wird nicht ausgeführt, wenn Sie sich mit Ihrem eigenen Schlüssel angemeldet, ein Passwort oder einen Einmalcode eingegeben haben oder etwas anderes gefragt wurden. Procy kann nicht erkennen, ob das Gerät das Passwort geprüft und zusätzlich stillschweigend auf Ihre Bestätigung auf einem Smartphone gewartet hat: Dann wird der Befehl ausgeführt.
* Zugangsdaten werden mit dem Gerät gelöscht und wenn das Gerät in eine andere Organisation wechselt.

{{< hint type=tip >}}
Wer das Gerät kontrolliert, kann ein dorthin gesendetes Passwort abfangen. Ein privater Schlüssel hat dieses Problem nicht, verwenden Sie daher bevorzugt Schlüssel.
{{< /hint >}}

### Einträge `ssh-user` und `ssh-pass` übernehmen {#move-ssh-user-and-ssh-pass-entries}

Frühere Versionen speicherten den SSH-Benutzernamen in einem [Vault](/docs/automation/vault/)-Eintrag namens `ssh-user`. Das funktioniert weiterhin: Ein Gerät ohne SSH-Zugangsdaten verwendet ihn. Gibt es auch einen Eintrag `ssh-pass`, wird er nur für Personen mit der Berechtigung `vault` verwendet.

Um sie in Zugangsdaten umzuwandeln, wählen Sie auf dem Tab **Einstellungen → Zugangsdaten und Metadaten** des Geräts **In Zugangsdaten übernehmen**. Für die ganze Organisation verwenden Sie die API. Sehen Sie sich zuerst das Ergebnis eines Probelaufs an:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/credentials/convert-legacy" \
  -H 'Content-Type: application/json' --data-raw '{"dry_run": true}' | jq
```

Führen Sie es dann mit `"dry_run": false` aus. Geräte mit SSH-Zugangsdaten werden übersprungen, Sie können es also erneut ausführen. Die alten Einträge bleiben, bis Sie sie löschen.

{{< hint type=important >}}
Wenn Sie ein Passwort übernehmen, können mehr Personen es verwenden: statt derer mit der Berechtigung `vault` alle, die Tunnel zum Gerät öffnen können. Legen Sie für die Zugangsdaten eine Benutzergruppe fest, um das einzuschränken.
{{< /hint >}}

## Dateien {#files}

Klicken Sie in einem offenen Terminal auf **Dateien**, um die Dateien des Geräts daneben zu sehen. Sie können Ordner öffnen, Dateien hoch- und herunterladen, Ordner anlegen sowie umbenennen und löschen. Zum Hochladen wählen Sie Dateien aus oder ziehen sie auf den Bereich. Ein Pfad lässt sich auch eintippen, etwa `/var/log` oder `~/backup`.

Dafür wird die eigene SSH-Verbindung des Terminals (SFTP) verwendet, Sie sind also derselbe Benutzer wie im Terminal, mit denselben Rechten: `sudo` im Terminal ändert nichts daran, was der Dateibereich darf. Der SSH-Server des Geräts muss SFTP anbieten, wie es OpenSSH normalerweise tut.

* **Dateien können beliebig groß sein.** Bis zu 4 Übertragungen laufen gleichzeitig, und das Terminal bleibt währenddessen nutzbar.
* **Lassen Sie das Terminal offen.** Eine Übertragung bricht ab, wenn ihr Terminal endet, auch ein Download, den Ihr Browser in seiner eigenen Liste anzeigt. Eine abgebrochene Übertragung kann nicht fortgesetzt, nur neu gestartet werden.
* **Ein Upload ist vollständig oder gar nicht da.** Bis er fertig ist, ist er eine versteckte Datei mit der Endung `.part` neben ihrem endgültigen Ort. Endet das Terminal oder geht das Gerät mittendrin offline, bleibt diese Datei bestehen; löschen Sie sie selbst. Die Ausnahme: Wo Sie eine Datei, aber nicht ihren Ordner beschreiben dürfen, wird die Datei selbst beschrieben und ist unvollständig, wenn der Upload abbricht.
* **Vor dem Ersetzen einer Datei wird nachgefragt.** Die neue Datei behält die Berechtigungen der alten. Umbenennen ersetzt nie etwas.
* **Nur leere Ordner können gelöscht werden.** Für einen ganzen Ordner verwenden Sie `rm -r` im Terminal.

Übertragungen zählen wie die Daten des Terminals selbst zum Übertragungslimit Ihres Tarifs.

## Ihre eigenen SSH-Schlüssel {#your-own-ssh-keys}

Mit einem eigenen Schlüssel melden Sie sich als Sie selbst an, und kein Passwort wird geteilt. Sie verwalten ihn unter **Einstellungen → Profil → SSH-Schlüssel**, und er funktioniert im Terminal auf jedem Gerät, das seine öffentliche Hälfte kennt.

1. Wählen Sie **Schlüssel erzeugen** oder **Schlüssel importieren**, um einen vorhandenen Schlüssel im OpenSSH- oder PEM-Format zu übernehmen. Ein PuTTY-Schlüssel (`.ppk`) muss zuerst umgewandelt werden: Wählen Sie in PuTTYgen **Conversions → Export OpenSSH key**. Ein RSA-Schlüssel braucht mindestens 2048 Bit.
2. Geben Sie ihm einen Namen. Einen **Benutzernamen** brauchen Sie nur, wenn Sie sich überall mit demselben anmelden. Ohne ihn nimmt Procy den, den Sie zuletzt auf dem Gerät verwendet haben, sonst den der Standard-Zugangsdaten des Geräts.
3. Legen Sie den öffentlichen Schlüssel auf Ihre Geräte. Öffnen Sie ein Terminal mit gespeicherten Zugangsdaten und wählen Sie in dessen Menü **Meinen Schlüssel zu diesem Gerät hinzufügen**: Damit wird der Schlüssel zu `~/.ssh/authorized_keys` des Kontos hinzugefügt, bei dem Sie angemeldet sind. Oder kopieren Sie den öffentlichen Schlüssel und fügen Sie ihn selbst hinzu, zum Beispiel unter Windows oder wenn `sshd_config` eine andere Datei angibt.

Ein Schlüssel von Ihnen, der kürzlich auf dem Gerät funktioniert hat, wird zuerst versucht, sonst Ihr Standardschlüssel, dann ein anderer Ihrer Schlüssel, dann die Zugangsdaten des Geräts. Wurde Ihr Schlüssel nicht akzeptiert, meldet das Terminal das und nennt die Anmeldung, die funktioniert hat. In den nächsten fünf Minuten kann Procy diesen Schlüssel mit diesem Benutzernamen auf diesem Gerät überspringen: Ein Gerät kann sperren, wer zu oft abgewiesen wird. Aus demselben Grund überspringt Procy Ihre Schlüssel für einige Sekunden, wenn gerade mehrere Anmeldungen an einem Gerät fehlgeschlagen sind. Wählen Sie den Schlüssel im Anmeldeformular, um ihn trotzdem zu versuchen. Das kann dann, wie ein eingetipptes Passwort, bis zu 15 Sekunden warten, bevor es gesendet wird.

### Mit procy ssh verwenden {#use-with-procy-ssh}

Ein Schlüssel, bei dem **Mit procy ssh verwenden** eingeschaltet ist, meldet sich auch für `procy ssh` auf Ihrem Computer an. Der private Schlüssel bleibt auf dem Server: Wenn sich Ihr SSH-Client anmeldet, signiert Procy diese eine Anfrage für ihn. Bei einem erzeugten Schlüssel ist es eingeschaltet; bei einem importierten, den Sie vielleicht auch anderswo verwenden, ist es ausgeschaltet, bis Sie es einschalten. Procy signiert nur eine Anfrage zur Anmeldung an einem Gerät, mit dem Sie sich in diesem Moment verbinden dürfen, höchstens 20 pro Minute und Schlüssel, und hält jede im Audit-Protokoll fest. Bei einem Schlüssel mit Passphrase fragt `procy ssh` danach.

### Wer einen Schlüssel verwenden kann {#who-can-use-a-key}

Nur Sie, wenn Sie bei Procy angemeldet sind. Der private Schlüssel wird verschlüsselt auf dem Server aufbewahrt und nie jemandem angezeigt oder gesendet, weder Ihnen noch Geräten. API-Tokens können Ihre Schlüssel nicht verwenden.

* **Administratoren** sehen den Namen, den Fingerabdruck und wann ein Schlüssel zuletzt verwendet wurde, und können ihn entfernen (**Einstellungen → Benutzer → SSH-Schlüssel**). Verwenden können sie ihn nicht.
* **Könnte sich jemand anderes als Sie anmelden, verschwinden Ihre Schlüssel ohne Passphrase.** Procy löscht sie, wenn:
  * ein Administrator Ihr Passwort zurücksetzt, Ihre Zwei-Faktor-Einstellungen ändert oder die Verknüpfung mit Ihrem Google- oder Microsoft-Konto aufhebt;
  * ein Administrator Ihnen erlaubt, ein Passwort zu behalten, das Sie hätten ändern müssen;
  * sich Ihr Anmeldename ändert, auch wenn Sie ihn selbst ändern;
  * Sie Ihr Passwort oder Ihre Zwei-Faktor-Einstellungen mit einem API-Token oder per Basic Authentication ändern, ohne angemeldet zu sein;
  * Sie ein Passwort, das Ihnen jemand anderes gegeben hat oder das Sie gewählt haben, bevor Ihr Server diese Funktion hatte, in einer anderen Sitzung ändern als der, in der die Schlüssel hinzugefügt wurden. Das Passwortformular in Ihrem Profil nennt die Schlüssel, die dadurch gelöscht werden, und sagt, wie viele es in Ihren anderen Organisationen löscht.
* **Sehen Sie sich die verbliebenen Schlüssel an**, nachdem Sie ein Passwort geändert haben, das Ihnen jemand gegeben hat. Wer sich damit angemeldet hat, hat womöglich einen Schlüssel mit einer eigenen Passphrase hinzugefügt. Löschen Sie, was Sie nicht kennen, und fügen Sie es nie einem Gerät hinzu.
* **Möglicherweise brauchen Sie eine Passphrase.** Jemand anderes kennt Ihr Passwort vielleicht, wenn ein Administrator es Ihnen gegeben hat oder wenn Sie es gewählt haben, bevor Ihr Server diese Funktion hatte: Procy lehnt dann einen Schlüssel ohne Passphrase ab. Geben Sie dem Schlüssel eine; damit behalten Sie auch Ihre vorhandenen Schlüssel. Oder ändern Sie zuerst das Passwort und fügen Sie den Schlüssel hinzu, bevor Sie sich abmelden; das löscht Ihre früheren Schlüssel ohne Passphrase in all Ihren Organisationen. Nachdem Sie sich erneut angemeldet haben, gilt dasselbe für den nächsten Schlüssel: Procy kann nicht erkennen, ob Sie das Passwort selbst gewählt oder von jemandem bekommen haben.
* **Ihr erster Schlüssel ohne Passphrase beendet Ihre anderen Sitzungen.** Meldet Procy, dass Sie sich angemeldet haben, bevor Ihre Anmeldeart geändert wurde, melden Sie sich ab und wieder an. Dieselbe Meldung erscheint, wenn der Server nicht festhalten konnte, wie Sie sich angemeldet haben; das steht dann in seinem Protokoll.
* **Eine Passphrase** schützt den Schlüssel auch in diesen Fällen und in einer gestohlenen Kopie der Serverdaten. Procy speichert sie nicht: Das Terminal fragt danach und kann sie sich merken, bis Sie den Tab schließen oder neu laden. Sie kann weder wiederhergestellt noch geändert werden. Wenn Sie sie vergessen, löschen Sie den Schlüssel und fügen einen neuen hinzu.
* **Jede Organisation hat ihre eigene Kopie.** Mit **Auch zu meinen anderen Organisationen hinzufügen** fügen Sie ihn allen auf einmal hinzu. Ihre Schlüssel in einer Organisation werden gelöscht, wenn Sie sie verlassen.

Löschen Sie Benutzer in der Weboberfläche oder über die API. Auf einem eigenständigen Server erreichen `rportd user delete` oder das direkte Löschen eines Benutzers in der Benutzerdatenbank nicht dessen Sitzungen und Schlüssel, die jemand vorfinden würde, der später denselben Benutzernamen bekommt.

Das Löschen eines Schlüssels beendet keine offenen Terminals und deren Dateibereiche, und Geräte behalten den öffentlichen Schlüssel, bis Sie ihn dort aus `authorized_keys` entfernen.

## Einstellungen {#settings}

Schriftgröße, Farben, Cursor, Scrollback, Kopieren beim Markieren und Unterstützung für Screenreader finden Sie in den eigenen Einstellungen des Terminals und, als Standard für alle Terminals, unter **Einstellungen → Profil → Einstellungen**.

## Wenn die Verbindung abbricht {#when-the-connection-drops}

Eine Sitzung läuft 5 Minuten ohne Ihren Browser weiter, zum Beispiel wenn ein Smartphone sich sperrt oder das Netzwerk wechselt. Der Tab verbindet sich selbstständig neu und macht dort weiter, wo er war; dasselbe gilt, wenn Sie ihn neu laden.

Eine Sitzung endet, wenn:

* Sie auf **Trennen** klicken oder die Shell verlassen;
* Sie sich abmelden, die Berechtigung oder den Zugriff auf das Gerät verlieren oder Ihre Organisation gesperrt wird (innerhalb einer Minute);
* 30 Minuten lang in keine Richtung etwas gesendet wurde oder Sie 12 Stunden lang nichts eingegeben haben;
* der Server neu startet oder das Gerät offline geht.

Jeder Benutzer kann 10 Sitzungen offen haben, Terminals und Remotedesktops zusammen. Verwenden Sie `screen` oder `tmux` auf dem Gerät für Arbeit, die eine Sitzung überdauern muss.

## Wenn sich die Identität des Geräts geändert hat {#when-the-devices-identity-changed}

Procy merkt sich den SSH-Hostschlüssel jedes Geräts bei der ersten Verbindung. Ist der Schlüssel später ein anderer, hält Procy an, bevor es ein Passwort sendet, und zeigt beide Fingerabdrücke an. Das ist zu erwarten, wenn das Gerät neu installiert wurde. Wenn nicht, finden Sie zuerst heraus, warum. Für das Akzeptieren des neuen Schlüssels ist die Berechtigung `vault` nötig.

## Aufzeichnung {#recording}

Eine Organisation kann ihre Terminals im Browser aufzeichnen: was der Bildschirm zeigt, einschließlich eingetippten Texts, den die Shell wiedergibt, und die Größen des Terminals. Das Terminal weist vor dem Verbinden darauf hin, und seine Leiste zeigt **Aufgezeichnet**. Befehle, Skripte, der Dateibereich, Laufwerke, Remotedesktops und Verbindungen über `procy connect`, `ssh` oder einen Tunnel werden nicht aufgezeichnet. Siehe [Terminalsitzungen aufzeichnen](/docs/remote-access/session-recording/).

## Audit-Protokoll {#audit-log}

Das Audit-Protokoll hält Beginn und Ende jeder Sitzung fest, mit dem Benutzer, dem Gerät und den Zugangsdaten oder dem Fingerabdruck des SSH-Schlüssels. Auch das Hinzufügen, Verwenden und Löschen eines SSH-Schlüssels wird festgehalten. Was eingegeben oder angezeigt wurde, wird nicht festgehalten. Jede Datei, die im Dateibereich hochgeladen, heruntergeladen, umbenannt oder gelöscht wurde, wird mit Pfad und Größe aufgeführt, auch wenn die Übertragung fehlschlug; ihr Inhalt wird nicht festgehalten. Die Verbindung erscheint außerdem mit Ihrer IP-Adresse in der [Tunnelaktivität](/docs/remote-access/tunnel-activity/).

## Einstellungen bei selbst gehosteten Servern {#self-hosted-settings}

Das Terminal braucht keine Einrichtung. Um zu ändern, wie lange Sitzungen ungenutzt bleiben dürfen, setzen Sie im Abschnitt `[server]` von `rportd.conf`:

```toml
[server]
  ## end a session after this long without traffic in either direction
  remote_session_idle_timeout = "30m"
  ## end a session after this long without input
  remote_session_input_timeout = "12h"
```

Hinter einem Reverse Proxy lassen Sie WebSockets unter `/api/v1/ws/` lange offen, zum Beispiel mit `proxy_read_timeout 24h;` in nginx. Ein Proxy, der sie früher trennt, verursacht nur eine kurze Neuverbindung.

Für den Dateibereich muss der Proxy Dateien so weitergeben, wie sie kommen, ohne Größenlimit und ohne eigene Kopie. In nginx:

```nginx
location /api/v1/remote-sessions/ {
  proxy_pass http://127.0.0.1:3000;
  client_max_body_size 0;
  proxy_request_buffering off;
  proxy_buffering off;
}
```

Bevor Sie einen Server aktualisieren, der seine Daten in SQLite hält, kopieren Sie `clients.db` und `api_sessions.db` aus seinem Datenverzeichnis: Eine ältere Version startet mit den aktualisierten Dateien nicht.

Auf einem eigenständigen Server muss der [Vault](/docs/automation/vault/#self-hosted-initialize-unlock-and-lock) entsperrt sein, um Passwörter und Schlüssel zu verwenden oder zu speichern, auch Ihre eigenen SSH-Schlüssel. Solange er gesperrt ist, fragt Procy nach dem Passwort.

Ändern Sie das Passwort oder die Zwei-Faktor-Adresse eines Benutzers mit dem Befehl `rportd user` oder in der Benutzerdatenbank, sind die SSH-Schlüssel des Benutzers ohne Passphrase von da an in jeder Organisation unbrauchbar und werden gelöscht, sobald sie das nächste Mal abgerufen werden. Das Ein- oder Ausschalten der Zwei-Faktor-Anmeldung in der Konfiguration bewirkt dasselbe bei Benutzern, die eine Adresse oder einen Authenticator gespeichert haben.

In einem [Cluster](/docs/self-hosting/postgres/) aktualisieren Sie die Geräteprozesse vor den API-Prozessen. Bis dahin meldet das Terminal, dass der Server aktualisiert wird. Aktualisieren Sie alle API-Prozesse, bevor Personen SSH-Schlüssel hinzufügen: Ein älterer löscht sie nicht, wenn er ein Passwort zurücksetzt. Bei mehreren API-Prozessen muss der Load Balancer einen Browser jedes Mal an denselben senden (Cookie-Affinität), sonst kann eine abgebrochene Sitzung nicht fortgesetzt werden und der Dateibereich findet sein Terminal nicht.
