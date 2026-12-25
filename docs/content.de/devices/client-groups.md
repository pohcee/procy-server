---
title: "Gerätegruppen"
weight: 30
slug: client-groups
source_hash: 9a8e4d1e7db9a1b8094e2ae2ace91dacba14b11018dd0bcca61470483d13c0fa
---
{{< toc >}}

Eine Gerätegruppe ist eine benannte Menge von Geräten. Die API und die Konfiguration nennen sie **Client-Gruppe**
(`/client-groups`). Verwenden Sie Gruppen, um [Benutzergruppen Zugriff](/docs/devices/who-can-reach-a-device/) auf viele Geräte
auf einmal zu geben, um Befehle und Zeitpläne auf vielen Geräten auszuführen und um die Geräteliste zu filtern. Eine Gruppe kann
ausgewählte Geräte auflisten oder sie über Regeln auswählen, etwa alle Linux-Geräte mit einem bestimmten Tag. Geräte, die den
Regeln entsprechen, treten der Gruppe von selbst bei. Diese Seite gilt für das gehostete Procy und für selbst gehostete Server.

## Gruppen verwalten {#manage-groups}

Administratoren sehen die Gruppen unter **Einstellungen → Gerätegruppen**, jeweils mit der Anzahl der Geräte, wie viele davon
online sind, ihren Regeln in Worten und ihren **erlaubten Benutzergruppen**. Eine Gruppe ohne erlaubte Benutzergruppen zeigt
**Nur Administratoren**: Niemand sonst erreicht ihre Geräte über sie. Auf der Seite **Geräte** filtert die Gruppenauswahl die
Liste nach Gruppe.

**Gruppe hinzufügen** öffnet den Editor. Geben Sie der Gruppe eine ID und eine Beschreibung und wählen Sie dann ihre Geräte:

- **Ausgewählte Geräte**: Wählen Sie Geräte aus einer Liste. Die Gruppe enthält genau diese Geräte, und Sie können einzeln
  welche hinzufügen oder entfernen, auch über die Karte **Zugriff** des Geräts (**Zur Gruppe hinzufügen**).
- **Geräte mit Tags**: jedes Gerät mit einem bestimmten Tag, zum Beispiel `ci`.
- **Eigene Regeln**: eine Zeile pro Regel, etwa Betriebssystemfamilie, Name oder ein Label, mit „Geräte, die **allen** diesen
  Regeln entsprechen“. Werte sind Chips; `*` ist ein Platzhalter. Eine Tag-Regel kann **eines** oder **alle** ihrer Tags
  verlangen.

Während Sie bearbeiten, listet die **Vorschau** die Geräte auf, die passen würden, mit den Regelwerten, die bei jedem gepasst
haben. Wenn eine Änderung Geräte aus der Gruppe nehmen würde, listet die Vorschau sie auf. Wenn Sie eine Gruppe speichern, die
kein Gerät trifft, werden Sie um Bestätigung gebeten.

Wählen Sie unter **Erlaubte Benutzergruppen** aus Ihren vorhandenen Benutzergruppen. Deren Mitglieder erreichen jedes Gerät in
der Gruppe. Sie können das auch von der Benutzergruppe aus festlegen: siehe
[Wer ein Gerät erreichen kann](/docs/devices/who-can-reach-a-device/#the-user-groups-side).

Wenn Sie im Editor die Regeln einer Gruppe ändern, werden die neuen Regeln gesendet. Ändern Sie nur die Beschreibung oder die
erlaubten Benutzergruppen, bleiben die Regeln unverändert.

## Regeln {#rules}

Die `params` einer Gruppe entscheiden, welche Geräte zu ihr gehören. Jeder Parameter nimmt eine Liste von Werten:

- einen exakten Wert, ohne Beachtung der Groß- und Kleinschreibung: `"client_id": ["web-01", "web-02"]` wählt diese beiden
  Geräte aus;
- einen Wert mit Platzhaltern `*`, ohne Beachtung der Groß- und Kleinschreibung: `"os_family": ["linux*", "*win*"]` wählt
  Geräte aus, deren Betriebssystemfamilie mit `linux` beginnt oder `win` enthält.

Ein Gerät entspricht einem Parameter, wenn es einem seiner Werte entspricht. Bei mehreren Parametern muss ein Gerät allen
entsprechen:

```json
"params": {
  "tag": ["QA", "my-tag*"],
  "os_family": ["linux*", "ubuntu*"]
}
```

wählt Geräte aus, die das Tag `QA` oder ein mit `my-tag` beginnendes Tag haben **und** deren Betriebssystemfamilie mit `linux`
oder `ubuntu` beginnt. Bei einem Parameter mit mehreren Werten auf dem Gerät, etwa Tags oder IP-Adressen, genügt ein passender
Wert.

Um mehrere Tags gleichzeitig zu verlangen, verwenden Sie `and`:

```json
"params": {
  "tag": { "and": ["Linux", "Datacenter 3"] }
}
```

`or` funktioniert genauso und ist der Standard bei einer einfachen Liste.

Eine Label-Regel listet Label-Schlüssel und die Werte auf, die jeder haben darf:

```json
"params": {
  "label": { "site": ["lab-*"], "role": ["web", "db"] }
}
```

wählt Geräte mit einem Label `site`, das mit `lab-` beginnt, **und** einem Label `role` mit dem Wert `web` oder `db` aus. Jeder
aufgeführte Schlüssel muss auf dem Gerät vorhanden sein.

Drei Dinge sollten Sie beachten:

- Eine Gruppe **ohne Regeln** (`"params": {}`) trifft kein Gerät.
- Eine weggelassene Regel schränkt die Gruppe nicht ein; **das Entfernen einer Regel erweitert die Gruppe** also. Eine Regel
  mit leerer Liste (`"client_id": []`) trifft kein Gerät.
- Tags und Labels [verwaltet Procy](/docs/devices/attributes/), und sie lassen sich vom Gerät aus nicht ändern. Name,
  Hostname, Betriebssystem, Adressen und Version kommen bei jeder Verbindung vom Gerät.

Die Parameter sind `client_id`, `name`, `hostname`, `os`, `os_arch`, `os_family`, `os_kernel`, `ipv4`, `ipv6`, `tag`,
`label`, `version` (Client-Version), `address`, `client_auth_id` (die
[Gerätezugangsdaten](/docs/devices/who-can-reach-a-device/#device-credentials-are-not-access), mit denen sich das Gerät
verbindet) und `connection_state`.

`client_ids` einer Gruppe listet die Geräte auf, die zu ihr gehören. Das Feld ist schreibgeschützt.

## Gruppen über die API verwalten {#manage-groups-through-the-api}

Die Endpunkte `/client-groups` legen Gerätegruppen an, ändern, listen und löschen sie. Das Ändern einer Gruppe erfordert einen
Administrator. Ersetzen Sie `https://procy.sh` durch die Adresse Ihres eigenen Servers, wenn Sie selbst hosten; Tokens sind
unter [API-Authentifizierung](/docs/api-and-cli/api-authentication/) beschrieben.

### Eine Gruppe anlegen {#create-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### Eine Gruppe ändern {#change-a-group}

Eine Änderung ersetzt die Beschreibung und die erlaubten Benutzergruppen. Lassen Sie `params` weg, um die Regeln der Gruppe
unverändert zu lassen, oder senden Sie `"params": {}`, um sie zu entfernen. Diese Änderung setzt alle drei:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/client-groups/qa-linux \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA", "my-tag*"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### Eine Gruppe anzeigen {#show-a-group}

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/client-groups/qa-linux
```

```json
{
  "data": {
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "os_family": ["linux*", "ubuntu*"],
      "tag": ["QA", "my-tag*"]
    },
    "allowed_user_groups": ["QA"],
    "client_ids": ["qa-ubuntu-16", "qa-ubuntu-20"]
  }
}
```

Die Antwort listet jeden Parameter auf; nicht gesetzte sind `null` (oben weggelassen). `GET /api/v1/client-groups` listet
alle Gruppen auf.

### Die Regeln einer Gruppe in der Vorschau ansehen {#preview-a-groups-rules}

`POST /api/v1/client-groups/preview` gibt die Geräte zurück, die Regeln treffen würden, ohne etwas zu speichern. Geben Sie beim
Bearbeiten einer Gruppe `group_id` an, um auch die Geräte zu sehen, die sie verlassen würden:

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/preview \
  -H 'Content-Type: application/json' \
  --data-raw '{"params": {"tag": ["ci"]}, "group_id": "ci-runners"}'
```

```json
{
  "data": {
    "total": 2,
    "connected": 1,
    "clients": [
      { "id": "runner-01", "name": "runner-01", "hostname": "runner-01", "connection_state": "connected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci", "linux"],
                    "matched": true, "matched_values": ["ci"] }] },
      { "id": "runner-02", "name": "runner-02", "hostname": "runner-02", "connection_state": "disconnected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci"],
                    "matched": true, "matched_values": ["ci"] }] }
    ],
    "truncated": false,
    "leaving": [{ "id": "web-01", "name": "web-01" }]
  }
}
```

`clients` listet höchstens 200 Geräte auf, nach Namen sortiert; `total` zählt alle. Regeln, die beim Speichern abgelehnt
würden, ergeben einen Fehler 400 mit derselben Meldung.

### Ein einzelnes Gerät hinzufügen oder entfernen {#add-or-remove-one-device}

Bei einer Gruppe ausgewählter Geräte (ihre einzige Regel ist `client_id`, oder sie hat keine Regeln) fügen Sie ein einzelnes
Gerät hinzu oder entfernen es, ohne die ganze Gruppe zu senden:

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/ci-runners/clients \
  -H 'Content-Type: application/json' \
  --data-raw '{"client_id": "web-01"}'

curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/ci-runners/clients/web-01
```

Eine Gruppe, die Geräte nach anderen Regeln auswählt, antwortet mit 409 (`group_has_rules`). Wird das letzte Gerät entfernt,
bleibt `"client_id": []`, was kein Gerät trifft.

### Eine Gruppe löschen {#delete-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/qa-linux
```

Die Geräte selbst sind davon nicht betroffen.
