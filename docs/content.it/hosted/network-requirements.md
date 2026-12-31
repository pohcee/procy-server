---
title: "Requisiti di rete e regole del firewall"
weight: 60
slug: network-requirements
source_hash: 7f59239a2a6d1921228f3b74918d8efec93ae3f7e55a4928eb04472dc025a9f3
---
{{< toc >}}

Questa pagina elenca ciò che il tuo firewall, il tuo proxy o il tuo elenco di indirizzi consentiti deve lasciar passare
per Procy in hosting su `procy.sh`. È rivolta agli amministratori IT e di rete delle sedi in cui si trovano i tuoi
dispositivi e i tuoi utenti. Se gestisci un tuo server Procy, valgono le stesse regole con i nomi e le porte del tuo
server.

Tutto il traffico è **in uscita** dalla tua rete. Procy non ha mai bisogno di una porta in entrata né di un port
forwarding dalla tua parte: il dispositivo si collega in uscita e tiene aperta la connessione. L’unica eccezione è facoltativa: per le
[connessioni dirette](/docs/devices/direct-connections/), una sede con un router restrittivo può inoltrare una porta UDP a un dispositivo.

## Dispositivi (il client Procy) {#devices-the-procy-client}

Ogni dispositivo su cui è in esecuzione il client ha bisogno di:

| Destinazione | Porta | Motivo |
| --- | --- | --- |
| `connect.procy.sh` | TCP 80 (o 443) | La connessione del dispositivo a Procy (un WebSocket di lunga durata). |
| `us-central1.connect.procy.sh` | TCP 80 | Fallback regionale, usato se `connect.procy.sh` non è raggiungibile (se impostato come server di fallback). |
| `us-east1.connect.procy.sh` | TCP 80 | Fallback regionale (se impostato come server di fallback). |
| `procy.sh` | TCP 443 | Installazione e aggiornamento del client (`https://procy.sh/downloads/...`) e associazione. |

Durante l’installazione, gli installer per Linux e Windows chiedono anche a `ip-api.com` (TCP 80) la città e il paese
del dispositivo, per impostarli come [etichette](/docs/devices/attributes/). Se la richiesta non riesce, il dispositivo
semplicemente non riceve etichette di posizione.

**Porte 80 e 443:** di norma i client si collegano a `connect.procy.sh:80`. Dove in uscita è consentito solo HTTPS,
imposta come server del client `https://connect.procy.sh` (porta 443). In entrambi i casi il client verifica
l’impronta della chiave del server stesso, quindi in pratica la porta 80 non è meno sicura.

**Proxy web e ispezione TLS:** la connessione è un WebSocket. Un proxy deve consentire l’`Upgrade` HTTP a WebSocket e
non deve interrompere le connessioni di lunga durata; dopo un’interruzione il client si riconnette da solo, ma ogni
interruzione fa cadere le sessioni in corso. Se il tuo proxy ispeziona il TLS, escludi `connect.procy.sh`
dall’ispezione oppure usa la porta 80.

### Archiviazione cloud {#cloud-storage}

I dispositivi con [copie o unità cloud](/docs/remote-access/cloud-storage/) raggiungono Google da soli. Il contenuto dei
file passa direttamente tra il dispositivo e il bucket, non attraverso Procy:

| Destinazione | Porta | Motivo |
| --- | --- | --- |
| `storage.googleapis.com` | TCP 443 | Lettura e scrittura del bucket. |
| `oauth2.googleapis.com` | TCP 443 | Solo per le posizioni di archiviazione con l’accesso del dispositivo stesso, per accedere con il suo file della chiave o con le credenziali di gcloud. |
| `169.254.169.254` | TCP 80 | Solo su una VM Google Cloud che usa il proprio account di servizio (il server dei metadati; mai attraverso un proxy). |
| il file server dell’unità condivisa | TCP 445 | Solo per la copia di un’unità condivisa salvata in Procy, che il dispositivo legge tramite SMB. |

Le copie passano attraverso il proxy impostato nel client (`[client] proxy`), se ne ha uno. Se il tuo proxy ispeziona il
TLS, escludi `storage.googleapis.com` dall’ispezione.

## Persone che usano l’interfaccia web e procy {#people-using-the-web-interface-and-procy}

I computer delle persone che gestiscono i dispositivi hanno bisogno di:

| Destinazione | Porta | Motivo |
| --- | --- | --- |
| `procy.sh` | TCP 443 | L’interfaccia web, l’API, questa documentazione e i comandi `procy`. |
| `accounts.google.com` | TCP 443 | Solo per l’accesso con Google. |
| `login.microsoftonline.com` | TCP 443 | Solo per l’accesso con Microsoft. |
| `storage.googleapis.com` | TCP 443 | Solo per l’[archiviazione condivisa](/docs/remote-access/shared-storage/) come unità (`procy mount shared`): i suoi file passano direttamente tra il computer e Google. |
| `usc1-1.connect.procy.sh`, `use1-1.connect.procy.sh` | TCP 20000–30000 | Solo per i tunnel su porta (vedi sotto). |

L’interfaccia web e i [comandi `procy`](/docs/remote-access/connecting-with-procy/) (`procy forward`,
`procy connect`, `procy ssh`, `scp`, `rsync`, `sshfs` e `rdp`) richiedono solo la porta 443 in uscita. Funzionano
attraverso un proxy HTTPS che consente i WebSocket; vedi [proxy](/docs/remote-access/connecting-with-procy/#proxies).

Le porte 20000–30000 servono solo per i [tunnel su porta](/docs/remote-access/managing-tunnels/): un tunnel si apre
sul server che gestisce il dispositivo, su una porta di questo intervallo; il suo link indica quale. Quando apri un
tunnel puoi limitarlo al tuo indirizzo (l’elenco di accesso del tunnel). Fallo per tutto ciò che è sensibile.

Se la tua organizzazione ha le [porte pubbliche](/docs/hosted/organizations/#public-ports) disattivate, nessuno ha
bisogno di questo intervallo: non ci sono tunnel su porta e tutto passa dalla porta 443. L’UDP verso un dispositivo è
l’unica cosa che richiede un tunnel su porta.

Tutto questo riguarda i computer delle persone. I dispositivi stessi continuano a connettersi come descritto
[sopra](#devices-the-procy-client), sulla porta 80 o 443.

## Connessioni dirette {#direct-connections}

Le [connessioni dirette](/docs/devices/direct-connections/) vanno direttamente tra due dispositivi, oppure tra il computer o il browser
di una persona e un dispositivo, e non passano da Procy. Sono facoltative, e restano disattivate finché un amministratore della tua
organizzazione non le attiva per un tunnel o per `procy`. In quel caso entrambi i capi hanno bisogno anche di questo, in uscita:

| Destinazione | Porta | Perché |
| --- | --- | --- |
| `us-central1.connect.procy.sh`, `us-east1.connect.procy.sh` | UDP 3478 | Per conoscere il proprio indirizzo esterno (STUN). Non trasporta dati. |
| l’altro capo, quindi qualsiasi indirizzo | UDP, qualsiasi porta | La connessione vera e propria, cifrata da un capo all’altro. |

Dove questo non è consentito, o i router di entrambi i capi sono restrittivi, si può
[inoltrare una porta UDP al dispositivo](/docs/devices/direct-connections/#forward-a-port). Senza una via diretta, i tunnel tra dispositivi e
`procy` possono passare da Procy come sempre.

## Se il tuo firewall consente solo indirizzi IP {#if-your-firewall-allows-ip-addresses-only}

Preferisci regole basate sui nomi host: gli indirizzi possono cambiare quando Procy aggiunge regioni. Se la tua
apparecchiatura può consentire solo indirizzi, questi sono quelli attuali:

| Nome | Indirizzo |
| --- | --- |
| `connect.procy.sh`, `procy.sh` | `34.149.36.189` (load balancer globale di Google; un solo indirizzo in tutto il mondo) |
| `us-central1.connect.procy.sh`, `usc1-1.connect.procy.sh` | `35.232.37.46` |
| `us-east1.connect.procy.sh`, `use1-1.connect.procy.sh` | `34.26.223.147` |

Questi indirizzi sono statici. Consulta questa pagina quando un dispositivo smette di connettersi dopo una modifica al
firewall.

## Email da Procy {#email-from-procy}

Le email di registrazione, di invito e di notifica arrivano da `procy@procy.sh` tramite Google Workspace (SPF, DKIM e
DMARC sono configurati per `procy.sh`). Se il tuo filtro di posta le trattiene, consenti quel mittente. Le domande
vanno a [support@procy.sh](mailto:support@procy.sh), le segnalazioni di sicurezza a
[security@procy.sh](mailto:security@procy.sh).

## Verifica da un dispositivo {#checking-from-a-device}

Dalla rete del dispositivo:

```sh
# Linux / macOS: un 404 significa che la connessione funziona (il server risponde con 404 alle normali richieste web).
curl -s -o /dev/null -w '%{http_code}\n' http://connect.procy.sh/
curl -s -o /dev/null -w '%{http_code}\n' https://connect.procy.sh/
```

```powershell
# Windows
Test-NetConnection connect.procy.sh -Port 80
Test-NetConnection connect.procy.sh -Port 443
```

Se questi comandi non riescono mentre altri siti web funzionano, il tuo firewall o il tuo proxy blocca Procy: consenti
le destinazioni elencate sopra.
