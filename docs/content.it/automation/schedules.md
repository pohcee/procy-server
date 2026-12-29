---
title: "Pianificazioni: eseguire comandi e script a orari fissi"
weight: 30
slug: schedules
source_hash: 64fabf3bf4ae79bd54c0a328a3d9c01300f688b5cd5ad606981e41762b824635
---
{{< toc >}}

Una pianificazione esegue un comando, uno script o un [elemento della libreria](/docs/automation/scripts/#library-entries)
su un insieme di dispositivi a orari fissi, indicati con un’espressione cron. Può anche eseguire un
[backup](/docs/devices/backups/). Usala per lavori ricorrenti come gli aggiornamenti del sistema operativo, gli
aggiornamenti del client o le pulizie. Questa pagina vale per Procy in hosting e per i server self-hosted.

Un’esecuzione pianificata funziona come un’esecuzione dalla pagina Esegui: sui dispositivi devono essere abilitati i
comandi remoti (e, per gli script, gli script remoti), vedi
[eseguire comandi](/docs/automation/command-execution/#before-you-start). Il tuo gruppo di utenti ha bisogno
dell’autorizzazione **scheduler** (vedi [autorizzazioni](/docs/hosted/permissions-model/)).

## Creare una pianificazione {#create-a-schedule}

Apri **Comandi → Pianificazioni** nel menu e fai clic su **Nuova pianificazione**.

1. **Nome della pianificazione**, per esempio "Pulizia notturna".
2. **Espressione cron**: quando eseguire, vedi [espressioni cron](#cron-expressions).
3. **Destinazioni**: **Dispositivi**, **Gruppi** o **Tag**, come nella pagina Esegui. Gruppi e tag vengono risolti a
   ogni esecuzione, quindi sono inclusi anche i dispositivi aggiunti a un gruppo in seguito.
4. **Cosa eseguire**:
   * **Codice**: scrivi un comando o uno script (oppure usa **Inserisci dalla libreria** per partire da un elemento) e
     imposta **Interprete**, **Directory di lavoro**, **Timeout (secondi, 0 = predefinito del server)** e sudo. Con
     **Esegui come** su auto, un singolo comando con percorso completo (come `/usr/bin/uptime`) viene eseguito come
     comando, tutto il resto come script.
   * **Elemento della libreria**: scegli un elemento. Il modulo mostra la sua **Versione attiva** e, alla voce
     **Implementato per**, i sistemi operativi supportati. Ogni esecuzione usa la versione attiva dell’elemento in quel momento e ogni
     dispositivo esegue l’implementazione per il proprio sistema operativo; l’elemento stabilisce interprete,
     directory di lavoro, timeout e sudo.
   * **Backup**: scegli un backup, o il backup di un profilo dei dispositivi per tutti i dispositivi del profilo. Il
     backup dice cosa si copia e da quale dispositivo, quindi non ci sono destinazioni. Solo gli amministratori creano
     o modificano queste pianificazioni.
5. Opzioni:
   * **Un dispositivo alla volta**: esegue sui dispositivi uno dopo l’altro invece che su tutti contemporaneamente.
   * **Interrompi in caso di errore**: con un dispositivo alla volta, si ferma al primo dispositivo che non riesce.
6. Salva.

Per pianificare del codice per un singolo dispositivo, scrivilo nella scheda **Comandi → Esegui** del dispositivo e fai clic su
**Pianificazione**. La scheda **Comandi → Pianificazioni** di un dispositivo elenca le pianificazioni che lo hanno come
destinazione.

{{< hint type=tip >}}
Per mantenere aggiornata una flotta, pianifica gli elementi predefiniti **OS updates** e **Client update**. Ciascuno è
un unico elemento con un’implementazione per Linux e una per Windows, quindi una sola pianificazione li copre entrambi.
Per un rilascio graduale, crea una pianificazione per gruppo (per esempio prima un gruppo di test, il resto un giorno
dopo).
{{< /hint >}}

## Espressioni cron {#cron-expressions}

L’espressione ha cinque campi: minuto, ora, giorno del mese, mese e giorno della settimana.

| Espressione | Esegue |
| --- | --- |
| `*/15 * * * *` | ogni 15 minuti |
| `0 3 * * *` | ogni giorno alle 03:00 |
| `30 2 * * 0` | la domenica alle 02:30 |
| `0 6 1 * *` | il primo di ogni mese alle 06:00 |
| `@daily`, `@hourly`, `@weekly`, `@monthly` | all’inizio di ogni giorno, ora, settimana o mese |
| `@every 6h` | ogni 6 ore |

Gli orari sono nel fuso orario del server, a meno che l’espressione non ne indichi un altro (vedi
[fusi orari](#time-zones)). Procy in hosting usa UTC.

### Fusi orari {#time-zones}

Ogni pianificazione può usare un fuso orario tutto suo. Metti `CRON_TZ=` e il nome del fuso davanti all’espressione:

| Espressione | Esegue |
| --- | --- |
| `CRON_TZ=America/Chicago 30 4 * * 2,4,6` | il martedì, il giovedì e il sabato alle 04:30, ora di Chicago |
| `CRON_TZ=Europe/Berlin 0 3 * * *` | ogni giorno alle 03:00, ora di Berlino |

Usa un nome del [database dei fusi orari](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones), come
`America/Chicago`. Gli orari seguono l’ora legale di quel fuso. Funziona anche `TZ=`. Un fuso sconosciuto viene
rifiutato al salvataggio. In un cluster, ogni esecuzione parte una sola volta.

Una pianificazione non avvia una nuova esecuzione finché quella precedente è ancora in corso; quell’esecuzione viene
saltata. Per un elemento della libreria, "ancora in corso" si valuta in base al timeout più lungo tra le
implementazioni dell’elemento.

## Seguire i risultati {#watch-the-results}

La pagina Pianificazioni mostra l’ultima esecuzione di ogni pianificazione: **Riuscito**, **Parzialmente non
riuscito**, **Non riuscito**, **In esecuzione**, **Saltato** o **Nessun dispositivo**, con il numero di dispositivi
riusciti. Fai clic sull’icona della cronologia per la **Cronologia esecuzioni**: tutte le esecuzioni, a partire dalla
più recente; aprine una per vedere il risultato e l’output di ogni dispositivo. Le esecuzioni pianificate compaiono
anche nella cronologia delle esecuzioni della pagina Esegui, contrassegnate come pianificate, con un link alla
pianificazione.

Se un elemento della libreria eseguito da una pianificazione non ha un’implementazione per nessuna delle sue
destinazioni, l’esecuzione viene registrata come non riuscita; non viene mai saltata in silenzio. Un elemento non può
essere eliminato finché una pianificazione lo esegue.

## Pianificazioni tramite l’API {#schedules-through-the-api}

Gli esempi usano un [token API](/docs/api-and-cli/api-authentication/) e Procy in hosting:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Eseguire un elemento della libreria ogni domenica alle 02:30 su due gruppi:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/schedules" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Weekly OS updates",
    "schedule": "30 2 * * 0",
    "type": "library",
    "library_entry_id": "4943d682-7874-4f7a-999c-b4ff5493fc3f",
    "group_ids": ["linux-servers", "windows-servers"],
    "execute_concurrently": true,
    "abort_on_error": false
  }' | jq
```

Campi:

`name`, `schedule` (obbligatori)
: Il nome e l’espressione cron.

`type` (obbligatorio)
: `command`, `script`, `library` o `backup`.

`command`, `script`, `library_entry_id`
: Cosa eseguire, in base al tipo. `script` è codificato in base64.

`backup_id`, `profile_backup_id`
: Per `backup`: un backup, o il backup di un profilo dei dispositivi su tutti i dispositivi del profilo. Esattamente uno
  dei due. Una pianificazione di backup non ha destinazioni. Ogni esecuzione è un multi-job con un job per dispositivo.

`client_ids`, `group_ids`, `tags`
: Le destinazioni, come per i [comandi su più dispositivi](/docs/automation/command-execution/#several-devices).

`interpreter`, `cwd`, `is_sudo`, `timeout_sec`
: Solo per `command` e `script`; un elemento della libreria porta i propri.

`execute_concurrently`, `abort_on_error`
: Come per i comandi su più dispositivi.

`overlaps`
: `true` permette a una nuova esecuzione di partire mentre la precedente è ancora in corso. Predefinito `false`.

`GET /schedules` elenca le pianificazioni (con `filter[...]` e `sort`); `GET`, `PUT` e `DELETE /schedules/{id}` ne
leggono, sostituiscono ed eliminano una. Le esecuzioni di una pianificazione sono multi-job:
`GET /commands?filter[schedule_id]=<id>&sort=-started_at`.

## Spostare le pianificazioni su un altro server {#moving-schedules-to-another-server}

**Solo self-hosted.** Quando sposti un server standalone su Postgres con `rportd import`, le pianificazioni vengono
spostate con lui. Ogni tenant ha le proprie copie degli elementi predefiniti, con ID propri, quindi l’importazione fa
puntare le pianificazioni che eseguono un elemento predefinito (come **OS updates**) alla copia del tenant; i tuoi
elementi mantengono i loro ID. Vedi
[spostare un server standalone su Postgres](/docs/self-hosting/postgres/#move-a-standalone-server-to-postgres).
