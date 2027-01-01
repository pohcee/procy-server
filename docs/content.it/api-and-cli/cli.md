---
title: "procy-cli: la riga di comando di Procy"
weight: 20
slug: cli
source_hash: 00a0a0ede4f7e9a655c1b264f3bb0903a862091199886110f9cd924b48a513b3
---
{{< toc >}}

`procy` è un unico programma per lavorare con i dispositivi dal tuo terminale: elencarli, aprire sessioni SSH e
desktop remoti, copiare e sincronizzare file, mappare unità, inoltrare porte e aprire tunnel, tutto tramite il tuo
accesso a Procy. Funziona su Linux, macOS, FreeBSD e Windows, con Procy in hosting e con i server self-hosted. Il
codice sorgente si trova su [github.com/pohcee/procy-cli](https://github.com/pohcee/procy-cli).

## Installazione {#install}

Su Linux, macOS e FreeBSD (eseguilo di nuovo per aggiornare):

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

Su Windows, in PowerShell (eseguilo di nuovo per aggiornare):

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Poi accedi, con il nome del tuo server se lo gestisci tu stesso:

```shell
procy login --host procy.sh
```

L’installer installa la release più recente solo per te, senza bisogno di un amministratore. Su Linux, macOS e
FreeBSD i comandi in `~/.local/bin` portano tutti all’unico programma, con il completamento per bash e zsh. Alcuni
comandi usano programmi del sistema: `ssh`, `scp`, `rsync`, `sshfs` e, per le [unità](#procy-mount), FUSE 3.
L’installer indica quali mancano e non installa nient’altro. Con `PROCY_INSTALL_PACKAGES=yes` li installa con il tuo
gestore di pacchetti (Debian, Ubuntu, Fedora, openSUSE, Arch e derivate), per cui `sudo` potrebbe chiederti la
password.

Su Windows, `procy.exe` ha gli stessi comandi tranne `rsync` e `sshfs`. L’installer installa anche il driver per le
unità, per il quale Windows chiede un amministratore.

I comandi usano il proxy indicato in `HTTPS_PROXY` o `ALL_PROXY` (anche SOCKS5) e rispettano `NO_PROXY`. Dietro un
proxy che ispeziona l’HTTPS, imposta `PROCY_CA_FILE` sul suo certificato.

Per rimuovere i comandi da Linux, esegui `~/.local/share/procy/cli/uninstall.sh`.

### Con un token API {#with-an-api-token}

Per l’automazione, o invece di accedere, crea un [token API](/docs/api-and-cli/api-authentication/) (ambito
**Lettura + scrittura**, perché i comandi creano tunnel) e imposta queste variabili nel profilo della tua shell:

```bash
export PROCY_HOST=procy.sh                          # il server; l’API è https://$PROCY_HOST/api/v1
export PROCY_CREDENTIALS='you@example.com:<api-token>'
```

Per un server self-hosted, imposta `PROCY_HOST` sul suo nome host. Il server deve essere raggiungibile tramite HTTPS.

{{< hint type=note >}}
In precedenza i comandi si chiamavano `rport-*`. `rport-clients`, `rport-ssh` e gli altri sono ancora installati come
wrapper che eseguono il comando `procy-*` corrispondente, e `RPORT_HOST` / `RPORT_CREDENTIALS` vengono ancora letti
quando le variabili `PROCY_*` non sono impostate. Passa ai nuovi nomi; quelli vecchi verranno rimossi in una futura
major release.
{{< /hint >}}

## Come trova e raggiunge i dispositivi {#how-it-finds-and-reaches-devices}

I comandi accettano un dispositivo tramite il suo **nome**, che deve corrispondere esattamente a un solo dispositivo.

Per raggiungere un dispositivo, `procy ssh`, `scp`, `rsync`, `sshfs` e `rdp` si connettono tramite il tuo accesso, con
[`procy connect`](#procy-connect): sul server non viene aperta alcuna porta e il tuo computer ha bisogno solo della
porta 443 in uscita. Vedi [connettersi con procy](/docs/remote-access/connecting-with-procy/) per il significato dei
messaggi sulla cifratura.

Quando il server non lo supporta ancora, aprono (o riutilizzano) invece un
[tunnel su richiesta](/docs/remote-access/on-demand-tunnels/) verso la porta del dispositivo, consentito solo dal tuo
attuale indirizzo IP pubblico e chiuso dopo 5 minuti di inattività, e lo segnalano. Con `--end-to-end` o
`PROCY_END_TO_END=1` invece si fermano. Se la tua organizzazione ha le
[porte pubbliche](/docs/hosted/organizations/#public-ports) disattivate, si fermano anche in quel caso, con codice di
uscita 2: "This Procy server can't connect through a sign-in, and public ports are off in your organization. Ask an
administrator."

Un dispositivo può rifiutare le connessioni (vedi
[cosa accetta il dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). In tal caso i comandi
stampano il messaggio del server, per esempio "NAME doesn't accept connections from people's procy (its [connections]
accept_people setting).", e si fermano con codice di uscita 2. Non viene tentato nient’altro.

Il nome utente SSH viene dalla [credenziale](/docs/remote-access/terminal/#credentials) SSH predefinita del
dispositivo; aggiungine una nella scheda **Impostazioni → Credenziali e metadati** del dispositivo. Se manca, viene usata la voce `ssh-user` della
cassaforte del dispositivo, poi il nome utente della sua credenziale RDP: un dispositivo Windows non ha bisogno di una
credenziale SSH. Viene letto solo il nome utente: autenticati a SSH come al solito, per esempio con la tua chiave SSH.

Con `--path direct-first` o `--path direct`, oppure con `PROCY_PATH`, i dati vanno direttamente al dispositivo invece di passare
dal server Procy. Vedi [direttamente al dispositivo](/docs/remote-access/connecting-with-procy/#straight-to-the-device).

## Comandi {#commands}

Tutti i comandi stampano un aiuto con `-h` o `--help`.

### procy-clients {#procy-clients}

Elenca i dispositivi con il loro stato, il nome host e il numero di tunnel.

```text
$ procy-clients
CLIENT_NAME   CLIENT_ID                              STATUS   HOSTNAME    TUNNELS
client-01     e0668077-d9b8-40aa-b5e6-420f38b05637   online   10.2.20.10  1
client-02     e0668077-d9b8-40aa-b5e6-420f38b05638   offline  10.2.20.11  0
```

* `--status=online` o `--status=offline` (`-o` è l’abbreviazione di online) filtra per stato.
* `--json` stampa la risposta grezza dell’API, per gli script.

### procy forward {#procy-forward}

Inoltra una porta di un dispositivo, o di un host della sua rete, a `localhost` sul tuo computer:

```text
$ procy forward erp-gateway 11112
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
$ procy forward --local 8443 web-01 192.168.1.50:443
```

* `--local PORT` resta in ascolto su una porta locale diversa da quella del dispositivo. Una porta già in uso è un
  errore.
* `--end-to-end` rifiuta le connessioni che non sarebbero cifrate fino al dispositivo.
* `--path` indica il percorso delle connessioni: `relay`, `direct-first` o `direct`.
* `--wait SECONDS` è il tempo di attesa per un server o un dispositivo momentaneamente assente (60, a meno che
  `PROCY_CONNECT_WAIT` non indichi un altro tempo; `0` non attende).

Resta in ascolto solo su `127.0.0.1` e `::1`, fino a Ctrl+C, a una disconnessione, alla perdita del tuo accesso o a
un rifiuto da parte del dispositivo. Quando il server o il dispositivo sono momentaneamente assenti, continua ad
ascoltare e le nuove connessioni attendono. Dettagli in
[connettersi con procy](/docs/remote-access/connecting-with-procy/#forward-a-port).

### procy connect {#procy-connect}

Collega lo standard input e lo standard output a una porta di un dispositivo, per `ProxyCommand` nella tua
configurazione SSH e per gli script:

```text
procy connect --stdio --scheme ssh -- web-01 22
procy connect --check -- web-01 22
```

* `--stdio` trasmette i byte; i messaggi vanno sullo standard error. `--quiet` omette i primi, ma mai la frase che
  dice che la connessione non è cifrata fino al dispositivo.
* `--check` chiede soltanto al server se puoi connetterti e stampa la sua risposta in JSON. Risponde subito, a meno
  che non sia indicato `--wait` o `PROCY_CONNECT_WAIT`.
* `--wait SECONDS`: quanto attendere durante la connessione quando il server o il dispositivo sono momentaneamente
  assenti (60 per impostazione predefinita, `0` non attende). Vedi
  [quando il server o il dispositivo sono momentaneamente assenti](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment).
* `--scheme` indica il servizio (`ssh`, `rdp`, `scp`, `rsync`, `sshfs`, `forward`) nell’attività dei tunnel.
* Una connessione cifrata fino al dispositivo prosegue dopo una breve interruzione del suo percorso, dove il server e
  il dispositivo lo supportano; `PROCY_RESUME=0` lo disattiva. Vedi
  [connessioni che proseguono dopo un’interruzione](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break).
* `--end-to-end` rifiuta una connessione che non sarebbe cifrata fino al dispositivo.
* `--path` indica il percorso della connessione: `relay`, `direct-first` o `direct`.

| Codice di uscita | Significato |
| --- | --- |
| `0` | fatto |
| `1` | un errore: la rete, un proxy, l’accesso è terminato |
| `2` | rifiutato (nessun accesso, dispositivo offline, non consentito sul dispositivo, ...); non viene tentato nient’altro |
| `3` | il server Procy è troppo vecchio per questo; il chiamante può invece aprire un tunnel |
| `4` | `--end-to-end`, e la connessione non sarebbe cifrata fino al dispositivo |
| `5` | `--path direct`, e non c’è una connessione diretta |

Un esempio di `ssh_config` si trova in
[connettersi con procy](/docs/remote-access/connecting-with-procy/#your-own-ssh-configuration).

### procy-status {#procy-status}

Stampa lo stato del server in JSON (`GET /status`).

### procy-ssh {#procy-ssh}

Apre una sessione SSH su un dispositivo, oppure vi esegue un singolo comando:

```text
procy-ssh client-01
procy-ssh client-01 "ls -l /tmp"
```

`-v` stampa ciò che fa, per la risoluzione dei problemi, compreso il `ProxyCommand` che passa a SSH. I controlli delle
chiavi host vengono saltati, come prima.

Su Windows, `procy ssh` usa il client OpenSSH di Windows (Impostazioni → Sistema → Funzionalità facoltative → Client
OpenSSH). Nient’altro in procy ne ha bisogno.

### procy-rdp {#procy-rdp}

Apre sul dispositivo il programma di desktop remoto del tuo computer:

```text
procy rdp client-01
procy rdp -u 'CORP\jo' client-01
procy rdp client-01 3389 192.168.1.50
```

La porta del dispositivo è `3389`, a meno che tu non ne indichi un’altra. Con un terzo argomento ti connetti, passando
dal dispositivo, a un altro host della sua rete.

Inoltra una porta locale libera al dispositivo (come fa [`procy forward`](#procy-forward)), vi avvia il tuo programma
di desktop remoto e si ferma quando il programma viene chiuso. Avvia il primo programma che trova: Connessione Desktop
remoto (Windows), FreeRDP, Remmina, KRDC, rdesktop, oppure l’app per i file `.rdp` su macOS (Windows App). Se non ne
trova nessuno, lo segnala e non connette nulla.

Il nome utente è quello della [credenziale](/docs/remote-access/terminal/#credentials) di desktop remoto predefinita
del dispositivo, oppure quello che indichi con `-u`. È il programma a chiedere la password: le password salvate non
vengono usate. `procy rdp` richiede procy-cli 1.3.0 o successivo.

### procy-scp {#procy-scp}

Copia file da o verso un dispositivo. Scrivi il lato remoto come `<device name>:<path>`:

```text
procy-scp local-file.txt client-01:/tmp/remote-file.txt
procy-scp client-01:/var/log/syslog ./
```

### procy-rsync {#procy-rsync}

Sincronizza file o cartelle con rsync su SSH. `-d` elimina nella destinazione i file che non sono presenti
nell’origine (`rsync --delete`):

```text
procy-rsync ./site/ client-01:/var/www/site/
procy-rsync -d client-01:/etc/nginx/ ./nginx-backup/
```

### procy-sshfs {#procy-sshfs}

Monta localmente una cartella di un dispositivo con SSHFS:

```text
procy-sshfs client-01:/home/admin /mnt/client-01
```

### procy mount {#procy-mount}

{{< hint type=note >}}
È una beta, dalla versione 1.4.0 di procy-cli. Conserva un backup dei file importanti.
{{< /hint >}}

[Mappa una cartella di un dispositivo](/docs/remote-access/drives/), o una condivisione della sua rete, come
un’unità di questo computer. Non usa SSH sul tuo computer e nemmeno un dispositivo Windows ne ha bisogno.

```bash
procy mount web-01:/var/www ~/www               # una cartella di un dispositivo
procy mount web-01://nas/projects ~/projects    # una condivisione che il dispositivo può raggiungere
procy mount 'office-pc:C:\Data' ~/data          # una cartella di un dispositivo Windows
procy mounts                                    # le tue unità e ciò che non è ancora salvato
procy mount                                     # lo stesso, e come montare l’archiviazione condivisa se puoi
procy unmount ~/www
```

| Opzione | Cosa fa |
| --- | --- |
| `--as 'DOMAIN\user'` | accede con questo account: con la sua password salvata in Procy, oppure ti viene chiesta |
| `--read-only` | non modifica nulla sul dispositivo |
| `--at-login` | mappa di nuovo l’unità ogni volta che accedi a questo computer |
| `procy unmount --now` | non attende i file non ancora salvati; vengono inviati quando mappi di nuovo l’unità |
| `procy unmount --forget` | termina anche `--at-login` ed elimina ciò che è conservato per l’unità su questo computer |
| `procy unmount --all` | smappa tutte le tue unità |

`--forget` elimina anche i file non ancora salvati, se aggiungi `--now` o se l’unità non è mappata.

**Su Linux** ti serve FUSE 3 (il pacchetto `fuse3`), su amd64 o arm64. La prima volta il comando scarica il programma
`procy-drive` dalla [release](https://github.com/pohcee/procy-cli/releases) della sua versione e lo verifica.

**Su Windows** non ti servono Bash né gli altri comandi. Esegui questo in PowerShell. Installa `procy.exe` e il driver
per le unità [WinFsp](https://winfsp.dev), per il quale Windows chiede un amministratore:

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Poi accedi al tuo server e mappa un’unità su una lettera:

```shell
procy login --host procy.sh
procy mount office-pc:C:/ P:
```

Un dispositivo con `accept_from_server = false` non accetta unità. `procy mount` stampa allora "NAME doesn't accept
connections made by the Procy server (its [connections] accept_from_server setting).", e su Linux e macOS "Use procy
sshfs DEVICE instead.", e si ferma con codice di uscita 2.

### procy mount shared {#procy-mount-shared}

{{< hint type=note >}}
È una beta, dalla versione 1.16.0 di procy-cli. Richiede un server con l’archiviazione condivisa (0.45.0 o successivo).
{{< /hint >}}

Apre l’[archiviazione condivisa](/docs/remote-access/shared-storage/) della tua organizzazione come unità di questo
computer. Un amministratore la attiva e dà l’accesso ai gruppi di utenti sul sito (**Impostazioni → Archiviazione cloud →
Archiviazione condivisa**).

```shell
procy mount shared S:                     # Windows: una lettera di unità
procy mount shared ~/shared               # Linux: una cartella vuota
procy mount shared S: --read-only
procy mount shared S: --cache-size 20GB   # quanto di ciò che è stato solo letto viene conservato qui (predefinito 10 GiB)
procy unmount shared
```

I file passano direttamente tra questo computer e Google; il server dà solo l’accesso, per 15 minuti alla volta, alle
cartelle che i tuoi gruppi di utenti possono usare. Le cartelle che puoi solo leggere sono di sola lettura sull’unità, e
le cartelle che non puoi vedere non vengono mostrate. `--at-login` la monta di nuovo a ogni accesso, come per le altre
unità. `--as` non serve per l’archiviazione condivisa: usa il tuo accesso a Procy. Come `procy mount`, funziona su
Linux (amd64 e arm64) e Windows.

| Messaggio | Che cosa significa |
| --- | --- |
| "shared storage isn't turned on in this organization" | un amministratore la attiva sul sito |
| "you have no access to shared storage" | nessuna regola dà accesso a uno dei tuoi gruppi di utenti |
| un programma non può salvare: sola lettura | puoi solo leggere questa cartella. `procy mounts` mostra con "Read only: …" i salvataggi allora in attesa |
| un programma non può salvare: disco pieno | lo spazio Procy ha superato il suo limite. I salvataggi in attesa restano qui (`procy mounts`) e salgono dopo |
| "Shared storage can't be used: …" | l’archiviazione condivisa è stata disattivata, oppure il suo posto non si può usare ora |
| "An administrator ended this session of shared storage." | l’unità è stata disconnessa sul sito. I file non ancora salvati restano su questo computer |
| "An administrator moved shared storage to another place." | montala di nuovo: `procy mount shared` |
| "this Procy server has no shared storage" | il server è precedente a 0.45.0 |

### procy storage {#procy-storage}

{{< hint type=note >}}
È una beta, dalla versione 1.15.0 di procy-cli. Richiede un server con l’archiviazione cloud (0.44.0 o successivo).
{{< /hint >}}

Mostra ed esegue l’[archiviazione cloud](/docs/remote-access/cloud-storage/) della tua organizzazione: copie di cartelle
dei dispositivi in bucket Google Cloud Storage, e unità cloud. Si configurano sul sito; questi comandi le mostrano e
avviano, mettono in pausa e riprendono le copie.

```shell
procy storage locations          # le posizioni di archiviazione (bucket) e come vi accedono i dispositivi
procy storage list               # ogni copia e unità cloud, con il suo stato
procy storage list file-server   # quelle di un dispositivo
procy storage run COPY           # avvia una copia subito, non al suo prossimo controllo
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # lascia proseguire una copia trattenuta che eliminerebbe molti file
```

`COPY` è l’id mostrato da `procy storage list`. `--json` stampa la risposta del server. Eseguire, mettere in pausa,
riprendere e far proseguire le copie spetta agli amministratori. Con un server senza archiviazione cloud, i comandi lo
segnalano.

`procy storage drive` e `procy storage capabilities` servono al client Procy su un dispositivo, che li usa per gestire
le unità cloud. Non sono pensati per le persone.

### procy operator {#procy-operator}

Per gli operatori della piattaforma, gli amministratori dell’organizzazione `_system`: le
[funzionalità che gli operatori attivano](/docs/self-hosting/multi-tenancy/#operator-enabled-features) per ogni
organizzazione, e le richieste delle organizzazioni. Dalla versione 1.16.0 di procy-cli, con un server 0.45.0 o
successivo.

```shell
procy operator org show ORG                                # le funzionalità e le richieste aperte di un’organizzazione
procy operator org set ORG procy-storage on --limit 50GB   # lo spazio Procy, con il limite di dimensione dell’organizzazione
procy operator org set ORG desktop-recordings off
procy operator requests                                    # le richieste aperte di tutte le organizzazioni
procy operator requests --decline ID --answer "TEXT"       # gli amministratori ricevono la risposta via email
```

`ORG` è l’id o il nome di un’organizzazione. Attivare una funzionalità chiude anche la sua richiesta aperta. Senza
`--limit`, l’organizzazione mantiene il suo limite, o quello predefinito del server. Disattivare lo spazio Procy ne
blocca subito l’accesso, e i suoi file vengono eliminati dopo 30 giorni, a meno che non venga riattivato prima di allora.
`--json` stampa la risposta del server. Chiunque altro riceve "Only Procy's operators (administrators of the
organization _system) may do this."

### procy direct {#procy-direct}

Per gli amministratori: [connessioni dirette](/docs/devices/direct-connections/).

```text
procy direct                                      # cosa è impostato per l’organizzazione
procy direct path direct-first                    # come si connette procy, se un comando non dice altrimenti
procy direct key add 2026-a public.pem            # la chiave con cui firma la tua applicazione web
procy direct page add https://app.example.com     # le sue pagine
procy direct tunnel DEVICE 8090                   # consente alle pagine di raggiungere solo questa porta del dispositivo
procy direct tunnel DEVICE 8090 --path direct     # lo stesso, ma mai tramite il server Procy
procy direct port DEVICE 7651                     # una porta UDP che il router della sede inoltra al dispositivo
procy direct check DEVICE                         # se lì le connessioni dirette possono funzionare
```

`procy direct --help` elenca tutti i comandi. `--json` stampa la risposta del server.

### procy-tunnel {#procy-tunnel}

Apre (o riutilizza) un tunnel e stampa come raggiungerlo, da usare nei tuoi script. Per raggiungere una porta senza
aprirne una sul server, usa invece [`procy forward`](#procy-forward). Il secondo argomento è la porta del dispositivo
(predefinita `22`):

```text
$ procy-tunnel client-01
admin|usc1-1.connect.procy.sh|20417
$ procy-tunnel client-01 3389
|usc1-1.connect.procy.sh|20533
```

L’output è `<ssh-user>|<host>|<port>`; per un desktop remoto (porta 3389) non serve un nome utente SSH e il campo è
vuoto. Indica un terzo argomento per inoltrare invece, passando dal dispositivo, a un altro host della sua rete;
l’output è allora `<host>|<port>` e il tunnel si chiude dopo 60 minuti di inattività:

```text
$ procy-tunnel client-01 80 192.168.1.50
usc1-1.connect.procy.sh|20871
```

Un tunnel è una porta pubblica, quindi le [porte pubbliche](/docs/hosted/organizations/#public-ports) della tua
organizzazione devono consentirlo. Quando non lo consentono, `procy tunnel` stampa il motivo sullo standard error e si
ferma con codice di uscita 2:

* **Porte pubbliche disattivate:** "Public ports are off in your organization. Use procy forward DEVICE PORT instead."
  Per SSH e desktop remoto aggiunge "(procy ssh DEVICE / procy rdp DEVICE connect without a port.)"
* **Elenco di IP obbligatorio, o troppo ampio:** il messaggio del server, per esempio "This organization allows public
  ports only with an IP list. Add the addresses that may connect."

### procy-metadata {#procy-metadata}

Stampa tutte le voci della [cassaforte](/docs/automation/vault/) di un dispositivo come un unico oggetto JSON:

```text
$ procy-metadata client-01
{
  "ssh-user": "admin"
}
```

### procy credentials {#procy-credentials}

Elenca le credenziali salvate di un dispositivo, senza password né chiavi. `--json` le stampa in JSON:

```shell
procy credentials client-01
```

## Risoluzione dei problemi {#troubleshooting}

* **Authentication failed (HTTP 401):** controlla `PROCY_CREDENTIALS` (nome utente e token). I comandi si fermano al
  primo `401`, perché errori ripetuti ti fanno bloccare temporaneamente.
* **Rate limited (HTTP 429):** troppi tentativi non riusciti; attendi prima di riprovare.
* **Unable to find exact match for client:** il nome non corrisponde ad alcun dispositivo, oppure a più di uno.
  Verifica con `procy-clients`.
* **Client is not connected:** il dispositivo è offline.
* **Un proxy, o l’ispezione TLS:** imposta `HTTPS_PROXY`, e `PROCY_CA_FILE` per un proxy con un proprio certificato;
  vedi [proxy](/docs/remote-access/connecting-with-procy/#proxies).
* **Nessun nome utente SSH per il dispositivo:** aggiungi una credenziale SSH, oppure su Windows una RDP, nella scheda
  **Impostazioni → Credenziali e metadati** del dispositivo.
