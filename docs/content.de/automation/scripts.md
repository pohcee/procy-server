---
title: "Skripte und die Skriptbibliothek"
weight: 20
slug: scripts
source_hash: 954cdddf1b75c9be00b6c996660b9bc6f8b3b235fd2c5ef414de4083476fd6b4
---
{{< toc >}}

Die Skriptbibliothek bewahrt die Befehle und Skripte auf, die Sie häufig ausführen, jeweils mit einer Version für Linux, Windows
und macOS, einem vollständigen Änderungsverlauf und integrierten Einträgen, die Procy pflegt. Führen Sie einen Eintrag auf
gemischten Geräten aus, und jedes Gerät führt die Version für sein Betriebssystem aus. Diese Seite beschreibt auch, wie Skripte
auf einem Gerät laufen. Sie gilt für das gehostete Procy und für selbst gehostete Server.

## Bibliothekseinträge {#library-entries}

Ein **Bibliothekseintrag** hat einen Namen, eine Beschreibung, Tags und eine **Implementierung** pro Betriebssystem: Linux,
Windows und macOS. Jede Implementierung hat ihren eigenen Code, ihre Wahl für **Ausführen als** (Auto, Befehl oder Skript),
Interpreter, Arbeitsverzeichnis, Zeitlimit und sudo-Einstellung. Ein Eintrag braucht mindestens eine Implementierung.

Wenn Sie einen Eintrag ausführen, führt jedes Gerät die Implementierung für sein Betriebssystem aus. Ein Gerät, für dessen
Betriebssystem es keine Implementierung gibt, wird **übersprungen**: Es wird nichts an es gesendet, es erscheint in den
Ergebnissen als übersprungen und zählt nicht als Fehlschlag. Hat kein Ziel eine passende Implementierung, wird die Ausführung
abgelehnt.

Öffnen Sie **Befehle → Skriptbibliothek** im Menü, um alle Einträge mit ihren Betriebssystem-Kennzeichen, Tags und ihrer Version zu sehen.
Mit dem Suchfeld filtern Sie nach Name, Tag oder Typ.

### Einen Eintrag anlegen und bearbeiten {#create-and-edit-an-entry}

1. Klicken Sie auf **Neuer Eintrag**.
2. Geben Sie einen **Name** (eindeutig) ein und optional eine **Beschreibung** und Tags.
3. Fügen Sie für jedes unterstützte **Betriebssystem** eine Registerkarte hinzu und schreiben Sie dessen Code. Legen Sie
   **Interpreter**, **Arbeitsverzeichnis**, **Zeitlimit (Sekunden)** und sudo für dieses Betriebssystem fest. **Dieses OS
   entfernen** entfernt eine Implementierung.
4. Beschreiben Sie optional unter **Was wurde geändert** die Änderung; sie wird im Verlauf angezeigt.
5. Speichern Sie.

Sie können Code auch von der Seite Ausführen oder der Registerkarte Ausführen eines Geräts mit **In Bibliothek speichern**
sichern; er wird als Implementierung für das Betriebssystem gespeichert, das Sie unter **Speichern als Version für** wählen.

### Versionen und Verlauf {#versions-and-history}

Jedes Speichern erzeugt eine neue **Version** (1, 2, 3, ...). Nur die neueste Version, die **aktive Version**, wird ausgeführt;
ältere Versionen bleiben als schreibgeschützter Verlauf erhalten. **Verlauf** im Editor des Eintrags listet jede Version mit
dem, der sie gespeichert hat, dem Zeitpunkt und der Änderung auf. Wählen Sie eine Version, um ihre Änderungen zu sehen oder sie
mit einer anderen zu vergleichen, und **Diese Version wiederherstellen**, um sie wieder aktiv zu machen. Eine Wiederherstellung
speichert eine neue Version mit dem alten Inhalt, sodass nichts verloren geht.

Hat jemand anderes den Eintrag gespeichert, während Sie ihn bearbeitet haben, wird Ihr Speichern abgelehnt und Ihnen die neuere
Version angezeigt, damit Sie seine Änderung nicht versehentlich überschreiben.

**Selbst gehostet:** Begrenzen Sie mit dem Abschnitt `[library]` der `rportd.conf`, wie viele Versionen aufbewahrt werden. Beide
Werte sind standardmäßig `0` (alles behalten); die aktive Version und Version 1 werden nie entfernt.

```toml
[library]
  ## Nur die neuesten N Versionen jedes Eintrags behalten.
  keep_versions = 20
  ## Versionen entfernen, die älter als N Tage sind.
  keep_versions_days = 365
```

### Löschen und wiederherstellen {#delete-and-undelete}

Das Löschen eines Eintrags blendet ihn aus, behält aber seinen Verlauf. Setzen Sie auf der Seite Skriptbibliothek das Häkchen
bei **Gelöschte anzeigen**, um gelöschte Einträge zu sehen, und wählen Sie bei einem **Wiederherstellen**. Ein Eintrag, den ein
[Zeitplan](/docs/automation/schedules/) ausführt, kann nicht gelöscht werden; der Editor listet diese Zeitpläne unter
**Verwendet von** auf, damit Sie sie zuerst ändern oder entfernen können.

### Integrierte Einträge {#built-in-entries}

Procy liefert einige Einträge mit, gekennzeichnet als **Integriert**. Sie sind schreibgeschützt und werden mit jedem
Procy-Release aktualisiert (der Verlauf zeigt „Updated with Procy _version_“). Klicken Sie auf **Duplizieren**, um eine eigene,
bearbeitbare Kopie zu erstellen.

| Eintrag | Funktion | Linux | Windows |
| --- | --- | --- | --- |
| **Client update** | Aktualisiert den Client auf die neueste stabile Version, wenn diese neuer ist; setzt zurück, wenn er sich nicht neu verbindet. | sh, sudo | PowerShell |
| **OS updates** | Installiert alle ausstehenden Betriebssystem-Updates und startet den Host bei Bedarf neu. | sh, sudo, 30 Min. | PowerShell, 60 Min. |
| **Restart** | Startet den Host 1 Minute nach der Rückmeldung neu; verweigert dies auf einem Host, auf dem der Procy-Server läuft. | sh, sudo | PowerShell |
| **Switch server** | Richtet den Client auf die Verbindungsadressen des Servers aus; setzt zurück, wenn er sich nicht neu verbindet. | sh, sudo | PowerShell |

**OS updates** funktioniert unter Linux mit apt (Debian, Ubuntu, Proxmox VE), dnf oder yum (RHEL-Familie) und zypper (SUSE). Es
wartet bis zu 10 Minuten auf bereits laufende automatische Updates, beachtet zurückgehaltene Pakete und behält lokale
Konfigurationsdateien bei. Ein `apt-get update`, das die Sperre der Paketlisten über eine Stunde lang hält, gilt als hängend und
wird beendet. Hat der Mirror einige Pakete nicht mehr (404, häufig, sobald ein Betriebssystem-Release keinen Support mehr hat),
aktualisiert die Ausführung die Paketlisten, versucht es noch einmal und schlägt dann mit diesem Grund fehl: Aktualisieren Sie
das Betriebssystem. Lassen sich die Paketlisten wegen eines Netzwerk- oder Serverproblems nicht aktualisieren, wartet die
Ausführung 30 bis 90 Sekunden und versucht es erneut, insgesamt bis zu 3 Mal. Dann schlägt sie fehl oder installiert, falls apt
zumindest einige der Listen aktualisieren konnte, was diese anbieten, und vermerkt das im Ergebnis. Ein
Host, auf dem der Procy-Server läuft, wird nie automatisch neu gestartet. Das Ergebnis wird auf dem Gerät nach
`/var/lib/procy-os-updates/last.json` geschrieben.
Unter Windows werden das Suchen nach Updates und ihr Herunterladen nach einem Netzwerk- oder Serverfehler ebenfalls bis zu 3 Mal
versucht. Die Installation wird nach einem solchen Fehler auf keinem System wiederholt.
Wenn die Ausführung endet, bittet der Server das Gerät, seinen Update-Status erneut zu melden, sodass die Geräteliste das
Ergebnis zeigt, ohne auf die nächste Prüfung des Clients zu warten.

**Client update** und **Switch server** laden zuerst das Update-Skript für den Client herunter. Schlägt die Verbindung fehl oder
antwortet der Server mit einem vorübergehenden Fehler, versuchen sie es bis zu 75 Sekunden lang erneut, mit wachsenden zufälligen
Pausen; die Ausgabe weist darauf hin. Das Update-Skript macht dasselbe beim Client-Paket (siehe
[Clients aktualisieren](/docs/devices/client-pairing/#updating-clients)).

**Restart** plant den Neustart in 1 Minute, damit die Ausführung zuerst zurückmeldet. Führen Sie ihn auf den Geräten aus, die
**Neustart ausstehend** zeigen: Filtern Sie auf der Seite Geräte nach **Neustart ausstehend**, wählen Sie sie aus und klicken
Sie auf **Restart**. Ein Host, auf dem der Procy-Server läuft, wird nicht neu gestartet; duplizieren Sie den Eintrag und setzen
Sie `FORCE=yes` (Linux) oder `$Force = $true` (Windows), wenn Sie das wirklich wollen. Das Ergebnis wird unter Linux nach
`/var/lib/procy-restart/last.json` geschrieben.

Integrierte Einträge laufen als Skripte und verwenden unter Linux sudo, daher braucht das Gerät **Remote-Skripte und -Befehle
aktivieren** und **Remote-Skripten und -Befehlen sudo-Rechte geben** (Installationsoptionen `-x` und `-s`).

**Selbst gehostet:** **Client update** und **Switch server** laden das Update-Skript für den Client vom integrierten
Kopplungsdienst Ihres Servers herunter, daher muss `[pairing] enabled` eingeschaltet sein, und der Server braucht seine
öffentliche Adresse (`[pairing] url` oder ersatzweise `[api] base_url`). Ohne diese wird die Ausführung mit „enable [pairing]
and set its url (or api.base_url)“ abgelehnt. **Switch server** setzt die in `[server] url` aufgeführten Adressen. Siehe
[Client-Kopplung](/docs/devices/client-pairing/).

### Einen Eintrag ausführen {#run-an-entry}

* Seite **Ausführen** oder Registerkarte **Befehle → Ausführen** eines Geräts: Wählen Sie **Bibliothekseintrag**, dann den Eintrag und die
  Ziele, und klicken Sie auf **Ausführen**. Die Seite zeigt die aktive Version, die Betriebssysteme unter **Implementiert für**
  und wie sich die Ziele aufteilen, zum Beispiel „3 Linux, 1 Windows, 1 macOS übersprungen“. Die Ausgabe trifft live ein, wie
  bei eingegebenem Code.
* **Aus Bibliothek einfügen** im Code-Editor kopiert stattdessen eine Implementierung in den Editor, um sie vor dem Ausführen zu
  ändern. Änderungen an der Kopie ändern den Eintrag nicht.
* **Zeitpläne**: Ein Zeitplan kann einen Eintrag ausführen; jede Ausführung verwendet die zu diesem Zeitpunkt aktive Version des
  Eintrags. Siehe [Zeitpläne](/docs/automation/schedules/).

Jeder Job hält den Eintrag, die Version und die ausgeführte Betriebssystem-Implementierung fest.

### Bibliothekseinträge über die API {#library-entries-through-the-api}

Die Beispiele verwenden ein [API-Token](/docs/api-and-cli/api-authentication/) und das gehostete Procy:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Einen Eintrag anlegen:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/library/entries" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Disk usage",
    "description": "Shows free space",
    "tags": ["diagnostics"],
    "implementations": {
      "linux":   {"kind": "command", "code": "/usr/bin/df -h", "interpreter": "",
                  "is_sudo": false, "cwd": "", "timeout_sec": 60},
      "windows": {"kind": "script", "code": "Get-PSDrive -PSProvider FileSystem", "interpreter": "powershell",
                  "is_sudo": false, "cwd": "", "timeout_sec": 60}
    }
  }' | jq
```

Die Betriebssystem-Schlüssel sind `linux`, `windows` und `darwin` (macOS). `kind` ist `auto`, `command` oder `script`.

Ihn ausführen. Der Körper nimmt dieselben Ziele und Optionen wie
[Befehle für mehrere Geräte](/docs/automation/command-execution/#several-devices) (`client_ids`, `group_ids`, `tags`,
`execute_concurrently`, `abort_on_error`) und liefert einen Multi-Job zurück:

```shell
ENTRY_ID=4943d682-7874-4f7a-999c-b4ff5493fc3f
curl -s -u "$CREDS" -X POST "$PROCY/library/entries/$ENTRY_ID/run" \
  -H 'Content-Type: application/json' \
  --data-raw '{"group_ids": ["web-servers"], "execute_concurrently": true}' | jq
```

| Methode und Pfad | Funktion |
| --- | --- |
| `GET /library/entries` | Einträge auflisten. Filter `filter[name]`, `filter[tags]`, `filter[os]`, `filter[builtin]`, `filter[deleted]=true`; `sort`; Seitenaufteilung. |
| `POST /library/entries` | Einen Eintrag anlegen (Version 1). |
| `GET /library/entries/{id}` | Ein Eintrag mit seinen Implementierungen. |
| `PUT /library/entries/{id}` | Eine neue Version speichern: der ganze Eintrag plus `base_version`; `409 Conflict`, wenn das nicht die aktive Version ist. Optional `message`. |
| `DELETE /library/entries/{id}` | Löschen. `409` mit den Zeitplänen, die ihn verwenden, falls vorhanden. |
| `POST /library/entries/{id}/undelete` | Wiederherstellen. |
| `GET /library/entries/{id}/used-by` | Die Zeitpläne, die den Eintrag ausführen. |
| `GET /library/entries/{id}/versions` | Die Versionen (Metadaten). |
| `GET /library/entries/{id}/versions/{n}` | Der Inhalt einer Version. |
| `POST /library/entries/{id}/versions/{n}/restore` | Version `n` als neue Version wiederherstellen (`base_version` mitsenden). |
| `POST /library/entries/{id}/run` | Auf Geräten ausführen. |

Die älteren Endpunkte `/library/scripts` und `/library/commands` funktionieren weiterhin, als Ansichten von Einträgen mit einer
Hauptimplementierung, sind aber veraltet. Verwenden Sie für neue Skripte `/library/entries`.

## Wie Skripte auf einem Gerät laufen {#how-scripts-run-on-a-device}

Code läuft als **Skript**, wenn Sie Skript wählen oder wenn Auto mehrere Zeilen oder eine `#!`-Zeile erkennt. Das Gerät:

1. schreibt das Skript in eine temporäre Datei mit zufälligem Namen in `{data_dir}/scripts` (unter Linux meist
   `/var/lib/rport/scripts`),
2. führt es mit dem Interpreter aus, zum Beispiel `sh /var/lib/rport/scripts/f68a779d-....sh` oder unter Windows
   `powershell -executionpolicy bypass -file C:\...\f68a779d-....ps1`,
3. löscht die Datei, ob das Skript erfolgreich war oder nicht.

### Ausführung von Skripten {#scripts-execution}

Skripte brauchen in der `rport.conf` des Geräts sowohl eingeschaltete Fernbefehle als auch eingeschaltete Fernskripte. Die
Installationsoption **Remote-Skripte und -Befehle aktivieren** (`-x`) schaltet beides ein.

```toml
[remote-commands]
  enabled = true

[remote-scripts]
  enabled = true
```

Skripte werden nicht gegen die Befehls-Allowlist geprüft (siehe
[Ihre Umgebung absichern](/docs/automation/command-execution/#securing-your-environment)); schalten Sie `[remote-scripts]` also
auf einem Gerät aus, das nur erlaubte Befehle ausführen soll.

### Einen Interpreter anpassen {#customizing-an-interpreter}

Der Standard-Interpreter ist `/bin/sh` unter Linux und macOS (oder der Interpreter in der `#!`-Zeile des Skripts) und `cmd`
unter Windows. Weitere Werte:

* `powershell` unter Windows.
* `tacoscript` unter Linux und Windows (siehe [unten](#tacoscript)).
* Ein absoluter Pfad zu einem Interpreter Ihrer Wahl, etwa `/usr/local/bin/zsh` oder
  `C:\Program Files\PowerShell\7\pwsh.exe`. Unter Linux und macOS muss er `-c` akzeptieren. Unter Windows wird, wenn der Pfad
  „powershell“ enthält (in beliebiger Schreibweise), `-Noninteractive -executionpolicy bypass -File` automatisch hinzugefügt.
* Ein auf dem Gerät definierter **Alias** im Abschnitt `[interpreter-aliases]` der `rport.conf`. Der Alias kann auch die
  Ein- und Ausgabekodierung festlegen:

  ```toml
  [interpreter-aliases]
    pwsh7 = 'C:\Program Files\PowerShell\7\pwsh.exe'
    pwsh7enc = ['C:\Program Files\PowerShell\7\pwsh.exe', 'windows-1252', 'cp437']
    bash = 'C:\Program Files\Git\bin\bash.exe'
  ```

  Senden Sie dann `pwsh7` als Interpreter.

### Ein Skript über die API ausführen {#run-a-script-through-the-api}

Senden Sie das Skript Base64-kodiert. Auf einem Gerät:

```shell
CLIENT_ID=my-client
curl -s -u "$CREDS" -X POST "$PROCY/clients/$CLIENT_ID/scripts" \
  -H 'Content-Type: application/json' \
  --data-raw "{
    \"script\": \"$(base64 -w0 ./check.sh)\",
    \"interpreter\": \"/bin/bash\",
    \"cwd\": \"/tmp\",
    \"is_sudo\": false,
    \"timeout_sec\": 60
  }" | jq
```

Die Antwort enthält die Job-ID; rufen Sie das Ergebnis mit `GET /clients/{client_id}/commands/{job_id}` ab, wie bei
[Befehlen](/docs/automation/command-execution/#one-device).

Auf mehreren Geräten nimmt `POST /scripts` dieselben Felder plus `client_ids`, `group_ids` oder `tags`,
`execute_concurrently` und `abort_on_error` entgegen und liefert einen Multi-Job zurück (`GET /commands/{job_id}`). Für die
Live-Ausgabe verwenden Sie den WebSocket-Endpunkt `/api/v1/ws/scripts`.

API-Anfragen sind standardmäßig auf 10 KB begrenzt (`[api] max_request_bytes` auf selbst gehosteten Servern). Speichern Sie ein
längeres Skript als Bibliothekseintrag und führen Sie den Eintrag aus: Diese Anfrage bleibt klein, egal wie lang das Skript ist.

### Tacoscript {#tacoscript}

[Tacoscript](https://github.com/openrport/tacoscript) führt Skripte in einem Format ähnlich den SaltStack-States unter Linux und
Windows aus, ohne dass weitere Werkzeuge nötig sind: Bedingungen auf Exit-Codes, Dateien und Host-Eigenschaften,
Paketinstallationen, das Anlegen von Dateien, Abhängigkeiten zwischen Aufgaben und Variablen. Installieren Sie es auf dem Gerät
(Installationsoption **Tacoscript zusammen mit dem Procy-Client installieren**, `-i`) und verwenden Sie `tacoscript` als
Interpreter:

```yaml
# Gibt das aktuelle Datum aus.
date command:
  cmd.run:
    - names:
      - date
```
