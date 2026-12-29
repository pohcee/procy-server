---
title: "Archiviazione cloud"
weight: 8
slug: cloud-storage
source_hash: 857f04d41eae580312cb3401fce77945e1f241e7a897bb1013985be8c9f17628
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** L’archiviazione cloud è una novità. Richiede la versione 0.44.0 o successiva del client Procy sul dispositivo,
e del server Procy se lo ospiti tu. Conserva un backup dei file importanti e
[segnalacelo](https://github.com/pohcee/procy-server/issues) se qualcosa non funziona.
{{< /hint >}}

L’archiviazione cloud collega un dispositivo a un bucket del tuo Google Cloud Storage. Fa due cose:

* **Copie.** Copia una cartella di un dispositivo, o un’unità condivisa della sua rete, in un bucket. In una direzione,
  o in entrambe con le eliminazioni. Le copie vengono eseguite secondo una pianificazione e la prima può essere molto
  grande.
* **Unità cloud.** Crea sul dispositivo una lettera di unità o una cartella il cui contenuto è un bucket. I programmi
  sul dispositivo vi aprono e salvano i file come su un disco locale. Una cache sul disco del dispositivo mantiene
  rapido il salvataggio.

Entrambe si configurano sul sito, nella scheda **File → Archiviazione cloud** del dispositivo. Il lavoro lo fa il dispositivo. Per
dare le stesse copie e unità cloud a molti dispositivi in una volta, usa un [profilo dei dispositivi](/docs/devices/device-profiles/#cloud-storage).

Per copiare i backup che un dispositivo crea già, e conservarne uno a settimana, vedi i [backup](/docs/devices/backups/).
Una copia tiene un’intera cartella allineata con il bucket; un backup copia solo il backup più recente di una cartella,
secondo una pianificazione, e lì i dispositivi non possono eliminare nulla.

Per un unico spazio di archiviazione condiviso da tutte le sedi e le persone dell’organizzazione, che le persone aprono
anche come unità sul proprio computer, vedi l’[archiviazione condivisa](/docs/remote-access/shared-storage/). Anche copie
e unità cloud possono andarci.

## Dove vanno i tuoi file {#where-your-files-go}

```text
 site                                                         Google Cloud
┌───────────────────────────────────────────┐               ┌───────────────────┐
│ device: Procy client ── folder / NAS      │ ── HTTPS ───▶ │ your bucket       │
│           └─ cloud drive (Z:)             │ ◀── direct ──▶│                   │
└─────────────▲─────────────────────────────┘               └───────────────────┘
              │ settings, short-lived access, status
       ┌──────┴──────┐
       │ Procy       │  never receives file contents
       └─────────────┘
```

Il contenuto dei file passa direttamente tra il tuo dispositivo e il tuo bucket Google Cloud Storage; i server Procy non
lo ricevono mai. Procy conserva il nome del bucket, le impostazioni, lo stato segnalato dal dispositivo, i percorsi dei
file nei messaggi di errore e, se lo scegli, la chiave dell’account di servizio, cifrata.

Così una prima copia di grandi dimensioni procede alla velocità della connessione internet della sede stessa e non
conta nel tuo trasferimento Procy. Il bucket te lo fattura Google.

## Nomi {#names}

| Nome | Che cos’è |
| --- | --- |
| **Posizione di archiviazione** | un bucket, con una cartella facoltativa al suo interno, e il modo in cui i dispositivi vi accedono. Si configura una volta per l’organizzazione |
| **Copia** | una cartella o un’unità condivisa di un dispositivo, copiata in una cartella di una posizione di archiviazione secondo una pianificazione |
| **Unità cloud** | una cartella di una posizione di archiviazione che appare come unità o cartella su un dispositivo |
| **Posizione di sola aggiunta** | una posizione di archiviazione in cui i dispositivi possono aggiungere e leggere file, ma mai modificarli o eliminarli. I [backup](/docs/devices/backups/) ne hanno bisogno |

## Configurare un bucket {#set-up-a-bucket}

Ti servono un progetto Google Cloud con la fatturazione attiva e il comando
[`gcloud`](https://cloud.google.com/sdk/docs/install). Procy non crea bucket. Gli esempi usano il progetto
`example-project` e il bucket `example-archive`.

### 1. Creare il bucket {#1-create-the-bucket}

```shell
gcloud storage buckets create gs://example-archive --project=example-project \
  --location=europe-west1 --uniform-bucket-level-access
```

Scegli una località vicina ai tuoi dispositivi: il traffico tra regioni, e verso internet, costa di più.

### 2. Conservare per un po’ i file eliminati {#2-keep-deleted-files-for-a-while}

Una copia in entrambe le direzioni, una copia con **Rispecchia** e un’unità cloud eliminano i file nel bucket quando
vengono eliminati sul dispositivo. Assicurati che un errore si possa annullare:

* **L’eliminazione temporanea** (soft delete) conserva i file eliminati per un certo numero di giorni. Google la attiva
  per i nuovi bucket, per 7 giorni, a meno che la tua organizzazione non l’abbia cambiato. Per impostarla tu:

  ```shell
  gcloud storage buckets update gs://example-archive --soft-delete-duration=14d
  ```

* **Il controllo delle versioni degli oggetti** conserva anche le versioni che un file aveva prima di essere
  sostituito. Aggiungi una regola del ciclo di vita che elimini le vecchie versioni dopo un certo tempo, altrimenti
  vengono conservate, e fatturate, per sempre.

  ```shell
  gcloud storage buckets update gs://example-archive --versioning
  ```

**Verifica accesso** sul sito mostra per quanto tempo si possono recuperare i file eliminati.

### 3. Concedere l’accesso {#3-give-access}

Scegli come i dispositivi raggiungono il bucket. Non puoi combinare questi modi in una posizione di archiviazione, ma
puoi avere più posizioni per lo stesso bucket.

| Accesso | Procy conserva | Il dispositivo riceve |
| --- | --- | --- |
| **Chiave dell’account di servizio** (predefinito) | la chiave, cifrata nella [cassaforte](/docs/automation/vault/) dell’organizzazione | solo token che durano un’ora e funzionano solo in questo bucket e in questa cartella |
| **L’account Google di Procy** | nulla di segreto: dai all’account Google di Procy l’accesso al bucket | gli stessi token brevi che con una chiave |
| **L’accesso del dispositivo stesso** | nulla di segreto | nulla da Procy: usa credenziali Google già presenti su di esso |

**Con una chiave dell’account di servizio**, crea un account di servizio, concedigli l’accesso al bucket e crea una
chiave:

```shell
gcloud iam service-accounts create procy-storage --project=example-project \
  --display-name="Procy cloud storage"

gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com \
  --role=roles/storage.objectUser

# Facoltativo: permette a Verifica accesso di leggere l’impostazione di eliminazione temporanea del bucket
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com \
  --role=roles/storage.legacyBucketReader

gcloud iam service-accounts keys create procy-storage.json \
  --iam-account=procy-storage@example-project.iam.gserviceaccount.com
```

Concedi il ruolo sul bucket, non sul progetto, così la chiave apre solo questo bucket. Carica `procy-storage.json` nel
passaggio successivo, poi elimina il file. Se la tua organizzazione non consente le chiavi degli account di servizio,
usa l’account Google di Procy o l’accesso del dispositivo stesso.

**Con l’account Google di Procy**, non conservi nessuna chiave. Il sito mostra questa scelta solo se il server la offre.
Mostra l’email dell’account e i comandi da eseguire, con il tuo bucket e la tua organizzazione già inseriti:

```shell
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:<Procy's account> --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:<Procy's account> --role=roles/storage.legacyBucketReader
gcloud storage buckets update gs://example-archive --update-labels=procy-organization=<organization id>
```

L’account di Procy è lo stesso per ogni organizzazione. Per questo il bucket deve avere l’etichetta
`procy-organization=<organization id>`, che dice che appartiene alla tua organizzazione: nessun’altra organizzazione può
usare il tuo bucket tramite Procy. Procy legge l’etichetta prima di aggiungere la posizione, e prima di dare a un
dispositivo un nuovo accesso. Vedi [accesso senza chiave](/docs/devices/backups/#access-without-a-key).

**Con l’accesso del dispositivo stesso**, il dispositivo usa, in quest’ordine:

1. il file della chiave indicato in `google_credentials` nelle sue [impostazioni `[storage]`](/docs/devices/cloud-storage/);
2. il file indicato dalla variabile d’ambiente `GOOGLE_APPLICATION_CREDENTIALS` del client Procy;
3. le credenziali predefinite dell’applicazione di gcloud (`gcloud auth application-default login`) dell’account con
   cui gira il client;
4. su una VM Google Cloud, l’account di servizio della VM. La VM ha bisogno dell’ambito di accesso allo storage "Read
   Write" o "Full".

Concedi a quell’account `roles/storage.objectUser` sul bucket, oppure `roles/storage.objectViewer` se scarica soltanto.
Procy non può verificare questo accesso per te: ogni copia e unità cloud mostra ciò che ha trovato il dispositivo.

{{< hint type=warning >}}
**L’accesso del dispositivo stesso presta la sua identità Google ai tuoi amministratori.** Gli amministratori
dell’organizzazione possono configurare sul dispositivo una copia o un’unità cloud per qualsiasi bucket che l’account
del dispositivo può raggiungere, non solo quelli che avevi in mente. Limitalo con `allowed_buckets` nelle
[impostazioni `[storage]`](/docs/devices/cloud-storage/#the-settings) del dispositivo e concedi all’account del
dispositivo ruoli solo sui bucket di cui ha bisogno.
{{< /hint >}}

### 4. Aggiungere la posizione di archiviazione {#4-add-the-storage-location}

**Impostazioni → Archiviazione cloud → Aggiungi posizione**. Inserisci:

* **Nome**, ad esempio "Archivio".
* **Bucket**: il suo nome, `example-archive`.
* **Cartella nel bucket** (facoltativa): i dispositivi vedono solo questa cartella, ad esempio `procy/`. Lascia vuoto
  per l’intero bucket.
* **Accesso**: carica il file della chiave, scegli l’account Google di Procy, oppure scegli l’accesso del dispositivo
  stesso.
* **I dispositivi possono solo aggiungere file** (facoltativo): vedi [posizioni di sola aggiunta](#add-only-locations).

La chiave non viene mai più mostrata. Per sostituirla, caricane una nuova. Con una chiave o con l’account Google di
Procy, Procy verifica poi l’accesso: elenca la cartella, vi scrive ed elimina un file di 1 byte `.procy-check-…` e legge
l’impostazione di eliminazione temporanea del bucket. Mostra quali di queste operazioni sono riuscite. **Verifica
accesso** nel menu della posizione lo rifà.

Modificare il bucket o la cartella di una posizione, ed eliminarla, viene rifiutato finché copie o unità cloud la
usano. Il messaggio le elenca.

**Una posizione di archiviazione è il confine tra le sedi.** Ogni dispositivo con una copia o un’unità cloud su una
posizione può leggere e scrivere tutto ciò che si trova sotto la cartella della posizione, non solo la cartella della
propria copia: i token creati da Procy sono limitati al bucket e alla cartella della posizione. I dispositivi che vi
hanno solo copie in download o solo unità di sola lettura ricevono un accesso in sola lettura. Per tenere separate sedi
o reparti, dai a ciascuno la propria posizione, con la propria cartella (o il proprio bucket), ad esempio `site-1/` e
`site-2/`. In una [posizione di sola aggiunta](#add-only-locations), ogni elemento raggiunge solo la propria cartella.

### Posizioni di sola aggiunta {#add-only-locations}

Con **I dispositivi possono solo aggiungere file**, i dispositivi ricevono un accesso che può aggiungere file e
leggerli, ma mai modificarli o eliminarli. Un dispositivo compromesso non può danneggiare ciò che è già nel bucket.
Funziona con una chiave e con l’account Google di Procy, non con l’accesso del dispositivo stesso.

I [backup](/docs/devices/backups/) hanno bisogno di una posizione così. Oltre ai backup, accetta solo copie in
caricamento con **Mantieni**, copie in download e unità cloud di sola lettura. Le copie che eliminano o modificano file
nel bucket, e le unità che scrivono, non possono usarla. **Verifica accesso** prova anche a eliminare il suo file di test
con l’accesso di un dispositivo: **I dispositivi non possono eliminare file, come deve essere** è il risultato buono.

In una posizione di sola aggiunta, ogni copia, unità cloud o backup ha accesso solo alla propria cartella, non a tutta
la posizione. Così i dispositivi possono condividere la posizione senza leggere i backup degli altri. Un elemento la cui
cartella è la radice della posizione raggiunge comunque tutta la posizione: dai a ciascuno una cartella propria.

Una posizione di sola aggiunta non può condividere la propria cartella con un’altra posizione di archiviazione
dell’organizzazione nello stesso bucket: né la stessa cartella, né una al suo interno, né una che la contiene.
L’[archiviazione condivisa](/docs/remote-access/shared-storage/) non può stare in una posizione di sola aggiunta.

## Copie {#copies}

Apri il dispositivo, la sua scheda **File → Archiviazione cloud**, e fai clic su **Aggiungi copia**.

| Impostazione | Scelte | Predefinito |
| --- | --- | --- |
| **Da** | una cartella sul dispositivo (`D:\Exports`, `/srv/exports`, `\\nas01\exports`), oppure un’unità condivisa salvata e una sua cartella | — |
| **A** | una posizione di archiviazione, o l’[archiviazione condivisa](/docs/remote-access/shared-storage/#copies-and-cloud-drives-on-devices), e una sua cartella | `<nome del dispositivo>/<ultima parte della cartella>/` (nell’archiviazione condivisa `devices/<nome del dispositivo>/<ultima parte della cartella>/`), oppure una libera ([sotto](#one-folder-one-writer)) |
| **Direzione** | **Carica** (dispositivo → bucket), **Scarica** (bucket → dispositivo), **Entrambe le direzioni** | Carica |
| **Eliminazioni** (una direzione) | **Mantieni**: un file eliminato all’origine resta dall’altro lato. **Rispecchia**: viene eliminato anche lì, se l’ha copiato questa copia | Mantieni |
| **Quando un file cambia da entrambe le parti** (entrambe le direzioni) | **Mantieni entrambe**, **Vince la più recente**, **Vince il dispositivo**, **Vince il bucket** | Mantieni entrambe |
| **Controlla ogni** | da 1 minuto a 24 ore | 5 minuti |
| **Solo in una fascia oraria giornaliera** | da e fino a, nell’ora locale del dispositivo, ad esempio dalle 20:00 alle 06:00 | sempre |
| **Limite di velocità** | Mbit/s | nessun limite |
| **Salta i file con nome** | un modello per riga; `*` indica qualsiasi sequenza di caratteri | `~$*`, `*.tmp`, `Thumbs.db`, `desktop.ini`, `.DS_Store` |
| **Fermati e chiedi se un’esecuzione eliminerebbe più del** | una percentuale dei file | 25 % |

Ogni copia mostra il suo stato, l’ultima esecuzione, i file e i byte sincronizzati, quanti conflitti ha salvato e gli
errori della sua ultima esecuzione (fino a 20 percorsi). Il suo menu contiene **Esegui ora**, **Pausa** e **Riprendi**,
**Modifica** ed **Elimina**.

**Elimina** ferma la copia. Non elimina nulla, né nel bucket né sul dispositivo. Il dispositivo conserva l’indice della
copia per 7 giorni, nel caso in cui ritorni.

### Una cartella, uno scrittore {#one-folder-one-writer}

In una posizione di archiviazione, due copie o unità cloud non possono usare la stessa cartella, o una dentro l’altra
(`a/` e `a/b/`; la cima della posizione contiene ogni cartella), quando almeno una di esse scrive nel bucket: una copia
in caricamento o in entrambe le direzioni, oppure un’unità cloud che non è di sola lettura. Si sovrascriverebbero ed
eliminerebbero a vicenda i file. Questo vale per tutti i dispositivi dell’organizzazione. Le copie in download e le
unità di sola lettura possono condividere una cartella.

Aggiungere o modificare una copia o un’unità di questo tipo viene rifiutato, con un messaggio che elenca le copie e le
unità che lo impediscono. Scegli un’altra cartella. La cartella predefinita di una nuova copia evita una cartella già
occupata: se `web-01/Exports/` è occupata, diventa `web-01/Exports 2/`, poi `web-01/Exports 3/`. Non può evitare
un’unità cloud che scrive nell’intera posizione, o nella cartella del dispositivo (`web-01/`): dai a un’unità del
genere una cartella tutta sua, oppure un accesso in sola lettura.

### Direzione ed eliminazioni {#direction-and-deletions}

* **Carica**: il bucket riceve ciò che ha il dispositivo. Un file modificato nel bucket viene sostituito dalla versione
  del dispositivo la volta successiva in cui Procy confronta l’intero bucket (vedi [copie di grandi
  dimensioni](#large-copies)). I file presenti solo nel bucket restano, a meno che non vi siano stati copiati dal
  dispositivo e poi eliminati su di esso, con **Rispecchia**.
* **Scarica**: il dispositivo riceve ciò che ha il bucket. Lo stesso, nell’altra direzione.
* **Entrambe le direzioni**: le modifiche su un lato passano all’altro, eliminazioni comprese. È una vera
  sincronizzazione bidirezionale, quindi non ha l’impostazione Eliminazioni.

**Rispecchia** elimina nella destinazione solo i file che questa copia ha copiato e che in seguito sono stati eliminati
all’origine. I file che non ha mai copiato, come quelli che si trovavano già nella cartella del bucket o che qualcun
altro vi ha messo, non vengono mai eliminati. Allo stesso modo una copia in entrambe le direzioni non elimina mai un
file di cui non ha traccia: un file trovato su un solo lato viene copiato sull’altro.

### Entrambe le direzioni: le regole {#both-ways-the-rules}

Procy conserva, per ogni file, lo stato su cui i due lati si sono accordati l’ultima volta. Un’esecuzione confronta
ciascun lato con esso:

| Dispositivo | Bucket | Cosa succede |
| --- | --- | --- |
| modificato | invariato | caricato |
| invariato | modificato | scaricato |
| modificato | modificato, con lo stesso contenuto | non si sposta nulla |
| modificato | modificato | decide **Quando un file cambia da entrambe le parti** |
| nuovo | nuovo, diverso | decide **Quando un file cambia da entrambe le parti** |
| eliminato | invariato | eliminato nel bucket |
| invariato | eliminato | eliminato sul dispositivo |
| eliminato | modificato | scaricato: una modifica prevale su un’eliminazione |
| modificato | eliminato | caricato |

Quando un file cambia da entrambe le parti:

| Scelta | Cosa succede |
| --- | --- |
| **Mantieni entrambe** | il file del dispositivo mantiene il suo nome su entrambi i lati; la versione del bucket viene salvata accanto (sotto) |
| **Vince la più recente** | su entrambi i lati viene mantenuta la versione modificata per ultima; quella del dispositivo se gli orari coincidono |
| **Vince il dispositivo** | su entrambi i lati viene mantenuta la versione del dispositivo |
| **Vince il bucket** | su entrambi i lati viene mantenuta la versione del bucket |

Con **Mantieni entrambe**, la versione del bucket viene salvata su entrambi i lati come
`name (conflict, bucket, 2026-12-25 14.03).ext`. L’ora è quella locale del dispositivo; se il nome è già occupato
vengono aggiunti `, 2`, `, 3` e così via.

**Vince la più recente** confronta le date di modifica dei file, quindi un dispositivo con l’orologio sbagliato sceglie
il vincitore sbagliato.

Solo **Mantieni entrambe** conserva entrambe le versioni. Con le altre scelte, la versione che perde va persa, a meno che
il bucket non conservi le versioni eliminate o vecchie (vedi il [passaggio 2](#2-keep-deleted-files-for-a-while)) o che
il dispositivo abbia un backup.

### Trattenuto: un’esecuzione che eliminerebbe molto {#held-a-run-that-would-delete-a-lot}

Un’esecuzione si ferma prima di modificare qualsiasi cosa, e la copia mostra **Trattenuto**, quando:

| Motivo | Cosa ha visto Procy |
| --- | --- |
| Manca la cartella da copiare | la cartella non c’è, ma in precedenza sono stati copiati dei file. Un disco o un’unità condivisa potrebbe essere scollegato |
| La cartella da copiare è vuota | c’è ed è vuota, e l’esecuzione eliminerebbe file dall’altro lato |
| La cartella del bucket è vuota | è vuota, e l’esecuzione eliminerebbe file sul dispositivo |
| Un nuovo indice | l’indice della copia è nuovo o è stato ricostruito (vedi [copie di grandi dimensioni](#large-copies)), e l’esecuzione eliminerebbe dei file |
| Troppe eliminazioni | l’esecuzione eliminerebbe più della percentuale impostata dei file della copia |
| Lo spazio Procy è pieno | la copia carica nell’[archiviazione condivisa nello spazio Procy](/docs/remote-access/shared-storage/#the-size-limit-procy-storage), che ha superato il suo limite di dimensione. Riparte da sola appena c’è spazio; non c’è **Continua** |

Una cartella di origine o del bucket vuota trattiene un’esecuzione che eliminerebbe dei file, qualunque cosa
registri l’indice. La prima esecuzione dopo un indice nuovo o ricostruito non elimina mai nulla senza **Continua**.
Un’esecuzione che elimina 10 file o meno non viene mai trattenuta per la percentuale. Una percentuale di 0 o 100
disattiva quel controllo; gli altri trattengono comunque.

Guarda che cosa è successo. Se le eliminazioni sono corrette, fai clic su **Continua**: l’esecuzione prosegue, questa
volta. **Annulla e metti in pausa** mette in pausa la copia e non elimina nulla. In caso di troppe eliminazioni, alzare
la percentuale in **Modifica** lascia proseguire anche l’esecuzione successiva.

### La fascia oraria giornaliera {#the-daily-window}

Un’esecuzione parte solo all’interno della fascia oraria. I file in corso di copia quando la fascia si chiude vengono
completati; il resto attende la fascia successiva. Anche **Esegui ora** fuori dalla fascia la attende. Senza una fascia
oraria, la copia viene eseguita in qualsiasi momento.

### Copie di grandi dimensioni {#large-copies}

Le copie sono pensate per cartelle con molti file e per prime copie di terabyte.

* **Nulla viene copiato due volte.** Un file con la stessa dimensione e lo stesso contenuto (CRC32C) su entrambi i lati
  non viene mai trasferito. Quindi, se il bucket ha già i file, ad esempio da `gcloud storage rsync`, la prima
  esecuzione si limita a confrontarli.
* **I caricamenti interrotti riprendono.** I file oltre 8 MiB vengono caricati a parti. Dopo un riavvio del dispositivo
  o del client, o una connessione persa, il caricamento riprende da dove si era fermato, per un massimo di sei giorni.
* **I file invariati non vengono riletti.** Il dispositivo conserva un indice di ciò che ha copiato. Un file con
  dimensione e data di modifica invariate non viene letto.
* **Il bucket non viene elencato a ogni esecuzione.** Una copia in caricamento elenca il bucket alla prima esecuzione,
  poi una volta al giorno, dopo un’esecuzione che non si è conclusa correttamente e quando il bucket ha rifiutato una
  scrittura perché lì era cambiato qualcosa. Nel frattempo si fida del suo indice, quindi un’esecuzione su un milione di
  file invariati non fa alcuna richiesta a Google. Le copie in download e in entrambe le direzioni elencano il bucket a
  ogni esecuzione.
* **I file in scrittura attendono.** Un file modificato negli ultimi 10 secondi viene lasciato all’esecuzione
  successiva.
* **Più file alla volta.** 8 per impostazione predefinita; l’impostazione `max_parallel` del dispositivo lo modifica.
* **Contenuto verificato.** Ogni caricamento porta con sé il suo CRC32C, così Google rifiuta un file che è cambiato
  lungo il percorso. I download vengono scritti in un file temporaneo `.procy-….tmp` accanto al file, verificati e poi
  rinominati al loro posto. Nulla nel bucket che sia cambiato nel frattempo viene sovrascritto: Procy ricontrolla
  all’esecuzione successiva.

L’indice si trova nella cartella dei dati del dispositivo, `storage/copies/<copy id>`. Se viene eliminato, l’esecuzione
successiva confronta completamente i due lati. I file già uguali non vengono copiati di nuovo, e quell’esecuzione non
elimina nulla senza **Continua**.

L’uso della memoria non cresce con il numero di file. Un dispositivo a 32 bit può copiare fino a circa 10 milioni di file
in una sola copia.

### Cosa non viene copiato {#what-isnt-copied}

* **Collegamenti e file speciali** (collegamenti simbolici, junction di Windows, dispositivi e segnaposto cloud che non
  si possono leggere) vengono lasciati stare. Non vengono mai eliminati su nessuno dei due lati.
* **I nomi che l’altro lato non può contenere**, come `a:b.txt` su Windows, vengono saltati. Sono elencati negli errori
  della copia, mai rinominati.
* **Hard link e permessi.** Un file con due hard link viene copiato due volte. I file nel bucket non hanno proprietario
  né permessi; i file che il dispositivo scarica ricevono i valori predefiniti della cartella.
* **La data di modifica viene mantenuta**, nel `goog-reserved-file-mtime` dell’oggetto, come fa `gcloud storage`.
* **Le cartelle vuote** diventano oggetti `folder/` nel bucket, come le crea la console Google Cloud.
* **I file saltati** e i file temporanei `.procy-*.tmp`.

### Un’unità condivisa come origine {#a-shared-drive-as-the-source}

Una copia può leggere un’unità condivisa [salvata nella scheda Unità del dispositivo](/docs/remote-access/drives/#save-a-shared-drive).
Il dispositivo riceve allora la password dell’unità condivisa per leggerla. È sigillata in modo che solo questo
dispositivo possa aprirla, tenuta solo nella memoria del dispositivo ed eliminata quando la copia viene eliminata. Il
dispositivo legge la condivisione come fa l’unità: firmata, cifrata quando il file server lo offre, mai come guest.

Se non vuoi che il dispositivo riceva la password, fai connettere la condivisione al sistema operativo del dispositivo e
copiala come cartella: `\\nas01\exports`, oppure `/mnt/exports` su Linux. Il client Procy deve poterla leggere con
l’account con cui gira. Su Windows è Local System, che in un dominio raggiunge una condivisione con l’account del
computer stesso.

## Unità cloud {#cloud-drives}

{{< hint type=note >}}
Le unità cloud funzionano su dispositivi Linux (amd64 e arm64) e Windows. Richiedono il programma `procy` accanto al
client Procy, dove lo mettono gli installer. Vedi [il lato del dispositivo](/docs/devices/cloud-storage/#cloud-drives).
{{< /hint >}}

Apri il dispositivo, la sua scheda **File → Archiviazione cloud**, e fai clic su **Aggiungi unità cloud**.

| Impostazione | Scelte | Predefinito |
| --- | --- | --- |
| **Posizione di archiviazione** | una posizione di archiviazione, o l’archiviazione condivisa, e una sua cartella | — |
| **Come lettera di unità** o **In una cartella vuota** | Windows: una lettera di unità (`Z:`) o una cartella vuota; Linux: una cartella vuota (`/mnt/archive`) | Windows: una lettera libera (sotto) |
| **Sola lettura** | sì o no | no |
| **Cache locale**, **Al massimo** | quanto disco del dispositivo può usare la cache, in GiB (1.024 MiB) | 10 GiB |
| **Lascia libero su disco** | la cache lascia libera almeno questa quantità del disco | 1 GiB |
| **Conserva i file non usati per** | i file che nessuno ha aperto per questo tempo vengono tolti dalla cache | 7 giorni |
| **Carica dopo** | i secondi per cui un file deve essere chiuso e invariato prima di essere caricato | 5 secondi |
| **Aggiorna gli elenchi delle cartelle dopo** | per quanto tempo ci si fida dell’elenco di una cartella; le modifiche fatte da altri nel bucket compaiono dopo questo tempo | 60 secondi |
| **Per tutti gli utenti del dispositivo** | attivo: ogni account del dispositivo vede l’unità; disattivato: solo l’account del client Procy | attivo |

Una cartella viene creata se non esiste. Su Windows, senza una scelta, l’unità riceve la prima lettera a partire da `Z:`
a scendere che nessun’altra unità cloud del dispositivo usa. Procy non può vedere quali lettere sono occupate sul
dispositivo: scegline una libera.

Ogni unità mostra se è montata (o perché no), la cache che usa, i file in attesa di caricamento, i conflitti che ha
salvato e i suoi ultimi errori.

### Come si comporta {#how-it-behaves}

* **Lettura.** I file vengono letti a pezzi, man mano che i programmi li chiedono, e conservati nella cache. Aprire un
  file di 10 GB per leggerne la prima pagina legge solo quella pagina.
* **Salvataggio.** Un file viene salvato prima nella cache e caricato quando è rimasto chiuso e invariato per **Carica
  dopo**. I programmi non attendono mai la rete.
* **Riavvii e interruzioni.** I file non ancora caricati restano nella cache, anche quando il dispositivo o il client si
  riavviano, e vengono caricati quando il bucket torna raggiungibile. I file presenti nella cache si possono leggere
  anche mentre il bucket non è raggiungibile.
* **Modificato da qualcun altro.** Se un file è stato modificato nel bucket dopo che un programma sul dispositivo lo ha
  letto, il salvataggio non lo sostituisce: finisce in una copia accanto con "conflict" nel nome.
* **Cartelle.** Una cartella è un nome con cui iniziano i file al suo interno, oppure un oggetto `folder/`. Così i
  bucket scritti da altri programmi appaiono corretti. Rinominare un file lo copia ed elimina quello vecchio. Rinominare
  una cartella rinomina ogni file al suo interno, uno dopo l’altro: per un momento, gli altri vedono alcuni file con un
  nome e alcuni con l’altro.
* **Spazio.** L’unità mostra lo spazio libero del disco della cache. Il bucket non ha una dimensione.
* **Chi la vede.** Su Windows l’unità appartiene al servizio del client Procy e ogni account la vede, come un’unità di
  rete. Su Linux, **Per tutti gli utenti** richiede `user_allow_other` in `/etc/fuse.conf`, oppure che il client giri
  come root. Altrimenti solo l’account del client vede l’unità, e il suo stato lo segnala. I file risultano di proprietà
  dell’account del client.

**Elimina** attende che ogni file in attesa sia stato caricato, fino a 10 minuti, poi rimuove l’unità. Nel bucket non
viene eliminato nulla. I file che a quel punto non è stato possibile caricare restano nella cartella della cache del
dispositivo.

### Non per tutto {#not-for-everything}

Non tenere su un’unità cloud:

* database, dischi di macchine virtuali e file di dati di Outlook (`.pst`);
* file che più programmi o computer scrivono contemporaneamente. Due unità cloud sullo stesso bucket non bloccano i
  file l’una per l’altra.

Copia questi file con lo strumento di backup del programma stesso.

## La pagina Tunnel {#the-tunnels-page}

Anche la pagina **Tunnel** mostra le unità e l’archiviazione cloud:

* Sulla **Mappa**, ogni dispositivo mostra le sue unità mappate, le unità cloud e le copie. Ogni posizione di
  archiviazione è una nuvola a destra, con una linea verso ogni dispositivo che la usa. La linea si muove mentre i file
  vengono copiati o caricati, ed è rossa e tratteggiata quando qualcosa richiede attenzione. Fai clic su un dispositivo
  per vedere le sue unità e copie, con i pulsanti **Mappa unità** e per aprire **Archiviazione cloud**.
* Nell’**Elenco**, scegli **Unità** per elencare le unità mappate (chi le ha mappate, da quale computer), le unità cloud
  e le copie, per dispositivo. Ognuna rimanda alla sua scheda. Viene elencata anche
  l’[archiviazione condivisa](/docs/remote-access/shared-storage/#open-drives) che le persone hanno aperta sui loro computer.

## Stati e risoluzione dei problemi {#states-and-troubleshooting}

### Stati di una copia {#states-of-a-copy}

| Stato | Significato |
| --- | --- |
| **In attesa del dispositivo** | il dispositivo non ha ancora segnalato la copia. Riceve le impostazioni quando è online |
| **In attesa** | fino alla prossima esecuzione, o finché non si apre la fascia oraria |
| **Analisi in corso** | confronto tra dispositivo e bucket |
| **Copia in corso** | i file si stanno spostando; mostra quanti e quanto manca |
| **Aggiornato** | l’ultima esecuzione è terminata |
| **Trattenuto** | vedi [trattenuto](#held-a-run-that-would-delete-a-lot) |
| **In pausa** | qualcuno l’ha messa in pausa |
| **Errore** | l’esecuzione non è riuscita; il messaggio dice perché |
| **Rifiutato** | il dispositivo non l’ha accettata; vedi sotto |

### Stati di un’unità cloud {#states-of-a-cloud-drive}

| Stato | Significato |
| --- | --- |
| **Montata** | in uso; indica quanti file sono in attesa di caricamento |
| **Montaggio in corso** | in avvio |
| **Non montata** | il messaggio dice perché |
| **Arresto in corso** | carica ciò che è in attesa prima di essere rimossa |

Quando il dispositivo è offline, entrambe mostrano il suo ultimo rapporto, con l’ora.

### Problemi comuni {#common-problems}

| Messaggio o sintomo | Cosa fare |
| --- | --- |
| "Aggiorna il client Procy su NAME alla versione 0.44.0 o successiva per usare l’archiviazione cloud." | [Aggiorna il client](/docs/devices/client-pairing/#updating-clients). I client meno recenti continuano a funzionare; semplicemente non hanno l’archiviazione cloud |
| Rifiutato: "Non consentito dalla configurazione di questo dispositivo" | non è in `allowed_paths` o `allowed_buckets`, è una cartella protetta, oppure la ricezione di file è disattivata. Vedi [il lato del dispositivo](/docs/devices/cloud-storage/#what-the-device-refuses) |
| Il salvataggio indica che un’altra copia o unità cloud usa la stessa cartella | un’altra copia o unità della posizione usa la stessa cartella, o una al suo interno o che la contiene, e una delle due scrive. Vedi [una cartella, uno scrittore](#one-folder-one-writer) |
| La copia di un’unità condivisa si è fermata: password errata | attende finché la password salvata non cambia, la copia non viene modificata o non si usa **Esegui ora** |
| "NAME ha l’archiviazione cloud disattivata nella sua configurazione" | `[storage] enabled = false` nel suo `rport.conf`, oppure un errore in quella sezione |
| Rifiutato: non supportato | un’unità cloud su un dispositivo che non può gestirne una: non Linux o Windows, oppure nessun `procy` utilizzabile accanto al client |
| Rifiutato dal server | la posizione o l’unità condivisa salvata non c’è più, la cassaforte è bloccata o la chiave non riesce a creare un token. Il messaggio dice quale |
| "Il bucket non ha ancora l’etichetta della tua organizzazione" | con l’account Google di Procy: esegui il comando dell’etichetta del sito, poi salva |
| Il salvataggio dice che la posizione di archiviazione è di sola aggiunta | possono usarla solo backup, copie in caricamento con **Mantieni**, copie in download e unità di sola lettura. Vedi [posizioni di sola aggiunta](#add-only-locations) |
| 403 o "permission denied" da Google | l’account non ha il ruolo sul bucket. **Verifica accesso** mostra cosa funziona |
| Non può scrivere i file | funzionano solo le copie in download e le unità di sola lettura. Concedi `roles/storage.objectUser`, non `objectViewer` |
| Trattenuto: la cartella manca o è vuota | ricollega il disco o la condivisione. Usa **Continua** solo se ora è davvero vuota |
| Alcuni file sono elencati come errori | nomi che l’altro lato non può contenere, o file bloccati. Gli altri file vengono comunque copiati |
| L’unità è visibile solo all’account del client (Linux) | aggiungi `user_allow_other` a `/etc/fuse.conf` |

Il log del dispositivo contiene i dettagli: vedi [log](/docs/devices/cloud-storage/#logs).

## Costi {#costs}

Google ti fattura il bucket: lo spazio occupato, le operazioni (ogni elenco, lettura e scrittura è una richiesta) e i
dati che escono dalla rete di Google o attraversano regioni. Il caricamento in Google non ha costi di trasferimento; lo
scaricamento verso un dispositivo sì. L’eliminazione temporanea e le vecchie versioni vengono fatturate come dati
archiviati finché sono conservate. Vedi i [prezzi di Google](https://cloud.google.com/storage/pricing).

Procy non trasporta nessuno di questi dati, quindi l’archiviazione cloud non costa nulla dal lato di Procy e non conta
nel tuo [trasferimento](/docs/hosted/billing-and-usage/).

Le copie mantengono basso il numero di richieste a Google: una copia in caricamento elenca il bucket una volta al
giorno, non a ogni esecuzione, e i file invariati non fanno richieste. Una copia in download o in entrambe le direzioni
elenca la sua cartella nel bucket a ogni esecuzione, una richiesta ogni 1.000 file, quindi scegli un **Controlla ogni**
più lungo per le grandi copie in entrambe le direzioni.

## Sicurezza e privacy {#security-and-privacy}

* **Il contenuto dei file passa direttamente tra il tuo dispositivo e il tuo bucket Google Cloud Storage; i server Procy
  non lo ricevono mai.** Lungo il percorso è cifrato con HTTPS.
* **La chiave dell’account di servizio** è conservata cifrata nella cassaforte dell’organizzazione e non viene mai più
  mostrata. Non va mai a un dispositivo. Il server la usa per creare token che durano un’ora e che Google limita al
  bucket e alla cartella della posizione: in sola lettura per le copie in download e le unità di sola lettura.
* **L’account Google di Procy** non ha bisogno di una chiave. Usa solo i bucket che hanno l’etichetta della tua
  organizzazione, e il server limita i suoi token al bucket e alla cartella della posizione, come con una chiave.
* **Le posizioni di sola aggiunta** danno ai dispositivi token che possono aggiungere e leggere file, mai modificarli o
  eliminarli, e solo nella cartella del proprio elemento.
* **La posizione di archiviazione è il confine di sicurezza.** Un dispositivo con una qualsiasi copia o unità cloud su
  una posizione può leggere e scrivere tutto ciò che si trova sotto la cartella della posizione, non solo la cartella
  della propria copia o unità (in sola lettura, se lì ha soltanto copie in download e unità di sola lettura). Usa una
  posizione per sede o per cartella per tenere separate le sedi.
* **L’accesso del dispositivo stesso** presta l’identità Google del dispositivo agli amministratori dell’organizzazione,
  per qualsiasi bucket che l’account del dispositivo può raggiungere. Limitalo con `allowed_buckets` sul dispositivo.
* **Segreti per un solo dispositivo.** I token e le password delle condivisioni sono sigillati con una chiave che ha
  solo il dispositivo (`storage.key` nella sua cartella dei dati). I server Procy che li inoltrano non possono aprirli.
  Il dispositivo li tiene solo in memoria.
* **Decide anche il dispositivo.** `[storage] enabled = false` nel suo `rport.conf` disattiva l’archiviazione cloud (è
  disattivata per impostazione predefinita quando i comandi remoti sono disattivati), e `allowed_paths` e
  `allowed_buckets` limitano ciò che il sito può configurare. Le cartelle di sistema e le cartelle del client stesso
  sono sempre protette da scrittura. Vedi [il lato del dispositivo](/docs/devices/cloud-storage/).
* **Chi può.** Chiunque possa vedere un dispositivo vede le sue copie e unità cloud. Solo gli amministratori le
  aggiungono, modificano, eseguono ed eliminano. Solo gli amministratori con l’autorizzazione `vault` gestiscono le
  posizioni di archiviazione. Vedi [autorizzazioni](/docs/hosted/permissions-model/#cloud-storage).
* **Il registro di audit** contiene ogni modifica a posizioni, copie e unità, e ogni **Esegui ora**, **Pausa**,
  **Riprendi** e **Continua**. Non contiene mai una chiave, un token o una password.

Come per comandi e script, un amministratore può già eseguire qualsiasi cosa su un dispositivo. L’archiviazione cloud
non cambia questo fatto. Disattivala sui dispositivi che non devono mai copiare file all’esterno.

## Tramite l’API {#through-the-api}

L’API offre tutto ciò che offre il sito. Vedi il [riferimento dell’API](/docs/api/) (*Cloud Storage*):

| Endpoint | Cosa fa |
| --- | --- |
| `GET`, `POST /storage/locations`; `GET`, `PUT`, `DELETE /storage/locations/{id}` | posizioni di archiviazione |
| `POST /storage/locations/{id}/check` | verifica l’accesso di una posizione |
| `/backups` | [backup](/docs/devices/backups/#through-the-api) |
| `GET /storage` | ogni copia e unità cloud che puoi vedere, con il suo stato |
| `GET /clients/{id}/storage` | le copie e le unità cloud di un dispositivo, e se le supporta |
| `GET`, `POST /clients/{id}/storage/copies`; `GET`, `PUT`, `DELETE …/copies/{copy_id}` | copie |
| `POST …/copies/{copy_id}/run`, `/pause`, `/resume`, `/continue` | Esegui ora, Pausa, Riprendi, Continua |
| `GET`, `POST /clients/{id}/storage/drives`; `GET`, `PUT`, `DELETE …/drives/{drive_id}` | unità cloud |

Una copia o unità cloud nell’[archiviazione condivisa](/docs/remote-access/shared-storage/#through-the-api) ha l’id di
posizione `shared`. `GET /storage/locations` non la elenca.

```shell
curl -s -u 'you@example.com:<api-token>' -X POST \
  https://procy.sh/api/v1/clients/<client-id>/storage/copies/<copy-id>/run
```

## Dalla riga di comando {#from-the-command-line}

[`procy`](/docs/api-and-cli/cli/#procy-storage) 1.15.0 o successivo:

```shell
procy storage locations          # le posizioni di archiviazione e come vi accedono i dispositivi
procy storage list               # ogni copia e unità cloud, con il suo stato
procy storage list file-server   # quelle di un dispositivo
procy storage run COPY           # avvia subito una copia
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # lascia proseguire una copia trattenuta
```

## Server in self-hosting {#self-hosted-servers}

L’archiviazione cloud è attiva per impostazione predefinita. Per le posizioni con una chiave, il server ha bisogno di
HTTPS in uscita verso Google. Vedi [archiviazione cloud](/docs/self-hosting/fine-tuning-the-server/#cloud-storage)
nelle impostazioni del server.

Se disattivi l’archiviazione cloud sul server, o torni a un server precedente alla 0.44, i dispositivi della 0.44 che
vi si connettono fermano tutte le loro copie e unità cloud, anche quelle che usano l’accesso del dispositivo stesso. Non
viene eliminato nulla: gli indici delle copie e le cache delle unità restano sui dispositivi, per quando la si
riattiva.
