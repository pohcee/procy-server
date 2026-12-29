---
title: "Backups"
weight: 28
slug: backups
source_hash: b6bbd8e75295c19c91f6e26fe42422209d664dcb503723a1f6e1e8e314cda001
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Backups brauchen Version 0.50.0 oder neuer des Procy-Clients auf dem Gerät, und des Procy-Servers, wenn Sie ihn
selbst hosten.
{{< /hint >}}

Viele Geräte erstellen bereits Backups: Ein Programm auf dem Gerät schreibt zum Beispiel jede Nacht eines in einen Ordner.
Procy **Backups** kopiert das neueste dieser Backups nach Zeitplan in einen Bucket in Ihrem eigenen Google Cloud Storage.
Standardmäßig behält es ein Backup pro Woche, löscht ältere und schickt den Administratoren eine E-Mail, wenn keine
Backups mehr ankommen.

Procy kopiert Backups. Es erstellt sie nicht: Das Gerät oder ein Programm darauf muss sie weiterhin in den Ordner
schreiben.

Backups bauen auf dem [Cloud-Speicher](/docs/remote-access/cloud-storage/) auf. Dateiinhalte gehen direkt vom Gerät zu
Google; Procy-Server erhalten sie nie. Den Bucket stellt Ihnen Google in Rechnung.

## Kopien und Backups {#copies-and-backups}

| | Kopie | Backup |
| --- | --- | --- |
| Was kopiert wird | ein ganzer Ordner, mit dem Bucket abgeglichen | nur das neueste Backup in einem Ordner, sobald es fertig ist |
| Wann | alle paar Minuten oder in einem täglichen Zeitfenster | wenn ein [Zeitplan](#when-it-runs) es sagt, oder mit **Jetzt ausführen** |
| Was das Gerät im Bucket darf | Dateien hinzufügen, ändern und löschen, außer der Speicherort ist nur zum Hinzufügen | nur Dateien hinzufügen und lesen |
| Alte Dateien | behalten oder mit **Spiegeln** gelöscht | Procy behält eines pro Woche oder die neuesten paar und löscht den Rest |
| Warnungen | keine | eine E-Mail, wenn kein Backup rechtzeitig ankam |

## Begriffe {#names}

| Begriff | Was es ist |
| --- | --- |
| **Backup** | die Einstellung: welches Gerät und welcher Ordner, welcher Speicherort, was behalten wird und wann es läuft |
| **Ein Backup, das das Gerät erstellt hat** | ein Ordner oder eine Datei im Ordner des Geräts, etwa `nightly_2026-12-28`. Procy kopiert es als Ganzes |
| **Speicherort, an dem Geräte nur hinzufügen können** | ein [Speicherort](/docs/remote-access/cloud-storage/#names), an dem Geräte Dateien hinzufügen und lesen, aber nie ändern oder löschen können |

## Einrichten {#set-it-up}

Sie brauchen ein Google Cloud-Projekt mit Abrechnung und den Befehl [`gcloud`](https://cloud.google.com/sdk/docs/install).
Die Beispiele verwenden das Projekt `example-project` und den Bucket `example-backups`.

### 1. Den Bucket anlegen {#1-create-the-bucket}

```shell
gcloud storage buckets create gs://example-backups --project=example-project \
  --location=europe-west1 --uniform-bucket-level-access --public-access-prevention
```

Verwenden Sie für Backups einen eigenen Bucket. Wählen Sie einen Standort in der Nähe Ihrer Geräte.

### 2. Gelöschte Dateien 7 Tage aufbewahren {#2-keep-deleted-files-for-7-days}

Schalten Sie **vorläufiges Löschen** (Soft Delete) für 7 Tage ein, damit sich ein Backup, das Procy gelöscht hat, noch eine
Woche lang zurückholen lässt:

```shell
gcloud storage buckets update gs://example-backups --soft-delete-duration=7d
```

Google schaltet es für neue Buckets für 7 Tage ein, sofern Ihre Organisation das nicht geändert hat. **Zugriff prüfen**
auf der Website zeigt, wie lange gelöschte Dateien wiederhergestellt werden können. Vorläufig gelöschte Dateien werden
wie gespeicherte Daten berechnet, solange sie aufbewahrt werden.

### 3. Procy Zugriff geben {#3-give-procy-access}

Ein Administrator mit der Berechtigung `vault` fügt den Speicherort unter **Einstellungen → Cloud-Speicher → Speicherort
hinzufügen** hinzu. Backups brauchen einen Speicherort, bei dem **Geräte können nur Dateien hinzufügen** eingeschaltet
ist. Wählen Sie bei **Zugriff** eines davon:

* **Das Google-Konto von Procy**: kein Schlüssel zu verwahren. Sie geben dem eigenen Google-Konto von Procy Zugriff auf
  Ihren Bucket (siehe [Zugriff ohne Schlüssel](#access-without-a-key)). Die Website zeigt diese Wahl nur, wenn der Server
  sie anbietet.
* **Dienstkontoschlüssel**: wie bei Kopien, siehe [Zugriff gewähren](/docs/remote-access/cloud-storage/#3-give-access).
  Das Konto des Schlüssels braucht `roles/storage.objectUser` auf dem Bucket. Procy löscht damit alte Backups.

**Eigener Zugriff des Geräts** lässt sich für Backups nicht verwenden, weil Procy nicht begrenzen kann, was das Gerät
damit tut.

Kreuzen Sie dann **Geräte können nur Dateien hinzufügen** an und speichern Sie. Procy prüft den Zugriff und zeigt, was
funktioniert hat (siehe [Speicherorte, an denen Geräte nur hinzufügen können](#add-only-locations)).

### 4. Das Backup hinzufügen {#4-add-the-backup}

Öffnen Sie **Backups** im Menü und klicken Sie auf **Backup hinzufügen**. Sie können auch auf dem Tab **Dateien → Cloud-Speicher**
eines Geräts auf **Backup hinzufügen** klicken.

| Einstellung | Was es ist | Voreinstellung |
| --- | --- | --- |
| **Name** | etwa „Nächtliche Backups“ | keine |
| **Gerät** | das Gerät, das die Backups erstellt. Es lässt sich später nicht ändern | keine |
| **Ordner** | wo das Gerät seine Backups ablegt, etwa `D:\Backups` oder `/srv/backups` | keine |
| **Welche Einträge Backups sind** | ein Muster; siehe [welche Einträge Backups sind](#which-entries-are-backups) | `*` |
| **Speicherort** | ein Speicherort, an dem Geräte nur hinzufügen können | keine |
| **Ordner im Speicherort** | wohin die Backups im Bucket gehen | `<Gerätename>/<Backup-Name>/` |
| **Was behalten wird** | **Eines pro Woche, für die letzten** so viele **Wochen**, und **Dazu die neuesten** so viele **Backups** | eines pro Woche, 4 Wochen |
| **Wann es läuft** | **An diesen Tagen**, **Jeden Tag**, **Cron** oder **Nur „Jetzt ausführen“**, mit **Um** und **Zeitzone** | sonntags 03:00, Ihre Zeitzone |
| **Die Administratoren per E-Mail benachrichtigen, wenn kein Backup ankam seit** | Stunden; 0 schaltet Warnungen aus | 192 Stunden |
| **Fertig nach keiner Änderung seit** (unter **Erweitert**) | siehe [wann ein Backup fertig ist](#when-a-backup-is-finished) | 10 Minuten |
| **Geschwindigkeitsbegrenzung** (unter **Erweitert**) | Mbit/s | keine Begrenzung |
| **Dateien auslassen mit dem Namen** (unter **Erweitert**) | ein Muster pro Zeile; `*` steht für beliebige Zeichen | keine |

Das Formular speichert das Backup und, außer Sie haben **Nur „Jetzt ausführen“** gewählt, einen
[Zeitplan](/docs/automation/schedules/) vom Typ **Backup**, der es ausführt.

### 5. Der erste Lauf {#5-the-first-run}

Klicken Sie im Menü des Backups auf **Jetzt ausführen**, oder warten Sie auf den Zeitplan. Die Seite des Backups zeigt
den Lauf: **Wartet auf den Start**, **Wird ausgeführt**, **Prüft den Bucket**, dann **Gesichert**. Unter **Kopierte
Backups** sehen Sie das angekommene Backup, mit seiner Größe und wie es behalten wird.

## Zugriff ohne Schlüssel {#access-without-a-key}

Mit **Das Google-Konto von Procy** verwahrt Procy keinen Schlüssel von Ihnen. Die Website zeigt die E-Mail-Adresse des
Kontos und die auszuführenden Befehle, mit Ihrem Bucket und Ihrer Organisation schon eingesetzt. Führen Sie sie in Google
Cloud Shell aus oder dort, wo `gcloud` bei Ihrem Projekt angemeldet ist:

```shell
# 1. Access to its files and labels
gcloud storage buckets add-iam-policy-binding gs://example-backups \
  --member=serviceAccount:<Procy's account> --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-backups \
  --member=serviceAccount:<Procy's account> --role=roles/storage.legacyBucketReader

# 2. The label of your organization
gcloud storage buckets update gs://example-backups --update-labels=procy-organization=<organization id>
```

* **Storage Object Admin** lässt Procy die Dateien auflisten, Geräten Zugriff zum Hinzufügen von Dateien geben und alte
  Backups löschen.
* **Storage Legacy Bucket Reader** lässt Procy die Labels des Buckets und seine Einstellung für vorläufiges Löschen
  lesen.
* **Das Label** `procy-organization=<organization id>` sagt, dass der Bucket Ihrer Organisation gehört. Das Konto von
  Procy ist für jede Organisation dasselbe. Ohne das Label könnte jeder, der den Namen Ihres Buckets kennt, versuchen, ihn
  über Procy zu nutzen. Procy liest das Label, bevor es den Speicherort hinzufügt, und erneut, bevor es einem Gerät neuen
  Zugriff gibt. Fehlt das Label oder nennt es eine andere Organisation, nutzt Procy den Bucket nicht.

Vergeben Sie die Rollen auf dem Bucket, nicht auf dem Projekt, damit das Konto von Procy nur diesen Bucket erreicht. Um
Procy den Zugriff wieder zu nehmen, entfernen Sie die beiden Rollenbindungen.

## Speicherorte, an denen Geräte nur hinzufügen können {#add-only-locations}

An einem Speicherort mit **Geräte können nur Dateien hinzufügen** erhalten Geräte einen Zugriff, mit dem sie Dateien
hinzufügen und lesen, aber nie ändern oder löschen können. So kann ein angegriffenes Gerät, oder ein Programm darauf, das
schiefläuft, die Backups, die schon im Bucket liegen, weder löschen noch überschreiben.

Alte Backups löscht der Procy-Server, mit dem eigenen Zugriff des Speicherorts, nie ein Gerät. Der Zugriff des Servers
wird nie an ein Gerät geschickt.

Jedes Backup, jede Kopie und jedes Cloud-Laufwerk an einem solchen Speicherort bekommt Zugriff nur auf seinen eigenen
Ordner. So können mehrere Geräte einen Speicherort teilen, und keines kann die Backups eines anderen Geräts lesen oder
dort etwas hinzufügen. Ein Eintrag mit leerem Ordner (der oberste Ordner des Speicherorts) erreicht trotzdem den ganzen
Speicherort: Geben Sie jedem einen eigenen Ordner.

Ein solcher Speicherort braucht einen eigenen Ordner im Bucket. Ein anderer Speicherort der Organisation im selben
Bucket darf nicht denselben Ordner haben, keinen darin und keinen darum herum, ob er nur hinzufügen lässt oder nicht.
Freigegebener Speicher kann nicht an einem solchen Speicherort liegen.

**Zugriff prüfen** prüft an einem solchen Speicherort außer Lesen und Schreiben:

* **Geräte können keine Dateien löschen, wie es sein soll**: Procy hat versucht, seine Testdatei mit dem Zugriff eines
  Geräts zu löschen, und Google hat abgelehnt. Das ist das gute Ergebnis.
* **Procy kann alte Backups löschen**: Der eigene Zugriff des Speicherorts kann löschen. Kann er es nicht, bleiben alte
  Backups im Bucket.
* **Der Bucket hat das Label dieser Organisation** (nur mit dem Google-Konto von Procy).

Außer Backups nimmt ein solcher Speicherort nur Kopien mit „Hochladen“ und **Behalten**, Kopien mit „Herunterladen“ und
schreibgeschützte Cloud-Laufwerke.

## Welche Einträge Backups sind {#which-entries-are-backups}

**Welche Einträge Backups sind** ist ein Muster für die Einträge in **Ordner**. Jeder passende Ordner und jede passende
Datei ist ein Backup. Jeder Lauf kopiert nur das neueste, sobald es fertig ist. Ältere werden nie kopiert.

* `*` nimmt jeden Eintrag des Ordners. Das passt zu einem Programm, das jedes Backup als eigene Datei oder eigenen Ordner
  schreibt, etwa `D:\Backups\2026-12-28.zip`.
* `*/nightly_*` nimmt die Einträge, deren Namen mit `nightly_` beginnen, einen Ordner tiefer. Mit dem Ordner
  `/srv/backups` sind das `/srv/backups/web/nightly_2026-12-28` und `/srv/backups/mail/nightly_2026-12-28`, aber nicht
  `/srv/backups/web/weekly_2026-12-27`.

Ein Muster hat bis zu 4 Teile, getrennt durch `/`. In jedem Teil steht `*` für beliebige Zeichen und `?` für ein Zeichen.
Links werden nie genommen, und Dateien in **Dateien auslassen mit dem Namen** bleiben außen vor. Das Formular zeigt unter
dem Feld einen Beispielpfad.

Um das neueste Backup zu finden, schaut das Gerät auf die Änderungszeiten seiner Dateien. Eine Datei, die mehr als 5
Minuten in der Zukunft datiert ist, zählt dabei nicht, denn ihre Zeit stammt von einer falschen Uhr. Sind alle Backups
in der Zukunft datiert, schlägt der Lauf mit einer Meldung über die Uhr des Geräts fehl.

## Wann ein Backup fertig ist {#when-a-backup-is-finished}

Ein Backup ist fertig, wenn sich darin für **Fertig nach keiner Änderung seit** nichts geändert hat, standardmäßig
10 Minuten: Keine Datei kam hinzu, wurde entfernt oder änderte Größe oder Zeit. Ein Backup, das noch geschrieben wird,
wartet so lange. Brauchen Ihre Backups lange und pausieren sie beim Schreiben, stellen Sie eine längere Zeit ein.

Ändert sich ein Backup während des Hochladens, schlägt der Lauf fehl, und der nächste Lauf versucht es erneut.

Nach dem Hochladen listet der Procy-Server die Dateien des Backups selbst im Bucket auf und vergleicht ihre Anzahl und
Größe mit dem, was das Gerät hochgeladen hat. Erst wenn sie übereinstimmen, gilt das Backup als vollständig. Kann Procy
aus einem Grund nicht prüfen, der vorübergehen kann, etwa wegen eines Fehlers bei Google, versucht es alle 2 Minuten
erneut, bis zu 24 Stunden lang. Ein echter Unterschied lässt den Lauf sofort fehlschlagen.

## Wann es läuft {#when-it-runs}

Ein Backup läuft nur, wenn ein Zeitplan vom Typ **Backup** es sagt oder wenn jemand auf **Jetzt ausführen** klickt. Es
läuft nie von selbst.

Im Formular bietet **Wann es läuft**:

* **An diesen Tagen**: zu einer Uhrzeit an den Tagen, die Sie wählen, etwa dienstags, donnerstags und samstags um 04:30.
* **Jeden Tag**: zu einer Uhrzeit an jedem Tag.
* **Cron**: ein [Cron-Ausdruck](/docs/automation/schedules/#cron-expressions).
* **Nur „Jetzt ausführen“**: kein Zeitplan.

**Zeitzone** ist standardmäßig Ihre eigene Zeitzone, oder die Zeit des Servers. Die Zeiten folgen der Sommerzeit in
dieser Zone. Lassen Sie das Backup eine Stunde oder mehr laufen, nachdem das Gerät gewöhnlich mit seinem Backup fertig
ist.

Sie können den Zeitplan auch auf der Seite **Zeitpläne** anlegen: **Neuer Zeitplan**, dann **Backup** unter **Was
ausgeführt wird**. Dort schreiben Sie die Zeitzone in den Cron-Ausdruck, als `CRON_TZ=America/Chicago 30 4 * * 2,4,6`
(siehe [Zeitzonen](/docs/automation/schedules/#time-zones)). Ein Zeitplan kann ein einzelnes Backup ausführen oder das
Backup eines Geräteprofils auf allen Geräten des Profils. Jeder Lauf steht im Ausführungsverlauf des Zeitplans.

Läuft der vorige Lauf noch, wenn der Zeitplan wieder auslöst, wird dieser Lauf des Zeitplans übersprungen. Der
übersprungene Lauf zählt als fehlgeschlagen, sobald der laufende Lauf länger zurück angefordert wurde als die Zeit bei
**Die Administratoren per E-Mail benachrichtigen, wenn kein Backup ankam seit**, oder 24 Stunden, wenn Warnungen aus
sind.

## Geräte offline und unterbrochenes Hochladen {#offline-devices-and-interrupted-uploads}

* **Das Gerät ist offline**, wenn der Lauf fällig ist: Der Lauf beginnt, sobald sich das Gerät verbindet. Das Backup
  zeigt **Wartet auf das Gerät**.
* **Die Verbindung bricht ab** während des Hochladens, oder das Gerät oder der Client startet neu: Große Dateien gehen
  dort weiter, wo sie aufgehört haben. Procy versucht es alle 5 Minuten erneut, bis das Backup vollständig ist.
* **Nichts Neues**: Hat ein früherer Lauf das neueste Backup schon kopiert, endet der Lauf mit **Nichts Neues**.
* **Eine Datei im Bucket mit anderem Inhalt**: Liegt eine Datei des Backups schon mit anderem Inhalt im Bucket, schlägt
  der Lauf fehl. Procy ersetzt sie nie.

## Was behalten wird {#what-is-kept}

**Was behalten wird** entscheidet, welche der vollständigen Backups im Bucket bleiben. Procy richtet sich nach der Zeit,
zu der jedes Backup vollständig im Bucket angekommen ist, nicht nach den Zeiten auf dem Gerät: Diese Zeit entscheidet,
welches Backup das neueste ist und zu welcher Woche es gehört.

* **Eines pro Woche, für die letzten** so viele **Wochen**: das neueste Backup jeder Woche, für so viele der letzten
  Wochen, die ein Backup haben, diese Woche eingeschlossen. Wochen beginnen am Montag, in UTC. Die Voreinstellung ist
  eines pro Woche, für die letzten 4 Wochen.
* **Dazu die neuesten** so viele **Backups**: die neuesten, egal aus welcher Woche. Bei 0 Wochen setzen Sie hier 1 oder
  mehr.

Ein Backup kann für beides zählen. Das neueste Backup wird immer behalten. Läuft der Zeitplan öfter als einmal pro Woche,
ersetzt das neuere Backup das ältere derselben Woche, sobald es vollständig ist.

Procy löscht den Rest direkt, nachdem ein neues Backup vollständig ist, und nur dann. Kommen also keine Backups mehr an,
wird nichts gelöscht.

* **Nur, was Procy kopiert hat.** Procy löscht nur Backups, die es selbst kopiert hat, im eigenen Ordner des Backups.
  Andere Dateien im Bucket werden nie angerührt.
* **Ein Backup löschen oder seinen Speicherort oder Ordner ändern** löscht nichts im Bucket.
* **Eine Löschung, die fehlschlägt,** wird erneut versucht. Jede Löschung steht im Audit-Protokoll.

### Kleiner als üblich {#smaller-than-usual}

Ist das neueste Backup weniger als halb so groß wie das größte Backup, das seit dem zuletzt akzeptierten behalten wird,
zeigt das Backup **Kleiner als üblich**, und die Administratoren bekommen eine E-Mail. So fällt auch ein Backup auf, das
bei jedem Lauf etwas kleiner wird. Procy behält das neue Backup, löscht aber nichts, bis ein Backup der üblichen Größe
ankommt.

Prüfen Sie, ob das Gerät es richtig erstellt hat, zum Beispiel ob nichts fehlte. Stimmt es, klicken Sie auf der Seite
des Backups auf **Annehmen**: Procy behält und löscht Backups dann wie üblich.

## Warnungen {#alerts}

E-Mails gehen an die Administratoren der Organisation, in ihrer Sprache, jeweils einmal:

* **Verspätet**: Seit **Die Administratoren per E-Mail benachrichtigen, wenn kein Backup ankam seit** ist kein
  vollständiges Backup angekommen. Gezählt wird ab dem letzten vollständigen Backup oder, vor dem ersten, ab dem Zeitpunkt,
  zu dem das Backup hinzugefügt oder fortgesetzt wurde.
* **Kleiner als üblich**: siehe [oben](#smaller-than-usual).
* **Kommen wieder an**: Nach einer Verspätung kommen wieder vollständige Backups an.

Das Formular schlägt die längste Zeit zwischen zwei Läufen des Zeitplans vor, und einen Tag mehr: 192 Stunden für einen
wöchentlichen Zeitplan. Ein pausiertes Backup schickt keine E-Mails.

## Ein Backup wiederherstellen {#restore-a-backup}

Procy stellt keine Backups wieder her. Laden Sie ein Backup mit `gcloud` oder in der Google Cloud Console aus dem Bucket
herunter.

Auf der Seite des Backups führt **Kopierte Backups** jedes Backup mit seinem Namen auf. Im Bucket liegt es im Ordner des
Speicherorts, dann im Ordner des Backups, dann unter seinem Namen:

```shell
gcloud storage ls gs://example-backups/web-01/Nightly/
gcloud storage cp --recursive gs://example-backups/web-01/Nightly/nightly_2026-12-28 ./restore/
```

Ein Backup, das Procy in den letzten 7 Tagen gelöscht hat, lässt sich mit vorläufigem Löschen zurückholen:

```shell
gcloud storage ls --soft-deleted gs://example-backups/web-01/Nightly/**
gcloud storage restore gs://example-backups/web-01/Nightly/nightly_2026-12-14/** --async
```

{{< hint type=important >}}
**Testen Sie eine Wiederherstellung.** Ein Backup ist nur so gut wie seine Wiederherstellung. Laden Sie ab und zu ein
Backup auf einen anderen Rechner herunter und prüfen Sie, ob das Programm, das es erstellt hat, es lesen kann.
{{< /hint >}}

## Zustände {#states}

| Zustand | Bedeutung |
| --- | --- |
| **Aktuell** | das letzte Backup ist angekommen |
| **Wird ausgeführt** | sucht das neueste Backup und lädt es hoch |
| **Wartet auf das Gerät** | der Lauf beginnt, sobald das Gerät online ist |
| **Verspätet** | kein vollständiges Backup kam rechtzeitig an. Legt das Gerät noch Backups im Ordner ab? |
| **Fehler** | der letzte Lauf ist fehlgeschlagen; die Meldung sagt, warum |
| **Kleiner als üblich** | siehe [kleiner als üblich](#smaller-than-usual) |
| **Pausiert** | Zeitpläne überspringen es, und es werden keine Warnungen gesendet, bis es fortgesetzt wird |
| **Client-Update nötig** | der Procy-Client des Geräts ist älter als 0.50.0 |
| **Nie gelaufen** | es ist noch kein Backup angekommen |

Das Menü des Backups hat **Jetzt ausführen**, **Pause** und **Fortsetzen**, **Bearbeiten** und **Löschen**. **Löschen**
beendet das Kopieren. Die bisher kopierten Backups bleiben im Bucket. Ein Backup, das ein Zeitplan ausführt, lässt sich
erst löschen, wenn der Zeitplan gelöscht oder geändert ist.

**Jetzt ausführen** ist nicht möglich, solange das Backup pausiert ist. **Pause** beendet einen laufenden Lauf als
fehlgeschlagen.

## Backups in Geräteprofilen {#backups-in-device-profiles}

Ein [Geräteprofil](/docs/devices/device-profiles/#backups) kann jedem seiner Geräte ein Backup geben. Fügen Sie dann auf
der Seite **Zeitpläne** einen Zeitplan vom Typ **Backup** dafür hinzu: Er läuft auf allen Geräten des Profils.

## Fehlerbehebung {#troubleshooting}

| Meldung oder Symptom | Was zu tun ist |
| --- | --- |
| „Der Bucket hat das Label Ihrer Organisation noch nicht“ (`bucket_not_marked`) | den Label-Befehl ausführen, den die Website zeigt, dann neu speichern |
| Das Backup des Geräts meldet, der Bucket sei nicht als der dieser Organisation gekennzeichnet | das Label wurde später entfernt. Setzen Sie es erneut |
| „Dieser Server bietet das Google-Konto von Procy für Speicherorte nicht an.“ | Verwenden Sie einen Dienstkontoschlüssel, oder siehe [die Servereinstellungen](/docs/self-hosting/fine-tuning-the-server/#locations-without-a-key) |
| Kein Speicherort zur Auswahl | Backups brauchen einen mit **Geräte können nur Dateien hinzufügen**. Schalten Sie es ein, oder fügen Sie einen hinzu |
| "… is in the bucket with other content; it isn't replaced" | die Datei liegt schon im Ordner des Backups. Anderen **Ordner im Speicherort** wählen |
| "nothing in … matches …" | kein Eintrag passt zu **Welche Einträge Backups sind**. Vergleichen Sie den Ordner und das Muster mit dem Beispiel im Formular |
| "every set is dated in the future …" | die Uhr des Geräts oder die Zeiten der Dateien des Backups sind falsch. Stellen Sie die Uhr richtig |
| "the newest set, …, has no files" | der neueste Eintrag ist ein leerer Ordner. Prüfen Sie, ob die Backups des Geräts funktionieren |
| **Client-Update nötig** | [Aktualisieren Sie den Client](/docs/devices/client-pairing/#updating-clients) auf 0.50.0 oder neuer. Bis dahin ist das Backup gespeichert, läuft aber nicht |
| **Verspätet** | Prüfen Sie, ob das Gerät noch Backups in den Ordner schreibt und ob der Zeitplan läuft |
| **Kleiner als üblich** | Prüfen Sie das neueste Backup und klicken Sie dann auf **Annehmen**, oder warten Sie auf ein Backup der üblichen Größe |
| „Procy kann keine Dateien löschen: alte Backups bleiben“ | dem Konto von Procy Storage Object Admin geben, oder dem Schlüsselkonto Storage Object User |
| Verweigert: „Von der Konfiguration dieses Geräts nicht erlaubt“ | der Ordner oder Bucket ist in den [`[storage]`-Einstellungen](/docs/devices/cloud-storage/#what-the-device-refuses) des Geräts nicht erlaubt |

Das Protokoll des Geräts hat die Einzelheiten: siehe [Protokolle](/docs/devices/cloud-storage/#logs).

## Wer darf {#who-may}

Jeder, der ein Gerät sehen kann, sieht seine Backups. Nur Administratoren fügen sie hinzu, ändern, führen aus, pausieren,
nehmen an und löschen sie und legen Zeitpläne vom Typ **Backup** an. Siehe
[Berechtigungen](/docs/hosted/permissions-model/#cloud-storage).

## Über die API {#through-the-api}

Siehe die [API-Referenz](/docs/api/) (*Cloud Storage*):

| Endpunkt | Was er tut |
| --- | --- |
| `GET`, `POST /backups`; `GET`, `PUT`, `DELETE /backups/{id}` | Backups |
| `POST /backups/{id}/run`, `/pause`, `/resume`, `/accept` | Jetzt ausführen, Pause, Fortsetzen, Annehmen |
| `GET /backups/{id}/runs` | die letzten 100 Läufe, die neuesten zuerst |
| `GET /backups/{id}/sets` | die Backups, die Procy kopiert hat, die neuesten zuerst |
| `POST /schedules` mit `"type": "backup"` | ein Zeitplan, der ein Backup ausführt |

```shell
curl -s -u 'you@example.com:<api-token>' -X POST https://procy.sh/api/v1/backups/<backup-id>/run
```
