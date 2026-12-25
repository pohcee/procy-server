---
title: "Integrazione con un watchdog"
weight: 70
slug: watchdog-integration
source_hash: 077f027fd58e6ba99ddfdfd67d28c8331e57c4241021ef5858facff2111021c8
---
{{< toc >}}

Il client Procy si riconnette da solo dopo un’interruzione della connessione, quindi la maggior parte dei dispositivi
non ha bisogno di un watchdog. Attiva l’integrazione con il watchdog solo se noti un processo client che resta in
esecuzione ma smette di tentare la connessione. In quel caso un watchdog, quello di systemd su Linux o un tuo script su
Windows, può riavviarlo. Questa pagina vale per Procy in hosting e per i server self-hosted.

## Attivarla {#turn-it-on}

In `rport.conf`, nella sezione `[connection]`:

```toml
[connection]
  watchdog_integration = true
  ## Obbligatorio: keep_alive deve essere attivo e max_retry_count deve essere illimitato (-1, il valore predefinito).
  keep_alive = '3m'
  max_retry_interval = '3m'
```

Riavvia il client.

## Il file di stato {#the-state-file}

Con l’integrazione attiva, il client scrive `state.json` nella sua directory dei dati (`/var/lib/rport` su Linux,
`C:\Program Files\rport\data` su Windows se installato con l’installer):

```json
{
  "last_update": "2026-11-15T10:37:25.643839+02:00",
  "last_update_ts": 1763195845,
  "last_state": "connected",
  "last_message": "ping to 203.0.113.10:80 succeeded within 14.682823ms"
}
```

`last_update` e `last_update_ts` (un timestamp Unix) indicano quando il file è stato scritto l’ultima volta. Basa il
tuo watchdog su questi valori: finché continuano ad avanzare, il client funziona.

`last_state` è uno dei seguenti:

- `initialized`: l’integrazione è partita, ma lo stato del client non è ancora noto;
- `connected`: il client è connesso al server;
- `reconnecting`: il client non è connesso e sta tentando di riconnettersi.

`last_message` è uno tra `ping to {server} succeeded within {latency}`, `Connected to {server} within {latency}` e
`Retrying in {time}...`.

Il file viene scritto quando il client si connette, a ogni ping verso il server (ogni `keep_alive`) e a ogni
tentativo di riconnessione (al massimo ogni `max_retry_interval`). Se è più vecchio del maggiore di questi due
intervalli, il client è bloccato e va riavviato.

## Linux: il watchdog di systemd {#linux-the-systemd-watchdog}

Su Linux, systemd ha un watchdog integrato. Con l’integrazione attiva, il client si accorge quando systemd fornisce un
socket di watchdog e vi invia una segnalazione agli stessi eventi. Aggiungi `WatchdogSec` al servizio del client:

```shell
sudo systemctl edit rport
```

```text
[Service]
WatchdogSec=200
```

Poi riavvialo con `sudo systemctl restart rport`. Se systemd non riceve alcuna segnalazione entro `WatchdogSec`,
riavvia il client. Imposta `WatchdogSec` un po’ più lungo di `keep_alive` e `max_retry_interval`. Con entrambi a 3
minuti, 200 secondi vanno bene. Intervalli più brevi permettono al watchdog di intervenire prima, ma il client usa più
banda quando è inattivo.

Con `log_level = "debug"` il client registra `Using NOTIFY_SOCKET ... for systemd watchdog integration` quando ha
trovato il socket. Scrive anche `state.json`, così puoi vedere cosa succede.

## Windows: un’attività pianificata {#windows-a-scheduled-task}

Il servizio Windows non ha un watchdog integrato. Crea un’attività pianificata che esegua ogni pochi minuti un
controllo come questo:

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
