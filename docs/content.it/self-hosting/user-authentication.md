---
title: "Autenticazione degli utenti"
weight: 25
slug: user-authentication
source_hash: b621a46097ccca8dd36c3ff08282d7305534dcab42b0059f709c8508fb1d3cf2
---
{{< toc >}}

**Solo self-hosting.** Questa pagina spiega dove un `rportd` in self-hosting conserva i propri utenti e le password, l’accesso a due fattori e come affidare l’autenticazione a un reverse proxy. Su Procy in hosting le persone accedono con Google o Microsoft e i membri si gestiscono in [organizzazioni](/docs/hosted/organizations/). Per i token API e le chiamate all’API, vedi [token API e autenticazione](/docs/api-and-cli/api-authentication/).

{{< hint type=tip >}}
Dove puoi, lascia che le persone accedano tramite il tuo provider di identità con [OIDC](/docs/self-hosting/oidc/), invece di conservare le password sul server. In tal caso gli script usano i [token API](/docs/api-and-cli/api-authentication/).
{{< /hint >}}

## Memorizzare le credenziali, gestire gli utenti {#storing-credentials-managing-users}

`rportd` legge i propri utenti da uno di tre posti:

1. un unico utente con una password in chiaro in `rportd.conf`,
2. un file degli utenti con password sottoposte a hash bcrypt,
3. tabelle di database con password sottoposte a hash bcrypt.

Usane esattamente uno; `rportd` si rifiuta di avviarsi con più di uno. Per gestire gli utenti nell’interfaccia web o tramite l’API, memorizzali in un database. Un server su [Postgres](/docs/self-hosting/postgres/) conserva gli utenti in Postgres e non ha bisogno di nessuna delle opzioni seguenti.

{{< hint type=important title="I permessi richiedono un database" >}}
Solo un database con una tabella `group_details` (`auth_group_details_table`) può memorizzare i [permessi dei gruppi di utenti](/docs/hosted/permissions-model/). Con un unico utente o un file degli utenti, i permessi non possono essere valutati, quindi solo i membri di `Administrators` possono eseguire comandi e script, creare tunnel o usare la cassaforte, lo scheduler e i caricamenti; tutti gli altri utenti ricevono "403 Forbidden". `rportd` registra un avviso al riguardo all’avvio.
{{< /hint >}}

### Un unico utente nella configurazione {#hardcoded-single-user}

Nella sezione `[api]` di `rportd.conf`:

```toml
[api]
  auth = "admin:<your-password>"
```

`rportd` si rifiuta di avviarsi con le credenziali di esempio di `rportd.example.conf`. L’accesso a due fattori non è disponibile con un unico utente.

### File degli utenti {#user-file}

Per più utenti, crea un file JSON con password sottoposte a hash bcrypt:

{{< tabs "user-file" >}}
{{< tab "2FA disattivata" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"]
  },
  {
    "username": "bunny",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Bunnies"]
  }
]
```

{{< /tab >}}
{{< tab "2FA via email o Pushover" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"],
    "two_fa_send_to": "admin@example.com"
  }
]
```

{{< /tab >}}
{{< tab "App di autenticazione (TOTP)" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"],
    "totp_secret": ""
  }
]
```

`totp_secret` viene compilato quando l’utente crea un segreto con `/me/totp-secret`.

{{< /tab >}}
{{< /tabs >}}

Indica il file a `rportd`, per esempio `/var/lib/rport/api-auth.json`, e assicurati che non sia impostata nessun’altra opzione di autenticazione:

```toml
[api]
  auth_file = "/var/lib/rport/api-auth.json"
```

Il file viene letto all’avvio e al ricaricamento (`kill -SIGUSR1 <pid>`); le modifiche fatte mentre `rportd` è in esecuzione non hanno effetto fino ad allora. Crea gli hash bcrypt con `htpasswd` delle utility di Apache e copia la parte dopo i due punti:

```shell
htpasswd -nbB admin 'Super-Secret$Passw0rD'
admin:$2y$05$Wgzg0fwtiCNYfP69k2uYKuYbmmFtd5RPK7W7mkgemuGkfXB2kgcdW
```

### Database {#database}

Per conservare gli utenti in un database (per esempio per condividerli con altri software), configura la connessione globale al database nella sezione `[database]` di `rportd.conf` (MySQL/MariaDB o SQLite; vedi `rportd.example.conf`), poi indica i nomi delle tabelle in `[api]`:

```toml
[api]
  #auth = ... e auth_file = ... non devono essere impostati
  auth_user_table = "users"
  auth_group_table = "groups"
  auth_group_details_table = "group_details"
```

Crea le tabelle. Le password sono sottoposte a hash bcrypt; `two_fa_send_to` e `totp_secret` servono per l’accesso a due fattori.

{{< tabs "db-tables" >}}
{{< tab "MySQL/MariaDB" >}}

```toml
[database]
  db_type = "mysql"
  db_host = "localhost:3306"
  #db_host = "socket:/var/run/mysqld/mysqld.sock"
  db_user = "rport"
  db_password = "<password>"
  db_name = "rport"
```

```sql
CREATE TABLE `users` (
  `username` varchar(150) NOT NULL,
  `password` varchar(255) NOT NULL,
  `password_expired` bool NOT NULL default false,
  `two_fa_send_to` varchar(150),
  `token` varchar(128) default NULL,
  `totp_secret` longtext,
  UNIQUE KEY `username` (`username`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
CREATE TABLE `groups` (
  `username` varchar(150) NOT NULL,
  `group` varchar(150) NOT NULL,
  UNIQUE KEY `username_group` (`username`,`group`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
CREATE TABLE `group_details` (
  `name` varchar(150) NOT NULL,
  `permissions` longtext DEFAULT '{}',
  UNIQUE KEY `name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
```

{{< /tab >}}
{{< tab "SQLite" >}}

```toml
[database]
  db_type = "sqlite"
  db_name = "/var/lib/rport/database.sqlite3"
```

Crea il file, di proprietà dell’utente `rport`, e le tabelle:

```shell
sudo -u rport sqlite3 /var/lib/rport/database.sqlite3
```

```sql
CREATE TABLE "users" (
  "username" TEXT(150) NOT NULL,
  "password" TEXT(255) NOT NULL,
  "password_expired" BOOLEAN NOT NULL CHECK (password_expired IN (0, 1)) DEFAULT 0,
  "token" TEXT(36) DEFAULT NULL,
  "two_fa_send_to" TEXT(150),
  "totp_secret" TEXT
);
CREATE UNIQUE INDEX "main"."username" ON "users" ("username" ASC);
CREATE TABLE "groups" (
  "username" TEXT(150) NOT NULL,
  "group" TEXT(150) NOT NULL
);
CREATE UNIQUE INDEX "main"."username_group" ON "groups" ("username" ASC, "group" ASC);
CREATE TABLE "group_details" (
  "name" TEXT(150) NOT NULL,
  "permissions" TEXT DEFAULT "{}"
);
CREATE UNIQUE INDEX "main"."group_details_name" ON "group_details" ("name" ASC);
```

{{< /tab >}}
{{< /tabs >}}

Riavvia `rportd`, poi aggiungi il primo amministratore. Calcola l’hash di una password robusta con `htpasswd -nbB admin '<password>'` e inseriscilo:

```sql
INSERT INTO users (username, password) VALUES ('admin', '<bcrypt hash>');
INSERT INTO groups VALUES ('admin', 'Administrators');
```

Con l’accesso a due fattori via email o Pushover, imposta anche `two_fa_send_to` per l’utente.

### Gestire gli utenti {#manage-users}

Con gli utenti in un database, gli amministratori li gestiscono nell’interfaccia web (**Impostazioni → Utenti** e **Gruppi di utenti**) o tramite l’API:

```shell
# elencare
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/users | jq
# aggiungere
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/users \
  -H 'Content-Type: application/json' \
  --data-raw '{"username": "willy", "password": "<NEW_PASSWORD>", "groups": ["Administrators"]}'
# cambiare una password
curl -s -u admin:$PASSWORD -X PUT https://procy.example.com/api/v1/users/willy \
  -H 'Content-Type: application/json' \
  --data-raw '{"password": "<NEW_PASSWORD>"}'
```

Le nuove password devono avere almeno 14 caratteri (`password_min_length`) e superare un controllo contro parole e schemi comuni (`password_zxcvbn_minscore`).

### Gestire gli utenti dalla riga di comando {#manage-users-from-the-command-line}

`rportd user` aggiunge, modifica ed elimina gli utenti direttamente nel file degli utenti o nel database configurato, a seconda di quale usi. Eseguilo con l’utente con cui viene eseguito `rportd` (di solito `rport`), non come root, così i permessi dei file restano corretti:

```shell
sudo -u rport rportd user change -u <USERNAME> -p -c /etc/rport/rportd.conf
```

`rportd user help` elenca i comandi (`add`, `change`, `delete`) e le relative opzioni.

## Autenticazione a due fattori {#two-factor-auth}

L’accesso a due fattori conferma ogni accesso con un codice, **inviato** all’utente (email, Pushover, un tuo script o URL) oppure generato da un’**app di autenticazione** (TOTP). Usa l’uno o l’altro, non entrambi. L’accesso a due fattori richiede un file degli utenti o un database (non un unico utente in `rportd.conf`). Una volta attivo, l’autenticazione di base con password smette di funzionare su tutti gli endpoint tranne `/login`; gli script usano i [token API](/docs/api-and-cli/api-authentication/).

### Codici inviati all’utente {#codes-sent-to-the-user}

1. Scegli il metodo di consegna in `[api]`:

   ```toml
   [api]
     two_fa_token_delivery = 'smtp'   # oppure 'pushover', un URL o il percorso di uno script
     two_fa_token_ttl_seconds = 600
   ```

2. Configura il metodo di consegna: [SMTP](/docs/self-hosting/2fa-messaging/#smtp), [Pushover](/docs/self-hosting/2fa-messaging/#pushover), oppure uno script o un URL come descritto in [messaggi 2FA](/docs/self-hosting/2fa-messaging/).
3. Assegna a ogni utente un `two_fa_send_to` (un indirizzo email o una user key di Pushover). Con uno script o un URL, `two_fa_send_to_type` stabilisce come vengono verificate le sue modifiche: `'email'`, oppure `'regex'` con `two_fa_send_to_regex`.
4. Riavvia `rportd`.

L’accesso richiede quindi due passaggi. `/login` invia il codice e restituisce un token di accesso valido solo per `/verify-2fa`:

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/login | jq
```

```json
{
  "data": {
    "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
    "two_fa": {"send_to": "admin@example.com", "delivery_method": "email"}
  }
}
```

Invia il codice con quel token per ottenere un token di sessione completo:

```shell
curl -s https://procy.example.com/api/v1/verify-2fa -X POST \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $LOGIN_TOKEN" \
  --data-raw '{"username": "admin", "token": "05Nfqm"}' | jq
```

Un codice funziona una sola volta e solo con il token di accesso per cui è stato inviato.

### App di autenticazione (TOTP) {#authenticator-app-totp}

1. Imposta `totp_enabled = true` in `[api]` (e lascia non impostato `two_fa_token_delivery`). Gli utenti hanno bisogno di un campo `totp_secret` nel file degli utenti o nel database.
2. Riavvia `rportd`.

Al primo accesso, `/login` risponde con `"delivery_method": "totp_authenticator_app"` e `"totp_key_status": "pending"`. Nell’interfaccia web, gli utenti configurano l’app in **Impostazioni → Profilo**, che mostra un codice QR da scansionare. Tramite l’API, crea il segreto con il token di accesso:

```shell
curl -s -X POST -H "Authorization: Bearer $LOGIN_TOKEN" https://procy.example.com/api/v1/me/totp-secret
```

La risposta contiene il `secret` e un codice `qr` (un PNG in base64). Aggiungilo all’app di autenticazione, poi invia il codice attuale dell’app a `/verify-2fa` come sopra. Un segreto può essere creato una sola volta; conservalo al sicuro.

Impostazioni in `[api]`:

* `totp_login_session_ttl` (predefinito `600s`): per quanto tempo dopo `/login` viene accettato un codice.
* `totp_account_name`: il nome dell’account mostrato nell’app di autenticazione; assegnane uno diverso a ogni server.

Se un utente perde il segreto:

* un altro amministratore può eliminarlo: `DELETE /api/v1/users/{username}/totp-secret`,
* l’utente può eliminare il proprio con un token di sessione completo: `DELETE /api/v1/me/totp-secret`,
* oppure svuota `totp_secret` per l’utente nel file degli utenti o nel database.

L’utente crea quindi un nuovo segreto al successivo accesso.

## Autenticazione delegata {#delegated-authentication}

Puoi lasciare che sia un reverse proxy ad autenticare gli utenti, per esempio con Keycloak, un modulo di autenticazione di Apache o un portale di autenticazione di Caddy. Se il proxy invia un’intestazione configurata, `rportd` considera la richiesta autenticata e ricava il nome utente da un’intestazione. Accetta queste intestazioni solo dai proxy elencati in `trusted_proxies` e si rifiuta di avviarsi con `auth_header` ma senza `trusted_proxies`; altrimenti chiunque possa raggiungere direttamente `rportd` potrebbe accedere come chiunque altro. L’autenticazione delegata non è supportata su Postgres; lì usa [OIDC](/docs/self-hosting/oidc/).

```toml
[api]
  ## La richiesta conta come autenticata se questa intestazione è presente.
  auth_header = "Authentication-IsAuthenticated"
  ## L’intestazione che contiene il nome utente (può essere la stessa intestazione).
  user_header = "Authentication-User"
  ## L’autenticazione tramite intestazione viene accettata solo da questi proxy. Obbligatorio.
  trusted_proxies = ["127.0.0.1/32"]
  ## Crea gli utenti che non esistono ancora, in questo gruppo.
  create_missing_users = true
  default_user_group = "Users"
```

I client continuano a chiamare `/api/v1/login` per ottenere un token di sessione e lo inviano con ogni richiesta. Per accedere direttamente all’interfaccia web, manda gli utenti su `https://<SERVER>/auth/?auto-login=1&remember-me=24h`.

Il proxy deve richiedere la propria autenticazione solo su `/api/v1/login`. Se richiede l’autenticazione di base su ogni percorso, l’interfaccia web smette di funzionare, perché le sue richieste in background portano invece un bearer token.

Esempio con Caddy, che verifica una password su `/api/v1/login` e passa un nome utente fisso:

```text
https://procy.example.com {
  reverse_proxy * 127.0.0.1:3000 {
    header_up Authentication-IsAuthenticated 1
    header_up Authentication-User jopapa
  }
  basicauth /api/v1/login {
    jomama <hash from caddy hash-password>
  }
}
```

Qui accedi come `jomama` con la password del proxy e Procy ti tratta come `jopapa`. In pratica il proxy imposterebbe l’utente in base alla sessione del tuo provider di identità.
