---
title: "Chi può raggiungere un dispositivo: accesso e gruppi"
weight: 35
slug: who-can-reach-a-device
source_hash: d72ad86ea289a764d77af324877d63ca61167c353b90b41512d8e22cb24f8d28
---
{{< toc >}}

Questa pagina spiega chi può raggiungere un dispositivo, come dare a un gruppo di utenti l’accesso a un dispositivo o a
molti, e come vedere perché qualcuno può raggiungere un dispositivo. Vale per Procy in hosting e per i server
self-hosted.

## La risposta breve {#the-short-answer}

Una persona può raggiungere un dispositivo se vale una di queste condizioni:

1. È un **amministratore** (un membro del gruppo di utenti `Administrators`). Gli amministratori raggiungono ogni
   dispositivo.
2. Uno dei suoi gruppi di utenti è nell’**elenco proprio del dispositivo**.
3. Uno dei suoi gruppi di utenti è consentito in un **gruppo di dispositivi** di cui il dispositivo fa parte.

Questo decide quali dispositivi raggiunge. Ciò che può fare su di essi dipende dalle
[autorizzazioni per funzione](/docs/hosted/permissions-model/#function-permissions) dei suoi gruppi di utenti: un gruppo
di utenti con la sola autorizzazione `tunnels` può aprire tunnel e desktop remoti, ma non eseguire comandi. Sui
dispositivi che richiedono [richieste di accesso](/docs/remote-access/access-requests/), chi non è amministratore ha
bisogno anche di un’approvazione ogni volta.

Un dispositivo senza nessuno nel proprio elenco, e che non fa parte di alcun gruppo di dispositivi che consenta un
gruppo di utenti, può essere raggiunto solo dagli amministratori.

## Dare a un gruppo di utenti l’accesso a un dispositivo {#give-a-user-group-access-to-one-device}

1. Apri il dispositivo. Nella sua scheda **Panoramica** trova la scheda **Accesso**.
2. Scegli **Concedi accesso** e scegli uno o più gruppi di utenti.
3. Salva.

I membri di quei gruppi possono raggiungere subito il dispositivo. Per revocare l’accesso, rimuovi il gruppo di utenti
dall’elenco. Solo gli amministratori modificano l’elenco.

Usa questo metodo per un singolo dispositivo o per pochi. Per molti dispositivi, usa un gruppo di dispositivi.

## Dare a un gruppo di utenti l’accesso a molti dispositivi {#give-a-user-group-access-to-many-devices}

Un [gruppo di dispositivi](/docs/devices/client-groups/) (chiamato client group nell’API) è un insieme di dispositivi
con un nome. Un gruppo di utenti consentito in un gruppo di dispositivi raggiunge ogni dispositivo che ne fa parte,
anche quelli che entrano nel gruppo in seguito.

1. Apri **Impostazioni → Gruppi di dispositivi** e scegli **Aggiungi gruppo**.
2. Scegli quali dispositivi ne fanno parte:
   - **Dispositivi scelti**: scegli i dispositivi dall’elenco.
   - **Dispositivi con tag**: tutti i dispositivi con quel tag, per esempio `ci`.
   - **Regole personalizzate**: regole su nome, sistema operativo, etichette e altro (vedi
     [Come corrispondono le regole](#how-rules-match)).
3. Controlla l’**anteprima**. Elenca i dispositivi che corrispondono in questo momento e quale regola ha selezionato
   ciascuno.
4. In **Gruppi di utenti consentiti** scegli i gruppi di utenti che possono raggiungere questi dispositivi, per esempio
   `support`.
5. Salva.

Puoi farlo anche dal lato del gruppo di utenti: apri **Impostazioni → Gruppi di utenti**, apri un gruppo e scegli i
gruppi di dispositivi su cui è consentito.

Per aggiungere un dispositivo a un gruppo di dispositivi scelti, apri il dispositivo e scegli **Aggiungi al gruppo**
nella sua scheda **Accesso**. Funziona solo per i gruppi di dispositivi scelti. Un gruppo che seleziona i dispositivi
tramite regole accoglie i dispositivi che corrispondono alle sue regole: per inserire un dispositivo in un gruppo di
questo tipo, modifica i tag o le etichette del dispositivo, oppure le regole del gruppo.

## Il lato del gruppo di utenti {#the-user-groups-side}

Apri **Impostazioni → Gruppi di utenti** e apri un gruppo per vedere tutto ciò che lo riguarda in un unico posto:

- i suoi **membri**, che gli amministratori possono modificare qui;
- le sue **autorizzazioni**, che dicono cosa possono fare i membri sui dispositivi che raggiungono;
- i **gruppi di dispositivi** su cui è consentito, che gli amministratori possono modificare qui;
- i **dispositivi che lo includono** nel proprio elenco;
- il **numero di dispositivi** che raggiunge, in entrambi i modi.

Quando elimini un gruppo di utenti, ti viene prima mostrato dove viene usato. L’eliminazione lo rimuove anche da ogni
gruppo di dispositivi e dall’elenco proprio di ogni dispositivo, così un gruppo creato in seguito con lo stesso nome non
ne eredita l’accesso.

## Come corrispondono le regole {#how-rules-match}

Le regole di un gruppo di dispositivi decidono quali dispositivi ne fanno parte.

- Un dispositivo deve soddisfare **tutte** le regole (AND). All’interno di una regola basta **un** valore (OR). Per
  esempio, tag `ci` e famiglia di sistema operativo `linux*` selezionano i dispositivi Linux con il tag `ci`.
- `*` è un carattere jolly: `web-*` corrisponde a `web-01` e a `web-02`.
- Il confronto ignora maiuscole e minuscole: `Linux` corrisponde a `linux`.
- Una regola sui tag seleziona i dispositivi con **uno** dei suoi tag oppure, se scegli **tutti**, solo i dispositivi
  che li hanno tutti.
- Una regola sulle etichette indica una chiave di etichetta e i valori che può avere, per esempio `site` = `lab-*`. Il
  dispositivo deve avere l’etichetta e il suo valore deve corrispondere a uno dei valori.
- Un gruppo **senza regole non corrisponde ad alcun dispositivo**.
- **Rimuovere una regola amplia il gruppo**: la regola non lo limita più, quindi possono corrispondere più dispositivi.
  Controlla l’anteprima prima di salvare.

Le regole possono confrontare ID client, nome, hostname, sistema operativo, famiglia di sistema operativo,
architettura, kernel, indirizzi IP, tag, etichette, versione del client, la credenziale di dispositivo con cui si
connette e se è online. Un gruppo che confronta se il dispositivo è online concede e revoca l’accesso man mano che i
dispositivi si connettono e si disconnettono.

## Cosa riporta il dispositivo e cosa impostano gli amministratori {#what-the-device-reports-and-what-administrators-set}

Alcuni valori arrivano dal dispositivo a ogni connessione: il suo **nome, hostname, sistema operativo, indirizzi e
versione del client**. Chi ha una shell sul dispositivo può modificarli.

Altri sono conservati da Procy e non possono essere modificati dal dispositivo:

- l’**ID client** e la **credenziale di dispositivo** con cui si connette;
- i suoi **tag ed etichette**. Il [file degli attributi](/docs/devices/attributes/) di un nuovo dispositivo li imposta
  alla prima connessione. In seguito li modifichi sul sito web o tramite l’API, online o offline. Modificare il file
  sul dispositivo non li cambia più.

Per i gruppi di dispositivi che concedono l’accesso, e soprattutto per i gruppi che
[richiedono un’approvazione](/docs/remote-access/access-requests/), basa le regole su ID client, credenziali, tag o
etichette, non su ciò che riporta il dispositivo.

## Vedere il perché {#see-why}

**Sul dispositivo.** La scheda **Accesso** elenca chi può raggiungere il dispositivo e come:

- gli **amministratori**, sempre;
- ogni gruppo di utenti, con tutti i modi in cui raggiunge il dispositivo: "nell’elenco proprio di questo
  dispositivo" oppure "tramite il gruppo di dispositivi `ci-runners`";
- se serve un’approvazione, da parte di chi e per quanto tempo;
- i gruppi di dispositivi di cui il dispositivo fa parte e, per ciascuno, quali regole hanno corrisposto, per esempio
  "tag `ci`";
- i gruppi di dispositivi in cui il dispositivo è trattenuto da richieste di accesso, anche se non vi corrisponde più.

Chi non è amministratore vede come raggiunge lui stesso il dispositivo.

**In un gruppo di dispositivi.** L’anteprima dell’editor elenca i dispositivi che corrispondono, con i valori delle
regole che hanno corrisposto. Quando una modifica rimuoverebbe dispositivi dal gruppo, li elenca prima che tu salvi.

**Tramite l’API.** `GET /api/v1/clients/{client_id}/access` restituisce le stesse informazioni della scheda Accesso:

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/clients/web-01/access
```

```json
{
  "data": {
    "client_id": "web-01",
    "admins_only": false,
    "own_list": ["support"],
    "groups": [
      {
        "id": "ci-runners",
        "member": true,
        "held": false,
        "list_group": false,
        "rules": [
          { "rule": "tag", "operator": "or", "patterns": ["ci*"], "values": ["ci", "linux"],
            "matched": true, "matched_values": ["ci"] }
        ],
        "allowed_user_groups": ["dev"],
        "approval": null
      }
    ],
    "user_groups": [
      { "name": "dev", "via": [{ "kind": "client_group", "id": "ci-runners" }], "approval": null },
      { "name": "support", "via": [{ "kind": "device" }], "approval": null }
    ]
  }
}
```

`via` indica come un gruppo di utenti raggiunge il dispositivo: `device` è l’elenco proprio del dispositivo,
`client_group` un gruppo di dispositivi. Gli amministratori ricevono tutti i gruppi di dispositivi, anche quelli di cui
il dispositivo non fa parte, con le regole che non hanno corrisposto. Gli altri utenti ricevono solo ciò che riguarda i
propri gruppi di utenti, e `you` indica come raggiungono il dispositivo.

## Le credenziali di dispositivo non danno accesso {#device-credentials-are-not-access}

**Impostazioni → Credenziali di dispositivo** (client authentication ID nell’API) elenca le credenziali che i
dispositivi usano per connettersi a Procy. Permettono a un dispositivo di connettersi. Non decidono chi può
raggiungere il dispositivo: questo lo stabiliscono l’elenco proprio del dispositivo e i suoi gruppi di dispositivi.
Vedi [Installare ed eseguire un client Procy](/docs/devices/install-and-run-a-client/).

## Riferimento dell’API {#api-reference}

Se usi il self-hosting, sostituisci `https://procy.sh` con l’indirizzo del tuo server. Vedi
[Autenticazione dell’API](/docs/api-and-cli/api-authentication/) per i token. Tutti questi endpoint richiedono un
amministratore, tranne `GET /clients/{client_id}/access`.

| Endpoint | Cosa fa |
| --- | --- |
| `POST /api/v1/clients/{client_id}/acl` | imposta l’elenco proprio del dispositivo: `{"allowed_user_groups": ["support"]}` |
| `GET /api/v1/clients/{client_id}/access` | chi può raggiungere il dispositivo e perché |
| `GET`, `POST`, `PUT`, `DELETE /api/v1/client-groups` | gruppi di dispositivi, vedi [Gruppi di dispositivi](/docs/devices/client-groups/) |
| `POST /api/v1/client-groups/preview` | i dispositivi che corrispondono a determinate regole, prima di salvare |
| `POST /api/v1/client-groups/{id}/clients` | aggiunge un dispositivo a un gruppo di dispositivi scelti |
| `DELETE /api/v1/client-groups/{id}/clients/{client_id}` | rimuove un dispositivo da un gruppo di dispositivi scelti |
| `GET /api/v1/user-groups/{name}/access` | membri, gruppi di dispositivi e dispositivi di un gruppo di utenti |
| `PUT /api/v1/user-groups/{name}/members` | imposta i membri di un gruppo di utenti |
| `PUT /api/v1/user-groups/{name}/client-groups` | imposta i gruppi di dispositivi su cui un gruppo di utenti è consentito |

`GET /api/v1/status` riporta `capabilities.device_access` come `true` sui server che hanno questi endpoint.
