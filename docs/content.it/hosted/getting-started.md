---
title: "Primi passi su procy.sh"
weight: 10
slug: getting-started
source_hash: d55d6808fbcfa38dc04c19e1ee9648648cbf59bcbb035b64f40d0108bb19d713
---
{{< toc >}}

Questa pagina ti porta da zero al primo dispositivo connesso su Procy in hosting all’indirizzo
[procy.sh](https://procy.sh): ti registri, attendi la verifica della tua organizzazione, aggiungi un dispositivo e
inviti il tuo team. Se gestisci un tuo server, inizia invece dalla
[guida rapida al self-hosting](/docs/self-hosting/quick-start/).

{{< hint type=note title="Anteprima" >}}
Procy in hosting è in anteprima. Funzionalità e piani possono cambiare.
{{< /hint >}}

## 1. Registrati {#1-sign-up}

1. Apri [procy.sh](https://procy.sh) e scegli **Inizia la prova gratuita**.
2. Inserisci il **Nome dell’organizzazione**. Di solito è la tua azienda o il tuo team.
3. Scegli **Continua con Google** o **Continua con Microsoft**. Il provider conferma il tuo indirizzo email, quindi di
   solito non viene inviata alcuna email di conferma. Google funziona con indirizzi Gmail e Google Workspace,
   Microsoft con account aziendali o dell’istituto di istruzione.

Diventi il primo amministratore dell’organizzazione. Ogni organizzazione inizia con una prova gratuita e per iniziare
non serve un metodo di pagamento. Vedi [Fatturazione e utilizzo](/docs/hosted/billing-and-usage/) per sapere cosa
succede alla fine della prova.

{{< hint type=note >}}
Le nuove organizzazioni [richiedono il single sign-on](/docs/hosted/organizations/#require-single-sign-on): i membri
accedono con Google o Microsoft e nessuno di loro ha una password di Procy.

Con Microsoft:

- Non si possono usare account Microsoft personali (per esempio indirizzi outlook.com o hotmail.com).
- Può darsi che l’amministratore Microsoft della tua organizzazione debba prima approvare Procy. In tal caso la pagina
  mostra un link da inviargli.
- Se Microsoft non conferma il tuo indirizzo, Procy ti invia per email un codice per confermarlo.
{{< /hint >}}

## 2. Attendi la verifica {#2-wait-for-the-review}

Una persona verifica ogni nuova organizzazione prima che venga aperta. Così il servizio resta al riparo dagli abusi.
Ti avvisiamo per email quando la tua organizzazione è pronta. Fino ad allora non puoi accedervi.

Quando arriva l’email, vai su [procy.sh](https://procy.sh), scegli **Accedi** ed entra con lo stesso metodo che hai usato
per registrarti.

## 3. Aggiungi il tuo primo dispositivo {#3-add-your-first-device}

Prima di iniziare, verifica che il dispositivo possa raggiungere Procy. Tutto il traffico è in uscita, ma firewall e
proxy restrittivi potrebbero richiedere le regole descritte in [Requisiti di rete](/docs/hosted/network-requirements/).

1. Nell’interfaccia web apri **Dispositivi** e scegli **Aggiungi dispositivo**.
2. Mantieni l’ID e la password generati, oppure inserisci un ID che abbia un significato per te, e conferma.
3. Si apre la finestra **Installa client**. Lascia l’URL di connessione su `https://connect.procy.sh` e scegli le
   opzioni di installazione che preferisci. Vedi [Opzioni di installazione](/docs/devices/install-and-run-a-client/#installer-options).
4. Copia il comando per Linux o Windows ed eseguilo sul dispositivo: su Linux come root, su Windows in PowerShell come
   amministratore.

Dopo qualche secondo il dispositivo compare nella pagina **Dispositivi**. Selezionalo per vederne i dettagli, eseguire
un comando o aprire un tunnel.

Il comando di installazione contiene un codice monouso che scade dopo un’ora. Se è scaduto, apri
**Impostazioni → Credenziali di dispositivo**, trova l’ID del dispositivo e scegli **Installa client** nel suo menu
delle azioni per ottenere un nuovo comando. Per macOS e per gli altri sistemi che l’installer non copre, vedi
[Installare ed eseguire un client Procy](/docs/devices/install-and-run-a-client/).

## 4. Invita il tuo team {#4-invite-your-team}

1. Apri **Impostazioni → Utenti** e scegli **Invita membro**.
2. Inserisci l’indirizzo email della persona e scegli i suoi [gruppi di utenti](/docs/hosted/permissions-model/). I
   membri di **Administrators** possono fare tutto. Alle altre persone assegna un gruppo che conceda solo ciò che
   serve loro.
3. Di’ loro di accedere su [procy.sh](https://procy.sh).

Chi ha già un account Procy riceve un invito da accettare dopo l’accesso. Per un nuovo indirizzo viene creato subito un
account. Vedi [Organizzazioni e membri](/docs/hosted/organizations/) per i dettagli.

## Passi successivi {#next-steps}

- Raggruppa i tuoi dispositivi e stabilisci chi può raggiungerli: [Chi può raggiungere un dispositivo](/docs/devices/who-can-reach-a-device/),
  [gruppi di dispositivi](/docs/devices/client-groups/) e il [modello di autorizzazioni](/docs/hosted/permissions-model/).
- Raggiungi SSH, il desktop remoto o una pagina web su un dispositivo: [Gestire i tunnel](/docs/remote-access/managing-tunnels/).
- Esegui un comando su molti dispositivi contemporaneamente: [Esecuzione dei comandi](/docs/automation/command-execution/).
- Automatizza Procy da script: [Autenticazione dell’API](/docs/api-and-cli/api-authentication/).
