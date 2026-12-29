---
title: "Archiviazione condivisa"
weight: 8
slug: shared-storage
source_hash: 58a97f9edd53cecd1b15f7df0e499346ae9a67e9ffbb61eb2b6ba6f691d385fe
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** L’archiviazione condivisa è una novità. Le persone la aprono con `procy` 1.16.0 o successivo. Se ospiti Procy
tu, richiede il server 0.45.0 o successivo. Conserva un backup dei file importanti e
[segnalacelo](https://github.com/pohcee/procy-server/issues) se qualcosa non funziona.
{{< /hint >}}

L’archiviazione condivisa è un unico spazio di archiviazione per tutta l’organizzazione. I dispositivi di ogni sede vi
copiano cartelle e le persone la aprono come unità sul proprio computer, invece di mappare un’unità su ogni dispositivo.
I file di molte sedi finiscono in un solo posto, restano raggiungibili mentre una sede è offline e sono una copia fuori
dalla sede.

* **I dispositivi** vi copiano cartelle, ciascuno nella propria cartella, con le
  [copie](/docs/remote-access/cloud-storage/#copies) dell’archiviazione cloud. Un dispositivo può anche averla come
  [unità cloud](/docs/remote-access/cloud-storage/#cloud-drives).
* **Le persone** la aprono come unità sul proprio computer Windows o Linux con
  [`procy mount shared`](#open-it-as-a-drive). Che cosa possono leggere e modificare lo decidono i loro gruppi di utenti.

La configura un amministratore in **Impostazioni → Archiviazione cloud → Archiviazione condivisa**. È disattivata
finché un amministratore non la attiva. Un’organizzazione ha una sola archiviazione condivisa.

## Dove vanno i tuoi file {#where-your-files-go}

```text
 sites                                     Google Cloud
┌──────────────────────────┐              ┌──────────────────────────┐
│ device ── folder / NAS   │ ── HTTPS ──▶ │ shared storage           │
└──────────────────────────┘              │ (your bucket, or         │
┌──────────────────────────┐              │  Procy storage)          │
│ your computer:           │ ◀─ direct ─▶ │                          │
│ procy mount shared (S:)  │              └──────────────────────────┘
└──────────▲───────────────┘
           │ settings, short-lived access
    ┌──────┴──────┐
    │ Procy       │  never receives file contents
    └─────────────┘
```

I file passano direttamente tra i dispositivi o i computer delle persone e Google Cloud Storage; i server Procy non li
ricevono mai. Il server conserva le impostazioni e le regole e distribuisce accessi di breve durata che Google limita
alle cartelle giuste. Procy non cifra i file; Google li cifra quando sono archiviati. Sono file normali che altri
programmi e servizi cloud possono leggere.

## Il tuo bucket o lo spazio Procy {#your-own-bucket-or-procy-storage}

L’archiviazione condivisa si trova in uno di due posti:

| Posto | Che cos’è | Chi paga |
| --- | --- | --- |
| **Il tuo bucket** | una delle tue [posizioni di archiviazione](/docs/remote-access/cloud-storage/#set-up-a-bucket) che usa una chiave dell’account di servizio, e facoltativamente una cartella al suo interno | paghi tu Google, e mantieni il controllo |
| **Spazio Procy** | una cartella in un bucket gestito dagli operatori del server, con un limite di dimensione, per le organizzazioni senza un proprio Google Cloud | misurato ([sotto](#usage-and-costs)) |

**Il tuo bucket**: le posizioni con l’accesso proprio del dispositivo non si possono usare: i computer delle persone non
ce l’hanno. La cartella non può essere una che le copie o le unità cloud della posizione usano già, né una al suo
interno o che la contiene, e nessun’altra posizione di archiviazione può usarla nello stesso bucket.

L’account di servizio della posizione ha anche bisogno di due cose in Google Cloud, perché l’accesso delle persone
smetta di funzionare dopo 15 minuti:

* il ruolo **Creatore token account di servizio** (`roles/iam.serviceAccountTokenCreator`) su sé stesso;
* l’**API IAM Service Account Credentials** (`iamcredentials.googleapis.com`) attiva nel suo progetto.

```shell
gcloud iam service-accounts add-iam-policy-binding procy-storage@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

Senza di esse, le persone non possono aprire l’unità: il messaggio indica cosa manca, e gli amministratori lo vedono
nelle impostazioni per 30 minuti. Le copie e le unità cloud sui dispositivi non ne hanno bisogno.

Finché l’archiviazione condivisa si trova in una posizione di archiviazione, quella posizione non si può eliminare, e il
suo bucket, la sua cartella e il suo accesso non si possono modificare.

**Lo spazio Procy** è disponibile quando il server lo offre (su procy.sh sì). Gli operatori di Procy possono leggere i
file nello spazio Procy. Vedi [privacy](#security-and-privacy).

### Richiedere lo spazio Procy {#asking-for-procy-storage}

Lo spazio Procy costa agli operatori di Procy per ogni organizzazione, perciò su procy.sh, e sugli altri server con
[operatori della piattaforma](/docs/self-hosting/multi-tenancy/#operator-enabled-features), sono loro ad attivarlo per
ogni organizzazione. Finché non lo fanno, l’impostazione mostra **Viene attivato dagli operatori di Procy** e
**Richiedilo**:

1. Attiva l’interruttore (sotto) per vedere **Dove si trova** e fai clic su **Richiedilo**. In **Messaggio** puoi
   scrivere a che cosa ti serve.
2. Fai clic su **Invia richiesta**. Gli operatori ricevono un’email. Tu e gli altri amministratori ricevete la loro
   risposta via email.
3. Finché la richiesta è aperta, l’impostazione mostra quando è stata fatta, e **Ritira**.

Se gli operatori lo attivano, puoi sceglierlo. Se rifiutano, viene mostrata la loro risposta, con **Richiedi di nuovo**.
Solo gli amministratori possono richiederlo. Nel frattempo puoi usare il tuo bucket.

## Attivarla {#turn-it-on}

**Impostazioni → Archiviazione cloud → Archiviazione condivisa**. Solo gli amministratori possono modificarla; tutti
gli altri vedono le impostazioni in sola lettura, con il proprio accesso e le proprie unità aperte.

1. Attiva l’interruttore (**L’archiviazione condivisa è attiva**).
2. **Nome**: il nome dell’unità che vedono le persone. Predefinito: “Archiviazione condivisa”.
3. **Dove si trova**: **Spazio Procy**, oppure **Il tuo bucket** con una **Posizione di archiviazione** e,
   facoltativamente, una **Cartella nella posizione** come `shared/`.
4. Fai clic su **Salva**.
5. Aggiungi le regole in **Chi può usare l’archiviazione condivisa** (sotto). Fino ad allora, solo gli amministratori
   possono usarla.

## Chi può usare l’archiviazione condivisa {#who-can-use-shared-storage}

L’accesso si dà ai [gruppi di utenti](/docs/hosted/users/), con regole per cartella. Ogni regola ha:

| Campo | Che cos’è |
| --- | --- |
| **Gruppo di utenti** | il gruppo a cui si riferisce la regola |
| **Cartella** | una cartella dell’archiviazione condivisa, come `reports/`; vuota per **Tutto**. Una regola vale anche per le cartelle al suo interno |
| **Accesso** | **Sola lettura** o **Lettura e scrittura** |

Fai clic su **Aggiungi regola**, compilala e fai clic su **Salva regole**.

* **Gli amministratori** possono sempre leggere e scrivere tutto. Gli altri hanno bisogno di una regola per uno dei loro
  gruppi di utenti. Senza, non hanno accesso.
* **Una persona in più gruppi** riceve ogni cartella una volta, con l’accesso più ampio che uno dei suoi gruppi dà. Per
  esempio, con `staff` **Sola lettura** su **Tutto** e `finance` **Lettura e scrittura** su `reports/`, una persona in
  entrambi i gruppi può modificare i file in `reports/` e solo leggere tutto il resto.
* **Le cartelle che una persona non può vedere non vengono mostrate** sulla sua unità.
* **Al massimo 10 cartelle per persona.** Google limita ogni accesso a 10 cartelle, quindi le regole che darebbero a una
  persona più di 10 cartelle, dopo l’unione, vengono rifiutate. Il messaggio indica la persona: unisci le regole o
  indica una cartella più ampia. Una cartella non conta se si trova dentro un’altra delle sue cartelle che dà già lo
  stesso accesso o uno più ampio.
* Un gruppo può avere una regola per cartella, e ci sono al massimo 200 regole.
* Una regola per un gruppo che non esiste ancora si applica non appena esiste.

**Le modifiche hanno effetto entro 15 minuti**, anche sulle unità aperte: una regola nuova, una regola rimossa, una
persona rimossa da un gruppo o dall’organizzazione.

## Aprirla come unità {#open-it-as-a-drive}

{{< hint type=note >}}
`procy mount shared` funziona su Linux (amd64 e arm64) e Windows, come
[`procy mount`](/docs/api-and-cli/cli/#procy-mount). Richiede `procy` 1.16.0 o successivo. Su Windows non richiede SSH,
solo il driver di unità WinFsp, che il [programma di installazione per Windows](/docs/api-and-cli/cli/#procy-mount) di
`procy` aggiunge. Su macOS dice che lì non si può montare.
{{< /hint >}}

Accedi con [`procy login`](/docs/api-and-cli/cli/), poi:

```shell
procy mount shared S:                     # Windows: come lettera di unità
procy mount shared ~/shared               # Linux: in una cartella vuota
procy mount shared S: --read-only         # non modifica nulla, anche dove potresti
procy mount shared S: --cache-size 20GB   # conserva su questo computer più di ciò che leggi
procy mount                               # le tue unità, e come montare l’archiviazione condivisa se puoi
procy unmount shared
```

| Opzione | Che cosa fa |
| --- | --- |
| `--read-only` | l’unità è di sola lettura, qualunque cosa consentano le tue regole |
| `--cache-size SIZE` | quanto di ciò che è stato solo letto viene conservato su questo computer, come `20GB`. Predefinito: 10 GiB |
| `--at-login` | la monta di nuovo ogni volta che accedi a questo computer |

`procy mount` senza argomenti elenca le tue unità e, se l’archiviazione condivisa si può montare qui e non è montata,
come farlo.

L’unità funziona come un’[unità cloud](/docs/remote-access/cloud-storage/#how-it-behaves):

* **Salvataggio.** Un file viene salvato prima sul tuo computer, e nell’archiviazione condivisa pochi secondi dopo che
  lo salvi. I programmi non aspettano mai la rete.
* **Lettura.** I file vengono letti a pezzi, man mano che i programmi li chiedono, e conservati in una cache sul tuo
  computer.
* **Modificato da qualcun altro.** Se un file è stato modificato nell’archiviazione condivisa dopo che l’hai aperto, il
  tuo salvataggio non lo sostituisce: va in una copia accanto, con “conflict” nel nome.
* **Cartelle di sola lettura.** In una cartella che puoi solo leggere, i programmi non possono salvare: il sistema
  segnala la cartella come di sola lettura. Un salvataggio che aspettava di essere caricato quando il tuo accesso si è
  ridotto resta sul tuo computer, e `procy mounts` lo mostra con “Read only: your access to shared storage lets you
  read this folder, not change it.”
* **Interruzioni.** I file non ancora salvati nell’archiviazione condivisa restano sul tuo computer, anche dopo un
  riavvio, e vengono salvati quando la si può raggiungere di nuovo.

Non tenerci database, dischi di macchine virtuali o file che più persone scrivono nello stesso momento: due unità non
bloccano i file l’una per l’altra. Vedi [non per tutto](/docs/remote-access/cloud-storage/#not-for-everything).

### L’accesso viene verificato ogni 15 minuti {#access-is-checked-every-15-minutes}

Il tuo computer riceve dal server Procy un accesso che Google limita alle tue cartelle: in sola lettura dove puoi solo
leggere. `procy` chiede un nuovo accesso almeno ogni 15 minuti. Così, quando viene rimossa una regola o un
amministratore ti disconnette, ha effetto entro 15 minuti:

* **Meno accesso:** il salvataggio in una cartella che non puoi più modificare non riesce perché è di sola lettura, e
  le cartelle che non puoi più vedere spariscono.
* **Nessun accesso:** l’unità dice “You have no access to shared storage” e si ferma.
* **Più di 10 cartelle:** quando i tuoi gruppi cambiano in modo che riceveresti più di 10 cartelle, l’unità non riceve
  più accesso finché un amministratore non corregge le regole.
* **Disattivata, o non utilizzabile:** l’unità dice “Shared storage can't be used:” e il motivo del server, e si ferma.
* **Disconnessa da un amministratore:** l’unità dice “An administrator ended this session of shared storage.” e viene
  smontata.
* **Spostata altrove da un amministratore:** l’unità dice “An administrator moved shared storage to another place.
  Mount it again: procy mount shared”.

In ogni caso, ciò che hai salvato e non è ancora stato possibile salvare nell’archiviazione condivisa resta sul tuo
computer, nella cartella di `procy` per l’unità. `procy` dice quanti file e dove, e li salva quando monti di nuovo
l’archiviazione condivisa. Nulla viene scartato in silenzio.

## Unità aperte {#open-drives}

Il sito mostra chi ha l’archiviazione condivisa aperta:

* **Impostazioni → Archiviazione cloud → Archiviazione condivisa**, in **Unità aperte**: chi, su quale computer, e se in
  sola lettura o no. Gli amministratori vedono quelle di tutti; le altre persone vedono **Le tue unità aperte**.
* **Tunnel**, nell’elenco in **Unità**: ogni unità aperta è una riga **Archiviazione condivisa** con il computer della
  persona, **Aperto su un computer** o **Aperto su un computer, sola lettura**. Sulla mappa, l’archiviazione condivisa
  è la nuvola dei dispositivi che vi copiano o che la hanno come unità cloud; le unità sui computer delle persone sono
  solo nell’elenco.

Gli amministratori possono disconnettere un’unità con **Disconnetti**. L’unità si chiude entro 15 minuti; i file non ancora salvati
restano su quel computer. Un’unità di cui non si hanno notizie da 30 minuti (il suo computer forse è in sospensione o
spento) appare come **Nessun segnale da un po’**. Resta elencata fino a 7 giorni, perché il suo computer può tornare
con essa, così gli amministratori possono ancora disconnetterla nel frattempo.

## Copie e unità cloud sui dispositivi {#copies-and-cloud-drives-on-devices}

I dispositivi copiano nell’archiviazione condivisa con le copie dell’archiviazione cloud. Apri il dispositivo, la sua
scheda **File → Archiviazione cloud**, fai clic su **Aggiungi copia** e scegli l’archiviazione condivisa (ha il nome che le hai
dato) in **A**. La sua cartella predefinita è `devices/<nome del dispositivo>/<ultima parte della cartella>/`, così ogni dispositivo
copia nella propria cartella. Funzionano tutte le direzioni: Carica, Scarica ed Entrambe le direzioni. Un dispositivo
può anche avere l’archiviazione condivisa, o una sua cartella, come **unità cloud**.

* **Solo gli amministratori** aggiungono copie e unità cloud, come per ogni posizione di archiviazione. Leggono e
  scrivono tutta l’archiviazione condivisa, quindi non serve una regola.
* **Un dispositivo raggiunge solo le cartelle delle proprie copie e unità cloud** nell’archiviazione condivisa, non il
  resto. È più rigido che nelle tue altre posizioni di archiviazione, dove un dispositivo raggiunge l’intera posizione.
* **Al massimo 10 cartelle per accesso.** Un dispositivo riceve un accesso per le cartelle che legge soltanto e uno per
  le cartelle in cui scrive. Se uno dei due avesse più di 10 cartelle, copre invece l’unica cartella che le contiene
  tutte, come `devices/<nome del dispositivo>/`.
* **Seguono l’archiviazione condivisa.** Copie e unità puntano all’archiviazione condivisa, non a un bucket: quando un
  amministratore la sposta, usano il nuovo posto.
* I dispositivi richiedono il client Procy 0.44.0 o successivo, come per l’archiviazione cloud. Un dispositivo con
  `allowed_buckets` nelle sue [impostazioni](/docs/devices/cloud-storage/#the-settings) deve consentire il bucket
  dell’archiviazione condivisa.

## Il limite di dimensione (spazio Procy) {#the-size-limit-procy-storage}

Nello spazio Procy, ogni organizzazione ha un limite di dimensione: 10 GB, a meno che gli operatori non ne impostino un
altro. **Impostazioni → Archiviazione cloud → Archiviazione condivisa** mostra quanto ne è usato.

* **Gli amministratori ricevono un’email** quando è usato l’80% e quando è pieno.
* **Quando è pieno**, persone e dispositivi possono ancora leggere, ed eliminare file per liberare spazio, ma non si può
  scrivere nulla di nuovo finché non si eliminano file o gli operatori non alzano il limite. I nuovi salvataggi su
  un’unità non riescono, come su un disco pieno. I salvataggi già in attesa restano sul computer, `procy mounts` li
  mostra con “Shared storage is full”, e vengono salvati quando c’è di nuovo spazio. Le copie che caricano aspettano con
  “Lo spazio di Procy è pieno, quindi questa copia aspetta” per i file nuovi e modificati, trasmettono comunque le
  eliminazioni e ripartono da sole appena c’è spazio. Le copie in download continuano.
* **Il limite è flessibile.** I file vanno direttamente a Google, quindi Procy sa solo dopo quanto è stato scritto.
  Ciò che le unità sui computer delle persone, e le copie e le unità cloud dei dispositivi, segnalano di aver scritto
  conta subito per il limite, entro pochi minuti; il conteggio orario della cartella poi lo corregge. Così
  un’organizzazione può superare un po’ il limite prima che la scrittura si fermi.
* Contano solo i file presenti; i file eliminati che si possono ancora ripristinare no.

Le nuove scritture vengono rifiutate da procy 1.16.1 e successivi e dai client Procy 0.45.0 e successivi, che continuano
a eliminare. Quelli più vecchi hanno accesso in sola lettura finché è pieno: non possono nemmeno eliminare, e le loro
copie che caricano mostrano errori finché non c’è spazio.

Il tuo bucket non ha limiti in Procy, e Procy non lo conta: te lo fattura Google.

## Ripristinare i file eliminati {#restore-deleted-files}

Un file eliminato o sovrascritto si può ripristinare finché il bucket lo conserva. Nello spazio Procy sono 7 giorni (su
un server ospitato in proprio, quanto stabiliscono i suoi operatori). Nel tuo bucket è quanto dice la sua impostazione
di [eliminazione temporanea](/docs/remote-access/cloud-storage/#2-keep-deleted-files-for-a-while).

Amministratori: **Impostazioni → Archiviazione cloud → Archiviazione condivisa → Eliminati di recente**, **Mostra file
eliminati**. Inserisci una **Cartella** per vedere solo quella cartella. Ogni file mostra la dimensione, quando è stato
eliminato e per quanti giorni ancora si può ripristinare. Fai clic su **Ripristina**: il file torna con il suo nome. Un
file che ora ha quel nome non viene mai sostituito: il ripristino viene rifiutato con “A file with this name exists now:
rename or delete it first.” Lo stesso succede quando ripristini un file già ripristinato.

Nel tuo bucket, la chiave della posizione richiede le autorizzazioni `storage.objects.list` e
`storage.objects.restore`. Il ruolo `roles/storage.objectUser` della
[configurazione di un bucket](/docs/remote-access/cloud-storage/#3-give-access) le ha entrambe.

## Cambiare dove si trova {#change-where-it-lives}

Scegli un altro posto e fai clic su **Salva**. **Spostare l’archiviazione condivisa?** dice che cosa succede:

* **Nessun file viene spostato.** Il nuovo posto parte vuoto, a meno che non contenga già dei file. Copia tu i file se
  ti servono lì.
* **Le copie** ripartono nel nuovo posto, come copie nuove. Le copie **Rispecchia** ed **Entrambe le direzioni** si
  fermano e chiedono prima di eliminare qualcosa (vengono
  [trattenute](/docs/remote-access/cloud-storage/#held-a-run-that-would-delete-a-lot) con un indice nuovo).
* **Le unità cloud sui dispositivi** usano il nuovo posto dal loro accesso successivo.
* **Le unità aperte sui computer delle persone** si fermano entro 15 minuti e chiedono di essere montate di nuovo.
* **Lasciando lo spazio Procy**, i suoi file vengono eliminati dopo 30 giorni, a meno che tu non scelga di nuovo lo
  spazio Procy prima di allora.

Fai clic su **Sposta** per procedere.

## Disattivarla {#turn-it-off}

Disattiva l’interruttore e fai clic su **Salva**. Unità e copie perdono l’accesso. I file nel tuo bucket restano. Nello
spazio Procy, **Disattivare l’archiviazione condivisa?** chiede prima: i suoi file vengono eliminati dopo 30 giorni, a
meno che tu non la riattivi prima di allora.

Le impostazioni mostrano la data in cui i file nello spazio Procy vengono eliminati, anche quando la cartella è vuota.
Una cartella non viene mai eliminata finché l’organizzazione usa lo spazio Procy: finché l’archiviazione condivisa vi è
attiva e gli operatori di Procy lo tengono attivo per l’organizzazione. Se l’eliminazione non si può programmare nel
momento in cui sposti o disattivi l’archiviazione condivisa, la modifica viene salvata comunque, e l’eliminazione viene
programmata entro un’ora.

## Quando l’organizzazione viene eliminata {#when-the-organization-is-deleted}

Quando l’organizzazione viene [eliminata](/docs/hosted/organizations/#delete-your-organization), i suoi file nello
spazio Procy vengono eliminati 30 giorni dopo. Procy non svuota mai il tuo bucket: i suoi file restano tuoi.

Gli operatori possono anche disattivare lo spazio Procy per un’organizzazione. Gli amministratori ricevono un’email,
persone e dispositivi non possono più raggiungere i file, e i file vengono eliminati dopo 30 giorni, a meno che lo
spazio Procy non venga riattivato prima di allora.

## Sicurezza e privacy {#security-and-privacy}

* **Il contenuto dei file passa direttamente tra i dispositivi o i computer delle persone e Google Cloud Storage; i
  server Procy non lo ricevono mai.** Lungo il percorso è cifrato con HTTPS.
* **L’accesso è limitato da Google.** I computer delle persone e i dispositivi ricevono token di accesso che Google
  limita alle cartelle che possono usare, e alla lettura dove possono solo leggere. I token delle persone smettono di
  funzionare dopo 15 minuti, anche se copiati dal computer, quindi una regola rimossa o una disconnessione ha effetto
  entro 15 minuti. I token dei dispositivi durano fino a un’ora, come per le loro altre copie; il server ne invia di
  nuovi.
* **Spazio Procy.** I file nello spazio Procy sono conservati in Google Cloud Storage negli Stati Uniti, non sono
  cifrati da Procy (Google li cifra quando sono archiviati), possono essere letti dagli operatori di Procy, non vengono
  mai usati per nient’altro, si possono ripristinare per 7 giorni dopo l’eliminazione e vengono eliminati 30 giorni dopo
  che la tua organizzazione viene eliminata o disattiva lo spazio Procy. Spostare l’archiviazione condivisa fuori dallo
  spazio Procy conta come disattivarlo. Procy conta quanto ogni organizzazione archivia e scarica dai log di accesso del
  bucket stesso. Su un server ospitato in proprio, il bucket è dove lo mettono i suoi operatori. Quando lo spazio Procy
  non funziona, persone, dispositivi e amministratori ricevono un messaggio generico, come “Procy storage can't make
  your token at the moment; try again shortly”. I dettagli, che possono nominare l’account degli operatori o riportare
  il messaggio di Google, vanno solo nel log del server.
* **Il tuo bucket.** La sua chiave è conservata cifrata nella [cassaforte](/docs/automation/vault/) dell’organizzazione
  e non va mai a un dispositivo o a un computer. Procy non elimina mai i tuoi file al suo interno, nemmeno quando
  l’archiviazione condivisa viene disattivata o l’organizzazione viene eliminata.
* **Chi può.** Gli amministratori configurano l’archiviazione condivisa, le sue regole e le sue copie, ripristinano i
  file e disconnettono le unità. Tutti gli altri ricevono solo ciò che danno le regole dei loro gruppi. Vedi
  [autorizzazioni](/docs/hosted/permissions-model/#shared-storage).
* **Il registro di audit** contiene ogni modifica delle impostazioni e delle regole, ogni unità aperta, chiusa o
  disconnessa, ogni ripristino, e quando l’eliminazione dello spazio Procy è stata pianificata, annullata ed eseguita.
  Non contiene mai un token o una chiave.

## Utilizzo e costi {#usage-and-costs}

Nello spazio Procy, Procy misura per organizzazione il massimo archiviato in un giorno, i byte scaricati e le
richieste. Si trovano nella [pagina Utilizzo](/docs/hosted/billing-and-usage/#the-usage-page). Il tuo bucket non viene
contato: te lo fattura Google, come per l’[archiviazione cloud](/docs/remote-access/cloud-storage/#costs).
L’archiviazione condivisa non fa passare dati attraverso Procy, quindi non conta nel tuo trasferimento.

## Tramite l’API {#through-the-api}

Vedi il [riferimento API](/docs/api/) (*Shared Storage* e *Features*):

| Endpoint | Che cosa fa |
| --- | --- |
| `GET`, `PUT /shared-storage` | le impostazioni; `GET` dice anche che cosa può fare chi chiama |
| `GET`, `PUT /shared-storage/rules` | le regole |
| `GET`, `POST /shared-storage/sessions`; `PUT`, `DELETE /shared-storage/sessions/{id}` | le unità aperte; il `DELETE` di un amministratore ne disconnette una |
| `POST /shared-storage/token` | accesso di breve durata per un’unità aperta (quello che usa `procy`) |
| `GET /shared-storage/deleted`; `POST /shared-storage/deleted/restore` | i file eliminati di recente, e il ripristino di uno |
| `GET /features`; `POST`, `DELETE /features/{key}/requests` | le funzionalità che attivano gli operatori, e la richiesta di una |

Copie e unità cloud nell’archiviazione condivisa usano l’id di posizione `shared`
nell’[API dell’archiviazione cloud](/docs/remote-access/cloud-storage/#through-the-api).

## Server ospitati in proprio {#self-hosted-servers}

L’archiviazione condivisa nei bucket delle tue organizzazioni richiede
l’[archiviazione cloud](/docs/self-hosting/fine-tuning-the-server/#cloud-storage), e il server deve raggiungere
`iamcredentials.googleapis.com`. Per offrire lo spazio Procy, gestisci un bucket apposito: vedi
[spazio Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage). Imposta il suo `procy_token_account`, perché i
token delle persone smettano di funzionare dopo 15 minuti. Su un server con
operatori della piattaforma, sono loro ad attivare lo spazio Procy per ogni organizzazione; vedi [funzionalità attivate
dagli operatori](/docs/self-hosting/multi-tenancy/#operator-enabled-features). Un server senza operatori lo offre a ogni
organizzazione.
