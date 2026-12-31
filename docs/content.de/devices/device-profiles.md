---
title: "Geräteprofile"
weight: 32
slug: device-profiles
source_hash: c9f6dad47a2d974da928d6453ba339a8f55ab51b98a6414771249232ccb0120a
---
{{< toc >}}

Ein Geräteprofil legt Einstellungen für viele Geräte auf einmal fest. Sie verwalten es in Procy statt in der `rport.conf`
jedes Geräts und wählen, für welche [Gerätegruppen](/docs/devices/client-groups/) es gilt. Procy sendet es innerhalb von
Sekunden an deren Geräte, ohne Neustart. Ein Gerät, das später in eine Gruppe kommt, erhält dasselbe. Profile
legen fest, wie Geräte [überwacht](/docs/devices/monitoring/) werden und welche [Tunnel zwischen
Geräten](/docs/remote-access/tunnels-between-devices/), Kopien,
[Cloud-Laufwerke](/docs/remote-access/cloud-storage/) und [Backups](/docs/devices/backups/) sie haben.

Auf den Geräten ist der Procy-Client 0.47.0 nötig und Server 0.47.0, wenn Sie ihn selbst hosten. Geräte mit älteren Clients
arbeiten mit ihrer `rport.conf` weiter. Tunnel in Profilen brauchen Server 0.48.0, aber keinen neueren Client. Kopien und
Cloud-Laufwerke in Profilen brauchen Server 0.49.0 und den Client 0.44.0. Backups in Profilen brauchen Server 0.50.0 und
den Client 0.50.0.

## Ein Profil erstellen {#create-a-profile}

Administratoren finden die Profile unter **Einstellungen → Geräteprofile**.

1. Klicken Sie auf **Profil hinzufügen** und geben Sie ihm einen Namen.
2. Wählen Sie die Gerätegruppen, für die es gilt. Sie können auch einzelne Geräte hinzufügen.
3. Kreuzen Sie an, was das Profil festlegt. Was Sie nicht ankreuzen, bleibt dem nächsten Profil und der `rport.conf` jedes
   Geräts überlassen.
4. Fügen Sie [Tunnel](#tunnels), [Kopien und Cloud-Laufwerke](#cloud-storage) sowie [Backups](#backups) hinzu, wenn die
   Geräte welche brauchen.
5. Klicken Sie auf **Profil erstellen**. Öffnen Sie es in der Liste, um den Stand auf jedem seiner Geräte
   zu sehen.

Ein Profil kann festlegen:

- **Monitoring**: ein oder aus.
- **Messabstand**: 60 bis 3600 Sekunden.
- **Dateisystemtypen**: Nur Laufwerke und Einhängepunkte mit diesen Dateisystemen werden gemessen.
- **Ausgelassene Laufwerke und Einhängepunkte**: zum Beispiel `/mnt/*` oder `h:`.
- **Netzwerkkarten**: die Karte mit der Standardroute, egal wie sie auf dem Gerät heißt; eine LAN- und eine WAN-Karte mit
  Namen; oder keine.

## Tunnel {#tunnels}

Ein Profil kann jedem seiner Geräte einen eigenen [Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/)
geben, statt dass Sie für jedes Gerät einen anlegen. Klicken Sie im Profil auf **Tunnel hinzufügen** und wählen Sie die Richtung:

- **Von jedem Gerät**: Rechner im Netzwerk jedes Geräts verbinden sich mit ihm und erreichen einen Dienst an einem anderen
  Ort. Zum Beispiel erreicht jede Filiale das Bestellsystem in der Zentrale.
- **Zu jedem Gerät**: Rechner an einem Ort verbinden sich mit einem Gerät dort und erreichen einen Dienst auf oder hinter
  jedem Gerät. Zum Beispiel erreicht die Zentrale den Drucker jeder Filiale.

Das andere Ende ist für alle Geräte dasselbe: ein Gerät oder bis zu 8 für
[Failover](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices). Ein Gerät des Profils, das
selbst das andere Ende ist, erhält den Tunnel nicht.

**Adresse** ist, wo das Eingangsgerät lauscht. Bei „Von jedem Gerät“ können Sie **Die Netzwerkadresse des Geräts** wählen:
Jedes Gerät lauscht dann auf seiner eigenen Adresse, auf der Netzwerkkarte mit der Standardroute, und der Tunnel folgt, wenn
sich diese Adresse ändert. Dafür brauchen die Geräte den Procy-Client 0.47.0; für die anderen Möglichkeiten genügt 0.46.0.
Wo Geräte ihre Adresse per DHCP erhalten, reservieren Sie sie, denn die Rechner, die sich verbinden, müssen sie kennen.

**Erster Port** und **Letzter Port**: Bei „Zu jedem Gerät“ beginnen alle Tunnel am selben Eingangsgerät, daher braucht jeder
einen eigenen Port. Procy gibt jedem Gerät einen freien Port aus dem Bereich, und das Gerät behält ihn. Die Seite des Profils
zeigt, welchen.

**Erlaubte Quellen** beginnt mit den privaten Netzwerken (`10.0.0.0/8`, `172.16.0.0/12` und `192.168.0.0/16`), da sich die
Netzwerke der Standorte unterscheiden. Geben Sie engere ein, wenn Sie können.

**Weg der Daten**: über den Procy-Server, direkt zwischen den beiden Geräten, wenn möglich, oder nur direkt. Das gilt für den
Tunnel jedes Geräts. Direkt braucht den Procy-Client 0.52.0 auf beiden; siehe
[direkte Verbindungen](/docs/devices/direct-connections/).

Es sind gewöhnliche Tunnel: Sie stehen mit Status und Aktivität auf der Seite **Tunnel** und sind nach dem Tunnel des Profils
und dem Gerät benannt, etwa „Orders (branch-12)“. Sie ändern sie nur im Profil. Tunnel mehrerer Profile kommen zusammen, und
Tunnel, die Sie selbst angelegt haben, bleiben, wie sie sind. Wie jedes Gerät mit einem Tunnel zwischen Geräten bleiben diese
Geräte in der Geräteliste, solange sie offline sind, egal wie lange, bis Sie sie löschen. Auch ihre Tunnel behalten sie, selbst
wenn die Gruppe des Profils nur verbundene Geräte umfasst.

{{< hint type=important >}}
Verlässt ein Gerät das Profil oder löschen Sie den Tunnel oder das Profil, löscht Procy den Tunnel des Geräts, und seine
Verbindungen enden.
{{< /hint >}}

Die Seite des Profils zeigt den Tunnel jedes Geräts oder warum es keinen hat:

- **Wird eingerichtet**: Er wird innerhalb von Sekunden angelegt oder geändert.
- **Wartet darauf, dass das Gerät seine Adresse mitteilt**: Sein Client ist zu alt, oder es hat sich seit dem Update nicht
  verbunden.
- **Ein anderer Tunnel verwendet diese Adresse und diesen Port**: Ändern Sie einen der beiden.
- **Im Bereich ist kein Port mehr frei**: Vergrößern Sie den Bereich.
- **Das Eingangsgerät hat so viele Tunnel, wie dieser Server erlaubt**: 50, sofern der Server nichts anderes festlegt
  ([`max_per_client`](/docs/remote-access/tunnels-between-devices/#limits)). Verwenden Sie für einige der Geräte ein anderes
  Eingangsgerät.
- **Das Gerät am anderen Ende gibt es nicht mehr**: Wählen Sie im Profil ein anderes.

## Cloud-Speicher {#cloud-storage}

Ein Profil kann jedem seiner Geräte [Kopien](/docs/remote-access/cloud-storage/#copies) und
[Cloud-Laufwerke](/docs/remote-access/cloud-storage/#cloud-drives) geben, in einem Speicherort oder im [gemeinsamen
Speicher](/docs/remote-access/shared-storage/). Zum Beispiel kopiert jede Filiale `D:\Exports` in denselben Bucket, jede in
einen eigenen Ordner. Klicken Sie im Profil auf **Kopie hinzufügen** oder **Cloud-Laufwerk hinzufügen**. Die Einstellungen
sind die einer Kopie oder eines Laufwerks eines einzelnen Geräts, bis auf diese:

- **Ordner im Speicherort**: `{device}` steht für den eigenen Ordner jedes Geräts. Er muss einer der Ordner sein, wenn die
  Geräte dorthin schreiben, damit sie einander keine Dateien überschreiben: Aus `{device}/Exports/` wird auf dem Gerät
  „branch-12“ `branch-12/Exports/`. Ohne ihn nutzen alle Geräte denselben Ordner, was nur bei einer Download-Kopie und einem
  schreibgeschützten Laufwerk geht.
- **Ordner auf jedem Gerät**: ein Windows-Ordner wie `D:\Exports` oder für die anderen Geräte einer wie `/srv/exports`. Für
  eine Gruppe mit beiden fügen Sie je eine Kopie hinzu. Gespeicherte freigegebene Laufwerke gehen nicht, da sie zu einem
  einzelnen Gerät gehören.
- **Erster freier Laufwerksbuchstabe**: Jedes Windows-Gerät bekommt den ersten Buchstaben ab Z: abwärts, den kein anderes
  seiner Cloud-Laufwerke hat. Welche Buchstaben dort sonst belegt sind, sieht Procy nicht. Wählen Sie einen Buchstaben, wenn
  er auf jedem Gerät derselbe sein muss.

Der Ordner eines Geräts erhält den Namen des Geräts, wenn seine Kopie oder sein Laufwerk angelegt wird, oder den Namen mit
einer Nummer, wenn eine andere Kopie oder ein anderes Laufwerk diesen Ordner schon nutzt. Er bleibt gleich, wenn Sie das Gerät
später umbenennen.

Ein Ordner, in den ein Gerät geschrieben hat, bleibt der Ordner dieses Geräts, auch wenn Sie es aus dem Profil nehmen oder
löschen. Ein anderes Gerät mit demselben Namen erhält einen Ordner mit einer Nummer und vermischt seine Dateien so nie mit
denen des ersten.

Es sind gewöhnliche Kopien und Cloud-Laufwerke: Jedes steht auf dem Tab **Dateien → Cloud-Speicher** seines Geräts, wo Sie eine Kopie
auch starten oder pausieren können. Ändern und löschen können Sie sie nur im Profil. Die von mehreren Profilen kommen zusammen,
und die, die Sie selbst angelegt haben, bleiben, wie sie sind.

{{< hint type=important >}}
Verlässt ein Gerät das Profil oder löschen Sie die Kopie, das Laufwerk oder das Profil, hört die Kopie auf, und das Laufwerk
wird entfernt, nachdem die wartenden Dateien hochgeladen wurden. Alle anderen Dateien bleiben, auf dem Gerät und im Bucket.
{{< /hint >}}

Die Seite des Profils zeigt, wie es um die Kopie oder das Laufwerk jedes Geräts steht oder warum es keine hat:

- **Eine andere Kopie oder ein anderes Cloud-Laufwerk nutzt diesen Ordner des Speicherorts**: siehe [ein Ordner, ein
  Schreiber](/docs/remote-access/cloud-storage/#one-folder-one-writer). Wählen Sie im Profil einen anderen Ordner.
- **Ein anderes Cloud-Laufwerk des Geräts hat diesen Laufwerksbuchstaben oder Ordner**: Ändern Sie eines der beiden.
- **Dieser Ordner ist für ein anderes Betriebssystem** oder **das ist kein Windows-Gerät**: Hat die Gruppe beide Arten von
  Geräten, ist nichts zu tun.
- **Der Speicherort existiert nicht mehr, oder der gemeinsame Speicher ist ausgeschaltet**: Wählen Sie im Profil einen anderen.
- **Der Procy-Client auf diesem Gerät nimmt keinen Cloud-Speicher an**: Aktualisieren Sie ihn, oder entfernen Sie
  `enabled = false` unter [`[storage]`](/docs/devices/cloud-storage/) in seiner `rport.conf`.

## Backups {#backups}

Ein Profil kann jedem seiner Geräte ein [Backup](/docs/devices/backups/) geben. Zum Beispiel kopiert jede Filiale das
neueste Backup in `D:\Backups` in denselben Bucket, jede in einen eigenen Ordner. Klicken Sie im Profil auf **Backup
hinzufügen**. Die Einstellungen sind die des Backups eines einzelnen Geräts, bis auf diese:

- **Ordner im Speicherort**: `{device}` steht für den eigenen Ordner jedes Geräts und muss einer der Ordner sein, etwa
  `{device}/Nightly/`.
- **Ordner auf jedem Gerät**: ein Windows-Ordner wie `D:\Backups` oder einer wie `/srv/backups` für die anderen Geräte.

Das Profil legt nicht fest, wann die Backups laufen. Fügen Sie nach dem Speichern des Profils auf der Seite **Zeitpläne**
einen Zeitplan vom Typ **Backup** dafür hinzu: Wählen Sie unter **Was ausgeführt wird** das Backup des Profils. Er läuft
auf allen Geräten des Profils.

Jedes Gerät, dessen Procy-Client 0.50.0 oder neuer ist, erhält ein Backup. Das sind gewöhnliche Backups: Jedes steht auf
der Seite **Backups** und auf dem Tab **Dateien → Cloud-Speicher** seines Geräts, wo Sie es auch ausführen und pausieren
können. Ändern und löschen können Sie sie nur im Profil.

{{< hint type=important >}}
Verlässt ein Gerät das Profil oder löschen Sie das Backup oder das Profil, löscht Procy die Backup-Einstellung des Geräts.
Die bisher kopierten Backups bleiben im Bucket.
{{< /hint >}}

## Welche Einstellung gilt {#which-setting-counts}

Für ein Gerät können mehrere Profile gelten. Bei jeder Einstellung zählt das Erste hiervon, das sie festlegt:

1. die eigenen Einstellungen des Geräts
2. die Profile in der Reihenfolge der Liste; mit den Pfeilen verschieben Sie sie nach oben und unten
3. die `rport.conf` des Geräts

So kann ein Profil für alle Geräte den Messabstand festlegen und eines darüber einen kürzeren für einige davon.

Wenn Sie ein Profil löschen oder ein Gerät seine Gruppe verlässt, gilt wieder das Nächste in dieser Reihenfolge.

## Einstellungen eines einzelnen Geräts {#settings-of-one-device}

Der Tab **Einstellungen** eines Geräts zeigt jede Einstellung, ihren Wert und woher sie kommt. Administratoren ändern sie
mit **Für dieses Gerät ändern** nur für dieses Gerät. Unter **Netzwerkkarten → Diese Karten** sehen sie
die Karten, die das Gerät gemeldet hat.

Mögliche Zustände:

- **Übernommen**: Das Gerät arbeitet mit den Einstellungen.
- **Wird gesendet**: Die Einstellungen sind unterwegs.
- **Wartet auf das Gerät**: Das Gerät ist offline und erhält sie, sobald es sich verbindet.
- **Problem**: Das Gerät kann eine davon nicht verwenden, zum Beispiel weil es keine Netzwerkkarte mit diesem Namen hat,
  oder es hat die Einstellungen nicht angenommen. Für eine, die es nicht verwenden kann, gilt seine `rport.conf`; die
  anderen werden verwendet.
- **Update nötig**: Sein Client ist älter als 0.47.0.
- **Vom Gerät abgelehnt**: Seine `rport.conf` lehnt Einstellungen vom Server ab.

## Einstellungen vom Server ablehnen {#refuse-settings-from-the-server}

Soll auf einem Gerät nur die Datei gelten, ergänzen Sie dies in seiner `rport.conf` und starten Sie den Client neu:

```toml
[client]
  settings_from_server = false
```

## Über die API {#through-the-api}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/device-profiles \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Branch offices",
    "client_group_ids": ["branches"],
    "settings": {
      "monitoring": {
        "interval_s": 300,
        "fs_path_exclude": ["/mnt/*"],
        "network": {"mode": "auto"}
      }
    },
    "tunnels": [{
      "name": "Orders",
      "direction": "from_device",
      "client_ids": ["head-office"],
      "listen_host": "lan",
      "port": 8080,
      "sources": ["192.168.0.0/16"],
      "target": "127.0.0.1:80",
      "path": "direct_first"
    }]
  }'
```

`PUT /api/v1/device-profiles/{id}` ersetzt ein Profil (senden Sie die `id` jedes Tunnels, jeder Kopie, jedes
Cloud-Laufwerks und jedes Backups zurück, sonst erhalten die Geräte neue), `PUT /api/v1/device-profiles-order` ändert die Reihenfolge, und
`/api/v1/clients/{client_id}/settings` enthält die Einstellungen eines Geräts. Siehe die [API-Referenz](/docs/api/).
Änderungen stehen im Audit-Protokoll.
