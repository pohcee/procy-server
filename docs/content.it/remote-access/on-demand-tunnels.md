---
title: "Tunnel on demand"
weight: 20
slug: on-demand-tunnels
source_hash: 1feeebd4cc87b42d984cfe49fba34134f5d6378566bb04cf905243437ee89c60
---
{{< toc >}}

Procy apre i [tunnel verso un dispositivo](/docs/remote-access/managing-tunnels/) solo quando ne chiedi uno e li chiude quando sono inattivi. Questa pagina spiega come funziona e di cosa ha bisogno un server in self-hosting. Su Procy in hosting funziona senza alcuna configurazione: installa il client e [crea un tunnel](/docs/remote-access/managing-tunnels/).

![Tunnel on demand: il client si connette in uscita e resta in attesa; tu richiedi un tunnel tramite l’API; il server apre una porta e lo comunica al client sulla connessione esistente; ti connetti a quella porta e arrivi alla porta 22 del client](/docs/images/procy-on-demand-tunnel.svg)

## Come funziona {#how-it-works}

1. Il client si connette in uscita al server e mantiene aperta quell’unica connessione. Sul server non è ancora aperta alcuna porta per esso e sulla rete del client non è aperto nulla.
2. Richiedi un tunnel nell’interfaccia web o tramite l’API.
3. Il server apre una porta del suo intervallo per i tunnel e comunica al client, sulla connessione esistente, verso quale porta del dispositivo (o di un host raggiungibile dal dispositivo) inoltrare il traffico.
4. Ti connetti alla porta del server. Passano solo gli indirizzi presenti nell’elenco di accesso del tunnel.
5. Quando il tunnel è rimasto inattivo per il suo timeout (5 minuti per impostazione predefinita), o la sua durata fissa termina, il server lo chiude e la porta torna libera.

Rispetto ai tunnel che il client apre all’avvio (`remotes` in `rport.conf`), i tunnel on demand non lasciano nulla esposto mentre nessuno lavora su un dispositivo, e scegli ogni volta chi può connettersi.

Ogni tunnel verso un dispositivo è una porta pubblica, quindi segue l’impostazione [porte pubbliche](/docs/remote-access/managing-tunnels/#public-ports-in-your-organization) della tua organizzazione. Con le porte disattivate il server non ne apre nessuno e risponde `ERR_CODE_PUBLIC_PORTS_OFF`. Quando è richiesto un elenco di IP, ogni tunnel ha bisogno di un elenco e nessuna voce può essere più ampia di /8 per IPv4 o di /32 per IPv6 (`ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED`, `ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE`). La modifica dell’elenco di un tunnel termina le connessioni aperte da indirizzi che non consente più. [`procy forward`](/docs/remote-access/connecting-with-procy/) raggiunge le porte TCP di un dispositivo senza porta pubblica; UDP ne richiede una.

## Di cosa ha bisogno un server in self-hosting {#what-a-self-hosted-server-needs}

**Solo self-hosting.**

* **L’API.** I tunnel vengono richiesti tramite l’API, quindi `[api] address` deve essere impostato in `rportd.conf` (l’interfaccia web usa la stessa API). Vedi la [guida rapida](/docs/self-hosting/quick-start/) e [l’interfaccia web](/docs/self-hosting/web-ui/).
* **Un intervallo di porte per i tunnel** su cui i client siano raggiungibili dal luogo in cui lavori. `used_ports` in `[server]` imposta l’intervallo (predefinito `20000-30000`) ed `excluded_ports` ne rimuove alcune porte (predefinito `1-1024`). Apri quell’intervallo nel firewall del server per gli indirizzi da cui ti connetti.
* **Un host per i tunnel**, se l’API si trova dietro un reverse proxy che non può inoltrare TCP grezzo. Imposta `[server] tunnel_host` su un nome che raggiunga direttamente `rportd`; link e comandi di connessione per i tunnel useranno quel nome.

```toml
[server]
  used_ports = ['20000-30000']
  excluded_ports = ['1-1024']
  #tunnel_host = "tunnels.procy.example.com"
```

Verifica il server con `curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/status | jq`. La risposta contiene un oggetto `capabilities` che elenca le funzioni offerte dal server, per esempio `"port_tunnels": true` e `"http_proxy_tunnels": false`. L’interfaccia web nasconde ciò che non è disponibile.

## Connettere un client senza tunnel {#connect-a-client-without-a-tunnel}

Un client installato dal programma di installazione di Procy si connette senza tunnel e resta in attesa. Se configuri un client a mano, lascia `remotes` non impostato in `rport.conf`, oppure avvialo senza un argomento di tunnel:

```shell
rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> procy.example.com:8080
```

Il client risulta connesso, senza tunnel. Aprine uno quando ti serve, come descritto in [gestire i tunnel](/docs/remote-access/managing-tunnels/).

## Eseguire l’API su una porta privilegiata {#running-the-api-on-a-privileged-port}

**Solo self-hosting.** `rportd` viene eseguito come utente non privilegiato, ed è bene che resti così. Gli utenti non privilegiati non possono aprire porte inferiori a 1024, ma puoi concedere al binario `rportd` la capability per farlo:

```shell
sudo setcap CAP_NET_BIND_SERVICE=+eip /usr/local/bin/rportd
```

Ora puoi usare `0.0.0.0:443` come indirizzo dell’API. Esegui di nuovo il comando ogni volta che il binario `rportd` cambia, per esempio dopo ogni aggiornamento.
