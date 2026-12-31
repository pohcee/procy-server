---
title: "Connessioni dirette"
weight: 28
slug: direct-connections
source_hash: 7f408a1c67f4037f15a0c71d9ce72e712eb020ce89e7d3ef0bf5ff9a3f146739
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Le connessioni dirette richiedono la versione 0.52.0 o successiva del client Procy.
{{< /hint >}}

Questa pagina è per gli amministratori IT e di rete di una sede in cui un’applicazione web usa connessioni dirette. Spiega
che cosa sono, che cosa deve lasciar passare il firewall e che cosa si apre così.

## A che cosa servono {#what-they-are-for}

Alcune applicazioni web mostrano o caricano dati che si trovano su un computer della tua sede: il **dispositivo**. Senza una
connessione diretta, questi dati fanno una deviazione attraverso un server su Internet. Con la connessione diretta, il browser
di una persona e il dispositivo se li scambiano direttamente, cifrati da un capo all’altro. Se entrambi sono nella stessa
rete, i dati non ne escono. In questo caso il browser può chiedere una volta alla persona se la pagina può raggiungere
dispositivi nella rete locale.

Procy è il software sul dispositivo che lo rende possibile. Il suo server si limita a mettere in contatto il browser e il
dispositivo: inoltra una breve richiesta e la relativa risposta. **I dati non passano mai da Procy.**

Quando i due non riescono a raggiungersi direttamente, non c’è connessione diretta, e il browser lo sa dopo 10-12 secondi.
L’applicazione usa allora l’altra sua via, se ne ha una. Chiedi al suo fornitore qual è.

## Devi cambiare qualcosa? {#do-you-need-to-change-anything}

Spesso no. Il browser e il dispositivo chiedono entrambi a un server su Internet il proprio indirizzo esterno (questo si
chiama STUN) e poi si inviano pacchetti dall’interno. La maggior parte dei router lascia entrare le risposte, quindi non c’è
nulla da aprire.

Questo non funziona quando il router o il firewall usa **un’altra porta esterna per ogni destinazione** (detto anche NAT
simmetrico), cosa comune nelle reti aziendali. In tal caso inoltra una porta al dispositivo, come descritto sotto.

## Che cosa deve lasciar passare il firewall {#what-the-firewall-must-let-through}

**In uscita**, dal dispositivo e dai browser:

| Da | Destinazione | Porta | Motivo |
| --- | --- | --- | --- |
| Dispositivo | `connect.procy.sh` | TCP 80 o 443 | La connessione del dispositivo a Procy, vedi i [requisiti di rete](/docs/hosted/network-requirements/#devices-the-procy-client) |
| Browser | `procy.sh` | TCP 443 | La messa in contatto |
| Dispositivo e browser | i server STUN nelle impostazioni del dispositivo | UDP, di solito 3478 | Conoscere l’indirizzo esterno |
| Dispositivo e browser | qualsiasi | UDP, qualsiasi porta | La connessione diretta stessa |

**In entrata**, solo se inoltri una porta:

| Regola | Valore |
| --- | --- |
| Protocollo | UDP |
| Porta esterna | una porta a tua scelta, per esempio 7651 |
| Inoltra a | l’indirizzo interno del dispositivo, la sua `udp_port` |
| Origini consentite | qualsiasi indirizzo: i browser possono essere ovunque |

- Anche il firewall del dispositivo stesso deve lasciar entrare la porta, vedi gli [esempi](#examples).
- La regola deve valere anche per ciò che il dispositivo **invia** da quella porta: deve uscire con lo stesso indirizzo e la
  stessa porta esterni che vengono inoltrati. La maggior parte dei router lo fa da sé per una porta inoltrata. In una sede con
  più indirizzi esterni potresti doverlo impostare esplicitamente, con una regola di NAT in uscita (di origine) per questa
  porta.
- Con IPv6 non si inoltra nulla. Se il tuo firewall blocca IPv6 in entrata, puoi aprire la stessa porta UDP verso il
  dispositivo.

## Che cosa espone la porta aperta {#what-the-open-port-exposes}

- **Risponde solo a connessioni annunciate.** Una connessione deve prima essere annunciata tramite Procy, con un lasciapassare
  che l’applicazione ha firmato per un solo browser e per questo unico dispositivo, e che scade in pochi minuti. Tutto il
  resto che arriva alla porta non riceve alcuna risposta, quindi una scansione delle porte non può sapere che lì c’è qualcosa.
- **Porta a un solo programma.** Le impostazioni del dispositivo indicano l’unico programma locale che i browser raggiungono.
  Né un browser, né il lasciapassare dell’applicazione, né il server di Procy possono scegliere un altro programma, un’altra
  porta o un altro computer.
- **Non dà accesso di manutenzione.** L’accesso remoto al dispositivo con Procy usa un’altra connessione, che il dispositivo
  apre dall’interno. Le connessioni dirette girano in un processo separato.
- **Tutto è cifrato** tra browser e dispositivo, e ciascuno verifica la chiave dell’altro.
- **I log** non contengono indirizzi dei browser, né lasciapassare, né alcun dato.

Che cosa una persona può vedere o fare dipende dall’applicazione, come senza connessione diretta.

## Le impostazioni {#the-settings}

Si trovano nella sezione `[direct]` del file di configurazione del client: `/etc/rport/rport.conf` su Linux,
`C:\Program Files\rport\rport.conf` su Windows. Il fornitore dell’applicazione ti dà `target`, `keys` e `stun`.

| Impostazione | Predefinito | Che cosa fa |
| --- | --- | --- |
| `enabled` | `false` | Attiva le connessioni dirette |
| `target` | nessuno, obbligatorio | Il programma sul dispositivo che i browser raggiungono. Un indirizzo sul dispositivo stesso, per esempio `127.0.0.1:8090` |
| `keys` | nessuno, obbligatorio | Le chiavi pubbliche dell’applicazione, come `'ID:KEY'`. Il dispositivo non fa entrare nessuno senza un lasciapassare firmato con una di esse |
| `stun` | nessuno | Server che dicono al dispositivo il suo indirizzo esterno, come `'NAME:PORT'` |
| `udp_port` | una porta libera qualsiasi | La porta del dispositivo a cui inoltri. Non impostata: non serve inoltrare nulla |
| `outside_port` | uguale a `udp_port` | La porta inoltrata all’esterno, se è un’altra |
| `outside_addresses` | quello che vede il server STUN | I tuoi indirizzi IP esterni da cui la porta viene inoltrata |
| `program_group` | nessuno | Il gruppo in cui gira il programma, vedi [sotto](#the-programs-access). Su Windows anche un utente |
| `max_browsers` | `16` | Quanti browser al massimo sono connessi contemporaneamente |
| `idle` | `'15m'` | Per quanto tempo resta aperta una connessione non usata |
| `listen` | `'127.0.0.1:7650'` | Dove i programmi sul dispositivo chiedono delle connessioni. Solo un indirizzo sul dispositivo stesso |
| `dir` | la cartella `direct` in `data_dir` | Contiene la chiave del dispositivo e `program.json`, che indica al programma il suo indirizzo e il suo segreto |

Riavvia il client dopo una modifica. Un errore nella sezione disattiva le connessioni dirette, e il log del client dice che
cosa non va. Tutto il resto continua a funzionare.

**Più indirizzi esterni o linee Internet:** elenca in `outside_addresses` ogni indirizzo da cui la porta viene inoltrata.
Altrimenti il dispositivo comunica solo quello che usa per uscire, che può essere diverso da quello inoltrato.

### L’accesso del programma {#the-programs-access}

Il programma sul dispositivo legge il suo indirizzo e il suo segreto da `program.json`. Gli amministratori possono leggere il
file. Un programma eseguito da un altro utente ottiene l’accesso con `program_group`. Su Linux la cartella del client è chiusa
agli altri, quindi dai ai file una cartella propria, qui per un programma del gruppo `example-app`:

```sh
sudo usermod -aG example-app rport
sudo install -d -o rport -g example-app -m 750 /var/lib/procy-direct
```

```toml
  dir = '/var/lib/procy-direct'
  program_group = 'example-app'
```

## Esempi {#examples}

### Linux {#linux}

In `/etc/rport/rport.conf`:

```toml
[direct]
  enabled = true
  target = '127.0.0.1:8090'
  keys = ['2026-a:11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo']
  stun = ['stun.example.com:3478']
  udp_port = 7651
  outside_addresses = ['203.0.113.10']
```

Poi apri la porta sul dispositivo e riavvia il client:

```sh
sudo ufw allow 7651/udp                                                         # Ubuntu, Debian with ufw
sudo firewall-cmd --permanent --add-port=7651/udp && sudo firewall-cmd --reload # Red Hat and others with firewalld
sudo systemctl restart rport
```

### Windows {#windows}

La stessa sezione va in `C:\Program Files\rport\rport.conf`. Poi, in PowerShell come amministratore:

```powershell
New-NetFirewallRule -DisplayName 'Direct connections' -Direction Inbound -Action Allow `
  -Protocol UDP -LocalPort 7651 -Program 'C:\Program Files\rport\rport.exe'
Restart-Service rport
```

### Due dispositivi dietro un solo router {#two-devices-behind-one-router}

Ogni dispositivo ha bisogno di una propria porta esterna. La porta sul dispositivo può essere la stessa:

| Esterno | Inoltrato a | Impostazioni di quel dispositivo |
| --- | --- | --- |
| `203.0.113.10`, UDP 7651 | `10.1.0.2`, UDP 7651 | `udp_port = 7651` |
| `203.0.113.10`, UDP 7652 | `10.1.0.3`, UDP 7651 | `udp_port = 7651` e `outside_port = 7652` |

L’applicazione indica quale dispositivo un browser deve raggiungere. Una pagina può essere connessa a più dispositivi insieme.

## Verificare che funzioni {#check-that-it-works}

**1. Il client.** Dopo un riavvio, il suo log (`/var/log/rport/rport.log`, `C:\Program Files\rport\rport.log`) ha una riga con
`direct:` e `msg=ready`. Se dice `Direct connections are off`, il motivo è lì accanto.

**2. La porta inoltrata.** Uno scanner di porte non può verificarla, perché la porta non risponde. Guarda invece sul
dispositivo se arrivano pacchetti. Su Linux:

```sh
sudo tcpdump -n -i any udp port 7651
```

Poi invia qualcosa dall’**esterno** della tua rete, per esempio da un computer Linux:

```sh
echo test | nc -u -w1 203.0.113.10 7651
```

Il pacchetto deve comparire sul dispositivo. Non c’è risposta, ed è giusto così.

**3. Una connessione.** Apri l’applicazione dall’esterno della tua rete e usala. Poi elenca le connessioni sul dispositivo:

```sh
S=$(sudo sed -n 's/.*"secret": *"\([^"]*\)".*/\1/p' /var/lib/rport/direct/program.json) # or in your dir
curl -s -H "Authorization: Bearer $S" http://127.0.0.1:7650/v1/connections
```

Una connessione con `links` maggiore di 0 è aperta. Sono elencate anche quelle terminate nell’ultima ora.

| Che cosa vedi | Motivo probabile |
| --- | --- |
| Nessuna riga con `msg=ready` | `enabled` non è `true`, o il client è precedente alla 0.52.0 |
| Il pacchetto di prova non arriva | La regola di inoltro, o un firewall davanti al dispositivo |
| Il pacchetto arriva, ma non c’è connessione | Il firewall del dispositivo stesso, un `outside_port` o degli `outside_addresses` sbagliati, o manca la regola in uscita |
| Funziona solo da alcuni luoghi | L’altra rete blocca UDP. Lì l’applicazione usa l’altra sua via |

## Per gli sviluppatori di un’applicazione {#for-developers-of-an-application}

L’applicazione firma i lasciapassare, e le sue pagine usano un piccolo modulo JavaScript. Il protocollo, il modulo e il formato
dei lasciapassare sono descritti
[insieme al codice sorgente](https://github.com/pohcee/procy-server/blob/main/share/direct/PROTOCOL.md). Un amministratore
dell’organizzazione Procy imposta le chiavi dell’applicazione e gli indirizzi delle sue pagine con
l’[API](https://procy.sh/docs/api/): `PUT /organization/direct`.
