---
title: "Ein Gerät hinzufügen: den Procy-Client installieren"
weight: 10
slug: install-and-run-a-client
source_hash: f4bd826a95c2ea743ad085824be75d37e4df83397bb7639c96fb486a3668798f
---
{{< toc >}}

Ein Gerät kommt zu Procy hinzu, wenn der Procy-Client (`rport`) darauf läuft und sich mit Ihrem Server verbindet. Diese Seite
zeigt, wie Sie den Client installieren: unter Linux und Windows mit dem einzeiligen Installationsbefehl aus der Weboberfläche,
unter macOS und anderen Systemen von Hand. Sie gilt für das gehostete Procy und für selbst gehostete Server.

## Mit dem Installationsprogramm (Linux und Windows) {#with-the-installer-linux-and-windows}

Die Weboberfläche erzeugt die Zugangsdaten des Geräts und gibt Ihnen einen einzeiligen Befehl, der den Client installiert und
konfiguriert. Das nennt sich [Kopplung](/docs/devices/client-pairing/). Beim gehosteten Procy funktioniert sie sofort. Auf
einem selbst gehosteten Server [schalten Sie die Kopplung](/docs/devices/client-pairing/#enable-pairing-self-hosted) zuerst ein.

1. Öffnen Sie **Geräte** und wählen Sie **Gerät hinzufügen**.
2. Geben Sie eine **ID** für das Gerät ein oder übernehmen Sie die erzeugte, dazu ein **Passwort** mit mindestens 12 Zeichen
   (Buchstaben, Ziffern und `_ + - . :`), und bestätigen Sie.
3. Wählen Sie im Dialog **Client installieren** die Verbindungs-URL, die das Gerät verwenden soll. Beim gehosteten Procy
   behalten Sie `https://connect.procy.sh` bei.
4. Wählen Sie die [Installationsoptionen](#installer-options).
5. Kopieren Sie den Befehl für das System des Geräts und führen Sie ihn auf dem Gerät aus.

Unter Linux als root oder mit `sudo`:

```shell
curl -fsSL https://procy.sh/pairing/<code> -o rport-installer.sh && sudo sh rport-installer.sh -x -r
```

Unter Windows in PowerShell als Administrator:

```powershell
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$url="https://procy.sh/pairing/<code>"
try {
  Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile "rport-installer.ps1"
} catch {
  Write-Warning "Download failed: $_"
  Remove-Item rport-installer.ps1 -ErrorAction SilentlyContinue
}
powershell -ExecutionPolicy Bypass -File .\rport-installer.ps1 -x -r
```

Das Installationsprogramm prüft, ob das Gerät den Server erreicht, lädt den Client herunter und prüft ihn, schreibt seine
Konfiguration, installiert ihn als Dienst und startet ihn. Verbindungsprobleme und vorübergehende Serverfehler werden eine
kurze Zeit lang erneut versucht; bleibt der Server unerreichbar, bricht das Installationsprogramm ab und meldet das. Einige
Sekunden später erscheint das Gerät auf der Seite **Geräte**.

Der Befehl enthält einen Code, der einmal funktioniert und nach einer Stunde abläuft. Schlägt der Download des
Installationsprogramms fehl (zum Beispiel mit „error: 404“ bei einem verwendeten oder abgelaufenen Code), wird nichts
ausgeführt. Für einen neuen Code öffnen Sie **Einstellungen → Gerätezugangsdaten**, suchen die ID des Geräts und wählen im
Aktionsmenü **Client installieren**.

Beim gehosteten Procy und auf jedem Server mit Postgres wird das Passwort nur als Hash gespeichert und kann daher nicht mehr
angezeigt werden, sobald der Dialog **Gerät hinzufügen** geschlossen ist. **Client installieren** bietet dann **Neues Passwort
erzeugen** an: Es ersetzt das Passwort der Zugangsdaten durch ein neues, zeigt es einmal an und erstellt damit den
Installationsbefehl. Ein Gerät, das bereits das alte Passwort verwendet, bleibt bis zu seiner nächsten Anmeldung (einem
erneuten Verbinden oder Neustart) verbunden und verbindet sich danach nicht mehr, bis Sie den Client mit dem neuen Befehl neu
installieren oder das neue Passwort in seine Einstellung `auth` eintragen. Die
[API](/docs/self-hosting/client-authentication/#manage-credentials-through-the-api) tut dasselbe mit
`POST /clients-auth/{id}/password`.

{{< hint type=note >}}
Jeder Satz Zugangsdaten ist für ein einziges Gerät gedacht. Um ein weiteres Gerät hinzuzufügen, wählen Sie erneut **Gerät
hinzufügen**.
{{< /hint >}}

### Installationsoptionen {#installer-options}

| Option | Flag | Funktion |
| --- | --- | --- |
| Remote-Skripte und -Befehle aktivieren | `-x` | Erlaubt Procy, beliebige [Befehle oder Skripte](/docs/automation/command-execution/) auf dem Gerät auszuführen. Ohne diese Option sind Fernbefehle ausgeschaltet. |
| Remote-Skripten und -Befehlen sudo-Rechte geben | `-s` | Nur Linux. Erlaubt dem Benutzer des Clients, alles mit `sudo` auszuführen (`/etc/sudoers.d/rport-all-cmd`). |
| Dateiübertragung aktivieren | `-r` | Erlaubt Ihnen, [Dateien an das Gerät zu senden](/docs/automation/file-reception/). |
| sudo-Rechte für die Dateiübertragung aktivieren | `-b` | Nur Linux. Erlaubt, empfangene Dateien an einen beliebigen Ort zu schreiben. Erfordert `-r`. |
| Tacoscript zusammen mit dem Procy-Client installieren | `-i` | Installiert zusätzlich Tacoscript, einen Skript-Interpreter. |

{{< hint type=note >}}
Unter Linux ignoriert das Installationsprogramm derzeit `-r` und `-b`: Nach jeder Installation ist der Dateiempfang
eingeschaltet, ohne sudo-Rechte. Das [Update-Skript](/docs/devices/client-pairing/#updating-clients) wendet beide Flags an.
Unter Windows ist der Dateiempfang nur mit `-r` eingeschaltet.
{{< /hint >}}

Das Linux-Installationsprogramm akzeptiert außerdem `-g <tag>` (ein Tag hinzufügen), `-a <user>` (den Client unter einem
anderen Benutzer als `rport` ausführen), `-l` (SELinux), `-d` (eine zufällige ID statt `/etc/machine-id`) und `-u`
(deinstallieren). Führen Sie `sh rport-installer.sh -h` aus, um die vollständige Liste zu sehen.

### Was das Installationsprogramm einrichtet {#what-the-installer-sets-up}

| | Linux | Windows |
| --- | --- | --- |
| Programm | `/usr/local/bin/rport` | `C:\Program Files\rport\rport.exe` |
| Konfiguration | `/etc/rport/rport.conf` | `C:\Program Files\rport\rport.conf` |
| Protokoll | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| Dienst | `rport` (systemd oder OpenRC) | `rport` |
| Läuft als | der Benutzer `rport` | Lokales System |
| [`procy`](/docs/devices/procy-on-a-device/) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`, im System-`PATH` |
| Dessen Einstellungen | `/etc/rport/procy.json` | `C:\Program Files\rport\procy.json` |

Installationsprogramme von Client-Releases, die `procy` enthalten, legen es außerdem neben den Client, sodass Sie den Client
auf dem Gerät mit `procy service` prüfen, neu starten und aktualisieren können (siehe
[procy auf einem Gerät](/docs/devices/procy-on-a-device/)). `procy.json` enthält die Kopplungsadresse, die
`procy service update` verwendet, und keine Zugangsdaten. Ist `/usr/local/bin/procy` bereits ein anderes Programm, lässt das
Installationsprogramm es in Ruhe und weist darauf hin. Wird `procy` auf diese Weise installiert, meldet das niemanden an.

Außerdem schreibt es eine [Attributdatei](/docs/devices/attributes/) mit der Stadt und dem Land des Geräts als Labels und unter
Debian, Ubuntu und SUSE die sudo-Regeln, die der Client zum Lesen des [Update-Status](/docs/devices/supervising-update-status/)
braucht.

Wie Sie Clients aktuell halten, steht unter [Clients aktualisieren](/docs/devices/client-pairing/#updating-clients).

## Von Hand (macOS und andere Systeme) {#by-hand-macos-and-other-systems}

Das Installationsprogramm deckt Linux und Windows ab. Unter macOS, FreeBSD oder einem System ohne Installationsprogramm
installieren Sie den Client von Hand. Sie brauchen:

- die **Verbindungs-URL**: `https://connect.procy.sh` beim gehosteten Procy oder die `[server] url` Ihres Servers;
- den **Fingerabdruck** des Servers, angezeigt unter **Einstellungen → Serverinfo**;
- eine **Client-ID und ein Passwort**: Legen Sie sie unter **Einstellungen → Gerätezugangsdaten** mit **Zugangsdaten
  hinzufügen** an.

Client-Pakete für jedes System finden Sie auf der [Release-Seite](https://github.com/pohcee/procy-server/releases/latest).

### macOS {#macos}

Laden Sie den Client herunter und legen Sie seine Verzeichnisse an:

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
curl -L -o rport-mac.tar.gz \
  "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_darwin_$(uname -m).tar.gz"
test -e /usr/local/bin/ || sudo mkdir /usr/local/bin
sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ rport
rport --version
tar tzf rport-mac.tar.gz | grep -qx procy && sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ procy
sudo mkdir -p /etc/rport /private/var/log/rport /private/var/lib/rport
sudo tar xzf rport-mac.tar.gz -C /etc/rport rport.example.conf
sudo mv /etc/rport/rport.example.conf /etc/rport/rport.conf
```

Tragen Sie Server, Zugangsdaten und Fingerabdruck in die Konfiguration ein:

```shell
CONNECT_URL="https://connect.procy.sh"
FINGERPRINT="<FINGERPRINT>"
CLIENT_ID="<CLIENT_ID>"
PASSWORD="<CLIENT_PASSWORD>"
CONFIG_FILE=/etc/rport/rport.conf
sudo sed -i '' "s|#*server = .*|server = \"${CONNECT_URL}\"|g" "$CONFIG_FILE"
sudo sed -i '' "s/#*auth = .*/auth = \"${CLIENT_ID}:${PASSWORD}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*fingerprint = .*/fingerprint = \"${FINGERPRINT}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = .*C.*Program Files.*/""/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = /log_file = /g" "$CONFIG_FILE"
```

Testen Sie ihn zuerst im Vordergrund:

```shell
sudo rport -c /etc/rport/rport.conf
```

Funktioniert er, gibt er nichts aus, und das Gerät erscheint in der Weboberfläche. Beenden Sie ihn mit Strg+C.

Der Client sollte unter einem eigenen Benutzer laufen, nicht als root und nicht als der eingebaute Benutzer `daemon`. Legen Sie
einen Systembenutzer `rport` an:

```shell
cat <<"EOF" | sudo bash
set -e
username="rport"
if id ${username} >/dev/null 2>&1; then echo "User ${username} exists"; exit 0; fi
for (( uid = 500;; --uid )); do
  if ! id -u $uid &>/dev/null && ! dscl /Local/Default -ls Groups gid | grep -q [^0-9]$uid\$; then
    dscl /Local/Default -create Groups/_$username
    dscl /Local/Default -create Groups/_$username Password \*
    dscl /Local/Default -create Groups/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Groups/_$username RealName "Procy client"
    dscl /Local/Default -create Groups/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username
    dscl /Local/Default -create Users/_$username NFSHomeDirectory /private/var/lib/rport
    dscl /Local/Default -create Users/_$username Password \*
    dscl /Local/Default -create Users/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Users/_$username RealName "Procy client"
    dscl /Local/Default -create Users/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username UniqueID $uid
    dscl /Local/Default -create Users/_$username UserShell /bin/sh
    dscl /Local/Default -delete /Users/_$username AuthenticationAuthority
    dscl /Local/Default -delete /Users/_$username PasswordPolicyOptions
    break
  fi
done
chown rport /private/var/log/rport /private/var/lib/rport
EOF
```

Installieren und starten Sie den Dienst mit `procy`, das zuerst prüft, ob die `rport.conf` einen Server und Zugangsdaten enthält:

```shell
procy service install --config /etc/rport/rport.conf
procy service status
```

Releases aus der Zeit vor `procy` enthalten kein `procy` im Archiv. Dann installieren und starten Sie den Dienst mit `rport`
selbst:

```shell
sudo rport --service install --service-user rport -c /etc/rport/rport.conf
sudo rport --service start
sudo launchctl list | grep "rport$"
```

Die erste Spalte zeigt die Prozess-ID, wenn der Client läuft, zum Beispiel `9942 0 rport`. Ein `-` stattdessen bedeutet, dass
der Dienst installiert ist, der Client aber nicht starten kann. Die übliche Ursache ist, dass der Benutzer `rport` nicht in
das Protokollverzeichnis schreiben kann. Um den Fehler zu sehen, setzen Sie `StandardOutPath` und `StandardErrorPath` in
`/Library/LaunchDaemons/rport.plist` auf Dateien unter `/tmp` und laden Sie den Dienst neu:

```shell
sudo launchctl unload /Library/LaunchDaemons/rport.plist
sudo launchctl load /Library/LaunchDaemons/rport.plist
sudo launchctl start rport
```

Der Dienst startet beim Hochfahren. `procy service restart` und `procy service logs` starten den Client neu und zeigen sein
Protokoll. Für macOS gibt es noch kein Update-Skript: Um den Client zu aktualisieren, ersetzen Sie `rport` (und `procy`) durch
die Dateien eines neueren Archivs und starten den Dienst neu.

### Andere Systeme {#other-systems}

Laden Sie auf anderen Systemen das Archiv für Ihr System und Ihre Architektur von der
[Release-Seite](https://github.com/pohcee/procy-server/releases/latest) herunter, kopieren Sie `rport` in ein Verzeichnis im
Suchpfad und gehen Sie von der mitgelieferten `rport.example.conf` aus: Setzen Sie `server`, `auth` und `fingerprint` im
Abschnitt `[client]`. Enthält das Archiv `procy` (zum Beispiel unter FreeBSD), kopieren Sie es neben `rport`, legen einen
Systembenutzer `rport` an und führen `procy service install --config <config file>` aus: Es registriert den Dienst, der als
Benutzer `rport` läuft, und startet ihn. Ohne `procy` registriert `rport --service install -c <config file>` ihn als Dienst,
sofern das System das unterstützt.

## Was das Gerät annimmt {#what-the-device-accepts}

Standardmäßig nimmt ein Gerät jede Verbindung an, die Procy zu ihm herstellen kann. Der Abschnitt `[connections]` seiner
`rport.conf` kann zwei Arten ablehnen:

```toml
[connections]
  ## Verbindungen, die der Procy-Server selbst herstellt: Terminal, Desktop, Dateien und Webseiten auf der Website, Laufwerke
  ## (procy mount), öffentliche Ports und ältere Versionen von procy. Diese können auf dem Server gelesen werden.
  #accept_from_server = true
  ## Personen, die procy auf ihrem eigenen Computer verwenden. Ihre Verbindungen sind bis zu diesem Gerät verschlüsselt.
  #accept_people = true
```

Starten Sie den Client nach einer Änderung neu.

**`accept_from_server = false`** lehnt ab, was der Procy-Server selbst tut: Terminal, Remotedesktop und Dateien der Website,
[Laufwerke](/docs/remote-access/drives/), [Port-Tunnel](/docs/remote-access/managing-tunnels/) einschließlich der eigenen
`remotes` des Geräts sowie `procy`-Verbindungen, die nicht bis zum Gerät verschlüsselt wären. Personen verbinden sich weiterhin
mit `procy ssh`, `procy rdp` und `procy forward`, verschlüsselt von ihrem Computer bis zum Gerät.

**`accept_people = false`** lehnt [`procy`](/docs/remote-access/connecting-with-procy/) auf den Computern von Personen ab:
`forward`, `connect`, `ssh`, `scp`, `rsync`, `sshfs` und `rdp`, auch in Skripten mit einem API-Token. Die Website, Laufwerke und
Tunnel funktionieren weiterhin, sofern nicht auch `accept_from_server` auf `false` steht.

- **Befehle, Skripte und Dateiempfang sind nicht betroffen.** Über sie wird das Gerät verwaltet; sie sind keine Verbindungen zu
  ihm und haben eigene Einstellungen.
- **`tunnel_allowed` gilt für beide**, wie bisher: Was angenommen wird, darf weiterhin nur die dort aufgeführten Ziele erreichen.
- **Die eigenen `remotes` des Geräts brauchen `accept_from_server`.** Mit `accept_from_server = false` ignoriert der Client
  sie, protokolliert `remotes are ignored: [connections] accept_from_server = false` und verbindet sich ohne sie.
- **Das Gerät setzt es durch.** Es weist eine Verbindung, die es nicht annimmt, ab, egal was der Server tut. Der Server kennt
  die Einstellungen ebenfalls und lehnt frühzeitig ab, mit einer Meldung, die sagt, was stattdessen funktioniert.

Die Seite des Geräts zeigt, was es annimmt: „Akzeptiert Verbindungen von“ „Dem Procy-Server“ und „Personen mit procy“, jeweils
mit Ja oder Nein. Ältere Clients haben diese Einstellungen nicht und nehmen beides an; ihre Seite zeigt nichts davon.

Nimmt ein Gerät den Server nicht an, meldet die Website „NAME nimmt keine Verbindungen an, die der Procy-Server herstellt, daher
kann die Website dort kein Terminal, keinen Desktop und keine Dateien öffnen. Von Ihrem Computer aus: …“ mit dem Weg hinein:
`procy ssh NAME` oder `procy rdp NAME` bei einem Windows-Gerät. Nichts unter Windows braucht SSH.

**Um einen Procy-Server unter fremder Kontrolle auszusperren**, setzen Sie beide auf `false`. Ein Server könnte sonst für den
Schlüssel einer Person seiner Wahl bürgen. Eine Liste von Schlüsseln von Personen, die das Gerät unabhängig von der Aussage des
Servers annimmt (`people_keys`), gibt es noch nicht. Mit beiden auf `false` bleiben nur Befehle, Skripte und Dateiempfang.

### Verbindungen, die eine Unterbrechung überstehen {#connections-that-survive-a-break}

Die `procy`-Verbindung einer Person (`ssh`, `scp`, `rsync`, `rdp`, `forward`) läuft nach einer kurzen Unterbrechung ihres
Wegs weiter: nach einem Neustart oder Update des Procy-Servers oder einem Netzwerkwechsel auf einer der beiden Seiten. Die
Anwendung sieht eine Pause und macht dann weiter; nichts geht verloren oder wird wiederholt. Währenddessen hält das Gerät seine
Verbindung zum Dienst (sshd, RDP, …) offen. Drei Einstellungen in `[connections]` steuern das:

```toml
[connections]
  #resume = true
  #resume_hold = '90s'
  #resume_memory = '64MiB'
```

- **`resume`** schaltet es mit `false` aus. Verbindungen enden dann bei einer Unterbrechung, wie bisher.
- **`resume_hold`** gibt an, wie lange das Gerät eine Verbindung hält, deren Weg unterbrochen ist, von `10s` bis `10m`. Danach
  schließt es die Verbindung zum Dienst.
- **`resume_memory`** ist der höchste Arbeitsspeicher für die Daten all dieser Verbindungen, von `1MiB` bis `4GiB`. Darüber
  hinaus funktionieren neue Verbindungen weiterhin, enden aber bei der nächsten Unterbrechung. Ein kleines Gerät kann `'8MiB'`
  setzen.

Ein unbrauchbarer Wert hält den Client nicht auf: Er protokolliert den Fehler und verwendet den Standard. Starten Sie den Client
nach einer Änderung neu.

Solange eine solche Verbindung offen ist, prüft das Gerät seine Verbindung zum Server alle 5 Sekunden und betrachtet sie als
verloren, wenn 20 Sekunden lang nichts angekommen ist. Solange es eine Verbindung hält, deren Weg unterbrochen ist, verbindet es
sich innerhalb von 5 Sekunden neu. Eine gehaltene Verbindung wird innerhalb von etwa 15 Sekunden geschlossen, wenn die Person
den Zugriff auf das Gerät verloren hat. Hat sich die Person während der Unterbrechung abgemeldet, kann niemand die Verbindung
fortsetzen, und sie wird am Ende ihrer Haltezeit geschlossen.

Was es nicht kann: Ein Neustart des Clients oder des `procy` der Person beendet die Verbindungen, wie bisher. Client, Server und
`procy` müssen die Funktion alle unterstützen; mit einer älteren Version funktionieren Verbindungen wie bisher.

## Die Verbindung prüfen {#check-the-connection}

Wenn das Gerät nicht erscheint:

- Sehen Sie sich das Protokoll des Clients an (siehe die Tabelle oben).
- Prüfen Sie, ob das Gerät den Server erreicht. Für das gehostete Procy siehe
  [Netzwerkanforderungen](/docs/hosted/network-requirements/#checking-from-a-device).
- Prüfen Sie, ob die Zugangsdaten unter **Einstellungen → Gerätezugangsdaten** noch existieren und kein anderes Gerät sie
  verwendet.

## Ein Gerät entfernen {#remove-a-device}

1. Deinstallieren Sie den Client auf dem Gerät: Führen Sie `procy service uninstall` aus (unter Windows fragt es nach
   Administratorrechten) oder unter Linux das Installationsprogramm mit `-u`; auf anderen Systemen ohne `procy` führen Sie
   `rport --service uninstall` aus und löschen die Dateien. Die `procy`-Anmeldung einer Person auf dem Gerät bleibt bestehen.
2. Löschen Sie in der Weboberfläche das Gerät und seine Zugangsdaten unter **Einstellungen → Gerätezugangsdaten**. Ein Gerät,
   dessen Zugangsdaten noch existieren, kann sich wieder verbinden.
