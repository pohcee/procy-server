---
title: "Profili dei dispositivi"
weight: 32
slug: device-profiles
source_hash: c9f6dad47a2d974da928d6453ba339a8f55ab51b98a6414771249232ccb0120a
---
{{< toc >}}

Un profilo dei dispositivi imposta molti dispositivi in una volta. Lo gestisci in Procy invece che nel `rport.conf` di ogni
dispositivo, scegli per quali [gruppi di dispositivi](/docs/devices/client-groups/) vale, e Procy lo invia ai loro
dispositivi entro pochi secondi, senza riavvii. Un dispositivo che entra più tardi in un gruppo riceve lo stesso. I
profili stabiliscono come vengono [monitorati](/docs/devices/monitoring/) i dispositivi e quali [tunnel tra
dispositivi](/docs/remote-access/tunnels-between-devices/), copie, [unità cloud](/docs/remote-access/cloud-storage/) e
[backup](/docs/devices/backups/) hanno.

I dispositivi richiedono il client Procy 0.47.0, e a te serve il server 0.47.0 se lo ospiti tu. I dispositivi con client meno
recenti continuano a funzionare con il loro `rport.conf`. I tunnel nei profili richiedono il server 0.48.0, e nessun client più recente.
Copie e unità cloud nei profili richiedono il server 0.49.0 e il client 0.44.0. I backup nei profili richiedono il server
0.50.0 e il client 0.50.0.

## Creare un profilo {#create-a-profile}

Gli amministratori trovano i profili in **Impostazioni → Profili dei dispositivi**.

1. Fai clic su **Aggiungi profilo** e dagli un nome.
2. Scegli i gruppi di dispositivi per cui vale. Puoi aggiungere anche singoli dispositivi.
3. Spunta ciò che il profilo imposta. Ciò che non spunti lo decidono il profilo successivo e il `rport.conf` di ogni
   dispositivo.
4. Aggiungi dei [tunnel](#tunnels), [copie e unità cloud](#cloud-storage), e [backup](#backups), se i dispositivi ne
   hanno bisogno.
5. Fai clic su **Crea profilo**. Aprilo dall’elenco per vedere a che punto è su ciascuno dei suoi
   dispositivi.

Un profilo può impostare:

- **Monitoraggio**: attivato o disattivato.
- **Misura ogni**: da 60 a 3600 secondi.
- **Tipi di file system**: si misurano solo le unità e i punti di montaggio con questi file system.
- **Unità e punti di montaggio esclusi**: per esempio `/mnt/*` o `h:`.
- **Schede di rete**: la scheda con la rotta predefinita, qualunque sia il suo nome sul dispositivo; una scheda LAN e una WAN
  per nome; o nessuna.

## Tunnel {#tunnels}

Un profilo può dare a ciascuno dei suoi dispositivi un proprio [tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/),
invece di doverne creare uno per dispositivo. Fai clic su **Aggiungi tunnel** nel profilo e scegli la direzione:

- **Da ogni dispositivo**: le macchine nella rete di ogni dispositivo si connettono a esso e raggiungono un servizio
  altrove. Per esempio, ogni filiale raggiunge il sistema degli ordini della sede centrale.
- **Verso ogni dispositivo**: le macchine in un unico luogo si connettono a un dispositivo lì e raggiungono un servizio su
  ogni dispositivo o dietro di esso. Per esempio, la sede centrale raggiunge la stampante di ogni filiale.

L’altra estremità è la stessa per tutti i dispositivi: un dispositivo, o fino a 8 per il
[failover](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices). Un dispositivo del profilo
che è esso stesso l’altra estremità non riceve il tunnel.

**Indirizzo** è dove il dispositivo di ingresso è in ascolto. Da ogni dispositivo, puoi scegliere **L’indirizzo di rete del
dispositivo**: ogni dispositivo è allora in ascolto sul proprio indirizzo, sulla scheda di rete con la rotta predefinita, e il
tunnel lo segue quando quell’indirizzo cambia. Per questo i dispositivi richiedono il client Procy 0.47.0; per le altre scelte
basta la 0.46.0. Dove i dispositivi ricevono l’indirizzo tramite DHCP, riservalo, perché le macchine che si connettono
devono conoscerlo.

**Prima porta** e **Ultima porta**: verso ogni dispositivo, tutti i tunnel partono dallo stesso dispositivo di ingresso, quindi
ognuno ha bisogno di una porta propria. Procy assegna a ogni dispositivo una porta libera dell’intervallo, e il dispositivo
la mantiene. La pagina del profilo mostra quale.

**Origini consentite** parte dalle reti private (`10.0.0.0/8`, `172.16.0.0/12` e `192.168.0.0/16`), perché le reti delle
sedi sono diverse. Se puoi, inseriscine di più ristrette.

**Percorso dei dati**: tramite il server Procy, direttamente tra i due dispositivi quando possibile, oppure solo direttamente. Vale
per il tunnel di ogni dispositivo. Il percorso diretto richiede il client Procy 0.52.0 su entrambi; vedi
[connessioni dirette](/docs/devices/direct-connections/).

Sono tunnel normali: compaiono nella pagina **Tunnel** con il loro stato e la loro attività, e prendono il nome dal tunnel
del profilo e dal dispositivo, come "Orders (branch-12)". Li modifichi solo nel profilo. I tunnel di più profili si sommano,
e i tunnel che hai creato tu restano come sono. Come ogni dispositivo con un tunnel tra dispositivi, questi dispositivi
restano nell’elenco dei dispositivi mentre sono offline, per quanto a lungo, finché non li elimini. Mantengono anche i loro
tunnel, anche se il gruppo del profilo è uno di soli dispositivi connessi.

{{< hint type=important >}}
Quando un dispositivo lascia il profilo, o elimini il tunnel o il profilo, Procy elimina il tunnel del dispositivo e le sue
connessioni terminano.
{{< /hint >}}

La pagina del profilo mostra il tunnel di ogni dispositivo, o perché non ne ha uno:

- **In configurazione**: viene creato o modificato entro pochi secondi.
- **In attesa che il dispositivo comunichi il suo indirizzo**: il suo client è troppo vecchio, o non si è connesso da
  quando l’hai aggiornato.
- **Un altro tunnel usa questo indirizzo e questa porta**: cambia uno dei due.
- **Nessuna porta dell’intervallo è libera**: amplia l’intervallo.
- **Il dispositivo di ingresso ha il numero massimo di tunnel consentito da questo server**: 50, salvo che il server
  imposti altro ([`max_per_client`](/docs/remote-access/tunnels-between-devices/#limits)). Usa un altro dispositivo di
  ingresso per alcuni dei dispositivi.
- **Il dispositivo all’altra estremità non esiste più**: scegline un altro nel profilo.

## Archiviazione cloud {#cloud-storage}

Un profilo può dare a ciascuno dei suoi dispositivi [copie](/docs/remote-access/cloud-storage/#copies) e [unità
cloud](/docs/remote-access/cloud-storage/#cloud-drives), in una posizione di archiviazione o nell’[archiviazione
condivisa](/docs/remote-access/shared-storage/). Per esempio, ogni filiale copia `D:\Exports` nello stesso bucket, ognuna in una
propria cartella. Fai clic su **Aggiungi copia** o **Aggiungi unità cloud** nel profilo. Le impostazioni sono quelle della copia o
dell’unità di un singolo dispositivo, tranne queste:

- **Cartella nella posizione**: `{device}` sta per la cartella propria di ogni dispositivo. Dev’essere una delle cartelle quando i
  dispositivi scrivono lì, perché non si sovrascrivano i file a vicenda: `{device}/Exports/` diventa `branch-12/Exports/` sul
  dispositivo "branch-12". Senza, tutti i dispositivi usano la stessa cartella, cosa possibile solo per una copia in download e
  un’unità in sola lettura.
- **Cartella su ogni dispositivo**: una cartella Windows come `D:\Exports`, o una come `/srv/exports` per gli altri dispositivi.
  Per un gruppo con entrambi, aggiungi una copia per ciascun tipo. Le unità condivise salvate non si possono usare, perché
  appartengono a un solo dispositivo.
- **Prima lettera di unità libera**: ogni dispositivo Windows riceve la prima lettera da Z: a ritroso che nessun’altra delle sue
  unità cloud usa. Procy non può vedere quali altre lettere siano occupate lì. Scegli una lettera se dev’essere la stessa su ogni
  dispositivo.

La cartella di un dispositivo riceve il nome del dispositivo quando la sua copia o unità viene creata, o il nome con un numero se
un’altra copia o unità usa già quella cartella. Resta la stessa se in seguito rinomini il dispositivo.

Una cartella in cui un dispositivo ha scritto resta di quel dispositivo, anche se lo togli dal profilo o lo elimini. Un altro
dispositivo con lo stesso nome riceve una cartella con un numero, quindi i suoi file non si mescolano mai con quelli del primo.

Sono normali copie e unità cloud: ognuna è nella scheda **File → Archiviazione cloud** del suo dispositivo, dove puoi anche eseguire o
mettere in pausa una copia. Le modifichi e le elimini solo nel profilo. Quelle di più profili si sommano, e quelle che hai creato tu
restano come sono.

{{< hint type=important >}}
Quando un dispositivo lascia il profilo, o elimini la copia, l’unità o il profilo, la copia si ferma, e l’unità viene rimossa dopo
il caricamento dei file in attesa. Tutti gli altri file restano, sul dispositivo e nel bucket.
{{< /hint >}}

La pagina del profilo mostra come va la copia o l’unità di ogni dispositivo, o perché non ne ha:

- **Un’altra copia o unità cloud usa questa cartella della posizione di archiviazione**: vedi [una cartella, uno
  scrittore](/docs/remote-access/cloud-storage/#one-folder-one-writer). Scegli un’altra cartella nel profilo.
- **Un’altra unità cloud del dispositivo ha questa lettera di unità o cartella**: cambia una delle due.
- **Questa cartella è per un altro sistema operativo**, o **non è un dispositivo Windows**: non c’è niente da fare se il gruppo ha
  entrambi i tipi di dispositivi.
- **La posizione di archiviazione non esiste più, oppure l’archiviazione condivisa è disattivata**: scegline un’altra nel profilo.
- **Il client Procy di questo dispositivo non accetta l’archiviazione cloud**: aggiornalo, o togli `enabled = false` in
  [`[storage]`](/docs/devices/cloud-storage/) dal suo `rport.conf`.

## Backup {#backups}

Un profilo può dare a ciascuno dei suoi dispositivi un [backup](/docs/devices/backups/). Per esempio, ogni filiale copia
il backup più recente in `D:\Backups` nello stesso bucket, ciascuna in una cartella tutta sua. Fai clic su **Aggiungi
backup** nel profilo. Le impostazioni sono quelle del backup di un singolo dispositivo, tranne queste:

- **Cartella nella posizione**: `{device}` sta per la cartella di ogni dispositivo, e deve essere una delle cartelle, per
  esempio `{device}/Nightly/`.
- **Cartella su ogni dispositivo**: una cartella Windows come `D:\Backups`, oppure una come `/srv/backups` per gli altri
  dispositivi.

Il profilo non dice quando vengono eseguiti i backup. Dopo aver salvato il profilo, aggiungi una pianificazione di tipo
**Backup** nella pagina **Pianificazioni**: scegli il backup del profilo in **Cosa eseguire**. Viene eseguita su tutti i
dispositivi del profilo.

Ogni dispositivo con il client Procy 0.50.0 o successivo riceve un backup. Sono backup normali: ciascuno è nella pagina
**Backup** e nella scheda **File → Archiviazione cloud** del suo dispositivo, dove puoi anche eseguirlo e metterlo in pausa. Li
modifichi ed elimini solo nel profilo.

{{< hint type=important >}}
Quando un dispositivo lascia il profilo, o elimini il backup o il profilo, Procy elimina l’impostazione di backup del
dispositivo. I backup già copiati restano nel bucket.
{{< /hint >}}

## Quale impostazione conta {#which-setting-counts}

Un dispositivo può avere più profili. Per ogni impostazione conta il primo di questi che la definisce:

1. le impostazioni proprie del dispositivo
2. i profili, nell’ordine dell’elenco; spostali in su e in giù con le frecce
3. il `rport.conf` del dispositivo

Così un profilo per tutti i dispositivi può impostare l’intervallo, e uno più in alto può impostarne uno più breve per alcuni
di essi.

Quando elimini un profilo, o un dispositivo lascia il suo gruppo, torna a contare il successivo in questo ordine.

## Impostazioni di un solo dispositivo {#settings-of-one-device}

La scheda **Impostazioni** di un dispositivo mostra ogni impostazione, il suo valore e da dove viene. Gli amministratori la
cambiano solo per questo dispositivo con **Modifica per questo dispositivo**. In **Schede di rete → Queste schede** vedono
le schede segnalate dal dispositivo.

Il dispositivo può trovarsi in uno di questi stati:

- **Applicate**: il dispositivo usa le impostazioni.
- **In invio**: le impostazioni sono in arrivo.
- **In attesa del dispositivo**: il dispositivo è offline e le riceverà quando si connette.
- **Problema**: il dispositivo non può usarne una, per esempio perché non ha una scheda di rete con quel
  nome, o non ha accettato le impostazioni. Per quella che non può usare vale il suo `rport.conf`; le altre vengono usate.
- **Da aggiornare**: il suo client è precedente alla versione 0.47.0.
- **Rifiutate dal dispositivo**: il suo `rport.conf` rifiuta le impostazioni dal server.

## Rifiutare le impostazioni dal server {#refuse-settings-from-the-server}

Per far decidere solo il file di un dispositivo, aggiungi questo al suo `rport.conf` e riavvia il client:

```toml
[client]
  settings_from_server = false
```

## Tramite l’API {#through-the-api}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/device-profiles \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Branch offices",
    "client_group_ids": ["branches"],
    "settings": {
      "monitoring": {
        "interval_s": 300,
        "fs_path_exclude": ["/mnt/*"],
        "network": {"mode": "auto"}
      }
    },
    "tunnels": [{
      "name": "Orders",
      "direction": "from_device",
      "client_ids": ["head-office"],
      "listen_host": "lan",
      "port": 8080,
      "sources": ["192.168.0.0/16"],
      "target": "127.0.0.1:80",
      "path": "direct_first"
    }]
  }'
```

`PUT /api/v1/device-profiles/{id}` sostituisce un profilo (rimanda l’`id` di ogni tunnel, copia, unità cloud e
backup, altrimenti i dispositivi ne ricevono di nuovi), `PUT /api/v1/device-profiles-order` cambia l’ordine, e
`/api/v1/clients/{client_id}/settings` contiene le impostazioni di un dispositivo. Vedi il
[riferimento dell’API](/docs/api/). Le modifiche sono nel registro di audit.
