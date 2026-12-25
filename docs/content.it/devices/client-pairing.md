---
title: "Associare e aggiornare i client"
weight: 20
slug: client-pairing
source_hash: f2f4e567af02b26c57afb9d95002e04dfb62dead36c45e4afc6c975ba4eec33e
---
{{< toc >}}

L’associazione (pairing) installa un client con un comando di una sola riga. Crei un codice di associazione, esegui sul
dispositivo il comando generato e l’installer configura `rport` con l’indirizzo del server, l’impronta e le credenziali
giusti. Lo stesso servizio ti fornisce uno script per aggiornare i client in modo sicuro. Su Procy in hosting
l’associazione è sempre attiva. Su un server self-hosted la attivi in `rportd.conf`. Per i passaggi nell’interfaccia
web, vedi [Aggiungere un dispositivo](/docs/devices/install-and-run-a-client/).

![Associazione: crea un codice nell’interfaccia web, esegui il comando di una riga sul dispositivo, l’installer configura il client Procy e il client si connette](/docs/images/procy-pairing.svg)

## Come funziona l’associazione {#how-pairing-works}

1. L’interfaccia web crea le credenziali del client e le deposita presso il server (`POST /pairing`). Il server
   risponde con un codice di associazione e con i comandi per Linux e Windows.
2. Sul dispositivo, il comando scarica `<server>/pairing/<code>`. Il server restituisce un installer con le
   credenziali, l’URL di connessione e l’impronta del server già incorporati: uno script di shell per `curl` e `wget`,
   PowerShell per `Invoke-WebRequest`.
3. L’installer scarica il pacchetto del client, lo verifica rispetto ai checksum pubblicati, scrive `rport.conf`,
   installa il servizio e lo avvia. Il client si connette.

Su Procy in hosting il server è `https://procy.sh` e i client si connettono a `https://connect.procy.sh`.

### Sicurezza {#security}

- Un codice di associazione dà accesso alle credenziali del client contenute nell’installer. I codici sono composti
  da 20 caratteri casuali, funzionano una sola volta e scadono dopo un’ora (self-hosted: `code_ttl`).
- I codici sono conservati in memoria. Su un server self-hosted, il riavvio di `rportd` invalida tutti i codici aperti.
- I tentativi falliti con un codice sono limitati per indirizzo IP e le risposte non vengono mai messe in cache.
- L’installer rifiuta un pacchetto il cui checksum non corrisponde.

## Attivare l’associazione (self-hosted) {#enable-pairing-self-hosted}

Aggiungi una sezione `[pairing]` a `/etc/rport/rportd.conf`:

```toml
[pairing]
  enabled = true
  ## URL di base pubblico di rportd usato nei comandi. Predefinito: [api] base_url,
  ## e in sua assenza lo schema e l’host di ogni richiesta.
  url = "https://procy.example.com"
  ## Da dove l’installer scarica i pacchetti del client. Obbligatorio.
  downloads_url = "https://procy.example.com/downloads"
  ## Per quanto tempo un codice resta valido. Predefinito 1h.
  #code_ttl = "1h"
  ## Un codice smette di funzionare dopo il primo download. Imposta true per consentirne il riuso fino alla scadenza.
  #allow_code_reuse = false
```

Elenca in `[server] url` gli indirizzi a cui i client devono connettersi. Il primo è quello predefinito
nell’interfaccia web. Gli indirizzi non specificati e di loopback (`0.0.0.0`, `127.0.0.1`, `localhost`) non vengono
mai forniti ai client.

```toml
[server]
  url = ["https://connect.example.com", "http://connect.example.com"]
```

Riavvia il server con `sudo systemctl restart rportd.service`. Servi `rportd` tramite
[HTTPS](/docs/self-hosting/securing-rportd-with-https/), dato che gli installer contengono credenziali.

Con l’associazione attiva, `rportd` serve queste route:

| Route | Accesso | Restituisce |
| --- | --- | --- |
| `POST /pairing` | amministratori dell’API | un codice di associazione e i comandi per Linux e Windows |
| `GET /pairing/<code>` | chiunque abbia il codice | l’installer |
| `GET /pairing/update` | chiunque | lo script di aggiornamento del client |

L’[API di stato](/docs/api/) riporta `<url>/pairing` come `pairing_url`, così l’interfaccia web lo trova senza
ulteriore configurazione.

### Servire i pacchetti del client {#serve-the-client-packages}

L’installer non scarica da GitHub. Si aspetta i pacchetti del client sotto `downloads_url` con questa struttura:

```text
<downloads_url>/rport/stable/VERSION
<downloads_url>/rport/stable/SHA256SUMS
<downloads_url>/rport/stable/rport_linux_<arch>.tar.gz
<downloads_url>/rport/stable/rport_windows_x86_64.zip
```

`VERSION` contiene il numero di versione e `SHA256SUMS` i checksum degli archivi. `<arch>` è l’output di `uname -m`,
dove `aarch64` diventa `arm64` e `armv6l`/`armv7l` diventano `armv6`/`armv7`. Prendi gli archivi dalla
[pagina delle release](https://github.com/pohcee/procy-server/releases/latest) e rinominali togliendo la versione. Per
l’opzione `-t` (instabile), pubblica la stessa struttura sotto `rport/unstable/`. Per offrire Tacoscript, pubblicalo
sotto `<downloads_url>/tacoscript/stable/`.

Va bene qualsiasi server web statico, per esempio una cartella sotto la `doc_root` di `rportd`.

### Creare un codice tramite l’API {#create-a-code-through-the-api}

Puoi creare un codice senza l’interfaccia web. Ti servono un utente amministratore e credenziali del client accettate dal
server, per esempio dall’[endpoint `/clients-auth`](/docs/self-hosting/client-authentication/):

```shell
curl -s -u admin:$TOKEN https://procy.example.com/pairing \
  -H "Content-Type: application/json" \
  --data-raw '{
    "connect_url": "https://connect.example.com",
    "fingerprint": "<FINGERPRINT>",
    "client_id": "client7",
    "password": "<CLIENT_PASSWORD>"
  }'
```

La risposta contiene `pairing_code`, `expires` e i comandi in `installers.linux` e `installers.windows`. L’impronta è
mostrata in **Impostazioni → Info server**.

## Aggiornare i client {#updating-clients}

`GET /pairing/update` restituisce lo script di aggiornamento del client. Eseguilo come root su Linux o come
amministratore su Windows, sul dispositivo oppure come comando remoto. Il modo più semplice è la voce predefinita
**Client update** della **Libreria di script**: eseguila su un dispositivo, su un gruppo di client o su tutti.

A mano su Linux:

```shell
curl -fsSL https://procy.sh/pairing/update -o rport-update.sh && sudo sh rport-update.sh -n -m
```

Su Windows:

```powershell
Invoke-WebRequest -UseBasicParsing https://procy.sh/pairing/update -OutFile rport-update.ps1
powershell -ExecutionPolicy Bypass -File .\rport-update.ps1 -m
```

Su un server self-hosted, usa l’indirizzo del tuo server al posto di `https://procy.sh`.

Su un dispositivo che ha [`procy`](/docs/devices/procy-on-a-device/), `procy service update` fa la stessa cosa:
scarica lo script di aggiornamento dal server da cui è stato installato il dispositivo e lo esegue come fa la voce
**Client update**.

```shell
procy service update
procy service update --status
```

Su Windows, `procy service update` chiede i diritti di amministratore quando lo esegui in un terminale. Su un
dispositivo installato prima dell’arrivo di `procy`, aggiungi `--server https://procy.sh` (o l’indirizzo del tuo
server) fino al suo primo aggiornamento. La voce della libreria e i comandi sopra continuano a funzionare come prima.

La pagina Dispositivi considera obsoleto un client quando è più vecchio del client più recente della tua flotta o
della versione pubblicata sul canale stabile del tuo sito di download (`<downloads_url>/rport/stable/VERSION`, quella
che installa lo script di aggiornamento), a seconda di quale sia più recente. Il server legge quel file ogni 10 minuti.

L’aggiornamento è supervisionato, quindi un aggiornamento non riuscito non lascia un dispositivo irraggiungibile:

1. Lo script scarica il client più recente, lo verifica rispetto a `SHA256SUMS` e fa una copia di backup del programma
   attuale, di `rport.conf` e di `procy` (se ce l’ha messo un installer o un aggiornamento). I download che non
   riescono a causa della connessione o di un errore temporaneo del server vengono ritentati, per un massimo di 100
   secondi in tutto. Un file mancante o un checksum errato interrompe subito l’aggiornamento; il client continua a
   girare senza modifiche.
2. Un supervisore, avviato separatamente dal client (un’unità `systemd-run` su Linux, un’attività eseguita come SYSTEM
   su Windows), arresta il client, installa la nuova versione e lo riavvia. Quando il nuovo pacchetto contiene
   `procy`, il supervisore lo installa nello stesso passaggio, accanto al client (`/usr/local/bin/procy`,
   `C:\Program Files\rport\procy.exe`), a meno che lì non ci sia già un altro programma con quel nome.
3. Il nuovo client deve connettersi al server entro 120 secondi e restare in esecuzione per altri 20. Se non lo fa, il
   supervisore ripristina il programma e la configurazione precedenti e riavvia il client. Ripristina anche il `procy`
   precedente, o lo rimuove se prima il dispositivo non lo aveva.

Eseguito come comando remoto, lo script termina non appena il supervisore è partito e il client si riavvia qualche
secondo dopo. L’esito si trova in `/var/lib/rport-update/status.json` su Linux e in
`C:\Program Files\rport\update\status.json` su Windows, accanto a un `update.log`. Windows registra anche nel registro
eventi Applicazione (origine `rport-update`). `status` vale `success`, `rolled_back` o `rollback_failed`.
`procy service update --status` mostra lo stesso risultato e il suo codice di uscita distingue i casi (vedi
[codici di uscita](/docs/devices/procy-on-a-device/#exit-codes)).

Usa `-t` per il canale instabile. Per installare un pacchetto specifico, passa `-z <url or file>` su Linux (`tar.gz`,
`deb` o `rpm`; imposta `PKG_SHA256` per verificarlo) oppure `-pkgUrl <url or file>` su Windows. Esegui lo script con
`-h` per tutte le opzioni.

{{< hint type=note >}}
Le versioni di Windows precedenti a Windows 11 e Server 2022 non supportano TLS 1.3. Su un server self-hosted con
dispositivi di questo tipo, lascia `tls_min` in `[api]` al valore predefinito, `"1.2"`. Con `"1.3"` non possono
scaricare l’installer, lo script di aggiornamento né il client.
{{< /hint >}}

## Spostare i client su un nuovo indirizzo del server (self-hosted) {#moving-clients-to-a-new-server-address-self-hosted}

I client si connettono al `server` indicato nel loro `rport.conf` e provano i `fallback_servers` quando non riescono
a raggiungerlo. Per spostarli su un nuovo indirizzo, per esempio dopo un cambio di dominio, mantieni funzionante il
vecchio indirizzo finché tutti i client non si sono spostati:

1. Fai puntare i nuovi nomi al server ed elencali in `[server] url` in `rportd.conf`, mettendo per primo quello che i
   client devono usare. Gli altri diventano i server di fallback dei client:

   ```toml
   [server]
     url = ["http://connect.example.com", "http://eu.connect.example.com"]
   ```

   Riavvia `rportd`. I nuovi comandi di installazione usano ora il primo URL.
2. Esegui la voce predefinita della libreria **Switch server** su alcuni client di prova, poi sugli altri. Modifica
   solo `server` e `fallback_servers` nella sezione `[client]` e riavvia il client con lo stesso supervisore di un
   aggiornamento: se il client non si riconnette entro due minuti, viene ripristinato il `rport.conf` precedente. Il
   risultato si trova nello stesso `status.json`.
3. Segui l’avanzamento. Ogni dispositivo mostra il nome host con cui si è connesso: **Connesso tramite** nella scheda
   Panoramica del dispositivo, `connected_host` nell’API:

   ```text
   GET /api/v1/clients?fields[clients]=id,name,connected_host,disconnected_at
   ```

   Un client si è spostato quando il suo `connected_host` è uno dei nuovi nomi. Un `connected_host` vuoto significa
   che il client non si è più connesso da quando il server ha iniziato a registrarlo: consideralo non spostato. I
   client offline mantengono il nome della loro ultima connessione finché non tornano online e vengono spostati.
4. Mantieni il vecchio nome puntato sul server finché tutti i client non mostrano un nuovo nome, più un periodo di
   tolleranza per i dispositivi che sono raramente online.
