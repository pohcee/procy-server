---
title: 'Schnellstart: Procy-Server selbst hosten'
weight: 10
slug: quick-start
source_hash: 41385600a792bab695279d4bc236f052f08d0d17d9ee54b4dfc702a0c52d9b2a
---

{{< toc >}}

Installieren Sie den Procy-Server (`rportd`) auf Ihrem eigenen Rechner und verbinden Sie einen ersten Client (`rport`) von Hand. Diese Seite richtet sich an alle, die selbst hosten. Wenn Sie lieber keinen Server betreiben möchten, verwenden Sie gehostetes Procy: Wir betreiben es für Sie unter [procy.sh](https://procy.sh), und Sie beginnen mit der [Registrierung](/docs/hosted/getting-started/).

Es einmal von Hand zu tun, zeigt, was hinter den Kulissen passiert. Später fügen Sie Clients meist per [Kopplung](/docs/devices/client-pairing/) aus der Weboberfläche hinzu.

![Schnellstart: Server installieren, starten und den Fingerabdruck kopieren, einen Client verbinden, dann per SSH durch den Tunnel](/docs/images/procy-quick-start.svg)

## Die Programme herunterladen {#get-the-binaries}

Laden Sie aus dem [neuesten Release](https://github.com/pohcee/procy-server/releases/latest) herunter:

* den Server: `rportd_<version>_linux_x86_64.tar.gz`;
* den Client: `tar.gz`-Archive für Linux, macOS und FreeBSD auf vielen Architekturen, ein `zip` und ein `msi` für Windows sowie DEB- und RPM-Pakete.

Um aus dem Quellcode zu bauen, führen Sie `make build` aus; die Programme `rport` und `rportd` erscheinen im aktuellen Verzeichnis.

Die folgenden Befehle ermitteln zuerst die neueste Version:

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
```

## Ohne Installation ausprobieren {#try-it-without-installing}

Um Procy in Aktion zu sehen, führen Sie den Server unter einem beliebigen nicht privilegierten Konto aus:

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rportd_${VERSION}_linux_x86_64.tar.gz"
tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz rportd
KEY=$(openssl rand -hex 18)
CLIENT_PASSWORD=$(openssl rand -hex 12)
./rportd --log-level info --data-dir /var/tmp/ --key $KEY --auth client1:$CLIENT_PASSWORD
```

`rportd` lauscht auf Port 8080 auf Clients und schreibt seinen Fingerabdruck nach `/var/tmp/rportd-fingerprint.txt`. Clients prüfen anhand des Fingerabdrucks, dass sie mit Ihrem Server sprechen.

Verbinden Sie auf einem anderen Rechner einen Client und bilden Sie Port 2222 des Servers auf Port 22 des Clients ab:

```shell
./rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> <SERVER_IP>:8080 2222:22
```

Jetzt landet `ssh -p 2222 <SERVER_IP>` auf dem Client. Lassen Sie den Server-Port weg (`./rport ... 22`), wählt der Server einen freien. `./rportd --help` und `./rport --help` listen alle Optionen auf.

## Den Server installieren {#install-the-server}

Verwenden Sie einen Rechner im öffentlichen Internet, idealerweise mit einem DNS-Namen. Im Folgenden heißt er `procy.example.com`.

{{< hint type=caution >}}
**Betreiben Sie den Server nicht als root.** Er braucht keine root-Rechte, und `rportd` verweigert den Start als root, sofern Sie nicht `allow_root` setzen. Verwenden Sie einen nicht privilegierten Benutzer, meist `rport`.
{{< /hint >}}

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rportd_${VERSION}_linux_x86_64.tar.gz"
sudo tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rportd
sudo useradd -d /var/lib/rport -m -U -r -s /bin/false rport
sudo mkdir /etc/rport/ /var/log/rport/
sudo chown rport /var/log/rport/
sudo tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz -C /etc/rport/ rportd.example.conf
sudo cp /etc/rport/rportd.example.conf /etc/rport/rportd.conf
```

### Eigene Geheimnisse festlegen {#set-your-own-secrets}

`rportd` verweigert den Start mit den Platzhaltern und Beispielwerten aus `rportd.example.conf` (`<YOUR_SEED>`, `<YOUR_SECRET>`, `admin:foobaz`, `clientAuth1:1234`). Öffnen Sie `/etc/rport/rportd.conf` und setzen Sie:

* `key_seed` in `[server]`: eine zufällige Zeichenkette, aus der das Schlüsselpaar des Servers abgeleitet wird. Clients pinnen den resultierenden Fingerabdruck, bewahren Sie sie also auf und ändern Sie sie nie.
* Client-Zugangsdaten in `[server]`, zum Beispiel `auth = "client1:<a strong password>"`. Für Zugangsdaten pro Client siehe [Client-Authentifizierung](/docs/self-hosting/client-authentication/).
* API-Zugangsdaten in `[api]`, zum Beispiel `auth = "admin:<a strong password>"`. Die Beispielkonfiguration schaltet die API auf Port 3000 ein, und `rportd` startet sie nicht ohne Authentifizierung. Für mehrere Benutzer siehe [API-Authentifizierung](/docs/api-and-cli/api-authentication/).

So setzen Sie `key_seed` über die Kommandozeile:

```shell
KEY_SEED=$(openssl rand -hex 18)
sudo sed -i "s/key_seed = .*/key_seed = \"${KEY_SEED}\"/g" /etc/rport/rportd.conf
```

Lassen Sie `jwt_secret` leer: `rportd` erzeugt beim ersten Start eines und speichert es als `rportd-jwt-secret.txt` im Datenverzeichnis, sodass Anmeldungen Neustarts überstehen.

### Prüfen, ob er startet {#check-that-it-starts}

Starten Sie den Server im Vordergrund als Benutzer `rport`:

```shell
sudo -u rport rportd -c /etc/rport/rportd.conf --log-level info
```

Verfolgen Sie das Protokoll mit `tail -f /var/log/rport/rportd.log` und kopieren Sie den Fingerabdruck aus `/var/lib/rport/rportd-fingerprint.txt`: Ihre Clients brauchen ihn.

### Mit systemd betreiben {#run-it-with-systemd}

Beenden Sie `rportd` und registrieren Sie es als Dienst:

```shell
sudo rportd --service install --service-user rport --config /etc/rport/rportd.conf
sudo systemctl enable --now rportd
```

Dadurch wird `/etc/systemd/system/rportd.service` angelegt.

{{< hint type=note title="Ist die Verbindung verschlüsselt?" >}}
Immer. Clients sprechen mit dem Server über SSH innerhalb von HTTP, mit dem ECDSA-Schlüsselpaar des Servers. Der Fingerabdruck stellt sicher, dass sich ein Client nur mit Ihrem Server verbindet: Ohne ihn könnte sich ein Man-in-the-Middle als Ihr Server ausgeben und Ihre Tunnel übernehmen. Schalten Sie einen TLS-Reverse-Proxy davor, um SSH über HTTPS zu erhalten.
{{< /hint >}}

## Einen Client verbinden {#connect-a-client}

### Auf der Kommandozeile ausprobieren {#try-it-on-the-command-line}

Installieren Sie auf dem Client, hier `client1.example.com`, das Programm:

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_linux_x86_64.tar.gz"
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rport
```

Leiten Sie Port 2222 von `procy.example.com` an Port 22 des Clients weiter:

```shell
rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> --data-dir=/tmp \
  procy.example.com:8080 2222:0.0.0.0:22
```

Das Serverprotokoll zeigt den neuen Tunnel. `ssh -p 2222 procy.example.com` bringt Sie jetzt zum Client, obwohl er hinter einer Firewall steht.

### Einen Linux-Client mit systemd betreiben {#run-a-linux-client-with-systemd}

```shell
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rport
sudo useradd -d /var/lib/rport -U -m -r -s /bin/false rport
sudo mkdir /etc/rport/ /var/log/rport/
sudo chown rport /var/log/rport/
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /etc/rport/ rport.example.conf
sudo cp /etc/rport/rport.example.conf /etc/rport/rport.conf
sudo rport --service install --service-user rport --config /etc/rport/rport.conf
```

Bearbeiten Sie `/etc/rport/rport.conf`. Eine minimale Konfiguration:

```text
[client]
server = "procy.example.com:8080"
fingerprint = "<FINGERPRINT>"
auth = "client1:<CLIENT_PASSWORD>"
remotes = ['2222:22']
```

`remotes` richtet einen dauerhaften Tunnel ein: Port 22 des Clients wird zu Port 2222 des Servers. Lassen Sie es weg, um ohne Tunnel zu verbinden und Tunnel [bei Bedarf](/docs/remote-access/on-demand-tunnels/) zu öffnen.

```shell
sudo systemctl enable --now rport
```

### Einen Windows-Client betreiben {#run-a-windows-client}

Laden Sie `rport_<version>_windows_x86_64.zip` aus dem [neuesten Release](https://github.com/pohcee/procy-server/releases/latest) herunter und entpacken Sie es nach `C:\Program Files\rport`. Benennen Sie `rport.example.conf` in `rport.conf` um und bearbeiten Sie die Datei:

```text
[client]
server = "procy.example.com:8080"
fingerprint = "<FINGERPRINT>"
auth = "client1:<CLIENT_PASSWORD>"
remotes = ['3300:3389']
```

Damit wird Port 3389 (Remotedesktop) des Clients auf Port 3300 des Servers bereitgestellt. Testen Sie es in einer Eingabeaufforderung mit Administratorrechten:

```shell
cd "C:\Program Files\rport"
rport.exe -c rport.conf
```

Gibt es keine Fehler, versuchen Sie eine Remotedesktopverbindung zu `procy.example.com:3300`. Beenden Sie dann den Client mit Strg+C und registrieren und starten Sie ihn als Dienst:

```shell
rport.exe --service install -c rport.conf
sc start rport
```

Der Dienst startet beim Hochfahren. Um das zu ändern, führen Sie `sc config rport start=disabled` aus.

### Andere Systeme {#other-systems}

[Einen Client installieren und ausführen](/docs/devices/install-and-run-a-client/) behandelt macOS und die anderen Installationsprogramme.

## Konfigurationsdateien {#configuration-files}

Beide Programme lesen die mit `--config` (oder `-c`) angegebene Konfigurationsdatei. Die kommentierten Beispiele [`rportd.example.conf`](https://github.com/pohcee/procy-server/blob/main/rportd.example.conf) und [`rport.example.conf`](https://github.com/pohcee/procy-server/blob/main/rport.example.conf) liegen in den Release-Archiven und führen jede Einstellung auf. Kommandozeilenoptionen und Umgebungsvariablen haben Vorrang vor der Konfigurationsdatei.

## Updates {#upgrades}

Beenden Sie `rportd`, kopieren Sie das Datenverzeichnis (`/var/lib/rport`) an einen sicheren Ort, installieren Sie das neue Release und starten Sie es wieder. Es migriert seine Datenbanken beim Start. Bei Postgres folgen Sie stattdessen den [Postgres-Updates](/docs/self-hosting/postgres/#upgrades).

### Zurück von 0.38 auf 0.37 {#going-back-from-038-to-037}

0.37 startet nicht auf Datenbanken, die 0.38 migriert hat. Beenden Sie, solange 0.38 noch installiert ist, den Server, kopieren Sie das Datenverzeichnis und setzen Sie die Datenbanken auf 0.37 zurück:

```shell
sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.37
```

Installieren Sie dann 0.37 und starten Sie es. [Desktop-Aufzeichnungen](/docs/remote-access/session-recording/#remote-desktops) sind aus `recordings.db` verschwunden, ebenso die Desktop-Einstellung; Aufzeichnungen von Terminals bleiben. Ihre Bilder bleiben in `desktop-recordings` im Datenverzeichnis (oder in dem `desktop_directory`, das Sie festgelegt haben): Löschen Sie dieses Verzeichnis, um sie zu löschen. 0.37 öffnet Remotedesktops ohne Aufzeichnung.

Genehmigungen für einen [aufgezeichneten Remotedesktop](/docs/remote-access/access-requests/#recorded-remote-desktop-only) oder für beides enden, und ihre Anfragen werden zurückgezogen. Eine Client-Gruppe, die aufgezeichnete Desktops oder beides erlaubte, erlaubt nur noch aufgezeichnete Terminals, die engste Einstellung, die 0.37 kennt; in einer Organisation mit einer Gruppe nur aufgezeichneter Desktops enden auch die Genehmigungen für das Gerät und für ein aufgezeichnetes Terminal, und ihre Anfragen werden zurückgezogen, damit keine ein Terminal erlaubt, wo nur ein Desktop erlaubt war. Wer Zugriff braucht, fragt erneut an.

### Zurück von 0.36 auf 0.35 {#going-back-from-036-to-035}

0.35 startet nicht auf Datenbanken, die 0.36 migriert hat. Beenden Sie, solange 0.36 noch installiert ist, den Server, kopieren Sie das Datenverzeichnis wie unten beschrieben und setzen Sie die Datenbanken auf 0.35 zurück:

```shell
sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

Installieren Sie dann 0.35 und starten Sie es. Was nur 0.36 hat, ist weg: die weiteren Eingangs- und Ausgangsgeräte von [Tunneln zwischen Geräten](/docs/remote-access/tunnels-between-devices/) (jeder behält seine ersten), die Einstellung von Client-Gruppen, die [nur ein aufgezeichnetes Terminal](/docs/remote-access/access-requests/#recorded-terminal-only) vorschreiben, und die Genehmigungen dafür sowie der [Agentenzugriff](/docs/automation/agent-access/). Keine Genehmigung lässt mehr durch als zuvor: In einer Organisation, in der eine Client-Gruppe nur aufgezeichnete Terminals vorschrieb, enden die laufenden Genehmigungen für ein Gerät, ebenso die Genehmigungen der Agenten. Wer Zugriff braucht, fragt erneut an.

Um noch weiter zurück auf 0.34 zu gehen, setzen Sie die Datenbanken stattdessen auf dieselbe Weise auf 0.34 zurück.

### Zurück von 0.35 auf 0.34 {#going-back-from-035-to-034}

0.34 startet nicht auf Datenbanken, die 0.35 migriert hat: Es beendet sich mit `failed to open …: failed to migrate DB to the latest version: file does not exist`. Setzen Sie sie zuerst zurück, solange 0.35 noch installiert ist:

1. Listet `[oidc]` mehrere Anbieter auf, stellen Sie die Konfiguration mit einem Anbieter wieder her, wie unter [Zurücksetzen](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster) beschrieben.
2. Beenden Sie den Server und kopieren Sie das Datenverzeichnis:

   ```shell
   sudo systemctl stop rportd
   sudo cp -a /var/lib/rport /var/lib/rport.0.35
   ```

3. Setzen Sie die Datenbanken auf 0.34 zurück. Es gibt eine Zeile pro Datei aus:

   ```shell
   sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
   ```

4. Installieren Sie 0.34 und starten Sie es.

Geräte, Benutzer und ihre Sitzungen, Client-Gruppen und Tunnel zwischen Geräten bleiben erhalten. Was nur 0.35 hat, ist weg: [Zugriffsanfragen](/docs/remote-access/access-requests/) und ihre Einstellungen sowie Anmeldungen mit den anderen Anbietern. 0.34 zeichnet keine Terminals auf: `recordings.db` und `recording-modes.json` bleiben ungenutzt im Datenverzeichnis, und eine Organisation, die eine Aufzeichnung vorschreibt, bekommt Terminals ohne Aufzeichnung.

Um wieder vorwärtszugehen, installieren Sie 0.35 und starten es. Es migriert die Datenbanken erneut, und die Aufzeichnungen sind wieder da. Richten Sie Zugriffsanfragen erneut ein.

## Nächste Schritte {#next-steps}

* Installieren Sie die [Weboberfläche](/docs/self-hosting/web-ui/) und [schalten Sie HTTPS ein](/docs/self-hosting/securing-rportd-with-https/).
* Lesen Sie, wie Sie [den Server absichern](/docs/self-hosting/securing-the-server/).
* Lassen Sie Clients ohne Tunnel verbunden und öffnen Sie [Tunnel bei Bedarf](/docs/remote-access/on-demand-tunnels/).
* Um mehrere Server oder mehrere Organisationen auf einem Server zu betreiben, wechseln Sie zu [Postgres](/docs/self-hosting/postgres/).
