---
title: "REST-API-Referenz"
weight: 30
slug: api-reference
source_hash: fb07f91e4f08aaca48907d9d4b36ea4b127db108f9731ab6e0870ef61738603e
---

Alles, was die Weboberfläche tut, läuft über die REST-API von Procy; Sie können es also auch automatisieren. Die vollständige
Referenz der Endpunkte, Parameter und Antworten wird aus der OpenAPI-Beschreibung erzeugt:

{{< button href="/docs/api/" >}}API-Referenz öffnen{{< /button >}}

## Grundlagen {#basics}

**Basis-URL**
: `https://procy.sh/api/v1` beim gehosteten Procy. Auf einem selbst gehosteten Server `https://<your server>/api/v1`.

**Authentifizierung**
: HTTP-Basic-Authentifizierung mit Ihrem Benutzernamen und einem [API-Token](/docs/api-and-cli/api-authentication/). Beim
  gehosteten Procy ist der Benutzername die E-Mail-Adresse, mit der Sie sich anmelden. Ein Token handelt in der Organisation,
  in der es erstellt wurde.

**Format**
: Anfragen und Antworten sind JSON, außer Datei-Uploads (Multipart-Formular). Ergebnisse stehen in `data`, Listen enthalten
  zusätzlich `meta.count`; Fehler sind eine Liste in `errors`, jeweils mit `code`, `title` und `detail`.

**Listen**
: Die meisten Listen-Endpunkte akzeptieren `sort=<field>` (`-<field>` für absteigend), `filter[<field>]=<value>` (Werte durch
  Kommas trennen, um einen davon zu treffen) und `page[limit]` / `page[offset]`. Übergeben Sie bei curl `-g`, damit die eckigen
  Klammern unverändert gesendet werden.

**Live-Ausgabe**
: Befehle, Skripte, Bibliothekseinträge und Uploads haben außerdem WebSocket-Endpunkte unter `/api/v1/ws/`, die Ergebnisse
  streamen, sobald Geräte sie melden.

**Grenzen**
: Anfragekörper sind standardmäßig auf 10 KB begrenzt (Datei-Uploads auf 10 MB). Nach mehreren fehlgeschlagenen Anmeldungen
  antwortet der Server eine Zeit lang mit `429`.

```shell
curl -s -u 'you@example.com:<api-token>' https://procy.sh/api/v1/clients | jq '.data[].name'
```

## Wo Sie anfangen {#where-to-start}

| Aufgabe | Anleitung |
| --- | --- |
| Tunnel öffnen, auflisten und schließen | [Tunnel verwalten](/docs/remote-access/managing-tunnels/#manage-tunnels-through-the-api) |
| Befehle auf Geräten ausführen | [Befehle ausführen](/docs/automation/command-execution/#run-through-the-api) |
| Bibliothekseinträge und Skripte | [Skripte und die Bibliothek](/docs/automation/scripts/#library-entries-through-the-api) |
| Zeitpläne | [Zeitpläne](/docs/automation/schedules/#schedules-through-the-api) |
| Dateien senden | [Dateien senden](/docs/automation/file-reception/#send-a-file-through-the-api) |
| Tresoreinträge | [Tresor](/docs/automation/vault/#use-the-vault-through-the-api) |
| Kopien in den Cloud-Speicher und Cloud-Laufwerke | [Cloud-Speicher](/docs/remote-access/cloud-storage/#through-the-api) |
| Backups von Geräten | [Backups](/docs/devices/backups/#through-the-api) |
| Gemeinsamer Speicher und Anfragen nach Funktionen, die Betreiber einschalten | [Gemeinsamer Speicher](/docs/remote-access/shared-storage/#through-the-api) |
| Aus der Shell | [procy-cli](/docs/api-and-cli/cli/) |
