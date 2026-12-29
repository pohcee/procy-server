---
title: "Zeitpläne: Befehle und Skripte zeitgesteuert ausführen"
weight: 30
slug: schedules
source_hash: 64fabf3bf4ae79bd54c0a328a3d9c01300f688b5cd5ad606981e41762b824635
---
{{< toc >}}

Ein Zeitplan führt einen Befehl, ein Skript oder einen [Bibliothekseintrag](/docs/automation/scripts/#library-entries) zu
festen Zeiten auf einer Gruppe von Geräten aus, angegeben als Cron-Ausdruck. Er kann auch ein
[Backup](/docs/devices/backups/) ausführen. Verwenden Sie ihn für wiederkehrende Aufgaben wie Betriebssystem-Updates,
Client-Updates oder Aufräumarbeiten. Diese Seite gilt für das gehostete Procy und für selbst gehostete
Server.

Eine geplante Ausführung funktioniert wie eine Ausführung von der Seite Ausführen: Auf den Geräten müssen Fernbefehle (und für
Skripte Fernskripte) eingeschaltet sein, siehe [Befehle ausführen](/docs/automation/command-execution/#before-you-start). Ihre
Benutzergruppe braucht die Berechtigung **scheduler** (siehe [Berechtigungen](/docs/hosted/permissions-model/)).

## Einen Zeitplan anlegen {#create-a-schedule}

Öffnen Sie **Befehle → Zeitpläne** im Menü und klicken Sie auf **Neuer Zeitplan**.

1. **Name des Zeitplans**, zum Beispiel „Nächtliches Aufräumen“.
2. **Cron-Ausdruck**: wann ausgeführt wird, siehe [Cron-Ausdrücke](#cron-expressions).
3. **Ziele**: **Geräte**, **Gruppen** oder **Tags**, wie auf der Seite Ausführen. Gruppen und Tags werden bei jeder Ausführung
   neu aufgelöst, daher sind Geräte, die später zu einer Gruppe hinzukommen, eingeschlossen.
4. **Was ausgeführt wird**:
   * **Code**: Geben Sie einen Befehl oder ein Skript ein (oder beginnen Sie mit **Aus Bibliothek einfügen** von einem
     Eintrag) und legen Sie **Interpreter**, **Arbeitsverzeichnis**, **Zeitlimit (Sekunden, 0 = Serverstandard)** und sudo
     fest. Steht **Ausführen als** auf Auto, läuft ein einzelner Befehl mit vollständigem Pfad (etwa `/usr/bin/uptime`) als
     Befehl, alles andere als Skript.
   * **Bibliothekseintrag**: Wählen Sie einen Eintrag. Das Formular zeigt seine **Aktive Version** und die Betriebssysteme,
     für die er **Implementiert für** ist. Jede Ausführung verwendet die zu diesem Zeitpunkt aktive Version des Eintrags, und
     jedes Gerät führt die Implementierung für sein Betriebssystem aus; der Eintrag legt Interpreter, Arbeitsverzeichnis,
     Zeitlimit und sudo fest.
   * **Backup**: Wählen Sie ein Backup oder das Backup eines Geräteprofils für alle Geräte des Profils. Das Backup legt
     fest, was von welchem Gerät kopiert wird, daher gibt es keine Ziele. Nur Administratoren legen solche Zeitpläne an
     oder ändern sie.
5. Optionen:
   * **Ein Gerät nach dem anderen**: die Geräte nacheinander statt alle gleichzeitig ausführen.
   * **Bei Fehler abbrechen**: Bei „Ein Gerät nach dem anderen“ beim ersten fehlgeschlagenen Gerät anhalten.
6. Speichern Sie.

Um Code für ein einzelnes Gerät zu planen, schreiben Sie ihn auf der Registerkarte **Befehle → Ausführen** des Geräts und klicken Sie auf
**Zeitplan**. Die Registerkarte **Befehle → Zeitpläne** eines Geräts listet die Zeitpläne auf, die es als Ziel haben.

{{< hint type=tip >}}
Um eine Geräteflotte aktuell zu halten, planen Sie die integrierten Einträge **OS updates** und **Client update**. Jeder ist
ein Eintrag mit einer Linux- und einer Windows-Implementierung, sodass ein einziger Zeitplan beide abdeckt. Um schrittweise
auszurollen, legen Sie einen Zeitplan pro Gruppe an (zum Beispiel zuerst eine Testgruppe, den Rest einen Tag später).
{{< /hint >}}

## Cron-Ausdrücke {#cron-expressions}

Der Ausdruck hat fünf Felder: Minute, Stunde, Tag des Monats, Monat und Wochentag.

| Ausdruck | Ausführung |
| --- | --- |
| `*/15 * * * *` | alle 15 Minuten |
| `0 3 * * *` | jeden Tag um 03:00 |
| `30 2 * * 0` | sonntags um 02:30 |
| `0 6 1 * *` | am Ersten jedes Monats um 06:00 |
| `@daily`, `@hourly`, `@weekly`, `@monthly` | zu Beginn jedes Tages, jeder Stunde, jeder Woche oder jedes Monats |
| `@every 6h` | alle 6 Stunden |

Die Zeiten gelten in der Zeitzone des Servers, außer der Ausdruck nennt eine andere (siehe [Zeitzonen](#time-zones)).
Das gehostete Procy läuft in UTC.

### Zeitzonen {#time-zones}

Jeder Zeitplan kann in einer eigenen Zeitzone laufen. Setzen Sie `CRON_TZ=` und den Namen der Zone vor den Ausdruck:

| Ausdruck | Läuft |
| --- | --- |
| `CRON_TZ=America/Chicago 30 4 * * 2,4,6` | dienstags, donnerstags und samstags um 04:30, Chicagoer Zeit |
| `CRON_TZ=Europe/Berlin 0 3 * * *` | jeden Tag um 03:00, Berliner Zeit |

Verwenden Sie einen Namen aus der [Zeitzonen-Datenbank](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones),
etwa `America/Chicago`. Die Zeiten folgen der Sommerzeit in dieser Zone. `TZ=` geht auch. Eine unbekannte Zone wird beim
Speichern abgelehnt. In einem Cluster startet jede Ausführung nur einmal.

Ein Zeitplan startet keine neue Ausführung, solange seine vorherige Ausführung noch läuft; diese Ausführung wird übersprungen.
Bei einem Bibliothekseintrag bemisst sich „läuft noch“ am längsten Zeitlimit unter den Implementierungen des Eintrags.

## Die Ergebnisse verfolgen {#watch-the-results}

Die Seite Zeitpläne zeigt die letzte Ausführung jedes Zeitplans: **Erfolgreich**, **Teilweise fehlgeschlagen**,
**Fehlgeschlagen**, **Wird ausgeführt**, **Übersprungen** oder **Keine Geräte**, mit der Anzahl der erfolgreichen Geräte.
Klicken Sie auf das Verlaufssymbol für den **Ausführungsverlauf**: jede Ausführung, die neueste zuerst; öffnen Sie eine, um das
Ergebnis und die Ausgabe jedes Geräts zu sehen. Geplante Ausführungen erscheinen auch im Ausführungsverlauf auf der Seite
Ausführen, als geplant gekennzeichnet und mit einem Link zum Zeitplan.

Hat ein Bibliothekseintrag, den ein Zeitplan ausführt, für keines seiner Ziele eine Implementierung, wird die Ausführung als
fehlgeschlagen erfasst; sie wird nie stillschweigend übersprungen. Ein Eintrag kann nicht gelöscht werden, solange ein Zeitplan
ihn ausführt.

## Zeitpläne über die API {#schedules-through-the-api}

Die Beispiele verwenden ein [API-Token](/docs/api-and-cli/api-authentication/) und das gehostete Procy:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Einen Bibliothekseintrag jeden Sonntag um 02:30 auf zwei Gruppen ausführen:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/schedules" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Weekly OS updates",
    "schedule": "30 2 * * 0",
    "type": "library",
    "library_entry_id": "4943d682-7874-4f7a-999c-b4ff5493fc3f",
    "group_ids": ["linux-servers", "windows-servers"],
    "execute_concurrently": true,
    "abort_on_error": false
  }' | jq
```

Felder:

`name`, `schedule` (erforderlich)
: Der Name und der Cron-Ausdruck.

`type` (erforderlich)
: `command`, `script`, `library` oder `backup`.

`command`, `script`, `library_entry_id`
: Was ausgeführt wird, passend zum Typ. `script` ist Base64-kodiert.

`backup_id`, `profile_backup_id`
: Für `backup`: ein Backup oder das Backup eines Geräteprofils auf allen Geräten des Profils. Genau eines der beiden. Ein
  Backup-Zeitplan hat keine Ziele. Jede Ausführung ist ein Multi-Job mit einem Job pro Gerät.

`client_ids`, `group_ids`, `tags`
: Die Ziele, wie bei [Befehlen für mehrere Geräte](/docs/automation/command-execution/#several-devices).

`interpreter`, `cwd`, `is_sudo`, `timeout_sec`
: Nur für `command` und `script`; ein Bibliothekseintrag bringt eigene Werte mit.

`execute_concurrently`, `abort_on_error`
: Wie bei Befehlen für mehrere Geräte.

`overlaps`
: `true` lässt eine neue Ausführung starten, während die vorherige noch läuft. Standard `false`.

`GET /schedules` listet Zeitpläne auf (mit `filter[...]` und `sort`), `GET`, `PUT` und `DELETE /schedules/{id}` lesen,
ersetzen und entfernen einen. Die Ausführungen eines Zeitplans sind Multi-Jobs:
`GET /commands?filter[schedule_id]=<id>&sort=-started_at`.

## Zeitpläne auf einen anderen Server umziehen {#moving-schedules-to-another-server}

**Nur selbst gehostet.** Wenn Sie einen eigenständigen Server mit `rportd import` auf Postgres umziehen, kommen die Zeitpläne
mit. Jeder Mandant hat eigene Kopien der integrierten Einträge mit eigenen IDs, daher richtet der Import Zeitpläne, die einen
integrierten Eintrag ausführen (etwa **OS updates**), auf die Kopie des Mandanten aus; Ihre eigenen Einträge behalten ihre IDs.
Siehe [einen eigenständigen Server auf Postgres umziehen](/docs/self-hosting/postgres/#move-a-standalone-server-to-postgres).
