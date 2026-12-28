---
title: "Organisationen"
weight: 70
slug: multi-tenancy
source_hash: 9fa2627356a39c75def357ac2b9c26cdcd92dbe91041f7eff08c0301ebce8861
---
{{< toc >}}

Bedienen Sie mehrere voneinander getrennte Kunden oder Teams (Organisationen) aus einer einzigen selbst gehosteten
Procy-Installation. Auf [procy.sh](https://procy.sh) gehört jedes Konto bereits zu einer Organisation, und
[Organisationen und Mitglieder](/docs/hosted/organizations/) erklärt, wie Sie Ihre verwalten; diese Seite richtet sich an
alle, die einen solchen Server selbst betreiben.

Es gibt zwei Wege:

* **Organisationen auf Postgres.** Ein Server (oder ein [Cluster](/docs/self-hosting/postgres/#run-several-nodes)) auf
  Postgres bedient viele Organisationen hinter einer URL für die Oberfläche und einer für die Geräte. Plattformbetreiber
  legen Organisationen an und sperren sie; die Administratoren jeder Organisation verwalten ihre eigenen Benutzer und
  Geräte. So läuft procy.sh.
* **Getrennte Instanzen.** Mehrere voneinander isolierte `rportd`-Prozesse auf einem Host, jeder mit eigener
  Konfiguration, eigenem Datenverzeichnis und eigenen Ports. Einfach und auch mit SQLite möglich, aber nichts wird
  geteilt: Jede Instanz hat ihre eigene URL, ihre eigenen Benutzer und ihren eigenen Fingerprint.

## Getrennte Instanzen {#separate-instances}

Speichern Sie diese systemd-Vorlage als `/etc/systemd/system/rportd@.service` (auf das `@` kommt es an):

```text
[Unit]
Description=Procy server instance %i
ConditionFileIsExecutable=/usr/local/bin/rportd

[Service]
ExecStart=/usr/local/bin/rportd -c /etc/rport/instances/rportd.%i.conf
LimitNOFILE=1048576
User=rport
Restart=always
RestartSec=120

[Install]
WantedBy=multi-user.target
```

Legen Sie für jede Instanz eine Konfigurationsdatei in `/etc/rport/instances/` ab, jede mit eigenem `data_dir`, eigener
Logdatei, eigenem Client-Listener und eigenen API-Ports. Eine Instanz starten Sie mit
`systemctl enable --now rportd@<name>`.

## Organisationen auf Postgres {#organizations-on-postgres}

Richten Sie zuerst den [Postgres-Speicher](/docs/self-hosting/postgres/) ein. Mit SQLite gibt es nichts von alledem.

Jede Organisation ist ein Mandant: Ihre Benutzer, Geräte, Jobs, ihr Tresor und ihr Audit-Protokoll werden vom Server und
durch Row-Level Security in Postgres voneinander getrennt gehalten. Die Geräte aller Organisationen verbinden sich mit
demselben Client-Listener. Client-Auth-IDs sind auf dem ganzen Server eindeutig, daher verrät die ID, mit der sich ein
Gerät anmeldet, dem Server seine Organisation; das Anlegen von Zugangsdaten mit einer ID, die eine andere Organisation
bereits verwendet, schlägt fehl (HTTP 409).

### Plattformbetreiber {#platform-operators}

Plattformbetreiber verwalten die Organisationen. Sie sind die Administratoren der reservierten Organisation `_system`,
die `rportd migrate` anlegt. In `_system` sehen sie nur ihr eigenes Konto, die Betreiber, das Audit-Protokoll von
`_system` und die Betreiberkonsole; Geräte oder Daten anderer Organisationen sehen sie nicht, es sei denn, sie treten
einer bei, worüber deren Administratoren informiert werden (siehe
[Betreiber treten einer Organisation bei](#operators-joining-an-organization)). Kein Gerät kann zu `_system` gehören.

Betreiber melden sich ausschließlich per Single Sign-On an, schalten Sie also zuerst die
[Anmeldung mit Google oder Microsoft](/docs/self-hosting/oidc/) ein. Fügen Sie dann den ersten Betreiber über die
E-Mail-Adresse seines Kontos bei einem Anbieter hinzu, der Betreiber zulässt (`operators = true`). Ein Betreiber, der sich
über einen Anbieter mit `operators = false` anmeldet, wird mit `operator_provider` abgewiesen: Setzen Sie bei diesem
Anbieter `operators = true` und starten Sie den Server neu.

```shell
rportd org add-admin _system ops@example.com -c /etc/rport/rportd.conf
```

Mit eingeschaltetem `[oidc]` erhält der Betreiber überhaupt kein Passwort. Er öffnet die Oberfläche, wählt die
Schaltfläche des Anbieters (etwa **Mit Google anmelden** oder **Mit Microsoft anmelden**) und findet dort die
**Betreiberkonsole**: eine Übersicht, die Organisationen mit ihren Mitgliedern, Geräten, ihrer Nutzung und Aktivität,
offene Registrierungen und Einladungen, Löschungen, die Nutzung und Abrechnung der Plattform, die Server eines Clusters
und das Audit-Protokoll der Betreiber.

**Servers** listet die Knoten eines [Clusters](/docs/self-hosting/postgres/#run-several-nodes) auf, die
Geräteverbindungen halten: für jeden Knoten seinen Status aus dem Heartbeat (*live* bis zu einer Minute, *stale* bis zu
einem Tag, danach *gone*, weiterhin unten aufgeführt), Version, Rolle, die verbundenen Geräte und ihre Organisationen,
Verbindungsaufbauten und -abbrüche der letzten 24 Stunden sowie seinen Datenverkehr heute und über den Zeitraum. Die Seite
eines Knotens zeigt zusätzlich ein Tagesdiagramm, die Organisationen auf ihm, seine Geräte und seine letzten Verbindungen.
Der Datenverkehr wird pro Knoten gezählt, wenn die [Nutzungsmessung](/docs/self-hosting/payment-provider/) eingeschaltet
ist, und zwar ab dem Release, das diese Ansicht eingeführt hat; älterer Datenverkehr wird keinem Knoten zugeordnet. Ein
Knoten mit einem älteren Release zeigt keine Version und keine Rolle, bis er aktualisiert wird.

Ausgehender Datenverkehr, hier und unter **Out** in der Übersicht, sind die Tunnel-Bytes zu den Benutzern plus die
API-Bytes, ohne die Bytes, die am Server endeten und als API-Bytes weitergingen (Terminals, Desktops und Laufwerke auf der
Website, `procy connect`): Diese werden nur einmal gezählt. Server bis einschließlich 0.37 messen diesen Teil nicht,
daher zählen Tage vor dem Upgrade und der Datenverkehr von 0.37-Knoten in einem gemischten Cluster ihn weiterhin doppelt;
die bereits angezeigten Werte für diese Tage ändern sich nicht.

**Platform usage** listet die Nutzung jeder Organisation für einen Monat auf: Übertragung, Website- und API-Datenverkehr,
gespeicherte Aufzeichnungen und geschätzte Kosten zu den Sätzen aus `[metering]`, mit Ihren monatlichen Fixkosten
gesondert. Die Seite kann andere Sätze durchrechnen und die Werte als CSV exportieren. Siehe
[Kostenschätzungen für Betreiber](/docs/self-hosting/payment-provider/#cost-estimates-for-operators): Sie sind nur für die
Betreiber bestimmt.

### Organisationen verwalten {#manage-organizations}

Über die CLI (`--dsn` ist der Schema-Eigentümer oder die Anwendungsrolle; Standard ist `[storage] dsn`):

```shell
rportd org add acme "Acme Corp" --device-limit 50 -c /etc/rport/rportd.conf
rportd org add-admin acme alice@example.com -c /etc/rport/rportd.conf
rportd org list -c /etc/rport/rportd.conf                     # --json für JSON
rportd org set-limit acme 100 -c /etc/rport/rportd.conf       # oder "unlimited"
rportd org suspend acme -c /etc/rport/rportd.conf
rportd org activate acme -c /etc/rport/rportd.conf
rportd org remove-admin acme alice@example.com -c /etc/rport/rportd.conf
```

* `add-admin` fügt einen Login der Gruppe Administrators der Organisation hinzu. Ein neuer Login erhält ein erzeugtes
  Passwort, das einmal ausgegeben wird und bei der ersten Anmeldung geändert werden muss, es sei denn, er muss Single
  Sign-On verwenden (Betreiber und Organisationen, die Single Sign-On vorschreiben): Dann erhält er keines. Ein Login, der
  bereits ein Konto hat, wird eingeladen und wird Administrator, sobald er annimmt.
* `add-admin --reason "…"` gibt einen Grund an (eine Zeile, höchstens 500 Zeichen), den die Administratoren der
  Organisation in der E-Mail dazu sehen (siehe [Betreiber treten einer Organisation bei](#operators-joining-an-organization)).
* `remove-admin` entfernt die Mitgliedschaft samt ihren Sitzungen und API-Tokens dort, und auch das Konto, wenn es seine
  letzte Organisation war. Der letzte Administrator bleibt, sofern Sie nicht `--force` angeben. Der entfernte Administrator
  und die verbleibenden erhalten darüber eine E-Mail (siehe
  [Betreiber treten einer Organisation bei](#operators-joining-an-organization)).
* Mit der Organisation `_system` fügen `add-admin` und `remove-admin` Betreiber hinzu und entfernen sie: Jeder Betreiber
  erhält darüber eine E-Mail (siehe
  [Die Betreiber erfahren von neuen Betreibern](#the-operators-are-told-of-new-operators)).
* `suspend` greift bei der nächsten Anfrage: Die Benutzer der Organisation können sich nicht anmelden, ihre Sitzungen und
  API-Tokens funktionieren nicht mehr, und ihre Geräte werden beim Verbinden abgewiesen (bereits verbundene bleiben, bis
  sie sich neu verbinden). `activate` macht das rückgängig.

Dieselben Aktionen gibt es in der Betreiberkonsole und in der Betreiber-API unter `/api/v1/operator` (Tag *Operator* in
der [API-Referenz](/docs/api/)). Nur Betreiber dürfen sie verwenden: Andere Organisationen erhalten 404, andere Benutzer
von `_system` 403. Jede Änderung, ob über die API oder die CLI, wird in das Audit-Protokoll von `_system` geschrieben.

Die Ansichten der Konsole zeigen **nur Metadaten**: Anzahlen, Nutzung, Namen, Geräteversionen und Betriebssysteme sowie
aus dem Audit-Protokoll Anwendungen, Aktionen, Benutzer und Adressen. Niemals Geräteinhalte, Befehlsausgaben, Dateien,
Tresorwerte, Geräteadressen oder Tags und auch keine Anfrage- und Antwortinhalte aus dem Audit-Protokoll.

### Betreiber treten einer Organisation bei {#operators-joining-an-organization}

Ein Betreiber, der mehr als Metadaten sehen muss, macht sich selbst (oder einen anderen Betreiber) zum Mitglied der
Organisation, in der Regel zum Administrator: in der Konsole, mit `POST /api/v1/operator/organizations/{id}/admins` oder
mit `rportd org add-admin`. Ein Betreiber, der sich selbst hinzufügt, tritt sofort bei; jedes andere bestehende Konto
wird eingeladen und tritt bei, sobald es annimmt. Als Administrator sieht er dann alles in der Organisation.

Die Administratoren der Organisation erfahren von jedem Weg, auf dem ein Betreiber Zugriff auf die Daten oder Geräte der
Organisation erhält:

* **Wann:**
  * ein Betreiber tritt bei (sofort oder durch Annahme einer Einladung, auch einer, die ein Administrator der Organisation
    verschickt hat), ein Betreiber, der Mitglied ist, erhält weitere Gruppen, oder ein Mitglied der Organisation wird
    Betreiber (tritt `_system` bei). Jedes Mitglied von `_system` gilt hier als Betreiber;
  * die Betreiber-API oder `rportd org add-admin` fügt **irgendeinen** Login hinzu, ob Betreiber oder nicht (ein neues
    Konto oder ein bestehendes), oder lädt einen ein: wenn die Einladung erstellt wird und noch einmal, wenn sie angenommen
    wird. Das Anlegen einer neuen Organisation und ihres ersten Administrators meldet niemandem etwas (vor ihm gibt es
    niemanden), jede spätere Hinzufügung wird aber den bisherigen Administratoren gemeldet;
  * ein Betreiber verschiebt ein Gerät aus der Organisation
    (`POST /api/v1/operator/organizations/{id}/clients/{client_id}/move`, mit einem optionalen `reason`): Die E-Mail nennt
    das Gerät und die Organisation, in die es kam. Auch diese Organisation erhält eine E-Mail, die das Gerät nennt, nicht
    aber, woher es kam („eine andere Organisation“);
  * ein Betreiber lädt den Export der Organisation herunter (`GET /api/v1/operator/organizations/{id}/export`, mit einem
    optionalen `?reason=`): Die Meldung wird geschrieben, bevor der Export herausgegeben wird, und ohne sie gibt es keinen
    Export (und auch keinen Audit-Eintrag dazu). Kontopasswörter und gespeicherte Zugangsdaten bleiben aus einem Export
    heraus, Skripte und Einstellungen können aber Geheimnisse enthalten, die jemand dort eingetragen hat;
  * `rportd org remove-admin` entfernt ein Mitglied: Das entfernte Mitglied und die verbleibenden Administratoren erhalten
    eine E-Mail (siehe [Von einem Betreiber verdrängte Administratoren](#administrators-an-operator-pushed-out));
  * ein Betreiber, der Mitglied ist, ändert Mitglieder auf der Website oder mit der API der Organisation (eine in sie
    gewechselte Sitzung oder eines ihrer API-Tokens): Hinzufügen, Einladen, Ändern von Gruppen und Entfernen von
    Mitgliedern zählen wie bei der Betreiber-API. Wer **Administrators** entzogen bekommt, erhält zusätzlich eine E-Mail.
    Verlässt ein Betreiber die Organisation, wird das niemandem gemeldet (er gibt den Zugriff auf), und der Betreiber, der
    eine Änderung vornimmt, erhält darüber keine E-Mail. Ein Betreiber, der zugleich gewöhnlicher Administrator seiner
    eigenen Organisation ist, kann all das wie bisher tun: Es wird gemeldet, nicht verweigert. Solange der Server nicht
    prüfen kann, ob der angemeldete Benutzer ein Betreiber ist (die Datenbank antwortet nicht), verweigert er diese
    Mitgliederänderungen (`POST /users`, `PUT` und `DELETE /users/{id}`, `POST /organization/members`, `PUT` und
    `DELETE /user-groups/{name}` sowie die Anmeldeänderungen unten), statt sie ungemeldet vorzunehmen;
  * ein Betreiber, der Mitglied ist, ändert, wie sich ein **anderes** Mitglied anmeldet: benennt seinen Login um
    (`PUT /users/{id}`), setzt ein neues Passwort, einen zweiten Faktor oder das Ziel seiner Codes (`PUT /users/{id}`),
    ändert seine Anmeldemethode, entfernt seinen zweiten Faktor (`DELETE /users/{id}/totp-secret`), hebt die Verknüpfung
    mit seiner Google-, Microsoft- oder sonstigen Anmeldung auf (`DELETE /users/{id}/oidc-identity`), erstellt, verlängert
    oder widerruft das API-Token eines Dienstkontos (`/users/{id}/tokens`) oder löscht seinen SSH-Schlüssel
    (`DELETE /users/{id}/ssh-keys/{key_id}`). Das Mitglied erhält die E-Mail zusammen mit den Administratoren; ein
    umbenanntes Mitglied an der alten und der neuen Adresse. Die E-Mail und der Audit-Eintrag sagen, was sich geändert hat
    (`login`, `password`, `second_factor`, `second_factor_address`, `sign_in_method`, `identity`, `token`, `ssh_key`),
    niemals das Passwort, Token, den Schlüssel oder den Code selbst. Nach mehreren Umbenennungen geht die E-Mail an die
    erste Adresse, nicht an die dazwischen (die könnten dem Betreiber oder einem Fremden mit vertippter Adresse gehören).
    Änderungen am eigenen Konto des Betreibers werden niemandem gemeldet. Ein Passwort als abgelaufen zu markieren und die
    Sitzungen von jemandem zu beenden (`DELETE /users/{id}/sessions`), wird nicht gemeldet: Das verschafft niemandem einen
    Zugang.
* **E-Mail:** an jeden Administrator, den die Organisation vor der Änderung hatte, außer an den Login selbst (bei einer
  Entfernung oder einer Anmeldeänderung: und an das Mitglied), sofern sein Login eine E-Mail-Adresse ist: wer, wann, mit
  welchen Gruppen (oder welches Gerät wohin), wer ihn hinzugefügt hat, der Grund, falls einer angegeben wurde, was er
  damit sehen kann, und Links zur Mitgliederliste und zum Audit-Protokoll. Die Links verwenden `[signup] public_url`,
  sonst `[api] base_url`; ohne beides nennt die E-Mail stattdessen die Seiten. Sie wird über `[smtp]` verschickt und
  erscheint im Benachrichtigungsprotokoll der Organisation. Die Meldungen einer einzigen Änderung (etwa das Löschen einer
  Gruppe mit vielen Mitgliedern) gehen als eine E-Mail an jeden Empfänger, in der alle aufgeführt sind.
* **Audit-Protokoll:** ein Eintrag `organization.operator_access` (`join`, `add`, `invite`, `update`, `operator`,
  `export`, `remove` oder `sign_in`) im eigenen Audit-Protokoll der Organisation, von demjenigen, der die Änderung
  vorgenommen hat (dem Betreiber oder dem Login, der eine Einladung angenommen hat), mit den Gruppen, dem Grund, wer
  eingeladen hat und für wen die E-Mail bestimmt ist. Er wird geschrieben, bevor die E-Mail hinausgeht, und sagt nicht, ob
  sie angekommen ist; das sagt das Benachrichtigungsprotokoll. Eine Verschiebung hat ihre eigenen Einträge
  (`client.move`) in beiden Organisationen.
* **Mitgliederliste:** `GET /api/v1/users` kennzeichnet ein Mitglied, das Betreiber ist, mit `"operator": true` und ein
  Mitglied, das die Betreiber-API hinzugefügt hat, mit `"added_by_operator": true`; die Oberfläche zeigt
  **Plattformbetreiber** bzw. **Von einem Betreiber hinzugefügt**. `"operator_notice": true` besagt, dass eine Meldung
  über das Mitglied an andere Administratoren mit E-Mail-Adresse ging; die Oberfläche sagt nur dann, dass Administratoren
  eine E-Mail erhalten (nicht beim ersten Administrator einer neuen Organisation und nicht bei Mitgliedern aus der Zeit,
  bevor der Server diese Meldungen hatte). Nur die eigenen Mitglieder der Organisation werden gekennzeichnet; eine Liste
  der Betreiber wird nicht angezeigt. Können die Kennzeichnungen nicht gelesen werden, kommt die Liste ohne sie.

Die Meldung schreibt die Datenbank in derselben Transaktion wie die Änderung, daher erzeugt jeder Zugangsweg (API,
Konsole, CLI, Einladungen, Gruppenänderungen, Verschiebungen, Entfernungen) eine (ein Export schreibt sie, bevor er
herausgegeben wird), und ein Betreiber, der wieder austritt, nimmt sie nicht zurück. Ob die Betreiber-API eine Änderung
vorgenommen hat, ergibt sich allein aus ihrer Transaktion, nie daraus, was in einem Login oder einer Einladung steht
(Einladungen aus der Zeit vor dem Upgrade, deren Einladender `operator:…` lautet, zählen als solche der Betreiber-API).
Jeder API-Knoten verschickt fällige Meldungen alle paar Sekunden; eine Meldung, die entsteht, während kein Knoten läuft,
oder die durch einen Neustart verloren geht, wird verschickt, sobald einer läuft.
Die E-Mail geht **mindestens einmal** hinaus: Ein Knoten, der zwischen der Übergabe an `[smtp]` und deren Vermerk stoppt,
kann sie ein weiteres Mal verschicken. Ein Fehler, bei dem der Mailserver sicher abgelehnt hat (keine Verbindung, eine
vorübergehende Ablehnung), wird erneut versucht, bis zu 6 Sendungen über etwa 9 Stunden, verloren gegangene Sendungen
mitgezählt; jeder andere Fehler wird sofort als fehlgeschlagen protokolliert, da ein erneutes Senden sie doppelt zustellen
könnte. Kann der Audit-Protokolleintrag nicht geschrieben oder das Benachrichtigungsprotokoll nicht gelesen werden, zählt
auch das als Versuch, mit einem Fehler im Serverlog, sodass jede Meldung zu einem Ende kommt. Die Änderung wartet nie auf
die E-Mail, und nichts schaltet die E-Mail ab.

Ohne ein nutzbares `[smtp]` erhält niemand eine E-Mail: Der Server protokolliert das beim Start und für jede Meldung, und
die Antwort an den Betreiber sagt es (`access_notice.email` = `no_mail`). Eine Organisation ohne einen weiteren
Administrator mit E-Mail-Login erhält nur den Audit-Protokolleintrag (`no_recipients`). Eigenständige Server haben keine
Betreiber und nichts von alledem.

#### Von einem Betreiber verdrängte Administratoren {#administrators-an-operator-pushed-out}

Ein Betreiber könnte die Administratoren entfernen, herabstufen oder umbenennen, bevor er etwas anderes tut, sodass
niemand davon erfährt, der Einspruch erheben würde. Deshalb erhalten die Administratoren, die ein Betreiber in den letzten
30 Tagen entfernt, denen er **Administrators** entzogen oder die er umbenannt hat (ein umbenannter an der Adresse, die er
vor der ersten Umbenennung hatte; wer herabgestuft und danach umbenannt wurde, zählt ebenfalls), weiterhin die Meldungen
der Organisation, solange kein **unabhängiger Administrator** mehr übrig ist. Ein unabhängiger Administrator ist ein
aktueller Administrator mit E-Mail-Login, der kein Betreiber ist, den nie ein Betreiber hinzugefügt oder umbenannt hat
und der bereits Administrator war, als der erste dieser Administratoren verdrängt wurde.

Solange ein unabhängiger Administrator übrig ist, erfahren die Verdrängten nichts von dem, was danach geschieht: Eine
Organisation kann einen Betreiber bitten, einen ehemaligen Mitarbeiter zu entfernen, der ihre E-Mails nicht weiter
erhalten soll. Die E-Mail über ihre eigene Entfernung, Herabstufung oder Umbenennung geht trotzdem an sie.

Was jemand tut, während er mit einem anderen Konto angemeldet ist, das ein Betreiber hinzugefügt hat (etwa einem
Administratorkonto, das der Betreiber innehat), gilt nicht als Änderung des Betreibers: Nur das eigene Konto des Betreibers
zählt. Das Hinzufügen dieses Kontos wird gemeldet, und die Mitgliederliste kennzeichnet es mit
**Von einem Betreiber hinzugefügt**.

**Während eines Upgrades.** Bis alle Knoten dieses Release ausführen, sollten Betreiber keine Geräte verschieben, keine
Exporte herunterladen und keine Administratoren hinzufügen oder entfernen: Ein Knoten mit einem älteren Release, der eine
solche Anfrage annimmt, schreibt keine Meldung über eine Verschiebung oder einen Export und kennzeichnet die Änderung
nicht als eine der Betreiber-API, daher wird sie nicht gemeldet. Beitritte von Betreibern werden gemeldet, gleich welcher
Knoten sie annimmt (diese Meldungen schreibt die Datenbank).

**Lange aufgehaltene Meldungen.** Knoten mit einem Release ohne diese Funktion verschicken keine Meldungen (die Datenbank
schreibt sie trotzdem). Nach einem Downgrade und erneutem Upgrade oder wenn alle Knoten lange ausgefallen waren, erhalten
Meldungen, die beim ersten Bearbeiten durch einen Knoten älter als 7 Tage sind, zwar jede ihren Audit-Protokolleintrag,
gehen aber als eine Sammel-E-Mail pro Organisation hinaus statt einzeln, an diejenigen, die dann Administrator sind (und
an die Mitglieder, deren Entfernung diese Meldungen melden).

**Was hiervon nicht erfasst wird.** Eine Änderung dessen, was eine bestehende Gruppe darf (`PUT /user-groups/{name}`:
ihre Berechtigungen und Tunnel- oder Befehlseinschränkungen), wird nicht gemeldet, auch dann nicht, wenn ein Betreiber
sie erweitert; sie steht im Audit-Protokoll als `auth.user.group` `update`. Organisationsweite Anmeldeeinstellungen
(`PUT /organization/sign-in`), Gerätezugangsdaten (`/clients-auth`) und zurückgezogene Einladungen werden ebenfalls nicht
gemeldet. Eine Anmeldeänderung, die in mehreren Transaktionen erfolgt (etwa das Entfernen von SSH-Schlüsseln ohne
Passphrase vor dem Aufheben der Verknüpfung mit einer Identität), kann als mehr als eine E-Mail ankommen.

Wer die Server oder die Datenbank betreibt, kann das umgehen: Er kann die Datenbank direkt ändern, `rportd`-Befehle
ausführen, die in sie schreiben (`rportd user`, `rportd tenant`), oder den Code ändern. Die Meldungen sagen einer
Organisation, was über das Produkt geschieht, nicht, was jemand mit diesem Zugriff tut.

### Die Betreiber erfahren von neuen Betreibern {#the-operators-are-told-of-new-operators}

Jeder Plattformbetreiber erhält eine E-Mail, wenn ein Betreiber hinzugefügt, eingeladen, umbenannt oder entfernt wird,
gleich auf welchem Weg: **Add operator** und **Remove operator** in der Konsole, die Betreiber-API
(`POST /api/v1/operator/organizations/_system/admins`,
`DELETE /api/v1/operator/organizations/_system/admins/{username}`), die Benutzer-API innerhalb von `_system`, das
Annehmen einer Einladung und die Befehlszeile (`rportd org add-admin` / `remove-admin _system`,
`rportd user --tenant _system`). Einem Mitglied von `_system` die Gruppe **Administrators** zu geben oder zu entziehen,
zählt ebenfalls: Nur Administratoren von `_system` sind Betreiber. Nichts schaltet das ab.

* **Wer eine E-Mail erhält:** jeder Betreiber außer dem, der die Änderung vorgenommen hat; auch der entfernte Betreiber.
  Eine Änderung über die Befehlszeile geht per E-Mail an jeden Betreiber, da sie niemandem selbst gehört. Der erste
  Betreiber meldet niemandem etwas.
* **Eine Umbenennung** (die Benutzer-API innerhalb von `_system`, `PUT /users/{id}` mit einem neuen `username`) geht per
  E-Mail an die anderen Betreiber und an beide Adressen, die alte und die neue. Das Konto behält unter dem neuen Login
  seine Betreiberrechte, nicht aber seine Verknüpfung mit einem Google- oder Microsoft-Konto: Wer die neue Adresse besitzt,
  verknüpft sein Konto bei der ersten Anmeldung, und das Konto des alten Inhabers kann sich nicht mehr anmelden. Ein
  Passwort des Kontos bleibt bei ihm. Umbenannt und in derselben Anfrage zurückbenannt: Es wird keine E-Mail verschickt.
* **Eine Registrierung, die das Konto eines Betreibers übernimmt.** Ein Konto, dessen Besitz niemand nachgewiesen hat (ein
  Betreiber oder die Befehlszeile hat es angelegt, und sein Inhaber hat sich nie mit Google oder Microsoft angemeldet oder
  die Adresse bestätigt), kann von jedem übernommen werden, der sich mit seiner Adresse registriert. Die Mitgliedschaft
  eines Betreibers wird dann zu einer Einladung, die er annehmen kann, und die Betreiber erhalten eine E-Mail darüber. Das
  Konto des letzten Betreibers wird nie übernommen: Der Registrierung wird mitgeteilt, dass zu der Adresse ein Konto
  besteht.
* **Nicht über einen Import:** `rportd postgres import --tenant _system` wird verweigert; fügen Sie Betreiber mit
  `rportd org add-admin _system` hinzu.
* **Was darin steht:** wen es betrifft, wer es getan hat (der Betreiber oder „die Befehlszeile des Servers“ mit dem
  Systembenutzer, der sie ausgeführt hat), wann, der Grund, falls einer angegeben wurde, was ein Betreiber tun kann (bei
  einer Umbenennung: auch der alte Login) und wie man es rückgängig macht, mit einem Link zur Seite
  **Betreiber**
  (`[signup] public_url`, sonst `[api] base_url`). Eine Einladung wird einmal beim Erstellen und einmal beim Annehmen per
  E-Mail gemeldet; erneutes Senden oder Widerrufen nicht.
* **Audit-Protokoll:** ein Eintrag `organization.operator_access` (`add`, `invite`, `sign_in` bei einer Umbenennung oder
  `remove`) im Audit-Protokoll von `_system`, mit dem Empfänger der E-Mail, zusätzlich zum eigenen Eintrag der
  Betreiber-API.

Es funktioniert wie die Meldungen an die Administratoren einer Organisation: Die Datenbank schreibt die Meldung in der
Transaktion der Änderung, die API-Knoten verschicken sie mindestens einmal über `[smtp]` (sichtbar im
Benachrichtigungsprotokoll von `_system`), und ohne ein nutzbares `[smtp]` erhält niemand eine E-Mail (der Server
protokolliert das, und die Dialoge der Konsole sagen dann nicht, dass Betreiber eine E-Mail erhalten). Server, die den
Betreibern E-Mails schicken, melden die Fähigkeit `operator_change_emails`.

**Während eines Upgrades.** Knoten mit 0.37 neben diesem Release verschicken diese E-Mails nicht; die Knoten dieses
Release tun es, auch für Änderungen, die ein 0.37-Knoten vorgenommen hat. Eine Änderung in der Benutzer-API von `_system`
auf einem 0.37-Knoten sagt nicht, welcher Betreiber sie vorgenommen hat: Die E-Mail sagt das und geht an jeden anderen
Betreiber. Laufen nur 0.37-Knoten, warten die Meldungen (und gehen nach 7 Tagen als eine Sammel-E-Mail hinaus).

### Gerätelimits {#device-limits}

Das Gerätelimit einer Organisation ist die Höchstzahl an Geräten, die sie haben darf (unbegrenzt, wenn nicht gesetzt).
Gezählt werden die Geräte, die verbunden sind oder innerhalb von `keep_disconnected_clients` verbunden waren, über alle
Knoten hinweg. Die Geräteliste zeigt diese und außerdem die Eingangs- und Ausgangsgeräte von Tunneln zwischen Geräten, die
schon länger offline sind; diese werden nicht gezählt. Ein Gerät, das die Organisation bereits hat, verbindet sich immer
wieder; ein neues wird abgewiesen, sobald das Limit erreicht ist. Das Gerät eines Tunnels, das länger als
`keep_disconnected_clients` offline war, zählt bei der erneuten Verbindung als neues: Am Limit wird es abgewiesen, auch
ein Ausgangsgerät in Bereitschaft. Das Gerät
protokolliert `connection refused: the organization's limit of 10 clients is reached` und versucht es nach seinem
`max_retry_interval` erneut, aber nicht früher als nach einer Minute. Mit
[Abrechnungstarifen](/docs/self-hosting/payment-provider/) richtet sich das Limit nach dem Tarif der Organisation.

### Öffentliche Ports {#public-ports}

Die Administratoren jeder Organisation legen fest, ob sie [öffentliche Ports](/docs/hosted/organizations/#public-ports)
hat: Aus, Mit IP-Liste oder Für alle offen. Betreiber sehen die Wahl jeder Organisation in der Konsole, können sie aber
nicht ändern. `[public_ports] max` in `rportd.conf` begrenzt, was Organisationen wählen dürfen, und `new_organizations`
ist das, womit eine von `rportd org add`, der Registrierung oder der Konsole angelegte Organisation startet (`open`, sofern
Sie es nicht ändern). Ein Upgrade ändert nichts: Bereits bestehende Organisationen behalten Für alle offen. Ein gesenktes
`max` schließt beim nächsten Start die Tunnel, die es nicht mehr erlaubt. Siehe
[öffentliche Ports](/docs/self-hosting/fine-tuning-the-server/#public-ports).

### Funktionen, die Betreiber einschalten {#operator-enabled-features}

Manche Funktionen kosten Sie als Betreiber pro Organisation: Sie speichern deren Daten in Ihrem eigenen Bucket. Deshalb
schalten Sie sie für jede Organisation ein, und Organisationen können sie anfragen. Ab Server 0.45.0. Es gibt zwei:

| Funktion | Was sie ist | In der API und bei `procy operator` |
| --- | --- | --- |
| **Procy-Speicher** | [gemeinsamer Speicher](/docs/remote-access/shared-storage/) in Ihrem [Bucket für Procy-Speicher](/docs/self-hosting/fine-tuning-the-server/#procy-storage), mit einer Größenbegrenzung pro Organisation | `procy_storage`, `procy-storage` |
| **Desktop-Aufzeichnungen** | [Aufzeichnungen von Remotedesktops](/docs/remote-access/session-recording/#remote-desktops), aufbewahrt in Ihrem Speicher für Desktop-Aufzeichnungen | `desktop_recordings`, `desktop-recordings` |

Nur ein Server mit Plattformbetreibern (ein Postgres-Server mit Administratoren in `_system`) arbeitet so. Ein
Standalone-Server oder einer ohne Betreiber hat jede Funktion eingeschaltet und bietet nie an, eine anzufragen.
Organisationen, die Remotedesktops aufzeichneten, als der Server auf 0.45 aktualisiert wurde, haben
Desktop-Aufzeichnungen eingeschaltet; die anderen fragen sie an. Terminal-Aufzeichnungen und Funktionen, die Sie nicht
pro Organisation kosten, brauchen keinen Betreiber.

**Eine Funktion ein- oder ausschalten.** Öffnen Sie in der Betreiberkonsole den Tab **Settings** der Organisation:
**Operator-enabled features** hat für jede einen Schalter und für den Procy-Speicher die **Size limit** mit **Save limit**
(leer: `procy_default_limit` des Servers) und die Nutzung dieses Monats. Oder mit
[`procy operator`](/docs/api-and-cli/cli/#procy-operator):

```shell
procy operator org show example-org
procy operator org set example-org procy-storage on --limit 50GB
procy operator org set example-org desktop-recordings off
```

Die Administratoren der Organisation erhalten eine E-Mail, wenn Sie eine Funktion ein- oder ausschalten. Den
**Procy-Speicher** auszuschalten beendet seinen Zugriff sofort, und sein Ordner wird nach 30 Tagen gelöscht. Ihn vorher
wieder einzuschalten behält den Ordner, wenn der gemeinsame Speicher der Organisation noch im Procy-Speicher eingeschaltet
ist; ein Ordner wird nie gelöscht, solange die Organisation ihn verwendet. Eine Änderung nur der Begrenzung wirkt
ebenfalls sofort: Die Organisation gilt als voll oder nicht mehr voll, und ihre Geräte werden benachrichtigt. Eine
Begrenzung ist mindestens 1 Byte; in der API (`limit_bytes`) wird weniger mit 400 `invalid` abgelehnt. Wird eine
Änderung gespeichert, aber ihr Anwenden schlägt fehl (500 `not_applied` in der API), bleibt sie gespeichert, und die
stündlichen Jobs des Procy-Speichers wenden sie an. **Desktop-Aufzeichnungen** auszuschalten beendet nicht die
Aufzeichnung der Desktops, die jetzt aufgezeichnet werden. Die Administratoren der Organisation können diese Aufzeichnung ausschalten,
aber nicht anders ändern.

**Anfragen.** Wo eine Funktion ausgeschaltet ist, sehen die Administratoren der Organisation **Wird von den Betreibern
von Procy eingeschaltet** und **Anfragen**, mit einer optionalen Nachricht. Jede Anfrage wird per E-Mail an die
Betreiber gesendet, auf Englisch, und unter **Feature requests** in der Konsole und von `procy operator requests`
aufgeführt. Eine Organisation hat höchstens eine offene Anfrage pro Funktion und kann sie zurückziehen. Die Funktion
einzuschalten genehmigt sie; **Decline** nimmt eine Antwort, die die Administratoren per E-Mail erhalten:

```shell
procy operator requests
procy operator requests --decline REQUEST-ID --answer "Please use your own bucket for now."
```

Jede Änderung und jede Anfrage steht im Audit-Protokoll der Organisation und in dem der Betreiber
(`organization.feature` und `operator.organization.feature`). Die Nutzung wird weiter pro Funktion gemessen, ob Sie sie
abrechnen oder nicht.

### Mitglieder mehrerer Organisationen {#members-of-several-organizations}

Ein Login (normalerweise eine E-Mail-Adresse) ist ein **Konto** mit einem Passwort, einer Zwei-Faktor-Einstellung und
Single-Sign-On-Verknüpfungen (höchstens eine pro Anbieter) und kann
**Mitglied** mehrerer Organisationen sein, mit eigenen Benutzergruppen in jeder. Die Administratoren einer Organisation
sind die Mitglieder ihrer Gruppe Administrators.

* **Anmelden.** Ein Mitglied mehrerer Organisationen wählt nach dem Passwort (oder Single Sign-On) und vor einem
  2FA-Code eine davon aus. Die Oberfläche zeigt einen Organisationswechsler; ein Wechsel erfordert keine erneute 2FA.
* **Einladen.** Ein Administrator fügt ein Mitglied auf der Seite **Benutzer** hinzu (API:
  `POST /api/v1/organization/members`). Ein neuer Login erhält sofort ein Konto. Ein bestehendes Konto erhält eine
  ausstehende Einladung, die sein Inhaber auf der Seite **Einladungen** annimmt oder ablehnt.
* **Entfernen.** Das Entfernen eines Mitglieds beendet seine Sitzungen und API-Tokens in dieser Organisation; seine
  anderen Mitgliedschaften bleiben bestehen.
* **Eigentum.** Bei einem Mitglied mehrerer Organisationen gehören Passwort, 2FA-Einstellungen und Login-Name seinem
  Inhaber: Ein Administrator kann nur seine Gruppen ändern.
* **API-Tokens** gehören der Organisation, in der sie erstellt wurden. HTTP-Basic-Auth mit einem Passwort funktioniert nur
  für einen Login einer einzigen Organisation.

`GET /api/v1/status` meldet auf Postgres-Servern `capabilities.organizations: true`.

### Sprachen der E-Mails {#languages-of-the-emails}

Die E-Mails an Kunden sind auf Englisch, Deutsch, Französisch, Spanisch, brasilianischem Portugiesisch, Japanisch oder
Italienisch: Registrierung und E-Mail-Bestätigung, Anmeldecodes, Zwei-Faktor-Codes, Einladungen, Zugriffsanfragen,
Abrechnungshinweise, Löschhinweise und die Meldungen darüber, was ein Plattformbetreiber in einer Organisation geändert
hat.

* **Ein Mitglied** erhält sie in der Sprache, die es in seinem Profil gewählt hat (`language` in seinen Einstellungen:
  `de`, `pt-BR`, ...; `auto` oder keine: die der Organisation).
* **Die Sprache der Organisation** gilt für Mitglieder, die keine gewählt haben, und für Adressen, die keinem Mitglied
  gehören, etwa die Rechnungsadresse. Administratoren legen sie fest (API: `GET`/`PUT /api/v1/organization/language`,
  `{"language": "de"}`, `""` für Englisch; protokolliert als `organization.language`). Eine Registrierung in einer anderen
  Sprache macht diese zur Sprache der neuen Organisation. Ohne eine Sprache: Englisch.
* **Eine Registrierung** erfolgt in der Sprache der Registrierungsseite (oder des Browsers), auch über Google oder
  Microsoft.
* E-Mails mit mehreren Empfängern gehen einmal pro Sprache hinaus.

Die E-Mails an Plattformbetreiber, das Audit-Protokoll, die Logs des Servers und API-Fehler bleiben auf Englisch. Ein
Server ohne Postgres hat keine Organisationssprache: Mitglieder, die keine gewählt haben, erhalten Englisch.

## Selbstregistrierung {#self-service-signup}

Mit eingeschaltetem `[signup]` legen Besucher ihre eigene Organisation an und werden deren erster Administrator.
Standardmäßig aus; nur mit Postgres. Das Ausschalten schließt die Registrierung, ohne bestehende Organisationen zu
berühren.

```toml
[signup]
  enabled = true
  public_url = "https://procy.example.com"   # die Weboberfläche, auf die die Links in den E-Mails zeigen
  require_approval = true                    # bestätigte Registrierungen für einen Betreiber zurückhalten
  # notify_email = "support@example.com"     # erhält "New signup waiting", wenn eine Registrierung auf Freigabe wartet
  captcha = "turnstile"                      # oder "hcaptcha", oder "" (keines)
  captcha_secret_file = "/run/secrets/turnstile"
  captcha_site_key = "0x4AAAA..."            # öffentlich, wird an die Oberfläche übergeben
  blocked_domains_file = "/etc/rport/disposable-domains.txt"
  # allowed_domains_file = ""                # nur diese Domains (private Server)
  # check_mx = false                         # Domains ohne Mailserver ablehnen
  max_per_ip_per_day = 3                     # ein negativer Wert schaltet ein Limit ab
  max_per_domain_per_day = 10
  max_per_email_per_day = 3
  # unlimited_domains = [...]               # kein Limit pro Domain (Standard: große öffentliche E-Mail-Anbieter)
  # token_ttl = "24h"                        # wie lange ein Bestätigungslink gültig ist
  # deletion_hold = "720h"                   # wie lange eine gelöschte Organisation gesperrt aufbewahrt wird
  # mail = "smtp"                            # "log": E-Mails und Links nur protokollieren (Entwicklung)
  # email_notice = "Preview: features and plans may change."  # wird jeder Registrierungs-E-Mail hinzugefügt
```

Die E-Mails gehen über [`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp).

So funktioniert eine Registrierung:

1. Der Besucher gibt eine E-Mail-Adresse und einen Organisationsnamen ein. Das Captcha, die Domainlisten und die
   Tageslimits (in der Datenbank gezählt, sodass sie über alle Knoten hinweg gelten) werden geprüft, dann wird ein
   Einmal-Link per E-Mail verschickt. Die Antwort ist unabhängig von der Adresse dieselbe, sodass das Formular nicht
   verrät, wer ein Konto hat. Ein Link, den der Mailserver vorerst nicht angenommen hat, zählt nicht für das Limit pro
   E-Mail-Adresse, sondern nur für die Limits pro IP-Adresse und Domain.
2. Der Besucher öffnet den Link und wählt ein Passwort. Die Organisation wird mit einer ID angelegt, die aus ihrem Namen
   und einem zufälligen Suffix gebildet wird (`acme-corp-x7k2m9`), und der Besucher wird ihr Administrator. Ist die
   [Abrechnung](/docs/self-hosting/payment-provider/) eingeschaltet, startet sie mit der Testphase aus der Tarifdatei
   oder dem kostenlosen Tarif.
3. Mit `require_approval` wartet die Registrierung stattdessen in der Warteschlange **Signups** der Betreiber. Die
   Warteschlange zeigt, wie die E-Mail-Adresse nachgewiesen wurde, ob ihre Domain einen Mailserver hat, ob es sich um
   einen kostenlosen E-Mail-Anbieter handelt, sowie frühere Registrierungen oder Ablehnungen derselben E-Mail-Adresse oder
   Domain. Eine Freigabe verschickt eine E-Mail „Sie sind dabei“; eine Ablehnung verschickt den Grund des Betreibers,
   falls angegeben.

Mit eingeschaltetem [`[oidc]`](/docs/self-hosting/oidc/) bietet die Registrierungsseite außerdem eine Schaltfläche pro
Anbieter, etwa **Weiter mit Google** und **Weiter mit Microsoft**: Die E-Mail-Adresse, für die der Anbieter bürgt, ersetzt
den per E-Mail verschickten Link (bei Google nur Gmail- und Google-Workspace-Adressen; bei Microsoft eine Domain, die der
Mandant verifiziert hat), und das Konto meldet sich per Single Sign-On an und hat kein Passwort. Die
Registrierungswarteschlange zeigt, welcher Anbieter die E-Mail-Adresse nachgewiesen hat.

Jeder Schritt wird in das Audit-Protokoll von `_system` geschrieben. Registrierungen verfallen nach `token_ttl`;
bestätigte, die auf Freigabe warten, nach 30 Tagen.

**E-Mail-Bestätigung.** Die Registrierung bestätigt die E-Mail-Adresse des Kontos. Konten, die ein Administrator durch
Einladen eines neuen Logins anlegt, beginnen unbestätigt, und Mitglieder bestätigen ihre Adresse in ihrem Profil.
Solange `[signup]` eingeschaltet ist, kann ein unbestätigtes Konto nicht in weitere Organisationen eingeladen werden und
keine Einladungen annehmen, und eine Registrierung mit seiner Adresse übernimmt es: Wer das Postfach nachweist, hat den
stärkeren Anspruch auf einen E-Mail-Login.

### Austreten {#leaving}

Die Administratoren einer Organisation können auf der Seite **Organisation** oder über die API:

* die Konfiguration als JSON **exportieren** (`GET /api/v1/organization/export`): Benutzer und Gruppen, Clients und
  Client-Gruppen, Geräteprofile, gespeicherte Tunnel, Zeitpläne und Bibliothekseinträge. Keine Passwörter, TOTP-Geheimnisse, API-Tokens,
  Client-Zugangsdaten, für Geräte gespeicherte Anmeldungen oder Tresorwerte.
* die Organisation **löschen** (`POST /api/v1/organization/deletion`). Sie wird sofort gesperrt, ihre Administratoren
  erhalten eine E-Mail mit einem Link zum Abbrechen, und nach `deletion_hold` wird sie mit allen ihren Daten gelöscht;
  ihr Tresorschlüssel wird vernichtet, und ihre ID wird nie wieder vergeben. Ein Betreiber, der die Organisation während
  der Haltefrist wieder aktiviert, bricht die Löschung ab. Betreiber können Löschungen in der Konsole starten, abbrechen
  oder beschleunigen.
