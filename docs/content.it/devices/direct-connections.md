---
title: "Connessioni dirette"
weight: 28
slug: direct-connections
source_hash: e7194d025a1698c20ca2c356967d3de3e4633b0b9b42448948d4ebbe0f36e04d
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Le connessioni dirette richiedono la versione 0.52.0 o successiva del client Procy sul dispositivo. `procy` sul tuo
computer richiede la versione 1.17.0. La versione 0.53.0 del client e la 1.18.0 di `procy` sono più veloci, e con quel client i dati
delle pagine web possono passare da Procy quando non c’è una via diretta.
{{< /hint >}}

Con una connessione diretta, i dati vanno direttamente tra i suoi due capi, cifrati dall’uno all’altro. Si parla anche di
connessione punto a punto. Procy si limita a mettere in contatto i due: inoltra una breve richiesta e la relativa risposta. **I
dati stessi non passano da Procy.** Quando entrambi i capi sono nella stessa rete, i dati non ne escono, e la velocità della linea internet
non conta. Vedi [quando la via diretta è più veloce](#how-fast-it-is).

Questa pagina è per gli amministratori di un’organizzazione in Procy e per chi gestisce la rete di una sede. Questi ultimi
trovano ciò che serve loro in [che cosa deve consentire la rete](#what-the-network-must-allow).

## Che cosa può andare direttamente {#what-can-go-directly}

| Connessione | Dove la scegli | Se non c’è una via diretta |
| --- | --- | --- |
| [Tra due dispositivi](/docs/remote-access/tunnels-between-devices/) | nel tunnel, o nel [profilo dei dispositivi](/docs/devices/device-profiles/#tunnels) da cui proviene | a tua scelta: tramite Procy, oppure nessuna connessione |
| [Da un computer con `procy`](/docs/remote-access/connecting-with-procy/#straight-to-the-device) | per l’organizzazione, o nel comando | a tua scelta, come sopra |
| [Da pagine web](#tunnels-from-web-pages) della tua applicazione a un programma su un dispositivo | nel tunnel; l’applicazione può consentire meno | a tua scelta, come sopra |

Ci sono tre scelte:

| Scelta | Nell’API | Cosa fa |
| --- | --- | --- |
| **Tramite il server Procy** | `relay` | Come sempre. Funziona su ogni rete che consente ai dispositivi di raggiungere Procy. È la scelta predefinita. |
| **Direttamente quando possibile** | `direct_first` | Diretta dove le reti lo consentono, altrimenti tramite il server Procy. |
| **Solo direttamente** | `direct` | Mai tramite il server Procy. Dove le reti non consentono una connessione diretta, la connessione non c’è. |

Con **Direttamente quando possibile**, la prima connessione può attendere fino a 4 secondi mentre ci prova. Se di recente il
dispositivo non è stato raggiunto direttamente, attende solo un secondo, e il tentativo continua in background. Vedi
[quali dispositivi possono connettersi direttamente](#which-devices-can-connect-directly).

In ogni caso, i dati sono cifrati da un capo all’altro: il server Procy inoltra ciò che non può leggere.

Con `procy` possono andare direttamente: `ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` e `connect`.

Restano sul server Procy: le porte pubbliche, perché sono porte di quel server; le pagine del sito per il terminale, il desktop
remoto e i file; e `procy mount`, perché è il server che accede al dispositivo al suo posto.

**Tutto questo si imposta in Procy, e niente sui dispositivi.** Le modifiche raggiungono un dispositivo connesso entro pochi
secondi, senza riavvio.

## Che cosa deve consentire la rete {#what-the-network-must-allow}

Spesso non c’è nulla da cambiare. Entrambi i capi chiedono a un server su Internet il proprio indirizzo esterno (questo si chiama
STUN) e poi si inviano pacchetti dall’interno. La maggior parte dei router lascia entrare le risposte.

**In uscita**, dalla rete di ciascun capo:

| Da | Destinazione | Porta | Motivo |
| --- | --- | --- | --- |
| Dispositivo | `connect.procy.sh` | TCP 80 o 443 | La connessione del dispositivo a Procy, vedi i [requisiti di rete](/docs/hosted/network-requirements/#devices-the-procy-client) |
| Computer e browser | `procy.sh` | TCP 443 | La messa in contatto |
| Tutti | `us-central1.connect.procy.sh`, `us-east1.connect.procy.sh` | UDP 3478 | Conoscere l’indirizzo esterno (STUN) |
| Tutti | qualsiasi | UDP, qualsiasi porta | La connessione diretta stessa |

Questi sono i nomi di Procy in hosting. Per il tuo server, usa i nomi nelle sue [impostazioni](#on-your-own-server). Gli
indirizzi fissi sono in [requisiti di rete](/docs/hosted/network-requirements/#if-your-firewall-allows-ip-addresses-only).

**In entrata**, nulla, a meno che i router non siano troppo restrittivi. Alcuni router e firewall usano un’altra porta esterna per
ogni destinazione (NAT simmetrico), cosa comune nelle reti aziendali. Quando entrambi i capi hanno un router di questo tipo,
oppure uno ce l’ha e l’altro lascia entrare solo mittenti noti, i due non riescono a trovarsi. In tal caso
[inoltra una porta UDP](#forward-a-port) al dispositivo.

### Inoltrare una porta {#forward-a-port}

Una porta UDP basta per tutte le connessioni dirette di un dispositivo, di ogni tipo. La regola sul router o sul firewall:

| Regola | Valore |
| --- | --- |
| Protocollo | UDP |
| Porta esterna | una porta a tua scelta, per esempio 7651 |
| Inoltra a | l’indirizzo interno del dispositivo, e lì una porta UDP libera, per esempio 7651 |
| Origini consentite | qualsiasi indirizzo, se le persone o i browser possono trovarsi ovunque; altrimenti gli indirizzi degli altri capi |

Poi comunicalo a Procy: apri la pagina del dispositivo, scheda **Tunnel**, riquadro **Connessioni dirette**, e scegli
**Configura** accanto a **Porta UDP inoltrata**.

- **Porta UDP del dispositivo**: quella a cui porta la regola.
- **Porta esterna**: solo se è diversa.
- **Indirizzi pubblici della sede**: di solito vuoto, perché Procy trova l’indirizzo da sé. Se la sede ha più linee Internet o
  più indirizzi esterni, inserisci quelli da cui la porta viene inoltrata.

Il salvataggio chiude le connessioni dirette aperte del dispositivo; quelle nuove usano la porta.

Lato rete, fai attenzione a queste tre cose:

- **Assegna al dispositivo un indirizzo fisso** nella sua rete, altrimenti un giorno la regola porterà altrove.
- **Anche il firewall del dispositivo stesso** deve lasciar entrare la porta:

  ```sh
  sudo ufw allow 7651/udp                                                         # Ubuntu, Debian con ufw
  sudo firewall-cmd --permanent --add-port=7651/udp && sudo firewall-cmd --reload # Red Hat e altri con firewalld
  ```

  Su Windows, in PowerShell come amministratore:

  ```powershell
  New-NetFirewallRule -DisplayName 'Procy direct connections' -Direction Inbound -Action Allow `
    -Protocol UDP -LocalPort 7651 -Program 'C:\Program Files\rport\rport.exe'
  ```

- **Ciò che il dispositivo invia da quella porta** deve uscire con lo stesso indirizzo e la stessa porta esterni che vengono
  inoltrati. La maggior parte dei router lo fa da sé. In una sede con più indirizzi esterni potresti dover aggiungere una regola
  di NAT in uscita (di origine) per la porta.

Con IPv6 non si inoltra nulla. Se il tuo firewall blocca IPv6 in entrata, puoi aprire la stessa porta UDP verso il dispositivo.

### Più dispositivi dietro un solo router {#several-devices-behind-one-router}

Ogni dispositivo ha bisogno di una propria porta esterna. La porta sul dispositivo può essere la stessa:

| Esterno | Inoltrato a | In Procy, per quel dispositivo |
| --- | --- | --- |
| `203.0.113.10`, UDP 7651 | `10.1.0.2`, UDP 7651 | porta UDP 7651 |
| `203.0.113.10`, UDP 7652 | `10.1.0.3`, UDP 7651 | porta UDP 7651, porta esterna 7652 |

### Che cosa espone la porta aperta {#what-the-open-port-exposes}

- **Risponde solo a connessioni annunciate.** Ognuna deve prima essere annunciata tramite Procy, che verifica chi la chiede.
  Tutto il resto che arriva alla porta non riceve alcuna risposta, quindi una scansione delle porte non può sapere che lì c’è
  qualcosa.
- **Porta solo a ciò che è impostato in Procy.** Una pagina web raggiunge un solo programma, un tunnel tra dispositivi la sua
  unica destinazione, e una persona ciò che il suo accesso consente. Il dispositivo verifica di nuovo ciò che le sue
  impostazioni rifiutano.
- **Tutto il traffico è cifrato** tra i due capi, e ciascuno verifica la chiave dell’altro.
- **Non dà accesso di manutenzione.** Attraverso la porta nessuno può accedere al dispositivo o a Procy. La connessione che Procy
  stesso usa per il dispositivo è un’altra, che il dispositivo apre dall’interno.
- **I log** non contengono indirizzi esterni, né token, né alcun dato.

## Tra dispositivi {#between-devices}

Crea o modifica un [tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices) e, in
**Percorso dei dati**, scegli **Direttamente quando possibile** o **Solo direttamente**. In un profilo dei dispositivi la scelta si
trova nel modulo del tunnel e vale per il tunnel di ogni dispositivo. Entrambi i dispositivi richiedono il client Procy 0.52.0;
con uno più vecchio, **Direttamente quando possibile** passa dal server Procy e **Solo direttamente** indica che il dispositivo
va aggiornato.

Tutto il resto resta com’è: le origini consentite, le chiavi dei dispositivi, il failover, i limiti e l’attività. I due
dispositivi tengono aperta anche la loro connessione cifrata tramite Procy finché si usa quella diretta. In quel momento non
trasporta dati, ma quando termina, per esempio perché disattivi il tunnel, termina anche la connessione diretta.

## Persone con procy {#people-with-procy}

In **Impostazioni → Organizzazione → Connessioni dirette**, **Connessioni delle persone** indica come si connette `procy` se un
comando non dice altrimenti. Vedi [direttamente al dispositivo](/docs/remote-access/connecting-with-procy/#straight-to-the-device).

## Tunnel da pagine web {#tunnels-from-web-pages}

Alcune applicazioni web mostrano o caricano dati conservati su un computer di una sede. Di solito questi dati fanno una
deviazione attraverso un server su Internet. Con un tunnel da pagine web, le pagine dell’applicazione nel browser di una persona
se li scambiano direttamente con un programma sul dispositivo. Nel browser non va installato nulla; può chiedere una volta alla
persona se la pagina può raggiungere dispositivi nella rete locale.

Devi essere **amministratore** in Procy, e l’applicazione deve [supportarlo](#for-developers).

1. **Una volta per l’organizzazione:** apri **Impostazioni → Organizzazione → Connessioni dirette**. Aggiungi la chiave pubblica
   con cui firma l’applicazione e gli indirizzi delle sue pagine, per esempio `https://app.example.com`. Te li fornisce entrambi
   il fornitore dell’applicazione. Il riquadro mostra anche l’**Indirizzo per l’applicazione** e i **Server STUN**, che servono al
   fornitore.
2. **Per ogni dispositivo:** apri **Tunnel**, scegli **Nuovo tunnel** e fallo partire da pagine web. Scegli il dispositivo, e
   inserisci un nome e la **porta** su cui il programma è in ascolto sul dispositivo. In **Percorso dei dati**, scegli se i dati
   possono passare da Procy quando non c’è una via diretta.

Alcune applicazioni fanno da sole entrambi i passaggi. Una tale applicazione ti manda una volta su Procy, a una pagina che dice che
cosa chiede: gli indirizzi delle sue pagine, le porte sui dispositivi e se i dati possono passare da Procy. Dopo **Approva**,
configura i suoi tunnel verso i tuoi dispositivi, solo verso quelle porte, e tu non inserisci nessuna chiave. Se esiste già
un’approvazione della stessa applicazione, la pagina mostra che cosa cambierebbe; approva solo se te lo aspettavi. In **Impostazioni →
Organizzazione → Connessioni dirette** puoi disattivare un’applicazione, o rimuoverla con i suoi tunnel. Ciò che cambia è nel
registro di audit con il suo nome.

Il programma deve essere in ascolto sul dispositivo stesso (`127.0.0.1`), così la porta non è aperta nella rete del
dispositivo. Deve restare sempre in ascolto, anche quando nessuna pagina è connessa: altrimenti la verifica dice che il
programma non risponde (`unavailable` con il motivo `program`). Un dispositivo può avere un solo tunnel da pagine web, e fino
a 64 browser possono esservi connessi contemporaneamente. Una pagina può essere connessa a più dispositivi, ciascuno con il
proprio tunnel.

{{< hint type=important >}}
**Controlla la porta.** Le pagine raggiungono qualunque programma sia in ascolto lì. Il programma deve verificare
[la prima riga](#the-first-line) di ogni connessione, così che nient’altro sul dispositivo possa fingere di arrivare da Procy.
Non inserire la porta di un database, di una condivisione di file o di un altro programma che non è fatto per questo.
{{< /hint >}}

**Chi entra.** Per ogni connessione, l’applicazione firma un token per un browser e un dispositivo, che scade entro 5 minuti.
Il server di Procy e il dispositivo lo verificano entrambi con la chiave pubblica, e il server accetta richieste solo dalle pagine
che hai inserito. Senza una chiave non entra nessuno. Che cosa una persona può vedere o fare dipende dall’applicazione.

Per il **Percorso dei dati** vale la più restrittiva di due scelte: la tua nel tunnel e quella dell’applicazione nel token. Se
l’applicazione non consente il passaggio da Procy, i suoi dati vanno solo direttamente. I dati che passano da Procy contano come
traffico della tua organizzazione, e il dispositivo ha bisogno per questo del client Procy 0.53.0.

Un token apre questo solo programma e nient’altro: nessun’altra porta o dispositivo, e nessun accesso di manutenzione. Se il
`rport.conf` del dispositivo ha un elenco `tunnel_allowed` che esclude la porta, o rifiuta le connessioni dal server, il tunnel non
c’è. Le modifiche del tunnel compaiono nel registro di audit come `client.direct`, con i valori vecchi e nuovi e chi le ha fatte;
quelle delle chiavi e delle pagine come `organization.direct`.

### Il file del programma {#the-programs-file}

Il client Procy scrive un file, `program.json`, che indica al programma ciò che gli serve. Si trova nella prima di queste cartelle
che esiste o che si può creare; la pagina del tunnel mostra quale:

| | Linux | Windows |
| --- | --- | --- |
| Prima | `/var/lib/procy-direct` | `C:\Program Files\procy-direct` |
| Altrimenti | la cartella `direct` nella directory dei dati del client, di solito `/var/lib/rport/direct` | la cartella `direct` nella directory dei dati del client |

```json
{"v": 1, "device": "…", "target": "127.0.0.1:8090", "fingerprint": "AB:CD:…", "secret": "…", "api": "http://127.0.0.1:7650"}
```

| Campo | Che cos’è |
| --- | --- |
| `device` | L’ID del dispositivo, che i token indicano |
| `target` | L’indirizzo del tunnel. Un programma che vi trova un indirizzo diverso dal proprio non riceve connessioni |
| `fingerprint` | Quella della chiave del dispositivo, che le pagine dell’applicazione verificano |
| `secret` | Dimostra al programma che una connessione arriva dal client Procy. Resta lo stesso finché il file non viene rimosso |
| `api` | Dove i programmi sul dispositivo possono elencare e chiudere le connessioni |

Potrebbero aggiungersi altri campi. Il file viene riscritto a ogni modifica del tunnel, quindi rileggilo quando il segreto non
corrisponde.

**Chi può leggerlo.** L’utente del client stesso e gli amministratori. Un programma eseguito da un altro utente ottiene l’accesso
tramite un gruppo, in uno di due modi:

- **La cartella ha il gruppo.** Chi installa il programma crea prima la cartella, e in Procy non va inserito nulla. Su Linux, per
  un programma del gruppo `example-app`:

  ```sh
  sudo install -d -o rport -g example-app -m 2750 /var/lib/procy-direct
  ```

  Su Windows, in PowerShell come amministratore:

  ```powershell
  New-Item -ItemType Directory 'C:\Program Files\procy-direct'
  icacls 'C:\Program Files\procy-direct' /grant 'example-app:(OI)(CI)RX'
  ```

- **Il gruppo è nel tunnel**, in **Gruppo del programma**. Su Linux l’utente del client deve far parte di quel gruppo, e il
  programma ha bisogno di un modo per entrare nella cartella.

I gruppi di cui fanno parte tutti, come `users`, `nogroup`, `Everyone` o `Domain Users`, vengono rifiutati nel tunnel e ignorati
sulla cartella. Il client usa la cartella solo se appartiene all’utente del client o a root e gli altri non possono scriverci.

### La prima riga {#the-first-line}

Il programma riceve una connessione TCP per ogni flusso che una pagina apre. Il client Procy **invia sempre per prima una riga**,
prima di qualsiasi cosa arrivi dalla pagina:

```json
{"v":1,"secret":"…","connection":"0f62f9f1…","fingerprint":"AB:CD:…"}
```

È JSON e termina con un a capo. Il programma confronta `secret` con quello in `program.json`, e chiude la connessione quando è
sbagliato o manca. `fingerprint` è quella della chiave del browser, quella per cui è stato firmato il token dell’applicazione.
Dopo l’a capo arrivano i byte della pagina.

**Questa riga fa parte dell’interfaccia e resta.** Le versioni successive potranno aggiungervi campi, che i programmi devono
ignorare, ma non la ometteranno né cambieranno il significato di questi campi finché `v` è 1.

## Quali dispositivi possono connettersi direttamente {#which-devices-can-connect-directly}

Per ogni dispositivo che usa connessioni dirette, Procy ricorda quanto bene funzionano, e lo mostra con un’icona accanto allo stato del
dispositivo nell’elenco dei dispositivi, nell’elenco dei tunnel e sulla mappa:

| Stato | Che cosa significa |
| --- | --- |
| **Funziona direttamente** | La maggior parte degli altri può connettersi a esso direttamente |
| **Direttamente con alcune reti** | Dipende dalla rete all’altro capo |
| **Passa da Procy** | Di recente non è stato raggiungibile direttamente, oppure la sua rete o il suo client non lo consente |
| **Non verificato di recente** | Non si sa: il dispositivo è offline, oppure la sua ultima verifica è troppo vecchia |

Passa il mouse sull’icona per vedere il motivo, e quando il dispositivo è stato verificato e raggiunto direttamente l’ultima volta. Lo
dice anche la pagina del dispositivo. Nell’elenco dei dispositivi puoi filtrare per stato.

Lo stato viene dalle verifiche fatte quando un dispositivo si connette, viene aggiornato o riceve un’altra impostazione, e poi almeno
ogni ora; e da connessioni reali, test e test di velocità. Una verifica vale 3 ore e una connessione fallita un’ora, perché le reti
cambiano. Lo stato è solo un’indicazione che fa risparmiare attesa: **Direttamente quando possibile** prova comunque ogni volta la via
diretta, e **Solo direttamente** lo fa sempre per intero.

## Verificare e provare {#check-and-test}

Trovi entrambe le cose nella pagina del dispositivo, scheda **Tunnel**, riquadro **Connessioni dirette**, e nella pagina di un
tunnel da pagine web.

**Verifica ora** chiede al dispositivo che cosa vede: se i server STUN gli rispondono, dietro che tipo di router si trova, se la
porta inoltrata è raggiungibile dall’esterno e se il programma accetta connessioni. Procy lo fa anche da sé circa ogni 10 minuti
per i dispositivi con un tunnel da pagine web. Una verifica non disturba mai le connessioni aperte.

| Risultato | Che cosa significa |
| --- | --- |
| **Pronto** | La maggior parte dei browser, dei computer e dei dispositivi riesce a passare |
| **Dipende dalla rete** | Dipende dalla rete all’altro capo. Una porta inoltrata risolve il problema |
| **UDP è bloccato presso …** | Il dispositivo non ha ricevuto risposta via UDP da Internet. Altri nella stessa rete potrebbero comunque raggiungerlo |
| **La porta inoltrata non è raggiungibile** | La regola sul router, o un firewall |
| **Il programma non risponde** | Nulla accetta connessioni sulla porta del tunnel |
| **Non noto**, **Non ancora verificato** | La verifica stessa non è riuscita, o non ce n’è ancora stata una. Riprova |

La pagina indica anche se un dispositivo è offline, va aggiornato o non consente connessioni dirette.

**Prova da questo browser** crea una vera connessione diretta dal browser che stai usando al dispositivo, e poi la chiude. Non
invia nulla al programma. Questa è la prova da usare: se funziona dall’esterno della sede, la rete è a posto. Se non riesce,
indica a quale capo UDP è bloccato, per quanto lo si possa stabilire.

Il **Test di velocità**, accanto, misura quanto sono veloci i dati tra il tuo browser e il dispositivo: prima direttamente, poi tramite
Procy, in entrambe le direzioni, alcuni secondi ciascuna. Così vedi quale via è più veloce da dove ti trovi. Al massimo 50 MB per
direzione passano da Procy e contano come traffico. Conta anche la tua rete: a casa il risultato è diverso da quello in ufficio.

Con `procy`, `procy --path direct forward DEVICE PORT` prova la stessa cosa dal tuo computer, e `procy direct check DEVICE` mostra
la verifica.

### Se non funziona {#if-it-doesnt-work}

| Che cosa vedi | Motivo probabile |
| --- | --- |
| Funziona nella rete della sede, ma non dall’esterno | Un router restrittivo o UDP bloccato. [Inoltra una porta](#forward-a-port) |
| La porta inoltrata non è raggiungibile | Il firewall del dispositivo stesso, una porta o un indirizzo esterni sbagliati, o manca la regola in uscita |
| Funziona solo da alcuni luoghi | L’altra rete blocca UDP, per esempio in un hotel o in una rete aziendale restrittiva |
| Un tunnel tra dispositivi indica "Per ora tramite il server Procy" | Al momento non c’è una via diretta. Viene ritentata dopo 2 minuti |

Uno scanner di porte non può verificare la porta inoltrata, perché non risponde. Per vedere se arrivano pacchetti, esegui questo
su un dispositivo Linux e invia qualcosa dall’**esterno** della rete:

```sh
sudo tcpdump -n -i any udp port 7651          # sul dispositivo
echo test | nc -u -w1 203.0.113.10 7651       # dall’esterno
```

Il pacchetto deve comparire sul dispositivo. Non c’è risposta, ed è giusto così.

## Che cosa vedi in Procy {#what-you-see-in-procy}

- La pagina **Tunnel** elenca i tunnel da pagine web insieme agli altri. La sua **Mappa** disegna le connessioni dirette come una
  linea dritta tra i due capi.
- L’[attività dei tunnel](/docs/remote-access/tunnel-activity/) indica **Diretto** per ogni connessione di un tunnel tra
  dispositivi e di `procy` che è andata direttamente. I suoi byte li riferiscono i due capi, e non contano come traffico della tua
  organizzazione. Le connessioni da pagine web non sono elencate lì; la pagina del tunnel mostra quanti browser sono connessi
  direttamente.

## Quanto è veloce {#how-fast-it-is}

La via diretta prende il percorso più breve, ed è questo a decidere quando è più veloce:

- **Entrambi i capi in una stessa rete: direttamente, di gran lunga.** I dati tramite Procy escono dalla rete attraverso la linea
  internet e tornano indietro. In una sede con 30 Mbit/s in upload, sono al massimo circa 4 MB/s, qualunque cosa sappia fare la rete
  interna. Direttamente, lo stesso file va alla velocità della rete interna: oltre 100 MB/s da un browser in una rete da 1 o
  2,5 Gbit/s, su un computer abbastanza veloce.
- **Sei altrove: più o meno uguale** quando l’upload della sede è la parte più lenta, perché serve a entrambe le vie.
- **Linee lunghe o imperfette: di solito direttamente.** Rallenta meno quando si perdono pacchetti, vedi la tabella.
- **Entrambi i capi con linee veloci, molto distanti e senza pacchetti persi:** il passaggio da Procy può essere un po’ più veloce,
  perché il suo server è sul percorso e risponde prima.

Inoltre i dati diretti non escono un’altra volta dal cloud. Perciò non sono traffico della tua organizzazione, e i file grandi non
costano nulla in trasferimento di dati in uscita dal cloud (egress).

Misurato in laboratorio, una connessione con la versione 0.53 e un server a metà strada tra i due capi, in MB/s **direttamente /
tramite Procy**:

| Linea | Andata e ritorno | Nessun pacchetto perso | 1 su 10.000 perso | 1 su 1.000 perso |
| --- | --- | --- | --- | --- |
| 100 Mbit/s | < 1 ms | 11 / 12 | 11 / 12 | 11 / 12 |
| 100 Mbit/s | 30 ms | 11 / 12 | 11 / 11 | **11** / 3 |
| 100 Mbit/s | 80 ms | 11 / 11 | **11** / 9 | **10** / 1 |
| 1 Gbit/s | 30 ms | 23 / 25 | **36** / 14 | **23** / 4 |
| 1 Gbit/s | 80 ms | **22** / 14 | **25** / 6 | **16** / 1 |

- **Le tue linee sono diverse.** Usa il [test di velocità](#check-and-test) nella pagina del dispositivo, oppure copia un file grande
  con `procy --path direct` e con `procy --path relay`.
- **Nelle reti molto veloci il limite sono i computer**, perché un programma cifra ogni pacchetto. Una connessione di `procy` o tra due
  dispositivi ha raggiunto circa 60 MB/s; i browser ne usano più di una insieme e hanno raggiunto circa 150 MB/s.
- **La versione 0.52 era molto più lenta** direttamente a distanza. Aggiorna il client Procy sul dispositivo, e `procy`.
- **Stabilire la connessione** richiede fino a circa un secondo in più che tramite il server.

## Sul tuo server {#on-your-own-server}

Il server 0.52.0 ha le connessioni dirette. Per i dispositivi e le persone al di fuori di una stessa rete, servono server STUN in
`rportd.conf`:

```toml
[direct]
  stun_listen = "0.0.0.0:3478"
  stun_servers = ["stun1.example.com:3478", "stun2.example.com:3478"]
```

- `stun_listen` rende questo server un server STUN su quell’indirizzo UDP. Apri la porta nel suo firewall. STUN comunica a un
  computer il proprio indirizzo esterno, e nient’altro; non trasporta dati.
- `stun_servers` sono quelli a cui si rivolgono i dispositivi, i browser e `procy`: di solito il nome di questo stesso server. Se
  puoi, indicane due con indirizzi IP diversi, altrimenti Procy non può capire quanto è restrittivo il router di un dispositivo.
  Funzionano anche altri server STUN.

In un cluster, `stun_servers` deve essere uguale su ogni nodo. Vedi anche
[aggiornare alla 0.52](/docs/self-hosting/postgres/#upgrading-to-052).

## Per gli sviluppatori {#for-developers}

L’applicazione firma i token, e le sue pagine usano un piccolo modulo JavaScript senza dipendenze. Il modulo, il formato dei token,
il protocollo e come un’applicazione chiede di essere approvata e configura i suoi tunnel sono descritti
[insieme al codice sorgente](https://github.com/pohcee/procy-server/blob/main/share/direct/PROTOCOL.md).

**L’applicazione decide con il token** se i dati possono passare da Procy: con il claim `"path": "direct_first"` possono farlo quando
non c’è una via diretta, e senza vanno solo direttamente. La pagina non fa altro per questo. `client.way` dice quale via è in uso.

**Prova prima di farci affidamento.** `test()` nel modulo scopre dal browser di una persona se si può stabilire una connessione
diretta, così che l’applicazione possa usare un’altra via quando non è possibile. Richiede un token firmato, come una connessione,
e non apre un flusso verso il programma. Risponde con un JSON come

```json
{"ok": false, "reason": "no_direct_connection", "detail": "device_udp", "message": "…", "ms": 10480}
```

| `reason` | Che cosa significa |
| --- | --- |
| `no_direct_connection` | Le reti non lo consentono; `detail` dice di più, vedi sotto |
| `offline` | Il dispositivo non è connesso a Procy |
| `not_set_up` | Il dispositivo non ha un tunnel da pagine web, oppure è disattivato |
| `update_needed` | Il client Procy del dispositivo è troppo vecchio |
| `refused_by_device` | Il `rport.conf` del dispositivo stesso non lo consente |
| `unavailable` | Le connessioni dirette non funzionano sul dispositivo; la sua pagina in Procy dice perché |
| `refused` | Il token non è valido |
| `relay_only` | Il tunnel è impostato per passare solo dal server Procy |
| `wrong_device` | La risposta è arrivata da un dispositivo diverso da quello che l’applicazione si aspettava |
| `busy`, `rate_limited` | Troppe connessioni o tentativi. Riprova più tardi |
| `unsupported` | Il browser non può creare connessioni dirette, oppure le sue impostazioni le disattivano |
| `signaling` | Non è stato possibile raggiungere il server di Procy, oppure la pagina non è una di quelle dell’organizzazione: il browser nasconde a una pagina simile il rifiuto del server |

Con `no_direct_connection`, `detail` indica che cosa probabilmente lo impedisce, per quanto lo si possa stabilire: UDP è bloccato
al capo del browser (`browser_udp`), a quello del dispositivo (`device_udp`) o a entrambi (`both_udp`), oppure i router sono troppo
restrittivi (`no_path`).

**Dal server della tua applicazione**, l’[API](https://procy.sh/docs/api/) offre la verifica di un dispositivo. Richiede un utente o un token API con
il permesso **tunnels**:

```sh
curl -s -u "$CREDS" https://procy.sh/api/v1/clients/DEVICE_ID/direct/check           # l’ultima, subito
curl -s -u "$CREDS" -X POST https://procy.sh/api/v1/clients/DEVICE_ID/direct/check   # verifica ora
```

La risposta contiene `result` (`ready`, `depends`, `unavailable` o `unknown`), `reason` e `checked_at`. `unavailable` significa che
nessun browser riuscirebbe a passare, e `unknown` che la verifica stessa non è riuscita. Gli amministratori impostano i tunnel con
`PUT /clients/{client_id}/direct`, e le chiavi e le pagine dell’organizzazione con `PUT /organization/direct`.
