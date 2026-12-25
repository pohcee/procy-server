---
title: "Wer ein Gerät erreichen kann: Zugriff auf Geräte"
weight: 35
slug: who-can-reach-a-device
source_hash: d72ad86ea289a764d77af324877d63ca61167c353b90b41512d8e22cb24f8d28
---
{{< toc >}}

Diese Seite erklärt, wer ein Gerät erreichen kann, wie Sie einer Benutzergruppe Zugriff auf ein Gerät oder auf viele geben und
wie Sie sehen, warum jemand ein Gerät erreichen kann. Sie gilt für das gehostete Procy und für selbst gehostete Server.

## Die kurze Antwort {#the-short-answer}

Eine Person kann ein Gerät erreichen, wenn eine dieser Bedingungen erfüllt ist:

1. Sie ist **Administrator** (Mitglied der Benutzergruppe `Administrators`). Administratoren erreichen jedes Gerät.
2. Eine ihrer Benutzergruppen steht auf der **eigenen Liste des Geräts**.
3. Eine ihrer Benutzergruppen ist in einer **Gerätegruppe** erlaubt, in der das Gerät ist.

Das entscheidet, welche Geräte sie erreicht. Was sie dort tun kann, ergibt sich aus den
[Funktionsberechtigungen](/docs/hosted/permissions-model/#function-permissions) ihrer Benutzergruppen: Eine Benutzergruppe nur mit
`tunnels` kann Tunnel und Remotedesktops öffnen, aber keine Befehle ausführen. Auf Geräten, die
[Zugriffsanfragen](/docs/remote-access/access-requests/) erfordern, brauchen Personen, die keine Administratoren sind, außerdem
jedes Mal eine Genehmigung.

Ein Gerät, auf dessen eigener Liste niemand steht und das in keiner Gerätegruppe ist, die eine Benutzergruppe zulässt, können
nur Administratoren erreichen.

## Einer Benutzergruppe Zugriff auf ein Gerät geben {#give-a-user-group-access-to-one-device}

1. Öffnen Sie das Gerät. Suchen Sie auf der Registerkarte **Übersicht** die Karte **Zugriff**.
2. Wählen Sie **Zugriff gewähren** und eine oder mehrere Benutzergruppen.
3. Speichern Sie.

Mitglieder dieser Gruppen können das Gerät sofort erreichen. Um den Zugriff wieder zu entziehen, entfernen Sie die
Benutzergruppe von der Liste. Nur Administratoren ändern die Liste.

Verwenden Sie das für ein einzelnes Gerät oder eine Handvoll. Für viele Geräte verwenden Sie eine Gerätegruppe.

## Einer Benutzergruppe Zugriff auf viele Geräte geben {#give-a-user-group-access-to-many-devices}

Eine [Gerätegruppe](/docs/devices/client-groups/) (in der API Client-Gruppe genannt) ist eine benannte Menge von Geräten. Eine
Benutzergruppe, die in einer Gerätegruppe erlaubt ist, erreicht jedes Gerät darin, auch Geräte, die der Gruppe später beitreten.

1. Öffnen Sie **Einstellungen → Gerätegruppen** und wählen Sie **Gruppe hinzufügen**.
2. Wählen Sie, welche Geräte dazugehören:
   - **Ausgewählte Geräte**: Wählen Sie Geräte aus der Liste.
   - **Geräte mit Tags**: jedes Gerät mit diesem Tag, zum Beispiel `ci`.
   - **Eigene Regeln**: Regeln zu Name, Betriebssystem, Labels und mehr (siehe [Wie Regeln greifen](#how-rules-match)).
3. Prüfen Sie die **Vorschau**. Sie listet die Geräte auf, die im Moment passen, und welche Regel bei jedem gegriffen hat.
4. Wählen Sie unter **Erlaubte Benutzergruppen** die Benutzergruppen, die diese Geräte erreichen dürfen, zum Beispiel `support`.
5. Speichern Sie.

Sie können das auch von der Seite der Benutzergruppe aus tun: Öffnen Sie **Einstellungen → Benutzergruppen**, öffnen Sie eine
Gruppe und wählen Sie die Gerätegruppen, in denen sie erlaubt ist.

Um ein Gerät zu einer Gruppe ausgewählter Geräte hinzuzufügen, öffnen Sie das Gerät und wählen Sie auf seiner Karte **Zugriff**
die Option **Zur Gruppe hinzufügen**. Das funktioniert nur bei Gruppen ausgewählter Geräte. Eine Gruppe, die Geräte über Regeln
auswählt, enthält die Geräte, die ihren Regeln entsprechen: Um ein Gerät in eine solche Gruppe zu bringen, ändern Sie die Tags
oder Labels des Geräts oder die Regeln der Gruppe.

## Die Seite der Benutzergruppe {#the-user-groups-side}

Öffnen Sie **Einstellungen → Benutzergruppen** und dann eine Gruppe, um alles über sie an einer Stelle zu sehen:

- ihre **Mitglieder**, die Administratoren hier ändern können;
- ihre **Berechtigungen**, die festlegen, was Mitglieder auf den Geräten tun können, die sie erreichen;
- die **Gerätegruppen**, in denen sie erlaubt ist und die Administratoren hier ändern können;
- die **Geräte, die sie auf ihrer eigenen Liste führen**;
- die **Anzahl der Geräte**, die sie auf beiden Wegen erreicht.

Wenn Sie eine Benutzergruppe löschen, sehen Sie zuerst, wo sie verwendet wird. Das Löschen entfernt sie außerdem aus jeder
Gerätegruppe und von der eigenen Liste jedes Geräts, damit eine später angelegte Gruppe mit demselben Namen nicht ihren Zugriff
erhält.

## Wie Regeln greifen {#how-rules-match}

Die Regeln einer Gerätegruppe entscheiden, welche Geräte darin sind.

- Ein Gerät muss **jeder** Regel entsprechen (UND). Innerhalb einer Regel genügt **ein** Wert (ODER). Zum Beispiel wählen Tag
  `ci` und Betriebssystemfamilie `linux*` Linux-Geräte mit dem Tag `ci` aus.
- `*` ist ein Platzhalter: `web-*` trifft `web-01` und `web-02`.
- Groß- und Kleinschreibung spielen keine Rolle: `Linux` trifft `linux`.
- Eine Tag-Regel trifft Geräte mit **einem** ihrer Tags oder, wenn Sie **alle** wählen, nur Geräte mit jedem davon.
- Eine Label-Regel nennt einen Label-Schlüssel und die Werte, die er haben darf, zum Beispiel `site` = `lab-*`. Das Gerät muss
  das Label haben, und sein Wert muss einem der Werte entsprechen.
- Eine Gruppe **ohne Regeln trifft kein Gerät**.
- **Das Entfernen einer Regel erweitert die Gruppe**: Die Regel schränkt sie nicht mehr ein, also passen möglicherweise mehr
  Geräte. Prüfen Sie vor dem Speichern die Vorschau.

Regeln können die Client-ID, den Namen, den Hostnamen, das Betriebssystem, die Betriebssystemfamilie, die Architektur, den
Kernel, IP-Adressen, Tags, Labels, die Client-Version, die Gerätezugangsdaten, mit denen sich das Gerät verbindet, und den
Online-Status prüfen. Eine Gruppe, die nach dem Online-Status auswählt, gibt und entzieht Zugriff, während sich Geräte verbinden
und trennen.

## Was das Gerät meldet und was Administratoren festlegen {#what-the-device-reports-and-what-administrators-set}

Manche Werte kommen bei jeder Verbindung vom Gerät: sein **Name, Hostname, Betriebssystem, seine Adressen und die
Client-Version**. Wer eine Shell auf dem Gerät hat, kann sie ändern.

Andere verwaltet Procy, und sie lassen sich vom Gerät aus nicht ändern:

- die **Client-ID** und die **Gerätezugangsdaten**, mit denen es sich verbindet;
- seine **Tags und Labels**. Die [Attributdatei](/docs/devices/attributes/) eines neuen Geräts legt sie bei seiner ersten
  Verbindung fest. Danach ändern Sie sie auf der Website oder über die API, online oder offline. Das Bearbeiten der Datei auf
  dem Gerät ändert sie nicht mehr.

Für Gerätegruppen, die Zugriff gewähren, und erst recht für Gruppen, die [eine Genehmigung erfordern](/docs/remote-access/access-requests/),
wählen Sie nach Client-IDs, Zugangsdaten, Tags oder Labels aus, nicht nach dem, was das Gerät meldet.

## Sehen, warum {#see-why}

**Am Gerät.** Die Karte **Zugriff** listet auf, wer das Gerät erreichen kann und wie:

- **Administratoren**, immer;
- jede Benutzergruppe mit jedem Weg, auf dem sie das Gerät erreicht: „auf der Liste dieses Geräts“ oder „über die Gerätegruppe
  `ci-runners`“;
- ob eine Genehmigung nötig ist, von wem und für wie lange;
- die Gerätegruppen, in denen das Gerät ist, und für jede, welche Regeln gegriffen haben, zum Beispiel „Tag `ci`“;
- Gerätegruppen, in denen das Gerät wegen Zugriffsanfragen gehalten wird, obwohl es ihnen nicht mehr entspricht.

Personen, die keine Administratoren sind, sehen, wie sie selbst das Gerät erreichen.

**An einer Gerätegruppe.** Die Vorschau im Editor listet die passenden Geräte mit den Regelwerten auf, die gegriffen haben.
Würde eine Änderung Geräte aus der Gruppe entfernen, listet sie diese vor dem Speichern auf.

**Über die API.** `GET /api/v1/clients/{client_id}/access` liefert dasselbe wie die Karte Zugriff:

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/clients/web-01/access
```

```json
{
  "data": {
    "client_id": "web-01",
    "admins_only": false,
    "own_list": ["support"],
    "groups": [
      {
        "id": "ci-runners",
        "member": true,
        "held": false,
        "list_group": false,
        "rules": [
          { "rule": "tag", "operator": "or", "patterns": ["ci*"], "values": ["ci", "linux"],
            "matched": true, "matched_values": ["ci"] }
        ],
        "allowed_user_groups": ["dev"],
        "approval": null
      }
    ],
    "user_groups": [
      { "name": "dev", "via": [{ "kind": "client_group", "id": "ci-runners" }], "approval": null },
      { "name": "support", "via": [{ "kind": "device" }], "approval": null }
    ]
  }
}
```

`via` gibt an, wie eine Benutzergruppe das Gerät erreicht: `device` ist die eigene Liste des Geräts, `client_group` eine
Gerätegruppe. Administratoren erhalten jede Gerätegruppe, auch die, in denen das Gerät nicht ist, mit den Regeln, die nicht
gegriffen haben. Andere Benutzer erhalten nur, was ihre eigenen Benutzergruppen betrifft, und `you` gibt an, wie sie das Gerät
erreichen.

## Gerätezugangsdaten sind kein Zugriff {#device-credentials-are-not-access}

**Einstellungen → Gerätezugangsdaten** (in der API Client-Authentifizierungs-IDs) listet die Zugangsdaten auf, mit denen sich
Geräte bei Procy verbinden. Sie erlauben einem Gerät, sich zu verbinden. Sie entscheiden nicht, wer das Gerät erreichen kann:
Das tun die eigene Liste des Geräts und seine Gerätegruppen. Siehe
[Einen Procy-Client installieren und ausführen](/docs/devices/install-and-run-a-client/).

## API-Referenz {#api-reference}

Ersetzen Sie `https://procy.sh` durch die Adresse Ihres eigenen Servers, wenn Sie selbst hosten. Tokens sind unter
[API-Authentifizierung](/docs/api-and-cli/api-authentication/) beschrieben. Alle diese Endpunkte erfordern einen
Administrator, außer `GET /clients/{client_id}/access`.

| Endpunkt | Funktion |
| --- | --- |
| `POST /api/v1/clients/{client_id}/acl` | setzt die eigene Liste des Geräts: `{"allowed_user_groups": ["support"]}` |
| `GET /api/v1/clients/{client_id}/access` | wer das Gerät erreichen kann und warum |
| `GET`, `POST`, `PUT`, `DELETE /api/v1/client-groups` | Gerätegruppen, siehe [Gerätegruppen](/docs/devices/client-groups/) |
| `POST /api/v1/client-groups/preview` | die Geräte, die bestimmte Regeln treffen, vor dem Speichern |
| `POST /api/v1/client-groups/{id}/clients` | fügt einer Gruppe ausgewählter Geräte ein Gerät hinzu |
| `DELETE /api/v1/client-groups/{id}/clients/{client_id}` | entfernt ein Gerät aus einer Gruppe ausgewählter Geräte |
| `GET /api/v1/user-groups/{name}/access` | Mitglieder, Gerätegruppen und Geräte einer Benutzergruppe |
| `PUT /api/v1/user-groups/{name}/members` | setzt die Mitglieder einer Benutzergruppe |
| `PUT /api/v1/user-groups/{name}/client-groups` | setzt die Gerätegruppen, in denen eine Benutzergruppe erlaubt ist |

`GET /api/v1/status` meldet `capabilities.device_access` als `true` auf Servern, die diese Endpunkte haben.
