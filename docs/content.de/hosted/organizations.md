---
title: "Organisationen, Mitglieder und Einladungen"
weight: 20
slug: organizations
source_hash: 0c818200273ff2d80a2348410ed3c6b4db64dbf5cac0cba668235725ffd0ec98
---
{{< toc >}}

Beim gehosteten Procy gehört alles, was Sie verwalten, zu einer Organisation: ihre Geräte, Benutzer, Gruppen, Tunnel,
Zeitpläne, Skripte und ihr Tresor. Diese Seite erklärt Mitglieder, Rollen, Einladungen, wie sich Mitglieder anmelden und ob
die Organisation öffentliche Ports hat. Sie richtet sich an Administratoren von Organisationen auf procy.sh. Ein selbst
gehosteter Server mit [mehreren Mandanten](/docs/self-hosting/multi-tenancy/) funktioniert genauso.

## Organisationen {#organizations}

Eine Organisation hat einen Namen und eine ID. Den Namen wählen Sie bei der Registrierung. Die ID wird daraus erzeugt, zum
Beispiel `acme-k3x9`, und erscheint im Organisationswechsler. Organisationen sind vollständig voneinander getrennt: Ein
Mitglied der einen sieht nichts von einer anderen.

Ein Konto (ein Anmeldename, meist Ihre E-Mail-Adresse) kann mehreren Organisationen angehören. Ist das bei Ihnen so, wählen
Sie die Organisation bei der Anmeldung aus und können mit dem Organisationswechsler oben in der Navigation wechseln.

## Mitglieder und Rollen {#members-and-roles}

Die Mitglieder einer Organisation stehen unter **Einstellungen → Benutzer**. Was jedes Mitglied tun darf, hängt von seinen
**Benutzergruppen** ab:

- **Administratoren** dürfen in der Organisation alles, auf jedem Gerät. Sie verwalten außerdem Mitglieder, Abrechnung,
  Nutzung und die Einstellungen der Organisation.
- Jede andere Gruppe gewährt nur die Berechtigungen, die Sie ihr unter **Einstellungen → Benutzergruppen** geben, und nur auf
  den Geräten, die sie erreichen darf.

Das [Berechtigungsmodell](/docs/hosted/permissions-model/) erklärt, wie Gruppen, Berechtigungen und Gerätezugriff
zusammenspielen. Die Gruppen eines Mitglieds gelten nur für diese Organisation. In einer anderen Organisation kann dasselbe
Konto andere Gruppen haben.

Um die Gruppen eines Mitglieds zu ändern, wählen Sie **Bearbeiten** im Aktionsmenü des Mitglieds. Um jemanden aus der
Organisation zu nehmen, wählen Sie **Aus Organisation entfernen**. Die Person kann sich dann nicht mehr bei ihr anmelden, und
ihre Sitzungen und API-Tokens dort funktionieren nicht mehr. Gehört ihr Konto zu weiteren Organisationen, bleibt es dort Mitglied.

Ein Mitglied, das auch einer anderen Organisation angehört, verwaltet sein Passwort, seine Zwei-Faktor-Einstellungen und seinen
Anmeldenamen selbst. Sie können hier nur seine Gruppen ändern. Die Liste kennzeichnet diese Mitglieder mit **Auch in anderen
Organisationen**.

## Ein Mitglied einladen {#invite-a-member}

1. Öffnen Sie **Einstellungen → Benutzer** und wählen Sie **Mitglied einladen**.
2. Geben Sie unter **E-Mail oder Anmeldename** die E-Mail-Adresse ein, mit der sich die Person anmeldet.
3. Wählen Sie ihre Benutzergruppen.
4. Wählen Sie **Einladen**.

Was dann geschieht, hängt davon ab, ob es für die Adresse bereits ein Procy-Konto gibt:

- **Neue Adresse.** Ein Konto wird angelegt und ist sofort Mitglied. Wenn die Organisation
  [Single Sign-On vorschreibt](#require-single-sign-on), hat das Konto kein Passwort: Die Person meldet sich mit dem Google-
  oder Microsoft-Konto dieser Adresse an. Andernfalls zeigt der Dialog ein Einmalpasswort an. Geben Sie es auf sicherem Weg
  weiter. Es wird nur einmal angezeigt, und die Person muss es bei der ersten Anmeldung ändern. Geht es verloren, entfernen
  Sie das Mitglied und laden Sie es erneut ein.
- **Bestehendes Konto.** Die Person erhält eine Einladung. Sie wird Mitglied, wenn sie sie annimmt. Bis dahin steht die
  Einladung auf der Seite Benutzer unter **Offene Einladungen**, wo Sie sie zurückziehen können.

Procy benachrichtigt die Person per E-Mail, wenn der Anmeldename eine E-Mail-Adresse ist: Ein neues Mitglied erhält eine
E-Mail „You were added to …“, die erklärt, wie es sich anmeldet (nie mit einem Passwort darin), und ein bestehendes Konto
erhält eine E-Mail „Invitation to join …“ mit einem Link zu seiner Seite Einladungen. Der Dialog zeigt an, ob die E-Mail
verschickt wurde; wenn nicht, sagen Sie der Person selbst Bescheid.

### Eine Einladung annehmen {#accept-an-invitation}

Wenn eine andere Organisation Sie einlädt, erscheint in Ihrem Benutzermenü ein Link **Einladungen**. Wählen Sie auf der Seite
Einladungen **Annehmen** oder **Ablehnen**. Wenn Sie annehmen, werden Sie Mitglied mit den Gruppen der Einladung. Ihr
Passwort und Ihre Zwei-Faktor-Einstellungen bleiben unverändert. Anschließend wechseln Sie mit dem Organisationswechsler in die
neue Organisation.

Um eine Einladung anzunehmen, muss die E-Mail-Adresse Ihres Kontos bestätigt sein. Ist sie es nicht, zeigen die Seite
Einladungen und Ihr **Profil**, wie Sie sie bestätigen. Eine Anmeldung mit Google oder Microsoft bestätigt sie ebenfalls.

## Wie sich Mitglieder anmelden {#how-members-sign-in}

Organisationen, die durch eine Registrierung auf procy.sh entstanden sind, schreiben von Anfang an Single Sign-On vor (siehe
[unten](#require-single-sign-on)), daher melden sich ihre Mitglieder immer mit Google oder Microsoft an. In anderen
Organisationen können sich Mitglieder mit einem Passwort, mit Google oder Microsoft oder auf beide Arten anmelden. Ein Google-
oder Microsoft-Konto wird mit einem Anmeldenamen verknüpft, wenn sich jemand zum ersten Mal damit unter der E-Mail-Adresse
dieses Anmeldenamens anmeldet. Die Benutzerliste zeigt, welche Konten verknüpft sind, zum Beispiel **Google verknüpft** oder
**Google und Microsoft verknüpft**.

Ein Anmeldename kann ein Google- und ein Microsoft-Konto haben: Beide sind Wege, sich als derselbe Benutzer anzumelden, und
jedes der beiden funktioniert. Ein Mitglied fügt das jeweils andere unter **Einstellungen → Profil → Anmeldewege** hinzu.
Procy zeigt vor dem Verknüpfen an, welches Konto es zu welchem Anmeldenamen hinzufügen würde, und fragt nach einer
Bestätigung, wenn die Adresse des Kontos nicht der Anmeldename ist. Ein Konto, mit dem sich bereits ein anderer Benutzer
anmeldet, kann nicht hinzugefügt werden.

Jedes Mitglied wählt unter **Einstellungen → Profil → Wie Sie sich anmelden**, wie es sich anmeldet: **Passwort und Single
Sign-On**, **Nur Passwort** oder **Nur Single Sign-On**. „Nur Single Sign-On“ ist verfügbar, sobald ein Google- oder
Microsoft-Konto verknüpft ist. Administratoren können die Anmeldemethode eines Mitglieds auch beim Bearbeiten des Mitglieds
festlegen.

Hat jemand das falsche Konto verknüpft, wählen Sie im Aktionsmenü des Mitglieds **Anmeldewege** und trennen Sie es. Die
nächste Anmeldung mit diesem Anbieter verknüpft wieder ein Konto. Dabei werden auch die
[SSH-Schlüssel](/docs/remote-access/terminal/#who-can-use-a-key) des Mitglieds ohne Passphrase gelöscht, genau wie beim
Zurücksetzen des Passworts.

Procy fragt nach einer Anmeldung mit Google oder Microsoft nicht nach einem eigenen Zwei-Faktor-Code. Diese Anmeldungen schützt
der zweite Faktor des Anbieters: die Bestätigung in zwei Schritten bei Google oder die Multi-Faktor-Authentifizierung bei
Microsoft. Administratoren von Google Workspace und Microsoft 365 können sie für ihre Organisation erzwingen.

### Single Sign-On vorschreiben {#require-single-sign-on}

Administratoren können die Anmeldung mit Google und Microsoft zum einzigen Weg in die Organisation machen. Das ist die
empfohlene Einstellung: Niemand hat ein Passwort, das verloren gehen oder wiederverwendet werden könnte.

1. Öffnen Sie **Einstellungen → Organisation**.
2. Schalten Sie unter **Anmeldung** die Option **Anmeldung mit Google oder Microsoft vorschreiben** ein und bestätigen Sie.

Ab dann gilt:

- Mitglieder melden sich mit dem Google- oder Microsoft-Konto ihrer E-Mail-Adresse an. Passwörter funktionieren in dieser
  Organisation nicht.
- Passwort-Sitzungen enden sofort, und Mitglieder, die nur ein Passwort haben, können sich erst wieder anmelden, wenn sie
  Google oder Microsoft verwenden.
- Neue Mitglieder, die Sie einladen, erhalten kein Passwort.
- [API-Tokens](/docs/api-and-cli/api-authentication/) funktionieren weiterhin.

Die Einstellung gehört zur Organisation. Gehört ein Mitglied auch einer anderen Organisation an, die Passwörter erlaubt, kann
es sein Passwort dort weiterhin verwenden.

## Öffentliche Ports {#public-ports}

Ein [Port-Tunnel](/docs/remote-access/managing-tunnels/) ist ein öffentlicher Port: Jeder im Internet kann versuchen, sich
damit zu verbinden, und nur seine IP-Liste hält ihn fern. Niemand in Ihrer Organisation braucht einen, um `procy` oder die
Website zu nutzen: [`procy forward`](/docs/remote-access/connecting-with-procy/), `procy ssh`, `procy rdp`, das
Browser-Terminal und der Remotedesktop laufen alle über eine Anmeldung. Unter **Einstellungen → Organisation → Öffentliche
Ports** legen Sie fest, ob Ihre Organisation überhaupt öffentliche Ports hat:

| Öffentliche Ports | Bedeutung |
| --- | --- |
| **Aus** | Keine öffentlichen Ports. Benutzer verbinden sich mit procy oder über die Website. |
| **Mit IP-Liste** | Jeder Tunnel braucht eine Adressliste, kein Eintrag breiter als /8 (bei IPv6 /32). |
| **Für alle offen** | Wie bisher: Ein Tunnel darf für jede Adresse offen sein. |

Jedes Mitglied sieht die Einstellung. Nur Administratoren können sie ändern.

**Organisationen, die schon vor dieser Einstellung bestanden, behalten Für alle offen**, bis ein Administrator das ändert.
Neue Organisationen beginnen mit **Aus**: Benutzer verbinden sich über eine Anmeldung. Die Webseite eines Geräts, etwa die
Administrationsseite eines Routers, öffnen Sie mit `procy forward` auf Ihrem Computer, und ein UDP-Port braucht weiterhin einen
öffentlichen Port; dafür schaltet ein Administrator Ports ein. Solange Ports eingeschaltet sind, schlägt die Seite vor, sie
auszuschalten, und weist darauf hin, wenn in den letzten 30 Tagen niemand einen öffentlichen Port geöffnet hat.

Die Einstellung gilt für jeden Weg, auf dem sich ein Port öffnet: das Tunnelformular, die API, `procy tunnel`, gespeicherte
Tunnel, eine geänderte IP-Liste, die Tunnel, die ein Gerät selbst öffnet (seine `remotes`), und die Tunnel, die es beim
erneuten Verbinden zurückerhält. Geprüft wird sie auf dem Server, mit dem das Gerät verbunden ist, unmittelbar bevor sich der
Port öffnet. Ein Gerät verbindet sich immer, unabhängig von der Einstellung: Nur seine abgelehnten Tunnel fallen weg.

Eine IP-Liste lässt nach Adresse zu. Jeder, dessen Verbindung von einer erlaubten Adresse kommt, kommt hinein. Steht die
NAT-Adresse Ihres Büros in einer Liste, gilt das auch für jeden Computer dahinter.

**Bei ausgeschalteten Ports** zeigt die Website anstelle des Tunnelformulars den `procy`-Befehl, der stattdessen funktioniert:
`procy ssh NAME` für ein Terminal auf einem Gerät, das nicht unter Windows läuft, `procy rdp NAME` für einen Remotedesktop und
für jedes Windows-Gerät, und `procy forward NAME PORT` für alles andere. UDP ist ohne öffentlichen Port nicht möglich.

### Öffentliche Ports einschränken {#turning-public-ports-down}

Wenn Sie von Für alle offen auf Mit IP-Liste oder auf Aus wechseln, wird zuerst angezeigt, was sich ändert:

- **offene Tunnel, die geschlossen werden**, mit dem Gerät, dem Port, wer ihn geöffnet hat, und seinen offenen Verbindungen;
- **gespeicherte Tunnel, die nicht starten**;
- **Geräte, deren eigene Tunnel** (`remotes`) sich nicht mehr öffnen;
- **Personen und Skripte, die öffentliche Ports geöffnet haben**, in den letzten 30 Tagen, damit Sie wissen, wem Sie Bescheid
  geben sollten.

Leere Gruppen werden weggelassen. Wenn Sie bestätigen, schließen sich die nicht mehr erlaubten Tunnel sofort, samt ihren
offenen Verbindungen; die [Tunnelaktivität](/docs/remote-access/tunnel-activity/#why-a-connection-ended) zeigt diese als
„Geschlossen: Öffentliche Ports wurden eingeschränkt“. Gespeicherte Tunnel bleiben erhalten und werden als nicht startbar
gekennzeichnet. Hat sich etwas geändert, während die Liste offen war, etwa ein neuer Tunnel, meldet Procy „Seit dem Öffnen
hat sich etwas geändert.“ und zeigt die neue Liste zur Bestätigung. Das Lockern der Einstellung braucht keine Bestätigung und
öffnet von sich aus nichts.

Das Audit-Protokoll enthält jede Änderung: Anwendung `organization.public_ports`, Aktion `update`, mit der Einstellung vorher
und nachher und der Zahl der geschlossenen Tunnel. Jeder geschlossene Tunnel hat einen eigenen Eintrag, `client.tunnel`
`delete`, mit dem Grund `public_ports`.

Auf einem selbst gehosteten Server erlaubt sein Administrator eventuell weniger als Für alle offen; Optionen darüber werden
angezeigt, lassen sich aber nicht auswählen, mit dem Hinweis „Ihr Server erlaubt höchstens …“. Siehe
[öffentliche Ports auf Ihrem eigenen Server](/docs/self-hosting/fine-tuning-the-server/#public-ports).

Über die API liest jedes Mitglied die Einstellung mit `GET /api/v1/organization/public-ports`. Administratoren sehen mit
`GET /api/v1/organization/public-ports/impact?mode=off`, was eine Änderung schließen würde, und ändern sie mit
`PUT /api/v1/organization/public-ports` und `{"mode": "off", "confirm": "<etag>"}`, wobei `etag` aus der Auswirkungsabfrage
stammt. Ohne ihn wird eine Änderung, die etwas schließt, mit `409` und `ERR_CODE_PUBLIC_PORTS_CONFIRM` sowie den Auswirkungen
beantwortet.

## Ein Gerät in eine andere Organisation verschieben {#move-a-device-to-another-organization}

Wenn Sie mehreren Organisationen angehören, können Sie ein Gerät von einer in eine andere verschieben, zum Beispiel von einer
Testorganisation in die Produktion. Sie müssen in beiden **Administrator** sein. Öffnen Sie das Gerät und wählen Sie **In
Organisation verschieben…** oder verwenden Sie die Aktion in der Geräteliste, und wählen Sie dann die Zielorganisation.

Das Gerät funktioniert ohne Änderungen am Gerät selbst weiter: Seine Zugangsdaten ziehen mit um, und es verbindet sich von
selbst neu in die Zielorganisation. Ein verbundenes Gerät verliert kurz seine Verbindung. Es verbindet sich innerhalb von etwa
einer halben Minute neu.

Was mit umzieht:

- das Gerät mit seinem Namen, seinen Tags und den gemeldeten Details
- seine Client-Anmeldung (Client-ID und Passwort)
- seine gespeicherten Tunnel

Was als Verlauf in der alten Organisation bleibt:

- Ergebnisse von Befehlen und Skripten, Zeitpläne und Jobverlauf
- Monitoring-Daten, Tunnelaktivität und Verbindungsverlauf
- die Nutzung bis zum Umzug und das Audit-Protokoll

Die Zugriffsregeln des Geräts (die Benutzergruppen, die es erreichen dürfen) werden gelöscht, weil sie Gruppen der alten
Organisation nennen. Legen Sie sie im Ziel neu fest. Gerätegruppen in der alten Organisation enthalten es nicht mehr.
Seine gespeicherten [Zugangsdaten](/docs/remote-access/terminal/#credentials) und gemerkten SSH-Hostschlüssel werden gelöscht.
Fügen Sie die Zugangsdaten im Ziel erneut hinzu.
Die Audit-Protokolle beider Organisationen halten den Umzug fest. Verschiebt ein Plattformbetreiber das Gerät, nennt der
Eintrag in der Zielorganisation nicht, aus welcher Organisation es kam.

Der Umzug wird abgelehnt, wenn:

- die Zielorganisation gesperrt ist oder ihre Gerätegrenze erreicht hat
- das Ziel bereits ein Gerät mit derselben ID hat
- sich andere Geräte mit denselben Zugangsdaten anmelden. Zugangsdaten ziehen nur mit einem Gerät um; geben Sie dem Gerät
  also zuerst eigene Zugangsdaten.

Plattformbetreiber können ein Gerät mit der Betreiber-API zwischen zwei beliebigen Organisationen verschieben.

Der API-Aufruf ist `POST /api/v1/clients/{client_id}/move` mit `{"organization": "<target id>"}`. Er erfordert eine
Anmeldesitzung: API-Tokens gehören zu einer Organisation und können keine Geräte verschieben.

## Plattformbetreiber {#platform-operators}

Plattformbetreiber betreiben den Dienst: auf procy.sh das Procy-Team, auf einem selbst gehosteten Server dessen Betreiber.
Ohne Mitglied Ihrer Organisation zu sein, sehen sie in ihrer Konsole **nur Metadaten**: ihren Namen, Status, die Anzahl der
Geräte und die Gerätegrenze, die Nutzung, Mitglieder mit ihren Gruppen und Anmeldemethoden, Gerätenamen, Versionen,
Betriebssysteme und den Online-Status, offene Einladungen und im Audit-Protokoll, wer was getan hat, ohne die Inhalte. Auf
diesem Weg sehen sie nie Geräteinhalte, Befehlsausgaben, Dateien, Tresorwerte, Geräteadressen oder Tags. Die einzige
Ausnahme ist der [Procy-Speicher](/docs/remote-access/shared-storage/#security-and-privacy): Seine Dateien liegen in
einem Bucket, den die Betreiber betreiben, und sie können sie lesen. Sie können die
Organisation sperren oder wieder aktivieren, ihre Gerätegrenze festlegen, Single Sign-On vorschreiben, Administratoren
hinzufügen oder entfernen, ein Gerät in eine andere Organisation verschieben und den Export der Organisation herunterladen
(Konfiguration ohne Kontopasswörter oder gespeicherte Zugangsdaten; Skripte und Einstellungen können dennoch Geheimnisse
enthalten, die jemand dort eingetragen hat).

Um Ihnen bei etwas innerhalb der Organisation zu helfen, muss ein Betreiber Mitglied werden, meist als Administrator. Dann
sieht er alles und kann alles tun, was ein Administrator kann, einschließlich Terminal-Aufzeichnungen, wo diese eingeschaltet
sind. **Immer wenn ein Betreiber Zugriff auf die Daten oder Geräte Ihrer Organisation erhält, werden Sie informiert:**

- wenn ein Betreiber beitritt, eine Einladung annimmt (auch eine von Ihnen), weitere Gruppen erhält oder eines Ihrer
  Mitglieder Betreiber wird;
- wenn ein Betreiber jemanden zu Ihrer Organisation hinzufügt, ob Betreiber oder nicht, oder einlädt: bei der Einladung und
  noch einmal bei der Annahme. Nur der erste Administrator einer neuen Organisation wird hinzugefügt, ohne dass jemand
  informiert wird, da es noch niemanden gibt;
- wenn ein Betreiber eines Ihrer Geräte in eine andere Organisation verschiebt, ein Gerät in Ihre Organisation verschiebt
  (die E-Mail nennt das Gerät, nicht seine Herkunft) oder den Export Ihrer Organisation herunterlädt;
- wenn ein Betreiber einen Ihrer Administratoren entfernt oder einem die Gruppe **Administratoren** entzieht, auch auf der
  Website als Mitglied Ihrer Organisation: Dieser Administrator erhält die E-Mail ebenfalls;
- wenn ein Betreiber, der Mitglied ist, auf der Website oder mit den API-Tokens Ihrer Organisation Mitglieder hinzufügt,
  einlädt oder ändert, wie bei den Betreiberwerkzeugen. Über einen Betreiber, der Ihre Organisation verlässt, wird keine
  E-Mail verschickt;
- wenn ein Betreiber, der Mitglied ist, ändert, wie sich eines Ihrer Mitglieder anmeldet: dessen Anmeldenamen umbenennt, ein
  neues Passwort, einen zweiten Faktor oder eine Anmeldemethode festlegt, den zweiten Faktor entfernt, die Anmeldung mit
  Google oder Microsoft trennt, das API-Token eines Dienstkontos erstellt oder widerruft oder seinen SSH-Schlüssel löscht.
  Dieses Mitglied erhält die E-Mail ebenfalls (ein umbenanntes an seine erste und seine neue Adresse); sie nennt, was sich
  geändert hat, aber nie das Passwort, das Token oder den Schlüssel.

**Wenn ein Betreiber Ihre Administratoren verdrängt.** Administratoren, die ein Betreiber in den letzten 30 Tagen entfernt,
herabgestuft oder umbenannt hat (ein umbenannter unter der Adresse, die er zuerst hatte), erhalten diese E-Mails weiterhin,
solange Ihnen kein **unabhängiger Administrator** mehr bleibt: ein aktueller Administrator mit einer E-Mail-Adresse als
Anmeldenamen, der kein Betreiber ist, den kein Betreiber je hinzugefügt oder umbenannt hat und der bereits Administrator war,
als der erste von ihnen verdrängt wurde. Solange Sie einen solchen haben, erhalten die verdrängten Administratoren nur die
E-Mail über ihre eigene Entfernung, Herabstufung oder Umbenennung, nicht aber, was danach folgt; so können Sie einen Betreiber
bitten, einen ehemaligen Mitarbeiter zu entfernen.

Was jemand tut, während er als ein anderes, von einem Betreiber hinzugefügtes Konto angemeldet ist (etwa eines, das der
Betreiber selbst nutzt), gilt nicht als Änderung des Betreibers. Das Hinzufügen dieses Kontos wird per E-Mail gemeldet, und
**Einstellungen → Benutzer** kennzeichnet es mit **Von einem Betreiber hinzugefügt**.

Eine Änderung dessen, was eine Gruppe darf, wird nicht per E-Mail gemeldet, auch nicht, wenn ein Betreiber sie vornimmt; sie
steht im Audit-Protokoll.

Jeder Administrator, den die Organisation vorher hatte, außer der hinzugefügten Person, erhält eine E-Mail (eine für alle
Hinweise zu einer Änderung): wer, wann, mit welchen
Gruppen (oder welches Gerät wohin), den Grund, den der Betreiber angegeben hat, was dies ihm zu sehen erlaubt und wo Sie
Mitglieder überprüfen und entfernen können. Das Audit-Protokoll der Organisation hält es fest (`organization.operator_access`,
oder `client.move` bei einem Umzug), und **Einstellungen → Benutzer** kennzeichnet Mitglieder als **Plattformbetreiber** oder
**Von einem Betreiber hinzugefügt** (mit dem Hinweis, dass Administratoren benachrichtigt wurden, nur wenn tatsächlich eine
Benachrichtigung an jemanden ging).

Das geschieht auch, wenn der Betreiber sofort wieder austritt, und Betreiber können es nicht abschalten. Wenn Sie es nicht
erwartet haben, entfernen Sie ihn mit **Aus Organisation entfernen** und antworten Sie auf die E-Mail. Die E-Mail wird
mindestens einmal verschickt; Sie erhalten sie nicht, wenn der Server keine E-Mails senden kann, wenn die Zustellung endgültig
fehlschlägt oder wenn Ihre Organisation keinen Administrator mit einer E-Mail-Adresse als Anmeldenamen hat. Das
Audit-Protokoll enthält den Eintrag in jedem Fall (ein Umzug in eigenen Einträgen). Während der Dienst aktualisiert wird, gibt
es einige Minuten, in denen über einen Umzug, einen Export oder einen hinzugefügten Administrator möglicherweise nicht
informiert wird; Betreiber werden gebeten, diese Aktionen dann nicht auszuführen. Wie jeder, der die Server und die Datenbank
betreibt, könnten Betreiber dies außerhalb des Produkts umgehen; die E-Mail sagt Ihnen, was über das Produkt geschieht.

## Ihre Organisation exportieren {#export-your-organization}

Unter **Einstellungen → Organisation** erhalten Sie mit **Export herunterladen** die Konfiguration der Organisation als JSON:
Benutzer und ihre Gruppen, Benutzergruppen, Geräte, Gerätegruppen, Geräteprofile, gespeicherte Tunnel, Zeitpläne und die Skriptbibliothek.

Der Export lässt Kontopasswörter und gespeicherte Zugangsdaten weg: Passwörter, Zwei-Faktor-Geheimnisse, API-Tokens,
Gerätezugangsdaten, SSH-Schlüssel und Tresorwerte. Skripte und Einstellungen können dennoch Geheimnisse enthalten, die jemand
dort eingetragen hat. Jeder Export wird im Audit-Protokoll der Plattform festgehalten.

## Ihre Organisation löschen {#delete-your-organization}

Unter **Einstellungen → Organisation** fragt **Diese Organisation löschen** zur Bestätigung nach der ID der Organisation. Dann:

- Die Organisation wird sofort gesperrt. Niemand kann sich anmelden, und ihre Geräte verbinden sich nicht mehr.
- Die Abrechnung endet, und ein bestehendes Abonnement wird gekündigt.
- Jeder Administrator mit einer E-Mail-Adresse erhält einen Link, mit dem er die Löschung innerhalb von 30 Tagen abbrechen kann.
- Nach 30 Tagen wird alles endgültig gelöscht, und der Tresorschlüssel der Organisation wird vernichtet. Die ID wird nie
  wieder vergeben.
- Dateien im [Procy-Speicher](/docs/remote-access/shared-storage/#when-the-organization-is-deleted) werden 30 Tage
  danach gelöscht. Dateien in Ihren eigenen Google Cloud Storage-Buckets werden von Procy nie gelöscht.

Laden Sie vorher einen Export herunter, wenn Sie die Konfiguration behalten möchten. Zum Abbrechen verwenden Sie den Link in der
E-Mail vor dem Löschdatum.
