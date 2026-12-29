---
title: "Terminale nel browser"
weight: 5
slug: terminal
source_hash: e49020e767853b84725760de4a11215920a95751cf32ef572b29b4666905ee09
---
{{< toc >}}

Apri un terminale su un dispositivo da qualsiasi browser, anche su un telefono. Non ti servono client SSH, estensioni o app, né porte aperte: la connessione usa quella che il client Procy tiene già aperta.

## Aprire un terminale {#open-a-terminal}

Apri il dispositivo e fai clic su **Terminale**. La sessione si apre in una nuova scheda del browser, oppure a schermo intero nella stessa scheda su un telefono. Se funziona una delle [tue chiavi SSH](#your-own-ssh-keys) o una credenziale salvata, l’accesso avviene subito. Altrimenti Procy chiede nome utente e password e, se hai il permesso `vault`, offre **Salva per questo dispositivo**.

Se il server SSH chiede altro, come un codice monouso o una nuova password al posto di una scaduta, Procy mostra la sua domanda. Una password salvata viene fornita solo come risposta a una domanda che chiede la password.

Il menu accanto al pulsante contiene **Altra connessione…** per un’altra porta, un altro nome utente, una delle tue chiavi SSH o un’altra macchina della rete del dispositivo.

I dispositivi Windows hanno come pulsante principale [**Desktop remoto**](/docs/remote-access/remote-desktop/). La maggior parte di essi non ha un server SSH, quindi **Terminale** compare nel menu accanto solo quando per il dispositivo è salvata una credenziale SSH.

**Ti servono:** il permesso `tunnels` e l’accesso al dispositivo (vedi [permessi](/docs/hosted/permissions-model/)). **Il dispositivo ha bisogno** di un server SSH in esecuzione. Su Windows si tratta della funzionalità facoltativa "Server OpenSSH". Il client Procy deve consentire la connessione: la sua impostazione `tunnel_allowed` si applica ai terminali come ai tunnel.

Un dispositivo il cui `rport.conf` contiene `accept_from_server = false` non lascia entrare il sito web (vedi [cosa accetta il dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). La sua pagina mostra allora **Terminale** e **File** disattivati e, da copiare, il modo per entrare dal tuo computer: `procy ssh NAME`, oppure `procy rdp NAME` per un dispositivo Windows. Un terminale comunque rifiutato mostra "NAME doesn't accept connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your computer: …" e non viene ritentato. Vedi [connettersi con procy](/docs/remote-access/connecting-with-procy/).

I server SSH molto vecchi, come quelli che conoscono solo `diffie-hellman-group1-sha1` o i cifrari CBC, vengono rifiutati perché la loro cifratura può essere violata. Aggiornali, oppure raggiungili da un’altra macchina.

### Usare invece il tuo client SSH {#use-your-own-ssh-client-instead}

Scegli **Apri nella mia app SSH** nello stesso menu. Procy apre un tunnel per il tuo indirizzo IP e avvia il tuo client SSH con il nome utente salvato; vedi [aprire un dispositivo nella tua app](/docs/remote-access/managing-tunnels/#open-a-device-in-your-own-app). Per fare in modo che **Terminale** faccia questo, imposta **Apri le sessioni in** in **Impostazioni → Profilo → Preferenze**.

## Credenziali {#credentials}

I dati di accesso di un dispositivo si trovano nella sua scheda **Impostazioni → Credenziali e metadati**, nel riquadro **Credenziali**: un nome utente con una password o una chiave privata, oppure solo un nome utente.

| Se vuoi | Ti servono |
| --- | --- |
| aprire un terminale con una credenziale salvata | `tunnels`, l’accesso al dispositivo e l’appartenenza al gruppo di utenti della credenziale, se ne ha uno |
| vedere una password salvata, oppure aggiungere, modificare o eliminare credenziali | `vault` e il gruppo di utenti della credenziale, se ne ha uno |

* **Usare non significa vedere.** Chi ha `tunnels` può accedere con una password salvata senza che gli venga mostrata.
* **Ogni volta che una password viene mostrata**, viene annotato nel registro di audit. Le chiavi private possono essere sostituite ma non vengono mai mostrate.
* **Una password salvata viene inviata solo al proprio indirizzo:** il dispositivo stesso, oppure l’host e la porta salvati con la credenziale. La password per un altro indirizzo viene sempre chiesta.
* **Viene provata per prima la credenziale predefinita**, poi le altre, al massimo tre tentativi. Le tue chiavi SSH vengono prima di esse e non contano come tentativi. Se scegli tu una credenziale o una chiave, viene provata solo quella.
* **Un primo comando** salvato con una credenziale (con l’API: `first_command`) viene digitato nella shell solo se il dispositivo non ha chiesto nient’altro che la password o la chiave privata della credenziale stessa. Non viene eseguito quando hai effettuato l’accesso con la tua chiave, hai digitato una password o un codice monouso, o ti è stato chiesto qualcos’altro. Procy non può sapere se il dispositivo ha verificato la password e ha anche atteso, senza dirlo, la tua approvazione su un telefono: in quel caso il comando viene eseguito.
* Le credenziali vengono eliminate insieme al dispositivo e quando il dispositivo passa a un’altra organizzazione.

{{< hint type=tip >}}
Chi controlla il dispositivo può intercettare una password inviata al dispositivo. Una chiave privata non ha questo problema, quindi preferisci le chiavi.
{{< /hint >}}

### Spostare le voci `ssh-user` e `ssh-pass` {#move-ssh-user-and-ssh-pass-entries}

Le versioni precedenti conservavano il nome utente SSH in una voce della [cassaforte](/docs/automation/vault/) chiamata `ssh-user`. Funziona ancora: un dispositivo senza credenziale SSH la usa. Se c’è anche una voce `ssh-pass`, viene usata solo per le persone con il permesso `vault`.

Per trasformarle in una credenziale, scegli **Sposta nelle credenziali** nella scheda **Impostazioni → Credenziali e metadati** del dispositivo. Per l’intera organizzazione, usa l’API. Esamina prima il risultato di una prova a vuoto:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/credentials/convert-legacy" \
  -H 'Content-Type: application/json' --data-raw '{"dry_run": true}' | jq
```

Poi eseguila con `"dry_run": false`. I dispositivi che hanno una credenziale SSH vengono saltati, quindi puoi eseguirla di nuovo. Le vecchie voci restano finché non le elimini.

{{< hint type=important >}}
Spostare una password consente a più persone di usarla: da quelle con il permesso `vault` a tutti coloro che possono aprire tunnel verso il dispositivo. Imposta un gruppo di utenti sulla credenziale per limitarlo.
{{< /hint >}}

## File {#files}

In un terminale aperto, fai clic su **File** per vedere accanto i file del dispositivo. Puoi aprire cartelle, caricare e scaricare file, creare cartelle, rinominare ed eliminare. Per caricare, scegli i file oppure trascinali sul pannello. Puoi anche digitare un percorso, come `/var/log` o `~/backup`.

Il pannello usa la connessione SSH del terminale stesso (SFTP), quindi sei lo stesso utente del terminale, con gli stessi diritti: `sudo` nel terminale non cambia ciò che può fare il pannello dei file. Il server SSH del dispositivo deve offrire SFTP, come fa di solito OpenSSH.

* **I file possono avere qualsiasi dimensione.** Vengono eseguiti fino a 4 trasferimenti contemporaneamente e nel frattempo il terminale resta utilizzabile.
* **Tieni aperto il terminale.** Un trasferimento si interrompe quando il suo terminale termina, anche nel caso di un download che il browser mostra nel proprio elenco. Un trasferimento interrotto non può essere ripreso, solo ricominciato.
* **Un caricamento è completo oppure non c’è.** Finché non è terminato, è un file nascosto che termina con `.part`, accanto alla sua posizione finale. Se il terminale termina o il dispositivo va offline a metà, quel file resta; eliminalo tu. L’eccezione: dove puoi scrivere un file ma non la sua cartella, viene scritto direttamente il file stesso, che resta incompleto se il caricamento si interrompe.
* **Prima di sostituire un file viene chiesta conferma.** Il nuovo file mantiene i permessi di quello vecchio. La rinomina non sostituisce mai nulla.
* **Si possono eliminare solo le cartelle vuote.** Per un’intera cartella, usa `rm -r` nel terminale.

I trasferimenti contano ai fini del limite di trasferimento del tuo piano, come i dati del terminale stesso.

## Le tue chiavi SSH {#your-own-ssh-keys}

Con una tua chiave accedi come te stesso e nessuna password viene condivisa. La conservi in **Impostazioni → Profilo → Chiavi SSH** e funziona nel terminale su ogni dispositivo che conosce la sua parte pubblica.

1. Scegli **Genera una chiave**, oppure **Importa una chiave** che hai già, in formato OpenSSH o PEM. Una chiave PuTTY (`.ppk`) va prima convertita: in PuTTYgen, scegli **Conversions → Export OpenSSH key**. Una chiave RSA deve avere almeno 2048 bit.
2. Assegnale un nome. Un **nome utente** serve solo se accedi ovunque con lo stesso. Senza, Procy usa quello che hai usato l’ultima volta sul dispositivo, poi quello della credenziale predefinita del dispositivo.
3. Copia la chiave pubblica sui tuoi dispositivi. Apri un terminale con una credenziale salvata e scegli **Aggiungi la mia chiave a questo dispositivo** nel suo menu: la chiave viene aggiunta a `~/.ssh/authorized_keys` dell’account con cui hai effettuato l’accesso. Oppure copia la chiave pubblica e aggiungila tu, per esempio su Windows, o dove `sshd_config` indica un altro file.

Viene provata per prima una tua chiave che ha funzionato di recente sul dispositivo, altrimenti la tua chiave predefinita, poi un’altra delle tue, poi la credenziale del dispositivo. Se la tua chiave non è stata accettata, il terminale lo segnala e indica quale accesso ha funzionato. Per i cinque minuti successivi Procy può saltare quella chiave con quel nome utente su questo dispositivo: un dispositivo può bloccare chi viene rifiutato troppo spesso. Per lo stesso motivo salta le tue chiavi per alcuni secondi quando diversi accessi a un dispositivo sono appena falliti. Scegli la chiave nel modulo di accesso per provarla comunque. In quel caso, come una password che digiti, potrebbe attendere fino a 15 secondi prima di essere inviata.

### Uso con procy ssh {#use-with-procy-ssh}

Una chiave con **Usa con procy ssh** attivato consente l’accesso anche per `procy ssh` sul tuo computer. La chiave privata resta sul server: quando il tuo client SSH accede, Procy firma per lui quella singola richiesta. Una chiave generata ha l’opzione attiva; una importata, che potresti usare anche altrove, l’ha disattivata finché non la attivi. Procy firma solo una richiesta di accesso a un dispositivo a cui puoi connetterti in quel momento, al massimo 20 al minuto per chiave, e registra ciascuna nel registro di audit. Per una chiave con passphrase, `procy ssh` la chiede.

### Chi può usare una chiave {#who-can-use-a-key}

Solo tu, quando hai effettuato l’accesso a Procy. La chiave privata è conservata cifrata sul server e non viene mai mostrata né inviata a nessuno, né a te né ai dispositivi. I token API non possono usare le tue chiavi.

* **Gli amministratori** possono vedere il nome, l’impronta digitale e l’ultimo utilizzo di una chiave, e possono rimuoverla (**Impostazioni → Utenti → Chiavi SSH**). Non possono usarla.
* **Quando qualcun altro potrebbe accedere come te, le tue chiavi senza passphrase vengono eliminate.** Procy le elimina quando:
  * un amministratore reimposta la tua password, modifica le tue impostazioni di autenticazione a due fattori o scollega il tuo account Google o Microsoft;
  * un amministratore ti consente di mantenere una password che avresti dovuto cambiare;
  * il tuo nome di accesso cambia, anche se lo cambi tu;
  * modifichi la tua password o le impostazioni di autenticazione a due fattori con un token API o con l’autenticazione di base, senza aver effettuato l’accesso;
  * modifichi una password che ti ha dato qualcun altro, o che hai scelto prima che il tuo server avesse questa funzione, in una sessione diversa da quella in cui hai aggiunto le chiavi. Il modulo della password nel tuo profilo indica le chiavi che verranno eliminate e quante ne verranno eliminate nelle tue altre organizzazioni.
* **Controlla le chiavi rimaste** dopo aver cambiato una password che ti aveva dato qualcuno. Chi ha effettuato l’accesso con essa potrebbe aver aggiunto una chiave con una propria passphrase. Elimina ciò che non riconosci e non aggiungerlo mai a un dispositivo.
* **Potrebbe servirti una passphrase.** Qualcun altro potrebbe conoscere la tua password se te l’ha data un amministratore, o se l’hai scelta prima che il tuo server avesse questa funzione: in tal caso Procy rifiuta una chiave senza passphrase. Assegnale una passphrase, il che mantiene anche le chiavi che hai. Oppure cambia prima la password e aggiungi la chiave prima di uscire; questo elimina le tue chiavi precedenti senza passphrase, in tutte le tue organizzazioni. Dopo un nuovo accesso, lo stesso vale per la chiave successiva: Procy non può sapere se hai scelto la password tu stesso o se l’hai ricevuta da qualcuno.
* **La tua prima chiave senza passphrase chiude le tue altre sessioni.** Se Procy indica che hai effettuato l’accesso prima che cambiasse il tuo modo di accedere, esci e accedi di nuovo. È anche il messaggio che compare se il server non è riuscito a registrare come hai effettuato l’accesso, come indica il suo log.
* **Una passphrase** protegge la chiave anche in quel caso, e in una copia rubata dei dati del server. Procy non la memorizza: il terminale la chiede e può ricordarla finché non chiudi o ricarichi la scheda. Non può essere recuperata né modificata. Se la dimentichi, elimina la chiave e aggiungine una nuova.
* **Ogni organizzazione ha la propria copia.** Con **Aggiungi anche alle mie altre organizzazioni** la aggiungi a tutte in una volta. Le tue chiavi in un’organizzazione vengono eliminate quando la lasci.

Elimina gli utenti nell’interfaccia web o con l’API. Su un server standalone, `rportd user delete`, o l’eliminazione di un utente direttamente nel database degli utenti, non raggiunge le sue sessioni e le sue chiavi, che passerebbero a chi in seguito ricevesse lo stesso nome utente.

L’eliminazione di una chiave non chiude i terminali aperti né i loro pannelli dei file, e i dispositivi mantengono la chiave pubblica finché non la rimuovi da `authorized_keys` sul dispositivo.

## Impostazioni {#settings}

Dimensione del carattere, colori, cursore, cronologia di scorrimento, copia alla selezione e supporto per gli screen reader si trovano nelle impostazioni del terminale stesso e, come valori predefiniti per tutti i terminali, in **Impostazioni → Profilo → Preferenze**.

## Quando la connessione cade {#when-the-connection-drops}

Una sessione prosegue per 5 minuti senza il tuo browser, per esempio quando un telefono si blocca o cambia rete. La scheda si riconnette da sola e riprende da dove era rimasta, e lo stesso accade se la ricarichi.

Una sessione termina quando:

* fai clic su **Disconnetti** o esci dalla shell;
* esci da Procy, perdi il permesso o l’accesso al dispositivo, oppure la tua organizzazione viene sospesa (entro un minuto);
* non è stato inviato nulla in nessuna direzione per 30 minuti, oppure non hai digitato nulla per 12 ore;
* il server si riavvia o il dispositivo va offline.

Ogni utente può avere 10 sessioni aperte, terminali e desktop remoti insieme. Usa `screen` o `tmux` sul dispositivo per il lavoro che deve sopravvivere a una sessione.

## Quando l’identità del dispositivo è cambiata {#when-the-devices-identity-changed}

Procy memorizza la chiave host SSH di ogni dispositivo la prima volta che si connette. Se in seguito la chiave è diversa, Procy si ferma prima di inviare una password e mostra entrambe le impronte digitali. È normale dopo una reinstallazione del dispositivo. Se non è stato reinstallato, scopri prima il motivo. Per accettare la nuova chiave serve il permesso `vault`.

## Registrazione {#recording}

Un’organizzazione può registrare i propri terminali nel browser: ciò che mostra lo schermo, compreso il testo digitato che la shell ripete a video, e le dimensioni del terminale. Il terminale lo segnala prima di connettersi e la sua barra mostra **Registrata**. Comandi, script, il pannello dei file, le unità, i desktop remoti e le connessioni tramite `procy connect`, `ssh` o un tunnel non vengono registrati. Vedi [registrazione delle sessioni del terminale](/docs/remote-access/session-recording/).

## Registro di audit {#audit-log}

Il registro di audit registra l’inizio e la fine di ogni sessione, con l’utente, il dispositivo e la credenziale o l’impronta digitale della chiave SSH. Vengono registrate anche l’aggiunta, l’uso e l’eliminazione di una chiave SSH. Ciò che è stato digitato o mostrato non viene registrato. Ogni file caricato, scaricato, rinominato o eliminato nel pannello dei file viene elencato con percorso e dimensione, anche se il trasferimento non è riuscito; il suo contenuto non viene registrato. La connessione compare anche nell’[attività dei tunnel](/docs/remote-access/tunnel-activity/) con il tuo indirizzo IP.

## Impostazioni in self-hosting {#self-hosted-settings}

Il terminale non richiede alcuna configurazione. Per modificare per quanto tempo le sessioni possono restare inutilizzate, imposta nella sezione `[server]` di `rportd.conf`:

```toml
[server]
  ## termina una sessione dopo questo tempo senza traffico in nessuna direzione
  remote_session_idle_timeout = "30m"
  ## termina una sessione dopo questo tempo senza input
  remote_session_input_timeout = "12h"
```

Dietro un reverse proxy, lascia che i websocket sotto `/api/v1/ws/` restino aperti a lungo, per esempio con `proxy_read_timeout 24h;` in nginx. Un proxy che li interrompe prima causa solo una breve riconnessione.

Per il pannello dei file, il proxy deve inoltrare i file man mano che arrivano, senza limiti di dimensione né una propria copia. In nginx:

```nginx
location /api/v1/remote-sessions/ {
  proxy_pass http://127.0.0.1:3000;
  client_max_body_size 0;
  proxy_request_buffering off;
  proxy_buffering off;
}
```

Prima di aggiornare un server che conserva i propri dati in SQLite, copia `clients.db` e `api_sessions.db` dalla sua directory dei dati: una versione precedente non si avvia con i file aggiornati.

Su un server standalone la [cassaforte](/docs/automation/vault/#self-hosted-initialize-unlock-and-lock) deve essere sbloccata per usare o salvare password e chiavi, comprese le tue chiavi SSH. Mentre è bloccata, Procy chiede la password.

Se modifichi la password o l’indirizzo per l’autenticazione a due fattori di un utente con il comando `rportd user` o nel database degli utenti, le chiavi SSH dell’utente senza passphrase diventano inutilizzabili da quel momento, in tutte le organizzazioni, e vengono eliminate al successivo accesso. Attivare o disattivare l’accesso a due fattori nella configurazione ha lo stesso effetto per gli utenti che hanno salvato un indirizzo o un’app di autenticazione.

In un [cluster](/docs/self-hosting/postgres/), aggiorna i processi dei dispositivi prima dei processi dell’API. Fino ad allora il terminale indica che il server è in fase di aggiornamento. Aggiorna tutti i processi dell’API prima che le persone aggiungano chiavi SSH: uno meno recente non le elimina quando reimposta una password. Con più processi dell’API, il load balancer deve inviare un browser sempre allo stesso processo (affinità tramite cookie), altrimenti una sessione caduta non può essere ripresa e il pannello dei file non trova il suo terminale.
