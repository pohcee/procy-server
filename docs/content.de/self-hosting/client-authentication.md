---
title: 'Client-Authentifizierung'
weight: 50
slug: client-authentication
source_hash: 92ca97f96e69a5532e7bb4cec7e392172ae799c14ab265c818c6329442672eaf
---

{{< toc >}}

Legen Sie fest, wo ein selbst gehosteter Server die Zugangsdaten aufbewahrt, mit denen sich Clients anmelden: eine Client-Auth-ID und ein Passwort. Auf [procy.sh](https://procy.sh) und auf jedem Server mit [Postgres](/docs/self-hosting/postgres/) liegen die Zugangsdaten in der Datenbank, und Sie verwalten sie auf der Seite **Gerätezugangsdaten** der Weboberfläche oder über die API; diese Seite können Sie überspringen.

Ein eigenständiger Server liest Client-Zugangsdaten aus einer von drei Quellen:

1. eine einzelne Zugangskennung in der Konfigurationsdatei;
2. eine JSON-Datei;
3. eine Datenbanktabelle.

Verwenden Sie nur eine; Sie können sie nicht mischen. Mit einer Datei oder einer Tabelle können Sie Zugangsdaten über die API und die Oberfläche verwalten.

## Eine einzelne Zugangskennung {#a-single-credential}

{{< hint type=caution >}}
Nicht für die Produktion. Teilen sich alle Clients dieselben Zugangsdaten, können Sie keinen einzelnen Client aussperren, und wird das Passwort bekannt, müssen Sie jeden Client neu konfigurieren.
{{< /hint >}}

Im Abschnitt `[server]` von `rportd.conf`:

```text
auth = "rport:a-strong-password12345"
```

`rportd` verweigert den Start mit den Beispiel-Zugangsdaten `clientAuth1:1234` aus `rportd.example.conf`. Starten Sie `rportd` neu, um die Änderung zu übernehmen.

Ein Client übergibt die Zugangsdaten auf eine von drei Arten; die erste gefundene gilt:

1. auf der Kommandozeile: `--auth rport:a-strong-password12345`;
2. in seiner Konfigurationsdatei, im Abschnitt `[client]`: `auth = "rport:a-strong-password12345"`;
3. über die Umgebungsvariable `RPORT_AUTH`.

## Eine Datei {#a-file}

Für eigene Zugangsdaten pro Client legen Sie eine JSON-Datei an, zum Beispiel `/var/lib/rport/client-auth.json`:

```json
{
    "client1": "yienei5Ch-quoo3Eiv",
    "client2": "ieRi1Noo2-Thaech4u",
    "client3": "Oow8ooqu-ahGh2iet"
}
```

und verweisen im Abschnitt `[server]` darauf:

```text
auth_file = "/var/lib/rport/client-auth.json"
```

`rportd` liest die Datei nur beim Start; Änderungen während des Betriebs wirken erst nach einem Neustart. Um die Zugangsdaten über die API und die Oberfläche zu verwalten, machen Sie die Datei für den Benutzer `rport` beschreibbar (`chown rport /var/lib/rport/client-auth.json`).

## Eine Datenbanktabelle verwenden {#using-a-database-table}

Richten Sie zuerst die Datenbankverbindung im Abschnitt `[database]` von `rportd.conf` ein. MySQL/MariaDB und SQLite werden unterstützt; die [Beispielkonfiguration](https://github.com/pohcee/procy-server/blob/main/rportd.example.conf) erklärt die Einstellungen. Legen Sie die Tabelle selbst an:

{{< tabs "create-table" >}}
{{< tab "MySQL/MariaDB" >}}

```sql
CREATE TABLE `clients_auth` (
  `id` varchar(100) PRIMARY KEY,
  `password` varchar(100) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
```

{{< /tab >}}
{{< tab "SQLite" >}}

```sql
CREATE TABLE `clients_auth` (
  `id` varchar(100) PRIMARY KEY,
  `password` varchar(100) NOT NULL
);
```

{{< /tab >}}
{{< /tabs >}}

Nennen Sie dann die Tabelle im Abschnitt `[server]` und starten Sie `rportd` neu:

```text
auth_table = "clients_auth"
```

## Auf Postgres {#on-postgres}

Auf einem Server mit `[storage] backend = "postgres"` werden die Einstellungen `auth`, `auth_file` und `auth_table` abgelehnt: Zugangsdaten werden in Postgres als argon2id-Hashes gespeichert. Wenn Sie welche anlegen, wird das Passwort einmal angezeigt (lassen Sie es leer, erzeugt der Server eines); danach kann es niemand mehr lesen, auch kein Administrator. Client-Auth-IDs sind über alle Organisationen auf dem Server hinweg eindeutig, weil die ID dem Server sagt, zu welcher Organisation ein Client gehört. Der [Wechsel zu Postgres](/docs/self-hosting/postgres/#move-a-standalone-server-to-postgres) behält die vorhandenen IDs und Passwörter, sodass Clients ohne Änderungen weiterlaufen.

## Zugangsdaten über die API verwalten {#manage-credentials-through-the-api}

Der Endpunkt `/clients-auth` der [API](/docs/api/) listet Zugangsdaten auf, fügt sie hinzu, löscht sie und setzt neue Passwörter (nur Administratoren). Bei einer einzelnen Zugangskennung ist er nicht verfügbar.

Zugangsdaten auflisten (eigenständige Server zeigen die Passwörter, Postgres-Server nicht):

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/clients-auth | jq
```

Welche hinzufügen:

```shell
curl -X POST https://procy.example.com/api/v1/clients-auth \
  -u admin:$PASSWORD \
  -H 'Content-Type: application/json' \
  --data-raw '{"id": "client4", "password": "<CLIENT_PASSWORD>"}'
```

IDs und Passwörter brauchen mindestens 3 Zeichen. Die API unterstützt Filter und Paginierung.

Vorhandenen Zugangsdaten ein neues Passwort geben (ein leerer Body oder `{}` lässt den Server eines erzeugen; oder senden Sie `{"password": "<NEW_PASSWORD>"}`). Die Antwort enthält das neue Passwort, einmalig:

```shell
curl -X POST https://procy.example.com/api/v1/clients-auth/client4/password \
  -u admin:$PASSWORD
```

```json
{"data": {"id": "client4", "password": "<NEW_PASSWORD>"}}
```

Das neue Passwort ersetzt das alte; so bekommen Sie auf Postgres, wo das alte nicht gelesen werden kann, wieder ein anzeigbares Passwort. Ein mit dem alten Passwort verbundenes Gerät bleibt verbunden, aber der Server lehnt das alte Passwort bei der nächsten Anmeldung des Geräts ab (eine Neuverbindung oder ein Neustart); aktualisieren Sie daher die Einstellung `auth` des Geräts oder installieren Sie den Client mit dem neuen Passwort neu. Eine unbekannte ID erhält HTTP 404. Die Änderung wird ohne das Passwort im Audit-Protokoll festgehalten.

Schreibt ein Werkzeug eines Drittanbieters die Datei oder die Tabelle direkt, schalten Sie den Schreibzugriff der API in `[server]` aus; Schreibvorgänge erhalten dann HTTP 403:

```text
auth_write = false
```
