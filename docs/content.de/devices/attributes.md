---
title: "Tags und Labels für Geräte"
weight: 40
slug: attributes
source_hash: 4016f3af899002e0e73b928545e94fce2f2596702b30b6207066ed8d70bd279e
---
{{< toc >}}

Tags und Labels beschreiben Ihre Geräte, damit Sie sie finden, filtern und gruppieren können. Diese Seite zeigt, wie Sie sie in
der Weboberfläche, auf dem Gerät und über die API festlegen. Sie gilt für das gehostete Procy und für selbst gehostete Server.

- **Tags** sind einzelne Wörter: `["win", "server", "vm"]`.
- **Labels** sind Schlüssel-Wert-Paare: `{"country": "France", "city": "Lille", "datacenter": "OVH"}`.

Procy verwaltet die Tags und Labels eines Geräts auf dem Server. Die Attributdatei eines neuen Geräts legt sie bei seiner
ersten Verbindung fest; danach ändern Sie sie auf der Website oder über die API, egal ob das Gerät online ist oder nicht.
Verwenden Sie sie in Regeln von [Gerätegruppen](/docs/devices/client-groups/), zum Beispiel um einem Team Zugriff auf jedes
Gerät mit dem Tag `workstation` zu geben. Siehe [Wer ein Gerät erreichen kann](/docs/devices/who-can-reach-a-device/).

## In der Weboberfläche {#in-the-web-interface}

Öffnen Sie das Gerät, wechseln Sie zur Registerkarte **Übersicht** und wählen Sie auf der Karte **Tags & Labels** die Option
**Bearbeiten**. Dort können Sie Tags und Labels hinzufügen, ändern und entfernen, auch während das Gerät offline ist.

Die Änderung wirkt sofort, zum Beispiel darauf, in welchen Gerätegruppen das Gerät ist. Ist das Gerät online, schreibt Procy
die Änderung außerdem in seine Attributdatei. Das geschieht nach bestem Bemühen: Schlägt es fehl, bleibt die Änderung auf dem
Server bestehen.

## Auf dem Gerät {#on-the-device}

Die Attributdatei eines neuen Geräts legt seine ersten Tags und Labels fest. Die Datei ist eine JSON-Datei, die mit
`attributes_file_path` im Abschnitt `[client]` der `rport.conf` angegeben wird. Das Installationsprogramm verwendet
`/var/lib/rport/client_attributes.json` unter Linux und `C:\Program Files\rport\client_attributes.json` unter Windows und
schreibt die Stadt und das Land des Geräts als Labels hinein, wenn es sie ermitteln kann.

```toml
[client]
  attributes_file_path = "/var/lib/rport/client_attributes.json"
```

```json
{
  "tags": ["win", "server", "vm"],
  "labels": {
    "country": "France",
    "city": "Lille",
    "datacenter": "OVH"
  }
}
```

Ohne Attributdatei können Sie erste Tags, aber keine Labels, mit `tags = ['win', 'server']` im Abschnitt `[client]` der
`rport.conf` festlegen. Sind beide gesetzt, hat `attributes_file_path` Vorrang.

{{< hint type=important title="Nur bei der ersten Verbindung" >}}
Procy liest die Tags und Labels, die ein Gerät meldet, nur, wenn es das Gerät zum ersten Mal sieht. Danach ändert das
Bearbeiten der Attributdatei oder von `tags =` auf dem Gerät nichts mehr daran, auch nicht nach einem Neustart. Ändern Sie sie
auf der Website oder über die API. Weil das Gerät sie nicht ändern kann, lassen sich Tags und Labels sicher in Gerätegruppen
verwenden, die Zugriff gewähren oder [eine Genehmigung erfordern](/docs/remote-access/access-requests/).
{{< /hint >}}

Ein Gerät, das auf dem Server gelöscht wird und sich erneut verbindet, gilt als neu: Seine Datei legt seine Tags und Labels
erneut fest. Procy hält die Datei nah an den Werten des Servers, indem es Änderungen hineinschreibt, während das Gerät online ist.

## Über die API {#through-the-api}

Senden Sie die vollständigen neuen Tags und Labels an `PUT /api/v1/clients/{client_id}/attributes`. Teilweise Änderungen
werden nicht unterstützt:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/clients/web-01/attributes \
  -H 'Content-Type: application/json' \
  --data-raw '{"tags": ["linux", "web"], "labels": {"city": "Lille"}}'
```

`GET /api/v1/clients/{client_id}/attributes` gibt sie zurück. Beides funktioniert, egal ob das Gerät online ist oder nicht.
Der Server speichert die Änderung und sendet sie dann an das Gerät, sofern es verbunden ist.

## Filtern {#filtering}

Filtern Sie die Geräteliste mit `filter[tags]` und `filter[labels]` nach Tags und Labels. Labels werden als `key: value`
verglichen. `*` dient als Platzhalter:

```text
GET /api/v1/clients?filter[tags]=server
GET /api/v1/clients?filter[tags]=ser*
GET /api/v1/clients?filter[tags]=and(Linux,Datacenter 4)
GET /api/v1/clients?filter[labels]=city: Cologne
GET /api/v1/clients?filter[labels]=*: Cologne
```

Kodieren Sie Leerzeichen in der URL als `%20`. `GET /api/v1/client-tags` listet jeden Tag mit den Geräten auf, die ihn tragen.
Alle Filter finden Sie in der [API-Referenz](/docs/api/).
