---
title: "Organizzazioni (multi-tenancy)"
weight: 70
slug: multi-tenancy
source_hash: 9fa2627356a39c75def357ac2b9c26cdcd92dbe91041f7eff08c0301ebce8861
---
{{< toc >}}

Servi più clienti o team separati (organizzazioni) da un’unica installazione di Procy in self-hosting. Su [procy.sh](https://procy.sh) ogni account appartiene già a un’organizzazione, e [organizzazioni e membri](/docs/hosted/organizations/) spiega come gestire la tua; questa pagina è per chi gestisce in proprio un server di questo tipo.

Ci sono due modi:

* **Organizzazioni su Postgres.** Un server (o un [cluster](/docs/self-hosting/postgres/#run-several-nodes)) su Postgres serve molte organizzazioni dietro un unico URL per l’interfaccia e uno per i dispositivi. Gli operatori della piattaforma creano e sospendono le organizzazioni; gli amministratori di ogni organizzazione gestiscono i propri utenti e dispositivi. È ciò che esegue procy.sh.
* **Istanze separate.** Più processi `rportd` isolati su un unico host, ciascuno con la propria configurazione, directory dei dati e porte. È semplice e funziona su SQLite, ma non si condivide nulla: ogni istanza ha il proprio URL, i propri utenti e la propria impronta digitale.

## Istanze separate {#separate-instances}

Salva questo modello systemd come `/etc/systemd/system/rportd@.service` (la `@` è importante):

```text
[Unit]
Description=Procy server instance %i
ConditionFileIsExecutable=/usr/local/bin/rportd

[Service]
ExecStart=/usr/local/bin/rportd -c /etc/rport/instances/rportd.%i.conf
LimitNOFILE=1048576
User=rport
Restart=always
RestartSec=120

[Install]
WantedBy=multi-user.target
```

Metti un file di configurazione per istanza in `/etc/rport/instances/`, ciascuno con la propria `data_dir`, il proprio file di log, il proprio listener per i client e le proprie porte dell’API. Avvia un’istanza con `systemctl enable --now rportd@<name>`.

## Organizzazioni su Postgres {#organizations-on-postgres}

Configura prima l’[archiviazione su Postgres](/docs/self-hosting/postgres/). Su SQLite nulla di tutto questo esiste.

Ogni organizzazione è un tenant: i suoi utenti, dispositivi, job, cassaforte e registro di audit sono tenuti separati dal server e dalla row-level security di Postgres. I dispositivi di tutte le organizzazioni si connettono allo stesso listener per i client. I client auth id sono univoci in tutto il server, quindi l’id con cui un dispositivo accede indica al server la sua organizzazione; la creazione di una credenziale il cui id è usato da un’altra organizzazione non riesce (HTTP 409).

### Operatori della piattaforma {#platform-operators}

Gli operatori della piattaforma gestiscono le organizzazioni. Sono gli amministratori dell’organizzazione riservata `_system`, che viene creata da `rportd migrate`. In `_system` vedono solo il proprio account, gli operatori, il registro di audit di `_system` e la console dell’operatore; non possono vedere dispositivi o dati di altre organizzazioni a meno che non ne entrino a far parte, cosa di cui vengono informati gli amministratori di quell’organizzazione (vedi [Operatori che entrano in un’organizzazione](#operators-joining-an-organization)). Nessun dispositivo può appartenere a `_system`.

Gli operatori accedono solo con il single sign-on, quindi attiva prima [Accedi con Google o Microsoft](/docs/self-hosting/oidc/). Poi aggiungi il primo operatore tramite l’indirizzo email del suo account presso un provider che consente gli operatori (`operators = true`). Un operatore che accede tramite un provider con `operators = false` viene rifiutato con `operator_provider`: imposta `operators = true` su quel provider e riavvia il server.

```shell
rportd org add-admin _system ops@example.com -c /etc/rport/rportd.conf
```

Con `[oidc]` attivo, l’operatore non riceve alcuna password. Apre l’interfaccia, sceglie il pulsante di quel provider (come **Accedi con Google** o **Accedi con Microsoft**) e trova la **Console dell’operatore**: una panoramica, le organizzazioni con i loro membri, dispositivi, utilizzo e attività, le registrazioni e gli inviti in sospeso, le eliminazioni, l’utilizzo e la fatturazione della piattaforma, i server di un cluster e il registro di audit degli operatori.

**Servers** elenca i nodi di un [cluster](/docs/self-hosting/postgres/#run-several-nodes) che gestiscono connessioni di dispositivi: lo stato di ogni nodo in base al suo heartbeat (*live* fino a un minuto, *stale* fino a un giorno, *gone* dopo, comunque elencato in fondo), versione, ruolo, dispositivi online e loro organizzazioni, connessioni e disconnessioni delle ultime 24 ore e il suo traffico di oggi e del periodo. La pagina di un nodo aggiunge un grafico giornaliero, le organizzazioni presenti, i suoi dispositivi e le sue connessioni recenti. Il traffico viene contato per nodo con la [misurazione dell’utilizzo](/docs/self-hosting/payment-provider/) attiva, a partire dalla release che ha introdotto questa vista; il traffico precedente non viene attribuito a un nodo. Un nodo su una release precedente non mostra versione né ruolo finché non viene aggiornato.

Il traffico in uscita, qui e in **Out** della panoramica, è dato dai byte dei tunnel verso gli utenti più i byte dell’API, senza i byte che sono terminati sul server e sono proseguiti come byte dell’API (terminali, desktop e unità sul sito web, `procy connect`): questi contano una volta sola. I server fino alla versione 0.37 non misurano quella parte, quindi i giorni precedenti all’aggiornamento, e il traffico dei nodi 0.37 in un cluster misto, la contano ancora due volte; le cifre già mostrate per quei giorni non cambiano.

**Platform usage** elenca l’utilizzo di ogni organizzazione in un mese: trasferimento, traffico del sito web e dell’API, registrazioni archiviate e un costo stimato in base alle tariffe di `[metering]`, con i tuoi costi mensili fissi a parte. La pagina permette di provare altre tariffe ed esportare le cifre in CSV. Vedi [stime dei costi per gli operatori](/docs/self-hosting/payment-provider/#cost-estimates-for-operators): sono riservate agli operatori.

### Gestire le organizzazioni {#manage-organizations}

Dalla CLI (`--dsn` è il proprietario dello schema o il ruolo dell’applicazione; predefinito `[storage] dsn`):

```shell
rportd org add acme "Acme Corp" --device-limit 50 -c /etc/rport/rportd.conf
rportd org add-admin acme alice@example.com -c /etc/rport/rportd.conf
rportd org list -c /etc/rport/rportd.conf                     # --json per l’output JSON
rportd org set-limit acme 100 -c /etc/rport/rportd.conf       # oppure "unlimited"
rportd org suspend acme -c /etc/rport/rportd.conf
rportd org activate acme -c /etc/rport/rportd.conf
rportd org remove-admin acme alice@example.com -c /etc/rport/rportd.conf
```

* `add-admin` aggiunge un login al gruppo Amministratori dell’organizzazione. Un nuovo login riceve una password generata, stampata una sola volta, che deve essere cambiata al primo accesso, a meno che non debba usare il single sign-on (operatori e organizzazioni che richiedono il single sign-on): in tal caso non ne riceve nessuna. Un login che ha già un account viene invitato e diventa amministratore quando accetta.
* `add-admin --reason "…"` indica un motivo (una riga, al massimo 500 caratteri) che gli amministratori dell’organizzazione vedono nell’email relativa (vedi [Operatori che entrano in un’organizzazione](#operators-joining-an-organization)).
* `remove-admin` rimuove l’appartenenza, con le relative sessioni e i token API, e anche l’account se era la sua ultima organizzazione. L’ultimo amministratore resta, a meno che tu non aggiunga `--force`. L’amministratore rimosso e quelli rimanenti ricevono un’email (vedi [Operatori che entrano in un’organizzazione](#operators-joining-an-organization)).
* Con l’organizzazione `_system`, `add-admin` e `remove-admin` aggiungono e rimuovono operatori: ogni operatore riceve un’email (vedi [Gli operatori vengono informati dei nuovi operatori](#the-operators-are-told-of-new-operators)).
* `suspend` si applica alla richiesta successiva: gli utenti dell’organizzazione non possono accedere, le loro sessioni e i token API smettono di funzionare e i suoi dispositivi vengono rifiutati quando si connettono (quelli connessi restano finché non si riconnettono). `activate` annulla l’operazione.

Le stesse azioni sono disponibili nella console dell’operatore e nell’API degli operatori sotto `/api/v1/operator` (tag *Operator* nel [riferimento dell’API](/docs/api/)). Solo gli operatori possono usarla: le altre organizzazioni ricevono 404, gli altri utenti di `_system` 403. Ogni modifica, dall’API o dalla CLI, viene scritta nel registro di audit di `_system`.

Le viste della console mostrano **solo metadati**: conteggi, utilizzo, nomi, versioni e sistemi operativi dei dispositivi, applicazioni, azioni, utenti e indirizzi del registro di audit. Mai il contenuto dei dispositivi, l’output dei comandi, i file, i valori della cassaforte, gli indirizzi o i tag dei dispositivi, né il corpo delle richieste e delle risposte registrate nell’audit.

### Operatori che entrano in un’organizzazione {#operators-joining-an-organization}

Un operatore che ha bisogno di vedere più dei metadati rende sé stesso (o un altro operatore) membro dell’organizzazione, di solito amministratore: nella console, con `POST /api/v1/operator/organizations/{id}/admins` oppure con `rportd org add-admin`. Un operatore che aggiunge sé stesso entra subito; qualsiasi altro account esistente viene invitato ed entra quando accetta. Come amministratore vede poi tutto nell’organizzazione.

Gli amministratori dell’organizzazione vengono a sapere di ogni modo in cui un operatore ottiene l’accesso ai dati o ai dispositivi dell’organizzazione:

* **Quando:**
  * un operatore entra (subito, o accettando un invito, anche uno inviato da un amministratore dell’organizzazione), un operatore che è membro riceve altri gruppi, oppure un membro dell’organizzazione diventa operatore (entra in `_system`). Qui ogni membro di `_system` conta come operatore;
  * l’API degli operatori o `rportd org add-admin` aggiunge **qualsiasi** login, operatore o meno (un nuovo account o uno esistente), oppure ne invita uno: quando viene creato l’invito e di nuovo quando viene accettato. La creazione di una nuova organizzazione e del suo primo amministratore non viene comunicata a nessuno (prima di loro non c’è nessuno), ma ogni aggiunta successiva viene comunicata agli amministratori presenti;
  * un operatore sposta un dispositivo fuori dall’organizzazione (`POST /api/v1/operator/organizations/{id}/clients/{client_id}/move`, con un `reason` facoltativo): l’email indica il dispositivo e l’organizzazione in cui è finito. Riceve un’email anche l’organizzazione di destinazione, che indica il dispositivo ma non da dove proviene ("un’altra organizzazione");
  * un operatore scarica l’esportazione dell’organizzazione (`GET /api/v1/operator/organizations/{id}/export`, con un `?reason=` facoltativo): l’avviso viene scritto prima che l’esportazione venga consegnata e, senza di esso, non c’è esportazione (né una voce di audit relativa). Le password degli account e le credenziali memorizzate sono escluse da un’esportazione, ma script e impostazioni potrebbero contenere segreti che qualcuno vi ha scritto;
  * `rportd org remove-admin` rimuove un membro: il membro rimosso e gli amministratori rimanenti ricevono un’email (vedi [Amministratori estromessi da un operatore](#administrators-an-operator-pushed-out));
  * un operatore che è membro modifica i membri sul sito web o con l’API dell’organizzazione (una sessione passata a quell’organizzazione, o uno dei suoi token API): aggiungere, invitare, cambiare i gruppi e rimuovere membri contano come per l’API degli operatori. Togliere a qualcuno **Amministratori** fa partire un’email anche a quella persona. Un operatore che lascia l’organizzazione non lo comunica a nessuno (rinuncia all’accesso) e l’operatore che fa una modifica non riceve un’email al riguardo. Un operatore che è anche un normale amministratore della propria organizzazione può fare tutto questo come prima: viene comunicato, non rifiutato. Finché il server non può verificare se l’utente che ha effettuato l’accesso è un operatore (il database non risponde), rifiuta queste modifiche ai membri (`POST /users`, `PUT` e `DELETE /users/{id}`, `POST /organization/members`, `PUT` e `DELETE /user-groups/{name}`, e le modifiche all’accesso descritte sotto) piuttosto che eseguirle senza comunicarle;
  * un operatore che è membro modifica il modo in cui accede **un altro** membro: rinomina il suo login (`PUT /users/{id}`), imposta una nuova password, un secondo fattore o la destinazione dei suoi codici (`PUT /users/{id}`), cambia il suo metodo di accesso, rimuove il suo secondo fattore (`DELETE /users/{id}/totp-secret`), scollega il suo accesso Google, Microsoft o di altro tipo (`DELETE /users/{id}/oidc-identity`), crea, proroga o revoca il token API di un service account (`/users/{id}/tokens`), oppure elimina la sua chiave SSH (`DELETE /users/{id}/ssh-keys/{key_id}`). Il membro riceve un’email insieme agli amministratori; un membro rinominato al vecchio e al nuovo indirizzo. L’email e la voce di audit indicano cosa è cambiato (`login`, `password`, `second_factor`, `second_factor_address`, `sign_in_method`, `identity`, `token`, `ssh_key`), mai la password, il token, la chiave o il codice stessi. Dopo più rinomine l’email va al primo indirizzo, non a quelli intermedi (che potrebbero essere dell’operatore, o di uno sconosciuto per un errore di battitura). Le modifiche all’account dell’operatore stesso non vengono comunicate a nessuno. Contrassegnare una password come scaduta e chiudere le sessioni di qualcuno (`DELETE /users/{id}/sessions`) non vengono comunicati: non danno a nessuno una via d’accesso.
* **Email:** a ogni amministratore che l’organizzazione aveva prima della modifica, tranne il login stesso (per una rimozione o una modifica dell’accesso: anche al membro), il cui login sia un indirizzo email: chi, quando, con quali gruppi (o quale dispositivo verso dove), chi lo ha aggiunto, il motivo se è stato indicato, cosa gli consente di vedere e i link all’elenco dei membri e al registro di audit. I link usano `[signup] public_url`, oppure `[api] base_url`; senza nessuno dei due, l’email nomina invece le pagine. Viene inviata tramite `[smtp]` e compare nel registro delle notifiche dell’organizzazione. Gli avvisi di una stessa modifica (per esempio l’eliminazione di un gruppo con molti membri) partono come un’unica email per destinatario che li elenca tutti.
* **Registro di audit:** una voce `organization.operator_access` (`join`, `add`, `invite`, `update`, `operator`, `export`, `remove` o `sign_in`) nel registro di audit dell’organizzazione stessa, a nome di chi ha fatto la modifica (l’operatore, o il login che ha accettato un invito), con i gruppi, il motivo, chi ha fatto l’invito e a chi è destinata l’email. Viene scritta prima che l’email parta e non indica se è arrivata; lo indica il registro delle notifiche. Uno spostamento ha voci proprie (`client.move`) in entrambe le organizzazioni.
* **Elenco dei membri:** `GET /api/v1/users` contrassegna un membro che è operatore con `"operator": true` e un membro aggiunto dall’API degli operatori con `"added_by_operator": true`; l’interfaccia mostra **Operatore della piattaforma** o **Aggiunto da un operatore**. `"operator_notice": true` indica che un avviso sul membro è stato inviato ad altri amministratori con un indirizzo email; l’interfaccia indica che gli amministratori ricevono un’email solo in quel caso (non per il primo amministratore di una nuova organizzazione, né per i membri precedenti all’introduzione di questi avvisi nel server). Vengono contrassegnati solo i membri dell’organizzazione stessa; non viene mostrato alcun elenco di operatori. Se i contrassegni non possono essere letti, l’elenco arriva senza di essi.

L’avviso viene scritto dal database nella stessa transazione della modifica, quindi ogni via d’accesso (API, console, CLI, inviti, modifiche dei gruppi, spostamenti, rimozioni) ne genera uno (un’esportazione lo scrive prima di essere consegnata), e un operatore che se ne va di nuovo non lo annulla. Se una modifica sia stata fatta dall’API degli operatori si sa solo dalla sua transazione, mai da ciò che si legge in un login o in un invito (gli inviti precedenti all’aggiornamento il cui mittente risulta `operator:…` contano come fatti dall’API degli operatori). Ogni nodo dell’API invia gli avvisi in scadenza ogni pochi secondi; un avviso creato mentre nessun nodo è in esecuzione, o perso a causa di un riavvio, viene inviato quando un nodo torna in esecuzione. L’email parte **almeno una volta**: un nodo che si ferma tra la consegna a `[smtp]` e la registrazione dell’invio può farla partire di nuovo. Un errore che il server di posta ha sicuramente rifiutato (nessuna connessione, un rifiuto temporaneo) viene ritentato, fino a 6 invii in circa 9 ore, contando gli invii andati persi; qualsiasi altro errore viene subito registrato come non riuscito, perché un nuovo invio potrebbe recapitarla due volte. Quando la voce del registro di audit non può essere scritta o il registro delle notifiche non può essere letto, anche questo conta come tentativo, con un errore nel log del server, così ogni avviso arriva a una conclusione. La modifica non attende mai l’email e nulla può disattivare l’email.

Senza un `[smtp]` utilizzabile nessuno riceve email: il server lo registra nel log all’avvio e per ogni avviso, e la risposta all’operatore lo indica (`access_notice.email` = `no_mail`). Un’organizzazione senza un altro amministratore con un login email riceve solo la voce del registro di audit (`no_recipients`). I server standalone non hanno operatori e nulla di tutto questo.

#### Amministratori estromessi da un operatore {#administrators-an-operator-pushed-out}

Un operatore potrebbe rimuovere, declassare o rinominare gli amministratori prima di fare qualcos’altro, così che nessuno che avrebbe da obiettare ne venga a conoscenza. Per questo gli amministratori che un operatore ha rimosso, a cui ha tolto **Amministratori** o che ha rinominato negli ultimi 30 giorni (uno rinominato all’indirizzo che aveva prima della prima rinomina; conta anche uno declassato e poi rinominato) continuano a ricevere gli avvisi dell’organizzazione finché non resta alcun **amministratore indipendente**. Un amministratore indipendente è un amministratore attuale con un login email che non è operatore, che nessun operatore ha mai aggiunto o rinominato e che era già amministratore quando il primo di quegli amministratori è stato estromesso.

Finché resta un amministratore indipendente, quelli estromessi non vengono informati di ciò che segue: un’organizzazione potrebbe chiedere a un operatore di rimuovere un ex dipendente, che non dovrebbe continuare a ricevere le sue email. L’email sulla loro rimozione, declassamento o rinomina va comunque a loro.

Ciò che qualcuno fa mentre ha effettuato l’accesso con un altro account aggiunto da un operatore (per esempio un account amministratore in mano all’operatore) non viene trattato come una modifica dell’operatore: lo è solo l’account dell’operatore stesso. L’aggiunta di quell’account viene comunicata e l’elenco dei membri lo contrassegna come **Aggiunto da un operatore**.

**Durante un aggiornamento.** Finché tutti i nodi non eseguono questa release, gli operatori non dovrebbero spostare dispositivi, scaricare esportazioni o aggiungere o rimuovere amministratori: un nodo su una release precedente che riceve una richiesta di questo tipo non scrive alcun avviso di uno spostamento o di un’esportazione e non contrassegna la modifica come fatta dall’API degli operatori, quindi non viene comunicata. Gli ingressi degli operatori vengono comunicati qualunque nodo li gestisca (quegli avvisi li scrive il database).

**Avvisi rimasti a lungo in sospeso.** I nodi su una release priva di questa funzione non inviano avvisi (il database li scrive comunque). Dopo un downgrade e un nuovo aggiornamento, o con nodi rimasti tutti fermi a lungo, gli avvisi più vecchi di 7 giorni nel momento in cui un nodo li gestisce per la prima volta ricevono ciascuno la propria voce nel registro di audit, ma partono come un’unica email riepilogativa per organizzazione invece che uno per uno, a chi è amministratore in quel momento (e ai membri che quegli avvisi indicano come rimossi).

**Cosa non copre.** Una modifica di ciò che un gruppo esistente può fare (`PUT /user-groups/{name}`: i suoi permessi e le restrizioni sui tunnel o sui comandi) non viene comunicata, anche quando è un operatore ad ampliarlo; compare nel registro di audit come `auth.user.group` `update`. Non vengono comunicate nemmeno le impostazioni di accesso a livello di organizzazione (`PUT /organization/sign-in`), le credenziali di dispositivo (`/clients-auth`) e gli inviti ritirati. Una modifica dell’accesso fatta in più transazioni (come la rimozione delle chiavi SSH senza passphrase prima di scollegare un’identità) può arrivare in più di un’email.

Chi gestisce i server o il database può aggirare questo meccanismo: può modificare direttamente il database, eseguire comandi `rportd` che vi scrivono (`rportd user`, `rportd tenant`) o modificare il codice. Gli avvisi comunicano a un’organizzazione ciò che accade tramite il prodotto, non ciò che fa qualcuno con quel tipo di accesso.

### Gli operatori vengono informati dei nuovi operatori {#the-operators-are-told-of-new-operators}

Ogni operatore della piattaforma riceve un’email quando un operatore viene aggiunto, invitato, rinominato o rimosso, in qualunque modo accada: **Add operator** e **Remove operator** nella console, l’API degli operatori (`POST /api/v1/operator/organizations/_system/admins`, `DELETE /api/v1/operator/organizations/_system/admins/{username}`), l’API degli utenti all’interno di `_system`, l’accettazione di un invito e la riga di comando (`rportd org add-admin` / `remove-admin _system`, `rportd user --tenant _system`). Conta anche assegnare o togliere a un membro di `_system` il gruppo **Amministratori**: solo gli amministratori di `_system` sono operatori. Nulla può disattivarlo.

* **Chi riceve l’email:** ogni operatore tranne quello che ha fatto la modifica; anche l’operatore rimosso. Una modifica fatta dalla riga di comando viene comunicata a ogni operatore, perché non è di nessuno in particolare. Il primo operatore non viene comunicato a nessuno.
* **Una rinomina** (l’API degli utenti all’interno di `_system`, `PUT /users/{id}` con un nuovo `username`) viene comunicata agli altri operatori e a entrambi gli indirizzi, il vecchio e il nuovo. L’account mantiene i propri poteri di operatore con il nuovo login, ma non il collegamento a un account Google o Microsoft: chi possiede il nuovo indirizzo collega il proprio al primo accesso, e l’account del vecchio proprietario non accede più. Un’eventuale password dell’account resta associata a esso. Rinominato e riportato al nome precedente in un’unica richiesta: non viene inviata alcuna email.
* **Una registrazione che si impadronisce dell’account di un operatore.** Un account di cui nessuno ha dimostrato la proprietà (creato da un operatore o dalla riga di comando, e il cui proprietario non ha mai effettuato l’accesso con Google o Microsoft né confermato l’indirizzo) può essere preso da chi si registra con il suo indirizzo. L’appartenenza di un operatore diventa allora un invito che può accettare, e gli operatori ricevono un’email che lo segnala. L’account dell’ultimo operatore non viene mai preso: alla registrazione viene detto che l’indirizzo ha già un account.
* **Non tramite un’importazione:** `rportd postgres import --tenant _system` viene rifiutato; aggiungi gli operatori con `rportd org add-admin _system`.
* **Cosa contiene:** chi, chi lo ha fatto (l’operatore, oppure "the server’s command line" con l’utente di sistema che l’ha eseguita), quando, il motivo se è stato indicato, cosa può fare un operatore (per una rinomina: anche il vecchio login) e come annullare l’operazione, con un link alla pagina **Operatori** (`[signup] public_url`, altrimenti `[api] base_url`). Un invito viene comunicato via email una volta quando viene creato e una volta quando viene accettato; il nuovo invio o la revoca di un invito no.
* **Registro di audit:** una voce `organization.operator_access` (`add`, `invite`, `sign_in` per una rinomina, oppure `remove`) nel registro di audit di `_system`, con il destinatario dell’email, oltre alla voce propria dell’API degli operatori.

Funziona come gli avvisi agli amministratori di un’organizzazione: il database scrive l’avviso nella transazione della modifica, i nodi dell’API lo inviano almeno una volta tramite `[smtp]` (visibile nel registro delle notifiche di `_system`) e, senza un `[smtp]` utilizzabile, nessuno riceve email (il server lo registra nel log e le finestre di dialogo della console non indicano che gli operatori ricevono un’email). I server che inviano email agli operatori riportano la capability `operator_change_emails`.

**Durante un aggiornamento.** I nodi della versione 0.37 accanto a questa release non inviano queste email; i nodi di questa release sì, anche per le modifiche fatte da un nodo 0.37. Una modifica nell’API degli utenti di `_system` su un nodo 0.37 non indica quale operatore l’ha fatta: l’email lo segnala e va a ogni altro operatore. Con soli nodi 0.37 in esecuzione, gli avvisi restano in attesa (e dopo 7 giorni partono come un unico riepilogo).

### Limiti di dispositivi {#device-limits}

Il limite di dispositivi di un’organizzazione è il numero massimo di dispositivi che può avere (illimitato se non impostato). Conta i dispositivi connessi o che sono stati connessi entro `keep_disconnected_clients`, su tutti i nodi. L’elenco dei dispositivi mostra questi e anche i dispositivi di ingresso e di uscita dei tunnel tra dispositivi rimasti offline più a lungo, che non vengono contati. Un dispositivo che l’organizzazione ha già si riconnette sempre; uno nuovo viene rifiutato una volta raggiunto il limite. Un dispositivo di un tunnel rimasto offline più a lungo di `keep_disconnected_clients` conta come nuovo quando si riconnette: al limite viene rifiutato, anche se è un dispositivo di uscita di riserva. Il dispositivo registra nel log `connection refused: the organization's limit of 10 clients is reached` e riprova dopo il suo `max_retry_interval`, ma non prima di un minuto. Con i [piani di fatturazione](/docs/self-hosting/payment-provider/) il limite segue il piano dell’organizzazione.

### Porte pubbliche {#public-ports}

Gli amministratori di ogni organizzazione scelgono se avere [porte pubbliche](/docs/hosted/organizations/#public-ports): Disattivate, Con un elenco di IP o Aperte a tutti. Gli operatori vedono la scelta di ogni organizzazione nella console, ma non possono modificarla. `[public_ports] max` in `rportd.conf` limita ciò che le organizzazioni possono scegliere e `new_organizations` è il valore iniziale di un’organizzazione creata da `rportd org add`, dalla registrazione o dalla console (`open`, a meno che tu non lo modifichi). L’aggiornamento non cambia nulla: le organizzazioni esistenti in precedenza mantengono Aperte a tutti. Un `max` abbassato chiude, al successivo avvio, i tunnel che non consente più. Vedi [porte pubbliche](/docs/self-hosting/fine-tuning-the-server/#public-ports).

### Funzionalità attivate dagli operatori {#operator-enabled-features}

Alcune funzionalità costano a te, l’operatore, per ogni organizzazione: conservi i loro dati nel tuo bucket. Perciò le
attivi per ogni organizzazione, e le organizzazioni possono richiederle. Server 0.45.0 e successivi. Sono due:

| Funzionalità | Che cos’è | Nell’API e in `procy operator` |
| --- | --- | --- |
| **Spazio Procy** | l’[archiviazione condivisa](/docs/remote-access/shared-storage/) nel tuo [bucket dello spazio Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage), con un limite di dimensione per organizzazione | `procy_storage`, `procy-storage` |
| **Registrazioni dei desktop** | le [registrazioni dei desktop remoti](/docs/remote-access/session-recording/#remote-desktops), conservate nel tuo archivio delle registrazioni dei desktop | `desktop_recordings`, `desktop-recordings` |

Funziona così solo un server con operatori della piattaforma (un server Postgres con amministratori in `_system`). Un
server autonomo, o uno senza operatori, ha tutte le funzionalità attive e non propone mai di richiederne una. Le
organizzazioni che registravano i desktop remoti quando il server è stato aggiornato a 0.45 hanno le registrazioni dei
desktop attive; le altre le richiedono. Le registrazioni dei terminali, e le funzionalità che non ti costano per
organizzazione, non richiedono un operatore.

**Attivare o disattivare una funzionalità.** Nella console degli operatori, apri la scheda **Settings**
dell’organizzazione: **Operator-enabled features** ha un interruttore per ciascuna e, per lo spazio Procy, il campo
**Size limit** con **Save limit** (vuoto: il `procy_default_limit` del server) e l’utilizzo di questo mese. Oppure con
[`procy operator`](/docs/api-and-cli/cli/#procy-operator):

```shell
procy operator org show example-org
procy operator org set example-org procy-storage on --limit 50GB
procy operator org set example-org desktop-recordings off
```

Gli amministratori dell’organizzazione ricevono un’email quando attivi o disattivi una funzionalità. Disattivare lo
**spazio Procy** ne blocca subito l’accesso, e la sua cartella viene eliminata dopo 30 giorni. Riattivarlo prima di
allora conserva la cartella se l’archiviazione condivisa dell’organizzazione è ancora attiva nello spazio Procy; una
cartella non viene mai eliminata finché l’organizzazione lo usa. Anche una modifica del solo limite ha effetto subito:
l’organizzazione risulta piena, o non più piena, e i suoi dispositivi vengono avvisati. Un limite è di almeno 1 byte;
nell’API (`limit_bytes`), un valore inferiore viene rifiutato con 400 `invalid`. Se una modifica viene salvata ma
applicarla non riesce (500 `not_applied` nell’API), resta salvata, e le attività orarie dello spazio Procy la
applicano. Disattivare le **registrazioni dei desktop** non ferma la registrazione dei desktop che sono
registrati ora. Gli amministratori dell’organizzazione possono disattivare questa registrazione, ma non cambiarla in
altro modo.

**Richieste.** Dove una funzionalità è disattivata, gli amministratori dell’organizzazione vedono **Viene attivato dagli
operatori di Procy** e **Richiedilo**, con un messaggio facoltativo. Ogni richiesta viene inviata via email agli
operatori, in inglese, ed elencata in **Feature requests** nella console e da `procy operator requests`.
Un’organizzazione ha al massimo una richiesta aperta per funzionalità, e può ritirarla. Attivare la funzionalità la
approva; **Decline** chiede una risposta che gli amministratori ricevono via email:

```shell
procy operator requests
procy operator requests --decline REQUEST-ID --answer "Please use your own bucket for now."
```

Ogni modifica e ogni richiesta è nel registro di audit dell’organizzazione e in quello degli operatori
(`organization.feature` e `operator.organization.feature`). L’utilizzo resta misurato per funzionalità, che tu lo
fatturi o no.

### Membri di più organizzazioni {#members-of-several-organizations}

Un login (di solito un indirizzo email) è un unico **account** con una password, impostazioni di autenticazione a due fattori e collegamenti di single sign-on (al massimo uno per provider), e può essere **membro** di più organizzazioni, con gruppi di utenti propri in ciascuna. Gli amministratori di un’organizzazione sono i membri del suo gruppo Amministratori.

* **Accesso.** Un membro di più organizzazioni ne sceglie una dopo la password (o il single sign-on), prima di un eventuale codice 2FA. L’interfaccia mostra un selettore di organizzazione; il passaggio da una all’altra non richiede un nuovo 2FA.
* **Inviti.** Un amministratore aggiunge un membro nella pagina **Utenti** (API: `POST /api/v1/organization/members`). Un nuovo login ottiene subito un account. Un account esistente riceve un invito in sospeso, che il suo proprietario accetta o rifiuta nella pagina **Inviti**.
* **Rimozione.** La rimozione di un membro chiude le sue sessioni e i suoi token API in questa organizzazione; le altre appartenenze restano.
* **Proprietà.** Per un membro di più organizzazioni, la password, le impostazioni 2FA e il nome di accesso appartengono al suo proprietario: un amministratore può modificare solo i suoi gruppi.
* **I token API** appartengono all’organizzazione in cui sono stati creati. L’autenticazione HTTP di base con una password funziona solo per il login di un’unica organizzazione.

`GET /api/v1/status` riporta `capabilities.organizations: true` sui server Postgres.

### Lingue delle email {#languages-of-the-emails}

Le email ai clienti sono in inglese, tedesco, francese, spagnolo, portoghese brasiliano, giapponese o italiano: registrazione e conferma dell’email, codici di accesso, codici a due fattori, inviti, richieste di accesso, avvisi di fatturazione, avvisi di eliminazione e gli avvisi su ciò che un operatore della piattaforma ha modificato in un’organizzazione.

* **Un membro** le riceve nella lingua scelta nel proprio profilo (`language` nelle sue preferenze: `de`, `pt-BR`, ...; `auto` o nessuna: quella dell’organizzazione).
* **La lingua dell’organizzazione** è la lingua dei membri che non ne hanno scelta una e degli indirizzi che non appartengono a nessun membro, come l’indirizzo di fatturazione. La impostano gli amministratori (API: `GET`/`PUT /api/v1/organization/language`, `{"language": "de"}`, `""` per l’inglese; registrata nell’audit come `organization.language`). Una registrazione in un’altra lingua la rende la lingua della nuova organizzazione. Senza una lingua, inglese.
* **Una registrazione** è nella lingua della pagina di registrazione (o del browser), anche tramite Google o Microsoft.
* Le email con più destinatari partono una volta per lingua.

Le email agli operatori della piattaforma, il registro di audit, i log del server e gli errori dell’API restano in inglese. Un server senza Postgres non ha una lingua dell’organizzazione: i membri che non ne hanno scelta una ricevono l’inglese.

## Registrazione self-service {#self-service-signup}

Con `[signup]` attivo, i visitatori creano la propria organizzazione e ne diventano il primo amministratore. Disattivata per impostazione predefinita; solo Postgres. Disattivarla chiude la registrazione senza toccare le organizzazioni esistenti.

```toml
[signup]
  enabled = true
  public_url = "https://procy.example.com"   # l’interfaccia web a cui puntano i link nelle email
  require_approval = true                    # trattiene le registrazioni verificate per un operatore
  # notify_email = "support@example.com"     # riceve "New signup waiting" quando una registrazione attende l’approvazione
  captcha = "turnstile"                      # oppure "hcaptcha", oppure "" (nessuno)
  captcha_secret_file = "/run/secrets/turnstile"
  captcha_site_key = "0x4AAAA..."            # pubblica, fornita all’interfaccia
  blocked_domains_file = "/etc/rport/disposable-domains.txt"
  # allowed_domains_file = ""                # solo questi domini (server privati)
  # check_mx = false                         # rifiuta i domini senza server di posta
  max_per_ip_per_day = 3                     # un valore negativo disattiva un limite
  max_per_domain_per_day = 10
  max_per_email_per_day = 3
  # unlimited_domains = [...]               # nessun limite per dominio (predefinito: i grandi provider di posta condivisi)
  # token_ttl = "24h"                        # per quanto tempo è valido un link di verifica
  # deletion_hold = "720h"                   # per quanto tempo un’organizzazione eliminata resta sospesa
  # mail = "smtp"                            # "log": registra solo le email e i link nel log (sviluppo)
  # email_notice = "Preview: features and plans may change."  # aggiunto a ogni email di registrazione
```

Le email passano per [`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp).

Come funziona una registrazione:

1. Il visitatore inserisce un indirizzo email e il nome di un’organizzazione. Vengono verificati il captcha, gli elenchi di domini e i limiti giornalieri (contati nel database, quindi validi su tutti i nodi), poi viene inviato per email un link monouso. La risposta è la stessa qualunque sia l’indirizzo, così il modulo non rivela chi ha un account. Un link che il server di posta per il momento non ha accettato non conta ai fini del limite per indirizzo email, solo per quelli per indirizzo IP e per dominio.
2. Il visitatore apre il link e sceglie una password. L’organizzazione viene creata con un id ricavato dal suo nome e da un suffisso casuale (`acme-corp-x7k2m9`) e il visitatore ne diventa amministratore. Con la [fatturazione](/docs/self-hosting/payment-provider/) attiva, parte con la prova del file dei piani, oppure con il piano gratuito.
3. Con `require_approval`, la registrazione attende invece nella coda **Signups** degli operatori. La coda mostra come è stata dimostrata l’email, se il suo dominio ha un server di posta, se si tratta di un provider di posta gratuito e le registrazioni o i rifiuti precedenti per la stessa email o lo stesso dominio. L’approvazione invia un’email di benvenuto; il rifiuto invia il motivo indicato dall’operatore, se presente.

Con [`[oidc]`](/docs/self-hosting/oidc/) attivo, la pagina di registrazione offre anche un pulsante per ogni provider, come **Continua con Google** e **Continua con Microsoft**: l’email garantita dal provider sostituisce il link inviato per email (per Google, solo indirizzi Gmail e Google Workspace; per Microsoft, un dominio verificato dal tenant) e l’account accede con il single sign-on e non ha password. La coda delle registrazioni mostra quale provider ha dimostrato l’email.

Ogni passaggio viene scritto nel registro di audit di `_system`. Le registrazioni scadono dopo `token_ttl`; quelle verificate in attesa di approvazione dopo 30 giorni.

**Conferma dell’email.** La registrazione conferma l’email dell’account. Gli account creati da un amministratore invitando un nuovo login partono non confermati, e i membri confermano il proprio indirizzo dal profilo. Finché `[signup]` è attivo, un account non confermato non può essere invitato in altre organizzazioni né accettare inviti, e una registrazione con il suo indirizzo se ne impadronisce: dimostrare di possedere la casella di posta è il titolo più forte su un login email.

### Lasciare Procy {#leaving}

Gli amministratori di un’organizzazione possono, nella pagina **Organizzazione** o tramite l’API:

* **Esportare** la configurazione in JSON (`GET /api/v1/organization/export`): utenti e gruppi, client e client group, profili dei dispositivi, tunnel salvati, pianificazioni e voci della libreria. Niente password, segreti TOTP, token API, credenziali dei client, accessi salvati per i dispositivi o valori della cassaforte.
* **Eliminare** l’organizzazione (`POST /api/v1/organization/deletion`). Viene sospesa subito, i suoi amministratori ricevono un’email con un link per annullare e, trascorso `deletion_hold`, viene eliminata con tutti i suoi dati; la sua chiave della cassaforte viene distrutta e il suo id non viene mai più assegnato. Un operatore che riattiva l’organizzazione durante il periodo di attesa annulla l’eliminazione. Gli operatori possono avviare, annullare o accelerare le eliminazioni nella console.
