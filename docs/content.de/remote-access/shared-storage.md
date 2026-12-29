---
title: "Gemeinsamer Speicher"
weight: 8
slug: shared-storage
source_hash: 58a97f9edd53cecd1b15f7df0e499346ae9a67e9ffbb61eb2b6ba6f691d385fe
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Gemeinsamer Speicher ist neu. Personen öffnen ihn mit `procy` 1.16.0 oder neuer. Wenn Sie Procy selbst
hosten, braucht er Server 0.45.0 oder neuer. Bewahren Sie eine Sicherung wichtiger Dateien auf, und
[sagen Sie uns Bescheid](https://github.com/pohcee/procy-server/issues), wenn etwas schiefgeht.
{{< /hint >}}

Gemeinsamer Speicher ist ein Speicherplatz für die ganze Organisation. Geräte an jedem Standort kopieren Ordner hinein,
und Personen öffnen ihn als Laufwerk auf ihrem eigenen Computer, statt auf jedem Gerät ein Laufwerk zu verbinden.
Dateien vieler Standorte landen an einem Ort, bleiben erreichbar, während ein Standort offline ist, und sind eine Kopie
außerhalb des Standorts.

* **Geräte** kopieren Ordner hinein, jedes in einen eigenen Ordner, mit den [Kopien](/docs/remote-access/cloud-storage/#copies)
  des Cloud-Speichers. Ein Gerät kann ihn auch als [Cloud-Laufwerk](/docs/remote-access/cloud-storage/#cloud-drives) haben.
* **Personen** öffnen ihn als Laufwerk auf ihrem Windows- oder Linux-Computer mit [`procy mount shared`](#open-it-as-a-drive).
  Was sie lesen und ändern dürfen, legen ihre Benutzergruppen fest.

Ein Administrator richtet ihn unter **Einstellungen → Cloud-Speicher → Gemeinsamer Speicher** ein. Er ist ausgeschaltet,
bis ein Administrator ihn einschaltet. Eine Organisation hat einen gemeinsamen Speicher.

## Wohin Ihre Dateien gehen {#where-your-files-go}

```text
 sites                                     Google Cloud
┌──────────────────────────┐              ┌──────────────────────────┐
│ device ── folder / NAS   │ ── HTTPS ──▶ │ shared storage           │
└──────────────────────────┘              │ (your bucket, or         │
┌──────────────────────────┐              │  Procy storage)          │
│ your computer:           │ ◀─ direct ─▶ │                          │
│ procy mount shared (S:)  │              └──────────────────────────┘
└──────────▲───────────────┘
           │ settings, short-lived access
    ┌──────┴──────┐
    │ Procy       │  never receives file contents
    └─────────────┘
```

Dateien gehen direkt zwischen Geräten oder den Computern der Personen und Google Cloud Storage; Procy-Server erhalten
sie nie. Der Server speichert die Einstellungen und die Regeln und vergibt kurzlebigen Zugriff, den Google auf die
richtigen Ordner begrenzt. Procy verschlüsselt die Dateien nicht; Google verschlüsselt sie im Ruhezustand. Es sind
gewöhnliche Dateien, die andere Programme und Cloud-Dienste lesen können.

## Ihr eigener Bucket oder Procy-Speicher {#your-own-bucket-or-procy-storage}

Gemeinsamer Speicher liegt an einem von zwei Orten:

| Ort | Was es ist | Wer zahlt |
| --- | --- | --- |
| **Ihr eigener Bucket** | einer Ihrer [Speicherorte](/docs/remote-access/cloud-storage/#set-up-a-bucket) mit Dienstkontoschlüssel, optional ein Ordner darin | Sie zahlen Google und behalten die Kontrolle |
| **Procy-Speicher** | ein Ordner in einem Bucket, den die Betreiber des Servers betreiben, mit Größenbegrenzung, für Organisationen ohne eigenes Google Cloud | nach Verbrauch gemessen ([unten](#usage-and-costs)) |

**Ihr eigener Bucket**: Speicherorte mit dem eigenen Zugriff des Geräts können nicht verwendet werden: Die Computer der
Personen haben ihn nicht. Der Ordner darf keiner sein, den Kopien oder Cloud-Laufwerke des Speicherorts schon verwenden,
und keiner darin oder darum herum, und kein anderer Speicherort darf ihn im selben Bucket verwenden.

Das Dienstkonto des Speicherorts braucht in Google Cloud außerdem zwei Dinge, damit der Zugriff der Personen nach
15 Minuten nicht mehr funktioniert:

* die Rolle **Ersteller von Dienstkonto-Tokens** (`roles/iam.serviceAccountTokenCreator`) für sich selbst;
* die **IAM Service Account Credentials API** (`iamcredentials.googleapis.com`), eingeschaltet in seinem Projekt.

```shell
gcloud iam service-accounts add-iam-policy-binding procy-storage@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

Ohne sie können Personen das Laufwerk nicht öffnen: Die Meldung nennt, was fehlt, und Administratoren sehen es
30 Minuten lang in den Einstellungen. Kopien und Cloud-Laufwerke auf Geräten brauchen sie nicht.

Solange gemeinsamer Speicher in einem Speicherort liegt, kann dieser Speicherort nicht gelöscht werden, und sein Bucket,
sein Ordner und sein Zugriff können nicht geändert werden.

**Procy-Speicher** wird angeboten, wenn der Server ihn hat (procy.sh hat ihn). Die Betreiber von Procy können die
Dateien im Procy-Speicher lesen. Siehe [Datenschutz](#security-and-privacy).

### Procy-Speicher anfragen {#asking-for-procy-storage}

Procy-Speicher kostet die Betreiber von Procy pro Organisation. Deshalb schalten sie ihn auf procy.sh und auf anderen
Servern mit [Plattformbetreibern](/docs/self-hosting/multi-tenancy/#operator-enabled-features) für jede Organisation
ein. Bis dahin zeigt die Einstellung **Wird von den Betreibern von Procy eingeschaltet** und **Anfragen**:

1. Schalten Sie den Schalter (unten) ein, um **Speicherort** zu sehen, und klicken Sie auf **Anfragen**. Unter
   **Nachricht** können Sie schreiben, wofür Sie ihn brauchen.
2. Klicken Sie auf **Anfrage senden**. Die Betreiber erhalten eine E-Mail. Sie und die anderen Administratoren erhalten
   ihre Antwort per E-Mail.
3. Solange die Anfrage offen ist, zeigt die Einstellung, wann angefragt wurde, und **Zurückziehen**.

Wenn die Betreiber ihn einschalten, können Sie ihn wählen. Wenn sie ablehnen, wird ihre Antwort angezeigt, mit
**Erneut anfragen**. Nur Administratoren können anfragen. In der Zwischenzeit können Sie Ihren eigenen Bucket verwenden.

## Einschalten {#turn-it-on}

**Einstellungen → Cloud-Speicher → Gemeinsamer Speicher**. Nur Administratoren können ihn ändern; alle anderen sehen die
Einstellungen schreibgeschützt, mit ihrem eigenen Zugriff und ihren eigenen geöffneten Laufwerken.

1. Schalten Sie den Schalter ein (**Gemeinsamer Speicher ist eingeschaltet**).
2. **Name**: der Name, den Personen für das Laufwerk sehen. Standard: „Gemeinsamer Speicher“.
3. **Speicherort**: **Procy-Speicher** oder **Ihr eigener Bucket** mit einem **Speicherort** und optional einem
   **Ordner im Speicherort** wie `shared/`.
4. Klicken Sie auf **Speichern**.
5. Fügen Sie unter **Wer den gemeinsamen Speicher verwenden kann** Regeln hinzu (unten). Bis dahin können nur
   Administratoren ihn nutzen.

## Wer den gemeinsamen Speicher verwenden kann {#who-can-use-shared-storage}

Zugriff wird [Benutzergruppen](/docs/hosted/users/) gegeben, mit Ordnerregeln. Jede Regel besteht aus:

| Feld | Was es ist |
| --- | --- |
| **Benutzergruppe** | die Gruppe, für die die Regel gilt |
| **Ordner** | ein Ordner im gemeinsamen Speicher, etwa `reports/`; leer für **Alles**. Eine Regel gilt auch für die Ordner darin |
| **Zugriff** | **Schreibgeschützt** oder **Lesen und Schreiben** |

Klicken Sie auf **Regel hinzufügen**, füllen Sie sie aus und klicken Sie auf **Regeln speichern**.

* **Administratoren** können immer alles lesen und schreiben. Alle anderen brauchen eine Regel für eine ihrer
  Benutzergruppen. Ohne eine haben sie keinen Zugriff.
* **Eine Person in mehreren Gruppen** erhält jeden Ordner einmal, mit dem weitesten Zugriff, den eine ihrer Gruppen gibt.
  Mit `staff` **Schreibgeschützt** auf **Alles** und `finance` **Lesen und Schreiben** auf `reports/` kann eine Person in
  beiden Gruppen zum Beispiel Dateien in `reports/` ändern und alles andere nur lesen.
* **Ordner, die Personen nicht sehen dürfen, werden nicht angezeigt** auf ihrem Laufwerk.
* **Höchstens 10 Ordner pro Person.** Google begrenzt jeden Zugriff auf 10 Ordner, deshalb werden Regeln abgelehnt, die
  einer Person nach dem Zusammenfassen mehr als 10 Ordner geben würden. Die Meldung nennt die Person: Fassen Sie Regeln
  zusammen oder geben Sie einen übergeordneten Ordner frei. Ein Ordner zählt nicht, wenn er in einem anderen ihrer
  Ordner liegt, der schon gleichen oder weiteren Zugriff gibt.
* Eine Gruppe kann eine Regel pro Ordner haben, und es gibt höchstens 200 Regeln.
* Eine Regel für eine Gruppe, die es noch nicht gibt, gilt, sobald es sie gibt.

**Änderungen wirken innerhalb von 15 Minuten**, auch auf geöffneten Laufwerken: eine neue Regel, eine entfernte Regel,
eine Person, die aus einer Gruppe oder aus der Organisation entfernt wurde.

## Als Laufwerk öffnen {#open-it-as-a-drive}

{{< hint type=note >}}
`procy mount shared` funktioniert unter Linux (amd64 und arm64) und Windows, wie [`procy mount`](/docs/api-and-cli/cli/#procy-mount).
Es braucht `procy` 1.16.0 oder neuer. Unter Windows braucht es kein SSH, nur den Laufwerkstreiber WinFsp, den
der [Windows-Installer](/docs/api-and-cli/cli/#procy-mount) von `procy` mitbringt. Unter macOS meldet es, dass dort nicht
eingebunden werden kann.
{{< /hint >}}

Melden Sie sich mit [`procy login`](/docs/api-and-cli/cli/) an, dann:

```shell
procy mount shared S:                     # Windows: als Laufwerksbuchstabe
procy mount shared ~/shared               # Linux: in einem leeren Ordner
procy mount shared S: --read-only         # nichts ändern, auch wo Sie dürften
procy mount shared S: --cache-size 20GB   # mehr vom Gelesenen auf diesem Computer behalten
procy mount                               # Ihre Laufwerke, und wie Sie den gemeinsamen Speicher einbinden, wenn Sie können
procy unmount shared
```

| Option | Was sie bewirkt |
| --- | --- |
| `--read-only` | das Laufwerk ist schreibgeschützt, was auch immer Ihre Regeln erlauben |
| `--cache-size SIZE` | wie viel von dem, was nur gelesen wurde, auf diesem Computer behalten wird, etwa `20GB`. Standard: 10 GiB |
| `--at-login` | bindet es bei jeder Anmeldung an diesem Computer wieder ein |

`procy mount` ohne Argumente listet Ihre Laufwerke auf und, wenn der gemeinsame Speicher hier eingebunden werden kann und
es nicht ist, wie.

Das Laufwerk funktioniert wie ein [Cloud-Laufwerk](/docs/remote-access/cloud-storage/#how-it-behaves):

* **Speichern.** Eine Datei wird zuerst auf Ihrem Computer gespeichert und einige Sekunden nach dem Speichern im
  gemeinsamen Speicher. Programme warten nie auf das Netzwerk.
* **Lesen.** Dateien werden in Stücken gelesen, so wie Programme sie anfordern, und in einem Cache auf Ihrem Computer
  behalten.
* **Von jemand anderem geändert.** Wurde eine Datei im gemeinsamen Speicher geändert, nachdem Sie sie geöffnet haben,
  ersetzt Ihr Speichern sie nicht: Es geht in eine Kopie daneben mit „conflict“ im Namen.
* **Schreibgeschützte Ordner.** In einem Ordner, den Sie nur lesen dürfen, können Programme nicht speichern: Das System
  meldet den Ordner als schreibgeschützt. Ein Speichern, das auf das Hochladen wartete, als Ihr Zugriff kleiner wurde,
  bleibt auf Ihrem Computer, und `procy mounts` zeigt es mit „Read only: your access to shared storage lets you read
  this folder, not change it.“
* **Unterbrechungen.** Dateien, die noch nicht im gemeinsamen Speicher gespeichert sind, bleiben auf Ihrem Computer, auch
  nach einem Neustart, und werden gespeichert, wenn er wieder erreichbar ist.

Legen Sie keine Datenbanken, Festplatten virtueller Maschinen oder Dateien, die mehrere Personen gleichzeitig schreiben,
darauf ab: Zwei Laufwerke sperren Dateien nicht füreinander. Siehe
[Nicht für alles](/docs/remote-access/cloud-storage/#not-for-everything).

### Der Zugriff wird alle 15 Minuten geprüft {#access-is-checked-every-15-minutes}

Ihr Computer erhält vom Procy-Server Zugriff, den Google auf Ihre Ordner begrenzt: schreibgeschützt, wo Sie nur lesen
dürfen. `procy` fordert mindestens alle 15 Minuten neuen Zugriff an. Wenn also eine Regel entfernt wird oder ein
Administrator Sie trennt, wirkt das innerhalb von 15 Minuten:

* **Weniger Zugriff:** Speichern in einem Ordner, den Sie nicht mehr ändern dürfen, schlägt als schreibgeschützt fehl,
  und Ordner, die Sie nicht mehr sehen dürfen, sind weg.
* **Kein Zugriff:** Das Laufwerk meldet „You have no access to shared storage“ und hält an.
* **Mehr als 10 Ordner:** Ändern sich Ihre Gruppen so, dass Sie mehr als 10 Ordner bekämen, erhält das Laufwerk keinen
  weiteren Zugriff, bis ein Administrator die Regeln korrigiert.
* **Ausgeschaltet oder nicht nutzbar:** Das Laufwerk meldet „Shared storage can't be used:“ und den Grund des Servers und
  hält an.
* **Von einem Administrator getrennt:** Das Laufwerk meldet „An administrator ended this session of shared storage.“
  und wird ausgehängt.
* **Von einem Administrator verlegt:** Das Laufwerk meldet „An administrator moved shared storage to another place.
  Mount it again: procy mount shared“.

In jedem Fall bleibt, was Sie gespeichert haben und noch nicht im gemeinsamen Speicher gespeichert werden konnte, auf
Ihrem Computer, im Ordner von `procy` für das Laufwerk. `procy` sagt, wie viele Dateien und wo, und speichert sie, wenn
Sie den gemeinsamen Speicher wieder einbinden. Nichts geht stillschweigend verloren.

## Geöffnete Laufwerke {#open-drives}

Die Website zeigt, wer den gemeinsamen Speicher geöffnet hat:

* **Einstellungen → Cloud-Speicher → Gemeinsamer Speicher**, unter **Geöffnete Laufwerke**: wer, auf welchem Computer
  und ob schreibgeschützt. Administratoren sehen die aller Personen; andere sehen **Ihre geöffneten Laufwerke**.
* **Tunnel**, in der Liste unter **Laufwerke**: Jedes geöffnete Laufwerk ist eine Zeile **Gemeinsamer Speicher** mit
  dem Computer der Person, **Auf einem Computer geöffnet** oder **Auf einem Computer geöffnet, schreibgeschützt**. Auf
  der Karte ist der gemeinsame Speicher die Cloud der Geräte, die hineinkopieren oder ihn als Cloud-Laufwerk haben;
  Laufwerke auf den Computern von Personen stehen nur in der Liste.

Administratoren können ein Laufwerk **Trennen**. Das Laufwerk wird innerhalb von 15 Minuten geschlossen; noch nicht
gespeicherte Dateien bleiben auf diesem Computer. Ein Laufwerk, von dem 30 Minuten lang nichts kam (sein Computer schläft
vielleicht oder ist aus), wird als **Seit einer Weile nicht gemeldet** angezeigt. Es bleibt bis zu 7 Tage aufgeführt,
da sein Computer damit zurückkommen kann, sodass Administratoren es in der Zwischenzeit noch trennen können.

## Kopien und Cloud-Laufwerke auf Geräten {#copies-and-cloud-drives-on-devices}

Geräte kopieren mit den Kopien des Cloud-Speichers in den gemeinsamen Speicher. Öffnen Sie das Gerät und seinen Tab
**Dateien → Cloud-Speicher**, klicken Sie auf **Kopie hinzufügen** und wählen Sie unter **Nach** den gemeinsamen Speicher (er hat
den Namen, den Sie ihm gegeben haben). Sein Ordner ist standardmäßig `devices/<Gerätename>/<letzter Teil des Ordners>/`,
sodass jedes Gerät in einen eigenen Ordner kopiert. Jede Richtung funktioniert: Hochladen, Herunterladen und Beide
Richtungen. Ein Gerät kann den gemeinsamen Speicher oder einen Ordner darin auch als **Cloud-Laufwerk** haben.

* **Nur Administratoren** fügen Kopien und Cloud-Laufwerke hinzu, wie bei jedem Speicherort. Sie lesen und schreiben den
  ganzen gemeinsamen Speicher, daher ist keine Regel nötig.
* **Ein Gerät erreicht im gemeinsamen Speicher nur die Ordner seiner eigenen Kopien und Cloud-Laufwerke**, nicht den
  Rest. Das ist strenger als in Ihren anderen Speicherorten, wo ein Gerät den ganzen Speicherort erreicht.
* **Höchstens 10 Ordner pro Zugriff.** Ein Gerät erhält einen Zugriff für die Ordner, die es nur liest, und einen für
  die Ordner, in die es schreibt. Hätte einer davon mehr als 10 Ordner, umfasst er stattdessen den einen Ordner, der sie
  alle enthält, etwa `devices/<Gerätename>/`.
* **Sie folgen dem gemeinsamen Speicher.** Kopien und Laufwerke zeigen auf den gemeinsamen Speicher, nicht auf einen
  Bucket: Wenn ein Administrator ihn verlegt, verwenden sie den neuen Ort.
* Geräte brauchen den Procy-Client 0.44.0 oder neuer, wie für Cloud-Speicher. Ein Gerät mit `allowed_buckets` in seinen
  [Einstellungen](/docs/devices/cloud-storage/#the-settings) muss den Bucket des gemeinsamen Speichers erlauben.

## Die Größenbegrenzung (Procy-Speicher) {#the-size-limit-procy-storage}

Im Procy-Speicher hat jede Organisation eine Größenbegrenzung: 10 GB, sofern die Betreiber keine andere festlegen.
**Einstellungen → Cloud-Speicher → Gemeinsamer Speicher** zeigt, wie viel davon belegt ist.

* **Administratoren erhalten eine E-Mail**, wenn 80 % belegt sind und wenn er voll ist.
* **Wenn er voll ist**, können Personen und Geräte weiter lesen und Dateien löschen, um Platz zu schaffen, aber nichts
  Neues kann geschrieben werden, bis Dateien gelöscht werden oder die Betreiber die Begrenzung erhöhen. Neues Speichern
  auf einem Laufwerk schlägt fehl wie auf einer vollen Festplatte. Speichervorgänge, die schon warteten, bleiben auf dem
  Computer, `procy mounts` zeigt sie mit „Shared storage is full“, und sie werden gespeichert, wenn wieder Platz ist.
  Kopien, die hochladen, warten bei neuen und geänderten Dateien mit „Der Procy-Speicher ist voll, daher wartet diese
  Kopie.“, geben Löschungen weiter und starten von selbst wieder, sobald Platz ist. Herunterladende Kopien laufen
  weiter.
* **Die Begrenzung ist weich.** Dateien gehen direkt zu Google, daher erfährt Procy erst danach, wie viel geschrieben
  wurde. Was Laufwerke auf den Computern von Personen und die Kopien und Cloud-Laufwerke der Geräte als geschrieben
  melden, zählt sofort zur Begrenzung, innerhalb von Minuten; die stündliche Zählung des Ordners korrigiert es dann.
  Eine Organisation kann ihre Begrenzung daher etwas überschreiten, bevor das Schreiben anhält.
* Nur die vorhandenen Dateien zählen; gelöschte Dateien, die noch wiederhergestellt werden können, nicht.

Neues Schreiben verweigern procy 1.16.1 und neuer sowie Procy-Clients 0.45.0 und neuer, die weiterhin löschen. Ältere
erhalten nur Lesezugriff, solange er voll ist: Sie können auch nicht löschen, und ihre hochladenden Kopien zeigen
Fehler, bis wieder Platz ist.

Ihr eigener Bucket hat in Procy keine Begrenzung, und Procy zählt ihn nicht: Google stellt ihn Ihnen in Rechnung.

## Gelöschte Dateien wiederherstellen {#restore-deleted-files}

Eine gelöschte oder überschriebene Datei kann wiederhergestellt werden, solange der Bucket sie aufbewahrt. Im
Procy-Speicher sind das 7 Tage (auf einem selbst gehosteten Server so lange, wie dessen Betreiber festlegen). In Ihrem
eigenen Bucket ist es so lange, wie seine Einstellung für
[vorläufiges Löschen](/docs/remote-access/cloud-storage/#2-keep-deleted-files-for-a-while) sagt.

Administratoren: **Einstellungen → Cloud-Speicher → Gemeinsamer Speicher → Kürzlich gelöscht**, **Gelöschte Dateien
anzeigen**. Geben Sie einen **Ordner** ein, um nur diesen Ordner zu sehen. Jede Datei zeigt ihre Größe, wann sie
gelöscht wurde und wie viele Tage sie noch wiederhergestellt werden kann. Klicken Sie auf **Wiederherstellen**: Die
Datei kommt unter ihrem Namen zurück. Eine Datei, die jetzt diesen Namen hat, wird nie ersetzt: Die Wiederherstellung
wird mit „A file with this name exists now: rename or delete it first.“ abgelehnt. Dasselbe passiert, wenn Sie eine
Datei wiederherstellen, die schon wiederhergestellt wurde.

In Ihrem eigenen Bucket braucht der Schlüssel des Speicherorts die Berechtigungen `storage.objects.list` und
`storage.objects.restore`. Die Rolle `roles/storage.objectUser` aus dem
[Einrichten eines Buckets](/docs/remote-access/cloud-storage/#3-give-access) hat beide.

## Den Speicherort ändern {#change-where-it-lives}

Wählen Sie einen anderen Ort und klicken Sie auf **Speichern**. **Gemeinsamen Speicher verlegen?** sagt, was passiert:

* **Es werden keine Dateien verschoben.** Der neue Ort beginnt leer, sofern er nicht schon Dateien enthält. Kopieren Sie
  Dateien selbst hinüber, wenn Sie sie dort brauchen.
* **Kopien** beginnen am neuen Ort neu, als neue Kopien. Kopien mit **Spiegeln** und **Beide Richtungen** halten an und
  fragen, bevor sie etwas löschen (sie werden mit einem neuen Index
  [festgehalten](/docs/remote-access/cloud-storage/#held-a-run-that-would-delete-a-lot)).
* **Cloud-Laufwerke auf Geräten** verwenden den neuen Ort ab ihrem nächsten Zugriff.
* **Geöffnete Laufwerke auf den Computern von Personen** halten innerhalb von 15 Minuten an und bitten darum, neu
  eingebunden zu werden.
* **Beim Verlassen des Procy-Speichers** werden seine Dateien nach 30 Tagen gelöscht, sofern Sie den Procy-Speicher nicht
  vorher wieder wählen.

Klicken Sie auf **Verlegen**, um fortzufahren.

## Ausschalten {#turn-it-off}

Schalten Sie den Schalter aus und klicken Sie auf **Speichern**. Laufwerke und Kopien verlieren den Zugriff. Dateien in
Ihrem eigenen Bucket bleiben. Im Procy-Speicher fragt zuerst **Gemeinsamen Speicher ausschalten?**: Seine Dateien werden
nach 30 Tagen gelöscht, sofern Sie ihn nicht vorher wieder einschalten.

Die Einstellungen zeigen das Datum, an dem die Dateien im Procy-Speicher gelöscht werden, auch wenn der Ordner leer ist.
Ein Ordner wird nie gelöscht, solange die Organisation den Procy-Speicher verwendet: solange der gemeinsame Speicher darin
eingeschaltet ist und die Betreiber von Procy ihn für die Organisation eingeschaltet haben. Kann die Löschung in dem
Moment, in dem Sie den gemeinsamen Speicher verlegen oder ausschalten, nicht geplant werden, wird Ihre Änderung trotzdem
gespeichert, und die Löschung wird innerhalb einer Stunde geplant.

## Wenn die Organisation gelöscht wird {#when-the-organization-is-deleted}

Wenn die Organisation [gelöscht](/docs/hosted/organizations/#delete-your-organization) wird, werden ihre Dateien im
Procy-Speicher 30 Tage danach gelöscht. Procy leert nie Ihren eigenen Bucket: Seine Dateien bleiben Ihre.

Die Betreiber können den Procy-Speicher für eine Organisation auch ausschalten. Die Administratoren erhalten eine
E-Mail, Personen und Geräte erreichen die Dateien nicht mehr, und die Dateien werden nach 30 Tagen gelöscht, sofern der
Procy-Speicher nicht vorher wieder eingeschaltet wird.

## Sicherheit und Datenschutz {#security-and-privacy}

* **Dateiinhalte gehen direkt zwischen Geräten oder den Computern der Personen und Google Cloud Storage; Procy-Server
  erhalten sie nie.** Unterwegs sind sie mit HTTPS verschlüsselt.
* **Google begrenzt den Zugriff.** Die Computer der Personen und die Geräte erhalten Zugriffstokens, die Google auf die
  Ordner begrenzt, die sie nutzen dürfen, und auf Lesen, wo sie nur lesen dürfen. Die Tokens der Personen
  funktionieren nach 15 Minuten nicht mehr, auch wenn sie vom Computer kopiert wurden, daher wirkt eine entfernte Regel
  oder ein Trennen innerhalb von 15 Minuten. Die Tokens der Geräte gelten bis zu einer Stunde, wie für ihre anderen
  Kopien; der Server schickt ihnen neue.
* **Procy-Speicher.** Dateien im Procy-Speicher liegen in Google Cloud Storage in den Vereinigten Staaten, werden nicht
  von Procy verschlüsselt (Google verschlüsselt sie im Ruhezustand), können von den Betreibern von Procy gelesen werden,
  werden nie für etwas anderes verwendet, können 7 Tage nach dem Löschen wiederhergestellt werden und werden 30 Tage
  gelöscht, nachdem Ihre Organisation gelöscht wurde oder den Procy-Speicher ausschaltet. Den gemeinsamen Speicher aus
  dem Procy-Speicher wegzuverlegen zählt als Ausschalten. Procy zählt aus den eigenen Zugriffsprotokollen des Buckets,
  wie viel jede Organisation speichert und herunterlädt. Auf einem selbst gehosteten Server liegt der Bucket dort, wo
  dessen Betreiber ihn ablegen. Wenn der Procy-Speicher einen Fehler hat, erhalten Personen, Geräte und Administratoren
  eine allgemeine Meldung, etwa „Procy storage can't make your token at the moment; try again shortly“. Die Einzelheiten,
  die das Konto der Betreiber nennen oder die Meldung von Google enthalten können, gehen nur ins Protokoll des Servers.
* **Ihr eigener Bucket.** Sein Schlüssel wird verschlüsselt im [Tresor](/docs/automation/vault/) der Organisation
  aufbewahrt und gelangt nie auf ein Gerät oder einen Computer. Procy löscht nie Ihre Dateien darin, auch nicht, wenn der
  gemeinsame Speicher ausgeschaltet oder die Organisation gelöscht wird.
* **Wer darf.** Administratoren richten den gemeinsamen Speicher, seine Regeln und seine Kopien ein, stellen Dateien
  wieder her und trennen Laufwerke. Alle anderen erhalten nur, was die Regeln ihrer Gruppen geben. Siehe
  [Berechtigungen](/docs/hosted/permissions-model/#shared-storage).
* **Das Audit-Protokoll** enthält jede Änderung der Einstellungen und der Regeln, jedes geöffnete, geschlossene oder
  getrennte Laufwerk, jedes Wiederherstellen und wann das Löschen des Procy-Speichers geplant, abgebrochen und ausgeführt
  wurde. Es enthält nie ein Token oder einen Schlüssel.

## Nutzung und Kosten {#usage-and-costs}

Im Procy-Speicher misst Procy pro Organisation den höchsten Stand an einem Tag, die heruntergeladenen Bytes und die
Anfragen. Sie stehen auf der [Seite Nutzung](/docs/hosted/billing-and-usage/#the-usage-page). Ihr eigener Bucket wird
nicht gezählt: Google stellt ihn Ihnen in Rechnung, wie beim [Cloud-Speicher](/docs/remote-access/cloud-storage/#costs).
Gemeinsamer Speicher leitet keine Daten durch Procy und zählt daher nicht zu Ihrem Datentransfer.

## Über die API {#through-the-api}

Siehe die [API-Referenz](/docs/api/) (*Shared Storage* und *Features*):

| Endpunkt | Was er tut |
| --- | --- |
| `GET`, `PUT /shared-storage` | die Einstellungen; `GET` sagt auch, was der Aufrufer tun darf |
| `GET`, `PUT /shared-storage/rules` | die Regeln |
| `GET`, `POST /shared-storage/sessions`; `PUT`, `DELETE /shared-storage/sessions/{id}` | geöffnete Laufwerke; das `DELETE` eines Administrators trennt eines |
| `POST /shared-storage/token` | kurzlebiger Zugriff für ein geöffnetes Laufwerk (was `procy` verwendet) |
| `GET /shared-storage/deleted`; `POST /shared-storage/deleted/restore` | kürzlich gelöschte Dateien und das Wiederherstellen einer Datei |
| `GET /features`; `POST`, `DELETE /features/{key}/requests` | Funktionen, die die Betreiber einschalten, und das Anfragen einer davon |

Kopien und Cloud-Laufwerke in den gemeinsamen Speicher verwenden die Speicherort-ID `shared` in der
[Cloud-Speicher-API](/docs/remote-access/cloud-storage/#through-the-api).

## Selbst gehostete Server {#self-hosted-servers}

Gemeinsamer Speicher in den eigenen Buckets Ihrer Organisationen braucht
[Cloud-Speicher](/docs/self-hosting/fine-tuning-the-server/#cloud-storage), und der Server muss
`iamcredentials.googleapis.com` erreichen. Um Procy-Speicher anzubieten, betreiben Sie einen Bucket dafür: siehe
[Procy-Speicher](/docs/self-hosting/fine-tuning-the-server/#procy-storage). Setzen Sie dort `procy_token_account`, damit
die Tokens der Personen nach 15 Minuten nicht mehr funktionieren. Auf einem Server mit
Plattformbetreibern schalten diese den Procy-Speicher pro Organisation ein; siehe
[Funktionen, die Betreiber einschalten](/docs/self-hosting/multi-tenancy/#operator-enabled-features). Ein Server ohne
Betreiber bietet ihn jeder Organisation an.
