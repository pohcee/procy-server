---
title: "Geräteprofile"
weight: 32
slug: device-profiles
source_hash: 1e6755d36260fbec3154137abda4b8d997141074ff3d8d0a3e472878f437a7a1
---
{{< toc >}}

Ein Geräteprofil legt Einstellungen für viele Geräte auf einmal fest. Sie verwalten es in Procy statt in der `rport.conf`
jedes Geräts und wählen, für welche [Gerätegruppen](/docs/devices/client-groups/) es gilt. Procy sendet es innerhalb von
Sekunden an deren Geräte, ohne Neustart. Ein Gerät, das später in eine Gruppe kommt, erhält dieselben Einstellungen. Derzeit
legen Profile fest, wie Geräte [überwacht](/docs/devices/monitoring/) werden.

Auf den Geräten ist der Procy-Client 0.47.0 nötig und Server 0.47.0, wenn Sie ihn selbst hosten. Geräte mit älteren Clients
arbeiten mit ihrer `rport.conf` weiter.

## Ein Profil erstellen {#create-a-profile}

Administratoren finden die Profile unter **Einstellungen → Geräteprofile**.

1. Klicken Sie auf **Profil hinzufügen** und geben Sie ihm einen Namen.
2. Wählen Sie die Gerätegruppen, für die es gilt. Sie können auch einzelne Geräte hinzufügen.
3. Kreuzen Sie an, was das Profil festlegt. Was Sie nicht ankreuzen, bleibt dem nächsten Profil und der `rport.conf` jedes
   Geräts überlassen.
4. Klicken Sie auf **Profil erstellen**. Öffnen Sie es in der Liste, um den Stand auf jedem seiner Geräte
   zu sehen.

Ein Profil kann festlegen:

- **Monitoring**: ein oder aus.
- **Messabstand**: 60 bis 3600 Sekunden.
- **Dateisystemtypen**: Nur Laufwerke und Einhängepunkte mit diesen Dateisystemen werden gemessen.
- **Ausgelassene Laufwerke und Einhängepunkte**: zum Beispiel `/mnt/*` oder `h:`.
- **Netzwerkkarten**: die Karte mit der Standardroute, egal wie sie auf dem Gerät heißt; eine LAN- und eine WAN-Karte mit
  Namen; oder keine.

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
    }
  }'
```

`PUT /api/v1/device-profiles/{id}` ersetzt ein Profil, `PUT /api/v1/device-profiles-order` ändert die Reihenfolge, und
`/api/v1/clients/{client_id}/settings` enthält die Einstellungen eines Geräts. Siehe die [API-Referenz](/docs/api/).
Änderungen stehen im Audit-Protokoll.
