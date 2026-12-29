---
title: "Backup"
weight: 28
slug: backups
source_hash: b6bbd8e75295c19c91f6e26fe42422209d664dcb503723a1f6e1e8e314cda001
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** I backup richiedono la versione 0.50.0 o successiva del client Procy sul dispositivo, e del server Procy se lo
ospiti tu.
{{< /hint >}}

Molti dispositivi creano già dei backup: per esempio, un programma sul dispositivo ne scrive uno in una cartella ogni
notte. **Backup** di Procy copia il più recente di questi backup in un bucket del tuo Google Cloud Storage, secondo una
pianificazione. Per impostazione predefinita conserva un backup a settimana, elimina quelli più vecchi e invia un’email
agli amministratori quando i backup smettono di arrivare.

Procy copia i backup. Non li crea: il dispositivo, o un programma su di esso, deve comunque scriverli nella cartella.

I backup si basano sull’[archiviazione cloud](/docs/remote-access/cloud-storage/). Il contenuto dei file va
direttamente dal dispositivo a Google; i server Procy non lo ricevono mai. Il bucket te lo fattura Google.

## Copie e backup {#copies-and-backups}

| | Copia | Backup |
| --- | --- | --- |
| Cosa copia | un’intera cartella, tenuta allineata con il bucket | solo il backup più recente di una cartella, quando è completato |
| Quando | ogni pochi minuti, o in una fascia oraria giornaliera | quando lo dice una [pianificazione](#when-it-runs), o con **Esegui ora** |
| Cosa può fare il dispositivo nel bucket | aggiungere, modificare ed eliminare file, se la posizione non è di sola aggiunta | solo aggiungere e leggere file |
| File vecchi | conservati, o eliminati con **Rispecchia** | Procy ne conserva uno a settimana, o gli ultimi, ed elimina il resto |
| Avvisi | nessuno | un’email quando nessun backup è arrivato in tempo |

## Nomi {#names}

| Nome | Che cos’è |
| --- | --- |
| **Backup** | l’impostazione: quale dispositivo e quale cartella, quale posizione di archiviazione, cosa conservare e quando viene eseguito |
| **Un backup creato dal dispositivo** | una cartella o un file nella cartella del dispositivo, come `nightly_2026-12-28`. Procy lo copia per intero |
| **Posizione di archiviazione di sola aggiunta** | una [posizione di archiviazione](/docs/remote-access/cloud-storage/#names) in cui i dispositivi possono aggiungere e leggere file, ma mai modificarli o eliminarli |

## Configurarlo {#set-it-up}

Ti servono un progetto Google Cloud con la fatturazione attiva e il comando
[`gcloud`](https://cloud.google.com/sdk/docs/install). Gli esempi usano il progetto `example-project` e il bucket
`example-backups`.

### 1. Creare il bucket {#1-create-the-bucket}

```shell
gcloud storage buckets create gs://example-backups --project=example-project \
  --location=europe-west1 --uniform-bucket-level-access --public-access-prevention
```

Usa un bucket solo per i backup. Scegli una località vicina ai tuoi dispositivi.

### 2. Conservare i file eliminati per 7 giorni {#2-keep-deleted-files-for-7-days}

Attiva l’**eliminazione temporanea** (soft delete) per 7 giorni, così un backup eliminato da Procy si può ancora
recuperare per una settimana:

```shell
gcloud storage buckets update gs://example-backups --soft-delete-duration=7d
```

Google la attiva per i nuovi bucket, per 7 giorni, a meno che la tua organizzazione non l’abbia cambiato. **Verifica
accesso** sul sito mostra per quanto tempo si possono recuperare i file eliminati. I file eliminati temporaneamente
vengono fatturati come dati archiviati finché sono conservati.

### 3. Dare l’accesso a Procy {#3-give-procy-access}

Un amministratore con l’autorizzazione `vault` aggiunge la posizione di archiviazione in **Impostazioni → Archiviazione
cloud → Aggiungi posizione**. I backup hanno bisogno di una posizione in cui **I dispositivi possono solo aggiungere
file** è attivo. Per **Accesso**, scegli una di queste:

* **L’account Google di Procy**: nessuna chiave da custodire. Dai all’account Google di Procy l’accesso al tuo bucket
  (vedi [accesso senza chiave](#access-without-a-key)). Il sito mostra questa scelta solo se il server la offre.
* **Chiave dell’account di servizio**: come per le copie, vedi [concedere
  l’accesso](/docs/remote-access/cloud-storage/#3-give-access). L’account della chiave ha bisogno di
  `roles/storage.objectUser` sul bucket. Procy lo usa per eliminare i backup vecchi.

**L’accesso del dispositivo stesso** non si può usare per i backup, perché Procy non può limitare ciò che il
dispositivo ci fa.

Poi spunta **I dispositivi possono solo aggiungere file** e salva. Procy verifica l’accesso e mostra cosa ha funzionato
(vedi [posizioni di sola aggiunta](#add-only-locations)).

### 4. Aggiungere il backup {#4-add-the-backup}

Apri **Backup** nel menu e fai clic su **Aggiungi backup**. Puoi anche fare clic su **Aggiungi backup** nella scheda
**File → Archiviazione cloud** di un dispositivo.

| Impostazione | Che cos’è | Predefinito |
| --- | --- | --- |
| **Nome** | per esempio "Backup notturni" | nessuno |
| **Dispositivo** | il dispositivo che crea i backup. Non si può cambiare in seguito | nessuno |
| **Cartella** | dove il dispositivo salva i suoi backup, come `D:\Backups` o `/srv/backups` | nessuna |
| **Quali elementi sono backup** | un modello; vedi [quali elementi sono backup](#which-entries-are-backups) | `*` |
| **Posizione di archiviazione** | una posizione di sola aggiunta | nessuna |
| **Cartella nella posizione** | dove vanno i backup nel bucket | `<nome del dispositivo>/<nome del backup>/` |
| **Cosa conservare** | **Uno a settimana, per le ultime** tot **settimane**, e **In più gli ultimi** tot **backup** | uno a settimana, per 4 settimane |
| **Quando viene eseguito** | **In questi giorni**, **Ogni giorno**, **Cron**, **Solo «Esegui ora»**; **Alle**, **Fuso orario** | domenica 03:00, tuo fuso |
| **Invia un’email agli amministratori se nessun backup è arrivato da** | ore; 0 disattiva gli avvisi | 192 ore |
| **Completato dopo nessuna modifica per** (in **Avanzate**) | vedi [quando un backup è completato](#when-a-backup-is-finished) | 10 minuti |
| **Limite di velocità** (in **Avanzate**) | Mbit/s | nessun limite |
| **Salta i file con nome** (in **Avanzate**) | un modello per riga; `*` sta per qualsiasi carattere | nessuno |

Il modulo salva il backup e, a meno che tu non abbia scelto **Solo «Esegui ora»**, una
[pianificazione](/docs/automation/schedules/) di tipo **Backup** che lo esegue.

### 5. La prima esecuzione {#5-the-first-run}

Fai clic su **Esegui ora** nel menu del backup, oppure aspetta la pianificazione. La pagina del backup mostra
l’esecuzione: **In attesa di partire**, **In esecuzione**, **Controllo del bucket**, poi **Copiato**. In **Backup
copiati** vedi il backup arrivato, con la sua dimensione e il modo in cui viene conservato.

## Accesso senza chiave {#access-without-a-key}

Con **L’account Google di Procy**, Procy non conserva nessuna tua chiave. Il sito mostra l’email dell’account e i comandi
da eseguire, con il tuo bucket e la tua organizzazione già inseriti. Eseguili in Google Cloud Shell, o dove `gcloud` ha
accesso al tuo progetto:

```shell
# 1. Access to its files and labels
gcloud storage buckets add-iam-policy-binding gs://example-backups \
  --member=serviceAccount:<Procy's account> --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-backups \
  --member=serviceAccount:<Procy's account> --role=roles/storage.legacyBucketReader

# 2. The label of your organization
gcloud storage buckets update gs://example-backups --update-labels=procy-organization=<organization id>
```

* **Storage Object Admin** permette a Procy di elencare i file, dare ai dispositivi l’accesso per aggiungere file ed
  eliminare i backup vecchi.
* **Storage Legacy Bucket Reader** permette a Procy di leggere le etichette del bucket e la sua impostazione di
  eliminazione temporanea.
* **L’etichetta** `procy-organization=<organization id>` dice che il bucket appartiene alla tua organizzazione.
  L’account di Procy è lo stesso per ogni organizzazione. Senza l’etichetta, chiunque conosca il nome del tuo bucket
  potrebbe provare a usarlo tramite Procy. Procy legge l’etichetta prima di aggiungere la posizione, e di nuovo prima di
  dare a un dispositivo un nuovo accesso. Se l’etichetta manca o indica un’altra organizzazione, Procy non usa il bucket.

Concedi i ruoli sul bucket, non sul progetto, così l’account di Procy raggiunge solo questo bucket. Per togliere
l’accesso a Procy, rimuovi le due assegnazioni di ruolo.

## Posizioni di sola aggiunta {#add-only-locations}

In una posizione con **I dispositivi possono solo aggiungere file**, i dispositivi ricevono un accesso che può aggiungere
file e leggerli, ma mai modificarli o eliminarli. Così un dispositivo compromesso, o un suo programma che non funziona
bene, non può eliminare né sovrascrivere i backup che sono già nel bucket.

I backup vecchi li elimina il server Procy, con l’accesso della posizione stessa, mai un dispositivo. L’accesso del
server non viene mai inviato a un dispositivo.

Ogni backup, copia o unità cloud in una posizione di sola aggiunta ha accesso solo alla propria cartella. Così più
dispositivi possono condividere una posizione, e nessuno può leggere i backup di un altro dispositivo né aggiungervi
nulla. Un elemento con la cartella vuota (la radice della posizione) raggiunge comunque tutta la posizione: dai a
ciascuno una cartella propria.

Una posizione di sola aggiunta ha bisogno di una cartella propria nel bucket. Un’altra posizione di archiviazione
dell’organizzazione nello stesso bucket non può avere la stessa cartella, una cartella al suo interno o una che la
contiene, che sia di sola aggiunta o no. L’archiviazione condivisa non può stare in una posizione di sola aggiunta.

**Verifica accesso** su una posizione di sola aggiunta controlla, oltre alla lettura e alla scrittura:

* **I dispositivi non possono eliminare file, come deve essere**: Procy ha provato a eliminare il suo file di test con
  l’accesso di un dispositivo, e Google ha rifiutato. È il risultato buono.
* **Procy può eliminare i backup vecchi**: l’accesso della posizione stessa può eliminare. Se non può, i backup vecchi
  restano nel bucket.
* **Il bucket ha l’etichetta di questa organizzazione** (solo con l’account Google di Procy).

Oltre ai backup, una posizione di sola aggiunta accetta solo copie in caricamento con **Mantieni**, copie in download e
unità cloud di sola lettura.

## Quali elementi sono backup {#which-entries-are-backups}

**Quali elementi sono backup** è un modello per gli elementi di **Cartella**. Ogni cartella o file che corrisponde è un
backup. Ogni esecuzione copia solo il più recente, quando è completato. Quelli più vecchi non vengono mai copiati.

* `*` prende ogni elemento della cartella. Va bene per un programma che scrive ogni backup come file o cartella a sé,
  come `D:\Backups\2026-12-28.zip`.
* `*/nightly_*` prende gli elementi il cui nome inizia con `nightly_`, una cartella più in basso. Con la cartella
  `/srv/backups`, sono `/srv/backups/web/nightly_2026-12-28` e `/srv/backups/mail/nightly_2026-12-28`, ma non
  `/srv/backups/web/weekly_2026-12-27`.

Un modello ha fino a 4 parti, separate da `/`. In ogni parte, `*` sta per qualsiasi carattere e `?` per un carattere.
I link non vengono mai presi, e i file in **Salta i file con nome** restano fuori. Il modulo mostra un percorso di
esempio sotto il campo.

Per trovare il backup più recente, il dispositivo guarda le date di modifica dei suoi file. Un file datato più di 5
minuti nel futuro non conta, perché la sua data viene da un orologio sbagliato. Se tutti i backup sono datati nel
futuro, l’esecuzione non riesce con un messaggio sull’orologio del dispositivo.

## Quando un backup è completato {#when-a-backup-is-finished}

Un backup è completato quando in esso non è cambiato nulla per **Completato dopo nessuna modifica per**, 10 minuti per
impostazione predefinita: nessun file è stato aggiunto, rimosso o modificato nella dimensione o nella data. Un backup
ancora in scrittura aspetta fino ad allora. Se i tuoi backup richiedono molto tempo e si fermano mentre vengono scritti,
imposta un tempo più lungo.

Se un backup cambia mentre viene caricato, l’esecuzione non riesce, e l’esecuzione successiva riprova.

Dopo il caricamento, il server Procy elenca da sé i file del backup nel bucket e ne confronta numero e dimensione con
ciò che ha caricato il dispositivo. Solo quando corrispondono il backup conta come completo. Se Procy non riesce a
controllare per un motivo passeggero, come un errore di Google, riprova ogni 2 minuti, per al massimo 24 ore. Una
differenza vera fa fallire subito l’esecuzione.

## Quando viene eseguito {#when-it-runs}

Un backup viene eseguito solo quando lo dice una pianificazione di tipo **Backup**, o quando qualcuno fa clic su
**Esegui ora**. Non viene mai eseguito da solo.

Nel modulo, **Quando viene eseguito** offre:

* **In questi giorni**: a un orario nei giorni che scegli, per esempio il martedì, il giovedì e il sabato alle 04:30.
* **Ogni giorno**: a un orario ogni giorno.
* **Cron**: un’[espressione cron](/docs/automation/schedules/#cron-expressions).
* **Solo «Esegui ora»**: nessuna pianificazione.

**Fuso orario** è per impostazione predefinita il tuo fuso orario, oppure l’ora del server. Gli orari seguono l’ora
legale di quel fuso. Esegui il backup un’ora o più dopo che il dispositivo di solito finisce di creare il suo backup.

Puoi anche creare la pianificazione nella pagina **Pianificazioni**: **Nuova pianificazione**, poi **Backup** in **Cosa
eseguire**. Lì scrivi il fuso orario nell’espressione cron, come `CRON_TZ=America/Chicago 30 4 * * 2,4,6` (vedi [fusi
orari](/docs/automation/schedules/#time-zones)). Una pianificazione può eseguire un singolo backup, o il backup di un
profilo dei dispositivi su tutti i dispositivi del profilo. Ogni esecuzione è nella cronologia delle esecuzioni della
pianificazione.

Se l’esecuzione precedente è ancora in corso quando la pianificazione scatta di nuovo, quell’esecuzione della
pianificazione viene saltata. L’esecuzione saltata conta come non riuscita appena l’esecuzione in corso è stata
richiesta da più tempo di quello indicato in **Invia un’email agli amministratori se nessun backup è arrivato da**, o 24
ore se gli avvisi sono disattivati.

## Dispositivi offline e caricamenti interrotti {#offline-devices-and-interrupted-uploads}

* **Il dispositivo è offline** quando l’esecuzione è prevista: l’esecuzione parte quando il dispositivo si connette. Il
  backup mostra **In attesa del dispositivo**.
* **La connessione si interrompe** durante il caricamento, o il dispositivo o il client si riavvia: i file grandi
  riprendono da dove si erano fermati. Procy riprova ogni 5 minuti finché il backup non è completo.
* **Niente di nuovo**: se il backup più recente è stato copiato da un’esecuzione precedente, l’esecuzione termina come
  **Niente di nuovo**.
* **Un file nel bucket con un altro contenuto**: se un file del backup è già nel bucket con un contenuto diverso,
  l’esecuzione non riesce. Procy non lo sostituisce mai.

## Cosa si conserva {#what-is-kept}

**Cosa conservare** decide quali dei backup completi restano nel bucket. Procy si basa sull’ora in cui ogni backup è
arrivato completo nel bucket, non sulle date del dispositivo: quell’ora decide qual è il backup più recente e a quale
settimana appartiene.

* **Uno a settimana, per le ultime** tot **settimane**: il backup più recente di ogni settimana, per quel numero di
  settimane più recenti che hanno un backup, compresa questa. Le settimane iniziano il lunedì, in UTC. Il valore
  predefinito è uno a settimana, per le ultime 4 settimane.
* **In più gli ultimi** tot **backup**: i più recenti, di qualsiasi settimana. Con 0 settimane, imposta questo a 1 o più.

Un backup può contare per entrambe. Il backup più recente viene sempre conservato. Se la pianificazione viene eseguita più
di una volta a settimana, il backup più nuovo sostituisce quello più vecchio della stessa settimana quando è completo.

Procy elimina il resto subito dopo che un nuovo backup è completo, e solo allora. Così, quando i backup smettono di
arrivare, non si elimina nulla.

* **Solo ciò che ha copiato Procy.** Procy elimina solo i backup che ha copiato lui, nella cartella del backup stesso. Gli
  altri file nel bucket non vengono mai toccati.
* **Eliminare un backup, o cambiarne la posizione o la cartella,** non elimina nulla nel bucket.
* **Un’eliminazione che non riesce** viene ritentata. Ogni eliminazione è nel registro di audit.

### Più piccolo del solito {#smaller-than-usual}

Se il backup più recente è meno della metà del backup più grande conservato dall’ultimo accettato, il backup mostra
**Più piccolo del solito**, e gli amministratori ricevono un’email. Così si nota anche un backup che si riduce un po’ a
ogni esecuzione. Procy conserva il nuovo backup, ma non elimina nulla finché non arriva un backup della dimensione
solita.

Controlla che il dispositivo l’abbia fatto bene, per esempio che non mancasse nulla. Se è corretto, fai clic su
**Accetta** nella pagina del backup: Procy poi conserva ed elimina i backup come al solito.

## Avvisi {#alerts}

Le email vanno agli amministratori dell’organizzazione, nella loro lingua, una volta ogni volta:

* **In ritardo**: nessun backup completo è arrivato per **Invia un’email agli amministratori se nessun backup è arrivato
  da**. Si conta dall’ultimo backup completo, oppure, prima del primo, da quando il backup è stato aggiunto o ripreso.
* **Più piccolo del solito**: vedi [sopra](#smaller-than-usual).
* **Di nuovo in arrivo**: i backup completi tornano ad arrivare dopo un ritardo.

Il modulo suggerisce l’intervallo più lungo tra due esecuzioni della pianificazione, più un giorno: 192 ore per una
pianificazione settimanale. Un backup in pausa non invia email.

## Ripristinare un backup {#restore-a-backup}

Procy non ripristina i backup. Scarica un backup dal bucket con `gcloud`, oppure nella console di Google Cloud.

Nella pagina del backup, **Backup copiati** elenca ogni backup e il suo nome. Nel bucket si trova nella cartella della
posizione, poi nella cartella del backup, poi sotto il suo nome:

```shell
gcloud storage ls gs://example-backups/web-01/Nightly/
gcloud storage cp --recursive gs://example-backups/web-01/Nightly/nightly_2026-12-28 ./restore/
```

Un backup eliminato da Procy negli ultimi 7 giorni si può recuperare con l’eliminazione temporanea:

```shell
gcloud storage ls --soft-deleted gs://example-backups/web-01/Nightly/**
gcloud storage restore gs://example-backups/web-01/Nightly/nightly_2026-12-14/** --async
```

{{< hint type=important >}}
**Prova un ripristino.** Un backup vale quanto il suo ripristino. Ogni tanto, scarica un backup su un’altra macchina e
controlla che il programma che l’ha creato riesca a leggerlo.
{{< /hint >}}

## Stati {#states}

| Stato | Significato |
| --- | --- |
| **Aggiornato** | l’ultimo backup è arrivato |
| **In esecuzione** | cerca il backup più recente e lo carica |
| **In attesa del dispositivo** | l’esecuzione parte quando il dispositivo è online |
| **In ritardo** | nessun backup completo è arrivato in tempo. Il dispositivo crea ancora backup nella cartella? |
| **Errore** | l’ultima esecuzione non è riuscita; il messaggio dice perché |
| **Più piccolo del solito** | vedi [più piccolo del solito](#smaller-than-usual) |
| **In pausa** | le pianificazioni lo saltano e non si inviano avvisi finché non riprende |
| **Serve aggiornare il client** | il client Procy del dispositivo è più vecchio della 0.50.0 |
| **Mai eseguito** | non è ancora arrivato nessun backup |

Il menu del backup contiene **Esegui ora**, **Pausa** e **Riprendi**, **Modifica** ed **Elimina**. **Elimina** ferma la
copia. I backup già copiati restano nel bucket. Un backup eseguito da una pianificazione non si può eliminare finché la
pianificazione non viene eliminata o modificata.

**Esegui ora** non è possibile mentre il backup è in pausa. **Pausa** termina un’esecuzione in corso, come non riuscita.

## Backup nei profili dei dispositivi {#backups-in-device-profiles}

Un [profilo dei dispositivi](/docs/devices/device-profiles/#backups) può dare a ciascuno dei suoi dispositivi un backup.
Poi aggiungi una pianificazione di tipo **Backup** nella pagina **Pianificazioni**: viene eseguita su tutti i
dispositivi del profilo.

## Risoluzione dei problemi {#troubleshooting}

| Messaggio o sintomo | Cosa fare |
| --- | --- |
| "Il bucket non ha ancora l’etichetta della tua organizzazione" (`bucket_not_marked`) | esegui il comando dell’etichetta mostrato dal sito, poi salva |
| Il backup del dispositivo dice che il bucket non è contrassegnato come di questa organizzazione | l’etichetta è stata rimossa in seguito. Impostala di nuovo |
| "Questo server non offre l’account Google di Procy per le posizioni di archiviazione." | usa una chiave dell’account di servizio, oppure vedi [le impostazioni del server](/docs/self-hosting/fine-tuning-the-server/#locations-without-a-key) |
| Nessuna posizione da scegliere | serve una posizione con **I dispositivi possono solo aggiungere file**. Attivalo, o aggiungine una |
| "… is in the bucket with other content; it isn't replaced" | quel file è già nella cartella del backup. Scegli un’altra **Cartella nella posizione** |
| "nothing in … matches …" | nessun elemento corrisponde a **Quali elementi sono backup**. Confronta la cartella e il modello con l’esempio nel modulo |
| "every set is dated in the future …" | l’orologio del dispositivo, o le date dei file del backup, sono sbagliati. Rimetti l’orologio all’ora giusta |
| "the newest set, …, has no files" | l’elemento più recente è una cartella vuota. Controlla che i backup del dispositivo funzionino |
| **Serve aggiornare il client** | [aggiorna il client](/docs/devices/client-pairing/#updating-clients) alla 0.50.0 o successiva. Fino ad allora il backup è salvato ma non viene eseguito |
| **In ritardo** | controlla che il dispositivo scriva ancora backup nella cartella, e che la pianificazione venga eseguita |
| **Più piccolo del solito** | controlla il backup più recente, poi **Accetta**, oppure aspetta un backup della dimensione solita |
| "Procy non può eliminare file: i backup vecchi resteranno" | dai Storage Object Admin all’account di Procy, o Storage Object User a quello della chiave |
| Rifiutato: "Non consentito dalla configurazione di questo dispositivo" | la cartella o il bucket non è consentito nelle [impostazioni `[storage]`](/docs/devices/cloud-storage/#what-the-device-refuses) del dispositivo |

Il log del dispositivo contiene i dettagli: vedi [log](/docs/devices/cloud-storage/#logs).

## Chi può farlo {#who-may}

Chiunque possa vedere un dispositivo vede i suoi backup. Solo gli amministratori li aggiungono, modificano, eseguono,
mettono in pausa, accettano ed eliminano, e creano pianificazioni di tipo **Backup**. Vedi
[autorizzazioni](/docs/hosted/permissions-model/#cloud-storage).

## Tramite l’API {#through-the-api}

Vedi il [riferimento dell’API](/docs/api/) (*Cloud Storage*):

| Endpoint | Cosa fa |
| --- | --- |
| `GET`, `POST /backups`; `GET`, `PUT`, `DELETE /backups/{id}` | backup |
| `POST /backups/{id}/run`, `/pause`, `/resume`, `/accept` | Esegui ora, Pausa, Riprendi, Accetta |
| `GET /backups/{id}/runs` | le ultime 100 esecuzioni, la più recente per prima |
| `GET /backups/{id}/sets` | i backup copiati da Procy, il più recente per primo |
| `POST /schedules` con `"type": "backup"` | una pianificazione che esegue un backup |

```shell
curl -s -u 'you@example.com:<api-token>' -X POST https://procy.sh/api/v1/backups/<backup-id>/run
```
