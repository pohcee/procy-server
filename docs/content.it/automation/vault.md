---
title: "Cassaforte: password e segreti condivisi"
weight: 50
slug: vault
source_hash: 74aebd628918ca65a5988a008773f81d6cb5a48e0e37a6f69087cfa5e1b56730
---
{{< toc >}}

La cassaforte conserva password, chiavi e note sul server, cifrate, così il tuo team può condividerle senza farle
girare in copia. Una voce può appartenere a un dispositivo o essere globale, e può essere riservata a un gruppo di
utenti. Questa pagina vale per Procy in hosting e per i server self-hosted; cambia solo lo
[sblocco](#self-hosted-initialize-unlock-and-lock).

* **Procy in hosting:** la cassaforte è pronta all’uso. Le voci di ogni organizzazione sono cifrate con la chiave
  propria dell’organizzazione; non c’è una passphrase e la cassaforte non è mai bloccata.
* **Self-hosted:** un amministratore imposta una passphrase una volta sola e la usa per sbloccare la cassaforte dopo
  ogni riavvio del server (a meno che il server non usi un provider di chiavi, vedi sotto).

Il tuo gruppo di utenti ha bisogno dell’autorizzazione **vault** (vedi [autorizzazioni](/docs/hosted/permissions-model/)).

## Usare la cassaforte nell’interfaccia web {#use-the-vault-in-the-web-interface}

Apri **Impostazioni → Cassaforte**. Le voci sono raggruppate in voci globali e voci per dispositivo.

Fai clic su **Aggiungi voce** e compila:

**Chiave**
: Un nome per la voce, per esempio `router admin password`.

**Tipo**
: `secret` (predefinito), `text`, `string` o `markdown`. Il tipo indica all’interfaccia come mostrare il valore.

**ID client (facoltativo)**
: Il dispositivo a cui appartiene la voce. Lascialo vuoto per una voce globale.

**Gruppo di utenti richiesto (facoltativo)**
: Se impostato, solo i membri di questo gruppo di utenti possono leggere, modificare o eliminare il valore.

**Valore**
: Il segreto vero e proprio. Solo questo campo è cifrato; la chiave, l’ID client e gli altri campi sono memorizzati in
  chiaro, quindi non inserirvi segreti.

Usa il menu accanto a una voce per visualizzarla, modificarla o eliminarla.

{{< hint type=tip >}}
Per gli accessi SSH e di desktop remoto, usa le [credenziali](/docs/remote-access/terminal/#credentials) del
dispositivo invece delle voci della cassaforte: così le persone possono usare una password senza vederla. Per una
chiave che usi solo tu, vedi [le tue chiavi SSH](/docs/remote-access/terminal/#your-own-ssh-keys), anch’esse cifrate
con la chiave della cassaforte. Una voce `ssh-user` funziona ancora sui dispositivi senza una credenziale SSH.
`procy-metadata` stampa tutte le voci della cassaforte di un dispositivo.
{{< /hint >}}

## Usare la cassaforte tramite l’API {#use-the-vault-through-the-api}

Gli esempi usano un [token API](/docs/api-and-cli/api-authentication/) e Procy in hosting:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Aggiungere una voce:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/vault" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "client_id": "client123",
    "required_group": "",
    "key": "asset-tag",
    "value": "A-1042",
    "type": "string"
  }' | jq
```

La risposta contiene l’`id` della nuova voce.

Elencare le voci (senza i loro valori):

```shell
curl -s -g -u "$CREDS" "$PROCY/vault?filter[client_id]=client123&sort=key" | jq
```

Leggere una voce con il suo valore decifrato:

```shell
curl -s -u "$CREDS" "$PROCY/vault/5" | jq
```

```json
{
  "data": {
    "id": 5,
    "client_id": "client123",
    "required_group": "",
    "key": "asset-tag",
    "value": "A-1042",
    "type": "string",
    "created_at": "2026-11-25T09:46:07Z",
    "created_by": "you@example.com",
    "updated_at": "2026-11-25T09:46:07Z",
    "updated_by": "you@example.com"
  }
}
```

Modifica una voce con `PUT /vault/{id}` e il corpo completo (tutti i campi, come quando la aggiungi) ed eliminala con
`DELETE /vault/{id}`.

Gli elenchi si possono ordinare e filtrare per `id`, `client_id`, `created_by`, `created_at` e `key`, per esempio
`?sort=-created_at` (prima le più recenti) o `?filter[key]=one,two` (una delle due chiavi). Con curl, passa `-g` perché
le parentesi quadre non vengano interpretate come pattern.

## Backup della cassaforte {#back-up-the-vault}

Se la chiave della cassaforte va persa (sui server self-hosted: la passphrase), i suoi valori non possono più essere
letti. Conserva un backup dei valori, per esempio con questo script. Richiede un token API di un membro di un gruppo
che possa leggere tutte le voci.

```bash
#!/bin/sh
set -e
PROCY=https://procy.sh/api/v1
CREDS='you@example.com:<api-token>'
DIR=./vault-backup
mkdir -p "$DIR"
for ID in $(curl -sf -u "$CREDS" "$PROCY/vault" | jq -r '.data[].id'); do
  curl -sf -u "$CREDS" "$PROCY/vault/$ID" -o "$DIR/$ID.json"
done
tar czf vault-backup.tar.gz "$DIR"
# rimuove le copie in chiaro
find "$DIR" -type f -exec shred -u {} \;
rm -rf "$DIR"
```

L’archivio contiene i valori in chiaro. Conservalo cifrato.

## Self-hosted: inizializzare, sbloccare e bloccare {#self-hosted-initialize-unlock-and-lock}

**Solo self-hosted.** Su un server standalone la cassaforte è protetta da una passphrase da 4 a 32 byte. Il server
conserva la passphrase solo in memoria, quindi dopo ogni riavvio la cassaforte è **bloccata** finché un amministratore
non la sblocca. Se la passphrase va persa, con essa vanno persi i valori.

Nell’interfaccia web, **Impostazioni → Cassaforte** mostra **Inizializza la cassaforte** la prima volta (inserisci e
ripeti la passphrase), **Sblocca la cassaforte** quando è bloccata e **Blocca cassaforte** quando è sbloccata. Tramite
l’API (solo amministratori):

```shell
# stato: "init" vale "uninitialized" o "setup-completed", "status" vale "locked" o "unlocked"
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/vault-admin | jq

# inizializzare, una sola volta
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/vault-admin/init \
  -H 'Content-Type: application/json' --data-raw '{"password": "<VAULT_PASSPHRASE>"}'

# sbloccare dopo un riavvio
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/vault-admin/sesame \
  -H 'Content-Type: application/json' --data-raw '{"password": "<VAULT_PASSPHRASE>"}'

# bloccare
curl -s -u admin:$PASSWORD -X DELETE https://procy.example.com/api/v1/vault-admin/sesame
```

Fai il backup del database della cassaforte nella directory dei dati del server insieme alla passphrase.

Un server su Postgres può invece proteggere la cassaforte con un provider di chiavi, `[vault] key_provider = "kms"`
(Cloud KMS) oppure `"local"` (un file di chiave): ogni tenant riceve una propria chiave, non c’è una passphrase e la
cassaforte non è mai bloccata. L’interfaccia web nasconde allora i moduli della passphrase. Vedi
[la cassaforte su Postgres](/docs/self-hosting/postgres/#the-vault).
