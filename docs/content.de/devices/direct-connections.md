---
title: "Direkte Verbindungen"
weight: 28
slug: direct-connections
source_hash: e7194d025a1698c20ca2c356967d3de3e4633b0b9b42448948d4ebbe0f36e04d
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Direkte Verbindungen brauchen Version 0.52.0 oder neuer des Procy-Clients auf dem Gerät. `procy` auf Ihrem Computer
braucht Version 1.17.0. Version 0.53.0 des Clients und 1.18.0 von `procy` sind schneller, und mit diesem Client können die Daten
von Webseiten über Procy laufen, wenn es keinen direkten Weg gibt.
{{< /hint >}}

Bei einer direkten Verbindung laufen die Daten direkt zwischen ihren beiden Enden, vom einen zum anderen verschlüsselt. Man nennt
das auch Punkt-zu-Punkt. Procy macht die beiden nur miteinander bekannt: Es gibt eine kurze Anfrage und deren Antwort weiter.
**Die Daten selbst laufen nicht über Procy.** Sind beide Enden im selben Netzwerk, verlassen sie dieses Netzwerk nicht,
und die Geschwindigkeit der Internetleitung spielt keine Rolle. Siehe [wann direkt schneller ist](#how-fast-it-is).

Diese Seite richtet sich an die Administratoren einer Organisation in Procy und an die Personen, die das Netzwerk eines Standorts
betreuen. Diese finden, was sie brauchen, unter [Was das Netzwerk erlauben muss](#what-the-network-must-allow).

## Was direkt laufen kann {#what-can-go-directly}

| Verbindung | Wo Sie es wählen | Wenn es keinen direkten Weg gibt |
| --- | --- | --- |
| [Zwischen zwei Geräten](/docs/remote-access/tunnels-between-devices/) | im Tunnel oder im [Geräteprofil](/docs/devices/device-profiles/#tunnels), aus dem er stammt | nach Ihrer Wahl: über Procy oder gar nicht |
| [Von einem Computer mit `procy`](/docs/remote-access/connecting-with-procy/#straight-to-the-device) | für die Organisation oder im Befehl | nach Ihrer Wahl, wie oben |
| [Von Webseiten](#tunnels-from-web-pages) Ihrer eigenen Anwendung zu einem Programm auf einem Gerät | im Tunnel; die Anwendung kann weniger erlauben | nach Ihrer Wahl, wie oben |

Es gibt drei Möglichkeiten:

| Auswahl | In der API | Was sie bewirkt |
| --- | --- | --- |
| **Über den Procy-Server** | `relay` | Wie bisher. Funktioniert in jedem Netzwerk, in dem die Geräte Procy erreichen. Das ist die Voreinstellung. |
| **Direkt, wenn möglich** | `direct_first` | Direkt, wo die Netzwerke es erlauben, sonst über den Procy-Server. |
| **Nur direkt** | `direct` | Nie über den Procy-Server. Wo die Netzwerke keine direkte Verbindung erlauben, gibt es keine. |

Mit **Direkt, wenn möglich** wartet die erste Verbindung eventuell bis zu 4 Sekunden, während sie es versucht. Wurde das Gerät zuletzt nicht direkt erreicht,
wartet sie nur eine Sekunde, und der Versuch läuft im Hintergrund weiter. Siehe
[welche Geräte sich direkt verbinden können](#which-devices-can-connect-directly).

In jedem Fall sind die Daten von einem Ende bis zum anderen verschlüsselt: Der Procy-Server gibt weiter, was er nicht lesen kann.

Mit `procy` können diese direkt laufen: `ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` und `connect`.

Auf dem Procy-Server bleiben: öffentliche Ports, da sie Ports dieses Servers sind; die Seiten der Website für Terminal,
Remotedesktop und Dateien; und `procy mount`, weil sich der Server dafür beim Gerät anmeldet.

**All das stellen Sie in Procy ein, nichts auf den Geräten.** Änderungen erreichen ein verbundenes Gerät innerhalb von Sekunden,
ohne Neustart.

## Was das Netzwerk erlauben muss {#what-the-network-must-allow}

Oft muss nichts geändert werden. Beide Enden fragen einen Server im Internet nach ihrer Außenadresse (das heißt STUN) und
schicken einander dann Pakete von innen nach außen. Die meisten Router lassen die Antworten herein.

**Ausgehend**, aus dem Netzwerk jedes Endes:

| Von | Ziel | Port | Zweck |
| --- | --- | --- | --- |
| Gerät | `connect.procy.sh` | TCP 80 oder 443 | Die Verbindung des Geräts zu Procy, siehe [Netzwerkanforderungen](/docs/hosted/network-requirements/#devices-the-procy-client) |
| Computer und Browser | `procy.sh` | TCP 443 | Das Bekanntmachen |
| Alle | `us-central1.connect.procy.sh`, `us-east1.connect.procy.sh` | UDP 3478 | Die Außenadresse erfahren (STUN) |
| Alle | beliebig | UDP, jeder Port | Die direkte Verbindung selbst |

Das sind die Namen des gehosteten Procy. Für Ihren eigenen Server verwenden Sie die Namen in seinen
[Einstellungen](#on-your-own-server). Die festen Adressen stehen unter
[Netzwerkanforderungen](/docs/hosted/network-requirements/#if-your-firewall-allows-ip-addresses-only).

**Eingehend** nichts, außer die Router sind zu streng. Manche Router und Firewalls verwenden für jedes Ziel einen anderen
Außenport (symmetrisches NAT), was in Firmennetzwerken häufig ist. Haben beide Enden einen solchen Router, oder hat ihn eines
und lässt das andere nur bekannte Absender herein, finden sie einander nicht. Leiten Sie dann
[einen UDP-Port](#forward-a-port) an das Gerät weiter.

### Einen Port weiterleiten {#forward-a-port}

Ein UDP-Port genügt für alle direkten Verbindungen eines Geräts, jeder Art. Die Regel auf dem Router oder der Firewall:

| Regel | Wert |
| --- | --- |
| Protokoll | UDP |
| Außenport | ein Port Ihrer Wahl, zum Beispiel 7651 |
| Weiterleiten an | die Innenadresse des Geräts und einen dort freien UDP-Port, zum Beispiel 7651 |
| Erlaubte Quellen | jede Adresse, wenn Personen oder Browser überall sein können; sonst die Adressen der anderen Enden |

Teilen Sie es dann Procy mit: Öffnen Sie die Seite des Geräts, Tab **Tunnel**, Karte **Direkte Verbindungen**, und wählen Sie
**Einrichten** neben **Weitergeleiteter UDP-Port**.

- **UDP-Port des Geräts**: der, zu dem die Regel führt.
- **Port außen**: nur, wenn es ein anderer ist.
- **Öffentliche Adressen des Standorts**: meist leer, da Procy die Adresse selbst findet. Hat der Standort mehrere
  Internetleitungen oder Außenadressen, geben Sie die ein, von denen der Port weitergeleitet wird.

Das Speichern beendet die offenen direkten Verbindungen des Geräts; neue verwenden den Port.

Achten Sie auf der Seite des Netzwerks auf diese drei Punkte:

- **Geben Sie dem Gerät eine feste Adresse** in seinem Netzwerk, sonst führt die Regel eines Tages woandershin.
- **Die eigene Firewall des Geräts** muss den Port ebenfalls hereinlassen:

  ```sh
  sudo ufw allow 7651/udp                                                         # Ubuntu, Debian with ufw
  sudo firewall-cmd --permanent --add-port=7651/udp && sudo firewall-cmd --reload # Red Hat and others with firewalld
  ```

  Unter Windows in PowerShell als Administrator:

  ```powershell
  New-NetFirewallRule -DisplayName 'Procy direct connections' -Direction Inbound -Action Allow `
    -Protocol UDP -LocalPort 7651 -Program 'C:\Program Files\rport\rport.exe'
  ```

- **Was das Gerät von diesem Port aus sendet**, muss das Netzwerk mit derselben Außenadresse und demselben Außenport verlassen,
  die weitergeleitet werden. Die meisten Router tun das von selbst. An einem Standort mit mehreren Außenadressen müssen Sie
  eventuell eine Regel für ausgehendes NAT (Quell-NAT) für den Port hinzufügen.

Über IPv6 wird nichts weitergeleitet. Wenn Ihre Firewall eingehendes IPv6 sperrt, können Sie denselben UDP-Port zum Gerät
öffnen.

### Mehrere Geräte hinter einem Router {#several-devices-behind-one-router}

Jedes Gerät braucht einen eigenen Außenport. Der Port auf dem Gerät kann derselbe sein:

| Außen | Weitergeleitet an | In Procy, für dieses Gerät |
| --- | --- | --- |
| `203.0.113.10`, UDP 7651 | `10.1.0.2`, UDP 7651 | UDP-Port 7651 |
| `203.0.113.10`, UDP 7652 | `10.1.0.3`, UDP 7651 | UDP-Port 7651, Port außen 7652 |

### Was der offene Port zugänglich macht {#what-the-open-port-exposes}

- **Er antwortet nur auf angekündigte Verbindungen.** Jede muss zuerst über Procy angekündigt werden, und Procy prüft, wer fragt.
  Alles andere, was am Port ankommt, erhält gar keine Antwort. Ein Portscan kann also nicht erkennen, dass dort etwas ist.
- **Er führt nur zu dem, was in Procy eingestellt ist.** Eine Webseite erreicht ein Programm, ein Tunnel zwischen Geräten sein
  eines Ziel und eine Person, was ihr Zugriff erlaubt. Das Gerät prüft zusätzlich, was seine eigenen Einstellungen ablehnen.
- **Der gesamte Datenverkehr ist verschlüsselt** zwischen den beiden Enden, und jedes prüft den Schlüssel des anderen.
- **Er ist kein Weg zur Wartung.** Über den Port kann sich niemand am Gerät oder bei Procy anmelden. Die Verbindung, die Procy
  selbst für das Gerät nutzt, ist eine andere, die das Gerät von innen aufbaut.
- **Protokolle** enthalten keine Außenadressen, keine Tokens und nichts von den Daten.

## Zwischen Geräten {#between-devices}

Legen Sie einen [Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices) an oder
bearbeiten Sie einen, und wählen Sie unter **Weg der Daten** **Direkt, wenn möglich** oder **Nur direkt**. In einem Geräteprofil
steht die Auswahl im Formular des Tunnels und gilt für den Tunnel jedes Geräts. Beide Geräte brauchen den Procy-Client 0.52.0;
mit einem älteren läuft **Direkt, wenn möglich** über den Procy-Server, und bei **Nur direkt** wird angezeigt, dass das Gerät ein
Update braucht.

Alles andere bleibt, wie es ist: die erlaubten Quellen, die Schlüssel der Geräte, Failover, Grenzen und Aktivität. Die beiden
Geräte halten außerdem ihre verschlüsselte Verbindung über Procy offen, solange die direkte genutzt wird. Sie überträgt dann keine
Daten, aber wenn sie endet, zum Beispiel weil Sie den Tunnel ausschalten, endet auch die direkte Verbindung.

## Personen mit procy {#people-with-procy}

Unter **Einstellungen → Organisation → Direkte Verbindungen** legt **Verbindungen von Personen** fest, wie `procy` verbindet,
wenn ein Befehl nichts anderes sagt. Siehe [Direkt zum Gerät](/docs/remote-access/connecting-with-procy/#straight-to-the-device).

## Tunnel von Webseiten {#tunnels-from-web-pages}

Manche Webanwendungen zeigen oder laden Daten, die auf einem Computer an einem Standort liegen. Normalerweise nehmen diese Daten
den Umweg über einen Server im Internet. Mit einem Tunnel von Webseiten tauschen die Seiten der Anwendung im Browser einer Person
sie direkt mit einem Programm auf dem Gerät aus. Im Browser muss nichts installiert werden; er fragt die Person eventuell einmal,
ob die Seite auf Geräte im lokalen Netzwerk zugreifen darf.

Sie müssen in Procy **Administrator** sein, und die Anwendung muss es [unterstützen](#for-developers).

1. **Einmal für die Organisation:** Öffnen Sie **Einstellungen → Organisation → Direkte Verbindungen**. Fügen Sie den
   öffentlichen Schlüssel hinzu, mit dem die Anwendung signiert, und die Adressen ihrer Seiten, zum Beispiel
   `https://app.example.com`. Beides erhalten Sie vom Anbieter der Anwendung. Die Karte zeigt außerdem die **Adresse für die
   Anwendung** und die **STUN-Server**, die der Anbieter braucht.
2. **Für jedes Gerät:** Öffnen Sie **Tunnel**, wählen Sie **Neuer Tunnel** und lassen Sie ihn bei Webseiten beginnen. Wählen
   Sie das Gerät und geben Sie einen Namen und den **Port** ein, auf dem das Programm auf dem Gerät lauscht. Unter **Weg der Daten** wählen Sie, ob
   die Daten über Procy laufen dürfen, wenn es keinen direkten Weg gibt.

Manche Anwendungen erledigen beide Schritte selbst. Eine solche Anwendung schickt Sie einmal zu Procy, auf eine Seite, die sagt,
worum sie bittet: die Adressen ihrer Seiten, die Ports auf Geräten und ob Daten über Procy laufen dürfen. Nach **Genehmigen**
richtet sie ihre Tunnel zu Ihren Geräten ein, nur zu diesen Ports, und Sie geben keine Schlüssel ein. Gibt es schon eine Genehmigung
derselben Anwendung, zeigt die Seite, was sich ändern würde; genehmigen Sie das nur, wenn Sie es erwartet haben. Unter
**Einstellungen → Organisation → Direkte Verbindungen** können Sie eine Anwendung ausschalten oder samt ihren Tunneln entfernen. Was
sie ändert, steht unter ihrem Namen im Audit-Log.

Das Programm muss auf dem Gerät selbst lauschen (`127.0.0.1`), damit der Port im Netzwerk des Geräts nicht offen ist. Es muss
ständig lauschen, auch wenn keine Seite verbunden ist: Sonst meldet die Prüfung, dass das Programm nicht antwortet
(`unavailable` mit dem Grund `program`). Ein Gerät kann einen Tunnel von Webseiten haben, und bis zu 64 Browser können
gleichzeitig mit ihm verbunden sein. Eine Seite kann mit mehreren Geräten verbunden sein, jedes mit seinem eigenen Tunnel.

{{< hint type=important >}}
**Prüfen Sie den Port.** Seiten erreichen jedes Programm, das dort lauscht. Das Programm muss
[die erste Zeile](#the-first-line) jeder Verbindung prüfen, damit nichts anderes auf dem Gerät vorgeben kann, von Procy zu
kommen. Geben Sie nicht den Port einer Datenbank, einer Dateifreigabe oder eines anderen Programms ein, das nicht dafür gemacht
ist.
{{< /hint >}}

**Wer hineinkommt.** Für jede Verbindung signiert die Anwendung ein Token für einen Browser und ein Gerät, das innerhalb von
5 Minuten abläuft. Der Server von Procy und das Gerät prüfen es beide mit dem öffentlichen Schlüssel, und der Server lässt nur die
Seiten fragen, die Sie eingetragen haben. Ohne Schlüssel kommt niemand hinein. Was eine Person sehen oder tun darf, entscheidet
die Anwendung.

Für den **Weg der Daten** gilt die strengere von zwei Entscheidungen: Ihre im Tunnel und die der Anwendung im Token. Erlaubt die
Anwendung den Weg über Procy nicht, laufen ihre Daten nur direkt. Daten, die über Procy laufen, zählen als Datenverkehr Ihrer
Organisation, und das Gerät braucht dafür den Procy-Client 0.53.0.

Ein Token öffnet dieses eine Programm und sonst nichts: keinen anderen Port, kein anderes Gerät und keinen Wartungszugang. Hat
die `rport.conf` des Geräts eine Liste `tunnel_allowed`, die den Port auslässt, oder lehnt sie Verbindungen vom Server ab, gibt
es keinen Tunnel. Änderungen des Tunnels stehen im Audit-Protokoll als `client.direct`, mit den alten und neuen Werten und wer
sie vorgenommen hat; die der Schlüssel und Seiten als `organization.direct`.

### Die Datei für das Programm {#the-programs-file}

Der Procy-Client schreibt eine Datei, `program.json`, die dem Programm sagt, was es braucht. Sie liegt im ersten dieser Ordner,
der vorhanden ist oder angelegt werden kann; die Seite des Tunnels zeigt, in welchem:

| | Linux | Windows |
| --- | --- | --- |
| Zuerst | `/var/lib/procy-direct` | `C:\Program Files\procy-direct` |
| Sonst | der Ordner `direct` im Datenverzeichnis des Clients, meist `/var/lib/rport/direct` | der Ordner `direct` im Datenverzeichnis des Clients |

```json
{"v": 1, "device": "…", "target": "127.0.0.1:8090", "fingerprint": "AB:CD:…", "secret": "…", "api": "http://127.0.0.1:7650"}
```

| Feld | Was es ist |
| --- | --- |
| `device` | Die ID des Geräts, die Tokens nennen |
| `target` | Die Adresse des Tunnels. Ein Programm, das dort eine andere Adresse als seine eigene findet, erhält keine Verbindungen |
| `fingerprint` | Der Fingerabdruck des Geräteschlüssels, den die Seiten der Anwendung prüfen |
| `secret` | Beweist dem Programm, dass eine Verbindung vom Procy-Client kommt. Es bleibt gleich, bis die Datei entfernt wird |
| `api` | Wo Programme auf dem Gerät Verbindungen auflisten und schließen können |

Weitere Felder können hinzukommen. Die Datei wird jedes Mal geschrieben, wenn sich der Tunnel ändert. Lesen Sie sie also erneut,
wenn das Geheimnis nicht passt.

**Wer sie lesen darf.** Der eigene Benutzer des Clients und Administratoren können es. Ein Programm, das als anderer Benutzer
läuft, erhält Zugriff über eine Gruppe, auf einem von zwei Wegen:

- **Der Ordner hat die Gruppe.** Wer das Programm installiert, legt den Ordner vorher an, und in Procy muss nichts eingetragen
  werden. Unter Linux, für ein Programm in der Gruppe `example-app`:

  ```sh
  sudo install -d -o rport -g example-app -m 2750 /var/lib/procy-direct
  ```

  Unter Windows in PowerShell als Administrator:

  ```powershell
  New-Item -ItemType Directory 'C:\Program Files\procy-direct'
  icacls 'C:\Program Files\procy-direct' /grant 'example-app:(OI)(CI)RX'
  ```

- **Die Gruppe steht im Tunnel**, unter **Gruppe des Programms**. Unter Linux muss der Benutzer des Clients in dieser Gruppe
  sein, und das Programm braucht einen Weg in den Ordner.

Gruppen, in denen alle sind, etwa `users`, `nogroup`, `Everyone` oder `Domain Users`, werden im Tunnel abgelehnt und beim Ordner
ignoriert. Der Client verwendet den Ordner nur, wenn er dem Benutzer des Clients oder root gehört und andere nicht hineinschreiben
können.

### Die erste Zeile {#the-first-line}

Das Programm erhält eine TCP-Verbindung für jeden Stream, den eine Seite öffnet. Der Procy-Client **sendet immer zuerst eine
Zeile**, vor allem anderen von der Seite:

```json
{"v":1,"secret":"…","connection":"0f62f9f1…","fingerprint":"AB:CD:…"}
```

Sie ist JSON und endet mit einem Zeilenumbruch. Das Programm vergleicht `secret` mit dem in `program.json` und schließt die
Verbindung, wenn es falsch ist oder fehlt. `fingerprint` ist der Fingerabdruck des Browserschlüssels, für den das Token der
Anwendung signiert wurde. Nach dem Zeilenumbruch kommen die Bytes der Seite.

**Diese Zeile gehört zur Schnittstelle und bleibt.** Spätere Versionen können ihr Felder hinzufügen, die Programme ignorieren
müssen, werden sie aber nicht weglassen oder die Bedeutung dieser Felder ändern, solange `v` 1 ist.

## Welche Geräte sich direkt verbinden können {#which-devices-can-connect-directly}

Procy merkt sich für jedes Gerät, das direkte Verbindungen nutzt, wie gut sie funktionieren, und zeigt es mit einem Symbol neben dem
Status des Geräts in der Geräteliste, in der Liste der Tunnel und auf der Karte:

| Zustand | Was er bedeutet |
| --- | --- |
| **Funktioniert direkt** | Die meisten anderen können sich direkt mit ihm verbinden |
| **Direkt bei manchen Netzwerken** | Es hängt vom Netzwerk am anderen Ende ab |
| **Geht über Procy** | Es war zuletzt nicht direkt erreichbar, oder sein Netzwerk oder sein Client erlaubt es nicht |
| **Länger nicht geprüft** | Nicht bekannt: Das Gerät ist offline, oder seine letzte Prüfung ist zu alt |

Zeigen Sie mit der Maus auf das Symbol, um zu sehen, warum das so ist und wann das Gerät geprüft und zuletzt direkt erreicht wurde.
Die Seite des Geräts sagt es auch. In der Geräteliste können Sie nach dem Zustand filtern.

Der Zustand stammt aus Prüfungen, wenn ein Gerät sich verbindet, aktualisiert wird oder eine andere Einstellung bekommt, und danach
mindestens stündlich; außerdem aus echten Verbindungen, Tests und Geschwindigkeitstests. Eine Prüfung gilt 3 Stunden und eine
fehlgeschlagene Verbindung eine Stunde, weil Netzwerke sich ändern. Der Zustand ist nur ein Hinweis, der Wartezeit spart: **Direkt,
wenn möglich** versucht den direkten Weg trotzdem jedes Mal, und **Nur direkt** tut das immer vollständig.

## Prüfen und testen {#check-and-test}

Beides finden Sie auf der Seite des Geräts, Tab **Tunnel**, Karte **Direkte Verbindungen**, und auf der Seite eines Tunnels von
Webseiten.

**Jetzt prüfen** fragt das Gerät, was es sehen kann: ob die STUN-Server ihm antworten, hinter welcher Art von Router es steht, ob
der weitergeleitete Port von außen erreicht wird und ob das Programm Verbindungen annimmt. Procy tut das bei Geräten mit einem
Tunnel von Webseiten außerdem von selbst etwa alle 10 Minuten. Eine Prüfung stört offene Verbindungen nie.

| Ergebnis | Was es bedeutet |
| --- | --- |
| **Bereit** | Die meisten Browser, Computer und Geräte kommen durch |
| **Hängt vom Netzwerk ab** | Es hängt vom Netzwerk am anderen Ende ab. Ein weitergeleiteter Port löst das |
| **UDP ist bei … blockiert** | Das Gerät hat über UDP keine Antwort aus dem Internet erhalten. Andere im selben Netzwerk erreichen es eventuell trotzdem |
| **Der weitergeleitete Port ist nicht erreichbar** | Die Regel auf dem Router oder eine Firewall |
| **Das Programm antwortet nicht** | Am Port des Tunnels nimmt nichts Verbindungen an |
| **Nicht bekannt**, **Noch nicht geprüft** | Die Prüfung selbst ist fehlgeschlagen, oder es gab noch keine. Versuchen Sie es erneut |

Die Seite nennt auch ein Gerät, das offline ist, ein Update braucht oder keine direkten Verbindungen erlaubt.

**Von diesem Browser aus testen** baut eine echte direkte Verbindung vom Browser, an dem Sie sitzen, zum Gerät auf und schließt
sie wieder. An das Programm sendet es nichts. Das ist der Test, den Sie verwenden sollten: Funktioniert er von außerhalb des
Standorts, stimmt das Netzwerk. Schlägt er fehl, sagt er, an welchem Ende UDP blockiert ist, soweit sich das erkennen lässt.

Der **Geschwindigkeitstest** daneben misst, wie schnell Daten zwischen Ihrem Browser und dem Gerät laufen: erst direkt, dann über
Procy, in beide Richtungen, jeweils einige Sekunden. So sehen Sie, welcher Weg von Ihrem Standort aus schneller ist. Höchstens 50 MB
je Richtung laufen über Procy und zählen als Datenverkehr. Auch Ihr eigenes Netzwerk zählt: Zu Hause ist das Ergebnis ein anderes
als im Büro.

Mit `procy` versucht `procy --path direct forward DEVICE PORT` dasselbe von Ihrem Computer aus, und `procy direct check DEVICE`
zeigt die Prüfung.

### Wenn es nicht funktioniert {#if-it-doesnt-work}

| Was Sie sehen | Wahrscheinlicher Grund |
| --- | --- |
| Es funktioniert im Netzwerk des Standorts, aber nicht von außen | Ein strenger Router oder gesperrtes UDP. [Leiten Sie einen Port weiter](#forward-a-port) |
| Der weitergeleitete Port ist nicht erreichbar | Die eigene Firewall des Geräts, ein falscher Außenport oder eine falsche Außenadresse, oder eine fehlende Regel für ausgehende Pakete |
| Es funktioniert nur von manchen Orten aus | Das andere Netzwerk sperrt UDP, zum Beispiel in einem Hotel oder einem strengen Firmennetzwerk |
| Ein Tunnel zwischen Geräten läuft „Zurzeit über den Procy-Server“ | Gerade gibt es keinen direkten Weg. Nach 2 Minuten wird es erneut versucht |

Ein Portscanner kann den weitergeleiteten Port nicht prüfen, weil er nicht antwortet. Um zu sehen, ob Pakete ankommen, führen Sie
dies auf einem Linux-Gerät aus und schicken Sie etwas von **außerhalb** des Netzwerks:

```sh
sudo tcpdump -n -i any udp port 7651          # auf dem Gerät
echo test | nc -u -w1 203.0.113.10 7651       # von außen
```

Das Paket muss am Gerät erscheinen. Eine Antwort kommt nicht, und das ist richtig so.

## Was Sie in Procy sehen {#what-you-see-in-procy}

- Die Seite **Tunnel** listet Tunnel von Webseiten mit den anderen auf. Ihre **Karte** zeichnet direkte Verbindungen als gerade
  Linie zwischen den beiden Enden.
- Die [Tunnelaktivität](/docs/remote-access/tunnel-activity/) zeigt **Direkt** für jede Verbindung eines Tunnels zwischen Geräten
  und von `procy`, die direkt lief. Die beiden Enden melden ihre Bytes, und sie zählen nicht als Datenverkehr Ihrer Organisation.
  Verbindungen von Webseiten werden dort nicht aufgeführt; die Seite des Tunnels zeigt, wie viele Browser direkt
  verbunden sind.

## Wie schnell es ist {#how-fast-it-is}

Direkt nimmt den kürzesten Weg, und der entscheidet, wann es schneller ist:

- **Beide Enden in einem Netzwerk: direkt, mit Abstand.** Daten über Procy verlassen das Netzwerk über die Internetleitung und kommen
  zurück. An einem Standort mit 30 Mbit/s Upload sind das höchstens etwa 4 MB/s, was auch immer das Netzwerk innen kann. Direkt läuft
  dieselbe Datei so schnell wie das Netzwerk innen: über 100 MB/s von einem Browser in einem Netzwerk mit 1 oder 2,5 Gbit/s, auf
  einem Computer, der schnell genug ist.
- **Sie sind anderswo: etwa gleich**, wenn der Upload des Standorts die langsamste Stelle ist, denn beide Wege brauchen ihn.
- **Lange oder nicht fehlerfreie Leitungen: meist direkt.** Es wird weniger langsam, wenn Pakete verloren gehen, siehe Tabelle.
- **Beide Enden mit schnellen Leitungen, weit voneinander, ohne verlorene Pakete:** Der Weg über Procy kann etwas schneller sein, weil
  der Server auf dem Weg liegt und früher antwortet.

Direkte Daten verlassen auch nicht noch einmal die Cloud. Sie sind deshalb kein Datenverkehr Ihrer Organisation, und große Dateien
verursachen keine Kosten für Datenübertragung aus der Cloud (Egress).

Im Labor gemessen, eine Verbindung mit Version 0.53 und einem Server auf halbem Weg zwischen den Enden, in MB/s **direkt / über
Procy**:

| Leitung | Hin und zurück | Keine Pakete verloren | 1 von 10.000 verloren | 1 von 1.000 verloren |
| --- | --- | --- | --- | --- |
| 100 Mbit/s | < 1 ms | 11 / 12 | 11 / 12 | 11 / 12 |
| 100 Mbit/s | 30 ms | 11 / 12 | 11 / 11 | **11** / 3 |
| 100 Mbit/s | 80 ms | 11 / 11 | **11** / 9 | **10** / 1 |
| 1 Gbit/s | 30 ms | 23 / 25 | **36** / 14 | **23** / 4 |
| 1 Gbit/s | 80 ms | **22** / 14 | **25** / 6 | **16** / 1 |

- **Ihre Leitungen sind andere.** Nutzen Sie den [Geschwindigkeitstest](#check-and-test) auf der Seite des Geräts, oder kopieren Sie
  eine große Datei mit `procy --path direct` und mit `procy --path relay`.
- **In sehr schnellen Netzwerken sind die Computer die Grenze**, weil ein Programm jedes Paket verschlüsselt. Eine Verbindung von
  `procy` oder zwischen zwei Geräten erreichte etwa 60 MB/s; Browser nutzen mehrere zugleich und erreichten etwa 150 MB/s.
- **Version 0.52 war über eine Entfernung direkt viel langsamer.** Aktualisieren Sie den Procy-Client auf dem Gerät und `procy`.
- **Der Aufbau der Verbindung** dauert bis zu etwa eine Sekunde länger als über den Server.

## Auf Ihrem eigenen Server {#on-your-own-server}

Server 0.52.0 kann direkte Verbindungen. Für Geräte und Personen außerhalb eines einzelnen Netzwerks braucht er STUN-Server in
`rportd.conf`:

```toml
[direct]
  stun_listen = "0.0.0.0:3478"
  stun_servers = ["stun1.example.com:3478", "stun2.example.com:3478"]
```

- `stun_listen` macht diesen Server zu einem STUN-Server auf dieser UDP-Adresse. Öffnen Sie den Port in seiner Firewall. STUN
  nennt einem Computer seine eigene Außenadresse, sonst nichts; es überträgt keine Daten.
- `stun_servers` sind die, die Geräte, Browser und `procy` fragen: meist der eigene Name dieses Servers. Nennen Sie nach
  Möglichkeit zwei mit verschiedenen IP-Adressen, sonst kann Procy nicht erkennen, wie streng der Router eines Geräts ist. Andere
  STUN-Server funktionieren auch.

In einem Cluster muss `stun_servers` auf jedem Knoten gleich sein. Siehe auch
[Upgrade auf 0.52](/docs/self-hosting/postgres/#upgrading-to-052).

## Für Entwickler {#for-developers}

Die Anwendung signiert die Tokens, und ihre Seiten verwenden ein kleines JavaScript-Modul ohne Abhängigkeiten. Das Modul, das
Format der Tokens, das Protokoll und wie eine Anwendung um Genehmigung bittet und ihre Tunnel einrichtet, sind
[beim Quellcode](https://github.com/pohcee/procy-server/blob/main/share/direct/PROTOCOL.md) beschrieben.

**Die Anwendung entscheidet mit dem Token**, ob Daten über Procy laufen dürfen: Mit dem Claim `"path": "direct_first"` dürfen sie es,
wenn es keinen direkten Weg gibt, und ohne ihn laufen sie nur direkt. Die Seite tut sonst nichts dafür. `client.way` sagt, welcher
Weg es ist.

**Testen Sie, bevor Sie sich darauf verlassen.** `test()` im Modul stellt vom Browser einer Person aus fest, ob eine direkte
Verbindung möglich ist, damit die Anwendung einen anderen Weg nutzen kann, wenn nicht. Es braucht ein signiertes Token, wie eine
Verbindung, und öffnet keinen Stream zum Programm. Es antwortet mit JSON wie

```json
{"ok": false, "reason": "no_direct_connection", "detail": "device_udp", "message": "…", "ms": 10480}
```

| `reason` | Was es bedeutet |
| --- | --- |
| `no_direct_connection` | Die Netzwerke erlauben es nicht; `detail` sagt mehr, siehe unten |
| `offline` | Das Gerät ist nicht mit Procy verbunden |
| `not_set_up` | Das Gerät hat keinen Tunnel von Webseiten, oder er ist ausgeschaltet |
| `update_needed` | Der Procy-Client des Geräts ist zu alt |
| `refused_by_device` | Die eigene `rport.conf` des Geräts erlaubt es nicht |
| `unavailable` | Direkte Verbindungen funktionieren auf dem Gerät nicht; seine Seite in Procy sagt, warum |
| `refused` | Das Token ist nicht gültig |
| `relay_only` | Der Tunnel ist so eingestellt, dass er nur über den Procy-Server läuft |
| `wrong_device` | Die Antwort kam von einem anderen Gerät, als die Anwendung erwartet hat |
| `busy`, `rate_limited` | Zu viele Verbindungen oder Versuche. Versuchen Sie es später erneut |
| `unsupported` | Der Browser kann keine direkten Verbindungen aufbauen, oder seine Einstellungen schalten sie aus |
| `signaling` | Der Server von Procy war nicht erreichbar, oder die Seite gehört nicht zu denen der Organisation: Der Browser verbirgt die Ablehnung des Servers vor einer solchen Seite |

Bei `no_direct_connection` sagt `detail`, was vermutlich im Weg ist, soweit sich das erkennen lässt: UDP ist am Ende des Browsers
blockiert (`browser_udp`), am Ende des Geräts (`device_udp`) oder an beiden (`both_udp`), oder die Router sind zu streng
(`no_path`).

**Vom Server Ihrer Anwendung aus** bietet die [API](https://procy.sh/docs/api/) die Prüfung eines Geräts. Sie braucht einen Benutzer
oder ein API-Token mit der Berechtigung **tunnels**:

```sh
curl -s -u "$CREDS" https://procy.sh/api/v1/clients/DEVICE_ID/direct/check           # die letzte, sofort
curl -s -u "$CREDS" -X POST https://procy.sh/api/v1/clients/DEVICE_ID/direct/check   # jetzt prüfen
```

Die Antwort enthält `result` (`ready`, `depends`, `unavailable` oder `unknown`), `reason` und `checked_at`. `unavailable` bedeutet,
dass kein Browser durchkommen könnte, und `unknown`, dass die Prüfung selbst fehlgeschlagen ist. Administratoren legen Tunnel mit
`PUT /clients/{client_id}/direct` fest, und die Schlüssel und Seiten der Organisation mit `PUT /organization/direct`.
