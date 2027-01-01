---
title: "procy-cli: die Procy-Befehlszeile"
weight: 20
slug: cli
source_hash: 00a0a0ede4f7e9a655c1b264f3bb0903a862091199886110f9cd924b48a513b3
---
{{< toc >}}

`procy` ist ein Programm, mit dem Sie im Terminal mit Geräten arbeiten: sie auflisten, SSH-Sitzungen und Remotedesktops öffnen,
Dateien kopieren und synchronisieren, Laufwerke einbinden, Ports weiterleiten und Tunnel öffnen, alles über Ihre Anmeldung bei
Procy. Es läuft unter Linux, macOS, FreeBSD und Windows und funktioniert mit dem gehosteten Procy und mit selbst gehosteten
Servern. Der Quellcode liegt unter [github.com/pohcee/procy-cli](https://github.com/pohcee/procy-cli).

## Installieren {#install}

Unter Linux, macOS und FreeBSD (zum Aktualisieren erneut ausführen):

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

Unter Windows in PowerShell (zum Aktualisieren erneut ausführen):

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Melden Sie sich dann an, mit dem Namen Ihres eigenen Servers, wenn Sie selbst hosten:

```shell
procy login --host procy.sh
```

Das Installationsprogramm installiert das neueste Release nur für Sie, ohne Administrator. Unter Linux, macOS und FreeBSD
führen die Befehle in `~/.local/bin` alle zu dem einen Programm, mit Vervollständigung für bash und zsh. Einige Befehle
verwenden Programme des Systems: `ssh`, `scp`, `rsync`, `sshfs` und für [Laufwerke](#procy-mount) FUSE 3. Das
Installationsprogramm sagt, welche fehlen, und installiert nichts weiter. Mit `PROCY_INSTALL_PACKAGES=yes` installiert es sie
mit Ihrem Paketmanager (Debian, Ubuntu, Fedora, openSUSE, Arch und deren Verwandte), wofür `sudo` eventuell nach Ihrem Passwort
fragt.

Unter Windows hat `procy.exe` dieselben Befehle außer `rsync` und `sshfs`. Das Installationsprogramm installiert außerdem den
Treiber für Laufwerke, wofür Windows nach einem Administrator fragt.

Die Befehle verwenden den Proxy in `HTTPS_PROXY` oder `ALL_PROXY` (auch SOCKS5) und beachten `NO_PROXY`. Hinter einem Proxy,
der HTTPS inspiziert, setzen Sie `PROCY_CA_FILE` auf dessen Zertifikat.

Um die Befehle unter Linux zu entfernen, führen Sie `~/.local/share/procy/cli/uninstall.sh` aus.

### Mit einem API-Token {#with-an-api-token}

Für Automatisierung oder statt einer Anmeldung erstellen Sie ein [API-Token](/docs/api-and-cli/api-authentication/) (Bereich
**Lesen + Schreiben**, da die Befehle Tunnel anlegen) und setzen dies in Ihrem Shell-Profil:

```bash
export PROCY_HOST=procy.sh                          # der Server; die API ist https://$PROCY_HOST/api/v1
export PROCY_CREDENTIALS='you@example.com:<api-token>'
```

Für einen selbst gehosteten Server setzen Sie `PROCY_HOST` auf dessen Hostnamen. Der Server muss über HTTPS erreichbar sein.

{{< hint type=note >}}
Die Befehle hießen früher `rport-*`. `rport-clients`, `rport-ssh` und die anderen werden weiterhin als Wrapper installiert, die
den passenden `procy-*`-Befehl ausführen, und `RPORT_HOST` / `RPORT_CREDENTIALS` werden weiterhin gelesen, wenn die
`PROCY_*`-Variablen nicht gesetzt sind. Wechseln Sie zu den neuen Namen; die alten werden in einem künftigen Major-Release
entfernt.
{{< /hint >}}

## Wie es Geräte findet und erreicht {#how-it-finds-and-reaches-devices}

Befehle nehmen ein Gerät über seinen **Namen** an, der genau einem Gerät entsprechen muss.

Um ein Gerät zu erreichen, verbinden sich `procy ssh`, `scp`, `rsync`, `sshfs` und `rdp` über Ihre Anmeldung, mit
[`procy connect`](#procy-connect): Auf dem Server wird kein Port geöffnet, und Ihr Computer braucht nur ausgehenden Port 443.
Was die Meldungen zur Verschlüsselung bedeuten, steht unter [Mit procy verbinden](/docs/remote-access/connecting-with-procy/).

Kann der Server das noch nicht, öffnen sie stattdessen einen [Tunnel bei Bedarf](/docs/remote-access/on-demand-tunnels/) zum
Port des Geräts (oder verwenden einen vorhandenen wieder), der nur von Ihrer aktuellen öffentlichen IP-Adresse aus erlaubt ist
und nach 5 Minuten Leerlauf geschlossen wird, und weisen darauf hin. Mit `--end-to-end` oder `PROCY_END_TO_END=1` brechen sie
stattdessen ab. Hat Ihre Organisation [öffentliche Ports](/docs/hosted/organizations/#public-ports) ausgeschaltet, brechen sie
ebenfalls ab, mit dem Exit-Code 2: „This Procy server can't connect through a sign-in, and public ports are off in your
organization. Ask an administrator.“

Ein Gerät kann Verbindungen ablehnen (siehe
[Was das Gerät annimmt](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Dann geben die Befehle die Meldung des
Servers aus, etwa „NAME doesn't accept connections from people's procy (its [connections] accept_people setting).“, und brechen
mit dem Exit-Code 2 ab. Es wird nichts anderes versucht.

Der SSH-Benutzername stammt aus den Standard-SSH-[Zugangsdaten](/docs/remote-access/terminal/#credentials) des Geräts; fügen Sie
welche auf der Registerkarte **Einstellungen → Zugangsdaten und Metadaten** des Geräts hinzu. Fehlen sie, wird der Tresoreintrag `ssh-user` des Geräts verwendet,
danach der Benutzername seiner RDP-Zugangsdaten: Ein Windows-Gerät braucht keine SSH-Zugangsdaten. Gelesen wird nur der
Benutzername: Bei SSH authentifizieren Sie sich wie gewohnt, zum Beispiel mit Ihrem SSH-Schlüssel.

Mit `--path direct-first` oder `--path direct` oder mit `PROCY_PATH` gehen die Daten direkt zum Gerät statt über den
Procy-Server. Siehe [Direkt zum Gerät](/docs/remote-access/connecting-with-procy/#straight-to-the-device).

## Befehle {#commands}

Alle Befehle zeigen mit `-h` oder `--help` eine Hilfe an.

### procy-clients {#procy-clients}

Listet Geräte mit ihrem Status, Hostnamen und der Anzahl der Tunnel auf.

```text
$ procy-clients
CLIENT_NAME   CLIENT_ID                              STATUS   HOSTNAME    TUNNELS
client-01     e0668077-d9b8-40aa-b5e6-420f38b05637   online   10.2.20.10  1
client-02     e0668077-d9b8-40aa-b5e6-420f38b05638   offline  10.2.20.11  0
```

* `--status=online` oder `--status=offline` (`-o` ist die Kurzform für online) filtert nach Status.
* `--json` gibt die unveränderte API-Antwort aus, für Skripte.

### procy forward {#procy-forward}

Leitet einen Port eines Geräts oder eines Hosts in dessen Netzwerk an `localhost` auf Ihrem Computer weiter:

```text
$ procy forward erp-gateway 11112
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
$ procy forward --local 8443 web-01 192.168.1.50:443
```

* `--local PORT` lauscht auf einem anderen lokalen Port als dem des Geräts. Ein belegter Port ist ein Fehler.
* `--end-to-end` lehnt Verbindungen ab, die nicht bis zum Gerät verschlüsselt wären.
* `--path` gibt an, welchen Weg die Verbindungen nehmen: `relay`, `direct-first` oder `direct`.
* `--wait SECONDS` gibt an, wie lange es auf einen Server oder ein Gerät wartet, der bzw. das kurz weg ist (60, sofern
  `PROCY_CONNECT_WAIT` keine andere Zeit angibt; `0` wartet nicht).

Es lauscht nur auf `127.0.0.1` und `::1`, bis zu Strg+C, einer Abmeldung, dem Verlust Ihres Zugriffs oder einer Ablehnung durch
das Gerät. Ist der Server oder das Gerät kurz weg, lauscht es weiter, und neue Verbindungen warten. Einzelheiten unter
[Mit procy verbinden](/docs/remote-access/connecting-with-procy/#forward-a-port).

### procy connect {#procy-connect}

Verbindet Standardeingabe und -ausgabe mit einem Port eines Geräts, für `ProxyCommand` in Ihrer SSH-Konfiguration und für
Skripte:

```text
procy connect --stdio --scheme ssh -- web-01 22
procy connect --check -- web-01 22
```

* `--stdio` reicht die Bytes durch; die Meldungen gehen an die Standardfehlerausgabe. `--quiet` lässt die ersten davon weg,
  aber nie den Satz, der sagt, dass die Verbindung nicht bis zum Gerät verschlüsselt ist.
* `--check` fragt den Server nur, ob Sie sich verbinden dürfen, und gibt seine Antwort als JSON aus. Es antwortet sofort,
  sofern nicht `--wait` oder `PROCY_CONNECT_WAIT` angegeben ist.
* `--wait SECONDS`: wie lange beim Verbinden gewartet wird, wenn der Server oder das Gerät kurz weg ist (standardmäßig 60,
  `0` wartet nicht). Siehe
  [Wenn der Server oder das Gerät kurz weg ist](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment).
* `--scheme` benennt den Dienst (`ssh`, `rdp`, `scp`, `rsync`, `sshfs`, `forward`) in der Tunnelaktivität.
* Eine bis zum Gerät verschlüsselte Verbindung läuft nach einer kurzen Unterbrechung ihres Wegs weiter, wo Server und Gerät das
  können; `PROCY_RESUME=0` schaltet das aus. Siehe
  [Verbindungen, die nach einer Unterbrechung weiterlaufen](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break).
* `--end-to-end` lehnt eine Verbindung ab, die nicht bis zum Gerät verschlüsselt wäre.
* `--path` gibt an, welchen Weg die Verbindung nimmt: `relay`, `direct-first` oder `direct`.

| Exit-Code | Bedeutung |
| --- | --- |
| `0` | erledigt |
| `1` | ein Fehler: das Netzwerk, ein Proxy, die Anmeldung ist abgelaufen |
| `2` | abgelehnt (kein Zugriff, Gerät offline, auf dem Gerät nicht erlaubt, ...); es wird nichts anderes versucht |
| `3` | der Procy-Server ist dafür zu alt; der Aufrufer kann stattdessen einen Tunnel öffnen |
| `4` | `--end-to-end`, und die Verbindung wäre nicht bis zum Gerät verschlüsselt |
| `5` | `--path direct`, und es gibt keine direkte Verbindung |

Ein Beispiel für `ssh_config` finden Sie unter [Mit procy verbinden](/docs/remote-access/connecting-with-procy/#your-own-ssh-configuration).

### procy-status {#procy-status}

Gibt den Status des Servers als JSON aus (`GET /status`).

### procy-ssh {#procy-ssh}

Öffnet eine SSH-Sitzung auf einem Gerät oder führt dort einen Befehl aus:

```text
procy-ssh client-01
procy-ssh client-01 "ls -l /tmp"
```

`-v` gibt zur Fehlersuche aus, was es tut, einschließlich des `ProxyCommand`, das es SSH übergibt. Die Prüfung des
Hostschlüssels wird übersprungen, wie bisher.

Unter Windows verwendet `procy ssh` den OpenSSH-Client von Windows (Einstellungen → System → Optionale Features →
OpenSSH-Client). Sonst braucht nichts in procy ihn.

### procy-rdp {#procy-rdp}

Öffnet das Remotedesktop-Programm Ihres Computers auf einem Gerät:

```text
procy rdp client-01
procy rdp -u 'CORP\jo' client-01
procy rdp client-01 3389 192.168.1.50
```

Der Geräteport ist `3389`, sofern Sie keinen anderen angeben. Mit einem dritten Argument verbinden Sie sich über das Gerät mit
einem anderen Host in dessen Netzwerk.

Es leitet einen freien lokalen Port an das Gerät weiter (wie [`procy forward`](#procy-forward)), startet darauf Ihr
Remotedesktop-Programm und beendet sich, wenn das Programm geschlossen wird. Es startet das erste Programm, das es findet:
Remotedesktopverbindung (Windows), FreeRDP, Remmina, KRDC, rdesktop oder unter macOS die App für `.rdp`-Dateien (Windows App).
Findet es keines, weist es darauf hin und verbindet nichts.

Der Benutzername ist der der Standard-Remotedesktop-[Zugangsdaten](/docs/remote-access/terminal/#credentials) des Geräts oder
der, den Sie mit `-u` angeben. Das Programm fragt nach dem Passwort: Gespeicherte Passwörter werden nicht verwendet.
`procy rdp` erfordert procy-cli 1.3.0 oder neuer.

### procy-scp {#procy-scp}

Kopiert Dateien auf ein Gerät oder von einem Gerät. Schreiben Sie die entfernte Seite als `<device name>:<path>`:

```text
procy-scp local-file.txt client-01:/tmp/remote-file.txt
procy-scp client-01:/var/log/syslog ./
```

### procy-rsync {#procy-rsync}

Synchronisiert Dateien oder Ordner mit rsync über SSH. `-d` löscht am Ziel Dateien, die in der Quelle nicht vorhanden sind
(`rsync --delete`):

```text
procy-rsync ./site/ client-01:/var/www/site/
procy-rsync -d client-01:/etc/nginx/ ./nginx-backup/
```

### procy-sshfs {#procy-sshfs}

Hängt einen Ordner eines Geräts mit SSHFS lokal ein:

```text
procy-sshfs client-01:/home/admin /mnt/client-01
```

### procy mount {#procy-mount}

{{< hint type=note >}}
Dies ist eine Beta, seit procy-cli 1.4.0. Bewahren Sie eine Sicherung wichtiger Dateien auf.
{{< /hint >}}

[Bindet einen Ordner eines Geräts](/docs/remote-access/drives/) oder eine Freigabe in dessen Netzwerk als Laufwerk dieses
Computers ein. Dafür wird auf Ihrem Computer kein SSH verwendet, und ein Windows-Gerät braucht ebenfalls keines.

```bash
procy mount web-01:/var/www ~/www               # ein Ordner eines Geräts
procy mount web-01://nas/projects ~/projects    # eine Freigabe, die das Gerät erreichen kann
procy mount 'office-pc:C:\Data' ~/data          # ein Ordner eines Windows-Geräts
procy mounts                                    # Ihre Laufwerke und was noch nicht gespeichert ist
procy mount                                     # dasselbe, und wie Sie den gemeinsamen Speicher einbinden, wenn Sie können
procy unmount ~/www
```

| Option | Funktion |
| --- | --- |
| `--as 'DOMAIN\user'` | meldet sich mit diesem Konto an: mit seinem in Procy gespeicherten Passwort, oder Sie werden gefragt |
| `--read-only` | ändert nichts auf dem Gerät |
| `--at-login` | bindet das Laufwerk bei jeder Anmeldung an diesem Computer erneut ein |
| `procy unmount --now` | wartet nicht auf Dateien, die noch nicht gespeichert sind; sie werden gesendet, wenn Sie das Laufwerk wieder einbinden |
| `procy unmount --forget` | beendet außerdem `--at-login` und löscht, was für das Laufwerk auf diesem Computer aufbewahrt wird |
| `procy unmount --all` | trennt alle Ihre Laufwerke |

`--forget` löscht auch Dateien, die noch nicht gespeichert sind, wenn Sie `--now` hinzufügen oder das Laufwerk nicht
eingebunden ist.

**Unter Linux** brauchen Sie FUSE 3 (das Paket `fuse3`), auf amd64 oder arm64. Beim ersten Mal lädt der Befehl das Programm
`procy-drive` aus dem [Release](https://github.com/pohcee/procy-cli/releases) seiner Version herunter und prüft es.

**Unter Windows** brauchen Sie weder Bash noch die anderen Befehle. Führen Sie dies in PowerShell aus. Es installiert
`procy.exe` und den Laufwerkstreiber [WinFsp](https://winfsp.dev), wofür Windows nach einem Administrator fragt:

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Melden Sie sich dann bei Ihrem Server an und binden Sie ein Laufwerk unter einem Laufwerksbuchstaben ein:

```shell
procy login --host procy.sh
procy mount office-pc:C:/ P:
```

Ein Gerät mit `accept_from_server = false` nimmt keine Laufwerke an. `procy mount` gibt dann „NAME doesn't accept connections
made by the Procy server (its [connections] accept_from_server setting).“ aus, unter Linux und macOS zusätzlich „Use procy
sshfs DEVICE instead.“, und bricht mit dem Exit-Code 2 ab.

### procy mount shared {#procy-mount-shared}

{{< hint type=note >}}
Dies ist eine Beta, seit procy-cli 1.16.0. Es braucht einen Server mit gemeinsamem Speicher (0.45.0 oder neuer).
{{< /hint >}}

Öffnet den [gemeinsamen Speicher](/docs/remote-access/shared-storage/) Ihrer Organisation als Laufwerk dieses Computers. Ein
Administrator schaltet ihn auf der Website ein und gibt Benutzergruppen Zugriff (**Einstellungen → Cloud-Speicher →
Gemeinsamer Speicher**).

```shell
procy mount shared S:                     # Windows: ein Laufwerksbuchstabe
procy mount shared ~/shared               # Linux: ein leerer Ordner
procy mount shared S: --read-only
procy mount shared S: --cache-size 20GB   # wie viel vom nur Gelesenen hier behalten wird (Standard 10 GiB)
procy unmount shared
```

Die Dateien gehen direkt zwischen diesem Computer und Google; der Server gibt nur Zugriff, jeweils für 15 Minuten, auf
die Ordner, die Ihre Benutzergruppen nutzen dürfen. Ordner, die Sie nur lesen dürfen, sind auf dem Laufwerk
schreibgeschützt, und Ordner, die Sie nicht sehen dürfen, werden nicht angezeigt. `--at-login` bindet es bei jeder
Anmeldung erneut ein, wie bei anderen Laufwerken. `--as` gilt nicht für den gemeinsamen Speicher: Er verwendet Ihre
Procy-Anmeldung. Wie `procy mount` funktioniert es unter Linux (amd64 und arm64) und Windows.

| Meldung | Was sie bedeutet |
| --- | --- |
| „shared storage isn't turned on in this organization“ | ein Administrator schaltet ihn auf der Website ein |
| „you have no access to shared storage“ | keine Regel gibt einer Ihrer Benutzergruppen Zugriff |
| ein Programm kann nicht speichern: schreibgeschützt | Sie dürfen diesen Ordner nur lesen. `procy mounts` zeigt da Wartendes mit „Read only: …“ |
| ein Programm kann nicht speichern: Datenträger voll | Procy-Speicher über der Größenbegrenzung. Wartendes bleibt hier (`procy mounts`) und geht später hoch |
| „Shared storage can't be used: …“ | der gemeinsame Speicher wurde ausgeschaltet, oder sein Ort kann gerade nicht genutzt werden |
| „An administrator ended this session of shared storage.“ | das Laufwerk wurde auf der Website getrennt. Ungespeicherte Dateien bleiben auf diesem Computer |
| „An administrator moved shared storage to another place.“ | binden Sie ihn erneut ein: `procy mount shared` |
| „this Procy server has no shared storage“ | der Server ist älter als 0.45.0 |

### procy storage {#procy-storage}

{{< hint type=note >}}
Dies ist eine Beta, seit procy-cli 1.15.0. Sie braucht einen Server mit Cloud-Speicher (0.44.0 oder neuer).
{{< /hint >}}

Sehen und steuern Sie den [Cloud-Speicher](/docs/remote-access/cloud-storage/) Ihrer Organisation: Kopien von Ordnern
der Geräte in Google Cloud Storage-Buckets sowie Cloud-Laufwerke. Eingerichtet werden sie auf der Website; diese Befehle
zeigen sie an und starten, pausieren und setzen Kopien fort.

```shell
procy storage locations          # die Speicherorte (Buckets) und wie Geräte sie erreichen
procy storage list               # jede Kopie und jedes Cloud-Laufwerk mit Zustand
procy storage list file-server   # die eines Geräts
procy storage run COPY           # eine Kopie jetzt starten, nicht erst bei der nächsten Prüfung
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # eine festgehaltene Kopie weiterlaufen lassen, die viele Dateien löschen würde
```

`COPY` ist die ID, die `procy storage list` anzeigt. `--json` gibt aus, was der Server geantwortet hat. Kopien starten,
pausieren, fortsetzen und weiterlaufen lassen dürfen nur Administratoren. Bei einem Server ohne Cloud-Speicher sagen die
Befehle das.

`procy storage drive` und `procy storage capabilities` sind für den Procy-Client auf einem Gerät, der damit
Cloud-Laufwerke betreibt. Sie sind nicht für Personen gedacht.

### procy operator {#procy-operator}

Für Plattformbetreiber, die Administratoren der Organisation `_system`: die
[Funktionen, die Betreiber einschalten](/docs/self-hosting/multi-tenancy/#operator-enabled-features), für jede
Organisation, und die Anfragen der Organisationen danach. Seit procy-cli 1.16.0, mit einem Server ab 0.45.0.

```shell
procy operator org show ORG                                # Funktionen und offene Anfragen einer Organisation
procy operator org set ORG procy-storage on --limit 50GB   # Procy-Speicher, mit der Größenbegrenzung der Organisation
procy operator org set ORG desktop-recordings off
procy operator requests                                    # die offenen Anfragen aller Organisationen
procy operator requests --decline ID --answer "TEXT"       # die Administratoren erhalten die Antwort per E-Mail
```

`ORG` ist die ID oder der Name einer Organisation. Eine Funktion einzuschalten schließt auch ihre offene Anfrage. Ohne
`--limit` behält die Organisation ihre Begrenzung oder die Standardbegrenzung des Servers. Den Procy-Speicher
auszuschalten beendet seinen Zugriff sofort, und seine Dateien werden nach 30 Tagen gelöscht, sofern er nicht vorher
wieder eingeschaltet wird. `--json` gibt aus, was der Server geantwortet hat. Alle anderen erhalten „Only Procy's
operators (administrators of the organization _system) may do this.“

### procy direct {#procy-direct}

Für Administratoren: [direkte Verbindungen](/docs/devices/direct-connections/).

```text
procy direct                                      # was für die Organisation eingestellt ist
procy direct path direct-first                    # wie procy verbindet, wenn ein Befehl nichts anderes sagt
procy direct key add 2026-a public.pem            # der Schlüssel, mit dem Ihre Webanwendung signiert
procy direct page add https://app.example.com     # ihre Seiten
procy direct tunnel DEVICE 8090                   # die Seiten diesen einen Port des Geräts erreichen lassen
procy direct tunnel DEVICE 8090 --path direct     # dasselbe, aber nie über den Procy-Server
procy direct port DEVICE 7651                     # ein UDP-Port, den der Router des Standorts an das Gerät weiterleitet
procy direct check DEVICE                         # ob direkte Verbindungen dort funktionieren können
```

`procy direct --help` listet alle Befehle auf. `--json` gibt aus, was der Server geantwortet hat.

### procy-tunnel {#procy-tunnel}

Öffnet einen Tunnel (oder verwendet einen vorhandenen wieder) und gibt aus, wie er erreichbar ist, für Ihre eigenen Skripte. Um
einen Port zu erreichen, ohne einen auf dem Server zu öffnen, verwenden Sie stattdessen [`procy forward`](#procy-forward). Das
zweite Argument ist der Geräteport (Standard `22`):

```text
$ procy-tunnel client-01
admin|usc1-1.connect.procy.sh|20417
$ procy-tunnel client-01 3389
|usc1-1.connect.procy.sh|20533
```

Die Ausgabe lautet `<ssh-user>|<host>|<port>`; für einen Remotedesktop (Port 3389) wird kein SSH-Benutzername gebraucht, und das
Feld ist leer. Geben Sie ein drittes Argument an, um stattdessen über das Gerät an einen anderen Host in dessen Netzwerk
weiterzuleiten; die Ausgabe ist dann `<host>|<port>`, und der Tunnel schließt nach 60 Minuten Leerlauf:

```text
$ procy-tunnel client-01 80 192.168.1.50
usc1-1.connect.procy.sh|20871
```

Ein Tunnel ist ein öffentlicher Port und muss daher von den [öffentlichen Ports](/docs/hosted/organizations/#public-ports)
Ihrer Organisation erlaubt sein. Ist er das nicht, gibt `procy tunnel` den Grund auf der Standardfehlerausgabe aus und bricht
mit dem Exit-Code 2 ab:

* **Öffentliche Ports aus:** „Public ports are off in your organization. Use procy forward DEVICE PORT instead.“ Bei SSH und
  Remotedesktop ergänzt es „(procy ssh DEVICE / procy rdp DEVICE connect without a port.)“
* **Eine IP-Liste ist erforderlich oder zu weit gefasst:** die Meldung des Servers, etwa „This organization allows public
  ports only with an IP list. Add the addresses that may connect.“

### procy-metadata {#procy-metadata}

Gibt alle [Tresor](/docs/automation/vault/)-Einträge eines Geräts als ein JSON-Objekt aus:

```text
$ procy-metadata client-01
{
  "ssh-user": "admin"
}
```

### procy credentials {#procy-credentials}

Listet die gespeicherten Zugangsdaten eines Geräts auf, ohne Passwörter oder Schlüssel. `--json` gibt sie als JSON aus:

```shell
procy credentials client-01
```

## Fehlerbehebung {#troubleshooting}

* **Authentication failed (HTTP 401):** Prüfen Sie `PROCY_CREDENTIALS` (Benutzername und Token). Die Befehle brechen beim
  ersten `401` ab, weil wiederholte Fehlschläge zu einer vorübergehenden Sperre führen.
* **Rate limited (HTTP 429):** zu viele fehlgeschlagene Versuche; warten Sie, bevor Sie es erneut versuchen.
* **Unable to find exact match for client:** Der Name trifft kein Gerät oder mehrere. Prüfen Sie es mit `procy-clients`.
* **Client is not connected:** Das Gerät ist offline.
* **Ein Proxy oder TLS-Inspektion:** Setzen Sie `HTTPS_PROXY` und für einen Proxy mit eigenem Zertifikat `PROCY_CA_FILE`;
  siehe [Proxys](/docs/remote-access/connecting-with-procy/#proxies).
* **Kein SSH-Benutzername für das Gerät:** Fügen Sie auf der Registerkarte **Einstellungen → Zugangsdaten und Metadaten** des Geräts SSH-Zugangsdaten hinzu, unter
  Windows RDP-Zugangsdaten.
