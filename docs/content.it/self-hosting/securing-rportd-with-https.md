---
title: "HTTPS per l’API e l’interfaccia"
weight: 30
slug: securing-rportd-with-https
source_hash: 0cb09d5b448e9ceb70f5c037d282d5ea261937de5f2575fbce37cba9c2433740
---
{{< toc >}}

Servi l’API e l’interfaccia web di un server in self-hosting tramite HTTPS. `rportd` lo fa da solo, senza un reverse proxy: con certificati Let’s Encrypt ottenuti dal suo client ACME integrato, oppure con file di certificato gestiti da te. Su [procy.sh](https://procy.sh) se ne occupa Procy.

{{< hint type=caution title="Usa sempre la cifratura" >}}
Anche nella tua intranet. Il semplice HTTP è facilissimo da intercettare, e le tue password e i tuoi token viaggiano con ogni richiesta.
{{< /hint >}}

## Usare l’ACME integrato {#use-the-built-in-acme}

Il client ACME integrato ottiene e rinnova i certificati Let’s Encrypt mentre il server è in esecuzione, senza riavvii. Ti serve un nome host con un record DNS pubblico che punti al server. In `rportd.conf`:

```text
[api]
  address = "0.0.0.0:443"
  ## Il nome host deve avere un record DNS pubblico prima che tu avvii il server.
  base_url = "https://procy.example.com"
  enable_acme = true
```

Let’s Encrypt convalida la richiesta sulla porta 443 o sulla porta 80; nessun’altra porta funziona. Se l’API non è in ascolto sulla 443, rispondi alla convalida sulla porta 80 nella sezione `[server]`:

```text
[server]
  acme_http_port = 80
```

`acme_http_port` può essere un’altra porta locale, ma in tal caso il firewall o un proxy deve associarle la porta pubblica 80. Se non puoi esporre la porta 80 o 443 a internet, né l’ACME integrato né `certbot` funzioneranno: usa certificati di un’altra provenienza (vedi sotto).

Per il **proxy dei tunnel** di [noVNC](/docs/remote-access/novnc-proxy/), [RDP](/docs/remote-access/rdp-proxy/) e degli altri tunnel HTTP, imposta in `[server]` `tunnel_enable_acme = true` e un `tunnel_host` con un record DNS pubblico. Il certificato viene richiesto per `tunnel_host`.

I certificati vengono memorizzati in `<data_dir>/acme`, di solito `/var/lib/rport/acme`. Se qualcosa non funziona, esegui il server con `log_level = "debug"` in `[logging]` per ottenere i dettagli.

## Usare i tuoi file di certificato {#use-your-own-certificate-files}

Indica a `rportd` un certificato (o una catena) e la relativa chiave. La chiave non deve essere protetta da password. Quando entrambi sono impostati, l’API passa da HTTP a HTTPS:

```text
[api]
  address = "0.0.0.0:3000"
  ## Includi i certificati intermedi in cert_file.
  cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
```

Riavvia `rportd` dopo aver modificato i file nella configurazione, poi verifica la configurazione:

```shell
curl -Iv -u admin:$PASSWORD https://procy.example.com:3000/api/v1/status
```

### Ottenere i certificati con certbot {#get-certificates-with-certbot}

Mentre certbot è in esecuzione, la porta 80 deve essere libera e raggiungibile da internet. Se `rportd` usa la porta 80, fermalo prima.

```shell
DOMAIN=procy.example.com
sudo apt install certbot
sudo certbot certonly -d $DOMAIN -n --agree-tos --standalone -m <YOUR_EMAIL>
# i file di certbot sono leggibili solo da root: consenti la lettura al gruppo rport
sudo chgrp -R rport /etc/letsencrypt/live/ /etc/letsencrypt/archive/
sudo chmod -R g+rX /etc/letsencrypt/live/ /etc/letsencrypt/archive/
```

La chiave, i certificati e le catene si trovano ora in `/etc/letsencrypt/live/$DOMAIN/`.

### Rinnovarli {#renew-them}

Su Ubuntu e Debian il pacchetto certbot installa un timer systemd che rinnova i certificati (vedi `systemctl list-timers certbot*`). Altrove, esegui `certbot -q renew` da cron due volte al giorno.

{{< hint type=important title="Aggiungi un deploy hook" >}}
Senza di esso, `rportd` continua a servire il vecchio certificato e i nuovi file potrebbero non essere leggibili da esso. Aggiungi in `/etc/letsencrypt/renewal-hooks/deploy/` uno script che ripeta i comandi `chgrp`/`chmod` visti sopra ed esegua `systemctl restart rportd`.
{{< /hint >}}

## Dietro un reverse proxy {#behind-a-reverse-proxy}

Se un reverse proxy (Caddy, nginx, un load balancer cloud) termina il TLS davanti all’API, elenca i suoi indirizzi in `trusted_proxies`:

```text
[api]
  ## Reverse proxy (indirizzi IP o intervalli CIDR) davanti a rportd.
  trusted_proxies = ["127.0.0.1/32"]
```

`rportd` ricava l’indirizzo IP del client da `X-Forwarded-For` solo quando la richiesta proviene da uno di questi indirizzi; altrimenti usa l’indirizzo della connessione. L’IP viene usato per i blocchi degli accessi, il registro di audit, le sessioni e l’abbinamento. Senza `trusted_proxies`, ogni richiesta sembra provenire dal proxy, quindi gli accessi falliti di un utente bloccano tutti. Non elencare indirizzi che non sono proxy: chiunque si connetta da essi potrebbe falsificare il proprio IP.

Imposta `base_url` sull’URL pubblico `https://`, così i link generati dal server (abbinamento, email) puntano al proxy. Anche i client possono raggiungere il listener per i client tramite un proxy TLS (SSH su HTTPS); in tal caso fornisci loro un URL del server `https://`.
