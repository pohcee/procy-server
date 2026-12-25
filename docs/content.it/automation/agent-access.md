---
title: "Agenti IA (MCP): accesso controllato ai dispositivi"
weight: 60
slug: agent-access
source_hash: c7f57b3faeeee7e9a34164796f24886d95126b564c773080500ac3b574394ebf
---
{{< toc >}}

L’accesso degli agenti IA permette a un agente di intelligenza artificiale, come Claude, un assistente nel tuo editor o
un tuo agente, di fare alcune cose scelte sui tuoi dispositivi e nient’altro. Un amministratore pubblica degli
**strumenti** con un nome; l’agente si connette all’endpoint [MCP](https://modelcontextprotocol.io) del server con un
token e vede e usa esattamente gli strumenti pubblicati per lui. Ogni chiamata finisce nel registro di audit, le
chiamate rischiose attendono l’approvazione di una persona e un unico interruttore ferma tutti gli agenti in una volta.

È disattivato finché un amministratore non lo attiva, e nulla è disponibile per un agente finché non viene pubblicato
per lui.

## Come si combinano gli elementi {#how-it-fits-together}

- Un **agente** è l’identità propria di un agente IA, con i propri token e limiti. Non è un utente: non ha password né
  i diritti di un utente, e non può accedere all’interfaccia web né usare l’API. Nelle richieste di accesso e nelle
  cronologie dei job compare come `agent:<name>/<id>` (nessun nome di accesso può iniziare con `agent:`).
- Uno **strumento** è una cosa che un agente può fare, su dispositivi che scegli uno per uno:
  - uno **script** della libreria, nella versione che scegli, con i **parametri** che dichiari (tipo, lunghezza,
    pattern, valori consentiti), oppure
  - **richieste HTTP** verso un servizio raggiunto attraverso i dispositivi (per esempio un’API web locale su
    `127.0.0.1:8080`), limitate ai metodi e ai prefissi di percorso che scegli, con header i cui valori provengono dalla
    cassaforte.
- Una **chiamata** è un singolo uso di uno strumento da parte di un agente. Le chiamate sono elencate in
  **Agenti IA → Attività** e nel registro di audit.

Gli agenti non vedono mai dispositivi, strumenti o qualsiasi altra cosa che non sia stata pubblicata per loro, nemmeno i
nomi.

## Attivarlo {#turn-it-on}

Gli amministratori aprono **Impostazioni → Agenti IA**:

1. Attiva l’**accesso degli agenti** per l’organizzazione.
2. In **Agenti**, crea un agente, per esempio `triage`. I suoi limiti predefiniti sono 30 chiamate al minuto e 2
   contemporanee.
3. Crea un **token** per l’agente e copialo: viene mostrato una sola volta. Se puoi, assegnagli una data di scadenza.
4. In **Strumenti**, pubblica uno strumento per l’agente (vedi sotto).
5. In **Connetti**, copia la configurazione per il client dell’agente.

## Pubblicare uno script {#publish-a-script}

Scegli un elemento della libreria, la versione da eseguire, i dispositivi e gli agenti. Lo strumento esegue esattamente
quella versione: modificare l’elemento in seguito non cambia nulla finché un amministratore non pubblica di nuovo lo
strumento con la nuova versione (l’editor lo propone). Se l’elemento o la versione vengono eliminati, lo strumento
smette di funzionare invece di eseguire qualcos’altro.

Dichiara i parametri dello script. Ogni valore arriva allo script come variabile chiamata `PROCY_PARAM_<NAME>`,
impostata all’inizio dello script e racchiusa tra virgolette secondo la sua shell:

| Dispositivo | Script | Variabile |
| --- | --- | --- |
| Linux, macOS | `sh`, `bash`, `dash`, `zsh`, `ksh` (anche un interprete vuoto con una riga `#!` di questo tipo) | `$PROCY_PARAM_SERVICE` |
| Windows | PowerShell | `$PROCY_PARAM_SERVICE` |
| Windows | `cmd` | `%PROCY_PARAM_SERVICE%` |

```sh
#!/bin/sh
# riavvia un servizio indicato dall’agente (un parametro "service", pattern [a-z0-9-]+)
systemctl restart "$PROCY_PARAM_SERVICE"
```

Prima che venga eseguito qualsiasi cosa, Procy verifica ogni valore rispetto alla sua dichiarazione e rifiuta i valori
che una shell potrebbe interpretare come codice: interruzioni di riga e caratteri di controllo ovunque, caratteri non
ASCII per PowerShell e, per `cmd`, tutto ciò che non è lettera, cifra, spazio o `_ . , : @ + = / \ -`. Uno script il cui
interprete Procy non sa gestire con le virgolette (per esempio Python) può essere pubblicato solo senza parametri. In
ogni caso, scrivi script che usino le variabili come dati: mettile tra virgolette e non passarle a `eval`,
`Invoke-Expression` o a un’altra shell. Le virgolette non impediscono che un valore venga interpretato come opzione o
come percorso dal comando che lo riceve: un valore che inizia con `-` (`--force`) è un’opzione per la maggior parte dei
comandi, e `..` o `\` (consentiti per `cmd`) possono uscire da una cartella. Assegna ai parametri un pattern che rifiuti
ciò che lo script non si aspetta, per esempio `[a-z0-9][a-z0-9-]*`, e metti `--` prima dei valori nelle righe di
comando che lo accettano.

L’editor dello strumento segnala quando la versione scelta viene eseguita come root (o come amministratore): in tal
caso una chiamata di un agente può fare tutto ciò che lo script fa con quei diritti.

Non usare mai i parametri per i segreti: li invia un agente, e lo script che Procy invia al dispositivo li imposta
all’inizio, quindi il valore si trova nel comando del job, che il server conserva nella cronologia dei job del
dispositivo (i membri che possono eseguire comandi possono leggerla) e che il dispositivo mostra nell’elenco dei
processi durante l’esecuzione. Contrassegna un parametro come **riservato** per tenerne il valore fuori dal registro di
audit, dall’elenco delle attività di Procy e da ciò che viene mostrato agli approvatori; la cronologia dei job lo
contiene comunque.

## Pubblicare richieste HTTP {#publish-http-requests}

Indica host e porta del servizio così come li vede il dispositivo (`127.0.0.1` per impostazione predefinita), se usa
HTTPS o no, i **metodi** (`GET` e `HEAD`, a meno che tu non ne aggiunga altri) e i **prefissi di percorso** che un
agente può usare, per esempio `/api/v1/status/`. Procy rifiuta i percorsi che escono dai prefissi, anche tramite `..`,
caratteri codificati o un secondo host, e non segue mai un redirect, così un servizio non può dirottare altrove la
richiesta dell’agente.

Gli header provenienti dalla cassaforte (per esempio `Authorization: Bearer <value>`) vengono aggiunti dal server. Un
agente non ne vede mai i valori: Procy li rimuove da ciò che risponde il servizio, anche quando sono codificati. Un
valore deve avere almeno 6 caratteri; Procy lo legge con il gruppo della cassaforte che aveva quando lo strumento è
stato pubblicato, quindi spostare il valore in un altro gruppo blocca lo strumento.

Le risposte vengono troncate a 64 KiB, a meno che tu non scelga di più (fino a 1 MiB), e una richiesta ha a
disposizione 30 secondi, a meno che tu non scelga fino a 120.

## Approvazioni {#approvals}

Ogni strumento indica quali chiamate richiedono l’approvazione di una persona:

- **Ogni chiamata**, il valore predefinito per gli script.
- **Scritture**, il valore predefinito per gli strumenti HTTP: i metodi diversi da `GET` e `HEAD`.
- **Mai**: solo per script e richieste che non possono fare danni.

La richiesta in Procy mostra all’approvatore l’agente, lo strumento, cosa verrebbe eseguito e ogni argomento per intero:
per uno script, il valore di ogni parametro; per una richiesta HTTP, il metodo, il percorso completo e il corpo esatto.
I caratteri di controllo e i caratteri di formattazione invisibili vengono scritti per esteso (`<U+202E>`), un `<U+`
inviato dall’agente viene scritto `<U+003C>U+` perché non possa spacciarsi per uno di essi, e i caratteri non ASCII
vengono evidenziati, così un approvatore legge ciò che verrebbe inviato. Gli unici valori non mostrati sono quelli dei
parametri riservati: l’approvatore vede che l’agente ne ha scelto uno e quanti caratteri ha. L’email agli approvatori
nomina solo l’agente e il dispositivo e rimanda alla richiesta in Procy: non contiene nulla di ciò che la chiamata
invia.

Una chiamata che richiede approvazione invia al massimo 16 KB in tutto (i suoi argomenti, il percorso e il corpo, così
come vengono mostrati all’approvatore), altrimenti viene rifiutata con il motivo: a parte i valori riservati, Procy non
chiede mai a una persona di approvare ciò che non può mostrare per intero. La richiesta di un agente può essere
approvata solo nella sua pagina, sotto i suoi dettagli: l’elenco delle richieste offre **Esamina** per essa, non
**Approva**, e il server rifiuta un’approvazione che non arrivi con i dettagli mostrati dalla pagina (a una pagina più
vecchia viene chiesto di ricaricarsi). Procy dimentica i dettagli una volta eseguita la chiamata, oppure quando la
richiesta è stata negata, annullata o è scaduta (entro un minuto circa), e al più tardi dopo un giorno.

Una chiamata che richiede approvazione non viene eseguita. Procy crea una
[richiesta di accesso](/docs/remote-access/access-requests/) che nomina l’agente, lo strumento e gli argomenti (quelli
riservati nascosti) e risponde all’agente che la chiamata è in attesa di approvazione, con un `call_id`. Una volta che
una persona approva, l’agente chiama di nuovo lo strumento con esattamente gli stessi argomenti e la chiamata viene
eseguita una sola volta: l’approvazione termina dopo quella chiamata. Un’altra chiamata, o lo stesso strumento con
argomenti diversi, richiede una propria approvazione. L’agente può chiedere allo strumento integrato
`procy_call_status` se è stata presa una decisione sulla sua chiamata.

Su un dispositivo di un gruppo di client che richiede richieste di accesso approvate, un agente ha bisogno di
un’approvazione anche prima delle chiamate che non ne richiedono una propria: chiede un’ora sul dispositivo (o sul
servizio), oppure l’approvazione più lunga del gruppo se è più breve, e le sue chiamate vengono eseguite fino alla fine
dell’approvazione. Conta solo una richiesta di tempo di questo tipo: un’approvazione per una chiamata permette a quella
chiamata di essere eseguita una volta e nient’altro, anche mentre è valida. Modificare o eliminare uno strumento
termina le approvazioni delle sue chiamate e annulla quelle in attesa.

Chi approva è stabilito dalle impostazioni delle richieste di accesso dei gruppi di client; sui dispositivi che non le
hanno, decidono gli amministratori. Solo una persona che ha effettuato l’accesso all’interfaccia web può approvare.

Un agente non può usare un dispositivo di un gruppo di client che consente solo approvazioni di sessioni registrate (un
[terminale registrato](/docs/remote-access/access-requests/#recorded-terminal-only), un
[desktop remoto registrato](/docs/remote-access/access-requests/#recorded-remote-desktop-only) o entrambi): lì non può
fare richieste, e un’approvazione ottenuta prima dell’attivazione dell’impostazione non permette più l’esecuzione di
una chiamata.

Le approvazioni di un agente terminano, e le sue richieste in attesa vengono annullate, quando l’agente viene
disattivato o eliminato, quando viene eliminato il suo ultimo token e quando l’accesso degli agenti viene disattivato;
viene annullata anche una richiesta che l’agente stava creando nel frattempo. Un agente fa richieste come
`agent:<name>/<id>`, quindi un agente creato in seguito con lo stesso nome non eredita nessuna delle approvazioni di
quello vecchio. Un agente può avere al massimo 10 richieste in attesa e farne 100 al giorno; oltre questi limiti, le
chiamate che richiedono un’approvazione vengono rifiutate, con il motivo, per un certo tempo.

## Connettere un agente {#connect-an-agent}

L’endpoint è `https://<your server>/api/v1/mcp` (mostrato in **Agenti IA → Connetti**). Gli agenti inviano il loro
token come `Authorization: Bearer <token>`.

Con **Claude Code**:

```sh
claude mcp add --transport http procy https://procy.example.com/api/v1/mcp \
  --header "Authorization: Bearer <token>"
```

**Claude** (web, desktop): in **Settings → Connectors** aggiungi un connettore personalizzato con l’endpoint come URL e,
nelle sue impostazioni avanzate, aggiungi l’header `Authorization` con il valore `Bearer <token>`.

**VS Code** (`.vscode/mcp.json`; VS Code chiede il token una volta e lo conserva):

```json
{
  "inputs": [{ "type": "promptString", "id": "procy-token", "description": "Procy agent token", "password": true }],
  "servers": {
    "procy": {
      "type": "http",
      "url": "https://procy.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer ${input:procy-token}" }
    }
  }
}
```

**Cursor** (`~/.cursor/mcp.json`):

```json
{
  "mcpServers": {
    "procy": {
      "url": "https://procy.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer <token>" }
    }
  }
}
```

Funzionano anche altri client che parlano MCP su Streamable HTTP: l’endpoint supporta la versione del protocollo
`2026-07-28` e le precedenti, da `2025-03-26` a `2025-11-25`.

## Fermare gli agenti {#stop-agents}

- **Ferma tutti gli agenti**: disattiva l’accesso degli agenti in **Impostazioni → Agenti IA**. Ogni nodo rifiuta
  subito le nuove chiamate e le chiamate in corso vengono fermate entro pochi secondi.
- Disattiva o elimina un agente, oppure elimina il suo token: lo stesso effetto, per quell’agente.
- Ritira la pubblicazione di uno strumento, o modificalo: le sue chiamate in corso vengono fermate.

Un agente può inviare 300 richieste al minuto, contate su tutti i nodi, comprese quelle rifiutate; oltre questo limite
l’endpoint risponde `429` fino al minuto successivo (ogni nodo se lo ricorda, quindi non conta quelle richieste). Un
accesso non riuscito (un token errato) non viene conteggiato a carico di un indirizzo: i token degli agenti contengono
un segreto a 256 bit che non si può indovinare, e bloccare un indirizzo escluderebbe tutti gli agenti dietro di esso.

Uno script già avviato su un dispositivo continua a girare lì finché non termina o non raggiunge il suo limite di tempo:
Procy smette di attenderlo e registra la chiamata come annullata, ma non può fermarlo sul dispositivo.

## Cosa viene registrato {#what-is-recorded}

Ogni chiamata compare nel registro di audit (applicazione `agent.tool`) con l’agente (`agent:<name>/<id>`), lo strumento e
la sua versione, il dispositivo, gli argomenti (quelli riservati come `[redacted]`, quelli lunghi troncati; per HTTP, il
metodo, il percorso e un hash del corpo) e l’esito. Un rifiuto viene registrato una volta; lo stesso tipo di rifiuto
ripetuto, dello stesso strumento sullo stesso dispositivo, viene conteggiato, qualunque cosa abbia inviato l’agente, e
il conteggio viene registrato circa un minuto dopo. Il testo scelto da un agente (un nome, un valore) viene troncato a
64 caratteri ovunque Procy lo ripeta, nelle sue risposte, nel log del server e nel registro di audit.
Un’organizzazione in sola lettura, o che ha superato il suo limite di trasferimento, rifiuta anche gli agenti, ma solo
dopo aver verificato il loro token. Le modifiche ad agenti, token, strumenti e all’interruttore vengono registrate con
l’amministratore che le ha fatte; quando a farle è un operatore della piattaforma, anche gli amministratori
dell’organizzazione vengono avvisati per email, come per il token API di un account di servizio. Ciò che un agente ha
ricevuto in risposta viene conservato per un giorno, così che `procy_call_status` possa rispondere, e poi dimenticato;
le chiamate stesse vengono conservate per 90 giorni (il registro di audit mantiene una propria registrazione). Le
versioni della libreria eseguite da uno strumento vengono conservate quando le versioni vecchie vengono eliminate.

## Il rischio che resta {#the-risk-that-remains}

Tratta un agente come un utente che può essere manovrato da chiunque riesca a mettergli del testo davanti: una pagina
web, un’email, un ticket o l’output di un dispositivo. Procy limita ciò che può fare; non può fargli fare la cosa
giusta.

- **L’output non è attendibile.** Procy contrassegna ciò che un dispositivo o un servizio ha risposto come dati non
  attendibili, tra marcatori che il dispositivo non può falsificare, e lo dice all’agente, ma se un client e il suo
  modello ne tengano conto dipende da loro.
- **Gli strumenti sono sicuri quanto li rendi tu.** Uno script che esegue ciò che riceve, o un endpoint di un servizio
  che modifica qualcosa tramite `GET`, dà quel potere all’agente. Pubblica strumenti ristretti, mantieni l’approvazione
  **Ogni chiamata** per tutto ciò che modifica un dispositivo e assegna agli agenti il minor numero di dispositivi
  possibile.
- **Le approvazioni mostrano cosa viene eseguito, non cosa significa.** Leggi gli argomenti, e il corpo, prima di
  approvare.
- **I token sono chiavi.** Chiunque abbia il token di un agente è quell’agente. Assegna una scadenza ai token,
  conservali nell’archivio dei segreti del client ed eliminali quando hai finito.
- **Segreti dentro altre codifiche.** Procy rimuove un valore della cassaforte dalle risposte nelle codifiche che
  conosce (testo semplice, URL, Base64, JSON); un servizio che lo restituisce trasformato in qualche altro modo, o come
  parte di un valore codificato più grande, potrebbe comunque mostrarlo.
- **I nomi dei dispositivi arrivano all’agente.** Uno strumento elenca i suoi dispositivi per nome (solo lettere, cifre,
  spazi e `. _ : -`; due dispositivi con lo stesso nome ricevono il loro id tra parentesi), quindi chi dà il nome a un
  dispositivo può mettere parole davanti all’agente. Una chiamata indica un dispositivo con un’etichetta esatta che un
  solo dispositivo possiede, altrimenti viene rifiutata.
- **I parametri sono visibili sul dispositivo e nella cronologia dei job**, compresi quelli riservati, a chiunque possa
  leggere i processi del dispositivo o possa eseguire comandi in Procy.
