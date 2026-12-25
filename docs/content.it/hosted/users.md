---
title: "Gestire utenti e gruppi di utenti"
weight: 30
slug: users
source_hash: 1c3a08dd2de7f4a60f64e27118c1ef63b8c3f3ba49ad3af50b4199a3b084f286
---
{{< toc >}}

Gli utenti sono le persone che accedono a Procy. Questa pagina mostra come gestire gli utenti, i loro gruppi e le loro
sessioni nell’interfaccia web e tramite l’API. Vale per Procy in hosting e per i server self-hosted. Su Procy in
hosting gli utenti sono i membri della tua organizzazione: per invitare persone e per sapere come accedono, vedi
[Organizzazioni e membri](/docs/hosted/organizations/).

## Nell’interfaccia web {#in-the-web-interface}

Gli amministratori gestiscono gli utenti in **Impostazioni**:

- **Utenti** elenca tutte le persone che possono accedere, con i loro gruppi. Su Procy in hosting aggiungi persone con
  **Invita membro**; su un server self-hosted con una sola organizzazione, con **Aggiungi utente**. Il menu delle
  azioni di ogni utente contiene **Modifica**, **Gestisci sessioni** (per vedere e terminare i suoi accessi),
  **Metodi di accesso** (gli account Google o Microsoft collegati all’utente, che puoi scollegare) e
  **Rimuovi dall’organizzazione** oppure **Elimina**.
- **Gruppi di utenti** elenca i gruppi, le autorizzazioni che ciascuno concede e quanti dispositivi ciascuno
  raggiunge. Un utente ottiene tutte le autorizzazioni di tutti i gruppi di cui fa parte. Vedi il
  [modello di autorizzazioni](/docs/hosted/permissions-model/). Apri un gruppo per vedere e modificare i suoi
  **membri** e i **gruppi di dispositivi** su cui è consentito, e per vedere i dispositivi che lo includono nel
  proprio elenco. Vedi [Chi può raggiungere un dispositivo](/docs/devices/who-can-reach-a-device/#the-user-groups-side).

Ogni utente gestisce la propria password, l’autenticazione a due fattori e il metodo di accesso in
**Impostazioni → Profilo**.

La rimozione o l’eliminazione di un utente termina subito le sue sessioni e revoca i suoi token API.

## Password {#passwords}

Dove gli utenti hanno una password, il server ne calcola l’hash prima di memorizzarla. Una nuova password deve avere
almeno 14 caratteri e superare un controllo contro parole e schemi comuni. Su un server self-hosted,
`password_min_length` e `password_zxcvbn_minscore` nella sezione `[api]` modificano queste regole.

Gli account che [accedono solo con single sign-on](/docs/hosted/organizations/#require-single-sign-on) non hanno
bisogno di una password.

## Tramite l’API {#through-the-api}

Gli endpoint `/users` e `/user-groups` gestiscono utenti e gruppi. Richiedono un amministratore. Il
[riferimento dell’API](/docs/api/) elenca ogni campo. Gli esempi usano un
[token API](/docs/api-and-cli/api-authentication/); se usi il self-hosting, sostituisci `https://procy.sh` con
l’indirizzo del tuo server.

### Elencare gli utenti {#list-users}

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/users
```

```json
{
  "data": [
    { "username": "admin@example.com", "groups": ["Administrators"] },
    { "username": "ops@example.com", "groups": ["Operators"] }
  ]
}
```

L’elenco non contiene mai gli hash delle password.

### Creare un utente {#create-a-user}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/users \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "username": "ops@example.com",
    "password": "<NEW_PASSWORD>",
    "groups": ["Operators"]
  }'
```

Su Procy in hosting è preferibile usare **Invita membro** nell’interfaccia web: gestisce anche le persone che hanno
già un account in un’altra organizzazione.

### Modificare un utente {#change-a-user}

Invia solo i campi che vuoi modificare. `groups` sostituisce l’intero elenco, quindi includi tutti i gruppi in cui
l’utente deve restare:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/users/ops@example.com \
  -H 'Content-Type: application/json' \
  --data-raw '{ "groups": ["Operators", "Support"] }'
```

Le modifiche ai gruppi hanno effetto immediato, anche per le sessioni già aperte. Una modifica della password ha
effetto al successivo accesso dell’utente: una sessione già aperta continua a funzionare finché non termina. Per
terminarla subito, elimina le sessioni dell’utente (`DELETE /api/v1/users/{user}/sessions`) oppure usa
**Gestisci sessioni** nell’interfaccia web.

### Eliminare un utente {#delete-a-user}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/users/ops@example.com
```

Su Procy in hosting questo rimuove l’utente solo dalla tua organizzazione.

### Impostare le autorizzazioni di un gruppo {#set-a-groups-permissions}

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/Operators \
  -H 'Content-Type: application/json' \
  --data-raw '{ "permissions": { "commands": true, "tunnels": true, "monitoring": true } }'
```

### Impostare i membri di un gruppo {#set-a-groups-members}

Invia l’elenco completo dei membri del gruppo in questa organizzazione. Le persone che non compaiono nell’elenco
escono dal gruppo:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/support/members \
  -H 'Content-Type: application/json' \
  --data-raw '{ "users": ["alice@example.com", "bob@example.com"] }'
```

Valgono le stesse regole di quando modifichi i gruppi di un utente: un’organizzazione mantiene almeno un
amministratore e, dove gli utenti non possono essere modificati (un unico utente statico), il server rifiuta.

### Impostare i gruppi di dispositivi su cui un gruppo è consentito {#set-the-device-groups-a-group-is-allowed-on}

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/support/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{ "client_groups": ["ci-runners", "web-servers"] }'
```

Questo stabilisce esattamente quali [gruppi di dispositivi](/docs/devices/client-groups/) consentono il gruppo di
utenti: viene aggiunto a quelli elencati e rimosso dagli altri. `GET /api/v1/user-groups/support/access` mostra i suoi
membri, i suoi gruppi di dispositivi, i dispositivi che lo includono e quanti dispositivi raggiunge.

### Eliminare un gruppo {#delete-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/user-groups/support
```

Questo rimuove il gruppo anche da ogni gruppo di dispositivi e dall’elenco proprio di ogni dispositivo, e registra
ogni rimozione nel registro di audit. Un gruppo creato in seguito con lo stesso nome parte senza alcun accesso.

## Self-hosted: dove sono memorizzati gli utenti {#self-hosted-where-users-are-stored}

Su un server self-hosted gli utenti si trovano in un database, in un file JSON o in un unico utente statico, come
descritto in [Autenticazione dell’API](/docs/api-and-cli/api-authentication/). Questo cambia ciò che puoi fare:

- **Database:** tutto ciò che è descritto in questa pagina funziona. Le autorizzazioni dei gruppi richiedono la tabella
  `group_details` (`auth_group_details_table`).
- **File JSON (`auth_file`):** l’API degli utenti funziona, ma le modifiche fatte al di fuori dell’API vengono lette
  solo al riavvio di `rportd`. Le autorizzazioni dei gruppi non possono essere memorizzate, quindi solo
  `Administrators` può usare la maggior parte delle funzioni.
- **Unico utente statico (`auth`):** non c’è gestione degli utenti.

Crea almeno un utente nel gruppo `Administrators` prima di usare l’API degli utenti.
