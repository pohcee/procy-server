---
title: "Registrazione di terminali e desktop remoti"
weight: 7
slug: session-recording
source_hash: 0324b151d3d0a12799e6aecde7b8ff4dd20d3be88b44da4dc77071c90bfeef4f
---
{{< toc >}}

Un’organizzazione può registrare i [terminali nel browser](/docs/remote-access/terminal/) e i [desktop remoti nel browser](/docs/remote-access/remote-desktop/) aperti dalle sue persone e riprodurli in seguito: ciò che è stato mostrato sullo schermo, alla velocità con cui è stato mostrato. Ciascuna registrazione è disattivata finché un amministratore non la attiva, e ognuna ha la propria impostazione. Vale per Procy in hosting e per i server in self-hosting. I desktop remoti vengono registrati a partire dal server 0.38.0 (non ancora rilasciato); vedi [desktop remoti](#remote-desktops) più sotto.

Una registrazione mostra lo schermo, non i comandi. È la prova di ciò che un terminale o un desktop ha mostrato, non di tutto ciò che è stato fatto su un dispositivo.

## Cosa viene registrato e cosa no {#what-is-recorded-and-what-is-not}

| Sessione | Registrata |
| --- | --- |
| Terminale nel browser | Sì, quando l’organizzazione attiva la registrazione |
| Terminale nel browser con un’approvazione di [terminale registrato](/docs/remote-access/access-requests/#recorded-terminal-only) | Sempre, anche con la registrazione **Disattivata**: senza registrazione, nessuna sessione |
| Comandi e script eseguiti sui dispositivi, la libreria, le pianificazioni | No |
| Il pannello dei file del terminale (caricamenti, download) | No: il registro di audit elenca ogni file |
| [Unità](/docs/remote-access/drives/) | No |
| [Desktop remoto nel browser](/docs/remote-access/remote-desktop/) (RDP) | Immagini dello schermo, quando l’organizzazione attiva la registrazione dei desktop. Mai tasti, appunti, audio o file |
| Desktop remoto nel browser con un’approvazione di [desktop remoto registrato](/docs/remote-access/access-requests/#recorded-remote-desktop-only) | Sempre, anche con la registrazione dei desktop **Disattivata**: senza registrazione, nessuna sessione |
| VNC, il [proxy RDP](/docs/remote-access/rdp-proxy/), un programma RDP attraverso un tunnel | No |
| [`procy connect`](/docs/remote-access/connecting-with-procy/), `procy rdp`, `procy ssh`, `ssh` attraverso un tunnel | No, e non è possibile |
| [Tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/) | No, e non è possibile |
| Lo script che aggiunge la tua chiave SSH a un dispositivo | No |

Questo vale anche quando la registrazione è **Obbligatoria**: Obbligatoria si applica solo ai terminali nel browser e, per i desktop, solo ai desktop remoti nel browser. Le altre vie d’accesso elencate sopra restano aperte a chi ha il permesso per usarle; la registrazione non le chiude.

Il server Procy gestisce la connessione SSH di un terminale nel browser, quindi vede ciò che il terminale mostra e lo registra lì. La persona nel terminale non può disattivare la registrazione.

Le connessioni tramite `procy connect`, `ssh` e tunnel sono cifrate end-to-end: i server Procy inoltrano questo traffico cifrato e non ne vedono il contenuto, quindi non possono registrarlo.

**La registrazione riguarda lo schermo: output e dimensioni del terminale.** I tasti premuti non vengono registrati come tali, ma tutto ciò che appare sullo schermo sì, compreso ciò che digiti quando la shell lo ripete a video. Una password digitata a un prompt che non la ripete non appare sullo schermo, quindi non viene registrata. Al contrario, una persona può tenere delle cose fuori dallo schermo: disattivare l’eco, inviare l’output altrove o eseguire comandi di cui nasconde l’output. Una registrazione contiene quindi tutto ciò che è stato mostrato, segreti compresi: tratta le registrazioni come dati sensibili. E non dimostra che non sia stato fatto nient’altro.

## Attivarla {#turning-it-on}

**Impostazioni → Organizzazione → Registrazioni** (amministratori), per i terminali:

* **Disattivata**: non viene registrato nulla. È il valore predefinito.
* **Registra quando possibile**: i terminali vengono registrati. Se una registrazione non può avviarsi o non riesce, la sessione prosegue senza registrazione e la persona ne viene informata.
* **Obbligatoria**: senza registrazione, nessuna sessione. Un terminale che non può essere registrato non si avvia, e uno la cui registrazione non riesce o raggiunge il limite di dimensione termina, con "La sessione è terminata perché non è stato possibile registrarla".
* **Conserva le registrazioni per**: dal minimo del server (1 giorno, se il server non ne imposta uno) fino al suo massimo (predefinito 90 giorni). Le registrazioni vengono eliminate trascorso questo tempo dalla loro fine.

Disattivare la registrazione, o accorciare il periodo di conservazione, richiede una conferma e viene annotato come tale nel registro di audit. Un periodo di conservazione accorciato non elimina nulla per 7 giorni: fino ad allora le registrazioni vengono conservate come prima, così che un errore, o una modifica fatta per sbarazzarsi di una registrazione, possa essere notato e annullato.

Le persone lo vedono prima e durante una sessione: mentre si connette, il terminale indica "Questa sessione verrà registrata" e la sua barra mostra **Registrata** finché la registrazione è in corso. Su un server che non registra, o al momento non può farlo, il terminale non indica che verrà registrato.

Ogni modifica dell’impostazione compare nel registro di audit, così come una modalità che il server ripristina dalla propria copia (vedi sotto), da parte di `_system`, a condizione che il registro di audit del server sia attivo (su un server in self-hosting, `enable_audit_log` in `[api]`).

Quando un’organizzazione passa a **Obbligatoria**, i terminali già aperti restano senza registrazione. Le impostazioni mostrano quanti sono aperti e un amministratore può chiuderli. In un cluster il conteggio riguarda il nodo che risponde; chiuderli li chiude su tutti i nodi entro circa 10 secondi, o entro un minuto se la registrazione è stata resa obbligatoria appena prima.

## Desktop remoti {#remote-desktops}

Il server Procy gestisce la connessione di un desktop remoto nel browser (tramite guacd), quindi vede le immagini che il desktop invia al browser e le registra lì. Segue il disegno su un proprio schermo e conserva un’immagine di ciò che è cambiato, al massimo una volta al secondo per impostazione predefinita.

* **Disattivata**: il valore predefinito. **Registra quando possibile** e **Obbligatoria** funzionano come per i terminali, con un’impostazione propria: i desktop possono essere obbligatori mentre i terminali sono disattivati, o viceversa. Le registrazioni di entrambi vengono conservate per lo stesso tempo.
* La persona ne viene informata prima che venga mostrato qualsiasi elemento del desktop ("Questo desktop remoto viene registrato.") e la barra del desktop mostra **Registrata** finché la registrazione è in corso.
* **Obbligatoria**: un desktop che non può essere registrato non si apre. Uno la cui registrazione non riesce, o raggiunge il limite di dimensione, termina subito e non ne viene mostrato nient’altro. Ciò che ha mostrato appena prima, non ancora archiviato, può mancare: di solito alcuni secondi, e più di mezzo minuto se l’archivio è lento.
* **Quando la registrazione non riesce a stare al passo** con il desktop (l’archivio è lento, oppure il desktop disegna più di quanto il server riesca a seguire): un desktop che deve essere registrato viene rallentato fino a ciò che la registrazione riesce a seguire e termina come sopra solo quando la registrazione non fa progressi per 5 secondi. Qualsiasi altro desktop non attende mai: la sua registrazione termina, la persona viene informata che il resto non viene registrato e la registrazione viene conservata come **non riuscita** con il motivo di fine `recording_behind`. Un archivio che non accetta una parte entro 30 secondi termina la registrazione allo stesso modo. Entrambi i casi compaiono nel registro di audit (una voce `failed` della registrazione).
* **Memoria:** un server registra contemporaneamente solo tanti desktop quanti ne consente `desktop_memory_mb` (vedi sotto). Un desktop che non ci sta non viene registrato, oppure non si apre se deve essere registrato; alla persona viene detto di riprovare più tardi.
* Un desktop la cui connessione cade e poi ritorna, anche in un’altra scheda, prosegue nella stessa registrazione.
* Quando un’organizzazione rende **Obbligatoria** la registrazione dei desktop, i desktop già aperti restano senza registrazione. Le impostazioni li elencano insieme ai terminali e **Termina le sessioni** chiude entrambi, su tutti i nodi, come per i terminali.

**Cosa viene registrato:** immagini dello schermo e posizione del puntatore. **Cosa no:** tasti digitati, appunti (in entrambe le direzioni), audio, file e unità, stampa. Ciò che è stato digitato compare solo quando il desktop lo mostra, come con un terminale.

**Cosa può mancare:** qualcosa che resta visibile per meno di un secondo (o meno del tempo tra due immagini) potrebbe non comparire nella registrazione. Le immagini vengono archiviate in parti, ogni 10 secondi. Un server che si ferma senza chiudere una registrazione, come in caso di crash, perde ciò che non aveva ancora archiviato: con un archivio che risponde subito, al massimo gli ultimi 10 secondi e ciò che era ancora in fase di disegno: al massimo 8 secondi e, per un desktop che deve essere registrato e che viene invece rallentato, circa ciò che il server disegna in un secondo e mezzo (circa 2 secondi misurati sotto carico elevato). Con un archivio lento, le parti attendono quella precedente e si può perdere fino a circa un minuto e mezzo.

Per attivare la registrazione dei desktop serve un server in grado di registrarli: desktop remoti attivi, registrazione non disabilitata, un [archivio per le registrazioni dei desktop](#where-desktop-recordings-are-kept) che abbia superato la verifica e, in un cluster, tutti i nodi alla versione 0.38 o successiva che condividono quell’archivio. Fino ad allora l’impostazione spiega perché non può essere attivata. Le sue modifiche compaiono nel registro di audit, come per l’impostazione dei terminali.

**Viene attivato dagli operatori di Procy.** Le registrazioni dei desktop sono conservate nello spazio degli operatori,
perciò su procy.sh, e sugli altri server con [operatori della piattaforma](/docs/self-hosting/multi-tenancy/#operator-enabled-features),
sono gli operatori ad attivarle per ogni organizzazione. Finché non lo fanno, l’impostazione dei desktop resta
**Disattivata** e mostra **Viene attivato dagli operatori di Procy** con **Richiedilo**: un amministratore invia una
richiesta, con un messaggio facoltativo, e gli amministratori ricevono la risposta degli operatori via email. Le
organizzazioni che registravano i desktop prima di questa novità (server 0.45.0) le mantengono attive. Le registrazioni
dei terminali non richiedono gli operatori. Se gli operatori disattivano le registrazioni dei desktop, i desktop che
sono registrati ora restano registrati, ma la loro registrazione si può solo disattivare, e i desktop registrati non si
possono scegliere per nuove [approvazioni](/docs/remote-access/access-requests/). Un server autonomo, o uno senza
operatori, le ha attive per ogni organizzazione.

## Riproduzione {#replaying}

**Audit → Registrazioni** nel menu le elenca, dalla più recente, con il dispositivo, chi lo ha usato e con quale account, quando, la durata e la dimensione. Aprine una per riprodurla: riproduci, metti in pausa, da 1× a 8×, salta le pause lunghe e vai a qualsiasi punto. La riproduzione di un desktop parte dall’immagine completa precedente al punto scelto.

* **Chi può riprodurle:** gli amministratori, tutte le registrazioni. I membri di un gruppo con il permesso `recordings`, le registrazioni dei dispositivi a cui hanno accesso in quel momento; le registrazioni dei dispositivi eliminati, solo gli amministratori. Il permesso è separato da tutti gli altri: poter aprire terminali non consente a nessuno di guardarli.
* **Registrazioni di un’approvazione:** un terminale o un desktop aperto con un’approvazione di terminale o desktop registrato conserva l’ID dell’approvazione. La pagina della richiesta rimanda alle sue registrazioni, per chi può riprodurle (chi ha fatto la richiesta solo con il permesso `recordings`).
* **Chi può eliminarle:** gli amministratori. Una registrazione ancora in corso non può essere eliminata. Di una registrazione di desktop vengono eliminati prima i file, poi la riga; se l’archivio non risponde, scompare subito dall’elenco e i suoi file vengono eliminati in seguito.
* **Registro di audit:** ogni riproduzione dall’inizio e una voce per persona e registrazione entro 30 minuti per le altre parti, ogni eliminazione, le eliminazioni dovute al periodo di conservazione, l’inizio di ogni registrazione e una registrazione di desktop non riuscita prima della fine della sessione. Queste voci vengono scritte solo mentre il registro di audit del server è attivo; su un server in self-hosting, verifica `enable_audit_log` in `[api]` prima di farvi affidamento.
* **Token API:** un token agisce come il suo utente, con i permessi e i dispositivi attuali dell’utente. Un token di sola lettura può riprodurre; per eliminare serve un token di lettura e scrittura.

### Sigillo {#seal}

Quando una registrazione termina, il server la sigilla: chi, quale dispositivo e account, quando, come è terminata, quanti chunk e byte, e un hash concatenato sui suoi chunk, cifrato con la chiave propria della registrazione. La riproduzione mostra **Sigillata** quando la registrazione corrisponde ancora al suo sigillo, e **Incompleta o modificata** quando non corrisponde, per esempio quando una riga o un chunk sono stati modificati o rimossi nel database. Una registrazione il cui server si è fermato prima della fine non ha sigillo e mostra **Non sigillata**. Lo stesso vale per una il cui sigillo è stato rimosso nel database: una sessione terminata normalmente con una registrazione non sigillata merita un controllo.

Il sigillo di una registrazione di desktop copre il suo elenco di parti, con il tag di autenticazione di ciascuna. Durante la riproduzione, ogni parte viene letta dall’archivio, verificata rispetto al suo tag e aperta con la chiave della registrazione; una parte mancante, modificata, troncata o presa da un’altra registrazione o organizzazione non viene mostrata e la riproduzione la segnala, insieme a ciò che la segue fino alla successiva immagine completa.

Il sigillo rivela le modifiche fatte tramite il database. Non ferma chi controlla il server: con la chiave della cassaforte può modificare una registrazione e sigillarla di nuovo. Copia le registrazioni che devono valere come prova in un archivio che gli amministratori del server non possono modificare.

### Chi può leggere le registrazioni su Procy in hosting {#who-can-read-recordings-on-hosted-procy}

Gli amministratori dell’organizzazione e i suoi membri con il permesso `recordings`, come descritto sopra. Gli operatori di Procy non hanno modo di elencare o riprodurre le registrazioni di un’organizzazione nei loro strumenti. Un operatore può rendersi amministratore di un’organizzazione: ciò compare tra i membri dell’organizzazione e nel suo registro di audit, e ogni riproduzione compare nel registro di audit come quella di chiunque altro. Dove le chiavi della cassaforte provengono da un servizio di gestione delle chiavi, come in un cluster configurato in questo modo, il database da solo, o una sua copia, non rivela le registrazioni.

La riproduzione tratta la registrazione come non attendibile: i link al suo interno non vengono aperti, non può scrivere nei tuoi appunti né cambiare il titolo della finestra, e nulla di ciò che digiti viene inviato da nessuna parte.

## Stati {#states}

| Stato | Significato |
| --- | --- |
| in registrazione (`recording`) | La sessione è in corso. |
| completa (`complete`) | Registrata fino alla fine. |
| troncata (`truncated`) | Ha raggiunto il limite di dimensione; il resto manca. |
| non riuscita (`failed`) | Non è stato possibile archiviarla; il resto manca. |
| interrotta (`interrupted`) | Il suo server si è fermato senza chiuderla, per esempio per un crash. Mancano al massimo gli ultimi 5 secondi (10 per un desktop). |

Un server arrestato o aggiornato normalmente chiude prima le proprie registrazioni. In quel momento i terminali aperti si chiudono, come sempre.

## Archiviazione, limiti ed eliminazione {#storage-limits-and-deletion}

Le registrazioni vengono conservate nel database del server stesso: `recordings.db` nella directory dei dati di un server standalone, il database Postgres di un cluster. Qualsiasi nodo di un cluster può riprodurre qualsiasi registrazione. L’output viene compresso e archiviato in chunk fino a 64 KiB, almeno ogni 5 secondi; un chunk contiene al massimo 4 MiB di output, quindi un output che si comprime molto bene produce pochi chunk. L’output del terminale si comprime bene: un’ora di lavoro tipico occupa da 50 a 500 KB e stampare un log di 100 MB circa 15 MB; 64 MB di `yes` occupano 17 chunk e circa 350 KB.

* **Per sessione:** 50 MB archiviati per impostazione predefinita e 1 GB di output prima della compressione. Oltre uno dei due limiti la registrazione viene troncata: con **Obbligatoria** la sessione termina.
* **Per organizzazione:** 1 GB archiviato per impostazione predefinita. Ogni chunk conta mezzo kilobyte in più di quanto archivia, per il costo di una riga. Quando lo spazio è pieno, le sessioni obbligatorie non possono avviarsi e le altre non vengono registrate finché non si eliminano registrazioni o si accorcia il periodo di conservazione.

Su procy.sh i limiti sono 25 MB per sessione e 250 MB per organizzazione.

Le registrazioni dei desktop si contano separatamente dai terminali, con limiti propri: 1 GB per sessione e 10 GB per organizzazione per impostazione predefinita. Ogni parte conta 256 byte in più di quanto archivia. Oltre la metà del suo limite una registrazione di desktop acquisisce al massimo un’immagine ogni 2 secondi, oltre l’80% ogni 5 secondi, così che uno schermo che cambia continuamente raggiunga il limite più tardi. Un’ora di desktop occupa da pochi MB (lavoro d’ufficio) a qualche centinaio di MB (video o scorrimento continuo).

Ogni registrazione è cifrata con una propria chiave (AES-256-GCM), e quella chiave con la chiave della cassaforte dell’organizzazione. Su un server in self-hosting con una cassaforte protetta da passphrase, le registrazioni non possono essere create né riprodotte mentre la cassaforte è bloccata: con **Obbligatoria**, in quel caso i terminali non si avviano.

L’eliminazione di una registrazione, manuale o dovuta al periodo di conservazione, elimina i suoi chunk e la sua chiave (e anche i file di una registrazione di desktop). Un server standalone sovrascrive subito lo spazio che occupavano in `recordings.db`. Postgres lo libera al successivo vacuum, che viene eseguito automaticamente. I backup del database conservano una registrazione finché quei backup non scadono.

Il server conta ciò che ogni organizzazione archivia man mano che le registrazioni vengono scritte ed eliminate, e ogni ora confronta il conteggio con le registrazioni stesse; un’eventuale differenza viene corretta e registrata nel log.

### Un recordings.db danneggiato {#a-damaged-recordingsdb}

Un server standalone il cui `recordings.db` non può essere aperto si avvia comunque, perché fornisce anche l’accesso remoto. In tal caso funziona senza registrazioni: nulla viene registrato o riprodotto, le impostazioni non possono essere modificate, il suo log riporta `RECORDINGS ARE UNAVAILABLE` con il motivo e le impostazioni di registrazione dell’organizzazione mostrano il problema.

I terminali vengono rifiutati solo dove la registrazione non può essere saltata. Il server conserva una copia della modalità di ogni organizzazione, con il momento in cui è stata scelta, accanto al database: `recording-modes.json`, scritto ogni volta che un’impostazione cambia e ogni ora, e ogni minuto finché la sua scrittura non riesce (lo mostrano anche le impostazioni). Con il database illeggibile:

| La copia indica | Terminali |
| --- | --- |
| Obbligatoria | rifiutati |
| Attiva | aperti, non registrati, con un avviso |
| Disattivata, oppure l’organizzazione non vi compare | aperti, come prima |
| niente: la copia manca o è danneggiata | rifiutati, perché la modalità non può essere determinata |

Una copia mancante significa "disattivata" solo quando `recordings.db` non è mai stato usato: non esisteva, è vuoto o non ha mai ricevuto le sue tabelle (la sua creazione non è riuscita, per esempio con il disco pieno). Un server scrive una copia vuota prima di creare `recordings.db` per la prima volta.

Per il ripristino, recupera `recordings.db` da un backup, oppure spostalo altrove per ripartire senza registrazioni, e riavvia il server. Prima di accettare un terminale, il server confronta il database con la copia: per ogni organizzazione vince la modalità scelta per ultima, così né un nuovo database né un backup più vecchio disattivano **Obbligatoria**, e una modifica fatta dopo il backup non viene annullata. Quando non è possibile distinguerle in base al tempo, vince la modalità più restrittiva. Una modalità ripristinata in questo modo compare nel log (`RECORDING MODE RESTORED`) e nel registro di audit.

Ciò da cui la copia non può proteggere: **eliminare entrambi** `recordings.db` e `recording-modes.json`, oppure tornare a una versione del server precedente all’introduzione della registrazione, fa ripartire ogni organizzazione da **Disattivata**. Includi entrambi i file nei tuoi backup e controlla l’impostazione dopo un cambiamento di questo tipo.

## Impostazioni del server {#server-settings}

I server in self-hosting possono modificare i limiti in `rportd.conf`:

```toml
[recordings]
  ## Questo server non registra nulla. Le organizzazioni che richiedono la registrazione qui non ottengono terminali;
  ## le registrazioni create in precedenza possono ancora essere riprodotte ed eliminate.
  #disabled = false
  ## Il massimo che una registrazione archivia, in MiB.
  #max_session_mb = 50
  ## Il massimo di output di una sessione che viene registrato, in MiB, prima della compressione.
  #max_session_output_mb = 1024
  ## Il massimo che tutte le registrazioni di un’organizzazione archiviano, in MiB.
  #max_organization_mb = 1024
  ## Il tempo massimo per cui un’organizzazione può conservare le registrazioni, in giorni.
  #max_retention_days = 3650
  ## Il periodo di conservazione di un’organizzazione che non ne ha scelto uno, in giorni.
  #default_retention_days = 90
  ## Il periodo di conservazione più breve che un’organizzazione può scegliere, in giorni: ciò che le tue regole impongono di conservare.
  #min_retention_days = 1
  ## Immagini di un desktop al secondo, al massimo: da 0.1 a 2.
  #desktop_rate = 1
  ## Il massimo che una registrazione di desktop archivia, in MiB.
  #max_desktop_session_mb = 1024
  ## Il massimo che tutte le registrazioni di desktop di un’organizzazione archiviano, in MiB.
  #max_desktop_organization_mb = 10240
  ## La memoria che tutte le registrazioni di desktop di questo server possono occupare, in MiB. Predefinito: un quarto
  ## della memoria della macchina, almeno 256.
  #desktop_memory_mb = 0
```

### Dove vengono conservate le registrazioni dei desktop {#where-desktop-recordings-are-kept}

Server 0.38.0 e successivi. Le registrazioni dei desktop remoti non vengono conservate nel database: un’ora può occupare centinaia di MB. Ogni parte viene cifrata con la chiave propria della registrazione prima di essere scritta, quindi chi può leggere l’archivio vede solo file cifrati.

```toml
[recordings]
  ## "directory", "gcs" o "none".
  #desktop_store = "directory"
  ## Per "directory": un percorso assoluto.
  #desktop_directory = "/var/lib/rport/desktop-recordings"
  ## Per "gcs": il bucket.
  #desktop_bucket = "<bucket>"
```

* **Una directory** è il valore predefinito su un server standalone: `desktop-recordings` nella directory dei dati. File e directory vengono creati leggibili solo dall’utente del server.
* **Un cluster** (`[storage] backend = "postgres"`) non conserva registrazioni dei desktop se non è impostato un archivio. Con `"directory"`, imposta `desktop_directory` e fornisci a ogni nodo la stessa directory condivisa in quel percorso, per esempio un mount NFS. L’archivio contiene un ID casuale (il file `store-id`), creato dal primo nodo che lo cerca, così da poter individuare un nodo che non condivide la directory.
* **Un bucket Google Cloud Storage** (`"gcs"`): il server usa il service account della macchina stessa e non memorizza alcuna chiave. L’account ha bisogno di `storage.objects.create`, `get`, `list` e `delete` sul bucket, per esempio con il ruolo Storage Object User. Mantieni il bucket privato.

Il server scrive una parte al massimo ogni 10 secondi mentre lo schermo cambia, e più spesso solo quando cambiano più di 2 MiB in 10 secondi: circa 360 scritture per ora registrata, circa 600 durante uno scorrimento continuo, nessuna mentre nulla cambia. In un bucket questo equivale al massimo a qualche decimo di centesimo per ora registrata in operazioni di scrittura. Ogni 6 ore un nodo elenca il contenuto dell’archivio per eliminare i file che nessuna registrazione conta (dopo un giorno) e per completare le eliminazioni interrotte a metà.

Quando un’organizzazione viene eliminata, i file delle sue registrazioni di desktop vengono eliminati prima delle sue righe.

All’avvio il server scrive, legge ed elimina un file di prova nell’archivio. Se l’operazione non riesce, registra un errore che indica cosa non ha funzionato, e i desktop non possono essere registrati su quel server finché il problema non viene risolto e il server riavviato.

La registrazione di un desktop occupa memoria mentre è in corso: fino a circa 100 MiB per 1920x1080 e 315 MiB per 3840x2160, la maggior parte solo mentre arriva un’immagine grande quanto lo schermo. Nelle misurazioni, un desktop a 1920x1080 occupava circa 40 MiB, tre circa 105 MiB e uno a 4096x2160 circa 140 MiB. Il server riserva il massimo per ogni desktop che registra, lo restituisce quando la registrazione termina (anche una che non riesce mentre il suo desktop resta aperto) e non registra più desktop di quanti ne stiano in `desktop_memory_mb`: un server con 2 GB di memoria registra per impostazione predefinita cinque desktop a 1920x1080 contemporaneamente. Uno schermo più grande di 4096x2160 (più di quanto chieda il sito web) non viene registrato.

Ogni minuto, ogni nodo di un cluster scrive nel database l’ID del proprio archivio e lo confronta con gli ID scritti dagli altri nodi attivi. Un nodo che non ne scrive nessuno (appena avviato, il suo archivio non ha superato la verifica, nessun archivio, oppure la versione 0.37) non conta. Quando gli ID differiscono, come nel caso di un nodo aggiunto in seguito con una propria directory, continuano a registrare i nodi che vedono l’archivio visto dalla maggior parte dei nodi; in caso di parità, la scelta cade su un archivio, nello stesso modo su ogni nodo. Gli altri registrano nel log da quali nodi differiscono, non registrano desktop e non ne aprono nessuno che debba essere registrato, finché il problema non viene risolto. Se il database non risponde, un nodo mantiene la sua ultima risposta.

In un cluster, aggiorna tutti i nodi prima di attivare la registrazione: i nodi di una versione meno recente non registrano e non rifiutano terminali o desktop che devono essere registrati. L’impostazione dei desktop non può essere attivata mentre un nodo esegue una release precedente, o mentre un nodo vede un altro archivio. Un nodo che esegue solo il processo dell’API non compare tra i nodi attivi, quindi non può essere confrontato: assegnagli lo stesso archivio. Un terminale resta sul nodo che lo ha aperto; con l’affinità di sessione del load balancer, una connessione caduta ritorna a quel nodo (vedi [il terminale](/docs/remote-access/terminal/)).
