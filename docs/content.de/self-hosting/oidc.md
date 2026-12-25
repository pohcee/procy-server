---
title: "Anmelden mit Google oder Microsoft (OpenID Connect, SSO)"
weight: 80
slug: oidc
source_hash: 0e0834ba8f099234cbc1e8a3bc814708c981f5924f4fad7a6811f3a94473bd6b
---
{{< toc >}}

Lassen Sie Benutzer eines selbst gehosteten Servers sich mit Google, Microsoft (Geschäfts- und Schulkonten von Microsoft Entra
ID) oder einem anderen OpenID-Connect-Anbieter anmelden, statt oder neben einem Passwort. Auf [procy.sh](https://procy.sh) ist
die Anmeldung mit Google und Microsoft bereits eingeschaltet. Mit eingeschaltetem `[oidc]` zeigt die Anmeldeseite eine
Schaltfläche pro Anbieter, etwa **Mit Google anmelden** und **Mit Microsoft anmelden**, neben dem Passwortformular. Der Server
sieht nie ein Google- oder Microsoft-Passwort: Der Anbieter meldet den Benutzer an, und der Server prüft das ID-Token, das er
zurückerhält.

Ein Server und eine Organisation können gleichzeitig Mitglieder jedes Anbieters haben: Alice meldet sich mit Google an, Bob mit
Microsoft, und dieselbe Person kann beide für denselben Anmeldenamen verwenden.

## Wie Konten zugeordnet werden {#how-accounts-are-matched}

Jeder Anbieter funktioniert gleich: Die E-Mail-Adresse des Kontos beim Anbieter wird einem bestehenden Anmeldenamen dieses
Servers zugeordnet, entweder weil der Anbieter für die Adresse bürgt oder weil ein an sie gesendeter Code sie bestätigt.

* **Eine Anmeldung legt nie ein Konto an.** Sie meldet an einem bestehenden Anmeldenamen an, dessen Benutzername die
  E-Mail-Adresse des Kontos ist. Adressen werden nur in ASCII-Kleinbuchstaben verglichen; eine Adresse mit einem anderen Zeichen
  (einem ähnlich aussehenden Buchstaben wie dem Kelvin-Zeichen für K) trifft keinen Anmeldenamen. Benutzer kommen weiterhin von
  einem Administrator, einer Einladung oder der
  [Selbstregistrierung](/docs/self-hosting/multi-tenancy/#self-service-signup), bei der sich Google- und Microsoft-Konten auf
  dieselbe Weise registrieren. Beim Hinzufügen eines Mitglieds wird nie festgelegt, welchen Anbieter es verwenden wird.
* **Der Anbieter bürgt für die Adresse**, jeder auf seine Weise:
  * **Google:** nur für Adressen, die Google verwaltet: Gmail- und Google-Workspace-Konten. Ein privates Google-Konto, das mit
    einer anderen Adresse registriert ist (über die sein Inhaber möglicherweise keine Kontrolle mehr hat), wird abgelehnt
    (`unmanaged_email`), ebenso ein nicht bestätigtes (`email_unverified`). Google erhält nie einen Code.
  * **Microsoft:** nur für ein **Mitglied** des Mandanten des Tokens (`acct` 0 und kein `idp`, das einen anderen Aussteller
    nennt), dessen Mandant die Domain der Adresse bestätigt hat (`xms_edov` true). Mit gesetztem `tenant` auch für die Adresse
    eines Mitglieds mit einer Domain aus den `allowed_domains` dieses Anbieters. Nie für die Adresse eines Gasts (`acct` 1): Bei
    einem Gast sagt `xms_edov` nur, wie sich der Gast bei sich zu Hause angemeldet hat, und der Administrator des einladenden
    Mandanten kann bei einem Gast jede beliebige Adresse eintragen. Private Microsoft-Konten (outlook.com, hotmail.com) werden
    abgelehnt (`personal_account`).
  * **Ein anderer Anbieter:** wenn sein ID-Token `email_verified` angibt.
* **Andernfalls bestätigt ein Code die Adresse.** Siehe [unten](#when-the-provider-doesnt-vouch-for-the-address). Ein
  Microsoft-Konto ohne E-Mail-Adresse gibt seine Geschäftsadresse ein, die dann auf dieselbe Weise bestätigt wird.
* **Die erste Anmeldung verankert das Konto des Anbieters** am Anmeldenamen: bei Google Aussteller und Subject, bei Microsoft den
  Mandanten und die Objekt-ID des Benutzers (nie die E-Mail-Adresse oder den UPN). Danach wird der Anmeldename über diese
  Verankerung gefunden, auch wenn sich die E-Mail-Adresse ändert, ohne Code, und ein anderes Konto desselben Anbieters, das
  später die Adresse beansprucht, wird abgelehnt (`account_mismatch`), auch das Konto derselben Person in einem anderen
  Microsoft-Mandanten und auch nach einem Code. Ein Anmeldename hat höchstens eine Verankerung pro Anbieter, also ein Google- und
  ein Microsoft-Konto. Die Anmelderichtlinie der Organisation wird geprüft, bevor etwas verankert wird, sodass eine abgelehnte
  Anmeldung nichts verknüpft.
* **Eine Adresse verknüpft einen Anmeldenamen nur, solange er keine Verankerung eines anderen konfigurierten Anbieters hat.** Wer
  sich mit Google anmeldet und dann Microsoft versucht, erhält `other_provider` („Melden Sie sich auf diese Weise an und fügen Sie
  dann Ihr Microsoft-Konto in Ihrem Profil unter „Anmeldewege“ hinzu“), angezeigt erst, wenn für die Adresse gebürgt oder sie
  bestätigt ist. Die Person verbindet das Konto in ihrem Profil ([unten](#connect-another-provider)); die Adressen müssen nicht
  übereinstimmen.
* **Verankerungen eines nicht mehr konfigurierten Anbieters sperren niemanden aus, öffnen das Konto aber auch nicht.** Hat ein
  Anmeldename nur Verankerungen von Anbietern, die aus `[oidc]` entfernt wurden (zum Beispiel weil ein generischer Anbieter
  durch einen anderen Aussteller ersetzt wurde), verknüpft eine Anmeldung über einen konfigurierten Anbieter ihn über die Adresse
  erst nach einem **an die Adresse gesendeten Code**, egal welcher Anbieter es ist und wofür er bürgt; die neue Verknüpfung wird
  per E-Mail an das Konto gemeldet und protokolliert. Ohne `[smtp]` wird eine solche Anmeldung abgelehnt
  (`email_confirmation_unavailable`); die Person meldet sich mit ihrem Passwort an, oder ein Administrator entfernt die alten
  Verankerungen (siehe unten). Ein vorübergehend entfernter Anbieter lässt also nie einen anderen seine Konten allein über die
  E-Mail-Adresse übernehmen.
* **Eine Ausnahme hält eine unveränderte Konfiguration funktionsfähig:** Verankerungen, die das Release vor den mehreren
  Anbietern geschrieben hat (sie haben keine Aussteller-Gruppe), zum Beispiel eines damals ersetzten Ausstellers. Der
  **Legacy-Anbieter** (siehe unten) verknüpft einen solchen Anmeldenamen ohne Code über die Adresse, wie es jenes Release getan
  hat, wenn er nach den Regeln jenes Releases für die Adresse bürgt (eine bestätigte E-Mail-Adresse; bei Google eine Gmail- oder
  Workspace-Adresse), und nur, wenn **jede** alte Verankerung des Anmeldenamens von dieser Art ist. Die Verknüpfung wird
  protokolliert und, wenn der Server E-Mails senden kann, per E-Mail an das Konto gemeldet. Ein anderer Anbieter oder eine von
  diesem Release geschriebene Verankerung (auch eines inzwischen entfernten Anbieters) braucht weiterhin den Code.
* **Der Aussteller von Google ist mit und ohne `https://` derselbe**: Die ID-Tokens von Google können ihn `accounts.google.com`
  nennen, und frühere Releases haben ihn so verankert, wie das Token ihn angab. Solche Verankerungen sind dasselbe Google-Konto.
* **Alte Verankerungen auf einem Server entfernen, der keine E-Mails senden kann:** Ein Administrator öffnet das Mitglied auf der
  Seite **Benutzer** und entfernt seine Anmeldekonten, oder ruft `GET /api/v1/users/{user}/oidc-identities` auf, um sie zu sehen,
  und `DELETE /api/v1/users/{user}/oidc-identity` (alle Verankerungen; mit `?provider=<id>` die eines konfigurierten Anbieters).
  Verankerungen eines nicht mehr konfigurierten Anbieters lassen sich nur mit dem Aufruf ohne `provider` entfernen. Die nächste
  Anmeldung verknüpft den Anmeldenamen dann über seine Adresse, über einen Anbieter, der für sie bürgt.
* Ein Administrator entfernt eine Verankerung auf der Seite **Benutzer** (`DELETE /api/v1/users/{user}/oidc-identity?provider=<id>`;
  ohne `provider` alle Verankerungen), wenn jemand das Konto wechselt; `GET /api/v1/users/{user}/oidc-identities` listet sie auf,
  und Mitglieder sehen ihre eigenen unter `GET /api/v1/me/oidc-identities`. Das Umbenennen eines Anmeldenamens entfernt die
  Verankerungen ebenfalls. Jede neue Verankerung wird ins Audit-Protokoll geschrieben und per E-Mail an das Konto gemeldet (wenn
  der Server E-Mails senden kann).
* **Kein zweiter Faktor vom Server.** Der Anbieter erzwingt seinen eigenen (Bestätigung in zwei Schritten bei Google, MFA oder
  bedingter Zugriff bei Microsoft Entra), daher fragt eine Single-Sign-On-Anmeldung nach keinem TOTP- oder 2FA-Code. Um für jedes
  Mitglied einen zweiten Faktor vorzuschreiben, erzwingen Sie ihn beim Anbieter.
* Ein Mitglied mehrerer Organisationen erhält dieselbe Organisationsauswahl wie nach einer Anmeldung mit Passwort. Die Sitzung
  ist dieselbe wie nach einer Passwortanmeldung (Token, Lebensdauer, Berechtigungen) und merkt sich den Anbieter
  (`auth_provider` von `GET /api/v1/me`).

## Wenn der Anbieter nicht für die Adresse bürgt {#when-the-provider-doesnt-vouch-for-the-address}

Ein Microsoft-Konto, dessen Mandant die Domain nicht bestätigt hat, ein Gast, ein Konto, dessen Token `acct` oder `xms_edov`
fehlt, oder ein generischer Anbieter ohne `email_verified`: Statt abzulehnen, sendet der Server einen Code an die Adresse, und die
Seite fragt danach. Ein Microsoft-Konto, das keine Adresse sendet, fragt zuerst nach der Geschäftsadresse der Person
(`POST /api/v1/oidc/confirm/email`); einer eingegebenen Adresse wird nie vertraut, bevor ihr Code zurückkommt.

* **Das Postfach beweist die Adresse.** Die Eingabe des Codes lässt das anfragende Anbieterkonto sich als Inhaber der Adresse
  anmelden, daher nennen die Seite (`POST /api/v1/oidc/confirm/info`, aus den Daten des Servers, nie aus der URL) und die E-Mail
  beide dieses Konto (seinen Anmeldenamen und Anzeigenamen, wie der Anbieter sie gesendet hat, und bei Microsoft seine
  Mandanten-ID) und sagen das klar. Die E-Mail nennt außerdem Zeit, Client-Adresse und Browser der Anfrage. Wer einen Code
  erhält, den er nicht angefordert hat, ignoriert ihn: Ohne den Code ändert sich nichts.
* Der Code hat 6 Ziffern, gilt 10 Minuten und für 5 Versuche, einmalig und nur in dem Browser, der die Anmeldung begonnen hat
  (`POST /api/v1/oidc/confirm`, mit dem Cookie der Bestätigung). Er wird als Hash gespeichert. Eine gültige Code-Seite, die in
  einem anderen Browser geöffnet wird, wird abgelehnt, zählt aber nicht als Rateversuch für die IP-Sperre; eine erfundene schon.
* Höchstens 5 Codes pro Stunde pro Adresse und pro Anbieterkonto und 20 pro Client-Adresse (eine IPv6-Adresse zählt nach ihrem
  /64), auch für eine eingegebene Adresse. Jede Zählung und ihr neuer Code sind ein Schritt unter einer Datenbanksperre, sodass
  parallele Anfragen auf beliebig vielen Knoten nie eine Grenze überschreiten.
* Seite und E-Mail sind dieselben, ob die Adresse einen Anmeldenamen hat oder nicht; erst nach dem richtigen Code meldet die
  Anmeldung „Für die E-Mail-Adresse … gibt es kein Konto“.
* Die E-Mail nennt den Server und das anfragende Anbieterkonto (bei Microsoft seine Mandanten-ID) und sagt, dass der Code nie
  weitergegeben werden darf.
* Mit dem richtigen Code geht die Anmeldung oder Registrierung weiter, als hätte der Anbieter gebürgt: Die Identität wird
  verankert, sodass spätere Anmeldungen keinen Code brauchen. Bei einer Registrierung ist der Code ein Schritt derselben
  Registrierung (der Name der Organisation bleibt erhalten).
* Jeder Schritt steht im Audit-Protokoll (`confirmation_sent`, `confirmation_wrong_code`, `confirmation_confirmed`) und
  funktioniert über die Knoten eines Clusters hinweg.
* **Der Server muss E-Mails senden können:** `[smtp]` oder der Mailer der Registrierung. Ohne einen davon werden diese
  Anmeldungen mit `email_confirmation_unavailable` abgelehnt (oder `email_required`, wenn Microsoft keine Adresse gesendet hat);
  Mitglieder melden sich dann mit ihrem Passwort an.

## Einen weiteren Anbieter verbinden {#connect-another-provider}

Ein Mitglied, das sich mit einem Anbieter anmeldet, fügt in seinem **Profil** unter **Anmeldewege** einen weiteren hinzu
(**Microsoft-Konto hinzufügen**). Jedes dort aufgeführte Konto öffnet denselben Benutzer, und die Zeile des Kontos, das diese
Sitzung verwendet hat, weist darauf hin. Das funktioniert nur
aus einer Sitzung, die **auf der Website** angemeldet wurde: eine Sitzung aus einer Passwortanmeldung (mit ihrem zweiten Faktor,
wenn einer verlangt ist) oder einer Anbieteranmeldung auf der Website, oder eine, die daraus durch einen Organisationswechsel
entstanden ist. Nie eine Sitzung von `procy login` (auch nicht eine, die eine Website-Sitzung genehmigt hat), ein API-Token oder
eine Sitzung aus der Zeit vor diesem Release. Die Sitzung muss aus den letzten 15 Minuten stammen (sonst `reauth_required`; melden
Sie sich erneut an), und es gilt nur für diese Sitzung **und diesen Browser**:

1. `POST /api/v1/me/oidc-connect {provider}` setzt ein Cookie, das die Verbindung an diesen Browser bindet, und liefert die
   Adresse, die der Browser aufruft (`GET /api/v1/oidc/login?connect=…`, einmal gültig für 2 Minuten und nur mit dem Cookie: in
   jedem anderen Browser tut sie nichts).
2. Der Anbieter meldet die Person an und schickt den Browser mit einem Verbindungscode zurück zur Weboberfläche.
3. Die Weboberfläche zeigt das Anbieterkonto vom Server (`POST /api/v1/me/oidc-connect/pending {code}`) und den Anmeldenamen,
   den es öffnen wird, und fragt **Diese Anmeldemethode hinzufügen?**; sie verbindet nie von selbst. Ist die Adresse des Kontos
   nicht der Anmeldename, bestätigt die Person zuerst, dass beide Adressen ihr gehören.
4. Beim Klick verankert `POST /api/v1/me/oidc-connect/finish {code}` dieses Konto.

Eine Verbindung, die von einer anderen Sitzung, einem anderen Konto oder einem anderen Browser begonnen wurde, wird abgelehnt
(`connect_mismatch`), sodass ein Link, den jemand anderes schickt, dessen Konto nicht an Ihres hängen kann. Die Adresse des
Anbieterkontos muss nicht die des Anmeldenamens sein. Das Konto erhält eine E-Mail darüber und das Audit-Protokoll einen Eintrag
(`connected`). Das Zugriffsprotokoll (`access_log_file`) lässt die Einmalwerte dieser Adressen weg (`connect`, `code` und
`state` des Anbieters).

## Wer sich wie anmelden darf {#who-may-sign-in-how}

Auf einem eigenständigen Server (SQLite) darf jeder Benutzer sowohl ein Passwort als auch Single Sign-On verwenden. Auf einem
Server mit `[storage] backend = "postgres"` meldet sich jedes Mitglied mit einem **Passwort**, mit **Single Sign-On** (jedem
Anbieter aus `[oidc]`) oder mit **beidem** (Standard) an. Die Einstellung nennt nie einen Anbieter:

* **Plattformbetreiber** (Mitglieder von `_system`) melden sich nur mit Single Sign-On an, und nur über die Anbieter mit
  `operators = true` (bei jedem Anbieter der Liste gesetzt; siehe [unten](#configure-the-server)); ein anderer Anbieter erhält
  `operator_provider`. Eine Passwortanmeldung wird abgelehnt, auch wenn das Konto ein Passwort hat, und
  `rportd org add-admin _system <email>` legt Betreiber ohne Passwort an.
* **Eine Organisation kann Single Sign-On vorschreiben.** Ihre Administratoren schalten das mit dem Schalter **Anmeldung mit …
  vorschreiben** auf der Seite **Organisation** ein (API: `PUT /api/v1/organization/sign-in`; Betreiber:
  `PUT /api/v1/operator/organizations/{id}/sign-in`). Passwortanmeldungen erhalten dann 403 `oidc_required`, Passwortsitzungen
  enden bei ihrer nächsten Anfrage (auf anderen Knoten innerhalb von 15 Sekunden), und neue Mitglieder werden ohne Passwort
  angelegt. Mitglieder melden sich weiter mit dem Anbieter an, den sie verwenden. Ein Administrator kann es nur einschalten,
  während er mit Single Sign-On (einem beliebigen Anbieter) angemeldet ist, sodass er sich nicht selbst aussperren kann.
* **Pro Mitglied.** Ein Administrator legt die Methode eines Mitglieds auf der Seite **Benutzer** fest (API: `sign_in` in
  `POST /api/v1/users` und `PUT /api/v1/users/{user}`). Mitglieder ändern ihre eigene in ihrem Profil
  (`PUT /api/v1/me/sign-in`); „Nur Single Sign-On“ setzt zuerst eine Single-Sign-On-Verknüpfung voraus. Die gespeicherten Werte
  bleiben `both`, `password`, `oidc` und `service`.
* **API-Tokens** sind keine Passwörter: Sie funktionieren weiter.
* **`procy login`** (die CLI) wird in der Weboberfläche genehmigt und meldet sich so an, wie die genehmigende Sitzung angemeldet
  war, einschließlich des Anbieters.
* **Dienstkonten** sind für Automatisierung (CI, Skripte) in Organisationen gedacht, die Single Sign-On vorschreiben: Sie melden
  sich nie an und brauchen daher weder ein Anbieterkonto noch eine E-Mail-Adresse als Anmeldenamen. Siehe
  [Dienstkonten](/docs/api-and-cli/api-authentication/#service-accounts).

Die Richtlinie gilt nur, solange `[oidc]` eingeschaltet ist, daher lassen sich ein Ausfall des Anbieters oder ein
Konfigurationsfehler beheben, indem Sie `[oidc]` ausschalten. Ohne Passwort angelegte Konten können sich trotzdem nicht mit einem
anmelden: Ein leeres Passwort stimmt nie.

## Den Google-OAuth-Client anlegen {#create-the-google-oauth-client}

1. Wählen Sie in der [Google Cloud Console](https://console.cloud.google.com/) ein Projekt, öffnen Sie **APIs & Services → OAuth
   consent screen** und konfigurieren Sie ihn: Benutzertyp **External** (oder **Internal**, um nur Ihren Workspace zuzulassen),
   den Namen der App, eine Support-E-Mail-Adresse und ausschließlich die Scopes `openid`, `email` und `profile`.
2. Öffnen Sie **APIs & Services → Credentials → Create credentials → OAuth client ID**, Anwendungstyp **Web application**.
3. Fügen Sie unter **Authorized redirect URIs** den Callback des Servers exakt hinzu: `https://<api domain>/api/v1/oidc/callback`.
   Google erlaubt keine Platzhalter: Jede Domain, unter der die API erreichbar ist, braucht einen eigenen Eintrag.
4. Speichern Sie und kopieren Sie Client-ID und Secret. Legen Sie das Secret in einer Datei ab, die nur der Benutzer lesen kann,
   unter dem `rportd` läuft, zum Beispiel `/etc/rport/oidc-client-secret` mit Modus `0640`, Eigentümer `root`, Gruppe `rport`.

## Die Microsoft-App anlegen {#create-the-microsoft-app}

Die Anmeldung mit Microsoft akzeptiert Geschäfts- und Schulkonten jedes Microsoft-Entra-ID-Mandanten (Microsoft-365-Organisationen)
oder nur eines Mandanten. Sie brauchen ein Konto, das in einem eigenen Mandanten Apps registrieren darf; jeder Mandant
funktioniert, auch ein kostenloser.

1. Öffnen Sie das [Microsoft Entra Admin Center](https://entra.microsoft.com/) und dann **Entra ID → App registrations → New
   registration**.
2. Geben Sie ihr einen Namen (Benutzer sehen den Namen bei der Zustimmung). Wählen Sie unter **Supported account types**
   **Accounts in any organizational directory (Any Microsoft Entra ID tenant - Multitenant)**. Für einen Server nur eines
   Unternehmens wählen Sie **Accounts in this organizational directory only (Single tenant)** und setzen `tenant` (siehe unten).
3. Wählen Sie unter **Redirect URI** die Plattform **Web** und geben Sie den Callback des Servers exakt ein:
   `https://<api domain>/api/v1/oidc/callback`. Registrieren Sie die App.
4. Kopieren Sie unter **Overview** die **Application (client) ID** und bei einem einzelnen Mandanten die **Directory (tenant) ID**.
5. Fügen Sie die optionalen Claims des **ID**-Tokens hinzu (Tabelle unten). Stimmen Sie zu, wenn Sie gefragt werden, ob die
   Microsoft-Graph-Berechtigung `email` eingeschaltet werden soll.
6. **API permissions** braucht nur die delegierten Microsoft-Graph-Berechtigungen `openid`, `email` und `profile` (das
   voreingestellte `User.Read` kann bleiben).
7. Öffnen Sie **Certificates & secrets → Client secrets → New client secret** und kopieren Sie seinen **Value** (nicht die
   Secret-ID) in eine Datei, die nur der Benutzer lesen kann, unter dem `rportd` läuft, zum Beispiel
   `/etc/rport/oidc-microsoft-secret` mit Modus `0640`, Eigentümer `root`, Gruppe `rport`. Secrets laufen ab (spätestens nach
   24 Monaten): Notieren Sie das Datum und ersetzen Sie die Datei vorher.

**Optionale Claims.** Stand Dezember 2026:

| Claim | Funktion hier | Wie Sie ihn hinzufügen | Ohne ihn |
| --- | --- | --- | --- |
| `email` | die zugeordnete Adresse | **Token configuration → Add optional claim**, Typ **ID** | die Person gibt ihre Adresse ein und bestätigt sie mit einem Code |
| `acct` | unterscheidet Mitglieder (0) von Gästen (1) | genauso | jede erste Anmeldung braucht einen Code |
| `xms_edov` | die Domain ist bestätigt | im **Manifest** (siehe unten) | jede erste Anmeldung braucht einen Code, sofern nicht `tenant` und `allowed_domains` bürgen |
| `idp` | nennt den Heimat-Aussteller eines Gasts | nichts: Microsoft sendet ihn, wenn er vom Aussteller abweicht | — |

Das Portal listet `xms_edov` nicht mehr auf: Öffnen Sie **Manifest** und fügen Sie `{"name": "xms_edov", "essential": false}` zu
`optionalClaims.idToken` hinzu. Das Portal warnt eventuell, dass dies kein gültiger optionaler Claim sei; der Claim wird trotzdem
gesendet.

Der Server verwendet `upn`, `preferred_username`, `verified_primary_email` und `verified_secondary_email` nicht. Schalten Sie im
Manifest nie **`acceptMappedClaims`** ein und weisen Sie der App keine Claims-Mapping-Richtlinie zu: Beides ließe einen
Mandantenadministrator Claims wie `email` in den Tokens umschreiben, denen dieser Server vertraut.

**Genehmigung durch jede Organisation.** Viele Mandanten erlauben ihren Benutzern nicht, Apps eines nicht verifizierten
Herausgebers zuzustimmen, daher endet deren erste Anmeldung mit `admin_consent_required`. Die Seite zeigt dem Administrator des
Mandanten dann einen Link, `https://<api domain>/api/v1/oidc/admin-consent?provider=microsoft`, der ihn zu Microsoft schickt, um
die App für seine ganze Organisation zu genehmigen, und zurück zur Anmeldeseite (mit `&signup=1` zurück zur Registrierungsseite,
wo die Person ihre Registrierung später mit dem eingegebenen Namen der Organisation abschließt). Wenn Sie sich als Herausgeber
verifizieren lassen (**Branding & properties → Publisher verification**, wofür eine ID des Microsoft AI Cloud Partner Program
nötig ist), wird eine Genehmigung seltener nötig, aber das ist optional.

Eine nationale Cloud verwendet ihre eigene Authority als `issuer`, zum Beispiel
`https://login.microsoftonline.us/organizations/v2.0`.

## Den Server konfigurieren {#configure-the-server}

Führen Sie pro Anbieter eine Tabelle `[[oidc.providers]]` auf. Die Reihenfolge ist die Reihenfolge der Schaltflächen.

```toml
[oidc]
  enabled = true
  ## Die bei jedem Anbieter registrierte Redirect-URI.
  redirect_url = "https://procy.example.com/api/v1/oidc/callback"
  ## Die Weboberfläche, zu der eine Anmeldung zurückkehrt (ihre Seite /auth/oidc). Standard: Schema und Host von redirect_url.
  #ui_url = "https://procy.example.com"

[[oidc.providers]]
  ## Eine kurze ID: Kleinbuchstaben, Ziffern und "-". Sie wird mit jeder Verankerung und Sitzung gespeichert: nicht ändern.
  id = "google"
  ## google, microsoft oder generic
  type = "google"
  client_id = "1234-abc.apps.googleusercontent.com"
  ## Das Client-Secret wird nur aus dieser Datei gelesen, nie aus der Konfiguration selbst.
  client_secret_file = "/etc/rport/oidc-client-secret"
  ## Nur diese Google-Workspace-Domains (Claim hd).
  #allowed_domains = ["example.com"]
  ## Plattformbetreiber dürfen sich über diesen Anbieter anmelden: erforderlich, und bei mindestens einem Anbieter true.
  operators = true

[[oidc.providers]]
  id = "microsoft"
  type = "microsoft"
  client_id = "00000000-0000-0000-0000-000000000000"
  client_secret_file = "/etc/rport/oidc-microsoft-secret"
  ## Standard: Geschäfts- und Schulkonten jedes Mandanten.
  #issuer = "https://login.microsoftonline.com/organizations/v2.0"
  ## Nur ein Unternehmen: seine Directory (tenant) ID.
  #tenant = "11111111-2222-3333-4444-555555555555"
  ## Nur diese E-Mail-Domains. Mit tenant gilt für die Adresse eines Mitglieds mit einer dieser Domains als gebürgt.
  #allowed_domains = ["example.com"]
  #button_label = "Sign in with Microsoft"
  operators = true

#[[oidc.providers]]
#  id = "okta"
#  type = "generic"
#  issuer = "https://example.okta.com"
#  client_id = "…"
#  client_secret_file = "/etc/rport/oidc-okta-secret"
#  button_label = "Sign in with Okta"
#  operators = false
```

* **`tenant`** (nur Microsoft) lässt einen einzigen Mandanten zu: Jeder andere erhält `wrong_tenant`, geprüft sowohl am Claim
  `tid` als auch am Aussteller. Für die Adressen seiner Mitglieder mit einer Domain aus `allowed_domains` gilt dann auch ohne
  `xms_edov` als gebürgt, weil das eigene Verzeichnis dieses Unternehmens für sie bürgt. Andere Adressen, Gäste (von anderswo
  eingeladene Konten) und alle, wenn der Claim `acct` fehlt, brauchen `xms_edov` oder einen Code.
* **`operators`** muss bei jedem Eintrag `[[oidc.providers]]` gesetzt und bei mindestens einem true sein, sonst startet der
  Server nicht. Das Startprotokoll listet die Anbieter auf, die Betreiber verwenden dürfen. Die ältere Form mit einem einzigen
  Anbieter erlaubt Betreiber wie bisher.
* **Der Legacy-Anbieter** ist der, den frühere Releases mit einem einzigen Anbieter verwendet haben: Ihre Sitzungen, offenen
  Anmeldungen und Genehmigungen von `procy login` speichern keinen Anbieter und zählen als seine, und seine Sitzungen und
  Anmeldecodes behalten die Formen, die diese Releases akzeptieren. Er ist fest, nie einfach der erste in der Liste: der
  Anbieter der Form mit einem einzigen Anbieter, sonst der mit `legacy = true` (höchstens einer), sonst der Anbieter vom Typ
  `google`. Kennzeichnen Sie Ihren früheren Anbieter mit `legacy = true`, wenn er nicht Google ist. Ohne Legacy-Anbieter enden
  Sitzungen, die keinen nennen, jede Sitzung hat die neuere Form, und Anmeldenamen, die nur frühere Releases verankert haben,
  brauchen einen per E-Mail gesendeten Code; der Server protokolliert beim Start eine Warnung. Eine Umsortierung der Liste
  ändert nichts.
* Es darf einen Anbieter vom Typ `microsoft` geben; ein generischer Anbieter kann nicht den Aussteller von Google verwenden.

Die ältere Form mit einem einzigen Anbieter funktioniert weiterhin und entspricht einem Anbieter (ID `google`, wenn `issuer` der
von Google ist oder fehlt, sonst ID `oidc` vom Typ generic):

```toml
[oidc]
  enabled = true
  #issuer = "https://accounts.google.com"
  client_id = "1234-abc.apps.googleusercontent.com"
  client_secret_file = "/etc/rport/oidc-client-secret"
  redirect_url = "https://procy.example.com/api/v1/oidc/callback"
  #allowed_domains = ["example.com"]
  #button_label = "Sign in with Google"
```

Um Microsoft hinzuzufügen, verschieben Sie `issuer`, `client_id`, `client_secret_file`, `allowed_domains` und `button_label` in
einen Eintrag `[[oidc.providers]]` mit `id = "google"` (oder `id = "oidc"`, `type = "generic"` und `legacy = true` für einen
anderen Aussteller), damit bestehende Verankerungen und Sitzungen ihren Anbieter behalten. Beide Formen zu mischen ist ein Fehler.

Der Server liest die Secret-Dateien beim Start und verweigert den Start, wenn eine fehlt oder leer ist. Das Discovery-Dokument und
die Schlüssel eines Anbieters werden bei dessen erster Anmeldung abgerufen, sodass der Server auch startet, wenn ein Anbieter
nicht erreichbar ist. `redirect_url` und die Aussteller müssen `https` sein (einfaches `http` nur für `localhost` und
Loopback-Adressen).

Geben Sie in einem [Cluster](/docs/self-hosting/postgres/#run-several-nodes) jedem API-Prozess dieselben `[oidc]`-Einstellungen.
Eine Anmeldung kann auf einem Knoten beginnen und auf einem anderen zurückkommen: Offene Anmeldungen und Codes werden in der
Datenbank gehalten. Wird ein Anbieter aus `[oidc]` entfernt, funktionieren seine Sitzungen ab ihrer nächsten Anfrage nicht mehr:
Sie werden abgelehnt, solange der Anbieter nicht konfiguriert ist. Konfigurieren Sie ihn vor ihrem Ablauf erneut mit derselben ID,
funktionieren sie wieder. Um sie endgültig zu beenden, löschen Sie die Sitzungen der betroffenen Personen
(`DELETE /api/v1/users/{user_id}/sessions`).

### Einen Cluster aktualisieren und zurücksetzen {#upgrading-and-rolling-back-a-cluster}

Um einen Anbieter hinzuzufügen, aktualisieren Sie zuerst jeden Knoten auf ein Release, das `[[oidc.providers]]` kennt, dann die
Weboberfläche, und erst dann ändern Sie die Konfiguration: Ein früherer Knoten kann die neue Form nicht lesen. Solange Knoten
beider Releases laufen, lehnen die früheren ab, was nur die neueren annehmen sollen:

* eine Sitzung jedes Anbieters außer dem Legacy-Anbieter ist mit HS384 signiert, und frühere Knoten akzeptieren nur HS256: Sie
  antworten mit 401, und die Weboberfläche meldet sich auf dem Knoten, den sie erreicht, erneut an;
* ihr Anmeldecode wird in einer Form nachgeschlagen, die frühere Knoten nicht finden, daher können sie ihn nicht in eine Sitzung
  ihres einen Anbieters umwandeln;
* eine offene Anmeldung eines anderen Anbieters, die zu einem früheren Knoten zurückkommt, besteht dessen Prüfungen nicht (der
  falsche Anbieter löst den Code ein).

* über https heißt das Anmelde-Cookie jetzt `__Host-procy_oidc` (nur von diesem Host gesetzt, Pfad `/`), wo frühere Releases
  `procy_oidc` verwendet haben. Eine auf einem früheren Knoten begonnene Anmeldung wird auf einem neueren dennoch abgeschlossen,
  der das alte Cookie nur dafür akzeptiert: für eine offene Anmeldung oder einen Anmeldecode, den ein früherer Knoten geschrieben
  hat (er nennt keinen Anbieter), nie für einen, den ein neuerer Knoten geschrieben hat, eine Bestätigung oder eine Verbindung.
  Eine Anmeldung, die auf einem neueren Knoten beginnt und auf einem früheren endet, schlägt mit „started in another browser“
  fehl, und die Person meldet sich erneut an. Das alte Cookie kann im Release nach diesem entfallen, sobald jeder Knoten dieses
  Release ausführt.

Sitzungen des Legacy-Anbieters, Passwortsitzungen und API-Tokens funktionieren auf jedem Knoten. **Hinweise zum Upgrade:**

* Verankerungen eines entfernten Anbieters blockieren andere Anbieter nicht mehr; solche Konten werden über die E-Mail-Adresse
  erst nach einem per E-Mail gesendeten Code verknüpft, außer Verankerungen früherer Releases, die der Legacy-Anbieter weiterhin
  wie bisher über die E-Mail-Adresse verknüpft (siehe [Wie Konten zugeordnet werden](#how-accounts-are-matched)). Ohne `[smtp]`
  entfernen Sie alte Verankerungen wie dort beschrieben.
* Behalten Sie bei der Listenform einen Legacy-Anbieter (`legacy = true` bei Ihrem früheren Anbieter, sofern er nicht Google
  ist). Der Server protokolliert beim Start eine Warnung, wenn es keinen gibt.
* Eine Anmeldung, eine Bestätigung und eine Verbindung haben jeweils ein eigenes Cookie (`procy_oidc`, `procy_oidc_confirm`,
  `procy_oidc_connect`, über https mit `__Host-`), pro Browser gehalten, sodass ein zweiter Tab den ersten nicht stört.

Zum Zurücksetzen:

1. Stellen Sie auf jedem Knoten die Konfiguration mit einem einzigen Anbieter (oder eine Liste nur mit dem Legacy-Anbieter)
   wieder her und starten Sie die Knoten neu: Die Sitzungen der anderen Anbieter enden bei ihrer nächsten Anfrage.
2. Installieren Sie das frühere Release. Es lehnt jede verbliebene Sitzung eines anderen Anbieters ab (HS384); diese Personen
   melden sich erneut mit dem Legacy-Anbieter oder ihrem Passwort an.
3. Verankerungen, Codes und Verbindungen bleiben für das nächste Upgrade in der Datenbank; das frühere Release ignoriert sie.

## So läuft eine Anmeldung ab {#how-a-sign-in-works}

1. Die Schaltfläche schickt den Browser zu `GET /api/v1/oidc/login?provider=<id>` (ohne `provider`, wie frühere Weboberflächen
   es senden: der erste Anbieter der Liste). Der Server speichert eine offene Anmeldung (Anbieter, zufälliger State, Nonce und
   PKCE-Verifier; 10 Minuten gültig, einmalig verwendbar), bindet sie mit einem Cookie an diesen Browser (über https
   `__Host-procy_oidc`, das kein anderer Host, nicht einmal eine benachbarte Subdomain, setzen oder überdecken kann; eine Anfrage
   mit zwei solchen Cookies wird abgelehnt) und leitet zum Anbieter weiter. Der Browser behält einen solchen Wert für alle seine
   Anmeldungen (eine Bestätigung und eine Verbindung haben ein eigenes Cookie), sodass eine Anmeldung in einem zweiten Tab die
   erste nicht stört.
2. Der Anbieter schickt den Browser zurück zu `GET /api/v1/oidc/callback`. Der Server prüft das Cookie, löst den Code mit dem
   PKCE-Verifier des Anbieters ein, mit dem die Anmeldung begonnen hat (nie mit einem, den die Anfrage nennt), und prüft das
   ID-Token: Signatur, Aussteller (bei Microsoft der Aussteller des eigenen Mandanten des Tokens), Zielgruppe (die Client-ID),
   Ablauf und Nonce. Die E-Mail-Adresse muss wie oben beschrieben bestätigt sein, und `allowed_domains` gilt.
3. Bürgt der Anbieter nicht für die Adresse, sendet der Server einen Code per E-Mail, und die Seite fragt danach (siehe oben).
   Andernfalls, und nach dem richtigen Code, prüft der Server die Anmelderichtlinie, verankert das Konto und leitet zur Seite
   `/auth/oidc` der Oberfläche weiter, mit einem einmaligen Anmeldecode im URL-Fragment (5 Minuten gültig) oder mit einem Fehler.
   Die Seite tauscht den Code unter `POST /api/v1/oidc/token` gegen eine Sitzung. Nur der Browser, der die Anmeldung begonnen
   hat, kann das tun (das Cookie gehört dazu), sodass niemand eine andere Person per Link an seinem eigenen Konto anmelden kann.

**Halten Sie andere Webseiten von diesem Hostnamen fern.** Cookies trennen keine Ports: Eine Seite, die unter dem eigenen
Hostnamen des Servers auf einem anderen Port ausgeliefert wird, etwa die Webseite eines Geräts über einen Tunnel, erhält die
Bindungs-Cookies und kann eigene setzen. Mit einem solchen könnte sie einen Besucher am eigenen Konto des Seiteninhabers anmelden
(Login-CSRF); eine Anmeldung oder Verbindung übernehmen kann sie nicht, denn dafür braucht es auch die Einmalwerte, die nur die
eigenen Seiten des Servers sehen. Geben Sie Tunneln einen anderen Hostnamen (`[server] tunnel_host`).

Fehlgeschlagene Single-Sign-On-Anmeldungen zählen nicht zu den Sperren wegen Passwort-Ratens; nur erfundene Anmeldecodes an
`POST /api/v1/oidc/token` zählen gegen die IP-Adresse. Jede Anmeldung, ob fehlgeschlagen oder erfolgreich, wird ins
Audit-Protokoll geschrieben (Anwendung `auth.oidc`, mit der ID des Anbieters); Fehlschläge, die zu keiner Organisation gehören,
gehen in das Audit-Protokoll der Plattformbetreiber.

## Betreiber verwalten {#managing-operators}

```shell
# einen Plattformbetreiber hinzufügen: kein Passwort; er meldet sich über einen Betreiber-Anbieter als ops@example.com an
rportd org add-admin _system ops@example.com -c /etc/rport/rportd.conf
# einen entfernen (Sitzungen und API-Tokens enden; der letzte bleibt, außer mit --force)
rportd org remove-admin _system ops@example.com -c /etc/rport/rportd.conf
```

Betreiber können auch auf der Seite **Betreiber** der Website Betreiber hinzufügen und entfernen, mit einem Google- wie mit einem
Microsoft-Konto. Wie auch immer es geschieht, die anderen Betreiber (und ein entfernter) erhalten eine E-Mail darüber, die nennt,
wer es getan hat und wie es sich rückgängig machen lässt; eine Änderung über die Befehlszeile wird jedem Betreiber per E-Mail
gemeldet. Auch das Umbenennen des Anmeldenamens eines Betreibers wird per E-Mail gemeldet, an beide Adressen: Die Umbenennung
trennt sein Google- oder Microsoft-Konto, und wer die neue Adresse hat, verknüpft sein Konto bei der ersten Anmeldung. Siehe
[Die Betreiber erfahren von neuen Betreibern](/docs/self-hosting/multi-tenancy/#the-operators-are-told-of-new-operators).

Alles Weitere, was Betreiber tun, steht unter [Organisationen](/docs/self-hosting/multi-tenancy/).
