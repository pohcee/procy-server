---
title: "Watchdog-Integration"
weight: 70
slug: watchdog-integration
source_hash: 077f027fd58e6ba99ddfdfd67d28c8331e57c4241021ef5858facff2111021c8
---
{{< toc >}}

Der Procy-Client verbindet sich nach einer unterbrochenen Verbindung von selbst neu, daher brauchen die meisten Geräte keinen
Watchdog. Schalten Sie die Watchdog-Integration nur ein, wenn Sie einen Client-Prozess beobachten, der zwar weiterläuft, aber
keine Verbindungsversuche mehr unternimmt. Dann kann ein Watchdog, unter Linux der von systemd, unter Windows Ihr eigenes
Skript, ihn neu starten. Diese Seite gilt für das gehostete Procy und für selbst gehostete Server.

## Einschalten {#turn-it-on}

In der `rport.conf`, im Abschnitt `[connection]`:

```toml
[connection]
  watchdog_integration = true
  ## Erforderlich: keep_alive muss eingeschaltet sein, und max_retry_count muss unbegrenzt sein (-1, der Standard).
  keep_alive = '3m'
  max_retry_interval = '3m'
```

Starten Sie den Client neu.

## Die Statusdatei {#the-state-file}

Mit eingeschalteter Integration schreibt der Client `state.json` in sein Datenverzeichnis (`/var/lib/rport` unter Linux,
`C:\Program Files\rport\data` unter Windows bei Installation mit dem Installationsprogramm):

```json
{
  "last_update": "2026-11-15T10:37:25.643839+02:00",
  "last_update_ts": 1763195845,
  "last_state": "connected",
  "last_message": "ping to 203.0.113.10:80 succeeded within 14.682823ms"
}
```

`last_update` und `last_update_ts` (ein Unix-Zeitstempel) geben an, wann die Datei zuletzt geschrieben wurde. Bauen Sie Ihren
Watchdog darauf auf: Solange diese Werte voranschreiten, arbeitet der Client.

`last_state` ist einer der folgenden Werte:

- `initialized`: Die Integration ist gestartet, aber der Zustand des Clients ist noch nicht bekannt;
- `connected`: Der Client ist mit dem Server verbunden;
- `reconnecting`: Der Client ist nicht verbunden und versucht, sich neu zu verbinden.

`last_message` ist eine der Meldungen `ping to {server} succeeded within {latency}`, `Connected to {server} within {latency}`
oder `Retrying in {time}...`.

Die Datei wird geschrieben, wenn sich der Client verbindet, bei jedem Ping an den Server (alle `keep_alive`) und bei jedem
Verbindungsversuch (höchstens alle `max_retry_interval`). Ist sie älter als das größere dieser beiden Intervalle, hängt der
Client und sollte neu gestartet werden.

## Linux: der systemd-Watchdog {#linux-the-systemd-watchdog}

Unter Linux hat systemd einen eingebauten Watchdog. Mit eingeschalteter Integration erkennt der Client, wenn systemd einen
Watchdog-Socket bereitstellt, und meldet sich dort bei denselben Ereignissen. Fügen Sie dem Dienst des Clients `WatchdogSec`
hinzu:

```shell
sudo systemctl edit rport
```

```text
[Service]
WatchdogSec=200
```

Starten Sie ihn dann mit `sudo systemctl restart rport` neu. Erhält systemd innerhalb von `WatchdogSec` keine Meldung, startet
es den Client neu. Setzen Sie `WatchdogSec` etwas länger als `keep_alive` und `max_retry_interval`. Stehen beide auf 3 Minuten,
sind 200 Sekunden ein guter Wert. Kürzere Intervalle lassen den Watchdog früher eingreifen, aber der Client verbraucht im
Leerlauf mehr Bandbreite.

Mit `log_level = "debug"` protokolliert der Client `Using NOTIFY_SOCKET ... for systemd watchdog integration`, wenn er den
Socket gefunden hat. Er schreibt außerdem `state.json`, sodass Sie sehen können, was vor sich geht.

## Windows: eine geplante Aufgabe {#windows-a-scheduled-task}

Der Windows-Dienst hat keinen eingebauten Watchdog. Legen Sie eine geplante Aufgabe an, die alle paar Minuten eine Prüfung wie
diese ausführt:

```powershell
$stateFile = 'C:\Program Files\rport\data\state.json'
$thresholdSec = 600

$now = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$lastUpdate = (Get-Content $stateFile | ConvertFrom-Json).last_update_ts
$diff = $now - $lastUpdate
if ($diff -gt $thresholdSec) {
    Write-Output "Procy client hangs. No activity for $diff seconds."
    Restart-Service rport
} else {
    Write-Output "Procy client is running fine. Last activity $diff seconds ago."
}
```
