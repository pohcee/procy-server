---
title: "Richieste di accesso"
weight: 13
slug: access-requests
source_hash: a92503241853b4ccdab5af53b17a5666f65b6048c8002ba5260f56ec17419a4c
---
{{< toc >}}

Le richieste di accesso permettono a una sede di decidere quando qualcuno può raggiungere i suoi dispositivi. Attivale per un [gruppo di dispositivi](/docs/devices/client-groups/) (un client group nell’API), indica il gruppo di utenti i cui membri approvano e da quel momento le persone che non sono amministratori raggiungono quei dispositivi solo mentre qualcuno di quel gruppo ha approvato una richiesta: per un tempo stabilito, per un motivo che hanno indicato e con ogni passaggio nel registro di audit.

È la soluzione adatta ai dispositivi gestiti da un fornitore o da un team di assistenza ma di proprietà della sede, per esempio le macchine di una fabbrica o di una filiale bancaria: il fornitore mantiene il proprio account e i propri diritti abituali, e la sede mantiene il controllo su quando li usa.

## Attivarle per un gruppo di dispositivi {#turn-it-on-for-a-client-group}

Gli amministratori aprono **Impostazioni → Gruppi di dispositivi**, modificano un gruppo e impostano **Richiede approvazione** con:

- **Approvatori**: il gruppo di utenti i cui membri decidono sulle richieste. Anche gli amministratori possono sempre decidere. Se lo lasci vuoto, decidono solo gli amministratori.
- **Approvazione più lunga**: il tempo massimo che una singola approvazione può concedere, da 5 minuti a 7 giorni (4 ore, se non lo modifichi).
- **Solo sessioni registrate** (facoltativo): le approvazioni per i dispositivi del gruppo consentono un terminale registrato nel browser, un desktop remoto registrato sul sito web, o entrambi, e nient’altro. Vedi [Solo terminale registrato](#recorded-terminal-only) e [Solo desktop remoto registrato](#recorded-remote-desktop-only).

I gruppi senza questa impostazione si comportano esattamente come prima. Un dispositivo che appartiene a più gruppi con l’impostazione richiede una sola approvazione; vale la più breve tra le approvazioni più lunghe di quei gruppi e può decidere solo chi fa parte del gruppo di approvatori di ciascuno di essi (o un amministratore). Solo queste persone ricevono l’email.

Solo gli amministratori vedono chi sono gli approvatori di un gruppo e chi ha impostato l’opzione; gli altri vedono quali gruppi richiedono approvazione e per quanto tempo al massimo.

### Far corrispondere il gruppo a qualcosa che il dispositivo non può cambiare {#match-the-group-on-something-the-device-cant-change}

I gruppi di dispositivi associano i dispositivi in base a ciò che i dispositivi riportano di sé (nome, hostname, sistema operativo, indirizzi, versione del client) oppure in base a ciò che conserva Procy (ID client, credenziale di dispositivo, tag ed etichette). Un accesso all’intero dispositivo (una shell, i comandi, un’approvazione per SSH o per il desktop remoto) consente a qualcuno di cambiare ciò che un dispositivo riporta, per esempio il suo hostname. Tag ed etichette sono [conservati da Procy](/docs/devices/attributes/): il file degli attributi del dispositivo li imposta solo alla prima connessione e modificarlo in seguito non cambia nulla. Per un gruppo che richiede approvazione, **usa come criterio gli ID client, le credenziali di dispositivo, i tag o le etichette**, non il nome, l’hostname, il sistema operativo, gli indirizzi o la versione. L’editor dei gruppi di dispositivi avvisa quando un gruppo che richiede approvazione si basa solo su ciò che riportano i dispositivi.

Procy non permette che un cambiamento di questo tipo faccia uscire un dispositivo dal gruppo. Una volta che un dispositivo è rientrato in un gruppo che richiede approvazione, continua a richiedere l’approvazione secondo l’impostazione di quel gruppo, anche quando ciò che riporta non corrisponde più, finché un amministratore non lo rilascia. Questo vale attraverso riconnessioni, riavvii del server e nodi diversi, per un dispositivo che era offline quando è cambiato e per un dispositivo eliminato che ritorna con lo stesso ID client. Il server registra a quali gruppi corrisponde un dispositivo quando si connette, prima di aprire una porta pubblica e ogni minuto, quindi viene trattenuto anche un dispositivo che entra in un gruppo e ne esce di nuovo tra due di questi controlli.

Vale anche la credenziale del dispositivo (il suo ID di autenticazione client). Chi ha i privilegi di root su un dispositivo trattenuto potrebbe avviare il client con un nuovo ID client e le stesse credenziali, come un dispositivo che non corrisponde a nulla, e un dispositivo reinstallato con un nuovo ID client accede nello stesso modo. Un dispositivo aggiunto in seguito con la credenziale di un dispositivo di questo gruppo viene trattenuto finché un amministratore non lo rilascia: ogni ID client che accede per la prima volta con quella credenziale dopo che il dispositivo è diventato membro, a partire dal suo primo controllo. Una credenziale già usata da altri dispositivi quando il dispositivo è entrato nel gruppo non trattiene nessuno: Procy non può distinguere quei dispositivi. Assegna a ogni dispositivo di un gruppo che richiede approvazione una propria credenziale. **Aggiungi dispositivo** sul sito web fa proprio questo: crea una nuova credenziale per ogni dispositivo. Una credenziale è condivisa quando installi con una credenziale esistente (**Installa** su una credenziale in Credenziali di dispositivo), usi il singolo `auth =` della configurazione del server (vedi [autenticazione dei client](/docs/self-hosting/client-authentication/)) oppure installi molti dispositivi da uno script con un’unica credenziale. L’editor dei gruppi di dispositivi te lo ricorda quando attivi l’approvazione. Più dispositivi trattenuti tramite la stessa credenziale possono essere rilasciati insieme nell’editor dei gruppi di dispositivi.

Ogni minuto il server cerca i dispositivi che non corrispondono più a un gruppo in cui sono trattenuti, o che sono trattenuti da una credenziale. Registra ciascuno di essi nel registro di audit (`client.access_request` `hold`, al massimo 10 voci al giorno per dispositivo e gruppo, per un dispositivo che continua a oscillare) e ne informa gli amministratori via email: un’email per controllo con l’elenco dei dispositivi, e ogni dispositivo e gruppo al massimo una volta al giorno. Gli amministratori vedono questi dispositivi nell’editor dei gruppi di dispositivi e nella scheda **Accesso** del dispositivo ("non corrisponde più al gruppo, richiede ancora l’approvazione"), con **Rilascia**: da quel momento il dispositivo richiede l’approvazione nel gruppo solo finché vi corrisponde. Il rilascio viene registrato come `release`. Un dispositivo che torna a corrispondere al gruppo non ha bisogno di essere rilasciato.

Ciò che gli amministratori modificano di persona ha effetto immediato, senza rilascio, ovunque Procy riesca a distinguerlo da un cambiamento fatto dal dispositivo:

- **modifica delle regole del gruppo**: un dispositivo che corrispondeva alle vecchie regole e non corrisponde alle nuove esce dal gruppo. Un dispositivo che aveva già smesso da solo di corrispondere alle vecchie regole resta trattenuto;
- **tag ed etichette modificati da un amministratore sul sito web o tramite l’API**: il dispositivo esce dai gruppi a cui corrispondeva prima della modifica e a cui non corrisponde dopo;
- **disattivazione dell’impostazione o eliminazione del gruppo**: tutti i dispositivi ne escono. Riattivandola si riparte dai dispositivi che corrispondono in quel momento.

Entrambe le modifiche registrano nel registro di audit i dispositivi che rilasciano, come `release`. Qualsiasi altra cosa che faccia smettere un dispositivo di corrispondere, come un nuovo nome, hostname o indirizzo, conta come un cambiamento fatto dal dispositivo.

All’interno di Procy, chi non è amministratore non può modificare i tag o le etichette di un dispositivo in modo da farlo uscire da un gruppo che richiede approvazione: il server rifiuta la modifica. L’elenco dei gruppi di utenti del dispositivo, la sua credenziale di dispositivo, i gruppi di dispositivi e lo spostamento di un dispositivo in un’altra organizzazione sono riservati agli amministratori.

Un gruppo basato sullo stato della connessione richiede comunque l’approvazione per i suoi dispositivi mentre sono offline. Le richieste di accesso non tengono conto dello stato della connessione, quindi un gruppo la cui unica regola è lo stato della connessione comprende tutti i dispositivi dell’organizzazione: l’editor dei gruppi di dispositivi lo segnala.

Su un server con più nodi, aggiorna tutti i nodi e concedi al ruolo dei dispositivi il nuovo diritto con `rportd migrate --grant-device-to` (vedi [Postgres](/docs/self-hosting/postgres/#upgrades)) prima di attivare l’impostazione: fino ad allora il server si rifiuta di salvarla, perché un nodo che non può leggerla non la verificherebbe. Il server viene a sapere entro circa un minuto che l’ultimo nodo è stato aggiornato; i nodi di una release precedente non verificano le approvazioni e non registrano a quali gruppi corrispondono i dispositivi.

I processi dei dispositivi servono i dispositivi di tutte le organizzazioni, quindi il diritto del ruolo dei dispositivi riceve l’organizzazione come argomento: legge quali client group di un’organizzazione richiedono approvazione e se un dispositivo è trattenuto, e registra che un dispositivo corrisponde a un gruppo di questo tipo. Non legge mai richieste o approvazioni, non termina appartenenze e non rilascia dispositivi. Un processo dei dispositivi compromesso potrebbe al massimo far richiedere l’approvazione a dispositivi di un’altra organizzazione, finché un amministratore non li rilascia.

## Cosa richiede un’approvazione {#what-needs-an-approval}

Per una persona che non è amministratore, su un dispositivo che richiede approvazione, il server verifica che ci sia un’approvazione in corso prima di ciascuna di queste azioni:

- sessioni remote nel browser (terminale, desktop remoto, VNC), unità e pannello dei file;
- `procy connect` e tutto ciò che si basa su di esso (`procy ssh`, `procy scp`, `procy rdp`, `procy forward`, `procy mount`);
- comandi, script e voci della libreria eseguiti sul dispositivo, e caricamenti di file sul dispositivo;
- le impostazioni dei tunnel del dispositivo e le altre azioni sul dispositivo;
- i valori conservati nella cassaforte per il dispositivo (le sue password): una persona che non è amministratore li vede, li modifica o li aggiunge solo con un’approvazione dell’intero dispositivo. I valori non legati a un dispositivo e quelli degli altri dispositivi restano come prima. Finché un client group dell’organizzazione richiede approvazione, i valori conservati per un dispositivo che non esiste più sono riservati agli amministratori, se il dispositivo era trattenuto in un gruppo o aveva una richiesta; quelli degli altri dispositivi restano come prima.

Le persone continuano a vedere il dispositivo nel proprio elenco e i suoi dettagli, così possono chiedere l’accesso. Per loro non cambia nient’altro: un’approvazione apre solo ciò che i loro diritti abituali e il loro accesso ai dispositivi già consentono; non aggiunge mai diritti.

L’approvazione di un singolo servizio consente a chi la riceve di accedere a quel servizio, anche con una password salvata per il dispositivo, ma non di salvare una password o accettare una chiave host per il dispositivo: per questo serve un’approvazione dell’intero dispositivo. Questo vale anche per la prima chiave host (o il primo certificato di desktop remoto) che Procy vede per un servizio: un’approvazione di un singolo servizio non può considerarla attendibile, quindi la sessione si ferma e lo segnala. Chiedi a un amministratore di connettersi prima una volta al dispositivo, così Procy conosce la chiave, oppure chiedi l’accesso all’intero dispositivo. Un’approvazione per SSH o per il desktop remoto equivale di fatto a un accesso all’intero dispositivo, perché offre una shell o un desktop sul dispositivo.

Alcune funzioni non possono verificare un’approvazione, quindi vengono rifiutate sui dispositivi che la richiedono:

- **I tunnel pubblici** (una porta sul server aperta a chiunque rientri nella sua ACL, con accesso effettuato o meno) sono disattivati per quei dispositivi, per tutti, amministratori compresi, e lo stesso vale per i tunnel richiesti dalla configurazione del dispositivo stesso. Attivando l’impostazione si chiudono quelli già aperti (la risposta li elenca) e il server chiude entro un minuto quelli che si aprono in seguito, per esempio quando un dispositivo entra nel gruppo. Ognuno compare nel registro di audit come `client.tunnel` `delete` con il motivo `access_requests`. Usa invece `procy forward` o `procy connect`, che verificano l’approvazione a ogni connessione.
- **Le pianificazioni** create da persone che non sono amministratori non possono avere come destinazione quei dispositivi, e una pianificazione che ne raggiunge uno viene rifiutata al momento dell’esecuzione e ne registra il motivo.

I [tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/) configurati dagli amministratori continuano a funzionare: sono una connessione permanente tra due dispositivi, non l’uso da parte di una persona. Tuttavia chi raggiunge l’ingresso di un tunnel raggiunge senza chiedere il servizio dietro un dispositivo che richiede approvazione. Attivando l’impostazione vengono elencati questi tunnel (`doors_into_devices`), e Procy mostra un avviso su di essi e quando ne crei uno nuovo. Controllali. Un tunnel con [failover](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices) viene elencato quando uno qualsiasi dei suoi dispositivi di uscita richiede approvazione, anche uno aggiuntivo (`exit_client_ids`).

Gli amministratori mantengono l’accesso senza richiesta, a parte i tunnel pubblici.

## Solo terminale registrato {#recorded-terminal-only}

Un’approvazione può riguardare **solo un terminale registrato**. Con essa la persona può aprire il terminale del dispositivo nel browser e nient’altro sul dispositivo: niente pannello dei file, comandi, script, voci della libreria, pianificazioni, caricamenti, unità, desktop remoto o VNC, `procy connect` (né `procy ssh`, `procy scp`, `procy forward`, `procy mount`), tunnel, valori della cassaforte del dispositivo, visualizzazione o salvataggio di una password, nuove chiavi host considerate attendibili, né lo script che aggiunge una chiave SSH. Il terminale può accedere con una password salvata per il dispositivo, senza mostrarla, oppure con la chiave SSH personale della persona, come qualsiasi terminale. Un’approvazione dell’intero dispositivo consente al terminale registrato di raggiungere qualsiasi server SSH raggiungibile dal dispositivo la cui chiave host un amministratore abbia già considerato attendibile per quel dispositivo; un’approvazione per un server SSH, solo quel server.

Il terminale viene sempre [registrato](/docs/remote-access/session-recording/), qualunque sia l’impostazione di registrazione dell’organizzazione, anche quando è **Disattivata**. Se la registrazione non può avviarsi (la cassaforte è bloccata, lo spazio per le registrazioni è pieno, l’archivio non risponde), il terminale non si avvia; se la registrazione si interrompe, il terminale si chiude. Una registrazione conserva l’ID dell’approvazione e la pagina della richiesta rimanda alle sue registrazioni per chi può riprodurle.

Richiedilo nella pagina del dispositivo (**Richiedi l’accesso**, poi **Solo terminale registrato**), per l’intero dispositivo o per un server SSH. Un approvatore che riceve una richiesta per l’intero dispositivo può approvarla solo come terminale registrato; mai il contrario. Un gruppo di dispositivi può imporlo (**Solo terminale registrato** nella sua impostazione): in tal caso ogni richiesta per i suoi dispositivi riguarda un terminale registrato. Le richieste dell’intero dispositivo in attesa o in corso sui suoi dispositivi vengono trasformate in terminali registrati quando l’impostazione viene salvata, ed entro un minuto per un dispositivo che entra nel gruppo in seguito; ognuna compare nel registro di audit come `narrow`, da parte di `(procy-server)`, e la persona la vede nella pagina del dispositivo. Disattivare di nuovo l’impostazione non le amplia: le persone devono fare una nuova richiesta. Un dispositivo che appartiene a più gruppi lo richiede se almeno uno di essi lo impone.

Chi ha sia un’approvazione del dispositivo sia una di terminale registrato ottiene quella più ampia, a meno che un gruppo non imponga i terminali registrati. Quando l’approvazione più ampia termina e resta solo quella registrata, un terminale aperto con l’approvazione più ampia si chiude (non era registrato); aprine uno nuovo.

Tieni presente cosa fa e cosa non fa questa funzione. Limita le vie d’accesso tramite Procy a un unico terminale registrato. Una registrazione mostra lo schermo, non tutto ciò che viene fatto: chi ha una shell sul dispositivo può avviare altri programmi, tenere delle cose fuori dallo schermo o aprirsi una propria via d’accesso dal dispositivo, che Procy non vede. Il terminale nel browser passa attraverso il server Procy, che vede ciò che mostra: è così che viene registrato. Gli amministratori mantengono il proprio accesso senza richiesta, come ovunque in questa pagina.

Su un server con più nodi, le approvazioni di un terminale registrato e i gruppi che le impongono si possono usare solo quando tutti i nodi eseguono questa release: fino ad allora il server risponde `409` (`ERR_CODE_NODES_UPDATING`), come per l’impostazione stessa. Un nodo di una release precedente interpreta un’approvazione di terminale registrato come nessuna approvazione, anche se è stata trasformata perché un gruppo lo impone, quindi tornare indietro non amplia mai un’approvazione. Una release precedente non conosce l’impostazione stessa: lì le nuove richieste dell’intero dispositivo tornano a riguardare l’intero dispositivo. Le approvazioni di terminale registrato restano in un database Postgres, dove una release precedente le interpreta come inesistenti; il downgrade di SQLite le elimina.

## Solo desktop remoto registrato {#recorded-remote-desktop-only}

Un’approvazione può riguardare **solo un desktop remoto registrato**: la persona può aprire il [desktop remoto](/docs/remote-access/remote-desktop/) del dispositivo sul sito web, con registrazione, e nient’altro sul dispositivo. Questo esclude, come per un terminale registrato, il terminale, i file, i comandi, gli script, le pianificazioni, i caricamenti, le unità, i valori della cassaforte, i tunnel, `procy connect`, `procy rdp` e `procy forward`: queste connessioni sono cifrate fino al dispositivo, quindi Procy non può registrarle. Nemmeno VNC viene registrato: viene rifiutato con un messaggio che lo spiega. Gli appunti sono disattivati in entrambe le direzioni, perché non vengono registrati: non si copia nulla verso il desktop né si incolla nulla dal desktop. L’audio funziona e non viene registrato; unità e stampa sono disattivate. Il desktop può accedere con una password salvata per il dispositivo senza mostrarla, oppure con una digitata dalla persona; considerare attendibile un nuovo certificato spetta a un amministratore.

Il desktop viene sempre [registrato](/docs/remote-access/session-recording/#remote-desktops), qualunque sia l’impostazione dell’organizzazione, anche quando è **Disattivata**. Se la registrazione non può avviarsi (il server non ha un posto per le registrazioni dei desktop, la cassaforte è bloccata, lo spazio per le registrazioni è pieno), il desktop non si apre e alla persona viene spiegato il motivo, prima dell’accesso; se la registrazione si interrompe, il desktop si chiude. Si chiude anche quando l’approvazione termina.

Un’approvazione di **sessioni registrate** consente entrambi: un terminale registrato e un desktop remoto registrato. Richiedila come **Solo terminale e desktop registrati**. Due approvazioni di tipo diverso per lo stesso dispositivo non valgono più di ciascuna presa singolarmente: un terminale registrato e un desktop registrato consentono solo questi due, e mai un tunnel.

Un gruppo di dispositivi consente **terminali registrati**, **desktop remoti registrati** o **entrambi** (la sua impostazione **Solo sessioni registrate**). In tal caso una richiesta per i suoi dispositivi è di quel tipo, o di una sua parte. Un’approvazione del dispositivo vale come una di quel tipo e le richieste dell’intero dispositivo in attesa o in corso vengono trasformate di conseguenza, come per i terminali registrati. Un dispositivo che appartiene a più gruppi ottiene ciò che tutti consentono: un gruppo di terminali registrati e uno di desktop registrati insieme non consentono nulla, e la pagina del dispositivo lo segnala. Dove i gruppi di un dispositivo non consentono un terminale registrato, le approvazioni di terminale registrato per quel dispositivo terminano e le relative richieste vengono annullate. I gruppi che imponevano i terminali registrati prima di questa release continuano a imporli.

I desktop e le sessioni registrati si possono scegliere solo dove possono funzionare in quel momento: il server apre desktop remoti, li registra (la registrazione dei desktop non è disattivata nella sua configurazione), dispone di un posto funzionante dove conservarli condiviso da tutti i nodi, e tutti i nodi eseguono questa release. Altrimenti la scelta è disattivata con il motivo e l’API risponde `409` (`desktop_recording_unavailable`). Gli agenti AI non ottengono nulla da nessuna approvazione registrata.

Un nodo della versione 0.37 o precedente interpreta le approvazioni di un desktop registrato o di sessioni registrate come nessuna approvazione, e un gruppo di desktop registrati, o di entrambi, come un gruppo di soli terminali registrati. Per tornare indietro, vedi [Postgres](/docs/self-hosting/postgres/#going-back-from-038-to-037) e [SQLite](/docs/self-hosting/quick-start/#going-back-from-038-to-037).

## Richiedere l’accesso {#ask-for-access}

Nella pagina del dispositivo, **Richiedi l’accesso** chiede l’accesso all’intero dispositivo o a un suo servizio (un host e una porta, come la porta del desktop remoto), oppure a un terminale registrato, a un desktop remoto registrato o a entrambi, per un tempo fino all’approvazione più lunga, con un motivo. Gli approvatori ricevono un’email, se il server può inviare email (la sezione `[smtp]` della configurazione del server, vedi [Email e messaggi 2FA](/docs/self-hosting/2fa-messaging/)), e la richiesta compare nella loro pagina **Richieste di accesso**.

Una sola richiesta aperta alla volta per dispositivo e servizio, al massimo 10 in attesa di decisione e 30 al giorno per persona. Una richiesta su cui nessuno decide entro 24 ore scade. L’host del servizio deve essere un hostname o un indirizzo IP. Scrivi un nome host con caratteri non ASCII nella sua forma punycode (`xn--…`), come compare nel DNS. L’email non contiene il motivo: gli approvatori lo leggono in Procy.

## Approvare o negare {#approve-or-deny}

Gli approvatori aprono la richiesta in Procy nel browser, con l’accesso effettuato, e la approvano o la negano. L’email contiene solo un link alla richiesta; non può approvare nulla da sola, e lo stesso vale per un token API, una password inviata con la richiesta o una sessione `procy login`: per decidere serve sempre qualcuno che abbia effettuato l’accesso al sito web. (Le sessioni precedenti a questa release potrebbero dover accedere di nuovo.) Un approvatore può concedere meno tempo di quello richiesto, può approvare una richiesta per il dispositivo solo come terminale o desktop registrato (e una di sessioni registrate come uno dei due) e può aggiungere un commento visibile a chi ha fatto la richiesta. Nessuno può approvare la propria richiesta.

L’approvazione decorre dal momento in cui viene concessa. Se a quel punto chi l’ha richiesta non è più un utente, o non ha più accesso al dispositivo tramite i propri gruppi, non può essere approvata. Rimuovere qualcuno in seguito termina subito il suo accesso, con o senza approvazione.

## Quando termina {#when-it-ends}

Un’approvazione termina:

- **alla sua ora di fine**: le sessioni e le connessioni `procy connect` aperte con essa si chiudono in quel momento, su qualunque nodo siano in esecuzione. L’ora è gestita dal database, quindi vale anche quando un nodo si riavvia o il suo orologio è leggermente sfasato;
- **quando un approvatore la revoca, o chi l’ha richiesta la termina in anticipo**: le sessioni aperte si chiudono entro mezzo minuto;
- **quando la persona perde l’accesso** in altri modi, come prima;
- **quando l’utente viene eliminato o rinominato, oppure il dispositivo viene eliminato o spostato in un’altra organizzazione**: le relative richieste vengono annullate e le approvazioni terminate, così che un nuovo utente con lo stesso nome, o un dispositivo con lo stesso ID, parta senza alcuna. Inoltre il server cerca ogni minuto richieste e approvazioni di dispositivi che non esistono più, per esempio eliminati mentre un nodo era fermo, e le termina: solo quando il database dice che il dispositivo non esiste, in almeno due controlli a distanza di almeno un minuto. Un controllo che fallisce non termina nulla.

Se il server non riesce a verificare un’approvazione alla sua ora di fine (il database non risponde), la sessione o la connessione si chiude: non viene mantenuta aperta sulla base di un controllo che non sa rispondere.

Un comando o uno script avviato mentre l’approvazione era in corso non viene interrotto; prosegue fino al proprio timeout.

## Quando l’impostazione non può essere letta {#when-the-setting-cant-be-read}

Ogni controllo legge le impostazioni dei gruppi dell’organizzazione. Se il database non risponde:

- se ha letto delle impostazioni dall’avvio del nodo, decide in base alle ultime lette (e lo registra nel log);
- se non ne ha ancora lette, un dispositivo che non appartiene a nessun client group non può richiedere approvazione e viene consentito; per un dispositivo che appartiene a un gruppo, il controllo fallisce come qualsiasi controllo fallito: le sessioni lo ritentano, una richiesta riceve la risposta `503` (`access_request_unknown`) e un tunnel pubblico richiesto dalla configurazione del dispositivo stesso viene saltato e ritentato ogni 30 secondi.

Un nodo che non ha ancora letto nulla non conosce nemmeno i dispositivi trattenuti in un gruppo a cui non corrispondono più: finché il suo database non risponde, un dispositivo di questo tipo, che ora non appartiene a nessun client group, lì viene consentito. Un nodo legge le impostazioni al primo controllo, quindi si tratta solo di un nodo avviato mentre il suo database non era disponibile, e solo per una persona che potesse ancora accedervi.

Ogni minuto il server verifica di nuovo anche ciò che aveva verificato quando l’impostazione è stata attivata (tutti i nodi su questa release, il diritto concesso al ruolo dei dispositivi) e registra un errore ben visibile per ogni organizzazione che ha l’impostazione attiva mentre queste condizioni non sono soddisfatte.

## Registro di audit {#audit-log}

Ogni passaggio compare nel registro di audit sotto `client.access_request`: `create`, `approve`, `deny`, `cancel`, `use` (la prima volta che un’approvazione viene usata), `end` (terminata in anticipo, alla scadenza, o insieme all’utente o al dispositivo) ed `expire` (una richiesta su cui nessuno ha deciso). Ciò che il server fa da solo viene registrato con il nome `(procy-server)`. Le modifiche all’impostazione del gruppo vengono registrate come `update` e `delete`. Un dispositivo che non corrisponde più a un gruppo in cui è trattenuto viene registrato come `hold` e il suo rilascio come `release`, entrambi con l’ID `member:{group_id}/{client_id}`.

## API {#api}

| Metodo e percorso                                                  | Cosa fa                                                                                 |
|--------------------------------------------------------------------|-----------------------------------------------------------------------------------------|
| `GET /api/v1/access-requests/policies`                             | i client group che richiedono approvazione (approvatori e chi l’ha impostata: solo amministratori) |
| `PUT /api/v1/access-requests/policies/{group_id}`                  | attivarla o modificarla (amministratori): `closed_public_tunnels`, `doors_into_devices` |
| `GET /api/v1/access-requests/doors`                                | i tunnel tra dispositivi verso dispositivi che richiedono approvazione (amministratori) |
| `DELETE /api/v1/access-requests/policies/{group_id}`               | disattivarla (amministratori)                                                           |
| `GET /api/v1/access-requests/held`                                 | i dispositivi che non corrispondono più a un gruppo in cui sono trattenuti (amministratori) |
| `POST /api/v1/access-requests/held/{group_id}/{client_id}/release` | rilasciare un dispositivo trattenuto (amministratori); `409` finché corrisponde ancora al gruppo |
| `GET /api/v1/access-requests/devices`                              | i dispositivi visibili a te che richiedono approvazione, e la tua approvazione          |
| `GET /api/v1/access-requests/kinds`                                | i tipi di approvazione che si possono scegliere ora, e perché no                        |
| `GET /api/v1/access-requests?state=pending`                        | le tue richieste e quelle su cui puoi decidere (`pending`, `active`, `all`)             |
| `POST /api/v1/access-requests`                                     | richiedere: `client_id`, facoltativi `service` (`host`, `port`) e `kind`, `reason`, `minutes` |
| `GET /api/v1/access-requests/{id}`                                 | una richiesta                                                                           |
| `POST /api/v1/access-requests/{id}/approve`                        | approvare, con accesso effettuato: facoltativi `minutes`, `comment`, `kind` (solo più restrittivo) |
| `POST /api/v1/access-requests/{id}/deny`                           | negare, con accesso effettuato: facoltativo `comment`                                   |
| `POST /api/v1/access-requests/{id}/end`                            | annullare una richiesta in attesa, o terminare in anticipo un’approvazione in corso     |

Un’azione rifiutata riceve la risposta `403` con il codice di errore `access_request_required`; troppe richieste ricevono la risposta `429`. `kind` è `device` (predefinito), `recorded_terminal`, `recorded_desktop` o `recorded_session` (entrambi). `recorded_terminal_only` di una policy impone le sessioni registrate e il suo `recorded_kind` indica quali (`recorded_terminal` se vuoto); un client che invia solo `recorded_terminal_only` mantiene il tipo. Le registrazioni di un’approvazione sono elencate da `GET /api/v1/recordings?access_request_id={id}`.
