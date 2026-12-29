---
title: "Desktop remoto nel browser"
weight: 6
slug: remote-desktop
source_hash: 6875b6253802b0891ca54e3142373c059d7af3533a0ea56d6c16639a671609df
---
{{< toc >}}

Usa il desktop di un dispositivo Windows, o di un dispositivo Linux con `xrdp`, da qualsiasi browser, anche su un telefono. Non ti servono app, estensioni o tunnel, e il dispositivo non ha bisogno di porte aperte.

Procy in hosting mostra questa funzione dove è disponibile. Un server in self-hosting ha bisogno di `guacd` una volta sola, vedi [desktop remoti sul tuo server](/docs/self-hosting/remote-desktop/).

## Aprire un desktop remoto {#open-a-remote-desktop}

Apri il dispositivo e fai clic su **Desktop remoto**. **Altra connessione…** nel menu accanto serve per un’altra porta, un altro nome utente o un’altra macchina della rete del dispositivo.

Su Linux e macOS il pulsante apre un terminale. In quel caso il menu contiene **Desktop remoto** se il dispositivo ha una credenziale RDP, e **Altra connessione…** lo offre sempre come tipo.

Se il dispositivo ha una [credenziale](/docs/remote-access/terminal/#credentials) salvata di tipo RDP, l’accesso avviene subito. Altrimenti Procy chiede nome utente e password e, se hai il permesso `vault`, offre **Salva per questo dispositivo**. Scrivi un account di dominio come `DOMAIN\name` o `name@domain`. Le [chiavi SSH](/docs/remote-access/terminal/#your-own-ssh-keys) valgono solo per i terminali: non possono accedere a un desktop remoto.

**Ti servono:** il permesso `tunnels` e l’accesso al dispositivo (vedi [permessi](/docs/hosted/permissions-model/)).

**Il dispositivo ha bisogno di:**

* **Windows:** Desktop remoto attivato (**Impostazioni → Sistema → Desktop remoto**). Windows Home non lo include. L’account deve essere autorizzato ad accedere da remoto e avere una password.
* **Linux:** `xrdp`.
* Il client Procy deve consentire la connessione: la sua impostazione `tunnel_allowed` si applica come per i tunnel.

Un dispositivo il cui `rport.conf` contiene `accept_from_server = false` non lascia entrare il sito web (vedi [cosa accetta il dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). La sua pagina mostra allora **Desktop remoto** disattivato, con il comando da usare invece dal tuo computer: `procy rdp NAME`. Questo apre la tua app di desktop remoto e non richiede SSH, né sul tuo computer né sul dispositivo. Un desktop comunque rifiutato mostra "NAME doesn't accept connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your computer: procy rdp NAME." Vedi [connettersi con procy](/docs/remote-access/connecting-with-procy/).

Windows ha un desktop per ogni utente: se accedi come una persona che ha già effettuato l’accesso altrove, anche alla macchina stessa, prendi il controllo di quel desktop.

## Tastiera, mouse e appunti {#keyboard-mouse-and-clipboard}

* **Dimensioni.** Il desktop segue le dimensioni della tua finestra. Una dimensione fissa si imposta nelle impostazioni; **Dimensioni reali** nel menu la mostra senza ridimensionamento.
* **Tasti.** I tasti vanno al desktop. Quelli che il browser o il sistema tengono per sé, come Ctrl+Alt+Canc, Alt+Tab e il tasto Windows, si trovano nel menu del pulsante della tastiera. Su un Mac, Command con C, V, X, A o Z funziona come Ctrl.
* **Layout della tastiera.** Il layout nelle impostazioni deve essere quello del desktop remoto. La prima scelta viene fatta in base alla lingua del browser. Un layout indicato nella credenziale ha la precedenza.
* **Uscire dal desktop** solo con la tastiera: premi insieme Ctrl, Alt e Maiusc e rilasciali. Lo stato attivo passa alla barra in alto.
* **Appunti.** Incolla con Ctrl+V: solo in quel momento il testo dei tuoi appunti arriva al desktop. Quando sul desktop viene copiato del testo, Procy chiede conferma prima di sostituire i tuoi appunti. **Sempre** smette di chiedere finché la scheda non viene chiusa. Solo testo, fino a 256 KB; file e immagini non vengono copiati.
* **L’audio** è disattivato finché non lo attivi nelle impostazioni.

### Su telefono o tablet {#on-a-phone-or-tablet}

| Gesto | Muovi il puntatore (predefinito) | Tocco diretto |
| --- | --- | --- |
| muovere un dito | muove il puntatore, come su un touchpad | sposta l’immagine, o scorre se la vedi tutta |
| toccare | fa clic dove si trova il puntatore | fa clic in quel punto |
| tenere premuto, o toccare con due dita | clic destro | clic destro |
| tenere premuto, poi muovere | trascina | trascina |
| due dita | scorrere, o zoom avvicinando le dita | scorrere, o zoom avvicinando le dita |

La barra in basso contiene la tastiera, la modalità di puntamento e i tasti che un telefono non ha.

## Impostazioni {#settings}

Il pulsante delle impostazioni modifica la finestra aperta. **Salva come predefinito** le mantiene per tutte; le impostazioni predefinite si trovano anche in **Impostazioni → Profilo → Preferenze**.

## Quando la connessione cade {#when-the-connection-drops}

La scheda si riconnette da sola, e lo stesso accade se la ricarichi. Per farlo Procy accede di nuovo, per un massimo di 5 minuti, con la password che hai usato. Questa viene conservata solo nella memoria del server. Se si trattava di una credenziale salvata che nel frattempo è stata modificata o eliminata, o che non puoi più usare, la sessione invece termina.

I programmi sul desktop di solito continuano a funzionare dopo la fine di una sessione, perché la macchina mantiene il desktop. Per chiuderli, esci dal desktop stesso.

Una sessione termina quando:

* fai clic su **Disconnetti** o esci dal desktop;
* qualcun altro accede allo stesso desktop;
* esci da Procy, perdi il permesso o l’accesso al dispositivo, oppure la tua organizzazione viene sospesa (entro un minuto);
* nulla è cambiato sullo schermo e nessuno ha fatto nulla per 30 minuti, oppure tu non hai fatto nulla per 12 ore;
* il server si riavvia o il dispositivo va offline.

Terminali e desktop remoti si contano insieme: ogni utente può averne 10 aperti. Anche il server ha un limite per i desktop remoti, e un singolo utente o una singola organizzazione ne ottiene solo una parte. Quando il limite viene raggiunto, Procy lo segnala. In tal caso, un desktop la cui scheda è stata chiusa libera il posto per uno nuovo dopo 30 secondi.

## È davvero quella macchina? {#is-it-really-that-machine}

Le macchine con Desktop remoto hanno un certificato. Procy lo memorizza la prima volta, come fa con le chiavi host SSH, e lo verifica **prima** di inviare una password. Se è diverso, Procy si ferma e mostra entrambe le impronte digitali.

Windows rinnova da solo il proprio certificato, per impostazione predefinita ogni 6 mesi, quindi questo accadrà anche senza alcun attacco. Confronta la nuova impronta con quella della macchina: esegui questo comando sulla macchina in PowerShell come amministratore.

```powershell
$t = (Get-CimInstance -Namespace root/cimv2/TerminalServices Win32_TSGeneralSetting).SSLCertificateSHA1Hash
$c = Get-ChildItem Cert:\LocalMachine -Recurse | Where-Object Thumbprint -eq $t | Select-Object -First 1
[BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($c.RawData)).Replace('-', ':').ToLower()
```

Per accettare il nuovo certificato serve il permesso `vault`. Un certificato emesso dalla tua autorità di certificazione e rinnovato da te evita sorprese.

### Autenticazione a livello di rete (NLA) {#network-level-authentication-nla}

Con NLA la password viene dimostrata alla macchina e verificata prima che venga avviato un desktop. Windows la usa, a meno che qualcuno non l’abbia disattivata. Procy la esige per Windows e per le macchine dietro un dispositivo, e senza di essa non invia la password.

`xrdp` non ha NLA. In questo caso la password passa attraverso la connessione cifrata verso la macchina di cui è stato verificato il certificato. Procy lo accetta per un dispositivo Linux. Per un’altra macchina, o per un Windows senza NLA, consentilo nella credenziale (**Consenti una macchina senza NLA**) o in **Altra connessione…**. È meglio attivare NLA.

Senza NLA, Procy non può sapere se una password che hai digitato era corretta. Se la salvi ed era sbagliata, il desktop la chiede di nuovo: modificala nella scheda **Impostazioni → Credenziali e metadati** del dispositivo. Per lo stesso motivo una password di questo tipo non sostituisce mai una già salvata.

Le macchine che offrono solo la vecchia cifratura RDP, senza TLS, vengono rifiutate.

{{< hint type=tip >}}
Chi controlla il dispositivo può intercettare una password digitata sul suo desktop e, senza NLA, anche una inviata al dispositivo. Usa un account con i soli diritti necessari.
{{< /hint >}}

## Con un’approvazione di desktop registrato {#with-an-approval-of-a-recorded-desktop}

Su un dispositivo che richiede [una richiesta di accesso approvata](/docs/remote-access/access-requests/), un’approvazione di [desktop remoto registrato](/docs/remote-access/access-requests/#recorded-remote-desktop-only) apre il desktop qui, e solo qui: viene sempre registrato, anche dove l’organizzazione non registra i desktop, e ne vieni informato prima che venga mostrato qualsiasi cosa. Se il server al momento non può registrarlo, il desktop non si apre e ne vedi il motivo. Termina quando la registrazione si interrompe o l’approvazione termina. Gli appunti sono disattivati in entrambe le direzioni, perché non vengono registrati. Con un’approvazione di questo tipo VNC, `procy rdp` e i tunnel restano chiusi.

## Registro di audit {#audit-log}

Il registro di audit registra l’inizio e la fine di ogni sessione, con l’utente, il dispositivo e la credenziale. Ciò che viene digitato non viene mai registrato; ciò che viene mostrato viene registrato solo quando l’organizzazione [registra i desktop remoti](/docs/remote-access/session-recording/#remote-desktops). La connessione compare anche nell’[attività dei tunnel](/docs/remote-access/tunnel-activity/) con il tuo indirizzo IP.

## Se non funziona {#if-it-doesnt-work}

* **Nessun desktop remoto ha risposto:** verifica che Desktop remoto sia attivo, che la porta sia corretta (3389) e che il firewall del dispositivo e `tunnel_allowed` del client lascino passare la connessione.
* **Accesso non accettato:** controlla nome utente, dominio e password. L’account deve far parte del gruppo "Utenti desktop remoto" o essere un amministratore, e non avere una password vuota o scaduta. `xrdp` mostra una propria finestra di accesso al posto di questo messaggio.
* **Nessuna autenticazione a livello di rete:** attiva NLA sulla macchina, oppure vedi sopra.
* **Caratteri sbagliati:** la tastiera nelle impostazioni deve corrispondere al layout del desktop remoto.
* **Il server è occupato:** è stato raggiunto il limite di desktop remoti del server. Riprova più tardi, oppure rivolgiti a chi lo gestisce.

### Cosa non è supportato {#what-isnt-supported}

Le macchine che inoltrano la connessione a un’altra macchina o ne chiedono una seconda: le farm con un connection broker e l’accesso remoto di GNOME (`gnome-remote-desktop`). Apri direttamente la macchina finale, oppure usa una tua app.

Per usare invece una tua app, scegli **Apri nella mia app di desktop remoto** nel menu del dispositivo.
