---
title: "Attività dei tunnel"
weight: 60
slug: tunnel-activity
source_hash: a28cd848a9c943a9fa6ad485c114a73aeaa7ba0e3e85d589d59921babbbe9f87
---
{{< toc >}}

Un tunnel verso un dispositivo è una porta pubblica sul server, protetta solo dalla sua ACL (gli indirizzi autorizzati a usarla). L’attività dei tunnel mostra chi ha usato i tuoi tunnel: ogni tentativo di connessione, da quale indirizzo, verso quale dispositivo e tunnel, se l’ACL lo ha lasciato entrare, quanto è durato e quanto ha trasportato, e quale server lo ha gestito. Mostra anche le connessioni che le persone stabiliscono tramite il proprio accesso con [`procy`](/docs/remote-access/connecting-with-procy/): chi le ha stabilite e se erano cifrate fino al dispositivo. Vale per Procy in hosting e per i server in self-hosting.

## Cosa viene registrato {#what-is-recorded}

Il server che gestisce un tunnel registra ogni tentativo di usarlo:

* **Tunnel TCP**: una voce per connessione.
* **Tunnel UDP**: una voce per flusso, cioè i datagrammi provenienti da un indirizzo di origine. Un flusso termina dopo 2 minuti senza datagrammi.
* **Tunnel attraverso il browser** (RDP, VNC e HTTP attraverso il proxy dei tunnel): una voce per connessione al proxy, con l’indirizzo reale del browser.
* **Connessioni tramite procy** (`procy forward`, `procy connect` e i comandi basati su di essi): una voce per connessione, con il protocollo `connect`, il nome utente della persona, nessuna porta pubblica e nessun tunnel.
* **Connessioni attraverso [tunnel tra dispositivi](/docs/remote-access/tunnels-between-devices/)** (beta): una voce per connessione, con il protocollo `door`. Il dispositivo è il dispositivo di ingresso, `tunnel_id` è l’id del tunnel, `remote` indica la destinazione e il dispositivo di uscita, e `source_ip` è la macchina della rete del dispositivo di ingresso. `encryption` `device` significa cifrata dal dispositivo di ingresso al dispositivo di uscita.
* **Le [connessioni dirette](/docs/devices/direct-connections/)** (beta) tra dispositivi e di `procy` sono voci come le altre, e l’interfaccia web mostra **Diretto** al posto del server. Il server ha messo in contatto i due capi ma non ha trasportato i dati, e i byte non contano come traffico della tua organizzazione. Le connessioni dalle pagine web a un programma su un dispositivo non vengono registrate qui.
* **I tentativi negati** vengono raggruppati: tutti i tentativi di un indirizzo su un tunnel entro un minuto formano una sola voce, con il numero di tentativi. Una scansione delle porte non può inondare il registro.

Ogni voce contiene:

| Campo | Significato |
| --- | --- |
| `id` | l’id della voce |
| `client_id`, `client_name` | il dispositivo (`client_name` è vuoto quando non è noto) |
| `tunnel_id`, `scheme`, `protocol` | il tunnel, il suo servizio (ssh, rdp, ...) e `tcp`, `udp`, `proxy`, `connect` o `door` |
| `local_port`, `remote` | la porta pubblica del tunnel sul server (0 per `connect` e `door`) e la sua destinazione dal lato del dispositivo |
| `username` | chi l’ha aperta tramite un accesso (`procy`, un terminale nel browser, un’unità); vuoto per una porta pubblica |
| `encryption` | `device`: cifrata fino al dispositivo; `server`: leggibile sul server; vuoto per una porta pubblica |
| `path` | `direct`: i dati sono andati [direttamente tra i due capi](/docs/devices/direct-connections/); vuoto: tramite il server |
| `node_id` | il server che l’ha trasportata (in un cluster) |
| `source_ip`, `source_port` | da dove proveniva la connessione (la porta è 0 per i rifiuti raggruppati) |
| `status`, `reason`, `attempts` | l’esito e, per un rifiuto o un errore, il motivo |
| `started_at`, `ended_at` | quando è iniziata e terminata (`null` mentre è aperta) |
| `bytes_to_device`, `bytes_to_user` | quanto ha trasportato in ciascuna direzione; per le connessioni dirette, secondo quanto riferiscono i due capi |
| `state` | `active`, `closed` o `lost` |
| `source_familiar` | se dall’indirizzo è stato effettuato di recente un accesso alla tua organizzazione |

### Esiti {#outcomes}

* `allowed`: l’ACL ha lasciato entrare la connessione. Potrebbe essere ancora aperta.
* `denied`: l’ACL del tunnel ha respinto l’indirizzo. Per un tunnel tra dispositivi, l’indirizzo non è un’origine consentita, oppure è stato raggiunto un limite.
* `failed`: la connessione era consentita, ma il server non è riuscito a raggiungere la destinazione del tunnel attraverso il dispositivo. Per un tunnel tra dispositivi, vedi [quando una connessione non riesce](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails).

### Stati {#states}

* `active`: la connessione è aperta e il server che la gestisce è in esecuzione da quando è iniziata.
* `closed`: la connessione è terminata. I tentativi negati e falliti sono sempre chiusi: non tengono nulla aperto.
* `lost`: la fine della connessione non è mai stata segnalata e nel frattempo il server che la gestiva si è riavviato o non c’è più. In quel momento la connessione è stata interrotta.

### Perché una connessione è terminata {#why-a-connection-ended}

Una connessione che Procy ha chiuso da sé, mentre era consentita e aperta, ha un `reason`:

* `public_ports`, mostrato come **Chiusa: le porte pubbliche sono state limitate**: un amministratore ha limitato le [porte pubbliche](/docs/hosted/organizations/#public-ports) dell’organizzazione e il tunnel non era più consentito. Il tunnel si è chiuso con tutte le sue connessioni.
* `acl_changed`, mostrato come **Terminata: non è più nell’elenco di IP del tunnel**: l’elenco di IP del tunnel è stato modificato e non consente più l’indirizzo della connessione. Le connessioni da indirizzi ancora presenti nell’elenco proseguono.

### Origini note {#familiar-sources}

Un indirizzo è **noto** quando qualcuno ha effettuato da esso l’accesso all’API o all’interfaccia web della tua organizzazione negli ultimi 30 giorni. Una connessione da un indirizzo sconosciuto non è di per sé sbagliata (per esempio un amministratore di dispositivi che lavora da una nuova rete), ma merita un controllo, soprattutto quando il tunnel non ha una ACL. I server in self-hosting senza Postgres non possono stabilirlo e riportano `null`.

### Persona e cifratura {#person-and-encryption}

Una connessione tramite `procy` verso un dispositivo con un client Procy recente è cifrata dal computer della persona fino al dispositivo e ha `encryption` `device`. L’interfaccia web la mostra come **Cifrato fino al dispositivo**. Una connessione verso un dispositivo con un client meno recente, un terminale nel browser o un’unità ha `encryption` `server`, mostrato come **Leggibile sul server**. Le connessioni verso una porta pubblica non hanno nessuno dei due campi impostato. I server precedenti a questa versione non inviano i due campi; le loro voci appaiono come prima.

## Conservazione {#retention}

Le voci vengono conservate per 30 giorni, come gli eventi di connessione dei dispositivi, e poi eliminate.

## Privacy {#privacy}

Vengono registrati solo indirizzi, porte, nomi utente, conteggi e tempi. Nulla di ciò che passa attraverso un tunnel viene letto o conservato.

## Nell’interfaccia web {#in-the-web-interface}

Gli utenti con il permesso **registro di audit** trovano **Attività dei tunnel** nel menu, sotto **Tunnel**. Mostra le ultime 24 ore (connessioni, tentativi negati, errori, connessioni attive in quel momento e origini sconosciute), le connessioni per server e l’elenco delle connessioni con filtri per dispositivo, tunnel, esito, stato, server, origine e persona. Una connessione tramite `procy` mostra la persona al posto della porta pubblica e se era cifrata fino al dispositivo. Le origini sconosciute e i rifiuti vengono evidenziati.

La pagina **Tunnel** e l’elenco dei tunnel di ogni dispositivo contrassegnano i tunnel senza ACL come **Aperto a qualsiasi indirizzo**. Assegna una ACL a questi tunnel (vedi [gestire i tunnel](/docs/remote-access/managing-tunnels/)), a meno che non debbano davvero essere raggiungibili da ovunque.

## API {#api}

Entrambe le route richiedono il permesso del registro di audit e restituiscono solo le connessioni della tua organizzazione. `GET /api/v1/status` riporta `"tunnel_activity": true` nelle sue `capabilities` dove il server le offre.

### Elencare le connessioni {#list-connections}

`GET /api/v1/tunnel-activity`, dalla più recente, accetta:

* `filter[client_id]`, `filter[tunnel_id]`, `filter[node_id]`, `filter[source_ip]`, `filter[username]`: corrispondenze esatte;
* `filter[status]`: un elenco separato da virgole di `allowed`, `denied` e `failed`;
* `filter[state]`: `active`, `closed` o `lost`;
* `filter[since]`, `filter[until]`: orari RFC 3339 (l’inizio della connessione);
* `page[limit]` (predefinito 50, al massimo 500) e `page[offset]`.

```bash
curl -s -u "$CREDS" "$PROCY/tunnel-activity?filter[status]=denied&page[limit]=20"
```

```json
{
  "data": [
    {
      "id": "8c1f...", "client_id": "a1b2c3", "client_name": "Office router", "tunnel_id": "1", "node_id": "node-1",
      "protocol": "tcp", "scheme": "ssh", "local_port": 20005, "remote": "127.0.0.1:22",
      "source_ip": "203.0.113.7", "source_port": 0, "status": "denied", "reason": "", "attempts": 12,
      "started_at": "2026-11-28T10:00:00Z", "ended_at": "2026-11-28T10:01:00Z", "state": "closed",
      "bytes_to_device": 0, "bytes_to_user": 0, "source_familiar": false, "username": "", "encryption": ""
    }
  ],
  "meta": {"count": 1}
}
```

### Riepilogo {#summary}

`GET /api/v1/tunnel-activity/summary?hours=24` (da 1 a 720, predefinito 24) conta le connessioni iniziate nel periodo e quelle attive in quel momento:

```json
{
  "data": {
    "since": "2026-11-27T10:00:00Z", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1, "active": 2,
    "distinct_sources": 6, "unfamiliar_sources": 1,
    "by_node": [{"node_id": "node-1", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1}]
  }
}
```

`denied` conta le voci e `denied_attempts` i tentativi che contengono. `unfamiliar_sources` conta gli indirizzi delle connessioni consentite che non erano noti (`null` dove il server non può stabilirlo).

I parametri non validi (uno stato o un esito sconosciuto, un orario non RFC 3339, un limite o un periodo fuori intervallo) ricevono la risposta `400 Bad Request`.

## Controlli degli operatori {#operator-checks}

Gli operatori della piattaforma di un cluster trovano **Tunnel security** nella console dell’operatore. Legge l’attività di tutte le organizzazioni: totali, per organizzazione e per server, e due controlli di isolamento.

* **Origini tra organizzazioni**: connessioni consentite ai tunnel di un’organizzazione da un indirizzo che, nel periodo, ha effettuato l’accesso ad altre organizzazioni (o alla console dell’operatore) e mai a quella organizzazione. Può essere innocuo (un consulente che lavora per più organizzazioni, una rete d’ufficio condivisa), ma è così che si manifesterebbe un’organizzazione che usa il tunnel di un’altra.
* **Tunnel aperti**: tunnel senza ACL su dispositivi online. Chiunque su internet trovi la porta può provare a usarli.

**Public-port use** elenca, per organizzazione, le porte pubbliche aperte per i tunnel: quante volte ognuna è stata aperta e usata, e quando per l’ultima volta (`GET /api/v1/operator/port-use?org=&since=&limit=&offset=`). Le organizzazioni non lo vedono.

La panoramica degli operatori elenca entrambi i controlli di isolamento quando non sono a zero. Il dettaglio di un server mostra le sue connessioni recenti ai tunnel, e il dettaglio di un’organizzazione la sua attività dei tunnel.

L’API degli operatori offre le stesse informazioni:

* `GET /api/v1/operator/tunnel-activity` accetta `org`, `node`, `client_id`, `status` (un elenco separato da virgole), `state`, `source_ip`, `username`, `limit` (predefinito 50, al massimo 500) e `offset`. Ogni voce è come sopra, con `org` e `org_name`.
* `GET /api/v1/operator/tunnel-activity/summary?days=7` (da 1 a 30): totali, organizzazioni (con attività o tunnel aperti), server, `cross_org_signals` e `open_tunnels`.
* `GET /api/v1/operator/tunnel-activity/cross-org?days=30` (da 1 a 30): una voce per organizzazione e indirizzo, con le connessioni, il loro primo e ultimo orario, i tunnel e i dispositivi usati e le altre organizzazioni (`other_orgs`; gli operatori compaiono come "Operators").
* `GET /api/v1/operator/tunnel-activity/open-tunnels`: i tunnel aperti con la loro organizzazione, dispositivo, server, porta pubblica e destinazione.

Un indirizzo appartiene a un’organizzazione quando uno dei suoi membri ha usato l’API da esso: una sessione API (conservata fino alla scadenza) oppure un accesso riuscito con password o OIDC nel registro di audit dell’organizzazione. Gli accessi degli ultimi 30 giorni contano anche dopo che la loro sessione è terminata; i token API usati senza sessione non vengono contati.

## Aggiornare un cluster {#upgrading-a-cluster}

I processi dei dispositivi registrano la loro attività dei tunnel tramite la funzione di database `ingest_tunnel_connections`. Esegui `rportd migrate --grant-to <application role> --grant-device-to <device role>` dopo aver installato questa release, come per ogni release, così che il ruolo dei dispositivi possa chiamarla. Un processo dei dispositivi il cui ruolo non ha questa autorizzazione si avvia comunque: registra un avviso una volta e conserva la propria attività dei tunnel nella sua coda di uscita finché l’autorizzazione non viene concessa.

Un processo dei dispositivi di una release precedente si rifiuta di avviarsi se il suo ruolo può eseguire `ingest_tunnel_connections` (non consente alcuna funzione SECURITY DEFINER che non conosce). Aggiorna i processi dei dispositivi prima di concedere l’autorizzazione e, per riportarne uno a una versione precedente, revocala prima: `REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>`.

Per riportare un processo dei dispositivi a una versione precedente a questa release, revoca prima l’autorizzazione, perché un processo dei dispositivi si rifiuta di avviarsi quando il suo ruolo può eseguire una funzione di database che non conosce:

```sql
REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>;
```
