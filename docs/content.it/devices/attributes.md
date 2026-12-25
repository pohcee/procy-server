---
title: "Tag ed etichette dei dispositivi"
weight: 40
slug: attributes
source_hash: bc1548440a0db43a45b53070c983a003550cd85e9b8a78477580df53f636cd19
---
{{< toc >}}

Tag ed etichette descrivono i tuoi dispositivi, così puoi trovarli, filtrarli e raggrupparli. Questa pagina mostra
come impostarli nell’interfaccia web, sul dispositivo e tramite l’API. Vale per Procy in hosting e per i server
self-hosted.

- I **tag** sono singole parole: `["win", "server", "vm"]`.
- Le **etichette** sono coppie chiave-valore: `{"country": "France", "city": "Lille", "datacenter": "OVH"}`.

Procy conserva i tag e le etichette di un dispositivo sul server. Il file degli attributi di un nuovo dispositivo li
imposta alla sua prima connessione; in seguito li modifichi sul sito web o tramite l’API, che il dispositivo sia online
o no. Usali nelle regole dei [gruppi di dispositivi](/docs/devices/client-groups/), per esempio per dare a un team
l’accesso a tutti i dispositivi con il tag `workstation`. Vedi
[Chi può raggiungere un dispositivo](/docs/devices/who-can-reach-a-device/).

## Nell’interfaccia web {#in-the-web-interface}

Apri il dispositivo, vai alla scheda **Inventario** e scegli **Modifica** nella scheda **Tag ed etichette**. Lì puoi
aggiungere, modificare e rimuovere tag ed etichette, anche mentre il dispositivo è offline.

La modifica ha effetto subito, per esempio su quali gruppi di dispositivi includono il dispositivo. Quando il
dispositivo è online, Procy scrive la modifica anche nel suo file degli attributi. Si tratta di un tentativo senza
garanzie: se non riesce, la modifica sul server resta valida.

## Sul dispositivo {#on-the-device}

Il file degli attributi di un nuovo dispositivo ne imposta i primi tag ed etichette. Il file è un file JSON indicato
con `attributes_file_path` nella sezione `[client]` di `rport.conf`. L’installer usa
`/var/lib/rport/client_attributes.json` su Linux e `C:\Program Files\rport\client_attributes.json` su Windows, e vi
scrive come etichette la città e il paese del dispositivo quando riesce a ricavarli.

```toml
[client]
  attributes_file_path = "/var/lib/rport/client_attributes.json"
```

```json
{
  "tags": ["win", "server", "vm"],
  "labels": {
    "country": "France",
    "city": "Lille",
    "datacenter": "OVH"
  }
}
```

Senza un file degli attributi puoi impostare i primi tag, ma non le etichette, con `tags = ['win', 'server']` nella
sezione `[client]` di `rport.conf`. Se sono impostati entrambi, prevale `attributes_file_path`.

{{< hint type=important title="Solo alla prima connessione" >}}
Procy legge i tag e le etichette riportati da un dispositivo solo la prima volta che vede il dispositivo. In seguito,
modificare il file degli attributi o `tags =` sul dispositivo non li cambia, nemmeno dopo un riavvio. Modificali sul
sito web o tramite l’API. Poiché il dispositivo non può cambiarli, tag ed etichette si possono usare in sicurezza nei
gruppi di dispositivi che concedono l’accesso o che [richiedono un’approvazione](/docs/remote-access/access-requests/).
{{< /hint >}}

Un dispositivo eliminato sul server che si connette di nuovo conta come nuovo: il suo file ne imposta di nuovo tag ed
etichette. Procy mantiene il file allineato ai valori del server scrivendovi le modifiche mentre il dispositivo è
online.

## Tramite l’API {#through-the-api}

Invia i nuovi tag ed etichette completi a `PUT /api/v1/clients/{client_id}/attributes`. Gli aggiornamenti parziali non
sono supportati:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/clients/web-01/attributes \
  -H 'Content-Type: application/json' \
  --data-raw '{"tags": ["linux", "web"], "labels": {"city": "Lille"}}'
```

`GET /api/v1/clients/{client_id}/attributes` li restituisce. Entrambe le chiamate funzionano che il dispositivo sia
online o no. Il server salva la modifica e poi la invia al dispositivo, se è connesso.

## Filtrare {#filtering}

Filtra l’elenco dei dispositivi per tag ed etichette con `filter[tags]` e `filter[labels]`. Le etichette vengono
confrontate nella forma `key: value`. `*` funziona come carattere jolly:

```text
GET /api/v1/clients?filter[tags]=server
GET /api/v1/clients?filter[tags]=ser*
GET /api/v1/clients?filter[tags]=and(Linux,Datacenter 4)
GET /api/v1/clients?filter[labels]=city: Cologne
GET /api/v1/clients?filter[labels]=*: Cologne
```

Codifica gli spazi nell’URL come `%20`. `GET /api/v1/client-tags` elenca ogni tag con i dispositivi che lo hanno. Vedi
il [riferimento dell’API](/docs/api/) per tutti i filtri.
