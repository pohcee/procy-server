---
title: "Ottimizzare il server"
weight: 110
slug: fine-tuning-the-server
source_hash: 206e4e39099d0489a783f5d95ddea898e4f5030d3c42a496ef00332037e96784
---
{{< toc >}}

Impostazioni di un server in self-hosting: quanti client si riconnettono contemporaneamente dopo un riavvio (`max_concurrent_ssh_handshakes`), quanto le sue organizzazioni possono consentire in fatto di [porte pubbliche](#public-ports), i [tunnel tra dispositivi](#tunnels-between-devices) e l’[archiviazione cloud](#cloud-storage).

## Riconnessione dei client {#reconnecting-clients}

Ottimizza un server con molti client in modo che si riconnettano tutti rapidamente dopo un riavvio. L’impostazione è `max_concurrent_ssh_handshakes` nella sezione `[server]` di `rportd.conf`.

### Cosa fa {#what-it-does}

Quando il server torna disponibile dopo un’interruzione, tutti i client provano a riconnettersi nello stesso momento (il cosiddetto "thundering herd"). Ogni connessione inizia con un handshake SSH, che costa tempo di CPU. Se troppi handshake vengono eseguiti contemporaneamente, rallentano tutti, vanno in timeout e ricominciano da capo.

`max_concurrent_ssh_handshakes` limita il numero di handshake eseguiti contemporaneamente; gli altri attendono in coda. Il valore predefinito è la metà del numero di core della CPU (almeno 1). `rportd` registra un avviso se lo imposti oltre il doppio del numero di core.

```text
[server]
  ## Predefinito: la metà del numero di core della CPU.
  #max_concurrent_ssh_handshakes = 4
```

### Domande {#questions}

#### Posso rimuovere il limite? {#can-i-remove-the-limit}

No. Senza un limite, il server si sovraccarica proprio quando ha più bisogno delle sue risorse: durante le riconnessioni di massa.

#### Cosa succede se lo aumento? {#what-happens-if-i-raise-it}

Vengono eseguiti più handshake contemporaneamente. Questo aiuta solo se il server ha CPU sufficiente per completarli prima che i client vadano in timeout. Su una macchina con 2 core lenti, 100 handshake si contendono il tempo di CPU, vanno tutti in timeout e nessun client riesce a connettersi. Su una macchina con 256 core, 100 sarebbe un valore prudente.

#### Cosa succede se lo imposto troppo basso? {#what-happens-if-i-set-it-too-low}

I client si mettono in coda e attendono più a lungo, e le attese lunghe si trasformano in timeout lato client. I client riprovano con un intervallo crescente (fino al loro `max_retry_interval`), quindi ogni timeout ritarda il tentativo successivo e occorre più tempo prima che tutti i client siano di nuovo connessi.

#### Come dovrei regolarlo? {#how-should-i-tune-it}

* **Parti dal valore predefinito.** Di solito il limite è la CPU, e la metà del numero di core ha dato i risultati più stabili.
* **Dimensiona il server** per il picco dopo un’interruzione: CPU, memoria e rete.
* **Misura** l’uso della CPU, la larghezza di banda e il tempo necessario perché tutti i client tornino dopo un riavvio, poi regola a piccoli passi.

### Altri consigli {#further-recommendations}

* **Pianifica le interruzioni.** Mantieni brevi i riavvii ed evita le ore di punta.
* **Monitora** CPU, larghezza di banda e percentuale di connessioni riuscite, soprattutto subito dopo un riavvio.
* **Prova** le ondate di riconnessioni in un ambiente di test prima di modificare il valore in produzione.
* **Distribuisci il carico.** Con [più nodi su Postgres](/docs/self-hosting/postgres/#run-several-nodes) e le chiamate tra peer, un numero qualsiasi di nodi accetta i client e l’impostazione si applica a ciascuno di essi.

## Porte pubbliche {#public-ports}

Ogni organizzazione sceglie se avere porte pubbliche: **Disattivate**, **Con un elenco di IP** o **Aperte a tutti** (vedi [organizzazioni](/docs/hosted/organizations/#public-ports)). Un server con una sola organizzazione, su SQLite, ha la stessa impostazione nella sua pagina Organizzazione. In `rportd.conf` imposti il massimo che un’organizzazione può scegliere e il valore iniziale di una nuova organizzazione:

```toml
[public_ports]
  ## Il massimo che un’organizzazione può scegliere: "open" (predefinito), "list" o "off".
  #max = "open"
  ## Il valore iniziale di una nuova organizzazione: "open" (predefinito), "list" o "off". Al massimo max.
  #new_organizations = "open"
```

* **`max`** limita ciò che un’organizzazione può scegliere. Un’organizzazione ottiene il minore tra la propria scelta e `max`. La sua scelta viene mantenuta, quindi aumentando di nuovo `max` le viene restituita; fino ad allora la pagina Organizzazione indica che il server consente meno e le scelte più alte non possono essere selezionate. Una scelta superiore a `max` viene rifiutata con `ERR_CODE_PUBLIC_PORTS_ABOVE_MAX`.
* **`new_organizations`** è il valore con cui parte un’organizzazione quando viene creata: da `rportd org add`, dalla registrazione o dalla console dell’operatore, e l’organizzazione `default` di un nuovo database SQLite. Per ora è `open`. `rportd` non si avvia con un valore che non conosce, né con `new_organizations` superiore a `max`.
* **L’aggiornamento non cambia nulla.** Ogni organizzazione esistente prima dell’introduzione di questa impostazione risulta Aperte a tutti, su SQLite e su Postgres, finché i suoi amministratori non la modificano.
* **Abbassare `max` chiude ciò che non consente più.** All’avvio, dopo che i suoi dispositivi sono tornati, ogni server chiude i tunnel che l’impostazione della loro organizzazione e `max` non consentono più, con le loro connessioni aperte. I tunnel propri di un dispositivo (`remotes`) e i tunnel che recupera alla riconnessione vengono verificati quando si aprono.

In un cluster, imposta lo stesso `max` su ogni nodo: ogni nodo verifica i tunnel dei dispositivi che gestisce. Una modifica dell’impostazione di un’organizzazione raggiunge ogni nodo entro pochi secondi. Mentre un nodo esegue una release precedente, l’abbassamento dell’impostazione viene rifiutato con `ERR_CODE_PUBLIC_PORTS_NODES_UPDATING` ("Try again when the update is finished."); l’aumento funziona.

Se un nodo non riesce a leggere l’impostazione di un’organizzazione, per esempio mentre Postgres non è disponibile, non apre per essa nuove porte pubbliche (`ERR_CODE_PUBLIC_PORTS_UNKNOWN`) e non chiude quelle aperte. I dispositivi continuano a connettersi.

## Tunnel tra dispositivi {#tunnels-between-devices}

{{< anchor "local-doors" >}}

I [tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/) (beta, dalla versione 0.33.0) consentono a una macchina di una rete di raggiungere un servizio dietro un altro dispositivo. Dalla versione 0.34.0 sono attivi; prima richiedevano `enabled = true`. `rportd.conf` li chiama doors. Per disattivarli, imposta quanto segue e riavvia `rportd`:

```toml
[doors]
  enabled = false
```

Le altre impostazioni sono i loro limiti. Questi sono i valori predefiniti:

```toml
[doors]
  ## Quante connessioni un tunnel può avere aperte contemporaneamente
  #max_connections = 100
  ## Quante nuove connessioni un tunnel accetta al secondo, e in un picco
  #new_per_second = 20
  #burst = 100
  ## Quanti tunnel può avere un dispositivo di ingresso
  #max_per_client = 50
  ## Il tempo massimo per stabilire una connessione
  #setup_timeout = '30s'
```

* Devono essere tutti maggiori di 0. Con `enabled = true` nel file, altrimenti `rportd` non si avvia. Senza di esso, i tunnel tra dispositivi risultano disattivati e il log ne indica il motivo.
* I limiti si applicano a ogni tunnel, non all’intero server.
* Essere attivi non apre nulla di per sé. Un amministratore deve creare ogni tunnel.
* I tunnel tra dispositivi non usano porte sul server.
* Quando sono disattivati, il server rifiuta le loro connessioni e l’API `/doors` risponde `404`. I tunnel che hai creato vengono conservati.

In un cluster, usa le stesse impostazioni su ogni nodo.

## Connessioni dirette {#direct-connections}

Per le [connessioni dirette](/docs/devices/direct-connections/) (dalla versione 0.52.0), indica i server STUN in `[direct]`; anche
questo server può esserlo. Vedi [sul tuo server](/docs/devices/direct-connections/#on-your-own-server).

## Archiviazione cloud {#cloud-storage}

L’[archiviazione cloud](/docs/remote-access/cloud-storage/) (beta, dalla versione 0.44.0) è attiva per impostazione
predefinita. Il contenuto dei file passa direttamente tra i dispositivi e Google; il server conserva le impostazioni,
invia a ogni dispositivo token di breve durata e mostra ciò che i dispositivi segnalano. `rportd.conf` chiama la sezione
`[cloud_storage]`, perché `[storage]` è il luogo in cui il server conserva i propri dati. Per disattivarla, imposta
quanto segue e riavvia `rportd`:

```toml
[cloud_storage]
  enabled = false
```

Le altre impostazioni, con i loro valori predefiniti:

```toml
[cloud_storage]
  ## Il tempo massimo per cui un dispositivo può usare un token prima di doverne chiedere uno nuovo: da 10 minuti a 1 ora
  #token_lifetime = '1h'
  ## Ogni quanto a ogni dispositivo con copie o unità cloud vengono inviate di nuovo le sue impostazioni, con token nuovi.
  ## Deve essere più breve di token_lifetime.
  #push_interval = '30m'
  ## Per quanto tempo viene conservato l’ultimo stato di una copia o unità cloud di cui non si è più saputo nulla
  #status_retention = '720h'
```

* **Disattivata**, l’API `/storage` e `/clients/{id}/storage` risponde `404`, i dispositivi non ricevono nulla e il sito
  nasconde l’archiviazione cloud. Posizioni, copie e unità vengono conservate. I dispositivi della 0.44 fermano tutte le
  loro copie e unità cloud quando si connettono al server riavviato, anche quelle che usano l’accesso a Google del
  dispositivo stesso. Non viene eliminato nulla: i dispositivi conservano gli indici delle copie e le cache delle unità,
  e ripartono quando la si riattiva.
* **Accesso in uscita.** Per le posizioni di archiviazione con una chiave di un account di servizio, il server accede a
  `oauth2.googleapis.com` e limita ogni token presso `sts.googleapis.com`. **Verifica accesso** raggiunge anche
  `storage.googleapis.com`. Per i token delle persone dell’[archiviazione
  condivisa](/docs/remote-access/shared-storage/) raggiunge anche `iamcredentials.googleapis.com`. Tutto su TCP 443; il
  server usa la variabile d’ambiente `HTTPS_PROXY`, se è impostata. Le posizioni con l’accesso del dispositivo stesso
  non ne hanno bisogno.
* **La cassaforte.** Le chiavi sono conservate nella [cassaforte](/docs/automation/vault/) dell’organizzazione. Deve
  essere sbloccata per aggiungere o sostituire una chiave e per creare token.
* **Postgres.** `rportd migrate` aggiunge le tabelle dell’archiviazione cloud (migrazione 2600) e concede al ruolo dei
  dispositivi le due funzioni attraverso cui i processi dei dispositivi registrano ciò che i dispositivi segnalano. Finché
  non vengono concesse, i processi dei dispositivi non conservano alcuno stato e i dispositivi ricevono le loro
  impostazioni solo dai processi API. I nodi della 0.43 accanto alla 0.44 non richiedono nulla, e la 0.43 funziona sul
  database della 0.44 (i dispositivi che si connettono alla 0.43 fermano le loro copie e unità cloud, come quando
  l’archiviazione cloud è disattivata). Vedi [Postgres](/docs/self-hosting/postgres/#upgrades).
* **Un cluster.** Usa le stesse impostazioni `[cloud_storage]` su ogni nodo. Solo i processi API, che hanno la
  cassaforte, creano i token; i processi dei dispositivi li inoltrano sigillati e non possono leggerli.

I dispositivi richiedono la versione 0.44.0 o successiva del client. I client meno recenti non ricevono nulla di nuovo e
non notano alcuna differenza.

### Spazio Procy {#procy-storage}

L’[archiviazione condivisa](/docs/remote-access/shared-storage/) si trova nel bucket di un’organizzazione, che non
richiede nulla di più, oppure nello **spazio Procy**: un bucket che tu, l’operatore del server, gestisci per le
organizzazioni senza un proprio account Google Cloud. Ogni organizzazione vi ha una cartella, con un limite di
dimensione. I file passano direttamente tra i dispositivi o i computer delle persone e Google, con token di breve durata
che il server limita alla cartella dell’organizzazione (e, per le persone, alle cartelle che danno le loro regole).
Server 0.45.0 e successivi; senza `procy_bucket`, lo spazio Procy non viene offerto.

```toml
[cloud_storage]
  ## Il bucket dello spazio Procy. Predefinito: '' (non offerto)
  #procy_bucket = 'example-procy-storage'
  ## La cartella delle cartelle delle organizzazioni: ognuna riceve <procy_prefix><organization id>/. Predefinito: 'orgs/'
  #procy_prefix = 'orgs/'
  ## Il limite di dimensione di un’organizzazione, se un operatore non ne imposta un altro (GB = 10^9 byte, GiB = 2^30).
  ## Predefinito: '10GB'
  #procy_default_limit = '10GB'
  ## Il bucket in cui Google scrive i log di utilizzo di procy_bucket, per i download e le richieste di ogni organizzazione.
  ## Predefinito: '' (vengono contati solo i byte archiviati)
  #procy_usage_logs_bucket = 'example-procy-storage-logs'
  ## Un file di credenziali Google di un account che può gestire procy_bucket. Predefinito: '' (le credenziali
  ## predefinite dell’applicazione: su Google Cloud, l’account di servizio della macchina)
  #procy_credentials = ''
  ## L’account di servizio da cui sono creati i token delle persone, perché un token copiato da un computer smetta di
  ## funzionare dopo 15 minuti. Predefinito: '' (i token delle persone sono creati dal token del server stesso e
  ## funzionano fino a un’ora)
  #procy_token_account = 'procy-storage-tokens@example-project.iam.gserviceaccount.com'
```

Configura i bucket una volta, con il comando [`gcloud`](https://cloud.google.com/sdk/docs/install). Gli esempi usano il
progetto `example-project` e i bucket qui sopra:

```shell
# Il bucket: privato, con i file eliminati e sovrascritti conservati 7 giorni (gli amministratori li ripristinano dal sito)
gcloud storage buckets create gs://example-procy-storage --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention --soft-delete-duration=7d

# I log di utilizzo: Google li scrive ogni ora; eliminali dopo 30 giorni (il server ricorda cosa ha letto per 40)
gcloud storage buckets create gs://example-procy-storage-logs --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention
gcloud storage buckets update gs://example-procy-storage-logs --clear-soft-delete \
  --lifecycle-file=logs-lifecycle.json   # {"rule": [{"action": {"type": "Delete"}, "condition": {"age": 30}}]}
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=group:cloud-storage-analytics@google.com --role=roles/storage.objectCreator
gcloud storage buckets update gs://example-procy-storage \
  --log-bucket=gs://example-procy-storage-logs --log-object-prefix=example-procy-storage

# L’account del server (qui l’account di servizio dei nodi) gestisce i file e legge i log
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectViewer
```

Disattiva il controllo delle versioni degli oggetti: l’eliminazione temporanea conserva già ciò che è stato
sovrascritto. Non aggiungere regole del ciclo di vita che eliminano file nel bucket: il server elimina da sé la cartella
di un’organizzazione, quando è il momento. Una regola che interrompe dopo qualche giorno i caricamenti multiparte
incompleti va bene.

I token delle persone sono creati da un token di 15 minuti di `procy_token_account`, poi limitati alle loro cartelle.
Quindi un token copiato da un computer smette di funzionare dopo 15 minuti. L’account richiede
`roles/storage.objectAdmin` sul bucket, e l’account del server (quello di `procy_credentials`) richiede il ruolo
Creatore token account di servizio su di esso. Può essere l’account del server stesso; allora richiede il ruolo su sé
stesso. L’API IAM Service Account Credentials deve essere attiva nel progetto dell’account:

```shell
# L’account da cui sono creati i token delle persone (procy_token_account)
gcloud iam service-accounts create procy-storage-tokens --project=example-project
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-storage-tokens@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud iam service-accounts add-iam-policy-binding procy-storage-tokens@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

Senza `procy_token_account`, i token delle persone sono creati dal token del server stesso, e funzionano fino a un’ora
dopo la loro creazione; il server lo dice all’avvio. Se il server non può creare i token dell’account, le persone non
possono aprire l’archiviazione condivisa nello spazio Procy, e il server registra il motivo.

Le organizzazioni non vedono mai il tuo account né il messaggio di Google. Un errore dello spazio Procy (creare token,
elencare o ripristinare file eliminati) risponde loro 503 `shared_storage_unavailable` in termini generici, e anche un
problema di un dispositivo con esso è segnalato in termini generici; la causa è solo nel log del server.

* **Chi lo riceve.** Su un server con [operatori della piattaforma](/docs/self-hosting/multi-tenancy/#operator-enabled-features),
  un operatore attiva lo spazio Procy per ogni organizzazione e può impostarne il limite; le organizzazioni possono
  richiederlo. Su un server senza operatori, ogni organizzazione può sceglierlo.
* **Il limite è flessibile.** Il server conta la cartella di ogni organizzazione ogni ora. Nel frattempo, ciò che
  `procy` e le copie e le unità cloud dei dispositivi segnalano di aver scritto conta subito per il limite, così smette
  di dare accesso in scrittura entro pochi minuti da quando un’organizzazione supera il limite, e con certezza entro
  un’ora. Dove i dispositivi si connettono a un [processo dei dispositivi](/docs/self-hosting/postgres/#node-roles)
  separato, ciò che caricano conta solo al conteggio orario. Gli amministratori ricevono un’email all’80% e al
  100%. Contano solo i file presenti: i file eliminati temporaneamente te li fattura Google, ma non contano per il
  limite.
* **Utilizzo.** Il conteggio orario, e i download e le richieste letti dai log di utilizzo, sono le metriche
  `shared_storage_bytes`, `shared_storage_download_bytes` e `shared_storage_requests` della
  [misurazione dell’utilizzo](/docs/self-hosting/payment-provider/), nelle pagine di utilizzo e nelle stime dei costi.
  Senza `procy_usage_logs_bucket`, vengono contati solo i byte archiviati.
* **Eliminazione.** La cartella di un’organizzazione viene eliminata 30 giorni dopo che l’organizzazione viene
  eliminata, disattiva lo spazio Procy o sposta altrove l’archiviazione condivisa, o dopo che un operatore le disattiva
  lo spazio Procy; sceglierlo di nuovo prima di allora annulla l’eliminazione. Anche una cartella vuota viene
  programmata, perché token rilasciati prima possono ancora scriverci. Una cartella non viene mai eliminata finché
  l’organizzazione usa lo spazio Procy: il tuo interruttore è attivo per lei, e la sua archiviazione condivisa è attiva
  nello spazio Procy. L’attività oraria si regola su questo: programma l’eliminazione di una cartella che ha file e che
  nessuno usa, e annulla quella di una cartella in uso. Così una modifica di un’organizzazione che lascia lo spazio
  Procy riesce anche quando l’eliminazione non si può programmare in quel momento; l’attività oraria recupera. Ogni
  passaggio è nel registro di audit.
* **Attività.** Il conteggio, la lettura dei log e l’eliminazione vengono eseguiti su un solo nodo di un cluster alla
  volta.
* **Accesso in uscita.** Il server crea i token con `sts.googleapis.com` e `iamcredentials.googleapis.com`, accede a
  `oauth2.googleapis.com` (o al server dei metadati su Google Cloud, dove la VM richiede l’ambito di accesso
  `cloud-platform`; IAM lo limita comunque) ed elenca, ripristina ed elimina su `storage.googleapis.com`, su TCP 443. I
  computer delle persone e i dispositivi raggiungono `storage.googleapis.com` da soli.
* **Costi.** Google ti fattura ciò che è archiviato (anche i file eliminati temporaneamente, per 7 giorni), le richieste
  e i dati scaricati verso internet. Vedi i [prezzi di Google](https://cloud.google.com/storage/pricing).
* **Privacy.** Puoi leggere i file nello spazio Procy, e Procy non li cifra. Dillo alle tue organizzazioni, come fa
  procy.sh nella sua [informativa sulla privacy](https://procy.sh/privacy).

### Posizioni senza chiave {#locations-without-a-key}

Le organizzazioni possono dare l’accesso a una posizione di archiviazione con **L’account Google di Procy** invece che
con una chiave propria (vedi [backup](/docs/devices/backups/#access-without-a-key)). Quell’account è un account di
servizio tuo, dell’operatore. Server 0.50.0 e successivi; senza `customer_account` la scelta non viene offerta, e le
posizioni di questo tipo già esistenti non ricevono token.

```toml
[cloud_storage]
  ## The service account of storage locations without a key. Default: '' (not offered)
  #customer_account = 'procy-customers@example-project.iam.gserviceaccount.com'
```

Configuralo una volta:

```shell
# The account that organizations give access to their buckets
gcloud iam service-accounts create procy-customers --project=example-project \
  --display-name="Procy for customers"

# The server's account (of procy_credentials, here the nodes' service account) makes its tokens
gcloud iam service-accounts add-iam-policy-binding procy-customers@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

* **Non dare all’account ruoli propri.** Sono le organizzazioni a dargli ruoli sui propri bucket: Storage Object Admin,
  e Storage Legacy Bucket Reader per leggere le etichette del bucket. Non dargli mai accesso a un tuo bucket. Il server
  rifiuta comunque `procy_bucket`, `procy_usage_logs_bucket` e il bucket delle registrazioni dei desktop.
* **L’etichetta.** Prima di aggiungere una posizione di questo tipo, e prima di ogni nuovo token, il server legge con
  l’account l’etichetta `procy-organization` del bucket. Usa il bucket solo se l’etichetta è l’id dell’organizzazione.
  Così un’organizzazione non può indicare il bucket di un’altra, anche se l’account è lo stesso per tutte.
* **Token.** Il server crea i token dell’account con `procy_credentials` (o con le credenziali predefinite
  dell’applicazione) e li limita al bucket e alla cartella della posizione, come con una chiave. I dispositivi vedono una
  posizione del genere come una con chiave: ai client non serve nulla di nuovo.
* **Accesso in uscita.** `iamcredentials.googleapis.com`, `sts.googleapis.com` e `storage.googleapis.com`, su TCP 443.
* **Un cluster.** Imposta lo stesso `customer_account` su ogni nodo.

I [backup](/docs/devices/backups/) inviano anche un’email agli amministratori dell’organizzazione quando i backup smettono
di arrivare. Le email passano per [`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp).
