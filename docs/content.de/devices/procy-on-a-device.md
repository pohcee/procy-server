---
title: "procy auf einem Gerät: den Procy-Client verwalten"
weight: 25
slug: procy-on-a-device
source_hash: ad645f2b64741c3d4720aa09f6efbee97b152be057b8a5116180e0443a3d8456
---
{{< toc >}}

`procy` ist ein Programm für zwei Aufgaben. Personen verwenden es, um sich [mit Geräten zu verbinden](/docs/remote-access/connecting-with-procy/).
Auf einem Gerät verwaltet dasselbe `procy` mit `procy service` den Procy-Client: Es zeigt, ob der Client läuft, startet und
stoppt ihn, zeigt sein Protokoll an und aktualisiert ihn. Der Client selbst bleibt ein eigenes Programm und ein eigener Dienst,
`rport`, mit denselben Dateien wie bisher.

Client-Archive und Installationsprogramme, die `procy` enthalten, legen es neben den Client:

| | Linux | Windows |
| --- | --- | --- |
| Installationsprogramm (Kopplung) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`, zum System-`PATH` hinzugefügt |
| deb- oder rpm-Paket | `/usr/bin/procy` | |
| MSI | | `C:\Program Files\rport\procy.exe`, zum System-`PATH` hinzugefügt |

Ein [Client-Update](/docs/devices/client-pairing/#updating-clients) installiert oder aktualisiert `procy` zusammen mit dem
Client und setzt beide gemeinsam zurück. Ein Gerät, das installiert wurde, bevor es `procy` gab, erhält es mit seinem nächsten
Update und funktioniert bis dahin unverändert weiter. Ist `/usr/local/bin/procy` bereits ein anderes Programm, lassen das
Installationsprogramm und das Update es in Ruhe und weisen darauf hin; der Client wird trotzdem installiert oder aktualisiert.

Unter macOS und FreeBSD gibt es kein Installationsprogramm: Das Client-Archiv enthält `procy` neben `rport`, und Sie kopieren
beide von Hand (siehe [Ein Gerät hinzufügen](/docs/devices/install-and-run-a-client/#by-hand-macos-and-other-systems)).

Um zu prüfen, ob ein Gerät es hat, führen Sie `procy service status` aus. Wird `procy` nicht gefunden oder hat es keinen Befehl
`service`, hat das Gerät es noch nicht: [Aktualisieren Sie den Client](/docs/devices/client-pairing/#updating-clients) oder
verwenden Sie die Befehle unter [Ohne procy](#without-procy).

## procy zu installieren macht noch kein Gerät {#installing-procy-doesnt-make-a-device}

`procy` zu installieren und sich bei Procy anzumelden, macht einen Computer nie zu einem Gerät und lässt nie jemanden ihn
erreichen. Das bewirkt nur die Kopplung: der Installationsbefehl aus **Geräte → Gerät hinzufügen**, der die Konfiguration des
Clients mit den Zugangsdaten des Geräts schreibt und den Client startet.

## Drei Schalter {#three-switches}

Jeder Computer mit `procy` hat drei Schalter:

| Schalter | Bedeutung | Auf einem Laptop nach `procy login` | Auf einem Gerät nach der Kopplung |
| --- | --- | --- | --- |
| **Connect out** | Dienste auf anderen Geräten nutzen | An | Aus, bis sich jemand anmeldet |
| **Accept connections** | Procy Dienste auf diesem Computer erreichen lassen | Aus | An |
| **Be managed** | Fernbefehle, Skripte und Dateiempfang | Aus | Wie mit den [Installationsoptionen](/docs/devices/install-and-run-a-client/#installer-options) gewählt |

- **Connect out** (ausgehend verbinden) ist an für einen Benutzer, der sich mit `procy login` angemeldet hat oder ein
  API-Token verwendet. Der Schalter gilt pro Benutzer: Meldet sich eine Person auf einem Gerät an, ist er nur für diese
  Person an.
- **Accept connections** (Verbindungen annehmen) ist an, wenn der Client gekoppelt ist und läuft. `tunnel_allowed` im
  Abschnitt `[client]` der `rport.conf` schränkt ein, welche Dienste Procy erreichen kann.
- **Be managed** (verwaltet werden) ist an, wenn das Gerät gekoppelt ist und in der `rport.conf` mindestens eines von
  Fernbefehlen (`[remote-commands]`), Fernskripten (`[remote-scripts]`) oder Dateiempfang (`[file-reception]`) eingeschaltet
  ist. Um das zu ändern, bearbeiten Sie die `rport.conf` und führen `procy service restart` aus.

Accept connections kann an sein, während Be managed aus ist.

### Die Schalter ansehen {#see-the-switches}

```text
$ sudo "$(command -v procy)" status --switches
This computer: erp-gateway
  Connect out          off   Nobody is signed in to Procy here.
  Accept connections   on    Device erp-gateway on connect.procy.sh. The client is running.
                             Only these services: 127.0.0.1:22, 127.0.0.1:11112
  Be managed           on    Commands on, scripts off, file reception on.
Client: rport 0.31.0 (/usr/local/bin/rport, systemd). Last update: success, 0.30.3 to 0.31.0, 2026-12-20 10:04 UTC.
```

Auf einem Laptop, auf dem sich jemand angemeldet hat:

```text
$ procy status --switches
This computer: alex-laptop
  Connect out          on    Signed in to procy.sh as alex (Example Org) until 2027-01-18.
  Accept connections   off   This computer isn't a device. Pairing makes it one.
  Be managed           off   This computer isn't a device.
```

`procy status` ohne `--switches` gibt aus, was es schon bisher ausgegeben hat. `procy service` und `procy status --switches`
funktionieren auch in der Bash-Version von `procy` auf dem Computer einer Person, die für sie das Programm `procy` ausführt.
Unter Linux kann ein normaler Benutzer die
`rport.conf` nicht lesen: Ohne `sudo` zeigt `procy status --switches`, ob der Client läuft, und empfiehlt, es für die Details
mit `sudo` auszuführen. Das Beispiel übergibt `sudo` den vollständigen Pfad, weil `sudo` auf manchen Systemen `/usr/local/bin`
nicht durchsucht. `--json` gibt dasselbe als JSON aus. Keiner der beiden Befehle zeigt je das Passwort des Clients.

### Was der Client selbst meldet {#what-the-client-says-itself}

`rport --print-switches` gibt die letzten beiden Schalter als JSON aus und beendet sich. Es liest nur die Konfigurationsdatei:
Es verbindet sich nicht und ändert nichts.

```shell
sudo rport --print-switches -c /etc/rport/rport.conf
```

Unter Windows:

```powershell
& 'C:\Program Files\rport\rport.exe' --print-switches -c 'C:\Program Files\rport\rport.conf'
```

```json
{
  "v": 1,
  "accept_connections": {
    "on": true,
    "device": {
      "id": "",
      "name": "erp-gateway",
      "server": "https://connect.procy.sh"
    },
    "tunnel_allowed": ["127.0.0.1:22", "127.0.0.1:11112"],
    "accept_from_server": null,
    "accept_people": null
  },
  "be_managed": {
    "on": true,
    "commands": true,
    "scripts": false,
    "file_reception": true
  },
  "client": {
    "version": "0.32.0"
  }
}
```

- `v` ist die Version des Formats.
- Ein leeres `id` oder `name` bedeutet, dass der Client die ID oder den Hostnamen des Systems verwendet.
- `tunnel_allowed` ist `null`, wenn jeder Dienst erlaubt ist.
- `accept_from_server` und `accept_people` sind `null`, wenn die `rport.conf` sie nicht setzt; dann wird beides angenommen.

Der Client schreibt dasselbe JSON bei jedem Start in `switches.json` in seinem Datenverzeichnis (`/var/lib/rport` unter Linux,
`C:\Program Files\rport\data` unter Windows bei Installation mit dem Installationsprogramm). Starten Sie den Client nach einer
Änderung der `rport.conf` neu.

Jeder Benutzer des Geräts darf die Datei lesen, sofern er das Datenverzeichnis öffnen kann. Manche Linux-Systeme legen dieses
Verzeichnis nur für den Benutzer des Clients an; dort braucht das Lesen weiterhin `sudo`. Die Datei enthält nie ein Passwort
oder andere Zugangsdaten. Kann der Client sie nicht schreiben, protokolliert er das und arbeitet normal weiter. Ältere Clients
schreiben sie nicht.

## procy service {#procy-service}

```shell
procy service status [--json]
procy service start | stop | restart [--yes]
procy service logs [-f] [-n LINES]
procy service install --pairing-code CODE --server URL [-- INSTALLER FLAGS]
procy service install --config FILE
procy service update [--unstable] [--server URL] [--wait | --no-wait] [-- UPDATE SCRIPT FLAGS]
procy service update --status [--json]
procy service uninstall [--server URL] [--yes]
```

| Befehl | Funktion |
| --- | --- |
| `status` | Version, Pfad und Dienstverwaltung des Clients, ob er läuft, seine Konfigurationsdatei und das Ergebnis des letzten Updates. |
| `start`, `stop`, `restart` | Startet, stoppt oder startet den Client mit der Dienstverwaltung des Systems neu und prüft, dass er danach läuft bzw. gestoppt ist. |
| `logs` | Das Protokoll des Clients: `log_file` aus der `rport.conf`, sonst das systemd-Journal. `-f` verfolgt es, `-n` legt die Anzahl der Zeilen fest. |
| `install --pairing-code` | Lädt das Installationsprogramm eines Kopplungscodes herunter und führt es aus, wie der Befehl aus **Gerät hinzufügen**. Seine Optionen folgen nach `--`. |
| `install --config` | Für einen von Hand installierten Client: registriert und startet den Dienst für eine gekoppelte `rport.conf`. |
| `update` | Führt das [Update-Skript](/docs/devices/client-pairing/#updating-clients) aus wie **Client update**. Seine Optionen folgen nach `--`; `--unstable` für den instabilen Kanal. In einem Terminal wartet es auf das Ergebnis, aus einem Skript nur mit `--wait`. `--no-wait` wartet nie. |
| `update --status` | Das Ergebnis des letzten Updates: `success`, `rolled_back`, `rollback_failed` oder `running`, mit Versionen und Zeiten. |
| `uninstall` | Entfernt den Client, wie es die Deinstallation des Installationsprogramms tut. Die Anmeldung einer Person bleibt bestehen. Es fragt vorher; `--yes` beantwortet die Frage. |

`--config FILE` ist für eine Konfigurationsdatei an einem anderen Ort. Es funktioniert mit `status`, `logs` und `install`; die
anderen Befehle verwenden immer den installierten Dienst.

`status`, `logs` (sofern das Protokoll lesbar ist) und `update --status` funktionieren als normaler Benutzer. Die anderen
brauchen root oder einen Administrator. Unter Linux, macOS und FreeBSD startet sich `procy`, wenn es ohne `sudo` in einem
Terminal ausgeführt wird, selbst erneut mit `sudo` und weist darauf hin; aus einem Skript gibt es den auszuführenden Befehl aus
und beendet sich mit 1. Unter Windows fragt es in einem Terminal nach erhöhten Rechten; aus einem Skript führen Sie es in einem
als Administrator geöffneten Terminal aus.

Auf einem System ohne `sudo` gibt `procy` den Befehl aus, der als root auszuführen ist.

`procy service update` und unter Linux `procy service uninstall` müssen Ihren Server kennen. Sie verwenden `--server` oder die
Adresse, die das Installationsprogramm oder das letzte Update in `procy.json` gespeichert hat. Ein Gerät, das installiert
wurde, bevor es `procy` gab, hat bis zu seinem ersten Update keine `procy.json`; fügen Sie bis dahin
`--server https://procy.sh` (oder die Adresse Ihres eigenen Servers) hinzu. Verwenden Sie `https`: Über einfaches `http` kann
jeder auf dem Weg das Skript verändern, das dann als Administrator läuft, und `procy` warnt davor.

Wenn Sie selbst `sudo procy` eingeben: Unter RHEL, Rocky und anderen Systemen, deren `sudo` `/usr/local/bin` nicht durchsucht,
erscheint „command not found“. Verwenden Sie dort `sudo "$(command -v procy)"`.

macOS und FreeBSD haben noch kein Installationsprogramm und kein Update-Skript: Dort weisen `install --pairing-code` und
`update` darauf hin und beenden sich mit 1. `install --config` und die anderen Befehle funktionieren.

### Über Procy selbst {#over-procy-itself}

Möglicherweise sind Sie über genau den Client mit dem Gerät verbunden, den Sie stoppen, zum Beispiel mit `procy ssh` oder als
Fernbefehl. `procy` berücksichtigt das:

- **`restart`** läuft im Hintergrund. Ihre Verbindung bricht ab, aber der Client wird wieder gestartet. Verbinden Sie sich
  erneut und sehen Sie sich `procy service status` an.
- **`stop` und `uninstall`** nehmen das Gerät offline, und niemand kann es über Procy zurückholen. Über die eigene Verbindung
  des Clients weist `procy` darauf hin und fragt vorher; aus einem Skript ändert es ohne `--yes` nichts. Dann führt es den
  Vorgang im Hintergrund zu Ende.

`procy` erkennt einen Fernbefehl und eine SSH-Sitzung, die über den Client dieses Geräts kommen. Eine Verbindung, die das Gerät
über ein anderes Gerät erreicht, kann es nicht erkennen. In einer Remotedesktop-Sitzung unter Windows kann es das nicht
unterscheiden und fragt daher immer.

### Deinstallieren unter Windows {#uninstalling-on-windows}

`procy service uninstall` entfernt einen Client, den das Installationsprogramm (Kopplung) eingerichtet hat. Einen per MSI
installierten Client entfernen Sie unter **Einstellungen → Apps**; `procy` weist darauf hin. Windows kann ein Programm nicht
löschen, während es läuft, daher führt `procy` die Deinstallation aus einer Kopie seiner selbst in einem Ordner unter
`C:\Windows\Temp` aus, den nur Administratoren öffnen können. Windows löscht diese Kopie beim nächsten Neustart.

### Exit-Codes {#exit-codes}

| Code | Bedeutung |
| --- | --- |
| 0 | Erledigt. Bei `update --status`: Das letzte Update war erfolgreich |
| 1 | Fehler |
| 2 | Falsche Verwendung |
| 10 | Ein Update läuft |
| 11 | Das Update wurde zurückgesetzt: Die alte Version läuft wieder |
| 12 | Das Update ist fehlgeschlagen, und das Zurücksetzen ebenfalls |
| 13 | Kein Update erfasst |

`procy service update` endet ebenfalls mit 11 und 12, wenn es auf das Ergebnis wartet.

## Zwei Identitäten {#two-identities}

Ein Gerät hat zwei Arten von Zugangsdaten, und `procy` verwendet nie die eine anstelle der anderen:

| | Die Anmeldung der Person | Die Zugangsdaten des Geräts |
| --- | --- | --- |
| Erstellt durch | `procy login` | Kopplung |
| Gespeichert in | `~/.config/procy` (Windows: `%APPDATA%\Procy`) dieses Benutzers | `/etc/rport/rport.conf` (Windows: `C:\Program Files\rport\rport.conf`) |
| Erlaubt | Was die Person tun darf, bis sie abläuft | Nur die Verbindung dieses Geräts zum Server |

- `procy service` und `procy status` senden die Zugangsdaten des Geräts nirgendwohin und geben sie nie aus.
- `procy login` schreibt nie unter `/etc/rport` oder `C:\Program Files\rport` und verweigert die Ausführung unter dem eigenen
  Konto des Clients (`rport` bzw. Lokales System unter Windows).
- Als root ausgeführt, übernimmt `procy service` die Adresse des Servers nur aus seiner Befehlszeile, aus
  `/etc/rport/procy.json` oder aus der `rport.conf`, nie aus der Anmeldung oder der Umgebung eines Benutzers.

`procy.json` (`/etc/rport/procy.json`, `C:\Program Files\rport\procy.json`) enthält die Kopplungsadresse und den Ort, an dem
`procy` installiert wurde. Sie enthält nie Zugangsdaten.

## Windows braucht kein SSH {#windows-needs-no-ssh}

Nichts im Installationsprogramm, im Update, im MSI oder in `procy service` fragt nach SSH oder installiert es. Remotedesktop
funktioniert ohne SSH.

## Ohne procy {#without-procy}

Auf einem Gerät ohne `procy` funktionieren dieselben Aufgaben wie bisher:

| Aufgabe | Linux | Windows |
| --- | --- | --- |
| Status | `systemctl status rport` | `Get-Service rport` |
| Neustart | `sudo systemctl restart rport` | `Restart-Service rport` (als Administrator) |
| Protokoll | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| Update | [das Update-Skript](/docs/devices/client-pairing/#updating-clients) | [das Update-Skript](/docs/devices/client-pairing/#updating-clients) |
| Letztes Update | `/var/lib/rport-update/status.json` | `C:\Program Files\rport\update\status.json` |

Unter Linux ohne systemd verwenden Sie `sudo rc-service rport restart` (OpenRC) oder `sudo service rport restart`.
