---
title: "Berechtigungsmodell: Rollen und Rechte"
weight: 40
slug: "permissions-model"
source_hash: 66d0b21225c17db40d2f198245c31d6cb0cbe020b5def7f8cc0248a9b7606a3f
---
{{< toc >}}

Diese Seite erklärt, wer in Procy was tun darf. Sie gilt für das gehostete Procy und für selbst gehostete Server. Um an
einem Gerät zu arbeiten, braucht ein Benutzer zwei Dinge: eine **Berechtigung** für die Funktion (zum Beispiel Tunnel)
aus einer seiner Benutzergruppen und **Zugriff auf das Gerät**, vergeben pro Gerät oder über eine Gerätegruppe.
Administratoren brauchen keins von beidem. Das Gesamtbild finden Sie unter
[Wer ein Gerät erreichen kann](/docs/devices/who-can-reach-a-device/).

![Das Berechtigungsmodell: Administratoren dürfen alles; andere Benutzer brauchen eine Funktionsberechtigung aus einer
ihrer Benutzergruppen und Zugriff auf den Client, pro Client oder pro Client-Gruppe](/docs/images/procy-permissions.svg)

## Administratoren {#administrators}

Mitglieder der Benutzergruppe **Administratoren** dürfen alles, auf jedem Gerät. Nur Administratoren verwalten Benutzer,
Benutzergruppen, Gerätezugangsdaten, Gerätegruppen, Abrechnung, Nutzung und die Einstellungen der Organisation.

## Funktionsberechtigungen {#function-permissions}

Ein Benutzer, der kein Administrator ist, kann nichts tun, bis eine seiner Benutzergruppen ihm Berechtigungen erteilt. Sie
legen diese unter **Einstellungen → Benutzergruppen** fest oder mit der API `/user-groups` (siehe
[Benutzer und Benutzergruppen](/docs/hosted/users/)).

| Berechtigung | Erlaubt dem Benutzer |
| --- | --- |
| `commands` | Befehle und Skripte auf Geräten auszuführen und die Skriptbibliothek zu nutzen |
| `tunnels` | Tunnel zu öffnen und zu schließen, ein [Terminal](/docs/remote-access/terminal/) zu öffnen (Anmeldung mit den eigenen SSH-Schlüsseln oder mit den gespeicherten Zugangsdaten des Geräts, ohne diese zu sehen), einschließlich seines [Dateibereichs](/docs/remote-access/terminal/#files), sowie mit den gespeicherten Zugangsdaten einen [Remotedesktop](/docs/remote-access/remote-desktop/) zu öffnen oder [ein Laufwerk einzubinden](/docs/remote-access/drives/) |
| `scheduler` | Zeitpläne anzulegen und zu ändern, außer Zeitplänen für Backups, die Administratoren vorbehalten sind |
| `uploads` | Dateien an Geräte zu senden |
| `vault` | den Tresor zu lesen und zu nutzen sowie die gespeicherten Zugangsdaten der Geräte zu sehen und zu verwalten |
| `monitoring` | Monitoring-Daten zu sehen |
| `auditlog` | das Audit-Protokoll zu lesen |
| `recordings` | [aufgezeichnete Terminals und Remotedesktops](/docs/remote-access/session-recording/) der Geräte, auf die das Mitglied Zugriff hat, aufzulisten und abzuspielen (Löschen und das Einschalten der Aufzeichnung sind Administratoren vorbehalten) |

[Ihre eigenen SSH-Schlüssel](/docs/remote-access/terminal/#your-own-ssh-keys) brauchen keine Berechtigung, und keine
Berechtigung gibt Zugriff auf die Schlüssel anderer, auch nicht Administratoren.

Ein Benutzer erhält jede Berechtigung jeder Gruppe, der er angehört. Berechtigungen addieren sich nur: Eine zweite Gruppe
kann nicht wegnehmen, was eine erste gewährt.

## Cloud-Speicher {#cloud-storage}

[Cloud-Speicher](/docs/remote-access/cloud-storage/) und [Backups](/docs/devices/backups/) haben keine eigene
Berechtigung:

| Was | Wer |
| --- | --- |
| Die Kopien und Cloud-Laufwerke eines Geräts und ihren Zustand sehen | alle, die das Gerät erreichen können |
| Kopien und Cloud-Laufwerke hinzufügen, ändern, ausführen, pausieren, weiterlaufen lassen und löschen | Administratoren |
| Speicherorte sehen | Administratoren |
| Speicherorte hinzufügen, ändern, prüfen und löschen | Administratoren mit der Berechtigung `vault`, weil der Schlüssel im Tresor liegt |
| Die Backups eines Geräts, ihre Läufe und die kopierten Backups sehen | alle, die das Gerät erreichen können |
| Backups hinzufügen, ändern, ausführen, pausieren, annehmen und löschen | Administratoren |
| Zeitpläne vom Typ **Backup** anlegen und ändern | Administratoren |

Jede Änderung steht im Audit-Protokoll.

### Gemeinsamer Speicher {#shared-storage}

[Gemeinsamer Speicher](/docs/remote-access/shared-storage/) verwendet ebenfalls Benutzergruppen, mit eigenen Ordnerregeln:

| Was | Wer |
| --- | --- |
| Seinen Namen und den eigenen Zugriff sehen; die eigenen geöffneten Laufwerke sehen | alle |
| Ihn als Laufwerk öffnen (`procy mount shared`) | Administratoren (alles lesen und schreiben) und Mitglieder einer Benutzergruppe mit einer Ordnerregel |
| Ein- oder ausschalten, Speicherort wählen, Regeln ändern, gelöschte Dateien wiederherstellen, alle geöffneten Laufwerke sehen und trennen | Administratoren |
| Die Betreiber von Procy um Procy-Speicher bitten | Administratoren |
| Kopien und Cloud-Laufwerke auf Geräten hinein | Administratoren, wie bei jedem Speicherort |

## Gerätezugriff {#device-access}

Funktionsberechtigungen legen fest, was ein Benutzer tun darf, aber nicht, auf welchen Geräten. Ein Benutzer braucht
außerdem Zugriff auf das Gerät. Es gibt zwei Wege, ihn zu gewähren, und beide addieren sich.

### Pro Gerät {#per-device}

Öffnen Sie das Gerät und wählen Sie auf seiner Karte **Zugriff** (Registerkarte Übersicht) **Zugriff gewähren**. Mitglieder
der Benutzergruppen auf der Liste des Geräts können das Gerät erreichen. Über die API senden Sie die vollständige Liste an
`POST /api/v1/clients/{client_id}/acl`:

```json
{ "allowed_user_groups": ["Operators", "Support"] }
```

### Pro Gerätegruppe {#per-client-group}

Eine [Gerätegruppe](/docs/devices/client-groups/) (in der API eine Client-Gruppe) ist eine benannte Menge von Geräten,
einzeln ausgewählt oder über Regeln wie Tags oder das Betriebssystem. Gewähren Sie Benutzergruppen Zugriff auf die
Gerätegruppe, dann können deren Mitglieder jedes Gerät darin erreichen,
auch Geräte, die der Gruppe später beitreten. Für viele Geräte ist das meist der einfachere Weg, den Zugriff zu verwalten.

Die erlaubten Benutzergruppen legen Sie beim Anlegen oder Bearbeiten einer Gerätegruppe unter **Einstellungen →
Gerätegruppen** fest, von der Benutzergruppe aus unter **Einstellungen → Benutzergruppen** oder im Feld
`allowed_user_groups` der API `/client-groups`.

Eine leere Liste bedeutet **nur Administratoren**, bei einem Gerät wie bei einer Gerätegruppe. Ein Gerät, auf dessen
eigener Liste niemand steht und das in keiner Gerätegruppe ist, die eine Benutzergruppe zulässt, können nur Administratoren
erreichen. Die Karte **Zugriff** des Geräts zeigt, wer es erreichen kann und warum.

## Beispiel {#example}

Ihr Support-Team soll Remotedesktop-Sitzungen auf Arbeitsplatzrechnern von Kunden öffnen, aber keine Befehle ausführen.

1. Legen Sie eine Benutzergruppe `Support` an, nur mit der Berechtigung `tunnels`.
2. Legen Sie eine Gerätegruppe `workstations` für die Geräte mit dem Tag `workstation` an und lassen Sie `Support` darauf zu.
3. Nehmen Sie die Support-Mitarbeiter in `Support` auf.

Sie können nun Tunnel zu den Arbeitsplatzrechnern öffnen, sonst nichts.

## Selbst gehostet: wo Berechtigungen gespeichert werden {#self-hosted-where-permissions-are-stored}

Auf einem selbst gehosteten Server werden Gruppenberechtigungen in der Tabelle `group_details` der
[Benutzerdatenbank](/docs/self-hosting/user-authentication/#database) (`auth_group_details_table`) gespeichert.

{{< hint type=important title="Standardmäßig verweigert" >}}
Ohne Tabelle `group_details`, zum Beispiel mit einer JSON-Datei `auth_file` oder einem einzelnen statischen Benutzer, lassen
sich Berechtigungen nicht auswerten. Dann können nur Mitglieder von `Administrators` diese Funktionen nutzen, und andere
Benutzer erhalten „403 Forbidden“. `rportd` protokolliert beim Start einen Hinweis darauf.
{{< /hint >}}
