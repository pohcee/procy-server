---
title: "Organizzazioni e membri"
weight: 20
slug: organizations
source_hash: 0c818200273ff2d80a2348410ed3c6b4db64dbf5cac0cba668235725ffd0ec98
---
{{< toc >}}

Su Procy in hosting tutto ciò che gestisci appartiene a un’organizzazione: i suoi dispositivi, utenti, gruppi, tunnel,
pianificazioni, script e la cassaforte. Questa pagina spiega membri, ruoli, inviti, come accedono i membri e se
l’organizzazione ha porte pubbliche. È rivolta agli amministratori delle organizzazioni su procy.sh. Un server
self-hosted con [più tenant](/docs/self-hosting/multi-tenancy/) funziona allo stesso modo.

## Organizzazioni {#organizations}

Un’organizzazione ha un nome e un ID. Scegli il nome al momento della registrazione. L’ID viene generato a partire dal
nome, per esempio `acme-k3x9`, e compare nel selettore di organizzazione. Le organizzazioni sono completamente
separate: un membro di una non vede nulla di un’altra.

Un account (un nome di accesso, di solito il tuo indirizzo email) può appartenere a più organizzazioni. In tal caso
scegli l’organizzazione al momento dell’accesso e puoi cambiarla con il selettore di organizzazione in cima alla
navigazione.

## Membri e ruoli {#members-and-roles}

I membri di un’organizzazione sono elencati in **Impostazioni → Utenti**. Ciò che ogni membro può fare dipende dai suoi
**gruppi di utenti**:

- **Administrators** può fare tutto nell’organizzazione, su ogni dispositivo. I suoi membri gestiscono anche i membri,
  la fatturazione, l’utilizzo e le impostazioni dell’organizzazione.
- Qualsiasi altro gruppo concede solo le autorizzazioni che gli assegni in **Impostazioni → Gruppi di utenti**, sui
  dispositivi che gli consenti di raggiungere.

Il [modello di autorizzazioni](/docs/hosted/permissions-model/) spiega come si combinano gruppi, autorizzazioni e
accesso ai dispositivi. I gruppi di un membro valgono solo per questa organizzazione. In un’altra organizzazione lo
stesso account può avere gruppi diversi.

Per modificare i gruppi di un membro, scegli **Modifica** nel suo menu delle azioni. Per far uscire qualcuno
dall’organizzazione, scegli **Rimuovi dall’organizzazione**. La persona non potrà più accedervi e le sue sessioni e i
suoi token API in quell’organizzazione smettono di funzionare. Se il suo account appartiene ad altre organizzazioni,
resta membro di quelle.

Un membro che appartiene anche a un’altra organizzazione gestisce in autonomia la propria password, le impostazioni
dei due fattori e il nome di accesso. Qui puoi modificare solo i suoi gruppi. L’elenco contrassegna questi membri con
**Anche in altre organizzazioni**.

## Invitare un membro {#invite-a-member}

1. Apri **Impostazioni → Utenti** e scegli **Invita membro**.
2. Inserisci **Email o nome di accesso**. Usa l’indirizzo email con cui la persona accede.
3. Scegli i suoi gruppi di utenti.
4. Scegli **Invita**.

Ciò che succede dopo dipende dal fatto che l’indirizzo abbia già un account Procy:

- **Nuovo indirizzo.** Viene creato un account, che diventa subito membro. Se l’organizzazione
  [richiede il single sign-on](#require-single-sign-on), l’account non ha password: la persona accede con l’account
  Google o Microsoft di quell’indirizzo. Altrimenti la finestra mostra una password monouso. Comunicala in modo
  sicuro. Viene mostrata una sola volta e la persona deve cambiarla al primo accesso. Se va persa, rimuovi il membro e
  invitalo di nuovo.
- **Account esistente.** La persona riceve un invito. Diventa membro quando lo accetta. Fino ad allora l’invito è
  elencato in **Inviti in sospeso** nella pagina Utenti, dove puoi ritirarlo.

Procy invia un’email alla persona quando il nome di accesso è un indirizzo email: un nuovo membro riceve un’email
"You were added to …" che spiega come accedere (mai una password), mentre un account esistente riceve un’email
"Invitation to join …" con un link alla sua pagina Inviti. La finestra indica se l’email è stata inviata; in caso
contrario, avvisa tu stesso la persona.

### Accettare un invito {#accept-an-invitation}

Se un’altra organizzazione ti invita, nel tuo menu utente compare un link **Inviti**. Nella pagina Inviti scegli
**Accetta** o **Rifiuta**. Accettando diventi membro con i gruppi indicati nell’invito. La tua password e le
impostazioni dei due fattori restano invariate. Poi passi alla nuova organizzazione con il selettore di
organizzazione.

Per accettare un invito, l’indirizzo email del tuo account deve essere confermato. Se non lo è, la pagina Inviti e il
tuo **Profilo** mostrano come confermarlo. Anche un accesso con Google o Microsoft lo conferma.

## Come accedono i membri {#how-members-sign-in}

Le organizzazioni create registrandosi su procy.sh richiedono il single sign-on fin dall’inizio (vedi
[sotto](#require-single-sign-on)), quindi i loro membri accedono sempre con Google o Microsoft. Nelle altre
organizzazioni i membri possono accedere con una password, con Google o Microsoft, o in entrambi i modi. Un account
Google o Microsoft viene collegato a un nome di accesso la prima volta che qualcuno accede con esso usando l’indirizzo
email di quel nome di accesso. L’elenco Utenti mostra quali sono collegati, per esempio **Google collegato** o
**Collegato: Google e Microsoft**.

Un nome di accesso può avere un account Google e un account Microsoft: entrambi sono modi per accedere come lo stesso
utente, e funziona l’uno o l’altro. Un membro aggiunge il secondo in **Impostazioni → Profilo → Metodi di accesso**.
Prima di collegare qualsiasi cosa, Procy mostra quale account aggiungerebbe e a quale nome di accesso, e chiede una
conferma quando l’indirizzo dell’account non coincide con il nome di accesso. Non si può aggiungere un account che già
accede come un altro utente.

Ogni membro sceglie come accedere in **Impostazioni → Profilo → Come accedi**: **Password e SSO**, **Solo password**
o **Solo SSO**. "Solo SSO" è disponibile quando è collegato un account Google o Microsoft. Anche gli amministratori
possono impostare il metodo di accesso di un membro quando lo modificano.

Se qualcuno collega l’account sbagliato, scegli **Metodi di accesso** nel menu delle azioni del membro e scollegalo.
Al successivo accesso con quel provider ne viene collegato di nuovo uno. Questo elimina anche le
[chiavi SSH](/docs/remote-access/terminal/#who-can-use-a-key) del membro prive di passphrase, come succede quando si
reimposta la password.

Dopo un accesso con Google o Microsoft, Procy non chiede un proprio codice a due fattori. Questi accessi sono protetti
dal secondo fattore del provider stesso: la verifica in due passaggi di Google o l’autenticazione a più fattori di
Microsoft. Gli amministratori di Google Workspace e di Microsoft 365 possono imporla per la propria organizzazione.

### Richiedere il single sign-on {#require-single-sign-on}

Gli amministratori possono fare dell’accesso con Google e Microsoft l’unico modo per entrare nell’organizzazione. È
l’impostazione consigliata: nessuno ha una password da perdere o da riutilizzare.

1. Apri **Impostazioni → Organizzazione**.
2. In **Accesso**, attiva **Richiedi l’accesso con Google o Microsoft** e conferma.

Da quel momento:

- I membri accedono con l’account Google o Microsoft del loro indirizzo email. Le password non funzionano in questa
  organizzazione.
- Le sessioni con password terminano subito e i membri che hanno solo una password non possono accedere finché non
  usano Google o Microsoft.
- I nuovi membri che inviti non ricevono una password.
- I [token API](/docs/api-and-cli/api-authentication/) continuano a funzionare.

L’impostazione appartiene all’organizzazione. Se un membro appartiene anche a un’altra organizzazione che consente le
password, lì può continuare a usare la sua password.

## Porte pubbliche {#public-ports}

Un [tunnel su porta](/docs/remote-access/managing-tunnels/) è una porta pubblica: chiunque su internet può provare a
connettersi e solo il suo elenco di IP lo tiene fuori. Nessuno nella tua organizzazione ne ha bisogno per usare
`procy` o il sito web: [`procy forward`](/docs/remote-access/connecting-with-procy/), `procy ssh`, `procy rdp`, il
terminale nel browser e il desktop remoto passano tutti attraverso un accesso. In
**Impostazioni → Organizzazione → Porte pubbliche** scegli se la tua organizzazione debba avere porte pubbliche:

| Porte pubbliche | Cosa significa |
| --- | --- |
| **Disattivate** | Nessuna porta pubblica. Le persone si connettono con procy o con il sito web. |
| **Con un elenco di IP** | Ogni tunnel ha bisogno di un elenco di indirizzi, nessuno più ampio di /8 (per IPv6, /32). |
| **Aperte a tutti** | Come prima: un tunnel può essere aperto a qualsiasi indirizzo. |

Tutti i membri vedono l’impostazione. Solo gli amministratori possono modificarla.

**Le organizzazioni che esistevano prima dell’introduzione dell’impostazione mantengono Aperte a tutti** finché un
amministratore non la modifica. Le nuove organizzazioni partono con **Disattivate**: le persone si connettono tramite
un accesso. La pagina web di un dispositivo, come la pagina di amministrazione di un router, si apre con
`procy forward` sul tuo computer, mentre una porta UDP richiede comunque una porta pubblica, quindi in quei casi un
amministratore attiva le porte. Finché le porte sono attive, la pagina suggerisce di disattivarle, e lo segnala quando
nessuno ha aperto una porta pubblica negli ultimi 30 giorni.

L’impostazione copre tutti i modi in cui si apre una porta: il modulo dei tunnel, l’API, `procy tunnel`, i tunnel
salvati, una modifica dell’elenco di IP, i tunnel che un dispositivo apre da sé (i suoi `remotes`) e i tunnel che
riottiene quando si riconnette. Viene verificata sul server che gestisce il dispositivo, subito prima dell’apertura
della porta. Un dispositivo si connette sempre, qualunque sia l’impostazione: vengono esclusi solo i suoi tunnel
rifiutati.

Un elenco di IP consente in base all’indirizzo. Entra chiunque si connetta da un indirizzo consentito. Quando
l’indirizzo NAT del tuo ufficio è in un elenco, lo è anche ogni computer che sta dietro di esso.

**Con le porte disattivate**, al posto del modulo dei tunnel il sito web mostra il comando `procy` che funziona: `procy
ssh NAME` per un terminale su un dispositivo che non è Windows, `procy rdp NAME` per un desktop remoto e per qualsiasi
dispositivo Windows, e `procy forward NAME PORT` per tutto il resto. Senza una porta pubblica l’UDP non è possibile.

### Ridurre le porte pubbliche {#turning-public-ports-down}

Passando da Aperte a tutti a Con un elenco di IP, oppure a Disattivate, viene prima mostrato ciò che cambia:

- i **tunnel aperti che verranno chiusi**, con il dispositivo, la porta, chi li ha aperti e le loro connessioni aperte;
- i **tunnel salvati che non si avvieranno**;
- i **dispositivi i cui tunnel propri** (`remotes`) non si apriranno più;
- le **persone e gli script che hanno aperto porte pubbliche** negli ultimi 30 giorni, così sai chi avvisare.

I gruppi vuoti vengono omessi. Quando confermi, i tunnel non più consentiti si chiudono subito, insieme alle loro
connessioni aperte; l’[attività dei tunnel](/docs/remote-access/tunnel-activity/#why-a-connection-ended) li mostra come
"Chiusa: le porte pubbliche sono state limitate". I tunnel salvati restano, contrassegnati come impossibili da avviare.
Se nel frattempo è cambiato qualcosa mentre l’elenco era aperto, per esempio un nuovo tunnel, Procy scrive "Qualcosa è
cambiato da quando l’hai aperto." e mostra il nuovo elenco da confermare. Aumentare l’impostazione non richiede
conferma e di per sé non apre nulla.

Il registro di audit contiene ogni modifica: applicazione `organization.public_ports`, azione `update`, con
l’impostazione prima e dopo e il numero di tunnel chiusi. Ogni tunnel chiuso ha una propria voce, `client.tunnel`
`delete`, con il motivo `public_ports`.

Su un server self-hosted l’amministratore può consentire meno di Aperte a tutti; le scelte al di sopra vengono
mostrate ma non possono essere selezionate, con "Il tuo server consente al massimo …". Vedi
[porte pubbliche sul tuo server](/docs/self-hosting/fine-tuning-the-server/#public-ports).

Tramite l’API, qualsiasi membro legge l’impostazione con `GET /api/v1/organization/public-ports`. Gli amministratori
vedono cosa chiuderebbe una modifica con `GET /api/v1/organization/public-ports/impact?mode=off` e la applicano con
`PUT /api/v1/organization/public-ports` e `{"mode": "off", "confirm": "<etag>"}`, dove `etag` proviene dall’impatto.
Senza di esso, una modifica che chiude qualcosa riceve come risposta `409` con `ERR_CODE_PUBLIC_PORTS_CONFIRM` e
l’impatto.

## Spostare un dispositivo in un’altra organizzazione {#move-a-device-to-another-organization}

Se appartieni a più organizzazioni, puoi spostare un dispositivo dall’una all’altra, per esempio da
un’organizzazione di test a quella di produzione. Devi essere **amministratore** di entrambe. Apri il dispositivo e
scegli **Sposta in un’organizzazione…**, oppure usa l’azione nell’elenco dei dispositivi, quindi scegli
l’organizzazione di destinazione.

Il dispositivo continua a funzionare senza modifiche sul dispositivo stesso: la sua credenziale si sposta con lui e
si riconnette da solo nell’organizzazione di destinazione. Un dispositivo connesso perde la connessione per un
istante. Si riconnette entro circa mezzo minuto.

Cosa viene spostato:

- il dispositivo, con il suo nome, i tag e i dettagli riportati
- il suo login client (ID client e password)
- i suoi tunnel memorizzati

Cosa resta nella vecchia organizzazione come cronologia:

- risultati di comandi e script, pianificazioni e cronologia dei job
- dati di monitoraggio, attività dei tunnel e cronologia delle connessioni
- l’utilizzo fino allo spostamento e il registro di audit

Le regole di accesso del dispositivo (i gruppi di utenti autorizzati a raggiungerlo) vengono cancellate, perché
nominano i gruppi della vecchia organizzazione. Impostale di nuovo nella destinazione. I gruppi di dispositivi della
vecchia organizzazione non lo includono più. Le sue [credenziali](/docs/remote-access/terminal/#credentials) salvate e
le chiavi host SSH memorizzate vengono eliminate. Aggiungi di nuovo le credenziali nella destinazione.
I registri di audit di entrambe le organizzazioni registrano lo spostamento. Quando a spostare il dispositivo è un
operatore della piattaforma, la voce nell’organizzazione di destinazione non indica da quale organizzazione proviene.

Lo spostamento viene rifiutato quando:

- l’organizzazione di destinazione è sospesa o ha raggiunto il suo limite di dispositivi
- la destinazione ha già un dispositivo con lo stesso ID
- altri dispositivi accedono con la stessa credenziale. Una credenziale si sposta con un solo dispositivo, quindi
  assegna prima al dispositivo una credenziale tutta sua.

Gli operatori della piattaforma possono spostare un dispositivo tra due organizzazioni qualsiasi con l’API degli
operatori.

La chiamata API è `POST /api/v1/clients/{client_id}/move` con `{"organization": "<target id>"}`. Richiede una sessione
di accesso: i token API appartengono a una sola organizzazione e non possono spostare dispositivi.

## Operatori della piattaforma {#platform-operators}

Gli operatori della piattaforma gestiscono il servizio: su procy.sh il team di Procy, su un server self-hosted i suoi
operatori. Senza essere membri della tua organizzazione vedono **solo i metadati**, nella loro console: nome, stato,
numero e limite dei dispositivi, utilizzo, membri con i loro gruppi e metodi di accesso, nomi dei dispositivi,
versioni, sistemi operativi e stato online, inviti in sospeso, e chi ha fatto cosa nel registro di audit, senza i
contenuti. In questo modo non vedono mai i contenuti dei dispositivi, l’output dei comandi, i file, i valori della
cassaforte, gli indirizzi o i tag dei dispositivi. L’unica eccezione è lo
[spazio Procy](/docs/remote-access/shared-storage/#security-and-privacy): i suoi file sono conservati in un bucket gestito
dagli operatori, che possono leggerli. Possono sospendere o riattivare l’organizzazione, impostarne il
limite di dispositivi, richiedere il single sign-on, aggiungere o rimuovere amministratori, spostare un dispositivo in
un’altra organizzazione e scaricare l’esportazione dell’organizzazione (la configurazione senza le password degli
account né le credenziali memorizzate; script e impostazioni possono comunque contenere segreti che qualcuno vi ha
scritto).

Per aiutarti con qualcosa all’interno dell’organizzazione, un operatore deve diventarne membro, di solito come
amministratore. A quel punto vede e può fare tutto ciò che può un amministratore, comprese le registrazioni del
terminale dove sono attive. **Ogni volta che un operatore ottiene accesso ai dati o ai dispositivi della tua
organizzazione, vieni avvisato:**

- quando un operatore entra, accetta un invito (anche uno dei tuoi), ottiene altri gruppi, o uno dei tuoi membri
  diventa operatore;
- quando un operatore aggiunge chiunque alla tua organizzazione, operatore o no, o lo invita: al momento dell’invito e
  di nuovo quando l’invito viene accettato. Solo il primo amministratore di una nuova organizzazione viene aggiunto
  senza avvisare nessuno, perché non c’è ancora nessuno;
- quando un operatore sposta uno dei tuoi dispositivi in un’altra organizzazione, sposta un dispositivo nella tua
  organizzazione (l’email nomina il dispositivo, non la sua provenienza) o scarica l’esportazione della tua
  organizzazione;
- quando un operatore rimuove uno dei tuoi amministratori o gli toglie **Administrators**, anche sul sito web come
  membro della tua organizzazione: anche quell’amministratore riceve l’email;
- quando un operatore che è membro aggiunge, invita o modifica membri sul sito web o con i token API della tua
  organizzazione, come con gli strumenti per operatori. Per un operatore che lascia la tua organizzazione non viene
  inviata alcuna email;
- quando un operatore che è membro cambia il modo in cui uno dei tuoi membri accede: ne rinomina il nome di accesso,
  imposta una nuova password, un secondo fattore o un metodo di accesso, rimuove il suo secondo fattore, scollega il
  suo accesso con Google o Microsoft, crea o revoca il token API di un account di servizio, o elimina la sua chiave
  SSH. Anche quel membro riceve l’email (se rinominato, al primo indirizzo e a quello nuovo), che dice cosa è cambiato
  ma mai la password, il token o la chiave.

**Se un operatore estromette i tuoi amministratori.** Gli amministratori che un operatore ha rimosso, declassato o
rinominato negli ultimi 30 giorni (un amministratore rinominato all’indirizzo che aveva inizialmente) continuano a
ricevere queste email finché non ti resta alcun **amministratore indipendente**: un amministratore attuale con un nome
di accesso email che non è un operatore, che nessun operatore ha mai aggiunto o rinominato e che era già
amministratore quando il primo di loro è stato estromesso. Finché ne hai uno, gli amministratori estromessi ricevono
solo l’email sulla propria rimozione, declassamento o ridenominazione, non ciò che segue, così puoi chiedere a un
operatore di rimuovere un ex dipendente.

Ciò che qualcuno fa mentre ha effettuato l’accesso come un altro account aggiunto da un operatore (per esempio uno che
l’operatore detiene) non viene considerato una modifica dell’operatore. L’aggiunta di quell’account viene notificata
per email e **Impostazioni → Utenti** lo contrassegna con **Aggiunto da un operatore**.

Una modifica di ciò che un gruppo può fare non viene notificata per email, anche quando la fa un operatore; compare nel
registro di audit.

Ogni amministratore che l’organizzazione aveva in precedenza, a parte la persona aggiunta, riceve un’email (una sola
per tutte le notifiche di una stessa modifica): chi, quando, con quali gruppi (o quale dispositivo è andato dove), il
motivo indicato dall’operatore, cosa gli consente di vedere e dove controllare e rimuovere i membri. Il registro di
audit dell’organizzazione lo registra (`organization.operator_access`, oppure `client.move` per uno spostamento) e
**Impostazioni → Utenti** contrassegna i membri come **Operatore della piattaforma** o **Aggiunto da un operatore**
(indica che gli amministratori sono stati avvisati per email solo quando una notifica è stata inviata ad alcuni di
loro).

Succede anche se l’operatore se ne va subito dopo, e gli operatori non possono disattivarlo. Se non te lo aspettavi,
rimuovilo con **Rimuovi dall’organizzazione** e rispondi all’email. L’email viene inviata almeno una volta; non la
ricevi se il server non può inviare email, se la consegna fallisce definitivamente o se la tua organizzazione non ha
alcun amministratore con un nome di accesso email. Il registro di audit contiene comunque la voce (uno spostamento
nelle proprie voci). Mentre il servizio viene aggiornato ci sono alcuni minuti in cui uno spostamento,
un’esportazione o un amministratore aggiunto potrebbero non essere notificati; agli operatori viene chiesto di non
farlo in quei momenti. Come chiunque gestisca i server e il database, gli operatori potrebbero aggirare tutto questo al
di fuori del prodotto; l’email ti dice ciò che succede attraverso il prodotto.

## Esportare la tua organizzazione {#export-your-organization}

In **Impostazioni → Organizzazione**, **Scarica esportazione** ti fornisce la configurazione dell’organizzazione in
JSON: utenti e loro gruppi, gruppi di utenti, dispositivi, gruppi di dispositivi, profili dei dispositivi, tunnel memorizzati, pianificazioni e
la libreria di script.

L’esportazione esclude le password degli account e le credenziali memorizzate: password, segreti a due fattori, token
API, credenziali di dispositivo, chiavi SSH e valori della cassaforte. Script e impostazioni possono comunque contenere
segreti che qualcuno vi ha scritto. Ogni esportazione viene registrata nel registro di audit della piattaforma.

## Eliminare la tua organizzazione {#delete-your-organization}

In **Impostazioni → Organizzazione**, **Elimina questa organizzazione** chiede l’ID dell’organizzazione come conferma.
Poi:

- L’organizzazione viene sospesa subito. Nessuno può accedere e i suoi dispositivi smettono di connettersi.
- La fatturazione si interrompe e l’eventuale abbonamento viene annullato.
- Ogni amministratore con un indirizzo email riceve un link per annullare l’eliminazione entro 30 giorni.
- Dopo 30 giorni tutto viene eliminato definitivamente e la chiave della cassaforte dell’organizzazione viene
  distrutta. L’ID non viene mai più assegnato.
- I file nello [spazio Procy](/docs/remote-access/shared-storage/#when-the-organization-is-deleted) vengono eliminati 30
  giorni dopo. I file nei tuoi bucket Google Cloud Storage non vengono mai eliminati da Procy.

Se vuoi conservare la configurazione, scarica prima un’esportazione. Per annullare, usa il link nell’email prima della
data di eliminazione.
