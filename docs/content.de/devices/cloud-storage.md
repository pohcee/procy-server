---
title: "Cloud-Speicher auf einem Gerät"
weight: 27
slug: cloud-storage
source_hash: be75e65db2c7f6292dedda55292d2fb237caecb409eb9d6a1a36c5fea1bfd265
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Cloud-Speicher braucht Version 0.44.0 oder neuer des Procy-Clients.
{{< /hint >}}

[Cloud-Speicher](/docs/remote-access/cloud-storage/) kopiert Ordner eines Geräts in einen Google Cloud Storage-Bucket
und richtet darauf Cloud-Laufwerke ein. Er wird auf der Website eingerichtet, aber die Arbeit erledigt das Gerät, und
seine `rport.conf` entscheidet, was die Website einrichten darf. Diese Seite behandelt die Seite des Geräts.

Kopien und Cloud-Laufwerke in den [gemeinsamen Speicher](/docs/remote-access/shared-storage/) der Organisation
funktionieren auf dem Gerät genauso: Gemeinsamer Speicher ist für es ein weiterer Speicherort, mit der ID `shared`.

## Die Einstellungen {#the-settings}

Cloud-Speicher gibt es in Clients ab 0.44.0. Der Abschnitt `[storage]` der `rport.conf` stellt ihn ein. Dies sind die Voreinstellungen:

```toml
[storage]
  ## On when [remote-commands] is on (its default); with remote commands off, off unless set to true
  #enabled = true
  ## Only these folders (with everything in them) may be copied or used for cloud drives. Not set: any.
  #allowed_paths = []
  ## Only these buckets may be used, exactly as named. Not set: any.
  #allowed_buckets = []
  ## A Google key file, for storage locations with the device's own access
  #google_credentials = ''
  ## The procy program that runs cloud drives, when it isn't next to rport
  #procy_path = ''
  ## Files that one copy transfers at once, 1 to 64
  #max_parallel = 8
```

Starten Sie den Client nach einer Änderung neu. Der Abschnitt darf nur einmal in der Datei vorkommen; unter Linux und
Windows setzen ihn die Installationsprogramme vor `[file-reception]`.

| Einstellung | Was sie bewirkt |
| --- | --- |
| `enabled` | `false` schaltet Cloud-Speicher aus: Die Website kann auf diesem Gerät nichts einrichten. Nicht gesetzt: an, aber aus bei `[remote-commands] enabled = false` |
| `allowed_paths` | die Ordner, die Kopien und Cloud-Laufwerke verwenden dürfen, mit allem darin; `\\host\share` für freigegebene Laufwerke; `Z:` für einen Buchstaben |
| `allowed_buckets` | die Bucket-Namen, die verwendet werden dürfen. Setzen Sie es auf Geräten, die ihren eigenen Google-Zugriff verwenden (siehe unten) |
| `google_credentials` | ein absoluter Pfad zu einer Google-Schlüsseldatei, für [den eigenen Zugriff des Geräts](/docs/remote-access/cloud-storage/#3-give-access). Nur der Pfad wird an den Server gemeldet, nie die Datei |
| `procy_path` | ein absoluter Pfad zu `procy`, wenn es nicht neben dem Client liegt |
| `max_parallel` | wie viele Dateien eine Kopie gleichzeitig überträgt |

Bei ausgeschalteten Fernbefehlen ist auch Cloud-Speicher aus, es sei denn, `enabled = true` ist gesetzt.

Mit [dem eigenen Zugriff des Geräts](/docs/remote-access/cloud-storage/#3-give-access) können die Administratoren der
Organisation jeden Bucket verwenden, den das Google-Konto des Geräts erreicht. Nennen Sie die Buckets in
`allowed_buckets`.

Ist `allowed_buckets` gesetzt, wird eine Kopie oder ein Cloud-Laufwerk in den
[gemeinsamen Speicher](/docs/remote-access/shared-storage/) abgelehnt, sofern der Bucket des gemeinsamen Speichers nicht
auch in der Liste steht. Die Ablehnung nennt den Bucket. Im gemeinsamen Speicher erreichen Geräte nur die Ordner ihrer
eigenen Kopien und Laufwerke, mit Tokens vom Server, nie mit ihrem eigenen Google-Zugriff. Ein Gerät erhält ein Token
für die Ordner, die es nur liest, und eines für die Ordner, in die es schreibt. Hätte eines davon mehr als 10 Ordner,
umfasst es stattdessen den einen Ordner, der sie alle enthält, etwa `devices/<Gerätename>/`.

Ein Fehler im Abschnitt, etwa ein relativer Pfad, schaltet Cloud-Speicher aus. Ansonsten startet und arbeitet der Client
wie gewohnt, und sein Protokoll sagt, was falsch ist.

### Nur einige Ordner erlauben {#allow-only-some-folders}

```toml
[storage]
  allowed_paths = ['D:\Exports', '\\nas01\exports', 'Z:']
  allowed_buckets = ['example-archive']
```

```toml
[storage]
  allowed_paths = ['/srv/exports', '/mnt/archive']
```

Damit ist eine Kopie von `D:\Exports\2026` erlaubt, eine Kopie von `D:\Finance` nicht, und ein Cloud-Laufwerk darf nur
den Buchstaben `Z:` verwenden. Ein Pfad wird geprüft, nachdem symbolische Links und `..` aufgelöst wurden.

### Was das Gerät ablehnt {#what-the-device-refuses}

Das Gerät prüft jede Kopie und jedes Cloud-Laufwerk, das der Server sendet. Was es ablehnt, zeigt auf der Website **Verweigert**, mit dem Grund:

| Ablehnung | Warum |
| --- | --- |
| **config**: „Von der Konfiguration dieses Geräts nicht erlaubt“ | nicht in `allowed_paths` oder `allowed_buckets`, oder ein Ordner oder Element, das nicht erlaubt ist (siehe unten) |
| **disabled** | `[storage] enabled = false`, oder der Abschnitt enthält einen Fehler |
| **unsupported** | ein Cloud-Laufwerk auf einem Gerät, das keines betreiben kann (siehe [Cloud-Laufwerke](#cloud-drives)) |
| **invalid** | eine Einstellung, die das Gerät nicht verwenden kann, etwa ein fehlerhaftes Zeitfenster |

Unabhängig von `allowed_paths` lehnt das Gerät außerdem ab:

* jeden Ordner, der der Datenordner des Clients ist oder ihn enthält, denn dort liegen seine Schlüssel;
* als Ordner, aus dem eine Kopie liest, einen, der der Datenordner des Clients oder seine Konfigurationsdatei ist oder diese enthält;
* einen Pfad, der über eine Windows-Junction oder einen anderen Einhängepunkt führt;
* bei `[file-reception] enabled = false`: Kopien mit „Herunterladen“ und in beide Richtungen sowie Cloud-Laufwerke, die
  nicht schreibgeschützt sind. Das Gerät nimmt dann nichts aus dem Cloud-Speicher an, so wie es keine an es gesendeten
  Dateien annimmt;
* als Ordner, in den eine Kopie schreibt (Kopien mit „Herunterladen“ und in beide Richtungen), oder als Ordner eines
  Cloud-Laufwerks: das Stammverzeichnis eines Datenträgers, etwa `C:\` oder `/`, einen schreibgeschützten Ordner (siehe
  unten) und einen Ordner, der ein `protected`-Ordner von [`[file-reception]`](/docs/automation/file-reception/) ist, in
  einem solchen liegt oder einen solchen enthält.

Die schreibgeschützten Ordner gelten immer, unabhängig von `[file-reception]`:

| System | Ordner |
| --- | --- |
| Linux, Unix | `/etc`, `/boot`, `/bin`, `/sbin`, `/lib`, `/lib32`, `/lib64`, `/usr`, `/root`, `/var/spool/cron`, `/var/lib/rport` |
| Windows | der Windows-Ordner, `Program Files`, `Program Files (x86)`, `ProgramData\Microsoft\Windows\Start Menu` |

Und auf jedem System: der Datenordner des Clients, der Ordner seiner Konfigurationsdatei und unter Windows der Installationsordner des Clients.

## Was das Gerät braucht {#what-the-device-needs}

**Kopien** funktionieren auf jedem System, auf dem der Client läuft. Das Gerät braucht HTTPS zu `storage.googleapis.com`
und, mit eigenem Zugriff, zu `oauth2.googleapis.com` (siehe
[Netzwerkanforderungen](/docs/hosted/network-requirements/#cloud-storage)). Kopien verwenden die Einstellung `proxy` des
Clients in `[client]`, sonst den Proxy des Systems.

**Gemeinsamer Speicher im Procy-Speicher** hat eine Größenbegrenzung. Solange er voll ist, hält ein Client ab 0.45.0
seine hochladenden Kopien an und startet sie von selbst wieder, sobald Platz ist. Ältere Clients erhalten dann nur
Lesezugriff, und ihre hochladenden Kopien zeigen Fehler, bis wieder Platz ist.

Eine Kopie eines freigegebenen Laufwerks, das in Procy gespeichert ist, liest die Freigabe selbst, über SMB, Port 445,
vom Gerät aus. Lehnt der Dateiserver das gespeicherte Passwort ab, hört das Gerät mit den Versuchen auf, damit das Konto
nicht gesperrt wird, bis das Passwort des freigegebenen Laufwerks in Procy geändert, die Kopie bearbeitet oder auf
**Jetzt ausführen** geklickt wird.

### Cloud-Laufwerke {#cloud-drives}

Cloud-Laufwerke brauchen Linux auf amd64 oder arm64 oder Windows sowie das Programm `procy` neben dem Client. Die
Installationsprogramme für Linux und Windows legen es dort ab (siehe [procy auf einem
Gerät](/docs/devices/procy-on-a-device/)). Der Client startet für jedes Cloud-Laufwerk ein `procy storage drive` und
startet es erneut, wenn es endet.

* **Linux**: FUSE 3, das Paket `fuse3`. Container haben oft kein `/dev/fuse`, und dann lässt sich nichts einbinden. Der
  Client läuft als Benutzer `rport`, also gehört das Laufwerk dem Benutzer `rport`. Für ein Laufwerk, das jedes Konto
  sieht, fügen Sie `user_allow_other` zu `/etc/fuse.conf` hinzu. Der Ordner des Laufwerks muss leer sein oder einer, den
  der Benutzer `rport` anlegen kann.
* **Windows**: der Treiber WinFsp, den das Installationsprogramm hinzufügt. Das Laufwerk gehört dem Dienst des Clients
  (Local System), daher sieht es jedes Konto des Geräts, als Netzlaufwerk.

Fehlt `procy` oder ist es zu alt, weist der Tab „Cloud-Speicher“ des Geräts darauf hin, und Kopien funktionieren weiterhin. Prüfen Sie es auf dem Gerät mit:

```shell
procy storage capabilities
```

## Wo das Gerät Dinge ablegt {#where-the-device-keeps-things}

Im Datenordner des Clients (`/var/lib/rport` unter Linux, `C:\Program Files\rport\data` unter Windows mit dem Installationsprogramm):

| Pfad | Was es ist |
| --- | --- |
| `storage.key` | der Geheimnisschlüssel des Geräts, beim ersten Start erzeugt (nur für den Client lesbar). Tokens und Passwörter für Cloud-Speicher sind damit verschlüsselt |
| `storage/copies/<copy id>/` | der Index jeder Kopie: worauf sich beide Seiten zuletzt geeinigt haben, und laufende Uploads |
| `storage/drives/<drive id>/` | der Cache jedes Cloud-Laufwerks, mit den noch nicht hochgeladenen Dateien |

* **Kopieren Sie `storage.key` nicht auf ein anderes Gerät.** Der Client ersetzt ihn nie von selbst. Geht er verloren,
  erzeugt der Client beim nächsten Start einen neuen, und der Server sendet neue Geheimnisse.
* **Den Index einer Kopie zu löschen** lässt den nächsten Lauf beide Seiten vollständig vergleichen. Was auf beiden
  Seiten gleich ist, wird nicht erneut kopiert, und dieser Lauf löscht nichts ohne **Weiter** auf der Website.
* **Der Index einer gelöschten Kopie** wird 7 Tage lang aufbewahrt, falls die Kopie zurückkommt.
* **Der Cache eines Cloud-Laufwerks** wird mit dem Laufwerk entfernt, sobald alles hochgeladen ist. Konnte etwas nicht hochgeladen werden, bleibt der Cache.

Das Gerät führt keine Liste seiner Kopien und Laufwerke. Nach einem Neustart des Clients starten sie wieder, wenn der
Server sie sendet, gleich nachdem sich der Client verbunden hat.

* **Wenn der Client stoppt**, haben Cloud-Laufwerke eine Sekunde zum Aushängen und werden nach drei Sekunden beendet.
  Noch nicht hochgeladene Dateien bleiben im Cache und werden hochgeladen, wenn das Laufwerk wieder startet.
* **Eine verlorene Verbindung** ändert nichts: Kopien und Laufwerke laufen weiter und melden sich, wenn das Gerät wieder da ist.
* **Ein Procy-Server ohne Cloud-Speicher** (älter als 0.44.0 oder mit ausgeschaltetem Cloud-Speicher): Verbindet sich
  das Gerät mit einem solchen, beendet es seine Kopien und Cloud-Laufwerke und löscht nichts. Kopien behalten ihren
  Index; Laufwerke laden hoch, was wartet, bis zu 10 Minuten lang, hängen sich dann aus und behalten ihren Cache. Sie
  starten wieder, wenn ein Server mit Cloud-Speicher sie sendet.

## Protokolle {#logs}

Der Client protokolliert Cloud-Speicher in seinem Protokoll (`/var/log/rport/rport.log`, `C:\Program
Files\rport\rport.log`), mit `storage` in jeder Zeile. Was `procy storage drive` protokolliert, steht ebenfalls dort,
unter `drive <id>`. Der Tab „Cloud-Speicher“ des Geräts auf der Website zeigt die letzten Fehler jeder Kopie und jedes
Laufwerks.

## Ausschalten {#turn-it-off}

Damit ein Gerät nichts in den Cloud-Speicher kopiert und keine Cloud-Laufwerke einrichtet:

```toml
[storage]
  enabled = false
```

Starten Sie den Client neu. Kopien und Cloud-Laufwerke werden beendet. Bereits kopierte Dateien bleiben, wo sie sind,
und nichts wird gelöscht. Noch nicht hochgeladene Dateien eines Cloud-Laufwerks bleiben in seinem Cache-Ordner. Der Tab
„Cloud-Speicher“ des Geräts zeigt „Bei NAME ist der Cloud-Speicher in der Konfiguration ausgeschaltet“ und behält seine
Kopien und Laufwerke, falls Sie ihn wieder einschalten.

Um ein Cloud-Laufwerk sauber zu entfernen, löschen Sie es zuerst auf der Website: Das Gerät lädt dann hoch, was wartet, bevor es das Laufwerk entfernt.

Clients älter als 0.44.0 haben keinen Cloud-Speicher und brauchen nichts.

### Wenn der Server ihn ausschaltet {#when-the-server-turns-it-off}

Ist der Cloud-Speicher des Servers ausgeschaltet oder ist der Server älter als 0.44, beendet ein Gerät mit 0.44, das mit
ihm verbunden ist, alle seine Kopien und Cloud-Laufwerke, auch die, die den eigenen Zugriff des Geräts verwenden. Nichts
wird gelöscht: Die Indizes der Kopien und die Caches der Laufwerke bleiben, mit den noch nicht hochgeladenen Dateien,
und alles startet wieder, wenn der Server die Einstellungen erneut sendet.
