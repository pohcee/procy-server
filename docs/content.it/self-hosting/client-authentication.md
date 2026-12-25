---
title: 'Autenticazione dei client'
weight: 50
slug: client-authentication
source_hash: 92ca97f96e69a5532e7bb4cec7e392172ae799c14ab265c818c6329442672eaf
---

{{< toc >}}

Scegli dove un server in self-hosting conserva le credenziali con cui accedono i client: un client auth id e una password. Su [procy.sh](https://procy.sh), e su qualsiasi server su [Postgres](/docs/self-hosting/postgres/), le credenziali si trovano nel database e le gestisci nella pagina **Credenziali di dispositivo** dell’interfaccia web o tramite l’API; puoi saltare questa pagina.

Un server standalone legge le credenziali dei client da una di tre fonti:

1. un’unica credenziale nel file di configurazione;
2. un file JSON;
3. una tabella di database.

Usane una sola; non puoi combinarle. Con un file o una tabella puoi gestire le credenziali tramite l’API e l’interfaccia.

## Un’unica credenziale {#a-single-credential}

{{< hint type=caution >}}
Non adatta alla produzione. Se tutti i client condividono una credenziale, non puoi escluderne uno solo e, se la password trapela, devi riconfigurare ogni client.
{{< /hint >}}

Nella sezione `[server]` di `rportd.conf`:

```text
auth = "rport:a-strong-password12345"
```

`rportd` si rifiuta di avviarsi con la credenziale di esempio `clientAuth1:1234` di `rportd.example.conf`. Riavvia `rportd` per applicare la modifica.

Un client fornisce la credenziale in uno di tre modi; vince il primo trovato:

1. la riga di comando: `--auth rport:a-strong-password12345`;
2. il suo file di configurazione, nella sezione `[client]`: `auth = "rport:a-strong-password12345"`;
3. la variabile d’ambiente `RPORT_AUTH`.

## Un file {#a-file}

Per avere una credenziale per ogni client, crea un file JSON, per esempio `/var/lib/rport/client-auth.json`:

```json
{
    "client1": "yienei5Ch-quoo3Eiv",
    "client2": "ieRi1Noo2-Thaech4u",
    "client3": "Oow8ooqu-ahGh2iet"
}
```

e indicalo nella sezione `[server]`:

```text
auth_file = "/var/lib/rport/client-auth.json"
```

`rportd` legge il file solo all’avvio; le modifiche fatte mentre è in esecuzione non hanno effetto fino al riavvio. Per gestire le credenziali tramite l’API e l’interfaccia, rendi il file scrivibile dall’utente `rport` (`chown rport /var/lib/rport/client-auth.json`).

## Usare una tabella di database {#using-a-database-table}

Configura prima la connessione al database nella sezione `[database]` di `rportd.conf`. Sono supportati MySQL/MariaDB e SQLite; la [configurazione di esempio](https://github.com/pohcee/procy-server/blob/main/rportd.example.conf) spiega le impostazioni. Crea tu la tabella:

{{< tabs "create-table" >}}
{{< tab "MySQL/MariaDB" >}}

```sql
CREATE TABLE `clients_auth` (
  `id` varchar(100) PRIMARY KEY,
  `password` varchar(100) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
```

{{< /tab >}}
{{< tab "SQLite" >}}

```sql
CREATE TABLE `clients_auth` (
  `id` varchar(100) PRIMARY KEY,
  `password` varchar(100) NOT NULL
);
```

{{< /tab >}}
{{< /tabs >}}

Poi indica il nome della tabella nella sezione `[server]` e riavvia `rportd`:

```text
auth_table = "clients_auth"
```

## Su Postgres {#on-postgres}

Su un server con `[storage] backend = "postgres"` le impostazioni `auth`, `auth_file` e `auth_table` vengono rifiutate: le credenziali sono memorizzate in Postgres, come hash argon2id. Quando ne crei una, la password viene mostrata una sola volta (se la lasci vuota, il server ne genera una); in seguito nessuno può leggerla, nemmeno un amministratore. I client auth id sono univoci tra tutte le organizzazioni del server, perché l’id indica al server a quale organizzazione appartiene un client. [Il passaggio a Postgres](/docs/self-hosting/postgres/#move-a-standalone-server-to-postgres) mantiene gli id e le password esistenti, quindi i client continuano a funzionare senza modifiche.

## Gestire le credenziali tramite l’API {#manage-credentials-through-the-api}

L’endpoint `/clients-auth` dell’[API](/docs/api/) elenca, aggiunge ed elimina le credenziali e imposta nuove password (solo amministratori). Non è disponibile con un’unica credenziale.

Elenca le credenziali (i server standalone mostrano le password, i server Postgres no):

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/clients-auth | jq
```

Aggiungine una:

```shell
curl -X POST https://procy.example.com/api/v1/clients-auth \
  -u admin:$PASSWORD \
  -H 'Content-Type: application/json' \
  --data-raw '{"id": "client4", "password": "<CLIENT_PASSWORD>"}'
```

Id e password devono avere almeno 3 caratteri. L’API supporta filtri e paginazione.

Assegna una nuova password a una credenziale esistente (con un corpo vuoto, o `{}`, il server ne genera una; oppure invia `{"password": "<NEW_PASSWORD>"}`). La risposta contiene la nuova password, una sola volta:

```shell
curl -X POST https://procy.example.com/api/v1/clients-auth/client4/password \
  -u admin:$PASSWORD
```

```json
{"data": {"id": "client4", "password": "<NEW_PASSWORD>"}}
```

La nuova password sostituisce quella vecchia: è così che si ottiene di nuovo una password da mostrare su Postgres, dove quella vecchia non può essere letta. Un dispositivo connesso con la vecchia password resta connesso, ma il server rifiuta la vecchia password al successivo accesso del dispositivo (una riconnessione o un riavvio), quindi aggiorna l’impostazione `auth` del dispositivo o reinstalla il client con la nuova password. Un id sconosciuto riceve HTTP 404. La modifica viene annotata nel registro di audit, senza la password.

Se uno strumento di terze parti scrive direttamente nel file o nella tabella, disattiva l’accesso in scrittura dell’API in `[server]`; le scritture riceveranno HTTP 403:

```text
auth_write = false
```
