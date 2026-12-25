---
title: 'Guida rapida: installare il server Procy'
weight: 10
slug: quick-start
source_hash: 41385600a792bab695279d4bc236f052f08d0d17d9ee54b4dfc702a0c52d9b2a
---

{{< toc >}}

Installa il server Procy (`rportd`) su una tua macchina e connetti a mano un primo client (`rport`). Questa pagina riguarda il self-hosting. Se preferisci non gestire un server, usa Procy in hosting: lo gestiamo noi per te su [procy.sh](https://procy.sh), e inizi dalla [registrazione](/docs/hosted/getting-started/).

Farlo una volta a mano mostra cosa succede dietro le quinte. In seguito di solito aggiungerai i client con l’[abbinamento](/docs/devices/client-pairing/) dall’interfaccia web.

![Guida rapida: installa il server, avvialo e copia l’impronta digitale, connetti un client, poi usa SSH attraverso il tunnel](/docs/images/procy-quick-start.svg)

## Scaricare i binari {#get-the-binaries}

Scarica dalla [release più recente](https://github.com/pohcee/procy-server/releases/latest):

* il server: `rportd_<version>_linux_x86_64.tar.gz`;
* il client: archivi `tar.gz` per Linux, macOS e FreeBSD su molte architetture, uno `zip` e un `msi` per Windows, e pacchetti DEB e RPM.

Per compilare dai sorgenti, esegui `make build`; i binari `rport` e `rportd` compaiono nella directory corrente.

I comandi seguenti cercano prima la versione più recente:

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
```

## Provarlo senza installarlo {#try-it-without-installing}

Per vedere Procy in funzione, esegui il server da un qualsiasi account non privilegiato:

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rportd_${VERSION}_linux_x86_64.tar.gz"
tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz rportd
KEY=$(openssl rand -hex 18)
CLIENT_PASSWORD=$(openssl rand -hex 12)
./rportd --log-level info --data-dir /var/tmp/ --key $KEY --auth client1:$CLIENT_PASSWORD
```

`rportd` resta in ascolto dei client sulla porta 8080 e scrive la propria impronta digitale in `/var/tmp/rportd-fingerprint.txt`. I client usano l’impronta digitale per verificare di comunicare con il tuo server.

Su un’altra macchina, connetti un client e associa la porta 2222 del server alla porta 22 del client:

```shell
./rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> <SERVER_IP>:8080 2222:22
```

Ora `ssh -p 2222 <SERVER_IP>` porta al client. Se ometti la porta del server (`./rport ... 22`), il server ne sceglie una libera. `./rportd --help` e `./rport --help` elencano tutte le opzioni.

## Installare il server {#install-the-server}

Usa una macchina raggiungibile da internet, possibilmente con un nome DNS. Di seguito si chiama `procy.example.com`.

{{< hint type=caution >}}
**Non eseguire il server come root.** Non ha bisogno dei privilegi di root, e `rportd` si rifiuta di avviarsi come root a meno che tu non imposti `allow_root`. Usa un utente non privilegiato, di solito `rport`.
{{< /hint >}}

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rportd_${VERSION}_linux_x86_64.tar.gz"
sudo tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rportd
sudo useradd -d /var/lib/rport -m -U -r -s /bin/false rport
sudo mkdir /etc/rport/ /var/log/rport/
sudo chown rport /var/log/rport/
sudo tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz -C /etc/rport/ rportd.example.conf
sudo cp /etc/rport/rportd.example.conf /etc/rport/rportd.conf
```

### Impostare i tuoi segreti {#set-your-own-secrets}

`rportd` si rifiuta di avviarsi con i segnaposto e i valori di esempio di `rportd.example.conf` (`<YOUR_SEED>`, `<YOUR_SECRET>`, `admin:foobaz`, `clientAuth1:1234`). Apri `/etc/rport/rportd.conf` e imposta:

* `key_seed` in `[server]`: una stringa casuale da cui deriva la coppia di chiavi del server. I client memorizzano l’impronta digitale che ne risulta e la verificano a ogni connessione, quindi conservala e non cambiarla mai.
* Le credenziali dei client in `[server]`, per esempio `auth = "client1:<a strong password>"`. Per una credenziale per ogni client, vedi [autenticazione dei client](/docs/self-hosting/client-authentication/).
* Le credenziali dell’API in `[api]`, per esempio `auth = "admin:<a strong password>"`. La configurazione di esempio attiva l’API sulla porta 3000, e `rportd` non la avvia senza autenticazione. Per più utenti, vedi [autenticazione dell’API](/docs/api-and-cli/api-authentication/).

Per impostare `key_seed` dalla riga di comando:

```shell
KEY_SEED=$(openssl rand -hex 18)
sudo sed -i "s/key_seed = .*/key_seed = \"${KEY_SEED}\"/g" /etc/rport/rportd.conf
```

Lascia vuoto `jwt_secret`: `rportd` ne genera uno al primo avvio e lo salva come `rportd-jwt-secret.txt` nella directory dei dati, così gli accessi sopravvivono ai riavvii.

### Verificare che si avvii {#check-that-it-starts}

Avvia il server in primo piano come utente `rport`:

```shell
sudo -u rport rportd -c /etc/rport/rportd.conf --log-level info
```

Segui il log con `tail -f /var/log/rport/rportd.log` e copia l’impronta digitale da `/var/lib/rport/rportd-fingerprint.txt`: serve ai tuoi client.

### Eseguirlo con systemd {#run-it-with-systemd}

Ferma `rportd` e registralo come servizio:

```shell
sudo rportd --service install --service-user rport --config /etc/rport/rportd.conf
sudo systemctl enable --now rportd
```

In questo modo viene creato `/etc/systemd/system/rportd.service`.

{{< hint type=note title="La connessione è cifrata?" >}}
Sempre. I client comunicano con il server tramite SSH dentro HTTP, usando la coppia di chiavi ECDSA del server. L’impronta digitale garantisce che un client si connetta solo al tuo server: senza di essa, un man in the middle potrebbe spacciarsi per il tuo server e prendere il controllo dei tuoi tunnel. Anteponi un reverse proxy TLS per ottenere SSH su HTTPS.
{{< /hint >}}

## Connettere un client {#connect-a-client}

### Provarlo dalla riga di comando {#try-it-on-the-command-line}

Sul client, qui `client1.example.com`, installa il binario:

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_linux_x86_64.tar.gz"
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rport
```

Inoltra la porta 2222 di `procy.example.com` alla porta 22 del client:

```shell
rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> --data-dir=/tmp \
  procy.example.com:8080 2222:0.0.0.0:22
```

Il log del server mostra il nuovo tunnel. Ora `ssh -p 2222 procy.example.com` ti porta al client, anche se si trova dietro un firewall.

### Eseguire un client Linux con systemd {#run-a-linux-client-with-systemd}

```shell
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rport
sudo useradd -d /var/lib/rport -U -m -r -s /bin/false rport
sudo mkdir /etc/rport/ /var/log/rport/
sudo chown rport /var/log/rport/
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /etc/rport/ rport.example.conf
sudo cp /etc/rport/rport.example.conf /etc/rport/rport.conf
sudo rport --service install --service-user rport --config /etc/rport/rport.conf
```

Modifica `/etc/rport/rport.conf`. Una configurazione minima:

```text
[client]
server = "procy.example.com:8080"
fingerprint = "<FINGERPRINT>"
auth = "client1:<CLIENT_PASSWORD>"
remotes = ['2222:22']
```

`remotes` configura un tunnel permanente: la porta 22 del client diventa la porta 2222 del server. Omettilo per connetterti senza tunnel e aprire i tunnel [on demand](/docs/remote-access/on-demand-tunnels/).

```shell
sudo systemctl enable --now rport
```

### Eseguire un client Windows {#run-a-windows-client}

Scarica `rport_<version>_windows_x86_64.zip` dalla [release più recente](https://github.com/pohcee/procy-server/releases/latest) ed estrailo in `C:\Program Files\rport`. Rinomina `rport.example.conf` in `rport.conf` e modificalo:

```text
[client]
server = "procy.example.com:8080"
fingerprint = "<FINGERPRINT>"
auth = "client1:<CLIENT_PASSWORD>"
remotes = ['3300:3389']
```

In questo modo la porta 3389 (Desktop remoto) del client è disponibile sulla porta 3300 del server. Provalo da un prompt dei comandi con diritti di amministratore:

```shell
cd "C:\Program Files\rport"
rport.exe -c rport.conf
```

Se non ci sono errori, prova una connessione Desktop remoto verso `procy.example.com:3300`. Poi ferma il client con CTRL-C, registralo e avvialo come servizio:

```shell
rport.exe --service install -c rport.conf
sc start rport
```

Il servizio si avvia all’accensione. Per cambiare questo comportamento, esegui `sc config rport start=disabled`.

### Altri sistemi {#other-systems}

[Installare ed eseguire un client](/docs/devices/install-and-run-a-client/) tratta macOS e gli altri programmi di installazione.

## File di configurazione {#configuration-files}

Entrambi i programmi leggono il file di configurazione indicato con `--config` (o `-c`). Gli esempi commentati [`rportd.example.conf`](https://github.com/pohcee/procy-server/blob/main/rportd.example.conf) e [`rport.example.conf`](https://github.com/pohcee/procy-server/blob/main/rport.example.conf) si trovano negli archivi della release ed elencano tutte le impostazioni. Le opzioni della riga di comando e le variabili d’ambiente hanno la precedenza sul file di configurazione.

## Aggiornamenti {#upgrades}

Ferma `rportd`, copia la directory dei dati (`/var/lib/rport`) in un luogo sicuro, installa la nuova release e avvia di nuovo il server. All’avvio, `rportd` migra i propri database. Su Postgres, segui invece [gli aggiornamenti di Postgres](/docs/self-hosting/postgres/#upgrades).

### Tornare dalla 0.38 alla 0.37 {#going-back-from-038-to-037}

La 0.37 non si avvia sui database migrati dalla 0.38. Con la 0.38 ancora installata, ferma il server, copia la directory dei dati e riporta i database alla 0.37:

```shell
sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.37
```

Poi installa la 0.37 e avviala. Le [registrazioni dei desktop](/docs/remote-access/session-recording/#remote-desktops) spariscono da `recordings.db`, così come l’impostazione dei desktop; le registrazioni dei terminali restano. Le loro immagini restano in `desktop-recordings` nella directory dei dati (o nella `desktop_directory` che hai impostato): elimina quella directory per eliminarle. La 0.37 apre i desktop remoti senza registrarli.

Le approvazioni di un [desktop remoto registrato](/docs/remote-access/access-requests/#recorded-remote-desktop-only) o di entrambi terminano e le relative richieste vengono annullate. Un client group che consentiva desktop registrati, o entrambi, consente solo terminali registrati, l’impostazione più restrittiva che la 0.37 conosce; in un’organizzazione con un gruppo di soli desktop registrati terminano anche le approvazioni del dispositivo e di un terminale registrato, e le relative richieste vengono annullate, così che nessuna consenta un terminale dove era consentito solo un desktop. Le persone devono fare una nuova richiesta.

### Tornare dalla 0.36 alla 0.35 {#going-back-from-036-to-035}

La 0.35 non si avvia sui database migrati dalla 0.36. Con la 0.36 ancora installata, ferma il server, copia la directory dei dati come descritto sotto e riporta i database alla 0.35:

```shell
sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

Poi installa la 0.35 e avviala. Ciò che ha solo la 0.36 sparisce: i dispositivi di ingresso e di uscita aggiuntivi dei [tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/) (ognuno mantiene i primi), l’impostazione dei client group che richiedono [solo un terminale registrato](/docs/remote-access/access-requests/#recorded-terminal-only) e le relative approvazioni, e l’[accesso degli agenti](/docs/automation/agent-access/). Nessuna approvazione lascia passare più di prima: in un’organizzazione in cui un client group richiedeva solo terminali registrati, le approvazioni in corso di un dispositivo terminano, e lo stesso vale per le approvazioni degli agenti. Le persone devono fare una nuova richiesta.

Per tornare ancora più indietro, alla 0.34, riporta invece i database alla 0.34, nello stesso modo.

### Tornare dalla 0.35 alla 0.34 {#going-back-from-035-to-034}

La 0.34 non si avvia sui database migrati dalla 0.35: si ferma con `failed to open …: failed to migrate DB to the latest version: file does not exist`. Con la 0.35 ancora installata, riportali prima indietro:

1. Se `[oidc]` elenca più provider, ripristina la configurazione con un solo provider, come descritto in [tornare indietro](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster).
2. Ferma il server e copia la directory dei dati:

   ```shell
   sudo systemctl stop rportd
   sudo cp -a /var/lib/rport /var/lib/rport.0.35
   ```

3. Riporta i database alla 0.34. Il comando stampa una riga per file:

   ```shell
   sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
   ```

4. Installa la 0.34 e avviala.

Dispositivi, utenti e le loro sessioni, client group e tunnel tra dispositivi restano. Ciò che ha solo la 0.35 sparisce: le [richieste di accesso](/docs/remote-access/access-requests/) e le relative impostazioni, e gli accessi con gli altri provider. La 0.34 non registra i terminali: `recordings.db` e `recording-modes.json` restano nella directory dei dati, inutilizzati, e un’organizzazione che richiede la registrazione ottiene terminali senza registrazione.

Per tornare avanti, installa la 0.35 e avviala. Migra di nuovo i database e le registrazioni tornano disponibili. Configura di nuovo le richieste di accesso.

## Prossimi passi {#next-steps}

* Installa l’[interfaccia web](/docs/self-hosting/web-ui/) e [attiva HTTPS](/docs/self-hosting/securing-rportd-with-https/).
* Leggi come [proteggere il server](/docs/self-hosting/securing-the-server/).
* Lascia che i client attendano senza tunnel e apri i [tunnel on demand](/docs/remote-access/on-demand-tunnels/).
* Per gestire più server, o più organizzazioni su uno solo, passa a [Postgres](/docs/self-hosting/postgres/).
