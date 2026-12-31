---
title: "Tunnelaktivität: wer sich wann verbunden hat"
weight: 60
slug: tunnel-activity
source_hash: a28cd848a9c943a9fa6ad485c114a73aeaa7ba0e3e85d589d59921babbbe9f87
---
{{< toc >}}

Ein Tunnel zu einem Gerät ist ein öffentlicher Port auf dem Server, geschützt nur durch seine ACL (die Adressen, die ihn verwenden dürfen). Die Tunnelaktivität zeigt, wer Ihre Tunnel verwendet hat: jeden Verbindungsversuch, von welcher Adresse, zu welchem Gerät und Tunnel, ob die ACL ihn durchgelassen hat, wie lange er dauerte und wie viel er übertrug und welcher Server ihn angenommen hat. Sie zeigt auch die Verbindungen, die Personen über ihre Anmeldung mit [`procy`](/docs/remote-access/connecting-with-procy/) herstellen: wer sie hergestellt hat und ob sie bis zum Gerät verschlüsselt waren. Das gilt für gehostetes Procy und für selbst gehostete Server.

## Was festgehalten wird {#what-is-recorded}

Der Server, der einen Tunnel hält, hält jeden Versuch fest, ihn zu verwenden:

* **TCP-Tunnel**: ein Eintrag pro Verbindung.
* **UDP-Tunnel**: ein Eintrag pro Flow, also den Datagrammen einer Quelladresse. Ein Flow endet nach 2 Minuten ohne Datagramme.
* **Tunnel über den Browser** (RDP, VNC und HTTP über den Tunnel-Proxy): ein Eintrag pro Verbindung zum Proxy, mit der tatsächlichen Adresse des Browsers.
* **Verbindungen über procy** (`procy forward`, `procy connect` und die darauf aufbauenden Befehle): ein Eintrag pro Verbindung, mit dem Protokoll `connect`, dem Benutzernamen der Person, ohne öffentlichen Port und ohne Tunnel.
* **Verbindungen über [Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/)** (Beta): ein Eintrag pro Verbindung, mit dem Protokoll `door`. Das Gerät ist das Eingangsgerät, `tunnel_id` ist die ID des Tunnels, `remote` nennt das Ziel und das Ausgangsgerät, und `source_ip` ist der Rechner im Netzwerk des Eingangsgeräts. `encryption` `device` bedeutet verschlüsselt vom Eingangsgerät bis zum Ausgangsgerät.
* **[Direkte Verbindungen](/docs/devices/direct-connections/)** (Beta) zwischen Geräten und von `procy` sind Einträge wie die anderen, und die Weboberfläche zeigt **Direkt** anstelle des Servers. Der Server hat die beiden Enden miteinander bekannt gemacht, aber die Daten nicht übertragen, und die Bytes zählen nicht als Datenverkehr Ihrer Organisation. Verbindungen von Webseiten zu einem Programm auf einem Gerät werden hier nicht festgehalten.
* **Abgelehnte Versuche** werden zusammengefasst: Alle Versuche einer Adresse auf einem Tunnel innerhalb einer Minute ergeben einen Eintrag, mit der Anzahl der Versuche. Ein Portscan kann das Protokoll nicht überfluten.

Jeder Eintrag enthält:

| Feld | Bedeutung |
| --- | --- |
| `id` | die ID des Eintrags |
| `client_id`, `client_name` | das Gerät (`client_name` ist leer, wenn er nicht bekannt ist) |
| `tunnel_id`, `scheme`, `protocol` | der Tunnel, sein Dienst (ssh, rdp, ...) und `tcp`, `udp`, `proxy`, `connect` oder `door` |
| `local_port`, `remote` | der öffentliche Port des Tunnels auf dem Server (0 bei `connect` und `door`) und sein Ziel auf der Seite des Geräts |
| `username` | wer ihn über eine Anmeldung geöffnet hat (`procy`, ein Browser-Terminal, ein Laufwerk); leer bei einem öffentlichen Port |
| `encryption` | `device`: bis zum Gerät verschlüsselt; `server`: auf dem Server lesbar; leer bei einem öffentlichen Port |
| `path` | `direct`: Die Daten liefen [direkt zwischen den beiden Enden](/docs/devices/direct-connections/); leer: über den Server |
| `node_id` | der Server, der ihn übertragen hat (in einem Cluster) |
| `source_ip`, `source_port` | woher die Verbindung kam (der Port ist 0 bei zusammengefassten Ablehnungen) |
| `status`, `reason`, `attempts` | das Ergebnis und, bei einer Ablehnung oder einem Fehler, der Grund |
| `started_at`, `ended_at` | wann sie begann und endete (`null`, solange sie offen ist) |
| `bytes_to_device`, `bytes_to_user` | was sie in jede Richtung übertragen hat; bei direkten Verbindungen nach Angabe der beiden Enden |
| `state` | `active`, `closed` oder `lost` |
| `source_familiar` | ob sich von der Adresse aus kürzlich jemand bei Ihrer Organisation angemeldet hat |

### Ergebnisse {#outcomes}

* `allowed`: Die ACL hat die Verbindung durchgelassen. Sie kann noch offen sein.
* `denied`: Die ACL des Tunnels hat die Adresse abgewiesen. Bei einem Tunnel zwischen Geräten ist die Adresse keine erlaubte Quelle, oder ein Limit wurde erreicht.
* `failed`: Die Verbindung war erlaubt, aber der Server konnte das Ziel des Tunnels über das Gerät nicht erreichen. Bei einem Tunnel zwischen Geräten siehe [Wenn eine Verbindung fehlschlägt](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails).

### Zustände {#states}

* `active`: Die Verbindung ist offen, und der Server, der sie hält, läuft seit ihrem Beginn.
* `closed`: Die Verbindung ist beendet. Abgelehnte und fehlgeschlagene Versuche sind immer geschlossen: Sie halten nichts offen.
* `lost`: Das Ende der Verbindung wurde nie gemeldet, und der Server, der sie hielt, wurde seitdem neu gestartet oder ist weggefallen. Die Verbindung wurde dabei getrennt.

### Warum eine Verbindung endete {#why-a-connection-ended}

Eine Verbindung, die Procy selbst beendet hat, während sie erlaubt und offen war, hat einen `reason`:

* `public_ports`, angezeigt als **Geschlossen: Öffentliche Ports wurden eingeschränkt**: Ein Administrator hat die [öffentlichen Ports](/docs/hosted/organizations/#public-ports) der Organisation eingeschränkt, und der Tunnel war nicht mehr erlaubt. Der Tunnel wurde mit allen seinen Verbindungen geschlossen.
* `acl_changed`, angezeigt als **Beendet: nicht mehr in der IP-Liste des Tunnels**: Die IP-Liste des Tunnels wurde geändert und erlaubt die Adresse der Verbindung nicht mehr. Verbindungen von Adressen, die noch in der Liste stehen, laufen weiter.

### Bekannte Quellen {#familiar-sources}

Eine Adresse ist **bekannt**, wenn sich in den letzten 30 Tagen jemand von ihr aus an der API oder der Weboberfläche Ihrer Organisation angemeldet hat. Eine Verbindung von einer unbekannten Adresse ist für sich genommen nicht falsch (zum Beispiel ein Geräteadministrator, der aus einem neuen Netzwerk arbeitet), aber einen Blick wert, vor allem wenn der Tunnel keine ACL hat. Selbst gehostete Server ohne Postgres können das nicht feststellen und melden `null`.

### Person und Verschlüsselung {#person-and-encryption}

Eine Verbindung über `procy` zu einem Gerät mit aktuellem Procy-Client ist vom Computer der Person bis zum Gerät verschlüsselt und hat `encryption` `device`. Die Weboberfläche zeigt sie als **Bis zum Gerät verschlüsselt**. Eine Verbindung zu einem Gerät mit älterem Client, ein Browser-Terminal oder ein Laufwerk hat `encryption` `server`, angezeigt als **Auf dem Server lesbar**. Bei Verbindungen zu einem öffentlichen Port ist keines der beiden Felder gesetzt. Server vor dieser Version senden die beiden Felder nicht; ihre Einträge sehen aus wie bisher.

## Aufbewahrung {#retention}

Einträge werden wie die Verbindungsereignisse der Geräte 30 Tage lang aufbewahrt und dann gelöscht.

## Datenschutz {#privacy}

Festgehalten werden nur Adressen, Ports, Benutzernamen, Zählerstände und Zeitangaben. Nichts, was durch einen Tunnel läuft, wird gelesen oder aufbewahrt.

## In der Weboberfläche {#in-the-web-interface}

Benutzer mit der Berechtigung **Audit-Protokoll** finden **Tunnelaktivität** im Menü unter **Tunnel**. Sie zeigt die letzten 24 Stunden (Verbindungen, abgelehnte Versuche, Fehler, derzeit aktive Verbindungen und unbekannte Quellen), die Verbindungen pro Server und die Liste der Verbindungen mit Filtern nach Gerät, Tunnel, Ergebnis, Zustand, Server, Quelle und Person. Eine Verbindung über `procy` zeigt anstelle des öffentlichen Ports die Person und ob sie bis zum Gerät verschlüsselt war. Unbekannte Quellen und Ablehnungen sind hervorgehoben.

Die Seite **Tunnel** und die Tunnelliste jedes Geräts kennzeichnen Tunnel ohne ACL als **Für jede Adresse offen**. Geben Sie solchen Tunneln eine ACL (siehe [Tunnel verwalten](/docs/remote-access/managing-tunnels/)), es sei denn, sie müssen wirklich von überall erreichbar sein.

## API {#api}

Beide Routen erfordern die Berechtigung „Audit-Protokoll“ und liefern nur die Verbindungen Ihrer Organisation. `GET /api/v1/status` meldet `"tunnel_activity": true` in seinen `capabilities`, wo der Server sie anbietet.

### Verbindungen auflisten {#list-connections}

`GET /api/v1/tunnel-activity`, die neuesten zuerst, akzeptiert:

* `filter[client_id]`, `filter[tunnel_id]`, `filter[node_id]`, `filter[source_ip]`, `filter[username]`: genaue Übereinstimmungen;
* `filter[status]`: eine kommagetrennte Liste aus `allowed`, `denied` und `failed`;
* `filter[state]`: `active`, `closed` oder `lost`;
* `filter[since]`, `filter[until]`: Zeitangaben nach RFC 3339 (der Beginn der Verbindung);
* `page[limit]` (Standard 50, höchstens 500) und `page[offset]`.

```bash
curl -s -u "$CREDS" "$PROCY/tunnel-activity?filter[status]=denied&page[limit]=20"
```

```json
{
  "data": [
    {
      "id": "8c1f...", "client_id": "a1b2c3", "client_name": "Office router", "tunnel_id": "1", "node_id": "node-1",
      "protocol": "tcp", "scheme": "ssh", "local_port": 20005, "remote": "127.0.0.1:22",
      "source_ip": "203.0.113.7", "source_port": 0, "status": "denied", "reason": "", "attempts": 12,
      "started_at": "2026-11-28T10:00:00Z", "ended_at": "2026-11-28T10:01:00Z", "state": "closed",
      "bytes_to_device": 0, "bytes_to_user": 0, "source_familiar": false, "username": "", "encryption": ""
    }
  ],
  "meta": {"count": 1}
}
```

### Zusammenfassung {#summary}

`GET /api/v1/tunnel-activity/summary?hours=24` (1 bis 720, Standard 24) zählt die Verbindungen, die im Zeitraum begonnen haben, und die derzeit aktiven:

```json
{
  "data": {
    "since": "2026-11-27T10:00:00Z", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1, "active": 2,
    "distinct_sources": 6, "unfamiliar_sources": 1,
    "by_node": [{"node_id": "node-1", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1}]
  }
}
```

`denied` zählt Einträge und `denied_attempts` die Versuche darin. `unfamiliar_sources` zählt die Adressen erlaubter Verbindungen, die nicht bekannt waren (`null`, wo der Server das nicht feststellen kann).

Ungültige Parameter (ein unbekannter Status oder Zustand, eine Zeitangabe, die nicht RFC 3339 entspricht, ein Limit oder Zeitraum außerhalb des Bereichs) werden mit `400 Bad Request` beantwortet.

## Prüfungen für Betreiber {#operator-checks}

Plattformbetreiber eines Clusters finden **Tunnel security** in der Betreiberkonsole. Sie liest die Aktivität aller Organisationen: Summen, pro Organisation und pro Server, und zwei Prüfungen der Trennung.

* **Cross-organization sources**: erlaubte Verbindungen zu den Tunneln einer Organisation von einer Adresse, die sich im Zeitraum bei anderen Organisationen (oder an der Betreiberkonsole) angemeldet hat und nie bei dieser Organisation. Das kann harmlos sein (eine Beraterin, die für mehrere Organisationen arbeitet, ein gemeinsames Büronetz), aber so würde es sich zeigen, wenn eine Organisation den Tunnel einer anderen verwendet.
* **Open tunnels**: Tunnel ohne ACL auf Geräten, die online sind. Jeder im Internet, der den Port findet, kann versuchen, sie zu verwenden.

**Public-port use** listet pro Organisation die öffentlichen Ports auf, die für Tunnel geöffnet wurden: wie oft jeder geöffnet und verwendet wurde und wann zuletzt (`GET /api/v1/operator/port-use?org=&since=&limit=&offset=`). Organisationen sehen das nicht.

Die Betreiberübersicht listet beide Prüfungen der Trennung auf, wenn sie nicht null sind. Die Serverdetails zeigen die letzten Tunnelverbindungen eines Servers, die Details einer Organisation ihre Tunnelaktivität.

Die Betreiber-API liefert dasselbe:

* `GET /api/v1/operator/tunnel-activity` akzeptiert `org`, `node`, `client_id`, `status` (eine kommagetrennte Liste), `state`, `source_ip`, `username`, `limit` (Standard 50, höchstens 500) und `offset`. Jeder Eintrag ist wie oben, mit `org` und `org_name`.
* `GET /api/v1/operator/tunnel-activity/summary?days=7` (1 bis 30): Summen, Organisationen (mit Aktivität oder offenen Tunneln), Server, `cross_org_signals` und `open_tunnels`.
* `GET /api/v1/operator/tunnel-activity/cross-org?days=30` (1 bis 30): ein Eintrag pro Organisation und Adresse, mit den Verbindungen, ihrem ersten und letzten Zeitpunkt, den verwendeten Tunneln und Geräten und den anderen Organisationen (`other_orgs`; die Betreiber erscheinen als "Operators").
* `GET /api/v1/operator/tunnel-activity/open-tunnels`: die offenen Tunnel mit ihrer Organisation, ihrem Gerät, Server, öffentlichen Port und Ziel.

Eine Adresse zählt als die einer Organisation, wenn eines ihrer Mitglieder die API von ihr aus verwendet hat: eine API-Sitzung (aufbewahrt, bis sie abläuft) oder eine erfolgreiche Passwort- oder OIDC-Anmeldung im Audit-Protokoll der Organisation. Anmeldungen der letzten 30 Tage zählen auch, wenn ihre Sitzung nicht mehr besteht; API-Tokens, die ohne Sitzung verwendet werden, zählen nicht.

## Einen Cluster aktualisieren {#upgrading-a-cluster}

Geräteprozesse halten ihre Tunnelaktivität über die Datenbankfunktion `ingest_tunnel_connections` fest. Führen Sie nach der Installation dieses Release wie bei jedem Release `rportd migrate --grant-to <application role> --grant-device-to <device role>` aus, damit die Geräterolle sie aufrufen darf. Ein Geräteprozess, dessen Rolle die Berechtigung fehlt, startet trotzdem: Er protokolliert einmal eine Warnung und behält seine Tunnelaktivität in seinem Ausgang, bis die Berechtigung erteilt ist.

Ein Geräteprozess eines früheren Release verweigert den Start, solange seine Rolle `ingest_tunnel_connections` ausführen darf (er lässt keine SECURITY-DEFINER-Funktion zu, die er nicht kennt). Aktualisieren Sie die Geräteprozesse, bevor Sie die Berechtigung erteilen, und um einen zurückzusetzen, entziehen Sie sie zuerst: `REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>`.

Um einen Geräteprozess auf eine Version vor diesem Release zurückzusetzen, nehmen Sie zuerst die Berechtigung zurück, denn ein Geräteprozess verweigert den Start, wenn seine Rolle eine Datenbankfunktion ausführen darf, die er nicht kennt:

```sql
REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>;
```
