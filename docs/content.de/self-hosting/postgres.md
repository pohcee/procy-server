---
title: "Postgres und Cluster (Vorschau)"
weight: 60
slug: postgres
source_hash: 59d229e863dce55e00b25760e45a42fd429e7e61265d1507aed0927edc4401e6
---
{{< toc >}}

Bewahren Sie die Daten eines selbst gehosteten Servers in Postgres statt in SQLite auf und betreiben Sie mehrere Server
(*Knoten*) mit einer gemeinsamen Datenbank. Darauf läuft [procy.sh](https://procy.sh). Sie brauchen es für
[Organisationen](/docs/self-hosting/multi-tenancy/), die Selbstregistrierung, [Richtlinien für Single
Sign-On](/docs/self-hosting/oidc/), [Nutzung und Abrechnung](/docs/self-hosting/payment-provider/) und Clustering. Ein einzelner
Server für ein Team braucht nichts davon: Ohne Abschnitt `[storage]` verwendet der Server weiterhin seine SQLite-Dateien.

{{< hint type=caution title="Vorschau" >}}
Postgres-Speicher und Clustering sind neu. Testen Sie Upgrades zuerst an einer Kopie Ihrer Datenbank.
{{< /hint >}}

## Was sich ändert {#what-changes}

Mit `[storage] backend = "postgres"` liegen alle Daten in Postgres: Benutzer, API-Tokens, Sitzungen, Client-Zugangsdaten,
Clients, Jobs, Zeitpläne, die Bibliothek, der Tresor, das Audit-Protokoll, Monitoring-Daten und Benachrichtigungen. Das
Datenverzeichnis enthält weiterhin Laufzeitdateien wie Uploads (und bei einem Geräteprozess dessen Postausgang).

* **Mandanten.** Jede Zeile gehört zu einem Mandanten (einer Organisation). Ein Server für eine Organisation hält alles im
  Mandanten `default`. Row-Level Security in Postgres hält Mandanten zusätzlich zu den eigenen Prüfungen des Servers getrennt.
* **Benutzer und Client-Zugangsdaten** werden in Postgres gespeichert. Die Einstellungen `auth`, `auth_file` und `auth_table` von
  `[server]`, die Einstellungen `auth`, `auth_file`, `auth_user_table`, `auth_group_table` und `auth_group_details_table` von
  `[api]` und der Abschnitt `[database]` werden abgelehnt. Anmeldung per Proxy-Header (`auth_header`) und `[plus-oauth]` werden
  nicht unterstützt. Verwalten Sie Benutzer mit `rportd user`, `rportd org`, der Oberfläche oder der API.
* **Client-Zugangsdaten werden gehasht** (argon2id): Das Passwort wird beim Anlegen einmal angezeigt.
* **Minimale Rechte.** Der Server verbindet sich als *Anwendungsrolle*, die die Tabellen nicht besitzt und kein Superuser ist;
  andernfalls verweigert er den Start, weil Row-Level Security nicht greifen würde. Ein separater *Schema-Eigentümer* führt die
  Migrationen aus.
* **Keine automatischen Migrationen.** Führen Sie nach jedem Upgrade `rportd migrate` aus.
* **Gemeinsame Geheimnisse.** Bei eingeschalteter API ist `[api] jwt_secret` erforderlich (es wird nicht in `data_dir` erzeugt,
  weil jeder Knoten Tokens mit demselben Geheimnis signieren und prüfen muss). Setzen Sie auch `[server] key_seed`: Ohne diesen
  Wert ändert sich der Fingerabdruck bei jedem Start.
* **Tresor.** Der Tresor mit Passphrase wird abgelehnt; verwenden Sie `kms`- oder `local`-Schlüssel (siehe [Der Tresor](#the-vault)).

## Die Datenbank einrichten {#set-up-the-database}

Der Server ist mit Postgres 17 getestet. Legen Sie einen Schema-Eigentümer, eine Anwendungsrolle und eine Datenbank an:

```sql
CREATE ROLE rport_owner LOGIN PASSWORD '…';
CREATE ROLE rport_app LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
CREATE DATABASE rport OWNER rport_owner;
```

Wenn Sie [Geräteprozesse](#node-roles) betreiben werden, legen Sie außerdem eine Geräteanmeldung an. Sie darf Mitglied keiner
Rolle sein:

```sql
CREATE ROLE rport_device LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
```

Konfigurieren Sie dann den Server:

```toml
[storage]
  backend = "postgres"
  ## Die Anwendungsrolle. Oder dsn_file = "/etc/rport/postgres-dsn", eine Datei mit der URL.
  dsn = "postgres://rport_app:…@db.example.com:5432/rport?sslmode=require"
  ## "all" (Standard): API und Client-Listener; "api": nur API; "device": nur Client-Listener.
  role = "all"
  ## Verbindungen, die dieser Prozess höchstens öffnet (Standard 20). Die Summe über alle Prozesse muss unter
  ## max_connections der Datenbank bleiben, mit etwas Reserve für Migrationen.
  max_open_conns = 20

[server]
  key_seed = "…"

[api]
  ## Bei Postgres erforderlich; auf jedem Knoten gleich (openssl rand -hex 32).
  jwt_secret = "…"

[vault]
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"

[cluster]
  ## Der Name dieses Knotens unter den Knoten, die sich die Datenbank teilen. Standard: der Hostname.
  #node_id = "node-1"
```

`node_id` hat bis zu 63 Buchstaben, Ziffern, `.`, `_` oder `-` und beginnt mit einem Buchstaben oder einer Ziffer. Ist der
Hostname keine gültige Knoten-ID (oder nicht lesbar), setzen Sie sie, sonst verweigert der Server den Start.

Legen Sie das Schema als Eigentümer an und erteilen Sie den Rollen, was sie brauchen:

```shell
rportd migrate -c /etc/rport/rportd.conf \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport?sslmode=require' \
  --grant-to rport_app --grant-device-to rport_device
```

Lassen Sie `--grant-device-to` weg, wenn Sie keine Geräteanmeldung haben. Ein erneutes `rportd migrate` meldet
`nothing to migrate`.

Fügen Sie den ersten Benutzer hinzu und starten Sie den Server:

```shell
rportd user add -c /etc/rport/rportd.conf -u admin -g Administrators
rportd -c /etc/rport/rportd.conf
```

Um mehrere Organisationen zu betreiben, legen Sie diese und ihre Administratoren stattdessen mit `rportd org` an; siehe
[Organisationen](/docs/self-hosting/multi-tenancy/).

## Upgrades {#upgrades}

Führen Sie nach der Installation eines neuen Releases denselben Befehl `rportd migrate` mit `--grant-to` und
`--grant-device-to` aus, bevor Sie die neue Version starten. Neue Releases fügen Tabellen und Funktionen hinzu, auf die die
Rollen Rechte brauchen; ein Knoten, dessen Rolle sie nicht hat, verweigert den Start (oder eine Funktion schlägt fehl) mit einer
Meldung, die die Abhilfe nennt. Eine doppelte Ausführung schadet nicht.

Aktualisieren Sie in einem Cluster die Geräteprozesse vor den API-Prozessen: Ein API-Prozess braucht möglicherweise etwas von
einem Geräteprozess, das ältere nicht bieten, etwa die Verbindungen des [Browser-Terminals](/docs/remote-access/terminal/) und
des [Remotedesktops](/docs/remote-access/remote-desktop/).

Ab 0.34 sind [Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/) ohne Einstellung eingeschaltet. Die
Geräterolle braucht Rechte auf die Funktionen, die mit ihnen in 0.33 hinzukamen und die derselbe Befehl `rportd migrate`
erteilt. Ohne sie startet ein Geräteprozess, bedient keine Tunnel zwischen Geräten und meldet das einmal in seinem Protokoll.
Solange einige Knoten noch ein älteres Release ausführen oder die Tunnel ausgeschaltet haben, funktionieren diese Tunnel für die
mit diesen Knoten verbundenen Geräte nicht. Alles andere funktioniert.

[Zugriffsanfragen](/docs/remote-access/access-requests/) brauchen jeden Knoten auf dem neuen Release und die Rechte der
Geräterolle auf `device_access_policies(text)` und `device_access_gating(text, text, text[])`, die derselbe Befehl
`rportd migrate` erteilt: Geräteprozesse lesen darüber, welche Geräte eine Genehmigung brauchen, um ihnen öffentliche Ports zu
verweigern, und halten fest, welchen genehmigungspflichtigen Client-Gruppen jedes Gerät beim Verbinden entspricht. Bis dahin
verweigert der Server das Einschalten von Zugriffsanfragen.

### Upgrade auf 0.52 {#upgrading-to-052}

0.52 fügt [direkte Verbindungen](/docs/devices/direct-connections/) hinzu. `rportd migrate` fügt die Tabellen `direct_connections`,
`direct_devices` und `direct_reports` hinzu, die Spalte `path` zu `doors` und zu `tunnel_connections` sowie eine neue Version von
`ingest_tunnel_connections`. Die Geräterolle braucht Rechte auf zwei neue Funktionen, `device_entry_doors_path(text, text)` und
`device_door_path(text, text)`: Führen Sie den Befehl wie immer mit `--grant-device-to` aus.

Aktualisieren Sie zuerst die Geräteprozesse. Solange nicht jeder Knoten 0.52 ausführt, schickt ein Knoten mit einer älteren Version die
Verbindungen von Tunneln zwischen Geräten über den Server und die eines Tunnels, der nur direkt läuft, gar nicht. Direkte Verbindungen
brauchen `stun_servers` im [Abschnitt `[direct]`](/docs/devices/direct-connections/#on-your-own-server) jedes Knotens.

### Zurück von 0.52 auf 0.51 {#going-back-from-052-to-051}

Ein Geräteprozess mit 0.51 verweigert den Start, solange seine Datenbankrolle Funktionen ausführen darf, die er nicht kennt, mit
einer Meldung, die sie nennt. Entziehen Sie diese Rechte, bevor der erste Knoten zurückgeht, als Eigentümer der Funktionen oder als
Superuser. Setzen Sie den Namen Ihrer Geräterolle anstelle von `procy_device` ein:

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors_path(text, text), device_door_path(text, text) FROM procy_device;
```

Stellen Sie dann die alte Version auf einem Knoten nach dem anderen ein. Um wieder vorwärtszugehen, führen Sie `rportd migrate` mit
`--grant-device-to` aus.

Tunnel, die direkt laufen, wenn möglich, laufen dann über den Server. Tunnel, die nur direkt laufen, und die von Webseiten hören auf.
Die Einstellungen bleiben erhalten und funktionieren wieder, wenn Sie zurück auf 0.52 sind.

### Upgrade auf 0.50 {#upgrading-to-050}

0.50 fügt [Backups](/docs/devices/backups/), Speicherorte, an denen Geräte nur hinzufügen können, und Speicherorte ohne
Schlüssel hinzu. `rportd migrate` fügt die Spalten `add_only` und `keyless` zu `storage_locations` hinzu, die Tabellen
`storage_backups`, `storage_backup_runs`, `storage_backup_sets`, `storage_backup_objects`, `storage_backup_alerts` und
`storage_backup_reports` sowie eine neue Version von `device_storage_report`. Nichts Neues für die Geräterolle.

Ein Knoten mit 0.49 neben 0.50 liest keine der neuen Tabellen. Er kennt keine Speicherorte, an denen Geräte nur
hinzufügen können. Deshalb lassen Tokens, die er für sie erstellt, Geräte Dateien ändern und löschen, und für Speicherorte
ohne Schlüssel erstellt er keine Tokens. Bringen Sie jeden Knoten auf 0.50, bevor Sie **Geräte können nur Dateien
hinzufügen** einschalten oder Backups hinzufügen.

### Zurück von 0.50 auf 0.49 {#going-back-from-050-to-049}

0.49 startet ohne SQL auf der Datenbank von 0.50: Stellen Sie einen Knoten nach dem anderen auf die alte Version. Backups
hören auf, und Speicherorte, an denen Geräte nur hinzufügen können, verhalten sich wie gewöhnliche, wie oben. Die bisher
kopierten Backups bleiben im Bucket.

### Upgrade auf 0.49 {#upgrading-to-049}

0.49 fügt [Kopien und Cloud-Laufwerke in Geräteprofilen](/docs/devices/device-profiles/#cloud-storage) hinzu. `rportd migrate`
fügt die Spalte `storage` zu `device_profiles` hinzu und `profile_id`, `profile_item_id` und `profile_folder` zu
`storage_copies` und `storage_drives`. Nichts Neues für die Geräterolle.

Bis jeder Knoten mit 0.49 läuft, lässt ein Knoten mit 0.48 noch zu, dass die Kopien und Cloud-Laufwerke eines Profils am Gerät
geändert oder gelöscht werden; ein Knoten mit 0.49 richtet sie dann wieder so ein, wie das Profil es sagt.

### Zurück von 0.49 auf 0.48 {#going-back-from-049-to-048}

0.48 startet ohne SQL auf der Datenbank von 0.49: Stellen Sie einen Knoten nach dem anderen auf die alte Version. Die Kopien und
Cloud-Laufwerke, die Profile angelegt haben, bleiben bestehen und funktionieren, folgen ihrem Profil aber erst wieder, wenn Sie
zurück auf 0.49 sind.

### Upgrade auf 0.48 {#upgrading-to-048}

0.48 fügt [Tunnel in Geräteprofilen](/docs/devices/device-profiles/#tunnels) hinzu. `rportd migrate` fügt die Spalte `tunnels` zu
`device_profiles` hinzu und `profile_id`, `profile_tunnel_id` und `profile_client_id` zu `doors`. Nichts Neues für die
Geräterolle.

Knoten mit 0.47 neben 0.48 sind harmlos: Sie leiten die Tunnel weiter wie jeden anderen und lassen die Tunnel eines Profils
unverändert, wenn sie es ändern.

### Zurück von 0.48 auf 0.47 {#going-back-from-048-to-047}

0.47 startet ohne SQL auf der Datenbank von 0.48: Stellen Sie einen Knoten nach dem anderen auf die alte Version. Die Tunnel,
die Profile angelegt haben, bleiben bestehen und funktionieren, folgen ihrem Profil aber erst wieder, wenn Sie zurück auf 0.48
sind.

### Upgrade auf 0.47 {#upgrading-to-047}

0.47 fügt [Geräteprofile](/docs/devices/device-profiles/) hinzu. `rportd migrate` fügt ihre Tabellen hinzu (`device_profiles`, `device_profile_groups`,
`device_profile_clients`, `device_settings`, `device_settings_status`).
Nichts Neues für die Geräterolle: Nur API-Prozesse verwenden diese Tabellen. Geräte, die mit einem Geräteprozess von
0.46 verbunden sind, erhalten keine Einstellungen vom Server, bis sie sich mit einem von 0.47 verbinden.

### Zurück von 0.47 auf 0.46 {#going-back-from-047-to-046}

0.46 startet ohne SQL auf der Datenbank von 0.47: Stellen Sie einen Knoten nach dem anderen auf die alte Version. Geräte,
die sich mit 0.46 verbinden, laufen mit dem, was in ihrer Konfigurationsdatei steht. Die Tabellen bleiben für die
Rückkehr zu 0.47 erhalten.

### Upgrade auf 0.45 {#upgrading-to-045}

0.45 fügt [gemeinsamen Speicher](/docs/remote-access/shared-storage/),
[Procy-Speicher](/docs/self-hosting/fine-tuning-the-server/#procy-storage) und
[Funktionen, die Betreiber einschalten](/docs/self-hosting/multi-tenancy/#operator-enabled-features), hinzu.
`rportd migrate` fügt ihre Tabellen hinzu (`organization_features`, `feature_requests`, `shared_storage`,
`shared_storage_rules`, `shared_storage_sessions`, `procy_storage_orgs`, `procy_storage_logs`) sowie die Funktion
`rport_operator_feature_requests(text)` für die Betreiberkonsole, die es den Rollen gewährt, die bereits die
Lesezugriffe der Betreiber ausführen. Nichts Neues für die Geräterolle: Nur API-Prozesse verwenden diese Tabellen.

Dieselbe Migration schaltet Desktop-Aufzeichnungen für jede Organisation ein, die jetzt Remotedesktops aufzeichnet,
sodass es wie bisher weitergeht; andere Organisationen brauchen einen Betreiber, der sie einschaltet.

Knoten mit 0.44 neben 0.45 lesen keine der neuen Tabellen: Sie bedienen keinen gemeinsamen Speicher, und sie lassen
Administratoren die Desktop-Aufzeichnung ohne die Betreiber einschalten. Aktualisieren Sie jeden Knoten, bevor Sie
gemeinsamen Speicher anbieten.

### Zurück von 0.45 auf 0.44 {#going-back-from-045-to-044}

0.44 startet ohne SQL auf der Datenbank von 0.45: Setzen Sie die alte Version auf einem Knoten nach dem anderen. Der
gemeinsame Speicher hält an: Die Laufwerke der Personen erhalten keinen Zugriff mehr, und Kopien und Cloud-Laufwerke
hinein halten an. Wenn Geräte in den gemeinsamen Speicher kopiert haben, listet 0.44 einen Speicherort
**Shared storage** (ID `shared`) ohne Bucket auf: Lassen Sie ihn, wie er ist. Nichts wird gelöscht, auch nicht im
Procy-Speicher, dessen Löschungen auf 0.45 warten. Die Tabellen bleiben für die Rückkehr zu 0.45.

### Upgrade auf 0.44 {#upgrading-to-044}

0.44 fügt [Cloud-Speicher](/docs/remote-access/cloud-storage/) hinzu. `rportd migrate` fügt seine Tabellen hinzu
(`storage_locations`, `storage_copies`, `storage_drives`, `storage_status`, `storage_pushes`) sowie zwei Funktionen für die
Geräterolle, `device_storage_report(text, text, jsonb)` und `device_storage_request_push(text, text, text)`, deren Rechte
derselbe Befehl mit `--grant-device-to` erteilt. Solange sie nicht erteilt sind, starten Geräteprozesse, speichern keinen
Status, den Geräte melden, und fordern bei API-Prozessen keine Einstellungen an: Geräte erhalten ihre Einstellungen dann nur,
wenn ein API-Prozess sie sendet (bei einer Änderung und alle 30 Minuten). Dienstkontoschlüssel werden nur in API-Prozessen,
die den Tresor haben, zu Tokens gemacht.

Knoten mit 0.43 neben 0.44 sind harmlos: Sie lesen keine der neuen Tabellen. Geräte, die mit einem Geräteprozess von 0.43
verbunden sind, beenden ihre Kopien und Cloud-Laufwerke (nichts wird gelöscht), bis sie sich wieder mit einem von 0.44
verbinden.

### Upgrade auf 0.38 {#upgrading-to-038}

0.38 kann [Remotedesktops aufzeichnen](/docs/remote-access/session-recording/#remote-desktops). `rportd migrate` fügt die
Tabellen `desktop_recording_parts` und `desktop_stores` (der Speicher, den jeder Knoten sieht) sowie Spalten in den
Aufzeichnungstabellen hinzu; keine neue Funktion und kein neues Recht für die Geräterolle. Die Bilder der Aufzeichnungen werden
außerhalb der Datenbank aufbewahrt, im [Speicher](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept), der
mit `[recordings] desktop_store` festgelegt ist und den sich jeder Knoten teilen muss. Aktualisieren Sie jeden Knoten, bevor ein
Administrator die Desktop-Aufzeichnung einschaltet: Der Server verweigert das Einschalten, solange ein Knoten eines früheren
Releases läuft oder ein Knoten einen anderen Speicher sieht.

Knoten mit 0.37 neben 0.38 sind für Desktop-Aufzeichnungen harmlos: Sie listen sie als Aufzeichnungen ohne Ausgabe auf, spielen
nichts davon ab, zählen nichts davon zu den Grenzen der Terminals, und ihre Aufbewahrungsregel löscht ihre Zeilen (0.38 löscht
die übrig gebliebenen Dateien einen Tag später). Aber sie öffnen Desktops unaufgezeichnet, auch wo Desktops aufgezeichnet werden
müssen: Deshalb wartet die Einstellung auf jeden Knoten.

0.38 fügt außerdem Genehmigungen für einen [aufgezeichneten Remotedesktop](/docs/remote-access/access-requests/#recorded-remote-desktop-only)
oder für beides (aufgezeichnete Sitzungen) hinzu: die Spalte `recorded_kind` der Richtlinien von Client-Gruppen, mit einem
Trigger, der sie leert, wenn `recorded_terminal_only` ausgeschaltet wird. Sie lassen sich erst wählen, wenn jeder Knoten 0.38
ausführt. Ein Knoten mit 0.37 lässt für sie nichts durch und liest eine Gruppe mit aufgezeichneten Desktops oder beidem als eine
nur mit aufgezeichneten Terminals; ändert er eine solche Gruppe, bleibt die Art erhalten, es sei denn, er schaltet die
Einstellung aus. Wo die Gruppen eines Geräts kein aufgezeichnetes Terminal zulassen (nur aufgezeichnete Desktops oder zusammen
nichts), beendet 0.38 die Genehmigungen eines aufgezeichneten Terminals und bricht deren Anfragen ab, auch solche, die ein Knoten
mit 0.37 stellt, innerhalb einer Minute.

### Zurück von 0.44 auf 0.43 {#going-back-from-044-to-043}

0.43 startet auf der Datenbank von 0.44, sobald die Geräterolle die Cloud-Speicher-Funktionen von 0.44 nicht mehr ausführen
darf (ein Geräteprozess von 0.43 startet nicht, wenn es eine Funktion gibt, die er nicht kennt):

```sql
-- Zurück von 0.44 auf 0.43: als Eigentümer des Schemas ausführen
REVOKE EXECUTE ON FUNCTION device_storage_report(text, text, jsonb),
  device_storage_request_push(text, text, text) FROM procy_device;
```

Stellen Sie dann die alte Version auf einem Knoten nach dem anderen ein, wie bei einem Upgrade. Geräte mit 0.44, die sich mit
einem Knoten von 0.43 verbinden, beenden alle ihre Kopien in den Cloud-Speicher und ihre Cloud-Laufwerke, auch die, die den
eigenen Google-Zugriff des Geräts verwenden. Nichts wird gelöscht: Bereits kopierte Dateien bleiben, wo sie sind, und die
Geräte behalten die Indizes der Kopien und die Caches der Laufwerke, mit den noch nicht hochgeladenen Dateien. Die
Speichertabellen bleiben für die Rückkehr zu 0.44 erhalten (`rportd migrate --grant-device-to procy_device` erteilt die Rechte
auf die Funktionen erneut); die Geräte machen dann dort weiter, wo sie aufgehört haben.

### Zurück von 0.42 auf 0.41 {#going-back-from-042-to-041}

0.41 startet und arbeitet ohne SQL auf der Datenbank von 0.42: Stellen Sie die alte Version auf einem Knoten nach dem anderen
ein, wie bei einem Upgrade. Entfernen Sie vorher `resume` aus dem Abschnitt `[connect]`, falls Sie es gesetzt haben: 0.41 kennt
die Einstellung nicht und startet nicht damit. Verbindungen enden dann wieder bei einer Unterbrechung, und auf der Website oder
über die API geöffnete Tunnel gehen verloren, wenn ein Geräteprozess neu startet.

### Zurück von 0.41 auf 0.40 {#going-back-from-041-to-040}

0.40 startet und arbeitet ohne SQL auf der Datenbank von 0.41: Stellen Sie die alte Version auf einem Knoten nach dem anderen
ein, wie bei einem Upgrade. Solange Sie wieder 0.40 ausführen, sind alle E-Mails auf Englisch, und die Sprache der Organisation
lässt sich weder sehen noch ändern; sie bleibt für die Rückkehr zu 0.41 erhalten.

### Zurück von 0.40 auf 0.39 {#going-back-from-040-to-039}

0.40 verwaltet die Tags und Labels von Geräten auf dem Server, und seine Migration lässt auch die Datenbank sie verwalten. 0.39
startet und arbeitet ohne SQL auf dieser Datenbank: Stellen Sie die alte Version auf einem Knoten nach dem anderen ein, wie bei
einem Upgrade. Was sich unterscheidet, solange Sie wieder 0.39 ausführen:

* Tags und Labels bleiben so, wie Procy sie hat. Geräte können sie nicht ändern, und das Bearbeiten auf der Website oder über die
  API antwortet mit „ok“, ändert aber nichts. Planen Sie Tag-Änderungen für die Zeit nach der Rückkehr zu 0.40.
* 0.39 kennt keine `label`-Regel: Eine Client-Gruppe mit einer solchen trifft kein Gerät, und das Speichern einer solchen Gruppe
  unter 0.39 entfernt die Regel. Notieren Sie diese Gruppen vor dem Zurückgehen und setzen Sie ihre Regeln unter 0.40 erneut.
* Die neuen Endpunkte (`/clients/{id}/access`, `/client-groups/preview`, das Hinzufügen eines einzelnen Geräts zu einer Gruppe,
  Mitglieder und Client-Gruppen von Benutzergruppen) antworten mit 404, und die Website blendet aus, was sie braucht.

Auch der Weg nach vorn braucht nichts. Gemischte Knoten verhalten sich während der Minute eines Upgrades genauso: Eine
Tag-Änderung, die ein Knoten mit 0.39 beantwortet, geht verloren.

### Zurück von 0.38 auf 0.37 {#going-back-from-038-to-037}

1. Bevor der erste Knoten zurückgeht, schalten Sie die Desktop-Aufzeichnung in jeder Organisation, die sie eingeschaltet hat, auf
   **Aus** oder benachrichtigen Sie deren Administratoren: 0.37 zeichnet keine Desktops auf und öffnet sie unaufgezeichnet, egal
   was die Einstellung sagt.
2. Stoppen Sie jeden Knoten mit 0.38 und führen Sie dann dies als Eigentümer des Schemas aus (die Rolle, die `rportd migrate`
   ausführt), für alle Organisationen auf einmal, bevor ein Knoten mit 0.37 startet. Bei gestoppten Knoten fragt niemand
   zwischen dem SQL und 0.37 etwas an oder genehmigt etwas. 0.37 kennt keine Genehmigungen eines aufgezeichneten Desktops oder
   aufgezeichneter Sitzungen: Das SQL beendet die laufenden und bricht die wartenden ab. Eine Client-Gruppe, die aufgezeichnete
   Desktops oder beides erlaubte, wird zu einer, die nur aufgezeichnete Terminals erlaubt, der engsten Einstellung, die 0.37
   kennt. Damit keine Genehmigung ein Terminal erlaubt, wo nur ein Desktop erlaubt war, beendet es außerdem die laufenden
   Genehmigungen des Geräts und eines aufgezeichneten Terminals und bricht deren wartende Anfragen ab, in Organisationen mit einer
   Gruppe nur für aufgezeichnete Desktops. Die Personen fragen erneut. Die Tabellen erzwingen Row-Level Security auch für ihren
   Eigentümer, daher hebt die Transaktion das für ihre eigenen Anweisungen auf und stellt es danach wieder her:

   ```sql
   -- Zurück von 0.38 auf 0.37: als Eigentümer des Schemas ausführen
   BEGIN;
   ALTER TABLE access_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies NO FORCE ROW LEVEL SECURITY;
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.37', end_reason = 'revoked'
    WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'approved' AND ended_at IS NULL
      AND ends_at > now();
   UPDATE access_requests SET state = 'cancelled', ended_at = now(), ended_by = 'going back to 0.37'
    WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'pending';
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.37', end_reason = 'revoked'
    WHERE kind IN ('device', 'recorded_terminal') AND state = 'approved' AND ended_at IS NULL AND ends_at > now()
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies
                         WHERE recorded_terminal_only AND recorded_kind = 'recorded_desktop');
   UPDATE access_requests SET state = 'cancelled', ended_at = now(), ended_by = 'going back to 0.37'
    WHERE kind IN ('device', 'recorded_terminal') AND state = 'pending'
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies
                         WHERE recorded_terminal_only AND recorded_kind = 'recorded_desktop');
   UPDATE access_request_policies SET recorded_kind = '' WHERE recorded_kind <> '';
   ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies FORCE ROW LEVEL SECURITY;
   COMMIT;
   ```

   Wählen Sie für eine Client-Gruppe erst wieder aufgezeichnete Desktops, wenn Sie wieder nach vorn gegangen sind.

3. Installieren Sie 0.37 auf jedem Knoten und starten Sie die Knoten. Starten Sie nie einen Knoten mit 0.37 auf einer Datenbank
   von 0.38, bevor das obige SQL gelaufen ist: 0.37 liest eine Gruppe nur für aufgezeichnete Desktops als eine nur für
   aufgezeichnete Terminals und würde dort Terminals durchlassen. Sonst muss sich in Postgres nichts ändern: 0.37 ignoriert die
   neuen Spalten und Tabellen, lässt die Desktop-Einstellung unverändert, wenn ein Administrator die der Terminals ändert, und
   zeigt Desktop-Aufzeichnungen als Aufzeichnungen ohne Ausgabe. Seine Aufbewahrungsregel löscht ihre Zeilen, wenn sie fällig
   sind.
4. Die Bilder bleiben im Speicher. 0.37 liest und löscht sie nicht. Um sie zu löschen, löschen Sie `desktop/` im Speicher (das
   Verzeichnis oder den Bucket); um sie für den Weg nach vorn zu behalten, lassen Sie sie liegen. Zurück auf 0.38 werden Dateien
   ohne Zeile einen Tag später gelöscht, die anderen lassen sich wie bisher abspielen.

### Upgrade auf 0.36 {#upgrading-to-036}

0.36 fügt [Ausfallsicherung für Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices),
[Genehmigungen nur für ein aufgezeichnetes Terminal](/docs/remote-access/access-requests/#recorded-terminal-only) und den
[Zugriff für Agenten](/docs/automation/agent-access/) hinzu. `rportd migrate` fügt deren Tabellen, die Spalte `kind` der
Zugriffsanfragen und die Einstellung `recorded_terminal_only` der Client-Gruppen hinzu. Ein Geräteprozess erhält zwei neue
Funktionen, `device_door_members` und `device_member_entry_doors`, erteilt mit `--grant-device-to`. Sie sind optional: Ohne sie
bedient ein Geräteprozess jeden Tunnel nur über sein erstes Eingangs- und Ausgangsgerät und meldet das einmal in seinem
Protokoll. Die Reihenfolge:

1. Führen Sie `rportd migrate --grant-device-to ROLE` mit dem neuen Release aus.
2. Aktualisieren Sie jeden Knoten, den Bootstrap-Knoten zuerst. Starten Sie zwischendurch keinen Knoten des älteren Releases neu:
   Sobald die Funktionen erteilt sind, verweigert sein Geräteprozess den Start, bis er aktualisiert ist.
3. Geben Sie erst dann einem Tunnel ein zweites Eingangs- oder Ausgangsgerät, schreiben Sie für eine Client-Gruppe
   aufgezeichnete Terminals vor oder schalten Sie den Agentenzugriff ein. Ein Knoten mit 0.35 bedient nur das erste Eingangs- und
   Ausgangsgerät eines Tunnels, kennt die Einstellung einer Client-Gruppe nicht (er lässt dort eine Genehmigung des Geräts durch)
   und hat keinen Agentenzugriff.

Ändert ein Plattformbetreiber die Agenten einer Organisation, deren Tokens oder die für sie veröffentlichten Tools, werden deren
Administratoren per E-Mail informiert, wie beim API-Token eines Dienstkontos.

### Zurück von 0.36 auf 0.35 {#going-back-from-036-to-035}

Führen Sie diese Schritte in dieser Reihenfolge aus:

1. Bevor der erste Knoten zurückgeht, führen Sie dies als Eigentümer des Schemas aus (die Rolle, die `rportd migrate` ausführt),
   für alle Organisationen auf einmal. 0.35 lässt auf jedem Gerät eine Genehmigung des Geräts durch und hat keine KI-Agenten;
   daher beendet das SQL die laufenden Genehmigungen des Geräts in Organisationen, in denen eine Client-Gruppe nur aufgezeichnete
   Terminals vorschreibt (diese Genehmigungen zählten als aufgezeichnetes Terminal), schaltet diese Einstellung aus, beendet die
   Genehmigungen der Agenten, bricht deren Anfragen ab und schaltet den Agentenzugriff aus. Genehmigungen eines aufgezeichneten
   Terminals bleiben erhalten und lassen in 0.35 nichts durch. Die Agenten, ihre Tokens und Tools bleiben für den Weg nach vorn
   erhalten. Die Tabellen erzwingen Row-Level Security auch für ihren Eigentümer, daher hebt die Transaktion das für ihre eigenen
   Anweisungen auf und stellt es danach wieder her:

   ```sql
   -- Zurück von 0.36 auf 0.35: als Eigentümer des Schemas ausführen
   BEGIN;
   ALTER TABLE access_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_settings NO FORCE ROW LEVEL SECURITY;
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.35', end_reason = 'revoked'
    WHERE kind = 'device' AND state = 'approved' AND ended_at IS NULL AND ends_at > now()
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies WHERE recorded_terminal_only);
   UPDATE access_request_policies SET recorded_terminal_only = false WHERE recorded_terminal_only;
   UPDATE access_requests r SET ended_at = now(), ended_by = 'going back to 0.35', end_reason = 'revoked'
    WHERE r.state = 'approved' AND r.ended_at IS NULL AND r.ends_at > now()
      AND (r.requested_by LIKE 'agent:%/%'
           OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = r.tenant_id AND a.request_id = r.id));
   UPDATE access_requests r SET state = 'cancelled'
    WHERE r.state = 'pending'
      AND (r.requested_by LIKE 'agent:%/%'
           OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = r.tenant_id AND a.request_id = r.id));
   UPDATE agent_settings SET enabled = false, updated_at = now(), updated_by = 'going back to 0.35' WHERE enabled;
   ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_settings FORCE ROW LEVEL SECURITY;
   COMMIT;
   ```

   Schalten Sie den Agentenzugriff oder die Einstellung erst wieder ein, wenn die Knoten 0.35 ausführen.

2. Entziehen Sie der Geräterolle die Rechte auf die Funktionen, die mit der Ausfallsicherung kamen, als Eigentümer der Funktionen
   oder als Superuser, bevor der erste Knoten zurückgeht. Ein Geräteprozess mit 0.35 verweigert den Start, solange seine Rolle sie
   ausführen darf. Setzen Sie den Namen Ihrer Geräterolle anstelle von `procy_device` ein:

   ```sql
   REVOKE EXECUTE ON FUNCTION device_door_members(text, text[]), device_member_entry_doors(text, text) FROM procy_device;
   ```

   Ab dann bedienen die noch laufenden Geräteprozesse mit 0.36 nur das erste Eingangsgerät jedes Tunnels zwischen Geräten; fahren
   Sie also sofort mit dem nächsten Schritt fort.

3. Installieren Sie 0.35 auf jedem Knoten, einen direkt nach dem anderen.

Die Tunnel behalten ihr erstes Eingangs- und Ausgangsgerät; die anderen bleiben in `door_members` erhalten und werden ignoriert.
Setzen Sie auf jedem Knoten, solange noch 0.36 installiert ist, auch die SQLite-Dateien in seinem Datenverzeichnis zurück (in
Postgres ändert das nichts):

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

Wo ein Knoten getrennte API- und Geräteprozesse ausführt, verwenden Sie die Konfigurationsdatei des Geräteprozesses: Sein
Datenverzeichnis enthält die Dateien.

Um nach vorn zu gehen, führen Sie `rportd migrate` erneut mit `--grant-device-to` aus, bevor Sie 0.36 starten, und setzen Sie
wieder, was Sie ausgeschaltet haben.

Für SQLite siehe [Zurück von 0.36 auf 0.35](/docs/self-hosting/quick-start/#going-back-from-036-to-035).

### Zurück von 0.35 auf 0.34 {#going-back-from-035-to-034}

Führen Sie diese Schritte in dieser Reihenfolge aus:

1. Schalten Sie Zugriffsanfragen für jede Client-Gruppe aus: Löschen Sie jede Richtlinie für Zugriffsanfragen, in der
   Weboberfläche oder mit `DELETE /api/v1/access-requests/policies/{group_id}`. 0.34 prüft keine Genehmigungen, und die
   Richtlinien bleiben für den Weg nach vorn nicht erhalten.
2. Führt `[oidc]` mehrere Anbieter auf, stellen Sie zuerst die Konfiguration mit einem einzigen Anbieter wieder her, wie unter
   [einen Cluster zurücksetzen](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster) beschrieben.
3. Entziehen Sie der Geräterolle die Rechte auf die Funktionen, die mit den Zugriffsanfragen kamen, als Eigentümer der Funktionen
   oder als Superuser, bevor der erste Knoten zurückgeht. Setzen Sie den Namen Ihrer Geräterolle anstelle von `procy_device` ein:

   ```sql
   REVOKE EXECUTE ON FUNCTION device_access_policies(text) FROM procy_device;
   REVOKE EXECUTE ON FUNCTION device_access_gating(text, text, text[]) FROM procy_device;
   ```

4. Installieren Sie 0.34 auf jedem Knoten, einen direkt nach dem anderen.

Ein Geräteprozess mit 0.35.0 hinterlässt die SQLite-Dateien in seinem Datenverzeichnis so, dass 0.34 sie öffnen kann. Einer mit
0.35.0-rc.1 hat `api_sessions.db` migriert, und 0.34 bricht dann beim Start mit `failed to open …/api_sessions.db: failed to
migrate DB to the latest version: file does not exist` ab. Führen Sie auf solchen Knoten, bevor 0.34 startet und solange noch
0.35 installiert ist, Folgendes aus:

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
```

Es ändert nur die SQLite-Dateien im Datenverzeichnis, nicht Postgres. Ein Geräteprozess hält in dieser Datei keine Sitzungen,
daher funktioniert es auch, `api_sessions.db` und die zugehörigen Dateien `-wal` und `-shm` zu löschen.

Um wieder nach vorn zu gehen, führen Sie `rportd migrate` mit `--grant-device-to` aus, bevor Sie 0.35 starten, und aktualisieren
Sie die Knoten direkt nacheinander: Ab dem Moment, in dem es gelaufen ist, verweigert ein Geräteprozess mit 0.34, der neu
startet, den Start, bis sein Knoten 0.35 ausführt. Legen Sie die Richtlinien für Zugriffsanfragen erneut fest.

Für SQLite siehe [Zurück von 0.35 auf 0.34](/docs/self-hosting/quick-start/#going-back-from-035-to-034).

### Zurück von 0.34 auf 0.33 {#going-back-from-034-to-033}

Bei 0.33 sind Tunnel zwischen Geräten ausgeschaltet, sofern die `rportd.conf` nichts anderes sagt. Wenn Sie sie verwenden, setzen
Sie zuerst auf jedem Knoten `enabled = true` in `[doors]`. Dasselbe gilt für die `rport.conf` auf einem Gerät, dessen Client
auf 0.33 zurückgeht. Die angelegten Tunnel bleiben in jedem Fall erhalten.

### Zurück von 0.33 oder später auf 0.32 {#going-back-from-033-or-later-to-032}

Enthält die `rportd.conf` `enabled = true` in `[doors]`, entfernen Sie das zuerst auf jedem Knoten: Mit Postgres startet 0.32
nicht damit. Haben Sie es nie gesetzt, ist nichts zu ändern: In 0.32 sind Tunnel zwischen Geräten ausgeschaltet.

Ein Geräteprozess mit 0.32 verweigert den Start, solange seine Datenbankrolle Funktionen ausführen darf, die er nicht kennt, mit
einer Meldung, die sie nennt. Entziehen Sie diese Rechte, bevor der erste Knoten zurückgeht, als Eigentümer der Funktionen oder
als Superuser. Setzen Sie den Namen Ihrer Geräterolle anstelle von `procy_device` ein:

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors(text, text), device_door(text, text), device_client_node(text, text)
  FROM procy_device;
```

Kommen Sie von 0.36 oder später, entziehen Sie auch die Rechte aus [Zurück auf 0.35](#going-back-from-036-to-035).

Um nach vorn zu gehen, führen Sie `rportd migrate` erneut mit `--grant-device-to` aus, bevor Sie 0.33 starten.

### Zurück von 0.32 auf 0.31 {#going-back-from-032-to-031}

Ein Geräteprozess mit 0.31 verweigert den Start, solange seine Datenbankrolle Funktionen ausführen darf, die er nicht kennt, mit
einer Meldung, die sie nennt. Entziehen Sie diese Rechte, bevor der erste Knoten zurückgeht, als Eigentümer der Funktionen oder
als Superuser. Setzen Sie den Namen Ihrer Geräterolle anstelle von `procy_device` ein:

```sql
REVOKE EXECUTE ON FUNCTION device_public_ports(text), ingest_port_openers(jsonb) FROM procy_device;
```

0.31 kennt die Einstellung [öffentliche Ports](/docs/self-hosting/fine-tuning-the-server/#public-ports) nicht: Ports einer
Organisation, die auf Aus oder Mit IP-Liste steht, können sich wieder für alle öffnen. Um nach vorn zu gehen, führen Sie
`rportd migrate` erneut mit `--grant-device-to` aus, bevor Sie 0.32 starten.

Mit SQLite startet 0.31 nicht auf einer Datenbank, die 0.32 verändert hat. Stellen Sie das Datenverzeichnis aus einer Sicherung
wieder her, die vor dem Upgrade erstellt wurde.

## Der Tresor {#the-vault}

```toml
[vault]
  ## "kms" oder "local" (bei Postgres erforderlich)
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"
  ## für "kms":
  #kms_key = "projects/<project>/locations/<location>/keyRings/<ring>/cryptoKeys/<key>"
```

Jeder Mandant erhält einen eigenen zufälligen Tresorschlüssel, der in Postgres gespeichert und mit einem 32-Byte-Schlüssel aus
einer lokalen Datei (`local`: hex oder base64; erzeugen Sie einen mit `openssl rand -hex 32`) oder mit einem Google-Cloud-KMS-
Schlüssel (`kms`, mit den Google Application Default Credentials, die Ver- und Entschlüsselungsrechte auf den Schlüssel
brauchen) verpackt ist. Der Tresor braucht keine Passphrase und kann nicht gesperrt werden.

{{< hint type=important >}}
**Sichern Sie den Verpackungsschlüssel.** Geht die Schlüsseldatei oder der KMS-Schlüssel verloren, ist der Tresor jedes Mandanten
verloren.
{{< /hint >}}

## Einen eigenständigen Server auf Postgres umziehen {#move-a-standalone-server-to-postgres}

`rportd import` kopiert die Daten eines **gestoppten** eigenständigen Servers in einen Mandanten. Es liest die Quelle nur und lehnt
ein Datenverzeichnis ab, das ein laufender Server noch belegt. Importieren Sie, bevor Sie die Postgres-Server starten (oder
während sie gestoppt sind): Anmeldungen und Schreibvorgänge im Tresor während eines Imports können mit importierten IDs
kollidieren.

```shell
rportd import -c /etc/rport/rportd.conf \
  --from /var/lib/rport --from-config /etc/rport/rportd.conf.sqlite \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport' \
  --with-history --dry-run
```

* `-c` ist die Konfiguration des Postgres-Servers, `--from` das alte Datenverzeichnis, `--from-config` die alte
  Konfigurationsdatei. Benutzer und Client-Zugangsdaten werden aus den alten Authentifizierungseinstellungen gelesen
  (Auth-Dateien, `auth` oder `[database]`-Tabellen bei SQLite).
* `--tenant` (Standard `default`) ist der Mandant, in den importiert wird. Mit `--dsn` (dem Schema-Eigentümer) wird er angelegt,
  falls er fehlt.
* `--with-history` kopiert außerdem Jobs, das Audit-Protokoll, Monitoring-Daten und Benachrichtigungen.
* `--dry-run` liest und prüft alles und gibt die Zahlen aus, schreibt aber nichts.
* Tresorwerte werden mit der alten Passphrase entschlüsselt und mit dem neuen Schlüssel des Mandanten verschlüsselt. Übergeben
  Sie die Passphrase in `RPORT_VAULT_PASSPHRASE` oder mit `--vault-passphrase-stdin` in der ersten Zeile der Standardeingabe.

Der Import läuft in einer Transaktion und gibt für jede Art von Daten aus, wie viele Zeilen er gelesen, hinzugefügt, als
vorhanden erkannt und übersprungen hat, mit Gründen. Ein erneuter Lauf fügt nichts Neues hinzu. Client-IDs, Zugangsdaten,
Passwörter, API-Tokens und Job-IDs bleiben erhalten, sodass Clients und Benutzer ohne Änderungen weitermachen. Benutzer behalten
auch ihre eigenen SSH-Schlüssel, es sei denn, der Mandant hat bereits einen anderen Benutzer dieses Namens.

Integrierte Bibliothekseinträge (etwa `client-update` und `os-updates`) gibt es einmal pro Mandant. Der Import kopiert keinen
integrierten Eintrag, den der Mandant bereits hat; er richtet die Zeitpläne und Jobs, die ihn verwenden, auf den Eintrag des
Mandanten aus und listet die zugeordneten IDs auf. Ihre eigenen Bibliothekseinträge behalten ihre IDs.

## Mehrere Knoten betreiben {#run-several-nodes}

Mehrere Knoten können sich eine Datenbank teilen und dieselben Benutzer, Organisationen, Geräte und Daten bedienen, hinter einem
Load Balancer. Knoten replizieren keine Daten untereinander: Die Datenbank ist der einzige gemeinsame Zustand, und jeder Knoten
ist dasselbe Binary.

### Was die Knoten gemeinsam haben {#what-the-nodes-share}

Geben Sie jedem Knoten:

* dasselbe `[api] jwt_secret`, damit ein von einem Knoten ausgestelltes Token von den anderen akzeptiert wird;
* denselben `[server] key_seed`, damit Geräte denselben Fingerabdruck sehen, egal welchen Knoten sie erreichen;
* denselben Verpackungsschlüssel für den Tresor (denselben `kms_key` oder dieselbe Schlüsseldatei);
* dieselbe `[server] url`, die öffentlichen Geräteadressen, die die Kopplung ausgibt;
* dieselben Werte für `purge_disconnected_clients` und `keep_disconnected_clients` (Gerätegrenzen werden damit gezählt);
* dieselbe Zeitzone (`TZ`): Zeitpläne lösen zur Cron-Zeit der Zone des Knotens aus;
* denselben Speicher für Desktop-Aufzeichnungen (ab Server 0.38.0): denselben `[recordings]
  desktop_bucket` oder ein `desktop_directory`, das ein gemeinsames Verzeichnis für alle Knoten ist (siehe
  [wo Desktop-Aufzeichnungen aufbewahrt werden](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept));
* eine **eigene** `[cluster] node_id`. Zwei Knoten mit derselben ID würden beide dieselben Clients beanspruchen.

### Knotenrollen {#node-roles}

`[storage] role` legt fest, was ein Prozess bedient:

| Rolle | Bedient | Datenbankanmeldung |
| --- | --- | --- |
| `all` (Standard) | die API, die Oberfläche und den Client-Listener | die Anwendungsrolle |
| `api` | die API und die Oberfläche; keinen Client-Listener | die Anwendungsrolle |
| `device` | nur den Client-Listener (`[api] address` muss leer sein) | die Geräterolle |

Ein **Geräteprozess** verbindet sich mit der eng gefassten Geräterolle: Er kann nur die Funktionen aufrufen, die Geräte brauchen
(Prüfung von Zugangsdaten, Client-Datensätze, Tunnelregeln, die Ingest-Funktionen), und nie Benutzer, Tokens, Sitzungen oder den
Tresor lesen. Was Geräte melden, geht in einen lokalen Postausgang (`outbox.db` in seinem Datenverzeichnis) und wird gebündelt an
die Datenbank geliefert, sodass nichts verloren geht, während die Datenbank kurz nicht erreichbar ist. Ein Geräteprozess braucht
weder `jwt_secret` noch `[vault]`. Ein Einbruch über den Client-Listener landet in einem Prozess, der keine Konten lesen kann.

Kleine Cluster können einen `all`-Prozess pro Knoten betreiben. Für die stärkste Isolation betreiben Sie auf jedem Knoten zwei
Prozesse desselben Binarys, unter verschiedenen Systembenutzern mit verschiedenen Datenbankanmeldungen: einen `api`-Prozess und
einen `device`-Prozess, beide mit derselben `node_id`.

### Aufrufe zwischen Knoten {#peer-calls}

Ohne Aufrufe zwischen Knoten darf nur **ein** Knoten Client-Verbindungen annehmen. Betreiben Sie ihn mit `role = "all"` und jeden
anderen Knoten mit `role = "api"`. Der `all`-Knoten hält eine Lease in der Datenbank; ein zweiter `all`-Knoten verweigert den
Start („node … accepts the client connections of this database“), bis der erste seit einer Minute gestoppt ist. API-Knoten
antworten bei Arbeit an Clients (Befehle, Skripte, Tunnel) mit „client is not connected“; schicken Sie diese Arbeit also an den
`all`-Knoten.

Mit Aufrufen zwischen Knoten nehmen beliebig viele Knoten Clients an, und jeder API-Prozess kann an jedem Client arbeiten: Er
schlägt in der Datenbank den Knoten nach, der die Verbindung des Clients hält, und reicht die Arbeit weiter (Befehle und Skripte
mit Live-Ausgabe, Uploads, Tunnel, Portprüfungen, Update-Status, Tags und Labels). Knoten rufen einander über HTTPS mit
gegenseitigem TLS auf:

```toml
[cluster]
  node_id = "node-1"
  region = "us-central1"            # nur zur Information
  ## Wo andere Knoten diesen Prozess erreichen (nur Prozesse mit Client-Listener).
  peer_address = "10.20.0.5:7443"
  #peer_listen = "0.0.0.0:7443"     # die zu bindende Adresse, falls nicht peer_address
  trust_domain = "rport"            # Standard
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/node.crt"
  key_file = "/etc/rport/peer/node.key"
```

Aufrufe zwischen Knoten sind eingeschaltet, wenn die Zertifikatsdateien gesetzt sind. Alle Zertifikate stammen von einer CA und
tragen die Knoten-ID und die Rollen des Prozesses als URIs `spiffe://<trust_domain>/role/<role>/node/<node_id>`: Rolle `api` für
einen Prozess, der Aufrufe macht, `device` für einen, der sie beantwortet, beide für einen `all`-Prozess. Ein Prozess antwortet
nur Aufrufern mit der Rolle `api`, sodass ein Geräteprozess keine anderen Knoten Befehle ausführen lassen kann, und ein Aufrufer
prüft, dass das antwortende Zertifikat das `device` des Knotens ist, den die Datenbank nennt. Zertifikatsdateien werden neu
gelesen, wenn sie sich ändern, sodass kurzlebige Zertifikate ohne Neustart erneuert werden können.

Das Ausstellen der Zertifikate liegt bei Ihrer Installation. Für Entwicklung und Tests erzeugen `rportd cluster ca` und
`rportd cluster cert` eine CA und Knotenzertifikate. Ebenfalls nur für die Entwicklung ersetzt `peer_secret_file` (ein
gemeinsames Geheimnis mit mindestens 16 Zeichen) mit `insecure_dev = true` die Zertifikate: einfaches HTTP, und jeder mit dem
Geheimnis kann sich als beliebige Rolle ausgeben. Halten Sie den Peer-Port nur für die eigenen Knoten des Clusters erreichbar.

### Ein API-Prozess und ein Geräteprozess {#an-api-process-and-a-device-process}

Die beiden Hälften eines Knotens, mit gemeinsamer `node_id`, gemeinsamem `key_seed` und gemeinsamer CA. Der API-Prozess:

```toml
[server]
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-api"

[api]
  address = "0.0.0.0:3000"
  base_url = "https://procy.example.com"
  jwt_secret = "…"
  doc_root = "/opt/procy/docroot"
  trusted_proxies = ["10.0.0.0/8"]

[storage]
  backend = "postgres"
  dsn_file = "/etc/rport/api-dsn"
  role = "api"

[vault]
  key_provider = "kms"
  kms_key = "projects/…/cryptoKeys/…"

[cluster]
  node_id = "node-1"
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/api.crt"
  key_file = "/etc/rport/peer/api.key"
```

Der Geräteprozess:

```toml
[server]
  address = "0.0.0.0:8080"
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-device"
  ## der eigene öffentliche Name dieses Knotens: hier geöffnete Tunnel werden darüber erreicht
  tunnel_host = "node-1.connect.example.com"
  used_ports = ['20000-30000']

[api]
  address = ""

[storage]
  backend = "postgres"
  dsn_file = "/etc/rport/device-dsn"
  role = "device"

[cluster]
  node_id = "node-1"
  peer_address = "10.20.0.5:7443"
  peer_listen = "0.0.0.0:7443"
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/device.crt"
  key_file = "/etc/rport/peer/device.key"
```

Wenn Sie [Nutzungsmessung oder Abrechnung](/docs/self-hosting/payment-provider/) einschalten, setzen Sie `[metering]` und
`[billing]` in beiden Prozessen: Auch Geräteprozesse zählen Tunnel-Bytes und setzen Transferlimits durch.

### Load Balancer {#load-balancer}

Verwenden Sie zwei Hostnamen, zum Beispiel `procy.example.com` für Oberfläche und API und `connect.example.com` für Geräte.

* **Oberfläche und API** gehen an die API-Prozesse (oder `all`-Prozesse). Halten Sie sie nah an der Datenbank: Eine API-Anfrage
  stellt viele Abfragen hintereinander, daher ist ein API-Prozess eine Region entfernt deutlich langsamer.
* **Geräte** gehen an die Geräteprozesse (oder `all`-Prozesse) jeder Region. Geräteverbindungen sind langlebige Websockets:
  Setzen Sie das Backend-Timeout deutlich über das Keepalive des Clients und leeren Sie Verbindungen langsam, wenn ein Knoten
  wegfällt. Geräte verbinden sich von selbst mit einem anderen Knoten.
* **TLS** endet am Load Balancer; tragen Sie seine Adressen in `trusted_proxies` der API-Prozesse ein. Hinter einem Load
  Balancer scheinen alle Geräte von seinen Adressen zu kommen; setzen Sie daher `max_failed_login = 0` in `[server]` der
  Geräteprozesse, sonst sperrt das falsche Passwort eines Geräts alle aus (siehe
  [den Server absichern](/docs/self-hosting/securing-the-server/)).
* **Tunnel** umgehen den Load Balancer: Ein Port-Tunnel wird über den `tunnel_host` des Knotens erreicht, der ihn hält, plus
  seinen Port. Geben Sie daher jedem Geräteknoten einen eigenen öffentlichen Namen und öffnen Sie seine `used_ports` in der
  Firewall. Ports werden pro Knoten vergeben. [Tunnel auf Subdomains](/docs/remote-access/tunnels-on-subdomains/) werden noch
  nicht pro Knoten eingerichtet.

Manche Zustände bleiben in dem API-Prozess, der sie erzeugt hat. Bedienen mehrere API-Prozesse die Oberfläche, muss der Load
Balancer die Anfragen eines Benutzers an denselben Prozess schicken (Session-Affinität), und zwar für:

* die Zwei-Faktor-Anmeldung: Den bei der Anmeldung gesendeten Code kennt nur der Prozess, der ihn gesendet hat;
* Anmeldeversuche und Sperren: Jeder Prozess zählt fehlgeschlagene Anmeldungen für sich;
* Kopplungscodes für Geräte;
* die Live-Ausgabe von Jobs in der Oberfläche (Websockets) und laufende Uploads.

### Wie die Knoten synchron bleiben {#how-the-nodes-stay-in-sync}

* **Caches.** Jeder Knoten speichert Clients und API-Sitzungen zwischen. Eine Änderung auf einem Knoten erreicht die anderen
  innerhalb von etwa einer Sekunde über einen Änderungsfeed in der Datenbank (`NOTIFY` plus Polling). Eine auf einem Knoten
  widerrufene Sitzung (Abmeldung, Passwortänderung, gelöschter Benutzer) wird von den anderen abgelehnt. Ein Knoten, der einen
  geänderten Client oder Zeitplan nicht lesen kann, versucht es alle paar Sekunden erneut, bis es gelingt.
* **Hintergrundarbeit.** Aufräumarbeiten, das Bereinigen der Bibliothek, Zusammenfassungen der Nutzungsmessung und
  Abrechnungsjobs laufen jeweils auf einem Knoten: Ein Knoten nimmt eine Lease in der Datenbank und erneuert sie; stoppt er,
  übernimmt ein anderer innerhalb von etwa anderthalb Intervallen.
* **Zeitpläne.** Jeder Knoten kennt jeden Zeitplan. Jede Ausführung wird in der Datenbank festgehalten, bevor sie beginnt, und
  startet daher nur einmal, egal wie viele Knoten sie starten sollen. Ohne Aufrufe zwischen Knoten startet nur der `all`-Knoten
  Ausführungen.
* **Verbundene Geräte.** Geräteprozesse halten jede Verbindung in der Datenbank fest und erneuern sie alle 20 Sekunden. Verbindet
  sich ein Gerät mit einem zweiten Knoten, ersetzt das seine ältere Sitzung. Fällt ein Knoten aus, ohne sich abzumelden, werden
  seine Geräte innerhalb von etwa einer Minute als getrennt angezeigt.
* **Neustart eines Knotens.** Seine Geräte verbinden sich nach etwa 5 bis 16 Sekunden erneut, vielleicht mit einem anderen
  Knoten. Arbeit für ein Gerät, das seine Verbindung vor weniger als etwa 30 Sekunden verloren hat (Befehle, Skripte, Tunnel,
  Uploads, Terminals), wartet bis zu etwa 20 Sekunden darauf und schlägt mit „client is not connected“ fehl, wenn das Gerät
  länger braucht. Ein Befehl, der das Gerät erreicht haben könnte, wird nie zweimal gesendet: Bricht die Verbindung zwischen den
  Knoten vor der Antwort ab, sagt die Fehlermeldung, dass unbekannt ist, ob der Befehl ausgeführt wurde.
* **Tunnel nach einem Neustart.** Die Tunnel eines Geräts kommen zurück, wenn es sich wieder verbindet, mit dem neu gestarteten
  Knoten oder einem anderen: Der Knoten liest sie aus der Datenbank, ein Geräteprozess auch aus seinem Postausgang, sodass ein
  kurz vor dem Neustart geschlossener Tunnel geschlossen bleibt. Jeder wird erneut geprüft, als würde er jetzt geöffnet (siehe
  [wenn sich das Gerät wieder verbindet](/docs/remote-access/managing-tunnels/#when-the-device-reconnects)). Knoten mit 0.41
  und älter tun das nicht; ein Cluster mit beiden bringt Tunnel nur auf den neueren Knoten zurück. Es braucht keine Migration
  und kein neues Recht für die Geräterolle. Ein Geräteprozess liefert seinen Postausgang aus, bevor er stoppt, und beantwortet
  das Schließen eines Tunnels, sobald die Datenbank es hat. Seine Postausgangsdatei erhält beim ersten Start einen Index der
  Client-Zustände; 0.41 kann die Datei weiterhin verwenden. Solange der Cluster Knoten beider Versionen hat, verschieben Sie
  keine Geräte zwischen Organisationen: Ein von 0.41 geschriebener Tunnel hält seine Organisation nicht fest, daher könnte ein
  neuerer Knoten ihn in der neuen Organisation des Geräts wieder starten.

### Einen Cluster betreiben {#operating-a-cluster}

* **Lange Transaktionen halten jeden Knoten auf.** Eine in der Datenbank offen gelassene Transaktion (eine untätige
  `psql`-Sitzung, die etwas geändert hat, ein langer Import) verzögert den Änderungsfeed, bis sie endet; die Knoten
  protokollieren eine Warnung. Setzen Sie `idle_in_transaction_session_timeout` in der Datenbank und wählen Sie lieber einen
  Datenbankserver, der nicht auch lange Transaktionen für andere Anwendungen ausführt.
* **Der Änderungsfeed reicht drei Tage zurück.** Ein länger gestoppter (oder von der Datenbank abgeschnittener) Knoten lädt
  neu, was er zwischenspeichert.
* **Nach dem Wiederherstellen eines Dumps in einen anderen Postgres-Server** führen Sie `rportd migrate` aus, bevor Sie die
  Knoten starten: Es setzt den Änderungsfeed zurück, dessen Transaktions-IDs vom alten Server stammen. Bis dahin verweigern
  die Knoten den Start.
* **Ist die Datenbank nicht erreichbar**, behalten verbundene Geräte ihre Sitzungen und Tunnel, und Geräteprozesse sammeln
  Ergebnisse in ihrem Postausgang. Neue Geräteverbindungen werden abgelehnt und erneut versucht, und Oberfläche und API geben
  Fehler zurück.
* **Welcher Knoten was bedient.** Die Seite **Servers** der Betreiberkonsole listet die Knoten mit Client-Listener auf, mit
  Status, Version, verbundenen Geräten und Datenverkehr ([Organisationen](/docs/self-hosting/multi-tenancy/)).

## Organisationen, Registrierung und Abrechnung {#organizations-signup-and-billing}

Diese brauchen Postgres und haben eigene Seiten:

* [Organisationen](/docs/self-hosting/multi-tenancy/): Plattformbetreiber, Organisationen, Mitglieder mehrerer Organisationen,
  Gerätegrenzen und Selbstregistrierung.
* [Nutzung, Tarife und Zahlungen](/docs/self-hosting/payment-provider/): Nutzungsmessung, Abrechnungstarife, Transferlimits und
  Stripe.
* [Mit Google oder Microsoft anmelden](/docs/self-hosting/oidc/): für Plattformbetreiber erforderlich.

## Entwicklung {#developing}

`go run ./server/storage/postgres/pgtest/devdb` startet ein Wegwerf-Postgres ohne Docker und gibt einen `[storage]`-Abschnitt
dafür aus. Führen Sie die Postgres-Tests mit `make test-postgres` aus oder mit `RPORT_TEST_POSTGRES_URL`, gesetzt auf eine
Superuser-URL; ohne sie werden sie übersprungen.
