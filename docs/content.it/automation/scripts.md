---
title: "Script e libreria di script"
weight: 20
slug: scripts
source_hash: 954cdddf1b75c9be00b6c996660b9bc6f8b3b235fd2c5ef414de4083476fd6b4
---
{{< toc >}}

La libreria di script conserva i comandi e gli script che esegui spesso, con una versione per Linux, Windows e macOS di
ciascuno, una cronologia completa delle modifiche ed elementi predefiniti mantenuti da Procy. Esegui un elemento su un
insieme misto di dispositivi e ogni dispositivo esegue la versione per il proprio sistema operativo. Questa pagina
spiega anche come vengono eseguiti gli script su un dispositivo. Vale per Procy in hosting e per i server self-hosted.

## Elementi della libreria {#library-entries}

Un **elemento della libreria** ha un nome, una descrizione, dei tag e un’**implementazione** per ogni sistema
operativo: Linux, Windows e macOS. Ogni implementazione ha il proprio codice, la propria scelta di **Esegui come** (auto,
Comando o Script), interprete, directory di lavoro, timeout e impostazione sudo. Un elemento ha bisogno di almeno
un’implementazione.

Quando esegui un elemento, ogni dispositivo esegue l’implementazione per il proprio sistema operativo. Un dispositivo
il cui sistema operativo non ha un’implementazione viene **saltato**: non gli viene inviato nulla, nei risultati
compare come saltato e non conta come errore. Se nessuna destinazione ha un’implementazione corrispondente,
l’esecuzione viene rifiutata.

Apri **Comandi → Libreria di script** nel menu per vedere tutti gli elementi, con i loro badge del sistema operativo, i tag e la
versione. Usa la casella di ricerca per filtrare per nome, tag o tipo.

### Creare e modificare un elemento {#create-and-edit-an-entry}

1. Fai clic su **Nuovo elemento**.
2. Inserisci un **Nome** (univoco) e facoltativamente una **Descrizione** e dei tag.
3. Aggiungi una scheda per ogni **Sistema operativo** che supporti e scrivine il codice. Imposta **Interprete**,
   **Directory di lavoro**, **Timeout (secondi)** e sudo per quel sistema operativo. **Rimuovi questo SO** elimina
   un’implementazione.
4. Facoltativamente descrivi la modifica in **Cosa è cambiato**; viene mostrato nella cronologia.
5. Salva.

Puoi anche salvare il codice dalla pagina Esegui o dalla scheda Esegui di un dispositivo con **Salva nella libreria**;
viene salvato come implementazione per il sistema operativo che scegli in **Salva come versione per**.

### Versioni e cronologia {#versions-and-history}

Ogni salvataggio crea una nuova **versione** (1, 2, 3, ...). Viene eseguita solo la versione più recente, la
**versione attiva**; le versioni precedenti vengono conservate come cronologia di sola lettura. **Cronologia**
nell’editor dell’elemento elenca ogni versione con chi l’ha salvata, quando e cosa è cambiato. Scegli una versione per
vederne le modifiche o confrontarla con un’altra, e usa **Ripristina questa versione** per renderla di nuovo attiva.
Un ripristino salva una nuova versione con il vecchio contenuto, quindi non si perde nulla.

Se qualcun altro ha salvato l’elemento mentre lo stavi modificando, il tuo salvataggio viene rifiutato e ti viene
mostrata la versione più recente, così non sovrascrivi per errore la sua modifica.

**Self-hosted:** limita il numero di versioni conservate con la sezione `[library]` di `rportd.conf`. Entrambi i valori
sono `0` per impostazione predefinita (conserva tutto); la versione attiva e la versione 1 non vengono mai rimosse.

```toml
[library]
  ## Conserva solo le N versioni più recenti di ogni elemento.
  keep_versions = 20
  ## Rimuovi le versioni più vecchie di N giorni.
  keep_versions_days = 365
```

### Eliminare e ripristinare {#delete-and-undelete}

L’eliminazione di un elemento lo nasconde ma ne conserva la cronologia. Seleziona **Mostra eliminati** nella pagina
Libreria di script per vedere gli elementi eliminati e **Ripristina** per recuperarne uno. Un elemento eseguito da una
[pianificazione](/docs/automation/schedules/) non può essere eliminato; l’editor elenca queste pianificazioni in
**Usato da**, così puoi prima modificarle o rimuoverle.

### Elementi predefiniti {#built-in-entries}

Procy fornisce alcuni elementi, contrassegnati come **Integrato**. Sono di sola lettura e vengono aggiornati a ogni
release di Procy (la cronologia mostra "Updated with Procy _version_"). Fai clic su **Duplica** per crearne una tua
copia modificabile.

| Elemento | Cosa fa | Linux | Windows |
| --- | --- | --- | --- |
| **Client update** | Aggiorna il client all’ultima versione stabile, se più recente; ripristina la precedente se non si riconnette. | sh, sudo | PowerShell |
| **OS updates** | Installa tutti gli aggiornamenti del sistema operativo in sospeso e, se necessario, riavvia l’host. | sh, sudo, 30 min | PowerShell, 60 min |
| **Restart** | Riavvia l’host 1 minuto dopo aver riportato il risultato; si rifiuta su un host su cui gira il server Procy. | sh, sudo | PowerShell |
| **Switch server** | Fa puntare il client agli indirizzi di connessione del server; ripristina la configurazione precedente se non si riconnette. | sh, sudo | PowerShell |

**OS updates** su Linux funziona con apt (Debian, Ubuntu, Proxmox VE), dnf o yum (famiglia RHEL) e zypper (SUSE).
Attende fino a 10 minuti gli aggiornamenti automatici già in corso, rispetta i pacchetti bloccati (hold) e mantiene i
file di configurazione locali. Un `apt-get update` che tiene il lock degli elenchi dei pacchetti da più di un’ora viene
considerato bloccato e viene fermato. Quando il mirror non ha più alcuni pacchetti (404, frequente quando una release
del sistema operativo non è più supportata), l’esecuzione aggiorna gli elenchi dei pacchetti, riprova una volta e poi
fallisce indicando questo motivo: aggiorna il sistema operativo. Quando gli elenchi dei pacchetti non possono essere
aggiornati a causa di un problema di rete o del server, l’esecuzione attende da 30 a 90 secondi e riprova, fino a 3
volte in tutto. Poi fallisce oppure, se apt è riuscito ad aggiornare almeno alcuni elenchi, installa ciò che questi
offrono e lo indica nel risultato. Un host su cui gira il server Procy non viene mai riavviato automaticamente. Il
risultato viene scritto in `/var/lib/procy-os-updates/last.json` sul dispositivo. Su Windows, anche la ricerca e il
download degli aggiornamenti vengono tentati fino a 3 volte dopo un errore di rete o del server. L’installazione non
viene mai ripetuta dopo un errore di questo tipo, su nessun sistema. Al termine dell’esecuzione il server chiede al
dispositivo di riportare di nuovo lo stato degli aggiornamenti del sistema operativo, così l’elenco dei dispositivi
mostra il risultato senza attendere il controllo successivo del client.

**Client update** e **Switch server** scaricano prima lo script di aggiornamento del client. Se la connessione non
riesce o il server risponde con un errore temporaneo, riprovano per un massimo di 75 secondi, con pause casuali
crescenti; l’output lo segnala. Lo script di aggiornamento fa lo stesso per il pacchetto del client (vedi
[Aggiornare i client](/docs/devices/client-pairing/#updating-clients)).

**Restart** pianifica il riavvio dopo 1 minuto, così l’esecuzione riporta prima il risultato. Eseguilo sui dispositivi
che mostrano **Riavvio in sospeso**: nella pagina Dispositivi filtra per **Riavvio in sospeso**, selezionali e fai clic
su **Riavvia**. Un host su cui gira il server Procy non viene riavviato; duplica l’elemento e imposta `FORCE=yes`
(Linux) o `$Force = $true` (Windows) se è davvero ciò che vuoi. Su Linux il risultato viene scritto in
`/var/lib/procy-restart/last.json`.

Gli elementi predefiniti vengono eseguiti come script e usano sudo su Linux, quindi il dispositivo ha bisogno di
**Abilita script e comandi remoti** e di **Concedi i diritti sudo a script e comandi remoti** (opzioni dell’installer
`-x` e `-s`).

**Self-hosted:** **Client update** e **Switch server** scaricano lo script di aggiornamento del client dal servizio di
associazione integrato del tuo server, quindi `[pairing] enabled` deve essere attivo e il server ha bisogno del suo
indirizzo pubblico (`[pairing] url`, o in alternativa `[api] base_url`). Senza, l’esecuzione viene rifiutata con
"enable [pairing] and set its url (or api.base_url)". **Switch server** imposta gli indirizzi elencati in
`[server] url`. Vedi [associazione dei client](/docs/devices/client-pairing/).

### Eseguire un elemento {#run-an-entry}

* Pagina **Esegui** o scheda **Comandi → Esegui** di un dispositivo: scegli **Elemento della libreria**, scegli l’elemento e le
  destinazioni e fai clic su **Esegui**. La pagina mostra la versione attiva, i sistemi operativi alla voce
  **Implementato per** e come si suddividono le destinazioni, per esempio "3 Linux, 1 Windows, 1 macOS saltato".
  L’output arriva in tempo reale, come per il codice scritto a mano.
* **Inserisci dalla libreria** nell’editor del codice copia invece un’implementazione nell’editor, per modificarla
  prima dell’esecuzione. Modificare la copia non modifica l’elemento.
* **Pianificazioni**: una pianificazione può eseguire un elemento; ogni esecuzione usa la versione attiva
  dell’elemento in quel momento. Vedi [pianificazioni](/docs/automation/schedules/).

Ogni job registra l’elemento, la versione e l’implementazione del sistema operativo che è stata eseguita.

### Elementi della libreria tramite l’API {#library-entries-through-the-api}

Gli esempi usano un [token API](/docs/api-and-cli/api-authentication/) e Procy in hosting:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Creare un elemento:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/library/entries" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Disk usage",
    "description": "Shows free space",
    "tags": ["diagnostics"],
    "implementations": {
      "linux":   {"kind": "command", "code": "/usr/bin/df -h", "interpreter": "",
                  "is_sudo": false, "cwd": "", "timeout_sec": 60},
      "windows": {"kind": "script", "code": "Get-PSDrive -PSProvider FileSystem", "interpreter": "powershell",
                  "is_sudo": false, "cwd": "", "timeout_sec": 60}
    }
  }' | jq
```

Le chiavi dei sistemi operativi sono `linux`, `windows` e `darwin` (macOS). `kind` vale `auto`, `command` o `script`.

Eseguirlo. Il corpo accetta le stesse destinazioni e opzioni dei
[comandi su più dispositivi](/docs/automation/command-execution/#several-devices) (`client_ids`, `group_ids`, `tags`,
`execute_concurrently`, `abort_on_error`) e restituisce un multi-job:

```shell
ENTRY_ID=4943d682-7874-4f7a-999c-b4ff5493fc3f
curl -s -u "$CREDS" -X POST "$PROCY/library/entries/$ENTRY_ID/run" \
  -H 'Content-Type: application/json' \
  --data-raw '{"group_ids": ["web-servers"], "execute_concurrently": true}' | jq
```

| Metodo e percorso | Cosa fa |
| --- | --- |
| `GET /library/entries` | Elenca gli elementi. Filtri `filter[name]`, `filter[tags]`, `filter[os]`, `filter[builtin]`, `filter[deleted]=true`; `sort`; paginazione. |
| `POST /library/entries` | Crea un elemento (versione 1). |
| `GET /library/entries/{id}` | Un elemento con le sue implementazioni. |
| `PUT /library/entries/{id}` | Salva una nuova versione: l’intero elemento più `base_version`; `409 Conflict` se quella non è la versione attiva. `message` facoltativo. |
| `DELETE /library/entries/{id}` | Elimina. `409` con le pianificazioni che lo usano, se ce ne sono. |
| `POST /library/entries/{id}/undelete` | Ripristina un elemento eliminato. |
| `GET /library/entries/{id}/used-by` | Le pianificazioni che eseguono l’elemento. |
| `GET /library/entries/{id}/versions` | Le versioni (metadati). |
| `GET /library/entries/{id}/versions/{n}` | Il contenuto di una versione. |
| `POST /library/entries/{id}/versions/{n}/restore` | Ripristina la versione `n` come nuova versione (invia `base_version`). |
| `POST /library/entries/{id}/run` | Esegue sui dispositivi. |

I vecchi endpoint `/library/scripts` e `/library/commands` funzionano ancora, come viste degli elementi con
un’implementazione principale, ma sono deprecati. Usa `/library/entries` per i nuovi script.

## Come vengono eseguiti gli script su un dispositivo {#how-scripts-run-on-a-device}

Il codice viene eseguito come **script** quando scegli Script, oppure quando auto rileva più righe o una riga `#!`. Il
dispositivo:

1. scrive lo script in un file temporaneo con un nome casuale in `{data_dir}/scripts` (su Linux di solito
   `/var/lib/rport/scripts`),
2. lo esegue con l’interprete, per esempio `sh /var/lib/rport/scripts/f68a779d-....sh`, oppure
   `powershell -executionpolicy bypass -file C:\...\f68a779d-....ps1` su Windows,
3. elimina il file, che lo script sia riuscito o no.

### Esecuzione degli script {#scripts-execution}

Gli script richiedono che nel `rport.conf` del dispositivo siano abilitati sia i comandi remoti sia gli script remoti.
L’opzione dell’installer **Abilita script e comandi remoti** (`-x`) li attiva entrambi.

```toml
[remote-commands]
  enabled = true

[remote-scripts]
  enabled = true
```

Gli script non vengono verificati rispetto all’elenco dei comandi consentiti (vedi
[proteggere il tuo ambiente](/docs/automation/command-execution/#securing-your-environment)), quindi disattiva
`[remote-scripts]` su un dispositivo che deve eseguire solo comandi consentiti.

### Personalizzare un interprete {#customizing-an-interpreter}

L’interprete predefinito è `/bin/sh` su Linux e macOS (oppure l’interprete indicato nella riga `#!` dello script) e
`cmd` su Windows. Altri valori:

* `powershell` su Windows.
* `tacoscript` su Linux e Windows (vedi [sotto](#tacoscript)).
* Un percorso assoluto di un interprete a tua scelta, per esempio `/usr/local/bin/zsh` o
  `C:\Program Files\PowerShell\7\pwsh.exe`. Su Linux e macOS deve accettare `-c`. Su Windows, se il percorso contiene
  "powershell" (in maiuscolo o minuscolo), viene aggiunto automaticamente `-Noninteractive -executionpolicy bypass -File`.
* Un **alias** definito sul dispositivo, nella sezione `[interpreter-aliases]` di `rport.conf`. L’alias può anche
  impostare la codifica di input e di output:

  ```toml
  [interpreter-aliases]
    pwsh7 = 'C:\Program Files\PowerShell\7\pwsh.exe'
    pwsh7enc = ['C:\Program Files\PowerShell\7\pwsh.exe', 'windows-1252', 'cp437']
    bash = 'C:\Program Files\Git\bin\bash.exe'
  ```

  Poi invia `pwsh7` come interprete.

### Eseguire uno script tramite l’API {#run-a-script-through-the-api}

Invia lo script codificato in base64. Su un dispositivo:

```shell
CLIENT_ID=my-client
curl -s -u "$CREDS" -X POST "$PROCY/clients/$CLIENT_ID/scripts" \
  -H 'Content-Type: application/json' \
  --data-raw "{
    \"script\": \"$(base64 -w0 ./check.sh)\",
    \"interpreter\": \"/bin/bash\",
    \"cwd\": \"/tmp\",
    \"is_sudo\": false,
    \"timeout_sec\": 60
  }" | jq
```

La risposta contiene l’ID del job; recupera il risultato con `GET /clients/{client_id}/commands/{job_id}`, come per i
[comandi](/docs/automation/command-execution/#one-device).

Su più dispositivi, `POST /scripts` accetta gli stessi campi più `client_ids`, `group_ids` o `tags`,
`execute_concurrently` e `abort_on_error`, e restituisce un multi-job (`GET /commands/{job_id}`). Per l’output in
tempo reale, usa l’endpoint WebSocket `/api/v1/ws/scripts`.

Per impostazione predefinita le richieste API sono limitate a 10 KB (`[api] max_request_bytes` sui server
self-hosted). Per uno script più lungo, salvalo come elemento della libreria ed esegui l’elemento: quella richiesta
resta piccola, per quanto lungo sia lo script.

### Tacoscript {#tacoscript}

[Tacoscript](https://github.com/openrport/tacoscript) esegue script in un formato simile agli stati di SaltStack su
Linux e Windows, senza bisogno di altri strumenti: condizioni su codici di uscita, file e caratteristiche dell’host,
installazione di pacchetti, creazione di file, dipendenze tra attività e variabili. Installalo sul dispositivo
(opzione dell’installer **Installa Tacoscript insieme al client Procy**, `-i`) e usa `tacoscript` come interprete:

```yaml
# Stampa la data corrente.
date command:
  cmd.run:
    - names:
      - date
```
