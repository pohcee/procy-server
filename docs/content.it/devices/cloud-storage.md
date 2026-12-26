---
title: "Archiviazione cloud su un dispositivo"
weight: 27
slug: cloud-storage
source_hash: be75e65db2c7f6292dedda55292d2fb237caecb409eb9d6a1a36c5fea1bfd265
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** L’archiviazione cloud richiede la versione 0.44.0 o successiva del client Procy.
{{< /hint >}}

L’[archiviazione cloud](/docs/remote-access/cloud-storage/) copia cartelle di un dispositivo in un bucket Google Cloud
Storage e vi crea unità cloud. Si configura sul sito, ma il lavoro lo fa il dispositivo, e il suo `rport.conf` decide
che cosa il sito può configurare. Questa pagina riguarda il lato del dispositivo.

Copie e unità cloud nell’[archiviazione condivisa](/docs/remote-access/shared-storage/) dell’organizzazione funzionano
allo stesso modo sul dispositivo: per lui l’archiviazione condivisa è una posizione di archiviazione in più, con l’id
`shared`.

## Le impostazioni {#the-settings}

L’archiviazione cloud è presente nei client dalla 0.44.0. La imposta la sezione `[storage]` di `rport.conf`. Questi sono
i valori predefiniti:

```toml
[storage]
  ## On when [remote-commands] is on (its default); with remote commands off, off unless set to true
  #enabled = true
  ## Only these folders (with everything in them) may be copied or used for cloud drives. Not set: any.
  #allowed_paths = []
  ## Only these buckets may be used, exactly as named. Not set: any.
  #allowed_buckets = []
  ## A Google key file, for storage locations with the device's own access
  #google_credentials = ''
  ## The procy program that runs cloud drives, when it isn't next to rport
  #procy_path = ''
  ## Files that one copy transfers at once, 1 to 64
  #max_parallel = 8
```

Riavvia il client dopo una modifica. La sezione può comparire una sola volta nel file; su Linux e Windows gli installer
la mettono prima di `[file-reception]`.

| Impostazione | Cosa fa |
| --- | --- |
| `enabled` | `false` disattiva l’archiviazione cloud: il sito non può configurare nulla su questo dispositivo. Non impostata: attiva, ma disattivata quando `[remote-commands] enabled = false` |
| `allowed_paths` | le cartelle che copie e unità cloud possono usare, con tutto il loro contenuto; `\\host\share` per le unità condivise; `Z:` per una lettera |
| `allowed_buckets` | i nomi dei bucket che si possono usare. Impostala sui dispositivi che usano il proprio accesso a Google (sotto) |
| `google_credentials` | un percorso assoluto a un file di chiave Google, per [l’accesso del dispositivo stesso](/docs/remote-access/cloud-storage/#3-give-access). Al server viene segnalato solo il percorso, mai il file |
| `procy_path` | un percorso assoluto a `procy`, se non si trova accanto al client |
| `max_parallel` | quanti file trasferisce contemporaneamente una copia |

Con i comandi remoti disattivati, anche l’archiviazione cloud è disattivata, a meno che non sia impostato
`enabled = true`.

Con [l’accesso del dispositivo stesso](/docs/remote-access/cloud-storage/#3-give-access), gli amministratori
dell’organizzazione possono usare qualsiasi bucket raggiungibile dall’account Google del dispositivo. Elenca i bucket in
`allowed_buckets`.

Con `allowed_buckets` impostato, una copia o unità cloud nell’[archiviazione condivisa](/docs/remote-access/shared-storage/)
viene rifiutata, a meno che anche il bucket dell’archiviazione condivisa non sia nell’elenco. Il rifiuto indica il
bucket. Nell’archiviazione condivisa i dispositivi raggiungono solo le cartelle delle proprie copie e unità, con token
del server, mai con il proprio accesso a Google. Un dispositivo riceve un token per le cartelle che legge soltanto e uno
per le cartelle in cui scrive. Se uno dei due avesse più di 10 cartelle, copre invece l’unica cartella che le contiene
tutte, come `devices/<nome del dispositivo>/`.

Un errore nella sezione, come un percorso relativo, disattiva l’archiviazione cloud. Per il resto il client si avvia e
funziona come di consueto, e il suo log indica che cosa non va.

### Consentire solo alcune cartelle {#allow-only-some-folders}

```toml
[storage]
  allowed_paths = ['D:\Exports', '\\nas01\exports', 'Z:']
  allowed_buckets = ['example-archive']
```

```toml
[storage]
  allowed_paths = ['/srv/exports', '/mnt/archive']
```

Con queste impostazioni, una copia di `D:\Exports\2026` è consentita, una copia di `D:\Finance` no, e un’unità cloud può
usare solo la lettera `Z:`. Un percorso viene verificato dopo aver seguito i collegamenti simbolici e `..`.

### Cosa rifiuta il dispositivo {#what-the-device-refuses}

Il dispositivo verifica ogni copia e unità cloud che il server invia. Una che rifiuta appare come **Rifiutato** sul sito,
con il motivo:

| Rifiuto | Perché |
| --- | --- |
| **config**: "Non consentito dalla configurazione di questo dispositivo" | non è in `allowed_paths` o `allowed_buckets`, oppure è una cartella o un elemento non consentito (sotto) |
| **disabled** | `[storage] enabled = false`, oppure la sezione contiene un errore |
| **unsupported** | un’unità cloud su un dispositivo che non può gestirne una (vedi [unità cloud](#cloud-drives)) |
| **invalid** | un’impostazione che il dispositivo non può usare, come una fascia oraria malformata |

Qualunque cosa dica `allowed_paths`, il dispositivo rifiuta anche:

* qualsiasi cartella che sia, o contenga, la cartella dei dati del client, che contiene le sue chiavi;
* come cartella da cui legge una copia, una che sia o contenga la cartella dei dati del client o il suo file di
  configurazione;
* un percorso che passa attraverso una junction di Windows o un altro punto di montaggio;
* con `[file-reception] enabled = false`: le copie in download e in entrambe le direzioni, e le unità cloud che non sono
  di sola lettura. Il dispositivo allora non riceve nulla dall’archiviazione cloud, così come non riceve file inviati a
  esso;
* come cartella in cui scrive una copia (copie in download e in entrambe le direzioni) o come cartella di un’unità
  cloud: la radice di un disco, come `C:\` o `/`, una cartella protetta da scrittura (sotto) e una cartella che è, si
  trova in, o contiene una cartella `protected` di [`[file-reception]`](/docs/automation/file-reception/).

Le cartelle protette da scrittura ci sono sempre, qualunque cosa dica `[file-reception]`:

| Sistema | Cartelle |
| --- | --- |
| Linux, Unix | `/etc`, `/boot`, `/bin`, `/sbin`, `/lib`, `/lib32`, `/lib64`, `/usr`, `/root`, `/var/spool/cron`, `/var/lib/rport` |
| Windows | la cartella di Windows, `Program Files`, `Program Files (x86)`, `ProgramData\Microsoft\Windows\Start Menu` |

E su ogni sistema: la cartella dei dati del client, la cartella del suo file di configurazione e, su Windows, la
cartella di installazione del client.

## Di cosa ha bisogno il dispositivo {#what-the-device-needs}

**Le copie** funzionano su ogni sistema su cui gira il client. Il dispositivo ha bisogno di HTTPS verso
`storage.googleapis.com` e, con il proprio accesso, verso `oauth2.googleapis.com` (vedi
[requisiti di rete](/docs/hosted/network-requirements/#cloud-storage)). Le copie usano l’impostazione `proxy` di
`[client]` del client, oppure il proxy di sistema.

**L’archiviazione condivisa nello spazio Procy** ha un limite di dimensione. Mentre è pieno, un client 0.45.0 o
successivo trattiene le sue copie che caricano e le fa ripartire da solo appena c’è spazio. I client meno recenti
ricevono allora un accesso di sola lettura, e le loro copie che caricano mostrano errori finché non c’è spazio.

La copia di un’unità condivisa salvata in Procy legge la condivisione da sé, tramite SMB, porta 445, dal dispositivo. Se
il file server rifiuta la password salvata, il dispositivo smette di riprovare, così l’account non viene bloccato,
finché la password dell’unità condivisa non viene cambiata in Procy, la copia non viene modificata o qualcuno non fa
clic su **Esegui ora**.

### Unità cloud {#cloud-drives}

Le unità cloud richiedono Linux su amd64 o arm64, oppure Windows, e il programma `procy` accanto al client. Gli
installer di Linux e Windows lo mettono lì (vedi [procy su un dispositivo](/docs/devices/procy-on-a-device/)). Il client
avvia un `procy storage drive` per ogni unità cloud e lo riavvia se si ferma.

* **Linux**: FUSE 3, il pacchetto `fuse3`. Spesso i container non hanno `/dev/fuse`, e allora non si può montare nulla.
  Il client gira come utente `rport`, quindi l’unità appartiene all’utente `rport`. Per un’unità visibile a ogni
  account, aggiungi `user_allow_other` a `/etc/fuse.conf`. La cartella dell’unità deve essere vuota, oppure una che
  l’utente `rport` può creare.
* **Windows**: il driver WinFsp, che l’installer aggiunge. L’unità appartiene al servizio del client (Local System),
  quindi ogni account del dispositivo la vede, come un’unità di rete.

Quando `procy` manca o è troppo vecchio, la scheda Archiviazione cloud del dispositivo lo segnala, e le copie funzionano
comunque. Verificalo sul dispositivo con:

```shell
procy storage capabilities
```

## Dove il dispositivo conserva le cose {#where-the-device-keeps-things}

Nella cartella dei dati del client (`/var/lib/rport` su Linux, `C:\Program Files\rport\data` su Windows con
l’installer):

| Percorso | Che cos’è |
| --- | --- |
| `storage.key` | la chiave dei segreti del dispositivo, creata al primo avvio (leggibile solo dal client). I token e le password per l’archiviazione cloud sono sigillati con essa |
| `storage/copies/<copy id>/` | l’indice di ogni copia: ciò su cui i due lati si sono accordati l’ultima volta, e i caricamenti in corso |
| `storage/drives/<drive id>/` | la cache di ogni unità cloud, con i file non ancora caricati |

* **Non copiare `storage.key` su un altro dispositivo.** Il client non la sostituisce mai da solo. Se va persa, il
  client ne crea una nuova all’avvio successivo e il server invia nuovi segreti.
* **Eliminare l’indice di una copia** fa sì che l’esecuzione successiva confronti completamente i due lati. Non viene
  copiato di nuovo nulla che sia uguale su entrambi i lati, e quell’esecuzione non elimina nulla senza **Continua** sul
  sito.
* **L’indice di una copia eliminata** viene conservato per 7 giorni, nel caso in cui la copia ritorni.
* **La cache di un’unità cloud** viene rimossa con l’unità una volta caricato tutto. Se qualcosa non è stato possibile
  caricarlo, la cache resta.

Il dispositivo non conserva un elenco delle sue copie e unità. Dopo un riavvio del client, ripartono quando il server le
invia, subito dopo che il client si è connesso.

* **Quando il client si arresta**, le unità cloud hanno un secondo per smontarsi e vengono fermate dopo tre secondi.
  I file non ancora caricati restano nella cache e vengono caricati quando l’unità riparte.
* **Una connessione persa** non cambia nulla: copie e unità proseguono e inviano il loro rapporto quando il dispositivo
  torna.
* **Un server Procy senza archiviazione cloud** (precedente alla 0.44.0, o con l’archiviazione cloud disattivata):
  quando il dispositivo vi si connette, ferma le sue copie e unità cloud e non elimina nulla. Le copie conservano il
  loro indice; le unità caricano ciò che è in attesa, per un massimo di 10 minuti, poi si smontano e conservano la loro
  cache. Ripartono quando un server con l’archiviazione cloud le invia.

## Log {#logs}

Il client registra l’archiviazione cloud nel suo log (`/var/log/rport/rport.log`, `C:\Program Files\rport\rport.log`),
con `storage` in ogni riga. Anche ciò che registra `procy storage drive` è lì, sotto `drive <id>`. La scheda
Archiviazione cloud del dispositivo sul sito mostra gli ultimi errori di ogni copia e unità.

## Disattivarla {#turn-it-off}

Per impedire a un dispositivo di copiare qualsiasi cosa nell’archiviazione cloud, o di creare unità cloud:

```toml
[storage]
  enabled = false
```

Riavvia il client. Copie e unità cloud si fermano. I file già copiati restano dove sono e non viene eliminato nulla. I
file di un’unità cloud non ancora caricati restano nella sua cartella della cache. La scheda Archiviazione cloud del
dispositivo indica "NAME ha l’archiviazione cloud disattivata nella sua configurazione" e conserva le sue copie e unità
nel caso in cui la riattivi.

Per rimuovere un’unità cloud in modo pulito, eliminala prima sul sito: il dispositivo carica allora ciò che è in attesa
prima di rimuovere l’unità.

I client precedenti alla 0.44.0 non hanno l’archiviazione cloud e non richiedono nulla.

### Quando la disattiva il server {#when-the-server-turns-it-off}

Se l’archiviazione cloud del server è disattivata, o il server è precedente alla 0.44, un dispositivo della 0.44 connesso
a esso ferma tutte le sue copie e unità cloud, anche quelle che usano l’accesso del dispositivo stesso. Non viene
eliminato nulla: gli indici delle copie e le cache delle unità restano, con i file non ancora caricati, e tutto riparte
quando il server invia di nuovo le impostazioni.
