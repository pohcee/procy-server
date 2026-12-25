---
title: "Email e messaggi 2FA"
weight: 90
slug: 2fa-messaging
source_hash: 109dcda1e2965d7ce45d68d211f636b5dd278461961593a062820700ac308973
---
{{< toc >}}

Configura come un server in self-hosting invia i messaggi: email tramite SMTP, notifiche push tramite Pushover, oppure un tuo script o servizio web. Su [procy.sh](https://procy.sh) se ne occupa Procy.

Il server invia messaggi per:

* l’[autenticazione a due fattori](/docs/self-hosting/user-authentication/#two-factor-auth): il codice di verifica inviato all’accesso, tramite il metodo scelto con `two_fa_token_delivery` in `[api]`;
* su [Postgres](/docs/self-hosting/postgres/): i link di registrazione e di conferma dell’email, gli [avvisi di eliminazione](/docs/self-hosting/multi-tenancy/#leaving) e gli [avvisi di fatturazione](/docs/self-hosting/payment-provider/), sempre via email.

## SMTP {#smtp}

```text
[smtp]
  server = 'smtp.example.com:587'
  sender_email = 'procy@example.com'
  reply_to = 'support@example.com'
  auth_username = 'john.doe'
  auth_password = 'secret'
  secure = false
```

`server`
: Il server SMTP e la porta, separati da due punti. Obbligatorio.

`sender_email`
: L’indirizzo mittente delle email del server. Obbligatorio.

`reply_to`
: Dove arrivano le risposte alle email, per esempio di un amministratore che non si aspettava [una modifica di un operatore](/docs/self-hosting/multi-tenancy/). Predefinito: `sender_email`, quindi impostalo se nessuno legge quella casella. I codici 2FA non lo includono.

`auth_username`, `auth_password`
: Le credenziali, se il server le richiede.

`secure`
: `true` per il TLS implicito (di solito porta 465). Con `false`, viene usato STARTTLS ogni volta che il server lo offre (di solito porta 587).

All’avvio `rportd` si connette al server SMTP per verificare le impostazioni, quindi in quel momento il server deve essere raggiungibile.

Un’email che il server SMTP sicuramente non ha accettato (non è raggiungibile, oppure risponde con un errore temporaneo 4xx) viene inviata di nuovo dopo circa 10 e 30 secondi e, dopo una risposta 4xx, ancora una volta circa 5 minuti dopo. Fino ad allora non compare nel registro delle notifiche. Un’email attesa da qualcuno, come un link di registrazione, riceve invece un solo secondo tentativo rapido. I codici 2FA vengono inviati una sola volta. Se la connessione si interrompe mentre un messaggio viene consegnato, non viene inviato di nuovo, perché potrebbe arrivare due volte.

Per inviare i codici 2FA via email, imposta `two_fa_token_delivery = 'smtp'` in `[api]`.

## Pushover {#pushover}

[Pushover](https://pushover.net) recapita notifiche push su telefoni e computer.

1. [Registra](https://pushover.net/signup) un account e [crea un’applicazione](https://pushover.net/apps/build) per ottenere un token API.
2. Aggiungi entrambi a `rportd.conf`:

    ```text
    [pushover]
      api_token = "afapzrcv5801jeaw71b4odjyn1m2e5"
      user_key = "pgcjszdyures33k4m4e12e9ggc1syo"
    ```

3. Imposta `two_fa_token_delivery = 'pushover'` in `[api]`.
4. Ricevi i messaggi con una delle [app di Pushover](https://pushover.net/clients).

## Script {#script}

Invia i codici 2FA con un tuo script, per esempio tramite Telegram o un’altra app di messaggistica. In `[api]`, imposta `two_fa_token_delivery` sul percorso completo di un eseguibile:

```text
two_fa_token_delivery = '/usr/local/bin/2fa-sender'
```

Il codice e il destinatario vengono passati in variabili d’ambiente. Per vederle, crea `/usr/local/bin/2fa-sender`, rendilo eseguibile con `chmod +x` ed effettua l’accesso:

```bash
#!/bin/bash
date > /tmp/2fa-sender.txt
printenv >> /tmp/2fa-sender.txt
```

```text
RPORT_2FA_SENDTO=email@example.com
RPORT_2FA_TOKEN_TTL=600
RPORT_2FA_TOKEN=7SM7j2
RPORT_2FA_USER_AGENT='Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:99.0) Gecko/20100101 Firefox/99.0'
RPORT_2FA_REMOTE_ADDRESS=::1
```

`RPORT_2FA_SENDTO` è l’indirizzo 2FA dell’utente (il campo `two_fa_send_to` dell’archivio degli utenti). Se il tuo script ha bisogno di un formato particolare, fai in modo che l’API lo verifichi quando gli utenti lo modificano: `two_fa_send_to_type = 'email'` accetta solo indirizzi email, e `two_fa_send_to_type = 'regex'` con `two_fa_send_to_regex` accetta ciò che corrisponde all’espressione.

Se lo script termina con un codice diverso da `0`, la richiesta di accesso riceve HTTP 500 con l’output STDERR dello script.

{{< hint type=tip >}}
Quando lo script passa il codice a un servizio web con curl, usa `curl -f`: in questo modo curl termina con un codice diverso da zero per qualsiasi errore HTTP e il server segnala l’errore.
{{< /hint >}}

### Esempio con Telegram {#telegram-example}

[Crea prima un bot](https://core.telegram.org/bots#6-botfather) e copia il suo token. Gli utenti inseriscono come indirizzo 2FA il proprio chat id di Telegram.

```bash
#!/bin/sh
BOT_TOKEN="<YOUR_BOT_TOKEN>"
URL="https://api.telegram.org/bot${BOT_TOKEN}/sendMessage"
curl -fs -X POST $URL \
  -d chat_id=$RPORT_2FA_SENDTO \
  -d text="Your Procy 2FA token: $RPORT_2FA_TOKEN (valid for $RPORT_2FA_TOKEN_TTL seconds)"
```

## URL {#url}

Invia i codici 2FA a un tuo servizio web. In `[api]`, imposta `two_fa_token_delivery` sul suo URL; deve essere impostato anche `base_url`:

```text
two_fa_token_delivery = 'https://2fa-sender.example.com/send'
```

Il server esegue una `POST` con codifica form con i campi `email` (l’indirizzo 2FA dell’utente, che deve essere un indirizzo email), `token`, `ttl` (secondi), `user_agent`, `remote_address` e `url` (il `base_url` del server). Qualsiasi risposta diversa da 2xx fa fallire l’accesso.
