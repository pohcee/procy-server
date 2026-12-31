---
title: "Postgres e cluster (anteprima)"
weight: 60
slug: postgres
source_hash: 59d229e863dce55e00b25760e45a42fd429e7e61265d1507aed0927edc4401e6
---
{{< toc >}}

Conserva i dati di un server self-hosted in Postgres invece che in SQLite ed esegui più server (*nodi*) su un unico
database condiviso. È ciò su cui gira [procy.sh](https://procy.sh). Ti serve per le
[organizzazioni](/docs/self-hosting/multi-tenancy/), la registrazione self-service, le [politiche di single
sign-on](/docs/self-hosting/oidc/), [utilizzo e fatturazione](/docs/self-hosting/payment-provider/) e il clustering.
Un singolo server per un solo team non ha bisogno di nulla di tutto questo: senza una sezione `[storage]` il server
continua a usare i suoi file SQLite.

{{< hint type=caution title="Anteprima" >}}
Lo storage su Postgres e il clustering sono nuovi. Prova prima gli aggiornamenti su una copia del tuo database.
{{< /hint >}}

## Cosa cambia {#what-changes}

Con `[storage] backend = "postgres"` tutti i dati risiedono in Postgres: utenti, token API, sessioni, credenziali dei
client, client, job, pianificazioni, la libreria, la cassaforte, il registro di audit, i dati di monitoraggio e le
notifiche. La directory dei dati contiene ancora i file di runtime, come i caricamenti (e, su un processo dei
dispositivi, la sua outbox).

* **Tenant.** Ogni riga appartiene a un tenant (un’organizzazione). Un server per una sola organizzazione tiene tutto
  nel tenant `default`. La sicurezza a livello di riga di Postgres tiene separati i tenant, in aggiunta ai controlli
  propri del server.
* **Utenti e credenziali dei client** sono memorizzati in Postgres. Le impostazioni `auth`, `auth_file` e `auth_table`
  di `[server]`, le impostazioni `auth`, `auth_file`, `auth_user_table`, `auth_group_table` e
  `auth_group_details_table` di `[api]` e la sezione `[database]` vengono rifiutate. L’accesso tramite header di un
  proxy (`auth_header`) e `[plus-oauth]` non sono supportati. Gestisci gli utenti con `rportd user`, `rportd org`,
  l’interfaccia o l’API.
* **Le credenziali dei client vengono memorizzate come hash** (argon2id): la password viene mostrata una sola volta, al
  momento della creazione.
* **Privilegio minimo.** Il server si connette come *ruolo applicativo*, che non è proprietario delle tabelle e non è
  un superuser; in caso contrario si rifiuta di partire, perché la sicurezza a livello di riga non si applicherebbe. Un
  *proprietario dello schema* separato esegue le migrazioni.
* **Nessuna migrazione automatica.** Esegui `rportd migrate` dopo ogni aggiornamento.
* **Segreti condivisi.** Con l’API attiva, `[api] jwt_secret` è obbligatorio (non viene generato in `data_dir`,
  perché ogni nodo deve firmare e verificare i token con lo stesso segreto). Imposta anche `[server] key_seed`: senza,
  l’impronta cambia a ogni avvio.
* **Cassaforte.** La cassaforte con passphrase viene rifiutata; usa chiavi `kms` o `local` (vedi
  [La cassaforte](#the-vault)).

## Configurare il database {#set-up-the-database}

Il server è testato con Postgres 17. Crea un proprietario dello schema, un ruolo applicativo e un database:

```sql
CREATE ROLE rport_owner LOGIN PASSWORD '…';
CREATE ROLE rport_app LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
CREATE DATABASE rport OWNER rport_owner;
```

Se eseguirai [processi dei dispositivi](#node-roles), crea anche un login per i dispositivi. Non deve essere membro di
alcun ruolo:

```sql
CREATE ROLE rport_device LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
```

Poi configura il server:

```toml
[storage]
  backend = "postgres"
  ## Il ruolo applicativo. Oppure dsn_file = "/etc/rport/postgres-dsn", un file che contiene l’URL.
  dsn = "postgres://rport_app:…@db.example.com:5432/rport?sslmode=require"
  ## "all" (predefinito): API e listener dei client; "api": solo API; "device": solo listener dei client.
  role = "all"
  ## Numero massimo di connessioni che questo processo apre (predefinito 20). La somma su tutti i processi deve restare
  ## sotto il max_connections del database, con qualche connessione di riserva per le migrazioni.
  max_open_conns = 20

[server]
  key_seed = "…"

[api]
  ## Obbligatorio su Postgres; uguale su ogni nodo (openssl rand -hex 32).
  jwt_secret = "…"

[vault]
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"

[cluster]
  ## Il nome di questo nodo tra i nodi che condividono il database. Predefinito: l’hostname.
  #node_id = "node-1"
```

`node_id` ha fino a 63 caratteri tra lettere, cifre, `.`, `_` o `-`, e inizia con una lettera o una cifra. Se
l’hostname non è un id di nodo valido (o non può essere letto), impostalo, altrimenti il server si rifiuta di partire.

Crea lo schema come proprietario e concedi ai ruoli ciò di cui hanno bisogno:

```shell
rportd migrate -c /etc/rport/rportd.conf \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport?sslmode=require' \
  --grant-to rport_app --grant-device-to rport_device
```

Ometti `--grant-device-to` se non hai un login per i dispositivi. Eseguendo di nuovo `rportd migrate` ottieni
`nothing to migrate`.

Aggiungi il primo utente e avvia il server:

```shell
rportd user add -c /etc/rport/rportd.conf -u admin -g Administrators
rportd -c /etc/rport/rportd.conf
```

Per gestire più organizzazioni, crea invece le organizzazioni e i loro amministratori con `rportd org`; vedi
[organizzazioni](/docs/self-hosting/multi-tenancy/).

## Aggiornamenti {#upgrades}

Dopo aver installato una nuova release, esegui lo stesso comando `rportd migrate`, con `--grant-to` e
`--grant-device-to`, prima di avviare la nuova versione. Le nuove release aggiungono tabelle e funzioni su cui i ruoli
hanno bisogno di diritti; un nodo il cui ruolo non li ha si rifiuta di partire (o una funzionalità non funziona) con un
messaggio che indica la soluzione. Eseguirlo due volte non fa danni.

In un cluster, aggiorna i processi dei dispositivi prima dei processi API: un processo API può avere bisogno di
qualcosa da un processo dei dispositivi che quelli più vecchi non offrono, come le connessioni del
[terminale nel browser](/docs/remote-access/terminal/) e del [desktop remoto](/docs/remote-access/remote-desktop/).

Dalla 0.34, i [tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/) sono attivi senza bisogno di
un’impostazione. Il ruolo dei dispositivi ha bisogno dei diritti sulle funzioni arrivate con essi nella 0.33, che lo
stesso comando `rportd migrate` concede. Senza, un processo dei dispositivi si avvia, non serve tunnel tra dispositivi
e lo segnala una volta nel suo log. Finché alcuni nodi eseguono ancora una release precedente, o hanno questi tunnel
disattivati, i tunnel non funzionano per i dispositivi connessi a quei nodi. Tutto il resto sì.

Le [richieste di accesso](/docs/remote-access/access-requests/) richiedono che tutti i nodi siano sulla nuova release,
e i diritti del ruolo dei dispositivi su `device_access_policies(text)` e
`device_access_gating(text, text, text[])`, che lo stesso comando `rportd migrate` concede: i processi dei dispositivi
leggono tramite queste funzioni quali dispositivi richiedono approvazione, per rifiutare loro le porte pubbliche, e
registrano a quali gruppi di client che richiedono approvazione corrisponde ogni dispositivo quando si connette. Fino
ad allora il server si rifiuta di attivare le richieste di accesso.

### Aggiornare alla 0.52 {#upgrading-to-052}

La 0.52 aggiunge le [connessioni dirette](/docs/devices/direct-connections/). `rportd migrate` aggiunge le tabelle
`direct_connections`, `direct_devices` e `direct_reports`, la colonna `path` a `doors` e a `tunnel_connections`, e una nuova
versione di `ingest_tunnel_connections`. Il ruolo dei dispositivi ha bisogno dei diritti su due nuove funzioni,
`device_entry_doors_path(text, text)` e `device_door_path(text, text)`: esegui il comando con `--grant-device-to`, come sempre.

Aggiorna prima i processi dei dispositivi. Finché non tutti i nodi hanno la 0.52, un nodo più vecchio fa passare dal server le
connessioni dei tunnel tra dispositivi, e non fa passare nessuna connessione di un tunnel che va solo direttamente. Le connessioni
dirette richiedono `stun_servers` nella [sezione `[direct]`](/docs/devices/direct-connections/#on-your-own-server) di ogni nodo.

### Tornare dalla 0.52 alla 0.51 {#going-back-from-052-to-051}

Un processo dei dispositivi della 0.51 si rifiuta di avviarsi finché il suo ruolo del database può eseguire funzioni che non
conosce, con un messaggio che le nomina. Prima che il primo nodo torni indietro, togli quei diritti, come proprietario delle
funzioni o come superutente. Metti il nome del tuo ruolo dei dispositivi al posto di `procy_device`:

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors_path(text, text), device_door_path(text, text) FROM procy_device;
```

Poi imposta la vecchia versione su un nodo dopo l’altro. Per tornare avanti, esegui `rportd migrate` con `--grant-device-to`.

I tunnel che vanno direttamente quando possibile passano allora dal server. I tunnel che vanno solo direttamente, e quelli da
pagine web, si fermano. Le impostazioni restano, e funzionano di nuovo quando torni alla 0.52.

### Aggiornare alla 0.50 {#upgrading-to-050}

La 0.50 aggiunge i [backup](/docs/devices/backups/), le posizioni di archiviazione di sola aggiunta e le posizioni senza
chiave. `rportd migrate` aggiunge le colonne `add_only` e `keyless` a `storage_locations`, le tabelle `storage_backups`,
`storage_backup_runs`, `storage_backup_sets`, `storage_backup_objects`, `storage_backup_alerts` e
`storage_backup_reports`, e una nuova versione di `device_storage_report`. Niente di nuovo per il ruolo dei dispositivi.

Un nodo della 0.49 accanto a uno della 0.50 non legge nessuna delle nuove tabelle. Non conosce le posizioni di sola
aggiunta, quindi i token che crea per esse permettono ai dispositivi di modificare ed eliminare file, e non crea token
per le posizioni senza chiave. Aggiorna tutti i nodi prima di attivare **I dispositivi possono solo aggiungere file** o
di aggiungere backup.

### Tornare dalla 0.50 alla 0.49 {#going-back-from-050-to-049}

La 0.49 si avvia sul database della 0.50 senza SQL: imposta la vecchia versione su un nodo dopo l’altro. I backup si
fermano, e le posizioni di sola aggiunta si comportano come quelle normali, come sopra. I backup già copiati restano nel
bucket.

### Aggiornare alla 0.49 {#upgrading-to-049}

La 0.49 aggiunge le [copie e unità cloud nei profili dei dispositivi](/docs/devices/device-profiles/#cloud-storage).
`rportd migrate` aggiunge la colonna `storage` a `device_profiles`, e `profile_id`, `profile_item_id` e `profile_folder` a
`storage_copies` e `storage_drives`. Niente di nuovo per il ruolo dei dispositivi.

Finché non tutti i nodi hanno la 0.49, un nodo della 0.48 permette ancora di modificare o eliminare sul dispositivo le copie e le
unità cloud di un profilo; un nodo della 0.49 le reimposta poi come dice il profilo.

### Tornare dalla 0.49 alla 0.48 {#going-back-from-049-to-048}

La 0.48 si avvia sul database della 0.49 senza SQL: imposta la vecchia versione su un nodo dopo l’altro. Le copie e le unità cloud
create dai profili restano e funzionano, ma non seguono più il loro profilo finché non torni alla 0.49.

### Aggiornare alla 0.48 {#upgrading-to-048}

La 0.48 aggiunge i [tunnel nei profili dei dispositivi](/docs/devices/device-profiles/#tunnels). `rportd migrate` aggiunge
la colonna `tunnels` a `device_profiles`, e `profile_id`, `profile_tunnel_id` e `profile_client_id` a `doors`. Niente di
nuovo per il ruolo dei dispositivi.

Nodi della 0.47 accanto a nodi della 0.48 non creano problemi: inoltrano questi tunnel come tutti gli altri e, quando
modificano un profilo, lasciano invariati i suoi tunnel.

### Tornare dalla 0.48 alla 0.47 {#going-back-from-048-to-047}

La 0.47 si avvia sul database della 0.48 senza SQL: imposta la vecchia versione su un nodo dopo l’altro. I tunnel creati
dai profili restano e funzionano, ma non seguono più il loro profilo finché non torni alla 0.48.

### Aggiornare alla 0.47 {#upgrading-to-047}

La 0.47 aggiunge i [profili dei dispositivi](/docs/devices/device-profiles/). `rportd migrate` aggiunge le loro tabelle (`device_profiles`, `device_profile_groups`,
`device_profile_clients`, `device_settings`, `device_settings_status`).
Niente di nuovo per il ruolo dei dispositivi: solo i processi API usano queste tabelle. I dispositivi connessi a un
processo dei dispositivi della 0.46 non ricevono impostazioni dal server finché non si riconnettono a uno della 0.47.

### Tornare dalla 0.47 alla 0.46 {#going-back-from-047-to-046}

La 0.46 si avvia sul database della 0.47 senza SQL: imposta la vecchia versione su un nodo dopo l’altro. I dispositivi
che si connettono alla 0.46 seguono ciò che dice il loro file di configurazione. Le tabelle restano per quando torni alla
0.47.

### Aggiornare alla 0.45 {#upgrading-to-045}

La 0.45 aggiunge l’[archiviazione condivisa](/docs/remote-access/shared-storage/), lo [spazio
Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage) e le [funzionalità attivate dagli
operatori](/docs/self-hosting/multi-tenancy/#operator-enabled-features). `rportd migrate` aggiunge le loro tabelle
(`organization_features`, `feature_requests`, `shared_storage`, `shared_storage_rules`, `shared_storage_sessions`,
`procy_storage_orgs`, `procy_storage_logs`) e la funzione `rport_operator_feature_requests(text)` per la console degli
operatori, che concede ai ruoli che eseguono già le letture degli operatori. Niente di nuovo per il ruolo dei
dispositivi: solo i processi API usano queste tabelle.

La stessa migrazione attiva le registrazioni dei desktop per ogni organizzazione che oggi registra i desktop remoti,
così continuano come prima; le altre organizzazioni hanno bisogno che un operatore le attivi.

I nodi della 0.44 accanto alla 0.45 non leggono nessuna delle nuove tabelle: non servono l’archiviazione condivisa e
permettono agli amministratori di attivare la registrazione dei desktop senza gli operatori. Aggiorna tutti i nodi
prima di offrire l’archiviazione condivisa.

### Tornare dalla 0.45 alla 0.44 {#going-back-from-045-to-044}

La 0.44 si avvia sul database della 0.45 senza SQL: imposta la vecchia versione su un nodo dopo l’altro. L’archiviazione
condivisa si ferma: le unità delle persone non ricevono più accesso, e copie e unità cloud al suo interno si fermano. Se
i dispositivi copiavano nell’archiviazione condivisa, la 0.44 elenca una posizione di archiviazione **Shared storage**
(id `shared`) senza bucket: lasciala com’è. Non viene eliminato nulla, nemmeno nello spazio Procy, le cui eliminazioni
aspettano la 0.45. Le tabelle restano per quando tornerai alla 0.45.

### Aggiornare alla 0.44 {#upgrading-to-044}

La 0.44 aggiunge l’[archiviazione cloud](/docs/remote-access/cloud-storage/). `rportd migrate` aggiunge le sue tabelle
(`storage_locations`, `storage_copies`, `storage_drives`, `storage_status`, `storage_pushes`) e due funzioni per il
ruolo dei dispositivi, `device_storage_report(text, text, jsonb)` e `device_storage_request_push(text, text, text)`, che
lo stesso comando concede con `--grant-device-to`. Finché non vengono concesse, i processi dei dispositivi si avviano,
non conservano alcuno stato segnalato dai dispositivi e non chiedono impostazioni ai processi API: i dispositivi
ricevono allora le loro solo quando un processo API le invia (a ogni modifica e ogni 30 minuti). Le chiavi degli
account di servizio vengono trasformate in token solo nei processi API, che hanno la cassaforte.

I nodi della 0.43 accanto alla 0.44 non fanno danni: non leggono nessuna delle nuove tabelle. I dispositivi connessi a
un processo dei dispositivi della 0.43 fermano le loro copie e unità cloud (non viene eliminato nulla) finché non si
riconnettono a uno della 0.44.

### Aggiornare alla 0.38 {#upgrading-to-038}

La 0.38 può [registrare i desktop remoti](/docs/remote-access/session-recording/#remote-desktops). `rportd migrate`
aggiunge le tabelle `desktop_recording_parts` e `desktop_stores` (lo store che vede ogni nodo) e delle colonne alle
tabelle delle registrazioni; nessuna nuova funzione e nessun nuovo diritto per il ruolo dei dispositivi. Le immagini
delle registrazioni sono conservate fuori dal database, nello
[store](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept) impostato da
`[recordings] desktop_store`, che tutti i nodi devono condividere. Aggiorna tutti i nodi prima che un amministratore
attivi la registrazione dei desktop: il server si rifiuta di attivarla finché è in esecuzione un nodo di una release
precedente, o finché un nodo vede un altro store.

I nodi della 0.37 accanto a quelli della 0.38 non danneggiano le registrazioni dei desktop: le elencano come
registrazioni senza output, non ne riproducono nulla, non ne conteggiano nulla nei limiti dei terminali e la loro
conservazione ne elimina le righe (la 0.38 elimina i file rimasti un giorno dopo). Però aprono i desktop senza
registrarli, anche dove i desktop devono essere registrati: per questo l’impostazione attende tutti i nodi.

La 0.38 aggiunge anche le approvazioni di un
[desktop remoto registrato](/docs/remote-access/access-requests/#recorded-remote-desktop-only) o di entrambi (sessioni
registrate): la colonna `recorded_kind` delle politiche dei gruppi di client, con un trigger che la azzera quando
`recorded_terminal_only` viene disattivato. Possono essere scelte solo quando tutti i nodi eseguono la 0.38. Un nodo
della 0.37 non lascia passare nulla per esse e legge un gruppo di desktop registrati, o di entrambi, come un gruppo di
soli terminali registrati; quando modifica un gruppo di questo tipo, il tipo resta, a meno che non disattivi
l’impostazione. Dove i gruppi di un dispositivo non consentono alcun terminale registrato (solo desktop registrati, o
nulla nel complesso), la 0.38 termina le approvazioni di un terminale registrato e annulla le relative richieste,
anche quelle fatte da un nodo della 0.37, entro un minuto.

### Tornare dalla 0.44 alla 0.43 {#going-back-from-044-to-043}

La 0.43 si avvia sul database della 0.44 non appena il ruolo dei dispositivi non può più eseguire le funzioni
dell’archiviazione cloud della 0.44 (un processo dei dispositivi della 0.43 si rifiuta di partire con una funzione che
non conosce):

```sql
-- Going back from 0.44 to 0.43: run as the owner of the schema
REVOKE EXECUTE ON FUNCTION device_storage_report(text, text, jsonb),
  device_storage_request_push(text, text, text) FROM procy_device;
```

Poi imposta la vecchia versione su un nodo dopo l’altro, come per un aggiornamento. I dispositivi della 0.44 che si
connettono a un nodo della 0.43 fermano tutte le loro copie nell’archiviazione cloud e le unità cloud, anche quelle che
usano l’accesso a Google del dispositivo stesso. Non viene eliminato nulla: i file già copiati restano dove sono e i
dispositivi conservano gli indici delle copie e le cache delle unità, con i file non ancora caricati. Le tabelle
dell’archiviazione restano per quando tornerai alla 0.44 (`rportd migrate --grant-device-to procy_device` concede di
nuovo le funzioni); i dispositivi ripartono allora da dove si erano fermati.

### Tornare dalla 0.42 alla 0.41 {#going-back-from-042-to-041}

La 0.41 si avvia e funziona sul database della 0.42 senza SQL: imposta la vecchia versione su un nodo dopo l’altro,
come per un aggiornamento. Prima rimuovi `resume` dalla sezione `[connect]`, se l’hai impostato: la 0.41 non conosce
l’impostazione e con essa non si avvia. Le connessioni tornano a terminare a un’interruzione, e i tunnel aperti sul
sito web o tramite l’API vanno persi quando si riavvia un processo dei dispositivi.

### Tornare dalla 0.41 alla 0.40 {#going-back-from-041-to-040}

La 0.40 si avvia e funziona sul database della 0.41 senza SQL: imposta la vecchia versione su un nodo dopo l’altro,
come per un aggiornamento. Finché esegui di nuovo la 0.40, tutte le email sono in inglese e la lingua
dell’organizzazione non può essere vista né modificata; viene conservata per quando tornerai alla 0.41.

### Tornare dalla 0.40 alla 0.39 {#going-back-from-040-to-039}

La 0.40 conserva i tag e le etichette dei dispositivi sul server, e la sua migrazione fa sì che anche il database li
conservi. La 0.39 si avvia e funziona su quel database senza SQL: imposta la vecchia versione su un nodo dopo l’altro,
come per un aggiornamento. Cosa cambia finché esegui di nuovo la 0.39:

* Tag ed etichette restano come li ha Procy. I dispositivi non possono modificarli, e modificarli sul sito web o
  tramite l’API risponde "ok" ma non cambia nulla. Pianifica le modifiche ai tag per quando sarai tornato alla 0.40.
* La 0.39 non conosce la regola `label`: un gruppo di client che ne ha una non corrisponde ad alcun dispositivo, e
  salvare un gruppo del genere sulla 0.39 rimuove la regola. Annota quei gruppi prima di tornare indietro e imposta di
  nuovo le loro regole sulla 0.40.
* I nuovi endpoint (`/clients/{id}/access`, `/client-groups/preview`, l’aggiunta di un dispositivo a un gruppo, i
  membri e i gruppi di client dei gruppi di utenti) rispondono 404 e il sito web nasconde ciò che ne ha bisogno.

Anche tornare in avanti non richiede nulla. I nodi misti si comportano allo stesso modo per il minuto di un
aggiornamento: una modifica dei tag a cui risponde un nodo 0.39 va persa.

### Tornare dalla 0.38 alla 0.37 {#going-back-from-038-to-037}

1. Prima che il primo nodo torni indietro, imposta la registrazione dei desktop su **Disattivata** in ogni
   organizzazione che la ha attiva, oppure avvisa i loro amministratori: la 0.37 non registra i desktop e li apre
   senza registrarli, qualunque cosa dica l’impostazione.
2. Arresta tutti i nodi 0.38, poi esegui questo come proprietario dello schema (il ruolo che esegue `rportd migrate`),
   per tutte le organizzazioni insieme, prima che si avvii qualsiasi nodo 0.37. Con i nodi arrestati, nessuno chiede
   o approva nulla tra l’SQL e la 0.37. La 0.37 non conosce le approvazioni di un desktop registrato o di sessioni
   registrate: l’SQL termina quelle in corso e annulla quelle in attesa. Un gruppo di client che consentiva desktop
   registrati, o entrambi, diventa un gruppo che consente solo terminali registrati, l’impostazione più restrittiva
   che la 0.37 conosce. Perché nessuna approvazione consenta un terminale dove era consentito solo un desktop, termina
   anche le approvazioni in corso del dispositivo e di un terminale registrato, e annulla le relative richieste in
   attesa, nelle organizzazioni con un gruppo di soli desktop registrati. Le persone fanno di nuovo richiesta. Le
   tabelle impongono la sicurezza a livello di riga anche al loro proprietario, quindi la transazione la toglie per le
   proprie istruzioni e poi la ripristina:

   ```sql
   -- Going back from 0.38 to 0.37: run as the owner of the schema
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

   Non scegliere di nuovo i desktop registrati per un gruppo di client prima di essere tornato in avanti.

3. Installa la 0.37 su ogni nodo e avviali. Non avviare mai un nodo 0.37 su un database 0.38 prima di aver eseguito
   l’SQL qui sopra: la 0.37 legge un gruppo di soli desktop registrati come un gruppo di soli terminali registrati e
   lì lascerebbe passare i terminali. Nient’altro in Postgres deve cambiare: la 0.37 ignora le nuove colonne e
   tabelle, lascia l’impostazione dei desktop com’è quando un amministratore modifica quella dei terminali e mostra le
   registrazioni dei desktop come registrazioni senza output. La sua conservazione ne elimina le righe alla scadenza.
4. Le immagini restano nello store. La 0.37 non le legge né le elimina. Per eliminarle, elimina `desktop/` nello store
   (la directory o il bucket); per conservarle per quando tornerai in avanti, lasciale lì. Di nuovo sulla 0.38, i file
   senza una riga vengono eliminati un giorno dopo, gli altri vengono riprodotti come prima.

### Aggiornare alla 0.36 {#upgrading-to-036}

La 0.36 aggiunge il [failover per i tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices),
le [approvazioni per un solo terminale registrato](/docs/remote-access/access-requests/#recorded-terminal-only) e
l’[accesso degli agenti](/docs/automation/agent-access/). `rportd migrate` aggiunge le loro tabelle, la colonna `kind`
delle richieste di accesso e l’impostazione `recorded_terminal_only` dei gruppi di client. Un processo dei dispositivi
riceve due nuove funzioni, `device_door_members` e `device_member_entry_doors`, concesse con `--grant-device-to`. Sono
facoltative: senza, un processo dei dispositivi serve ogni tunnel solo tramite il suo primo dispositivo di ingresso e
di uscita, e lo segnala una volta nel suo log. L’ordine:

1. Esegui `rportd migrate --grant-device-to ROLE` con la nuova release.
2. Aggiorna tutti i nodi, per primo il nodo di bootstrap. Nel frattempo non riavviare un nodo della release
   precedente: una volta concesse le funzioni, il suo processo dei dispositivi si rifiuta di partire finché non viene
   aggiornato.
3. Solo allora assegna a un tunnel un secondo dispositivo di ingresso o di uscita, richiedi terminali registrati per un
   gruppo di client o attiva l’accesso degli agenti. Un nodo della 0.35 serve solo il primo dispositivo di ingresso e
   di uscita di un tunnel, non conosce l’impostazione di un gruppo di client (lì lascia passare un’approvazione del
   dispositivo) e non ha l’accesso degli agenti.

Quando un operatore della piattaforma modifica gli agenti di un’organizzazione, i loro token o gli strumenti pubblicati
per loro, i suoi amministratori vengono avvisati per email, come per il token API di un account di servizio.

### Tornare dalla 0.36 alla 0.35 {#going-back-from-036-to-035}

Esegui questi passaggi in quest’ordine:

1. Prima che il primo nodo torni indietro, esegui questo come proprietario dello schema (il ruolo che esegue
   `rportd migrate`), per tutte le organizzazioni insieme. La 0.35 lascia passare un’approvazione del dispositivo su
   ogni dispositivo e non ha agenti IA, quindi l’SQL termina le approvazioni del dispositivo in corso nelle
   organizzazioni in cui un gruppo di client richiede solo terminali registrati (quelle approvazioni valevano come
   terminale registrato), disattiva quell’impostazione, termina le approvazioni degli agenti, annulla le loro richieste
   e disattiva l’accesso degli agenti. Le approvazioni di un terminale registrato vengono mantenute e nella 0.35 non
   lasciano passare nulla. Gli agenti, i loro token e gli strumenti restano per quando tornerai in avanti. Le tabelle
   impongono la sicurezza a livello di riga anche al loro proprietario, quindi la transazione la toglie per le proprie
   istruzioni e poi la ripristina:

   ```sql
   -- Going back from 0.36 to 0.35: run as the owner of the schema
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

   Non riattivare l’accesso degli agenti né l’impostazione prima che i nodi eseguano la 0.35.

2. Revoca i diritti del ruolo dei dispositivi sulle funzioni arrivate con il failover, come proprietario delle funzioni
   o come superuser, prima che il primo nodo torni indietro. Un processo dei dispositivi della 0.35 si rifiuta di
   partire finché il suo ruolo può eseguirle. Metti il nome del tuo ruolo dei dispositivi al posto di `procy_device`:

   ```sql
   REVOKE EXECUTE ON FUNCTION device_door_members(text, text[]), device_member_entry_doors(text, text) FROM procy_device;
   ```

   Da quel momento i processi dei dispositivi della 0.36 ancora in esecuzione servono solo il primo dispositivo di
   ingresso di ogni tunnel tra dispositivi, quindi passa subito al passaggio successivo.

3. Installa la 0.35 su ogni nodo, uno subito dopo l’altro.

I tunnel mantengono il loro primo dispositivo di ingresso e di uscita; gli altri vengono conservati in `door_members` e
ignorati. Su ogni nodo, con la 0.36 ancora installata, riporta indietro anche i file SQLite nella sua directory dei
dati (non cambia nulla in Postgres):

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

Dove un nodo esegue processi API e dei dispositivi separati, usa il file di configurazione del processo dei
dispositivi: è la sua directory dei dati a contenere i file.

Per tornare in avanti, esegui di nuovo `rportd migrate` con `--grant-device-to` prima di avviare la 0.36 e imposta di
nuovo ciò che hai disattivato.

Su SQLite, vedi [tornare dalla 0.36 alla 0.35](/docs/self-hosting/quick-start/#going-back-from-036-to-035).

### Tornare dalla 0.35 alla 0.34 {#going-back-from-035-to-034}

Esegui questi passaggi in quest’ordine:

1. Disattiva le richieste di accesso per ogni gruppo di client: elimina ogni politica delle richieste di accesso,
   nell’interfaccia web o con `DELETE /api/v1/access-requests/policies/{group_id}`. La 0.34 non verifica le
   approvazioni e le politiche non vengono conservate per quando tornerai in avanti.
2. Se `[oidc]` elenca più provider, ripristina prima la configurazione a provider singolo, come descritto in
   [ripristinare un cluster](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster).
3. Revoca i diritti del ruolo dei dispositivi sulle funzioni arrivate con le richieste di accesso, come proprietario
   delle funzioni o come superuser, prima che il primo nodo torni indietro. Metti il nome del tuo ruolo dei dispositivi
   al posto di `procy_device`:

   ```sql
   REVOKE EXECUTE ON FUNCTION device_access_policies(text) FROM procy_device;
   REVOKE EXECUTE ON FUNCTION device_access_gating(text, text, text[]) FROM procy_device;
   ```

4. Installa la 0.34 su ogni nodo, uno subito dopo l’altro.

Un processo dei dispositivi della 0.35.0 lascia i file SQLite nella sua directory dei dati in una forma che la 0.34 può
aprire. Uno della 0.35.0-rc.1 ha migrato `api_sessions.db`, e la 0.34 si ferma allora all’avvio con `failed to open
…/api_sessions.db: failed to migrate DB to the latest version: file does not exist`. Su questi nodi, prima che la 0.34
si avvii, esegui con la 0.35 ancora installata:

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
```

Modifica solo i file SQLite nella directory dei dati, non Postgres. Un processo dei dispositivi non conserva sessioni in
quel file, quindi funziona anche eliminare `api_sessions.db` e i suoi file `-wal` e `-shm`.

Per tornare in avanti, esegui `rportd migrate` con `--grant-device-to` prima di avviare la 0.35 e aggiorna i nodi uno
subito dopo l’altro: dal momento in cui è stato eseguito, un processo dei dispositivi della 0.34 che si riavvia si
rifiuta di partire finché il suo nodo non esegue la 0.35. Imposta di nuovo le politiche delle richieste di accesso.

Su SQLite, vedi [tornare dalla 0.35 alla 0.34](/docs/self-hosting/quick-start/#going-back-from-035-to-034).

### Tornare dalla 0.34 alla 0.33 {#going-back-from-034-to-033}

Nella 0.33 i tunnel tra dispositivi sono disattivati, a meno che `rportd.conf` non dica altrimenti. Se li usi, imposta
prima `enabled = true` in `[doors]` su ogni nodo. Lo stesso vale per `rport.conf` su un dispositivo il cui client torna
alla 0.33. I tunnel che hai creato vengono conservati in ogni caso.

### Tornare dalla 0.33 o successiva alla 0.32 {#going-back-from-033-or-later-to-032}

Se `rportd.conf` contiene `enabled = true` in `[doors]`, rimuovilo prima da ogni nodo: su Postgres la 0.32 non si
avvia con questa impostazione. Se non l’hai mai impostata, non c’è nulla da cambiare: nella 0.32 i tunnel tra
dispositivi sono disattivati.

Un processo dei dispositivi della 0.32 si rifiuta di partire finché il suo ruolo del database può eseguire funzioni che
non conosce, con un messaggio che le nomina. Prima che il primo nodo torni indietro, revoca quei diritti, come
proprietario delle funzioni o come superuser. Metti il nome del tuo ruolo dei dispositivi al posto di `procy_device`:

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors(text, text), device_door(text, text), device_client_node(text, text)
  FROM procy_device;
```

Se arrivi dalla 0.36 o successiva, revoca anche i diritti indicati in
[tornare alla 0.35](#going-back-from-036-to-035).

Per tornare in avanti, esegui di nuovo `rportd migrate` con `--grant-device-to` prima di avviare la 0.33.

### Tornare dalla 0.32 alla 0.31 {#going-back-from-032-to-031}

Un processo dei dispositivi della 0.31 si rifiuta di partire finché il suo ruolo del database può eseguire funzioni che
non conosce, con un messaggio che le nomina. Prima che il primo nodo torni indietro, revoca quei diritti, come
proprietario delle funzioni o come superuser. Metti il nome del tuo ruolo dei dispositivi al posto di `procy_device`:

```sql
REVOKE EXECUTE ON FUNCTION device_public_ports(text), ingest_port_openers(jsonb) FROM procy_device;
```

La 0.31 non conosce l’impostazione delle [porte pubbliche](/docs/self-hosting/fine-tuning-the-server/#public-ports):
le porte di un’organizzazione impostata su Disattivate o Con un elenco di IP possono tornare ad aprirsi a tutti. Per
tornare in avanti, esegui di nuovo `rportd migrate` con `--grant-device-to` prima di avviare la 0.32.

Su SQLite, la 0.31 non si avvia su un database modificato dalla 0.32. Ripristina la directory dei dati da un backup
fatto prima dell’aggiornamento.

## La cassaforte {#the-vault}

```toml
[vault]
  ## "kms" o "local" (obbligatorio su Postgres)
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"
  ## per "kms":
  #kms_key = "projects/<project>/locations/<location>/keyRings/<ring>/cryptoKeys/<key>"
```

Ogni tenant riceve una propria chiave casuale della cassaforte, memorizzata in Postgres e cifrata (wrapping) con una
chiave di 32 byte presa da un file locale (`local`: esadecimale o base64; creane una con `openssl rand -hex 32`) oppure
con una chiave di Google Cloud KMS (`kms`, tramite le application default credentials di Google, che hanno bisogno dei
diritti di cifratura e decifratura sulla chiave). La cassaforte non ha bisogno di una passphrase e non può essere
bloccata.

{{< hint type=important >}}
**Fai il backup della chiave di wrapping.** Perdere il file della chiave o la chiave KMS significa perdere la
cassaforte di ogni tenant.
{{< /hint >}}

## Spostare un server standalone su Postgres {#move-a-standalone-server-to-postgres}

`rportd import` copia i dati di un server standalone **arrestato** in un tenant. Legge soltanto l’origine e rifiuta una
directory dei dati ancora occupata da un server in esecuzione. Esegui l’importazione prima di avviare i server Postgres
(o mentre sono arrestati): accessi e scritture nella cassaforte durante un’importazione possono entrare in conflitto
con gli id importati.

```shell
rportd import -c /etc/rport/rportd.conf \
  --from /var/lib/rport --from-config /etc/rport/rportd.conf.sqlite \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport' \
  --with-history --dry-run
```

* `-c` è la configurazione del server Postgres; `--from` la vecchia directory dei dati; `--from-config` il vecchio file
  di configurazione. Utenti e credenziali dei client vengono letti dalle vecchie impostazioni di autenticazione (file
  di autenticazione, `auth`, oppure tabelle di `[database]` su SQLite).
* `--tenant` (predefinito `default`) è il tenant in cui importare. Con `--dsn` (il proprietario dello schema) viene
  creato se manca.
* `--with-history` copia anche job, registro di audit, dati di monitoraggio e notifiche.
* `--dry-run` legge e verifica tutto e stampa i conteggi, ma non scrive nulla.
* I valori della cassaforte vengono decifrati con la vecchia passphrase e cifrati con la nuova chiave del tenant. Passa
  la passphrase in `RPORT_VAULT_PASSPHRASE`, oppure con `--vault-passphrase-stdin` sulla prima riga dello stdin.

L’importazione avviene in un’unica transazione e stampa, per ogni tipo di dati, quante righe ha letto, aggiunto,
trovato già presenti e saltato, con i motivi. Eseguirla di nuovo non aggiunge nulla di nuovo. ID dei client,
credenziali, password, token API e ID dei job vengono mantenuti, così client e utenti proseguono senza modifiche. Gli
utenti mantengono anche le proprie chiavi SSH, a meno che il tenant non abbia già un altro utente con quel nome.

Gli elementi predefiniti della libreria (come `client-update` e `os-updates`) esistono una volta per tenant.
L’importazione non copia un elemento predefinito che il tenant ha già; fa puntare le pianificazioni e i job che lo usano
all’elemento del tenant ed elenca gli id che ha mappato. I tuoi elementi della libreria mantengono i loro id.

## Eseguire più nodi {#run-several-nodes}

Più nodi possono condividere un database e servire gli stessi utenti, organizzazioni, dispositivi e dati, dietro un
load balancer. I nodi non si replicano i dati a vicenda: il database è l’unico stato condiviso e ogni nodo è lo stesso
binario.

### Cosa condividono i nodi {#what-the-nodes-share}

Assegna a ogni nodo:

* lo stesso `[api] jwt_secret`, così un token emesso da un nodo viene accettato dagli altri;
* lo stesso `[server] key_seed`, così i dispositivi vedono la stessa impronta qualunque nodo raggiungano;
* la stessa chiave di wrapping della cassaforte (lo stesso `kms_key` o lo stesso file di chiave);
* lo stesso `[server] url`, gli indirizzi pubblici per i dispositivi che l’associazione fornisce;
* gli stessi `purge_disconnected_clients` e `keep_disconnected_clients` (i limiti dei dispositivi vengono calcolati
  con essi);
* lo stesso fuso orario (`TZ`): le pianificazioni scattano all’ora cron del fuso del nodo;
* lo stesso store per le registrazioni dei desktop (server 0.38.0 e successivi): lo stesso `[recordings]
  desktop_bucket`, oppure un `desktop_directory` che sia un’unica directory condivisa da tutti i nodi (vedi
  [dove vengono conservate le registrazioni dei desktop](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept));
* un **proprio** `[cluster] node_id`. Due nodi con lo stesso id rivendicherebbero entrambi gli stessi client.

### Ruoli dei nodi {#node-roles}

`[storage] role` stabilisce cosa serve un processo:

| Ruolo | Serve | Login del database |
| --- | --- | --- |
| `all` (predefinito) | l’API, l’interfaccia e il listener dei client | il ruolo applicativo |
| `api` | l’API e l’interfaccia; nessun listener dei client | il ruolo applicativo |
| `device` | solo il listener dei client (`[api] address` deve essere vuoto) | il ruolo dei dispositivi |

Un **processo dei dispositivi** si connette con il ruolo ristretto dei dispositivi: può chiamare solo le funzioni di cui
hanno bisogno i dispositivi (verifiche delle credenziali, record dei client, regole dei tunnel, funzioni di
acquisizione), mai leggere utenti, token, sessioni o la cassaforte. Ciò che i dispositivi riportano finisce in una
outbox locale (`outbox.db` nella sua directory dei dati) e viene inviato al database a blocchi, così nulla va perso
mentre il database è brevemente irraggiungibile. Un processo dei dispositivi non ha bisogno di `jwt_secret` né di
`[vault]`. Un’intrusione attraverso il listener dei client finisce in un processo che non può leggere gli account.

I cluster piccoli possono eseguire un processo `all` per nodo. Per l’isolamento più forte, esegui su ogni nodo due
processi dello stesso binario, con utenti di sistema diversi e login del database diversi: un processo `api` e un
processo `device`, entrambi con lo stesso `node_id`.

### Chiamate tra nodi {#peer-calls}

Senza chiamate tra nodi, solo **un** nodo può accettare connessioni dei client. Eseguilo con `role = "all"` e tutti gli
altri nodi con `role = "api"`. Il nodo `all` detiene un lease nel database; un secondo nodo `all` si rifiuta di partire
("node … accepts the client connections of this database") finché il primo non è stato arrestato da un minuto. I nodi
API rispondono "client is not connected" per il lavoro sui client (comandi, script, tunnel), quindi invia quel lavoro
al nodo `all`.

Con le chiamate tra nodi, un numero qualsiasi di nodi accetta i client e ogni processo API può lavorare su ogni client:
cerca nel database il nodo che detiene la connessione del client e gli passa il lavoro (comandi e script con output in
tempo reale, caricamenti, tunnel, verifiche delle porte, stato degli aggiornamenti, tag ed etichette). I nodi si
chiamano tra loro tramite HTTPS con TLS reciproco:

```toml
[cluster]
  node_id = "node-1"
  region = "us-central1"            # informativo
  ## Dove gli altri nodi raggiungono questo processo (solo processi con un listener dei client).
  peer_address = "10.20.0.5:7443"
  #peer_listen = "0.0.0.0:7443"     # l’indirizzo su cui fare il bind, se diverso da peer_address
  trust_domain = "rport"            # predefinito
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/node.crt"
  key_file = "/etc/rport/peer/node.key"
```

Le chiamate tra nodi sono attive quando i file dei certificati sono impostati. Tutti i certificati provengono da
un’unica CA e riportano l’id del nodo e i ruoli del processo come URI
`spiffe://<trust_domain>/role/<role>/node/<node_id>`: ruolo `api` per un processo che effettua chiamate, `device` per
uno che vi risponde, entrambi per un processo `all`. Un processo risponde solo ai chiamanti con il ruolo `api`, così un
processo dei dispositivi non può far eseguire comandi ad altri nodi, e un chiamante verifica che il certificato che
risponde sia il `device` del nodo indicato dal database. I file dei certificati vengono riletti quando cambiano, quindi
i certificati di breve durata possono essere ruotati senza riavvio.

L’emissione dei certificati spetta alla tua infrastruttura. Per sviluppo e test, `rportd cluster ca` e
`rportd cluster cert` creano una CA e i certificati dei nodi. Sempre solo per lo sviluppo, `peer_secret_file` (un
segreto condiviso di almeno 16 caratteri) con `insecure_dev = true` sostituisce i certificati: HTTP semplice, e
chiunque abbia il segreto può fingersi qualsiasi ruolo. Rendi la porta delle chiamate tra nodi raggiungibile solo dai
nodi del cluster.

### Un processo api e un processo device {#an-api-process-and-a-device-process}

Le due metà di un nodo, che condividono `node_id`, `key_seed` e la CA. Il processo api:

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

Il processo device:

```toml
[server]
  address = "0.0.0.0:8080"
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-device"
  ## il nome pubblico di questo nodo: i tunnel aperti qui si raggiungono tramite esso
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

Se attivi la [misurazione o la fatturazione](/docs/self-hosting/payment-provider/), imposta `[metering]` e `[billing]`
in entrambi i processi: anche i processi dei dispositivi contano i byte dei tunnel e applicano i limiti di
trasferimento.

### Load balancer {#load-balancer}

Usa due nomi host, per esempio `procy.example.com` per l’interfaccia e l’API e `connect.example.com` per i
dispositivi.

* **Interfaccia e API** vanno ai processi api (o `all`). Tienili vicini al database: una richiesta API esegue molte
  query in sequenza, quindi un processo API in un’altra regione è molto più lento.
* **I dispositivi** vanno ai processi device (o `all`) di ogni regione. Le connessioni dei dispositivi sono websocket
  di lunga durata: imposta il timeout del backend ben al di sopra del keepalive del client e svuota le connessioni
  lentamente quando un nodo viene tolto. I dispositivi si riconnettono da soli a un altro nodo.
* **Il TLS** termina sul load balancer; elenca i suoi indirizzi in `trusted_proxies` dei processi api. Dietro un load
  balancer tutti i dispositivi sembrano provenire dai suoi indirizzi, quindi imposta `max_failed_login = 0` in
  `[server]` dei processi device, altrimenti la password errata di un dispositivo blocca tutti (vedi
  [proteggere il server](/docs/self-hosting/securing-the-server/)).
* **I tunnel** non passano dal load balancer: un tunnel su porta si raggiunge al `tunnel_host` del nodo che lo
  detiene, più la sua porta, quindi assegna a ogni nodo dei dispositivi un proprio nome pubblico e apri i suoi
  `used_ports` nel firewall. Le porte vengono assegnate per nodo. I
  [tunnel su sottodomini](/docs/remote-access/tunnels-on-subdomains/) non sono ancora configurati per nodo.

Una parte dello stato resta nel processo API che l’ha creata. Se più processi API servono l’interfaccia, il load
balancer deve inviare le richieste di un utente sempre allo stesso processo (session affinity) per:

* l’accesso a due fattori: il codice inviato all’accesso è noto solo al processo che l’ha inviato;
* i tentativi di accesso e i blocchi: ogni processo conta da sé gli accessi non riusciti;
* i codici di associazione dei dispositivi;
* l’output in tempo reale dei job nell’interfaccia (websocket) e i caricamenti in corso.

### Come restano sincronizzati i nodi {#how-the-nodes-stay-in-sync}

* **Cache.** Ogni nodo mantiene in cache i client e le sessioni API. Una modifica su un nodo raggiunge gli altri entro
  circa un secondo tramite un feed delle modifiche nel database (`NOTIFY` più polling). Una sessione revocata su un nodo
  (logout, cambio password, utente eliminato) viene rifiutata dagli altri. Un nodo che non riesce a leggere un client o
  una pianificazione modificati riprova ogni pochi secondi finché non ci riesce.
* **Lavoro in background.** Pulizie, sfoltimento della libreria, aggregazioni della misurazione e job di fatturazione
  girano su un nodo alla volta: un nodo prende un lease nel database e lo rinnova; quando si ferma, un altro subentra
  entro circa un intervallo e mezzo.
* **Pianificazioni.** Ogni nodo conosce ogni pianificazione. Ogni esecuzione viene registrata nel database prima di
  partire, quindi parte una sola volta per quanti nodi debbano avviarla. Senza chiamate tra nodi solo il nodo `all`
  avvia le esecuzioni.
* **Dispositivi connessi.** I processi dei dispositivi registrano ogni connessione nel database e la rinnovano ogni 20
  secondi. Un dispositivo che si connette a un secondo nodo sostituisce la sua sessione precedente. Quando un nodo muore
  senza avvisare, i suoi dispositivi vengono mostrati come disconnessi entro circa un minuto.
* **Riavvio di un nodo.** I suoi dispositivi si riconnettono dopo circa 5–16 secondi, forse a un altro nodo. Il lavoro
  per un dispositivo che ha perso la connessione meno di circa 30 secondi prima (comandi, script, tunnel, caricamenti,
  terminali) lo attende fino a circa 20 secondi e fallisce con "client is not connected" se il dispositivo impiega di
  più. Un comando che potrebbe aver raggiunto il dispositivo non viene mai inviato due volte: se la connessione tra i
  nodi si interrompe prima della risposta, l’errore indica che non si sa se il comando sia stato eseguito.
* **Tunnel dopo un riavvio.** I tunnel di un dispositivo tornano quando si riconnette, al nodo riavviato o a un altro:
  il nodo li legge dal database, e un processo dei dispositivi anche dalla sua outbox, così un tunnel chiuso subito
  prima del riavvio resta chiuso. Ognuno viene verificato di nuovo come se venisse aperto in quel momento (vedi
  [quando il dispositivo si riconnette](/docs/remote-access/managing-tunnels/#when-the-device-reconnects)). I nodi della
  0.41 e precedenti non lo fanno; un cluster con entrambi riporta i tunnel solo sui nodi più recenti. Non richiede
  migrazioni né nuovi diritti per il ruolo dei dispositivi. Un processo dei dispositivi invia la sua outbox prima di
  fermarsi e risponde alla chiusura di un tunnel quando il database l’ha registrata. Il suo file outbox riceve un
  indice degli stati dei client al primo avvio; la 0.41 può comunque usare il file. Finché il cluster ha nodi di
  entrambe le versioni, non spostare dispositivi tra organizzazioni: un tunnel scritto dalla 0.41 non registra la sua
  organizzazione, quindi un nodo più recente potrebbe riavviarlo nella nuova organizzazione del dispositivo.

### Gestire un cluster {#operating-a-cluster}

* **Le transazioni lunghe frenano tutti i nodi.** Una transazione lasciata aperta sul database (una sessione `psql`
  inattiva che ha modificato qualcosa, un’importazione lunga) ritarda il feed delle modifiche finché non termina; i
  nodi registrano un avviso. Imposta `idle_in_transaction_session_timeout` sul database e preferisci un server di
  database che non esegua anche transazioni lunghe per altre applicazioni.
* **Il feed delle modifiche conserva tre giorni.** Un nodo fermo più a lungo (o isolato dal database) ricarica ciò che
  tiene in cache.
* **Dopo aver ripristinato un dump in un altro server Postgres**, esegui `rportd migrate` prima di avviare i nodi:
  azzera il feed delle modifiche, i cui ID di transazione provengono dal vecchio server. Fino ad allora i nodi si
  rifiutano di partire.
* **Quando il database non è disponibile**, i dispositivi connessi mantengono le loro sessioni e i loro tunnel e i
  processi dei dispositivi accodano i risultati nella loro outbox. Le nuove connessioni dei dispositivi vengono
  rifiutate e ritentate, e l’interfaccia e l’API restituiscono errori.
* **Quale nodo serve cosa.** La pagina **Servers** della console degli operatori elenca i nodi con un listener dei
  client, il loro stato, la versione, i dispositivi online e il traffico
  ([Organizzazioni](/docs/self-hosting/multi-tenancy/)).

## Organizzazioni, registrazione e fatturazione {#organizations-signup-and-billing}

Queste funzioni richiedono Postgres e hanno pagine proprie:

* [Organizzazioni](/docs/self-hosting/multi-tenancy/): operatori della piattaforma, organizzazioni, membri di più
  organizzazioni, limiti dei dispositivi e registrazione self-service.
* [Utilizzo, piani e pagamenti](/docs/self-hosting/payment-provider/): misurazione, piani di fatturazione, limiti di
  trasferimento e Stripe.
* [Accesso con Google o Microsoft](/docs/self-hosting/oidc/): obbligatorio per gli operatori della piattaforma.

## Sviluppo {#developing}

`go run ./server/storage/postgres/pgtest/devdb` avvia un Postgres usa e getta senza Docker e stampa una sezione
`[storage]` per esso. Esegui i test di Postgres con `make test-postgres`, oppure con `RPORT_TEST_POSTGRES_URL`
impostato sull’URL di un superuser; senza, vengono saltati.
