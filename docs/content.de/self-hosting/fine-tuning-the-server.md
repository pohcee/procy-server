---
title: "Den Server feinabstimmen"
weight: 110
slug: fine-tuning-the-server
source_hash: 60888f6ef91a5fd2b4589ea4af8e5ae5c004f89d62ee0a64155d70fa52eef5b0
---
{{< toc >}}

Einstellungen eines selbst gehosteten Servers: wie viele Clients sich nach einem Neustart gleichzeitig neu verbinden (`max_concurrent_ssh_handshakes`), wie viel an [öffentlichen Ports](#public-ports) seine Organisationen erlauben dürfen, [Tunnel zwischen Geräten](#tunnels-between-devices) und [Cloud-Speicher](#cloud-storage).

## Clients, die sich neu verbinden {#reconnecting-clients}

Stimmen Sie einen Server mit vielen Clients so ab, dass sich alle nach einem Neustart schnell neu verbinden. Die Einstellung ist `max_concurrent_ssh_handshakes` im Abschnitt `[server]` von `rportd.conf`.

### Was sie bewirkt {#what-it-does}

Kommt der Server nach einer Ausfallzeit zurück, versuchen alle Clients gleichzeitig, sich neu zu verbinden (die „Thundering Herd“). Jede Verbindung beginnt mit einem SSH-Handshake, der CPU-Zeit kostet. Laufen zu viele Handshakes gleichzeitig, werden alle langsamer, laufen in Timeouts und beginnen von vorn.

`max_concurrent_ssh_handshakes` begrenzt, wie viele Handshakes gleichzeitig laufen; die anderen warten in einer Warteschlange. Der Standard ist die Hälfte der Anzahl der CPU-Kerne (mindestens 1). `rportd` protokolliert eine Warnung, wenn Sie den Wert auf mehr als das Doppelte der Kernzahl setzen.

```text
[server]
  ## Defaults to half the number of CPU cores.
  #max_concurrent_ssh_handshakes = 4
```

### Fragen {#questions}

#### Kann ich die Grenze aufheben? {#can-i-remove-the-limit}

Nein. Ohne Obergrenze wird der Server genau dann überlastet, wenn er seine Ressourcen am dringendsten braucht: bei massenhaften Neuverbindungen.

#### Was passiert, wenn ich den Wert erhöhe? {#what-happens-if-i-raise-it}

Mehr Handshakes laufen gleichzeitig. Das hilft nur, wenn der Server die CPU hat, sie abzuschließen, bevor bei den Clients Timeouts eintreten. Auf einem Rechner mit 2 langsamen Kernen konkurrieren 100 Handshakes um CPU-Zeit, alle laufen in Timeouts, und kein Client wird verbunden. Auf einem Rechner mit 256 Kernen wären 100 ein vorsichtiger Wert.

#### Was passiert, wenn ich den Wert zu niedrig setze? {#what-happens-if-i-set-it-too-low}

Clients reihen sich ein und warten länger, und lange Wartezeiten werden zu Timeouts auf Client-Seite. Clients versuchen es mit wachsendem Abstand erneut (bis zu ihrem `max_retry_interval`), sodass jeder Timeout den nächsten Versuch verzögert und es länger dauert, bis alle Clients zurück sind.

#### Wie sollte ich den Wert abstimmen? {#how-should-i-tune-it}

* **Beginnen Sie mit dem Standard.** Meist ist die CPU die Grenze, und die Hälfte der Kernzahl hat die stabilsten Ergebnisse geliefert.
* **Dimensionieren Sie den Server** für die Spitze nach einer Ausfallzeit: CPU, Arbeitsspeicher und Netzwerk.
* **Messen Sie** die CPU-Auslastung, die Bandbreite und wie lange es nach einem Neustart dauert, bis alle Clients zurück sind, und passen Sie den Wert dann in kleinen Schritten an.

### Weitere Empfehlungen {#further-recommendations}

* **Planen Sie Ausfallzeiten.** Halten Sie Neustarts kurz und meiden Sie Stoßzeiten.
* **Überwachen Sie** CPU, Bandbreite und den Anteil erfolgreicher Verbindungen, besonders direkt nach einem Neustart.
* **Testen Sie** Neuverbindungsstürme in einer Testumgebung, bevor Sie den Wert in der Produktion ändern.
* **Verteilen Sie die Last.** Mit [mehreren Knoten auf Postgres](/docs/self-hosting/postgres/#run-several-nodes) und Peer-Aufrufen nehmen beliebig viele Knoten Clients an, und die Einstellung gilt für jeden einzelnen.

## Öffentliche Ports {#public-ports}

Jede Organisation wählt, ob sie öffentliche Ports hat: **Aus**, **Mit IP-Liste** oder **Für alle offen** (siehe [Organisationen](/docs/hosted/organizations/#public-ports)). Ein Server mit einer Organisation auf SQLite hat dieselbe Einstellung auf seiner Seite „Organisation“. In `rportd.conf` legen Sie fest, was eine Organisation höchstens wählen darf und womit eine neue beginnt:

```toml
[public_ports]
  ## The most an organization may choose: "open" (default), "list" or "off".
  #max = "open"
  ## What a new organization starts with: "open" (default), "list" or "off". At most max.
  #new_organizations = "open"
```

* **`max`** begrenzt, was eine Organisation wählen darf. Eine Organisation bekommt das Niedrigere aus ihrer eigenen Wahl und `max`. Ihre eigene Wahl bleibt gespeichert, sodass ein erneutes Anheben von `max` sie zurückgibt; bis dahin sagt die Seite „Organisation“, dass der Server weniger erlaubt, und die höheren Optionen können nicht gewählt werden. Eine Wahl über `max` wird mit `ERR_CODE_PUBLIC_PORTS_ABOVE_MAX` abgelehnt.
* **`new_organizations`** ist das, womit eine Organisation bei ihrer Erstellung beginnt: durch `rportd org add`, die Registrierung oder die Betreiberkonsole sowie die Organisation `default` einer neuen SQLite-Datenbank. Vorerst ist es `open`. `rportd` startet nicht mit einem Wert, den es nicht kennt, oder mit einem `new_organizations` über `max`.
* **Ein Update ändert nichts.** Jede Organisation, die vor Einführung dieser Einstellung bestand, steht auf „Für alle offen“, auf SQLite und auf Postgres, bis ihre Administratoren das ändern.
* **Das Senken von `max` schließt, was es nicht mehr erlaubt.** Beim Start, nachdem seine Geräte zurück sind, schließt jeder Server die Tunnel, die die Einstellung ihrer Organisation und `max` nicht mehr erlauben, samt ihren offenen Verbindungen. Die eigenen Tunnel eines Geräts (`remotes`) und die Tunnel, die es bei der Neuverbindung zurückbekommt, werden beim Öffnen geprüft.

Setzen Sie in einem Cluster auf jedem Knoten dasselbe `max`: Jeder Knoten prüft die Tunnel der Geräte, die er hält. Eine Änderung der Einstellung einer Organisation erreicht jeden Knoten innerhalb von Sekunden. Solange ein Knoten ein älteres Release ausführt, wird das Senken der Einstellung mit `ERR_CODE_PUBLIC_PORTS_NODES_UPDATING` abgelehnt ("Try again when the update is finished."); das Anheben funktioniert.

Kann ein Knoten die Einstellung einer Organisation nicht lesen, zum Beispiel während Postgres ausgefallen ist, öffnet er für sie keinen neuen öffentlichen Port (`ERR_CODE_PUBLIC_PORTS_UNKNOWN`) und schließt keinen offenen. Geräte verbinden sich weiterhin.

## Tunnel zwischen Geräten {#tunnels-between-devices}

{{< anchor "local-doors" >}}

[Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/) (Beta, ab Version 0.33.0) lassen einen Rechner in einem Netzwerk einen Dienst hinter einem anderen Gerät erreichen. Ab Version 0.34.0 sind sie eingeschaltet; davor brauchten sie `enabled = true`. `rportd.conf` nennt sie doors. Um sie auszuschalten, setzen Sie Folgendes und starten `rportd` neu:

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

* Alle müssen größer als 0 sein. Mit `enabled = true` in der Datei startet `rportd` andernfalls nicht. Ohne diese Zeile sind Tunnel zwischen Geräten dann ausgeschaltet, und das Protokoll nennt den Grund.
* Die Grenzen gelten für jeden Tunnel, nicht für den ganzen Server.
* Eingeschaltet zu sein öffnet für sich genommen nichts. Ein Administrator muss jeden Tunnel anlegen, und er muss außerdem in der `rport.conf` seiner beiden Geräte stehen.
* Tunnel zwischen Geräten verwenden keinen Port auf dem Server.
* Ausgeschaltet lehnt der Server ihre Verbindungen ab, und die API `/doors` antwortet mit `404`. Die angelegten Tunnel bleiben erhalten.

Verwenden Sie in einem Cluster auf jedem Knoten dieselben Einstellungen.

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
  ## When a device is told its token expires, at most, so that it asks for a new one: from 10 minutes to 1 hour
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
  `storage.googleapis.com`. Alles über TCP 443; der Server verwendet die Umgebungsvariable `HTTPS_PROXY`, wenn sie gesetzt
  ist. Speicherorte mit eigenem Zugriff des Geräts brauchen nichts davon.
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
