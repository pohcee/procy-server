---
title: "VNC im Browser mit noVNC"
weight: 40
slug: novnc-proxy
source_hash: 77cbd222d0900703ae9997527c7fa1533ebeb43ad1e0392960505dba391b3eb5
---
{{< toc >}}

**Nur selbst gehostet.** Ein selbst gehosteter Procy-Server kann einen VNC-Desktop mit [noVNC](https://novnc.com/) in Ihrem Browser anzeigen, sodass Sie keinen VNC-Viewer brauchen und die Sitzung über HTTPS statt über das unverschlüsselte VNC-Protokoll läuft. Bei gehostetem Procy und auf Servern, auf denen dies nicht eingerichtet ist, öffnen Sie einen VNC-Tunnel und verwenden einen VNC-Viewer (siehe [Tunnel verwalten](/docs/remote-access/managing-tunnels/#connect)).

{{< hint type=note >}}
Dies öffnet einen Port auf dem Server und folgt daher der Einstellung [Öffentliche Ports](/docs/hosted/organizations/#public-ports) Ihrer Organisation: Sind öffentliche Ports ausgeschaltet, steht es nicht zur Verfügung. Verwenden Sie stattdessen den [Remotedesktop im Browser](/docs/remote-access/remote-desktop/) oder einen VNC-Viewer mit `procy forward`.
{{< /hint >}}

## So funktioniert es {#how-it-works}

Der Server öffnet einen Tunnel zum VNC-Port des Geräts und stellt ihn nur auf localhost bereit. Davor liefert der HTTPS-Proxy des Servers die noVNC-App auf dem Serverport des Tunnels aus und leitet den VNC-Datenverkehr über einen WebSocket weiter. Wird diese Adresse im Browser geöffnet, beginnt die Sitzung.

## Voraussetzungen {#prerequisites}

* Der [HTTPS-Tunnel-Proxy](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages): `tunnel_proxy_cert_file` und `tunnel_proxy_key_file` in `[server]`.
* Die noVNC-App im Dateisystem des Servers. Procy ist mit noVNC 1.3.0 getestet.

## noVNC installieren {#install-novnc}

Laden Sie noVNC herunter und entpacken Sie es an einen Ort, den `rportd` lesen kann, zum Beispiel:

```shell
cd /tmp
curl -LO https://github.com/novnc/noVNC/archive/refs/tags/v1.3.0.zip
sudo unzip -d /var/lib/rport v1.3.0.zip
rm -f v1.3.0.zip
```

Danach liegt die App in `/var/lib/rport/noVNC-1.3.0`.

## Den Server konfigurieren {#configure-the-server}

Setzen Sie `novnc_root` im Abschnitt `[server]` von `rportd.conf` auf dieses Verzeichnis und starten Sie `rportd` neu:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
  novnc_root = "/var/lib/rport/noVNC-1.3.0"
```

`GET /api/v1/status` meldet dann `"browser_vnc": true` unter `capabilities`.

## Einen Desktop öffnen {#open-a-desktop}

Legen Sie den Tunnel mit dem Schema `vnc` und eingeschaltetem Proxy an:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=5900 \
  -d scheme=vnc \
  -d http_proxy=1 \
  -d acl=203.0.113.7 | jq
```

Öffnen Sie `https://procy.example.com:<lport>/` (oder bei [Subdomains](/docs/remote-access/tunnels-on-subdomains/) die `tunnel_url` der Antwort) und geben Sie das VNC-Passwort des Geräts ein.
