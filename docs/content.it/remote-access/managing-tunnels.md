---
title: "Gestire i tunnel"
weight: 10
slug: managing-tunnels
source_hash: d7f6347659a872ed4c49bec2026ab74263aaedb1bd13dd21c199ebbbb18ff1eb
---
{{< toc >}}

Un tunnel porta a una porta dietro un dispositivo, senza VPN e senza aprire porte sulla rete del dispositivo. Ne esistono tre tipi, che si distinguono per il punto di partenza:

| Tunnel | Parte da | Porta a | Usalo quando |
| --- | --- | --- | --- |
| **Verso un dispositivo** | una porta sul server Procy | una porta su un dispositivo o dietro di esso | ti servono SSH, desktop remoto o una pagina web di un dispositivo da un altro computer |
| **Tra dispositivi** (beta) | un indirizzo su un dispositivo | una porta su un secondo dispositivo o dietro di esso | una macchina senza Procy deve raggiungere un servizio altrove |
| **Da pagine web** (beta) | il browser di chi usa la tua applicazione web | un programma su un dispositivo | la tua applicazione usa dati conservati su un dispositivo |

Questa pagina tratta i tunnel **verso un dispositivo**: come crearli, usarli e chiuderli nell’interfaccia web e tramite l’API. Per gli altri, vedi [tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/) e [tunnel da pagine web](/docs/devices/direct-connections/#tunnels-from-web-pages). Tutti funzionano su Procy in hosting e sui server in self-hosting.

![Tunnel on demand: il dispositivo si connette in uscita e resta in attesa; tu richiedi un tunnel; il server apre una porta e lo comunica al dispositivo sulla connessione esistente; ti connetti a quella porta e arrivi alla porta del dispositivo](/docs/images/procy-on-demand-tunnel.svg)

Il dispositivo mantiene una sola connessione in uscita verso il server. Quando chiedi un tunnel, il server apre una porta (la **porta del server**) e inoltra tutto ciò che vi arriva, attraverso la connessione del dispositivo, a una porta del dispositivo (la **porta del dispositivo**). Non c’è nulla di aperto finché non lo chiedi e i tunnel si chiudono da soli quando restano inattivi.

{{< hint type=note >}}
**Senza una porta sul server:** [`procy forward`](/docs/remote-access/connecting-with-procy/) e i comandi `procy ssh`, `scp`, `rsync`, `sshfs` e `rdp` raggiungono una porta di un dispositivo tramite il tuo accesso, sulla porta 443, e non aprono alcuna porta sul server. Usa un tunnel su porta quando deve connettersi un programma su un altro computer, oppure per UDP, e solo dove la tua organizzazione consente le porte pubbliche.
{{< /hint >}}

La pagina **Tunnel** elenca tutti i tipi. La sua **Mappa** mostra i tuoi dispositivi con i loro tunnel. I dati che passano [direttamente](/docs/devices/direct-connections/), senza il server Procy, sono una linea dritta tra i due capi. La mappa, e la scelta **Unità** dell’elenco, mostrano anche le [unità mappate](/docs/remote-access/drives/), le [unità cloud e le copie](/docs/remote-access/cloud-storage/#the-tunnels-page) di ogni dispositivo.

Per creare tunnel il tuo gruppo di utenti ha bisogno del permesso **tunnels** (vedi [permessi](/docs/hosted/permissions-model/)) e vedi solo i dispositivi a cui hai accesso.

## Porte pubbliche nella tua organizzazione {#public-ports-in-your-organization}

Ogni tunnel verso un dispositivo è una porta pubblica: chiunque su internet può provare a connettersi e a tenerlo fuori c’è solo l’elenco di IP. I tunnel tra dispositivi non usano porte sul server, quindi nulla di questo li riguarda. Gli amministratori della tua organizzazione scelgono quanto è consentito in **Impostazioni → Organizzazione → Porte pubbliche** (vedi [organizzazioni](/docs/hosted/organizations/#public-ports)):

| Porte pubbliche | Cosa puoi aprire |
| --- | --- |
| **Disattivate** | Nessun tunnel verso i dispositivi. Connettiti con [`procy`](/docs/remote-access/connecting-with-procy/) o dal sito web. |
| **Con un elenco di IP** | Solo tunnel con un elenco di IP. Nessuna voce può essere più ampia di /8 per IPv4 o di /32 per IPv6. |
| **Aperte a tutti** | Tunnel con o senza elenco di IP, come prima. |

Le organizzazioni che esistevano prima dell’introduzione dell’impostazione mantengono **Aperte a tutti** finché un amministratore non la modifica. Ogni membro vede l’impostazione nella pagina Organizzazione.

L’impostazione riguarda ogni modo in cui si apre una porta: il modulo dei tunnel, l’API, `procy tunnel`, i tunnel salvati, un elenco di IP modificato, i [tunnel del dispositivo stesso](#tunnels-the-device-opens-itself) e i tunnel che un dispositivo recupera quando si riconnette. Viene verificata sul server che gestisce il dispositivo, subito prima che la porta si apra.

**Con le porte disattivate**, la scheda **Tunnel** di un dispositivo mostra il comando `procy` da usare al loro posto, con **Copia**: `procy ssh NAME` per un terminale su un dispositivo non Windows, `procy rdp NAME` per un desktop remoto e per qualsiasi dispositivo Windows, e `procy forward NAME PORT` per tutto il resto. Per ora anche le pagine web dei dispositivi richiedono `procy forward`. UDP non è possibile senza una porta pubblica: `procy forward` trasporta solo TCP.

**Con un elenco di IP**, l’elenco consente l’accesso in base all’indirizzo. Entra chiunque si connetta da un indirizzo consentito: per esempio tutti i computer dietro l’indirizzo NAT di un ufficio, quando quell’indirizzo è nell’elenco.

## Aprire un dispositivo nella tua app {#open-a-device-in-your-own-app}

Per SSH e desktop remoto non devi configurare un tunnel tu stesso. Il dispositivo deve essere online.

* **SSH:** apri il menu accanto a **Terminale** nella pagina del dispositivo e scegli **Apri nella mia app SSH**.
* **Desktop remoto:** fai clic su **Desktop remoto** su un dispositivo Windows, oppure scegli **Apri nella mia app di desktop remoto** nel suo menu. Gli altri dispositivi hanno questa voce nel menu **...** quando hanno una credenziale di desktop remoto salvata.

Entrambe le voci si trovano anche nel menu **...** della pagina del dispositivo e dell’elenco dei dispositivi, anche sui telefoni.

La finestra mostra prima il comando `procy` per il dispositivo, come `procy ssh web-01` o `procy rdp office-pc`, da copiare in un terminale. Non richiede alcuna porta sul server; **Installa procy** porta a [connettersi con procy](/docs/remote-access/connecting-with-procy/). Con le porte pubbliche disattivate, la finestra mostra solo questo. Altrimenti, sotto **Senza procy**, Procy apre verso il dispositivo un tunnel utilizzabile solo dal tuo indirizzo IP attuale e passa alla tua app l’indirizzo e il nome utente salvato: come link `ssh://` e, per il desktop remoto, come file `.rdp` o link `rdp://`, secondo la tua preferenza. Il tunnel si chiude dopo 5 minuti senza connessioni. Se hai già un tunnel adatto, viene riutilizzato; uno aperto a tutti, o solo ad altri indirizzi, non lo è mai.

* **Se non si apre nessuna app**, usa il comando o l’indirizzo nella finestra, con **Copia**. Un sito web non può sapere quali app hai.
* **La tua app chiede la password**, oppure usa la tua chiave SSH. Procy non trasmette le password salvate.
* **La porta** è quella salvata con la [credenziale](/docs/remote-access/terminal/#credentials) del dispositivo, altrimenti 22 per SSH e 3389 per il desktop remoto. Il nome utente è quello della credenziale. Se lo modifichi nella finestra, questo browser lo ricorda per il dispositivo.
* **Se il tuo indirizzo IP cambia**, per esempio passando dal Wi-Fi alla rete mobile, aprila di nuovo. I tunnel richiedono un indirizzo IPv4.

Per fare in modo che il pulsante principale usi la tua app, imposta **Impostazioni → Profilo → Preferenze → Apri le sessioni in**, separatamente per SSH e desktop remoto. L’impostazione viene conservata nel tuo browser.

{{< hint type=note >}}
Le porte del server vengono riutilizzate per altri dispositivi. Il tuo client SSH potrebbe quindi avvisarti che la chiave host di un indirizzo è cambiata, perché lì ha visto un altro dispositivo. Rimuovi la vecchia voce con `ssh-keygen -R '[<host>]:<port>'`. Se ricevi l’avviso per un tunnel verso lo stesso dispositivo di prima, scopri il motivo prima di continuare.
{{< /hint >}}

## Creare un tunnel nell’interfaccia web {#create-a-tunnel-in-the-web-interface}

Puoi partire dalla pagina **Tunnel** (scegli il dispositivo sotto **Nuovo tunnel**) oppure dalla pagina di un dispositivo, scheda **Tunnel**, **Aggiungi tunnel**. Entrambe mostrano lo stesso modulo.

1. **Servizio**: scegli cosa vuoi raggiungere. La porta del dispositivo viene compilata automaticamente:

   | Servizio | Porta del dispositivo |
   | --- | --- |
   | SSH | 22 |
   | RDP | 3389 |
   | VNC | 5900 |
   | HTTP | 80 |
   | HTTPS | 443 |
   | Altro | qualsiasi porta; scegli TCP, UDP o TCP + UDP |
   | Inoltro | una porta su un *altro* host raggiungibile dal dispositivo (vedi [inoltro del servizio](#reach-other-hosts-through-a-device)) |

   Modifica **Porta del dispositivo** se il servizio è in ascolto altrove.
2. **Porta del server**: lascia **Porta libera casuale**. Il server sceglie una porta libera dal suo intervallo per i tunnel.
3. **Consentito da**: chi può connettersi alla porta del server.
   * **Solo il mio indirizzo IP attuale** (predefinito): solo l’indirizzo pubblico da cui stai navigando.
   * **Intervallo di rete specifico**: un elenco separato da virgole di indirizzi IP o intervalli CIDR, per esempio `198.51.100.0/24,203.0.113.7`. È supportato solo IPv4.
   * **Nessuna restrizione (chiunque può accedere)**: chiunque trovi la porta può raggiungere il dispositivo. Devi spuntare **Sono consapevole del rischio**. Evita questa scelta per qualsiasi cosa sensibile. È disponibile solo quando le porte pubbliche della tua organizzazione sono **Aperte a tutti**.

   Quando è richiesto un elenco di IP, il modulo rifiuta una voce più ampia di /8, come `10.0.0.0/7`.
4. **Chiudi automaticamente**:
   * **Dopo un’inattività di *N* min** (attivo per impostazione predefinita, 5 minuti): il tunnel si chiude quando non passano dati per quel tempo. Togli la spunta per mantenere il tunnel aperto anche quando è inattivo.
   * **Elimina dopo *h* h *m* min**: chiude il tunnel dopo un tempo fisso, che sia usato o meno (al massimo 31 giorni).
5. Se vuoi, spunta **Salva nella libreria per riutilizzarlo in seguito** e assegnagli un nome. Le impostazioni del tunnel vengono salvate nella scheda **Tunnel** del dispositivo sotto **Tunnel salvati e inoltro del servizio**.
6. Fai clic su **Crea tunnel**.

Se il server non riesce a creare il tunnel, il modulo lo segnala. Le cause più comuni sono che nulla è in ascolto sulla porta del dispositivo, che esiste già un tunnel verso quella porta con lo stesso elenco di accesso, o che le porte pubbliche della tua organizzazione non lo consentono.

Con le porte pubbliche disattivate il modulo non c’è. La scheda indica "Le porte pubbliche sono disattivate in questa organizzazione." e mostra invece il comando `procy` per il dispositivo.

{{< hint type=note >}}
Il server verifica che la porta del dispositivo sia in ascolto prima di aprire il tunnel. Un dispositivo può anche limitare le destinazioni raggiungibili dai tunnel con `tunnel_allowed` nel suo `rport.conf`; un tunnel fuori da quell’elenco viene rifiutato con "Tunnel destination is not allowed by client configuration."

Un dispositivo il cui `rport.conf` contiene `accept_from_server = false` non accetta tunnel dal server (vedi [cosa accetta un dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Per raggiungerlo usa `procy forward`.
{{< /hint >}}

## Connettersi {#connect}

I tunnel attivi sono elencati nella pagina **Tunnel** e nella scheda **Tunnel** del dispositivo, con la porta del server, chi può connettersi e quando il tunnel si chiude. Seleziona un tunnel nella pagina Tunnel per vedere **Connettiti a *dispositivo*** con un comando pronto e un pulsante **Copia**. Il pulsante **Connetti** (o **Apri**) avvia un client al posto tuo:

* **SSH**: chiede il nome utente sul dispositivo, poi apre il client SSH del tuo sistema tramite un link `ssh://`, oppure l’estensione Secure Shell per Chrome se l’hai attivata. Il comando mostrato è simile a `ssh -p 20417 <user>@usc1-1.connect.procy.sh`.
* **RDP**: scarica un file `.rdp` per qualsiasi client RDP, oppure apre un link `rdp://`, secondo la tua preferenza.
* **VNC**: apre un link `vnc://` nel tuo visualizzatore VNC.
* **HTTP / HTTPS**: apre la pagina in una nuova scheda del browser.

Imposta le tue preferenze predefinite in **Impostazioni → Profilo**: **Nome utente RDP predefinito**, **Larghezza** e **altezza della finestra preferite**, **Apri le connessioni RDP non basate sul browser con** e **Usa l’estensione Secure Shell per Chrome**. Vengono conservate nel tuo browser.

L’host del tunnel è il server che gestisce la connessione del dispositivo. Su Procy in hosting è un nodo regionale come `usc1-1.connect.procy.sh`, con le porte 20000–30000; il tuo firewall deve consentirle in uscita (vedi [requisiti di rete](/docs/hosted/network-requirements/)). Usa sempre l’host e la porta indicati dal tunnel.

## Chiudere un tunnel {#close-a-tunnel}

Fai clic sull’azione di chiusura accanto al tunnel nella pagina Tunnel, oppure su **Elimina** nel menu del tunnel nella scheda Tunnel del dispositivo. Le connessioni aperte attraverso il tunnel vengono interrotte.

I tunnel si chiudono anche quando un amministratore limita le porte pubbliche: passando da **Aperte a tutti** a **Con un elenco di IP**, si chiude ogni tunnel senza elenco o con una voce più ampia del consentito; passando a **Disattivate**, si chiudono tutti i tunnel. Le loro connessioni aperte terminano insieme a loro. L’[attività dei tunnel](/docs/remote-access/tunnel-activity/#why-a-connection-ended) mostra una connessione di questo tipo come "Chiusa: le porte pubbliche sono state limitate".

## Quando il dispositivo si riconnette {#when-the-device-reconnects}

Un tunnel aperto sul sito web, tramite l’API o con `procy tunnel` ritorna quando il suo dispositivo si riconnette: dopo un’interruzione di rete, dopo un riavvio del dispositivo o del server e, in un cluster, anche quando il dispositivo ritorna su un altro nodo. Mantiene il proprio id, la propria porta se è libera (altrimenti ne riceve un’altra, nel caso di una porta scelta dal server), il proprio elenco di IP, le impostazioni di proxy e di autenticazione di base e l’ora in cui è stato aperto.

Ognuno viene verificato di nuovo come se venisse aperto in quel momento: le porte pubbliche della tua organizzazione, le richieste di accesso approvate, `tunnel_allowed` e `accept_from_server` del dispositivo, e le porte consentite dal server. Un tunnel non ritorna quando:

* qualcuno lo ha chiuso;
* le porte pubbliche dell’organizzazione non lo consentono più;
* il suo tempo **Elimina dopo** è trascorso. Quel tempo viene mantenuto: un tunnel aperto per due ore si chiude due ore dopo l’apertura, anche se nel frattempo il dispositivo non era raggiungibile;
* è rimasto inattivo per il suo tempo di **inattività**. Il tempo si conta dall’ultimo utilizzo del tunnel, che il server annota quando il dispositivo si disconnette e ogni pochi minuti mentre il tunnel è in uso; la riconnessione non lo azzera. Per un tunnel annotato da un server della versione 0.41 o precedente, che non annotava l’utilizzo, il tempo si conta dall’apertura del tunnel;
* non può ritornare com’era: una porta scelta da te che ora è occupata (o nessuna porta libera), un proxy o un’autenticazione di base che il server non riesce a configurare;
* è stato aperto in un’altra organizzazione, per esempio prima che il dispositivo venisse spostato. Spostare un dispositivo non porta con sé i suoi tunnel aperti;
* il controllo `tunnel_allowed` del dispositivo fallisce o non risponde: il dispositivo verifica i propri tunnel uno dopo l’altro, e quelli senza risposta entro circa 10 secondi dalla riconnessione non ritornano;
* non è possibile leggere la versione del dispositivo, come nel caso di una build personalizzata;
* in un cluster, due nodi hanno copie diverse del tunnel (un altro elenco di IP, un’altra autenticazione o un’altra destinazione) e non si riesce a stabilire quale sia la più recente.

Un tunnel che ritorna mentre le richieste di accesso del dispositivo non possono ancora essere verificate viene ritentato per due minuti, e non oltre il suo tempo **Elimina dopo**; non compare nell’elenco finché non è aperto. Trascorso quel tempo viene abbandonato.

Un tunnel che ritorna mantiene così com’è il limite di trasferimento della sua organizzazione: quando l’organizzazione ha superato il trasferimento previsto dal piano, il tunnel ritorna alla velocità ridotta, come i tunnel rimasti aperti.

In un cluster, la chiusura di un tunnel o la restrizione del suo elenco di IP vengono scritte nel database prima della risposta alla modifica, così restano valide anche se il nodo si ferma subito dopo; se in quel momento il database non è raggiungibile, la modifica viene comunque applicata e confermata, e scritta quando il database torna disponibile.

Il log del server indica quale tunnel non è ritornato e perché. Il dispositivo si connette in ogni caso.

Quando il dispositivo ritorna con una nuova connessione prima che il server si accorga che la vecchia non c’è più (una breve interruzione di rete), il server chiude prima la vecchia connessione e attende fino a circa 3 secondi che i suoi tunnel si fermino, così che ritornino sulle stesse porte.

Un tunnel con un sottodominio riceve una propria route nel server web per quel sottodominio. Quando il tunnel termina e la route non può essere rimossa subito, il server riprova in background e tiene inutilizzata la porta del tunnel finché la route non è sparita, così che il sottodominio non porti mai a un altro dispositivo.

L’host di un tunnel ritornato è il nodo che ora gestisce il dispositivo: in un cluster con un nome per ogni nodo, l’host può cambiare mentre la porta resta la stessa. Usa sempre l’host e la porta indicati dal tunnel.

## Raggiungere altri host tramite un dispositivo {#reach-other-hosts-through-a-device}

Un dispositivo può inoltrare verso altri host della sua rete, per esempio la pagina web di una stampante, uno switch o un server senza il client Procy. Scegli **Inoltro** come servizio, seleziona il **Servizio inoltrato** (SSH, RDP, HTTP, ...), inserisci **IP / nome host di destinazione** così come lo vede il dispositivo (per esempio `192.168.1.20`) e imposta la **Porta del dispositivo**.

Il dispositivo deve essere autorizzato a raggiungere quella destinazione. Per impostazione predefinita può raggiungere qualsiasi indirizzo; il suo amministratore può limitarlo con `tunnel_allowed` in `rport.conf`, per esempio `tunnel_allowed = ['127.0.0.0/8']` per consentire tunnel solo verso il dispositivo stesso. Una voce con la sola porta, come `':22'`, consente quella porta sul dispositivo stesso; per consentirla su ogni host raggiungibile dal dispositivo, scrivi `'0.0.0.0/0:22'`. I client fino alla versione 0.30.1 interpretavano `':22'` come porta 22 su ogni host. Vedi `rport.example.conf` per altri esempi.

## Gestire i tunnel tramite l’API {#manage-tunnels-through-the-api}

Tutto ciò che è descritto sopra è disponibile tramite l’API. Gli esempi usano un [token API](/docs/api-and-cli/api-authentication/) e Procy in hosting; per il tuo server, sostituisci `procy.sh` con il suo indirizzo.

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

### Elencare i tunnel {#list-tunnels}

Tutti i tunnel attivi che puoi vedere:

```shell
curl -s -u "$CREDS" "$PROCY/tunnels" | jq
```

I tunnel di un dispositivo fanno parte dei dettagli del dispositivo:

```shell
CLIENT_ID=2ba9174e-640e-4694-ad35-34a2d6f3986b
curl -s -u "$CREDS" "$PROCY/clients/$CLIENT_ID" | jq '.data.tunnels'
```

### Creare un tunnel {#create-a-tunnel}

`PUT /clients/{client_id}/tunnels` con le impostazioni come parametri di query:

```shell
curl -s -u "$CREDS" -X PUT -G "$PROCY/clients/$CLIENT_ID/tunnels" \
  -d remote=22 \
  -d scheme=ssh \
  -d acl=203.0.113.7 \
  -d idle-timeout-minutes=15 | jq
```

*`-G` fa sì che curl aggiunga le coppie `-d` all’URL.*

La risposta contiene il nuovo tunnel:

```json
{
  "data": {
    "id": "1",
    "lhost": "0.0.0.0",
    "lport": "20417",
    "rhost": "0.0.0.0",
    "rport": "22",
    "lport_random": true,
    "scheme": "ssh",
    "acl": "203.0.113.7",
    "idle_timeout_minutes": 15,
    "tunnel_host": "usc1-1.connect.procy.sh"
  }
}
```

Connettiti a `tunnel_host` (o all’indirizzo del tuo server, se è vuoto) sulla porta `lport`.

Parametri:

`remote` (obbligatorio)
: La porta del dispositivo, come `22`, oppure `<host>:<port>` per inoltrare tramite il dispositivo verso un altro host, come `192.168.1.20:80`.

`local`
: La porta del server. Omettila per ottenere una porta libera casuale. Deve rientrare in `used_ports` del server (predefinito `20000-30000`) e non essere in `excluded_ports`.

`scheme`
: Cosa trasporta il tunnel: `ssh`, `rdp`, `vnc`, `http`, `https` o un altro schema URI lungo fino a 15 caratteri. Serve a costruire i link e a scegliere il proxy del browser.

`protocol`
: `tcp` (predefinito), `udp` o `tcp+udp`.

`acl`
: Indirizzi IPv4 o intervalli CIDR separati da virgole a cui è consentito connettersi, come `203.0.113.7,198.51.100.0/24`. Omettilo per consentire l’accesso a chiunque.

`idle-timeout-minutes`
: Chiude il tunnel dopo questo numero di minuti di inattività. Predefinito 5, al massimo una settimana (10080).

`skip-idle-timeout`
: `1` mantiene il tunnel aperto anche quando è inattivo. Non combinarlo con `idle-timeout-minutes`.

`auto-close`
: Chiude il tunnel dopo un tempo fisso, espresso come durata, per esempio `90m` o `2h30m` (al massimo 31 giorni).

`check_port`
: `0` salta la verifica che la porta del dispositivo sia in ascolto (solo TCP; attiva per impostazione predefinita).

`name`
: Un’etichetta per il tunnel.

`http_proxy`, `host_header`, `auth_user`, `auth_password`
: Il proxy integrato per il browser sui server in self-hosting; vedi [il reverse proxy più sotto](#reverse-proxy-for-web-pages).

Gli errori vengono restituiti con un codice che puoi verificare, per esempio `ERR_CODE_TUNNEL_TO_PORT_EXIST` (esiste già un tunnel verso quella porta con lo stesso elenco di accesso), `ERR_CODE_REMOTE_PORT_NOT_OPEN` (nulla è in ascolto sulla porta del dispositivo), `ERR_CODE_LOCAL_PORT_IN_USE` e `ERR_CODE_INVALID_ACL`. Su Procy in hosting, un’organizzazione che ha raggiunto il proprio [limite rigido di trasferimento](/docs/hosted/billing-and-usage/#when-you-reach-the-transfer-allowance) riceve `403` con `ERR_CODE_TRANSFER_LIMIT` per i nuovi tunnel.

Quando le [porte pubbliche](#public-ports-in-your-organization) della tua organizzazione non consentono il tunnel, la risposta arriva prima che al dispositivo venga chiesto qualsiasi cosa:

| Codice | HTTP | Messaggio |
| --- | --- | --- |
| `ERR_CODE_PUBLIC_PORTS_OFF` | 403 | Public ports are off in this organization. Connect with procy forward instead: procy forward DEVICE PORT. |
| `ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED` | 400 | This organization allows public ports only with an IP list. Add the addresses that may connect. |
| `ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE` | 400 | *entry* is wider than this organization allows (at most /8 for IPv4, /32 for IPv6). |
| `ERR_CODE_PUBLIC_PORTS_UNKNOWN` | 503 | The server couldn't check this organization's public ports setting. Try again in a minute. |

`ERR_CODE_PUBLIC_PORTS_UNKNOWN` significa che il server non è riuscito a leggere l’impostazione. In tal caso non apre nuove porte e non chiude quelle aperte. Un dispositivo che rifiuta le connessioni create dal server risponde `409` con `ERR_CODE_DEVICE_REFUSES_SERVER`: "NAME doesn't accept connections made by the Procy server (its [connections] accept_from_server setting)."

### Modificare chi può connettersi {#change-who-may-connect}

Sostituisci l’elenco di accesso di un tunnel attivo:

```shell
curl -s -u "$CREDS" -X PUT "$PROCY/clients/$CLIENT_ID/tunnels/1/acl" \
  -H 'Content-Type: application/json' \
  --data-raw '{"acl": "203.0.113.7,198.51.100.0/24"}'
```

Le connessioni aperte da un indirizzo che il nuovo elenco non consente terminano subito; quelle da indirizzi consentiti proseguono. L’attività dei tunnel mostra ognuna di quelle terminate come "Terminata: non è più nell’elenco di IP del tunnel". Attraverso il proxy del browser, anche le pagine e i websocket aperti da un indirizzo di questo tipo terminano. Un elenco non valido non modifica nulla, e lo stesso vale per uno non consentito dalle porte pubbliche della tua organizzazione: la risposta è il codice della tabella sopra.

### Chiudere un tunnel tramite l’API {#close-a-tunnel-through-the-api}

```shell
curl -s -u "$CREDS" -X DELETE "$PROCY/clients/$CLIENT_ID/tunnels/1"
```

Aggiungi `?force=1` per chiuderlo anche mentre ci sono connessioni aperte.

### Tunnel salvati {#stored-tunnels}

I tunnel salvati sono impostazioni di tunnel memorizzate per dispositivo: `GET`, `POST`, `PUT` e `DELETE` su `/clients/{client_id}/stored-tunnels`. Vedi il [riferimento dell’API](/docs/api/).

Il salvataggio di un tunnel che le porte pubbliche della tua organizzazione non permetterebbero di avviare viene rifiutato con lo stesso codice dell’avvio. I tunnel salvati prima di una modifica restano; l’interfaccia web contrassegna quelli che non possono avviarsi, per esempio con "Non può avviarsi finché le porte pubbliche sono disattivate".

## Tunnel aperti dal dispositivo stesso {#tunnels-the-device-opens-itself}

Un dispositivo può anche aprire tunnel all’avvio, elencati come `remotes` nel suo `rport.conf`:

```toml
[client]
  remotes = ['22', '3389:3389']
```

`'22'` rende disponibile la porta 22 del dispositivo su una porta casuale del server; `'2222:22'` usa la porta 2222 del server. Questi tunnel restano attivi finché il dispositivo è connesso e tengono una porta aperta per tutto il tempo, quindi preferisci i [tunnel on demand](/docs/remote-access/on-demand-tunnels/), a meno che non ti serva una porta fissa.

I tunnel del dispositivo stesso seguono le porte pubbliche della tua organizzazione come tutti gli altri. Un tunnel non consentito dall’impostazione non viene aperto; il dispositivo si connette comunque e tutto il resto funziona: comandi, script, terminali e `procy forward`. Questo vale anche per i client meno recenti. Un dispositivo con `accept_from_server = false` non apre tunnel propri: registra nel log `remotes are ignored: [connections] accept_from_server = false` e si connette senza di essi.

## Reverse proxy per le pagine web {#reverse-proxy-for-web-pages}

**Solo self-hosting.** Un server in self-hosting può anteporre a un tunnel un proprio reverse proxy HTTPS, così da aprire l’interfaccia web di un dispositivo (router, switch, NAS) con il certificato valido del server invece di quello autofirmato del dispositivo e, se vuoi, protetta da nome utente e password. Lo stesso proxy serve [noVNC](/docs/remote-access/novnc-proxy/) e [RDP nel browser](/docs/remote-access/rdp-proxy/). Non è disponibile su Procy in hosting; l’interfaccia web nasconde l’opzione quando il server non la offre.

{{< mermaid class="text-center">}}
flowchart LR
  0[Il tuo browser] --> 1[Proxy HTTPS sul server] --> 2[Tunnel] --> 3[Client Procy] --> 4[Server web]
{{< /mermaid >}}

Attivalo con un certificato e una chiave nella sezione `[server]` di `rportd.conf`, poi riavvia `rportd`:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
```

Il certificato deve corrispondere al nome host con cui apri i tunnel, quindi raggiungi il server per nome, non per indirizzo IP. Se esegui l’API sullo stesso nome, puoi usare lo stesso certificato. Puoi anche lasciare che il server ottenga da solo un certificato con `tunnel_enable_acme` (vedi [l’ACME integrato](/docs/self-hosting/securing-rportd-with-https/#use-the-built-in-acme)).

Con il proxy attivo, il modulo dei tunnel mostra **Apri nel browser tramite il proxy HTTP integrato** per HTTP e HTTPS. Tramite l’API, aggiungi `http_proxy=1`:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=192.168.1.1:443 \
  -d scheme=https \
  -d acl=203.0.113.7 \
  -d http_proxy=1 \
  -d host_header=router.lan \
  -d auth_user=admin \
  -d auth_password='<password>' | jq
```

* Il proxy è in ascolto sulla porta del server del tunnel; il tunnel vero e proprio dietro di esso è vincolato solo a localhost. L’elenco di accesso si applica al proxy.
* `host_header` sostituisce l’intestazione `Host` inviata al dispositivo, per i server web che richiedono un nome particolare. Per impostazione predefinita viene passata l’intestazione del tuo browser.
* `auth_user` e `auth_password` (entrambi o nessuno) antepongono alla pagina un’autenticazione HTTP di base.

Apri `https://procy.example.com:<lport>/`, oppure il `tunnel_url` della risposta se il server usa i [sottodomini](/docs/remote-access/tunnels-on-subdomains/).
