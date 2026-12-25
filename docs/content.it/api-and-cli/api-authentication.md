---
title: "Token API e autenticazione dell’API"
weight: 10
slug: api-authentication
source_hash: ffdff20db7812a546278c2d3f8ec3d505822c9557a163eaae58dd81c5587b085
---
{{< toc >}}

Script e integrazioni chiamano l’API di Procy con un **token API** personale. Questa pagina mostra come crearne uno,
come chiamare l’API con esso e quali sono gli altri modi di autenticarsi. Vale per Procy in hosting e per i server
self-hosted. Per sapere dove un server self-hosted conserva i suoi utenti, come funzionano l’accesso a due fattori e
l’autenticazione delegata, vedi [autenticazione degli utenti](/docs/self-hosting/user-authentication/).

## Creare un token API {#create-an-api-token}

1. Nell’interfaccia web apri **Impostazioni → Token API** e fai clic su **Aggiungi token API**.
2. Inserisci un **Nome**, per esempio "script di backup".
3. Scegli un **Ambito**:

   | Ambito | Consente |
   | --- | --- |
   | **Lettura** | Solo richieste `GET`, niente WebSocket. |
   | **Lettura + scrittura** | Tutto ciò che puoi fare tu stesso. |
   | **Accessi client (admin)** | Solo gli endpoint delle credenziali dei client (`/clients-auth`). Solo per amministratori. |

4. Facoltativamente imposta una **Scadenza**. Senza, il token resta valido finché non lo elimini.
5. Copia il token da **Token creato**. Viene mostrato una sola volta.

Il token ha questo aspetto: `Ab3dE6gH_8f14e45f-ceea-467f-a0a6-1e6f2c7b3d9a`. La parte prima del trattino basso è il
suo **prefisso**, che l’elenco dei token mostra per permetterti di distinguerli. **Modifica** cambia il nome e la
scadenza di un token; **Elimina** lo revoca subito.

Un token agisce come te, con le tue autorizzazioni, nell’organizzazione in cui l’hai creato. Se appartieni a più
organizzazioni, crea un token in ciascuna di quelle per cui vuoi scrivere script. Se vieni rimosso da
un’organizzazione, i tuoi token in quell’organizzazione vengono revocati.

I token API continuano a funzionare quando accedi con Google, Microsoft o un altro provider di identità, quando la tua
organizzazione richiede quel tipo di accesso e quando usi l’accesso a due fattori: non sono password.

## Chiamare l’API {#call-the-api}

Invia il tuo nome utente e il token con l’autenticazione HTTP basic. Su Procy in hosting il tuo nome utente è
l’indirizzo email con cui accedi e l’API si trova su `https://procy.sh/api/v1`:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:Ab3dE6gH_8f14e45f-ceea-467f-a0a6-1e6f2c7b3d9a'

curl -s -u "$CREDS" "$PROCY/me" | jq
curl -s -u "$CREDS" "$PROCY/clients" | jq '.data[] | {id, name, connection_state}'
```

Su un server self-hosted, usa il suo indirizzo, per esempio `https://procy.example.com/api/v1`.

L’API risponde in JSON; [jq](https://jqlang.github.io/jq/) lo rende leggibile. I risultati sono in `data`; gli errori
arrivano come elenco in `errors`, ciascuno con un `code`, un `title` e un `detail`. Un token errato o scaduto
restituisce `401`. Una richiesta non consentita dall’ambito del token viene rifiutata con "the scope of the provided
token is not authorized for this operation". Dopo diversi tentativi non riusciti il server risponde `429` per un certo
tempo, quindi uno script dovrebbe fermarsi al primo `401` invece di riprovare.

Vedi il [riferimento dell’API](/docs/api-and-cli/api-reference/) per gli endpoint e
[procy-cli](/docs/api-and-cli/cli/) per i comandi già pronti basati su di essi.

{{< hint type=important >}}
Tratta un token come una password: non tenerlo negli script sotto controllo di versione (leggilo da una variabile
d’ambiente o da un archivio di segreti), assegnagli l’ambito più ristretto che funzioni e imposta una scadenza per i
token che consegni ad altri sistemi.
{{< /hint >}}

## Gestire i token tramite l’API {#manage-tokens-through-the-api}

| Metodo e percorso | Cosa fa |
| --- | --- |
| `GET /me/tokens` | Elenca i tuoi token (prefisso, nome, ambito, creazione, scadenza; mai il segreto). |
| `POST /me/tokens` | Crea un token: `{"name": "...", "scope": "read", "expires_at": "2027-01-01T00:00:00Z"}`. La risposta contiene il token, una sola volta. |
| `PUT /me/tokens/{prefix}` | Modifica `name` e `expires_at`. |
| `DELETE /me/tokens/{prefix}` | Revoca il token. |

## Account di servizio {#service-accounts}

Uno script o un job di CI non dovrebbe usare il token di una persona: smette di funzionare quando quella persona se ne
va e, in un’organizzazione che richiede il single sign-on, il job non ha un account Google o Microsoft con cui
accedere. Usa invece un **account di servizio** (sui server con `[storage] backend = "postgres"`, come Procy in
hosting):

* È un membro il cui metodo di accesso è **service**. Non accede mai: niente password, niente single sign-on, niente
  sessioni. Il suo nome di accesso può essere qualsiasi nome, per esempio `ci-rollout`; non deve essere un indirizzo
  email.
* I suoi gruppi decidono cosa può fare, come per chiunque altro. Assegnagli l’insieme più ristretto che funzioni.
* Un amministratore crea e revoca i suoi token API; il job ne invia uno con l’autenticazione basic come
  `<login>:<token>`. Le modifiche ai token compaiono nel registro di audit dell’organizzazione.

Nella pagina **Utenti** scegli **Aggiungi account di servizio**, poi **Token API** sulla sua riga. Tramite l’API:

```shell
# crea l’account di servizio (con la sessione o il token di un amministratore)
curl -s -u "$ADMIN:$ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"username": "ci-rollout", "sign_in": "service", "groups": ["ci-rollout"]}' \
  https://procy.example.com/api/v1/users
# assegnagli un token (la risposta lo contiene, una sola volta)
curl -s -u "$ADMIN:$ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"name": "ci 2026-12", "scope": "read+write", "expires_at": "2027-12-01T00:00:00Z"}' \
  https://procy.example.com/api/v1/users/ci-rollout/tokens | jq -r .data.token
```

| Metodo e percorso (amministratori) | Cosa fa |
| --- | --- |
| `GET /users/{login}/tokens` | Elenca i token dell’account di servizio. |
| `POST /users/{login}/tokens` | Ne crea uno (come `POST /me/tokens`). |
| `PUT /users/{login}/tokens/{prefix}` | Ne modifica `name` e `expires_at`. |
| `DELETE /users/{login}/tokens/{prefix}` | Lo revoca. |

Queste route rispondono `409` per chiunque non sia un account di servizio: le persone gestiscono i propri token da sé.

Un membro esistente diventa un account di servizio con `PUT /users/{login}` `{"sign_in": "service"}` (oppure con
**Modifica** nella pagina Utenti): le sue sessioni terminano subito, la sua password smette di funzionare e i token che
ha già continuano a funzionare. Un nome di accesso che appartiene anche ad altre organizzazioni non può diventarlo e
nessuno può trasformare sé stesso in un account di servizio.

**Rotazione di un token:** crea il nuovo token, fai passare il job al nuovo token, poi revoca quello vecchio. Una
richiesta con un token revocato conta come accesso non riuscito e, dopo diversi tentativi, il server risponde `429`
per l’intero nome di accesso per un certo tempo, cosa che bloccherebbe anche il nuovo token.

## Token di sessione {#session-tokens}

L’interfaccia web usa token di sessione di breve durata (JWT). Puoi ottenerne uno anche per uno script, accedendo a
`/login` con la tua **password** e inviando il token come bearer token:

```shell
TOKEN=$(curl -s -u admin:$PASSWORD "https://procy.example.com/api/v1/login?token-lifetime=3600" | jq -r .data.token)
curl -s -H "Authorization: Bearer $TOKEN" https://procy.example.com/api/v1/clients | jq
```

`token-lifetime` è espresso in secondi: 10 minuti per impostazione predefinita, al massimo 90 giorni. `DELETE /logout`
termina la sessione.

Questo richiede una password, quindi serve soprattutto per i server self-hosted. Su Procy in hosting accedi con Google
o Microsoft e non hai una password; usa un token API.

Con l’accesso a due fattori attivo, `/login` restituisce un token valido solo per `/verify-2fa`. Invia lì il codice con
quel token per ottenere un token di sessione completo; vedi
[autenticazione a due fattori](/docs/self-hosting/user-authentication/#two-factor-auth).

### Token di sessione per una CLI, senza password {#session-tokens-for-a-cli-without-a-password}

Uno strumento a riga di comando può ottenere un token di sessione nello stesso modo in cui accede un televisore
(un’autorizzazione del dispositivo, come in RFC 8628), con Google, Microsoft o una password, e con l’accesso a due
fattori completato nel browser:

1. `POST /cli-login` (senza autenticazione, facoltativamente `{"client_name": "laptop"}`) restituisce un
   `device_code`, un breve `user_code` come `ABCD-EFGH`, un `verification_uri` (la pagina `/cli-login`
   dell’interfaccia web), `expires_in` (600 secondi) e `interval` (5 secondi).
2. Apri la pagina, con l’accesso effettuato nell’organizzazione che lo strumento deve usare, controlli il codice e lo
   approvi. La pagina avvisa quando l’accesso è stato avviato da una rete diversa dalla tua (`same_ip`): approva solo
   i codici che ti mostra il tuo strumento.
3. Lo strumento interroga `POST /cli-login/token` con `{"device_code": "..."}` ogni `interval` secondi. Finché non
   approvi, riceve un errore 400 con il codice `authorization_pending` (oppure `slow_down`, `expired_token`,
   `access_denied`); poi, una sola volta, `{"token", "username", "organization", "expires_at"}`. Aggiungi
   `"token_lifetime"` in secondi per scegliere la durata della sessione: 30 giorni per impostazione predefinita, al
   massimo 90 giorni.

La sessione appartiene al nome di accesso che l’ha approvata, nell’organizzazione della sessione che l’ha approvata, ed
è autenticata nello stesso modo (lo stesso provider, o una password), quindi si applica la politica di accesso
dell’organizzazione. Può cambiare organizzazione con `POST /me/organization`, compare insieme alle tue altre sessioni e
`DELETE /logout` la termina. L’indirizzo della pagina viene da `[oidc] ui_url`, altrimenti da `[signup] public_url`,
altrimenti da `[api] base_url`, altrimenti dall’indirizzo chiamato dallo strumento.

## Autenticazione basic con una password {#basic-authentication-with-a-password}

Un server self-hosted accetta anche nome utente e password a ogni richiesta, nello stesso modo di un token:

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/clients | jq
```

Questo smette di funzionare quando l’accesso a due fattori è attivo, quando la tua organizzazione richiede l’accesso
tramite un provider di identità e per i nomi di accesso che appartengono a più di un’organizzazione. In questi casi
usa un token API (e preferibilmente sempre), così lo script non contiene la tua password.

**Self-hosted:** i token di sessione sono firmati con `[api] jwt_secret`. Se non lo imposti, al primo avvio viene creato
un segreto casuale e salvato come `rportd-jwt-secret.txt` nella directory dei dati. I server che devono accettare i
token l’uno dell’altro hanno bisogno dello stesso segreto (almeno 16 caratteri, per esempio `openssl rand -hex 32`).
