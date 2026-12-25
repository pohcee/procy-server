---
title: "Remotedesktops auf Ihrem eigenen Server (guacd)"
weight: 45
slug: remote-desktop
source_hash: d08dba2f335446cea9ae64f0751bca50a8412e513e4e61c40a3f0c3601f327ad
---
{{< toc >}}

[Remotedesktops im Browser](/docs/remote-access/remote-desktop/) brauchen ein weiteres Programm auf dem Server: `guacd` 1.6 oder neuer, den Teil von [Apache Guacamole](https://guacamole.apache.org/), der RDP spricht. Sonst brauchen Sie nichts von Guacamole. Solange `guacd` nicht eingerichtet ist, bietet Procy keine Remotedesktops an.

## So funktioniert es {#how-it-works}

{{< mermaid class="text-center">}}
flowchart LR
  0[Browser] -->|HTTPS| 1[Procy-Server] -->|Port 4822| 2[guacd] -->|ein Port pro Desktop| 1 -->|bestehende Verbindung| 3[Procy-Client] --> 4[RDP]
{{< /mermaid >}}

`guacd` verbindet sich nie mit einem Gerät. Für jeden Desktop öffnet `rportd` auf `127.0.0.1` einen Port, der genau eine Verbindung annimmt, und diese muss ein Geheimnis vorweisen, das nur die `guacd`-Verbindung dieses Desktops erhalten hat. Andere Programme auf dem Rechner kommen über diesen Port nicht weiter.

`guacd` liest, was entfernte Rechner senden, und ist in C geschrieben. Betreiben Sie es daher **eingezäunt**: ohne Privilegien und so, dass es sich mit nichts anderem verbinden kann als mit den Ports von `rportd`. Andernfalls kann ein bösartiger Rechner, der in `guacd` einbricht, von dort Ihre Datenbank, Ihr internes Netzwerk oder den Metadatenserver Ihrer Cloud erreichen. Die folgenden Schritte richten das ein.

## Ein guacd oder eines pro Desktop {#one-guacd-or-one-for-each-desktop}

Der Zaun hält `guacd` von allem anderen fern, aber nicht die Desktops voneinander. `guacd` hat einen Prozess pro Desktop, und jeder Prozess erbt die offenen Verbindungen der anderen und den Port, an dem neue ankommen. Bei einem einzigen `guacd` **müssen Sie daher davon ausgehen, dass ein Rechner, der in den Prozess seines Desktops einbricht, alle Desktops auf diesem Server hat**: Er kann die offenen sehen und steuern und Benutzername und Passwort derer erhalten, die danach geöffnet werden.

* **Ein `guacd`** (Schritte 1 bis 4) ist einfach. Verwenden Sie es, wenn ohnehin alle Ihre Benutzer alle Ihre Geräte verwenden dürfen und Sie den Geräten vertrauen.
* **Eines pro Desktop** ([unten](#one-guacd-for-each-desktop)) hält sie getrennt. Verwenden Sie das, wenn sich Personen, die einander nicht vertrauen, oder Rechner, die Sie nicht kontrollieren, den Server teilen.

## 1. Den Zaun einrichten {#1-set-up-the-fence}

Das funktioniert mit `nftables` (`apt install nftables` oder `dnf install nftables`) für ein `guacd`, das unter der Benutzer-ID 4822 läuft. Speichern Sie es als `/etc/guacd.nft`:

```shell
#!/usr/sbin/nft -f
# Womit sich guacd verbinden darf: die Ports von rportd für Desktops ([remote_desktop] bridge_ports), und sonst nichts.
table inet guacd_fence
delete table inet guacd_fence
table inet guacd_fence {
  chain output {
    type filter hook output priority filter; policy accept;
    meta skuid 4822 jump guacd
    oifname "lo" ip daddr 127.0.0.1 tcp dport 31000-31099 ct state new meta skuid != 4822 reject with tcp reset
  }
  chain guacd {
    ct state established accept
    oifname "lo" ip daddr 127.0.0.1 tcp dport 31000-31099 accept
    counter reject
  }
}
```

Laden Sie es beim Hochfahren, bevor irgendetwas `guacd` starten kann. Speichern Sie dazu Folgendes als `/etc/systemd/system/guacd-fence.service`:

```ini
[Unit]
Description=What guacd may connect to
After=nftables.service
PartOf=nftables.service
Before=docker.service guacd.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f /etc/guacd.nft

[Install]
WantedBy=multi-user.target
```

```shell
systemctl daemon-reload
systemctl enable --now guacd-fence
```

`nftables.service` entfernt beim Starten oder Neuladen alle Regeln. Lassen Sie es den Zaun erneut laden oder `guacd` stoppen, falls das fehlschlägt, mit `systemctl edit nftables` (für das Paket schreiben Sie `systemctl stop guacd` statt `docker stop guacd`):

```ini
[Service]
ExecStartPost=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
ExecReload=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
```

Ersetzt ein anderes Werkzeug auf Ihrem Server alle Regeln, etwa Ihr eigenes `nft flush ruleset`, binden Sie die Datei auch dort ein.

## 2. guacd installieren {#2-install-guacd}

### Mit Docker {#with-docker}

```shell
docker run -d --name guacd --restart unless-stopped \
  --network host --user 4822:4822 \
  --read-only --tmpfs /tmp -e HOME=/tmp \
  --cap-drop ALL --security-opt no-new-privileges \
  --memory 1g --memory-swap 1g --pids-limit 1024 \
  guacamole/guacd:1.6.0 -b 127.0.0.1 -l 4822 -L warning
```

Verwenden Sie es genau so: `--network host` zusammen mit `--user 4822:4822` ist das, worauf der Zaun wirkt, und `-b 127.0.0.1` verhindert, dass sich andere damit verbinden. Veröffentlichen Sie den Port nicht mit `-p`. Mit rootless Docker oder User Namespaces (`userns-remap`) greift der Zaun nicht, weil die Benutzer-ID auf dem Server eine andere ist.

### Als Paket {#as-a-package}

EPEL 9 und 10 (RHEL, AlmaLinux, Rocky Linux) haben `guacd` 1.6. Die Pakete von Debian und Ubuntu sind älter oder fehlen; verwenden Sie dort Docker.

```shell
dnf install epel-release
dnf install guacd libguac-client-rdp
groupadd --system --gid 4822 procy-guacd
useradd --system --uid 4822 --gid 4822 --no-create-home --shell /sbin/nologin procy-guacd
```

Geben Sie ihm mit `systemctl edit guacd` die Benutzer-ID des Zauns und nehmen Sie ihm, was es nicht braucht:

```ini
[Service]
User=4822
Group=4822
ExecStart=
ExecStart=/usr/sbin/guacd -f -b 127.0.0.1 -l 4822 -L warning
Environment=HOME=/tmp
MemoryMax=1G
CapabilityBoundingSet=
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
```

Dann `systemctl enable --now guacd`.

## 3. Den Server konfigurieren {#3-configure-the-server}

Fügen Sie Folgendes zu `rportd.conf` hinzu und starten Sie `rportd` neu:

```toml
[remote_desktop]
  guacd_address = "127.0.0.1:4822"
  ## the ports that the fence allows
  bridge_ports = "31000-31099"
  ## how many desktops may be open at once, of all users
  max_sessions = 10
  ## how many of them one organization may have; without it, all
  # max_sessions_per_organization = 5
```

Ein Benutzer kann höchstens die Hälfte von `max_sessions` haben, damit niemand die anderen aussperrt. Sind alle belegt, macht der Desktop eines Tabs, der vor mehr als 30 Sekunden geschlossen wurde, Platz für einen neuen, oder nach 3 Sekunden für einen neuen desselben Benutzers.

Lassen Sie `guacd` auf demselben Rechner wie `rportd`: Die Verbindung zwischen beiden ist nicht verschlüsselt, und Passwörter laufen darüber.

`GET /api/v1/status` meldet jetzt `"remote_desktop": true` unter `capabilities`, und Geräte mit Windows haben die Schaltfläche **Remotedesktop**. Falls nicht, suchen Sie im Protokoll von `rportd` nach `guacd`.

Das ist nicht die `guacd_address` des Abschnitts `[server]`, die für [RDP-Tunnel mit Proxy](/docs/remote-access/rdp-proxy/) gedacht ist. Beide können dasselbe `guacd` verwenden, aber mit diesem Zaun funktionieren diese Tunnel nicht.

## 4. Den Zaun prüfen {#4-check-the-fence}

Jeder dieser Befehle muss sofort fehlschlagen. `4822` ist der Benutzer, unter dem `guacd` läuft:

```shell
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 https://example.com
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 http://127.0.0.1:3000   # die Adresse Ihrer Procy-API
```

Versuchen Sie es nach `systemctl reload nftables` erneut.

## Ein guacd pro Desktop {#one-guacd-for-each-desktop}

Jedes `guacd` bedient dann jeweils einen Desktop, mit eigenem Benutzer und eigenem Netzwerk, in dem es nichts gibt außer `rportd`. Bevor es einen weiteren Desktop bedient, beendet `systemd` alle seine Prozesse und sein Netzwerk und startet es neu. `rportd` wartet darauf und gibt nie ein Passwort an ein `guacd`, das zuvor einen Desktop hatte. Es fordert den Neustart über einen Unix-Socket an, den nur `rportd` verwenden kann und der nichts anderes kann.

Sie brauchen Linux mit `systemd` 252 oder neuer, `nftables` und `iproute2` sowie Docker oder das Paket von `guacd` 1.6. `rportd` muss als Benutzer `rport` laufen. Die Dateien liegen in [opt/guacd/each](https://github.com/pohcee/procy-server/tree/main/opt/guacd/each). Tun Sie Folgendes anstelle der Schritte 1 bis 4:

```shell
git clone --depth 1 https://github.com/pohcee/procy-server
cd procy-server/opt/guacd/each
./install.sh docker 3    # oder: ./install.sh package 3
```

Die Zahl gibt an, wie viele Desktops gleichzeitig offen sein können. Mit `docker` wird das Image nur heruntergeladen und nach `/opt/guacd` entpackt: Es läuft kein Container, weil Container mit `--network host` einander offene Verbindungen übergeben könnten. `guacd` läuft als die Dienste `guacd@4831`, `guacd@4832` und so weiter. Führen Sie das Skript für eine andere Zahl erneut aus oder mit einem neueren Image in `GUACD_IMAGE`.

Fügen Sie dann Folgendes zu `rportd.conf` hinzu und starten Sie `rportd` neu:

```toml
[remote_desktop]
  ## one guacd at each of these ports
  guacd_address = "127.0.0.1:4831-4833"
  guacd_restart_socket = "/run/guacd-restart.sock"
  ## one port for each guacd: the same numbers with a 2 in front
  bridge_ports = "24831-24833"
```

Nur ein `rportd` darf einen Satz von `guacd` verwenden.

Zum Prüfen führen Sie `./test.sh` als root aus, während niemand einen Desktop offen hat. Es versucht, was ein `guacd` tun könnte, in das eingebrochen wurde, etwa Ihre Datenbank zu erreichen oder seinen Port an ein anderes weiterzugeben, und es beendet alle Desktops. Jede Zeile meldet `ok`, `WRONG` oder `SKIP` für das, was Ihr Rechner nicht prüfen kann. Es braucht `python3` und mindestens drei `guacd`.

Protokolliert `rportd`, dass der Dienstmanager abgelehnt hat, sagt `journalctl -u 'guacd-restart@*'` warum. `rportd` verwendet dieses `guacd` dann nicht und versucht es alle 15 Sekunden erneut.

## Arbeitsspeicher {#memory}

Ein Desktop mit 1920 × 1080 braucht etwa 80 MB: 75 MB in `guacd` und 5 MB in `rportd`, gemessen mit `xrdp`. Ein `guacd` ohne Desktop braucht 10 MB. Mit einem `guacd` pro Desktop kommen 3 MB für seine Verbindungen hinzu. Windows kann bis zu 100 MB mehr belegen, weil es Bilder auf der anderen Seite vorhält, um sie nur einmal zu senden. Planen Sie also 200 MB pro Desktop ein. Der größte Desktop, 3840 × 2160, braucht mit `xrdp` etwa 260 MB; planen Sie 400 MB ein, wenn Ihre Benutzer solche Bildschirme haben. `max_sessions` mal diesen Wert braucht `guacd`; sein Speicherlimit oben sollte dazu passen.

Ein Desktop, auf dem sich wenig bewegt, braucht kaum CPU. Einer, der ein Video im Vollbild zeigt, belegt einen ganzen CPU-Kern oder mehr. Geben Sie `guacd` auf einem kleinen Server, der auch Ihre Geräte bedient, ein Limit (`--cpus 1.5` oder `CPUQuota=150%` für das Paket).

## Reverse Proxy {#reverse-proxy}

Lassen Sie WebSockets unter `/api/v1/ws/` lange offen, zum Beispiel mit `proxy_read_timeout 24h;` in nginx, wie für das [Terminal](/docs/remote-access/terminal/#self-hosted-settings). Bei mehreren API-Prozessen braucht jeder sein eigenes `guacd` und eigene Ports auf seinem Rechner, und der Load Balancer muss einen Browser jedes Mal an denselben Prozess senden (Cookie-Affinität). Ohne das fordert ein Desktop, der seine Verbindung verliert, zum erneuten Verbinden auf.

## Updates {#updates}

`guacd` ist jedem Rechner ausgesetzt, mit dem sich Ihre Benutzer verbinden. Verfolgen Sie die [Sicherheitsmeldungen von Guacamole](https://guacamole.apache.org/security/) und aktualisieren Sie es bald nach einer Korrektur. Offene Desktops enden, wenn es neu startet; Benutzer verbinden sich erneut und finden ihre Programme so vor, wie sie sie verlassen haben.
