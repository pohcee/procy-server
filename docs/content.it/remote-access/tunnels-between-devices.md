---
title: "Tunnel tra dispositivi"
weight: 11
slug: tunnels-between-devices
source_hash: 16e87d839d4aad681313a2852186851cfa7b4e728fe884dbe9b1f55e28832263
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** I tunnel tra dispositivi sono una novità. Con la versione 0.46.0 o successiva del client Procy su entrambi i dispositivi e, se lo gestisci tu, del server Procy, li configuri solo in Procy. Funzionano anche i client dalla 0.33.0 in poi, ma richiedono [righe nel loro `rport.conf`](#lines-in-rportconf).
{{< /hint >}}

Un tunnel tra dispositivi consente a una macchina che non può eseguire Procy, come un terminale di magazzino o un controller, di raggiungere **un** servizio in un’altra sede. La macchina si connette a un indirizzo su un dispositivo vicino. La connessione esce da un secondo dispositivo, che la inoltra al servizio.

```text
LAN machine ─────────▶ entry device ═════════▶ Procy ═════════▶ exit device ─────────▶ target
192.0.2.31             192.0.2.20:11112                                                127.0.0.1:11112
       not encrypted               encrypted from the entry               not encrypted
       by Procy                    device to the exit device              by Procy
```

| Nome | Che cos’è |
| --- | --- |
| **Dispositivo di ingresso** | il dispositivo da cui parte il tunnel: è in ascolto per le macchine della LAN |
| **Dispositivo di uscita** | il dispositivo che si connette alla destinazione |
| **Destinazione** | l’unico `host:port` a cui porta il tunnel, visto dal dispositivo di uscita |
| **Origini consentite** | gli indirizzi delle macchine della LAN che possono usare il tunnel |

La macchina della LAN non ha bisogno di software, VPN o password. Le indichi solo un altro indirizzo a cui connettersi. Un tunnel tra dispositivi trasporta qualsiasi protocollo TCP senza modificarlo, e solo TCP. Entrambi i dispositivi devono appartenere alla stessa organizzazione.

`rport.conf`, `rportd.conf` e l’API chiamano questi tunnel *doors*: `[doors]`, `[[doors.entry]]`, `/doors`.

Per raggiungere un dispositivo dal tuo computer, usa invece un [tunnel verso un dispositivo](/docs/remote-access/managing-tunnels/) oppure [`procy`](/docs/remote-access/connecting-with-procy/). Per un esempio completo, leggi prima questa pagina, poi [Un’applicazione attraverso un tunnel](/docs/remote-access/tcp-tunnel/).

## Cosa è cifrato {#what-is-encrypted}

I server Procy inoltrano questo traffico cifrato e non ne vedono il contenuto. Con l’opzione [Percorso dei dati](#how-the-data-goes) può anche andare direttamente da un dispositivo all’altro, cifrato allo stesso modo. Procy non cifra le altre due parti del percorso: dalla macchina della LAN al dispositivo di ingresso e dal dispositivo di uscita alla destinazione.

| Parte del percorso | Cifrata |
| --- | --- |
| Macchina della LAN → dispositivo di ingresso | solo se lo fa l’applicazione |
| Dispositivo di ingresso → Procy → dispositivo di uscita | sì, con TLS 1.3 da dispositivo a dispositivo |
| Dispositivo di uscita → destinazione | solo se lo fa l’applicazione |

Mantieni brevi le due parti non cifrate:

* **Esegui il client del dispositivo di uscita sulla macchina di destinazione stessa**, con una destinazione come `127.0.0.1:11112`. In questo modo quella parte non lascia mai la macchina.
* **Colloca il dispositivo di ingresso sullo stesso switch o sulla stessa VLAN della macchina della LAN.** Se la macchina che invia può eseguire il client Procy, rendila il dispositivo di ingresso e mettila in ascolto su `127.0.0.1`.

Il server vede comunque quale tunnel viene usato, l’indirizzo di origine, gli orari e il numero di byte.

### Cosa non copre {#what-this-doesnt-cover}

Un tunnel tra dispositivi protegge il traffico che lo attraversa. Non chiude le altre vie d’accesso ai due dispositivi. Chi controlla il server Procy, o l’account di un amministratore, potrebbe usare queste:

* **Comandi, script e ricezione di file**, dove sono attivi. Vengono eseguiti con lo stesso utente del client, quindi potrebbero leggere la chiave del dispositivo o modificarne la configurazione.
* **Accessi salvati.** Un accesso SSH o Windows salvato in Procy, o usato tramite Procy, apre il dispositivo stesso.
* **Tunnel verso il dispositivo e altre connessioni** verso la stessa destinazione, se il dispositivo le accetta.
* **Aggiornamenti del client** che arrivano tramite Procy.
* **Il tunnel stesso.** Procy comunica ai dispositivi dove porta un tunnel, quindi si potrebbe cambiarne la destinazione o farlo arrivare a un altro dispositivo.

Per chiuderle, fai quanto segue su **entrambi** i dispositivi:

1. Disattiva ciò che non ti serve e rifiuta le altre connessioni in `rport.conf`:

   ```toml
   [remote-commands]
     enabled = false
   [remote-scripts]
     enabled = false
   [file-reception]
     enabled = false
   [connections]
     accept_from_server = false
     accept_people = false
   ```

   Modifica queste sezioni dove esistono già nel file; una sezione può comparire una sola volta. I tunnel tra dispositivi continuano a funzionare con tutte queste opzioni disattivate. Il terminale, il desktop remoto, le unità, i tunnel verso il dispositivo e `procy` no.
2. Fissa il tunnel nel file: metti `from_server = false` sotto `[doors]` e aggiungi le [righe](#lines-in-rportconf) del tunnel. Così Procy non può né aprire lì un altro tunnel tra dispositivi né portare questo altrove. Con i comandi o le connessioni disattivati, come sopra, `false` è il valore predefinito.
3. Se mantieni attive le connessioni, imposta `tunnel_allowed` su un elenco che escluda la destinazione del tunnel. Non si applica ai tunnel che hanno righe.
4. Elimina da Procy gli accessi salvati del dispositivo.
5. Leggi le chiavi dei dispositivi sui dispositivi stessi, come in [leggere le chiavi dei dispositivi](#read-the-device-keys).
6. Installa gli aggiornamenti del client sul dispositivo stesso.

## Configurare un tunnel tra dispositivi {#set-up-a-tunnel-between-devices}

{{< anchor "set-up-a-door" "1-prepare-the-server-and-the-devices" >}}

Devi essere un **amministratore** in Procy. Inserisci il tunnel una sola volta, in Procy, e Procy lo configura su entrambi i dispositivi. Sui dispositivi non c’è nulla da modificare né da riavviare.

Gli esempi usano un dispositivo di ingresso `warehouse-gateway` con l’indirizzo `192.0.2.20`, macchine della LAN in `192.0.2.0/28` e un dispositivo di uscita `erp-gateway` in esecuzione sulla macchina di destinazione.

### 1. Aggiornare entrambi i client {#1-update-both-clients}

[Aggiorna il client](/docs/devices/client-pairing/#updating-clients) su entrambi i dispositivi alla versione 0.46.0 o successiva. Non c’è nulla da attivare. Se non puoi aggiornare un dispositivo, o se il suo `rport.conf` disattiva i comandi o le connessioni da Procy, ha bisogno di [righe nel suo `rport.conf`](#lines-in-rportconf); la pagina del tunnel in Procy lo indica.

### 2. Creare il tunnel in Procy {#2-create-the-tunnel-in-procy}

{{< anchor "2-create-the-door-in-procy" >}}

Apri **Tunnel**, scegli **Nuovo tunnel** e fallo partire da un indirizzo su un dispositivo. Inserisci:

* **Nome**: da 1 a 100 caratteri.
* **Dispositivo di ingresso**, **indirizzo** e **porta**: uno degli indirizzi IP del dispositivo stesso e una porta libera, per esempio `192.0.2.20` e `11112`. Qui non sono accettati nomi.
* **Origini consentite**: almeno un indirizzo o una rete, per esempio `192.0.2.31` o `192.0.2.0/28`. Per un tunnel in ascolto su `127.0.0.1`, usa `127.0.0.1`. Le reti più ampie di `/8` (IPv4) o di `/32` (IPv6) vengono rifiutate.
* **Dispositivo di uscita**, **destinazione** e **porta**: per esempio `127.0.0.1` e `11112`. Come destinazione è consentito un nome host; il dispositivo di uscita lo risolve. Se il dispositivo di uscita ha un elenco `tunnel_allowed` nel suo `rport.conf`, questo deve consentire la destinazione.

Nell’API e in `rport.conf`, indirizzo e porta sono un unico valore, con gli indirizzi IPv6 tra parentesi quadre: `[2001:db8::20]:11112`.

* **Percorso dei dati**: tramite il server Procy, a meno che tu non scelga altro. Vedi [più sotto](#how-the-data-goes).

I dispositivi ricevono il tunnel entro pochi secondi. Puoi crearlo anche [tramite l’API](#api).

Se molti dispositivi hanno bisogno dello stesso tunnel, configuralo una volta sola in un [profilo dei dispositivi](/docs/devices/device-profiles/#tunnels): Procy ne crea poi uno per ciascuno dei suoi dispositivi, anche per quelli che si aggiungono dopo.

### 3. Mettere in ascolto il dispositivo di ingresso {#3-let-the-entry-device-listen}

{{< anchor "5-let-the-entry-device-listen" >}}

Il sistema operativo del dispositivo di ingresso può comunque bloccare le macchine della LAN. Se puoi eseguire comandi sul dispositivo tramite Procy, puoi svolgere questo passaggio da lì.

**Windows: apri il firewall** sul dispositivo di ingresso, solo per la porta del tunnel e per le macchine della LAN. In PowerShell come amministratore:

```powershell
New-NetFirewallRule -DisplayName 'Procy tunnel 11112' -Direction Inbound -Protocol TCP `
  -LocalPort 11112 -RemoteAddress 192.0.2.0/28 -Action Allow
```

**Linux:** se il dispositivo di ingresso ha un firewall, consenti lì la stessa cosa.

**Linux con una porta inferiore a 1024**, come 515: il client non viene eseguito come root, quindi deve consentirlo systemd. Esegui `sudo systemctl edit rport` e aggiungi:

```ini
[Service]
AmbientCapabilities=CAP_NET_BIND_SERVICE
```

Poi riavvia il client: `sudo systemctl restart rport`. Windows non richiede questo passaggio.

Il dispositivo di uscita non ha bisogno di porte aperte, e nemmeno il server Procy: i tunnel tra dispositivi funzionano anche quando la tua organizzazione ha le [porte pubbliche](/docs/hosted/organizations/#public-ports) disattivate.

### 4. Verificare il tunnel {#4-check-the-tunnel}

{{< anchor "7-check-the-door" "7-check-the-tunnel" >}}

1. Lo stato del tunnel in Procy è **listening**. In caso contrario, vedi [stato](#status).
2. Connetti la macchina della LAN all’indirizzo del dispositivo di ingresso, qui `192.0.2.20:11112`. Per verificare solo la porta da una macchina Windows tra le origini consentite:

   ```powershell
   Test-NetConnection 192.0.2.20 -Port 11112
   ```

   Questo dimostra che risponde il dispositivo di ingresso, non la destinazione.
3. Controlla la connessione nell’[attività dei tunnel](/docs/remote-access/tunnel-activity/). `allowed` significa che il dispositivo di uscita ha raggiunto la destinazione.

## Percorso dei dati {#how-the-data-goes}

I dati di un tunnel possono andare direttamente dal dispositivo di ingresso al dispositivo di uscita, senza il server Procy in mezzo. Spesso è più veloce, e non conta come traffico della tua organizzazione. Sceglilo nel modulo del tunnel:

| Scelta | Cosa fa |
| --- | --- |
| **Tramite il server Procy** | Come sempre. Funziona su ogni rete che consente ai dispositivi di raggiungere Procy. |
| **Direttamente quando possibile** | Diretto dove le due reti lo consentono, altrimenti tramite il server Procy. |
| **Solo direttamente** | Mai tramite il server Procy. Dove le reti non lo consentono, le connessioni vengono rifiutate. |

Entrambi i dispositivi richiedono il client Procy 0.52.0, e anche il server, se lo ospiti tu. Sui dispositivi non si imposta nulla. La prima connessione richiede un momento in più mentre i due si trovano: con **Direttamente quando possibile** al massimo 4 secondi, dopo i quali passa dal server. Se non c’era una via diretta, il tentativo successivo avviene dopo 2 minuti. Una connessione aperta resta sulla strada con cui è partita; quando una connessione diretta si interrompe, l’applicazione deve riconnettersi.

La pagina del tunnel e la **Mappa** mostrano quante delle connessioni aperte sono dirette. Ciò che le reti devono consentire, e come verificarlo, è descritto in [connessioni dirette](/docs/devices/direct-connections/).

## Righe in rport.conf {#lines-in-rportconf}

Salta questa sezione se la pagina del tunnel in Procy non chiede nulla sui dispositivi. Un dispositivo ha bisogno di alcune righe per ciascuno dei suoi tunnel quando:

* il suo client è più vecchio della 0.46.0 e non può essere aggiornato;
* il suo `rport.conf` contiene `[remote-commands] enabled = false` o `[connections] accept_from_server = false`. In tal caso non riceve tunnel tra dispositivi da Procy, a meno che tu non aggiunga `from_server = true` sotto `[doors]`;
* il suo `rport.conf` consente solo determinati comandi, con valori propri di `allow`, `deny` o `order` sotto `[remote-commands]`, e gli script sono disattivati. Vale allora la stessa cosa;
* vuoi fissare i suoi tunnel nel file, così che Procy non possa modificarli. Aggiungi `from_server = false` sotto `[doors]`:

  ```toml
  [doors]
    from_server = false
  ```

Un dispositivo di questo tipo usa solo i tunnel presenti sia nelle sue righe sia in Procy. Per questo l’altro dispositivo del tunnel non ha bisogno di righe. La pagina del tunnel mostra le righe, già compilate, per ogni dispositivo che ne ha bisogno.

Quando un client viene aggiornato alla 0.46.0 o successiva e riceve i suoi tunnel da Procy, puoi lasciare le sue righe dove sono. Da quel momento decide ciò che dice Procy, con due eccezioni: `sources` nelle righe continua a lasciar entrare solo quelle macchine, e le destinazioni in `[[doors.exit]]` restano consentite anche se `tunnel_allowed` le esclude.

### Leggere le chiavi dei dispositivi {#read-the-device-keys}

{{< anchor "3-read-both-device-keys" >}}

Ogni dispositivo ha una propria chiave. Le righe fornite da Procy contengono già l’impronta digitale della chiave dell’altro dispositivo. Confrontala con quella stampata dall’altro dispositivo, così da non dover fare affidamento sul server per questo.

Su Linux:

```shell
sudo rport --print-device-key -c /etc/rport/rport.conf
```

Su Windows, in PowerShell come amministratore:

```powershell
& 'C:\Program Files\rport\rport.exe' --print-device-key -c 'C:\Program Files\rport\rport.conf'
```

Il comando stampa una riga che inizia con `SHA256:`. La chiave del dispositivo di **uscita** va nel file del dispositivo di **ingresso** (`exit_key`), e la chiave del dispositivo di **ingresso** nel file del dispositivo di **uscita** (`entry_keys`).

Se ogni riga inizia con `#` e la chiave è `SHA256:…`, Procy non conosce ancora la chiave dell’altro dispositivo. Inserisci lì la chiave stampata e rimuovi il primo `#` di ogni riga, oppure connetti una volta l’altro dispositivo con un client della versione 0.33.0 o successiva e copia di nuovo le righe.

### Aggiungere le righe {#add-the-lines}

{{< anchor "4-add-the-lines-on-each-device" >}}

Su Linux modifica `/etc/rport/rport.conf`. Su Windows apri il file da PowerShell come amministratore:

```powershell
notepad 'C:\Program Files\rport\rport.conf'
```

Sul dispositivo di **ingresso**, aggiungi alla fine del file:

```toml
[[doors.entry]]
  # tunnel Magazzino verso ERP, al dispositivo di uscita erp-gateway
  listen = '192.0.2.20:11112'
  target = '127.0.0.1:11112'
  exit_key = 'SHA256:<key of erp-gateway>'
  sources = ['192.0.2.0/28']
```

Sul dispositivo di **uscita**:

```toml
[[doors.exit]]
  # tunnel Magazzino verso ERP, dal dispositivo di ingresso warehouse-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of warehouse-gateway>']
```

Le righe bastano: attivano i tunnel tra dispositivi per questo client. Aggiungi sotto di esse le righe di eventuali altri tunnel.

Un valore errato in queste righe non blocca il client. In tal caso funziona senza alcun tunnel tra dispositivi, e lo stato del tunnel e il log del client indicano l’errore.

#### Client della versione 0.33.0 {#clients-of-version-0330}

Un client della versione 0.33.0 usa le righe solo se sopra di esse c’è questa sezione:

```toml
[doors]
  enabled = true
```

**`[doors]` può comparire una sola volta nel file.** Con una seconda occorrenza, il client non riesce a leggere il file e non si avvia, e il dispositivo resta offline finché non correggi il file sul dispositivo. Le versioni successive continuano a funzionare con la sezione. Lì `enabled = false` disattiva tutti i tunnel tra dispositivi su questo dispositivo, qualunque riga contenga il file.

### Riavviare il client {#restart-the-client}

{{< anchor "6-restart-both-clients" >}}

Su Linux con systemd:

```shell
sudo systemctl restart rport
```

Su Windows, in PowerShell come amministratore:

```powershell
Restart-Service rport
```

## Stato {#status}

Viene mostrato il primo stato applicabile, con un dettaglio che indica il dispositivo o l’impostazione.

| Stato | Cosa fare |
| --- | --- |
| `listening` | Niente. Il dispositivo di ingresso è in ascolto e il dispositivo di uscita lo lascia entrare. Procy non verifica la destinazione. |
| `degraded` | Un tunnel con [più dispositivi](#failover-several-entry-or-exit-devices) funziona, ma almeno uno dei suoi dispositivi no. Il dettaglio, e lo stato di ogni dispositivo, indicano quale. |
| `disabled` | Il tunnel è disattivato in Procy. Attivalo. |
| `entry_offline`, `exit_offline` | Il dispositivo non è connesso a Procy. Vedi [il client non si avvia](#the-client-doesnt-start). |
| `entry_needs_update`, `exit_needs_update` | Aggiorna il client su quel dispositivo alla versione 0.33.0 o successiva. Se il dettaglio indica che il server è in fase di aggiornamento, attendi. |
| `entry_no_key`, `exit_no_key` | Il client non può usare il proprio `device.key`. Il suo log indica il motivo, per esempio che altri utenti possono leggere il file. |
| `entry_not_configured`, `exit_not_configured` | Il dispositivo non riceve il tunnel da Procy, e nel suo `rport.conf` mancano [le righe](#lines-in-rportconf), non corrispondono o contengono un valore errato. Oppure `tunnel_allowed` sul dispositivo di uscita non consente la destinazione. Il dettaglio indica quale caso. Aggiorna il client o correggi il file, poi riavvia il client. |
| `address_in_use` | Un altro programma sul dispositivo di ingresso usa la porta. Fermalo o scegli un’altra porta. Vedi sotto. |
| `error` | Il dispositivo di ingresso non riesce a mettersi in ascolto. Il dettaglio indica il motivo. Vedi sotto. |

`listening` con un dettaglio: `sources` sul dispositivo di ingresso lascia entrare meno macchine di quante ne consenta il tunnel.

Se la destinazione è un nome host, lo stato non controlla `tunnel_allowed`. Le connessioni che l’elenco non consente falliscono con `not_configured`.

In un dettaglio, le impostazioni si contano da 0: `doors.exit[1]` è il secondo `[[doors.exit]]`.

Dopo che hai liberato una porta che era in uso, il client riprova entro 5 minuti, oppure subito se disattivi e riattivi il tunnel in Procy.

Dettagli di `error`:

* `permission denied`: una [porta inferiore a 1024](#3-let-the-entry-device-listen) su Linux.
* `cannot assign requested address`: il dispositivo di ingresso non ha quell’indirizzo IP.
* `hasn't answered for this tunnel yet`: attendi un momento e controlla di nuovo.
* `couldn't ask the node of the entry device`: il server è in fase di aggiornamento, oppure chi lo gestisce deve controllarne il log.

### Il client non si avvia {#the-client-doesnt-start}

Il client non riesce a leggere il proprio `rport.conf`, per esempio perché una sezione come `[doors]` compare due volte. Indica la riga o l’impostazione.

Su Linux con systemd:

```shell
sudo journalctl -u rport -n 20
```

Su Windows, avvia il client a mano in PowerShell come amministratore. Stampa l’errore e termina:

```powershell
& 'C:\Program Files\rport\rport.exe' -c 'C:\Program Files\rport\rport.conf'
```

Se continua a funzionare, il file è corretto: fermalo con Ctrl+C ed esegui `Start-Service rport`.

## Quando una connessione non riesce {#when-a-connection-fails}

La macchina della LAN vede solo che la connessione è chiusa o rifiutata. Il motivo si trova nell’[attività dei tunnel](/docs/remote-access/tunnel-activity/), a parole, e nei log di entrambi i client. L’API restituisce i valori di questa tabella.

| Cosa vede la macchina della LAN | Motivo nell’attività dei tunnel | Cosa è successo |
| --- | --- | --- |
| Connessione rifiutata | nessuna voce | Il dispositivo di ingresso non è connesso a Procy, oppure il tunnel è disattivato o non configurato. |
| Connessione chiusa | `source not allowed` | L’indirizzo non è un’origine consentita. Queste voci compaiono entro circa un minuto, raggruppate. |
| Connessione chiusa | `exit_offline` | Il dispositivo di uscita non è connesso. |
| Connessione chiusa | `exit_needs_update` | Il client del dispositivo di uscita è troppo vecchio, oppure il server era in fase di aggiornamento. Lo stato del tunnel indica quale dei due. |
| Connessione chiusa | `exit_not_ready` | Il dispositivo di uscita non riceve tunnel da Procy e non ha righe per i tunnel, le ha disattivate o non può usare la propria chiave. Lo stato del tunnel indica quale caso. |
| Connessione chiusa | `unreachable` | La destinazione ha rifiutato la connessione o non ha risposto entro 10 secondi. |
| Connessione chiusa | `wrong_key` | La chiave del dispositivo di uscita non è quella che si aspetta il dispositivo di ingresso: da `exit_key` nelle sue righe, o da Procy. |
| Connessione chiusa | `exit_unknown` | Il dispositivo di ingresso ha chiesto un dispositivo di uscita che il tunnel non ha (più). |
| Connessione chiusa | `not_configured` | Il dispositivo di uscita non consente al dispositivo di ingresso di raggiungere questa destinazione: `tunnel_allowed` la esclude, oppure un dispositivo con righe non ha un `[[doors.exit]]` con questa destinazione e la chiave del dispositivo di ingresso. |
| Connessione chiusa | `no_direct_connection` | Il tunnel va [solo direttamente](#how-the-data-goes), e le due reti non lo consentono. Vedi [connessioni dirette](/docs/devices/direct-connections/#what-the-network-must-allow). |
| Connessione chiusa | `door limit: …` | Il tunnel ha raggiunto un [limite](#limits). |
| Connessione chiusa | `the organization's transfer limit` | L’organizzazione ha raggiunto il proprio [tetto di trasferimento](/docs/hosted/billing-and-usage/). |

**Lo stato è `listening`, ma una macchina viene rifiutata:** il suo indirizzo deve essere consentito in Procy **e**, se il dispositivo di ingresso ha righe, nei loro `sources`. Lo stato indica la differenza quando `sources` è l’elenco più ristretto.

## Modificare, disattivare o eliminare un tunnel {#change-turn-off-or-delete-a-tunnel}

{{< anchor "change-turn-off-or-delete-a-door" >}}

Le modifiche in Procy hanno effetto entro pochi secondi, senza riavvio:

* **Disattivare o eliminare un tunnel, o modificarne l’indirizzo, la destinazione o i dispositivi** chiude le sue connessioni aperte.
* **Rimuovere un’origine consentita** chiude le connessioni di quell’origine.
* **Su un dispositivo con [righe](#lines-in-rportconf)**, modifica anche le righe e riavvia il suo client: per un altro indirizzo o un’altra destinazione, e per una nuova origine consentita se le righe hanno `sources`. Rimuovi le righe di un tunnel eliminato.
* **Su Windows**, modifica la regola del firewall del dispositivo di ingresso per un’altra porta o una nuova origine consentita.
* **Spostare un dispositivo in un’altra organizzazione** non è possibile mentre un tunnel tra dispositivi lo usa. Elimina prima quei tunnel, o togli il dispositivo dal [profilo dei dispositivi](/docs/devices/device-profiles/#tunnels) da cui provengono.

Le modifiche compaiono nel registro di audit come `client.door`, con i valori vecchi e nuovi. Eliminare un dispositivo da Procy elimina i tunnel tra dispositivi di cui è l’unico dispositivo di ingresso o l’unico dispositivo di uscita. Da un tunnel che ha altri dispositivi con lo stesso ruolo viene solo rimosso; se era il primo, il successivo prende il suo posto. La finestra di dialogo elenca entrambi i casi prima della conferma e il registro di audit contiene ogni modifica.

Con `purge_disconnected_clients` attivo, un dispositivo che è dispositivo di ingresso o di uscita di un tunnel non viene mai eliminato per essere rimasto offline più a lungo di `keep_disconnected_clients`: resta nell’elenco dei dispositivi finché non lo elimini. Mentre resta offline così a lungo, su un cluster Postgres non conta ai fini del limite di dispositivi di un’organizzazione e, quando si riconnette, viene ammesso come nuovo dispositivo: un’organizzazione che ha raggiunto il limite di dispositivi lo rifiuta. Tienine conto per un dispositivo di uscita di riserva che resta spento a lungo: lascia spazio sotto il limite oppure elimina i dispositivi che non usi più.

Un tunnel che proviene da un [profilo dei dispositivi](/docs/devices/device-profiles/#tunnels) lo indica nella sua pagina. Modificalo o rimuovilo nel profilo.

## Failover: più dispositivi di ingresso o di uscita {#failover-several-entry-or-exit-devices}

{{< hint type=important >}}
**Le nuove connessioni proseguono, quelle aperte cadono.** Quando un dispositivo di un tunnel smette di funzionare, le connessioni aperte attraverso di esso terminano. L’applicazione della macchina della LAN deve riconnettersi; la sua nuova connessione passa attraverso un dispositivo funzionante. Procy non invia mai un byte due volte: una connessione che passa a un altro dispositivo di uscita non ha ancora inviato nulla.
{{< /hint >}}

Un tunnel può avere fino a 8 dispositivi di ingresso e fino a 8 dispositivi di uscita. Richiede la versione 0.36.0 o successiva del client su ogni dispositivo e, se lo gestisci tu, del server. Un dispositivo di ingresso meno recente funziona ancora, ma solo attraverso il primo dispositivo di uscita: in tal caso lo stato del tunnel è `degraded` e lo indica.

### Più dispositivi di uscita {#several-exit-devices}

Il dispositivo di ingresso prova i dispositivi di uscita nell’ordine del tunnel. Passa al successivo quando un dispositivo di uscita non è connesso, rifiuta, non riesce a raggiungere la destinazione o non risponde entro 12 secondi. Un dispositivo di uscita che non ha funzionato viene provato per ultimo per un certo tempo (da 5 secondi fino a un minuto), così le nuove connessioni non lo attendono ogni volta. Finché un dispositivo di uscita lascia una connessione senza risposta per più di 3 secondi, le nuove connessioni provano prima gli altri.

Misurato in un test: quando il primo dispositivo di uscita si ferma, o la sua destinazione rifiuta, le nuove connessioni non se ne accorgono. Quando la sua destinazione o la sua connessione a Procy smettono di rispondere, le connessioni che già lo attendono impiegano circa 10 secondi in più e le nuove passano al dispositivo di uscita successivo dopo 3 secondi. In nessuno dei due casi una connessione non è riuscita.

Quando tutti falliscono, una nuova connessione attende finché il guasto è recente: il dispositivo di ingresso riprova per un massimo di 30 secondi. Un dispositivo di uscita fuori servizio da più di `reconnect_grace` (30 secondi) riceve un solo tentativo per connessione, e la connessione viene poi chiusa subito, come senza failover. Al massimo tante connessioni di un tunnel quante ne consente il suo limite di connessioni aperte (100) attendono contemporaneamente; le altre vengono rifiutate subito e l’attività le mostra come rifiutate.

Per togliere un dispositivo di uscita da un tunnel, rimuovilo in Procy. I dispositivi di ingresso smettono subito di usarlo, anche se le loro righe contengono ancora la sua chiave; toglila da lì in seguito.

Negli esempi seguenti, un’applicazione meno recente sulla LAN raggiunge un database sulla porta 5432 attraverso due dispositivi di uscita nella sede del database. Aggiungi entrambi i dispositivi di uscita al tunnel in Procy; non serve altro.

Solo sui dispositivi con [righe](#lines-in-rportconf), ogni dispositivo di uscita ha bisogno della destinazione e delle chiavi di **tutti** i dispositivi di ingresso, e ogni dispositivo di ingresso elenca le chiavi di tutti i dispositivi di uscita: `exit_key` per il primo, `exit_keys` per gli altri. Le righe che Procy mostra per ogni dispositivo le contengono.

```toml
[[doors.entry]]
  listen    = '192.0.2.20:5432'
  target    = '127.0.0.1:5432'
  exit_key  = 'SHA256:…'                # il primo dispositivo di uscita
  exit_keys = ['SHA256:…']              # gli altri, in ordine
  sources   = ['192.0.2.0/28']
```

### Più dispositivi di ingresso {#several-entry-devices}

Le macchine della LAN si connettono a un unico indirizzo. Qualcosa nella sede deve spostare quell’indirizzo su un dispositivo di ingresso funzionante. Procy non sposta indirizzi; comunica allo strumento che lo fa se il dispositivo di ingresso è pronto:

```shell
rport --doors-health -c /etc/rport/rport.conf
```

Stampa `ok` ed esce con 0 quando il client è in esecuzione, è connesso a Procy ed è in ascolto sugli indirizzi dei suoi tunnel; altrimenti scrive il motivo sullo standard error ed esce con 1. Per 10 secondi dopo la chiusura della sua connessione a Procy esce ancora con 0, finché il client mantiene gli indirizzi: quando Procy si riavvia, ogni dispositivo di ingresso perde la connessione nello stesso momento e l’indirizzo non dovrebbe spostarsi.

Quando un tunnel ha più dispositivi di ingresso, ogni client si mette in ascolto sull’indirizzo non appena questo si sposta sul dispositivo. Se un dispositivo di ingresso ha un tunnel con un indirizzo condiviso di questo tipo, per il controllo contano solo quei tunnel. Su un dispositivo con [righe](#lines-in-rportconf), la voce lo indica con `shared_address = true`:

```toml
[[doors.entry]]
  listen         = '192.0.2.20:5432'   # l’indirizzo condiviso
  target         = '127.0.0.1:5432'
  exit_key       = 'SHA256:…'
  shared_address = true
```

#### Linux: keepalived {#linux-keepalived}

Su due dispositivi di ingresso Linux con [keepalived](https://www.keepalived.org/), sulla stessa rete delle macchine della LAN, usa lo stesso `/etc/keepalived/keepalived.conf` su entrambi:

```text
global_defs {
  enable_script_security
  script_user root
}

vrrp_script procy_tunnels {
  script "/usr/local/bin/rport --doors-health -c /etc/rport/rport.conf"
  interval 2
  fall 2
  rise 2
  weight -50
}

vrrp_instance procy {
  state BACKUP
  interface eth0
  virtual_router_id 51
  priority 100
  advert_int 1
  virtual_ipaddress {
    192.0.2.20/24
  }
  track_script {
    procy_tunnels
  }
}
```

Usa i percorsi, l’interfaccia e un `virtual_router_id` libero della tua rete. `rport --doors-health` legge la directory dei dati del client dal `rport.conf` indicato con `-c`. keepalived esegue il controllo solo se il programma `rport` appartiene a root e nessun altro può modificarlo, come lo lascia il programma di installazione.

Come si comporta, secondo le misurazioni di un test con questa configurazione:

* Il dispositivo che ha l’indirizzo e smette di funzionare perde la propria priorità e l’altro prende l’indirizzo: le nuove connessioni non riescono per 6-10 secondi quando il client si ferma, circa 4 secondi quando l’intero dispositivo si blocca o si spegne, e circa 20 secondi quando la sua connessione a Procy smette di rispondere senza chiudersi (15 secondi per accorgersene, poi lo spostamento).
* Quando torna a funzionare, non si riprende l’indirizzo: entrambi hanno la stessa priorità, quindi l’indirizzo si sposta solo quando il dispositivo che lo ha smette di funzionare. Le connessioni aperte non vengono interrotte una seconda volta.
* L’eccezione è un dispositivo che si è bloccato del tutto e riprende in seguito, come una macchina virtuale messa in pausa: crede ancora di avere l’indirizzo. Se il suo indirizzo IP è il più alto dei due, si riprende l’indirizzo condiviso e le connessioni aperte terminano di nuovo.
* Quando si blocca solo il client e il dispositivo continua a funzionare, le nuove connessioni restano in sospeso fino a 20 secondi prima che l’indirizzo si sposti.
* Quando entrambi i dispositivi perdono Procy nello stesso momento, per esempio mentre Procy si riavvia, il controllo resta positivo per 10 secondi, quindi l’indirizzo resta dov’è. Nel frattempo le nuove connessioni attendono e poi proseguono (fino a circa 8 secondi nel test, nessuna non riuscita). Se Procy resta assente più a lungo, entrambi perdono priorità e l’indirizzo va a quello che torna per primo; le connessioni che attendevano sull’altro dispositivo non riescono.

#### Windows {#windows}

Su Windows nulla di tutto questo richiede SSH. Scegli una di queste soluzioni:

* **Due piccoli dispositivi di ingresso Linux** (bastano macchine virtuali) con keepalived come sopra, accanto alle macchine Windows. I dispositivi di uscita possono essere Windows.
* **Un cluster di failover Windows**: aggiungi il client Procy (servizio `rport`) come ruolo *Servizio generico*, con un *punto di accesso client* che ha l’indirizzo condiviso. Il cluster sposta l’indirizzo e avvia il servizio sull’altro nodo. Aggiungi entrambi i nodi al tunnel come dispositivi di ingresso.
* **Un’applicazione che conosce due destinazioni**: assegna a ogni dispositivo di ingresso un proprio indirizzo e un proprio tunnel, e inserisci entrambi gli indirizzi nell’applicazione.

### Riavvii e aggiornamenti di Procy {#restarts-and-updates-of-procy}

Un client mantiene gli indirizzi dei propri tunnel per 30 secondi dopo aver perso la connessione a Procy. Nel frattempo accetta nuove connessioni e le serve non appena è di nuovo connesso; le connessioni aperte in quel momento terminano. Imposta `reconnect_grace` sotto `[doors]` (da `0s` a `5m`; `0s` smette subito di ascoltare, come prima).

Il client non legge nulla da una connessione che trattiene, quindi non si accorge se nel frattempo l’applicazione vi rinuncia: una connessione di questo tipo occupa comunque uno dei posti del tunnel per le connessioni in attesa e, quando il client è di nuovo connesso, viene stabilita attraverso un dispositivo di uscita come le altre, quindi la destinazione potrebbe vedere una connessione che termina subito senza dati.

Su un dispositivo di ingresso di un tunnel con più dispositivi di uscita o con un indirizzo condiviso, una connessione a Procy da cui non arriva nulla per 15 secondi viene chiusa e il client si riconnette. Conta qualsiasi dato, quindi un collegamento lento ma occupato non viene interrotto. Gli altri dispositivi mantengono i tempi di `keep_alive` del client.

## Limiti {#limits}

| Limite | Valore |
| --- | --- |
| Connessioni aperte per tunnel | 100 |
| Nuove connessioni per tunnel | 20 al secondo, fino a 100 contemporaneamente |
| Tunnel per dispositivo di ingresso | 50 |
| Tempo per stabilire una connessione | 30 secondi |
| Tempo di inattività | nessun limite |

Puoi [modificarli](/docs/self-hosting/fine-tuning-the-server/#tunnels-between-devices) sul tuo server, tranne il tempo di inattività.

* **Una connessione aperta termina quando uno dei due dispositivi perde la connessione a Procy**, per esempio quando un client si riavvia. Su Procy in hosting, prevedi che accada almeno una volta al giorno. L’applicazione deve riconnettersi. Con il [failover](#failover-several-entry-or-exit-devices), la sua nuova connessione funziona subito.
* Un tunnel ha al massimo 8 dispositivi di ingresso e 8 dispositivi di uscita.
* I byte contano come traffico dei tunnel del dispositivo di ingresso che ha accettato la connessione, una volta per connessione. Quelli delle connessioni [dirette](#how-the-data-goes) non contano.

## API {#api}

Nell’API, un tunnel tra dispositivi è una *door*. Li gestiscono gli amministratori. Gli utenti con il permesso `tunnels` vedono quelli di cui possono accedere a tutti i dispositivi. Gli esempi usano un [token API](/docs/api-and-cli/api-authentication/):

```bash
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'

curl -s -u "$CREDS" -X POST "$PROCY/doors" -H 'Content-Type: application/json' --data-raw '{
  "name": "Warehouse to ERP",
  "entry_client_id": "warehouse-gateway",
  "listen": "192.0.2.20:11112",
  "sources": ["192.0.2.0/28"],
  "exit_client_id": "erp-gateway",
  "target": "127.0.0.1:11112"
}'
```

`entry_client_id` ed `exit_client_id` sono gli ID dei dispositivi, non i loro nomi. La risposta contiene l’`id` del tunnel, le righe `entry_config` ed `exit_config` per i dispositivi che ne hanno bisogno, entrambe le impronte digitali e `status` con `status_detail`. In `devices`, `from_server` indica per ogni dispositivo se Procy vi configura il tunnel: `on`, `off` (il suo `rport.conf` non lo consente) o `needs_update` (il suo client è più vecchio della 0.46.0).

* `GET /doors` li elenca; `filter[client_id]` limita l’elenco a un dispositivo. `GET /doors/{id}` ne restituisce uno.
* `PUT /doors/{id}` sostituisce l’**intero** tunnel, quindi invia tutti i campi. `"enabled": false` lo disattiva; senza `enabled`, il tunnel viene attivato.
* `path` indica il [percorso dei dati](#how-the-data-goes): `relay` (il predefinito), `direct_first` o `direct`. Se manca in un `PUT`, resta com’è. `open_direct` nella risposta indica quante delle connessioni aperte sono dirette.
* `DELETE /doors/{id}` lo elimina.
* Per il [failover](#failover-several-entry-or-exit-devices), invia `entry_client_ids` ed `exit_client_ids` con tutti i dispositivi, in ordine, al posto di `entry_client_id` ed `exit_client_id`. La risposta contiene entrambi gli elenchi e `devices`, lo stato e le righe di ogni dispositivo. Un `PUT` senza gli elenchi mantiene gli altri dispositivi, purché il primo resti lo stesso.

Su un server con i tunnel tra dispositivi [disattivati](/docs/self-hosting/fine-tuning-the-server/#tunnels-between-devices), queste route rispondono `404`.
