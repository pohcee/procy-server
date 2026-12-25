---
title: "API-Tokens und Authentifizierung"
weight: 10
slug: api-authentication
source_hash: ffdff20db7812a546278c2d3f8ec3d505822c9557a163eaae58dd81c5587b085
---
{{< toc >}}

Skripte und Integrationen rufen die Procy-API mit einem persönlichen **API-Token** auf. Diese Seite zeigt, wie Sie eines
erstellen, wie Sie die API damit aufrufen und welche anderen Wege der Authentifizierung es gibt. Sie gilt für das gehostete
Procy und für selbst gehostete Server. Wo ein selbst gehosteter Server seine Benutzer speichert, wie die Zwei-Faktor-Anmeldung
und die delegierte Authentifizierung funktionieren, steht unter [Benutzerauthentifizierung](/docs/self-hosting/user-authentication/).

## Ein API-Token erstellen {#create-an-api-token}

1. Öffnen Sie in der Weboberfläche **Einstellungen → API-Tokens** und klicken Sie auf **API-Token hinzufügen**.
2. Geben Sie einen **Name** ein, etwa „Backup-Skript“.
3. Wählen Sie einen **Bereich**:

   | Bereich | Erlaubt |
   | --- | --- |
   | **Lesen** | Nur `GET`-Anfragen, keine WebSockets. |
   | **Lesen + Schreiben** | Alles, was Sie selbst tun können. |
   | **Client-Zugänge (Admin)** | Nur die Endpunkte für Client-Zugangsdaten (`/clients-auth`). Nur für Administratoren. |

4. Legen Sie optional **Läuft ab am** fest. Ohne Ablaufdatum ist das Token gültig, bis Sie es löschen.
5. Kopieren Sie das Token aus **Token erstellt**. Es wird nur einmal angezeigt.

Das Token sieht so aus: `Ab3dE6gH_8f14e45f-ceea-467f-a0a6-1e6f2c7b3d9a`. Der Teil vor dem Unterstrich ist sein **Präfix**, das
die Tokenliste anzeigt, damit Sie Tokens auseinanderhalten können. **Bearbeiten** ändert Name und Ablaufdatum eines Tokens;
**Löschen** widerruft es sofort.

Ein Token handelt als Sie, mit Ihren Berechtigungen, in der Organisation, in der Sie es erstellt haben. Gehören Sie mehreren
Organisationen an, erstellen Sie in jeder, die Sie per Skript steuern möchten, ein Token. Werden Sie aus einer Organisation
entfernt, werden Ihre Tokens dort widerrufen.

API-Tokens funktionieren weiterhin, wenn Sie sich mit Google, Microsoft oder einem anderen Identitätsanbieter anmelden, wenn
Ihre Organisation diese Anmeldung vorschreibt und wenn Sie die Zwei-Faktor-Anmeldung verwenden: Sie sind keine Passwörter.

## Die API aufrufen {#call-the-api}

Senden Sie Ihren Benutzernamen und das Token per HTTP-Basic-Authentifizierung. Beim gehosteten Procy ist Ihr Benutzername die
E-Mail-Adresse, mit der Sie sich anmelden, und die API liegt unter `https://procy.sh/api/v1`:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:Ab3dE6gH_8f14e45f-ceea-467f-a0a6-1e6f2c7b3d9a'

curl -s -u "$CREDS" "$PROCY/me" | jq
curl -s -u "$CREDS" "$PROCY/clients" | jq '.data[] | {id, name, connection_state}'
```

Auf einem selbst gehosteten Server verwenden Sie dessen Adresse, zum Beispiel `https://procy.example.com/api/v1`.

Die API antwortet in JSON; [jq](https://jqlang.github.io/jq/) macht es lesbar. Ergebnisse stehen in `data`; Fehler kommen als
Liste in `errors`, jeweils mit `code`, `title` und `detail`. Ein falsches oder abgelaufenes Token ergibt `401`. Eine Anfrage,
die der Bereich des Tokens nicht erlaubt, wird mit „the scope of the provided token is not authorized for this operation“
abgelehnt. Nach mehreren fehlgeschlagenen Versuchen antwortet der Server eine Zeit lang mit `429`; ein Skript sollte daher
beim ersten `401` aufhören, statt es erneut zu versuchen.

Die Endpunkte finden Sie in der [API-Referenz](/docs/api-and-cli/api-reference/), fertige Befehle, die darauf aufbauen, in
[procy-cli](/docs/api-and-cli/cli/).

{{< hint type=important >}}
Behandeln Sie ein Token wie ein Passwort: Halten Sie es aus Skripten in der Versionsverwaltung heraus (lesen Sie es aus einer
Umgebungsvariable oder einem Secret-Speicher), geben Sie ihm den kleinsten Bereich, der funktioniert, und legen Sie für Tokens,
die Sie an andere Systeme weitergeben, ein Ablaufdatum fest.
{{< /hint >}}

## Tokens über die API verwalten {#manage-tokens-through-the-api}

| Methode und Pfad | Funktion |
| --- | --- |
| `GET /me/tokens` | Ihre Tokens auflisten (Präfix, Name, Bereich, erstellt, Ablauf; nie das Geheimnis). |
| `POST /me/tokens` | Ein Token erstellen: `{"name": "...", "scope": "read", "expires_at": "2027-01-01T00:00:00Z"}`. Die Antwort enthält das Token, einmalig. |
| `PUT /me/tokens/{prefix}` | `name` und `expires_at` ändern. |
| `DELETE /me/tokens/{prefix}` | Das Token widerrufen. |

## Dienstkonten {#service-accounts}

Ein Skript oder CI-Job sollte nicht das Token einer Person verwenden: Es funktioniert nicht mehr, wenn diese Person geht, und
in einer Organisation, die Single Sign-On vorschreibt, hat der Job kein Google- oder Microsoft-Konto zum Anmelden. Verwenden
Sie stattdessen ein **Dienstkonto** (auf Servern mit `[storage] backend = "postgres"`, etwa beim gehosteten Procy):

* Es ist ein Mitglied mit der Anmeldemethode **service**. Es meldet sich nie an: kein Passwort, kein Single Sign-On, keine
  Sitzungen. Sein Anmeldename kann ein beliebiger Name sein, etwa `ci-rollout`; es muss keine E-Mail-Adresse sein.
* Seine Gruppen bestimmen, was es darf, wie bei allen anderen. Geben Sie ihm die kleinste Auswahl, die funktioniert.
* Ein Administrator erstellt und widerruft seine API-Tokens; der Job sendet eines per Basic-Authentifizierung als
  `<login>:<token>`. Änderungen an Tokens stehen im Audit-Protokoll der Organisation.

Wählen Sie auf der Seite **Benutzer** **Dienstkonto hinzufügen** und dann in seiner Zeile **API-Tokens**. Über die API:

```shell
# das Dienstkonto anlegen (Sitzung oder Token eines Administrators)
curl -s -u "$ADMIN:$ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"username": "ci-rollout", "sign_in": "service", "groups": ["ci-rollout"]}' \
  https://procy.example.com/api/v1/users
# ihm ein Token geben (die Antwort enthält es, einmalig)
curl -s -u "$ADMIN:$ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"name": "ci 2026-12", "scope": "read+write", "expires_at": "2027-12-01T00:00:00Z"}' \
  https://procy.example.com/api/v1/users/ci-rollout/tokens | jq -r .data.token
```

| Methode und Pfad (Administratoren) | Funktion |
| --- | --- |
| `GET /users/{login}/tokens` | Die Tokens des Dienstkontos auflisten. |
| `POST /users/{login}/tokens` | Eines erstellen (wie `POST /me/tokens`). |
| `PUT /users/{login}/tokens/{prefix}` | `name` und `expires_at` ändern. |
| `DELETE /users/{login}/tokens/{prefix}` | Es widerrufen. |

Diese Routen antworten mit `409` für jeden, der kein Dienstkonto ist: Personen verwalten ihre Tokens selbst.

Ein bestehendes Mitglied wird mit `PUT /users/{login}` `{"sign_in": "service"}` (oder **Bearbeiten** auf der Seite Benutzer) zu
einem Dienstkonto: Seine Sitzungen enden sofort, sein Passwort funktioniert nicht mehr, und seine vorhandenen Tokens
funktionieren weiter. Ein Anmeldename, der auch anderen Organisationen angehört, kann keines werden, und niemand kann sich
selbst zu einem machen.

**Ein Token austauschen:** Erstellen Sie das neue Token, stellen Sie den Job darauf um und widerrufen Sie dann das alte. Eine
Anfrage mit einem widerrufenen Token zählt als fehlgeschlagene Anmeldung, und nach mehreren davon antwortet der Server eine Zeit
lang für den gesamten Anmeldenamen mit `429`, was auch das neue Token blockieren würde.

## Sitzungstokens {#session-tokens}

Die Weboberfläche verwendet kurzlebige Sitzungstokens (JWTs). Sie können auch für ein Skript eines erhalten, indem Sie sich mit
Ihrem **Passwort** bei `/login` anmelden und das Token als Bearer-Token senden:

```shell
TOKEN=$(curl -s -u admin:$PASSWORD "https://procy.example.com/api/v1/login?token-lifetime=3600" | jq -r .data.token)
curl -s -H "Authorization: Bearer $TOKEN" https://procy.example.com/api/v1/clients | jq
```

`token-lifetime` wird in Sekunden angegeben: standardmäßig 10 Minuten, höchstens 90 Tage. `DELETE /logout` beendet die Sitzung.

Das erfordert ein Passwort und ist daher vor allem für selbst gehostete Server gedacht. Beim gehosteten Procy melden Sie sich
mit Google oder Microsoft an und haben kein Passwort; verwenden Sie ein API-Token.

Bei eingeschalteter Zwei-Faktor-Anmeldung liefert `/login` ein Token, das nur für `/verify-2fa` gilt. Senden Sie den Code mit
diesem Token dorthin, um ein vollwertiges Sitzungstoken zu erhalten; siehe
[Zwei-Faktor-Authentifizierung](/docs/self-hosting/user-authentication/#two-factor-auth).

### Sitzungstokens für eine CLI, ohne Passwort {#session-tokens-for-a-cli-without-a-password}

Ein Befehlszeilenwerkzeug kann ein Sitzungstoken so erhalten, wie sich ein Fernseher anmeldet (eine Geräteautorisierung wie in
RFC 8628), mit Google, Microsoft oder einem Passwort und mit der Zwei-Faktor-Anmeldung im Browser:

1. `POST /cli-login` (ohne Authentifizierung, optional `{"client_name": "laptop"}`) liefert einen `device_code`, einen kurzen
   `user_code` wie `ABCD-EFGH`, eine `verification_uri` (die Seite `/cli-login` der Weboberfläche), `expires_in`
   (600 Sekunden) und `interval` (5 Sekunden).
2. Sie öffnen die Seite, angemeldet bei der Organisation, die das Werkzeug verwenden soll, prüfen den Code und genehmigen ihn.
   Die Seite warnt, wenn die Anmeldung aus einem anderen Netzwerk als Ihrem gestartet wurde (`same_ip`): Genehmigen Sie nur
   Codes, die Ihr eigenes Werkzeug Ihnen anzeigt.
3. Das Werkzeug fragt alle `interval` Sekunden `POST /cli-login/token` mit `{"device_code": "..."}` ab. Bis Sie genehmigen,
   erhält es einen Fehler 400 mit dem Code `authorization_pending` (oder `slow_down`, `expired_token`, `access_denied`);
   danach einmalig `{"token", "username", "organization", "expires_at"}`. Fügen Sie `"token_lifetime"` in Sekunden hinzu, um
   die Lebensdauer der Sitzung festzulegen: standardmäßig 30 Tage, höchstens 90 Tage.

Die Sitzung gilt für den Anmeldenamen, der sie genehmigt hat, in der Organisation der genehmigenden Sitzung und mit derselben
Anmeldeart (demselben Anbieter oder einem Passwort), sodass die Anmelderichtlinie der Organisation gilt. Sie kann mit
`POST /me/organization` die Organisation wechseln, erscheint bei Ihren anderen Sitzungen, und `DELETE /logout` beendet sie. Die
Adresse der Seite stammt aus `[oidc] ui_url`, sonst aus `[signup] public_url`, sonst aus `[api] base_url`, sonst aus der
Adresse, die das Werkzeug aufgerufen hat.

## Basic-Authentifizierung mit einem Passwort {#basic-authentication-with-a-password}

Ein selbst gehosteter Server akzeptiert bei jeder Anfrage auch Ihren Benutzernamen und Ihr Passwort, auf dieselbe Weise wie ein
Token:

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/clients | jq
```

Das funktioniert nicht mehr, wenn die Zwei-Faktor-Anmeldung eingeschaltet ist, wenn Ihre Organisation die Anmeldung über einen
Identitätsanbieter vorschreibt, und für Anmeldenamen, die mehr als einer Organisation angehören. Verwenden Sie in diesen Fällen
(und am besten immer) ein API-Token, damit das Skript Ihr Passwort nicht enthält.

**Selbst gehostet:** Sitzungstokens werden mit `[api] jwt_secret` signiert. Setzen Sie es nicht, wird beim ersten Start ein
zufälliges Geheimnis erzeugt und als `rportd-jwt-secret.txt` im Datenverzeichnis gespeichert. Server, die die Tokens des
jeweils anderen akzeptieren müssen, brauchen dasselbe Geheimnis (mindestens 16 Zeichen, zum Beispiel `openssl rand -hex 32`).
