---
title: "Accesso con Google o Microsoft (OpenID Connect, SSO)"
weight: 80
slug: oidc
source_hash: 0e0834ba8f099234cbc1e8a3bc814708c981f5924f4fad7a6811f3a94473bd6b
---
{{< toc >}}

Permetti agli utenti di un server self-hosted di accedere con Google, Microsoft (account aziendali e dell’istituto di
istruzione di Microsoft Entra ID) o un altro provider OpenID Connect, invece di una password o accanto a essa. Su
[procy.sh](https://procy.sh) l’accesso con Google e Microsoft è già attivo. Con `[oidc]` abilitato, la pagina di accesso
mostra un pulsante per ogni provider, come **Accedi con Google** e **Accedi con Microsoft**, accanto al modulo della
password. Il server non vede mai una password di Google o di Microsoft: è il provider a far accedere l’utente, e il
server verifica l’ID token che riceve in risposta.

Un server, e una stessa organizzazione, può avere contemporaneamente membri di tutti i provider: Alice accede con
Google, Bob con Microsoft, e la stessa persona può usarli entrambi per lo stesso nome di accesso.

## Come vengono abbinati gli account {#how-accounts-are-matched}

Ogni provider funziona allo stesso modo: l’indirizzo email dell’account del provider viene abbinato a un nome di accesso
esistente su questo server, perché il provider garantisce l’indirizzo oppure perché un codice inviato a quell’indirizzo
lo conferma.

* **Un accesso non crea mai un account.** Accede a un nome di accesso esistente il cui nome utente è l’indirizzo email
  dell’account. Gli indirizzi vengono confrontati solo in minuscolo ASCII; un indirizzo con qualsiasi altro carattere
  (una lettera simile, come il simbolo del kelvin al posto della K) non corrisponde ad alcun nome di accesso. Gli
  utenti continuano a provenire da un amministratore, da un invito o dalla
  [registrazione self-service](/docs/self-hosting/multi-tenancy/#self-service-signup), dove gli account Google e
  Microsoft si registrano allo stesso modo. Aggiungere un membro non indica mai quale provider userà.
* **Il provider garantisce l’indirizzo**, ciascuno a modo suo:
  * **Google:** solo gli indirizzi gestiti da Google: account Gmail e Google Workspace. Un account Google consumer
    registrato con un altro indirizzo (che il titolare potrebbe non controllare più) viene rifiutato
    (`unmanaged_email`), e così pure uno non verificato (`email_unverified`). Google non riceve mai un codice.
  * **Microsoft:** solo un **membro** del tenant del token (`acct` 0, e nessun `idp` che nomini un altro issuer) il
    cui tenant ha verificato il dominio dell’indirizzo (`xms_edov` true). Con `tenant` impostato, anche l’indirizzo di
    un membro in un dominio presente negli `allowed_domains` di quel provider. Mai l’indirizzo di un ospite (`acct` 1):
    per un ospite, `xms_edov` dice solo come l’ospite ha effettuato l’accesso nel proprio tenant, e l’amministratore
    del tenant che lo ha invitato può impostare qualsiasi indirizzo su un ospite. Gli account Microsoft personali
    (outlook.com, hotmail.com) vengono rifiutati (`personal_account`).
  * **Un altro provider:** quando il suo ID token indica `email_verified`.
* **Altrimenti un codice conferma l’indirizzo.** Vedi [sotto](#when-the-provider-doesnt-vouch-for-the-address). Un
  account Microsoft senza indirizzo email digita il proprio indirizzo di lavoro, che viene poi confermato allo stesso
  modo.
* **Il primo accesso vincola l’account del provider** al nome di accesso: per Google issuer e subject; per Microsoft
  il tenant e l’object id dell’utente (mai l’email o l’UPN). In seguito il nome di accesso viene trovato tramite il
  vincolo, anche se l’email cambia, senza codice, e un altro account dello stesso provider che rivendichi in seguito
  l’indirizzo viene rifiutato (`account_mismatch`), anche se è l’account della stessa persona in un altro tenant
  Microsoft e anche dopo un codice. Un nome di accesso ha al massimo un vincolo per provider, quindi un account Google e
  un account Microsoft. La politica di accesso dell’organizzazione viene verificata prima di creare qualsiasi vincolo,
  così un accesso rifiutato non collega nulla.
* **Un indirizzo collega un nome di accesso solo finché questo non ha un vincolo di un altro provider configurato.**
  Chi accede con Google e poi prova Microsoft riceve `other_provider` ("Sign in with Google, then add your Microsoft
  account under Ways to sign in in your profile"), mostrato solo dopo che l’indirizzo è stato garantito o confermato.
  Il secondo account si collega dal profilo ([sotto](#connect-another-provider)); gli indirizzi non devono
  necessariamente coincidere.
* **I vincoli di un provider non più configurato non chiudono fuori nessuno, ma non aprono nemmeno l’account.** Quando
  gli unici vincoli di un nome di accesso sono di provider rimossi da `[oidc]` (per esempio un provider generico
  sostituito da un altro issuer), un accesso tramite un provider configurato lo collega in base all’indirizzo solo dopo
  un **codice inviato all’indirizzo**, qualunque sia il provider e qualunque cosa garantisca; il nuovo collegamento
  viene notificato per email all’account e registrato nell’audit. Senza `[smtp]` un accesso del genere viene rifiutato
  (`email_confirmation_unavailable`); la persona accede con la sua password, oppure un amministratore rimuove i vecchi
  vincoli (vedi sotto). Rimuovere un provider per breve tempo non permette quindi mai a un altro di prendersi i suoi
  account con la sola email.
* **Un’eccezione mantiene funzionante una configurazione invariata:** i vincoli scritti dalla release precedente
  all’introduzione di più provider (non hanno un gruppo di issuer), per esempio di un issuer sostituito all’epoca. Il
  **provider legacy** (vedi sotto) collega un nome di accesso di questo tipo in base all’indirizzo senza codice, come
  faceva quella release, quando garantisce l’indirizzo secondo le regole di quella release (un’email verificata; per
  Google, un indirizzo Gmail o Workspace), e solo quando **tutti** i vecchi vincoli del nome di accesso sono di quel
  tipo. Il collegamento viene registrato nell’audit e, quando il server può inviare email, notificato all’account. Un
  altro provider, o un vincolo scritto da questa release (anche di un provider rimosso nel frattempo), richiede comunque
  il codice.
* **L’issuer di Google è lo stesso con o senza `https://`**: gli ID token di Google possono chiamarlo
  `accounts.google.com`, e le release precedenti lo vincolavano così come compariva nel token. Questi vincoli si
  riferiscono allo stesso account Google.
* **Rimuovere i vecchi vincoli su un server che non può inviare email:** un amministratore apre il membro nella pagina
  **Utenti** e rimuove i suoi account di accesso, oppure chiama `GET /api/v1/users/{user}/oidc-identities` per vederli
  e `DELETE /api/v1/users/{user}/oidc-identity` (tutti i vincoli; con `?provider=<id>` quello di un provider
  configurato). I vincoli di un provider non più configurato si rimuovono solo con la chiamata senza `provider`. Il
  successivo accesso collega allora il nome di accesso in base al suo indirizzo, tramite un provider che lo garantisce.
* Un amministratore rimuove un vincolo nella pagina **Utenti**
  (`DELETE /api/v1/users/{user}/oidc-identity?provider=<id>`; senza `provider` tutti i vincoli) quando qualcuno cambia
  account; `GET /api/v1/users/{user}/oidc-identities` li elenca e i membri vedono i propri con
  `GET /api/v1/me/oidc-identities`. Anche rinominare un nome di accesso rimuove i vincoli. Ogni nuovo vincolo viene
  scritto nel registro di audit e notificato per email all’account (quando il server può inviare email).
* **Nessun secondo fattore da parte del server.** Il provider impone il proprio (verifica in due passaggi di Google,
  MFA o accesso condizionale di Microsoft Entra), quindi un single sign-on non chiede alcun codice TOTP o 2FA. Per
  richiedere un secondo fattore a ogni membro, imponilo presso il provider.
* Un membro di più organizzazioni riceve lo stesso selettore di organizzazione che dopo una password. La sessione è la
  stessa che si ottiene dopo un accesso con password (token, durata, autorizzazioni) e ricorda il provider
  (`auth_provider` di `GET /api/v1/me`).

## Quando il provider non garantisce l’indirizzo {#when-the-provider-doesnt-vouch-for-the-address}

Un account Microsoft il cui tenant non ha verificato il dominio, un ospite, un account il cui token non contiene `acct`
o `xms_edov`, o un provider generico senza `email_verified`: invece di rifiutare, il server invia un codice
all’indirizzo e la pagina lo chiede. Un account Microsoft che non invia alcun indirizzo chiede prima l’indirizzo di
lavoro della persona (`POST /api/v1/oidc/confirm/email`); un indirizzo digitato non viene mai considerato attendibile
prima che il suo codice torni indietro.

* **È la casella di posta a dimostrare l’indirizzo.** Inserendo il codice, l’account del provider che lo ha richiesto
  può accedere come titolare dell’indirizzo, quindi la pagina (`POST /api/v1/oidc/confirm/info`, dai dati del server,
  mai dall’URL) e l’email nominano entrambe quell’account (il suo nome di accesso e il nome visualizzato così come li ha
  inviati il provider e, per Microsoft, l’id del suo tenant) e lo dicono chiaramente. L’email indica anche l’ora,
  l’indirizzo del client e il browser della richiesta. Chi riceve un codice che non ha chiesto lo ignora: senza il
  codice non cambia nulla.
* Il codice ha 6 cifre, vale per 10 minuti e 5 tentativi, una sola volta e solo nel browser che ha avviato l’accesso
  (`POST /api/v1/oidc/confirm`, con il cookie della conferma). Viene memorizzato come hash. Una pagina del codice valida
  aperta in un altro browser viene rifiutata, ma non viene contata come tentativo per il blocco IP; una inventata sì.
* Al massimo 5 codici all’ora per indirizzo e per account del provider, e 20 per indirizzo del client (un indirizzo
  IPv6 conta per il suo /64), anche per un indirizzo digitato. Ogni conteggio e il relativo nuovo codice sono un unico
  passaggio sotto un lock del database, quindi richieste parallele su qualsiasi numero di nodi non superano mai un
  limite.
* La pagina e l’email sono uguali che l’indirizzo abbia o no un nome di accesso; solo dopo il codice giusto l’accesso
  dice "There is no account for …".
* L’email nomina il server e l’account del provider che lo ha richiesto (per Microsoft, l’id del suo tenant) e dice di
  non comunicare mai il codice ad altri.
* Con il codice giusto, l’accesso o la registrazione proseguono come se il provider avesse garantito l’indirizzo:
  l’identità viene vincolata, quindi gli accessi successivi non richiedono codice. In una registrazione il codice è un
  passaggio della stessa registrazione (il nome dell’organizzazione resta).
* Ogni passaggio compare nel registro di audit (`confirmation_sent`, `confirmation_wrong_code`,
  `confirmation_confirmed`) e funziona tra i nodi di un cluster.
* **Il server deve poter inviare email:** `[smtp]`, oppure il sistema di invio della registrazione. Senza, questi
  accessi vengono rifiutati con `email_confirmation_unavailable` (oppure `email_required` quando Microsoft non ha
  inviato alcun indirizzo); i membri accedono invece con la loro password.

## Collegare un altro provider {#connect-another-provider}

Un membro che accede con un provider ne aggiunge un altro nel suo **Profilo**, in **Metodi di accesso**
(**Aggiungi un account Microsoft**). Ogni account elencato lì apre lo stesso utente, e la riga di quello usato da
questa sessione lo indica. Funziona solo da una sessione con accesso effettuato **sul sito web**: una sessione creata
da un accesso con password (con il suo secondo fattore, quando è richiesto) o da un accesso tramite provider sul sito
web, oppure creata da una sessione di questo tipo cambiando organizzazione. Mai una sessione di `procy login` (nemmeno
una approvata da una sessione del sito web), un token API o una sessione precedente a questa release. La sessione deve
risalire agli ultimi 15 minuti (altrimenti `reauth_required`; accedi di nuovo), e vale solo per quella sessione **e
quel browser**:

1. `POST /api/v1/me/oidc-connect {provider}` imposta un cookie che lega il collegamento a questo browser e restituisce
   l’indirizzo a cui va il browser (`GET /api/v1/oidc/login?connect=…`, valido una volta per 2 minuti e solo con il
   cookie: in qualsiasi altro browser non fa nulla).
2. Il provider fa accedere la persona e rimanda il browser all’interfaccia web con un codice di collegamento.
3. L’interfaccia web mostra l’account del provider ricevuto dal server (`POST /api/v1/me/oidc-connect/pending {code}`)
   e il nome di accesso che aprirà, e chiede **Aggiungere questo metodo di accesso?**; non collega mai nulla da sola.
   Quando l’indirizzo dell’account non coincide con il nome di accesso, la persona conferma prima che entrambi gli
   indirizzi sono suoi.
4. Al clic, `POST /api/v1/me/oidc-connect/finish {code}` vincola quell’account.

Un collegamento avviato da un’altra sessione, un altro account o un altro browser viene rifiutato
(`connect_mismatch`), così un link inviato da qualcun altro non può agganciare il suo account al tuo. L’indirizzo
dell’account del provider non deve necessariamente coincidere con il nome di accesso. L’account riceve un’email al
riguardo e il registro di audit una voce (`connected`). Il log degli accessi (`access_log_file`) omette i valori monouso
di questi indirizzi (`connect`, `code` e `state` del provider).

## Chi può accedere e come {#who-may-sign-in-how}

Su un server standalone (SQLite) ogni utente può usare sia una password sia il single sign-on. Su un server con
`[storage] backend = "postgres"`, ogni membro accede con una **password**, con il **single sign-on** (qualsiasi
provider di `[oidc]`) o in **entrambi** i modi (il valore predefinito). L’impostazione non nomina mai un provider:

* **Gli operatori della piattaforma** (membri di `_system`) accedono solo con il single sign-on, e solo tramite i
  provider con `operators = true` (impostato su ogni provider dell’elenco; vedi [sotto](#configure-the-server)); un
  altro provider riceve `operator_provider`. Un accesso con password viene rifiutato anche quando l’account ha una
  password, e `rportd org add-admin _system <email>` crea operatori senza password.
* **Un’organizzazione può richiedere il single sign-on.** I suoi amministratori lo attivano con l’interruttore
  **Richiedi l’accesso con …** nella pagina **Organizzazione** (API: `PUT /api/v1/organization/sign-in`; operatori:
  `PUT /api/v1/operator/organizations/{id}/sign-in`). Gli accessi con password ricevono allora 403 `oidc_required`, le
  sessioni con password terminano alla loro richiesta successiva (sugli altri nodi entro 15 secondi) e i nuovi membri
  vengono creati senza password. I membri continuano ad accedere con il provider che usano. Un amministratore può
  attivarlo solo mentre ha effettuato l’accesso con il single sign-on (qualsiasi provider), così non può chiudersi
  fuori da solo.
* **Per singolo membro.** Un amministratore imposta il metodo di un membro nella pagina **Utenti** (API: `sign_in` in
  `POST /api/v1/users` e `PUT /api/v1/users/{user}`). I membri modificano il proprio nel loro profilo
  (`PUT /api/v1/me/sign-in`); "solo single sign-on" richiede prima un single sign-on. I valori memorizzati restano
  `both`, `password`, `oidc` e `service`.
* **I token API** non sono password: continuano a funzionare.
* **`procy login`** (la CLI) viene approvato nell’interfaccia web e accede come ha fatto la sessione che lo approva,
  provider compreso.
* **Gli account di servizio** servono per l’automazione (CI, script) nelle organizzazioni che richiedono il single
  sign-on: non accedono mai, quindi non hanno bisogno di un account del provider né di un nome di accesso email. Vedi
  [account di servizio](/docs/api-and-cli/api-authentication/#service-accounts).

La politica si applica solo finché `[oidc]` è abilitato, quindi un’interruzione del provider o un errore di
configurazione si possono correggere disattivando `[oidc]`. Gli account creati senza password non possono comunque
accedere con una: una password vuota non corrisponde mai.

## Creare il client OAuth di Google {#create-the-google-oauth-client}

1. Nella [console di Google Cloud](https://console.cloud.google.com/), scegli un progetto, apri **APIs & Services →
   OAuth consent screen** e configuralo: tipo di utente **External** (oppure **Internal** per consentire solo il tuo
   Workspace), il nome dell’app, un’email di supporto e solo gli scope `openid`, `email` e `profile`.
2. Apri **APIs & Services → Credentials → Create credentials → OAuth client ID**, tipo di applicazione **Web
   application**.
3. In **Authorized redirect URIs** aggiungi esattamente il callback del server:
   `https://<api domain>/api/v1/oidc/callback`. Google non consente caratteri jolly: ogni dominio con cui si raggiunge
   l’API ha bisogno di una propria voce.
4. Salva e copia l’ID client e il secret. Conserva il secret in un file leggibile solo dall’utente con cui gira
   `rportd`, per esempio `/etc/rport/oidc-client-secret` con modalità `0640`, proprietario `root`, gruppo `rport`.

## Creare l’app Microsoft {#create-the-microsoft-app}

L’accesso con Microsoft accetta account aziendali e dell’istituto di istruzione di qualsiasi tenant Microsoft Entra ID
(organizzazioni Microsoft 365), oppure di un solo tenant. Ti serve un account che possa registrare app in un tenant di
tua proprietà; va bene qualsiasi tenant, anche uno gratuito.

1. Apri il [Microsoft Entra admin center](https://entra.microsoft.com/), poi **Entra ID → App registrations → New
   registration**.
2. Assegnale un nome (gli utenti lo vedono quando danno il consenso). In **Supported account types** scegli **Accounts
   in any organizational directory (Any Microsoft Entra ID tenant - Multitenant)**. Per un server di una sola azienda,
   scegli **Accounts in this organizational directory only (Single tenant)** e imposta `tenant` (vedi sotto).
3. In **Redirect URI** scegli la piattaforma **Web** e inserisci esattamente il callback del server:
   `https://<api domain>/api/v1/oidc/callback`. Registra.
4. Da **Overview**, copia l’**Application (client) ID** e, per un solo tenant, il **Directory (tenant) ID**.
5. Aggiungi le claim facoltative del token **ID** (tabella sotto). Quando richiesto, accetta di attivare
   l’autorizzazione `email` di Microsoft Graph.
6. **API permissions** richiede solo le autorizzazioni delegate di Microsoft Graph `openid`, `email` e `profile` (il
   `User.Read` predefinito può restare).
7. Apri **Certificates & secrets → Client secrets → New client secret** e copia il suo **Value** (non il secret ID) in
   un file leggibile solo dall’utente con cui gira `rportd`, per esempio `/etc/rport/oidc-microsoft-secret` con
   modalità `0640`, proprietario `root`, gruppo `rport`. I secret scadono (al massimo dopo 24 mesi): annota la data e
   sostituisci il file prima di allora.

**Claim facoltative.** Situazione a dicembre 2026:

| Claim | A cosa serve qui | Come aggiungerla | Senza |
| --- | --- | --- | --- |
| `email` | l’indirizzo abbinato | **Token configuration → Add optional claim**, tipo **ID** | la persona digita il proprio indirizzo e lo conferma con un codice |
| `acct` | distingue i membri (0) dagli ospiti (1) | allo stesso modo | ogni primo accesso richiede un codice |
| `xms_edov` | il dominio è verificato | in **Manifest** (vedi sotto) | ogni primo accesso richiede un codice, a meno che `tenant` e `allowed_domains` non garantiscano l’indirizzo |
| `idp` | indica l’issuer di provenienza di un ospite | nulla: Microsoft la invia quando differisce dall’issuer | — |

Il portale non elenca più `xms_edov`: apri **Manifest** e aggiungi `{"name": "xms_edov", "essential": false}` a
`optionalClaims.idToken`. Il portale potrebbe avvisare che non è una claim facoltativa valida; la claim viene comunque
inviata.

Il server non usa `upn`, `preferred_username`, `verified_primary_email` né `verified_secondary_email`. Non attivare mai
**`acceptMappedClaims`** nel manifest e non assegnare all’app una policy di mapping delle claim: entrambe permettono a
un amministratore del tenant di riscrivere claim come `email` nei token di cui questo server si fida.

**Approvazione da parte di ogni organizzazione.** Molti tenant non permettono ai propri utenti di dare il consenso ad
app di un editore non verificato, quindi il loro primo accesso termina con `admin_consent_required`. La pagina mostra
allora all’amministratore del tenant un link, `https://<api domain>/api/v1/oidc/admin-consent?provider=microsoft`,
che lo porta su Microsoft per approvare l’app per l’intera organizzazione e lo riporta alla pagina di accesso (con
`&signup=1`, alla pagina di registrazione, dove la persona completa più tardi la registrazione con il nome
dell’organizzazione che aveva inserito). Verificarti come editore (**Branding & properties → Publisher verification**,
che richiede un ID del Microsoft AI Cloud Partner Program) rende l’approvazione meno frequente, ma è facoltativo.

Un cloud nazionale usa la propria authority come `issuer`, per esempio
`https://login.microsoftonline.us/organizations/v2.0`.

## Configurare il server {#configure-the-server}

Elenca una tabella `[[oidc.providers]]` per ogni provider. L’ordine è quello dei pulsanti.

```toml
[oidc]
  enabled = true
  ## L’URI di reindirizzamento registrato presso ogni provider.
  redirect_url = "https://procy.example.com/api/v1/oidc/callback"
  ## L’interfaccia web a cui torna un accesso (la sua pagina /auth/oidc). Predefinito: schema e host di redirect_url.
  #ui_url = "https://procy.example.com"

[[oidc.providers]]
  ## Un id breve: lettere minuscole, cifre e "-". Viene memorizzato con ogni vincolo e sessione: non cambiarlo.
  id = "google"
  ## google, microsoft o generic
  type = "google"
  client_id = "1234-abc.apps.googleusercontent.com"
  ## Il client secret viene letto solo da questo file, mai dalla configurazione stessa.
  client_secret_file = "/etc/rport/oidc-client-secret"
  ## Solo questi domini Google Workspace (claim hd).
  #allowed_domains = ["example.com"]
  ## Gli operatori della piattaforma possono accedere tramite questo provider: obbligatorio, e true per almeno un provider.
  operators = true

[[oidc.providers]]
  id = "microsoft"
  type = "microsoft"
  client_id = "00000000-0000-0000-0000-000000000000"
  client_secret_file = "/etc/rport/oidc-microsoft-secret"
  ## Predefinito: account aziendali e dell’istituto di istruzione di qualsiasi tenant.
  #issuer = "https://login.microsoftonline.com/organizations/v2.0"
  ## Una sola azienda: il suo Directory (tenant) ID.
  #tenant = "11111111-2222-3333-4444-555555555555"
  ## Solo questi domini email. Con tenant, l’indirizzo di un membro in uno di essi conta come garantito.
  #allowed_domains = ["example.com"]
  #button_label = "Sign in with Microsoft"
  operators = true

#[[oidc.providers]]
#  id = "okta"
#  type = "generic"
#  issuer = "https://example.okta.com"
#  client_id = "…"
#  client_secret_file = "/etc/rport/oidc-okta-secret"
#  button_label = "Sign in with Okta"
#  operators = false
```

* **`tenant`** (solo Microsoft) ammette un solo tenant: qualsiasi altro riceve `wrong_tenant`, verificato sia sulla
  claim `tid` sia sull’issuer. Gli indirizzi dei suoi membri in un dominio di `allowed_domains` contano allora come
  garantiti anche senza `xms_edov`, perché è la directory stessa di quell’azienda a garantirli. Gli altri indirizzi,
  gli ospiti (account invitati da altrove) e tutti quando manca la claim `acct` hanno bisogno di `xms_edov` o di un
  codice.
* **`operators`** deve essere impostato su ogni voce `[[oidc.providers]]` e valere true per almeno una, altrimenti il
  server non si avvia. Il log di avvio elenca i provider che gli operatori possono usare. La vecchia forma a provider
  singolo consente gli operatori, come prima.
* **Il provider legacy** è quello usato dalle release precedenti, che avevano un solo provider: le loro sessioni, gli
  accessi in sospeso e le approvazioni di `procy login` non registrano un provider e contano come suoi, e le sue
  sessioni e i suoi codici di accesso mantengono le forme accettate da quelle release. È fisso, mai il primo
  dell’elenco per posizione: il provider della forma a provider singolo, altrimenti quello con `legacy = true` (al
  massimo uno), altrimenti il provider di tipo `google`. Contrassegna il tuo provider precedente con `legacy = true`
  quando non è Google. Senza un provider legacy, le sessioni che non ne nominano uno terminano, ogni sessione ha la
  forma più recente e i nomi di accesso vincolati solo dalle release precedenti richiedono un codice via email; il
  server registra un avviso all’avvio. Riordinare l’elenco non cambia nulla.
* Può esserci un solo provider `microsoft`; un provider generico non può usare l’issuer di Google.

La vecchia forma a provider singolo funziona ancora ed equivale a un solo provider (id `google` quando `issuer` è
quello di Google o non è impostato, altrimenti id `oidc` di tipo generic):

```toml
[oidc]
  enabled = true
  #issuer = "https://accounts.google.com"
  client_id = "1234-abc.apps.googleusercontent.com"
  client_secret_file = "/etc/rport/oidc-client-secret"
  redirect_url = "https://procy.example.com/api/v1/oidc/callback"
  #allowed_domains = ["example.com"]
  #button_label = "Sign in with Google"
```

Per aggiungervi Microsoft, sposta `issuer`, `client_id`, `client_secret_file`, `allowed_domains` e `button_label` in
un `[[oidc.providers]]` con `id = "google"` (oppure `id = "oidc"`, `type = "generic"` e `legacy = true` per un altro
issuer), così i vincoli e le sessioni esistenti mantengono il loro provider. Mescolare le due forme è un errore.

Il server legge i file dei secret all’avvio e si rifiuta di partire quando uno manca o è vuoto. Il documento di
discovery e le chiavi di un provider vengono scaricati al suo primo accesso, quindi il server si avvia anche quando un
provider non è raggiungibile. `redirect_url` e gli issuer devono essere `https` (il semplice `http` solo per
`localhost` e gli indirizzi di loopback).

In un [cluster](/docs/self-hosting/postgres/#run-several-nodes), assegna a ogni processo API le stesse impostazioni
`[oidc]`. Un accesso può partire su un nodo e tornare su un altro: gli accessi in sospeso e i codici sono conservati
nel database. Rimuovere un provider da `[oidc]` blocca le sue sessioni a partire dalla loro richiesta successiva:
vengono rifiutate finché il provider non è configurato. Se lo configuri di nuovo con lo stesso ID prima che scadano,
tornano a funzionare. Per terminarle definitivamente, elimina le sessioni delle persone interessate
(`DELETE /api/v1/users/{user_id}/sessions`).

### Aggiornare e ripristinare un cluster {#upgrading-and-rolling-back-a-cluster}

Per aggiungere un provider, aggiorna prima ogni nodo a una release che conosca `[[oidc.providers]]`, poi l’interfaccia
web, e solo allora modifica la configurazione: un nodo precedente non sa leggere la nuova forma. Finché girano nodi di
entrambe le release, quelli precedenti rifiutano ciò che solo i più recenti devono accettare:

* una sessione di qualsiasi provider tranne quello legacy è firmata con HS384, e i nodi precedenti accettano solo
  HS256: rispondono 401 e l’interfaccia web accede di nuovo sul nodo che raggiunge;
* il suo codice di accesso viene cercato in una forma che i nodi precedenti non trovano, quindi non possono
  trasformarlo in una sessione del loro unico provider;
* un accesso in sospeso di un altro provider che torna su un nodo precedente non supera i controlli (il provider
  sbagliato riscatta il codice).

* tramite https il cookie di accesso è ora `__Host-procy_oidc` (impostato solo da questo host, percorso `/`), mentre le
  release precedenti usavano `procy_oidc`. Un accesso avviato su un nodo precedente si completa comunque su uno più
  recente, che accetta il vecchio cookie solo per questo: un accesso in sospeso o un codice di accesso scritto da un
  nodo precedente (che non nomina alcun provider), mai uno scritto da un nodo più recente, una conferma o un
  collegamento. Uno avviato su un nodo più recente e completato su uno precedente fallisce con "started in another
  browser", e la persona accede di nuovo. Il vecchio cookie può essere abbandonato nella release successiva a questa,
  quando tutti i nodi eseguono questa.

Le sessioni del provider legacy, le sessioni con password e i token API funzionano su tutti i nodi.
**Note sull’aggiornamento:**

* I vincoli di un provider che rimuovi non bloccano più gli altri provider; questi account si collegano tramite email
  solo dopo un codice inviato per email, tranne i vincoli scritti dalle release precedenti, che il provider legacy
  continua a collegare tramite email come prima (vedi [Come vengono abbinati gli account](#how-accounts-are-matched)).
  Senza `[smtp]`, rimuovi i vecchi vincoli come descritto lì.
* Con la forma a elenco, mantieni un provider legacy (`legacy = true` sul tuo provider precedente, a meno che non sia
  Google). Il server registra un avviso all’avvio quando non ce n’è nessuno.
* Un accesso, una conferma e un collegamento hanno ciascuno un proprio cookie (`procy_oidc`, `procy_oidc_confirm`,
  `procy_oidc_connect`, tramite https con `__Host-`), conservato per browser, così una seconda scheda non interrompe
  la prima.

Per tornare indietro:

1. Ripristina su ogni nodo la configurazione a provider singolo (o un elenco con il solo provider legacy) e riavviali:
   le sessioni degli altri provider terminano alla loro richiesta successiva.
2. Installa la release precedente. Rifiuta qualsiasi sessione rimasta di un altro provider (HS384); quelle persone
   accedono di nuovo con il provider legacy o con la loro password.
3. Vincoli, codici e collegamenti restano nel database per il prossimo aggiornamento; la release precedente li ignora.

## Come funziona un accesso {#how-a-sign-in-works}

1. Il pulsante manda il browser a `GET /api/v1/oidc/login?provider=<id>` (senza `provider`, come lo inviano le
   interfacce web precedenti: il primo provider dell’elenco). Il server memorizza un accesso in sospeso (provider,
   state casuale, nonce e verifier PKCE; valido 10 minuti, usato una sola volta), lo lega a questo browser con un
   cookie (tramite https `__Host-procy_oidc`, che nessun altro host, nemmeno un sottodominio fratello, può impostare
   o mascherare; una richiesta con due cookie di questo tipo viene rifiutata) e reindirizza al provider. Il browser
   conserva un unico valore di questo tipo per tutti i suoi accessi (una conferma e un collegamento hanno un proprio
   cookie), così un accesso in una seconda scheda non interrompe il primo.
2. Il provider rimanda il browser a `GET /api/v1/oidc/callback`. Il server verifica il cookie, riscatta il codice con
   il verifier PKCE del provider con cui è iniziato l’accesso (mai quello indicato dalla richiesta) e verifica l’ID
   token: firma, issuer (per Microsoft, l’issuer del tenant del token stesso), audience (l’ID client), scadenza e
   nonce. L’email deve essere verificata come descritto sopra e si applica `allowed_domains`.
3. Quando il provider non garantisce l’indirizzo, il server invia un codice per email e la pagina lo chiede (vedi
   sopra). Altrimenti, e dopo il codice giusto, il server verifica la politica di accesso, vincola l’account e
   reindirizza alla pagina `/auth/oidc` dell’interfaccia con un codice di accesso monouso nel frammento dell’URL
   (valido 5 minuti), oppure con un errore. La pagina scambia il codice con una sessione su
   `POST /api/v1/oidc/token`. Può farlo solo il browser che ha avviato l’accesso (il cookie lo accompagna), così
   nessuno può far accedere qualcun altro al proprio account tramite un link.

**Tieni le altre pagine web lontane da questo nome host.** I cookie non distinguono le porte: una pagina servita sul
nome host del server su un’altra porta, come la pagina web di un dispositivo attraverso un tunnel, riceve i cookie di
collegamento e può impostarne di propri. Con uno di essi potrebbe far accedere un visitatore all’account del
proprietario della pagina (login CSRF); non può impadronirsi di un accesso o di un collegamento, che richiedono anche i
valori monouso visibili solo alle pagine del server stesso. Assegna ai tunnel un altro nome host
(`[server] tunnel_host`).

I single sign-on non riusciti non contano per i blocchi contro i tentativi di indovinare le password; contano contro
l’indirizzo IP solo i codici di accesso inventati inviati a `POST /api/v1/oidc/token`. Ogni accesso, riuscito o no,
viene scritto nel registro di audit (applicazione `auth.oidc`, con l’id del provider); gli errori che non appartengono
ad alcuna organizzazione finiscono nel registro di audit degli operatori della piattaforma.

## Gestire gli operatori {#managing-operators}

```shell
# aggiunge un operatore della piattaforma: senza password; accede tramite un provider per operatori come ops@example.com
rportd org add-admin _system ops@example.com -c /etc/rport/rportd.conf
# ne rimuove uno (sessioni e token API terminano; l’ultimo resta, a meno di --force)
rportd org remove-admin _system ops@example.com -c /etc/rport/rportd.conf
```

Gli operatori possono anche aggiungere e rimuovere operatori nella pagina **Operatori** del sito web, indifferentemente
con un account Google o Microsoft. In qualunque modo avvenga, gli altri operatori (e quello rimosso) ricevono un’email
al riguardo, che indica chi l’ha fatto e come annullarlo; una modifica dalla riga di comando viene notificata per email
a tutti gli operatori. Anche la ridenominazione del nome di accesso di un operatore viene notificata per email, a
entrambi gli indirizzi: la ridenominazione scollega il suo account Google o Microsoft, e chi ha il nuovo indirizzo
collega il proprio al primo accesso. Vedi [gli operatori vengono avvisati dei nuovi
operatori](/docs/self-hosting/multi-tenancy/#the-operators-are-told-of-new-operators).

Vedi [organizzazioni](/docs/self-hosting/multi-tenancy/) per tutto il resto che fanno gli operatori.
