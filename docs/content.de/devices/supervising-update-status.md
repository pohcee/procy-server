---
title: "Betriebssystem-Updates und Patch-Stand überwachen"
weight: 50
slug: supervising-update-status
source_hash: 1c6893d024d044c38ff6c43f1122d5223e435e69616da4e93b844987d1513e82
---
{{< toc >}}

Der Procy-Client prüft regelmäßig, welche Betriebssystem-Updates auf seinem Gerät ausstehen, und meldet dem Server eine
Zusammenfassung. So sehen Sie den Patch-Stand aller Ihrer Geräte an einer Stelle, ohne sich an jedem einzelnen anzumelden.
Diese Seite gilt für das gehostete Procy und für selbst gehostete Server.

Diese Seite behandelt die Updates des Betriebssystems. Das Ergebnis des letzten Updates des Procy-Clients selbst erhalten Sie
mit `procy service update --status` auf dem Gerät (siehe [Clients aktualisieren](/docs/devices/client-pairing/#updating-clients)).

## Wo Sie den Status sehen {#where-to-see-it}

Öffnen Sie ein Gerät und wechseln Sie zu seiner Registerkarte **Inventar**. Die Karte **Update-Status** zeigt die Anzahl der
ausstehenden Updates und Sicherheitsupdates, ob ein Neustart aussteht und wann der Client zuletzt geprüft hat. Außerdem
listet sie jedes ausstehende Update auf.

Über die API hat jedes Gerät ein Objekt `updates_status`:

```json
{
  "updates_status": {
    "refreshed": "2026-11-16T06:45:56Z",
    "updates_available": 109,
    "security_updates_available": 41,
    "update_summaries": [
      {
        "title": "libatomic1",
        "description": "libatomic1 10.3.0-1ubuntu1~20.04 Ubuntu:20.04/focal-updates, Ubuntu:20.04/focal-security [amd64]",
        "reboot_required": false,
        "is_security_update": true
      }
    ],
    "reboot_pending": false
  }
}
```

Klicken Sie neben dem Status auf **Aktualisieren**, damit ein verbundenes Gerät sofort erneut prüft; über die API tut
`POST /api/v1/clients/{client_id}/updates-status` dasselbe.

Um die Updates zu installieren, führen Sie den integrierten Eintrag **OS updates** aus der **Skriptbibliothek** auf einem Gerät
oder einer Client-Gruppe aus. Er installiert alle ausstehenden Updates und startet das Gerät bei Bedarf neu.
Wenn er fertig ist, meldet das Gerät seinen Status erneut. Ein Gerät, das weiterhin **Neustart ausstehend** anzeigt (zum
Beispiel ein Host, auf dem der Procy-Server läuft und den OS updates nie neu startet), können Sie mit dem integrierten Eintrag
**Restart** neu starten; die Seite Geräte kann nach **Neustart ausstehend** filtern und die ausgewählten Geräte neu starten.

## Unterstützte Systeme {#supported-systems}

- Debian und Ubuntu, mit `apt-get`
- Red Hat, CentOS und deren Ableger, mit `yum` oder `dnf`
- SUSE, mit `zypper`
- Windows, mit Windows Update

## Wie oft geprüft wird {#how-often-it-checks}

Der Client prüft standardmäßig alle 4 Stunden. Ändern Sie das mit `updates_interval` im Abschnitt `[client]` der
`rport.conf`, mit der Einheit `h` (Stunden) oder `m` (Minuten):

```toml
[client]
  updates_interval = '4h'
```

`updates_interval = '0'` schaltet die Funktion aus. Dann wird auch eine Aktualisierung vom Server aus abgelehnt.

## Sudo-Regeln (Linux) {#sudo-rules-linux}

Unter Debian, Ubuntu und SUSE kann nur root die Paketlisten aktualisieren, und der Client läuft als nicht privilegierter
Benutzer `rport`. Das [Installationsprogramm](/docs/devices/install-and-run-a-client/) legt die nötige sudo-Regel an. Wenn Sie
den Client von Hand installiert haben, legen Sie `/etc/sudoers.d/rport-update-status` selbst an.

Debian und Ubuntu:

```text
rport ALL=NOPASSWD: SETENV: /usr/bin/apt-get update -o Debug\:\:NoLocking=true
```

SUSE:

```text
rport ALL=NOPASSWD: SETENV: /usr/bin/zypper refresh *
```
