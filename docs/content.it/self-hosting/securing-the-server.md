---
title: "Proteggere il server"
weight: 40
slug: securing-the-server
source_hash: 1ca2d0845c4b3c2eac486d5c598b399fa23531201739c77fdcde10b163335f14
---
{{< toc >}}

Rendi più sicuro un server Procy in self-hosting: cosa protegge per impostazione predefinita e cosa aggiungere. Su [procy.sh](https://procy.sh) se ne occupa Procy.

Un server di solito espone a internet due porte TCP:

* il **listener per i client** (`[server] address`, porta 8080 per impostazione predefinita), a cui si connettono i client;
* l’**API** (`[api] address`), che serve anche l’interfaccia web.

Entrambi richiedono l’autenticazione, quindi password robuste ti mettono al sicuro. I tentativi di accesso costano comunque un po’ di lavoro al server, che per questo rallenta e blocca chi tenta di indovinare le password; puoi anche bloccarli a livello di rete con [fail2ban](https://www.fail2ban.org/).

## Segreti {#secrets}

`rportd` si rifiuta di avviarsi con i segnaposto e i valori di esempio di `rportd.example.conf` e di questa documentazione (`<YOUR_SEED>`, `<YOUR_SECRET>`, il segreto JWT di esempio documentato, `admin:foobaz`, `clientAuth1:1234`), e con un `jwt_secret` più corto di 16 caratteri.

Se `jwt_secret` è vuoto, `rportd` ne genera uno al primo avvio e lo salva come `rportd-jwt-secret.txt` (modalità 0600) nella directory dei dati. Mantieni privato quel file e includilo nei backup insieme al resto della directory dei dati. Imposta tu `jwt_secret` solo quando più server devono accettare gli stessi token (per esempio con `openssl rand -hex 32`); su [Postgres](/docs/self-hosting/postgres/) è obbligatorio.

## Il listener per i client {#the-client-listener}

### Protezione predefinita {#default-protection}

Queste impostazioni predefinite in `[server]` proteggono dai tentativi di indovinare le password:

```text
  ## I client attendono questo numero di secondi tra un accesso fallito e l’altro, per client auth id.
  #client_login_wait = 2.0
  ## Dopo questo numero di accessi falliti consecutivi, l’IP di origine viene bloccato per ban_time secondi (HTTP 423).
  #max_failed_login = 5
  #ban_time = 3600
```

I contatori si azzerano solo con un accesso riuscito o con un riavvio. I blocchi valgono per indirizzo IP: se più client condividono una connessione internet e uno di essi ha una password sbagliata, anche gli altri vengono bloccati quando si riconnettono. Se tutti i client arrivano tramite un load balancer, ne condividono l’indirizzo; in quel caso imposta `max_failed_login = 0` per disattivare il blocco per IP (l’attesa per id resta valida).

{{< hint type=note >}}
Gli accessi rifiutati non sono errori, quindi non vengono registrati al livello di log `error`. Imposta `log_level = "info"` in `[logging]` per vederli; serve anche a fail2ban.
{{< /hint >}}

### Bloccare con fail2ban {#ban-with-fail2ban}

Sulla porta dei client conviene bloccare due tipi di visitatori:

* **Chi tenta di indovinare le password.** Il log mostra `Failed login attempt for client auth id "abc", forcing to wait for 2s (<ip>)` e, una volta bloccato, `Maximum of 5 login attempts reached. Visitor (<ip>) banned.`
* **Gli scanner.** Internet è piena di scanner che cercano applicazioni web vulnerabili. Ricevono HTTP 404 sulla porta dei client, cosa che a un client Procy non succede mai, quindi qualsiasi IP che provoca un 404 può essere bloccato. Trovali con `egrep " 404 [0-9]+\w+ \(.*\)" /var/log/rport/rportd.log`.

Crea il filtro `/etc/fail2ban/filter.d/rportd-client-connect.conf`:

```text
# Filtro Fail2Ban per il listener dei client di rportd
[Definition]
failregex = 404 [0-9]+\w+ \(<HOST>\)
            Failed login attempt for client auth id .* \(<HOST>\)$
            Visitor \(<HOST>\) banned
```

Provalo:

```shell
fail2ban-regex /var/log/rport/rportd.log /etc/fail2ban/filter.d/rportd-client-connect.conf
```

L’output conta le righe corrispondenti, cioè le richieste che verrebbero bloccate. Poi crea la jail `/etc/fail2ban/jail.d/rportd-client-connect.conf`. Imposta `port` sulla porta del tuo listener per i client (`grep "address =" /etc/rport/rportd.conf`):

```text
[rportd-client-connect]
enabled  = true
port     = 8080
filter   = rportd-client-connect
logpath  = /var/log/rport/rportd.log
# blocca un IP per un’ora dopo due corrispondenze entro 20 secondi
maxretry = 2
findtime = 20
bantime  = 3600
```

Riavvia fail2ban con `systemctl restart fail2ban` e verifica la jail con `fail2ban-client status rportd-client-connect`.

{{< hint type=caution >}}
fail2ban include molte regole predefinite e la jail SSH è attiva per impostazione predefinita. Per eseguire solo la jail `rportd-client-connect`, tieni solo il suo file in `/etc/fail2ban/jail.d/` (su Debian, elimina o commenta `defaults-debian.conf`). `fail2ban-client status` mostra quali jail sono attive.
{{< /hint >}}

## L’API {#the-api}

### Usare HTTPS {#use-https}

Non esporre mai l’API e l’interfaccia web tramite semplice HTTP. Usa il [supporto HTTPS integrato o ACME](/docs/self-hosting/securing-rportd-with-https/), oppure un reverse proxy TLS.

### Tentativi di indovinare le password {#password-guessing}

L’API ha una propria protezione in `[api]`:

```text
  ## Gli utenti attendono questo numero di secondi tra un accesso fallito e l’altro, per nome utente.
  #user_login_wait = 2.0
  ## Dopo questo numero di accessi falliti, l’IP di origine viene bloccato per ban_time secondi.
  #max_failed_login = 5
  #ban_time = 3600
```

I blocchi valgono per indirizzo IP. Dietro un reverse proxy, elenca il proxy in `trusted_proxies`; altrimenti tutti gli utenti condividono l’indirizzo del proxy e gli accessi falliti di un utente bloccano tutti. Vedi [dietro un reverse proxy](/docs/self-hosting/securing-rportd-with-https/#behind-a-reverse-proxy).

Per un ulteriore livello di protezione, attiva l’[autenticazione a due fattori](/docs/self-hosting/user-authentication/#two-factor-auth), oppure consenti agli utenti di [accedere con Google o Microsoft](/docs/self-hosting/oidc/), che applicano un proprio secondo fattore (la verifica in due passaggi di Google, l’autenticazione a più fattori di Microsoft).

### Utenti e permessi {#users-and-permissions}

* Gli utenti che non sono amministratori possono usare solo ciò che i loro gruppi di utenti consentono. Se l’archivio degli utenti non può contenere i permessi dei gruppi (un `auth_file` JSON o un singolo utente), solo gli amministratori possono eseguire comandi e script, creare tunnel o usare la cassaforte, lo scheduler e i caricamenti. Vedi il [modello dei permessi](/docs/hosted/permissions-model/).
* Con l’[autenticazione delegata](/docs/self-hosting/user-authentication/#delegated-authentication), `auth_header` viene accettato solo da `trusted_proxies` e gli utenti vengono creati al volo solo con `create_missing_users = true`.
* Le nuove password devono avere almeno `password_min_length` caratteri (14 per impostazione predefinita) e superare il controllo `password_zxcvbn_minscore`.
* L’eliminazione di un utente chiude subito le sue sessioni e revoca i suoi token API.

### Registro di audit {#audit-log}

Ogni azione eseguita tramite l’API viene scritta nel registro di audit (`enable_audit_log`, attivo per impostazione predefinita). Imposta `use_ip_obfuscation = true` se la memorizzazione degli indirizzi IP completi è in conflitto con le tue regole sulla privacy.

## Porte dei tunnel {#tunnel-ports}

Ogni [tunnel su porta](/docs/remote-access/managing-tunnels/) apre una porta pubblica sul server, nell’intervallo di `[server] used_ports`, protetta solo dal suo elenco di IP. Alle persone non servono: `procy` e il sito web si connettono tramite un accesso sulla porta dell’API.

* **Consenti alle organizzazioni di disattivarle.** Ogni organizzazione sceglie Disattivate, Con un elenco di IP (nessuna voce più ampia di /8 per IPv4, /32 per IPv6) o Aperte a tutti nella propria pagina Organizzazione. `[public_ports] max` in `rportd.conf` limita la scelta per tutte; vedi [porte pubbliche](/docs/self-hosting/fine-tuning-the-server/#public-ports). Con `max = "off"`, chiudi anche l’intervallo dei tunnel nel firewall.
* **Un elenco di IP consente l’accesso in base all’indirizzo.** Entra chiunque si trovi dietro un indirizzo consentito, come tutti i computer dietro l’indirizzo NAT di un ufficio.
* **Tienile d’occhio** nell’[attività dei tunnel](/docs/remote-access/tunnel-activity/): chi si è connesso, da dove, e i tunnel aperti a qualsiasi indirizzo.

## Cosa rifiuta un dispositivo {#what-a-device-refuses}

Il `rport.conf` di un dispositivo può rifiutare le connessioni create dal server stesso (`accept_from_server = false`: terminale, desktop e file del sito web, unità, tunnel su porta) e le connessioni dal `procy` delle persone (`accept_people = false`). È il dispositivo a imporlo, qualunque cosa faccia il server. Comandi, script e ricezione di file non sono interessati. Per escludere un server sotto il controllo di qualcun altro, una sede imposta entrambi su `false`. Vedi [cosa accetta il dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts).
