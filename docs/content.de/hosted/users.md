---
title: "Benutzer und Benutzergruppen verwalten"
weight: 30
slug: users
source_hash: 1c3a08dd2de7f4a60f64e27118c1ef63b8c3f3ba49ad3af50b4199a3b084f286
---
{{< toc >}}

Benutzer sind die Personen, die sich bei Procy anmelden. Diese Seite zeigt, wie Sie Benutzer, ihre Gruppen und ihre Sitzungen
in der Weboberfläche und über die API verwalten. Sie gilt für das gehostete Procy und für selbst gehostete Server. Beim
gehosteten Procy sind die Benutzer die Mitglieder Ihrer Organisation: Wie Sie Personen einladen und wie sie sich anmelden,
steht unter [Organisationen und Mitglieder](/docs/hosted/organizations/).

## In der Weboberfläche {#in-the-web-interface}

Administratoren verwalten Benutzer unter **Einstellungen**:

- **Benutzer** listet alle auf, die sich anmelden können, mit ihren Gruppen. Beim gehosteten Procy fügen Sie Personen mit
  **Mitglied einladen** hinzu, auf einem selbst gehosteten Server mit einer Organisation mit **Benutzer hinzufügen**. Das
  Aktionsmenü jedes Benutzers enthält **Bearbeiten**, **Sitzungen verwalten** (seine Anmeldungen sehen und beenden),
  **Anmeldewege** (die mit dem Benutzer verknüpften Google- oder Microsoft-Konten, deren Verknüpfung Sie aufheben können)
  sowie **Aus Organisation entfernen** oder **Löschen**.
- **Benutzergruppen** listet die Gruppen auf, die Berechtigungen, die jede gewährt, und wie viele Geräte jede erreicht. Ein
  Benutzer erhält jede Berechtigung jeder Gruppe, der er angehört. Siehe das [Berechtigungsmodell](/docs/hosted/permissions-model/).
  Öffnen Sie eine Gruppe, um ihre **Mitglieder** und die **Gerätegruppen**, für die sie zugelassen ist, zu sehen und zu
  ändern, und um die Geräte zu sehen, die sie auf ihrer eigenen Liste führen. Siehe
  [Wer ein Gerät erreichen kann](/docs/devices/who-can-reach-a-device/#the-user-groups-side).

Jeder Benutzer verwaltet sein eigenes Passwort, die Zwei-Faktor-Authentifizierung und die Anmeldemethode unter
**Einstellungen → Profil**.

Wenn Sie einen Benutzer entfernen oder löschen, werden seine Sitzungen sofort beendet und seine API-Tokens widerrufen.

## Passwörter {#passwords}

Wo Benutzer Passwörter haben, speichert der Server sie nur als Hash. Ein neues Passwort muss mindestens 14 Zeichen lang sein
und eine Prüfung gegen gängige Wörter und Muster bestehen. Auf einem selbst gehosteten Server ändern `password_min_length`
und `password_zxcvbn_minscore` im Abschnitt `[api]` diese Regeln.

Konten, die sich [nur mit Single Sign-On anmelden](/docs/hosted/organizations/#require-single-sign-on), brauchen kein Passwort.

## Über die API {#through-the-api}

Die Endpunkte `/users` und `/user-groups` verwalten Benutzer und Gruppen. Sie erfordern einen Administrator. Die
[API-Referenz](/docs/api/) führt jedes Feld auf. Die Beispiele verwenden ein [API-Token](/docs/api-and-cli/api-authentication/);
ersetzen Sie `https://procy.sh` durch die Adresse Ihres eigenen Servers, wenn Sie selbst hosten.

### Benutzer auflisten {#list-users}

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/users
```

```json
{
  "data": [
    { "username": "admin@example.com", "groups": ["Administrators"] },
    { "username": "ops@example.com", "groups": ["Operators"] }
  ]
}
```

Die Liste enthält nie Passwort-Hashes.

### Einen Benutzer anlegen {#create-a-user}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/users \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "username": "ops@example.com",
    "password": "<NEW_PASSWORD>",
    "groups": ["Operators"]
  }'
```

Beim gehosteten Procy verwenden Sie besser **Mitglied einladen** in der Weboberfläche: Das funktioniert auch für Personen,
die bereits ein Konto in einer anderen Organisation haben.

### Einen Benutzer ändern {#change-a-user}

Senden Sie nur die Felder, die Sie ändern möchten. `groups` ersetzt die gesamte Liste; geben Sie also jede Gruppe an, in der
der Benutzer bleiben soll:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/users/ops@example.com \
  -H 'Content-Type: application/json' \
  --data-raw '{ "groups": ["Operators", "Support"] }'
```

Gruppenänderungen wirken sofort, auch für bereits offene Sitzungen. Eine Passwortänderung wirkt bei der nächsten Anmeldung
des Benutzers: Eine bereits offene Sitzung funktioniert weiter, bis sie endet. Um sie sofort zu beenden, löschen Sie die
Sitzungen des Benutzers (`DELETE /api/v1/users/{user}/sessions`) oder verwenden Sie **Sitzungen verwalten** in der Weboberfläche.

### Einen Benutzer löschen {#delete-a-user}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/users/ops@example.com
```

Beim gehosteten Procy entfernt dies den Benutzer nur aus Ihrer Organisation.

### Die Berechtigungen einer Gruppe festlegen {#set-a-groups-permissions}

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/Operators \
  -H 'Content-Type: application/json' \
  --data-raw '{ "permissions": { "commands": true, "tunnels": true, "monitoring": true } }'
```

### Die Mitglieder einer Gruppe festlegen {#set-a-groups-members}

Senden Sie die vollständige Liste der Mitglieder der Gruppe in dieser Organisation. Wer nicht aufgeführt ist, verlässt die Gruppe:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/support/members \
  -H 'Content-Type: application/json' \
  --data-raw '{ "users": ["alice@example.com", "bob@example.com"] }'
```

Es gelten dieselben Regeln wie beim Ändern der Gruppen eines Benutzers: Eine Organisation behält mindestens einen
Administrator, und wo Benutzer nicht geändert werden können (ein einzelner statischer Benutzer), lehnt der Server ab.

### Die Gerätegruppen festlegen, für die eine Gruppe zugelassen ist {#set-the-device-groups-a-group-is-allowed-on}

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/support/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{ "client_groups": ["ci-runners", "web-servers"] }'
```

Damit legen Sie genau fest, welche [Gerätegruppen](/docs/devices/client-groups/) die Benutzergruppe zulassen: Sie wird bei den
aufgeführten hinzugefügt und bei allen anderen entfernt. `GET /api/v1/user-groups/support/access` zeigt ihre Mitglieder, ihre
Gerätegruppen, die Geräte, die sie aufführen, und wie viele Geräte sie erreicht.

### Eine Gruppe löschen {#delete-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/user-groups/support
```

Dabei wird die Gruppe auch aus jeder Gerätegruppe und der eigenen Liste jedes Geräts entfernt, und jede Entfernung wird im
Audit-Protokoll festgehalten. Eine später angelegte Gruppe mit demselben Namen beginnt ohne Zugriff.

## Selbst gehostet: wo Benutzer gespeichert werden {#self-hosted-where-users-are-stored}

Auf einem selbst gehosteten Server liegen Benutzer in einer Datenbank, in einer JSON-Datei oder als einzelner statischer
Benutzer vor, wie unter [API-Authentifizierung](/docs/api-and-cli/api-authentication/) beschrieben. Das bestimmt, was Sie
tun können:

- **Datenbank:** Alles auf dieser Seite funktioniert. Gruppenberechtigungen benötigen die Tabelle `group_details`
  (`auth_group_details_table`).
- **JSON-Datei (`auth_file`):** Die Benutzer-API funktioniert, aber Änderungen außerhalb der API werden erst beim Neustart
  von `rportd` eingelesen. Gruppenberechtigungen können nicht gespeichert werden, daher können nur `Administrators` die
  meisten Funktionen nutzen.
- **Einzelner statischer Benutzer (`auth`):** Es gibt keine Benutzerverwaltung.

Legen Sie mindestens einen Benutzer in der Gruppe `Administrators` an, bevor Sie die Benutzer-API verwenden.
