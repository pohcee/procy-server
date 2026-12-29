---
title: "Befehle auf Geräten aus der Ferne ausführen"
weight: 10
slug: command-execution
source_hash: f8b29aa28f00e184db3b731c9da5e8ccb46f0ded55913811305bb2f859661699
---
{{< toc >}}

Führen Sie einen Befehl oder ein Skript auf einem Gerät oder vielen aus und sehen Sie die Ausgabe jedes Geräts, sobald sie
eintrifft. Das funktioniert beim gehosteten Procy und auf selbst gehosteten Servern. Der Befehl und seine Ausgabe laufen über die
Verbindung, die das Gerät bereits hält; ein Tunnel ist nicht nötig.

![Befehle ausführen: Sie senden einen Befehl für eine Client-Gruppe; der Server legt pro Client einen Job an; jeder Client prüft den Befehl anhand seiner eigenen Regeln, führt ihn aus und sendet das Ergebnis zurück](/docs/images/procy-commands.svg)

Jede Ausführung ist ein **Multi-Job**: Der Server legt pro Gerät einen **Job** an, jedes Gerät prüft den Befehl anhand seiner
eigenen Regeln, führt ihn aus und sendet Exit-Code, Standardausgabe und Standardfehlerausgabe zurück.

## Bevor Sie beginnen {#before-you-start}

* Das Gerät muss Fernbefehle erlauben. Wenn Sie einen Client aus der Weboberfläche installieren, setzen Sie das Häkchen bei
  **Remote-Skripte und -Befehle aktivieren** (Installationsoption `-x`). Ohne diese Option lehnt das Gerät Befehle mit „remote
  commands execution is disabled“ ab. Um unter Linux etwas als root auszuführen, setzen Sie zusätzlich das Häkchen bei
  **Remote-Skripten und -Befehlen sudo-Rechte geben** (`-s`). Wie Sie das später ändern, steht unter
  [Ihre Umgebung absichern](#securing-your-environment).
* Ihre Benutzergruppe braucht die Berechtigung **commands** (siehe [Berechtigungen](/docs/hosted/permissions-model/)).

## Über die Weboberfläche ausführen {#run-from-the-web-interface}

Öffnen Sie **Befehle → Ausführen** im Menü, um auf mehreren Geräten auszuführen, oder die Seite eines Geräts, Registerkarte
**Befehle → Ausführen**, für dieses eine Gerät.

1. **Ziele** (nur auf der Seite Ausführen): Wählen Sie **Geräte**, **Gruppen** oder **Tags** und fügen Sie Ziele hinzu. Bei
   Tags wählen Sie, ob ein Gerät **Alle Tags** oder einen **Beliebigen Tag** haben muss. Die Zahl neben Ziele zeigt, wie viele
   Geräte passen.
2. Wählen Sie **Code**, um etwas einzugeben, oder **Bibliothekseintrag**, um einen gespeicherten
   [Bibliothekseintrag](/docs/automation/scripts/) auszuführen.
3. Geben Sie den Befehl oder das Skript ein. **Ausführen als** entscheidet, wie er gesendet wird:
   * **Auto** (Standard): Eine einzelne Zeile läuft als Befehl; mehrere Zeilen oder eine erste Zeile, die mit `#!` beginnt,
     laufen als Skript.
   * **Befehl**: als eine Befehlszeile gesendet. Das Gerät prüft sie anhand seiner Befehls-Allowlist.
   * **Skript**: auf dem Gerät in eine temporäre Datei geschrieben und mit dem Interpreter ausgeführt. Skripte unterliegen
     nicht der Befehls-Allowlist.
4. **Optionen**:
   * **Interpreter**: **Standard** (`/bin/sh` oder die `#!`-Zeile des Skripts; `cmd.exe` unter Windows), **Bash**,
     **PowerShell (Windows)**, **cmd.exe (Windows)** oder **Tacoscript**. Sie können auch einen Interpreterpfad oder einen
     [Interpreter-Alias](/docs/automation/scripts/#customizing-an-interpreter) eingeben.
   * **Arbeitsverzeichnis**: wo der Befehl läuft, etwa `/var/www`.
   * **Zeitlimit (Sekunden)**: wie lange das Gerät den Befehl überwacht (in der Weboberfläche standardmäßig 300). Nach Ablauf
     wird das Ergebnis als `unknown` gemeldet, aber der Befehl läuft auf dem Gerät weiter.
   * **Mit sudo ausführen (nur Unix)**: führt ihn über `sudo -n` aus. Das Gerät braucht eine passende sudo-Regel.
   * **Bei Fehler abbrechen**: beim ersten fehlgeschlagenen Gerät anhalten, wenn die Geräte nacheinander ausgeführt werden.
5. Klicken Sie auf **Auf _N_ Geräten ausführen** (oder **Ausführen** auf der Seite eines Geräts).

Die Ergebnisse erscheinen pro Gerät, sobald sie eintreffen, mit Status, Exit-Code und Ausgabe. **Fehlgeschlagene erneut
ausführen** führt dasselbe noch einmal auf den Geräten aus, bei denen es fehlgeschlagen ist, und **Ausgabe herunterladen**
speichert die gesamte Ausgabe in einer Datei. Haben einige Geräte die Ausführung als Befehl wegen ihrer Allowlist abgelehnt,
bietet die Seite für sie **Dort als Skript ausführen** an.

**In Bibliothek speichern** bewahrt den Code als [Bibliothekseintrag](/docs/automation/scripts/) auf (geben Sie ihm zuerst
einen Namen). Auf der Registerkarte Ausführen eines Geräts macht **Zeitplan** aus dem Code einen
[Zeitplan](/docs/automation/schedules/) für dieses Gerät.

Frühere Ausführungen stehen auf der Seite Ausführen unter **Letzte Ausführungen**; öffnen Sie eine, um das Ergebnis jedes
Geräts zu sehen.

## Über die API ausführen {#run-through-the-api}

Die Beispiele verwenden ein [API-Token](/docs/api-and-cli/api-authentication/) und das gehostete Procy:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

### Ein Gerät {#one-device}

```shell
CLIENT_ID=my-client
curl -s -u "$CREDS" -X POST "$PROCY/clients/$CLIENT_ID/commands" \
  -H 'Content-Type: application/json' \
  --data-raw '{"command": "/usr/bin/uptime", "timeout_sec": 30}' | jq
```

Die Antwort enthält die Job-ID (`jid`). Rufen Sie damit das Ergebnis ab:

```shell
JOB_ID=f72b69fd-f418-40c3-ab62-4ce2c2022c58
curl -s -u "$CREDS" "$PROCY/clients/$CLIENT_ID/commands/$JOB_ID" | jq
```

```json
{
  "data": {
    "jid": "f72b69fd-f418-40c3-ab62-4ce2c2022c58",
    "status": "successful",
    "client_id": "my-client",
    "command": "/usr/bin/uptime",
    "interpreter": "/bin/sh",
    "started_at": "2026-11-25T15:30:12.934238782Z",
    "finished_at": "2026-11-25T15:30:12.937267522Z",
    "created_by": "you@example.com",
    "timeout_sec": 30,
    "result": {
      "stdout": " 15:30:12 up 12 days,  3:04,  0 users,  load average: 0.01, 0.03, 0.00\n",
      "stderr": ""
    }
  }
}
```

`GET /clients/{client_id}/commands` listet die früheren Jobs des Geräts auf.

### Mehrere Geräte {#several-devices}

`POST /commands` nimmt die Ziele und Optionen im Körper entgegen:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/commands" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "command": "/usr/bin/uptime",
    "client_ids": ["client-1", "client-2"],
    "group_ids": ["web-servers"],
    "timeout_sec": 30,
    "execute_concurrently": true
  }' | jq
```

Die Antwort enthält die Multi-Job-ID. `GET /commands/{job_id}` liefert den Multi-Job mit dem Job jedes Geräts in `jobs`;
`GET /commands/{job_id}/jobs` listet nur die Jobs auf. `GET /commands` listet frühere Multi-Jobs auf.

Felder des Körpers:

`command` (erforderlich)
: Die Befehlszeile.

`client_ids`, `group_ids`
: Geräte und [Client-Gruppen](/docs/devices/client-groups/), auf denen ausgeführt wird. Sie können sie kombinieren.

`tags`
: Statt IDs auf Geräten nach Tag ausführen: `{"tags": ["linux", "berlin"], "operator": "AND"}` (`AND` oder `OR`).
  Nicht mit `client_ids` oder `group_ids` kombinieren.

`interpreter`, `cwd`, `is_sudo`
: Wie in der Weboberfläche.

`timeout_sec`
: Wie lange jedes Gerät den Befehl überwacht. Standard ist `run_remote_cmd_timeout_sec` des Servers (60 Sekunden).

`execute_concurrently`
: `true` führt auf allen Geräten gleichzeitig aus. Der Standard `false` führt sie nacheinander aus.

`abort_on_error`
: Bei aufeinanderfolgender Ausführung beim ersten fehlgeschlagenen Gerät anhalten (Standard `true`). Bei
  `execute_concurrently: true` hat es keine Wirkung.

Um statt eines Befehls ein Skript auszuführen, verwenden Sie die Skript-Endpunkte, die unter
[Skripte und die Bibliothek](/docs/automation/scripts/#run-a-script-through-the-api) beschrieben sind. Um die Ausgabe live zu
verfolgen, verwenden Sie den WebSocket-Endpunkt `/api/v1/ws/commands`; siehe die [API-Referenz](/docs/api/).

## Ihre Umgebung absichern {#securing-your-environment}

Ein Befehl läuft unter dem Benutzer, unter dem der Procy-Client läuft. Unter Linux ist das der nicht privilegierte Benutzer
`rport` (führen Sie den Client nie als root aus); unter Windows läuft der Client als Dienstkonto mit Administratorrechten.

Was ein Gerät annimmt, wird in seiner eigenen `rport.conf` festgelegt, daher kann ein kompromittiertes oder unvorsichtiges
Serverkonto es nicht übergehen. Der Abschnitt `[remote-commands]`:

```toml
[remote-commands]
  ## Fernbefehle (und Skripte) ein- oder ausschalten.
  enabled = true

  ## Befehle, die einem dieser regulären Ausdrücke entsprechen, sind erlaubt. Verwenden Sie vollständige Pfade.
  allow = ['^/usr/bin/.*', '^/usr/local/bin/.*', '^C:\\Windows\\System32\\.*']

  ## Befehle, die einem dieser Ausdrücke entsprechen, werden abgelehnt. Der Standard lehnt Pipes, Umleitungen und Befehlsketten ab.
  deny = ['(\||<|>|;|,|\n|&)']

  ## Welche Liste zuerst angewendet wird.
  order = ['allow', 'deny']

  ## Die höchste gelesene Ausgabe, jeweils für stdout und stderr, in Bytes (Standard 4 MB).
  send_back_limit = 4194304
```

Das gespeicherte Ergebnis eines Befehls umfasst höchstens etwa 240 KB, unabhängig von `send_back_limit`: Längere Ausgaben
werden abgeschnitten, und das Ergebnis weist darauf hin. Um mehr zu erhalten, schreiben Sie die Ausgabe in eine Datei und laden
die Datei herunter.

`order` funktioniert so:

* `['allow', 'deny']` (Standard): Ein Befehl muss einem `allow`-Eintrag entsprechen und darf keinem `deny`-Eintrag entsprechen.
* `['deny', 'allow']`: Ein Befehl, der einem `deny`-Eintrag entspricht, wird abgelehnt, es sei denn, er entspricht auch einem
  `allow`-Eintrag; alles, was keinem von beiden entspricht, ist erlaubt. Zum Beispiel erlaubt `deny = ['.*']` mit
  `allow = ['zip$']` nur Befehle, die auf `zip` enden.

Die Installationsoption **Remote-Skripte und -Befehle aktivieren** setzt `allow = ['.*']` und `deny = []`, was alles erlaubt.
Schränken Sie das ein, wenn ein Gerät nur bekannte Befehle ausführen soll, zum Beispiel:

```toml
allow = [
  '^/usr/bin/.*',
  '^/usr/local/bin/.*',
  '^sudo -n .*'
]
```

Unter Windows zum Beispiel:

```toml
allow = [
  '^C:\\Windows\\System32\\.*',
  '^C:\\Users\\Administrator\\scripts\\.*\.bat'
]
```

Mit einer solchen Allowlist senden Sie Befehle mit ihrem vollständigen Pfad. Skripte werden nicht gegen die Allowlist geprüft;
schalten Sie sie mit `[remote-scripts] enabled = false` aus, wenn ein Gerät nur erlaubte Befehle ausführen soll. Starten Sie den
Client nach einer Änderung der `rport.conf` neu.
