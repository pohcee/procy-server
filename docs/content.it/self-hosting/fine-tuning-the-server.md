---
title: "Ottimizzare il server"
weight: 110
slug: fine-tuning-the-server
source_hash: 60888f6ef91a5fd2b4589ea4af8e5ae5c004f89d62ee0a64155d70fa52eef5b0
---
{{< toc >}}

Impostazioni di un server in self-hosting: quanti client si riconnettono contemporaneamente dopo un riavvio (`max_concurrent_ssh_handshakes`), quanto le sue organizzazioni possono consentire in fatto di [porte pubbliche](#public-ports), i [tunnel tra dispositivi](#tunnels-between-devices) e l’[archiviazione cloud](#cloud-storage).

## Riconnessione dei client {#reconnecting-clients}

Ottimizza un server con molti client in modo che si riconnettano tutti rapidamente dopo un riavvio. L’impostazione è `max_concurrent_ssh_handshakes` nella sezione `[server]` di `rportd.conf`.

### Cosa fa {#what-it-does}

Quando il server torna disponibile dopo un’interruzione, tutti i client provano a riconnettersi nello stesso momento (il cosiddetto "thundering herd"). Ogni connessione inizia con un handshake SSH, che costa tempo di CPU. Se troppi handshake vengono eseguiti contemporaneamente, rallentano tutti, vanno in timeout e ricominciano da capo.

`max_concurrent_ssh_handshakes` limita il numero di handshake eseguiti contemporaneamente; gli altri attendono in coda. Il valore predefinito è la metà del numero di core della CPU (almeno 1). `rportd` registra un avviso se lo imposti oltre il doppio del numero di core.

```text
[server]
  ## Predefinito: la metà del numero di core della CPU.
  #max_concurrent_ssh_handshakes = 4
```

### Domande {#questions}

#### Posso rimuovere il limite? {#can-i-remove-the-limit}

No. Senza un limite, il server si sovraccarica proprio quando ha più bisogno delle sue risorse: durante le riconnessioni di massa.

#### Cosa succede se lo aumento? {#what-happens-if-i-raise-it}

Vengono eseguiti più handshake contemporaneamente. Questo aiuta solo se il server ha CPU sufficiente per completarli prima che i client vadano in timeout. Su una macchina con 2 core lenti, 100 handshake si contendono il tempo di CPU, vanno tutti in timeout e nessun client riesce a connettersi. Su una macchina con 256 core, 100 sarebbe un valore prudente.

#### Cosa succede se lo imposto troppo basso? {#what-happens-if-i-set-it-too-low}

I client si mettono in coda e attendono più a lungo, e le attese lunghe si trasformano in timeout lato client. I client riprovano con un intervallo crescente (fino al loro `max_retry_interval`), quindi ogni timeout ritarda il tentativo successivo e occorre più tempo prima che tutti i client siano di nuovo connessi.

#### Come dovrei regolarlo? {#how-should-i-tune-it}

* **Parti dal valore predefinito.** Di solito il limite è la CPU, e la metà del numero di core ha dato i risultati più stabili.
* **Dimensiona il server** per il picco dopo un’interruzione: CPU, memoria e rete.
* **Misura** l’uso della CPU, la larghezza di banda e il tempo necessario perché tutti i client tornino dopo un riavvio, poi regola a piccoli passi.

### Altri consigli {#further-recommendations}

* **Pianifica le interruzioni.** Mantieni brevi i riavvii ed evita le ore di punta.
* **Monitora** CPU, larghezza di banda e percentuale di connessioni riuscite, soprattutto subito dopo un riavvio.
* **Prova** le ondate di riconnessioni in un ambiente di test prima di modificare il valore in produzione.
* **Distribuisci il carico.** Con [più nodi su Postgres](/docs/self-hosting/postgres/#run-several-nodes) e le chiamate tra peer, un numero qualsiasi di nodi accetta i client e l’impostazione si applica a ciascuno di essi.

## Porte pubbliche {#public-ports}

Ogni organizzazione sceglie se avere porte pubbliche: **Disattivate**, **Con un elenco di IP** o **Aperte a tutti** (vedi [organizzazioni](/docs/hosted/organizations/#public-ports)). Un server con una sola organizzazione, su SQLite, ha la stessa impostazione nella sua pagina Organizzazione. In `rportd.conf` imposti il massimo che un’organizzazione può scegliere e il valore iniziale di una nuova organizzazione:

```toml
[public_ports]
  ## Il massimo che un’organizzazione può scegliere: "open" (predefinito), "list" o "off".
  #max = "open"
  ## Il valore iniziale di una nuova organizzazione: "open" (predefinito), "list" o "off". Al massimo max.
  #new_organizations = "open"
```

* **`max`** limita ciò che un’organizzazione può scegliere. Un’organizzazione ottiene il minore tra la propria scelta e `max`. La sua scelta viene mantenuta, quindi aumentando di nuovo `max` le viene restituita; fino ad allora la pagina Organizzazione indica che il server consente meno e le scelte più alte non possono essere selezionate. Una scelta superiore a `max` viene rifiutata con `ERR_CODE_PUBLIC_PORTS_ABOVE_MAX`.
* **`new_organizations`** è il valore con cui parte un’organizzazione quando viene creata: da `rportd org add`, dalla registrazione o dalla console dell’operatore, e l’organizzazione `default` di un nuovo database SQLite. Per ora è `open`. `rportd` non si avvia con un valore che non conosce, né con `new_organizations` superiore a `max`.
* **L’aggiornamento non cambia nulla.** Ogni organizzazione esistente prima dell’introduzione di questa impostazione risulta Aperte a tutti, su SQLite e su Postgres, finché i suoi amministratori non la modificano.
* **Abbassare `max` chiude ciò che non consente più.** All’avvio, dopo che i suoi dispositivi sono tornati, ogni server chiude i tunnel che l’impostazione della loro organizzazione e `max` non consentono più, con le loro connessioni aperte. I tunnel propri di un dispositivo (`remotes`) e i tunnel che recupera alla riconnessione vengono verificati quando si aprono.

In un cluster, imposta lo stesso `max` su ogni nodo: ogni nodo verifica i tunnel dei dispositivi che gestisce. Una modifica dell’impostazione di un’organizzazione raggiunge ogni nodo entro pochi secondi. Mentre un nodo esegue una release precedente, l’abbassamento dell’impostazione viene rifiutato con `ERR_CODE_PUBLIC_PORTS_NODES_UPDATING` ("Try again when the update is finished."); l’aumento funziona.

Se un nodo non riesce a leggere l’impostazione di un’organizzazione, per esempio mentre Postgres non è disponibile, non apre per essa nuove porte pubbliche (`ERR_CODE_PUBLIC_PORTS_UNKNOWN`) e non chiude quelle aperte. I dispositivi continuano a connettersi.

## Tunnel tra dispositivi {#tunnels-between-devices}

{{< anchor "local-doors" >}}

I [tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/) (beta, dalla versione 0.33.0) consentono a una macchina di una rete di raggiungere un servizio dietro un altro dispositivo. Dalla versione 0.34.0 sono attivi; prima richiedevano `enabled = true`. `rportd.conf` li chiama doors. Per disattivarli, imposta quanto segue e riavvia `rportd`:

```toml
[doors]
  enabled = false
```

Le altre impostazioni sono i loro limiti. Questi sono i valori predefiniti:

```toml
[doors]
  ## Quante connessioni un tunnel può avere aperte contemporaneamente
  #max_connections = 100
  ## Quante nuove connessioni un tunnel accetta al secondo, e in un picco
  #new_per_second = 20
  #burst = 100
  ## Quanti tunnel può avere un dispositivo di ingresso
  #max_per_client = 50
  ## Il tempo massimo per stabilire una connessione
  #setup_timeout = '30s'
```

* Devono essere tutti maggiori di 0. Con `enabled = true` nel file, altrimenti `rportd` non si avvia. Senza di esso, i tunnel tra dispositivi risultano disattivati e il log ne indica il motivo.
* I limiti si applicano a ogni tunnel, non all’intero server.
* Essere attivi non apre nulla di per sé. Un amministratore deve creare ogni tunnel, che deve anche comparire nel `rport.conf` di entrambi i suoi dispositivi.
* I tunnel tra dispositivi non usano porte sul server.
* Quando sono disattivati, il server rifiuta le loro connessioni e l’API `/doors` risponde `404`. I tunnel che hai creato vengono conservati.

In un cluster, usa le stesse impostazioni su ogni nodo.

## Archiviazione cloud {#cloud-storage}

L’[archiviazione cloud](/docs/remote-access/cloud-storage/) (beta, dalla versione 0.44.0) è attiva per impostazione
predefinita. Il contenuto dei file passa direttamente tra i dispositivi e Google; il server conserva le impostazioni,
invia a ogni dispositivo token di breve durata e mostra ciò che i dispositivi segnalano. `rportd.conf` chiama la sezione
`[cloud_storage]`, perché `[storage]` è il luogo in cui il server conserva i propri dati. Per disattivarla, imposta
quanto segue e riavvia `rportd`:

```toml
[cloud_storage]
  enabled = false
```

Le altre impostazioni, con i loro valori predefiniti:

```toml
[cloud_storage]
  ## Quando, al massimo, viene detto a un dispositivo che il suo token scade, così che ne chieda uno nuovo: da 10 minuti a 1 ora
  #token_lifetime = '1h'
  ## Ogni quanto a ogni dispositivo con copie o unità cloud vengono inviate di nuovo le sue impostazioni, con token nuovi.
  ## Deve essere più breve di token_lifetime.
  #push_interval = '30m'
  ## Per quanto tempo viene conservato l’ultimo stato di una copia o unità cloud di cui non si è più saputo nulla
  #status_retention = '720h'
```

* **Disattivata**, l’API `/storage` e `/clients/{id}/storage` risponde `404`, i dispositivi non ricevono nulla e il sito
  nasconde l’archiviazione cloud. Posizioni, copie e unità vengono conservate. I dispositivi della 0.44 fermano tutte le
  loro copie e unità cloud quando si connettono al server riavviato, anche quelle che usano l’accesso a Google del
  dispositivo stesso. Non viene eliminato nulla: i dispositivi conservano gli indici delle copie e le cache delle unità,
  e ripartono quando la si riattiva.
* **Accesso in uscita.** Per le posizioni di archiviazione con una chiave di un account di servizio, il server accede a
  `oauth2.googleapis.com` e limita ogni token presso `sts.googleapis.com`. **Verifica accesso** raggiunge anche
  `storage.googleapis.com`. Tutto su TCP 443; il server usa la variabile d’ambiente `HTTPS_PROXY`, se è impostata. Le
  posizioni con l’accesso del dispositivo stesso non ne hanno bisogno.
* **La cassaforte.** Le chiavi sono conservate nella [cassaforte](/docs/automation/vault/) dell’organizzazione. Deve
  essere sbloccata per aggiungere o sostituire una chiave e per creare token.
* **Postgres.** `rportd migrate` aggiunge le tabelle dell’archiviazione cloud (migrazione 2600) e concede al ruolo dei
  dispositivi le due funzioni attraverso cui i processi dei dispositivi registrano ciò che i dispositivi segnalano. Finché
  non vengono concesse, i processi dei dispositivi non conservano alcuno stato e i dispositivi ricevono le loro
  impostazioni solo dai processi API. I nodi della 0.43 accanto alla 0.44 non richiedono nulla, e la 0.43 funziona sul
  database della 0.44 (i dispositivi che si connettono alla 0.43 fermano le loro copie e unità cloud, come quando
  l’archiviazione cloud è disattivata). Vedi [Postgres](/docs/self-hosting/postgres/#upgrades).
* **Un cluster.** Usa le stesse impostazioni `[cloud_storage]` su ogni nodo. Solo i processi API, che hanno la
  cassaforte, creano i token; i processi dei dispositivi li inoltrano sigillati e non possono leggerli.

I dispositivi richiedono la versione 0.44.0 o successiva del client. I client meno recenti non ricevono nulla di nuovo e
non notano alcuna differenza.
