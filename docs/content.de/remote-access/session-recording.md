---
title: "Sitzungsaufzeichnung: Terminals und Remotedesktops aufzeichnen"
weight: 7
slug: session-recording
source_hash: 0324b151d3d0a12799e6aecde7b8ff4dd20d3be88b44da4dc77071c90bfeef4f
---
{{< toc >}}

Eine Organisation kann die [Terminals im Browser](/docs/remote-access/terminal/) und die [Remotedesktops im
Browser](/docs/remote-access/remote-desktop/), die ihre Mitarbeitenden öffnen, aufzeichnen und später wiedergeben: was
auf dem Bildschirm angezeigt wurde, in der Geschwindigkeit, in der es angezeigt wurde. Beides ist ausgeschaltet, bis ein
Administrator es einschaltet, und jedes hat seine eigene Einstellung. Das gilt für gehostetes Procy und für selbst
gehostete Server. Remotedesktops werden ab Server 0.38.0 (noch nicht veröffentlicht) aufgezeichnet; siehe
[Remotedesktops](#remote-desktops) unten.

Eine Aufzeichnung zeigt den Bildschirm, nicht die Befehle. Sie belegt, was ein Terminal oder Desktop angezeigt hat,
nicht alles, was auf einem Gerät getan wurde.

## Was aufgezeichnet wird und was nicht {#what-is-recorded-and-what-is-not}

| Sitzung | Aufgezeichnet |
| --- | --- |
| Terminal im Browser | Ja, wenn die Organisation die Aufzeichnung einschaltet |
| Terminal im Browser mit einer Genehmigung für ein [aufgezeichnetes Terminal](/docs/remote-access/access-requests/#recorded-terminal-only) | Immer, auch wenn die Aufzeichnung auf **Aus** steht: keine Aufzeichnung, keine Sitzung |
| Befehle und Skripte, die auf Geräten ausgeführt werden, die Bibliothek, Zeitpläne | Nein |
| Der Dateibereich des Terminals (Uploads, Downloads) | Nein: Das Audit-Protokoll führt jede Datei auf |
| [Laufwerke](/docs/remote-access/drives/) | Nein |
| [Remotedesktop im Browser](/docs/remote-access/remote-desktop/) (RDP) | Bilder des Bildschirms, wenn die Organisation die Desktop-Aufzeichnung einschaltet. Nie Tasten, Zwischenablage, Ton oder Dateien |
| Remotedesktop im Browser mit einer Genehmigung für einen [aufgezeichneten Remotedesktop](/docs/remote-access/access-requests/#recorded-remote-desktop-only) | Immer, auch wenn die Desktop-Aufzeichnung auf **Aus** steht: keine Aufzeichnung, keine Sitzung |
| VNC, der [RDP-Proxy](/docs/remote-access/rdp-proxy/), ein RDP-Programm über einen Tunnel | Nein |
| [`procy connect`](/docs/remote-access/connecting-with-procy/), `procy rdp`, `procy ssh`, `ssh` über einen Tunnel | Nein, und das ist auch nicht möglich |
| [Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/) | Nein, und das ist auch nicht möglich |
| Das Skript, das Ihren SSH-Schlüssel zu einem Gerät hinzufügt | Nein |

Das gilt auch, wenn die Aufzeichnung auf **Erforderlich** steht: „Erforderlich“ gilt nur für Terminals im Browser und,
bei Desktops, nur für Remotedesktops im Browser. Die anderen oben genannten Zugänge bleiben für alle offen, die die
Berechtigung dafür haben; die Aufzeichnung schließt sie nicht.

Der Procy-Server führt die SSH-Verbindung eines Terminals im Browser, sieht also, was das Terminal anzeigt, und zeichnet
es dort auf. Die Person im Terminal kann die Aufzeichnung nicht abschalten.

Verbindungen über `procy connect`, `ssh` und Tunnel sind Ende-zu-Ende-verschlüsselt: Procy-Server leiten diesen
Datenverkehr verschlüsselt weiter und sehen seinen Inhalt nicht, daher können sie ihn nicht aufzeichnen.

**Aufgezeichnet wird der Bildschirm: Ausgabe und Terminalgrößen.** Tastenanschläge werden nicht als solche
aufgezeichnet, aber alles, was auf dem Bildschirm erscheint, auch das, was Sie tippen, wenn die Shell es wiedergibt. Ein
Passwort, das an einer Eingabeaufforderung ohne Wiedergabe getippt wird, steht nicht auf dem Bildschirm und wird daher
nicht aufgezeichnet. Umgekehrt kann eine Person Dinge vom Bildschirm fernhalten: die Wiedergabe ausschalten, Ausgaben
umleiten oder Befehle ausführen, deren Ausgabe sie verbirgt. Eine Aufzeichnung enthält also alles, was angezeigt wurde,
auch Geheimnisse: Behandeln Sie Aufzeichnungen als sensibel. Und sie beweist nicht, dass nichts anderes getan wurde.

## Einschalten {#turning-it-on}

**Einstellungen → Organisation → Aufzeichnungen** (Administratoren), für Terminals:

* **Aus**: Nichts wird aufgezeichnet. Der Standard.
* **Aufzeichnen, wenn möglich**: Terminals werden aufgezeichnet. Kann eine Aufzeichnung nicht starten oder schlägt sie
  fehl, läuft die Sitzung ohne Aufzeichnung weiter, und die Person wird darüber informiert.
* **Erforderlich**: keine Aufzeichnung, keine Sitzung. Ein Terminal, das nicht aufgezeichnet werden kann, startet nicht,
  und eines, dessen Aufzeichnung fehlschlägt oder ihre Größengrenze erreicht, endet mit „Die Sitzung wurde beendet, weil
  sie nicht aufgezeichnet werden konnte“.
* **Aufzeichnungen aufbewahren**: vom Minimum des Servers (1 Tag, sofern der Server keines festlegt) bis zu seinem
  Maximum (Standard 90 Tage). Aufzeichnungen werden so lange nach ihrem Ende gelöscht.

Das Ausschalten der Aufzeichnung oder das Verkürzen der Aufbewahrungsdauer erfordert eine Bestätigung und wird als
solches im Audit-Protokoll festgehalten. Eine verkürzte Aufbewahrung löscht 7 Tage lang nichts: Bis dahin werden
Aufzeichnungen so lange aufbewahrt wie zuvor, sodass ein Versehen oder eine Änderung, die eine Aufzeichnung beseitigen
soll, bemerkt und rückgängig gemacht werden kann.

Personen sehen es vor und während einer Sitzung: Das Terminal meldet beim Verbinden „Diese Sitzung wird aufgezeichnet“,
und seine Leiste zeigt **Aufgezeichnet**, solange die Aufzeichnung läuft. Auf einem Server, der nicht aufzeichnet oder
gerade nicht aufzeichnen kann, meldet das Terminal nicht, dass es aufgezeichnet wird.

Jede Änderung der Einstellung steht im Audit-Protokoll, ebenso ein Modus, den der Server aus seiner Kopie
wiederherstellt (siehe unten), durch `_system`, sofern das Audit-Protokoll des Servers eingeschaltet ist (auf einem
selbst gehosteten Server `enable_audit_log` in `[api]`).

Wechselt eine Organisation auf **Erforderlich**, bleiben bereits offene Terminals unaufgezeichnet. Die Einstellungen
zeigen, wie viele offen sind, und ein Administrator kann sie beenden. In einem Cluster umfasst die Zahl den Knoten, der
antwortet; das Beenden beendet sie auf jedem Knoten innerhalb von etwa 10 Sekunden, oder innerhalb einer Minute, wenn
die Aufzeichnung gerade erst erforderlich gemacht wurde.

## Remotedesktops {#remote-desktops}

Der Procy-Server führt die Verbindung eines Remotedesktops im Browser (über guacd), sieht also die Bilder, die der
Desktop an den Browser sendet, und zeichnet sie dort auf. Er verfolgt das Zeichnen auf einem eigenen Bildschirm und hält
ein Bild dessen fest, was sich geändert hat, standardmäßig höchstens einmal pro Sekunde.

* **Aus**: der Standard. **Aufzeichnen, wenn möglich** und **Erforderlich** funktionieren wie bei Terminals, mit einer
  eigenen Einstellung: Desktops können erforderlich sein, während Terminals ausgeschaltet sind, oder umgekehrt.
  Aufzeichnungen beider werden gleich lange aufbewahrt.
* Die Person wird informiert, bevor irgendetwas vom Desktop angezeigt wird („Dieser Remotedesktop wird aufgezeichnet.“),
  und die Leiste des Desktops zeigt **Aufgezeichnet**, solange die Aufzeichnung läuft.
* **Erforderlich**: Ein Desktop, der nicht aufgezeichnet werden kann, öffnet sich nicht. Einer, dessen Aufzeichnung
  fehlschlägt oder ihre Größengrenze erreicht, endet sofort, und nichts weiter davon wird angezeigt. Was er unmittelbar
  davor angezeigt hat und noch nicht gespeichert war, kann fehlen: meist einige Sekunden, und mehr als eine halbe
  Minute, wenn der Speicher langsam ist.
* **Wenn die Aufzeichnung mit dem Desktop nicht Schritt halten kann** (der Speicher ist langsam, oder der Desktop
  zeichnet mehr, als der Server verfolgen kann): Ein Desktop, der aufgezeichnet werden muss, wird auf das verlangsamt,
  was die Aufzeichnung verfolgen kann, und endet wie oben nur, wenn die Aufzeichnung 5 Sekunden lang nicht vorankommt.
  Ein anderer wartet nie: Seine Aufzeichnung endet, die Person wird informiert, dass der Rest nicht aufgezeichnet wird,
  und die Aufzeichnung wird als **Fehlgeschlagen** mit dem Endgrund `recording_behind` aufbewahrt. Ein Speicher, der
  einen Teil nicht innerhalb von 30 Sekunden annimmt, beendet die Aufzeichnung auf dieselbe Weise. Beides steht im
  Audit-Protokoll (ein Eintrag `failed` der Aufzeichnung).
* **Arbeitsspeicher:** Ein Server zeichnet nur so viele Desktops gleichzeitig auf, wie `desktop_memory_mb` zulässt
  (siehe unten). Ein Desktop, der nicht hineinpasst, wird nicht aufgezeichnet oder öffnet sich nicht, wenn er
  aufgezeichnet werden muss; die Person wird gebeten, es später erneut zu versuchen.
* Ein Desktop, dessen Verbindung abbricht und zurückkommt, auch in einem anderen Tab, läuft in derselben Aufzeichnung weiter.
* Wechselt eine Organisation bei Desktops auf **Erforderlich**, bleiben bereits offene Desktops unaufgezeichnet. Die
  Einstellungen listen sie zusammen mit den Terminals auf, und **Beenden** beendet beide auf jedem Knoten, wie bei
  Terminals.

**Was aufgezeichnet wird:** Bilder des Bildschirms und die Position des Zeigers. **Was nicht:** getippte Tasten, die
Zwischenablage (in beide Richtungen), Ton, Dateien und Laufwerke, Drucken. Was getippt wurde, ist nur zu sehen, wenn der
Desktop es anzeigt, wie bei einem Terminal.

**Was fehlen kann:** Etwas, das kürzer als eine Sekunde angezeigt wird (oder kürzer als die Zeit zwischen zwei Bildern),
ist möglicherweise nicht in der Aufzeichnung. Bilder werden in Teilen gespeichert, alle 10 Sekunden. Ein Server, der
stoppt, ohne eine Aufzeichnung abzuschließen, etwa bei einem Absturz, verliert, was er noch nicht gespeichert hatte: bei
einem Speicher, der sofort antwortet, höchstens die letzten 10 Sekunden und was gerade noch gezeichnet wurde: höchstens
8 Sekunden, und bei einem Desktop, der aufgezeichnet werden muss und stattdessen verlangsamt wird, etwa das, was der
Server in anderthalb Sekunden zeichnet (unter hoher Last wurden rund 2 Sekunden gemessen). Bei einem langsamen Speicher
warten Teile auf den vorherigen, und bis zu etwa anderthalb Minuten können verloren gehen.

Das Einschalten der Desktop-Aufzeichnung erfordert einen Server, der Desktops aufzeichnen kann: Remotedesktops
eingeschaltet, Aufzeichnung nicht deaktiviert, ein [Speicher für
Desktop-Aufzeichnungen](#where-desktop-recordings-are-kept), der seine Prüfung bestanden hat, und in einem Cluster jeder
Knoten auf 0.38 oder neuer mit diesem gemeinsamen Speicher. Bis dahin sagt die Einstellung, warum sie nicht
eingeschaltet werden kann. Eine Änderung steht im Audit-Protokoll, wie die Einstellung für Terminals.

**Wird von den Betreibern von Procy eingeschaltet.** Desktop-Aufzeichnungen werden im Speicher der Betreiber
aufbewahrt. Deshalb schalten die Betreiber sie auf procy.sh und auf anderen Servern mit
[Plattformbetreibern](/docs/self-hosting/multi-tenancy/#operator-enabled-features) für jede Organisation ein. Bis dahin
bleibt die Einstellung der Desktops auf **Aus** und zeigt **Wird von den Betreibern von Procy eingeschaltet** mit
**Anfragen**: Ein Administrator sendet eine Anfrage, mit einer optionalen Nachricht, und die Administratoren erhalten
die Antwort der Betreiber per E-Mail. Organisationen, die schon Desktops aufgezeichnet haben, bevor dies kam
(Server 0.45.0), behalten sie eingeschaltet. Terminal-Aufzeichnungen brauchen die Betreiber nicht. Schalten die
Betreiber Desktop-Aufzeichnungen aus, bleiben Desktops, die jetzt aufgezeichnet werden, aufgezeichnet, aber ihre
Aufzeichnung kann nur noch ausgeschaltet werden, und aufgezeichnete Desktops können nicht für neue
[Genehmigungen](/docs/remote-access/access-requests/) gewählt werden. Ein Standalone-Server oder einer ohne Betreiber
hat sie für jede Organisation eingeschaltet.

## Wiedergeben {#replaying}

**Audit → Aufzeichnungen** im Menü listet sie auf, die neuesten zuerst, mit dem Gerät, wer es verwendet hat und mit welchem
Konto, wann, wie lange und wie groß. Öffnen Sie eine, um sie wiederzugeben: abspielen, pausieren, 1× bis 8×, lange
Pausen überspringen und zu jeder Stelle springen. Die Wiedergabe eines Desktops beginnt mit dem ganzen Bild vor der
Stelle, zu der Sie springen.

* **Wer wiedergeben darf:** Administratoren alle Aufzeichnungen. Mitglieder einer Gruppe mit der Berechtigung
  `recordings` die Aufzeichnungen der Geräte, auf die sie derzeit Zugriff haben; Aufzeichnungen gelöschter Geräte nur
  Administratoren. Sie ist von allen anderen Berechtigungen getrennt: Wer Terminals öffnen kann, darf sie deshalb noch
  nicht ansehen.
* **Aufzeichnungen einer Genehmigung:** Ein Terminal oder Desktop, der mit einer Genehmigung für ein aufgezeichnetes
  Terminal bzw. einen aufgezeichneten Desktop geöffnet wurde, behält die ID der Genehmigung. Die Seite der Anfrage
  verlinkt auf ihre Aufzeichnungen, für diejenigen, die sie wiedergeben dürfen (die anfragende Person nur mit der
  Berechtigung `recordings`).
* **Wer löschen darf:** Administratoren. Eine Aufzeichnung, die noch läuft, kann nicht gelöscht werden. Die Dateien
  einer Desktop-Aufzeichnung werden zuerst gelöscht, dann ihre Zeile; antwortet der Speicher nicht, verschwindet sie
  sofort aus der Liste, und ihre Dateien werden später gelöscht.
* **Audit-Protokoll:** jede Wiedergabe vom Anfang, und für andere Abschnitte ein Eintrag pro Person und Aufzeichnung
  innerhalb von 30 Minuten, jede Löschung, die Löschungen durch die Aufbewahrungsfrist, der Beginn jeder Aufzeichnung
  und eine Desktop-Aufzeichnung, die vor dem Ende ihrer Sitzung fehlgeschlagen ist. Diese werden nur geschrieben,
  solange das Audit-Protokoll des Servers eingeschaltet ist; prüfen Sie auf einem selbst gehosteten Server
  `enable_audit_log` in `[api]`, bevor Sie sich darauf verlassen.
* **API-Tokens:** Ein Token handelt als sein Benutzer, mit dessen aktuellen Berechtigungen und Geräten. Ein
  schreibgeschütztes Token kann wiedergeben; zum Löschen ist ein Token mit Lesen und Schreiben nötig.

### Siegel {#seal}

Wenn eine Aufzeichnung endet, versiegelt der Server sie: wer, welches Gerät und Konto, wann, wie sie endete, wie viele
Chunks und Bytes, und ein über ihre Chunks verketteter Hash, verschlüsselt mit dem eigenen Schlüssel der Aufzeichnung.
Die Wiedergabe zeigt **Versiegelt**, wenn die Aufzeichnung noch mit ihrem Siegel übereinstimmt, und **Unvollständig oder
geändert**, wenn nicht, zum Beispiel wenn eine Zeile oder ein Chunk in der Datenbank geändert oder entfernt wurde. Eine
Aufzeichnung, deren Server vor ihrem Ende gestoppt wurde, hat kein Siegel und zeigt **Nicht versiegelt**. Ebenso eine,
deren Siegel in der Datenbank entfernt wurde: Eine Sitzung, die normal endete, mit einer Aufzeichnung, die nicht
versiegelt ist, verdient einen genaueren Blick.

Das Siegel einer Desktop-Aufzeichnung umfasst ihre Liste der Teile, mit dem Authentifizierungs-Tag jedes Teils. Bei der
Wiedergabe wird jeder Teil aus dem Speicher gelesen, gegen sein Tag geprüft und mit dem Schlüssel der Aufzeichnung
geöffnet; ein Teil, der fehlt, geändert, abgeschnitten oder aus einer anderen Aufzeichnung oder Organisation genommen
wurde, wird nicht angezeigt, und die Wiedergabe nennt ihn, zusammen mit dem, was bis zum nächsten ganzen Bild folgt.

Das Siegel zeigt Änderungen, die über die Datenbank vorgenommen wurden. Es hält niemanden auf, der den Server
kontrolliert: Mit dem Vault-Schlüssel kann er eine Aufzeichnung ändern und neu versiegeln. Kopieren Sie Aufzeichnungen,
die als Beweismittel Bestand haben müssen, auf einen Speicher, den die Administratoren des Servers nicht ändern können.

### Wer Aufzeichnungen bei gehostetem Procy lesen kann {#who-can-read-recordings-on-hosted-procy}

Die Administratoren der Organisation und ihre Mitglieder mit der Berechtigung `recordings`, wie oben beschrieben. Die
Betreiber von Procy haben in ihren Werkzeugen keine Möglichkeit, die Aufzeichnungen einer Organisation aufzulisten oder
wiederzugeben. Ein Betreiber kann sich selbst zum Administrator einer Organisation machen: Das zeigt sich in den
Mitgliedern und im Audit-Protokoll der Organisation, und jede Wiedergabe steht wie bei allen anderen im Audit-Protokoll.
Wo Vault-Schlüssel aus einem Schlüsselverwaltungsdienst stammen, wie in einem so eingerichteten Cluster, gibt die
Datenbank allein oder eine Kopie davon keine Aufzeichnungen preis.

Die Wiedergabe behandelt die Aufzeichnung als nicht vertrauenswürdig: Links darin werden nicht geöffnet, sie kann nicht
in Ihre Zwischenablage schreiben oder den Titel des Fensters ändern, und nichts, was Sie tippen, geht irgendwohin.

## Zustände {#states}

| Zustand | Bedeutung |
| --- | --- |
| Läuft | Die Sitzung läuft. |
| Vollständig | Bis zum Ende aufgezeichnet. |
| Gekürzt | Sie hat ihre Größengrenze erreicht; der Rest fehlt. |
| Fehlgeschlagen | Sie konnte nicht gespeichert werden; der Rest fehlt. |
| Unterbrochen | Ihr Server wurde gestoppt, ohne sie abzuschließen, zum Beispiel durch einen Absturz. Höchstens die letzten 5 Sekunden fehlen (10 bei einem Desktop). |

Ein Server, der normal gestoppt oder aktualisiert wird, schließt zuerst seine Aufzeichnungen ab. Offene Terminals enden dann, wie immer.

## Speicherung, Grenzen und Löschung {#storage-limits-and-deletion}

Aufzeichnungen werden in der eigenen Datenbank des Servers gespeichert: `recordings.db` im Datenverzeichnis eines
eigenständigen Servers, die Postgres-Datenbank eines Clusters. Jeder Knoten eines Clusters kann jede Aufzeichnung
wiedergeben. Die Ausgabe wird komprimiert und in Chunks von bis zu 64 KiB gespeichert, mindestens alle 5 Sekunden; ein
Chunk enthält höchstens 4 MiB Ausgabe, sodass sehr gut komprimierbare Ausgabe wenige Chunks ergibt. Terminalausgabe
lässt sich gut komprimieren: Eine Stunde typischer Arbeit belegt 50 bis 500 KB, die Ausgabe eines 100-MB-Protokolls etwa
15 MB; 64 MB `yes` ergeben 17 Chunks und etwa 350 KB.

* **Pro Sitzung:** standardmäßig 50 MB gespeichert und 1 GB Ausgabe vor der Komprimierung. Wird einer der Werte
  überschritten, wird die Aufzeichnung gekürzt: Bei **Erforderlich** endet die Sitzung.
* **Pro Organisation:** standardmäßig 1 GB gespeichert. Jeder Chunk zählt ein halbes Kilobyte mehr, als er speichert,
  für die Kosten einer Zeile. Ist das Kontingent voll, können erforderliche Sitzungen nicht starten und andere werden
  nicht aufgezeichnet, bis Aufzeichnungen gelöscht oder die Aufbewahrungsdauer verkürzt wird.

Auf procy.sh liegen die Grenzen bei 25 MB pro Sitzung und 250 MB pro Organisation.

Desktop-Aufzeichnungen zählen getrennt von Terminals, mit eigenen Grenzen: standardmäßig 1 GB pro Sitzung und 10 GB pro
Organisation. Jeder Teil zählt 256 Byte mehr, als er speichert. Jenseits der Hälfte ihrer Grenze nimmt eine
Desktop-Aufzeichnung höchstens alle 2 Sekunden ein Bild auf, jenseits von 80 % alle 5 Sekunden, sodass ein Bildschirm,
der sich ständig ändert, die Grenze später erreicht. Eine Stunde Desktop belegt von wenigen MB (Büroarbeit) bis zu
einigen hundert MB (Video oder ständiges Scrollen).

Jede Aufzeichnung wird mit einem eigenen Schlüssel verschlüsselt (AES-256-GCM) und dieser Schlüssel mit dem
Vault-Schlüssel der Organisation. Auf einem selbst gehosteten Server mit Passphrase-Vault können Aufzeichnungen nicht
erstellt oder wiedergegeben werden, solange der Vault gesperrt ist: Bei **Erforderlich** starten Terminals dann nicht.

Das Löschen einer Aufzeichnung, von Hand oder durch die Aufbewahrungsfrist, löscht ihre Chunks und ihren Schlüssel (bei
einer Desktop-Aufzeichnung auch ihre Dateien). Ein eigenständiger Server überschreibt den Platz, den sie in
`recordings.db` belegten, sofort. Postgres gibt ihn beim nächsten Vacuum frei, das von selbst läuft. Sicherungen der
Datenbank behalten eine Aufzeichnung, bis diese Sicherungen ablaufen.

Der Server zählt, was jede Organisation speichert, während Aufzeichnungen geschrieben und gelöscht werden, und prüft die
Zählung stündlich gegen die Aufzeichnungen selbst; eine Abweichung wird korrigiert und protokolliert.

### Eine beschädigte recordings.db {#a-damaged-recordingsdb}

Ein eigenständiger Server, dessen `recordings.db` sich nicht öffnen lässt, startet trotzdem, weil er auch den
Fernzugriff bereitstellt. Er läuft dann ohne Aufzeichnungen: Nichts wird aufgezeichnet oder wiedergegeben, die
Einstellungen lassen sich nicht ändern, sein Protokoll meldet `RECORDINGS ARE UNAVAILABLE` mit dem Grund, und die
Aufzeichnungseinstellungen der Organisation zeigen das Problem.

Terminals werden nur dort abgelehnt, wo die Aufzeichnung nicht übersprungen werden darf. Der Server hält neben der
Datenbank eine Kopie des Modus jeder Organisation, mit dem Zeitpunkt, zu dem er gewählt wurde: `recording-modes.json`,
geschrieben bei jeder Änderung einer Einstellung und stündlich, und jede Minute, solange das Schreiben fehlschlägt (auch
das zeigen die Einstellungen). Ist die Datenbank nicht lesbar:

| Die Kopie sagt | Terminals |
| --- | --- |
| Erforderlich | abgelehnt |
| Ein | geöffnet, nicht aufgezeichnet, mit einem Hinweis |
| Aus, oder die Organisation steht nicht darin | geöffnet, wie bisher |
| nichts: Die Kopie fehlt oder ist beschädigt | abgelehnt, da der Modus nicht bekannt sein kann |

Eine fehlende Kopie bedeutet nur dann „aus“, wenn `recordings.db` nie verwendet wurde: Sie existierte nicht, ist leer
oder hat nie ihre Tabellen erhalten (ihre Erstellung schlug fehl, zum Beispiel bei voller Festplatte). Ein Server
schreibt eine leere Kopie, bevor er `recordings.db` zum ersten Mal anlegt.

Zur Wiederherstellung stellen Sie `recordings.db` aus einer Sicherung wieder her oder verschieben sie, um ohne
Aufzeichnungen zu beginnen, und starten den Server neu. Bevor er ein Terminal annimmt, vergleicht der Server die
Datenbank mit der Kopie: Für jede Organisation gewinnt der zuletzt gewählte Modus, sodass weder eine neue Datenbank noch
eine ältere Sicherung **Erforderlich** ausschaltet und eine nach der Sicherung vorgenommene Änderung nicht rückgängig
gemacht wird. Lassen sie sich zeitlich nicht unterscheiden, gewinnt der strengere Modus. Ein auf diese Weise
wiederhergestellter Modus steht im Protokoll (`RECORDING MODE RESTORED`) und im Audit-Protokoll.

Wogegen die Kopie nicht schützen kann: **Das Löschen beider** Dateien `recordings.db` und `recording-modes.json` oder
die Rückkehr zu einer Serverversion von vor der Einführung der Aufzeichnung setzt jede Organisation auf **Aus**. Nehmen
Sie beide Dateien in Ihre Sicherungen auf und prüfen Sie die Einstellung nach einer solchen Änderung.

## Servereinstellungen {#server-settings}

Selbst gehostete Server können die Grenzen in `rportd.conf` ändern:

```toml
[recordings]
  ## This server records nothing. Organizations that require recording get no terminals here; recordings made
  ## before can still be replayed and deleted.
  #disabled = false
  ## The most one recording stores, in MiB.
  #max_session_mb = 50
  ## The most output of one session that is recorded, in MiB, before compression.
  #max_session_output_mb = 1024
  ## The most all recordings of one organization store, in MiB.
  #max_organization_mb = 1024
  ## The longest an organization may keep recordings, in days.
  #max_retention_days = 3650
  ## The retention of an organization that didn't choose one, in days.
  #default_retention_days = 90
  ## The shortest retention an organization may choose, in days: what your rules require to keep.
  #min_retention_days = 1
  ## Pictures of a desktop each second at most: from 0.1 to 2.
  #desktop_rate = 1
  ## The most one desktop recording stores, in MiB.
  #max_desktop_session_mb = 1024
  ## The most all desktop recordings of one organization store, in MiB.
  #max_desktop_organization_mb = 10240
  ## The memory all desktop recordings of this server may take, in MiB. Default: a quarter of the machine's memory,
  ## at least 256.
  #desktop_memory_mb = 0
```

### Wo Desktop-Aufzeichnungen gespeichert werden {#where-desktop-recordings-are-kept}

Server 0.38.0 und neuer. Aufzeichnungen von Remotedesktops werden nicht in der Datenbank gespeichert: Eine Stunde kann
Hunderte MB belegen. Jeder Teil wird mit dem eigenen Schlüssel der Aufzeichnung verschlüsselt, bevor er geschrieben
wird, sodass jemand, der den Speicher lesen kann, nur verschlüsselte Dateien sieht.

```toml
[recordings]
  ## "directory", "gcs" or "none".
  #desktop_store = "directory"
  ## For "directory": an absolute path.
  #desktop_directory = "/var/lib/rport/desktop-recordings"
  ## For "gcs": the bucket.
  #desktop_bucket = "<bucket>"
```

* **Ein Verzeichnis** ist der Standard auf einem eigenständigen Server: `desktop-recordings` im Datenverzeichnis.
  Dateien und Verzeichnisse werden so angelegt, dass nur der Benutzer des Servers sie lesen kann.
* **Ein Cluster** (`[storage] backend = "postgres"`) speichert keine Desktop-Aufzeichnungen, sofern kein Speicher
  festgelegt ist. Mit `"directory"` setzen Sie `desktop_directory` und geben jedem Knoten unter diesem Pfad dasselbe
  gemeinsame Verzeichnis, zum Beispiel einen NFS-Mount. Der Speicher enthält eine zufällige ID (die Datei `store-id`),
  die der erste Knoten anlegt, der danach sucht, damit ein Knoten erkannt werden kann, der das Verzeichnis nicht teilt.
* **Ein Google-Cloud-Storage-Bucket** (`"gcs"`): Der Server verwendet das eigene Dienstkonto der Maschine und speichert
  keinen Schlüssel. Das Konto braucht `storage.objects.create`, `get`, `list` und `delete` für den Bucket, zum Beispiel
  die Rolle „Storage Object User“. Halten Sie den Bucket privat.

Der Server schreibt einen Teil höchstens alle 10 Sekunden, solange sich der Bildschirm ändert, und häufiger nur, solange
sich in 10 Sekunden mehr als 2 MiB ändern: etwa 360 Schreibvorgänge pro aufgezeichneter Stunde, etwa 600 bei pausenlosem
Scrollen, keine, solange sich nichts ändert. In einem Bucket sind das höchstens einige Zehntel Cent pro aufgezeichneter
Stunde für Schreibvorgänge. Alle 6 Stunden listet ein Knoten den Speicher auf, um Dateien zu löschen, die keine
Aufzeichnung zählt (nach einem Tag), und Löschungen abzuschließen, die auf halbem Weg stehen geblieben sind.

Wird eine Organisation gelöscht, werden die Dateien ihrer Desktop-Aufzeichnungen vor ihren Zeilen gelöscht.

Beim Start schreibt, liest und löscht der Server eine Testdatei im Speicher. Schlägt das fehl, protokolliert er einen
Fehler, der sagt, was fehlschlug, und Desktops können auf diesem Server nicht aufgezeichnet werden, bis das behoben und
der Server neu gestartet ist.

Das Aufzeichnen eines Desktops belegt Arbeitsspeicher, solange es läuft: bis zu etwa 100 MiB bei 1920x1080 und 315 MiB
bei 3840x2160, das meiste davon nur, während ein Bild in Bildschirmgröße ankommt. Gemessen belegte ein Desktop mit
1920x1080 etwa 40 MiB, drei etwa 105 MiB und einer mit 4096x2160 etwa 140 MiB. Der Server reserviert für jeden Desktop,
den er aufzeichnet, den Höchstwert, gibt ihn zurück, wenn die Aufzeichnung endet (auch eine, die fehlschlägt, während
ihr Desktop offen bleibt), und zeichnet nicht mehr auf, als in `desktop_memory_mb` passt: Ein Server mit 2 GB
Arbeitsspeicher zeichnet standardmäßig fünf Desktops mit 1920x1080 gleichzeitig auf. Ein Bildschirm größer als 4096x2160
(mehr, als die Website anfordert) wird nicht aufgezeichnet.

Jede Minute schreibt jeder Knoten eines Clusters die ID seines Speichers in die Datenbank und vergleicht sie mit den
IDs, die die anderen aktiven Knoten geschrieben haben. Ein Knoten, der keine schreibt (gerade gestartet, sein Speicher
hat die Prüfung nicht bestanden, kein Speicher, oder 0.37), zählt nicht. Unterscheiden sich die IDs, etwa bei einem
später hinzugefügten Knoten mit eigenem Verzeichnis, zeichnen die Knoten weiter auf, die den Speicher sehen, den die
meisten Knoten sehen; bei Gleichstand fällt die Wahl auf jedem Knoten auf dieselbe Weise auf einen Speicher. Die anderen
protokollieren, von welchen Knoten sie abweichen, zeichnen keine Desktops auf und öffnen keine, die aufgezeichnet werden
müssen, bis das behoben ist. Antwortet die Datenbank nicht, behält ein Knoten seine letzte Antwort.

Aktualisieren Sie in einem Cluster jeden Knoten, bevor Sie die Aufzeichnung einschalten: Knoten einer älteren Version
zeichnen nicht auf und lehnen Terminals oder Desktops, die aufgezeichnet werden müssen, nicht ab. Die Einstellung für
Desktops kann nicht eingeschaltet werden, solange ein Knoten ein früheres Release ausführt oder ein Knoten einen anderen
Speicher sieht. Ein Knoten, der nur den API-Prozess ausführt, steht nicht unter den aktiven Knoten und kann daher nicht
verglichen werden: Geben Sie ihm denselben Speicher. Ein Terminal bleibt auf dem Knoten, der es geöffnet hat; mit der
Sitzungsaffinität des Load Balancers kommt eine abgebrochene Verbindung zu ihm zurück (siehe [das
Terminal](/docs/remote-access/terminal/)).
