---
title: "procy su un dispositivo: gestire il servizio client"
weight: 25
slug: procy-on-a-device
source_hash: ad645f2b64741c3d4720aa09f6efbee97b152be057b8a5116180e0443a3d8456
---
{{< toc >}}

`procy` è un unico programma per due compiti. Le persone lo usano per
[connettersi ai dispositivi](/docs/remote-access/connecting-with-procy/). Su un dispositivo, lo stesso `procy` gestisce
il client Procy con `procy service`: mostra se il client è in esecuzione, lo avvia e lo arresta, ne mostra il log e lo
aggiorna. Il client resta un programma e un servizio a sé, `rport`, con gli stessi file di prima.

Gli archivi e gli installer del client che includono `procy` lo mettono accanto al client:

| | Linux | Windows |
| --- | --- | --- |
| Installer (associazione) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`, aggiunto al `PATH` di sistema |
| Pacchetto deb o rpm | `/usr/bin/procy` | |
| MSI | | `C:\Program Files\rport\procy.exe`, aggiunto al `PATH` di sistema |

Un [aggiornamento del client](/docs/devices/client-pairing/#updating-clients) installa o aggiorna `procy` insieme al
client e, in caso di ripristino, li riporta indietro insieme. Un dispositivo installato prima dell’arrivo di `procy` lo
riceve con il suo prossimo aggiornamento e fino ad allora continua a funzionare come prima. Se `/usr/local/bin/procy` è
già un altro programma, l’installer e l’aggiornamento non lo toccano e lo segnalano; il client viene comunque
installato o aggiornato.

Su macOS e FreeBSD non c’è un installer: l’archivio del client contiene `procy` accanto a `rport` e li copi entrambi a
mano (vedi [Aggiungere un dispositivo](/docs/devices/install-and-run-a-client/#by-hand-macos-and-other-systems)).

Per verificare se un dispositivo lo ha, esegui `procy service status`. Se `procy` non viene trovato, o non ha un
comando `service`, il dispositivo non lo ha ancora: [aggiorna il client](/docs/devices/client-pairing/#updating-clients)
oppure usa i comandi descritti in [Senza procy](#without-procy).

## Installare procy non crea un dispositivo {#installing-procy-doesnt-make-a-device}

Installare `procy` e accedere a Procy non trasformano mai un computer in un dispositivo e non permettono mai a nessuno
di raggiungerlo. Questo lo fa solo l’associazione: il comando di installazione di
**Dispositivi → Aggiungi dispositivo**, che scrive la configurazione del client con le credenziali del dispositivo e
avvia il client.

## Tre interruttori {#three-switches}

Ogni computer con `procy` ha tre interruttori. `procy` li mostra con i loro nomi inglesi:

| Interruttore | Cosa significa | Su un portatile dopo `procy login` | Su un dispositivo dopo l’associazione |
| --- | --- | --- | --- |
| **Connect out** (connessioni in uscita) | Usare i servizi su altri dispositivi | Attivo | Disattivo, finché qualcuno non accede |
| **Accept connections** (accettare connessioni) | Permettere a Procy di raggiungere i servizi su questo computer | Disattivo | Attivo |
| **Be managed** (essere gestito) | Comandi remoti, script e ricezione di file | Disattivo | Come scelto con le [opzioni di installazione](/docs/devices/install-and-run-a-client/#installer-options) |

- **Connect out** è attivo per un utente che ha effettuato l’accesso con `procy login` o che usa un token API. È per
  singolo utente: se una persona accede su un dispositivo, è attivo solo per quella persona.
- **Accept connections** è attivo quando il client è associato ed è in esecuzione. `tunnel_allowed` nella sezione
  `[client]` di `rport.conf` limita quali servizi Procy può raggiungere.
- **Be managed** è attivo quando il dispositivo è associato e in `rport.conf` è abilitato almeno uno tra comandi remoti
  (`[remote-commands]`), script remoti (`[remote-scripts]`) e ricezione di file (`[file-reception]`). Per
  modificarli, modifica `rport.conf` ed esegui `procy service restart`.

Accept connections può essere attivo mentre Be managed è disattivo.

### Vedere gli interruttori {#see-the-switches}

```text
$ sudo "$(command -v procy)" status --switches
This computer: erp-gateway
  Connect out          off   Nobody is signed in to Procy here.
  Accept connections   on    Device erp-gateway on connect.procy.sh. The client is running.
                             Only these services: 127.0.0.1:22, 127.0.0.1:11112
  Be managed           on    Commands on, scripts off, file reception on.
Client: rport 0.31.0 (/usr/local/bin/rport, systemd). Last update: success, 0.30.3 to 0.31.0, 2026-12-20 10:04 UTC.
```

Su un portatile su cui qualcuno ha effettuato l’accesso:

```text
$ procy status --switches
This computer: alex-laptop
  Connect out          on    Signed in to procy.sh as alex (Example Org) until 2027-01-18.
  Accept connections   off   This computer isn't a device. Pairing makes it one.
  Be managed           off   This computer isn't a device.
```

`procy status` senza `--switches` stampa ciò che stampava prima. `procy service` e `procy status --switches`
funzionano anche nella versione Bash di `procy` sul computer di una persona, che esegue per lei il programma `procy`.
Su Linux un utente normale non può leggere `rport.conf`: senza `sudo`, `procy status --switches` mostra se il client è
in esecuzione e suggerisce di eseguirlo con `sudo` per i dettagli. L’esempio passa a `sudo` il percorso completo,
perché su alcuni sistemi non cerca in `/usr/local/bin`. `--json` stampa le stesse informazioni in JSON. Nessuno dei due
mostra mai la password del client.

### Cosa dice il client stesso {#what-the-client-says-itself}

`rport --print-switches` stampa gli ultimi due interruttori in JSON ed esce. Legge soltanto il file di configurazione:
non si connette e non modifica nulla.

```shell
sudo rport --print-switches -c /etc/rport/rport.conf
```

Su Windows:

```powershell
& 'C:\Program Files\rport\rport.exe' --print-switches -c 'C:\Program Files\rport\rport.conf'
```

```json
{
  "v": 1,
  "accept_connections": {
    "on": true,
    "device": {
      "id": "",
      "name": "erp-gateway",
      "server": "https://connect.procy.sh"
    },
    "tunnel_allowed": ["127.0.0.1:22", "127.0.0.1:11112"],
    "accept_from_server": null,
    "accept_people": null
  },
  "be_managed": {
    "on": true,
    "commands": true,
    "scripts": false,
    "file_reception": true
  },
  "client": {
    "version": "0.32.0"
  }
}
```

- `v` è la versione del formato.
- Un `id` o un `name` vuoto significa che il client usa l’ID o l’hostname del sistema.
- `tunnel_allowed` vale `null` quando tutti i servizi sono consentiti.
- `accept_from_server` e `accept_people` valgono `null` quando `rport.conf` non li imposta, il che li accetta
  entrambi.

Il client scrive lo stesso JSON in `switches.json` nella sua directory dei dati a ogni avvio (`/var/lib/rport` su
Linux, `C:\Program Files\rport\data` su Windows se installato con l’installer). Dopo una modifica di `rport.conf`,
riavvia il client.

Ogni utente del dispositivo può leggere il file, se può aprire la directory dei dati. Alcuni sistemi Linux creano
quella directory solo per l’utente del client; lì, per leggerlo serve comunque `sudo`. Il file non contiene mai una
password né un’altra credenziale. Se il client non riesce a scriverlo, lo registra nel log e funziona come al solito. I
client più vecchi non lo scrivono.

## procy service {#procy-service}

```shell
procy service status [--json]
procy service start | stop | restart [--yes]
procy service logs [-f] [-n LINES]
procy service install --pairing-code CODE --server URL [-- INSTALLER FLAGS]
procy service install --config FILE
procy service update [--unstable] [--server URL] [--wait | --no-wait] [-- UPDATE SCRIPT FLAGS]
procy service update --status [--json]
procy service uninstall [--server URL] [--yes]
```

| Comando | Cosa fa |
| --- | --- |
| `status` | Versione, percorso e gestore dei servizi del client, se è in esecuzione, il suo file di configurazione e il risultato dell’ultimo aggiornamento. |
| `start`, `stop`, `restart` | Avvia, arresta o riavvia il client con il gestore dei servizi del sistema e verifica che poi sia in esecuzione o fermo. |
| `logs` | Il log del client: il `log_file` di `rport.conf`, altrimenti il journal di systemd. `-f` lo segue, `-n` imposta il numero di righe. |
| `install --pairing-code` | Scarica ed esegue l’installer di un codice di associazione, come fa il comando di **Aggiungi dispositivo**. Le sue opzioni vanno dopo `--`. |
| `install --config` | Per un client installato a mano: registra e avvia il servizio per un `rport.conf` associato. |
| `update` | Esegue lo [script di aggiornamento](/docs/devices/client-pairing/#updating-clients) come fa **Client update**. Le sue opzioni vanno dopo `--`; `--unstable` per il canale instabile. In un terminale attende il risultato; da uno script solo con `--wait`. `--no-wait` non attende mai. |
| `update --status` | Il risultato dell’ultimo aggiornamento: `success`, `rolled_back`, `rollback_failed` o `running`, con versioni e orari. |
| `uninstall` | Rimuove il client, come fa la disinstallazione dell’installer. L’accesso di una persona resta. Prima chiede conferma; `--yes` risponde alla domanda. |

`--config FILE` serve per un file di configurazione in un’altra posizione. Funziona con `status`, `logs` e `install`;
gli altri comandi usano sempre il servizio installato.

`status`, `logs` (dove il log è leggibile) e `update --status` funzionano come utente normale. Gli altri richiedono root
o un amministratore. Su Linux, macOS e FreeBSD, se eseguito da un terminale senza `sudo`, `procy` si riavvia da solo
con `sudo` e lo segnala; da uno script stampa il comando da eseguire ed esce con 1. Su Windows, in un terminale chiede
l’elevazione dei privilegi; da uno script, eseguilo in un terminale aperto come amministratore.

Su un sistema senza `sudo`, `procy` stampa il comando da eseguire come root.

`procy service update` e, su Linux, `procy service uninstall` hanno bisogno di conoscere il tuo server. Usano
`--server`, oppure l’indirizzo che l’installer o l’ultimo aggiornamento hanno salvato in `procy.json`. Un dispositivo
installato prima dell’arrivo di `procy` non ha `procy.json` fino al suo primo aggiornamento; fino ad allora, aggiungi
`--server https://procy.sh` (o l’indirizzo del tuo server). Usa `https`: con il semplice `http` chiunque lungo il
percorso può modificare lo script che poi viene eseguito come amministratore, e `procy` lo segnala con un avviso.

Se digiti tu stesso `sudo procy`: su RHEL, Rocky e altri sistemi il cui `sudo` non cerca in `/usr/local/bin`, ottieni
"command not found". Lì usa `sudo "$(command -v procy)"`.

macOS e FreeBSD non hanno ancora un installer né uno script di aggiornamento: lì `install --pairing-code` e `update` lo
segnalano ed escono con 1. `install --config` e gli altri comandi funzionano.

### Tramite Procy stesso {#over-procy-itself}

Potresti essere connesso al dispositivo tramite lo stesso client che stai arrestando, per esempio con `procy ssh` o
come comando remoto. `procy` ne tiene conto:

- **`restart`** viene eseguito in background. La tua connessione si interrompe, ma il client viene riavviato.
  Riconnettiti e controlla `procy service status`.
- **`stop` e `uninstall`** mettono offline il dispositivo e nessuno può riportarlo online tramite Procy. Sulla
  connessione del client stesso, `procy` lo segnala e chiede prima conferma; da uno script non modifica nulla senza
  `--yes`. Poi completa l’operazione in background.

`procy` riconosce un comando remoto e una sessione SSH che arrivano tramite il client di questo dispositivo. Non può
riconoscere una connessione che raggiunge il dispositivo passando da un altro dispositivo. In una sessione di desktop
remoto su Windows non può capirlo, quindi chiede sempre.

### Disinstallare su Windows {#uninstalling-on-windows}

`procy service uninstall` rimuove un client configurato dall’installer (associazione). Un client installato con l’MSI
si rimuove in **Impostazioni → App**; `procy` lo segnala. Windows non può eliminare un programma mentre è in
esecuzione, quindi `procy` esegue la disinstallazione da una copia di sé stesso in una cartella di `C:\Windows\Temp`,
che solo gli amministratori possono aprire. Windows elimina quella copia al riavvio successivo.

### Codici di uscita {#exit-codes}

| Codice | Significato |
| --- | --- |
| 0 | Fatto. Per `update --status`: l’ultimo aggiornamento è riuscito |
| 1 | Errore |
| 2 | Uso errato |
| 10 | È in corso un aggiornamento |
| 11 | L’aggiornamento è stato annullato: è di nuovo in esecuzione la versione precedente |
| 12 | L’aggiornamento non è riuscito, e nemmeno il suo ripristino |
| 13 | Nessun aggiornamento registrato |

Anche `procy service update` termina con 11 e 12 quando attende il risultato.

## Due identità {#two-identities}

Un dispositivo ha due tipi di credenziali e `procy` non usa mai l’una al posto dell’altra:

| | L’accesso della persona | La credenziale del dispositivo |
| --- | --- | --- |
| Creato da | `procy login` | Associazione |
| Si trova in | `~/.config/procy` (Windows: `%APPDATA%\Procy`) di quell’utente | `/etc/rport/rport.conf` (Windows: `C:\Program Files\rport\rport.conf`) |
| Concede | Ciò che la persona può fare, fino alla scadenza | Solo la connessione di questo dispositivo al server |

- `procy service` e `procy status` non inviano mai la credenziale del dispositivo da nessuna parte e non la stampano
  mai.
- `procy login` non scrive mai sotto `/etc/rport` o `C:\Program Files\rport` e si rifiuta di essere eseguito con
  l’account del client stesso (`rport`, oppure Local System su Windows).
- Eseguito come root, `procy service` prende l’indirizzo del server solo dalla sua riga di comando, da
  `/etc/rport/procy.json` o da `rport.conf`, mai dall’accesso o dall’ambiente di un utente.

`procy.json` (`/etc/rport/procy.json`, `C:\Program Files\rport\procy.json`) contiene l’indirizzo di associazione e il
punto in cui è stato installato `procy`. Non contiene mai una credenziale.

## Windows non ha bisogno di SSH {#windows-needs-no-ssh}

Nulla nell’installer, nell’aggiornamento, nell’MSI o in `procy service` chiede SSH o lo installa. Il desktop remoto
funziona senza.

## Senza procy {#without-procy}

Su un dispositivo senza `procy`, le stesse operazioni funzionano come prima:

| Operazione | Linux | Windows |
| --- | --- | --- |
| Stato | `systemctl status rport` | `Get-Service rport` |
| Riavvio | `sudo systemctl restart rport` | `Restart-Service rport` (come amministratore) |
| Log | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| Aggiornamento | [lo script di aggiornamento](/docs/devices/client-pairing/#updating-clients) | [lo script di aggiornamento](/docs/devices/client-pairing/#updating-clients) |
| Ultimo aggiornamento | `/var/lib/rport-update/status.json` | `C:\Program Files\rport\update\status.json` |

Su Linux senza systemd, usa `sudo rc-service rport restart` (OpenRC) oppure `sudo service rport restart`.
