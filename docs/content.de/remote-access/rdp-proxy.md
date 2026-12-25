---
title: "RDP-Tunnel im Browser"
weight: 30
slug: rdp-proxy
source_hash: 598a7d12fad82e32bdd12b6815da679826d69bb3c426b8cea215a652afc6290a
---
{{< toc >}}

**Nur selbst gehostet.** Ein selbst gehosteter Procy-Server kann einen Windows-Remotedesktop in Ihrem Browser anzeigen, sodass Sie keinen RDP-Client brauchen. Bei gehostetem Procy und auf Servern, auf denen dies nicht eingerichtet ist, öffnen Sie stattdessen einen RDP-Tunnel und verbinden sich mit einem beliebigen RDP-Client (siehe [Tunnel verwalten](/docs/remote-access/managing-tunnels/#connect)).

{{< hint type=tip >}}
Der neuere [Remotedesktop im Browser](/docs/remote-access/remote-desktop/) braucht keinen Tunnel und keine Anmeldeseite, meldet sich mit gespeicherten Zugangsdaten an und prüft das Zertifikat des Rechners. Verwenden Sie ihn, sofern Sie den Tunnel nicht brauchen. Beides lässt sich auf einem Server einrichten.
{{< /hint >}}

{{< hint type=note >}}
Dies öffnet einen Port auf dem Server und folgt daher der Einstellung [Öffentliche Ports](/docs/hosted/organizations/#public-ports) Ihrer Organisation: Sind öffentliche Ports ausgeschaltet, steht es nicht zur Verfügung. Der [Remotedesktop im Browser](/docs/remote-access/remote-desktop/) funktioniert in beiden Fällen.
{{< /hint >}}

## So funktioniert es {#how-it-works}

Der Server öffnet einen RDP-Tunnel zum Gerät und schaltet seinen HTTPS-Proxy davor. Wenn Sie die Adresse des Proxys öffnen, zeigt der Server eine kleine Anmeldeseite (Benutzername, Passwort, Domäne, Sicherheit und Tastatur). Nach der Anmeldung spricht der Browser über einen WebSocket mit dem Server, und der Server verbindet sich über den Proxy-Daemon `guacd` von Apache Guacamole mit dem RDP-Port.

{{< mermaid class="text-center">}}
flowchart LR
  0[Ihr Browser] -->|HTTPS, WebSocket| 1[Procy-Server] --> 2[guacd] --> 3[RDP-Tunnel] --> 4[Procy-Client] --> 5[Windows RDP]
{{< /mermaid >}}

## Voraussetzungen {#prerequisites}

* Der [HTTPS-Tunnel-Proxy](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages): `tunnel_proxy_cert_file` und `tunnel_proxy_key_file` in `[server]`.
* `guacd` (1.4.x), so ausgeführt, dass `rportd` es erreichen kann. Sie brauchen keine vollständige Guacamole-Installation, nur den Daemon, der keine Konfiguration benötigt.

## guacd installieren {#install-guacd}

Wählen Sie eine Möglichkeit:

* Installieren Sie das Paket `guacd` Ihrer Distribution, falls es eines gibt.
* Bauen Sie den Guacamole-Server aus dem Quellcode, wie in der [Guacamole-Installationsanleitung](https://guacamole.apache.org/doc/gug/installing-guacamole.html) beschrieben.
* Führen Sie ihn in Docker aus, im Host-Netzwerk, damit er die Tunnel erreicht, die `rportd` auf `127.0.0.1` öffnet:

  ```shell
  docker run -d --name=guacd --net=host --restart unless-stopped lscr.io/linuxserver/guacd
  ```

## Den Server konfigurieren {#configure-the-server}

Verweisen Sie `rportd` im Abschnitt `[server]` von `rportd.conf` auf `guacd` und starten Sie `rportd` neu:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
  guacd_address = "127.0.0.1:4822"
```

`GET /api/v1/status` meldet dann `"browser_rdp": true` unter `capabilities`.

## Einen Desktop öffnen {#open-a-desktop}

Legen Sie den Tunnel mit dem Schema `rdp` und eingeschaltetem Proxy an:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=3389 \
  -d scheme=rdp \
  -d http_proxy=1 \
  -d acl=203.0.113.7 | jq
```

Öffnen Sie `https://procy.example.com:<lport>/` (oder bei [Subdomains](/docs/remote-access/tunnels-on-subdomains/) die `tunnel_url` der Antwort) und melden Sie sich mit einem Windows-Konto an.

Die Anmeldeseite lässt sich mit Abfrageparametern vorausfüllen, zum Beispiel `/?username=Administrator&width=1280&height=800&security=nla&keyboard=en-us-qwerty`. Das Passwort kann auf diese Weise nicht übergeben werden.

`username`
: Das Konto, mit dem Sie sich anmelden.

`width`, `height`
: Die Bildschirmgröße in Pixeln. Standard ist 1024 × 768.

`security`
: `any`, `nla`, `nla-ext`, `tls`, `vmconnect` oder `rdp`. Windows verwendet meist `nla`. Siehe die [Guacamole-Dokumentation](https://guacamole.apache.org/doc/gug/configuring-guacamole.html#authentication-and-security).

`keyboard`
: Das Layout *Ihrer* Tastatur: `en-us-qwerty`, `en-gb-qwerty`, `de-de-qwertz`, `de-ch-qwertz`, `fr-fr-azerty`, `fr-be-azerty`, `fr-ch-qwertz`, `it-it-qwerty`, `es-es-qwerty`, `es-latam-qwerty`, `pt-br-qwerty`, `hu-hu-qwertz`, `ja-jp-qwerty`, `no-no-qwerty`, `sv-se-qwerty` oder `tr-tr-qwerty`.
