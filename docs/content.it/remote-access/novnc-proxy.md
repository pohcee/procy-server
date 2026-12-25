---
title: "VNC nel browser"
weight: 40
slug: novnc-proxy
source_hash: 77cbd222d0900703ae9997527c7fa1533ebeb43ad1e0392960505dba391b3eb5
---
{{< toc >}}

**Solo self-hosting.** Un server Procy in self-hosting può mostrare un desktop VNC nel tuo browser con [noVNC](https://novnc.com/), così non ti serve un visualizzatore VNC e la sessione viaggia su HTTPS invece che sul protocollo VNC non cifrato. Su Procy in hosting, e sui server in cui questa funzione non è configurata, apri un tunnel VNC e usa un visualizzatore VNC (vedi [gestire i tunnel](/docs/remote-access/managing-tunnels/#connect)).

{{< hint type=note >}}
Questa funzione apre una porta sul server, quindi segue l’impostazione [porte pubbliche](/docs/hosted/organizations/#public-ports) della tua organizzazione: con le porte pubbliche disattivate non è disponibile. Usa invece il [desktop remoto nel browser](/docs/remote-access/remote-desktop/) oppure un visualizzatore VNC con `procy forward`.
{{< /hint >}}

## Come funziona {#how-it-works}

Il server apre un tunnel verso la porta VNC del dispositivo e lo rende disponibile solo su localhost. Davanti a esso, il proxy HTTPS del server serve l’app noVNC sulla porta del server del tunnel e inoltra il traffico VNC su un WebSocket. Aprendo quell’indirizzo in un browser si avvia la sessione.

## Prerequisiti {#prerequisites}

* Il [proxy HTTPS per i tunnel](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages): `tunnel_proxy_cert_file` e `tunnel_proxy_key_file` in `[server]`.
* L’app noVNC nel file system del server. Procy è testato con noVNC 1.3.0.

## Installare noVNC {#install-novnc}

Scarica noVNC e decomprimilo in una posizione leggibile da `rportd`, per esempio:

```shell
cd /tmp
curl -LO https://github.com/novnc/noVNC/archive/refs/tags/v1.3.0.zip
sudo unzip -d /var/lib/rport v1.3.0.zip
rm -f v1.3.0.zip
```

In questo modo l’app si trova in `/var/lib/rport/noVNC-1.3.0`.

## Configurare il server {#configure-the-server}

Imposta `novnc_root` nella sezione `[server]` di `rportd.conf` su quella directory e riavvia `rportd`:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
  novnc_root = "/var/lib/rport/noVNC-1.3.0"
```

A quel punto `GET /api/v1/status` riporta `"browser_vnc": true` sotto `capabilities`.

## Aprire un desktop {#open-a-desktop}

Crea il tunnel con lo schema `vnc` e il proxy attivato:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=5900 \
  -d scheme=vnc \
  -d http_proxy=1 \
  -d acl=203.0.113.7 | jq
```

Apri `https://procy.example.com:<lport>/` (oppure il `tunnel_url` della risposta, con i [sottodomini](/docs/remote-access/tunnels-on-subdomains/)) e inserisci la password VNC del dispositivo.
