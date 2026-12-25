---
title: "Benutzerauthentifizierung und Zwei-Faktor-Anmeldung"
weight: 25
slug: user-authentication
source_hash: b621a46097ccca8dd36c3ff08282d7305534dcab42b0059f709c8508fb1d3cf2
---
{{< toc >}}

**Nur selbst gehostet.** Diese Seite behandelt, wo ein selbst gehostetes `rportd` seine Benutzer und Passwörter aufbewahrt, die Zwei-Faktor-Anmeldung und das Übertragen der Authentifizierung an einen Reverse Proxy. Bei gehostetem Procy melden sich Personen mit Google oder Microsoft an, und Mitglieder werden unter [Organisationen](/docs/hosted/organizations/) verwaltet. Zu API-Tokens und zum Aufrufen der API siehe [API-Tokens und Authentifizierung](/docs/api-and-cli/api-authentication/).

{{< hint type=tip >}}
Lassen Sie Personen, wo immer möglich, sich über Ihren Identitätsanbieter mit [OIDC](/docs/self-hosting/oidc/) anmelden, statt Passwörter auf dem Server zu speichern. Skripte verwenden dann [API-Tokens](/docs/api-and-cli/api-authentication/).
{{< /hint >}}

## Zugangsdaten speichern, Benutzer verwalten {#storing-credentials-managing-users}

`rportd` liest seine Benutzer aus einer von drei Quellen:

1. ein einzelner Benutzer mit Klartextpasswort in `rportd.conf`,
2. eine Benutzerdatei mit bcrypt-gehashten Passwörtern,
3. Datenbanktabellen mit bcrypt-gehashten Passwörtern.

Verwenden Sie genau eine; mit mehr als einer verweigert `rportd` den Start. Um Benutzer in der Weboberfläche oder über die API zu verwalten, speichern Sie sie in einer Datenbank. Ein Server mit [Postgres](/docs/self-hosting/postgres/) hält Benutzer in Postgres und braucht keine der folgenden Optionen.

{{< hint type=important title="Berechtigungen brauchen eine Datenbank" >}}
Nur eine Datenbank mit einer Tabelle `group_details` (`auth_group_details_table`) kann [Berechtigungen von Benutzergruppen](/docs/hosted/permissions-model/) speichern. Bei einem einzelnen Benutzer oder einer Benutzerdatei können Berechtigungen nicht ausgewertet werden, daher können nur Mitglieder von `Administrators` Befehle und Skripte ausführen, Tunnel anlegen oder den Vault, den Zeitplaner und Uploads verwenden; alle anderen Benutzer erhalten "403 Forbidden". `rportd` protokolliert beim Start einen entsprechenden Hinweis.
{{< /hint >}}

### Fest eingetragener einzelner Benutzer {#hardcoded-single-user}

Im Abschnitt `[api]` von `rportd.conf`:

```toml
[api]
  auth = "admin:<your-password>"
```

`rportd` verweigert den Start mit den Beispiel-Zugangsdaten aus `rportd.example.conf`. Die Zwei-Faktor-Anmeldung ist mit einem einzelnen Benutzer nicht verfügbar.

### Benutzerdatei {#user-file}

Für mehrere Benutzer legen Sie eine JSON-Datei mit bcrypt-gehashten Passwörtern an:

{{< tabs "user-file" >}}
{{< tab "2FA aus" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"]
  },
  {
    "username": "bunny",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Bunnies"]
  }
]
```

{{< /tab >}}
{{< tab "2FA per E-Mail oder Pushover" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"],
    "two_fa_send_to": "admin@example.com"
  }
]
```

{{< /tab >}}
{{< tab "Authenticator-App (TOTP)" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"],
    "totp_secret": ""
  }
]
```

`totp_secret` wird ausgefüllt, wenn der Benutzer mit `/me/totp-secret` ein Geheimnis anlegt.

{{< /tab >}}
{{< /tabs >}}

Verweisen Sie `rportd` darauf, zum Beispiel auf `/var/lib/rport/api-auth.json`, und stellen Sie sicher, dass keine andere Authentifizierungsoption gesetzt ist:

```toml
[api]
  auth_file = "/var/lib/rport/api-auth.json"
```

Die Datei wird beim Start und beim Neuladen (`kill -SIGUSR1 <pid>`) gelesen; Änderungen während des Betriebs von `rportd` wirken erst dann. Erzeugen Sie bcrypt-Hashes mit `htpasswd` aus den Apache-Hilfsprogrammen und kopieren Sie den Teil nach dem Doppelpunkt:

```shell
htpasswd -nbB admin 'Super-Secret$Passw0rD'
admin:$2y$05$Wgzg0fwtiCNYfP69k2uYKuYbmmFtd5RPK7W7mkgemuGkfXB2kgcdW
```

### Datenbank {#database}

Um Benutzer in einer Datenbank zu halten (zum Beispiel um sie mit anderer Software zu teilen), richten Sie die globale Datenbankverbindung im Abschnitt `[database]` von `rportd.conf` ein (MySQL/MariaDB oder SQLite; siehe `rportd.example.conf`) und benennen dann die Tabellen in `[api]`:

```toml
[api]
  #auth = ... und auth_file = ... dürfen nicht gesetzt sein
  auth_user_table = "users"
  auth_group_table = "groups"
  auth_group_details_table = "group_details"
```

Legen Sie die Tabellen an. Passwörter werden mit bcrypt gehasht; `two_fa_send_to` und `totp_secret` werden für die Zwei-Faktor-Anmeldung gebraucht.

{{< tabs "db-tables" >}}
{{< tab "MySQL/MariaDB" >}}

```toml
[database]
  db_type = "mysql"
  db_host = "localhost:3306"
  #db_host = "socket:/var/run/mysqld/mysqld.sock"
  db_user = "rport"
  db_password = "<password>"
  db_name = "rport"
```

```sql
CREATE TABLE `users` (
  `username` varchar(150) NOT NULL,
  `password` varchar(255) NOT NULL,
  `password_expired` bool NOT NULL default false,
  `two_fa_send_to` varchar(150),
  `token` varchar(128) default NULL,
  `totp_secret` longtext,
  UNIQUE KEY `username` (`username`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
CREATE TABLE `groups` (
  `username` varchar(150) NOT NULL,
  `group` varchar(150) NOT NULL,
  UNIQUE KEY `username_group` (`username`,`group`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
CREATE TABLE `group_details` (
  `name` varchar(150) NOT NULL,
  `permissions` longtext DEFAULT '{}',
  UNIQUE KEY `name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
```

{{< /tab >}}
{{< tab "SQLite" >}}

```toml
[database]
  db_type = "sqlite"
  db_name = "/var/lib/rport/database.sqlite3"
```

Legen Sie die Datei mit dem Benutzer `rport` als Eigentümer an und erstellen Sie die Tabellen:

```shell
sudo -u rport sqlite3 /var/lib/rport/database.sqlite3
```

```sql
CREATE TABLE "users" (
  "username" TEXT(150) NOT NULL,
  "password" TEXT(255) NOT NULL,
  "password_expired" BOOLEAN NOT NULL CHECK (password_expired IN (0, 1)) DEFAULT 0,
  "token" TEXT(36) DEFAULT NULL,
  "two_fa_send_to" TEXT(150),
  "totp_secret" TEXT
);
CREATE UNIQUE INDEX "main"."username" ON "users" ("username" ASC);
CREATE TABLE "groups" (
  "username" TEXT(150) NOT NULL,
  "group" TEXT(150) NOT NULL
);
CREATE UNIQUE INDEX "main"."username_group" ON "groups" ("username" ASC, "group" ASC);
CREATE TABLE "group_details" (
  "name" TEXT(150) NOT NULL,
  "permissions" TEXT DEFAULT "{}"
);
CREATE UNIQUE INDEX "main"."group_details_name" ON "group_details" ("name" ASC);
```

{{< /tab >}}
{{< /tabs >}}

Starten Sie `rportd` neu und fügen Sie dann den ersten Administrator hinzu. Hashen Sie ein starkes Passwort mit `htpasswd -nbB admin '<password>'` und fügen Sie es ein:

```sql
INSERT INTO users (username, password) VALUES ('admin', '<bcrypt hash>');
INSERT INTO groups VALUES ('admin', 'Administrators');
```

Bei Zwei-Faktor-Anmeldung per E-Mail oder Pushover setzen Sie für den Benutzer außerdem `two_fa_send_to`.

### Benutzer verwalten {#manage-users}

Liegen die Benutzer in einer Datenbank, verwalten Administratoren sie in der Weboberfläche (**Einstellungen → Benutzer** und **Benutzergruppen**) oder über die API:

```shell
# auflisten
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/users | jq
# hinzufügen
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/users \
  -H 'Content-Type: application/json' \
  --data-raw '{"username": "willy", "password": "<NEW_PASSWORD>", "groups": ["Administrators"]}'
# ein Passwort ändern
curl -s -u admin:$PASSWORD -X PUT https://procy.example.com/api/v1/users/willy \
  -H 'Content-Type: application/json' \
  --data-raw '{"password": "<NEW_PASSWORD>"}'
```

Neue Passwörter brauchen mindestens 14 Zeichen (`password_min_length`) und müssen eine Prüfung gegen häufige Wörter und Muster bestehen (`password_zxcvbn_minscore`).

### Benutzer auf der Kommandozeile verwalten {#manage-users-from-the-command-line}

`rportd user` fügt Benutzer direkt in der konfigurierten Benutzerdatei oder Datenbank hinzu, ändert und löscht sie, je nachdem, was Sie verwenden. Führen Sie es als der Benutzer aus, unter dem `rportd` läuft (meist `rport`), nicht als root, damit die Dateiberechtigungen stimmen:

```shell
sudo -u rport rportd user change -u <USERNAME> -p -c /etc/rport/rportd.conf
```

`rportd user help` listet die Befehle (`add`, `change`, `delete`) und ihre Optionen auf.

## Zwei-Faktor-Authentifizierung {#two-factor-auth}

Die Zwei-Faktor-Anmeldung bestätigt jede Anmeldung mit einem Code, der entweder an den Benutzer **gesendet** (E-Mail, Pushover, Ihr eigenes Skript oder Ihre eigene URL) oder von einer **Authenticator-App** (TOTP) erzeugt wird. Verwenden Sie das eine oder das andere, nicht beides. Die Zwei-Faktor-Anmeldung braucht eine Benutzerdatei oder Datenbank (keinen einzelnen Benutzer in `rportd.conf`). Sobald sie eingeschaltet ist, funktioniert Basic Authentication mit einem Passwort an keinem Endpunkt außer `/login` mehr; Skripte verwenden [API-Tokens](/docs/api-and-cli/api-authentication/).

### An den Benutzer gesendete Codes {#codes-sent-to-the-user}

1. Wählen Sie die Zustellung in `[api]`:

   ```toml
   [api]
     two_fa_token_delivery = 'smtp'   # oder 'pushover', eine URL oder der Pfad eines Skripts
     two_fa_token_ttl_seconds = 600
   ```

2. Richten Sie die Zustellung ein: [SMTP](/docs/self-hosting/2fa-messaging/#smtp), [Pushover](/docs/self-hosting/2fa-messaging/#pushover) oder ein Skript bzw. eine URL, wie unter [2FA-Nachrichten](/docs/self-hosting/2fa-messaging/) beschrieben.
3. Geben Sie jedem Benutzer ein `two_fa_send_to` (eine E-Mail-Adresse oder einen Pushover-Benutzerschlüssel). Bei einem Skript oder einer URL legt `two_fa_send_to_type` fest, wie Änderungen daran geprüft werden: `'email'` oder `'regex'` mit `two_fa_send_to_regex`.
4. Starten Sie `rportd` neu.

Die Anmeldung erfolgt dann in zwei Schritten. `/login` sendet den Code und gibt ein Anmeldetoken zurück, das nur für `/verify-2fa` gilt:

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/login | jq
```

```json
{
  "data": {
    "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
    "two_fa": {"send_to": "admin@example.com", "delivery_method": "email"}
  }
}
```

Senden Sie den Code mit diesem Token, um ein vollständiges Sitzungstoken zu erhalten:

```shell
curl -s https://procy.example.com/api/v1/verify-2fa -X POST \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $LOGIN_TOKEN" \
  --data-raw '{"username": "admin", "token": "05Nfqm"}' | jq
```

Ein Code funktioniert einmal und nur mit dem Anmeldetoken, für das er gesendet wurde.

### Authenticator-App (TOTP) {#authenticator-app-totp}

1. Setzen Sie `totp_enabled = true` in `[api]` (und lassen Sie `two_fa_token_delivery` ungesetzt). Benutzer brauchen ein Feld `totp_secret` in der Benutzerdatei oder Datenbank.
2. Starten Sie `rportd` neu.

Bei der ersten Anmeldung antwortet `/login` mit `"delivery_method": "totp_authenticator_app"` und `"totp_key_status": "pending"`. In der Weboberfläche richten Benutzer die App unter **Einstellungen → Profil** ein, wo ein QR-Code zum Scannen angezeigt wird. Über die API legen Sie das Geheimnis mit dem Anmeldetoken an:

```shell
curl -s -X POST -H "Authorization: Bearer $LOGIN_TOKEN" https://procy.example.com/api/v1/me/totp-secret
```

Die Antwort enthält das `secret` und einen `qr`-Code (ein base64-kodiertes PNG). Fügen Sie es der Authenticator-App hinzu und senden Sie dann den aktuellen Code der App wie oben an `/verify-2fa`. Ein Geheimnis kann nur einmal angelegt werden; bewahren Sie es sicher auf.

Einstellungen in `[api]`:

* `totp_login_session_ttl` (Standard `600s`): wie lange nach `/login` ein Code akzeptiert wird.
* `totp_account_name`: der Kontoname, der in der Authenticator-App angezeigt wird; geben Sie jedem Server einen eigenen.

Verliert ein Benutzer das Geheimnis:

* kann ein anderer Administrator es löschen: `DELETE /api/v1/users/{username}/totp-secret`,
* kann der Benutzer sein eigenes mit einem vollständigen Sitzungstoken löschen: `DELETE /api/v1/me/totp-secret`,
* oder leeren Sie `totp_secret` für den Benutzer in der Benutzerdatei oder Datenbank.

Der Benutzer legt dann bei der nächsten Anmeldung ein neues Geheimnis an.

## Delegierte Authentifizierung {#delegated-authentication}

Sie können einen Reverse Proxy Benutzer authentifizieren lassen, zum Beispiel mit Keycloak, einem Apache-Authentifizierungsmodul oder einem Caddy-Auth-Portal. Sendet der Proxy einen konfigurierten Header, behandelt `rportd` die Anfrage als authentifiziert und übernimmt den Benutzernamen aus einem Header. Diese Header akzeptiert es nur von den in `trusted_proxies` aufgeführten Proxys, und mit `auth_header`, aber ohne `trusted_proxies` verweigert es den Start; sonst könnte sich jeder, der `rportd` direkt erreicht, als beliebige Person anmelden. Delegierte Authentifizierung wird auf Postgres nicht unterstützt; verwenden Sie dort [OIDC](/docs/self-hosting/oidc/).

```toml
[api]
  ## The request counts as authenticated if this header is present.
  auth_header = "Authentication-IsAuthenticated"
  ## The header holding the username (may be the same header).
  user_header = "Authentication-User"
  ## Header auth is accepted only from these proxies. Required.
  trusted_proxies = ["127.0.0.1/32"]
  ## Create users that don't exist yet, in this group.
  create_missing_users = true
  default_user_group = "Users"
```

Clients rufen weiterhin `/api/v1/login` auf, um ein Sitzungstoken zu erhalten, und senden es mit jeder Anfrage. Um sich direkt an der Weboberfläche anzumelden, schicken Sie Benutzer an `https://<SERVER>/auth/?auto-login=1&remember-me=24h`.

Der Proxy darf seine eigene Authentifizierung nur für `/api/v1/login` verlangen. Verlangt er Basic Authentication für jeden Pfad, funktioniert die Weboberfläche nicht, weil ihre Hintergrundanfragen stattdessen ein Bearer-Token mitführen.

Beispiel mit Caddy, das auf `/api/v1/login` ein Passwort prüft und einen festen Benutzernamen weitergibt:

```text
https://procy.example.com {
  reverse_proxy * 127.0.0.1:3000 {
    header_up Authentication-IsAuthenticated 1
    header_up Authentication-User jopapa
  }
  basicauth /api/v1/login {
    jomama <hash from caddy hash-password>
  }
}
```

Hier melden Sie sich als `jomama` mit dem Passwort des Proxys an, und Procy behandelt Sie als `jopapa`. In der Praxis würde der Proxy den Benutzer aus der Sitzung Ihres Identitätsanbieters setzen.
