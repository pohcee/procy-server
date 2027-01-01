---
title: "Connettersi con procy"
weight: 9
slug: connecting-with-procy
source_hash: 212a00994d2642fe41a39831ddeb4a0ba19bc4cbdd61aac0f6bdb8eb599cb69d
---
{{< toc >}}

Il comando `procy` collega il tuo computer a un servizio su un dispositivo (SSH, desktop remoto, una pagina web, un database, qualsiasi porta TCP) tramite il tuo accesso. Per farlo non viene aperta alcuna porta sul server Procy e al tuo computer serve solo HTTPS in uscita (porta 443) verso il tuo server Procy. Funziona con Procy in hosting e con i server in self-hosting, su Linux, macOS e Windows.

```shell
procy ssh web-01                    # una sessione SSH
procy rdp office-pc                 # la tua app di desktop remoto
procy forward erp-gateway 11112     # una porta del dispositivo su localhost:11112
```

## Installazione {#install}

Su Linux, e su macOS nel Terminale (eseguilo di nuovo per aggiornare):

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

Su macOS il programma di installazione non può aggiungere da solo i programmi mancanti; se ne nomina uno, come `jq`, installalo (per esempio con Homebrew) ed esegui di nuovo il programma di installazione.

Su Windows, in PowerShell (eseguilo di nuovo per aggiornare):

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Poi accedi, indicando il nome del tuo server se lo gestisci in proprio:

```shell
procy login --host procy.sh
```

Le connessioni vengono create da un piccolo programma fornito con procy-cli: `procy.exe` su Windows e, su Linux e macOS, `procy-drive`, che `procy` scarica la prima volta dalla [release](https://github.com/pohcee/procy-cli/releases) della propria versione e verifica. Funziona su Linux (64 e 32 bit, Intel e ARM), macOS (Intel e Apple silicon) e Windows. Vedi [procy-cli](/docs/api-and-cli/cli/) per tutti i comandi.

Ti servono il permesso **tunnels** e l’accesso al dispositivo, come per i tunnel nell’interfaccia web.

`procy` è pensato per le persone. Per una macchina che non può eseguirlo o accedere, come un terminale di magazzino, usa un [tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/) (beta).

## Inoltrare una porta {#forward-a-port}

```shell
procy forward erp-gateway 11112
procy forward --local 8443 web-01 443
procy forward web-01 192.168.1.50:80
```

`procy forward DEVICE [HOST:]PORT` resta in ascolto sul tuo computer, solo su `localhost` (`127.0.0.1` e `::1`), e passa al dispositivo ogni connessione verso quella porta. Indica un host per raggiungere un’altra macchina della rete del dispositivo; senza host la destinazione è il dispositivo stesso. Il comando stampa:

```text
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
```

* La porta locale è quella del dispositivo, a meno che tu non ne indichi un’altra con `--local`. Se è in uso, `procy` lo segnala e si ferma; non sceglie mai un’altra porta da solo.
* Resta attivo finché non premi Ctrl+C. Non c’è un limite di inattività. Si ferma quando esci, perdi l’accesso al dispositivo, oppure il dispositivo o le sue impostazioni rifiutano la connessione. Quando il server o il dispositivo non sono raggiungibili per un momento, continua ad ascoltare (vedi [più sotto](#when-the-server-or-the-device-is-away-for-a-moment)).
* Configura il tuo programma su `localhost:11112`.

## SSH, file e desktop remoto {#ssh-files-and-remote-desktop}

Questi comandi usano la stessa connessione e non richiedono alcuna porta sul server:

```shell
procy ssh web-01
procy ssh web-01 "uptime"
procy scp ./backup.tar web-01:/tmp/
procy rsync ./site/ web-01:/var/www/site/
procy sshfs web-01:/home/admin ~/web-01
procy rdp office-pc
```

`procy rdp` resta in ascolto su una porta locale libera, vi apre la tua app di desktop remoto e si ferma quando l’app viene chiusa.

**Su Windows**, `procy rdp`, `procy forward` e `procy clients` non richiedono nient’altro: SSH non serve né sul tuo computer né sul dispositivo. Solo `procy ssh` e `procy scp` usano il client OpenSSH di Windows; se manca, indicano come aggiungerlo (Impostazioni → Sistema → Funzionalità facoltative → Client OpenSSH).

`procy rsync` e `procy sshfs` sono disponibili su Linux e macOS.

## Direttamente al dispositivo {#straight-to-the-device}

Di solito i dati passano dal server Procy, cifrati fino al dispositivo. Possono anche andare direttamente dal tuo computer al dispositivo, senza il server in mezzo, cifrati con le stesse chiavi. In questo caso non contano come traffico della tua organizzazione:

```shell
procy scp --path direct-first backup.tar web-01:/srv/
procy --path direct forward web-01 8443
export PROCY_PATH=direct-first
```

| `--path` | Cosa fa |
| --- | --- |
| `relay` | Passa dal server Procy. |
| `direct-first` | Diretto dove le reti lo consentono, altrimenti tramite il server. |
| `direct` | Solo diretto. Se non è possibile, `procy` si ferma con il codice di uscita 5 dopo al massimo 15 secondi. |

* Con `direct-first`, la prima connessione attende fino a 4 secondi la via diretta, o un secondo se di recente il dispositivo non è stato raggiunto direttamente. Dopo un fallimento, per 2 minuti le connessioni verso quel dispositivo passano dal server senza riprovare.
* Funziona con `ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` e `connect`. Metti `--path` per primo tra le opzioni, oppure prima del comando. `PROCY_PATH` lo imposta per tutti i comandi.
* Senza nessuno dei due vale la scelta della tua organizzazione: **Impostazioni → Organizzazione → Connessioni dirette → Connessioni delle persone**, oppure `procy direct path` per gli amministratori. È `relay`, a meno che un amministratore non l’abbia cambiata. È un valore predefinito, non una regola: un comando può scegliere un’altra strada, e un `procy` precedente alla 1.17.0 passa sempre dal server.
* La prima riga di un comando indica quale strada ha preso.
* Richiede `procy` 1.17.0, e la versione 0.52.0 del client Procy del dispositivo e del server, se lo ospiti tu. La connessione deve essere una di quelle cifrate fino al dispositivo.
* I tuoi permessi valgono come sempre: il server mette in contatto i due capi, e una connessione diretta termina quando scade la tua sessione o perdi l’accesso.
* Una connessione diretta [prosegue dopo un’interruzione](#connections-that-go-on-after-a-break) come le altre: di nuovo direttamente oppure, con `direct-first`, tramite il server se non c’è più una via diretta.
* `procy mount` passa sempre dal server, che accede al dispositivo al suo posto.

Ciò che le reti devono consentire è descritto in [connessioni dirette](/docs/devices/direct-connections/#what-the-network-must-allow).

## La tua configurazione SSH {#your-own-ssh-configuration}

`procy connect --stdio DEVICE [HOST:]PORT` collega il proprio standard input e output alla porta del dispositivo. Usalo come `ProxyCommand`, per esempio in `~/.ssh/config`:

```text
Host web-01.procy
    User admin
    HostKeyAlias procy-web-01
    ProxyCommand procy connect --stdio --scheme ssh -- web-01 22
```

A quel punto `ssh web-01.procy`, `scp`, `rsync -e ssh`, Git, VS Code Remote e qualsiasi altro programma che legge questo file funzionano attraverso Procy. `--scheme` serve solo a dare un nome al servizio nell’[attività dei tunnel](/docs/remote-access/tunnel-activity/).

`procy connect --check DEVICE PORT` si limita a chiedere al server se puoi connetterti e ne stampa la risposta in JSON.

`procy connect` termina con uno di questi codici di uscita:

| Codice | Significato |
| --- | --- |
| `0` | completato |
| `1` | un errore: la rete, un proxy, l’accesso scaduto |
| `2` | il server o il dispositivo hanno rifiutato la connessione; `procy` non prova un’altra strada |
| `3` | il server Procy è troppo vecchio per questa funzione (vedi [server meno recenti](#older-servers-and-devices)) |
| `4` | è stato indicato `--end-to-end` e la connessione non sarebbe cifrata fino al dispositivo |
| `5` | è stato indicato `--path direct` e non c’è una connessione diretta |

`procy ssh`, `scp`, `rsync` e `sshfs` si fermano con gli stessi codici `2`, `4` e `5` quando non riescono a connettersi; altrimenti terminano con il codice di `ssh`, `scp`, `rsync` o `sshfs`.

## Quando il server o il dispositivo non sono raggiungibili per un momento {#when-the-server-or-the-device-is-away-for-a-moment}

Il server Procy si riavvia per un aggiornamento e i dispositivi ogni tanto si riconnettono. `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` e `connect --stdio` mentre si connettono attendono che tornino raggiungibili e lo segnalano in una riga:

```text
The Procy server is stopping. Trying again for up to 60 s (Ctrl+C to stop).
```

* Attendono fino a 60 secondi, con pause da 1 a 8 secondi che variano da un computer all’altro, così che i computer di un’organizzazione non tornino tutti nello stesso istante. Viene ritentata solo la connessione: niente viene inviato due volte.
* Un dispositivo offline da più di due minuti non viene atteso.
* I rifiuti non vengono mai ritentati: il tuo accesso, i tuoi permessi, le regole della tua organizzazione, le impostazioni del dispositivo. L’attesa non abbassa mai `--end-to-end` e non apre mai un tunnel su porta al suo posto.
* `PROCY_CONNECT_WAIT=SECONDS` imposta l’attesa, `PROCY_CONNECT_WAIT=0` la disattiva; `procy connect` e `procy forward` accettano anche `--wait SECONDS`. `procy connect --check` risponde subito, a meno che non venga indicata una di queste opzioni.

### Connessioni che proseguono dopo un’interruzione {#connections-that-go-on-after-a-break}

Una connessione cifrata dal tuo computer al dispositivo prosegue dopo una breve interruzione lungo il percorso: un riavvio o un aggiornamento del server Procy, il load balancer che chiude le connessioni lunghe, la rete del dispositivo o del tuo computer, oppure il tuo computer in sospensione per un momento. Il dispositivo mantiene aperta la connessione al servizio (sshd, Desktop remoto, un database) mentre `procy` si riconnette da solo, attraverso qualsiasi server, ed entrambe le estremità inviano ciò che l’altra si è persa. Il tuo programma vede un rallentamento, mai un buco o una ripetizione: la shell è la stessa, una copia riprende da dove era rimasta.

```text
Connection to web-01 paused (server restarting); continuing…
Connection to web-01 continued after 7 s.
```

* Per una pausa inferiore a 3 secondi non viene mostrato nulla; con `--quiet` non viene segnalata nessuna pausa.
* Richiede il server 0.42.0, il client Procy 0.42.0 sul dispositivo e `procy` 1.13.0, o versioni più recenti. Con versioni precedenti, o con un dispositivo che ha la funzione disattivata, le connessioni funzionano come prima. `PROCY_RESUME=0` la disattiva in `procy`. `PROCY_CONNECT_WAIT` non la modifica.
* Il dispositivo mantiene una connessione in pausa per 90 secondi, salvo diversa indicazione nelle sue impostazioni; `procy` ci prova per lo stesso tempo più altri 15 secondi, con tentativi distribuiti in modo che molti computer non tornino tutti insieme.
* Ogni nuovo tentativo viene verificato come una nuova connessione: il tuo accesso, i tuoi permessi, il dispositivo non in pausa. Un rifiuto chiude la connessione, e lo stesso accade se è il server a chiuderla (un’uscita, un accesso revocato, il limite di trasferimento). Il dispositivo deve dimostrare di avere la stessa chiave di prima e solo il tuo `procy` può far proseguire la connessione: servono la chiave del tuo computer e un segreto che il server non vede mai. Un tentativo che incontra un’altra chiave non invia nulla e conta come fallito: i tentativi successivi continuano e, se nessuno riesce in tempo, `procy` segnala che la chiave non corrispondeva.
* Se perdi l’accesso mentre la connessione è in pausa, il dispositivo la chiude. Il server Procy non può farla proseguire per nessuno.
* Un server in self-hosting può disattivare questa funzione con `resume = false` nella sezione `[connect]` di `rportd.conf`.
* Ctrl+C, o la fine del programma, chiude subito una connessione in pausa; `procy` chiede al dispositivo di chiudere il proprio lato quando riesce a raggiungerlo, altrimenti il dispositivo la chiude allo scadere del tempo di attesa.
* Un riavvio del client Procy del dispositivo, o di `procy` stesso, chiude la connessione: a quel punto è persa, come descritto sotto.

Quando una connessione si perde dopo essere stata aperta (non è riuscita a proseguire, o non è di quelle che possono farlo):

* `procy ssh` in un terminale, senza un comando, si riconnette e apre una nuova shell, e segnala che si tratta di una nuova shell. Lo fa al massimo tre volte di fila. Ctrl+C lo interrompe.
* `procy ssh` con un comando non lo esegue mai una seconda volta. Segnala che la connessione si è persa e che il comando potrebbe essere terminato oppure no, e termina con il codice di `ssh` (`255`).
* `procy scp` e `procy rsync` ricominciano la copia dall’inizio, al massimo tre volte, a meno che uno dei due lati sia lo standard input o output, una pipe o un file speciale.
* `procy forward` e `procy rdp` continuano ad ascoltare. La connessione aperta si chiude; le nuove connessioni attendono il server o il dispositivo, e una connessione in attesa si chiude non appena il suo programma la chiude.
* `procy sshfs` si riconnette da solo e ogni nuova connessione attende come descritto sopra.

## Cosa significano i messaggi {#what-the-messages-mean}

Quando si connette, `procy` indica il percorso seguito dalla connessione. Dice solo ciò che è vero per quella connessione:

* **"Encrypted from this computer to DEVICE."** Il client Procy del dispositivo è abbastanza recente e la connessione è cifrata da `procy` sul tuo computer fino al dispositivo. I server Procy inoltrano questo traffico cifrato e non ne vedono il contenuto.
* **"Encrypted to Procy, and from Procy to DEVICE."** Il client Procy del dispositivo è meno recente. La connessione è cifrata dal tuo computer al server Procy e da lì al dispositivo; nel mezzo il server può leggerla, come per un tunnel.
* **"Not encrypted between this computer and Procy."** Compare al posto della seconda frase quando il tuo server in self-hosting viene raggiunto tramite `http://`. Configuralo con `https://`.

Il primo caso vale solo per `procy forward`, `procy connect` e i comandi basati su di essi, verso un dispositivo con un client recente. Non vale per il sito web (terminale nel browser e desktop remoto), per le [unità](/docs/remote-access/drives/), per i tunnel su porta né per i dispositivi con un client meno recente.

L’[attività dei tunnel](/docs/remote-access/tunnel-activity/) mostra per ogni connessione chi l’ha aperta e in quale dei primi due casi rientrava.

### Solo cifrate fino al dispositivo {#only-encrypted-to-the-device}

Per rifiutare qualsiasi connessione che non sarebbe cifrata fino al dispositivo, aggiungi `--end-to-end`, oppure imposta `PROCY_END_TO_END=1` per tutti i comandi:

```shell
procy forward --end-to-end erp-gateway 11112
PROCY_END_TO_END=1 procy ssh web-01
```

In tal caso `procy` si ferma con il codice di uscita 4 prima di inviare qualsiasi cosa e non ripiega mai su un tunnel su porta.

## Server e dispositivi meno recenti {#older-servers-and-devices}

* **Un dispositivo con un client Procy meno recente** continua a funzionare: la connessione viene stabilita come per un tunnel e `procy` mostra "Encrypted to Procy, and from Procy to DEVICE." Aggiorna il client sul dispositivo per cambiare questa situazione. Come attraverso un tunnel, quando il tuo lato di una connessione di questo tipo smette di inviare, il dispositivo chiude la connessione in entrambe le direzioni: un programma che smette di inviare e poi attende il resto della risposta potrebbe non riceverla tutta. SSH, `scp` e `rsync` non ne risentono.
* **Mentre i server Procy vengono aggiornati**, una connessione può risultare "Encrypted to Procy, and from Procy to DEVICE." per qualche minuto, e `--end-to-end` si ferma con "The Procy server is being updated. Try again in a few minutes."
* **Un server Procy meno recente** non può connettersi tramite il tuo accesso. `procy forward`, `ssh`, `scp`, `rsync`, `sshfs` e `rdp` aprono allora un [tunnel on demand](/docs/remote-access/on-demand-tunnels/) aperto solo al tuo indirizzo, come facevano prima, e lo segnalano: "This Procy server can't connect through a sign-in yet; using a tunnel." Con `--end-to-end` invece si fermano. Se la tua organizzazione ha le porte pubbliche disattivate, questo tunnel non è disponibile: si fermano con "This Procy server can't connect through a sign-in, and public ports are off in your organization. Ask an administrator."
* **Una connessione rifiutata** (nessun accesso, il dispositivo è offline, `tunnel_allowed` sul dispositivo non comprende la porta) non viene mai ritentata in un altro modo.

## Con le porte pubbliche disattivate {#with-public-ports-off}

`procy` non ha bisogno di porte pubbliche. Quando la tua organizzazione disattiva le [porte pubbliche](/docs/hosted/organizations/#public-ports), `procy forward`, `connect`, `ssh`, `scp`, `rsync`, `sshfs` e `rdp` continuano a funzionare come prima, e lo stesso vale per [`procy mount`](/docs/remote-access/drives/) e per il sito web.

Solo `procy tunnel` apre una porta pubblica. Con le porte disattivate si ferma con il codice di uscita 2 e indica cosa usare:

```text
$ procy tunnel web-01 443
Public ports are off in your organization. Use procy forward DEVICE PORT instead.
```

Per un elenco di IP richiesto dall’organizzazione, o per uno troppo ampio, stampa il messaggio del server. UDP richiede una porta pubblica: `procy forward` trasporta solo TCP.

## Dispositivi che rifiutano {#devices-that-refuse}

Un dispositivo può rifiutare alcune connessioni nel proprio `rport.conf` (vedi [cosa accetta il dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). In tal caso `procy` si ferma con il codice di uscita 2 e il messaggio del server, e non prova altre strade:

* **Un dispositivo che non accetta il procy delle persone:** "NAME doesn't accept connections from people's procy (its [connections] accept_people setting)." Nessun comando di `procy` lo raggiunge. Usa il sito web, se il dispositivo lo accetta.
* **Un dispositivo che non accetta connessioni create dal server** accetta comunque `procy forward`, `ssh` e `rdp`, cifrati dal tuo computer fino al dispositivo. Una connessione che non potrebbe essere cifrata fino al dispositivo viene rifiutata.

## Proxy {#proxies}

`procy` raggiunge il server tramite un proxy HTTPS, se ne imposti uno:

* `HTTPS_PROXY` (o `HTTP_PROXY`), per esempio `http://proxy.example.com:3128`, con `user:password@` se il proxy lo richiede. `NO_PROXY` elenca gli host da raggiungere senza proxy. Funzionano sia le maiuscole sia le minuscole.
* Su Windows, in assenza di queste variabili, viene usato il proxy impostato in Opzioni Internet. La configurazione automatica (script PAC, WPAD) non è supportata: imposta invece `HTTPS_PROXY`.
* Il proxy deve consentire connessioni WebSocket verso il tuo server Procy.
* Un proxy che ispeziona il TLS presenta un proprio certificato. Aggiungi il suo certificato CA all’archivio certificati del tuo computer, oppure indica il file con `PROCY_CA_FILE` (un file PEM con uno o più certificati).

## Script e token API {#scripts-and-api-tokens}

Con un [token API](/docs/api-and-cli/api-authentication/) al posto di un accesso, imposta `PROCY_HOST` e `PROCY_CREDENTIALS` come descritto in [procy-cli](/docs/api-and-cli/cli/#with-an-api-token). Il token richiede l’ambito **Lettura + scrittura**: i token di sola lettura non possono connettersi.

## Limiti {#limits}

* Ogni connessione è una connessione HTTPS (un WebSocket) verso il server. Su Procy in hosting il load balancer la chiude dopo 24 ore; `procy forward` continua ad ascoltare e la connessione successiva è una nuova connessione.
* Solo TCP. Per UDP usa un [tunnel su porta](/docs/remote-access/managing-tunnels/), dove la tua organizzazione consente le porte pubbliche.
* Al tuo computer serve solo la porta 443 in uscita verso il server Procy, nient’altro, a meno che i dati non vadano [direttamente al dispositivo](#straight-to-the-device). Vedi [requisiti di rete](/docs/hosted/network-requirements/).
