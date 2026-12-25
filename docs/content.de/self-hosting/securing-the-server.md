---
title: "Den Server absichern"
weight: 40
slug: securing-the-server
source_hash: 1ca2d0845c4b3c2eac486d5c598b399fa23531201739c77fdcde10b163335f14
---
{{< toc >}}

Härten Sie einen selbst gehosteten Procy-Server: was er standardmäßig schützt und was Sie ergänzen sollten. Auf [procy.sh](https://procy.sh) ist das bereits für Sie erledigt.

Ein Server stellt meist zwei TCP-Ports zum Internet hin bereit:

* den **Client-Listener** (`[server] address`, standardmäßig Port 8080), mit dem sich Clients verbinden;
* die **API** (`[api] address`), die auch die Weboberfläche ausliefert.

Beide verlangen eine Authentifizierung, starke Passwörter schützen Sie also. Anmeldeversuche kosten den Server trotzdem etwas Arbeit, daher bremst und sperrt er Passwortrater, und Sie können sie mit [fail2ban](https://www.fail2ban.org/) auf Netzwerkebene sperren.

## Geheimnisse {#secrets}

`rportd` verweigert den Start mit den Platzhaltern und Beispielwerten aus `rportd.example.conf` und dieser Dokumentation (`<YOUR_SEED>`, `<YOUR_SECRET>`, das dokumentierte Beispiel-JWT-Geheimnis, `admin:foobaz`, `clientAuth1:1234`) sowie mit einem `jwt_secret`, das kürzer als 16 Zeichen ist.

Ist `jwt_secret` leer, erzeugt `rportd` beim ersten Start eines und speichert es als `rportd-jwt-secret.txt` (Modus 0600) im Datenverzeichnis. Halten Sie diese Datei privat und sichern Sie sie mit dem Rest des Datenverzeichnisses. Setzen Sie `jwt_secret` nur dann selbst, wenn mehrere Server dieselben Tokens akzeptieren müssen (zum Beispiel `openssl rand -hex 32`); auf [Postgres](/docs/self-hosting/postgres/) ist es erforderlich.

## Der Client-Listener {#the-client-listener}

### Standardschutz {#default-protection}

Diese Standardwerte in `[server]` schützen vor dem Erraten von Passwörtern:

```text
  ## Clients wait this many seconds between failed logins, per client auth id.
  #client_login_wait = 2.0
  ## After this many failed logins in a row, the source IP is banned for ban_time seconds (HTTP 423).
  #max_failed_login = 5
  #ban_time = 3600
```

Die Zähler werden nur bei einer erfolgreichen Anmeldung oder einem Neustart zurückgesetzt. Sperren gelten pro IP-Adresse: Teilen sich mehrere Clients eine Internetverbindung und hat einer davon ein falsches Passwort, werden die anderen bei ihrer Neuverbindung ebenfalls gesperrt. Kommen alle Clients über einen Load Balancer, teilen sie sich dessen Adresse; setzen Sie dort `max_failed_login = 0`, um die IP-Sperre auszuschalten (die Wartezeit pro ID gilt weiterhin).

{{< hint type=note >}}
Abgelehnte Anmeldungen sind keine Fehler und werden daher auf der Protokollstufe `error` nicht protokolliert. Setzen Sie `log_level = "info"` in `[logging]`, um sie zu sehen; das braucht auch fail2ban.
{{< /hint >}}

### Mit fail2ban sperren {#ban-with-fail2ban}

Zwei Arten von Besuchern lohnt es sich auf dem Client-Port zu sperren:

* **Passwortrater.** Das Protokoll zeigt `Failed login attempt for client auth id "abc", forcing to wait for 2s (<ip>)` und, nach der Sperre, `Maximum of 5 login attempts reached. Visitor (<ip>) banned.`
* **Scanner.** Das Internet ist voller Scanner, die nach verwundbaren Webanwendungen suchen. Sie erhalten auf dem Client-Port HTTP 404, was einem Procy-Client nie passiert; jede IP, die ein 404 verursacht, kann also gesperrt werden. Finden Sie sie mit `egrep " 404 [0-9]+\w+ \(.*\)" /var/log/rport/rportd.log`.

Legen Sie den Filter `/etc/fail2ban/filter.d/rportd-client-connect.conf` an:

```text
# Fail2Ban-Filter für den Client-Listener von rportd
[Definition]
failregex = 404 [0-9]+\w+ \(<HOST>\)
            Failed login attempt for client auth id .* \(<HOST>\)$
            Visitor \(<HOST>\) banned
```

Testen Sie ihn:

```shell
fail2ban-regex /var/log/rport/rportd.log /etc/fail2ban/filter.d/rportd-client-connect.conf
```

Die Ausgabe zählt die passenden Zeilen, also die Anfragen, die gesperrt würden. Legen Sie dann das Jail `/etc/fail2ban/jail.d/rportd-client-connect.conf` an. Setzen Sie `port` auf den Port Ihres Client-Listeners (`grep "address =" /etc/rport/rportd.conf`):

```text
[rportd-client-connect]
enabled  = true
port     = 8080
filter   = rportd-client-connect
logpath  = /var/log/rport/rportd.log
# eine IP für eine Stunde sperren nach zwei Treffern innerhalb von 20 Sekunden
maxretry = 2
findtime = 20
bantime  = 3600
```

Starten Sie fail2ban mit `systemctl restart fail2ban` neu und prüfen Sie das Jail mit `fail2ban-client status rportd-client-connect`.

{{< hint type=caution >}}
fail2ban bringt viele Standardregeln mit, und das SSH-Jail ist standardmäßig eingeschaltet. Um nur das Jail `rportd-client-connect` zu betreiben, behalten Sie in `/etc/fail2ban/jail.d/` nur dessen Datei (unter Debian löschen Sie `defaults-debian.conf` oder kommentieren sie aus). `fail2ban-client status` zeigt, welche Jails aktiv sind.
{{< /hint >}}

## Die API {#the-api}

### HTTPS verwenden {#use-https}

Stellen Sie API und Weboberfläche nie über unverschlüsseltes HTTP bereit. Verwenden Sie die integrierte [HTTPS-Unterstützung oder ACME](/docs/self-hosting/securing-rportd-with-https/) oder einen TLS-Reverse-Proxy.

### Erraten von Passwörtern {#password-guessing}

Die API hat ihren eigenen Schutz in `[api]`:

```text
  ## Users wait this many seconds between failed logins, per username.
  #user_login_wait = 2.0
  ## After this many failed logins, the source IP is banned for ban_time seconds.
  #max_failed_login = 5
  #ban_time = 3600
```

Sperren gelten pro IP-Adresse. Hinter einem Reverse Proxy listen Sie den Proxy in `trusted_proxies` auf; andernfalls teilen sich alle Benutzer die Adresse des Proxys, und die fehlgeschlagenen Anmeldungen eines Benutzers sperren alle. Siehe [Hinter einem Reverse Proxy](/docs/self-hosting/securing-rportd-with-https/#behind-a-reverse-proxy).

Als zusätzliche Schutzschicht schalten Sie die [Zwei-Faktor-Authentifizierung](/docs/self-hosting/user-authentication/#two-factor-auth) ein oder lassen Benutzer sich [mit Google oder Microsoft anmelden](/docs/self-hosting/oidc/), die ihren eigenen zweiten Faktor anwenden (die Bestätigung in zwei Schritten von Google, die mehrstufige Authentifizierung von Microsoft).

### Benutzer und Berechtigungen {#users-and-permissions}

* Benutzer, die keine Administratoren sind, können nur verwenden, was ihre Benutzergruppen erlauben. Kann der Benutzerspeicher keine Gruppenberechtigungen halten (eine JSON-Datei `auth_file` oder ein einzelner Benutzer), können nur Administratoren Befehle und Skripte ausführen, Tunnel anlegen oder den Vault, den Zeitplaner und Uploads verwenden. Siehe das [Berechtigungsmodell](/docs/hosted/permissions-model/).
* Bei [delegierter Authentifizierung](/docs/self-hosting/user-authentication/#delegated-authentication) wird `auth_header` nur von `trusted_proxies` akzeptiert, und Benutzer werden nur mit `create_missing_users = true` spontan angelegt.
* Neue Passwörter brauchen mindestens `password_min_length` Zeichen (standardmäßig 14) und müssen die Prüfung `password_zxcvbn_minscore` bestehen.
* Das Löschen eines Benutzers beendet sofort seine Sitzungen und widerruft seine API-Tokens.

### Audit-Protokoll {#audit-log}

Jede Aktion über die API wird im Audit-Protokoll festgehalten (`enable_audit_log`, standardmäßig eingeschaltet). Setzen Sie `use_ip_obfuscation = true`, wenn das Speichern vollständiger IP-Adressen Ihren Datenschutzregeln widerspricht.

## Tunnel-Ports {#tunnel-ports}

Jeder [Port-Tunnel](/docs/remote-access/managing-tunnels/) öffnet einen öffentlichen Port auf dem Server, im Bereich von `[server] used_ports`, geschützt nur durch seine IP-Liste. Personen brauchen sie nicht: `procy` und die Website verbinden sich über eine Anmeldung über den Port der API.

* **Lassen Sie Organisationen sie ausschalten.** Jede Organisation wählt auf ihrer Seite „Organisation“ zwischen „Aus“, „Mit IP-Liste“ (kein Eintrag weiter gefasst als /8 für IPv4, /32 für IPv6) und „Für alle offen“. `[public_ports] max` in `rportd.conf` begrenzt die Wahl für alle; siehe [Öffentliche Ports](/docs/self-hosting/fine-tuning-the-server/#public-ports). Mit `max = "off"` schließen Sie den Tunnelbereich auch in der Firewall.
* **Eine IP-Liste lässt nach Adresse zu.** Jeder hinter einer erlaubten Adresse kommt herein, etwa alle Computer hinter der NAT-Adresse eines Büros.
* **Behalten Sie sie im Blick** in der [Tunnelaktivität](/docs/remote-access/tunnel-activity/): wer sich verbunden hat, von wo, und die Tunnel, die für jede Adresse offen sind.

## Was ein Gerät ablehnt {#what-a-device-refuses}

Die eigene `rport.conf` eines Geräts kann Verbindungen ablehnen, die der Server selbst herstellt (`accept_from_server = false`: Terminal, Desktop und Dateien der Website, Laufwerke, Port-Tunnel), sowie Verbindungen von `procy` einer Person (`accept_people = false`). Das Gerät setzt das durch, egal was der Server tut. Befehle, Skripte und Dateiempfang sind nicht betroffen. Um einen Server unter fremder Kontrolle fernzuhalten, setzt ein Standort beides auf `false`. Siehe [was das Gerät annimmt](/docs/devices/install-and-run-a-client/#what-the-device-accepts).
