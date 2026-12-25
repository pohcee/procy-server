---
title: "Aggiungere un dispositivo: installare il client Procy"
weight: 10
slug: install-and-run-a-client
source_hash: f4bd826a95c2ea743ad085824be75d37e4df83397bb7639c96fb486a3668798f
---
{{< toc >}}

Un dispositivo entra in Procy quando su di esso è in esecuzione il client Procy (`rport`) e si connette al tuo server.
Questa pagina mostra come installare il client: con l’installer di una sola riga dell’interfaccia web su Linux e
Windows, oppure a mano su macOS e su altri sistemi. Vale per Procy in hosting e per i server self-hosted.

## Con l’installer (Linux e Windows) {#with-the-installer-linux-and-windows}

L’interfaccia web crea le credenziali del dispositivo e ti fornisce un comando di una sola riga che installa e
configura il client. Questo procedimento si chiama [associazione](/docs/devices/client-pairing/). Su Procy in hosting
funziona subito. Su un server self-hosted, prima
[attiva l’associazione](/docs/devices/client-pairing/#enable-pairing-self-hosted).

1. Apri **Dispositivi** e scegli **Aggiungi dispositivo**.
2. Inserisci un **ID** per il dispositivo, oppure mantieni quello generato, e una **Password** di almeno 12 caratteri
   (lettere, cifre e `_ + - . :`), quindi conferma.
3. Nella finestra **Installa client**, scegli l’URL di connessione che il dispositivo deve usare. Su Procy in hosting,
   mantieni `https://connect.procy.sh`.
4. Scegli le [opzioni di installazione](#installer-options).
5. Copia il comando per il sistema del dispositivo ed eseguilo sul dispositivo.

Su Linux, come root o con `sudo`:

```shell
curl -fsSL https://procy.sh/pairing/<code> -o rport-installer.sh && sudo sh rport-installer.sh -x -r
```

Su Windows, in PowerShell come amministratore:

```powershell
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$url="https://procy.sh/pairing/<code>"
try {
  Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile "rport-installer.ps1"
} catch {
  Write-Warning "Download failed: $_"
  Remove-Item rport-installer.ps1 -ErrorAction SilentlyContinue
}
powershell -ExecutionPolicy Bypass -File .\rport-installer.ps1 -x -r
```

L’installer verifica che il dispositivo possa raggiungere il server, scarica e verifica il client, ne scrive la
configurazione, lo installa come servizio e lo avvia. In caso di problemi di connessione o di errori temporanei del
server ritenta per un breve periodo; se il server resta irraggiungibile, l’installer si ferma e lo segnala. Qualche
secondo dopo il dispositivo compare nella pagina **Dispositivi**.

Il comando contiene un codice che funziona una sola volta e scade dopo un’ora. Se il download dell’installer non
riesce (per esempio con "error: 404" per un codice già usato o scaduto), non viene eseguito nulla. Per un nuovo codice,
apri **Impostazioni → Credenziali di dispositivo**, trova l’ID del dispositivo e scegli **Installa client** nel suo
menu delle azioni.

Su Procy in hosting, e su qualsiasi server con Postgres, la password viene memorizzata solo come hash, quindi non può
più essere mostrata dopo la chiusura della finestra **Aggiungi dispositivo**. **Installa client** offre allora
**Genera una nuova password**: sostituisce la password della credenziale con una nuova, la mostra una volta e crea con
essa il comando di installazione. Un dispositivo che usa già la vecchia password resta connesso fino al suo prossimo
accesso (una riconnessione o un riavvio), poi smette di connettersi finché non reinstalli il client con il nuovo
comando o non inserisci la nuova password nella sua impostazione `auth`. L’
[API](/docs/self-hosting/client-authentication/#manage-credentials-through-the-api) fa la stessa cosa con
`POST /clients-auth/{id}/password`.

{{< hint type=note >}}
Ogni set di credenziali è pensato per un solo dispositivo. Per aggiungere un altro dispositivo, scegli di nuovo
**Aggiungi dispositivo**.
{{< /hint >}}

### Opzioni di installazione {#installer-options}

| Opzione | Flag | Cosa fa |
| --- | --- | --- |
| Abilita script e comandi remoti | `-x` | Permette a Procy di eseguire qualsiasi [comando o script](/docs/automation/command-execution/) sul dispositivo. Senza, i comandi remoti sono disattivati. |
| Concedi i diritti sudo a script e comandi remoti | `-s` | Solo Linux. Permette all’utente del client di eseguire qualsiasi cosa con `sudo` (`/etc/sudoers.d/rport-all-cmd`). |
| Abilita il trasferimento di file | `-r` | Ti permette di [inviare file](/docs/automation/file-reception/) al dispositivo. |
| Abilita i diritti sudo per il trasferimento di file | `-b` | Solo Linux. Permette di scrivere i file ricevuti ovunque. Richiede `-r`. |
| Installa Tacoscript insieme al client Procy | `-i` | Installa anche Tacoscript, un interprete di script. |

{{< hint type=note >}}
Su Linux l’installer attualmente ignora `-r` e `-b`: dopo qualsiasi installazione la ricezione di file è attiva, senza
diritti sudo. Lo [script di aggiornamento](/docs/devices/client-pairing/#updating-clients) applica entrambe le opzioni.
Su Windows la ricezione di file è attiva solo con `-r`.
{{< /hint >}}

L’installer per Linux accetta anche `-g <tag>` (aggiunge un tag), `-a <user>` (esegue il client con un utente diverso
da `rport`), `-l` (SELinux), `-d` (un ID casuale invece di `/etc/machine-id`) e `-u` (disinstalla). Esegui
`sh rport-installer.sh -h` per l’elenco completo.

### Cosa configura l’installer {#what-the-installer-sets-up}

| | Linux | Windows |
| --- | --- | --- |
| Programma | `/usr/local/bin/rport` | `C:\Program Files\rport\rport.exe` |
| Configurazione | `/etc/rport/rport.conf` | `C:\Program Files\rport\rport.conf` |
| Log | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| Servizio | `rport` (systemd o OpenRC) | `rport` |
| Eseguito come | l’utente `rport` | Local System |
| [`procy`](/docs/devices/procy-on-a-device/) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`, nel `PATH` di sistema |
| Le sue impostazioni | `/etc/rport/procy.json` | `C:\Program Files\rport\procy.json` |

Gli installer delle release del client che includono `procy` lo mettono anche accanto al client, così puoi controllare,
riavviare e aggiornare il client sul dispositivo con `procy service` (vedi
[procy su un dispositivo](/docs/devices/procy-on-a-device/)). `procy.json` contiene l’indirizzo di associazione usato
da `procy service update` e nessuna credenziale. Se `/usr/local/bin/procy` è già un altro programma, l’installer non lo
tocca e lo segnala. Installare `procy` in questo modo non fa accedere nessuno.

Scrive anche un [file degli attributi](/docs/devices/attributes/) con la città e il paese del dispositivo come
etichette e, su Debian, Ubuntu e SUSE, le regole sudo di cui il client ha bisogno per leggere lo
[stato degli aggiornamenti](/docs/devices/supervising-update-status/).

Per mantenere aggiornati i client, vedi [Aggiornare i client](/docs/devices/client-pairing/#updating-clients).

## A mano (macOS e altri sistemi) {#by-hand-macos-and-other-systems}

L’installer copre Linux e Windows. Su macOS, FreeBSD o su un sistema senza installer, installa il client a mano. Ti
servono:

- l’**URL di connessione**: `https://connect.procy.sh` su Procy in hosting, oppure il `[server] url` del tuo server;
- l’**impronta** del server, mostrata in **Impostazioni → Info server**;
- un **ID client e una password**: creali in **Impostazioni → Credenziali di dispositivo** con
  **Aggiungi credenziale**.

I pacchetti del client per ogni sistema si trovano nella
[pagina delle release](https://github.com/pohcee/procy-server/releases/latest).

### macOS {#macos}

Scarica il client e crea le sue directory:

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
curl -L -o rport-mac.tar.gz \
  "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_darwin_$(uname -m).tar.gz"
test -e /usr/local/bin/ || sudo mkdir /usr/local/bin
sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ rport
rport --version
tar tzf rport-mac.tar.gz | grep -qx procy && sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ procy
sudo mkdir -p /etc/rport /private/var/log/rport /private/var/lib/rport
sudo tar xzf rport-mac.tar.gz -C /etc/rport rport.example.conf
sudo mv /etc/rport/rport.example.conf /etc/rport/rport.conf
```

Imposta server, credenziali e impronta nella configurazione:

```shell
CONNECT_URL="https://connect.procy.sh"
FINGERPRINT="<FINGERPRINT>"
CLIENT_ID="<CLIENT_ID>"
PASSWORD="<CLIENT_PASSWORD>"
CONFIG_FILE=/etc/rport/rport.conf
sudo sed -i '' "s|#*server = .*|server = \"${CONNECT_URL}\"|g" "$CONFIG_FILE"
sudo sed -i '' "s/#*auth = .*/auth = \"${CLIENT_ID}:${PASSWORD}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*fingerprint = .*/fingerprint = \"${FINGERPRINT}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = .*C.*Program Files.*/""/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = /log_file = /g" "$CONFIG_FILE"
```

Provalo prima in primo piano:

```shell
sudo rport -c /etc/rport/rport.conf
```

Se funziona non stampa nulla e il dispositivo compare nell’interfaccia web. Fermalo con Ctrl+C.

Il client deve girare con un proprio utente, non come root e non con l’utente predefinito `daemon`. Crea un utente di
sistema `rport`:

```shell
cat <<"EOF" | sudo bash
set -e
username="rport"
if id ${username} >/dev/null 2>&1; then echo "User ${username} exists"; exit 0; fi
for (( uid = 500;; --uid )); do
  if ! id -u $uid &>/dev/null && ! dscl /Local/Default -ls Groups gid | grep -q [^0-9]$uid\$; then
    dscl /Local/Default -create Groups/_$username
    dscl /Local/Default -create Groups/_$username Password \*
    dscl /Local/Default -create Groups/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Groups/_$username RealName "Procy client"
    dscl /Local/Default -create Groups/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username
    dscl /Local/Default -create Users/_$username NFSHomeDirectory /private/var/lib/rport
    dscl /Local/Default -create Users/_$username Password \*
    dscl /Local/Default -create Users/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Users/_$username RealName "Procy client"
    dscl /Local/Default -create Users/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username UniqueID $uid
    dscl /Local/Default -create Users/_$username UserShell /bin/sh
    dscl /Local/Default -delete /Users/_$username AuthenticationAuthority
    dscl /Local/Default -delete /Users/_$username PasswordPolicyOptions
    break
  fi
done
chown rport /private/var/log/rport /private/var/lib/rport
EOF
```

Installa e avvia il servizio con `procy`, che prima verifica che `rport.conf` contenga un server e delle credenziali:

```shell
procy service install --config /etc/rport/rport.conf
procy service status
```

Le release precedenti all’arrivo di `procy` non hanno `procy` nell’archivio. In tal caso installa e avvia il servizio
con `rport` stesso:

```shell
sudo rport --service install --service-user rport -c /etc/rport/rport.conf
sudo rport --service start
sudo launchctl list | grep "rport$"
```

Quando il client è in esecuzione, la prima colonna mostra l’ID del processo, per esempio `9942 0 rport`. Un `-` al suo
posto significa che il servizio è installato ma il client non riesce ad avviarsi. La causa abituale è che l’utente
`rport` non può scrivere nella directory dei log. Per vedere l’errore, imposta `StandardOutPath` e `StandardErrorPath`
in `/Library/LaunchDaemons/rport.plist` su file sotto `/tmp`, quindi ricarica:

```shell
sudo launchctl unload /Library/LaunchDaemons/rport.plist
sudo launchctl load /Library/LaunchDaemons/rport.plist
sudo launchctl start rport
```

Il servizio si avvia all’accensione. `procy service restart` e `procy service logs` riavviano il client e ne mostrano il
log. macOS non ha ancora uno script di aggiornamento: per aggiornare il client, sostituisci `rport` (e `procy`) con i
file di un archivio più recente e riavvia il servizio.

### Altri sistemi {#other-systems}

Su altri sistemi, scarica l’archivio per il tuo sistema e la tua architettura dalla
[pagina delle release](https://github.com/pohcee/procy-server/releases/latest), copia `rport` in una directory del
path e parti dal file `rport.example.conf` incluso: imposta `server`, `auth` e `fingerprint` nella sezione `[client]`.
Se l’archivio contiene `procy` (per esempio su FreeBSD), copialo accanto a `rport`, crea un utente di sistema `rport` ed
esegui `procy service install --config <config file>`: registra il servizio, eseguito come utente `rport`, e lo avvia.
Senza `procy`, `rport --service install -c <config file>` lo registra come servizio dove il sistema lo supporta.

## Cosa accetta il dispositivo {#what-the-device-accepts}

Per impostazione predefinita un dispositivo accetta ogni connessione che Procy può stabilire verso di esso. La sezione
`[connections]` del suo `rport.conf` può rifiutarne due tipi:

```toml
[connections]
  ## Connessioni che il server Procy stabilisce da sé: terminale, desktop, file e pagine web sul sito, unità
  ## (procy mount), porte pubbliche e versioni precedenti di procy. Queste possono essere lette sul server.
  #accept_from_server = true
  ## Persone che usano procy sul proprio computer. Le loro connessioni sono cifrate fino a questo dispositivo.
  #accept_people = true
```

Riavvia il client dopo una modifica.

**`accept_from_server = false`** rifiuta ciò che fa il server Procy stesso: terminale, desktop remoto e file del sito
web, [unità](/docs/remote-access/drives/), [tunnel su porta](/docs/remote-access/managing-tunnels/), compresi i
`remotes` del dispositivo stesso, e le connessioni `procy` che non sarebbero cifrate fino al dispositivo. Le persone
possono comunque connettersi con `procy ssh`, `procy rdp` e `procy forward`, con cifratura dal loro computer fino al
dispositivo.

**`accept_people = false`** rifiuta [`procy`](/docs/remote-access/connecting-with-procy/) sui computer delle persone:
`forward`, `connect`, `ssh`, `scp`, `rsync`, `sshfs` e `rdp`, anche negli script con un token API. Il sito web, le unità
e i tunnel continuano a funzionare, a meno che anche `accept_from_server` non sia `false`.

- **Comandi, script e ricezione di file non sono interessati.** Sono il modo in cui il dispositivo viene gestito, non
  connessioni verso di esso, e hanno impostazioni proprie.
- **`tunnel_allowed` vale per entrambi**, come prima: ciò che viene accettato può comunque raggiungere solo le
  destinazioni che elenca.
- **I `remotes` del dispositivo stesso richiedono `accept_from_server`.** Con `accept_from_server = false` il client
  li ignora, registra `remotes are ignored: [connections] accept_from_server = false` e si connette senza di essi.
- **È il dispositivo a imporlo.** Rifiuta una connessione che non accetta, qualunque cosa faccia il server. Anche il
  server conosce le impostazioni e rifiuta in anticipo, con un messaggio che dice cosa funziona invece.

La pagina del dispositivo mostra cosa accetta: "Accetta connessioni da" "Il server Procy" e "Persone con procy",
ciascuno con sì o no. I client più vecchi non hanno queste impostazioni e accettano entrambi; la loro pagina non mostra
nulla.

Quando un dispositivo non accetta il server, il sito web scrive "NAME non accetta connessioni effettuate dal server
Procy, quindi il sito web non può aprirvi un terminale, un desktop o i file. Dal tuo computer: …" con il modo per
entrare: `procy ssh NAME`, oppure `procy rdp NAME` per un dispositivo Windows. Nulla su Windows richiede SSH.

**Per tenere fuori un server Procy controllato da qualcun altro**, imposta entrambi a `false`. Altrimenti un server
potrebbe garantire per una chiave di una persona scelta da lui. Un elenco di chiavi di persone che il dispositivo
accetta qualunque cosa dica il server (`people_keys`) non è ancora disponibile. Con entrambi a `false` restano solo
comandi, script e ricezione di file.

### Connessioni che sopravvivono a un’interruzione {#connections-that-survive-a-break}

Una connessione `procy` di una persona (`ssh`, `scp`, `rsync`, `rdp`, `forward`) prosegue dopo una breve interruzione
del suo percorso: un riavvio o un aggiornamento del server Procy, oppure un cambio di rete da una delle due parti.
L’applicazione vede una pausa, poi continua; nulla va perso né viene ripetuto. Nel frattempo il dispositivo tiene
aperta la sua connessione al servizio (sshd, RDP, …). Tre impostazioni in `[connections]` controllano questo
comportamento:

```toml
[connections]
  #resume = true
  #resume_hold = '90s'
  #resume_memory = '64MiB'
```

- **`resume`** lo disattiva con `false`. In tal caso le connessioni terminano a un’interruzione, come prima.
- **`resume_hold`** è il tempo per cui il dispositivo mantiene una connessione il cui percorso si è interrotto, da
  `10s` a `10m`. Trascorso questo tempo chiude la connessione al servizio.
- **`resume_memory`** è la memoria massima per i dati di tutte queste connessioni, da `1MiB` a `4GiB`. Oltre questo
  limite le nuove connessioni funzionano comunque, ma terminano alla prossima interruzione. Un dispositivo piccolo può
  impostare `'8MiB'`.

Un valore non utilizzabile non blocca il client: registra l’errore e usa il valore predefinito. Riavvia il client dopo
una modifica.

Finché una connessione di questo tipo è aperta, il dispositivo controlla la sua connessione al server ogni 5 secondi e
la considera persa dopo 20 secondi in cui non è arrivato nulla. Mentre mantiene una connessione il cui percorso si è
interrotto, si riconnette entro 5 secondi. Una connessione mantenuta viene chiusa entro circa 15 secondi se la persona
ha perso l’accesso al dispositivo. Se la persona si è disconnessa durante l’interruzione, nessuno può proseguirla e
viene chiusa alla fine del tempo di mantenimento.

Cosa non può fare: un riavvio del client, o del `procy` della persona, termina le connessioni, come prima. Richiede un
client, un server e un `procy` che supportino tutti questa funzione; con una versione precedente, le connessioni
funzionano come prima.

## Verificare la connessione {#check-the-connection}

Se il dispositivo non compare:

- Controlla il log del client (vedi la tabella sopra).
- Verifica che il dispositivo possa raggiungere il server. Per Procy in hosting, vedi
  [Requisiti di rete](/docs/hosted/network-requirements/#checking-from-a-device).
- Verifica che le credenziali esistano ancora in **Impostazioni → Credenziali di dispositivo** e che nessun altro
  dispositivo le usi.

## Rimuovere un dispositivo {#remove-a-device}

1. Sul dispositivo, disinstalla il client: esegui `procy service uninstall` (su Windows chiede i diritti di
   amministratore), oppure su Linux l’installer con `-u`; sugli altri sistemi senza `procy`, esegui
   `rport --service uninstall` ed elimina i file. L’accesso `procy` di una persona sul dispositivo resta.
2. Nell’interfaccia web, elimina il dispositivo e le sue credenziali in **Impostazioni → Credenziali di dispositivo**.
   Un dispositivo le cui credenziali esistono ancora può connettersi di nuovo.
