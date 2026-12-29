---
title: "Mappare un’unità di rete"
weight: 8
slug: drives
source_hash: f5ae3de70ec118f7da72e95120fc8e81c49c78fc4565199e752cb26fcfddd57c
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Le unità sono una novità. Conserva un backup dei file importanti e [segnalacelo](https://github.com/pohcee/procy-cli/issues) se qualcosa non funziona.
{{< /hint >}}

Usa una cartella di un dispositivo, o un’unità condivisa della sua rete, come unità sul tuo computer Windows o Linux. I programmi vi aprono e salvano i file come su qualsiasi altra unità. Il dispositivo non ha bisogno di porte aperte né di nuovo software, e lo stesso vale per il file server.

| Cosa mappi | Come lo raggiunge il server |
| --- | --- |
| un disco o una cartella di un dispositivo Windows | la condivisione file di Windows sul dispositivo stesso |
| una cartella di un dispositivo Linux | il server SSH del dispositivo |
| un’unità condivisa (Windows, Samba, un NAS) | tramite un dispositivo sulla stessa rete, anche Linux |

Per copiare una cartella di un dispositivo in un bucket Google Cloud Storage, o per fare di un bucket un’unità sul
dispositivo stesso, vedi l’[archiviazione cloud](/docs/remote-access/cloud-storage/). Per un unico posto che tutta l’organizzazione apre
come unità, senza un dispositivo in mezzo, vedi l’[archiviazione condivisa](/docs/remote-access/shared-storage/).

## Mappare un’unità {#map-a-drive}

1. Apri il dispositivo e la sua scheda **File → Unità**. Ci porta anche **Mappa unità** in cima alla pagina.
2. Fai clic su **Mappa come unità** su un disco, una cartella o un’unità condivisa.
3. Copia il comando ed eseguilo sul tuo computer.

```shell
procy mount office-pc:C:/ P:
procy mount office-pc://nas/projects P:
procy mount web-01:/var/www ~/www
```

La prima volta su un computer, installa `procy` e accedi con `procy login`:

```text
curl -fsSL https://procy.sh/install-cli | bash      on Linux
irm https://procy.sh/install-cli.ps1 | iex          on Windows, in PowerShell
```

Lo mostra anche **Prima volta su questo computer?** sotto il comando. Su Windows il programma di installazione installa anche il driver delle unità (WinFsp), per il quale Windows chiede un amministratore. Per mappare un’unità non serve: fallo da un prompt normale, perché Esplora file non mostra le unità di un prompt aperto con "Esegui come amministratore".

L’accesso avviene con la [credenziale](/docs/remote-access/terminal/#credentials) salvata del dispositivo, oppure ti vengono chiesti nome utente e password.

**Ti servono:** il permesso `tunnels` e l’accesso al dispositivo (vedi [permessi](/docs/hosted/permissions-model/)).

Un dispositivo il cui `rport.conf` contiene `accept_from_server = false` non accetta unità, perché è il server Procy stesso ad accedere ai file (vedi [cosa accetta il dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Il suo **Mappa come unità** è disattivato e `procy mount` si ferma con "NAME doesn't accept connections made by the Procy server (its [connections] accept_from_server setting)." Su Linux e macOS, `procy sshfs NAME:/path ~/mountpoint` monta invece una cartella di un dispositivo con un server SSH, con cifratura dal tuo computer fino al dispositivo. Per un dispositivo Windows usa `procy rdp NAME`: lì non serve SSH.

## Salvare un’unità condivisa {#save-a-shared-drive}

Fai clic su **Aggiungi unità condivisa** nella scheda Unità e inserisci il suo indirizzo, come `\\nas\projects`, e un account. Gli altri potranno poi mapparla con un clic senza mai vedere la password. Serve il permesso `vault`. Puoi limitare un’unità condivisa a un gruppo di utenti e renderla di **sola lettura** per tutti quelli che la mappano con questo account. Le unità aperte si chiudono entro un minuto quando lo fai, o quando la elimini.

## Dispositivi Windows {#windows-devices}

La condivisione file deve essere attivata e l’account deve essere autorizzato a usarla. Windows apre i dischi interi (`C$`) solo all’account Administrator integrato e agli amministratori di un dominio. Per gli altri account, condividi la cartella che ti serve e mappa quella condivisione, oppure imposta `LocalAccountTokenFilterPolicy` sul dispositivo, che concede a tutti i suoi amministratori locali pieni diritti attraverso la rete.

Una credenziale RDP salvata per il dispositivo apre anche le condivisioni del dispositivo stesso, quindi non te ne serve una seconda.

## Salvataggio e connessioni interrotte {#saving-and-broken-connections}

Un file che salvi viene prima conservato sul tuo computer e inviato qualche secondo dopo. La scheda Unità mostra quanti file **non sono ancora stati salvati**, e lo stesso fa `procy mounts`.

* **Quando la connessione cade**, il programma si riconnette da solo. Ciò che hai salvato nel frattempo viene inviato in quel momento.
* **Quando smonti un’unità**, `procy unmount` attende che tutto sia stato inviato. Con `--now` non attende, e il resto viene inviato quando mappi di nuovo l’unità.
* **Quando il tuo computer viene spento troppo presto**, anche in questo caso il resto viene inviato quando mappi di nuovo l’unità.
* **Quando qualcun altro ha modificato il file** dopo che il tuo programma lo ha letto, non viene sovrascritto nulla: la tua versione viene salvata accanto come copia con "conflict" nel nome, e lo stesso vale per i salvataggi successivi finché non rinomini o elimini la copia.
* **Quando un file non può essere salvato per alcuni minuti**, o l’unità ha bisogno della tua password, un messaggio sullo schermo lo segnala.

Un programma che ha letto la versione più recente la sostituisce come di consueto. Eliminare un file lo elimina, anche se qualcuno lo ha modificato dopo che lo hai visto.

Le modifiche fatte da altri compaiono entro mezzo minuto, nelle cartelle molto grandi entro qualche minuto.

L’apertura di un file bloccato da un altro programma può non riuscire, e i blocchi che imposti tu non sono visibili agli altri. Non tenere database o file di dati di Outlook su un’unità mappata.

## Chi ha mappato cosa {#who-has-mapped-what}

**Mappate ora** nella scheda Unità elenca le unità di un dispositivo: chi le ha mappate, su quale computer e cosa non è ancora stato salvato. Lì puoi disconnettere le tue unità, e gli amministratori quelle di tutti. Le mostra anche la pagina Tunnel: sulla mappa, su ogni dispositivo e nell’elenco quando scegli **Unità**, insieme alle [unità cloud e alle copie](/docs/remote-access/cloud-storage/#the-tunnels-page) dei dispositivi.

Il registro di audit riporta chi ha aperto e chiuso un’unità, e il nome e la dimensione di ogni file modificato tramite essa. Indica anche quando un file è stato danneggiato perché il salvataggio si è interrotto. Non riporta mai il contenuto di un file, né quali file sono stati letti.

## Sicurezza {#security}

* Il contenuto dei file passa attraverso il server Procy, che non lo memorizza. È cifrato tra il tuo computer e il server, e tra il server e il dispositivo.
* Le connessioni a un’unità condivisa né firmata né cifrata vengono rifiutate, così come gli account guest. Una condivisione firmata ma **non cifrata** viene contrassegnata come tale: il dispositivo, e la rete tra esso e il file server, potrebbero leggere ciò che vi transita.
* NFS non è ancora supportato. Mappa la cartella di un dispositivo Linux che ha montato la condivisione NFS.

## Impostazioni in self-hosting {#self-hosted-settings}

Le unità non richiedono alcuna configurazione. Per modificare i limiti o disattivare le unità:

```toml
[drives]
  #disabled = false
  ## at once, in this process, and of one user
  #max_drives = 50
  #max_per_user = 10
  ## of one organization; without it, there is no limit of its own
  #max_per_organization = 10
```

La copia dei file occupa fino a 30 MB di memoria in `rportd` per ogni unità, e 60 MB nel caso peggiore, con cartelle molto grandi. Un’unità inattiva non occupa quasi nulla. Dietro un reverse proxy, lascia che i websocket sotto `/api/v1/ws/` restino aperti a lungo, come per il [terminale](/docs/remote-access/terminal/#self-hosted-settings).
