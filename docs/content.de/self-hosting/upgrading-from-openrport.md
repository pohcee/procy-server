---
title: "Von OpenRPort auf Procy umsteigen"
weight: 120
slug: upgrading-from-openrport
source_hash: 36fd4a27c2e96580b0b51044ff23bc0feef5dca92aade34ad457d11f93e5d4b6
---

{{< toc >}}

Ein [OpenRPort](https://github.com/openrport/openrport)-Server lässt sich an Ort und Stelle auf Procy aktualisieren. Die Programme, die Konfigurationsdatei und das Datenverzeichnis behalten ihre Namen (`rportd`, `rport`, `/etc/rport/rportd.conf`), und Procy migriert die SQLite-Datenbanken bei seinem ersten Start.

## Was kompatibel bleibt {#what-stays-compatible}

* **Clients.** OpenRPort-Clients (getestet mit 0.9.14) verbinden sich unverändert mit einem Procy-Server, und ihre Tunnel, Befehle, Skripte und Datei-Uploads funktionieren weiter. Sie müssen die Clients nicht gleichzeitig mit dem Server aktualisieren. Ein Procy-Client verbindet sich auch mit einem OpenRPort-Server.
* **Daten.** Clients, Client-Zugangsdaten, Benutzer und Gruppen, gespeicherte Tunnel, Zeitpläne, Client-Gruppen, der Auftragsverlauf, gespeicherte Befehle und Skripte sowie der Vault werden übernommen. API-Tokens und Anmeldesitzungen bleiben gültig.
* **Konfiguration.** Jede OpenRPort-Einstellung wird weiterhin akzeptiert. Manche Werte werden jetzt abgelehnt oder brauchen eine zusätzliche Einstellung; siehe [Änderungen an der Konfiguration](#config-changes).

## Den Server aktualisieren {#upgrade-the-server}

1. Beenden Sie den Server: `sudo systemctl stop rportd`.
2. **Sichern Sie das Datenverzeichnis** (`data_dir` in `rportd.conf`, meist `/var/lib/rport`). Procy migriert die Datenbanken, und OpenRPort kann sie danach nicht mehr öffnen; die Sicherung ist also Ihr einziger Weg zurück.
3. Laden Sie `rportd_<version>_linux_x86_64.tar.gz` aus dem [neuesten Release](https://github.com/pohcee/procy-server/releases/latest) herunter und ersetzen Sie das Programm `rportd` (meist `/usr/local/bin/rportd`).
4. Starten Sie den Server: `sudo systemctl start rportd`. Clients verbinden sich selbstständig neu, und ihre Tunnel kommen zurück.
5. Startet er nicht, prüfen Sie das Protokoll (`journalctl -u rportd`). Jeder Konfigurationsfehler nennt die betroffene Einstellung; siehe [Änderungen an der Konfiguration](#config-changes).

Die Weboberfläche von OpenRPort ist mit Procy nicht getestet. Installieren Sie stattdessen die [Procy-Weboberfläche](/docs/self-hosting/web-ui/).

## Änderungen an der Konfiguration {#config-changes}

### Beispielwerte werden abgelehnt {#example-values-are-refused}

Procy startet nicht mit den Platzhalterwerten aus der Beispielkonfiguration:

| Einstellung | Abgelehnter Wert |
| ------- | ------------- |
| `[server] key_seed` | `<YOUR_SEED>` |
| `[server] auth` | `clientAuth1:1234` |
| `[api] auth` | `admin:foobaz` |
| `[api] jwt_secret` | `<YOUR_SECRET>`, der Beispielwert aus der Dokumentation oder alles, was kürzer als 16 Zeichen ist |

Verwendet Ihr Server noch einen davon, brauchen Sie neue Werte, und zwei der Änderungen betreffen Ihre Clients:

* **Ein neuer `key_seed` gibt dem Server einen neuen Fingerabdruck.** Aktualisieren Sie `fingerprint` in der `rport.conf` jedes Clients, sonst verweigern Clients die Verbindung mit `ssh: handshake failed: invalid fingerprint`.
* **Neue Client-Zugangsdaten** in `[server] auth` bedeuten, dass Sie `auth` in der `rport.conf` jedes Clients aktualisieren müssen.

Bei `jwt_secret` können Sie die Zeile auch löschen. Procy erzeugt dann ein Geheimnis und speichert es im Datenverzeichnis, wodurch alle einmal abgemeldet werden.

### Header-Authentifizierung braucht vertrauenswürdige Proxys {#header-authentication-needs-trusted-proxies}

Melden Sie Benutzer über einen Reverse Proxy mit `[api] auth_header` an, listen Sie die Adressen der Proxys in `[api] trusted_proxies` auf, zum Beispiel `trusted_proxies = ["127.0.0.1"]`. Ohne das startet Procy nicht. Außerdem:

* Unbekannte Benutzer werden bei ihrer ersten Anmeldung nicht angelegt, sofern Sie nicht `create_missing_users = true` setzen. OpenRPort legte sie immer an, wenn Header-Authentifizierung eingeschaltet war.
* So angelegte Benutzer bekommen keine Gruppe, sofern Sie nicht `default_user_group` setzen. OpenRPort steckte sie in Administrators.

### Client-IP-Adressen hinter einem Reverse Proxy {#client-ip-addresses-behind-a-reverse-proxy}

Procy liest `X-Forwarded-For` nur von den Adressen in `[api] trusted_proxies`. Liegt die API hinter einem Reverse Proxy und ist diese Einstellung leer, startet der Server zwar, aber Audit-Protokoll, Sitzungen und Anmeldesperren halten die Adresse des Proxys statt der des Benutzers fest. Fügen Sie den Proxy zu `trusted_proxies` hinzu.

## Änderungen an Berechtigungen {#permission-changes}

### Benutzer aus `auth` oder `auth_file` sind jetzt nur Administratoren vorbehalten {#users-from-auth-or-auth_file-are-now-admin-only}

OpenRPort ließ Benutzer außerhalb der Gruppe Administrators Befehle ausführen, Tunnel öffnen und den Vault lesen, wenn ihre Benutzer aus `[api] auth` oder `auth_file` stammten, wo keine Gruppenberechtigungen gespeichert werden können. Procy lehnt das ab. Nur Administrators können Befehle, Skripte, Tunnel, den Vault und Zeitpläne verwenden, und der Server protokolliert beim Start eine Warnung.

Haben Sie Benutzer ohne Administratorrechte, verschieben Sie sie in eine [Benutzerdatenbank](/docs/self-hosting/user-authentication/) mit `auth_group_details_table`, wo Sie ihren Gruppen die nötigen Berechtigungen geben können. Die Alternative ist, sie zu Administrators hinzuzufügen.

### Befehle und Skripte teilen sich eine Berechtigung {#commands-and-scripts-share-one-permission}

Die separate Berechtigung `scripts` gibt es nicht mehr. Eine Gruppe, die Befehle ausführen darf, darf auch Skripte ausführen. Clients setzen weiterhin ihre eigenen Einstellungen durch, ein Client mit ausgeschalteten Remote-Skripten lehnt Skripte also weiterhin ab.

## Weitere Unterschiede {#other-differences}

* **Die Kopplung ist integriert.** Die Einzeiler unter „Client installieren“ verwenden pairing.openrport.io nicht mehr. Aktivieren Sie die eigene [Kopplung](/docs/devices/client-pairing/) von Procy mit dem Abschnitt `[pairing]`.
* **Integrierte Bibliothekseinträge.** Beim ersten Start fügt Procy der Befehls- und Skriptbibliothek einige Einträge hinzu, etwa Client-Updates und Betriebssystem-Updates.
* **Postgres.** SQLite bleibt der Standard. Um später zu Postgres zu wechseln, siehe [Postgres und Cluster](/docs/self-hosting/postgres/).
