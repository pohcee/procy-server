---
title: "Netzwerkanforderungen und Firewall-Regeln"
weight: 60
slug: network-requirements
source_hash: 268d70e9c4119f5169a1c62a696e9a0393ede5e32737da0fe96770d5f008c63b
---
{{< toc >}}

Diese Seite listet auf, was Ihre Firewall, Ihr Proxy oder Ihre Allowlist für das gehostete Procy auf `procy.sh` durchlassen
muss. Sie richtet sich an die IT- und Netzwerkadministratoren der Standorte, an denen sich Ihre Geräte und Benutzer befinden.
Wenn Sie einen eigenen Procy-Server betreiben, gelten dieselben Regeln mit den Namen und Ports Ihres eigenen Servers.

Alle Verbindungen sind **ausgehend** aus Ihrem Netzwerk. Procy braucht auf Ihrer Seite nie einen eingehenden Port oder eine
Portweiterleitung: Das Gerät baut die Verbindung nach außen auf und hält sie offen. Die eine Ausnahme ist freiwillig: Für
[direkte Verbindungen](/docs/devices/direct-connections/) kann ein Standort mit einem strengen Router einen UDP-Port an ein Gerät weiterleiten.

## Geräte (der Procy-Client) {#devices-the-procy-client}

Jedes Gerät, auf dem der Client läuft, benötigt:

| Ziel | Port | Zweck |
| --- | --- | --- |
| `connect.procy.sh` | TCP 80 (oder 443) | Die Verbindung des Geräts zu Procy (ein langlebiger WebSocket). |
| `us-central1.connect.procy.sh` | TCP 80 | Regionaler Ausweichserver, wird genutzt, wenn `connect.procy.sh` nicht erreichbar ist (sofern als Fallback-Server eingetragen). |
| `us-east1.connect.procy.sh` | TCP 80 | Regionaler Ausweichserver (sofern als Fallback-Server eingetragen). |
| `procy.sh` | TCP 443 | Installieren und Aktualisieren des Clients (`https://procy.sh/downloads/...`) und Kopplung. |

Während der Installation fragen die Installationsprogramme für Linux und Windows außerdem `ip-api.com` (TCP 80) nach Stadt und
Land des Geräts, um diese als [Labels](/docs/devices/attributes/) zu setzen. Schlägt das fehl, erhält das Gerät einfach keine
Standort-Labels.

**Ports 80 und 443:** Clients verbinden sich normalerweise mit `connect.procy.sh:80`. Wo ausgehend nur HTTPS erlaubt ist,
stellen Sie als Server des Clients `https://connect.procy.sh` (Port 443) ein. Der Client prüft in beiden Fällen den
Schlüssel-Fingerabdruck des Servers selbst, daher ist Port 80 in der Praxis nicht schwächer.

**Web-Proxys und TLS-Inspektion:** Die Verbindung ist ein WebSocket. Ein Proxy muss das HTTP-`Upgrade` auf WebSocket
zulassen und darf langlebige Verbindungen nicht kappen; der Client verbindet sich nach einer Unterbrechung zwar selbst neu,
aber jede Unterbrechung beendet laufende Sitzungen. Wenn Ihr Proxy TLS inspiziert, nehmen Sie `connect.procy.sh` von der
Inspektion aus oder verwenden Sie Port 80.

### Cloud-Speicher {#cloud-storage}

Geräte mit [Kopien oder Cloud-Laufwerken](/docs/remote-access/cloud-storage/) erreichen Google selbst. Dateiinhalte gehen
direkt zwischen dem Gerät und dem Bucket, nicht über Procy:

| Ziel | Port | Wozu |
| --- | --- | --- |
| `storage.googleapis.com` | TCP 443 | Lesen und Schreiben des Buckets. |
| `oauth2.googleapis.com` | TCP 443 | Nur für Speicherorte mit eigenem Zugriff des Geräts, zur Anmeldung mit seiner Schlüsseldatei oder den Zugangsdaten von gcloud. |
| `169.254.169.254` | TCP 80 | Nur auf einer Google Cloud-VM, die ihr eigenes Dienstkonto verwendet (der Metadatenserver; nie über einen Proxy). |
| der Dateiserver des freigegebenen Laufwerks | TCP 445 | Nur für eine Kopie eines in Procy gespeicherten freigegebenen Laufwerks, das das Gerät über SMB liest. |

Kopien gehen über die Proxy-Einstellung des Clients (`[client] proxy`), falls er eine hat. Wenn Ihr Proxy TLS inspiziert,
nehmen Sie `storage.googleapis.com` von der Inspektion aus.

## Benutzer der Weboberfläche und von procy {#people-using-the-web-interface-and-procy}

Die Computer der Personen, die Geräte verwalten, benötigen:

| Ziel | Port | Zweck |
| --- | --- | --- |
| `procy.sh` | TCP 443 | Die Weboberfläche, die API, diese Dokumentation und die `procy`-Befehle. |
| `accounts.google.com` | TCP 443 | Nur bei Anmeldung mit Google. |
| `login.microsoftonline.com` | TCP 443 | Nur bei Anmeldung mit Microsoft. |
| `usc1-1.connect.procy.sh`, `use1-1.connect.procy.sh` | TCP 20000–30000 | Nur für Port-Tunnel (siehe unten). |
| `storage.googleapis.com` | TCP 443 | Nur für [gemeinsamen Speicher](/docs/remote-access/shared-storage/) als Laufwerk (`procy mount shared`): Seine Dateien gehen direkt zwischen dem Computer und Google. |

Die Weboberfläche und die [`procy`-Befehle](/docs/remote-access/connecting-with-procy/) (`procy forward`,
`procy connect`, `procy ssh`, `scp`, `rsync`, `sshfs` und `rdp`) brauchen nur ausgehenden Port 443. Sie funktionieren über
einen HTTPS-Proxy, der WebSockets zulässt; siehe [Proxys](/docs/remote-access/connecting-with-procy/#proxies).

Die Ports 20000–30000 werden nur für [Port-Tunnel](/docs/remote-access/managing-tunnels/) benötigt: Ein Tunnel wird auf dem
Server geöffnet, mit dem das Gerät verbunden ist, und zwar auf einem Port aus diesem Bereich; sein Link zeigt, auf welchem.
Beim Öffnen eines Tunnels können Sie ihn auf Ihre eigene Adresse beschränken (die Zugriffsliste des Tunnels). Tun Sie das für
alles Sensible.

Wenn in Ihrer Organisation [öffentliche Ports](/docs/hosted/organizations/#public-ports) ausgeschaltet sind, braucht niemand
diesen Bereich: Es gibt dann keine Port-Tunnel, und alles läuft über Port 443. UDP zu einem Gerät ist das Einzige, was einen
Port-Tunnel erfordert.

Hier geht es um die Computer der Benutzer. Die Geräte selbst verbinden sich weiterhin wie
[oben](#devices-the-procy-client) beschrieben über Port 80 oder 443.

## Direkte Verbindungen {#direct-connections}

[Direkte Verbindungen](/docs/devices/direct-connections/) laufen direkt zwischen zwei Geräten oder zwischen dem Computer oder Browser
einer Person und einem Gerät, nicht über Procy. Sie sind freiwillig und aus, solange kein Administrator Ihrer Organisation sie für einen
Tunnel oder für `procy` einschaltet. Beide Enden brauchen dann zusätzlich, ausgehend:

| Ziel | Port | Zweck |
| --- | --- | --- |
| `us-central1.connect.procy.sh`, `us-east1.connect.procy.sh` | UDP 3478 | Die eigene Außenadresse erfahren (STUN). Überträgt keine Daten. |
| das andere Ende, also jede Adresse | UDP, jeder Port | Die Verbindung selbst, durchgehend verschlüsselt. |

Wo das nicht erlaubt ist oder die Router an beiden Enden streng sind, kann ein UDP-Port
[an das Gerät weitergeleitet](/docs/devices/direct-connections/#forward-a-port) werden. Ohne direkten Weg können die
Daten wie bisher über Procy laufen, wenn der Tunnel es erlaubt.

## Wenn Ihre Firewall nur IP-Adressen zulässt {#if-your-firewall-allows-ip-addresses-only}

Bevorzugen Sie Regeln nach Hostnamen: Die Adressen können sich ändern, wenn Procy Regionen hinzufügt. Wenn Ihre Geräte nur
Adressen freigeben können, sind dies die aktuellen:

| Name | Adresse |
| --- | --- |
| `connect.procy.sh`, `procy.sh` | `34.149.36.189` (globaler Load Balancer von Google; eine Adresse weltweit) |
| `us-central1.connect.procy.sh`, `usc1-1.connect.procy.sh` | `35.232.37.46` |
| `us-east1.connect.procy.sh`, `use1-1.connect.procy.sh` | `34.26.223.147` |

Diese Adressen sind statisch. Sehen Sie auf dieser Seite nach, wenn sich ein Gerät nach einer Firewall-Änderung nicht mehr verbindet.

## E-Mails von Procy {#email-from-procy}

E-Mails zur Registrierung, zu Einladungen und Benachrichtigungen kommen von `procy@procy.sh` über Google Workspace (SPF, DKIM
und DMARC sind für `procy.sh` eingerichtet). Wenn Ihr Mailfilter sie zurückhält, lassen Sie diesen Absender zu. Fragen gehen an
[support@procy.sh](mailto:support@procy.sh), Sicherheitsmeldungen an [security@procy.sh](mailto:security@procy.sh).

## Prüfen von einem Gerät aus {#checking-from-a-device}

Aus dem Netzwerk des Geräts:

```sh
# Linux / macOS: Ein 404 bedeutet, dass die Verbindung funktioniert (der Server beantwortet einfache Webanfragen mit 404).
curl -s -o /dev/null -w '%{http_code}\n' http://connect.procy.sh/
curl -s -o /dev/null -w '%{http_code}\n' https://connect.procy.sh/
```

```powershell
# Windows
Test-NetConnection connect.procy.sh -Port 80
Test-NetConnection connect.procy.sh -Port 443
```

Wenn diese Prüfungen fehlschlagen, während andere Websites funktionieren, blockiert Ihre Firewall oder Ihr Proxy Procy:
Geben Sie die oben genannten Ziele frei.
