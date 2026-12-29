---
title: "Ein Netzlaufwerk verbinden"
weight: 8
slug: drives
source_hash: f5ae3de70ec118f7da72e95120fc8e81c49c78fc4565199e752cb26fcfddd57c
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Laufwerke sind neu. Bewahren Sie eine Sicherung wichtiger Dateien auf, und [sagen Sie uns
Bescheid](https://github.com/pohcee/procy-cli/issues), wenn etwas schiefgeht.
{{< /hint >}}

Verwenden Sie einen Ordner eines Geräts oder ein freigegebenes Laufwerk in dessen Netzwerk als Laufwerk auf Ihrem
Windows- oder Linux-Computer. Programme öffnen und speichern Dateien dort wie auf jedem anderen Laufwerk. Das Gerät
braucht keinen offenen Port und keine neue Software, und der Dateiserver ebenso wenig.

| Was Sie verbinden | Wie der Server es erreicht |
| --- | --- |
| ein Datenträger oder Ordner eines Windows-Geräts | Windows-Dateifreigabe auf dem Gerät selbst |
| ein Ordner eines Linux-Geräts | der SSH-Server des Geräts |
| ein freigegebenes Laufwerk (Windows, Samba, ein NAS) | über ein Gerät im selben Netzwerk, auch ein Linux-Gerät |

Um einen Ordner eines Geräts in einen Google Cloud Storage-Bucket zu kopieren oder einen Bucket zu einem Laufwerk auf dem
Gerät selbst zu machen, siehe [Cloud-Speicher](/docs/remote-access/cloud-storage/). Für einen Ort, den die ganze
Organisation als Laufwerk öffnet, ohne ein Gerät dazwischen, siehe [Gemeinsamer Speicher](/docs/remote-access/shared-storage/).

## Ein Laufwerk verbinden {#map-a-drive}

1. Öffnen Sie das Gerät und seinen Tab **Dateien → Laufwerke**. Auch **Laufwerk verbinden** oben auf der Seite führt dorthin.
2. Klicken Sie bei einem Datenträger, einem Ordner oder einem freigegebenen Laufwerk auf **Als Laufwerk verbinden**.
3. Kopieren Sie den Befehl und führen Sie ihn auf Ihrem Computer aus.

```shell
procy mount office-pc:C:/ P:
procy mount office-pc://nas/projects P:
procy mount web-01:/var/www ~/www
```

Beim ersten Mal auf einem Computer installieren Sie `procy` und melden sich mit `procy login` an:

```text
curl -fsSL https://procy.sh/install-cli | bash      on Linux
irm https://procy.sh/install-cli.ps1 | iex          on Windows, in PowerShell
```

**Zum ersten Mal auf diesem Computer?** unter dem Befehl zeigt das ebenfalls. Unter Windows installiert das
Installationsprogramm auch den Laufwerkstreiber (WinFsp), wofür Windows nach einem Administrator fragt. Das Verbinden
eines Laufwerks braucht keinen: Tun Sie es in einer normalen Eingabeaufforderung, denn der Explorer zeigt die Laufwerke
einer Eingabeaufforderung nicht an, die mit „Als Administrator ausführen“ geöffnet wurde.

Sie werden mit den gespeicherten [Zugangsdaten](/docs/remote-access/terminal/#credentials) des Geräts angemeldet oder nach Benutzername und Passwort gefragt.

**Sie brauchen:** die Berechtigung `tunnels` und Zugriff auf das Gerät (siehe [Berechtigungen](/docs/hosted/permissions-model/)).

Ein Gerät, dessen `rport.conf` `accept_from_server = false` enthält, nimmt keine Laufwerke an, weil sich der
Procy-Server selbst an den Dateien anmeldet (siehe [was das Gerät
annimmt](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). **Als Laufwerk verbinden** ist dort
deaktiviert, und `procy mount` beendet sich mit "NAME doesn't accept connections made by the Procy server (its
[connections] accept_from_server setting)." Unter Linux und macOS bindet stattdessen `procy sshfs NAME:/path
~/mountpoint` einen Ordner eines Geräts mit SSH-Server ein, verschlüsselt von Ihrem Computer bis zum Gerät. Für ein
Windows-Gerät verwenden Sie `procy rdp NAME`: Dort ist kein SSH nötig.

## Ein freigegebenes Laufwerk speichern {#save-a-shared-drive}

Klicken Sie auf dem Tab „Laufwerke“ auf **Freigegebenes Laufwerk hinzufügen** und geben Sie seine Adresse ein, etwa
`\\nas\projects`, sowie ein Konto. Andere verbinden es dann mit einem Klick und sehen das Passwort nie. Dafür ist die
Berechtigung `vault` nötig. Sie können ein freigegebenes Laufwerk auf eine Benutzergruppe beschränken und es für alle,
die es mit diesem Konto verbinden, **schreibgeschützt** machen. Offene Laufwerke enden innerhalb einer Minute, wenn Sie
das tun oder es löschen.

## Windows-Geräte {#windows-devices}

Die Dateifreigabe muss eingeschaltet sein, und das Konto muss sie verwenden dürfen. Windows öffnet ganze Datenträger
(`C$`) nur für den integrierten Administrator und für Administratoren einer Domäne. Für andere Konten geben Sie den
benötigten Ordner frei und verbinden diese Freigabe, oder Sie setzen `LocalAccountTokenFilterPolicy` auf dem Gerät, was
allen lokalen Administratoren dort volle Rechte über das Netzwerk gibt.

Gespeicherte RDP-Zugangsdaten des Geräts öffnen auch die eigenen Freigaben des Geräts, Sie brauchen also keine zweiten.

## Speichern und abgebrochene Verbindungen {#saving-and-broken-connections}

Eine Datei, die Sie speichern, wird zuerst auf Ihrem Computer gehalten und einige Sekunden später gesendet. Der Tab
„Laufwerke“ zeigt, wie viele Dateien **noch nicht gespeichert** sind, ebenso `procy mounts`.

* **Wenn die Verbindung abbricht**, verbindet sich das Programm selbstständig neu. Was Sie in der Zwischenzeit gespeichert haben, wird dann gesendet.
* **Wenn Sie ein Laufwerk trennen**, wartet `procy unmount`, bis alles gesendet ist. Mit `--now` wartet es nicht, und
  der Rest wird gesendet, wenn Sie das Laufwerk wieder verbinden.
* **Wenn Ihr Computer zu früh ausgeschaltet wird**, wird der Rest ebenfalls gesendet, wenn Sie das Laufwerk wieder verbinden.
* **Wenn jemand anderes die Datei geändert hat**, nachdem Ihr Programm sie gelesen hat, wird nichts überschrieben: Ihre
  Version wird daneben als Kopie mit „conflict“ im Namen gespeichert, und ebenso Ihre nächsten Speichervorgänge, bis Sie
  die Kopie umbenennen oder löschen.
* **Wenn eine Datei einige Minuten lang nicht gespeichert werden kann** oder das Laufwerk Ihr Passwort braucht, weist
  eine Meldung auf Ihrem Bildschirm darauf hin.

Ein Programm, das die neueste Version gelesen hat, ersetzt sie wie gewohnt. Das Löschen einer Datei löscht sie, auch
wenn jemand sie geändert hat, seit Sie sie gesehen haben.

Was andere ändern, erscheint innerhalb einer halben Minute, in riesigen Ordnern innerhalb weniger Minuten.

Das Öffnen einer Datei, die ein anderes Programm gesperrt hat, kann fehlschlagen, und Sperren, die Sie setzen, sehen
andere nicht. Legen Sie keine Datenbanken oder Outlook-Datendateien auf ein verbundenes Laufwerk.

## Wer was verbunden hat {#who-has-mapped-what}

**Derzeit verbunden** auf dem Tab „Laufwerke“ listet die Laufwerke eines Geräts auf: wer sie verbunden hat, auf welchem
Computer und was noch nicht gespeichert ist. Dort können Sie Ihre eigenen Laufwerke trennen, Administratoren die aller
Personen. Die Seite **Tunnel** zeigt sie ebenfalls: auf der Karte, bei jedem Gerät und in der Liste, wenn Sie
**Laufwerke** wählen, zusammen mit den [Cloud-Laufwerken und
Kopien](/docs/remote-access/cloud-storage/#the-tunnels-page) der Geräte.

Das Audit-Protokoll enthält, wer ein Laufwerk geöffnet und geschlossen hat, und den Namen und die Größe jeder Datei, die
darüber geändert wurde. Es vermerkt auch, wenn eine Datei beschädigt wurde, weil das Speichern abbrach. Es enthält nie,
was in einer Datei steht, noch welche Dateien gelesen wurden.

## Sicherheit {#security}

* Die Inhalte von Dateien laufen über den Procy-Server, der sie nicht speichert. Sie sind zwischen Ihrem Computer und
  dem Server sowie zwischen dem Server und dem Gerät verschlüsselt.
* Verbindungen zu einem freigegebenen Laufwerk, das weder signiert noch verschlüsselt ist, werden abgelehnt, ebenso
  Gastkonten. Eine Freigabe, die signiert, aber **nicht verschlüsselt** ist, wird entsprechend gekennzeichnet: Das Gerät
  und das Netzwerk zwischen ihm und dem Dateiserver könnten lesen, was durchläuft.
* NFS wird noch nicht unterstützt. Verbinden Sie den Ordner eines Linux-Geräts, das die NFS-Freigabe eingebunden hat.

## Einstellungen bei selbst gehosteten Servern {#self-hosted-settings}

Laufwerke brauchen keine Einrichtung. Um die Limits zu ändern oder Laufwerke auszuschalten:

```toml
[drives]
  #disabled = false
  ## at once, in this process, and of one user
  #max_drives = 50
  #max_per_user = 10
  ## of one organization; without it, there is no limit of its own
  #max_per_organization = 10
```

Das Kopieren von Dateien belegt in `rportd` bis zu 30 MB Arbeitsspeicher pro Laufwerk, im ungünstigsten Fall bei sehr
großen Ordnern 60 MB. Ein ungenutztes Laufwerk belegt kaum etwas. Hinter einem Reverse Proxy lassen Sie WebSockets unter
`/api/v1/ws/` lange offen, wie für das [Terminal](/docs/remote-access/terminal/#self-hosted-settings).
