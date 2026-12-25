---
title: "Inviare file ai dispositivi"
weight: 40
slug: file-reception
source_hash: f0d396d8264b48110e196f82c723ea1f35910e3c659eebc2ad81f051d3378071
---
{{< toc >}}

Copia un file dal tuo computer a uno o più dispositivi tramite il server Procy, per esempio per distribuire software o
file di configurazione. Funziona su Procy in hosting e sui server self-hosted.

{{< mermaid class="text-center">}}
flowchart TD
    1[Il tuo browser, procy-cli o curl]-->|caricamento tramite HTTPS|2[Server Procy]
    2-->|SFTP sulla connessione del dispositivo|3[Dispositivo]
    2-->|SFTP sulla connessione del dispositivo|4[Dispositivo]
    2-->|SFTP sulla connessione del dispositivo|5[Dispositivo]
{{< /mermaid >}}

Carichi il file una sola volta. Il server lo conserva in una cartella temporanea e lo comunica a ogni dispositivo sulla
connessione che il dispositivo già mantiene. Ogni dispositivo lo scarica con SFTP su quella connessione, ne verifica il
checksum MD5, imposta modalità e proprietario se richiesto e lo sposta nella destinazione. Il server poi elimina la sua
copia.

## Prima di iniziare {#before-you-start}

* Il dispositivo deve accettare file. Quando installi un client dall’interfaccia web, seleziona **Abilita il
  trasferimento di file** (opzione dell’installer `-r`). Per permettere al dispositivo di scrivere ovunque e di
  cambiare il proprietario dei file su Linux, seleziona anche **Abilita i diritti sudo per il trasferimento di file**
  (`-b`); vedi [dove possono andare i file](#where-files-may-go).
* Il tuo gruppo di utenti ha bisogno dell’autorizzazione **uploads** (vedi [autorizzazioni](/docs/hosted/permissions-model/)).
* Per impostazione predefinita i file sono limitati a 10 MB (`[api] max_filepush_size` sui server self-hosted). Su
  Procy in hosting i caricamenti rientrano nel trasferimento della tua organizzazione e i nuovi caricamenti vengono
  rifiutati al [limite massimo di trasferimento](/docs/hosted/billing-and-usage/#when-you-reach-the-transfer-allowance).

## Inviare un file dall’interfaccia web {#send-a-file-from-the-web-interface}

Apri la pagina del dispositivo, scheda **File**, **Carica un file**:

1. **File locale**: scegli il file.
2. **Percorso remoto**: la cartella e il nome del file sul dispositivo, per esempio `/tmp/test.txt` o
   `C:\Windows\temp\test.txt`.
3. Facoltativamente:
   * **Forza sovrascrittura**: sostituisce il file se esiste già. Senza questa opzione un file esistente non viene
     toccato.
   * **Sincronizza**: se il file esiste, lo sostituisce solo quando il contenuto è diverso e applica la modalità e il
     proprietario indicati sotto.
   * **Modalità (facoltativa)**, **Utente (facoltativo)**, **Gruppo (facoltativo)** (solo Unix): i permessi del file,
     per esempio `0644`, e il proprietario. Per impostazione predefinita il file appartiene all’utente e al gruppo con
     cui gira il client Procy.
4. Carica.

## Inviare un file tramite l’API {#send-a-file-through-the-api}

`POST /files` accetta un form multipart (non JSON). Il file va nella parte `upload`; le altre parti impostano
destinazioni e opzioni:

```shell
curl -s -u 'you@example.com:<api-token>' -X POST https://procy.sh/api/v1/files \
  -F 'upload=@./nginx.conf' \
  -F 'client_id=89C4AB76-D90A-555C-85BF-9F8770A3036F' \
  -F 'client_id=b4f795ef-718f-4f69-8f6f-b304b38a904f' \
  -F 'dest=/etc/nginx/nginx.conf' \
  -F 'sync=true' \
  -F 'mode=0644' \
  -F 'user=root' \
  -F 'group=root'
```

`upload` (obbligatorio)
: Il file.

`dest` (obbligatorio)
: Il percorso assoluto sul dispositivo, compreso il nome del file. I percorsi sotto `/proc/`, `/sys/`, `/dev/` e
  `/run/` vengono rifiutati.

`client_id`, `group_id`
: Un dispositivo o un [gruppo di client](/docs/devices/client-groups/) a cui inviare. Ripeti la parte per
  aggiungerne altri.

`tags`
: Invece degli ID, invia ai dispositivi in base ai tag, in JSON: `{"tags": ["linux"], "operator": "AND"}`.

`force`
: `true` sovrascrive un file esistente. Predefinito `false`: un file esistente viene saltato.

`sync`
: `true`: se il file esiste, lo sovrascrive solo quando i checksum MD5 sono diversi, e gli applica `mode`, `user` e
  `group`. Un file mancante viene creato come di consueto.

`mode` (solo Unix)
: La modalità del file in ottale, per esempio `0644`. Predefinito `0764`.

`user`, `group` (solo Unix)
: Il proprietario e il gruppo. Predefinito: l’utente con cui gira il client Procy e il suo gruppo.

Il server risponde appena ha ricevuto il file. Questo non significa che tutti i dispositivi lo abbiano già.

### Seguire i risultati {#follow-the-results}

Ogni dispositivo segnala la riuscita o l’errore. Per seguirli in tempo reale, apri il WebSocket `/api/v1/ws/uploads`;
consegna i messaggi di tutti i caricamenti che avvengono mentre è aperto, per esempio:

```json
{
  "client_id": "89C4AB76-D90A-555C-85BF-9F8770A3036F",
  "uuid": "482ae29e-d372-4d21-8cb4-58d75482b7e1",
  "filepath": "/etc/nginx/nginx.conf",
  "size": 17118,
  "message": "file successfully copied to destination",
  "status": "success"
}
```

`uuid` corrisponde all’ID restituito dalla richiesta di caricamento. Gli errori arrivano nella stessa forma con
`"status": "error"` e il motivo in `message`. Il server non conserva questi messaggi, ma il **Registro di audit**
registra ogni caricamento e il suo risultato per dispositivo.

**Self-hosted:** per provare il WebSocket in un browser, imposta `enable_ws_test_endpoints = true` in `[server]`,
riavvia `rportd` e apri `/api/v1/test/uploads/ui`.

## Dove possono andare i file {#where-files-may-go}

Su Linux il client Procy gira con l’utente non privilegiato `rport`, quindi può scrivere solo dove quell’utente è
autorizzato. Spostare un file in una cartella protetta o cambiarne il proprietario richiede regole sudo. L’opzione
dell’installer **Abilita i diritti sudo per il trasferimento di file** (`-b`) crea queste:

```text
# /etc/sudoers.d/rport-filereception
# Lets the Procy client change the owner of files it received from the server
rport ALL=NOPASSWD: /usr/bin/chown * /var/lib/rport/filepush/*_rport_filepush
# Lets the Procy client move received files to any folder
rport ALL=NOPASSWD: /usr/bin/mv /var/lib/rport/filepush/*_rport_filepush *
```

Restringile se il dispositivo deve ricevere file solo in alcune cartelle.

Qualunque cosa consentano le regole sudo, il client si rifiuta di scrivere nelle cartelle indicate in
`[file-reception] protected` del suo `rport.conf`. L’elenco contiene
[pattern glob](https://en.wikipedia.org/wiki/Glob_(programming)) e si applica alla cartella e al percorso del file:

```toml
[file-reception]
  ## Ricevi i file inviati dal server.
  enabled = true
  ## Predefinito su Linux
  protected = ['/bin', '/sbin', '/boot', '/usr/bin', '/usr/sbin', '/dev', '/lib*', '/run']
  ## Predefinito su Windows
  #protected = ['C:\Windows\', 'C:\ProgramData']
```

Per esempio, `/bin` rifiuta `/bin/yourfile.txt` ma non `/etc/bin/yourfile.txt`, e `C:\Windows\*.exe` rifiuta
`C:\Windows\program.exe` ma non `C:\Windows\program.txt`.

Per impedire a un dispositivo di ricevere file, imposta `[file-reception] enabled = false` e riavvia il client.
