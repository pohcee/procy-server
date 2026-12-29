---
title: "Eseguire comandi remoti su più dispositivi"
weight: 10
slug: command-execution
source_hash: f8b29aa28f00e184db3b731c9da5e8ccb46f0ded55913811305bb2f859661699
---
{{< toc >}}

Esegui un comando o uno script su uno o più dispositivi e vedi l’output di ciascun dispositivo man mano che arriva.
Funziona su Procy in hosting e sui server self-hosted. Il comando e il suo output viaggiano sulla connessione che il
dispositivo già mantiene; non serve alcun tunnel.

![Eseguire comandi: invii un comando per un gruppo di client; il server crea un job per ogni client; ogni client verifica il comando rispetto alle proprie regole, lo esegue e restituisce il risultato](/docs/images/procy-commands.svg)

Ogni esecuzione è un **multi-job**: il server crea un **job** per ogni dispositivo, ogni dispositivo verifica il comando
rispetto alle proprie regole, lo esegue e restituisce il codice di uscita, lo standard output e lo standard error.

## Prima di iniziare {#before-you-start}

* Il dispositivo deve consentire i comandi remoti. Quando installi un client dall’interfaccia web, seleziona
  **Abilita script e comandi remoti** (opzione dell’installer `-x`). Senza, il dispositivo rifiuta i comandi con
  "remote commands execution is disabled". Per eseguire comandi come root su Linux, seleziona anche **Concedi i diritti
  sudo a script e comandi remoti** (`-s`). Vedi [proteggere il tuo ambiente](#securing-your-environment) per
  modificarlo in seguito.
* Il tuo gruppo di utenti ha bisogno dell’autorizzazione **commands** (vedi [autorizzazioni](/docs/hosted/permissions-model/)).

## Eseguire dall’interfaccia web {#run-from-the-web-interface}

Apri **Comandi → Esegui** nel menu per eseguire su più dispositivi, oppure la pagina di un dispositivo, scheda **Comandi → Esegui**, per
quel solo dispositivo.

1. **Destinazioni** (solo nella pagina Esegui): scegli **Dispositivi**, **Gruppi** o **Tag** e aggiungi le
   destinazioni. Con i tag, scegli se un dispositivo deve avere **Tutti i tag** o **Qualsiasi tag**. Il numero accanto
   a Destinazioni indica quanti dispositivi corrispondono.
2. Scegli **Codice** per scrivere qualcosa, oppure **Elemento della libreria** per eseguire un
   [elemento della libreria](/docs/automation/scripts/) salvato.
3. Scrivi il comando o lo script. **Esegui come** decide come viene inviato:
   * **auto** (predefinito): una singola riga viene eseguita come comando; più righe, o una prima riga che inizia con
     `#!`, vengono eseguite come script.
   * **Comando**: inviato come un’unica riga di comando. Il dispositivo lo verifica rispetto al proprio elenco di
     comandi consentiti.
   * **Script**: scritto in un file temporaneo sul dispositivo ed eseguito con l’interprete. Gli script non sono
     soggetti all’elenco dei comandi consentiti.
4. **Opzioni**:
   * **Interprete**: **Predefinito** (`/bin/sh`, oppure la riga `#!` dello script; `cmd.exe` su Windows), **Bash**,
     **PowerShell (Windows)**, **cmd.exe (Windows)** o **Tacoscript**. Puoi anche scrivere il percorso di un
     interprete o un [alias di interprete](/docs/automation/scripts/#customizing-an-interpreter).
   * **Directory di lavoro**: dove viene eseguito, per esempio `/var/www`.
   * **Timeout (secondi)**: per quanto tempo il dispositivo sorveglia il comando (predefinito 300 nell’interfaccia
     web). Dopo il timeout il risultato viene riportato come `unknown`, ma il comando continua a girare sul
     dispositivo.
   * **Esegui con sudo** (solo Unix): lo esegue tramite `sudo -n`. Il dispositivo ha bisogno di una regola sudo
     corrispondente.
   * **Interrompi in caso di errore**: si ferma al primo dispositivo che non riesce, quando i dispositivi vengono
     eseguiti uno dopo l’altro.
5. Fai clic su **Esegui su _N_ dispositivi** (oppure **Esegui** nella pagina di un dispositivo).

I risultati compaiono per dispositivo man mano che arrivano, con lo stato, il codice di uscita e l’output.
**Riesegui i non riusciti** esegue di nuovo la stessa cosa sui dispositivi che non sono riusciti e **Scarica l’output**
salva tutto l’output in un file. Se alcuni dispositivi hanno rifiutato l’esecuzione come comando a causa del loro
elenco di comandi consentiti, la pagina offre di eseguirlo come script su quei dispositivi.

**Salva nella libreria** conserva il codice come [elemento della libreria](/docs/automation/scripts/) (prima dagli un
nome). Nella scheda Esegui di un dispositivo, **Pianificazione** trasforma il codice in una
[pianificazione](/docs/automation/schedules/) per quel dispositivo.

Le esecuzioni precedenti sono elencate in **Esecuzioni recenti** nella pagina Esegui; aprine una per vedere il
risultato di ogni dispositivo.

## Eseguire tramite l’API {#run-through-the-api}

Gli esempi usano un [token API](/docs/api-and-cli/api-authentication/) e Procy in hosting:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

### Un dispositivo {#one-device}

```shell
CLIENT_ID=my-client
curl -s -u "$CREDS" -X POST "$PROCY/clients/$CLIENT_ID/commands" \
  -H 'Content-Type: application/json' \
  --data-raw '{"command": "/usr/bin/uptime", "timeout_sec": 30}' | jq
```

La risposta contiene l’ID del job (`jid`). Usalo per recuperare il risultato:

```shell
JOB_ID=f72b69fd-f418-40c3-ab62-4ce2c2022c58
curl -s -u "$CREDS" "$PROCY/clients/$CLIENT_ID/commands/$JOB_ID" | jq
```

```json
{
  "data": {
    "jid": "f72b69fd-f418-40c3-ab62-4ce2c2022c58",
    "status": "successful",
    "client_id": "my-client",
    "command": "/usr/bin/uptime",
    "interpreter": "/bin/sh",
    "started_at": "2026-11-25T15:30:12.934238782Z",
    "finished_at": "2026-11-25T15:30:12.937267522Z",
    "created_by": "you@example.com",
    "timeout_sec": 30,
    "result": {
      "stdout": " 15:30:12 up 12 days,  3:04,  0 users,  load average: 0.01, 0.03, 0.00\n",
      "stderr": ""
    }
  }
}
```

`GET /clients/{client_id}/commands` elenca i job precedenti del dispositivo.

### Più dispositivi {#several-devices}

`POST /commands` accetta le destinazioni e le opzioni nel corpo:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/commands" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "command": "/usr/bin/uptime",
    "client_ids": ["client-1", "client-2"],
    "group_ids": ["web-servers"],
    "timeout_sec": 30,
    "execute_concurrently": true
  }' | jq
```

La risposta contiene l’ID del multi-job. `GET /commands/{job_id}` restituisce il multi-job con il job di ogni
dispositivo in `jobs`; `GET /commands/{job_id}/jobs` elenca solo i job. `GET /commands` elenca i multi-job precedenti.

Campi del corpo:

`command` (obbligatorio)
: La riga di comando.

`client_ids`, `group_ids`
: I dispositivi e i [gruppi di client](/docs/devices/client-groups/) su cui eseguire. Puoi combinarli.

`tags`
: Invece degli ID, esegui sui dispositivi in base ai tag: `{"tags": ["linux", "berlin"], "operator": "AND"}` (`AND`
  oppure `OR`). Non combinarlo con `client_ids` o `group_ids`.

`interpreter`, `cwd`, `is_sudo`
: Come nell’interfaccia web.

`timeout_sec`
: Per quanto tempo ogni dispositivo sorveglia il comando. Predefinito: `run_remote_cmd_timeout_sec` del server (60
  secondi).

`execute_concurrently`
: `true` esegue su tutti i dispositivi contemporaneamente. Il valore predefinito `false` li esegue uno dopo l’altro.

`abort_on_error`
: Con le esecuzioni sequenziali, si ferma al primo dispositivo che non riesce (predefinito `true`). Non ha effetto con
  `execute_concurrently: true`.

Per eseguire uno script anziché un comando, usa gli endpoint degli script descritti in
[script e libreria](/docs/automation/scripts/#run-a-script-through-the-api). Per seguire l’output in tempo reale, usa
l’endpoint WebSocket `/api/v1/ws/commands`; vedi il [riferimento dell’API](/docs/api/).

## Proteggere il tuo ambiente {#securing-your-environment}

Un comando viene eseguito con l’utente con cui gira il client Procy. Su Linux è l’utente non privilegiato `rport` (non
eseguire mai il client come root); su Windows il client gira come account di servizio con diritti amministrativi.

Ciò che un dispositivo accetta è impostato nel suo `rport.conf`, quindi un account del server compromesso o usato con
leggerezza non può scavalcarlo. La sezione `[remote-commands]`:

```toml
[remote-commands]
  ## Attiva o disattiva i comandi remoti (e gli script).
  enabled = true

  ## Sono consentiti i comandi che corrispondono a una di queste espressioni regolari. Usa percorsi completi.
  allow = ['^/usr/bin/.*', '^/usr/local/bin/.*', '^C:\\Windows\\System32\\.*']

  ## I comandi che corrispondono a una di queste vengono rifiutati. Il valore predefinito rifiuta pipe, redirezioni e catene di comandi.
  deny = ['(\||<|>|;|,|\n|&)']

  ## Quale elenco viene applicato per primo.
  order = ['allow', 'deny']

  ## La quantità massima di output letto, per stdout e stderr ciascuno, in byte (predefinito 4 MB).
  send_back_limit = 4194304
```

Il risultato memorizzato di un comando è al massimo di circa 240 KB, qualunque sia `send_back_limit`: l’output più
lungo viene troncato e il risultato lo segnala. Per ottenere di più, scrivi l’output in un file e scarica il file.

`order` funziona così:

* `['allow', 'deny']` (predefinito): un comando deve corrispondere a una voce di `allow` e non deve corrispondere a una
  voce di `deny`.
* `['deny', 'allow']`: un comando che corrisponde a una voce di `deny` viene rifiutato, a meno che non corrisponda
  anche a una voce di `allow`; tutto ciò che non corrisponde a nessuna delle due è consentito. Per esempio
  `deny = ['.*']` con `allow = ['zip$']` consente solo i comandi che terminano con `zip`.

L’opzione dell’installer **Abilita script e comandi remoti** imposta `allow = ['.*']` e `deny = []`, che consente
tutto. Restringila se un dispositivo deve eseguire solo comandi noti, per esempio:

```toml
allow = [
  '^/usr/bin/.*',
  '^/usr/local/bin/.*',
  '^sudo -n .*'
]
```

Su Windows, per esempio:

```toml
allow = [
  '^C:\\Windows\\System32\\.*',
  '^C:\\Users\\Administrator\\scripts\\.*\.bat'
]
```

Con un elenco di comandi consentiti come questo, invia i comandi con il loro percorso completo. Gli script non vengono
verificati rispetto all’elenco dei comandi consentiti; disattivali con `[remote-scripts] enabled = false` se un
dispositivo deve eseguire solo comandi consentiti. Riavvia il client dopo aver modificato `rport.conf`.
