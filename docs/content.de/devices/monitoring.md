---
title: "Monitoring: CPU, Arbeitsspeicher und Festplatten überwachen"
weight: 60
slug: monitoring
source_hash: f0c420584a82ad8fbd3af40b15eeafb00ccf8e7eaa17ab7c08b0f4ab8f13ef53
---
{{< toc >}}

Der Procy-Client erfasst grundlegende Leistungsdaten seines Geräts und sendet sie an den Server. Damit sehen Sie, wie
ausgelastet ein Gerät ist und was seine Festplatten füllt. Das gilt für das gehostete Procy und für selbst gehostete Server.
Monitoring ist standardmäßig eingeschaltet.

Der Client erfasst:

- CPU-Auslastung (Prozent)
- Arbeitsspeicherauslastung (Prozent)
- IO-Auslastung (Prozent)
- den Füllstand von Festplatten und Einhängepunkten
- optional die Bandbreite von bis zu zwei Netzwerkkarten

## Wo Sie die Daten sehen {#where-to-see-it}

Öffnen Sie ein Gerät und wechseln Sie zu seiner Registerkarte **Monitoring**. Sie zeigt die Auslastung von CPU,
Arbeitsspeicher und Festplatten über die letzten 2 bis 48 Stunden. Benutzer brauchen die
[Berechtigung](/docs/hosted/permissions-model/) `monitoring`.

Über die API liefern `/api/v1/clients/{client_id}/metrics`, `/graph-metrics` und `/mountpoints` die Daten. Siehe die
[API-Referenz](/docs/api/).

Procy verschickt keine Alarme. Um bei Schwellwerten zu alarmieren, rufen Sie die Daten über die API ab und speisen sie in Ihr
eigenes Alarmsystem ein.

## Client-Einstellungen {#client-settings}

Um dies für viele Geräte auf einmal festzulegen, verwenden Sie ein [Geräteprofil](/docs/devices/device-profiles/)
(Procy-Client 0.47.0 oder neuer): Was ein Profil oder der Tab **Einstellungen** des Geräts festlegt, gilt, den Rest legt die
Datei fest.

Der Abschnitt `[monitoring]` der `rport.conf` steuert, was der Client erfasst:

```toml
[monitoring]
  ## Auf false setzen, um keine Monitoring-Daten mehr zu senden.
  enabled = true
  ## Wie oft erfasst wird, in Sekunden. Werte unter 60 werden auf 60 angehoben.
  #interval = 60
  ## Welche Dateisysteme und Einhängepunkte überwacht werden.
  #fs_type_include = ['ext3','ext4','xfs','jfs','ntfs','btrfs','hfs','apfs','exfat','smbfs','nfs']
  #fs_path_exclude = ['/mnt/*','h:']
  ## Bandbreite von zwei Netzwerkkarten: Gerätename und Höchstgeschwindigkeit in Mbit/s.
  #net_lan = ['eth0', '1000']
  #net_wan = ['', '1000']
```

Schalten Sie Monitoring auf Geräten aus, auf denen Sie es nicht brauchen, um Bandbreite zu sparen. Hat die Konfiguration eines
Clients keinen Abschnitt `[monitoring]`, kopieren Sie ihn aus
[rport.example.conf](https://github.com/pohcee/procy-server/blob/main/rport.example.conf), wo jede Option dokumentiert ist.

## Server-Einstellungen (selbst gehostet) {#server-settings-self-hosted}

Der Abschnitt `[monitoring]` der `rportd.conf` schaltet Monitoring für den gesamten Server aus (`enabled = false`) und legt
fest, wie lange die Daten aufbewahrt werden:

```toml
[monitoring]
  #enabled = true
  ## Mit dem Suffix d (Tage) oder h (Stunden).
  #data_storage_duration = "7d"
```

Ältere Daten werden automatisch gelöscht. Mit SQLite liegen die Daten in `monitoring.db` im Datenverzeichnis des Servers, mit
[Postgres](/docs/self-hosting/postgres/) in der Datenbank. Planen Sie den Platz ein: Bei Hunderten von Geräten können die Daten
auf 10 GB oder mehr anwachsen. Um `monitoring.db` auf einer anderen Festplatte abzulegen, ersetzen Sie die Datei durch einen
symbolischen Link.
