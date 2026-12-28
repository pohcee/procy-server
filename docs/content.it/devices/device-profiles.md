---
title: "Profili dei dispositivi"
weight: 32
slug: device-profiles
source_hash: 1e6755d36260fbec3154137abda4b8d997141074ff3d8d0a3e472878f437a7a1
---
{{< toc >}}

Un profilo dei dispositivi imposta molti dispositivi in una volta. Lo gestisci in Procy invece che nel `rport.conf` di ogni
dispositivo, scegli per quali [gruppi di dispositivi](/docs/devices/client-groups/) vale, e Procy lo invia ai loro
dispositivi entro pochi secondi, senza riavvii. Un dispositivo che entra più tardi in un gruppo riceve le stesse
impostazioni. Per ora i profili stabiliscono come vengono [monitorati](/docs/devices/monitoring/) i dispositivi.

I dispositivi richiedono il client Procy 0.47.0, e a te serve il server 0.47.0 se lo ospiti tu. I dispositivi con client meno
recenti continuano a funzionare con il loro `rport.conf`.

## Creare un profilo {#create-a-profile}

Gli amministratori trovano i profili in **Impostazioni → Profili dei dispositivi**.

1. Fai clic su **Aggiungi profilo** e dagli un nome.
2. Scegli i gruppi di dispositivi per cui vale. Puoi aggiungere anche singoli dispositivi.
3. Spunta ciò che il profilo imposta. Ciò che non spunti lo decidono il profilo successivo e il `rport.conf` di ogni
   dispositivo.
4. Fai clic su **Crea profilo**. Aprilo dall’elenco per vedere a che punto è su ciascuno dei suoi
   dispositivi.

Un profilo può impostare:

- **Monitoraggio**: attivato o disattivato.
- **Misura ogni**: da 60 a 3600 secondi.
- **Tipi di file system**: si misurano solo le unità e i punti di montaggio con questi file system.
- **Unità e punti di montaggio esclusi**: per esempio `/mnt/*` o `h:`.
- **Schede di rete**: la scheda con la rotta predefinita, qualunque sia il suo nome sul dispositivo; una scheda LAN e una WAN
  per nome; o nessuna.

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
    }
  }'
```

`PUT /api/v1/device-profiles/{id}` sostituisce un profilo, `PUT /api/v1/device-profiles-order` cambia l’ordine, e
`/api/v1/clients/{client_id}/settings` contiene le impostazioni di un dispositivo. Vedi il
[riferimento dell’API](/docs/api/). Le modifiche sono nel registro di audit.
