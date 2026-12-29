---
title: "Cloud-Speicher"
weight: 8
slug: cloud-storage
source_hash: 857f04d41eae580312cb3401fce77945e1f241e7a897bb1013985be8c9f17628
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Cloud-Speicher ist neu. Er braucht Version 0.44.0 oder neuer des Procy-Clients auf dem Gerät und, wenn Sie ihn
selbst hosten, des Procy-Servers. Bewahren Sie eine Sicherung wichtiger Dateien auf, und [sagen Sie uns
Bescheid](https://github.com/pohcee/procy-server/issues), wenn etwas schiefgeht.
{{< /hint >}}

Cloud-Speicher verbindet ein Gerät mit einem Bucket in Ihrem eigenen Google Cloud Storage. Er kann zweierlei:

* **Kopien.** Kopieren Sie einen Ordner eines Geräts oder ein freigegebenes Laufwerk in dessen Netzwerk in einen Bucket.
  In eine Richtung oder in beide Richtungen mit Löschungen. Kopien laufen nach Zeitplan, und die erste darf sehr groß
  sein.
* **Cloud-Laufwerke.** Richten Sie auf dem Gerät einen Laufwerksbuchstaben oder einen Ordner ein, dessen Inhalt ein
  Bucket ist. Programme auf dem Gerät öffnen und speichern Dateien dort wie auf einer lokalen Festplatte. Ein Cache auf
  der Festplatte des Geräts hält das Speichern schnell.

Beides richten Sie auf der Website ein, auf dem Tab **Dateien → Cloud-Speicher** des Geräts. Die Arbeit erledigt das Gerät. Um vielen Geräten
auf einmal dieselben Kopien und Cloud-Laufwerke zu geben, verwenden Sie ein [Geräteprofil](/docs/devices/device-profiles/#cloud-storage).

Um die Backups zu kopieren, die ein Gerät bereits erstellt, und eines pro Woche zu behalten, siehe
[Backups](/docs/devices/backups/). Eine Kopie hält einen ganzen Ordner mit dem Bucket abgeglichen; ein Backup kopiert nur
das neueste Backup in einem Ordner, nach Zeitplan, und Geräte können dort nichts löschen.

Für einen Speicherplatz, den alle Standorte und Personen der Organisation teilen und den Personen auch als Laufwerk auf
ihrem eigenen Computer öffnen, siehe [Gemeinsamer Speicher](/docs/remote-access/shared-storage/). Auch Kopien und
Cloud-Laufwerke können dorthin gehen.

## Wohin Ihre Dateien gehen {#where-your-files-go}

```text
 site                                                         Google Cloud
┌───────────────────────────────────────────┐               ┌───────────────────┐
│ device: Procy client ── folder / NAS      │ ── HTTPS ───▶ │ your bucket       │
│           └─ cloud drive (Z:)             │ ◀── direct ──▶│                   │
└─────────────▲─────────────────────────────┘               └───────────────────┘
              │ settings, short-lived access, status
       ┌──────┴──────┐
       │ Procy       │  never receives file contents
       └─────────────┘
```

Dateiinhalte gehen direkt zwischen Ihrem Gerät und Ihrem Google Cloud Storage-Bucket; Procy-Server erhalten sie nie.
Procy speichert den Namen des Buckets, die Einstellungen, den Status, den das Gerät meldet, die Dateipfade in
Fehlermeldungen und, wenn Sie das wählen, den Dienstkontoschlüssel, verschlüsselt.

Eine große erste Kopie läuft daher mit der Geschwindigkeit der eigenen Internetverbindung des Standorts und zählt nicht
zu Ihrem Procy-Datenverkehr. Den Bucket stellt Ihnen Google in Rechnung.

## Begriffe {#names}

| Begriff | Was es ist |
| --- | --- |
| **Speicherort** | ein Bucket, optional mit einem Ordner darin, und wie Geräte ihn erreichen. Wird einmal für die Organisation eingerichtet |
| **Kopie** | ein Ordner oder freigegebenes Laufwerk eines Geräts, das nach Zeitplan in einen Ordner eines Speicherorts kopiert wird |
| **Cloud-Laufwerk** | ein Ordner eines Speicherorts, der auf einem Gerät als Laufwerk oder Ordner erscheint |
| **Speicherort, an dem Geräte nur hinzufügen können** | ein Speicherort, an dem Geräte Dateien hinzufügen und lesen, aber nie ändern oder löschen können. [Backups](/docs/devices/backups/) brauchen einen |

## Einen Bucket einrichten {#set-up-a-bucket}

Sie brauchen ein Google Cloud-Projekt mit Abrechnung und den Befehl
[`gcloud`](https://cloud.google.com/sdk/docs/install). Procy legt keine Buckets an. Die Beispiele verwenden das Projekt
`example-project` und den Bucket `example-archive`.

### 1. Den Bucket anlegen {#1-create-the-bucket}

```shell
gcloud storage buckets create gs://example-archive --project=example-project \
  --location=europe-west1 --uniform-bucket-level-access
```

Wählen Sie einen Standort in der Nähe Ihrer Geräte: Datenverkehr zwischen Regionen und ins Internet kostet mehr.

### 2. Gelöschte Dateien eine Weile aufbewahren {#2-keep-deleted-files-for-a-while}

Eine Kopie in beide Richtungen, eine Kopie mit **Spiegeln** und ein Cloud-Laufwerk löschen Dateien im Bucket, wenn sie
auf dem Gerät gelöscht werden. Sorgen Sie dafür, dass sich ein Fehler rückgängig machen lässt:

* **Vorläufiges Löschen** (Soft Delete) bewahrt gelöschte Dateien eine Anzahl von Tagen auf. Google schaltet es für neue
  Buckets für 7 Tage ein, sofern Ihre Organisation das nicht geändert hat. Um es selbst einzustellen:

  ```shell
  gcloud storage buckets update gs://example-archive --soft-delete-duration=14d
  ```

* **Objektversionierung** bewahrt zusätzlich die Versionen auf, die eine Datei hatte, bevor sie ersetzt wurde. Fügen Sie
  eine Lebenszyklusregel hinzu, die alte Versionen nach einiger Zeit löscht, sonst werden sie für immer aufbewahrt und
  berechnet.

  ```shell
  gcloud storage buckets update gs://example-archive --versioning
  ```

**Zugriff prüfen** auf der Website zeigt, wie lange gelöschte Dateien wiederhergestellt werden können.

### 3. Zugriff gewähren {#3-give-access}

Wählen Sie, wie Geräte den Bucket erreichen. In einem Speicherort können Sie die Arten nicht mischen, aber Sie können
mehrere Speicherorte für denselben Bucket haben.

| Zugriff | Procy speichert | Das Gerät erhält |
| --- | --- | --- |
| **Dienstkontoschlüssel** (die Voreinstellung) | den Schlüssel, verschlüsselt im [Tresor](/docs/automation/vault/) der Organisation | nur Tokens, die eine Stunde gelten und nur in diesem Bucket und Ordner funktionieren |
| **Das Google-Konto von Procy** | nichts Geheimes: Sie geben dem Google-Konto von Procy Zugriff auf den Bucket | dieselben kurzen Tokens wie mit Schlüssel |
| **Eigener Zugriff des Geräts** | nichts Geheimes | nichts von Procy: Es verwendet Google-Zugangsdaten, die bereits darauf vorhanden sind |

**Mit einem Dienstkontoschlüssel** legen Sie ein Dienstkonto an, geben ihm Zugriff auf den Bucket und erstellen einen Schlüssel:

```shell
gcloud iam service-accounts create procy-storage --project=example-project \
  --display-name="Procy cloud storage"

gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com \
  --role=roles/storage.objectUser

# Optional: damit „Zugriff prüfen“ die Einstellung für vorläufiges Löschen des Buckets lesen kann
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com \
  --role=roles/storage.legacyBucketReader

gcloud iam service-accounts keys create procy-storage.json \
  --iam-account=procy-storage@example-project.iam.gserviceaccount.com
```

Vergeben Sie die Rolle auf dem Bucket, nicht auf dem Projekt, damit der Schlüssel nur diesen Bucket öffnet. Laden Sie
`procy-storage.json` im nächsten Schritt hoch und löschen Sie die Datei danach. Wenn Ihre Organisation keine
Dienstkontoschlüssel erlaubt, verwenden Sie das Google-Konto von Procy oder den eigenen Zugriff des Geräts.

**Mit dem Google-Konto von Procy** verwahren Sie überhaupt keinen Schlüssel. Die Website zeigt diese Wahl nur, wenn der
Server sie anbietet. Sie zeigt die E-Mail-Adresse des Kontos und die auszuführenden Befehle, mit Ihrem Bucket und Ihrer
Organisation schon eingesetzt:

```shell
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:<Procy's account> --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:<Procy's account> --role=roles/storage.legacyBucketReader
gcloud storage buckets update gs://example-archive --update-labels=procy-organization=<organization id>
```

Das Konto von Procy ist für jede Organisation dasselbe. Deshalb muss der Bucket das Label
`procy-organization=<organization id>` tragen, das sagt, dass er Ihrer Organisation gehört: Keine andere Organisation
kann Ihren Bucket über Procy nutzen. Procy liest das Label, bevor es den Speicherort hinzufügt und bevor es einem Gerät
neuen Zugriff gibt. Siehe [Zugriff ohne Schlüssel](/docs/devices/backups/#access-without-a-key).

**Mit dem eigenen Zugriff des Geräts** verwendet das Gerät in dieser Reihenfolge:

1. die Schlüsseldatei in `google_credentials` seiner [`[storage]`-Einstellungen](/docs/devices/cloud-storage/);
2. die Datei, die die Umgebungsvariable `GOOGLE_APPLICATION_CREDENTIALS` des Procy-Clients nennt;
3. die Application Default Credentials von gcloud (`gcloud auth application-default login`) des Kontos, unter dem der Client läuft;
4. auf einer Google Cloud-VM das Dienstkonto der VM. Die VM braucht den Speicher-Zugriffsbereich „Read Write“ oder „Full“.

Geben Sie diesem Konto `roles/storage.objectUser` auf dem Bucket, oder `roles/storage.objectViewer`, wenn es nur
herunterlädt. Procy kann diesen Zugriff nicht für Sie prüfen: Jede Kopie und jedes Cloud-Laufwerk zeigt, was das Gerät
festgestellt hat.

{{< hint type=warning >}}
**Der eigene Zugriff des Geräts leiht Ihren Administratoren dessen Google-Identität.** Die Administratoren der
Organisation können auf dem Gerät eine Kopie oder ein Cloud-Laufwerk für jeden Bucket einrichten, den das Konto des
Geräts erreicht, nicht nur für die, an die Sie gedacht haben. Schränken Sie das mit `allowed_buckets` in den
[`[storage]`-Einstellungen](/docs/devices/cloud-storage/#the-settings) des Geräts ein, und geben Sie dem Konto des
Geräts Rollen nur auf den Buckets, die es braucht.
{{< /hint >}}

### 4. Den Speicherort hinzufügen {#4-add-the-storage-location}

**Einstellungen → Cloud-Speicher → Speicherort hinzufügen**. Geben Sie ein:

* **Name**, etwa „Archiv“.
* **Bucket**: seinen Namen, `example-archive`.
* **Ordner im Bucket** (optional): Geräte sehen nur diesen Ordner, etwa `procy/`. Leer lassen für den ganzen Bucket.
* **Zugriff**: Laden Sie die Schlüsseldatei hoch, wählen Sie das Google-Konto von Procy oder den eigenen Zugriff des
  Geräts.
* **Geräte können nur Dateien hinzufügen** (optional): siehe [Speicherorte, an denen Geräte nur hinzufügen
  können](#add-only-locations).

Der Schlüssel wird nie wieder angezeigt. Um ihn zu ersetzen, laden Sie einen neuen hoch. Mit einem Schlüssel oder dem
Google-Konto von Procy prüft Procy danach den Zugriff: Es listet den Ordner auf, schreibt und löscht darin eine
1-Byte-Datei `.procy-check-…` und liest die Einstellung des Buckets für vorläufiges Löschen. Es zeigt, was davon
funktioniert hat. **Zugriff prüfen** im Menü des Speicherorts tut das erneut.

Den Bucket oder den Ordner eines Speicherorts zu ändern oder ihn zu löschen, wird abgelehnt, solange Kopien oder
Cloud-Laufwerke ihn verwenden. Die Meldung führt sie auf.

**Ein Speicherort ist die Grenze zwischen Standorten.** Jedes Gerät mit einer Kopie oder einem Cloud-Laufwerk auf einem
Speicherort kann alles unter dem Ordner des Speicherorts lesen und schreiben, nicht nur den Ordner seiner eigenen Kopie:
Die Tokens, die Procy erstellt, sind auf den Bucket und den Ordner des Speicherorts beschränkt. Geräte, die dort nur
herunterladen oder nur schreibgeschützte Laufwerke haben, erhalten Lesezugriff. Um Standorte oder Abteilungen zu
trennen, geben Sie jedem einen eigenen Speicherort mit eigenem Ordner (oder Bucket), etwa `site-1/` und `site-2/`. An
einem [Speicherort, an dem Geräte nur hinzufügen können](#add-only-locations), erreicht jeder Eintrag nur seinen eigenen
Ordner.

### Speicherorte, an denen Geräte nur hinzufügen können {#add-only-locations}

Mit **Geräte können nur Dateien hinzufügen** erhalten Geräte einen Zugriff, mit dem sie Dateien hinzufügen und lesen,
aber nie ändern oder löschen können. Ein angegriffenes Gerät kann dem, was schon im Bucket liegt, nicht schaden. Das geht
mit einem Schlüssel und mit dem Google-Konto von Procy, nicht mit dem eigenen Zugriff des Geräts.

[Backups](/docs/devices/backups/) brauchen einen solchen Speicherort. Außer Backups nimmt er nur Kopien mit „Hochladen“
und **Behalten**, Kopien mit „Herunterladen“ und schreibgeschützte Cloud-Laufwerke. Kopien, die Dateien im Bucket löschen
oder ändern, und Laufwerke, die schreiben, können ihn nicht nutzen. **Zugriff prüfen** versucht außerdem, seine
Testdatei mit dem Zugriff eines Geräts zu löschen: **Geräte können keine Dateien löschen, wie es sein soll** ist das
gute Ergebnis.

An einem solchen Speicherort bekommt jede Kopie, jedes Cloud-Laufwerk und jedes Backup Zugriff nur auf seinen eigenen
Ordner, nicht auf den ganzen Speicherort. So können Geräte den Speicherort teilen, ohne die Backups der anderen zu
lesen. Ein Eintrag, dessen Ordner der oberste Ordner des Speicherorts ist, erreicht trotzdem den ganzen Speicherort:
Geben Sie jedem einen eigenen Ordner.

Ein solcher Speicherort kann seinen Ordner nicht mit einem anderen Speicherort der Organisation im selben Bucket teilen:
nicht denselben Ordner, keinen darin und keinen darum herum. [Freigegebener
Speicher](/docs/remote-access/shared-storage/) kann nicht an einem solchen Speicherort liegen.

## Kopien {#copies}

Öffnen Sie das Gerät und seinen Tab **Dateien → Cloud-Speicher** und klicken Sie auf **Kopie hinzufügen**.

| Einstellung | Auswahl | Voreinstellung |
| --- | --- | --- |
| **Von** | ein Ordner auf dem Gerät (`D:\Exports`, `/srv/exports`, `\\nas01\exports`) oder ein gespeichertes freigegebenes Laufwerk und ein Ordner darin | — |
| **Nach** | ein Speicherort oder [gemeinsamer Speicher](/docs/remote-access/shared-storage/#copies-and-cloud-drives-on-devices) und ein Ordner darin | `<Gerätename>/<letzter Teil des Ordners>/` (im gemeinsamen Speicher `devices/<Gerätename>/<letzter Teil des Ordners>/`) oder ein freier ([siehe unten](#one-folder-one-writer)) |
| **Richtung** | **Hochladen** (Gerät → Bucket), **Herunterladen** (Bucket → Gerät), **Beide Richtungen** | Hochladen |
| **Löschungen** (eine Richtung) | **Behalten**: Eine an der Quelle gelöschte Datei bleibt auf der anderen Seite. **Spiegeln**: Sie wird dort ebenfalls gelöscht, wenn diese Kopie sie kopiert hat | Behalten |
| **Wenn beide Seiten eine Datei geändert haben** (beide Richtungen) | **Beide behalten**, **Neuere Version gewinnt**, **Gerät gewinnt**, **Bucket gewinnt** | Beide behalten |
| **Prüfintervall** | 1 Minute bis 24 Stunden | 5 Minuten |
| **Nur in einem täglichen Zeitfenster** | von und bis, in der Ortszeit des Geräts, etwa 20:00 bis 06:00 | immer |
| **Geschwindigkeitsbegrenzung** | Mbit/s | keine Begrenzung |
| **Dateien auslassen mit dem Namen** | ein Muster pro Zeile; `*` steht für beliebige Zeichen | `~$*`, `*.tmp`, `Thumbs.db`, `desktop.ini`, `.DS_Store` |
| **Anhalten und nachfragen, wenn ein Lauf mehr als … % der Dateien löschen würde** | ein Prozentsatz der Dateien | 25 % |

Jede Kopie zeigt ihren Zustand, ihren letzten Lauf, die synchronen Dateien und Bytes, wie viele Konflikte sie gesichert
hat und die Fehler ihres letzten Laufs (bis zu 20 Pfade). Ihr Menü enthält **Jetzt ausführen**, **Pause** und
**Fortsetzen**, **Bearbeiten** und **Löschen**.

**Löschen** beendet die Kopie. Es löscht nichts, weder im Bucket noch auf dem Gerät. Das Gerät behält den Index der Kopie 7 Tage lang, falls sie zurückkommt.

### Ein Ordner, ein Schreiber {#one-folder-one-writer}

In einem Speicherort dürfen zwei Kopien oder Cloud-Laufwerke nicht denselben Ordner verwenden oder einen innerhalb des
anderen (`a/` und `a/b/`; die oberste Ebene des Speicherorts enthält jeden Ordner), wenn mindestens eines davon in den
Bucket schreibt: eine Kopie mit „Hochladen“ oder in beide Richtungen oder ein Cloud-Laufwerk, das nicht schreibgeschützt
ist. Sie würden gegenseitig ihre Dateien überschreiben und löschen. Das gilt über alle Geräte der Organisation hinweg.
Kopien mit „Herunterladen“ und schreibgeschützte Laufwerke dürfen sich einen Ordner teilen.

Das Hinzufügen oder Bearbeiten einer solchen Kopie oder eines solchen Laufwerks wird abgelehnt, mit einer Meldung, die
die im Weg stehenden Kopien und Laufwerke aufführt. Wählen Sie einen anderen Ordner. Der voreingestellte Ordner einer
neuen Kopie weicht einem belegten Ordner aus: Ist `web-01/Exports/` belegt, wird er zu `web-01/Exports 2/`, dann
`web-01/Exports 3/`. Einem Cloud-Laufwerk, das in den ganzen Speicherort oder in den Ordner des Geräts (`web-01/`)
schreibt, kann er nicht ausweichen: Geben Sie einem solchen Laufwerk einen eigenen Ordner oder nur Lesezugriff.

### Richtung und Löschungen {#direction-and-deletions}

* **Hochladen**: Der Bucket erhält, was das Gerät hat. Eine im Bucket geänderte Datei wird durch die Version des Geräts
  ersetzt, wenn Procy das nächste Mal den ganzen Bucket vergleicht (siehe [große Kopien](#large-copies)). Dateien, die
  nur im Bucket sind, bleiben, es sei denn, sie wurden vom Gerät dorthin kopiert und dann auf dem Gerät gelöscht, mit
  **Spiegeln**.
* **Herunterladen**: Das Gerät erhält, was der Bucket hat. Dasselbe in der anderen Richtung.
* **Beide Richtungen**: Änderungen auf einer Seite gehen auf die andere, auch Löschungen. Es ist eine echte
  Synchronisierung in beide Richtungen, daher gibt es keine Einstellung „Löschungen“.

**Spiegeln** löscht am Ziel nur Dateien, die diese Kopie kopiert hat und die später an der Quelle gelöscht wurden.
Dateien, die sie nie kopiert hat, etwa Dateien, die schon vorher im Bucket-Ordner lagen oder die jemand anderes dort
abgelegt hat, werden nie gelöscht. Ebenso löscht eine Kopie in beide Richtungen nie eine Datei, von der sie keine
Aufzeichnung hat: Eine Datei, die nur auf einer Seite gefunden wird, wird auf die andere kopiert.

### Beide Richtungen: die Regeln {#both-ways-the-rules}

Procy hält für jede Datei den Zustand fest, auf den sich beide Seiten zuletzt geeinigt haben. Ein Lauf vergleicht jede Seite damit:

| Gerät | Bucket | Was geschieht |
| --- | --- | --- |
| geändert | unverändert | hochgeladen |
| unverändert | geändert | heruntergeladen |
| geändert | geändert, auf denselben Inhalt | nichts wird übertragen |
| geändert | geändert | **Wenn beide Seiten eine Datei geändert haben** entscheidet |
| neu | neu, unterschiedlich | **Wenn beide Seiten eine Datei geändert haben** entscheidet |
| gelöscht | unverändert | im Bucket gelöscht |
| unverändert | gelöscht | auf dem Gerät gelöscht |
| gelöscht | geändert | heruntergeladen: Eine Änderung schlägt eine Löschung |
| geändert | gelöscht | hochgeladen |

Wenn beide Seiten eine Datei geändert haben:

| Auswahl | Was geschieht |
| --- | --- |
| **Beide behalten** | die Datei des Geräts behält auf beiden Seiten ihren Namen; die Version des Buckets wird daneben gespeichert (siehe unten) |
| **Neuere Version gewinnt** | die zuletzt geänderte Version wird auf beiden Seiten behalten; bei gleicher Zeit die des Geräts |
| **Gerät gewinnt** | die Version des Geräts wird auf beiden Seiten behalten |
| **Bucket gewinnt** | die Version des Buckets wird auf beiden Seiten behalten |

Mit **Beide behalten** wird die Version des Buckets auf beiden Seiten als `name (conflict, bucket, 2026-12-25
14.03).ext` gespeichert. Die Zeit ist die Ortszeit des Geräts; `, 2`, `, 3` und so weiter werden angehängt, wenn der
Name vergeben ist.

**Neuere Version gewinnt** vergleicht die Änderungszeiten der Dateien, ein Gerät mit falsch gehender Uhr wählt also den falschen Gewinner.

Nur **Beide behalten** behält beide Versionen. Bei den anderen ist die unterlegene Version weg, es sei denn, der Bucket
bewahrt gelöschte oder alte Versionen auf (siehe [Schritt 2](#2-keep-deleted-files-for-a-while)) oder das Gerät hat eine
Sicherung.

### Festgehalten: ein Lauf, der viel löschen würde {#held-a-run-that-would-delete-a-lot}

Ein Lauf hält an, bevor er etwas ändert, und die Kopie zeigt **Festgehalten**, wenn:

| Grund | Was Procy gesehen hat |
| --- | --- |
| Der Quellordner fehlt | der Ordner ist nicht da, aber es wurden schon Dateien kopiert. Eine Festplatte oder ein freigegebenes Laufwerk ist vielleicht getrennt |
| Der Quellordner ist leer | er ist da und leer, und der Lauf würde Dateien auf der anderen Seite löschen |
| Der Bucket-Ordner ist leer | er ist leer, und der Lauf würde Dateien auf dem Gerät löschen |
| Ein neuer Index | der Index der Kopie ist neu oder wurde neu aufgebaut (siehe [große Kopien](#large-copies)), und der Lauf würde Dateien löschen |
| Zu viele Löschungen | der Lauf würde mehr als den eingestellten Prozentsatz der Dateien der Kopie löschen |
| Procy-Speicher ist voll | die Kopie lädt in [gemeinsamen Speicher im Procy-Speicher](/docs/remote-access/shared-storage/#the-size-limit-procy-storage) hoch, der über seiner Größenbegrenzung ist. Sie startet von selbst wieder, sobald Platz ist; es gibt kein **Weiter** |

Ein leerer Quell- oder Bucket-Ordner hält einen Lauf, der Dateien löschen würde, immer an, unabhängig davon, was der
Index verzeichnet. Der erste Lauf nach einem neuen oder neu aufgebauten Index löscht nie etwas ohne **Weiter**. Ein
Lauf, der 10 Dateien oder weniger löscht, wird nie wegen des Prozentsatzes angehalten. Ein Prozentsatz von 0 oder 100
schaltet diese Prüfung aus; die anderen halten weiterhin an.

Sehen Sie nach, was passiert ist. Wenn die Löschungen richtig sind, klicken Sie auf **Weiter**: Der Lauf geht weiter,
dieses eine Mal. **Abbrechen und pausieren** pausiert die Kopie und löscht nichts. Bei zu vielen Löschungen lässt ein
höherer Prozentsatz unter **Bearbeiten** auch den nächsten Lauf weitergehen.

### Das tägliche Zeitfenster {#the-daily-window}

Ein Lauf beginnt nur innerhalb des Zeitfensters. Dateien, die gerade kopiert werden, wenn sich das Fenster schließt,
werden fertig kopiert; der Rest wartet auf das nächste Fenster. **Jetzt ausführen** außerhalb des Fensters wartet
ebenfalls darauf. Ohne Zeitfenster läuft die Kopie jederzeit.

### Große Kopien {#large-copies}

Kopien sind für Ordner mit vielen Dateien und für erste Kopien von Terabytes gemacht.

* **Nichts wird zweimal kopiert.** Eine Datei mit derselben Größe und demselben Inhalt (CRC32C) auf beiden Seiten wird
  nie übertragen. Hat der Bucket die Dateien also schon, etwa durch `gcloud storage rsync`, vergleicht der erste Lauf
  sie nur.
* **Unterbrochene Uploads werden fortgesetzt.** Dateien über 8 MiB werden in Teilen hochgeladen. Nach einem Neustart des
  Geräts oder des Clients oder einer verlorenen Verbindung wird der Upload dort fortgesetzt, wo er aufgehört hat, bis zu
  sechs Tage lang.
* **Unveränderte Dateien werden nicht erneut gelesen.** Das Gerät führt einen Index dessen, was es kopiert hat. Eine
  Datei, deren Größe und Änderungszeit unverändert sind, wird nicht gelesen.
* **Der Bucket wird nicht bei jedem Lauf aufgelistet.** Eine Kopie mit „Hochladen“ listet den Bucket bei ihrem ersten
  Lauf auf, danach einmal am Tag, nach einem Lauf, der nicht sauber beendet wurde, und wenn der Bucket einen
  Schreibvorgang abgelehnt hat, weil sich dort etwas geändert hat. Dazwischen vertraut sie ihrem Index, sodass ein Lauf
  über eine Million unveränderter Dateien überhaupt keine Anfrage an Google stellt. Kopien mit „Herunterladen“ und in
  beide Richtungen listen den Bucket bei jedem Lauf auf.
* **Dateien, die gerade geschrieben werden, warten.** Eine Datei, die in den letzten 10 Sekunden geändert wurde, bleibt für den nächsten Lauf liegen.
* **Mehrere Dateien gleichzeitig.** Standardmäßig 8; die Einstellung `max_parallel` des Geräts ändert das.
* **Geprüfter Inhalt.** Jeder Upload trägt seine CRC32C, sodass Google eine Datei ablehnt, die sich unterwegs verändert
  hat. Downloads werden in eine temporäre Datei `.procy-….tmp` neben der Datei geschrieben, geprüft und dann an ihren
  Platz umbenannt. Nichts im Bucket, das sich inzwischen geändert hat, wird überschrieben: Procy sieht beim nächsten
  Lauf erneut nach.

Der Index liegt im Datenordner des Geräts, `storage/copies/<copy id>`. Wird er gelöscht, vergleicht der nächste Lauf
beide Seiten vollständig. Dateien, die bereits gleich sind, werden nicht erneut kopiert, und dieser Lauf löscht nichts
ohne **Weiter**.

Der Speicherbedarf wächst nicht mit der Zahl der Dateien. Ein 32-Bit-Gerät kann in einer Kopie bis zu etwa 10 Millionen Dateien kopieren.

### Was nicht kopiert wird {#what-isnt-copied}

* **Links und Sonderdateien** (symbolische Links, Windows-Junctions, Gerätedateien und Cloud-Platzhalter, die sich nicht
  lesen lassen) bleiben unberührt. Sie werden auf keiner Seite je gelöscht.
* **Namen, die die andere Seite nicht aufnehmen kann**, etwa `a:b.txt` unter Windows, werden übersprungen. Sie stehen in
  den Fehlern der Kopie und werden nie umbenannt.
* **Harte Links und Berechtigungen.** Eine Datei mit zwei harten Links wird zweimal kopiert. Dateien im Bucket haben
  keinen Eigentümer und keine Berechtigungen; Dateien, die das Gerät herunterlädt, erhalten die Voreinstellungen des
  Ordners.
* **Die Änderungszeit bleibt erhalten**, im Feld `goog-reserved-file-mtime` des Objekts, wie bei `gcloud storage`.
* **Leere Ordner** werden zu `folder/`-Objekten im Bucket, wie die Google Cloud Console sie anlegt.
* **Ausgelassene Dateien** und die temporären Dateien `.procy-*.tmp`.

### Ein freigegebenes Laufwerk als Quelle {#a-shared-drive-as-the-source}

Eine Kopie kann ein freigegebenes Laufwerk lesen, das [auf dem Tab „Laufwerke“ des Geräts
gespeichert](/docs/remote-access/drives/#save-a-shared-drive) ist. Das Gerät erhält dann das Passwort des freigegebenen
Laufwerks, um es zu lesen. Es ist so verschlüsselt, dass nur dieses Gerät es öffnen kann, wird nur im Arbeitsspeicher
des Geräts gehalten und verworfen, wenn die Kopie gelöscht wird. Das Gerät liest die Freigabe wie das Laufwerk:
signiert, verschlüsselt, wenn der Dateiserver es anbietet, nie als Gast.

Wenn das Gerät das Passwort nicht erhalten soll, lassen Sie das Betriebssystem des Geräts die Freigabe verbinden und
kopieren sie als Ordner: `\\nas01\exports`, oder `/mnt/exports` unter Linux. Der Procy-Client muss sie unter dem Konto
lesen können, unter dem er läuft. Unter Windows ist das Local System, das eine Freigabe in einer Domäne mit dem eigenen
Konto des Computers erreicht.

## Cloud-Laufwerke {#cloud-drives}

{{< hint type=note >}}
Cloud-Laufwerke funktionieren auf Linux-Geräten (amd64 und arm64) und Windows-Geräten. Sie brauchen das Programm `procy`
neben dem Procy-Client, das die Installationsprogramme dort ablegen. Siehe [die
Geräteseite](/docs/devices/cloud-storage/#cloud-drives).
{{< /hint >}}

Öffnen Sie das Gerät und seinen Tab **Dateien → Cloud-Speicher** und klicken Sie auf **Cloud-Laufwerk hinzufügen**.

| Einstellung | Auswahl | Voreinstellung |
| --- | --- | --- |
| **Speicherort** | ein Speicherort oder gemeinsamer Speicher und ein Ordner darin | — |
| **Als Laufwerksbuchstabe** oder **In einem leeren Ordner** | Windows: ein Laufwerksbuchstabe (`Z:`) oder ein leerer Ordner; Linux: ein leerer Ordner (`/mnt/archive`) | Windows: ein freier Buchstabe (siehe unten) |
| **Schreibgeschützt** | ja oder nein | nein |
| **Lokaler Cache**, **Höchstens** | wie viel der Festplatte des Geräts der Cache belegen darf, in GiB (1.024 MiB) | 10 GiB |
| **Auf der Festplatte frei lassen** | der Cache lässt mindestens so viel Platz auf der Festplatte frei | 1 GiB |
| **Ungenutzte Dateien behalten für** | Dateien, die so lange niemand geöffnet hat, werden aus dem Cache entfernt | 7 Tage |
| **Hochladen nach** | Sekunden, die eine Datei geschlossen und unverändert sein muss, bevor sie hochgeladen wird | 5 Sekunden |
| **Ordnerinhalte aktualisieren nach** | wie lange einer Ordnerauflistung vertraut wird; Änderungen, die andere im Bucket vornehmen, erscheinen nach dieser Zeit | 60 Sekunden |
| **Für alle Benutzer des Geräts** | an: Jedes Konto des Geräts sieht das Laufwerk; aus: nur das Konto des Procy-Clients | an |

Ein Ordner wird angelegt, wenn es ihn nicht gibt. Unter Windows erhält das Laufwerk ohne Auswahl den ersten Buchstaben
ab `Z:` abwärts, den kein anderes Cloud-Laufwerk des Geräts hat. Procy kann nicht sehen, welche Buchstaben auf dem Gerät
belegt sind: Wählen Sie einen, der frei ist.

Jedes Laufwerk zeigt, ob es eingebunden ist (oder warum nicht), den belegten Cache, die Dateien, die auf das Hochladen
warten, die gesicherten Konflikte und seine letzten Fehler.

### Wie es sich verhält {#how-it-behaves}

* **Lesen.** Dateien werden stückweise gelesen, so wie Programme sie anfordern, und im Cache vorgehalten. Eine
  10-GB-Datei zu öffnen, um ihre erste Seite zu lesen, liest nur diese Seite.
* **Speichern.** Eine Datei wird zuerst im Cache gespeichert und hochgeladen, sobald sie für die Dauer von **Hochladen
  nach** geschlossen und unverändert war. Programme warten nie auf das Netzwerk.
* **Neustarts und Unterbrechungen.** Noch nicht hochgeladene Dateien bleiben im Cache, auch wenn das Gerät oder der
  Client neu startet, und werden hochgeladen, sobald der Bucket wieder erreichbar ist. Dateien im Cache können weiterhin
  gelesen werden, solange der Bucket nicht erreichbar ist.
* **Von jemand anderem geändert.** Wurde eine Datei im Bucket geändert, nachdem ein Programm auf dem Gerät sie gelesen
  hat, ersetzt das Speichern sie nicht: Es geht in eine Kopie daneben mit „conflict“ im Namen.
* **Ordner.** Ein Ordner ist ein Name, mit dem die Dateien darin beginnen, oder ein `folder/`-Objekt. So sehen auch
  Buckets richtig aus, die andere Programme geschrieben haben. Das Umbenennen einer Datei kopiert sie und löscht die
  alte. Das Umbenennen eines Ordners benennt jede Datei darin nacheinander um: Für einen Moment sehen andere einige
  Dateien unter dem einen und einige unter dem anderen Namen.
* **Speicherplatz.** Das Laufwerk zeigt den freien Speicherplatz der Festplatte des Caches. Der Bucket hat keine Größe.
* **Wer es sieht.** Unter Windows gehört das Laufwerk dem Dienst des Procy-Clients, und jedes Konto sieht es, als
  Netzlaufwerk. Unter Linux braucht **Für alle Benutzer** `user_allow_other` in `/etc/fuse.conf` oder einen Client, der
  als root läuft. Ohne das sieht nur das Konto des Clients das Laufwerk, und sein Status weist darauf hin. Dateien
  erscheinen als Eigentum des Kontos des Clients.

**Löschen** wartet, bis jede wartende Datei hochgeladen ist, bis zu 10 Minuten, und entfernt dann das Laufwerk. Im
Bucket wird nichts gelöscht. Dateien, die bis dahin nicht hochgeladen werden konnten, bleiben im Cache-Ordner des
Geräts.

### Nicht für alles {#not-for-everything}

Legen Sie Folgendes nicht auf ein Cloud-Laufwerk:

* Datenbanken, Festplatten virtueller Maschinen und Outlook-Datendateien (`.pst`);
* Dateien, die mehrere Programme oder Computer gleichzeitig schreiben. Zwei Cloud-Laufwerke auf demselben Bucket sperren Dateien nicht füreinander.

Sichern Sie diese stattdessen mit der eigenen Sicherungsfunktion des Programms.

## Die Seite „Tunnel“ {#the-tunnels-page}

Die Seite **Tunnel** zeigt auch Laufwerke und Cloud-Speicher:

* Auf der **Karte** zeigt jedes Gerät seine verbundenen Laufwerke, Cloud-Laufwerke und Kopien. Jeder Speicherort ist
  eine Wolke auf der rechten Seite, mit einer Linie zu jedem Gerät, das ihn verwendet. Die Linie bewegt sich, während
  Dateien kopiert oder hochgeladen werden, und ist rot und gestrichelt, wenn etwas Aufmerksamkeit braucht. Klicken Sie
  auf ein Gerät, um seine Laufwerke und Kopien zu sehen, mit Schaltflächen für **Laufwerk verbinden** und zum Öffnen von
  **Cloud-Speicher**.
* In der **Liste** wählen Sie **Laufwerke**, um die verbundenen Laufwerke (wer sie verbunden hat, von welchem Computer
  aus), die Cloud-Laufwerke und die Kopien nach Gerät aufzulisten. Jeder Eintrag führt zu seinem Tab. [Gemeinsamer
  Speicher](/docs/remote-access/shared-storage/#open-drives), den Personen auf ihren Computern geöffnet haben, wird
  ebenfalls aufgeführt.

## Zustände und Fehlerbehebung {#states-and-troubleshooting}

### Zustände einer Kopie {#states-of-a-copy}

| Zustand | Bedeutung |
| --- | --- |
| **Wartet auf das Gerät** | das Gerät hat die Kopie noch nicht gemeldet. Es erhält die Einstellungen, sobald es online ist |
| **Wartet** | bis zum nächsten Lauf oder bis sich das Zeitfenster öffnet |
| **Wird abgeglichen** | Gerät und Bucket werden verglichen |
| **Wird kopiert** | Dateien werden übertragen; es zeigt, wie viele und wie viel noch übrig ist |
| **Aktuell** | der letzte Lauf ist abgeschlossen |
| **Festgehalten** | siehe [Festgehalten](#held-a-run-that-would-delete-a-lot) |
| **Pausiert** | jemand hat sie pausiert |
| **Fehler** | der Lauf ist fehlgeschlagen; die Meldung sagt, warum |
| **Verweigert** | das Gerät hat sie nicht angenommen; siehe unten |

### Zustände eines Cloud-Laufwerks {#states-of-a-cloud-drive}

| Zustand | Bedeutung |
| --- | --- |
| **Eingebunden** | in Verwendung; es zeigt, wie viele Dateien auf das Hochladen warten |
| **Wird eingebunden** | startet |
| **Nicht eingebunden** | die Meldung sagt, warum |
| **Wird beendet** | lädt hoch, was wartet, bevor es entfernt wird |

Ist das Gerät offline, zeigen beide seine letzte Meldung mit deren Zeitpunkt.

### Häufige Probleme {#common-problems}

| Meldung oder Symptom | Was zu tun ist |
| --- | --- |
| „Aktualisieren Sie den Procy-Client auf NAME auf 0.44.0 oder neuer, um Cloud-Speicher zu nutzen.“ | [Aktualisieren Sie den Client](/docs/devices/client-pairing/#updating-clients). Ältere Clients funktionieren weiter; sie erhalten nur keinen Cloud-Speicher |
| Verweigert: „Von der Konfiguration dieses Geräts nicht erlaubt“ | nicht in `allowed_paths` oder `allowed_buckets`, ein geschützter Ordner, oder der Dateiempfang ist aus. Siehe [die Geräteseite](/docs/devices/cloud-storage/#what-the-device-refuses) |
| Beim Speichern heißt es, eine andere Kopie oder ein anderes Cloud-Laufwerk verwende denselben Ordner | eine andere Kopie oder ein anderes Laufwerk des Speicherorts verwendet denselben Ordner oder einen darin oder darum, und eines davon schreibt. Siehe [Ein Ordner, ein Schreiber](#one-folder-one-writer) |
| Eine Kopie eines freigegebenen Laufwerks hat angehalten: falsches Passwort | sie wartet, bis sich das gespeicherte Passwort ändert, die Kopie bearbeitet wird oder auf **Jetzt ausführen** geklickt wird |
| „Bei NAME ist der Cloud-Speicher in der Konfiguration ausgeschaltet“ | `[storage] enabled = false` in seiner `rport.conf` oder ein Fehler dort |
| Verweigert: nicht unterstützt | ein Cloud-Laufwerk auf einem Gerät, das keines betreiben kann: weder Linux noch Windows, oder kein brauchbares `procy` neben dem Client |
| Vom Server abgelehnt | der Speicherort oder das gespeicherte freigegebene Laufwerk ist weg, der Tresor ist gesperrt, oder mit dem Schlüssel lässt sich kein Token erstellen. Die Meldung sagt, was davon |
| „Der Bucket hat das Label Ihrer Organisation noch nicht“ | mit dem Google-Konto von Procy: den Label-Befehl der Website ausführen, dann neu speichern |
| Beim Speichern heißt es, der Speicherort sei nur zum Hinzufügen | nur Backups, Kopien mit „Hochladen“ und **Behalten**, Kopien mit „Herunterladen“ und schreibgeschützte Laufwerke dürfen ihn nutzen. Siehe [Speicherorte, an denen Geräte nur hinzufügen können](#add-only-locations) |
| 403 oder „permission denied“ von Google | dem Konto fehlt die Rolle auf dem Bucket. **Zugriff prüfen** zeigt, was funktioniert |
| Kann keine Dateien schreiben | nur Kopien mit „Herunterladen“ und schreibgeschützte Laufwerke funktionieren. Vergeben Sie `roles/storage.objectUser`, nicht `objectViewer` |
| Festgehalten: Der Ordner fehlt oder ist leer | verbinden Sie die Festplatte oder Freigabe wieder. **Weiter** nur, wenn er jetzt wirklich leer ist |
| Einige Dateien stehen als Fehler in der Liste | Namen, die die andere Seite nicht aufnehmen kann, oder gesperrte Dateien. Andere Dateien werden weiterhin kopiert |
| Nur das Konto des Clients sieht das Laufwerk (Linux) | fügen Sie `user_allow_other` zu `/etc/fuse.conf` hinzu |

Das Protokoll des Geräts enthält die Einzelheiten: siehe [Protokolle](/docs/devices/cloud-storage/#logs).

## Kosten {#costs}

Google stellt Ihnen den Bucket in Rechnung: Speicher, Vorgänge (jedes Auflisten, Lesen und Schreiben ist eine Anfrage)
und Daten, die das Netzwerk von Google verlassen oder Regionen überqueren. Das Hochladen zu Google ist frei von
Übertragungsgebühren, das Herunterladen auf ein Gerät nicht. Vorläufig gelöschte Dateien und alte Versionen werden als
gespeicherte Daten berechnet, solange sie aufbewahrt werden. Siehe [die Preise von
Google](https://cloud.google.com/storage/pricing).

Procy überträgt keine dieser Daten, daher kostet Cloud-Speicher auf der Seite von Procy nichts und zählt nicht zu Ihrem
[Datenverkehr](/docs/hosted/billing-and-usage/).

Kopien halten die Zahl der Anfragen an Google niedrig: Eine Kopie mit „Hochladen“ listet den Bucket einmal am Tag auf,
nicht bei jedem Lauf, und unveränderte Dateien verursachen keine Anfrage. Eine Kopie mit „Herunterladen“ oder in beide
Richtungen listet ihren Ordner im Bucket bei jedem Lauf auf, eine Anfrage pro 1.000 Dateien; wählen Sie daher für große
Kopien in beide Richtungen ein längeres **Prüfintervall**.

## Sicherheit und Datenschutz {#security-and-privacy}

* **Dateiinhalte gehen direkt zwischen Ihrem Gerät und Ihrem Google Cloud Storage-Bucket; Procy-Server erhalten sie
  nie.** Unterwegs sind sie mit HTTPS verschlüsselt.
* **Der Dienstkontoschlüssel** wird verschlüsselt im Tresor der Organisation gespeichert und nie wieder angezeigt. Er
  geht nie an ein Gerät. Der Server erstellt damit Tokens, die eine Stunde gelten und die Google auf den Bucket und den
  Ordner des Speicherorts beschränkt: schreibgeschützt für Kopien mit „Herunterladen“ und schreibgeschützte Laufwerke.
* **Das Google-Konto von Procy** braucht keinen Schlüssel. Es nutzt nur Buckets, die das Label Ihrer Organisation tragen,
  und der Server beschränkt seine Tokens auf den Bucket und den Ordner des Speicherorts, wie bei einem Schlüssel.
* **Speicherorte, an denen Geräte nur hinzufügen können,** geben Geräten Tokens, die Dateien hinzufügen und lesen, aber
  nie ändern oder löschen können, und nur im Ordner ihres eigenen Eintrags.
* **Der Speicherort ist die Sicherheitsgrenze.** Ein Gerät mit irgendeiner Kopie oder einem Cloud-Laufwerk auf einem
  Speicherort kann alles unter dem Ordner des Speicherorts lesen und schreiben, nicht nur den Ordner seiner eigenen
  Kopie oder seines eigenen Laufwerks (nur lesen, wenn es dort ausschließlich Kopien mit „Herunterladen“ und
  schreibgeschützte Laufwerke hat). Verwenden Sie einen Speicherort pro Standort oder Ordner, um Standorte zu trennen.
* **Der eigene Zugriff des Geräts** leiht den Administratoren der Organisation die Google-Identität des Geräts, für
  jeden Bucket, den das Konto des Geräts erreicht. Schränken Sie das mit `allowed_buckets` auf dem Gerät ein.
* **Geheimnisse für ein einzelnes Gerät.** Tokens und Passwörter von Freigaben sind mit einem Schlüssel verschlüsselt,
  den nur das Gerät hat (`storage.key` in seinem Datenordner). Procy-Server, die sie weiterreichen, können sie nicht
  öffnen. Das Gerät hält sie nur im Arbeitsspeicher.
* **Das Gerät entscheidet mit.** `[storage] enabled = false` in seiner `rport.conf` schaltet Cloud-Speicher aus (er ist
  standardmäßig aus, wenn Fernbefehle aus sind), und `allowed_paths` und `allowed_buckets` schränken ein, was die
  Website einrichten kann. Systemordner und die eigenen Ordner des Clients sind immer schreibgeschützt. Siehe [die
  Geräteseite](/docs/devices/cloud-storage/).
* **Wer darf.** Alle, die ein Gerät sehen können, sehen seine Kopien und Cloud-Laufwerke. Nur Administratoren fügen sie
  hinzu, ändern, starten und löschen sie. Nur Administratoren mit der Berechtigung `vault` verwalten Speicherorte. Siehe
  [Berechtigungen](/docs/hosted/permissions-model/#cloud-storage).
* **Das Audit-Protokoll** enthält jede Änderung an Speicherorten, Kopien und Laufwerken sowie jedes **Jetzt ausführen**,
  **Pause**, **Fortsetzen** und **Weiter**. Es enthält nie einen Schlüssel, ein Token oder ein Passwort.

Wie bei Befehlen und Skripten kann ein Administrator ohnehin alles auf einem Gerät ausführen. Cloud-Speicher ändert
daran nichts. Schalten Sie ihn auf Geräten aus, die niemals Dateien nach außen kopieren dürfen.

## Über die API {#through-the-api}

Die API kann alles, was die Website kann. Siehe die [API-Referenz](/docs/api/) (*Cloud Storage*):

| Endpunkt | Was er tut |
| --- | --- |
| `GET`, `POST /storage/locations`; `GET`, `PUT`, `DELETE /storage/locations/{id}` | Speicherorte |
| `POST /storage/locations/{id}/check` | den Zugriff eines Speicherorts prüfen |
| `/backups` | [Backups](/docs/devices/backups/#through-the-api) |
| `GET /storage` | jede Kopie und jedes Cloud-Laufwerk, das Sie sehen können, mit Status |
| `GET /clients/{id}/storage` | die Kopien und Cloud-Laufwerke eines Geräts und ob es sie unterstützt |
| `GET`, `POST /clients/{id}/storage/copies`; `GET`, `PUT`, `DELETE …/copies/{copy_id}` | Kopien |
| `POST …/copies/{copy_id}/run`, `/pause`, `/resume`, `/continue` | Jetzt ausführen, Pause, Fortsetzen, Weiter |
| `GET`, `POST /clients/{id}/storage/drives`; `GET`, `PUT`, `DELETE …/drives/{drive_id}` | Cloud-Laufwerke |

Eine Kopie oder ein Cloud-Laufwerk in den [gemeinsamen Speicher](/docs/remote-access/shared-storage/#through-the-api) hat die
Speicherort-ID `shared`. `GET /storage/locations` listet ihn nicht auf.

```shell
curl -s -u 'you@example.com:<api-token>' -X POST \
  https://procy.sh/api/v1/clients/<client-id>/storage/copies/<copy-id>/run
```

## Über die Befehlszeile {#from-the-command-line}

[`procy`](/docs/api-and-cli/cli/#procy-storage) 1.15.0 oder neuer:

```shell
procy storage locations          # die Speicherorte und wie Geräte sie erreichen
procy storage list               # jede Kopie und jedes Cloud-Laufwerk mit Zustand
procy storage list file-server   # die eines Geräts
procy storage run COPY           # eine Kopie jetzt starten
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # eine festgehaltene Kopie weiterlaufen lassen
```

## Selbst gehostete Server {#self-hosted-servers}

Cloud-Speicher ist standardmäßig eingeschaltet. Für Speicherorte mit einem Schlüssel braucht der Server ausgehendes
HTTPS zu Google. Siehe [Cloud-Speicher](/docs/self-hosting/fine-tuning-the-server/#cloud-storage) in den
Servereinstellungen.

Wenn Sie Cloud-Speicher auf dem Server ausschalten oder zu einem Server älter als 0.44 zurückkehren, beenden die Geräte
mit 0.44, die sich mit ihm verbinden, alle ihre Kopien und Cloud-Laufwerke, auch die, die den eigenen Zugriff des Geräts
verwenden. Nichts wird gelöscht: Die Indizes der Kopien und die Caches der Laufwerke bleiben auf den Geräten, bis er
wieder eingeschaltet ist.
