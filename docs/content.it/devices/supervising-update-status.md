---
title: "Stato degli aggiornamenti del sistema operativo"
weight: 50
slug: supervising-update-status
source_hash: 1c6893d024d044c38ff6c43f1122d5223e435e69616da4e93b844987d1513e82
---
{{< toc >}}

Il client Procy controlla regolarmente quali aggiornamenti del sistema operativo sono in sospeso sul suo dispositivo e
invia un riepilogo al server. Vedi così il livello di patch di tutti i tuoi dispositivi in un unico posto, senza
accedere a ciascuno di essi. Questa pagina vale per Procy in hosting e per i server self-hosted.

Questa pagina riguarda gli aggiornamenti del sistema operativo. Per il risultato dell’ultimo aggiornamento del client
Procy stesso, esegui `procy service update --status` sul dispositivo (vedi
[Aggiornare i client](/docs/devices/client-pairing/#updating-clients)).

## Dove vederlo {#where-to-see-it}

Apri un dispositivo e vai alla sua scheda **Inventario**. La scheda **Stato degli aggiornamenti** mostra il numero di
aggiornamenti e di aggiornamenti di sicurezza in sospeso, se è in sospeso un riavvio e quando il client ha effettuato
l’ultimo controllo. Elenca anche ogni aggiornamento in sospeso.

Tramite l’API, ogni dispositivo ha un oggetto `updates_status`:

```json
{
  "updates_status": {
    "refreshed": "2026-11-16T06:45:56Z",
    "updates_available": 109,
    "security_updates_available": 41,
    "update_summaries": [
      {
        "title": "libatomic1",
        "description": "libatomic1 10.3.0-1ubuntu1~20.04 Ubuntu:20.04/focal-updates, Ubuntu:20.04/focal-security [amd64]",
        "reboot_required": false,
        "is_security_update": true
      }
    ],
    "reboot_pending": false
  }
}
```

Fai clic su **Aggiorna** accanto allo stato perché un dispositivo connesso esegua subito un nuovo controllo; tramite
l’API, `POST /api/v1/clients/{client_id}/updates-status` fa la stessa cosa.

Per installare gli aggiornamenti, esegui la voce predefinita **OS updates** della **Libreria di script** su un
dispositivo o su un gruppo di client. Installa tutti gli aggiornamenti in sospeso e, se necessario, riavvia il
dispositivo. Al termine il dispositivo riporta di nuovo il suo stato. Un dispositivo che mostra ancora
**Riavvio in sospeso** (per esempio un host su cui gira il server Procy, che OS updates non riavvia mai) può essere
riavviato con la voce predefinita **Restart**; la pagina Dispositivi può filtrare per **Riavvio in sospeso** e
riavviare i dispositivi selezionati.

## Sistemi supportati {#supported-systems}

- Debian e Ubuntu, con `apt-get`
- Red Hat, CentOS e derivate, con `yum` o `dnf`
- SUSE, con `zypper`
- Windows, con Windows Update

## Con quale frequenza controlla {#how-often-it-checks}

Per impostazione predefinita il client controlla ogni 4 ore. Puoi cambiare l’intervallo con `updates_interval` nella
sezione `[client]` di `rport.conf`, con l’unità `h` (ore) o `m` (minuti):

```toml
[client]
  updates_interval = '4h'
```

`updates_interval = '0'` disattiva la funzionalità. In tal caso viene rifiutato anche un aggiornamento richiesto dal
server.

## Regole sudo (Linux) {#sudo-rules-linux}

Su Debian, Ubuntu e SUSE solo root può aggiornare gli elenchi dei pacchetti, mentre il client gira come utente non
privilegiato `rport`. L’[installer](/docs/devices/install-and-run-a-client/) crea la regola sudo necessaria. Se hai
installato il client a mano, crea tu stesso `/etc/sudoers.d/rport-update-status`.

Debian e Ubuntu:

```text
rport ALL=NOPASSWD: SETENV: /usr/bin/apt-get update -o Debug\:\:NoLocking=true
```

SUSE:

```text
rport ALL=NOPASSWD: SETENV: /usr/bin/zypper refresh *
```
