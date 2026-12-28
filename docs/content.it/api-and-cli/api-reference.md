---
title: "Riferimento dell’API REST"
weight: 30
slug: api-reference
source_hash: fb07f91e4f08aaca48907d9d4b36ea4b127db108f9731ab6e0870ef61738603e
---

Tutto ciò che fa l’interfaccia web passa dall’API REST di Procy, quindi puoi automatizzarlo anche tu. Il riferimento
completo di endpoint, parametri e risposte è generato dalla descrizione OpenAPI:

{{< button href="/docs/api/" >}}Apri il riferimento dell’API{{< /button >}}

## Nozioni di base {#basics}

**URL di base**
: `https://procy.sh/api/v1` su Procy in hosting. Su un server self-hosted, `https://<your server>/api/v1`.

**Autenticazione**
: Autenticazione HTTP basic con il tuo nome utente e un [token API](/docs/api-and-cli/api-authentication/). Su Procy
  in hosting il nome utente è l’indirizzo email con cui accedi. Un token agisce nell’organizzazione in cui è stato
  creato.

**Formato**
: Richieste e risposte sono in JSON, tranne i caricamenti di file (form multipart). I risultati sono in `data`; gli
  elenchi riportano anche `meta.count`; gli errori sono un elenco in `errors`, ciascuno con `code`, `title` e `detail`.

**Elenchi**
: La maggior parte degli endpoint di elenco accetta `sort=<field>` (`-<field>` per l’ordine decrescente),
  `filter[<field>]=<value>` (valori separati da virgole per trovare uno qualsiasi di essi) e `page[limit]` /
  `page[offset]`. Con curl, passa `-g` perché le parentesi quadre vengano inviate così come sono.

**Output in tempo reale**
: Comandi, script, elementi della libreria e caricamenti hanno anche endpoint WebSocket sotto `/api/v1/ws/` che
  trasmettono i risultati man mano che i dispositivi li riportano.

**Limiti**
: Per impostazione predefinita il corpo delle richieste è limitato a 10 KB (i caricamenti di file a 10 MB). Dopo
  diversi accessi non riusciti il server risponde `429` per un certo tempo.

```shell
curl -s -u 'you@example.com:<api-token>' https://procy.sh/api/v1/clients | jq '.data[].name'
```

## Da dove iniziare {#where-to-start}

| Attività | Guida |
| --- | --- |
| Aprire, elencare e chiudere tunnel | [Gestire i tunnel](/docs/remote-access/managing-tunnels/#manage-tunnels-through-the-api) |
| Eseguire comandi sui dispositivi | [Eseguire comandi](/docs/automation/command-execution/#run-through-the-api) |
| Elementi della libreria e script | [Script e libreria](/docs/automation/scripts/#library-entries-through-the-api) |
| Pianificazioni | [Pianificazioni](/docs/automation/schedules/#schedules-through-the-api) |
| Inviare file | [Inviare file](/docs/automation/file-reception/#send-a-file-through-the-api) |
| Voci della cassaforte | [Cassaforte](/docs/automation/vault/#use-the-vault-through-the-api) |
| Copie nell’archiviazione cloud e unità cloud | [Archiviazione cloud](/docs/remote-access/cloud-storage/#through-the-api) |
| Backup dei dispositivi | [Backup](/docs/devices/backups/#through-the-api) |
| Archiviazione condivisa, e richiesta di funzionalità attivate dagli operatori | [Archiviazione condivisa](/docs/remote-access/shared-storage/#through-the-api) |
| Dalla shell | [procy-cli](/docs/api-and-cli/cli/) |
