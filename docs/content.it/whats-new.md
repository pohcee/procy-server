---
title: "Novità di Procy"
weight: 5
slug: whats-new
source_hash: 82585d8ed390b2e087ca8227098ca4934004b81926919f8e529c7662d18c1cd9
---
{{< toc >}}

Le modifiche più importanti a Procy, a partire dalle più recenti. Ognuna rimanda alla pagina con i dettagli. I client e
i dispositivi più vecchi continuano a funzionare con ogni modifica elencata qui: dove una funzionalità richiede un
client più recente, viene indicato.

## Gennaio 2027 {#january-2027}

### Connessioni dirette: più veloci, e Procy mostra dove funzionano (beta) {#direct-connections-faster-and-procy-shows-where-they-work-beta}

Le [connessioni dirette](/docs/devices/direct-connections/) sono diverse volte più veloci su lunghe distanze e quando si perdono
pacchetti, e circa due volte più veloci in una rete locale veloce. Nell’elenco dei dispositivi e sulla mappa, un’icona dice quali
dispositivi possono connettersi direttamente. Procy usa ciò che ha imparato per perdere meno tempo quando non c’è una via diretta. Un
**test di velocità** confronta le due vie dal tuo browser.

I tunnel da pagine web ora possono passare da Procy quando non c’è una via diretta, cifrati da un capo all’altro, se tu e
l’applicazione lo consentite entrambi. E una tale applicazione può configurare da sola i suoi tunnel: la approvi una volta, e non
inserisci nessuna chiave.

Richiede il client Procy 0.53.0 sui dispositivi, `procy` 1.18.0 sul tuo computer, e il server 0.53.0 se lo ospiti tu.

## Dicembre 2026 {#december-2026}

### Connessioni dirette: tunnel senza un server in mezzo (beta) {#direct-connections-tunnels-without-a-server-in-between-beta}

I dati di un tunnel possono ora andare direttamente tra i suoi due capi, cifrati dall’uno all’altro, senza passare dal server Procy.
Procy si limita a metterli in contatto. Funziona per i tunnel tra dispositivi, per `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp` e
`forward`, e per un nuovo tipo di tunnel: dalle pagine della tua applicazione web a un programma su un dispositivo.

Lo scegli per ogni tunnel, e per `procy` a livello di organizzazione o in un comando: tramite il server come sempre, direttamente quando
possibile, oppure solo direttamente. Tutto si imposta in Procy, e niente sui dispositivi. La mappa mostra le connessioni dirette come
una linea dritta tra i due capi, e ogni dispositivo si può verificare e provare dal tuo browser. La maggior parte delle reti non richiede
modifiche; per le altre si può inoltrare una porta UDP al dispositivo. Non cambia nulla finché non lo scegli.

Richiede il client Procy 0.52.0 sui dispositivi, `procy` 1.17.0 sul tuo computer, e il server 0.52.0 se lo ospiti tu. Vedi
[connessioni dirette](/docs/devices/direct-connections/).

### Meno voci di menu e schede dei dispositivi {#fewer-menu-items-and-device-tabs}

Ciò che usi insieme ora si trova in un unico posto. Nel menu, **Comandi** riunisce Esegui, Pianificazioni e la Libreria di
script; **Tunnel**, i tunnel e la loro attività; **Audit**, il registro di audit e le Registrazioni; **Utilizzo e
fatturazione** è un’unica voce. La pagina di un dispositivo ha 7 schede invece di 12: **File** riunisce il caricamento dei
file, Unità e Archiviazione cloud; **Comandi** comprende anche le Pianificazioni; **Impostazioni** contiene le credenziali e
i metadati del dispositivo; **Panoramica** mostra ciò che mostrava la scheda Inventario. La console dell’operatore e la
pagina Impostazioni sono organizzate allo stesso modo. I vecchi link e segnalibri continuano a funzionare.

### Backup: copiare i backup creati dai dispositivi e conservarne uno a settimana (beta) {#backups-copy-the-backups-that-devices-make-and-keep-one-per-week-beta}

La nuova sezione **Backup** copia il backup più recente che un dispositivo crea già in una cartella, per esempio un
backup notturno, nel tuo bucket Google Cloud Storage, secondo una pianificazione. Procy aspetta che il backup sia
completato, controlla nel bucket che ogni file sia arrivato, conserva per impostazione predefinita un backup a settimana
per 4 settimane (o gli ultimi), ed elimina solo i backup che ha copiato lui. Non si elimina nulla finché il backup più
recente è più piccolo del solito, fino a quando un amministratore non lo accetta. Gli amministratori ricevono un’email
quando i backup smettono di arrivare. I backup vanno in una posizione di archiviazione di **sola aggiunta**: lì i
dispositivi possono aggiungere file, ma mai modificarli o eliminarli. Una posizione ora può usare anche **L’account
Google di Procy** invece di una chiave: dai a quell’account l’accesso al tuo bucket e metti sul bucket l’etichetta con
l’id della tua organizzazione. Le pianificazioni ora possono usare un fuso orario tutto loro, con `CRON_TZ=`. Procy
copia i backup; non li crea. Richiede il client Procy 0.50.0 sui dispositivi e il server 0.50.0 se lo ospiti tu. Vedi
[backup](/docs/devices/backups/) e [pianificazioni](/docs/automation/schedules/#time-zones).

### Profili dei dispositivi: copie e unità cloud per ogni dispositivo {#device-profiles-copies-and-cloud-drives-for-each-device}

Un [profilo dei dispositivi](/docs/devices/device-profiles/#cloud-storage) ora può dare a ciascuno dei suoi dispositivi copie verso
l’archiviazione cloud e unità cloud: configurate una volta, per tutti i dispositivi di un gruppo e per quelli che vi entrano più
tardi. Ogni dispositivo che scrive riceve una propria cartella nella posizione di archiviazione. Richiede il server 0.49.0 se lo
ospiti tu e il client Procy 0.44.0 sui dispositivi.

### Profili dei dispositivi: un tunnel per ogni dispositivo {#device-profiles-a-tunnel-for-each-device}

Un [profilo dei dispositivi](/docs/devices/device-profiles/#tunnels) ora può dare a ciascuno dei suoi dispositivi un tunnel
tra dispositivi: da ogni dispositivo verso un servizio altrove, o da un unico luogo verso un servizio su ogni dispositivo
o dietro di esso. Procy crea i tunnel, assegna a ciascuno indirizzo e porta, segue le modifiche e fa lo stesso per i
dispositivi che entrano più tardi in un gruppo. Richiede il server 0.48.0 se lo ospiti tu e il client Procy 0.46.0 sui
dispositivi (0.47.0 per mettersi in ascolto sull’indirizzo di rete di ogni dispositivo).

### Profili dei dispositivi: impostazioni per molti dispositivi in una volta {#device-profiles-settings-for-many-devices-at-once}

Il modo in cui vengono monitorati i dispositivi ora si può impostare in Procy invece che nel `rport.conf` di ogni dispositivo.
Un **profilo dei dispositivi** contiene le impostazioni e indica per quali gruppi e dispositivi vale; Procy lo invia loro entro
pochi secondi, senza riavvii, e anche ai dispositivi che entrano più tardi in un gruppo. La nuova scheda **Impostazioni** di un
dispositivo mostra ogni valore e da dove viene, e gli amministratori possono impostare qualcos’altro solo per quel dispositivo. I
profili possono anche misurare la scheda di rete con la rotta predefinita, qualunque sia il suo nome su ogni dispositivo.
Richiede il client Procy 0.47.0 sui dispositivi e il server 0.47.0 se lo ospiti tu; i dispositivi con client meno recenti
continuano a usare il loro file. `settings_from_server = false` sotto `[client]` rifiuta le impostazioni dal server. Vedi
[profili dei dispositivi](/docs/devices/device-profiles/).

### I tunnel tra dispositivi si configurano solo in Procy {#tunnels-between-devices-are-set-up-in-procy-alone}

Creare o modificare un tunnel tra dispositivi non richiede più righe in `rport.conf` né un riavvio su nessuno dei due
dispositivi: lo inserisci una sola volta e Procy lo configura su entrambi i dispositivi entro pochi secondi. Richiede il
client Procy 0.46.0 sui dispositivi e il server 0.46.0 se lo ospiti tu. I dispositivi con client meno recenti continuano
a funzionare con le loro righe, e ne hanno ancora bisogno per i nuovi tunnel. Un dispositivo che non accetta comandi o
connessioni da Procy non riceve da Procy nemmeno i tunnel tra dispositivi, e `from_server = false` sotto `[doors]`
fissa i tunnel di un dispositivo nel suo stesso file. Vedi [tunnel tra
dispositivi](/docs/remote-access/tunnels-between-devices/).

### Archiviazione condivisa per tutta l’organizzazione (beta) {#shared-storage-for-the-whole-organization-beta}

Un unico spazio di archiviazione per tutte le sedi e le persone di un’organizzazione. I dispositivi vi copiano cartelle,
ciascuno nella propria cartella, e le persone la aprono come unità sul proprio computer Windows o Linux con
`procy mount shared`, invece di mappare un’unità su ogni dispositivo. Gli amministratori danno ai gruppi di utenti
accesso in sola lettura o in lettura e scrittura alle cartelle, vedono chi la ha aperta e possono disconnetterlo, e
ripristinano i file eliminati o sovrascritti. Si trova nel tuo bucket Google Cloud Storage, oppure nello **spazio
Procy**, una cartella in un bucket gestito da Procy, con un limite di dimensione, per le organizzazioni senza un account
Google Cloud; lo attivano gli operatori di Procy, e gli amministratori possono richiederlo. Come per l’archiviazione
cloud, i file passano direttamente tra i dispositivi o i computer delle persone e Google, mai attraverso Procy. Richiede
il server 0.45.0 se lo ospiti tu, e `procy` 1.16.0. Vedi l’[archiviazione condivisa](/docs/remote-access/shared-storage/).

### Funzionalità attivate dagli operatori {#features-that-the-operators-turn-on}

Le funzionalità che costano agli operatori per ogni organizzazione, lo spazio Procy e le registrazioni dei desktop
remoti, ora vengono attivate da loro per ogni organizzazione. Le organizzazioni che registrano già i desktop remoti
continuano a farlo. Dove una di queste funzionalità è disattivata, gli amministratori vedono **Viene attivato dagli
operatori di Procy** e possono richiederla. Gli operatori rispondono nella console o con `procy operator`. I server
ospitati in proprio senza operatori hanno tutte le funzionalità attive. Vedi le [funzionalità attivate dagli
operatori](/docs/self-hosting/multi-tenancy/#operator-enabled-features).

### Copiare cartelle in Google Cloud Storage e usare un bucket come unità (beta) {#copy-folders-to-google-cloud-storage-and-use-a-bucket-as-a-drive-beta}

Ora i dispositivi possono copiare una cartella, o un’unità condivisa della loro rete, in un bucket del tuo Google Cloud
Storage: in una direzione, o in entrambe con le eliminazioni, secondo una pianificazione, se vuoi entro una fascia
oraria giornaliera. Una prima copia di grandi dimensioni non è un problema: i file invariati non vengono mai inviati di
nuovo, i caricamenti interrotti riprendono da dove si erano fermati e un’esecuzione che eliminerebbe molti file, o
tutto perché una cartella è improvvisamente vuota, si ferma e chiede prima. Le copie eliminano solo i file che hanno
copiato loro stesse, e due copie o unità che scrivono non possono condividere una cartella di un bucket. Un dispositivo
può anche avere un’**unità cloud**, una lettera di unità o una cartella il cui contenuto è un bucket, con una cache
locale come gcsfuse, così i programmi su di esso salvano nel cloud senza essere modificati. Il contenuto dei file passa
direttamente tra il tuo dispositivo e il tuo bucket Google Cloud Storage; i server Procy non lo ricevono mai. Si
configurano in **Impostazioni → Archiviazione cloud** e nella scheda **Archiviazione cloud** del dispositivo. La pagina
Tunnel ora mostra le unità mappate, le unità cloud e le copie sulla mappa e in un elenco **Unità**. Richiede il client
Procy 0.44.0 sul dispositivo (e il server 0.44.0 se lo ospiti tu); `procy` 1.15.0 aggiunge `procy storage`. I client
meno recenti continuano a funzionare e non la ricevono. Vedi [archiviazione cloud](/docs/remote-access/cloud-storage/)
e [il lato del dispositivo](/docs/devices/cloud-storage/).

### Connessioni che sopravvivono a un riavvio {#connections-that-survive-a-restart}

`procy ssh`, `scp`, `rsync`, `rdp`, `forward` e `connect` ora proseguono dopo una breve interruzione: il server si
riavvia per un aggiornamento, il dispositivo si riconnette o il tuo computer cambia rete. La shell resta la stessa e una
copia riprende da dove era arrivata. Il dispositivo tiene aperta la connessione per 90 secondi, un tempo che le sue
impostazioni possono cambiare o disattivare. Ogni volta il tuo accesso viene verificato di nuovo come per una nuova
connessione. Richiede `procy` 1.13.0 e il client Procy 0.42.0 sul dispositivo, o versioni successive; con versioni
precedenti le connessioni funzionano come prima. Le unità, i terminali e i desktop sul sito web e i tunnel tra
dispositivi non proseguono ancora. Vedi [connessioni che proseguono dopo
un’interruzione](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break).

### procy riprova da solo {#procy-tries-again-by-itself}

Quando il server o il dispositivo sono momentaneamente assenti, `procy` 1.13.0 attende fino a un minuto invece di
fallire e `procy forward` continua ad ascoltare. Una shell persa viene riaperta come nuova shell e una copia riparte
da capo. Un comando non viene mai eseguito una seconda volta. Funziona con qualsiasi server e dispositivo. Vedi
[quando il server o il dispositivo sono momentaneamente
assenti](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment).

### I tunnel tornano su un cluster {#tunnels-come-back-on-a-cluster}

Su un cluster, un tunnel aperto sul sito web o tramite l’API ora torna attivo quando il suo dispositivo si riconnette
dopo il riavvio di un processo dei dispositivi, per esempio durante un aggiornamento, o quando il dispositivo passa a un
altro nodo. Prima doveva essere riaperto. Mantiene la sua porta dove possibile e viene verificato di nuovo come se
venisse aperto in quel momento: uno che era stato chiuso, era scaduto o che le porte pubbliche dell’organizzazione non
consentono più resta chiuso. Vedi [quando il dispositivo si
riconnette](/docs/remote-access/managing-tunnels/#when-the-device-reconnects).

### Procy nella tua lingua {#procy-in-your-language}

Il sito web, l’accesso, il portale e i controlli dei visualizzatori sono ora disponibili anche in tedesco, francese,
spagnolo, portoghese brasiliano, giapponese e italiano. Procy si apre nella lingua del tuo browser; puoi sceglierne
un’altra nella pagina di accesso o in **Profilo**, e la scelta ti segue negli altri browser. Questa documentazione è
nelle stesse lingue, tranne il riferimento dell’API. La riga di comando e i programmi sui tuoi dispositivi restano in inglese.

Anche le email di Procy seguono la lingua: registrazione, codici di accesso e a due fattori, inviti, richieste di
accesso, avvisi di fatturazione e di eliminazione. Ogni membro riceve la lingua del proprio profilo; gli amministratori
impostano la lingua dell’organizzazione per tutti gli altri, e una registrazione fatta in un’altra lingua parte con
quella. Vedi [lingue delle email](/docs/self-hosting/multi-tenancy/#languages-of-the-emails).

### Vedi chi può raggiungere un dispositivo e concedi l’accesso in due clic {#see-who-can-reach-a-device-and-give-access-in-two-clicks}

La scheda Panoramica di ogni dispositivo ha una scheda **Accesso**: chi può raggiungere il dispositivo e perché
(amministratori, gruppi di utenti tramite un gruppo di dispositivi o l’elenco proprio del dispositivo), con
**Concedi accesso** per aggiungere un gruppo di utenti all’elenco proprio del dispositivo. La scheda **Gruppi di
dispositivi** indica perché il dispositivo fa parte di ciascun gruppo e permette agli amministratori di aggiungerlo ai
gruppi di dispositivi scelti o di rimuoverlo da essi. Chi non è amministratore vede come lo raggiunge. Vedi
[Chi può raggiungere un dispositivo](/docs/devices/who-can-reach-a-device/).

### Gruppi di dispositivi e gruppi di utenti, modificabili dove li cercheresti {#device-groups-and-user-groups-edited-where-youd-look-for-them}

I client group ora si chiamano **Gruppi di dispositivi** sul sito web (l’API mantiene "client groups"). L’editor di un
gruppo sceglie i dispositivi uno per uno, per tag o tramite regole, compresa la nuova regola sulle etichette, e mostra
in anteprima i dispositivi che corrispondono prima del salvataggio. La pagina di un gruppo di utenti mostra e modifica
i suoi membri, le sue autorizzazioni e i gruppi di dispositivi che può raggiungere. L’eliminazione di un gruppo di
utenti lo rimuove da ogni gruppo di dispositivi e da ogni dispositivo. **Client access** ora si chiama
**Credenziali di dispositivo**. Vedi [Gruppi di dispositivi](/docs/devices/client-groups/).

### Tag ed etichette sono conservati da Procy {#tags-and-labels-are-kept-by-procy}

Puoi modificare i tag e le etichette di un dispositivo mentre è offline. Il file degli attributi di un dispositivo ora
fornisce i suoi tag e le sue etichette solo alla prima connessione; in seguito li conserva Procy, e modificare il file
sul dispositivo non li cambia più. I tuoi dispositivi non hanno bisogno di aggiornamenti. Vedi
[Tag ed etichette](/docs/devices/attributes/).

### procy ssh accede con le tue chiavi SSH in Procy {#procy-ssh-signs-in-with-your-ssh-keys-in-procy}

`procy ssh`, `procy scp` e `procy rsync` possono accedere con una chiave SSH che conservi in Procy, così un computer non
ha bisogno di una copia della chiave privata. Attiva **Use with procy ssh** per la chiave: le chiavi generate lo hanno
attivo, quelle importate disattivo. La chiave resta sul server, che firma solo un accesso a un dispositivo a cui puoi
connetterti in quel momento e registra ogni firma nel registro di audit. Richiede `procy` 1.12.0 o successivo, con
l’accesso effettuato tramite `procy login`; i token API non possono usare le tue chiavi. I tuoi dispositivi non hanno
bisogno di aggiornamenti. Vedi [Use with procy ssh](/docs/remote-access/terminal/#use-with-procy-ssh).

### Registrazioni dei desktop remoti {#recordings-of-remote-desktops}

Un’organizzazione può registrare i desktop remoti aperti sul sito web e riprodurli lì, come già per i terminali:
disattivata, quando possibile o obbligatoria. Una registrazione contiene immagini dello schermo, circa una al secondo,
e il puntatore; i tasti digitati, gli appunti e l’audio non vengono registrati. La persona vede che il desktop viene
registrato. Le registrazioni sono cifrate con la chiave propria dell’organizzazione ed eliminate dopo il tempo che
imposti. È disattivata finché un amministratore non la attiva, e i tuoi dispositivi non hanno bisogno di
aggiornamenti. Le connessioni con `procy rdp`, i tunnel e VNC non vengono registrati. Vedi
[Registrare i desktop remoti](/docs/remote-access/session-recording/#remote-desktops).

### Approvazioni per un desktop remoto registrato {#approvals-for-a-recorded-remote-desktop}

Un’approvazione ora può valere per un desktop remoto registrato sul sito web, oppure per un terminale registrato e un
desktop registrato insieme. Il desktop viene sempre registrato, anche dove l’organizzazione non registra i desktop, e
termina quando la registrazione si ferma o l’approvazione termina. I suoi appunti sono disattivati in entrambe le
direzioni, perché non vengono registrati. Con esso non si apre nient’altro: nessun tunnel, VNC o `procy rdp`. Un gruppo
di client può consentire terminali registrati, desktop registrati o entrambi. Vedi [Solo desktop remoto
registrato](/docs/remote-access/access-requests/#recorded-remote-desktop-only).

### Gli operatori vengono avvisati dei nuovi operatori {#operators-are-told-of-new-operators}

Quando un operatore della piattaforma viene aggiunto, invitato, rinominato o rimosso, sul sito web, tramite l’API o
dalla riga di comando del server, tutti gli altri operatori ricevono un’email: chi l’ha fatto, a chi, quando e come
annullarlo. Viene avvisato anche l’operatore rimosso, e uno rinominato a entrambi gli indirizzi. Non si può
disattivare. Una registrazione non prende mai il controllo dell’account dell’ultimo operatore. Vedi [gli operatori
vengono avvisati dei nuovi
operatori](/docs/self-hosting/multi-tenancy/#the-operators-are-told-of-new-operators).

Il valore **Out** della panoramica degli operatori e il traffico di ogni server ora contano una sola volta, invece che
due, terminali, desktop e unità sul sito web. I dati precedenti all’aggiornamento restano com’erano.

### Gli operatori vedono quanto costa ogni organizzazione {#operators-see-what-each-organization-costs}

La panoramica degli operatori stima il costo mensile di ogni organizzazione in base al suo traffico e al suo spazio di
archiviazione, registrazioni comprese, con i prezzi che imposti, e lo esporta come file CSV. Vedi [Stime dei costi per
gli operatori](/docs/self-hosting/payment-provider/#cost-estimates-for-operators).

### Google e Microsoft, alla pari {#google-and-microsoft-side-by-side}

Tutto ciò che puoi fare con un account Google puoi farlo con un account Microsoft aziendale o dell’istituto di
istruzione: registrarti, accedere, accettare un invito e gestire un server come operatore della piattaforma. Il tuo
profilo elenca i tuoi **Metodi di accesso**, dove puoi aggiungere un secondo account che apre lo stesso utente Procy.
Gli account Microsoft personali non sono accettati. Gli operatori ora aggiungono e rimuovono altri operatori sul sito
web. Vedi [Accesso con Google o Microsoft](/docs/self-hosting/oidc/).

### Agenti IA, entro i limiti che stabilisci {#ai-agents-within-limits-you-set}

Un agente IA, come Claude o un assistente nel tuo editor, può fare alcune cose scelte sui tuoi dispositivi e
nient’altro. Un amministratore gli pubblica script e richieste web, su dispositivi scelti uno per uno. Le chiamate
rischiose attendono l’approvazione di una persona, ogni chiamata finisce nel registro di audit e un unico interruttore
ferma tutti gli agenti. È disattivato finché un amministratore non lo attiva. Vedi
[Agenti IA](/docs/automation/agent-access/).

### I tunnel tra dispositivi supportano il failover {#tunnels-between-devices-can-fail-over}

Un tunnel può avere più dispositivi di ingresso e di uscita. Quando uno non funziona, le nuove connessioni passano da
un altro; le connessioni che erano aperte attraverso quello terminano e l’applicazione deve riconnettersi. Richiede il
client 0.36.0 o successivo sui dispositivi del tunnel. Vedi
[Failover](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices).

### Approvazioni solo per un terminale registrato {#approvals-for-a-recorded-terminal-only}

Per un gruppo di client che richiede approvazione, gli amministratori possono consentire soltanto un terminale
registrato nel browser: niente registrazione, niente sessione. Vedi
[Solo terminale registrato](/docs/remote-access/access-requests/#recorded-terminal-only).

### Richieste di accesso: accesso approvato e a tempo limitato {#access-requests-time-limited-approved-access}

Gli amministratori possono richiedere un’approvazione per i dispositivi di un gruppo di client. Chi non è
amministratore chiede allora l’accesso indicando un motivo, qualcuno del gruppo degli approvatori lo concede per un
tempo stabilito e l’accesso termina da solo allo scadere di quel tempo. Questo vale per il sito web e per i comandi
`procy`. Le porte pubbliche su quei dispositivi sono chiuse e ogni richiesta e decisione finisce nel registro di audit.
I tunnel tra dispositivi configurati dagli amministratori continuano a funzionare.

I gruppi senza questa impostazione funzionano come prima. Vedi [Richieste di accesso](/docs/remote-access/access-requests/).

### Registrazioni dei terminali nel browser {#recordings-of-browser-terminals}

Un’organizzazione può registrare i terminali che le sue persone aprono sul sito web e riprodurli in seguito. È
disattivata finché un amministratore non la attiva: **Registra quando possibile** oppure **Obbligatoria** (niente
registrazione, niente terminale). La persona vede che la sessione viene registrata.

Le registrazioni mostrano ciò che c’era sullo schermo. Le connessioni tramite `procy` e i tunnel sono cifrati fino al
dispositivo e non possono essere registrati. Vedi
[Registrare terminali e desktop remoti](/docs/remote-access/session-recording/).

### Vieni avvisato quando un operatore ottiene l’accesso {#you-are-told-when-an-operator-gets-access}

Quando un operatore della piattaforma (su procy.sh, le persone che lo gestiscono) entra nella tua organizzazione,
aggiunge o rimuove un amministratore, sposta un dispositivo dentro o fuori, o ne scarica l’esportazione, i tuoi
amministratori ricevono un’email. Gli operatori non possono disattivarlo. Vedi
[Organizzazioni](/docs/hosted/organizations/).

### Più provider di accesso su un solo server {#several-sign-in-providers-on-one-server}

Un server self-hosted può offrire più di un provider di accesso, per esempio Google, Microsoft e uno tuo, e una stessa
organizzazione può avere membri di ciascuno. Vedi [Accesso con OpenID Connect](/docs/self-hosting/oidc/).

### Connessioni tramite il tuo accesso, per impostazione predefinita {#connections-through-your-sign-in-by-default}

Raggiungere un dispositivo non richiede più una porta su internet. `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp`,
[`procy forward`](/docs/remote-access/connecting-with-procy/#forward-a-port) e `procy connect` passano attraverso il tuo
accesso a Procy, solo sulla porta 443 in uscita, anche attraverso un proxy. Per ogni connessione Procy verifica chi sei,
la tua organizzazione e il tuo accesso al dispositivo.

- Con un dispositivo che ha il client 0.31.0 o successivo, la connessione è cifrata da `procy` sul tuo computer fino al
  dispositivo: i server Procy inoltrano questo traffico cifrato e non ne vedono il contenuto. Questo non vale per il
  terminale e il desktop remoto del sito web, per le unità o per i tunnel su porta. `--end-to-end` rifiuta qualsiasi
  altro tipo di connessione.
- L’[attività dei tunnel](/docs/remote-access/tunnel-activity/#person-and-encryption) mostra chi si è connesso e se la
  connessione era cifrata fino al dispositivo.

Vedi [Connettersi con procy](/docs/remote-access/connecting-with-procy/).

### Porte pubbliche: una scelta per ogni organizzazione {#public-ports-your-choice-per-organization}

Un tunnel su porta è una porta pubblica: chiunque può provare a connettersi e solo il suo elenco di IP lo tiene fuori.
Gli amministratori ora scelgono in **Impostazioni → Organizzazione → Porte pubbliche** se la loro organizzazione debba
averne: **Disattivate**, **Con un elenco di IP** o **Aperte a tutti**.

- Su procy.sh **le nuove organizzazioni partono con Disattivate**: le persone si connettono tramite il proprio accesso.
  Le organizzazioni che esistevano già mantengono la loro impostazione finché un amministratore non la modifica.
- Con le porte disattivate, al posto del modulo dei tunnel il sito web mostra il comando `procy` che funziona.

Vedi [Porte pubbliche](/docs/hosted/organizations/#public-ports).

### I dispositivi decidono cosa accettare {#devices-decide-what-they-accept}

La configurazione propria di un dispositivo può rifiutare le connessioni che il server stabilisce per conto suo, o le
connessioni delle persone. Procy lo rispetta e spiega il motivo, e i comandi `procy` si fermano senza tentare un’altra
via d’accesso. `procy status --switches` mostra cosa consente un computer: connect out, accept connections, be
managed. Vedi [Cosa accetta il dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts).

### Tunnel tra dispositivi {#tunnels-between-devices}

La pagina Tunnel ora ha due tipi di tunnel: **Verso un dispositivo**, come prima, e **Tra dispositivi**. Un tunnel tra
dispositivi permette ai programmi di una sede di raggiungere un servizio in un’altra, per esempio ai terminali di un
magazzino di raggiungere il loro server ERP, attraverso i client Procy da entrambe le parti. I server Procy inoltrano
questo traffico cifrato e non ne vedono il contenuto. Su internet non si apre nulla, e le configurazioni di entrambi i
dispositivi devono concordare.

I tunnel tra dispositivi sono attivi per impostazione predefinita con il client 0.34.0 o successivo, non appena la
configurazione di un dispositivo contiene le righe di un tunnel. Vedi
[Tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/) e
l’[esempio completo](/docs/remote-access/tcp-tunnel/).

### Un unico programma `procy` {#one-procy-program}

Tutti i comandi `procy` sono ora un unico programma, su Linux, macOS, FreeBSD e Windows, con gli stessi nomi, le stesse
opzioni e gli stessi codici di uscita di prima.

- Non ha più bisogno di `jq` né di `curl`, e l’installer installa altri pacchetti solo quando glielo chiedi.
- Funziona attraverso i proxy, anche SOCKS5 e i proxy che ispezionano l’HTTPS.
- Su Windows, `procy.exe` ha tutti i comandi tranne `rsync` e `sshfs`. Desktop remoto, inoltro di porte e unità non
  richiedono SSH, né sul tuo computer né sul dispositivo.
- `procy service` gestisce il client Procy del computer su cui gira: stato, avvio e arresto, log, aggiornamento e
  rimozione.

Vedi [procy-cli](/docs/api-and-cli/cli/) e [procy su un dispositivo](/docs/devices/procy-on-a-device/).

### Unità (beta) {#drives-beta}

`procy mount` mappa una cartella di un dispositivo, o una condivisione Windows che un dispositivo può raggiungere, come
un’unità sul tuo computer, su Linux e Windows. Non serve condividere nulla su internet. Vedi
[Unità](/docs/remote-access/drives/).

### Più affidabile {#more-reliable}

- Un dispositivo connesso non viene più mostrato offline dopo la ripresa della sua connessione (server 0.33.1).
- Il collegamento tra il server e i dispositivi è più veloce (server 0.30.4).
- Le credenziali dei dispositivi non vengono più mostrate nell’API né nei log (server 0.30.4).
