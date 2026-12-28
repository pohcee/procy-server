---
title: "Modello di autorizzazioni: ruoli e permessi"
weight: 40
slug: "permissions-model"
source_hash: 66d0b21225c17db40d2f198245c31d6cb0cbe020b5def7f8cc0248a9b7606a3f
---
{{< toc >}}

Questa pagina spiega chi può fare cosa in Procy. Vale per Procy in hosting e per i server self-hosted. Per lavorare su
un dispositivo un utente ha bisogno di due cose: un’**autorizzazione** per la funzione (per esempio i tunnel),
concessa da uno dei suoi gruppi di utenti, e l’**accesso al dispositivo**, dato per singolo dispositivo o tramite un
gruppo di dispositivi. Gli amministratori non hanno bisogno né dell’una né dell’altro. Vedi
[Chi può raggiungere un dispositivo](/docs/devices/who-can-reach-a-device/) per il quadro completo.

![Il modello di autorizzazioni: gli amministratori possono fare tutto; gli altri utenti hanno bisogno di un’autorizzazione per la funzione da uno dei loro gruppi di utenti e dell’accesso al client, per singolo client o per gruppo di client](/docs/images/procy-permissions.svg)

## Amministratori {#administrators}

I membri del gruppo di utenti **Administrators** possono fare tutto, su ogni dispositivo. Solo gli amministratori
gestiscono utenti, gruppi di utenti, credenziali di dispositivo, gruppi di dispositivi, fatturazione, utilizzo e le
impostazioni dell’organizzazione.

## Autorizzazioni per funzione {#function-permissions}

Un utente che non è amministratore non può fare nulla finché uno dei suoi gruppi di utenti non gli concede delle
autorizzazioni. Le imposti in **Impostazioni → Gruppi di utenti** oppure con l’API `/user-groups` (vedi
[Utenti e gruppi di utenti](/docs/hosted/users/)).

| Autorizzazione | Consente all’utente di |
| --- | --- |
| `commands` | eseguire comandi e script sui dispositivi e usare la libreria di script |
| `tunnels` | aprire e chiudere tunnel e aprire un [terminale](/docs/remote-access/terminal/), accedendo con le proprie chiavi SSH o con le credenziali salvate del dispositivo senza vederle, compreso il suo [pannello dei file](/docs/remote-access/terminal/#files), oppure un [desktop remoto](/docs/remote-access/remote-desktop/), o [mappare un’unità](/docs/remote-access/drives/), con le credenziali salvate |
| `scheduler` | creare e modificare pianificazioni, tranne le pianificazioni dei backup, che sono per gli amministratori |
| `uploads` | inviare file ai dispositivi |
| `vault` | leggere e usare la cassaforte, e vedere e gestire le credenziali salvate dei dispositivi |
| `monitoring` | vedere i dati di monitoraggio |
| `auditlog` | leggere il registro di audit |
| `recordings` | elencare e riprodurre i [terminali e desktop remoti registrati](/docs/remote-access/session-recording/) dei dispositivi a cui il membro può accedere (eliminarli e attivare la registrazione spetta agli amministratori) |

Le [tue chiavi SSH](/docs/remote-access/terminal/#your-own-ssh-keys) non richiedono alcuna autorizzazione e nessuna
autorizzazione dà accesso a quelle di qualcun altro, nemmeno agli amministratori.

Un utente ottiene tutte le autorizzazioni di tutti i gruppi di cui fa parte. Le autorizzazioni si sommano soltanto: un
secondo gruppo non può togliere ciò che un primo gruppo concede.

## Archiviazione cloud {#cloud-storage}

L’[archiviazione cloud](/docs/remote-access/cloud-storage/) e i [backup](/docs/devices/backups/) non hanno
un’autorizzazione propria:

| Cosa | Chi |
| --- | --- |
| Vedere le copie e le unità cloud di un dispositivo, e il loro stato | chiunque possa raggiungere il dispositivo |
| Aggiungere, modificare, eseguire, mettere in pausa, far proseguire ed eliminare copie e unità cloud | gli amministratori |
| Vedere le posizioni di archiviazione | gli amministratori |
| Aggiungere, modificare, verificare ed eliminare le posizioni di archiviazione | gli amministratori con l’autorizzazione `vault`, perché la chiave è conservata nella cassaforte |
| Vedere i backup di un dispositivo, le loro esecuzioni e i backup copiati | chiunque possa raggiungere il dispositivo |
| Aggiungere, modificare, eseguire, mettere in pausa, accettare ed eliminare backup | gli amministratori |
| Creare e modificare pianificazioni di tipo **Backup** | gli amministratori |

Ogni modifica è nel registro di audit.

### Archiviazione condivisa {#shared-storage}

Anche l’[archiviazione condivisa](/docs/remote-access/shared-storage/) usa i gruppi di utenti, con le sue regole per
cartella:

| Cosa | Chi |
| --- | --- |
| Vedere il suo nome e il proprio accesso; vedere le proprie unità aperte | tutti |
| Aprirla come unità (`procy mount shared`) | gli amministratori (tutto in lettura e scrittura) e i membri di gruppi di utenti cui una regola dà una cartella |
| Attivarla o disattivarla, sceglierne il posto, cambiarne le regole, ripristinare file, vedere e disconnettere le unità aperte di tutti | gli amministratori |
| Richiedere lo spazio Procy agli operatori di Procy | gli amministratori |
| Copie e unità cloud dei dispositivi al suo interno | gli amministratori, come per ogni posizione di archiviazione |

## Accesso ai dispositivi {#device-access}

Le autorizzazioni per funzione dicono che cosa un utente può fare, non su quali dispositivi. Un utente ha bisogno anche
dell’accesso al dispositivo. Ci sono due modi per concederlo, e si sommano.

### Per singolo dispositivo {#per-device}

Apri il dispositivo e scegli **Concedi accesso** nella scheda **Accesso** (tab Panoramica). I membri dei gruppi di
utenti presenti nell’elenco del dispositivo possono raggiungerlo. Tramite l’API, invia l’intero elenco a
`POST /api/v1/clients/{client_id}/acl`:

```json
{ "allowed_user_groups": ["Operators", "Support"] }
```

### Per gruppo di dispositivi {#per-client-group}

Un [gruppo di dispositivi](/docs/devices/client-groups/) (un client group nell’API) è un insieme con nome di
dispositivi, scelti uno per uno o tramite regole come tag o sistema operativo. Concedi ai gruppi di utenti l’accesso
al gruppo di dispositivi e i loro membri potranno raggiungere ogni dispositivo che ne fa parte, compresi quelli che si
aggiungono al gruppo in seguito. Di solito è il modo più semplice per gestire l’accesso a molti dispositivi.

Imposta i gruppi di utenti consentiti quando crei o modifichi un gruppo di dispositivi in
**Impostazioni → Gruppi di dispositivi**, dal gruppo di utenti in **Impostazioni → Gruppi di utenti**, oppure nel campo
`allowed_user_groups` dell’API `/client-groups`.

Un elenco vuoto significa **solo amministratori**, sia su un dispositivo sia su un gruppo di dispositivi. Un
dispositivo senza nessuno nel proprio elenco, e che non fa parte di alcun gruppo di dispositivi che consenta un gruppo
di utenti, può essere raggiunto solo dagli amministratori. La scheda **Accesso** del dispositivo mostra chi può
raggiungerlo e perché.

## Esempio {#example}

Vuoi che il tuo team di supporto apra sessioni di desktop remoto sulle workstation dei clienti, ma senza eseguire
comandi.

1. Crea un gruppo di utenti `Support` con la sola autorizzazione `tunnels`.
2. Crea un gruppo di dispositivi `workstations` per i dispositivi con il tag `workstation` e consenti `Support` su di esso.
3. Aggiungi le persone del supporto a `Support`.

Ora possono aprire tunnel verso le workstation, e nient’altro.

## Self-hosted: dove sono memorizzate le autorizzazioni {#self-hosted-where-permissions-are-stored}

Su un server self-hosted, le autorizzazioni dei gruppi sono memorizzate nella tabella `group_details` del
[database degli utenti](/docs/self-hosting/user-authentication/#database) (`auth_group_details_table`).

{{< hint type=important title="Negato per impostazione predefinita" >}}
Senza una tabella `group_details`, per esempio con un `auth_file` JSON o con un unico utente statico, le
autorizzazioni non possono essere valutate. In tal caso solo i membri di `Administrators` possono usare queste
funzioni e gli altri utenti ricevono "403 Forbidden". All’avvio `rportd` registra un avviso al riguardo.
{{< /hint >}}
