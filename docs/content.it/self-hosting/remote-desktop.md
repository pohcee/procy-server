---
title: "Desktop remoti sul tuo server"
weight: 45
slug: remote-desktop
source_hash: d08dba2f335446cea9ae64f0751bca50a8412e513e4e61c40a3f0c3601f327ad
---
{{< toc >}}

I [desktop remoti nel browser](/docs/remote-access/remote-desktop/) richiedono un programma in più sul server: `guacd` 1.6 o successivo, la parte di [Apache Guacamole](https://guacamole.apache.org/) che parla RDP. Di Guacamole non ti serve nient’altro. Finché `guacd` non è configurato, Procy non offre i desktop remoti.

## Come funziona {#how-it-works}

{{< mermaid class="text-center">}}
flowchart LR
  0[Browser] -->|HTTPS| 1[Server Procy] -->|porta 4822| 2[guacd] -->|una porta per desktop| 1 -->|connessione esistente| 3[Client Procy] --> 4[RDP]
{{< /mermaid >}}

`guacd` non si connette mai a un dispositivo. Per ogni desktop, `rportd` apre su `127.0.0.1` una porta che accetta una sola connessione, la quale deve presentare un segreto fornito solo alla connessione `guacd` di quel desktop. Gli altri programmi sulla macchina non ottengono nulla da quella porta.

`guacd` legge ciò che inviano le macchine remote ed è scritto in C. Eseguilo quindi **recintato**: senza privilegi e in grado di connettersi solo alle porte di `rportd`. Altrimenti una macchina malevola che riesce a violare `guacd` può raggiungere da lì il tuo database, la tua rete interna o il server dei metadati del tuo cloud. I passaggi seguenti fanno proprio questo.

## Un solo guacd, oppure uno per ogni desktop {#one-guacd-or-one-for-each-desktop}

Il recinto tiene `guacd` lontano da tutto il resto, ma non tiene separati i desktop tra loro. `guacd` ha un processo per ogni desktop e ogni processo eredita le connessioni aperte degli altri e la porta su cui arrivano quelle nuove. Quindi, con un solo `guacd`, **una macchina che viola il processo del proprio desktop va considerata in possesso di tutti i desktop di quel server**: può vedere e controllare quelli aperti e ottenere nome utente e password di quelli aperti dopo di lei.

* **Un solo `guacd`** (passaggi da 1 a 4) è semplice. Usalo se tutti i tuoi utenti possono comunque usare tutti i tuoi dispositivi e ti fidi dei dispositivi.
* **Uno per ogni desktop** ([più sotto](#one-guacd-for-each-desktop)) li tiene separati. Usalo se il server è condiviso da persone che non si fidano l’una dell’altra, o da macchine che non controlli.

## 1. Configurare il recinto {#1-set-up-the-fence}

Questa configurazione funziona con `nftables` (`apt install nftables` o `dnf install nftables`) per un `guacd` eseguito con lo user ID 4822. Salvala come `/etc/guacd.nft`:

```shell
#!/usr/sbin/nft -f
# A cosa può connettersi guacd: le porte di rportd per i desktop ([remote_desktop] bridge_ports), e nient’altro.
table inet guacd_fence
delete table inet guacd_fence
table inet guacd_fence {
  chain output {
    type filter hook output priority filter; policy accept;
    meta skuid 4822 jump guacd
    oifname "lo" ip daddr 127.0.0.1 tcp dport 31000-31099 ct state new meta skuid != 4822 reject with tcp reset
  }
  chain guacd {
    ct state established accept
    oifname "lo" ip daddr 127.0.0.1 tcp dport 31000-31099 accept
    counter reject
  }
}
```

Caricala all’avvio, prima che qualcosa possa avviare `guacd`. Salva questo file come `/etc/systemd/system/guacd-fence.service`:

```ini
[Unit]
Description=What guacd may connect to
After=nftables.service
PartOf=nftables.service
Before=docker.service guacd.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f /etc/guacd.nft

[Install]
WantedBy=multi-user.target
```

```shell
systemctl daemon-reload
systemctl enable --now guacd-fence
```

`nftables.service` rimuove tutte le regole quando si avvia o si ricarica. Fai in modo che ricarichi il recinto, oppure che fermi `guacd` se non ci riesce, con `systemctl edit nftables` (per il pacchetto, scrivi `systemctl stop guacd` al posto di `docker stop guacd`):

```ini
[Service]
ExecStartPost=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
ExecReload=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
```

Se un altro strumento sul tuo server sostituisce tutte le regole, come un tuo `nft flush ruleset`, includi il file anche lì.

## 2. Installare guacd {#2-install-guacd}

### Con Docker {#with-docker}

```shell
docker run -d --name guacd --restart unless-stopped \
  --network host --user 4822:4822 \
  --read-only --tmpfs /tmp -e HOME=/tmp \
  --cap-drop ALL --security-opt no-new-privileges \
  --memory 1g --memory-swap 1g --pids-limit 1024 \
  guacamole/guacd:1.6.0 -b 127.0.0.1 -l 4822 -L warning
```

Usalo così com’è: `--network host` con `--user 4822:4822` è ciò a cui si applica il recinto, e `-b 127.0.0.1` impedisce ad altri di connettersi. Non pubblicare la porta con `-p`. Con Docker rootless o con gli user namespace (`userns-remap`), il recinto non si applica, perché sul server lo user ID è un altro.

### Come pacchetto {#as-a-package}

EPEL 9 e 10 (RHEL, AlmaLinux, Rocky Linux) hanno `guacd` 1.6. I pacchetti di Debian e Ubuntu sono più vecchi o mancano, quindi lì usa Docker.

```shell
dnf install epel-release
dnf install guacd libguac-client-rdp
groupadd --system --gid 4822 procy-guacd
useradd --system --uid 4822 --gid 4822 --no-create-home --shell /sbin/nologin procy-guacd
```

Assegnagli lo user ID del recinto e togli ciò di cui non ha bisogno, con `systemctl edit guacd`:

```ini
[Service]
User=4822
Group=4822
ExecStart=
ExecStart=/usr/sbin/guacd -f -b 127.0.0.1 -l 4822 -L warning
Environment=HOME=/tmp
MemoryMax=1G
CapabilityBoundingSet=
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
```

Poi `systemctl enable --now guacd`.

## 3. Configurare il server {#3-configure-the-server}

Aggiungi questo a `rportd.conf` e riavvia `rportd`:

```toml
[remote_desktop]
  guacd_address = "127.0.0.1:4822"
  ## le porte consentite dal recinto
  bridge_ports = "31000-31099"
  ## quanti desktop possono essere aperti contemporaneamente, di tutti gli utenti
  max_sessions = 10
  ## quanti di essi può averne un’organizzazione; senza, tutti
  # max_sessions_per_organization = 5
```

Un utente può avere al massimo la metà di `max_sessions`, così nessuno tiene fuori gli altri. Quando sono tutti in uso, il desktop di una scheda chiusa da più di 30 secondi libera il posto per uno nuovo, oppure dopo 3 secondi per uno nuovo dello stesso utente.

Tieni `guacd` sulla stessa macchina di `rportd`: la connessione tra i due non è cifrata e vi passano le password.

A questo punto `GET /api/v1/status` riporta `"remote_desktop": true` sotto `capabilities` e i dispositivi Windows hanno il pulsante **Desktop remoto**. In caso contrario, cerca `guacd` nel log di `rportd`.

Non si tratta del `guacd_address` della sezione `[server]`, che serve per i [tunnel RDP con un proxy](/docs/remote-access/rdp-proxy/). I due possono usare lo stesso `guacd`, ma con questo recinto quei tunnel non funzionano.

## 4. Verificare il recinto {#4-check-the-fence}

Ciascuno di questi comandi deve fallire immediatamente. `4822` è l’utente con cui viene eseguito `guacd`:

```shell
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 https://example.com
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 http://127.0.0.1:3000   # l’indirizzo della tua API Procy
```

Riprova dopo `systemctl reload nftables`.

## Un guacd per ogni desktop {#one-guacd-for-each-desktop}

In questo caso ogni `guacd` serve un desktop alla volta, con un proprio utente e una propria rete in cui non c’è altro che `rportd`. Prima che serva un altro desktop, `systemd` termina tutti i suoi processi e la sua rete e lo riavvia da zero. `rportd` lo attende e non fornisce mai una password a un `guacd` che ha già servito un desktop. Richiede il riavvio tramite un socket Unix che solo `rportd` può usare e che non può fare nient’altro.

Ti servono Linux con `systemd` 252 o successivo, `nftables` e `iproute2`, e Docker o il pacchetto di `guacd` 1.6. `rportd` deve essere eseguito come utente `rport`. I file si trovano in [opt/guacd/each](https://github.com/pohcee/procy-server/tree/main/opt/guacd/each). Esegui quanto segue al posto dei passaggi da 1 a 4:

```shell
git clone --depth 1 https://github.com/pohcee/procy-server
cd procy-server/opt/guacd/each
./install.sh docker 3    # oppure: ./install.sh package 3
```

Il numero indica quanti desktop possono essere aperti contemporaneamente. Con `docker`, l’immagine viene solo scaricata ed estratta in `/opt/guacd`: non viene eseguito alcun container, perché i container con `--network host` potrebbero passarsi a vicenda le connessioni aperte. `guacd` viene eseguito come servizi `guacd@4831`, `guacd@4832` e così via. Esegui di nuovo lo script per un altro numero, oppure con un’immagine più recente in `GUACD_IMAGE`.

Poi aggiungi questo a `rportd.conf` e riavvia `rportd`:

```toml
[remote_desktop]
  ## un guacd su ciascuna di queste porte
  guacd_address = "127.0.0.1:4831-4833"
  guacd_restart_socket = "/run/guacd-restart.sock"
  ## una porta per ogni guacd: gli stessi numeri preceduti da un 2
  bridge_ports = "24831-24833"
```

Un insieme di `guacd` può essere usato da un solo `rportd`.

Per verificarlo, esegui `./test.sh` come root mentre nessuno ha un desktop aperto. Lo script prova ciò che potrebbe fare un `guacd` violato, come raggiungere il tuo database o passare la propria porta a un altro, e chiude tutti i desktop. Ogni riga indica `ok`, `WRONG`, oppure `SKIP` per ciò che la tua macchina non può verificare. Richiede `python3` e almeno tre `guacd`.

Se `rportd` registra nel log che il gestore dei servizi ha rifiutato, `journalctl -u 'guacd-restart@*'` ne indica il motivo. `rportd` non usa quel `guacd` e riprova ogni 15 secondi.

## Memoria {#memory}

Un desktop a 1920 × 1080 richiede circa 80 MB: 75 MB in `guacd` e 5 MB in `rportd`, misurati con `xrdp`. Un `guacd` senza desktop richiede 10 MB. Con un `guacd` per ogni desktop, aggiungi 3 MB per le sue connessioni. Windows può usare fino a 100 MB in più, perché conserva le immagini all’altro capo per inviarle una sola volta. Prevedi quindi 200 MB per ciascuno. Il desktop più grande, 3840 × 2160, richiede circa 260 MB con `xrdp`; prevedi 400 MB se i tuoi utenti hanno schermi di questo tipo. `max_sessions` moltiplicato per quel valore è ciò di cui ha bisogno `guacd`; il suo limite di memoria indicato sopra dovrebbe corrispondere.

Un desktop in cui si muove poco non richiede quasi CPU. Uno che mostra un video a schermo intero usa un intero core della CPU o più. Assegna a `guacd` un limite (`--cpus 1.5`, oppure `CPUQuota=150%` per il pacchetto) su un server piccolo che serve anche i tuoi dispositivi.

## Reverse proxy {#reverse-proxy}

Lascia che i websocket sotto `/api/v1/ws/` restino aperti a lungo, per esempio con `proxy_read_timeout 24h;` in nginx, come per il [terminale](/docs/remote-access/terminal/#self-hosted-settings). Con più processi dell’API, ognuno ha bisogno di un proprio `guacd` e di proprie porte sulla sua macchina, e il load balancer deve inviare un browser sempre allo stesso processo (affinità tramite cookie). Altrimenti, un desktop che perde la connessione chiede di riconnettersi.

## Aggiornamenti {#updates}

`guacd` è esposto a ogni macchina a cui si connettono i tuoi utenti. Segui i [bollettini di sicurezza di Guacamole](https://guacamole.apache.org/security/) e aggiornalo subito dopo una correzione. I desktop aperti si chiudono quando si riavvia; gli utenti si riconnettono e ritrovano i propri programmi come li avevano lasciati.
