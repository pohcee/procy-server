---
title: "Dateien an Geräte senden"
weight: 40
slug: file-reception
source_hash: f0d396d8264b48110e196f82c723ea1f35910e3c659eebc2ad81f051d3378071
---
{{< toc >}}

Kopieren Sie eine Datei von Ihrem Computer über den Procy-Server auf ein Gerät oder viele, zum Beispiel um Software oder
Konfigurationsdateien zu verteilen. Das funktioniert beim gehosteten Procy und auf selbst gehosteten Servern.

{{< mermaid class="text-center">}}
flowchart TD
    1[Ihr Browser, procy-cli oder curl]-->|Upload über HTTPS|2[Procy-Server]
    2-->|SFTP über die Verbindung des Geräts|3[Gerät]
    2-->|SFTP über die Verbindung des Geräts|4[Gerät]
    2-->|SFTP über die Verbindung des Geräts|5[Gerät]
{{< /mermaid >}}

Sie laden die Datei einmal hoch. Der Server legt sie in einem temporären Ordner ab und teilt sie jedem Gerät über die
Verbindung mit, die das Gerät bereits hält. Jedes Gerät lädt sie per SFTP über diese Verbindung herunter, prüft ihre
MD5-Prüfsumme, setzt auf Wunsch Modus und Eigentümer und verschiebt sie an das Ziel. Danach löscht der Server seine Kopie.

## Bevor Sie beginnen {#before-you-start}

* Das Gerät muss Dateien annehmen. Wenn Sie einen Client aus der Weboberfläche installieren, setzen Sie das Häkchen bei
  **Dateiübertragung aktivieren** (Installationsoption `-r`). Damit das Gerät unter Linux überall schreiben und Dateieigentümer
  ändern darf, setzen Sie zusätzlich das Häkchen bei **sudo-Rechte für die Dateiübertragung aktivieren** (`-b`); siehe
  [Wohin Dateien dürfen](#where-files-may-go).
* Ihre Benutzergruppe braucht die Berechtigung **uploads** (siehe [Berechtigungen](/docs/hosted/permissions-model/)).
* Dateien sind standardmäßig auf 10 MB begrenzt (`[api] max_filepush_size` auf selbst gehosteten Servern). Beim gehosteten
  Procy zählen Uploads zum Datentransfer Ihrer Organisation, und neue Uploads werden an der
  [festen Transfergrenze](/docs/hosted/billing-and-usage/#when-you-reach-the-transfer-allowance) abgelehnt.

## Eine Datei über die Weboberfläche senden {#send-a-file-from-the-web-interface}

Öffnen Sie die Seite des Geräts, Registerkarte **Dateien**, **Datei hochladen**:

1. **Lokale Datei**: Wählen Sie die Datei aus.
2. **Remote-Pfad**: der Ordner und Dateiname auf dem Gerät, etwa `/tmp/test.txt` oder `C:\Windows\temp\test.txt`.
3. Optional:
   * **Überschreiben erzwingen**: die Datei ersetzen, wenn sie bereits existiert. Ohne diese Option bleibt eine vorhandene
     Datei unangetastet.
   * **Synchronisieren**: Existiert die Datei, sie nur ersetzen, wenn sich ihr Inhalt unterscheidet, und Modus und Eigentümer
     von unten anwenden.
   * **Modus (optional)**, **Benutzer (optional)**, **Gruppe (optional)** (nur Unix): die Berechtigungen der Datei, etwa
     `0644`, und ihr Eigentümer. Standardmäßig gehört die Datei dem Benutzer und der Gruppe, unter denen der Procy-Client läuft.
4. Laden Sie hoch.

## Eine Datei über die API senden {#send-a-file-through-the-api}

`POST /files` nimmt ein Multipart-Formular an (kein JSON). Die Datei steht im Teil `upload`; die anderen Teile legen Ziele und
Optionen fest:

```shell
curl -s -u 'you@example.com:<api-token>' -X POST https://procy.sh/api/v1/files \
  -F 'upload=@./nginx.conf' \
  -F 'client_id=89C4AB76-D90A-555C-85BF-9F8770A3036F' \
  -F 'client_id=b4f795ef-718f-4f69-8f6f-b304b38a904f' \
  -F 'dest=/etc/nginx/nginx.conf' \
  -F 'sync=true' \
  -F 'mode=0644' \
  -F 'user=root' \
  -F 'group=root'
```

`upload` (erforderlich)
: Die Datei.

`dest` (erforderlich)
: Der absolute Pfad einschließlich Dateiname auf dem Gerät. Pfade unter `/proc/`, `/sys/`, `/dev/` und `/run/` werden
  abgelehnt.

`client_id`, `group_id`
: Ein Gerät oder eine [Client-Gruppe](/docs/devices/client-groups/), an die gesendet wird. Wiederholen Sie den Teil für weitere.

`tags`
: Statt IDs an Geräte nach Tag senden, als JSON: `{"tags": ["linux"], "operator": "AND"}`.

`force`
: `true` überschreibt eine vorhandene Datei. Standard `false`: Eine vorhandene Datei wird übersprungen.

`sync`
: `true`: Existiert die Datei, wird sie nur überschrieben, wenn sich die MD5-Prüfsummen unterscheiden, und `mode`, `user` und
  `group` werden auf sie angewendet. Eine fehlende Datei wird wie gewohnt angelegt.

`mode` (nur Unix)
: Der Dateimodus oktal, etwa `0644`. Standard `0764`.

`user`, `group` (nur Unix)
: Eigentümer und Gruppe. Standard: der Benutzer, unter dem der Procy-Client läuft, und dessen Gruppe.

Der Server antwortet, sobald er die Datei empfangen hat. Das heißt noch nicht, dass jedes Gerät sie schon hat.

### Die Ergebnisse verfolgen {#follow-the-results}

Jedes Gerät meldet Erfolg oder Fehlschlag. Um sie live zu verfolgen, öffnen Sie den WebSocket `/api/v1/ws/uploads`; er liefert
Meldungen zu allen Uploads, die stattfinden, während er offen ist, zum Beispiel:

```json
{
  "client_id": "89C4AB76-D90A-555C-85BF-9F8770A3036F",
  "uuid": "482ae29e-d372-4d21-8cb4-58d75482b7e1",
  "filepath": "/etc/nginx/nginx.conf",
  "size": 17118,
  "message": "file successfully copied to destination",
  "status": "success"
}
```

`uuid` entspricht der ID, die die Upload-Anfrage zurückgegeben hat. Fehler kommen in derselben Form mit `"status": "error"` und
dem Grund in `message`. Der Server bewahrt diese Meldungen nicht auf, aber das **Audit-Protokoll** hält jeden Upload und sein
Ergebnis pro Gerät fest.

**Selbst gehostet:** Um den WebSocket im Browser auszuprobieren, setzen Sie `enable_ws_test_endpoints = true` in `[server]`,
starten `rportd` neu und öffnen `/api/v1/test/uploads/ui`.

## Wohin Dateien dürfen {#where-files-may-go}

Unter Linux läuft der Procy-Client als nicht privilegierter Benutzer `rport` und kann daher nur dort schreiben, wo dieser
Benutzer es darf. Um eine Datei in einen geschützten Ordner zu verschieben oder ihren Eigentümer zu ändern, braucht es
sudo-Regeln. Die Installationsoption **sudo-Rechte für die Dateiübertragung aktivieren** (`-b`) legt diese an:

```text
# /etc/sudoers.d/rport-filereception
# Erlaubt dem Procy-Client, den Eigentümer von Dateien zu ändern, die er vom Server empfangen hat
rport ALL=NOPASSWD: /usr/bin/chown * /var/lib/rport/filepush/*_rport_filepush
# Erlaubt dem Procy-Client, empfangene Dateien in einen beliebigen Ordner zu verschieben
rport ALL=NOPASSWD: /usr/bin/mv /var/lib/rport/filepush/*_rport_filepush *
```

Schränken Sie sie ein, wenn das Gerät Dateien nur in bestimmten Ordnern empfangen soll.

Unabhängig davon, was die sudo-Regeln erlauben, weigert sich der Client, in die Ordner unter `[file-reception] protected` seiner
`rport.conf` zu schreiben. Die Liste enthält [Glob-Muster](https://en.wikipedia.org/wiki/Glob_(programming)) und gilt für den
Ordner und für den Dateipfad:

```toml
[file-reception]
  ## Vom Server gesendete Dateien empfangen.
  enabled = true
  ## Linux-Standard
  protected = ['/bin', '/sbin', '/boot', '/usr/bin', '/usr/sbin', '/dev', '/lib*', '/run']
  ## Windows-Standard
  #protected = ['C:\Windows\', 'C:\ProgramData']
```

Zum Beispiel lehnt `/bin` die Datei `/bin/yourfile.txt` ab, aber nicht `/etc/bin/yourfile.txt`, und `C:\Windows\*.exe` lehnt
`C:\Windows\program.exe` ab, aber nicht `C:\Windows\program.txt`.

Damit ein Gerät keine Dateien mehr empfängt, setzen Sie `[file-reception] enabled = false` und starten den Client neu.
