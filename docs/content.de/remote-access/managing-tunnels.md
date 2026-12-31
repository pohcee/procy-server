---
title: "Tunnel verwalten: Fernzugriff ohne VPN"
weight: 10
slug: managing-tunnels
source_hash: d7f6347659a872ed4c49bec2026ab74263aaedb1bd13dd21c199ebbbb18ff1eb
---
{{< toc >}}

Ein Tunnel führt zu einem Port hinter einem Gerät, ohne VPN und ohne einen Port im Netzwerk des Geräts zu öffnen. Es gibt drei Arten. Sie unterscheiden sich darin, wo sie beginnen:

| Tunnel | Beginnt an | Führt zu | Verwenden Sie ihn, wenn |
| --- | --- | --- | --- |
| **Zu einem Gerät** | einem Port auf dem Procy-Server | einem Port auf oder hinter einem Gerät | Sie SSH, Remotedesktop oder eine Webseite eines Geräts von einem anderen Computer aus brauchen |
| **Zwischen Geräten** (Beta) | einer Adresse auf einem Gerät | einem Port auf oder hinter einem zweiten Gerät | ein Rechner ohne Procy einen einzelnen Dienst anderswo erreichen muss |
| **Von Webseiten** (Beta) | dem Browser einer Person, die Ihre Webanwendung benutzt | einem Programm auf einem Gerät | Ihre Anwendung Daten verwendet, die auf einem Gerät liegen |

Diese Seite behandelt Tunnel **zu einem Gerät**: sie in der Weboberfläche und über die API anlegen, verwenden und schließen. Zu den anderen siehe [Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/) und [Tunnel von Webseiten](/docs/devices/direct-connections/#tunnels-from-web-pages). Alle funktionieren mit gehostetem Procy und auf selbst gehosteten Servern.

![On-Demand-Tunnel: Das Gerät verbindet sich nach außen und wartet; Sie fordern einen Tunnel an; der Server öffnet einen Port und teilt das dem Gerät über seine bestehende Verbindung mit; Sie verbinden sich mit diesem Port und landen auf dem Port des Geräts](/docs/images/procy-on-demand-tunnel.svg)

Das Gerät hält eine ausgehende Verbindung zum Server. Wenn Sie einen Tunnel anfordern, öffnet der Server einen Port (den **Server-Port**) und leitet alles, was dort ankommt, über die Verbindung des Geräts an einen Port auf dem Gerät (den **Geräte-Port**) weiter. Nichts ist offen, bis Sie es anfordern, und Tunnel schließen sich selbst, wenn sie ungenutzt sind.

{{< hint type=note >}}
**Ohne Port auf dem Server:** [`procy forward`](/docs/remote-access/connecting-with-procy/) und die Befehle `procy ssh`, `scp`, `rsync`, `sshfs` und `rdp` erreichen einen Port eines Geräts über Ihre Anmeldung, über Port 443, und öffnen keinen Port auf dem Server. Verwenden Sie einen Port-Tunnel, wenn sich ein Programm auf einem anderen Computer verbinden muss oder für UDP, und nur dort, wo Ihre Organisation öffentliche Ports erlaubt.
{{< /hint >}}

Die Seite **Tunnel** listet alle Arten auf. Ihre **Karte** zeigt Ihre Geräte mit ihren Tunneln. Daten, die
[direkt](/docs/devices/direct-connections/) laufen, ohne den Procy-Server, sind eine gerade Linie zwischen den beiden Enden. Die Karte
und die Auswahl **Laufwerke** der Liste zeigen außerdem die [verbundenen Laufwerke](/docs/remote-access/drives/),
[Cloud-Laufwerke und Kopien](/docs/remote-access/cloud-storage/#the-tunnels-page) jedes Geräts.

Um Tunnel anzulegen, braucht Ihre Benutzergruppe die Berechtigung **tunnels** (siehe [Berechtigungen](/docs/hosted/permissions-model/)), und Sie sehen nur die Geräte, auf die Sie Zugriff haben.

## Öffentliche Ports in Ihrer Organisation {#public-ports-in-your-organization}

Jeder Tunnel zu einem Gerät ist ein öffentlicher Port: Jeder im Internet kann versuchen, sich mit ihm zu verbinden, und nur seine IP-Liste hält Unbefugte fern. Tunnel zwischen Geräten verwenden keinen Port auf dem Server, für sie gilt nichts davon. Die Administratoren Ihrer Organisation legen fest, wie viel davon erlaubt ist, unter **Einstellungen → Organisation → Öffentliche Ports** (siehe [Organisationen](/docs/hosted/organizations/#public-ports)):

| Öffentliche Ports | Was Sie öffnen können |
| --- | --- |
| **Aus** | Überhaupt keine Tunnel zu Geräten. Verbinden Sie sich mit [`procy`](/docs/remote-access/connecting-with-procy/) oder über die Website. |
| **Mit IP-Liste** | Nur Tunnel mit IP-Liste. Kein Eintrag darf weiter gefasst sein als /8 für IPv4 oder /32 für IPv6. |
| **Für alle offen** | Tunnel mit oder ohne IP-Liste, wie bisher. |

Organisationen, die schon vor Einführung der Einstellung bestanden, behalten **Für alle offen**, bis ein Administrator das ändert. Jedes Mitglied sieht die Einstellung auf der Seite „Organisation“.

Die Einstellung gilt für jeden Weg, auf dem sich ein Port öffnet: das Tunnelformular, die API, `procy tunnel`, gespeicherte Tunnel, eine geänderte IP-Liste, die [eigenen Tunnel](#tunnels-the-device-opens-itself) des Geräts und die Tunnel, die ein Gerät zurückbekommt, wenn es sich neu verbindet. Sie wird auf dem Server geprüft, der das Gerät hält, unmittelbar bevor sich der Port öffnet.

**Sind Ports ausgeschaltet**, zeigt der Tab **Tunnel** eines Geräts stattdessen den `procy`-Befehl, der funktioniert, mit **Kopieren**: `procy ssh NAME` für ein Terminal auf einem Gerät, das nicht unter Windows läuft, `procy rdp NAME` für einen Remotedesktop und für jedes Windows-Gerät, und `procy forward NAME PORT` für alles andere. Webseiten von Geräten brauchen vorerst ebenfalls `procy forward`. UDP ist ohne öffentlichen Port nicht möglich: `procy forward` überträgt nur TCP.

**Mit IP-Liste** lässt die Liste nach Adresse zu. Jeder, dessen Verbindung von einer erlaubten Adresse kommt, kommt herein: zum Beispiel alle Computer hinter der NAT-Adresse eines Büros, wenn diese Adresse in der Liste steht.

## Ein Gerät in Ihrer eigenen App öffnen {#open-a-device-in-your-own-app}

Für SSH und Remotedesktop müssen Sie keinen Tunnel selbst einrichten. Das Gerät muss online sein.

* **SSH:** Öffnen Sie auf der Seite des Geräts das Menü neben **Terminal** und wählen Sie **In meiner SSH-App öffnen**.
* **Remotedesktop:** Klicken Sie bei einem Windows-Gerät auf **Remotedesktop** oder wählen Sie in dessen Menü **In meiner Remotedesktop-App öffnen**. Andere Geräte haben diesen Eintrag im Menü **...**, wenn für sie Remotedesktop-Zugangsdaten gespeichert sind.

Beides steht auch im Menü **...** auf der Seite des Geräts und in der Geräteliste, auch auf Smartphones.

Das Fenster zeigt zuerst den `procy`-Befehl für das Gerät, etwa `procy ssh web-01` oder `procy rdp office-pc`, zum Kopieren in ein Terminal. Er braucht keinen Port auf dem Server; **procy installieren** führt zu [Mit procy verbinden](/docs/remote-access/connecting-with-procy/). Sind öffentliche Ports ausgeschaltet, ist das alles, was das Fenster zeigt. Andernfalls öffnet Procy unter **Ohne procy** einen Tunnel zum Gerät, den nur Ihre aktuelle IP-Adresse verwenden kann, und übergibt die Adresse und den gespeicherten Benutzernamen an Ihre App: als `ssh://`-Link und für Remotedesktop je nach Ihrer Einstellung als `.rdp`-Datei oder `rdp://`-Link. Der Tunnel schließt sich nach 5 Minuten ohne Verbindung. Haben Sie bereits einen passenden Tunnel, wird er wiederverwendet; einer, der für alle oder nur für andere Adressen offen ist, nie.

* **Öffnet sich keine App**, verwenden Sie den Befehl oder die Adresse im Fenster, mit **Kopieren**. Eine Website kann nicht sehen, welche Apps Sie haben.
* **Ihre App fragt nach dem Passwort** oder verwendet Ihren eigenen SSH-Schlüssel. Procy gibt gespeicherte Passwörter nicht weiter.
* **Der Port** ist der, der mit den [Zugangsdaten](/docs/remote-access/terminal/#credentials) des Geräts gespeichert ist, sonst 22 für SSH und 3389 für Remotedesktop. Der Benutzername ist der der Zugangsdaten. Ändern Sie ihn im Fenster, merkt sich dieser Browser ihn für das Gerät.
* **Ändert sich Ihre IP-Adresse**, zum Beispiel von WLAN zu Mobilfunk, öffnen Sie es erneut. Tunnel brauchen eine IPv4-Adresse.

Damit die Hauptschaltfläche Ihre eigene App verwendet, stellen Sie **Einstellungen → Profil → Einstellungen → Sitzungen öffnen in** ein, für SSH und Remotedesktop getrennt. Die Einstellung wird in Ihrem Browser gespeichert.

{{< hint type=note >}}
Server-Ports werden für andere Geräte wiederverwendet. Ihr SSH-Client warnt dann möglicherweise, dass sich der Hostschlüssel einer Adresse geändert hat, weil er dort ein anderes Gerät gesehen hat. Entfernen Sie den alten Eintrag mit `ssh-keygen -R '[<host>]:<port>'`. Erhalten Sie die Warnung bei einem Tunnel zum selben Gerät wie zuvor, finden Sie heraus, warum, bevor Sie fortfahren.
{{< /hint >}}

## Einen Tunnel in der Weboberfläche anlegen {#create-a-tunnel-in-the-web-interface}

Sie können auf der Seite **Tunnel** beginnen (wählen Sie das Gerät unter **Neuer Tunnel**) oder auf der Seite eines Geräts, Tab **Tunnel**, **Tunnel hinzufügen**. Beide zeigen dasselbe Formular.

1. **Dienst**: Wählen Sie, was Sie erreichen möchten. Der Geräte-Port wird für Sie ausgefüllt:

   | Dienst | Geräte-Port |
   | --- | --- |
   | SSH | 22 |
   | RDP | 3389 |
   | VNC | 5900 |
   | HTTP | 80 |
   | HTTPS | 443 |
   | Andere | ein beliebiger Port; wählen Sie TCP, UDP oder TCP + UDP |
   | Weiterleitung | ein Port auf einem *anderen* Host, den das Gerät erreicht (siehe [Dienstweiterleitung](#reach-other-hosts-through-a-device)) |

   Ändern Sie **Geräte-Port**, wenn der Dienst auf einem anderen Port lauscht.
2. **Server-Port**: Belassen Sie **Zufälliger freier Port**. Der Server wählt einen freien Port aus seinem Tunnelbereich.
3. **Erlaubt von**: wer sich mit dem Server-Port verbinden darf.
   * **Nur meine aktuelle IP-Adresse** (Standard): nur die öffentliche Adresse, von der aus Sie surfen.
   * **Bestimmter Netzwerkbereich**: eine kommagetrennte Liste von IP-Adressen oder CIDR-Bereichen, zum Beispiel `198.51.100.0/24,203.0.113.7`. Nur IPv4 wird unterstützt.
   * **Keine Einschränkungen (jeder hat Zugriff)**: Jeder, der den Port findet, kann das Gerät erreichen. Sie müssen **Mir ist das Risiko bewusst** ankreuzen. Vermeiden Sie das für alles Sensible. Diese Auswahl gibt es nur, wenn die öffentlichen Ports Ihrer Organisation auf **Für alle offen** stehen.

   Ist eine IP-Liste vorgeschrieben, lehnt das Formular einen Eintrag ab, der weiter gefasst ist als /8, etwa `10.0.0.0/7`.
4. **Automatisch schließen**:
   * **Nach Inaktivität von *N* Min.** (standardmäßig eingeschaltet, 5 Minuten): Der Tunnel schließt sich, wenn so lange keine Daten geflossen sind. Entfernen Sie das Häkchen, um den Tunnel auch ungenutzt offen zu halten.
   * **Schließen nach *h* Std. *m* Min.**: schließt den Tunnel nach einer festen Zeit, ob er verwendet wird oder nicht (höchstens 31 Tage).
5. Kreuzen Sie optional **In der Bibliothek speichern, um ihn später wiederzuverwenden** an und geben Sie einen Namen ein. Die Einstellungen des Tunnels werden auf dem Tab **Tunnel** des Geräts unter **Gespeicherte Tunnel und Dienstweiterleitung** gespeichert.
6. Klicken Sie auf **Tunnel erstellen**.

Kann der Server den Tunnel nicht anlegen, meldet das Formular das. Die üblichen Ursachen sind, dass auf dem Geräte-Port nichts lauscht, dass bereits ein Tunnel zu diesem Port mit derselben Zugriffsliste besteht oder dass die öffentlichen Ports Ihrer Organisation ihn nicht erlauben.

Sind öffentliche Ports ausgeschaltet, gibt es das Formular nicht. Der Tab meldet "Öffentliche Ports sind in dieser Organisation ausgeschaltet." und zeigt stattdessen den `procy`-Befehl für das Gerät.

{{< hint type=note >}}
Der Server prüft, ob der Geräte-Port lauscht, bevor er den Tunnel öffnet. Ein Gerät kann außerdem mit `tunnel_allowed` in seiner `rport.conf` einschränken, welche Ziele Tunnel erreichen dürfen; ein Tunnel außerhalb dieser Liste wird mit "Tunnel destination is not allowed by client configuration." abgelehnt.

Ein Gerät, dessen `rport.conf` `accept_from_server = false` enthält, nimmt keine Tunnel vom Server an (siehe [was ein Gerät annimmt](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Verwenden Sie `procy forward`, um es zu erreichen.
{{< /hint >}}

## Verbinden {#connect}

Aktive Tunnel werden auf der Seite **Tunnel** und auf dem Tab **Tunnel** des Geräts aufgelistet, mit dem Server-Port, wer sich verbinden darf und wann sich der Tunnel schließt. Wählen Sie auf der Seite „Tunnel“ einen Tunnel aus, um **Mit *Gerät* verbinden** mit einem fertigen Befehl und einer Schaltfläche **Kopieren** zu sehen. Die Schaltfläche **Verbinden** (oder **Öffnen**) startet einen Client für Sie:

* **SSH**: fragt nach dem Benutzernamen auf dem Gerät und öffnet dann den SSH-Client Ihres Systems über einen `ssh://`-Link oder die Secure-Shell-Erweiterung für Chrome, wenn Sie diese eingeschaltet haben. Der angezeigte Befehl sieht so aus: `ssh -p 20417 <user>@usc1-1.connect.procy.sh`.
* **RDP**: lädt je nach Ihrer Einstellung eine `.rdp`-Datei für jeden RDP-Client herunter oder öffnet einen `rdp://`-Link.
* **VNC**: öffnet einen `vnc://`-Link in Ihrem VNC-Viewer.
* **HTTP / HTTPS**: öffnet die Seite in einem neuen Browser-Tab.

Legen Sie Ihre Standardwerte unter **Einstellungen → Profil** fest: den Standard-RDP-Benutzernamen, die bevorzugte Fensterbreite und -höhe, womit RDP-Verbindungen außerhalb des Browsers geöffnet werden, und **Secure-Shell-Erweiterung für Chrome verwenden**. Diese werden in Ihrem Browser gespeichert.

Der Host des Tunnels ist der Server, der die Verbindung des Geräts hält. Bei gehostetem Procy ist das ein regionaler Knoten wie `usc1-1.connect.procy.sh` mit den Ports 20000–30000; Ihre Firewall muss diese ausgehend erlauben (siehe [Netzwerkanforderungen](/docs/hosted/network-requirements/)). Verwenden Sie immer Host und Port, die der Tunnel anzeigt.

## Einen Tunnel schließen {#close-a-tunnel}

Klicken Sie auf der Seite „Tunnel“ neben dem Tunnel auf die Aktion zum Schließen oder im Menü des Tunnels auf dem Tab „Tunnel“ des Geräts auf **Löschen**. Offene Verbindungen durch den Tunnel werden getrennt.

Tunnel schließen sich auch, wenn ein Administrator die öffentlichen Ports einschränkt: von **Für alle offen** auf **Mit IP-Liste** schließt sich jeder Tunnel ohne Liste oder mit einem Eintrag, der weiter gefasst ist als erlaubt; auf **Aus** schließt sich jeder Tunnel. Ihre offenen Verbindungen enden mit ihnen. Die [Tunnelaktivität](/docs/remote-access/tunnel-activity/#why-a-connection-ended) zeigt eine solche Verbindung als "Geschlossen: Öffentliche Ports wurden eingeschränkt".

## Wenn sich das Gerät neu verbindet {#when-the-device-reconnects}

Ein Tunnel, der auf der Website, über die API oder mit `procy tunnel` geöffnet wurde, kommt zurück, wenn sich sein Gerät neu verbindet: nach einer Netzwerkunterbrechung, nach einem Neustart des Geräts oder des Servers und in einem Cluster auch, wenn das Gerät zu einem anderen Knoten zurückkehrt. Er behält seine ID, seinen Port, wenn dieser frei ist (sonst bekommt er einen anderen, sofern der Server den Port gewählt hatte), seine IP-Liste, seine Proxy- und Basic-Auth-Einstellungen und den Zeitpunkt, zu dem er geöffnet wurde.

Jeder wird erneut geprüft, als würde er jetzt geöffnet: die öffentlichen Ports Ihrer Organisation, genehmigte Zugriffsanfragen, `tunnel_allowed` und `accept_from_server` des Geräts und die erlaubten Ports des Servers. Ein Tunnel kommt nicht zurück, wenn:

* jemand ihn geschlossen hat;
* die öffentlichen Ports der Organisation ihn nicht mehr erlauben;
* seine Zeit unter **Schließen nach** abgelaufen ist. Er behält diese Zeit: Ein Tunnel, der für zwei Stunden geöffnet wurde, schließt sich zwei Stunden nach dem Öffnen, auch wenn das Gerät zwischendurch weg war;
* er für seine **Inaktivitätszeit** ungenutzt war. Die Zeit zählt ab der letzten Nutzung des Tunnels, die der Server vermerkt, wenn das Gerät geht, und alle paar Minuten, während der Tunnel genutzt wird; eine Neuverbindung setzt sie nicht zurück. Bei einem Tunnel, den ein Server der Version 0.41 oder älter vermerkt hat, der seine Nutzung nicht festhielt, zählt die Zeit ab dem Öffnen des Tunnels;
* er nicht so zurückkommen kann, wie er war: ein von Ihnen gewählter Port, der jetzt belegt ist (oder gar kein freier Port), ein Proxy oder eine Basic Auth, die der Server nicht einrichten kann;
* er in einer anderen Organisation geöffnet wurde, zum Beispiel bevor das Gerät verschoben wurde. Beim Verschieben eines Geräts werden seine offenen Tunnel nicht mitgenommen;
* die Prüfung von `tunnel_allowed` auf dem Gerät fehlschlägt oder nicht antwortet: Das Gerät prüft seine Tunnel nacheinander, und die, die nicht innerhalb von etwa 10 Sekunden nach der Neuverbindung beantwortet werden, kommen nicht zurück;
* die Version des Geräts nicht gelesen werden kann, etwa bei einem eigenen Build;
* in einem Cluster zwei Knoten unterschiedliche Kopien des Tunnels halten (eine andere IP-Liste, Authentifizierung oder ein anderes Ziel) und sich nicht feststellen lässt, welche neuer ist.

Ein Tunnel, der zurückkommt, während die Zugriffsanfragen des Geräts noch nicht geprüft werden können, wird zwei Minuten lang erneut versucht, und nicht mehr nach seiner Zeit unter **Schließen nach**; er wird erst aufgelistet, wenn er offen ist. Danach wird er aufgegeben.

Ein zurückkehrender Tunnel behält das Übertragungslimit seiner Organisation so, wie es ist: Liegt die Organisation über dem Übertragungsvolumen ihres Tarifs, kommt der Tunnel mit der gedrosselten Rate zurück, wie Tunnel, die offen geblieben sind.

In einem Cluster steht das Schließen eines Tunnels oder das Einschränken seiner IP-Liste in der Datenbank, bevor die Änderung beantwortet wird, damit es auch gilt, wenn der Knoten unmittelbar danach stoppt; ist die Datenbank in diesem Moment nicht erreichbar, wird die Änderung trotzdem vorgenommen und beantwortet und geschrieben, sobald die Datenbank wieder da ist.

Das Protokoll des Servers sagt, welcher Tunnel nicht zurückkam und warum. Das Gerät selbst verbindet sich in jedem Fall.

Kommt das Gerät über eine neue Verbindung zurück, bevor der Server bemerkt hat, dass die alte weg ist (eine kurze Netzwerkunterbrechung), schließt der Server zuerst die alte Verbindung und wartet bis zu etwa 3 Sekunden, bis ihre Tunnel gestoppt sind, damit sie auf denselben Ports zurückkommen.

Ein Tunnel mit Subdomain bekommt im Webserver eine eigene Route für diese Subdomain. Endet der Tunnel und lässt sich die Route nicht sofort entfernen, versucht der Server es im Hintergrund erneut und hält den Port des Tunnels gesperrt, bis die Route weg ist, damit die Subdomain nie zu einem anderen Gerät führt.

Der Host eines zurückgekehrten Tunnels ist der Knoten, der das Gerät jetzt hält: In einem Cluster mit einem Namen pro Knoten kann sich der Host ändern, während der Port bleibt. Verwenden Sie immer Host und Port, die der Tunnel anzeigt.

## Andere Hosts über ein Gerät erreichen {#reach-other-hosts-through-a-device}

Ein Gerät kann an andere Hosts in seinem Netzwerk weiterleiten, zum Beispiel an die Webseite eines Druckers, einen Switch oder einen Server ohne Procy-Client. Wählen Sie **Weiterleitung** als Dienst, wählen Sie unter **Weitergeleiteter Dienst** die Art (SSH, RDP, HTTP, ...), geben Sie **Ziel-IP / Hostname** so ein, wie das Gerät sie sieht (etwa `192.168.1.20`), und legen Sie den **Geräte-Port** fest.

Das Gerät muss dieses Ziel erreichen dürfen. Standardmäßig darf es jede Adresse erreichen; sein Administrator kann das mit `tunnel_allowed` in `rport.conf` einschränken, zum Beispiel `tunnel_allowed = ['127.0.0.0/8']`, um nur Tunnel zum Gerät selbst zu erlauben. Ein Eintrag nur mit Port, etwa `':22'`, erlaubt diesen Port auf dem Gerät selbst; um ihn auf jedem Host zu erlauben, den das Gerät erreicht, schreiben Sie `'0.0.0.0/0:22'`. Clients bis Version 0.30.1 verstanden `':22'` als Port 22 auf jedem Host. Weitere Beispiele finden Sie in `rport.example.conf`.

## Tunnel über die API verwalten {#manage-tunnels-through-the-api}

Alles oben Beschriebene steht auch über die API zur Verfügung. Die Beispiele verwenden ein [API-Token](/docs/api-and-cli/api-authentication/) und gehostetes Procy; für Ihren eigenen Server ersetzen Sie `procy.sh` durch dessen Adresse.

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

### Tunnel auflisten {#list-tunnels}

Alle aktiven Tunnel, die Sie sehen können:

```shell
curl -s -u "$CREDS" "$PROCY/tunnels" | jq
```

Die Tunnel eines Geräts sind Teil der Gerätedetails:

```shell
CLIENT_ID=2ba9174e-640e-4694-ad35-34a2d6f3986b
curl -s -u "$CREDS" "$PROCY/clients/$CLIENT_ID" | jq '.data.tunnels'
```

### Einen Tunnel anlegen {#create-a-tunnel}

`PUT /clients/{client_id}/tunnels` mit den Einstellungen als Abfrageparameter:

```shell
curl -s -u "$CREDS" -X PUT -G "$PROCY/clients/$CLIENT_ID/tunnels" \
  -d remote=22 \
  -d scheme=ssh \
  -d acl=203.0.113.7 \
  -d idle-timeout-minutes=15 | jq
```

*`-G` sorgt dafür, dass curl die `-d`-Paare an die URL anhängt.*

Die Antwort enthält den neuen Tunnel:

```json
{
  "data": {
    "id": "1",
    "lhost": "0.0.0.0",
    "lport": "20417",
    "rhost": "0.0.0.0",
    "rport": "22",
    "lport_random": true,
    "scheme": "ssh",
    "acl": "203.0.113.7",
    "idle_timeout_minutes": 15,
    "tunnel_host": "usc1-1.connect.procy.sh"
  }
}
```

Verbinden Sie sich mit `tunnel_host` (oder, wenn das leer ist, mit der Adresse Ihres Servers) auf Port `lport`.

Parameter:

`remote` (erforderlich)
: Der Geräte-Port, etwa `22`, oder `<host>:<port>`, um über das Gerät an einen anderen Host weiterzuleiten, etwa `192.168.1.20:80`.

`local`
: Der Server-Port. Lassen Sie ihn weg, um einen zufälligen freien Port zu bekommen. Er muss innerhalb von `used_ports` des Servers liegen (Standard `20000-30000`) und darf nicht in `excluded_ports` stehen.

`scheme`
: Was der Tunnel überträgt: `ssh`, `rdp`, `vnc`, `http`, `https` oder ein anderes URI-Schema mit bis zu 15 Zeichen. Wird verwendet, um Links zu bilden und den Browser-Proxy auszuwählen.

`protocol`
: `tcp` (Standard), `udp` oder `tcp+udp`.

`acl`
: Kommagetrennte IPv4-Adressen oder CIDR-Bereiche, die sich verbinden dürfen, etwa `203.0.113.7,198.51.100.0/24`. Lassen Sie es weg, um jeden zuzulassen.

`idle-timeout-minutes`
: Schließt den Tunnel nach so vielen ungenutzten Minuten. Standard 5, höchstens eine Woche (10080).

`skip-idle-timeout`
: `1` hält den Tunnel auch ungenutzt offen. Kombinieren Sie es nicht mit `idle-timeout-minutes`.

`auto-close`
: Schließt den Tunnel nach einer festen Zeit, als Dauer wie `90m` oder `2h30m` (höchstens 31 Tage).

`check_port`
: `0` überspringt die Prüfung, ob der Geräte-Port lauscht (nur TCP; standardmäßig eingeschaltet).

`name`
: Eine Bezeichnung für den Tunnel.

`http_proxy`, `host_header`, `auth_user`, `auth_password`
: Der integrierte Browser-Proxy auf selbst gehosteten Servern; siehe [den Reverse Proxy unten](#reverse-proxy-for-web-pages).

Fehler kommen mit einem Code zurück, auf den Sie prüfen können, zum Beispiel `ERR_CODE_TUNNEL_TO_PORT_EXIST` (ein Tunnel zu diesem Port mit derselben Zugriffsliste besteht bereits), `ERR_CODE_REMOTE_PORT_NOT_OPEN` (auf dem Geräte-Port lauscht nichts), `ERR_CODE_LOCAL_PORT_IN_USE` und `ERR_CODE_INVALID_ACL`. Bei gehostetem Procy erhält eine Organisation, die ihr [hartes Übertragungslimit](/docs/hosted/billing-and-usage/#when-you-reach-the-transfer-allowance) erreicht hat, für neue Tunnel `403` mit `ERR_CODE_TRANSFER_LIMIT`.

Erlauben die [öffentlichen Ports](#public-ports-in-your-organization) Ihrer Organisation den Tunnel nicht, kommt die Antwort, bevor das Gerät überhaupt gefragt wird:

| Code | HTTP | Meldung |
| --- | --- | --- |
| `ERR_CODE_PUBLIC_PORTS_OFF` | 403 | Public ports are off in this organization. Connect with procy forward instead: procy forward DEVICE PORT. |
| `ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED` | 400 | This organization allows public ports only with an IP list. Add the addresses that may connect. |
| `ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE` | 400 | *entry* is wider than this organization allows (at most /8 for IPv4, /32 for IPv6). |
| `ERR_CODE_PUBLIC_PORTS_UNKNOWN` | 503 | The server couldn't check this organization's public ports setting. Try again in a minute. |

`ERR_CODE_PUBLIC_PORTS_UNKNOWN` bedeutet, dass der Server die Einstellung nicht lesen konnte. Er öffnet dann keinen neuen Port und schließt keinen offenen. Ein Gerät, das vom Server hergestellte Verbindungen ablehnt, antwortet mit `409` und `ERR_CODE_DEVICE_REFUSES_SERVER`: "NAME doesn't accept connections made by the Procy server (its [connections] accept_from_server setting)."

### Ändern, wer sich verbinden darf {#change-who-may-connect}

Ersetzen Sie die Zugriffsliste eines laufenden Tunnels:

```shell
curl -s -u "$CREDS" -X PUT "$PROCY/clients/$CLIENT_ID/tunnels/1/acl" \
  -H 'Content-Type: application/json' \
  --data-raw '{"acl": "203.0.113.7,198.51.100.0/24"}'
```

Offene Verbindungen von einer Adresse, die die neue Liste nicht erlaubt, enden sofort; die von erlaubten Adressen laufen weiter. Die Tunnelaktivität zeigt jede beendete als "Beendet: nicht mehr in der IP-Liste des Tunnels". Über den Browser-Proxy enden auch offene Seiten und WebSockets von einer solchen Adresse. Eine ungültige Liste ändert nichts, ebenso wenig eine, die die öffentlichen Ports Ihrer Organisation nicht erlauben: Die Antwort ist dann der Code aus der Tabelle oben.

### Einen Tunnel über die API schließen {#close-a-tunnel-through-the-api}

```shell
curl -s -u "$CREDS" -X DELETE "$PROCY/clients/$CLIENT_ID/tunnels/1"
```

Fügen Sie `?force=1` hinzu, um ihn auch bei offenen Verbindungen zu schließen.

### Gespeicherte Tunnel {#stored-tunnels}

Gespeicherte Tunnel sind gespeicherte Tunneleinstellungen pro Gerät: `GET`, `POST`, `PUT` und `DELETE` auf `/clients/{client_id}/stored-tunnels`. Siehe die [API-Referenz](/docs/api/).

Das Speichern eines Tunnels, den die öffentlichen Ports Ihrer Organisation nicht starten würden, wird mit demselben Code abgelehnt wie das Starten. Gespeicherte Tunnel von vor einer Änderung bleiben; die Weboberfläche kennzeichnet die, die nicht starten können, zum Beispiel mit "Kann nicht starten, solange öffentliche Ports ausgeschaltet sind".

## Tunnel, die das Gerät selbst öffnet {#tunnels-the-device-opens-itself}

Ein Gerät kann auch beim Start Tunnel öffnen, aufgeführt als `remotes` in seiner `rport.conf`:

```toml
[client]
  remotes = ['22', '3389:3389']
```

`'22'` stellt Port 22 des Geräts auf einem zufälligen Server-Port bereit; `'2222:22'` verwendet Server-Port 2222. Diese Tunnel bleiben bestehen, solange das Gerät verbunden ist, und halten die ganze Zeit einen Port offen; verwenden Sie daher bevorzugt [On-Demand-Tunnel](/docs/remote-access/on-demand-tunnels/), sofern Sie keinen festen Port brauchen.

Die eigenen Tunnel des Geräts folgen wie alle anderen den öffentlichen Ports Ihrer Organisation. Ein Tunnel, den die Einstellung nicht erlaubt, wird nicht geöffnet; das Gerät verbindet sich trotzdem, und alles andere funktioniert: Befehle, Skripte, Terminals und `procy forward`. Das gilt auch für ältere Clients. Ein Gerät mit `accept_from_server = false` öffnet keine eigenen Tunnel: Es protokolliert `remotes are ignored: [connections] accept_from_server = false` und verbindet sich ohne sie.

## Reverse Proxy für Webseiten {#reverse-proxy-for-web-pages}

**Nur selbst gehostet.** Ein selbst gehosteter Server kann seinen eigenen HTTPS-Reverse-Proxy vor einen Tunnel schalten, sodass Sie die Weboberfläche eines Geräts (Router, Switch, NAS) mit dem gültigen Zertifikat des Servers statt mit dem selbst signierten des Geräts öffnen, optional hinter Benutzername und Passwort. Derselbe Proxy liefert [noVNC](/docs/remote-access/novnc-proxy/) und [RDP im Browser](/docs/remote-access/rdp-proxy/) aus. Bei gehostetem Procy steht er nicht zur Verfügung; die Weboberfläche blendet die Option aus, wenn der Server sie nicht anbietet.

{{< mermaid class="text-center">}}
flowchart LR
  0[Ihr Browser] --> 1[HTTPS-Proxy auf dem Server] --> 2[Tunnel] --> 3[Procy-Client] --> 4[Webserver]
{{< /mermaid >}}

Aktivieren Sie ihn mit einem Zertifikat und Schlüssel im Abschnitt `[server]` von `rportd.conf` und starten Sie dann `rportd` neu:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
```

Das Zertifikat muss zu dem Hostnamen passen, mit dem Sie Tunnel öffnen; erreichen Sie den Server daher über seinen Namen, nicht über seine IP-Adresse. Betreiben Sie die API unter demselben Namen, können Sie dasselbe Zertifikat verwenden. Sie können den Server auch mit `tunnel_enable_acme` selbst ein Zertifikat beziehen lassen (siehe [das integrierte ACME](/docs/self-hosting/securing-rportd-with-https/#use-the-built-in-acme)).

Ist der Proxy aktiviert, zeigt das Tunnelformular für HTTP und HTTPS **Im Browser über den integrierten HTTP-Proxy öffnen**. Über die API fügen Sie `http_proxy=1` hinzu:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=192.168.1.1:443 \
  -d scheme=https \
  -d acl=203.0.113.7 \
  -d http_proxy=1 \
  -d host_header=router.lan \
  -d auth_user=admin \
  -d auth_password='<password>' | jq
```

* Der Proxy lauscht auf dem Server-Port des Tunnels; der eigentliche Tunnel dahinter ist nur an localhost gebunden. Die Zugriffsliste gilt für den Proxy.
* `host_header` ersetzt den an das Gerät gesendeten `Host`-Header, für Webserver, die einen bestimmten Namen brauchen. Standardmäßig wird der Header Ihres Browsers weitergegeben.
* `auth_user` und `auth_password` (beide oder keines) schalten HTTP-Basic-Authentifizierung vor die Seite.

Öffnen Sie `https://procy.example.com:<lport>/` oder, wenn der Server [Subdomains](/docs/remote-access/tunnels-on-subdomains/) verwendet, die `tunnel_url` aus der Antwort.
