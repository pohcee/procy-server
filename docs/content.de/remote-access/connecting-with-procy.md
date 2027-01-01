---
title: "Mit procy verbinden: SSH, Remotedesktop und Port-Weiterleitung"
weight: 9
slug: connecting-with-procy
source_hash: 212a00994d2642fe41a39831ddeb4a0ba19bc4cbdd61aac0f6bdb8eb599cb69d
---
{{< toc >}}

Der Befehl `procy` verbindet Ihren Computer über Ihre Anmeldung mit einem Dienst auf einem Gerät (SSH, Remotedesktop, eine Webseite, eine Datenbank, ein beliebiger TCP-Port). Dafür wird auf dem Procy-Server kein Port geöffnet, und Ihr Computer braucht nur ausgehendes HTTPS (Port 443) zu Ihrem Procy-Server. Das funktioniert mit gehostetem Procy und mit selbst gehosteten Servern, unter Linux, macOS und Windows.

```shell
procy ssh web-01                    # eine SSH-Sitzung
procy rdp office-pc                 # Ihre Remotedesktop-App
procy forward erp-gateway 11112     # ein Port des Geräts auf localhost:11112
```

## Installieren {#install}

Unter Linux und unter macOS im Terminal (zum Aktualisieren erneut ausführen):

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

Unter macOS kann das Installationsprogramm fehlende Programme nicht selbst hinzufügen. Nennt es eines, etwa `jq`, installieren Sie es (zum Beispiel mit Homebrew) und führen das Installationsprogramm erneut aus.

Unter Windows in PowerShell (zum Aktualisieren erneut ausführen):

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Melden Sie sich dann an, mit dem Namen Ihres eigenen Servers, wenn Sie ihn selbst hosten:

```shell
procy login --host procy.sh
```

Die Verbindungen stellt ein kleines Programm her, das zu procy-cli gehört: unter Windows `procy.exe`, unter Linux und macOS `procy-drive`, das `procy` beim ersten Aufruf aus dem [Release](https://github.com/pohcee/procy-cli/releases) seiner Version herunterlädt und prüft. Es läuft unter Linux (64 und 32 Bit, Intel und ARM), macOS (Intel und Apple Silicon) und Windows. Alle Befehle finden Sie unter [procy-cli](/docs/api-and-cli/cli/).

Sie brauchen die Berechtigung **tunnels** und Zugriff auf das Gerät, genau wie für Tunnel in der Weboberfläche.

`procy` ist für Menschen gedacht. Für einen Rechner, der es nicht ausführen oder sich nicht anmelden kann, etwa ein Lagerterminal, verwenden Sie einen [Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/) (Beta).

## Einen Port weiterleiten {#forward-a-port}

```shell
procy forward erp-gateway 11112
procy forward --local 8443 web-01 443
procy forward web-01 192.168.1.50:80
```

`procy forward DEVICE [HOST:]PORT` lauscht auf Ihrem Computer, nur auf `localhost` (`127.0.0.1` und `::1`), und leitet jede Verbindung zu diesem Port an das Gerät weiter. Geben Sie einen Host an, um einen anderen Rechner im Netzwerk des Geräts zu erreichen; ohne Host ist es das Gerät selbst. Es gibt aus:

```text
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
```

* Der lokale Port ist der Port des Geräts, sofern Sie nicht mit `--local` einen anderen angeben. Ist er belegt, meldet `procy` das und beendet sich; es wählt nie selbst einen anderen Port.
* Es läuft, bis Sie Strg+C drücken. Es gibt kein Leerlauflimit. Es endet, wenn Sie sich abmelden, den Zugriff auf das Gerät verlieren oder das Gerät bzw. seine Einstellungen die Verbindung ablehnen. Ist der Server oder das Gerät kurz nicht erreichbar, lauscht es weiter (siehe [unten](#when-the-server-or-the-device-is-away-for-a-moment)).
* Richten Sie Ihr Programm auf `localhost:11112`.

## SSH, Dateien und Remotedesktop {#ssh-files-and-remote-desktop}

Diese Befehle nutzen dieselbe Verbindung und brauchen keinen Port auf dem Server:

```shell
procy ssh web-01
procy ssh web-01 "uptime"
procy scp ./backup.tar web-01:/tmp/
procy rsync ./site/ web-01:/var/www/site/
procy sshfs web-01:/home/admin ~/web-01
procy rdp office-pc
```

`procy rdp` lauscht auf einem freien lokalen Port, öffnet darauf Ihre Remotedesktop-App und beendet sich, wenn die App geschlossen wird.

**Unter Windows** brauchen `procy rdp`, `procy forward` und `procy clients` nichts weiter: SSH ist weder auf Ihrem Computer noch auf dem Gerät nötig. Nur `procy ssh` und `procy scp` verwenden den OpenSSH-Client von Windows; fehlt er, erklären sie, wie Sie ihn hinzufügen (Einstellungen → System → Optionale Features → OpenSSH-Client).

`procy rsync` und `procy sshfs` gibt es unter Linux und macOS.

## Direkt zum Gerät {#straight-to-the-device}

Normalerweise gehen die Daten über den Procy-Server, bis zum Gerät verschlüsselt. Sie können auch direkt von Ihrem Computer zum Gerät gehen, ohne den Server dazwischen, mit denselben Schlüsseln verschlüsselt. Sie zählen dann nicht als Datenverkehr Ihrer Organisation:

```shell
procy scp --path direct-first backup.tar web-01:/srv/
procy --path direct forward web-01 8443
export PROCY_PATH=direct-first
```

| `--path` | Was es tut |
| --- | --- |
| `relay` | Über den Procy-Server. |
| `direct-first` | Direkt, wo die Netzwerke es erlauben, sonst über den Server. |
| `direct` | Nur direkt. Ist das nicht möglich, beendet sich `procy` nach höchstens 15 Sekunden mit dem Exit-Code 5. |

* Mit `direct-first` wartet die erste Verbindung bis zu 4 Sekunden auf den direkten Weg, oder eine Sekunde, wenn das Gerät zuletzt nicht direkt erreicht wurde. Nach einem Fehlschlag gehen Verbindungen zu diesem Gerät 2 Minuten lang über den Server, ohne es erneut zu versuchen.
* Es funktioniert für `ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` und `connect`. Setzen Sie `--path` als erste Option oder vor den Befehl. `PROCY_PATH` legt es für alle Befehle fest.
* Ohne beides gilt die Wahl Ihrer Organisation: **Einstellungen → Organisation → Direkte Verbindungen → Verbindungen von Personen** oder, für Administratoren, `procy direct path`. Sie ist `relay`, sofern kein Administrator sie geändert hat. Sie ist eine Vorgabe und keine Regel: Ein Befehl kann einen anderen Weg wählen, und ein `procy` vor 1.17.0 geht immer über den Server.
* Die erste Zeile eines Befehls sagt, welchen Weg er genommen hat.
* Nötig sind `procy` 1.17.0 und Version 0.52.0 des Procy-Clients auf dem Gerät sowie eines Servers, den Sie selbst betreiben. Die Verbindung muss eine sein, die bis zum Gerät verschlüsselt ist.
* Ihr Zugriff zählt wie immer: Der Server macht die beiden Enden miteinander bekannt, und eine direkte Verbindung endet, wenn Ihre Anmeldung oder Ihr Zugriff endet.
* Eine direkte Verbindung [läuft nach einer Unterbrechung weiter](#connections-that-go-on-after-a-break) wie die anderen: wieder direkt oder, mit `direct-first`, über den Server, wenn es keinen direkten Weg mehr gibt.
* `procy mount` geht immer über den Server, der sich dafür beim Gerät anmeldet.

Was die Netzwerke erlauben müssen, steht unter [direkte Verbindungen](/docs/devices/direct-connections/#what-the-network-must-allow).

## Ihre eigene SSH-Konfiguration {#your-own-ssh-configuration}

`procy connect --stdio DEVICE [HOST:]PORT` verbindet seine Standardeingabe und -ausgabe mit dem Port des Geräts. Verwenden Sie es als `ProxyCommand`, zum Beispiel in `~/.ssh/config`:

```text
Host web-01.procy
    User admin
    HostKeyAlias procy-web-01
    ProxyCommand procy connect --stdio --scheme ssh -- web-01 22
```

Danach funktionieren `ssh web-01.procy`, `scp`, `rsync -e ssh`, Git, VS Code Remote und jedes andere Programm, das diese Datei liest, über Procy. `--scheme` benennt nur den Dienst in der [Tunnelaktivität](/docs/remote-access/tunnel-activity/).

`procy connect --check DEVICE PORT` fragt den Server nur, ob Sie sich verbinden dürfen, und gibt seine Antwort als JSON aus.

`procy connect` endet mit einem dieser Exit-Codes:

| Code | Bedeutung |
| --- | --- |
| `0` | erledigt |
| `1` | ein Fehler: das Netzwerk, ein Proxy, die Anmeldung ist abgelaufen |
| `2` | der Server oder das Gerät hat die Verbindung abgelehnt; `procy` versucht keinen anderen Weg |
| `3` | der Procy-Server ist dafür zu alt (siehe [ältere Server](#older-servers-and-devices)) |
| `4` | `--end-to-end` wurde angegeben, und die Verbindung wäre nicht bis zum Gerät verschlüsselt |
| `5` | `--path direct` wurde angegeben, und es gibt keine direkte Verbindung |

`procy ssh`, `scp`, `rsync` und `sshfs` beenden sich mit denselben Codes `2`, `4` und `5`, wenn sie sich nicht verbinden können; andernfalls enden sie mit dem Code von `ssh`, `scp`, `rsync` bzw. `sshfs`.

## Wenn Server oder Gerät kurz nicht erreichbar sind {#when-the-server-or-the-device-is-away-for-a-moment}

Der Procy-Server startet für ein Update neu, und Geräte verbinden sich ab und zu neu. `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` und `connect --stdio` warten beim Verbinden darauf und melden das in einer Zeile:

```text
The Procy server is stopping. Trying again for up to 60 s (Ctrl+C to stop).
```

* Sie warten bis zu 60 Sekunden, mit Pausen von 1 bis 8 Sekunden, die sich von Computer zu Computer unterscheiden, damit die Computer einer Organisation nicht alle gleichzeitig zurückkommen. Nur das Verbinden wird wiederholt: Nichts wird doppelt gesendet.
* Auf ein Gerät, das seit mehr als zwei Minuten offline ist, wird nicht gewartet.
* Ablehnungen werden nie wiederholt: Ihre Anmeldung, Ihr Zugriff, die Regeln Ihrer Organisation, die Einstellungen des Geräts. Das Warten schwächt `--end-to-end` nie ab und öffnet nie stattdessen einen Port-Tunnel.
* `PROCY_CONNECT_WAIT=SECONDS` legt die Wartezeit fest, `PROCY_CONNECT_WAIT=0` schaltet das Warten aus; `procy connect` und `procy forward` akzeptieren außerdem `--wait SECONDS`. `procy connect --check` antwortet sofort, sofern keine dieser Angaben gemacht wird.

### Verbindungen, die nach einer Unterbrechung weiterlaufen {#connections-that-go-on-after-a-break}

Eine Verbindung, die von Ihrem Computer bis zum Gerät verschlüsselt ist, läuft nach einer kurzen Unterbrechung auf ihrem Weg weiter: ein Neustart oder Update des Procy-Servers, der Load Balancer, der lange Verbindungen trennt, das Netzwerk des Geräts oder Ihres Computers, oder Ihr Computer, der kurz in den Ruhezustand geht. Das Gerät hält seine Verbindung zum Dienst (sshd, Remotedesktop, eine Datenbank) offen, während `procy` sich selbstständig neu verbindet, über einen beliebigen Server, und beide Seiten senden, was die andere verpasst hat. Ihr Programm sieht ein Stocken, nie eine Lücke oder eine Wiederholung: Die Shell ist dieselbe, eine Kopie läuft dort weiter, wo sie war.

```text
Connection to web-01 paused (server restarting); continuing…
Connection to web-01 continued after 7 s.
```

* Bei einer Pause unter 3 Sekunden wird nichts gemeldet; mit `--quiet` werden Pausen gar nicht gemeldet.
* Dafür sind Server 0.42.0, Procy-Client 0.42.0 auf dem Gerät und `procy` 1.13.0 oder neuer nötig. Mit älteren Versionen oder bei einem Gerät, auf dem es ausgeschaltet ist, funktionieren Verbindungen wie bisher. `PROCY_RESUME=0` schaltet es in `procy` aus. `PROCY_CONNECT_WAIT` ändert daran nichts.
* Das Gerät hält eine pausierte Verbindung 90 Sekunden lang, sofern seine Einstellungen nichts anderes vorgeben; `procy` versucht es so lange und 15 Sekunden mehr, zeitlich verteilt, damit nicht viele Computer gleichzeitig zurückkommen.
* Jeder neue Versuch wird wie eine neue Verbindung geprüft: Ihre Anmeldung, Ihr Zugriff, das Gerät ist nicht pausiert. Eine Ablehnung beendet die Verbindung, ebenso wenn der Server sie beendet (eine Abmeldung, verlorener Zugriff, das Übertragungslimit). Das Gerät muss denselben Schlüssel wie zuvor nachweisen, und nur Ihr `procy` kann die Verbindung fortsetzen: Dazu braucht es den Schlüssel Ihres Computers und ein Geheimnis, das der Server nie sieht. Ein Versuch, der auf einen anderen Schlüssel trifft, sendet nichts und gilt als fehlgeschlagen: Die nächsten Versuche laufen weiter, und wenn keiner rechtzeitig klappt, meldet `procy`, dass der Schlüssel nicht übereinstimmte.
* Verlieren Sie den Zugriff, während die Verbindung pausiert ist, beendet das Gerät sie. Der Procy-Server kann sie für niemanden fortsetzen.
* Ein selbst gehosteter Server kann dies mit `resume = false` im Abschnitt `[connect]` von `rportd.conf` ausschalten.
* Strg+C oder das Ende des Programms beendet eine pausierte Verbindung sofort; `procy` fordert das Gerät auf, seine Seite zu schließen, wenn es das Gerät erreichen kann, andernfalls schließt das Gerät sie am Ende seiner Haltezeit.
* Ein Neustart des Procy-Clients auf dem Gerät oder von `procy` selbst beendet die Verbindung: Dann ist sie verloren, wie unten beschrieben.

Wenn eine Verbindung verloren geht, nachdem sie offen war (sie konnte nicht weiterlaufen oder ist keine, die das kann):

* `procy ssh` im Terminal ohne Befehl verbindet sich neu, öffnet eine neue Shell und meldet, dass es eine neue ist. Das tut es höchstens dreimal hintereinander. Strg+C beendet es.
* `procy ssh` mit einem Befehl führt ihn nie ein zweites Mal aus. Es meldet, dass die Verbindung verloren ging und der Befehl möglicherweise abgeschlossen wurde oder auch nicht, und endet mit dem Code von `ssh` (`255`).
* `procy scp` und `procy rsync` kopieren erneut von vorn, höchstens dreimal, außer wenn eine Seite die Standardeingabe oder -ausgabe, eine Pipe oder eine Spezialdatei ist.
* `procy forward` und `procy rdp` lauschen weiter. Die offene Verbindung endet; neue Verbindungen warten auf den Server oder das Gerät, und eine wartende endet, sobald ihr Programm sie schließt.
* `procy sshfs` verbindet sich selbstständig neu, und jede neue Verbindung wartet wie oben beschrieben.

## Was die Meldungen bedeuten {#what-the-messages-mean}

Beim Verbinden meldet `procy`, welchen Weg die Verbindung nimmt. Es sagt nur, was für diese Verbindung zutrifft:

* **"Encrypted from this computer to DEVICE."** Der Procy-Client des Geräts ist aktuell genug, und die Verbindung ist von `procy` auf Ihrem Computer bis zum Gerät verschlüsselt. Procy-Server leiten diesen Datenverkehr verschlüsselt weiter und sehen seinen Inhalt nicht.
* **"Encrypted to Procy, and from Procy to DEVICE."** Der Procy-Client des Geräts ist älter. Die Verbindung ist von Ihrem Computer zum Procy-Server und von dort zum Gerät verschlüsselt; dazwischen kann der Server sie lesen, wie bei einem Tunnel.
* **"Not encrypted between this computer and Procy."** Erscheint anstelle des zweiten Satzes, wenn Ihr selbst gehosteter Server über `http://` erreicht wird. Richten Sie ihn mit `https://` ein.

Der erste Fall gilt nur für `procy forward`, `procy connect` und die darauf aufbauenden Befehle, zu einem Gerät mit aktuellem Client. Er gilt nicht für die Website (Browser-Terminal und Remotedesktop), [Laufwerke](/docs/remote-access/drives/), Port-Tunnel oder Geräte mit älterem Client.

Die [Tunnelaktivität](/docs/remote-access/tunnel-activity/) zeigt für jede Verbindung, wer sie geöffnet hat und welcher der ersten beiden Fälle vorlag.

### Nur bis zum Gerät verschlüsselt {#only-encrypted-to-the-device}

Um jede Verbindung abzulehnen, die nicht bis zum Gerät verschlüsselt wäre, fügen Sie `--end-to-end` hinzu oder setzen `PROCY_END_TO_END=1` für alle Befehle:

```shell
procy forward --end-to-end erp-gateway 11112
PROCY_END_TO_END=1 procy ssh web-01
```

`procy` beendet sich dann mit Exit-Code 4, bevor etwas gesendet wird, und weicht nie auf einen Port-Tunnel aus.

## Ältere Server und Geräte {#older-servers-and-devices}

* **Ein Gerät mit älterem Procy-Client** funktioniert weiter: Die Verbindung wird wie bei einem Tunnel hergestellt, und `procy` meldet "Encrypted to Procy, and from Procy to DEVICE." Aktualisieren Sie den Client auf dem Gerät, um das zu ändern. Wie bei einem Tunnel gilt: Hört Ihre Seite einer solchen Verbindung auf zu senden, beendet das Gerät die Verbindung in beide Richtungen. Ein Programm, das aufhört zu senden und dann auf den Rest der Antwort wartet, bekommt sie womöglich nicht vollständig. SSH, `scp` und `rsync` sind nicht betroffen.
* **Während die Procy-Server aktualisiert werden**, kann eine Verbindung einige Minuten lang "Encrypted to Procy, and from Procy to DEVICE." lauten, und `--end-to-end` beendet sich mit "The Procy server is being updated. Try again in a few minutes."
* **Ein älterer Procy-Server** kann keine Verbindung über Ihre Anmeldung herstellen. `procy forward`, `ssh`, `scp`, `rsync`, `sshfs` und `rdp` öffnen dann wie früher einen [On-Demand-Tunnel](/docs/remote-access/on-demand-tunnels/), der nur für Ihre Adresse offen ist, und melden das: "This Procy server can't connect through a sign-in yet; using a tunnel." Mit `--end-to-end` beenden sie sich stattdessen. Hat Ihre Organisation öffentliche Ports ausgeschaltet, gibt es keinen solchen Tunnel: Sie beenden sich mit "This Procy server can't connect through a sign-in, and public ports are off in your organization. Ask an administrator."
* **Eine abgelehnte Verbindung** (kein Zugriff, das Gerät ist offline, `tunnel_allowed` auf dem Gerät enthält den Port nicht) wird nie auf anderem Weg erneut versucht.

## Wenn öffentliche Ports ausgeschaltet sind {#with-public-ports-off}

`procy` braucht keinen öffentlichen Port. Schaltet Ihre Organisation [öffentliche Ports](/docs/hosted/organizations/#public-ports) aus, funktionieren `procy forward`, `connect`, `ssh`, `scp`, `rsync`, `sshfs` und `rdp` wie bisher, ebenso [`procy mount`](/docs/remote-access/drives/) und die Website.

Nur `procy tunnel` öffnet einen öffentlichen Port. Sind Ports ausgeschaltet, beendet es sich mit Exit-Code 2 und sagt, was stattdessen zu verwenden ist:

```text
$ procy tunnel web-01 443
Public ports are off in your organization. Use procy forward DEVICE PORT instead.
```

Bei einer IP-Liste, die die Organisation vorschreibt, oder einer, die zu weit gefasst ist, gibt es die Meldung des Servers aus. UDP braucht einen öffentlichen Port: `procy forward` überträgt nur TCP.

## Geräte, die ablehnen {#devices-that-refuse}

Ein Gerät kann in seiner `rport.conf` manche Verbindungen ablehnen (siehe [was das Gerät annimmt](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). `procy` beendet sich dann mit Exit-Code 2 und der Meldung des Servers und versucht keinen anderen Weg:

* **Ein Gerät, das keine Verbindungen über das procy von Personen annimmt:** "NAME doesn't accept connections from people's procy (its [connections] accept_people setting)." Nichts in `procy` erreicht es. Verwenden Sie die Website, sofern das Gerät sie annimmt.
* **Ein Gerät, das keine vom Server hergestellten Verbindungen annimmt,** akzeptiert trotzdem `procy forward`, `ssh` und `rdp`, verschlüsselt von Ihrem Computer bis zum Gerät. Eine Verbindung, die nicht bis zum Gerät verschlüsselt werden konnte, wird abgelehnt.

## Proxys {#proxies}

`procy` erreicht den Server über einen HTTPS-Proxy, wenn Sie einen festlegen:

* `HTTPS_PROXY` (oder `HTTP_PROXY`), zum Beispiel `http://proxy.example.com:3128`, mit `user:password@`, wenn der Proxy das verlangt. `NO_PROXY` listet Hosts auf, die ohne Proxy erreicht werden. Groß- und Kleinschreibung funktionieren beide.
* Unter Windows wird ohne diese Variablen der in den Internetoptionen eingestellte Proxy verwendet. Automatische Konfiguration (PAC-Skripte, WPAD) wird nicht unterstützt: Setzen Sie stattdessen `HTTPS_PROXY`.
* Der Proxy muss WebSocket-Verbindungen zu Ihrem Procy-Server zulassen.
* Ein Proxy, der TLS untersucht, legt sein eigenes Zertifikat vor. Fügen Sie dessen CA-Zertifikat dem Zertifikatspeicher Ihres Computers hinzu oder verweisen Sie mit `PROCY_CA_FILE` darauf (eine PEM-Datei mit einem oder mehreren Zertifikaten).

## Skripte und API-Tokens {#scripts-and-api-tokens}

Mit einem [API-Token](/docs/api-and-cli/api-authentication/) statt einer Anmeldung setzen Sie `PROCY_HOST` und `PROCY_CREDENTIALS` wie unter [procy-cli](/docs/api-and-cli/cli/#with-an-api-token) beschrieben. Das Token braucht den Bereich **Lesen + Schreiben**: Schreibgeschützte Tokens können keine Verbindung herstellen.

## Grenzen {#limits}

* Jede Verbindung ist eine HTTPS-Verbindung (ein WebSocket) zum Server. Bei gehostetem Procy beendet der Load Balancer sie nach 24 Stunden; `procy forward` lauscht weiter, und die nächste Verbindung ist eine neue.
* Nur TCP. Für UDP verwenden Sie einen [Port-Tunnel](/docs/remote-access/managing-tunnels/), sofern Ihre Organisation öffentliche Ports erlaubt.
* Ihr Computer braucht ausgehenden Port 443 zum Procy-Server, sonst nichts, außer die Daten gehen [direkt zum Gerät](#straight-to-the-device). Siehe [Netzwerkanforderungen](/docs/hosted/network-requirements/).
