---
title: "Den Server feinabstimmen"
weight: 110
slug: fine-tuning-the-server
source_hash: 206e4e39099d0489a783f5d95ddea898e4f5030d3c42a496ef00332037e96784
---
{{< toc >}}

Einstellungen eines selbst gehosteten Servers: wie viele Clients sich nach einem Neustart gleichzeitig neu verbinden
(`max_concurrent_ssh_handshakes`), wie viel an [öffentlichen Ports](#public-ports) seine Organisationen erlauben dürfen,
[Tunnel zwischen Geräten](#tunnels-between-devices) und [Cloud-Speicher](#cloud-storage).

## Clients, die sich neu verbinden {#reconnecting-clients}

Stimmen Sie einen Server mit vielen Clients so ab, dass sich alle nach einem Neustart schnell neu verbinden. Die
Einstellung ist `max_concurrent_ssh_handshakes` im Abschnitt `[server]` von `rportd.conf`.

### Was sie bewirkt {#what-it-does}

Kommt der Server nach einer Ausfallzeit zurück, versuchen alle Clients gleichzeitig, sich neu zu verbinden (die
„Thundering Herd“). Jede Verbindung beginnt mit einem SSH-Handshake, der CPU-Zeit kostet. Laufen zu viele Handshakes
gleichzeitig, werden alle langsamer, laufen in Timeouts und beginnen von vorn.

`max_concurrent_ssh_handshakes` begrenzt, wie viele Handshakes gleichzeitig laufen; die anderen warten in einer
Warteschlange. Der Standard ist die Hälfte der Anzahl der CPU-Kerne (mindestens 1). `rportd` protokolliert eine Warnung,
wenn Sie den Wert auf mehr als das Doppelte der Kernzahl setzen.

```text
[server]
  ## Defaults to half the number of CPU cores.
  #max_concurrent_ssh_handshakes = 4
```

### Fragen {#questions}

#### Kann ich die Grenze aufheben? {#can-i-remove-the-limit}

Nein. Ohne Obergrenze wird der Server genau dann überlastet, wenn er seine Ressourcen am dringendsten braucht: bei massenhaften Neuverbindungen.

#### Was passiert, wenn ich den Wert erhöhe? {#what-happens-if-i-raise-it}

Mehr Handshakes laufen gleichzeitig. Das hilft nur, wenn der Server die CPU hat, sie abzuschließen, bevor bei den
Clients Timeouts eintreten. Auf einem Rechner mit 2 langsamen Kernen konkurrieren 100 Handshakes um CPU-Zeit, alle
laufen in Timeouts, und kein Client wird verbunden. Auf einem Rechner mit 256 Kernen wären 100 ein vorsichtiger Wert.

#### Was passiert, wenn ich den Wert zu niedrig setze? {#what-happens-if-i-set-it-too-low}

Clients reihen sich ein und warten länger, und lange Wartezeiten werden zu Timeouts auf Client-Seite. Clients versuchen
es mit wachsendem Abstand erneut (bis zu ihrem `max_retry_interval`), sodass jeder Timeout den nächsten Versuch
verzögert und es länger dauert, bis alle Clients zurück sind.

#### Wie sollte ich den Wert abstimmen? {#how-should-i-tune-it}

* **Beginnen Sie mit dem Standard.** Meist ist die CPU die Grenze, und die Hälfte der Kernzahl hat die stabilsten Ergebnisse geliefert.
* **Dimensionieren Sie den Server** für die Spitze nach einer Ausfallzeit: CPU, Arbeitsspeicher und Netzwerk.
* **Messen Sie** die CPU-Auslastung, die Bandbreite und wie lange es nach einem Neustart dauert, bis alle Clients zurück
  sind, und passen Sie den Wert dann in kleinen Schritten an.

### Weitere Empfehlungen {#further-recommendations}

* **Planen Sie Ausfallzeiten.** Halten Sie Neustarts kurz und meiden Sie Stoßzeiten.
* **Überwachen Sie** CPU, Bandbreite und den Anteil erfolgreicher Verbindungen, besonders direkt nach einem Neustart.
* **Testen Sie** Neuverbindungsstürme in einer Testumgebung, bevor Sie den Wert in der Produktion ändern.
* **Verteilen Sie die Last.** Mit [mehreren Knoten auf Postgres](/docs/self-hosting/postgres/#run-several-nodes) und
  Peer-Aufrufen nehmen beliebig viele Knoten Clients an, und die Einstellung gilt für jeden einzelnen.

## Öffentliche Ports {#public-ports}

Jede Organisation wählt, ob sie öffentliche Ports hat: **Aus**, **Mit IP-Liste** oder **Für alle offen** (siehe
[Organisationen](/docs/hosted/organizations/#public-ports)). Ein Server mit einer Organisation auf SQLite hat dieselbe
Einstellung auf seiner Seite „Organisation“. In `rportd.conf` legen Sie fest, was eine Organisation höchstens wählen
darf und womit eine neue beginnt:

```toml
[public_ports]
  ## The most an organization may choose: "open" (default), "list" or "off".
  #max = "open"
  ## What a new organization starts with: "open" (default), "list" or "off". At most max.
  #new_organizations = "open"
```

* **`max`** begrenzt, was eine Organisation wählen darf. Eine Organisation bekommt das Niedrigere aus ihrer eigenen Wahl
  und `max`. Ihre eigene Wahl bleibt gespeichert, sodass ein erneutes Anheben von `max` sie zurückgibt; bis dahin sagt
  die Seite „Organisation“, dass der Server weniger erlaubt, und die höheren Optionen können nicht gewählt werden. Eine
  Wahl über `max` wird mit `ERR_CODE_PUBLIC_PORTS_ABOVE_MAX` abgelehnt.
* **`new_organizations`** ist das, womit eine Organisation bei ihrer Erstellung beginnt: durch `rportd org add`, die
  Registrierung oder die Betreiberkonsole sowie die Organisation `default` einer neuen SQLite-Datenbank. Vorerst ist es
  `open`. `rportd` startet nicht mit einem Wert, den es nicht kennt, oder mit einem `new_organizations` über `max`.
* **Ein Update ändert nichts.** Jede Organisation, die vor Einführung dieser Einstellung bestand, steht auf „Für alle
  offen“, auf SQLite und auf Postgres, bis ihre Administratoren das ändern.
* **Das Senken von `max` schließt, was es nicht mehr erlaubt.** Beim Start, nachdem seine Geräte zurück sind, schließt
  jeder Server die Tunnel, die die Einstellung ihrer Organisation und `max` nicht mehr erlauben, samt ihren offenen
  Verbindungen. Die eigenen Tunnel eines Geräts (`remotes`) und die Tunnel, die es bei der Neuverbindung zurückbekommt,
  werden beim Öffnen geprüft.

Setzen Sie in einem Cluster auf jedem Knoten dasselbe `max`: Jeder Knoten prüft die Tunnel der Geräte, die er hält. Eine
Änderung der Einstellung einer Organisation erreicht jeden Knoten innerhalb von Sekunden. Solange ein Knoten ein älteres
Release ausführt, wird das Senken der Einstellung mit `ERR_CODE_PUBLIC_PORTS_NODES_UPDATING` abgelehnt ("Try again when
the update is finished."); das Anheben funktioniert.

Kann ein Knoten die Einstellung einer Organisation nicht lesen, zum Beispiel während Postgres ausgefallen ist, öffnet er
für sie keinen neuen öffentlichen Port (`ERR_CODE_PUBLIC_PORTS_UNKNOWN`) und schließt keinen offenen. Geräte verbinden
sich weiterhin.

## Tunnel zwischen Geräten {#tunnels-between-devices}

{{< anchor "local-doors" >}}

[Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/) (Beta, ab Version 0.33.0) lassen einen Rechner
in einem Netzwerk einen Dienst hinter einem anderen Gerät erreichen. Ab Version 0.34.0 sind sie eingeschaltet; davor
brauchten sie `enabled = true`. `rportd.conf` nennt sie doors. Um sie auszuschalten, setzen Sie Folgendes und starten
`rportd` neu:

```toml
[doors]
  enabled = false
```

Die anderen Einstellungen sind ihre Grenzen. Dies sind die Standardwerte:

```toml
[doors]
  ## How many connections one tunnel may have open at once
  #max_connections = 100
  ## How many new connections one tunnel takes per second, and in a burst
  #new_per_second = 20
  #burst = 100
  ## How many tunnels one entry device may have
  #max_per_client = 50
  ## The most time to set up a connection
  #setup_timeout = '30s'
```

* Alle müssen größer als 0 sein. Mit `enabled = true` in der Datei startet `rportd` andernfalls nicht. Ohne diese Zeile
  sind Tunnel zwischen Geräten dann ausgeschaltet, und das Protokoll nennt den Grund.
* Die Grenzen gelten für jeden Tunnel, nicht für den ganzen Server.
* Eingeschaltet zu sein öffnet für sich genommen nichts. Ein Administrator muss jeden Tunnel anlegen.
* Tunnel zwischen Geräten verwenden keinen Port auf dem Server.
* Ausgeschaltet lehnt der Server ihre Verbindungen ab, und die API `/doors` antwortet mit `404`. Die angelegten Tunnel bleiben erhalten.

Verwenden Sie in einem Cluster auf jedem Knoten dieselben Einstellungen.

## Direkte Verbindungen {#direct-connections}

Für [direkte Verbindungen](/docs/devices/direct-connections/) (ab Version 0.52.0) nennen Sie STUN-Server unter `[direct]`; dieser
Server kann selbst einer sein. Siehe [Auf Ihrem eigenen Server](/docs/devices/direct-connections/#on-your-own-server).

## Cloud-Speicher {#cloud-storage}

[Cloud-Speicher](/docs/remote-access/cloud-storage/) (Beta, ab Version 0.44.0) ist standardmäßig eingeschaltet. Dateiinhalte
gehen direkt zwischen den Geräten und Google; der Server speichert die Einstellungen, sendet jedem Gerät kurzlebige Tokens und
zeigt an, was die Geräte melden. In `rportd.conf` heißt der Abschnitt `[cloud_storage]`, weil `[storage]` der Ort ist, an dem
der Server seine eigenen Daten ablegt. Um ihn auszuschalten, setzen Sie Folgendes und starten `rportd` neu:

```toml
[cloud_storage]
  enabled = false
```

Die übrigen Einstellungen mit ihren Voreinstellungen:

```toml
[cloud_storage]
  ## The longest a device may use a token before it must ask for a new one: from 10 minutes to 1 hour
  #token_lifetime = '1h'
  ## How often each device with copies or cloud drives is sent its settings again, with fresh tokens.
  ## Must be shorter than token_lifetime.
  #push_interval = '30m'
  ## How long the last status of a copy or cloud drive that nothing was heard of is kept
  #status_retention = '720h'
```

* **Ausgeschaltet** antworten die APIs `/storage` und `/clients/{id}/storage` mit `404`, Geräte erhalten nichts, und die
  Website blendet Cloud-Speicher aus. Speicherorte, Kopien und Laufwerke bleiben erhalten. Geräte mit 0.44 beenden alle ihre
  Kopien und Cloud-Laufwerke, wenn sie sich mit dem neu gestarteten Server verbinden, auch die, die den eigenen
  Google-Zugriff des Geräts verwenden. Nichts wird gelöscht: Die Geräte behalten die Indizes der Kopien und die Caches der
  Laufwerke und starten wieder, wenn er eingeschaltet wird.
* **Ausgehender Zugriff.** Für Speicherorte mit einem Dienstkontoschlüssel meldet sich der Server bei
  `oauth2.googleapis.com` an und beschränkt jedes Token bei `sts.googleapis.com`. **Zugriff prüfen** erreicht außerdem
  `storage.googleapis.com`. Für die Tokens der Personen im [gemeinsamen Speicher](/docs/remote-access/shared-storage/)
  erreicht er außerdem `iamcredentials.googleapis.com`. Alles über TCP 443; der Server verwendet die Umgebungsvariable
  `HTTPS_PROXY`, wenn sie gesetzt ist. Speicherorte mit eigenem Zugriff des Geräts brauchen nichts davon.
* **Der Tresor.** Schlüssel werden im [Tresor](/docs/automation/vault/) der Organisation gespeichert. Er muss entsperrt sein,
  um einen Schlüssel hinzuzufügen oder zu ersetzen und um Tokens zu erstellen.
* **Postgres.** `rportd migrate` fügt die Tabellen für Cloud-Speicher hinzu (Migration 2600) und erteilt der Geräterolle die
  Rechte auf die zwei Funktionen, über die Geräteprozesse speichern, was Geräte melden. Bis dahin speichern Geräteprozesse
  keinen Status, und Geräte erhalten ihre Einstellungen nur von den API-Prozessen. Knoten mit 0.43 neben 0.44 brauchen nichts,
  und 0.43 funktioniert auf der Datenbank von 0.44 (Geräte, die sich mit 0.43 verbinden, beenden ihre Kopien und
  Cloud-Laufwerke, wie wenn Cloud-Speicher ausgeschaltet ist). Siehe [Postgres](/docs/self-hosting/postgres/#upgrades).
* **Ein Cluster.** Verwenden Sie auf jedem Knoten dieselben `[cloud_storage]`-Einstellungen. Nur API-Prozesse, die den Tresor
  haben, erstellen Tokens; Geräteprozesse reichen sie verschlüsselt weiter und können sie nicht lesen.

Geräte brauchen Version 0.44.0 oder neuer des Clients. Ältere Clients erhalten nichts Neues und merken keinen Unterschied.

### Procy-Speicher {#procy-storage}

[Gemeinsamer Speicher](/docs/remote-access/shared-storage/) liegt im eigenen Bucket einer Organisation, was nichts
weiter braucht, oder im **Procy-Speicher**: einem Bucket, den Sie als Betreiber des Servers für Organisationen ohne
eigenes Google-Cloud-Konto betreiben. Jede Organisation erhält darin einen Ordner, mit einer Größenbegrenzung. Dateien
gehen direkt zwischen Geräten oder den Computern der Personen und Google, mit kurzlebigen Tokens, die der Server auf den
Ordner der Organisation begrenzt (und bei Personen auf die Ordner, die ihre Regeln geben). Ab Server 0.45.0; ohne
`procy_bucket` wird Procy-Speicher nicht angeboten.

```toml
[cloud_storage]
  ## The bucket of Procy storage. Default: '' (not offered)
  #procy_bucket = 'example-procy-storage'
  ## The folder of the organizations' folders: each gets <procy_prefix><organization id>/. Default: 'orgs/'
  #procy_prefix = 'orgs/'
  ## An organization's size limit unless an operator sets another (GB = 10^9 bytes, GiB = 2^30). Default: '10GB'
  #procy_default_limit = '10GB'
  ## The bucket Google writes procy_bucket's usage logs to, for each organization's downloads and requests.
  ## Default: '' (only the bytes stored are counted)
  #procy_usage_logs_bucket = 'example-procy-storage-logs'
  ## A Google credentials file of an account that can manage procy_bucket. Default: '' (the application default
  ## credentials: on Google Cloud, the machine's service account)
  #procy_credentials = ''
  ## The service account people's tokens are made of, so that a token copied off a computer stops working after
  ## 15 minutes. Default: '' (people's tokens are made of the server's own token and work up to an hour)
  #procy_token_account = 'procy-storage-tokens@example-project.iam.gserviceaccount.com'
```

Richten Sie die Buckets einmal mit dem Befehl [`gcloud`](https://cloud.google.com/sdk/docs/install) ein. Die Beispiele
verwenden das Projekt `example-project` und die Buckets oben:

```shell
# Der Bucket: privat, Gelöschtes und Überschriebenes bleibt 7 Tage (Administratoren stellen es online wieder her)
gcloud storage buckets create gs://example-procy-storage --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention --soft-delete-duration=7d

# Die Nutzungsprotokolle: Google schreibt sie stündlich; nach 30 Tagen löschen (der Server merkt sich 40 Tage, was er las)
gcloud storage buckets create gs://example-procy-storage-logs --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention
gcloud storage buckets update gs://example-procy-storage-logs --clear-soft-delete \
  --lifecycle-file=logs-lifecycle.json   # {"rule": [{"action": {"type": "Delete"}, "condition": {"age": 30}}]}
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=group:cloud-storage-analytics@google.com --role=roles/storage.objectCreator
gcloud storage buckets update gs://example-procy-storage \
  --log-bucket=gs://example-procy-storage-logs --log-object-prefix=example-procy-storage

# Das Konto des Servers (hier das Dienstkonto der Knoten) verwaltet die Dateien und liest die Protokolle
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectViewer
```

Schalten Sie die Objektversionierung aus: Vorläufiges Löschen bewahrt bereits auf, was überschrieben wurde. Fügen Sie
keine Lebenszyklusregel hinzu, die Dateien im Bucket löscht: Der Server löscht den Ordner einer Organisation selbst,
wenn es so weit ist. Eine Regel, die unvollständige Multipart-Uploads nach einigen Tagen abbricht, ist in Ordnung.

Die Tokens der Personen werden aus einem 15-Minuten-Token von `procy_token_account` erstellt und dann auf ihre Ordner
begrenzt. Ein Token, das von einem Computer kopiert wurde, funktioniert also nach 15 Minuten nicht mehr. Das Konto
braucht `roles/storage.objectAdmin` für den Bucket, und das Konto des Servers (von `procy_credentials`) braucht die
Rolle Ersteller von Dienstkonto-Tokens dafür. Es kann das eigene Konto des Servers sein; dann braucht es die Rolle für
sich selbst. Die IAM Service Account Credentials API muss im Projekt des Kontos eingeschaltet sein:

```shell
# Das Konto, aus dem die Tokens der Personen erstellt werden (procy_token_account)
gcloud iam service-accounts create procy-storage-tokens --project=example-project
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-storage-tokens@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud iam service-accounts add-iam-policy-binding procy-storage-tokens@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

Ohne `procy_token_account` werden die Tokens der Personen aus dem eigenen Token des Servers erstellt und funktionieren
bis zu einer Stunde, nachdem sie erstellt wurden; der Server sagt das beim Start. Darf der Server keine Tokens des
Kontos erstellen, können Personen den gemeinsamen Speicher im Procy-Speicher nicht öffnen, und der Server protokolliert
den Grund.

Organisationen sehen nie Ihr Konto oder die Meldung von Google. Ein Fehler des Procy-Speichers (Tokens erstellen,
gelöschte Dateien auflisten oder wiederherstellen) beantwortet ihnen 503 `shared_storage_unavailable` in allgemeinen
Worten, und ein Problem eines Geräts damit wird ebenfalls in allgemeinen Worten gemeldet; die Ursache steht nur im
Protokoll des Servers.

* **Wer ihn erhält.** Auf einem Server mit [Plattformbetreibern](/docs/self-hosting/multi-tenancy/#operator-enabled-features)
  schaltet ein Betreiber den Procy-Speicher für jede Organisation ein und kann ihre Begrenzung festlegen; Organisationen
  können ihn anfragen. Auf einem Server ohne Betreiber kann jede Organisation ihn wählen.
* **Die Begrenzung ist weich.** Der Server zählt den Ordner jeder Organisation stündlich. Dazwischen zählt, was `procy`
  und die Kopien und Cloud-Laufwerke der Geräte als geschrieben melden, sofort zur Begrenzung. So vergibt er innerhalb
  von Minuten, nachdem eine Organisation darüber liegt, keinen Schreibzugriff mehr, und sicher innerhalb einer Stunde.
  Wo sich Geräte mit einem eigenen [Geräteprozess](/docs/self-hosting/postgres/#node-roles) verbinden, zählt, was sie
  hochladen, erst bei der stündlichen Zählung. Administratoren erhalten bei 80 % und 100 % eine E-Mail. Nur
  vorhandene Dateien zählen: Vorläufig gelöschte Dateien stellt Google Ihnen in Rechnung, sie zählen aber nicht zur
  Begrenzung.
* **Nutzung.** Die stündliche Zählung und die aus den Nutzungsprotokollen gelesenen Downloads und Anfragen sind die
  Metriken `shared_storage_bytes`, `shared_storage_download_bytes` und `shared_storage_requests` der
  [Nutzungsmessung](/docs/self-hosting/payment-provider/), auf den Nutzungsseiten und in Kostenschätzungen. Ohne
  `procy_usage_logs_bucket` werden nur die gespeicherten Bytes gezählt.
* **Löschung.** Der Ordner einer Organisation wird 30 Tage gelöscht, nachdem die Organisation gelöscht wird, den
  Procy-Speicher ausschaltet, den gemeinsamen Speicher von dort wegverlegt oder ein Betreiber den Procy-Speicher für sie
  ausschaltet; ihn vorher wieder zu wählen, bricht das ab. Auch ein leerer Ordner wird geplant, da früher ausgegebene
  Tokens noch hineinschreiben können. Ein Ordner wird nie gelöscht, solange die Organisation den Procy-Speicher
  verwendet: Ihr Schalter ist für sie eingeschaltet, und ihr gemeinsamer Speicher ist im Procy-Speicher eingeschaltet.
  Der stündliche Job folgt dem: Er plant die Löschung eines Ordners, der Dateien hat und den niemand verwendet, und
  bricht die eines verwendeten Ordners ab. Eine Änderung einer Organisation, die den Procy-Speicher verlässt, gelingt
  daher auch, wenn die Löschung in dem Moment nicht geplant werden kann; der stündliche Job holt es nach. Jeder Schritt
  steht im Audit-Protokoll.
* **Jobs.** Zählen, Lesen der Protokolle und Löschen laufen in einem Cluster jeweils auf einem Knoten.
* **Ausgehender Zugriff.** Der Server erstellt Tokens mit `sts.googleapis.com` und `iamcredentials.googleapis.com`,
  meldet sich bei `oauth2.googleapis.com` an (oder beim Metadatenserver auf Google Cloud, wo die VM den Zugriffsbereich
  `cloud-platform` braucht; IAM begrenzt sie trotzdem) und listet, stellt wieder her und löscht bei
  `storage.googleapis.com`, über TCP 443. Die Computer der Personen und die Geräte erreichen `storage.googleapis.com`
  selbst.
* **Kosten.** Google stellt Ihnen in Rechnung, was gespeichert ist (auch vorläufig gelöschte Dateien, 7 Tage lang), die
  Anfragen und die ins Internet heruntergeladenen Daten. Siehe [die Preise von Google](https://cloud.google.com/storage/pricing).
* **Datenschutz.** Sie können die Dateien im Procy-Speicher lesen, und Procy verschlüsselt sie nicht. Sagen Sie das Ihren
  Organisationen, wie procy.sh in seiner [Datenschutzerklärung](https://procy.sh/privacy).

### Speicherorte ohne Schlüssel {#locations-without-a-key}

Organisationen können einem Speicherort mit der Wahl **Das Google-Konto von Procy** Zugriff geben statt mit einem
eigenen Schlüssel (siehe [Backups](/docs/devices/backups/#access-without-a-key)). Dieses Konto ist ein Dienstkonto von Ihnen, dem
Betreiber. Ab Server 0.50.0; ohne `customer_account` wird die Wahl nicht angeboten, und bestehende solche Speicherorte
erhalten keine Tokens.

```toml
[cloud_storage]
  ## The service account of storage locations without a key. Default: '' (not offered)
  #customer_account = 'procy-customers@example-project.iam.gserviceaccount.com'
```

Richten Sie es einmal ein:

```shell
# The account that organizations give access to their buckets
gcloud iam service-accounts create procy-customers --project=example-project \
  --display-name="Procy for customers"

# The server's account (of procy_credentials, here the nodes' service account) makes its tokens
gcloud iam service-accounts add-iam-policy-binding procy-customers@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

* **Geben Sie dem Konto keine eigenen Rollen.** Organisationen geben ihm Rollen auf ihren eigenen Buckets: Storage Object
  Admin und Storage Legacy Bucket Reader, um die Labels des Buckets zu lesen. Geben Sie ihm nie Zugriff auf einen Ihrer
  eigenen Buckets. Der Server lehnt `procy_bucket`, `procy_usage_logs_bucket` und den Bucket der Desktop-Aufzeichnungen
  ohnehin ab.
* **Das Label.** Bevor er einen solchen Speicherort hinzufügt, und vor jedem neuen Token liest der Server mit dem Konto
  das Label `procy-organization` des Buckets. Er nutzt den Bucket nur, wenn das Label die ID der Organisation ist. So
  kann eine Organisation nicht den Bucket einer anderen angeben, obwohl das Konto für alle dasselbe ist.
* **Tokens.** Der Server erstellt die Tokens des Kontos mit `procy_credentials` (oder den Application Default
  Credentials) und beschränkt sie auf den Bucket und den Ordner des Speicherorts, wie bei einem Schlüssel. Geräte sehen
  einen solchen Speicherort wie einen mit Schlüssel: Clients brauchen dafür nichts Neues.
* **Ausgehender Zugriff.** `iamcredentials.googleapis.com`, `sts.googleapis.com` und `storage.googleapis.com`, über
  TCP 443.
* **Ein Cluster.** Setzen Sie auf jedem Knoten dasselbe `customer_account`.

[Backups](/docs/devices/backups/) schicken den Administratoren der Organisation außerdem E-Mails, wenn keine Backups mehr
ankommen. Die E-Mails gehen über [`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp).
