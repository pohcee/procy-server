---
title: "Remotedesktop im Browser (RDP ohne App)"
weight: 6
slug: remote-desktop
source_hash: 6875b6253802b0891ca54e3142373c059d7af3533a0ea56d6c16639a671609df
---
{{< toc >}}

Nutzen Sie den Desktop eines Windows-Geräts oder eines Linux-Geräts mit `xrdp` in jedem Browser, auch auf dem Smartphone. Sie brauchen keine App, keine Erweiterung und keinen Tunnel, und das Gerät braucht keinen offenen Port.

Gehostetes Procy zeigt dies an, wo es verfügbar ist. Ein selbst gehosteter Server braucht einmalig `guacd`, siehe [Remotedesktops auf Ihrem eigenen Server](/docs/self-hosting/remote-desktop/).

## Einen Remotedesktop öffnen {#open-a-remote-desktop}

Öffnen Sie das Gerät und klicken Sie auf **Remotedesktop**. **Andere Verbindung…** im Menü daneben ist für einen anderen Port, einen anderen Benutzernamen oder einen anderen Rechner im Netzwerk des Geräts gedacht.

Unter Linux und macOS öffnet die Schaltfläche ein Terminal. Dort enthält das Menü **Remotedesktop**, wenn das Gerät RDP-Zugangsdaten hat, und **Andere Verbindung…** bietet es immer als Typ an.

Hat das Gerät gespeicherte [Zugangsdaten](/docs/remote-access/terminal/#credentials) vom Typ RDP, sind Sie sofort angemeldet. Andernfalls fragt Procy nach Benutzername und Passwort und bietet **Für dieses Gerät speichern** an, wenn Sie die Berechtigung `vault` haben. Schreiben Sie ein Domänenkonto als `DOMAIN\name` oder `name@domain`. [SSH-Schlüssel](/docs/remote-access/terminal/#your-own-ssh-keys) gelten nur für Terminals: Mit ihnen kann man sich nicht an einem Remotedesktop anmelden.

**Sie brauchen:** die Berechtigung `tunnels` und Zugriff auf das Gerät (siehe [Berechtigungen](/docs/hosted/permissions-model/)).

**Das Gerät braucht:**

* **Windows:** eingeschalteten Remotedesktop (**Einstellungen → System → Remotedesktop**). Windows Home hat ihn nicht. Das Konto muss sich remote anmelden dürfen und ein Passwort haben.
* **Linux:** `xrdp`.
* Der Procy-Client muss die Verbindung zulassen: Seine Einstellung `tunnel_allowed` gilt wie für Tunnel.

Ein Gerät, dessen `rport.conf` `accept_from_server = false` enthält, lässt die Website nicht herein (siehe [was das Gerät annimmt](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Seine Seite zeigt dann **Remotedesktop** deaktiviert, mit dem Befehl, den Sie stattdessen auf Ihrem Computer verwenden: `procy rdp NAME`. Er öffnet Ihre eigene Remotedesktop-App und braucht kein SSH, weder auf Ihrem Computer noch auf dem Gerät. Ein trotzdem abgelehnter Desktop meldet "NAME doesn't accept connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your computer: procy rdp NAME." Siehe [Mit procy verbinden](/docs/remote-access/connecting-with-procy/).

Windows hat einen Desktop pro Benutzer: Melden Sie sich als jemand an, der anderswo angemeldet ist, auch direkt am Rechner, übernehmen Sie dessen Desktop.

## Tastatur, Maus und Zwischenablage {#keyboard-mouse-and-clipboard}

* **Größe.** Der Desktop folgt der Größe Ihres Fensters. Eine feste Größe finden Sie in den Einstellungen; **Originalgröße** im Menü zeigt ihn ohne Skalierung.
* **Tasten.** Tasten gehen an den Desktop. Die, die Ihr Browser oder System für sich behält, etwa Strg+Alt+Entf, Alt+Tab und die Windows-Taste, finden Sie im Menü der Tastatur-Schaltfläche. Auf einem Mac funktioniert Befehlstaste mit C, V, X, A oder Z wie Strg.
* **Tastaturlayout.** Das Layout in den Einstellungen muss das des Remotedesktops sein. Die erste Auswahl ergibt sich aus der Sprache Ihres Browsers. Ein Layout in den Zugangsdaten hat Vorrang.
* **Den Desktop verlassen** nur mit der Tastatur: Drücken Sie Strg, Alt und Umschalt gleichzeitig und lassen Sie los. Der Fokus springt in die Leiste oben.
* **Zwischenablage.** Fügen Sie mit Strg+V ein: Erst dann geht der Text in Ihrer Zwischenablage an den Desktop. Wird auf dem Desktop Text kopiert, fragt Procy, bevor es Ihre Zwischenablage ersetzt. **Immer** beendet die Nachfrage, bis der Tab geschlossen wird. Nur Text, bis zu 256 KB; Dateien und Bilder werden nicht kopiert.
* **Ton** ist ausgeschaltet, bis Sie ihn in den Einstellungen einschalten.

### Auf Smartphone oder Tablet {#on-a-phone-or-tablet}

| Geste | Zeiger bewegen (Standard) | Direkte Berührung |
| --- | --- | --- |
| einen Finger bewegen | bewegt den Zeiger, wie auf einem Touchpad | verschiebt das Bild oder scrollt, wenn Sie alles sehen |
| tippen | klickt dort, wo der Zeiger ist | klickt dort |
| halten oder mit zwei Fingern tippen | Rechtsklick | Rechtsklick |
| halten, dann bewegen | zieht | zieht |
| zwei Finger | scrollen oder durch Auf- und Zuziehen zoomen | scrollen oder durch Auf- und Zuziehen zoomen |

Die Leiste unten enthält die Tastatur, die Art des Zeigens und die Tasten, die ein Smartphone nicht hat.

## Einstellungen {#settings}

Die Schaltfläche für Einstellungen ändert das offene Fenster. **Als meine Standardeinstellung speichern** übernimmt sie für alle; die Standardwerte finden Sie auch unter **Einstellungen → Profil → Einstellungen**.

## Wenn die Verbindung abbricht {#when-the-connection-drops}

Der Tab verbindet sich selbstständig neu; dasselbe gilt, wenn Sie ihn neu laden. Procy meldet sich dafür bis zu 5 Minuten lang mit dem Passwort, das Sie verwendet haben, erneut an. Es wird nur im Arbeitsspeicher des Servers gehalten. Waren das gespeicherte Zugangsdaten, die inzwischen geändert oder gelöscht wurden oder die Sie nicht mehr verwenden dürfen, endet die Sitzung stattdessen.

Programme auf dem Desktop laufen nach dem Ende einer Sitzung meist weiter, weil der Rechner den Desktop behält. Um sie zu schließen, melden Sie sich auf dem Desktop selbst ab.

Eine Sitzung endet, wenn:

* Sie auf **Trennen** klicken oder sich auf dem Desktop abmelden;
* sich jemand anderes am selben Desktop anmeldet;
* Sie sich bei Procy abmelden, die Berechtigung oder den Zugriff auf das Gerät verlieren oder Ihre Organisation gesperrt wird (innerhalb einer Minute);
* sich 30 Minuten lang nichts auf dem Bildschirm geändert und niemand etwas getan hat oder Sie 12 Stunden lang nichts getan haben;
* der Server neu startet oder das Gerät offline geht.

Terminals und Remotedesktops zählen zusammen: Jeder Benutzer kann 10 offen haben. Auch der Server hat ein Limit für Remotedesktops, und ein Benutzer oder eine Organisation bekommt nur einen Teil davon. Ist es erreicht, meldet Procy das. Ein Desktop, dessen Tab geschlossen wurde, macht dann nach 30 Sekunden Platz für einen neuen.

## Ist es wirklich dieser Rechner? {#is-it-really-that-machine}

Rechner mit Remotedesktop haben ein Zertifikat. Procy merkt es sich beim ersten Mal, wie bei SSH-Hostschlüsseln, und prüft es, **bevor** es ein Passwort sendet. Weicht es ab, hält Procy an und zeigt beide Fingerabdrücke.

Windows erneuert sein Zertifikat selbst, standardmäßig alle 6 Monate, das passiert also auch ohne Angriff. Vergleichen Sie den neuen Fingerabdruck mit dem des Rechners: Führen Sie dort Folgendes in PowerShell als Administrator aus.

```powershell
$t = (Get-CimInstance -Namespace root/cimv2/TerminalServices Win32_TSGeneralSetting).SSLCertificateSHA1Hash
$c = Get-ChildItem Cert:\LocalMachine -Recurse | Where-Object Thumbprint -eq $t | Select-Object -First 1
[BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($c.RawData)).Replace('-', ':').ToLower()
```

Für das Akzeptieren des neuen Zertifikats ist die Berechtigung `vault` nötig. Ein Zertifikat Ihrer eigenen Zertifizierungsstelle, das Sie selbst erneuern, vermeidet Überraschungen.

### Authentifizierung auf Netzwerkebene (NLA) {#network-level-authentication-nla}

Mit NLA wird das Passwort gegenüber dem Rechner nachgewiesen und geprüft, bevor ein Desktop gestartet wird. Windows verwendet sie, sofern niemand sie ausgeschaltet hat. Procy besteht bei Windows und bei Rechnern hinter einem Gerät darauf und sendet das Passwort ohne sie nicht.

`xrdp` hat kein NLA. Das Passwort geht dann über die verschlüsselte Verbindung an den Rechner, dessen Zertifikat geprüft wurde. Procy akzeptiert das bei einem Linux-Gerät. Für einen anderen Rechner oder ein Windows ohne NLA erlauben Sie es in den Zugangsdaten (**Rechner ohne NLA zulassen**) oder unter **Andere Verbindung…**. NLA einzuschalten ist besser.

Ohne NLA kann Procy nicht erkennen, ob ein eingegebenes Passwort richtig war. Speichern Sie es und war es falsch, fragt der Desktop erneut danach: Ändern Sie es auf dem Tab **Einstellungen → Zugangsdaten und Metadaten** des Geräts. Aus demselben Grund ersetzt ein solches Passwort nie ein bereits gespeichertes.

Rechner, die nur die alte RDP-Verschlüsselung ohne TLS anbieten, werden abgelehnt.

{{< hint type=tip >}}
Wer das Gerät kontrolliert, kann ein auf seinem Desktop eingegebenes Passwort abfangen und ohne NLA auch eines, das dorthin gesendet wird. Verwenden Sie ein Konto, das nur die nötigen Rechte hat.
{{< /hint >}}

## Mit einer Genehmigung für einen aufgezeichneten Desktop {#with-an-approval-of-a-recorded-desktop}

Auf einem Gerät, das [eine genehmigte Zugriffsanfrage](/docs/remote-access/access-requests/) verlangt, öffnet eine Genehmigung für einen [aufgezeichneten Remotedesktop](/docs/remote-access/access-requests/#recorded-remote-desktop-only) den Desktop hier, und nur hier: Er wird immer aufgezeichnet, auch wo die Organisation Desktops nicht aufzeichnet, und Sie werden informiert, bevor etwas angezeigt wird. Kann der Server gerade nicht aufzeichnen, öffnet sich der Desktop nicht, und Sie sehen den Grund. Er endet, wenn die Aufzeichnung stoppt oder die Genehmigung endet. Die Zwischenablage ist in beide Richtungen aus, weil sie nicht aufgezeichnet wird. VNC, `procy rdp` und Tunnel bleiben bei einer solchen Genehmigung geschlossen.

## Audit-Protokoll {#audit-log}

Das Audit-Protokoll hält Beginn und Ende jeder Sitzung fest, mit dem Benutzer, dem Gerät und den Zugangsdaten. Was eingegeben wurde, wird nie festgehalten; was angezeigt wurde, nur dann, wenn die Organisation [Remotedesktops aufzeichnet](/docs/remote-access/session-recording/#remote-desktops). Die Verbindung erscheint außerdem mit Ihrer IP-Adresse in der [Tunnelaktivität](/docs/remote-access/tunnel-activity/).

## Wenn es nicht funktioniert {#if-it-doesnt-work}

* **Kein Remotedesktop hat geantwortet:** Prüfen Sie, ob Remotedesktop eingeschaltet ist, der Port stimmt (3389) und die Firewall des Geräts sowie `tunnel_allowed` des Clients die Verbindung durchlassen.
* **Anmeldung nicht akzeptiert:** Prüfen Sie Benutzername, Domäne und Passwort. Das Konto muss in der Gruppe „Remotedesktopbenutzer“ oder Administrator sein und darf kein leeres oder abgelaufenes Passwort haben. `xrdp` zeigt statt dieser Meldung sein eigenes Anmeldefenster.
* **Keine Authentifizierung auf Netzwerkebene:** Schalten Sie NLA auf dem Rechner ein oder lesen Sie oben nach.
* **Falsche Zeichen:** Die Tastatur in den Einstellungen muss das Layout des Remotedesktops sein.
* **Der Server ist ausgelastet:** Das Limit des Servers für Remotedesktops ist erreicht. Versuchen Sie es später erneut oder fragen Sie, wer den Server betreibt.

### Was nicht unterstützt wird {#what-isnt-supported}

Rechner, die die Verbindung an einen anderen Rechner weitergeben oder eine zweite verlangen: Farmen mit einem Verbindungsbroker und die Fernanmeldung von GNOME (`gnome-remote-desktop`). Öffnen Sie direkt den endgültigen Rechner oder verwenden Sie eine eigene App.

Um stattdessen eine eigene App zu verwenden, wählen Sie im Menü des Geräts **In meiner Remotedesktop-App öffnen**.
