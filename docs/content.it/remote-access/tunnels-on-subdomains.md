---
title: "Tunnel su sottodomini"
weight: 50
slug: tunnels-on-subdomains
source_hash: 6c0d47bbc17e80110604e09c075ae2f66254f7484694bd9e54c94d067e0bba73
---
{{< toc >}}

**Solo self-hosting.** Un server in self-hosting può pubblicare i tunnel per il browser su un sottodominio casuale sulla porta 443, come `https://pio0toazivaeGheif2.tunnels.example.com`, invece che su una porta casuale come `https://procy.example.com:34567`. Usa questa funzione dove i firewall bloccano le connessioni in uscita verso porte insolite.

I sottodomini sono pensati per i tunnel che passano attraverso il proxy HTTPS del server: pagine web con il [reverse proxy](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages), [VNC nel browser](/docs/remote-access/novnc-proxy/) e [RDP nel browser](/docs/remote-access/rdp-proxy/). I semplici tunnel su porta (come SSH) mantengono la loro porta.

Un tunnel su un sottodominio resta una porta pubblica, raggiungibile da chiunque ne trovi il nome. Segue l’impostazione [porte pubbliche](/docs/remote-access/managing-tunnels/#public-ports-in-your-organization) dell’organizzazione come qualsiasi altro tunnel: con le porte disattivate non se ne apre nessuno e, quando è richiesto un elenco di IP, il proxy ha bisogno di un elenco senza voci più ampie di /8 per IPv4 o di /32 per IPv6. La modifica dell’elenco chiude le pagine e i websocket aperti da indirizzi che non consente più.

`rportd` instrada i sottodomini con [Caddy](https://caddyserver.com/). Avvia, configura e arresta Caddy da solo; non devi scrivere una configurazione di Caddy.

## Prerequisiti {#prerequisites}

* Il [proxy HTTPS per i tunnel](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages) è attivo.
* Caddy è installato sullo stesso host di `rportd` (non in un container separato; `rportd` comunica con esso tramite un socket Unix).
* Un record DNS wildcard e un certificato wildcard per i sottodomini.

### Installare Caddy {#install-caddy}

Installa Caddy [con il tuo gestore di pacchetti](https://caddyserver.com/docs/install#debian-ubuntu-raspbian), così viene aggiornato insieme al sistema operativo, oppure scarica il binario:

```bash
sudo curl -L "https://caddyserver.com/api/download?os=linux&arch=amd64" -o /usr/local/bin/caddy
sudo chmod +x /usr/local/bin/caddy
```

Poi:

* **Consentigli di usare la porta 443.** Né `rportd` né Caddy vengono eseguiti come root, quindi concedi a Caddy la capability: `sudo setcap 'cap_net_bind_service=+ep' $(which caddy)`. Se `setcap` manca, installa `libcap2-bin`.
* **Disattiva il servizio di Caddy**, se il pacchetto ne ha installato uno, così che non entri in conflitto con il Caddy avviato da `rportd`: `sudo systemctl disable --now caddy`.

### Record DNS wildcard {#wildcard-dns-record}

Crea un record wildcard per i sottodomini, per esempio `*.tunnels.example.com` che punta al server. L’API e l’interfaccia web possono rientrare nello stesso wildcard (per esempio `*.example.com` per i tunnel e `procy.example.com` per l’API); in tal caso non ti serve un secondo record.

### Certificato wildcard {#wildcard-certificate}

Ti serve un certificato per `*.tunnels.example.com`. Con Let’s Encrypt, un wildcard richiede la challenge DNS:

```bash
sudo certbot certonly --manual --preferred-challenges dns -d '*.tunnels.example.com'
```

certbot mostra un record TXT da creare, poi attende. Verifica che il record sia visibile prima di continuare:

```shell
dig -t txt _acme-challenge.tunnels.example.com
```

Verifica che il risultato sia un certificato wildcard:

```bash
openssl x509 -noout -subject -in /etc/letsencrypt/live/tunnels.example.com/fullchain.pem
```

L’utente con cui viene eseguito `rportd` (di solito `rport`) deve poter leggere il certificato e la chiave. Let’s Encrypt li rende leggibili solo da root; concedi all’utente `rport` l’accesso in lettura, per esempio tramite un gruppo.

## Configurare il server {#configure-the-server}

Ci sono due configurazioni possibili:

1. **Porte separate:** i sottodomini sono in ascolto sulla 443 e l’API e l’interfaccia web su un’altra porta (come la 8443) con il proprio server web integrato.
2. **Porta condivisa:** i sottodomini, l’API e l’interfaccia web usano tutti la 443. Caddy instrada tutto e l’API funziona dietro di esso senza TLS.

### Porte separate {#split-ports}

Aggiungi una sezione `[caddy-integration]` a `rportd.conf`:

```toml
[caddy-integration]
  ## Percorso del binario di caddy.
  caddy = "/usr/bin/caddy"
  ## Dove caddy è in ascolto per i tunnel su sottodominio.
  address = "0.0.0.0:443"
  ## Il dominio sotto cui vengono creati i sottodomini casuali, senza "*.".
  subdomain_prefix = "tunnels.example.com"
  ## Il certificato wildcard per quel dominio.
  cert_file = "/etc/letsencrypt/live/tunnels.example.com/fullchain.pem"
  key_file = "/etc/letsencrypt/live/tunnels.example.com/privkey.pem"
```

La porta in `address` deve essere diversa da quella in `[api] address`. Riavvia `rportd`.

### Porta condivisa {#shared-port}

Aggiungi alla stessa sezione il nome host e il certificato dell’API:

```toml
  ## Il nome host dell’API e dell’interfaccia web.
  api_hostname = "procy.example.com"
  ## Il suo certificato, anche se il certificato wildcard lo copre.
  api_cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  api_key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
  ## La porta di [api] address. L’API deve funzionare senza TLS.
  api_port = "3000"
```

ed esegui l’API su quella porta senza TLS (commenta `cert_file` e `key_file` in `[api]`):

```toml
[api]
  address = "127.0.0.1:3000"
  #cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  #key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
```

Riavvia `rportd`.

## Utilizzo {#use-it}

Crea un tunnel con il proxy per il browser (`http_proxy=1` tramite l’API, oppure **Apri nel browser tramite il proxy HTTP integrato** nel modulo dei tunnel). La risposta contiene un `tunnel_url` con il sottodominio e l’interfaccia web apre quell’URL invece della porta. `GET /api/v1/status` riporta `"subdomain_tunnels": true` sotto `capabilities`.

## Risoluzione dei problemi {#troubleshooting}

1. Se `rportd` non si avvia, leggi il motivo con `journalctl -u rportd.service --no-pager -e` e controlla `/var/log/rport/rportd.log`.
2. Imposta `log_level = "debug"` in `rportd.conf` per ottenere più dettagli.
3. Elenca le route attuali di Caddy e i sottodomini attivi (il socket si trova nella `data_dir` del server):

    ```bash
    curl -s http://localhost/config/apps/http/servers/srv0/routes \
      --unix-socket /var/lib/rport/caddy-admin.sock -H "host:unix" | jq
    ```
