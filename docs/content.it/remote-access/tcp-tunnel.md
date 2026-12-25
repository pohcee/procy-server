---
title: "Un’applicazione attraverso un tunnel"
weight: 12
slug: tcp-tunnel
source_hash: 1ab4ebe3f3cb7ba12ed6753d5b6a0c6e07d1c4726bdd42c4f906eecd667bc94f
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** I tunnel tra dispositivi sono una novità. Fai prima delle prove con dati fittizi.
{{< /hint >}}

Questo esempio collega i terminali di un magazzino al server di un’applicazione gestionale meno recente, un ERP, situato in un’altra sede, attraverso un [tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/). Per i terminali cambia solo l’indirizzo del server. Gli stessi passaggi valgono per qualsiasi applicazione che comunica con il proprio server via TCP: un programma e il suo database, una macchina e il suo controller, un’applicazione e il suo server di licenze. Questa pagina spiega a cosa fare attenzione con un’applicazione di questo tipo; la pagina generale contiene i passaggi di configurazione.

Un tunnel trasporta qualsiasi protocollo TCP senza modificarlo. L’applicazione e il suo server non devono sapere nulla di Procy, e Procy non deve conoscere il loro protocollo.

I server Procy inoltrano questo traffico cifrato e non ne vedono il contenuto. Procy non cifra le altre due parti del percorso: dai terminali al dispositivo di ingresso e dal dispositivo di uscita al server. Molti protocolli meno recenti non sono cifrati in quei tratti.

{{< hint type=important >}}
**Dati sensibili su Procy in hosting:** verifica le norme che si applicano ai tuoi dati prima di inviarne.
{{< /hint >}}

## Dove collocare i due dispositivi {#where-to-put-the-two-devices}

* **Dispositivo di uscita: il server dell’applicazione stesso**, con la destinazione `127.0.0.1:11112` (usa la porta del tuo server). In questo modo la parte non cifrata resta su quel server.
* **Dispositivo di ingresso: sullo stesso switch o sulla stessa VLAN dei terminali.** I terminali non eseguono il client Procy, quindi se ne occupa un piccolo computer accanto a loro.

## Quanti tunnel ti servono {#how-many-tunnels-you-need}

{{< anchor "how-many-doors-you-need" >}}

Un tunnel va in una sola direzione: dalla sua destinazione non si possono aprire connessioni verso le macchine della LAN.

| Cosa fa l’applicazione | Tunnel |
| --- | --- |
| I terminali aprono tutte le connessioni verso il server | uno, dai terminali al server |
| Anche il server apre connessioni verso il magazzino, per esempio per stampare etichette | due: un secondo tunnel porta indietro |

Un protocollo che durante il funzionamento concorda nuove porte e poi vi si connette ha bisogno di un tunnel per ognuna di queste porte. Molte applicazioni permettono di impostare queste porte su numeri fissi.

## Configurare il percorso verso il server {#set-up-the-way-to-the-server}

1. [Configura un tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices):

   | Impostazione | Esempio |
   | --- | --- |
   | Dispositivo di ingresso, in ascolto su | `warehouse-gateway`, `192.0.2.20:11112` |
   | Origini consentite | i terminali, `192.0.2.0/28` |
   | Dispositivo di uscita | `erp-gateway` |
   | Destinazione | `127.0.0.1:11112` |

2. Sui terminali, cambia l’**host** del server in `192.0.2.20` e la sua **porta** in `11112`. Tutto il resto, come i nomi utente e le impostazioni proprie dell’applicazione, passa senza modifiche.
3. Sul server, verifica se distingue i propri client in base all’indirizzo IP, per esempio in un elenco di indirizzi consentiti o in una licenza per indirizzo. Ora vede per ogni terminale l’**indirizzo del dispositivo di uscita**, oppure `127.0.0.1` quando il dispositivo di uscita è il server stesso. Modifica le impostazioni del server, se necessario. Più terminali dietro un unico tunnel hanno tutti questo indirizzo e si distinguono solo per ciò che inviano.
4. Esegui il test di connessione dell’applicazione, poi lavora con dati fittizi.

Per verificare solo la porta da una macchina Windows tra le origini consentite:

```powershell
Test-NetConnection 192.0.2.20 -Port 11112
```

Questo dimostra che risponde il dispositivo di ingresso, non il server. Controlla la connessione nell’[attività dei tunnel](/docs/remote-access/tunnel-activity/): `allowed` significa che il dispositivo di uscita ha raggiunto il server.

## Aggiungere il percorso di ritorno {#add-the-way-back}

Crea un secondo tunnel nella direzione opposta, in questo caso perché il server possa stampare su una stampante di etichette nel magazzino. Ora il dispositivo di ingresso è quello presso il server:

| Impostazione | Esempio |
| --- | --- |
| Dispositivo di ingresso, in ascolto su | `erp-gateway`, `127.0.0.1:11113` |
| Origini consentite | `127.0.0.1` |
| Dispositivo di uscita | `warehouse-gateway` |
| Destinazione | la stampante di etichette, `192.0.2.40:515` |

`127.0.0.1` è corretto quando `erp-gateway` è il server stesso. Altrimenti, metti in ascolto il tunnel sull’indirizzo LAN di quel dispositivo e consenti l’indirizzo del server.

Sul server, imposta l’host della stampante su `127.0.0.1` e la sua porta su `11113`. Anche qui Procy non cifra il tratto dal dispositivo di uscita `warehouse-gateway` alla stampante.

Ora ogni dispositivo è il dispositivo di ingresso di un tunnel e il dispositivo di uscita dell’altro. Il suo `rport.conf` contiene entrambe le parti. Su `erp-gateway`:

```toml
[[doors.exit]]
  # tunnel Magazzino verso ERP, dal dispositivo di ingresso warehouse-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of warehouse-gateway>']

[[doors.entry]]
  # tunnel ERP verso stampante di etichette, al dispositivo di uscita warehouse-gateway
  listen = '127.0.0.1:11113'
  target = '192.0.2.40:515'
  exit_key = 'SHA256:<key of warehouse-gateway>'
  sources = ['127.0.0.1/32']
```

Un client della versione 0.33.0 ha bisogno anche della [sezione `[doors]`](/docs/remote-access/tunnels-between-devices/#clients-of-version-0330) sopra di esse.

Riavvia entrambi i client e verifica che entrambi i tunnel siano `listening`.

## Cosa aspettarsi {#what-to-expect}

* **Una connessione aperta termina quando uno dei due dispositivi si riconnette a Procy.** Su Procy in hosting, prevedi che accada almeno una volta al giorno. Se il lavoro interrotto venga inviato di nuovo dipende dall’applicazione, quindi verifica che si riconnetta e che ciò che invia arrivi completo.
* **Non c’è ancora failover.** Non fare di un tunnel l’unica via per il lavoro urgente.
* **Un firewall sul dispositivo di ingresso** deve lasciar entrare i terminali, solo sulla porta del tunnel. Vedi [Mettere in ascolto il dispositivo di ingresso](/docs/remote-access/tunnels-between-devices/#5-let-the-entry-device-listen). Il dispositivo di uscita non ha bisogno di porte aperte.
* **Una porta inferiore a 1024 su un dispositivo di ingresso Linux**, per esempio quando i terminali possono usare solo la porta standard del protocollo, richiede [un passaggio in più](/docs/remote-access/tunnels-between-devices/#5-let-the-entry-device-listen). In alternativa, metti in ascolto il tunnel su una porta più alta: la sua porta non deve per forza coincidere con quella del server.

Quando una connessione non riesce, vedi [quando una connessione non riesce](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails). Se la connessione risulta `allowed` nell’[attività dei tunnel](/docs/remote-access/tunnel-activity/) ma il server rifiuta l’applicazione, controlla le impostazioni del server relative all’indirizzo del mittente.
