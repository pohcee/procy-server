---
title: "Monitoraggio di CPU, memoria e dischi"
weight: 60
slug: monitoring
source_hash: f0c420584a82ad8fbd3af40b15eeafb00ccf8e7eaa17ab7c08b0f4ab8f13ef53
---
{{< toc >}}

Il client Procy raccoglie dati di base sulle prestazioni del suo dispositivo e li invia al server. Usali per vedere
quanto è carico un dispositivo e cosa riempie i suoi dischi. Vale per Procy in hosting e per i server self-hosted. Il
monitoraggio è attivo per impostazione predefinita.

Il client raccoglie:

- l’utilizzo della CPU (percentuale)
- l’utilizzo della memoria (percentuale)
- l’utilizzo dell’IO (percentuale)
- il livello di riempimento di dischi e punti di montaggio
- facoltativamente, la larghezza di banda di un massimo di due schede di rete

## Dove vederlo {#where-to-see-it}

Apri un dispositivo e vai alla sua scheda **Monitoraggio**. Mostra l’utilizzo di CPU, memoria e disco nelle ultime
2–48 ore. Gli utenti hanno bisogno dell’[autorizzazione](/docs/hosted/permissions-model/) `monitoring`.

Tramite l’API, `/api/v1/clients/{client_id}/metrics`, `/graph-metrics` e `/mountpoints` restituiscono i dati. Vedi il
[riferimento dell’API](/docs/api/).

Procy non invia avvisi. Per ricevere avvisi al superamento di soglie, recupera i dati tramite l’API e passali al tuo
sistema di allerta.

## Impostazioni del client {#client-settings}

Per impostarlo su molti dispositivi in una volta, usa un [profilo dei dispositivi](/docs/devices/device-profiles/) (client
Procy 0.47.0 o successivo): vale ciò che impostano un profilo o la scheda **Impostazioni** del dispositivo, e il file imposta
il resto.

La sezione `[monitoring]` di `rport.conf` controlla cosa raccoglie il client:

```toml
[monitoring]
  ## Imposta false per smettere di inviare i dati di monitoraggio.
  enabled = true
  ## Ogni quanti secondi raccogliere. I valori sotto 60 vengono portati a 60.
  #interval = 60
  ## Quali file system e punti di montaggio osservare.
  #fs_type_include = ['ext3','ext4','xfs','jfs','ntfs','btrfs','hfs','apfs','exfat','smbfs','nfs']
  #fs_path_exclude = ['/mnt/*','h:']
  ## Larghezza di banda di due schede di rete: nome del dispositivo e velocità massima in Mbit/s.
  #net_lan = ['eth0', '1000']
  #net_wan = ['', '1000']
```

Disattiva il monitoraggio sui dispositivi dove non ti serve, per risparmiare banda. Se la configurazione di un client
non ha una sezione `[monitoring]`, copiala da
[rport.example.conf](https://github.com/pohcee/procy-server/blob/main/rport.example.conf), che documenta ogni opzione.

## Impostazioni del server (self-hosted) {#server-settings-self-hosted}

La sezione `[monitoring]` di `rportd.conf` disattiva il monitoraggio per l’intero server (`enabled = false`) e
stabilisce per quanto tempo vengono conservati i dati:

```toml
[monitoring]
  #enabled = true
  ## Usa il suffisso d (giorni) o h (ore).
  #data_storage_duration = "7d"
```

I dati più vecchi vengono eliminati automaticamente. Con SQLite i dati si trovano in `monitoring.db` nella directory
dei dati del server; con [Postgres](/docs/self-hosting/postgres/) si trovano nel database. Pianifica lo spazio: con
centinaia di dispositivi i dati possono superare i 10 GB. Per tenere `monitoring.db` su un altro disco, sostituiscilo
con un collegamento simbolico.
