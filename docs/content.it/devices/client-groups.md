---
title: "Gruppi di dispositivi"
weight: 30
slug: client-groups
source_hash: 9a8e4d1e7db9a1b8094e2ae2ace91dacba14b11018dd0bcca61470483d13c0fa
---
{{< toc >}}

Un gruppo di dispositivi è un insieme di dispositivi con un nome. L’API e la configurazione lo chiamano
**client group** (`/client-groups`). Usa i gruppi per
[dare ai gruppi di utenti l’accesso](/docs/devices/who-can-reach-a-device/) a molti dispositivi in una volta, per
eseguire comandi e pianificazioni su molti dispositivi e per filtrare l’elenco dei dispositivi. Un gruppo può elencare
dispositivi scelti oppure selezionarli tramite regole, per esempio tutti i dispositivi Linux con un certo tag. I
dispositivi che corrispondono alle regole entrano nel gruppo da soli. Questa pagina vale per Procy in hosting e per i
server self-hosted.

## Gestire i gruppi {#manage-groups}

Gli amministratori vedono i gruppi in **Impostazioni → Gruppi di dispositivi**, con il numero di dispositivi di
ciascuno, quanti di essi sono online, le sue regole descritte a parole e i suoi **Gruppi di utenti consentiti**. Un
gruppo senza gruppi di utenti consentiti mostra **Solo amministratori**: nessun altro raggiunge i suoi dispositivi
tramite esso. Nella pagina **Dispositivi**, il selettore dei gruppi filtra l’elenco per gruppo.

**Aggiungi gruppo** apre l’editor. Assegna al gruppo un ID e una descrizione, poi scegline i dispositivi:

- **Dispositivi scelti**: scegli i dispositivi da un elenco. Il gruppo contiene esattamente quei dispositivi e puoi
  aggiungerne o rimuoverne uno alla volta, anche dalla scheda **Accesso** del dispositivo (**Aggiungi al gruppo**).
- **Dispositivi con tag**: tutti i dispositivi con un certo tag, per esempio `ci`.
- **Regole personalizzate**: una riga per regola, come famiglia del sistema operativo, nome o un’etichetta, con
  "Dispositivi che corrispondono a **tutte** queste regole". I valori sono chip; `*` è un carattere jolly. Una regola
  sui tag può richiedere **uno** o **tutti** i suoi tag.

Mentre modifichi, l’**anteprima** elenca i dispositivi che corrisponderebbero, con i valori delle regole che ciascuno
soddisfa. Quando una modifica farebbe uscire dei dispositivi dal gruppo, l’anteprima li elenca. Se salvi un gruppo che
non corrisponde ad alcun dispositivo, ti viene chiesta una conferma.

In **Gruppi di utenti consentiti** scegli tra i tuoi gruppi di utenti esistenti. I loro membri raggiungono ogni
dispositivo del gruppo. Puoi impostarlo anche dal gruppo di utenti: vedi
[Chi può raggiungere un dispositivo](/docs/devices/who-can-reach-a-device/#the-user-groups-side).

Modificare le regole di un gruppo nell’editor invia le nuove regole. Modificare solo la descrizione o i gruppi di
utenti consentiti lascia le regole invariate.

## Regole {#rules}

I `params` di un gruppo decidono quali dispositivi ne fanno parte. Ogni parametro accetta un elenco di valori:

- un valore esatto, senza distinzione tra maiuscole e minuscole: `"client_id": ["web-01", "web-02"]` seleziona questi
  due dispositivi;
- un valore con caratteri jolly `*`, senza distinzione tra maiuscole e minuscole: `"os_family": ["linux*", "*win*"]`
  seleziona i dispositivi la cui famiglia di sistema operativo inizia con `linux` o contiene `win`.

Un dispositivo soddisfa un parametro se corrisponde a uno qualsiasi dei suoi valori. Con più parametri, un dispositivo
deve soddisfarli tutti:

```json
"params": {
  "tag": ["QA", "my-tag*"],
  "os_family": ["linux*", "ubuntu*"]
}
```

seleziona i dispositivi che hanno il tag `QA` o un tag che inizia con `my-tag`, **e** la cui famiglia di sistema
operativo inizia con `linux` o `ubuntu`. Per un parametro che sul dispositivo ha più valori, come i tag o gli indirizzi
IP, basta un valore corrispondente.

Per richiedere più tag contemporaneamente, usa `and`:

```json
"params": {
  "tag": { "and": ["Linux", "Datacenter 3"] }
}
```

`or` funziona allo stesso modo ed è il comportamento predefinito per un semplice elenco.

Una regola sulle etichette elenca le chiavi delle etichette e i valori che ciascuna può avere:

```json
"params": {
  "label": { "site": ["lab-*"], "role": ["web", "db"] }
}
```

seleziona i dispositivi con un’etichetta `site` che inizia con `lab-` **e** un’etichetta `role` uguale a `web` o `db`.
Ogni chiave elencata deve essere presente sul dispositivo.

Tre cose da tenere a mente:

- Un gruppo **senza regole** (`"params": {}`) non corrisponde ad alcun dispositivo.
- Una regola omessa non limita il gruppo, quindi **rimuovere una regola lo amplia**. Una regola con un elenco vuoto
  (`"client_id": []`) non corrisponde ad alcun dispositivo.
- Tag ed etichette sono [conservati da Procy](/docs/devices/attributes/) e non possono essere modificati dal
  dispositivo. Nome, hostname, sistema operativo, indirizzi e versione arrivano dal dispositivo a ogni connessione.

I parametri sono `client_id`, `name`, `hostname`, `os`, `os_arch`, `os_family`, `os_kernel`, `ipv4`, `ipv6`, `tag`,
`label`, `version` (versione del client), `address`, `client_auth_id` (la
[credenziale di dispositivo](/docs/devices/who-can-reach-a-device/#device-credentials-are-not-access) con cui il
dispositivo si connette) e `connection_state`.

Il campo `client_ids` di un gruppo elenca i dispositivi che ne fanno parte. È di sola lettura.

## Gestire i gruppi tramite l’API {#manage-groups-through-the-api}

Gli endpoint `/client-groups` creano, modificano, elencano ed eliminano i gruppi di dispositivi. Per modificare un
gruppo serve un amministratore. Se usi il self-hosting, sostituisci `https://procy.sh` con l’indirizzo del tuo server,
e vedi [Autenticazione dell’API](/docs/api-and-cli/api-authentication/) per i token.

### Creare un gruppo {#create-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### Modificare un gruppo {#change-a-group}

Una modifica sostituisce la descrizione e i gruppi di utenti consentiti. Ometti `params` per lasciare invariate le
regole del gruppo, oppure invia `"params": {}` per rimuoverle. Questa modifica imposta tutti e tre:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/client-groups/qa-linux \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA", "my-tag*"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### Visualizzare un gruppo {#show-a-group}

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/client-groups/qa-linux
```

```json
{
  "data": {
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "os_family": ["linux*", "ubuntu*"],
      "tag": ["QA", "my-tag*"]
    },
    "allowed_user_groups": ["QA"],
    "client_ids": ["qa-ubuntu-16", "qa-ubuntu-20"]
  }
}
```

La risposta elenca ogni parametro; quelli non impostati valgono `null` (omessi sopra). `GET /api/v1/client-groups`
elenca tutti i gruppi.

### Anteprima delle regole di un gruppo {#preview-a-groups-rules}

`POST /api/v1/client-groups/preview` restituisce i dispositivi che le regole selezionerebbero, senza salvare nulla.
Quando modifichi un gruppo, aggiungi `group_id` per vedere anche i dispositivi che ne uscirebbero:

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/preview \
  -H 'Content-Type: application/json' \
  --data-raw '{"params": {"tag": ["ci"]}, "group_id": "ci-runners"}'
```

```json
{
  "data": {
    "total": 2,
    "connected": 1,
    "clients": [
      { "id": "runner-01", "name": "runner-01", "hostname": "runner-01", "connection_state": "connected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci", "linux"],
                    "matched": true, "matched_values": ["ci"] }] },
      { "id": "runner-02", "name": "runner-02", "hostname": "runner-02", "connection_state": "disconnected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci"],
                    "matched": true, "matched_values": ["ci"] }] }
    ],
    "truncated": false,
    "leaving": [{ "id": "web-01", "name": "web-01" }]
  }
}
```

`clients` elenca al massimo 200 dispositivi, ordinati per nome; `total` li conta tutti. Le regole che il salvataggio
rifiuterebbe restituiscono un 400 con lo stesso messaggio.

### Aggiungere o rimuovere un singolo dispositivo {#add-or-remove-one-device}

Per un gruppo di dispositivi scelti (la sua unica regola è `client_id`, oppure non ha regole), aggiungi o rimuovi un
dispositivo senza inviare l’intero gruppo:

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/ci-runners/clients \
  -H 'Content-Type: application/json' \
  --data-raw '{"client_id": "web-01"}'

curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/ci-runners/clients/web-01
```

Un gruppo che seleziona i dispositivi con altre regole risponde 409 (`group_has_rules`). Rimuovere l’ultimo
dispositivo lascia `"client_id": []`, che non corrisponde ad alcun dispositivo.

### Eliminare un gruppo {#delete-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/qa-linux
```

I dispositivi stessi non vengono toccati.
