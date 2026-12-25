---
title: "On-Demand-Tunnel"
weight: 20
slug: on-demand-tunnels
source_hash: 1feeebd4cc87b42d984cfe49fba34134f5d6378566bb04cf905243437ee89c60
---
{{< toc >}}

Procy öffnet [Tunnel zu einem Gerät](/docs/remote-access/managing-tunnels/) nur, wenn Sie einen anfordern, und schließt sie, wenn sie ungenutzt sind. Diese Seite erklärt, wie das funktioniert und was ein selbst gehosteter Server dafür braucht. Bei gehostetem Procy funktioniert es ohne weitere Einrichtung: Installieren Sie den Client und [legen Sie einen Tunnel an](/docs/remote-access/managing-tunnels/).

![On-Demand-Tunnel: Der Client verbindet sich nach außen und wartet; Sie fordern über die API einen Tunnel an; der Server öffnet einen Port und teilt das dem Client über die bestehende Verbindung mit; Sie verbinden sich mit diesem Port und landen auf Port 22 des Clients](/docs/images/procy-on-demand-tunnel.svg)

## So funktioniert es {#how-it-works}

1. Der Client verbindet sich nach außen mit dem Server und hält diese eine Verbindung offen. Auf dem Server ist dafür noch kein Port offen, und im Netzwerk des Clients ist nichts offen.
2. Sie fordern in der Weboberfläche oder über die API einen Tunnel an.
3. Der Server öffnet einen Port aus seinem Tunnelbereich und teilt dem Client über die bestehende Verbindung mit, an welchen Port auf dem Gerät (oder auf einem Host, den das Gerät erreicht) weitergeleitet werden soll.
4. Sie verbinden sich mit dem Serverport. Nur die Adressen in der Zugriffsliste des Tunnels kommen durch.
5. Wenn der Tunnel für die Dauer seines Timeouts (standardmäßig 5 Minuten) ungenutzt war oder seine feste Lebensdauer abläuft, schließt der Server ihn, und der Port ist wieder frei.

Verglichen mit Tunneln, die der Client beim Start öffnet (`remotes` in `rport.conf`), lassen On-Demand-Tunnel nichts offen, solange niemand an einem Gerät arbeitet, und Sie legen jedes Mal fest, wer sich verbinden darf.

Jeder Tunnel zu einem Gerät ist ein öffentlicher Port und folgt daher der Einstellung [Öffentliche Ports](/docs/remote-access/managing-tunnels/#public-ports-in-your-organization) Ihrer Organisation. Sind Ports ausgeschaltet, öffnet der Server keinen und antwortet mit `ERR_CODE_PUBLIC_PORTS_OFF`. Ist eine IP-Liste vorgeschrieben, braucht jeder Tunnel eine Liste, und kein Eintrag darf weiter gefasst sein als /8 für IPv4 oder /32 für IPv6 (`ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED`, `ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE`). Ändert sich die Liste eines Tunnels, werden die offenen Verbindungen von Adressen beendet, die sie nicht mehr zulässt. [`procy forward`](/docs/remote-access/connecting-with-procy/) erreicht die TCP-Ports eines Geräts ohne öffentlichen Port; UDP braucht einen.

## Was ein selbst gehosteter Server braucht {#what-a-self-hosted-server-needs}

**Nur selbst gehostet.**

* **Die API.** Tunnel werden über die API angefordert, daher muss `[api] address` in `rportd.conf` gesetzt sein (die Weboberfläche verwendet dieselbe API). Siehe den [Schnellstart](/docs/self-hosting/quick-start/) und [die Weboberfläche](/docs/self-hosting/web-ui/).
* **Ein Tunnel-Portbereich**, über den Clients von Ihrem Arbeitsplatz aus erreichbar sind. `used_ports` in `[server]` legt den Bereich fest (Standard `20000-30000`), und `excluded_ports` nimmt Ports davon aus (Standard `1-1024`). Öffnen Sie diesen Bereich in der Firewall des Servers für die Adressen, von denen aus Sie sich verbinden.
* **Ein Tunnel-Host**, wenn die API hinter einem Reverse Proxy liegt, der kein reines TCP weiterleiten kann. Setzen Sie `[server] tunnel_host` auf einen Namen, der `rportd` direkt erreicht; Links und Verbindungsbefehle für Tunnel verwenden dann diesen.

```toml
[server]
  used_ports = ['20000-30000']
  excluded_ports = ['1-1024']
  #tunnel_host = "tunnels.procy.example.com"
```

Prüfen Sie den Server mit `curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/status | jq`. Die Antwort enthält ein Objekt `capabilities`, das die Funktionen dieses Servers auflistet, zum Beispiel `"port_tunnels": true` und `"http_proxy_tunnels": false`. Die Weboberfläche blendet aus, was nicht verfügbar ist.

## Einen Client ohne Tunnel verbinden {#connect-a-client-without-a-tunnel}

Ein vom Procy-Installationsprogramm installierter Client verbindet sich ohne Tunnel und wartet. Konfigurieren Sie einen Client von Hand, lassen Sie `remotes` in `rport.conf` ungesetzt oder starten Sie ihn ohne Tunnel-Argument:

```shell
rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> procy.example.com:8080
```

Der Client erscheint als verbunden, ohne Tunnel. Öffnen Sie einen, wenn Sie ihn brauchen, wie unter [Tunnel verwalten](/docs/remote-access/managing-tunnels/) beschrieben.

## Die API auf einem privilegierten Port betreiben {#running-the-api-on-a-privileged-port}

**Nur selbst gehostet.** `rportd` läuft als nicht privilegierter Benutzer, und dabei sollte es bleiben. Nicht privilegierte Benutzer können keine Ports unter 1024 öffnen, Sie können dem Programm `rportd` aber die Fähigkeit dazu geben:

```shell
sudo setcap CAP_NET_BIND_SERVICE=+eip /usr/local/bin/rportd
```

Jetzt können Sie `0.0.0.0:443` als API-Adresse verwenden. Führen Sie den Befehl jedes Mal erneut aus, wenn sich das Programm `rportd` ändert, zum Beispiel nach jedem Update.
