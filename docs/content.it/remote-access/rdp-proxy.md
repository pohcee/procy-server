---
title: "Tunnel RDP nel browser"
weight: 30
slug: rdp-proxy
source_hash: 598a7d12fad82e32bdd12b6815da679826d69bb3c426b8cea215a652afc6290a
---
{{< toc >}}

**Solo self-hosting.** Un server Procy in self-hosting può mostrare un desktop remoto Windows nel tuo browser, così non ti serve un client RDP. Su Procy in hosting, e sui server in cui questa funzione non è configurata, apri invece un tunnel RDP e connettiti con qualsiasi client RDP (vedi [gestire i tunnel](/docs/remote-access/managing-tunnels/#connect)).

{{< hint type=tip >}}
Il più recente [desktop remoto nel browser](/docs/remote-access/remote-desktop/) non richiede tunnel né pagina di accesso, accede con le credenziali salvate e verifica il certificato della macchina. Usalo, a meno che non ti serva il tunnel. Entrambi possono essere configurati sullo stesso server.
{{< /hint >}}

{{< hint type=note >}}
Questa funzione apre una porta sul server, quindi segue l’impostazione [porte pubbliche](/docs/hosted/organizations/#public-ports) della tua organizzazione: con le porte pubbliche disattivate non è disponibile. Il [desktop remoto nel browser](/docs/remote-access/remote-desktop/) funziona in entrambi i casi.
{{< /hint >}}

## Come funziona {#how-it-works}

Il server apre un tunnel RDP verso il dispositivo e vi antepone il proprio proxy HTTPS. Quando apri l’indirizzo del proxy, il server mostra una piccola pagina di accesso (nome utente, password, dominio, sicurezza e tastiera). Dopo l’accesso, il browser comunica con il server su un WebSocket e il server si connette alla porta RDP tramite il daemon proxy di Apache Guacamole, `guacd`.

{{< mermaid class="text-center">}}
flowchart LR
  0[Il tuo browser] -->|HTTPS, WebSocket| 1[Server Procy] --> 2[guacd] --> 3[Tunnel RDP] --> 4[Client Procy] --> 5[RDP di Windows]
{{< /mermaid >}}

## Prerequisiti {#prerequisites}

* Il [proxy HTTPS per i tunnel](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages): `tunnel_proxy_cert_file` e `tunnel_proxy_key_file` in `[server]`.
* `guacd` (1.4.x), in esecuzione in un punto raggiungibile da `rportd`. Non ti serve un’installazione completa di Guacamole, solo il daemon, che non richiede configurazione.

## Installare guacd {#install-guacd}

Scegli una di queste strade:

* Installa il pacchetto `guacd` della tua distribuzione, se ne ha uno.
* Compila il server Guacamole dai sorgenti, come descritto nella [guida di installazione di Guacamole](https://guacamole.apache.org/doc/gug/installing-guacamole.html).
* Eseguilo in Docker, sulla rete dell’host, così che possa raggiungere i tunnel che `rportd` apre su `127.0.0.1`:

  ```shell
  docker run -d --name=guacd --net=host --restart unless-stopped lscr.io/linuxserver/guacd
  ```

## Configurare il server {#configure-the-server}

Indica a `rportd` dove si trova `guacd` nella sezione `[server]` di `rportd.conf` e riavvia `rportd`:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
  guacd_address = "127.0.0.1:4822"
```

A quel punto `GET /api/v1/status` riporta `"browser_rdp": true` sotto `capabilities`.

## Aprire un desktop {#open-a-desktop}

Crea il tunnel con lo schema `rdp` e il proxy attivato:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=3389 \
  -d scheme=rdp \
  -d http_proxy=1 \
  -d acl=203.0.113.7 | jq
```

Apri `https://procy.example.com:<lport>/` (oppure il `tunnel_url` della risposta, con i [sottodomini](/docs/remote-access/tunnels-on-subdomains/)) e accedi con un account Windows.

La pagina di accesso può essere precompilata con parametri di query, per esempio `/?username=Administrator&width=1280&height=800&security=nla&keyboard=en-us-qwerty`. La password non può essere passata in questo modo.

`username`
: L’account con cui accedere.

`width`, `height`
: Le dimensioni dello schermo in pixel. Predefinite 1024 × 768.

`security`
: `any`, `nla`, `nla-ext`, `tls`, `vmconnect` o `rdp`. Di solito Windows usa `nla`. Vedi la [documentazione di Guacamole](https://guacamole.apache.org/doc/gug/configuring-guacamole.html#authentication-and-security).

`keyboard`
: Il layout della *tua* tastiera: `en-us-qwerty`, `en-gb-qwerty`, `de-de-qwertz`, `de-ch-qwertz`, `fr-fr-azerty`, `fr-be-azerty`, `fr-ch-qwertz`, `it-it-qwerty`, `es-es-qwerty`, `es-latam-qwerty`, `pt-br-qwerty`, `hu-hu-qwertz`, `ja-jp-qwerty`, `no-no-qwerty`, `sv-se-qwerty` o `tr-tr-qwerty`.
