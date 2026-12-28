---
title: "Profili dei dispositivi"
weight: 32
slug: device-profiles
source_hash: 4aaf80e8fde85fc1c35e66096e4c592e4da6fea1cbd5636c226cb4499317949f
---
{{< toc >}}

Un profilo dei dispositivi imposta molti dispositivi in una volta. Lo gestisci in Procy invece che nel `rport.conf` di ogni
dispositivo, scegli per quali [gruppi di dispositivi](/docs/devices/client-groups/) vale, e Procy lo invia ai loro
dispositivi entro pochi secondi, senza riavvii. Un dispositivo che entra più tardi in un gruppo riceve lo stesso. I
profili stabiliscono come vengono [monitorati](/docs/devices/monitoring/) i dispositivi e quali [tunnel tra
dispositivi](/docs/remote-access/tunnels-between-devices/) hanno.

I dispositivi richiedono il client Procy 0.47.0, e a te serve il server 0.47.0 se lo ospiti tu. I dispositivi con client meno
recenti continuano a funzionare con il loro `rport.conf`. I tunnel nei profili richiedono il server 0.48.0, e nessun client più recente.

## Creare un profilo {#create-a-profile}

Gli amministratori trovano i profili in **Impostazioni → Profili dei dispositivi**.

1. Fai clic su **Aggiungi profilo** e dagli un nome.
2. Scegli i gruppi di dispositivi per cui vale. Puoi aggiungere anche singoli dispositivi.
3. Spunta ciò che il profilo imposta. Ciò che non spunti lo decidono il profilo successivo e il `rport.conf` di ogni
   dispositivo.
4. Aggiungi dei [tunnel](#tunnels) se i dispositivi ne hanno bisogno.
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
      "target": "127.0.0.1:80"
    }]
  }'
```

`PUT /api/v1/device-profiles/{id}` sostituisce un profilo (rimanda l’`id` di ogni tunnel, altrimenti i dispositivi ricevono
nuovi tunnel), `PUT /api/v1/device-profiles-order` cambia l’ordine, e
`/api/v1/clients/{client_id}/settings` contiene le impostazioni di un dispositivo. Vedi il
[riferimento dell’API](/docs/api/). Le modifiche sono nel registro di audit.
