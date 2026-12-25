---
title: "Clients koppeln und aktualisieren"
weight: 20
slug: client-pairing
source_hash: f2f4e567af02b26c57afb9d95002e04dfb62dead36c45e4afc6c975ba4eec33e
---
{{< toc >}}

Die Kopplung installiert einen Client mit einem einzeiligen Befehl. Sie erzeugen einen Kopplungscode, führen den erzeugten
Befehl auf dem Gerät aus, und das Installationsprogramm richtet `rport` mit der richtigen Serveradresse, dem Fingerabdruck und
den Zugangsdaten ein. Derselbe Dienst liefert Ihnen auch ein Skript, mit dem Sie Clients sicher aktualisieren. Beim gehosteten
Procy ist die Kopplung immer eingeschaltet. Auf einem selbst gehosteten Server schalten Sie sie in der `rportd.conf` ein. Die
Schritte in der Weboberfläche finden Sie unter [Ein Gerät hinzufügen](/docs/devices/install-and-run-a-client/).

![Kopplung: in der Weboberfläche einen Code erzeugen, den Einzeiler auf dem Gerät ausführen, das Installationsprogramm richtet den Procy-Client ein, und der Client verbindet sich](/docs/images/procy-pairing.svg)

## So funktioniert die Kopplung {#how-pairing-works}

1. Die Weboberfläche erzeugt Client-Zugangsdaten und hinterlegt sie beim Server (`POST /pairing`). Der Server antwortet mit
   einem Kopplungscode und den Befehlen für Linux und Windows.
2. Auf dem Gerät lädt der Befehl `<server>/pairing/<code>` herunter. Der Server liefert ein Installationsprogramm, in das die
   Zugangsdaten, die Verbindungs-URL und der Fingerabdruck des Servers eingebaut sind: ein Shell-Skript für `curl` und `wget`,
   PowerShell für `Invoke-WebRequest`.
3. Das Installationsprogramm lädt das Client-Paket herunter, prüft es anhand der veröffentlichten Prüfsummen, schreibt die
   `rport.conf`, installiert den Dienst und startet ihn. Der Client verbindet sich.

Beim gehosteten Procy ist der Server `https://procy.sh`, und Clients verbinden sich mit `https://connect.procy.sh`.

### Sicherheit {#security}

- Ein Kopplungscode gibt Zugriff auf die Client-Zugangsdaten im Installationsprogramm. Codes bestehen aus 20 zufälligen
  Zeichen, sind nur einmal gültig und laufen nach einer Stunde ab (selbst gehostet: `code_ttl`).
- Codes werden im Arbeitsspeicher gehalten. Auf einem selbst gehosteten Server macht ein Neustart von `rportd` alle offenen
  Codes ungültig.
- Fehlgeschlagene Code-Abfragen werden pro IP-Adresse begrenzt, und die Antworten werden nie zwischengespeichert.
- Das Installationsprogramm lehnt ein Paket ab, dessen Prüfsumme nicht stimmt.

## Kopplung einschalten (selbst gehostet) {#enable-pairing-self-hosted}

Fügen Sie `/etc/rport/rportd.conf` einen Abschnitt `[pairing]` hinzu:

```toml
[pairing]
  enabled = true
  ## Öffentliche Basis-URL von rportd, die in den Befehlen verwendet wird. Standard ist [api] base_url,
  ## und ohne diese das Schema und der Host der jeweiligen Anfrage.
  url = "https://procy.example.com"
  ## Woher das Installationsprogramm die Client-Pakete lädt. Erforderlich.
  downloads_url = "https://procy.example.com/downloads"
  ## Wie lange ein Code gültig bleibt. Standard 1h.
  #code_ttl = "1h"
  ## Ein Code funktioniert nach dem ersten Download nicht mehr. Auf true setzen, um ihn bis zum Ablauf wiederverwenden zu können.
  #allow_code_reuse = false
```

Listen Sie in `[server] url` die Adressen auf, mit denen sich Clients verbinden sollen. Die erste ist der Standard in der
Weboberfläche. Unspezifizierte und Loopback-Adressen (`0.0.0.0`, `127.0.0.1`, `localhost`) werden nie an Clients weitergegeben.

```toml
[server]
  url = ["https://connect.example.com", "http://connect.example.com"]
```

Starten Sie den Server mit `sudo systemctl restart rportd.service` neu. Stellen Sie `rportd` über
[HTTPS](/docs/self-hosting/securing-rportd-with-https/) bereit, da die Installationsprogramme Zugangsdaten enthalten.

Mit eingeschalteter Kopplung stellt `rportd` diese Routen bereit:

| Route | Zugriff | Liefert |
| --- | --- | --- |
| `POST /pairing` | API-Administratoren | einen Kopplungscode und die Befehle für Linux und Windows |
| `GET /pairing/<code>` | jeder mit dem Code | das Installationsprogramm |
| `GET /pairing/update` | jeder | das Update-Skript für den Client |

Die [Status-API](/docs/api/) meldet `<url>/pairing` als `pairing_url`, daher findet die Weboberfläche die Adresse ohne weitere
Einrichtung.

### Die Client-Pakete bereitstellen {#serve-the-client-packages}

Das Installationsprogramm lädt nicht von GitHub herunter. Es erwartet die Client-Pakete unter `downloads_url` in dieser
Struktur:

```text
<downloads_url>/rport/stable/VERSION
<downloads_url>/rport/stable/SHA256SUMS
<downloads_url>/rport/stable/rport_linux_<arch>.tar.gz
<downloads_url>/rport/stable/rport_windows_x86_64.zip
```

`VERSION` enthält die Versionsnummer und `SHA256SUMS` die Prüfsummen der Archive. `<arch>` ist die Ausgabe von `uname -m`,
wobei `aarch64` zu `arm64` und `armv6l`/`armv7l` zu `armv6`/`armv7` wird. Nehmen Sie die Archive von der
[Release-Seite](https://github.com/pohcee/procy-server/releases/latest) und benennen Sie sie ohne die Version um. Für die Option
`-t` (unstable) veröffentlichen Sie dieselbe Struktur unter `rport/unstable/`. Um Tacoscript anzubieten, veröffentlichen Sie es
unter `<downloads_url>/tacoscript/stable/`.

Jeder statische Webserver funktioniert, zum Beispiel ein Ordner unter dem `doc_root` von `rportd`.

### Einen Code über die API erzeugen {#create-a-code-through-the-api}

Sie können einen Code ohne die Weboberfläche erzeugen. Dazu brauchen Sie einen Administrator und Client-Zugangsdaten, die der
Server akzeptiert, zum Beispiel vom [Endpunkt `/clients-auth`](/docs/self-hosting/client-authentication/):

```shell
curl -s -u admin:$TOKEN https://procy.example.com/pairing \
  -H "Content-Type: application/json" \
  --data-raw '{
    "connect_url": "https://connect.example.com",
    "fingerprint": "<FINGERPRINT>",
    "client_id": "client7",
    "password": "<CLIENT_PASSWORD>"
  }'
```

Die Antwort enthält `pairing_code`, `expires` und die Befehle in `installers.linux` und `installers.windows`. Der
Fingerabdruck wird unter **Einstellungen → Serverinfo** angezeigt.

## Clients aktualisieren {#updating-clients}

`GET /pairing/update` liefert das Update-Skript für den Client. Führen Sie es unter Linux als root oder unter Windows als
Administrator aus, auf dem Gerät oder als Fernbefehl. Am einfachsten geht es mit dem integrierten Bibliothekseintrag **Client
update** in der **Skriptbibliothek**: Führen Sie ihn auf einem Gerät, einer Client-Gruppe oder auf allen aus.

Von Hand unter Linux:

```shell
curl -fsSL https://procy.sh/pairing/update -o rport-update.sh && sudo sh rport-update.sh -n -m
```

Unter Windows:

```powershell
Invoke-WebRequest -UseBasicParsing https://procy.sh/pairing/update -OutFile rport-update.ps1
powershell -ExecutionPolicy Bypass -File .\rport-update.ps1 -m
```

Auf einem selbst gehosteten Server verwenden Sie statt `https://procy.sh` die Adresse Ihres eigenen Servers.

Auf einem Gerät mit [`procy`](/docs/devices/procy-on-a-device/) tut `procy service update` dasselbe: Es lädt das Update-Skript
von dem Server herunter, von dem das Gerät installiert wurde, und führt es so aus wie der Eintrag **Client update**.

```shell
procy service update
procy service update --status
```

Unter Windows fragt `procy service update` nach Administratorrechten, wenn Sie es in einem Terminal ausführen. Fügen Sie auf
einem Gerät, das installiert wurde, bevor es `procy` gab, bis zu seinem ersten Update `--server https://procy.sh` (oder die
Adresse Ihres eigenen Servers) hinzu. Der Bibliothekseintrag und die obigen Befehle funktionieren unverändert weiter.

Die Seite Geräte zählt einen Client als veraltet, wenn er älter ist als der neueste Client in Ihrer Geräteflotte oder als die
Version, die im stabilen Kanal Ihrer Download-Seite veröffentlicht ist (`<downloads_url>/rport/stable/VERSION`, die Version,
die das Update-Skript installiert), je nachdem, welche neuer ist. Der Server liest diese Datei alle 10 Minuten.

Das Update wird überwacht, damit ein fehlgeschlagenes Update ein Gerät nicht unerreichbar macht:

1. Das Skript lädt den neuesten Client herunter, prüft ihn anhand von `SHA256SUMS` und sichert das aktuelle Programm, die
   `rport.conf` und `procy` (sofern ein Installationsprogramm oder ein Update es dort abgelegt hat). Downloads, die wegen der
   Verbindung oder eines vorübergehenden Serverfehlers scheitern, werden erneut versucht, insgesamt bis zu 100 Sekunden lang.
   Eine fehlende Datei oder eine falsche Prüfsumme beendet das Update sofort; der Client läuft unverändert weiter.
2. Ein Supervisor, der getrennt vom Client gestartet wird (eine `systemd-run`-Unit unter Linux, eine als SYSTEM laufende
   Aufgabe unter Windows), stoppt den Client, installiert die neue Version und startet sie wieder. Enthält das neue Paket
   `procy`, installiert der Supervisor es im selben Schritt neben dem Client (`/usr/local/bin/procy`,
   `C:\Program Files\rport\procy.exe`), sofern dort nicht bereits ein anderes Programm dieses Namens liegt.
3. Der neue Client muss sich innerhalb von 120 Sekunden mit dem Server verbinden und weitere 20 Sekunden laufen. Gelingt das
   nicht, stellt der Supervisor das vorherige Programm und die vorherige Konfiguration wieder her und startet den Client neu. Er
   stellt auch das vorherige `procy` wieder her oder entfernt es, wenn das Gerät es vorher nicht hatte.

Als Fernbefehl ausgeführt, kehrt das Skript zurück, sobald der Supervisor gestartet ist, und der Client startet einige Sekunden
später neu. Das Ergebnis steht in `/var/lib/rport-update/status.json` unter Linux und in
`C:\Program Files\rport\update\status.json` unter Windows, neben einer `update.log`. Windows protokolliert außerdem im
Ereignisprotokoll Anwendung (Quelle `rport-update`). `status` ist `success`, `rolled_back` oder `rollback_failed`.
`procy service update --status` zeigt dasselbe Ergebnis, und sein Exit-Code unterscheidet die Fälle (siehe
[Exit-Codes](/docs/devices/procy-on-a-device/#exit-codes)).

Verwenden Sie `-t` für den instabilen Kanal. Um ein bestimmtes Paket zu installieren, übergeben Sie unter Linux
`-z <url or file>` (`tar.gz`, `deb` oder `rpm`; setzen Sie `PKG_SHA256`, um es zu prüfen) oder unter Windows
`-pkgUrl <url or file>`. Führen Sie das Skript mit `-h` aus, um alle Optionen zu sehen.

{{< hint type=note >}}
Windows-Versionen vor Windows 11 und Server 2022 beherrschen kein TLS 1.3. Haben Sie auf einem selbst gehosteten Server solche Geräte, lassen
Sie `tls_min` in `[api]` auf dem Standardwert `"1.2"`. Mit `"1.3"` können sie weder das Installationsprogramm noch das
Update-Skript noch den Client herunterladen.
{{< /hint >}}

## Clients auf eine neue Serveradresse umziehen (selbst gehostet) {#moving-clients-to-a-new-server-address-self-hosted}

Clients verbinden sich mit `server` aus ihrer `rport.conf` und versuchen `fallback_servers`, wenn dieser nicht erreichbar ist.
Um sie auf eine neue Adresse umzuziehen, zum Beispiel nach einem Domainwechsel, lassen Sie die alte Adresse funktionieren, bis
jeder Client umgezogen ist:

1. Lassen Sie die neuen Namen auf den Server zeigen und listen Sie sie in `[server] url` in der `rportd.conf` auf, zuerst den,
   den Clients zuerst verwenden sollen. Die anderen werden zu den Fallback-Servern der Clients:

   ```toml
   [server]
     url = ["http://connect.example.com", "http://eu.connect.example.com"]
   ```

   Starten Sie `rportd` neu. Neue Installationsbefehle verwenden jetzt die erste URL.
2. Führen Sie den integrierten Bibliothekseintrag **Switch server** auf einigen Test-Clients aus, dann auf den übrigen. Er
   ändert nur `server` und `fallback_servers` im Abschnitt `[client]` und startet den Client unter demselben Supervisor neu wie
   ein Update: Verbindet sich der Client nicht innerhalb von zwei Minuten neu, wird die vorherige `rport.conf`
   wiederhergestellt. Das Ergebnis steht in derselben `status.json`.
3. Verfolgen Sie den Fortschritt. Jedes Gerät zeigt den Hostnamen, mit dem es sich verbunden hat: **Verbunden über** auf der
   Registerkarte Übersicht des Geräts, `connected_host` in der API:

   ```text
   GET /api/v1/clients?fields[clients]=id,name,connected_host,disconnected_at
   ```

   Ein Client ist umgezogen, wenn sein `connected_host` einer der neuen Namen ist. Ein leeres `connected_host` bedeutet, dass
   sich der Client nicht mehr verbunden hat, seit der Server dies erfasst: Zählen Sie ihn als nicht umgezogen. Offline-Clients
   behalten den Namen ihrer letzten Verbindung, bis sie zurückkommen und umgestellt werden.
4. Lassen Sie den alten Namen auf den Server zeigen, bis jeder Client einen neuen Namen zeigt, plus eine Übergangszeit für
   Geräte, die selten online sind.
