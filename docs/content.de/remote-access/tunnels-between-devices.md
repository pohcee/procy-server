---
title: "Tunnel zwischen Geräten: Standorte ohne VPN verbinden"
weight: 11
slug: tunnels-between-devices
source_hash: 16e87d839d4aad681313a2852186851cfa7b4e728fe884dbe9b1f55e28832263
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Tunnel zwischen Geräten sind neu. Mit Version 0.46.0 oder neuer des Procy-Clients auf beiden Geräten und des Procy-Servers, wenn Sie ihn selbst hosten, richten Sie sie allein in Procy ein. Clients ab 0.33.0 funktionieren auch, brauchen aber [Zeilen in ihrer `rport.conf`](#lines-in-rportconf).
{{< /hint >}}

Ein Tunnel zwischen Geräten lässt einen Rechner, auf dem Procy nicht laufen kann, etwa ein Lagerterminal oder eine Steuerung, **einen** Dienst an einem anderen Standort erreichen. Der Rechner verbindet sich mit einer Adresse auf einem nahe gelegenen Gerät. Die Verbindung kommt an einem zweiten Gerät heraus, das sie an den Dienst weitergibt.

```text
LAN machine ─────────▶ entry device ═════════▶ Procy ═════════▶ exit device ─────────▶ target
192.0.2.31             192.0.2.20:11112                                                127.0.0.1:11112
       not encrypted               encrypted from the entry               not encrypted
       by Procy                    device to the exit device              by Procy
```

| Name | Was es ist |
| --- | --- |
| **Eingangsgerät** | das Gerät, an dem der Tunnel beginnt: Es lauscht für die Rechner im LAN |
| **Ausgangsgerät** | das Gerät, das sich mit dem Ziel verbindet |
| **Ziel** | das eine `host:port`, zu dem der Tunnel führt, aus Sicht des Ausgangsgeräts |
| **Erlaubte Quellen** | die Adressen der Rechner im LAN, die den Tunnel verwenden dürfen |

Der Rechner im LAN braucht keine Software, kein VPN und kein Passwort. Sie geben ihm lediglich eine andere Adresse, mit der er sich verbindet. Ein Tunnel zwischen Geräten überträgt jedes TCP-Protokoll unverändert, und nur TCP. Beide Geräte müssen in derselben Organisation sein.

`rport.conf`, `rportd.conf` und die API nennen diese Tunnel *doors*: `[doors]`, `[[doors.entry]]`, `/doors`.

Um ein Gerät von Ihrem eigenen Computer aus zu erreichen, verwenden Sie stattdessen einen [Tunnel zu einem Gerät](/docs/remote-access/managing-tunnels/) oder [`procy`](/docs/remote-access/connecting-with-procy/). Für ein ausgearbeitetes Beispiel lesen Sie zuerst diese Seite und dann [Eine Anwendung durch einen Tunnel](/docs/remote-access/tcp-tunnel/).

## Was verschlüsselt ist {#what-is-encrypted}

Procy-Server leiten diesen Datenverkehr verschlüsselt weiter und sehen seinen Inhalt nicht. Mit [Weg der Daten](#how-the-data-goes) kann er auch direkt von Gerät zu Gerät laufen, genauso verschlüsselt. Die beiden anderen Teile des Wegs verschlüsselt Procy nicht: vom Rechner im LAN zum Eingangsgerät und vom Ausgangsgerät zum Ziel.

| Teil des Wegs | Verschlüsselt |
| --- | --- |
| Rechner im LAN → Eingangsgerät | nur, wenn die Anwendung es tut |
| Eingangsgerät → Procy → Ausgangsgerät | ja, mit TLS 1.3 von Gerät zu Gerät |
| Ausgangsgerät → Ziel | nur, wenn die Anwendung es tut |

Halten Sie die beiden unverschlüsselten Teile kurz:

* **Betreiben Sie den Client des Ausgangsgeräts auf dem Zielrechner selbst**, mit einem Ziel wie `127.0.0.1:11112`. Dieser Teil verlässt den Rechner dann nie.
* **Stellen Sie das Eingangsgerät an denselben Switch oder in dasselbe VLAN wie den Rechner im LAN.** Kann der sendende Rechner den Procy-Client ausführen, machen Sie ihn zum Eingangsgerät und lassen ihn auf `127.0.0.1` lauschen.

Der Server sieht durchaus, welcher Tunnel verwendet wird, die Quelladresse, die Zeiten und die Anzahl der Bytes.

### Was dies nicht abdeckt {#what-this-doesnt-cover}

Ein Tunnel zwischen Geräten schützt den Datenverkehr, der durch ihn läuft. Er schließt nicht die anderen Wege in die beiden Geräte. Wer den Procy-Server oder das Konto eines Administrators kontrolliert, könnte diese nutzen:

* **Befehle, Skripte und Dateiempfang**, sofern eingeschaltet. Sie laufen als derselbe Benutzer wie der Client und könnten daher den Schlüssel des Geräts lesen oder seine Konfiguration ändern.
* **Gespeicherte Anmeldungen.** Eine in Procy gespeicherte oder darüber verwendete SSH- oder Windows-Anmeldung öffnet das Gerät selbst.
* **Tunnel zum Gerät und andere Verbindungen** zum selben Ziel, wenn das Gerät sie annimmt.
* **Client-Updates**, die über Procy kommen.
* **Der Tunnel selbst.** Procy teilt den Geräten mit, wohin ein Tunnel führt, könnte also sein Ziel ändern oder ihn zu einem anderen Gerät führen.

Um sie zu schließen, tun Sie Folgendes auf **beiden** Geräten:

1. Schalten Sie aus, was Sie nicht brauchen, und lehnen Sie andere Verbindungen ab, in `rport.conf`:

   ```toml
   [remote-commands]
     enabled = false
   [remote-scripts]
     enabled = false
   [file-reception]
     enabled = false
   [connections]
     accept_from_server = false
     accept_people = false
   ```

   Ändern Sie diese Abschnitte dort, wo sie in der Datei bereits vorhanden sind; ein Abschnitt darf nur einmal vorkommen. Tunnel zwischen Geräten funktionieren weiter, wenn all das ausgeschaltet ist. Terminal, Remotedesktop, Laufwerke, Tunnel zum Gerät und `procy` nicht.
2. Legen Sie den Tunnel in der Datei fest: Setzen Sie `from_server = false` unter `[doors]` und fügen Sie die [Zeilen](#lines-in-rportconf) des Tunnels hinzu. Procy kann dort dann weder einen weiteren Tunnel zwischen Geräten öffnen noch diesen woandershin führen. Sind Befehle oder Verbindungen wie oben ausgeschaltet, ist `false` die Voreinstellung.
3. Lassen Sie Verbindungen eingeschaltet, setzen Sie `tunnel_allowed` auf eine Liste, die das Ziel des Tunnels auslässt. Für Tunnel, die Zeilen haben, gilt sie nicht.
4. Löschen Sie die gespeicherten Anmeldungen des Geräts aus Procy.
5. Lesen Sie die Geräteschlüssel auf den Geräten selbst aus, wie unter [Die Geräteschlüssel auslesen](#read-the-device-keys).
6. Installieren Sie Client-Updates auf dem Gerät selbst.

## Einen Tunnel zwischen Geräten einrichten {#set-up-a-tunnel-between-devices}

{{< anchor "set-up-a-door" "1-prepare-the-server-and-the-devices" >}}

Sie müssen in Procy **Administrator** sein. Sie geben den Tunnel einmal in Procy ein, und Procy richtet ihn auf beiden Geräten ein. Auf ihnen gibt es nichts zu bearbeiten oder neu zu starten.

Die Beispiele verwenden ein Eingangsgerät `warehouse-gateway` mit der Adresse `192.0.2.20`, Rechner im LAN in `192.0.2.0/28` und ein Ausgangsgerät `erp-gateway`, das auf dem Zielrechner läuft.

### 1. Beide Clients aktualisieren {#1-update-both-clients}

[Aktualisieren Sie den Client](/docs/devices/client-pairing/#updating-clients) auf beiden Geräten auf 0.46.0 oder neuer. Es muss nichts eingeschaltet werden. Können Sie ein Gerät nicht aktualisieren oder schaltet seine `rport.conf` Befehle oder Verbindungen von Procy aus, braucht es [Zeilen in seiner `rport.conf`](#lines-in-rportconf); die Seite des Tunnels in Procy weist darauf hin.

### 2. Den Tunnel in Procy anlegen {#2-create-the-tunnel-in-procy}

{{< anchor "2-create-the-door-in-procy" >}}

Öffnen Sie **Tunnel**, wählen Sie **Neuer Tunnel** und lassen Sie ihn an einer Adresse auf einem Gerät beginnen. Geben Sie ein:

* **Name**: 1 bis 100 Zeichen.
* **Eingangsgerät**, **Adresse** und **Port**: eine der eigenen IP-Adressen des Geräts und einen freien Port, zum Beispiel `192.0.2.20` und `11112`. Namen werden hier nicht akzeptiert.
* **Erlaubte Quellen**: mindestens eine Adresse oder ein Netzwerk, zum Beispiel `192.0.2.31` oder `192.0.2.0/28`. Für einen Tunnel, der auf `127.0.0.1` lauscht, verwenden Sie `127.0.0.1`. Netzwerke, die weiter gefasst sind als `/8` (IPv4) oder `/32` (IPv6), werden abgelehnt.
* **Ausgangsgerät**, **Ziel** und **Port**: zum Beispiel `127.0.0.1` und `11112`. Als Ziel ist ein Hostname erlaubt; das Ausgangsgerät löst ihn auf. Hat das Ausgangsgerät eine Liste `tunnel_allowed` in seiner `rport.conf`, muss sie das Ziel erlauben.

In der API und in `rport.conf` sind Adresse und Port ein Wert, mit IPv6-Adressen in eckigen Klammern: `[2001:db8::20]:11112`.

* **Weg der Daten**: über den Procy-Server, sofern Sie nichts anderes wählen. Siehe [unten](#how-the-data-goes).

Die Geräte übernehmen den Tunnel innerhalb von Sekunden. Sie können ihn auch [über die API](#api) anlegen.

Brauchen viele Geräte denselben Tunnel, richten Sie ihn einmal in einem [Geräteprofil](/docs/devices/device-profiles/#tunnels) ein: Procy legt dann für jedes seiner Geräte einen an, auch für die, die später dazukommen.

### 3. Das Eingangsgerät lauschen lassen {#3-let-the-entry-device-listen}

{{< anchor "5-let-the-entry-device-listen" >}}

Das Betriebssystem des Eingangsgeräts kann die Rechner im LAN trotzdem noch abweisen. Können Sie über Procy Befehle auf dem Gerät ausführen, erledigen Sie diesen Schritt von dort aus.

**Windows: Öffnen Sie die Firewall** auf dem Eingangsgerät, nur für den Port des Tunnels und die Rechner im LAN. In PowerShell als Administrator:

```powershell
New-NetFirewallRule -DisplayName 'Procy tunnel 11112' -Direction Inbound -Protocol TCP `
  -LocalPort 11112 -RemoteAddress 192.0.2.0/28 -Action Allow
```

**Linux:** Hat das Eingangsgerät eine Firewall, erlauben Sie dort dasselbe.

**Linux mit einem Port unter 1024**, etwa 515: Der Client läuft nicht als root, daher muss systemd es erlauben. Führen Sie `sudo systemctl edit rport` aus und fügen Sie hinzu:

```ini
[Service]
AmbientCapabilities=CAP_NET_BIND_SERVICE
```

Starten Sie danach den Client neu: `sudo systemctl restart rport`. Windows braucht keinen solchen Schritt.

Das Ausgangsgerät braucht keinen offenen Port und der Procy-Server ebenso wenig: Tunnel zwischen Geräten funktionieren auch, wenn Ihre Organisation [öffentliche Ports](/docs/hosted/organizations/#public-ports) ausgeschaltet hat.

### 4. Den Tunnel prüfen {#4-check-the-tunnel}

{{< anchor "7-check-the-door" "7-check-the-tunnel" >}}

1. Der Status des Tunnels in Procy ist **listening**. Falls nicht, siehe [Status](#status).
2. Verbinden Sie den Rechner im LAN mit der Adresse des Eingangsgeräts, hier `192.0.2.20:11112`. Um nur den Port von einem Windows-Rechner unter den erlaubten Quellen aus zu testen:

   ```powershell
   Test-NetConnection 192.0.2.20 -Port 11112
   ```

   Das zeigt, dass das Eingangsgerät antwortet, nicht dass das Ziel antwortet.
3. Sehen Sie sich die Verbindung in der [Tunnelaktivität](/docs/remote-access/tunnel-activity/) an. `allowed` bedeutet, dass das Ausgangsgerät das Ziel erreicht hat.

## Weg der Daten {#how-the-data-goes}

Die Daten eines Tunnels können direkt vom Eingangsgerät zum Ausgangsgerät laufen, ohne den Procy-Server dazwischen. Das ist oft schneller und zählt nicht als Datenverkehr Ihrer Organisation. Wählen Sie es im Formular des Tunnels:

| Auswahl | Was sie bewirkt |
| --- | --- |
| **Über den Procy-Server** | Wie bisher. Funktioniert in jedem Netzwerk, in dem die Geräte Procy erreichen. |
| **Direkt, wenn möglich** | Direkt, wo die beiden Netzwerke es erlauben, sonst über den Procy-Server. |
| **Nur direkt** | Nie über den Procy-Server. Wo die Netzwerke es nicht erlauben, werden Verbindungen abgelehnt. |

Beide Geräte brauchen den Procy-Client 0.52.0, und auch der Server, wenn Sie ihn selbst betreiben. Auf den Geräten wird nichts eingestellt. Die erste Verbindung dauert etwas länger, während die beiden einander finden: mit **Direkt, wenn möglich** höchstens 4 Sekunden, danach läuft sie über den Server. Gab es keinen direkten Weg, wird es nach 2 Minuten wieder versucht. Eine offene Verbindung bleibt auf dem Weg, auf dem sie begonnen hat; bricht eine direkte ab, muss sich die Anwendung neu verbinden.

Die Seite des Tunnels und die **Karte** zeigen, wie viele der offenen Verbindungen direkt sind. Was die Netzwerke erlauben müssen und wie Sie es prüfen, steht unter [direkte Verbindungen](/docs/devices/direct-connections/).

## Zeilen in rport.conf {#lines-in-rportconf}

Überspringen Sie diesen Abschnitt, wenn die Seite des Tunnels in Procy auf den Geräten nichts verlangt. Ein Gerät braucht für jeden seiner Tunnel ein paar Zeilen, wenn:

* sein Client älter als 0.46.0 ist und sich nicht aktualisieren lässt;
* seine `rport.conf` `[remote-commands] enabled = false` oder `[connections] accept_from_server = false` enthält. Es übernimmt dann keine Tunnel zwischen Geräten von Procy, es sei denn, Sie fügen `from_server = true` unter `[doors]` hinzu;
* seine `rport.conf` mit eigenen Werten für `allow`, `deny` oder `order` unter `[remote-commands]` nur ausgewählte Befehle erlaubt und Skripte ausgeschaltet sind. Dann gilt dasselbe;
* Sie seine Tunnel in der Datei festlegen wollen, damit Procy sie nicht ändern kann. Fügen Sie `from_server = false` unter `[doors]` hinzu:

  ```toml
  [doors]
    from_server = false
  ```

Ein solches Gerät verwendet nur die Tunnel, die sowohl in seinen Zeilen als auch in Procy stehen. Das andere Gerät des Tunnels braucht deswegen keine Zeilen. Die Seite des Tunnels zeigt die Zeilen für jedes Gerät, das sie braucht, fertig ausgefüllt.

Wird ein Client auf 0.46.0 oder neuer aktualisiert und übernimmt er seine Tunnel von Procy, können Sie seine Zeilen stehen lassen. Dann entscheidet, was Procy sagt, mit zwei Ausnahmen: `sources` in den Zeilen lässt weiterhin nur diese Rechner herein, und die Ziele in `[[doors.exit]]` bleiben erlaubt, auch wenn `tunnel_allowed` sie auslässt.

### Die Geräteschlüssel auslesen {#read-the-device-keys}

{{< anchor "3-read-both-device-keys" >}}

Jedes Gerät hat seinen eigenen Schlüssel. Die Zeilen von Procy enthalten bereits den Fingerabdruck des Schlüssels des anderen Geräts. Vergleichen Sie ihn mit dem, den das andere Gerät ausgibt, damit Sie sich dafür nicht auf den Server verlassen müssen.

Unter Linux:

```shell
sudo rport --print-device-key -c /etc/rport/rport.conf
```

Unter Windows in PowerShell als Administrator:

```powershell
& 'C:\Program Files\rport\rport.exe' --print-device-key -c 'C:\Program Files\rport\rport.conf'
```

Es gibt eine Zeile aus, die mit `SHA256:` beginnt. Der Schlüssel des **Ausgangsgeräts** gehört in die Datei des **Eingangsgeräts** (`exit_key`), der Schlüssel des **Eingangsgeräts** in die Datei des **Ausgangsgeräts** (`entry_keys`).

Beginnt jede Zeile mit `#` und lautet der Schlüssel `SHA256:…`, kennt Procy den Schlüssel des anderen Geräts noch nicht. Setzen Sie dort den ausgegebenen Schlüssel ein und entfernen Sie das erste `#` jeder Zeile, oder verbinden Sie das andere Gerät einmal mit einem Client ab 0.33.0 und kopieren Sie die Zeilen erneut.

### Die Zeilen hinzufügen {#add-the-lines}

{{< anchor "4-add-the-lines-on-each-device" >}}

Bearbeiten Sie unter Linux `/etc/rport/rport.conf`. Unter Windows öffnen Sie die Datei aus PowerShell als Administrator:

```powershell
notepad 'C:\Program Files\rport\rport.conf'
```

Fügen Sie auf dem **Eingangsgerät** am Ende der Datei hinzu:

```toml
[[doors.entry]]
  # Tunnel Lager zum ERP, zum Ausgangsgerät erp-gateway
  listen = '192.0.2.20:11112'
  target = '127.0.0.1:11112'
  exit_key = 'SHA256:<key of erp-gateway>'
  sources = ['192.0.2.0/28']
```

Auf dem **Ausgangsgerät**:

```toml
[[doors.exit]]
  # Tunnel Lager zum ERP, vom Eingangsgerät warehouse-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of warehouse-gateway>']
```

Die Zeilen genügen: Sie schalten Tunnel zwischen Geräten für diesen Client ein. Fügen Sie die Zeilen weiterer Tunnel darunter hinzu.

Ein falscher Wert in diesen Zeilen hält den Client nicht an. Er läuft dann ohne Tunnel zwischen Geräten, und der Status des Tunnels sowie das Protokoll des Clients nennen den Fehler.

#### Clients der Version 0.33.0 {#clients-of-version-0330}

Ein Client der Version 0.33.0 verwendet die Zeilen nur mit diesem Abschnitt darüber:

```toml
[doors]
  enabled = true
```

**`[doors]` darf in der Datei nur einmal vorkommen.** Mit einem zweiten kann der Client die Datei nicht lesen und startet nicht, und das Gerät bleibt offline, bis Sie die Datei auf dem Gerät korrigieren. Spätere Versionen funktionieren mit dem Abschnitt weiter. Dort schaltet `enabled = false` alle Tunnel zwischen Geräten auf diesem Gerät aus, unabhängig davon, welche Zeilen die Datei enthält.

### Den Client neu starten {#restart-the-client}

{{< anchor "6-restart-both-clients" >}}

Unter Linux mit systemd:

```shell
sudo systemctl restart rport
```

Unter Windows in PowerShell als Administrator:

```powershell
Restart-Service rport
```

## Status {#status}

Angezeigt wird der erste zutreffende, mit einem Detail, das das Gerät oder die Einstellung nennt.

| Status | Was zu tun ist |
| --- | --- |
| `listening` | Nichts. Das Eingangsgerät lauscht, und das Ausgangsgerät lässt es herein. Procy testet das Ziel nicht. |
| `degraded` | Ein Tunnel mit [mehreren Geräten](#failover-several-entry-or-exit-devices) funktioniert, aber mindestens eines seiner Geräte nicht. Das Detail und der Zustand jedes Geräts sagen, welches. |
| `disabled` | Der Tunnel ist in Procy ausgeschaltet. Schalten Sie ihn ein. |
| `entry_offline`, `exit_offline` | Das Gerät ist nicht mit Procy verbunden. Siehe [Der Client startet nicht](#the-client-doesnt-start). |
| `entry_needs_update`, `exit_needs_update` | Aktualisieren Sie den Client auf diesem Gerät auf 0.33.0 oder neuer. Sagt das Detail, dass der Server aktualisiert wird, warten Sie einfach. |
| `entry_no_key`, `exit_no_key` | Der Client kann seinen `device.key` nicht verwenden. Sein Protokoll sagt, warum, zum Beispiel dass andere Benutzer die Datei lesen können. |
| `entry_not_configured`, `exit_not_configured` | Das Gerät übernimmt den Tunnel nicht von Procy, und seiner `rport.conf` fehlen [die Zeilen](#lines-in-rportconf), sie passen nicht, oder sie enthält einen falschen Wert. Oder `tunnel_allowed` auf dem Ausgangsgerät erlaubt das Ziel nicht. Das Detail sagt, was zutrifft. Aktualisieren Sie den Client oder korrigieren Sie die Datei und starten Sie dann den Client neu. |
| `address_in_use` | Ein anderes Programm auf dem Eingangsgerät verwendet den Port. Beenden Sie es oder wählen Sie einen anderen Port. Siehe unten. |
| `error` | Das Eingangsgerät kann nicht lauschen. Das Detail sagt, warum. Siehe unten. |

`listening` mit einem Detail: `sources` auf dem Eingangsgerät lässt weniger Rechner herein als der Tunnel.

Ist das Ziel ein Hostname, prüft der Status `tunnel_allowed` nicht. Verbindungen, die die Liste nicht erlaubt, scheitern mit `not_configured`.

In einem Detail werden Einstellungen ab 0 gezählt: `doors.exit[1]` ist der zweite `[[doors.exit]]`.

Nachdem Sie einen belegten Port freigegeben haben, versucht es der Client innerhalb von 5 Minuten erneut, oder sofort, wenn Sie den Tunnel in Procy aus- und wieder einschalten.

Details von `error`:

* `permission denied`: ein [Port unter 1024](#3-let-the-entry-device-listen) unter Linux.
* `cannot assign requested address`: Das Eingangsgerät hat diese IP-Adresse nicht.
* `hasn't answered for this tunnel yet`: Warten Sie einen Moment und sehen Sie erneut nach.
* `couldn't ask the node of the entry device`: Der Server wird aktualisiert, oder wer ihn betreibt, muss in sein Protokoll sehen.

### Der Client startet nicht {#the-client-doesnt-start}

Der Client kann seine `rport.conf` nicht lesen, zum Beispiel weil ein Abschnitt wie `[doors]` zweimal vorkommt. Er nennt die Zeile oder die Einstellung.

Unter Linux mit systemd:

```shell
sudo journalctl -u rport -n 20
```

Unter Windows starten Sie den Client von Hand in PowerShell als Administrator. Er gibt den Fehler aus und beendet sich:

```powershell
& 'C:\Program Files\rport\rport.exe' -c 'C:\Program Files\rport\rport.conf'
```

Läuft er weiter, ist die Datei korrekt: Beenden Sie ihn mit Strg+C und führen Sie `Start-Service rport` aus.

## Wenn eine Verbindung fehlschlägt {#when-a-connection-fails}

Der Rechner im LAN sieht nur, dass die Verbindung geschlossen oder abgelehnt wird. Der Grund steht in Worten in der [Tunnelaktivität](/docs/remote-access/tunnel-activity/) und in den Protokollen beider Clients. Die API liefert die Werte in dieser Tabelle.

| Was der Rechner im LAN sieht | Grund in der Tunnelaktivität | Was passiert ist |
| --- | --- | --- |
| Verbindung abgelehnt | kein Eintrag | Das Eingangsgerät ist nicht mit Procy verbunden, oder der Tunnel ist ausgeschaltet oder nicht eingerichtet. |
| Verbindung geschlossen | `source not allowed` | Die Adresse ist keine erlaubte Quelle. Diese erscheinen innerhalb von etwa einer Minute, zusammengefasst. |
| Verbindung geschlossen | `exit_offline` | Das Ausgangsgerät ist nicht verbunden. |
| Verbindung geschlossen | `exit_needs_update` | Der Client des Ausgangsgeräts ist zu alt, oder der Server wurde gerade aktualisiert. Der Status des Tunnels sagt, was zutrifft. |
| Verbindung geschlossen | `exit_not_ready` | Das Ausgangsgerät übernimmt keine Tunnel von Procy und hat keine Zeilen dafür, hat sie ausgeschaltet oder kann seinen Schlüssel nicht verwenden. Der Status des Tunnels sagt, was zutrifft. |
| Verbindung geschlossen | `unreachable` | Das Ziel hat die Verbindung abgelehnt oder nicht innerhalb von 10 Sekunden geantwortet. |
| Verbindung geschlossen | `wrong_key` | Der Schlüssel des Ausgangsgeräts ist nicht der, den das Eingangsgerät erwartet: aus `exit_key` in seinen Zeilen oder von Procy. |
| Verbindung geschlossen | `exit_unknown` | Das Eingangsgerät hat ein Ausgangsgerät angefragt, das der Tunnel nicht (mehr) hat. |
| Verbindung geschlossen | `not_configured` | Das Ausgangsgerät lässt das Eingangsgerät dieses Ziel nicht erreichen: `tunnel_allowed` lässt es aus, oder ein Gerät mit Zeilen hat keinen `[[doors.exit]]` mit diesem Ziel und dem Schlüssel des Eingangsgeräts. |
| Verbindung geschlossen | `no_direct_connection` | Der Tunnel läuft [nur direkt](#how-the-data-goes), und die beiden Netzwerke erlauben das nicht. Siehe [direkte Verbindungen](/docs/devices/direct-connections/#what-the-network-must-allow). |
| Verbindung geschlossen | `door limit: …` | Der Tunnel hat ein [Limit](#limits) erreicht. |
| Verbindung geschlossen | `the organization's transfer limit` | Die Organisation hat ihre [Übertragungsobergrenze](/docs/hosted/billing-and-usage/) erreicht. |

**Der Status ist `listening`, aber ein Rechner wird abgelehnt:** Seine Adresse muss in Procy **und**, wenn das Eingangsgerät Zeilen hat, in deren `sources` erlaubt sein. Der Status nennt den Unterschied, wenn `sources` die engere Liste ist.

## Einen Tunnel ändern, ausschalten oder löschen {#change-turn-off-or-delete-a-tunnel}

{{< anchor "change-turn-off-or-delete-a-door" >}}

Änderungen in Procy wirken innerhalb von Sekunden, ohne Neustart:

* **Das Ausschalten oder Löschen eines Tunnels oder das Ändern seiner Adresse, seines Ziels oder seiner Geräte** beendet seine offenen Verbindungen.
* **Das Entfernen einer erlaubten Quelle** beendet die Verbindungen dieser Quelle.
* **Auf einem Gerät mit [Zeilen](#lines-in-rportconf)** ändern Sie auch die Zeilen und starten dessen Client neu: für eine andere Adresse oder ein anderes Ziel und für eine neue erlaubte Quelle, wenn die Zeilen `sources` enthalten. Entfernen Sie die Zeilen eines gelöschten Tunnels.
* **Unter Windows** ändern Sie die Firewallregel des Eingangsgeräts für einen anderen Port oder eine neue erlaubte Quelle.
* **Ein Gerät in eine andere Organisation verschieben** ist nicht möglich, solange ein Tunnel zwischen Geräten es verwendet. Löschen Sie diese Tunnel zuerst oder nehmen Sie das Gerät aus dem [Geräteprofil](/docs/devices/device-profiles/#tunnels), aus dem sie stammen.

Änderungen stehen im Audit-Protokoll als `client.door`, mit den alten und neuen Werten. Das Löschen eines Geräts aus Procy löscht die Tunnel zwischen Geräten, deren einziges Eingangs- oder einziges Ausgangsgerät es ist. Aus einem Tunnel, der weitere Geräte in seiner Rolle hat, wird es nur entfernt; war es das erste, tritt das nächste an seine Stelle. Der Dialog listet beides auf, bevor Sie bestätigen, und das Audit-Protokoll enthält jede Änderung.

Ist `purge_disconnected_clients` eingeschaltet, wird ein Gerät, das Eingangs- oder Ausgangsgerät eines Tunnels ist, nie entfernt, weil es länger als `keep_disconnected_clients` offline war: Es bleibt in der Geräteliste, bis Sie es löschen. Solange es so lange offline ist, zählt es in einem Postgres-Cluster nicht zum Gerätelimit einer Organisation, und wenn es sich wieder verbindet, wird es als neues Gerät aufgenommen: Eine Organisation an ihrem Gerätelimit lehnt es ab. Beachten Sie das bei einem Ausgangsgerät in Bereitschaft, das lange ausgeschaltet ist: Lassen Sie unter dem Limit Platz dafür oder löschen Sie Geräte, die Sie nicht mehr verwenden.

Ein Tunnel, der aus einem [Geräteprofil](/docs/devices/device-profiles/#tunnels) stammt, zeigt das auf seiner Seite an. Ändern oder entfernen Sie ihn im Profil.

## Failover: mehrere Eingangs- oder Ausgangsgeräte {#failover-several-entry-or-exit-devices}

{{< hint type=important >}}
**Neue Verbindungen laufen weiter, offene brechen ab.** Fällt ein Gerät eines Tunnels aus, enden die Verbindungen, die darüber offen sind. Die Anwendung des Rechners im LAN muss sich neu verbinden; ihre neue Verbindung läuft über ein Gerät, das funktioniert. Procy sendet nie ein Byte doppelt: Eine Verbindung, die zu einem anderen Ausgangsgerät wechselt, hat noch nichts gesendet.
{{< /hint >}}

Ein Tunnel kann bis zu 8 Eingangsgeräte und bis zu 8 Ausgangsgeräte haben. Dafür ist Version 0.36.0 oder neuer des Clients auf jedem Gerät nötig und des Servers, wenn Sie ihn selbst hosten. Ein älteres Eingangsgerät funktioniert weiterhin, aber nur über das erste Ausgangsgerät: Der Status des Tunnels ist dann `degraded` und nennt es.

### Mehrere Ausgangsgeräte {#several-exit-devices}

Das Eingangsgerät versucht die Ausgangsgeräte in der Reihenfolge des Tunnels. Es wechselt zum nächsten, wenn ein Ausgangsgerät nicht verbunden ist, ablehnt, das Ziel nicht erreicht oder nicht innerhalb von 12 Sekunden antwortet. Ein Ausgangsgerät, das ausgefallen ist, wird eine Zeit lang (von 5 Sekunden bis zu einer Minute) als letztes versucht, damit neue Verbindungen nicht jedes Mal darauf warten. Solange ein Ausgangsgerät eine Verbindung länger als 3 Sekunden unbeantwortet lässt, versuchen neue Verbindungen zuerst die anderen.

Gemessen in einem Test: Wenn das erste Ausgangsgerät stoppt oder sein Ziel ablehnt, merken neue Verbindungen nichts davon. Wenn sein Ziel oder seine Verbindung zu Procy verstummt, brauchen die Verbindungen, die bereits darauf warten, etwa 10 Sekunden länger, und neue gehen nach 3 Sekunden zum nächsten Ausgangsgerät. In keinem der Fälle schlug eine Verbindung fehl.

Fallen alle aus, wartet eine neue Verbindung, solange der Ausfall jung ist: Das Eingangsgerät versucht es bis zu 30 Sekunden lang erneut. Ein Ausgangsgerät, das länger als `reconnect_grace` (30 Sekunden) ausgefallen ist, bekommt einen Versuch pro Verbindung, und die Verbindung wird dann sofort geschlossen, wie ohne Failover. Höchstens so viele Verbindungen eines Tunnels, wie sein Limit für offene Verbindungen (100) beträgt, warten gleichzeitig; weitere werden sofort abgelehnt, und die Aktivität zeigt sie als abgelehnt.

Um ein Ausgangsgerät aus einem Tunnel zu nehmen, entfernen Sie es in Procy. Die Eingangsgeräte verwenden es sofort nicht mehr, auch wenn ihre Zeilen noch seinen Schlüssel enthalten; nehmen Sie den Schlüssel dort später heraus.

In den folgenden Beispielen erreicht eine ältere Anwendung im LAN eine Datenbank auf Port 5432 über zwei Ausgangsgeräte am Standort der Datenbank. Fügen Sie beide Ausgangsgeräte in Procy zum Tunnel hinzu; mehr ist nicht nötig.

Nur auf Geräten mit [Zeilen](#lines-in-rportconf) braucht jedes Ausgangsgerät das Ziel und die Schlüssel **aller** Eingangsgeräte, und jedes Eingangsgerät listet die Schlüssel aller Ausgangsgeräte auf: `exit_key` für das erste, `exit_keys` für die anderen. Die Zeilen, die Procy für jedes Gerät anzeigt, enthalten sie.

```toml
[[doors.entry]]
  listen    = '192.0.2.20:5432'
  target    = '127.0.0.1:5432'
  exit_key  = 'SHA256:…'                # das erste Ausgangsgerät
  exit_keys = ['SHA256:…']              # die anderen, in Reihenfolge
  sources   = ['192.0.2.0/28']
```

### Mehrere Eingangsgeräte {#several-entry-devices}

Die Rechner im LAN verbinden sich mit einer Adresse. Etwas am Standort muss diese Adresse auf ein Eingangsgerät verlegen, das funktioniert. Procy verlegt keine Adressen; es teilt dem Werkzeug, das das tut, mit, ob das Eingangsgerät bereit ist:

```shell
rport --doors-health -c /etc/rport/rport.conf
```

Es gibt `ok` aus und endet mit 0, wenn der Client läuft, mit Procy verbunden ist und auf den Adressen seiner Tunnel lauscht; andernfalls schreibt es den Grund in die Standardfehlerausgabe und endet mit 1. Für 10 Sekunden, nachdem seine Verbindung zu Procy geschlossen wurde, endet es weiterhin mit 0, solange der Client die Adressen behält: Wenn Procy neu startet, verliert jedes Eingangsgerät die Verbindung gleichzeitig, und die Adresse soll dann nicht wandern.

Hat ein Tunnel mehrere Eingangsgeräte, lauscht jeder Client auf der Adresse, sobald sie auf das Gerät wandert. Hat ein Eingangsgerät einen Tunnel mit einer solchen gemeinsamen Adresse, zählen nur diese Tunnel für die Prüfung. Auf einem Gerät mit [Zeilen](#lines-in-rportconf) gibt der Eintrag das mit `shared_address = true` an:

```toml
[[doors.entry]]
  listen         = '192.0.2.20:5432'   # die gemeinsame Adresse
  target         = '127.0.0.1:5432'
  exit_key       = 'SHA256:…'
  shared_address = true
```

#### Linux: keepalived {#linux-keepalived}

Verwenden Sie auf zwei Linux-Eingangsgeräten mit [keepalived](https://www.keepalived.org/) im selben Netzwerk wie die Rechner im LAN auf beiden dieselbe `/etc/keepalived/keepalived.conf`:

```text
global_defs {
  enable_script_security
  script_user root
}

vrrp_script procy_tunnels {
  script "/usr/local/bin/rport --doors-health -c /etc/rport/rport.conf"
  interval 2
  fall 2
  rise 2
  weight -50
}

vrrp_instance procy {
  state BACKUP
  interface eth0
  virtual_router_id 51
  priority 100
  advert_int 1
  virtual_ipaddress {
    192.0.2.20/24
  }
  track_script {
    procy_tunnels
  }
}
```

Verwenden Sie die Pfade, die Schnittstelle und eine freie `virtual_router_id` Ihres Netzwerks. `rport --doors-health` liest das Datenverzeichnis des Clients aus der `rport.conf`, die `-c` angibt. keepalived führt die Prüfung nur aus, wenn das Programm `rport` root gehört und niemand sonst es ändern kann, so wie das Installationsprogramm es hinterlässt.

So verhält es sich, gemessen in einem Test mit dieser Konfiguration:

* Das Gerät, das die Adresse hält und nicht mehr funktioniert, verliert seine Priorität, und das andere übernimmt die Adresse: Neue Verbindungen schlagen 6 bis 10 Sekunden lang fehl, wenn der Client stoppt, etwa 4 Sekunden, wenn das ganze Gerät hängt oder ausgeht, und etwa 20 Sekunden, wenn seine Verbindung zu Procy nicht mehr antwortet, ohne geschlossen zu werden (15 Sekunden bis zur Erkennung, dann der Wechsel).
* Funktioniert es wieder, holt es sich die Adresse nicht zurück: Beide haben dieselbe Priorität, die Adresse wandert also nur, wenn das Gerät ausfällt, das sie hat. Offene Verbindungen werden nicht ein zweites Mal getrennt.
* Die Ausnahme ist ein Gerät, das als Ganzes eingefroren war und später weiterläuft, etwa eine pausierte virtuelle Maschine: Es glaubt noch, die Adresse zu haben. Ist seine eigene IP-Adresse die höhere der beiden, holt es sich die gemeinsame Adresse zurück, und offene Verbindungen enden erneut.
* Friert nur der Client ein und das Gerät läuft weiter, hängen neue Verbindungen bis zu 20 Sekunden, bevor die Adresse wandert.
* Verlieren beide Geräte gleichzeitig Procy, etwa während Procy neu startet, bleibt die Prüfung 10 Sekunden lang gut, sodass die Adresse bleibt, wo sie ist. Neue Verbindungen warten währenddessen und laufen dann weiter (im Test bis zu etwa 8 Sekunden, keine schlug fehl). Ist Procy länger weg, verlieren beide ihre Priorität, und die Adresse geht an das, das zuerst zurück ist; Verbindungen, die am anderen gewartet haben, schlagen fehl.

#### Windows {#windows}

Nichts unter Windows braucht dafür SSH. Wählen Sie eine dieser Möglichkeiten:

* **Zwei kleine Linux-Eingangsgeräte** (virtuelle Maschinen genügen) mit keepalived wie oben, neben den Windows-Rechnern. Die Ausgangsgeräte können Windows sein.
* **Ein Windows-Failovercluster**: Fügen Sie den Procy-Client (Dienst `rport`) als Rolle *Generischer Dienst* hinzu, mit einem *Clientzugriffspunkt*, der die gemeinsame Adresse hat. Der Cluster verlegt die Adresse und startet den Dienst auf dem anderen Knoten. Fügen Sie beide Knoten als Eingangsgeräte zum Tunnel hinzu.
* **Eine Anwendung, die zwei Ziele kennt**: Geben Sie jedem Eingangsgerät seine eigene Adresse und seinen eigenen Tunnel, und tragen Sie beide Adressen in der Anwendung ein.

### Neustarts und Updates von Procy {#restarts-and-updates-of-procy}

Ein Client behält die Adressen seiner Tunnel 30 Sekunden lang, nachdem er seine Verbindung zu Procy verloren hat. Er nimmt währenddessen neue Verbindungen an und bedient sie, sobald er wieder verbunden ist; Verbindungen, die in diesem Moment offen sind, enden. Legen Sie `reconnect_grace` unter `[doors]` fest (`0s` bis `5m`; `0s` beendet das Lauschen sofort, wie bisher).

Der Client liest nichts von einer Verbindung, die er hält, und merkt daher nicht, wenn die Anwendung sie währenddessen aufgibt: Eine solche Verbindung belegt trotzdem einen der Plätze des Tunnels für wartende Verbindungen, und wenn der Client wieder verbunden ist, wird sie wie die anderen über ein Ausgangsgerät aufgebaut, sodass das Ziel eine Verbindung sehen kann, die sofort ohne Daten endet.

Auf einem Eingangsgerät eines Tunnels mit mehreren Ausgangsgeräten oder einer gemeinsamen Adresse wird eine Verbindung zu Procy, von der 15 Sekunden lang nichts ankommt, geschlossen, und der Client verbindet sich neu. Alle Daten zählen, sodass eine ausgelastete, langsame Leitung nicht getrennt wird. Andere Geräte behalten das eigene `keep_alive`-Timing des Clients.

## Grenzen {#limits}

| Grenze | Wert |
| --- | --- |
| Offene Verbindungen pro Tunnel | 100 |
| Neue Verbindungen pro Tunnel | 20 pro Sekunde, bis zu 100 gleichzeitig |
| Tunnel pro Eingangsgerät | 50 |
| Zeit für den Aufbau einer Verbindung | 30 Sekunden |
| Leerlaufzeit | keine Grenze |

Auf Ihrem eigenen Server können Sie sie [ändern](/docs/self-hosting/fine-tuning-the-server/#tunnels-between-devices), außer der Leerlaufzeit.

* **Eine offene Verbindung endet, wenn eines der beiden Geräte seine Verbindung zu Procy verliert**, zum Beispiel wenn ein Client neu startet. Bei gehostetem Procy ist damit mindestens einmal täglich zu rechnen. Die Anwendung muss sich neu verbinden. Mit [Failover](#failover-several-entry-or-exit-devices) funktioniert ihre neue Verbindung sofort.
* Ein Tunnel hat höchstens 8 Eingangsgeräte und 8 Ausgangsgeräte.
* Die Bytes zählen als Tunnelverkehr des Eingangsgeräts, das die Verbindung angenommen hat, einmal pro Verbindung. Die von [direkten](#how-the-data-goes) Verbindungen zählen nicht.

## API {#api}

In der API ist ein Tunnel zwischen Geräten eine *door*. Administratoren verwalten sie. Benutzer mit der Berechtigung `tunnels` sehen die, auf deren Geräte sie alle Zugriff haben. Die Beispiele verwenden ein [API-Token](/docs/api-and-cli/api-authentication/):

```bash
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'

curl -s -u "$CREDS" -X POST "$PROCY/doors" -H 'Content-Type: application/json' --data-raw '{
  "name": "Warehouse to ERP",
  "entry_client_id": "warehouse-gateway",
  "listen": "192.0.2.20:11112",
  "sources": ["192.0.2.0/28"],
  "exit_client_id": "erp-gateway",
  "target": "127.0.0.1:11112"
}'
```

`entry_client_id` und `exit_client_id` sind die IDs der Geräte, nicht ihre Namen. Die Antwort enthält die `id` des Tunnels, die Zeilen `entry_config` und `exit_config` für Geräte, die sie brauchen, beide Fingerabdrücke und `status` mit `status_detail`. In `devices` gibt `from_server` für jedes Gerät an, ob Procy den Tunnel darauf einrichtet: `on`, `off` (seine `rport.conf` erlaubt es nicht) oder `needs_update` (sein Client ist älter als 0.46.0).

* `GET /doors` listet sie auf; `filter[client_id]` beschränkt die Liste auf ein Gerät. `GET /doors/{id}` liefert einen.
* `PUT /doors/{id}` ersetzt den **ganzen** Tunnel, senden Sie also jedes Feld. `"enabled": false` schaltet ihn aus; ohne `enabled` wird der Tunnel eingeschaltet.
* `path` gibt an, [welchen Weg die Daten nehmen](#how-the-data-goes): `relay` (die Voreinstellung), `direct_first` oder `direct`. Fehlt es in einem `PUT`, bleibt es, wie es ist. `open_direct` in der Antwort gibt an, wie viele der offenen Verbindungen direkt sind.
* `DELETE /doors/{id}` löscht ihn.
* Für [Failover](#failover-several-entry-or-exit-devices) senden Sie statt `entry_client_id` und `exit_client_id` die Felder `entry_client_ids` und `exit_client_ids` mit allen Geräten, in Reihenfolge. Die Antwort enthält beide Listen und `devices`, den Zustand und die Zeilen jedes Geräts. Ein `PUT` ohne die Listen behält die anderen Geräte, solange das erste bleibt.

Auf einem Server, auf dem Tunnel zwischen Geräten [ausgeschaltet](/docs/self-hosting/fine-tuning-the-server/#tunnels-between-devices) sind, antworten diese Routen mit `404`.
