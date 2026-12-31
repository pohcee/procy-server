---
title: "Direktverbindungen"
weight: 28
slug: direct-connections
source_hash: 7f408a1c67f4037f15a0c71d9ce72e712eb020ce89e7d3ef0bf5ff9a3f146739
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Direktverbindungen brauchen Version 0.52.0 oder neuer des Procy-Clients.
{{< /hint >}}

Diese Seite richtet sich an die IT- und Netzwerkadministratoren eines Standorts, an dem eine Webanwendung
Direktverbindungen nutzt. Sie erklärt, was das ist, was die Firewall durchlassen muss und was damit geöffnet wird.

## Wozu sie dienen {#what-they-are-for}

Manche Webanwendungen zeigen oder laden Daten, die auf einem Computer an Ihrem Standort liegen: dem **Gerät**. Ohne
Direktverbindung nehmen diese Daten den Umweg über einen Server im Internet. Mit ihr tauschen der Browser einer Person und
das Gerät sie direkt miteinander aus, durchgehend verschlüsselt. Sind beide im selben Netzwerk, bleiben die Daten darin.
Der Browser fragt die Person dann eventuell einmal, ob die Seite auf Geräte im lokalen Netzwerk zugreifen darf.

Procy ist die Software auf dem Gerät, die das möglich macht. Sein Server macht Browser und Gerät nur miteinander bekannt:
Er gibt eine kurze Anfrage und deren Antwort weiter. **Die Daten selbst laufen nie über Procy.**

Wenn sich die beiden nicht direkt erreichen, kommt keine Direktverbindung zustande, und der Browser erfährt das nach
10 bis 12 Sekunden. Die Anwendung nutzt dann ihren anderen Weg, falls sie einen hat. Fragen Sie ihren Anbieter danach.

## Müssen Sie etwas ändern? {#do-you-need-to-change-anything}

Oft nicht. Browser und Gerät fragen beide einen Server im Internet nach ihrer Außenadresse (das heißt STUN) und schicken
einander dann Pakete von innen nach außen. Die meisten Router lassen die Antworten herein, es muss also nichts geöffnet werden.

Das funktioniert nicht, wenn der Router oder die Firewall **für jedes Ziel einen anderen Außenport** verwendet (auch
symmetrisches NAT genannt), was in Firmennetzwerken häufig ist. Leiten Sie dann einen Port an das Gerät weiter, wie unten
beschrieben.

## Was die Firewall durchlassen muss {#what-the-firewall-must-let-through}

**Ausgehend**, vom Gerät und von den Browsern:

| Von | Ziel | Port | Zweck |
| --- | --- | --- | --- |
| Gerät | `connect.procy.sh` | TCP 80 oder 443 | Die Verbindung des Geräts zu Procy, siehe [Netzwerkanforderungen](/docs/hosted/network-requirements/#devices-the-procy-client) |
| Browser | `procy.sh` | TCP 443 | Das Bekanntmachen |
| Gerät und Browser | die STUN-Server in den Einstellungen des Geräts | UDP, meist 3478 | Die Außenadresse erfahren |
| Gerät und Browser | beliebig | UDP, jeder Port | Die Direktverbindung selbst |

**Eingehend**, nur wenn Sie einen Port weiterleiten:

| Regel | Wert |
| --- | --- |
| Protokoll | UDP |
| Außenport | ein Port Ihrer Wahl, zum Beispiel 7651 |
| Weiterleiten an | die Innenadresse des Geräts, seinen `udp_port` |
| Erlaubte Quellen | jede Adresse: Die Browser können überall sein |

- Auch die eigene Firewall des Geräts muss den Port hereinlassen, siehe die [Beispiele](#examples).
- Die Regel muss auch für das gelten, was das Gerät von diesem Port aus **sendet**: Es muss das Netzwerk mit derselben
  Außenadresse und demselben Außenport verlassen, die weitergeleitet werden. Die meisten Router tun das bei einem
  weitergeleiteten Port von selbst. An einem Standort mit mehreren Außenadressen müssen Sie es eventuell ausdrücklich
  einstellen, als Regel für ausgehendes NAT (Quell-NAT) für diesen Port.
- Über IPv6 wird nichts weitergeleitet. Wenn Ihre Firewall eingehendes IPv6 sperrt, können Sie denselben UDP-Port zum Gerät
  öffnen.

## Was der offene Port zugänglich macht {#what-the-open-port-exposes}

- **Er antwortet nur auf angekündigte Verbindungen.** Eine Verbindung muss zuerst über Procy angekündigt werden, mit einem
  Ausweis, den die Anwendung für einen Browser und dieses eine Gerät signiert hat und der nach Minuten abläuft. Alles
  andere, was am Port ankommt, erhält gar keine Antwort. Ein Portscan kann also nicht erkennen, dass dort etwas ist.
- **Er führt nur zu einem Programm.** Die Einstellungen des Geräts nennen das eine lokale Programm, das Browser erreichen.
  Weder ein Browser noch der Ausweis der Anwendung noch der Server von Procy kann ein anderes Programm, einen anderen Port
  oder einen anderen Computer wählen.
- **Er gibt keinen Wartungszugang.** Der Fernzugriff auf das Gerät mit Procy nutzt eine andere Verbindung, die das Gerät von
  innen aufbaut. Direktverbindungen laufen als eigener Prozess.
- **Alles ist verschlüsselt** zwischen Browser und Gerät, und jeder prüft den Schlüssel des anderen.
- **Protokolle** enthalten keine Adressen von Browsern, keine Ausweise und nichts von den Daten.

Was eine Person sehen oder tun darf, entscheidet die Anwendung, genau wie ohne Direktverbindung.

## Die Einstellungen {#the-settings}

Sie stehen im Abschnitt `[direct]` der Konfigurationsdatei des Clients: `/etc/rport/rport.conf` unter Linux,
`C:\Program Files\rport\rport.conf` unter Windows. `target`, `keys` und `stun` erhalten Sie vom Anbieter der Anwendung.

| Einstellung | Voreinstellung | Wirkung |
| --- | --- | --- |
| `enabled` | `false` | Schaltet Direktverbindungen ein |
| `target` | keine, erforderlich | Das Programm auf dem Gerät, das Browser erreichen. Eine Adresse auf dem Gerät selbst, zum Beispiel `127.0.0.1:8090` |
| `keys` | keine, erforderlich | Die öffentlichen Schlüssel der Anwendung, als `'ID:KEY'`. Ohne einen damit signierten Ausweis lässt das Gerät niemanden herein |
| `stun` | keine | Server, die dem Gerät seine Außenadresse nennen, als `'NAME:PORT'` |
| `udp_port` | ein beliebiger freier Port | Der Port des Geräts, an den Sie weiterleiten. Nicht gesetzt: Es muss nichts weitergeleitet werden |
| `outside_port` | wie `udp_port` | Der weitergeleitete Außenport, falls er ein anderer ist |
| `outside_addresses` | was der STUN-Server sieht | Ihre Außenadressen, von denen der Port weitergeleitet wird |
| `program_group` | keine | Die Gruppe, in der das Programm läuft, siehe [unten](#the-programs-access). Unter Windows auch ein Benutzer |
| `max_browsers` | `16` | Wie viele Browser höchstens gleichzeitig verbunden sind |
| `idle` | `'15m'` | Wie lange eine ungenutzte Verbindung offen bleibt |
| `listen` | `'127.0.0.1:7650'` | Wo Programme auf dem Gerät nach Verbindungen fragen. Nur eine Adresse auf dem Gerät selbst |
| `dir` | der Ordner `direct` in `data_dir` | Enthält den Schlüssel des Geräts und `program.json`, die dem Programm Adresse und Geheimnis nennt |

Starten Sie den Client nach einer Änderung neu. Ein Fehler im Abschnitt schaltet Direktverbindungen aus, und im Protokoll
des Clients steht, was falsch ist. Alles andere funktioniert weiter.

**Mehrere Außenadressen oder Internetleitungen:** Führen Sie in `outside_addresses` jede Adresse auf, von der der Port
weitergeleitet wird. Sonst nennt das Gerät nur die, über die es selbst hinausgeht, und das kann eine andere als die
weitergeleitete sein.

### Der Zugriff des Programms {#the-programs-access}

Das Programm auf dem Gerät liest seine Adresse und sein Geheimnis aus `program.json`. Administratoren können die Datei lesen.
Ein Programm, das als anderer Benutzer läuft, erhält mit `program_group` Zugriff. Unter Linux ist der eigene Ordner des
Clients für andere gesperrt. Geben Sie den Dateien daher einen eigenen Ordner, hier für ein Programm in der Gruppe
`example-app`:

```sh
sudo usermod -aG example-app rport
sudo install -d -o rport -g example-app -m 750 /var/lib/procy-direct
```

```toml
  dir = '/var/lib/procy-direct'
  program_group = 'example-app'
```

## Beispiele {#examples}

### Linux {#linux}

In `/etc/rport/rport.conf`:

```toml
[direct]
  enabled = true
  target = '127.0.0.1:8090'
  keys = ['2026-a:11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo']
  stun = ['stun.example.com:3478']
  udp_port = 7651
  outside_addresses = ['203.0.113.10']
```

Öffnen Sie dann den Port auf dem Gerät und starten Sie den Client neu:

```sh
sudo ufw allow 7651/udp                                                         # Ubuntu, Debian with ufw
sudo firewall-cmd --permanent --add-port=7651/udp && sudo firewall-cmd --reload # Red Hat and others with firewalld
sudo systemctl restart rport
```

### Windows {#windows}

Derselbe Abschnitt kommt in `C:\Program Files\rport\rport.conf`. Dann in PowerShell als Administrator:

```powershell
New-NetFirewallRule -DisplayName 'Direct connections' -Direction Inbound -Action Allow `
  -Protocol UDP -LocalPort 7651 -Program 'C:\Program Files\rport\rport.exe'
Restart-Service rport
```

### Zwei Geräte hinter einem Router {#two-devices-behind-one-router}

Jedes Gerät braucht einen eigenen Außenport. Der Port auf dem Gerät kann derselbe sein:

| Außen | Weitergeleitet an | Einstellungen dieses Geräts |
| --- | --- | --- |
| `203.0.113.10`, UDP 7651 | `10.1.0.2`, UDP 7651 | `udp_port = 7651` |
| `203.0.113.10`, UDP 7652 | `10.1.0.3`, UDP 7651 | `udp_port = 7651` und `outside_port = 7652` |

Die Anwendung bestimmt, welches Gerät ein Browser erreichen soll. Eine Seite kann mit mehreren zugleich verbunden sein.

## Prüfen, ob es funktioniert {#check-that-it-works}

**1. Der Client.** Nach einem Neustart hat sein Protokoll (`/var/log/rport/rport.log`, `C:\Program Files\rport\rport.log`)
eine Zeile mit `direct:` und `msg=ready`. Steht dort `Direct connections are off`, steht der Grund daneben.

**2. Der weitergeleitete Port.** Ein Portscanner kann ihn nicht prüfen, weil der Port nicht antwortet. Sehen Sie
stattdessen auf dem Gerät nach, ob Pakete ankommen. Unter Linux:

```sh
sudo tcpdump -n -i any udp port 7651
```

Schicken Sie dann etwas von **außerhalb** Ihres Netzwerks, zum Beispiel von einem Linux-Computer:

```sh
echo test | nc -u -w1 203.0.113.10 7651
```

Das Paket muss am Gerät erscheinen. Eine Antwort kommt nicht, und das ist richtig so.

**3. Eine Verbindung.** Öffnen Sie die Anwendung von außerhalb Ihres Netzwerks und benutzen Sie sie. Zeigen Sie dann die
Verbindungen auf dem Gerät an:

```sh
S=$(sudo sed -n 's/.*"secret": *"\([^"]*\)".*/\1/p' /var/lib/rport/direct/program.json) # or in your dir
curl -s -H "Authorization: Bearer $S" http://127.0.0.1:7650/v1/connections
```

Eine Verbindung mit `links` über 0 ist offen. Auch die in der letzten Stunde beendeten werden aufgeführt.

| Was Sie sehen | Wahrscheinlicher Grund |
| --- | --- |
| Keine Zeile mit `msg=ready` | `enabled` ist nicht `true`, oder der Client ist älter als 0.52.0 |
| Das Testpaket kommt nicht an | Die Weiterleitungsregel oder eine Firewall vor dem Gerät |
| Das Paket kommt an, aber es gibt keine Verbindung | Die eigene Firewall des Geräts, ein falscher `outside_port` oder falsche `outside_addresses` oder eine fehlende Regel für ausgehende Pakete |
| Es funktioniert nur von manchen Orten aus | Das andere Netzwerk sperrt UDP. Dort nutzt die Anwendung ihren anderen Weg |

## Für Entwickler einer Anwendung {#for-developers-of-an-application}

Die Anwendung signiert die Ausweise, und ihre Seiten verwenden ein kleines JavaScript-Modul. Das Protokoll, das Modul und
das Format der Ausweise sind
[beim Quellcode](https://github.com/pohcee/procy-server/blob/main/share/direct/PROTOCOL.md) beschrieben. Ein Administrator
der Procy-Organisation legt die Schlüssel der Anwendung und die Adressen ihrer Seiten über die
[API](https://procy.sh/docs/api/) fest: `PUT /organization/direct`.
