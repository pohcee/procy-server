---
title: "Fatturazione, piani e utilizzo"
weight: 50
slug: billing-and-usage
source_hash: d58ff828478d1c59e258f7844155590b10a4e3f45f07a58845d7573996553097
---
{{< toc >}}

Questa pagina spiega i piani di Procy in hosting, la prova gratuita, come si paga e cosa mostra la pagina Utilizzo. È
rivolta agli amministratori delle organizzazioni su procy.sh. Solo i membri di **Administrators** vedono le pagine
**Fatturazione** e **Utilizzo**. I server self-hosted non hanno fatturazione, a meno che il loro gestore non la
configuri; vedi [Pagamenti con Stripe](/docs/self-hosting/payment-provider/).

{{< hint type=note title="Anteprima" >}}
Procy in hosting è in anteprima. Piani e prezzi possono cambiare.
{{< /hint >}}

## Piani {#plans}

I piani e i prezzi attuali si trovano nella home page di [procy.sh](https://procy.sh). Un piano stabilisce:

- un **prezzo mensile**, che include un certo numero di dispositivi, più un prezzo per ogni dispositivo oltre quel numero;
- il numero massimo di dispositivi che puoi registrare;
- una **quota di trasferimento**: quanti dati possono spostare ogni mese i tunnel e i caricamenti di file;
- cosa succede oltre la quota: con alcuni piani paghi il trasferimento in più (**eccedenza**), con altri il
  trasferimento ha un tetto massimo.

La prova include tutte le funzionalità: dispositivi, comandi, script, tunnel, pianificazioni, la cassaforte e i membri
del team.

### Cosa conta come dispositivo {#what-counts-as-a-device}

Un dispositivo conta per un giorno (UTC) se è stato connesso in un qualsiasi momento di quel giorno. I dispositivi
registrati ma che non si connettono mai non contano. I tuoi **dispositivi fatturabili** del mese sono la media dei
conteggi giornalieri, arrotondata per eccesso, quindi un dispositivo acceso solo per una parte del mese costa solo una
parte del mese.

### Cosa conta come trasferimento {#what-counts-as-transfer}

Il trasferimento è ciò che i tuoi tunnel trasportano in entrambe le direzioni, più i file che carichi sui dispositivi.
Comandi, script, pianificazioni, monitoraggio e l’interfaccia web stessa non vengono conteggiati.

Non viene conteggiata nemmeno l’[archiviazione cloud](/docs/remote-access/cloud-storage/), che in Procy non costa nulla: i
suoi file passano direttamente tra i tuoi dispositivi e il tuo bucket Google Cloud Storage, mai attraverso Procy. Google
ti fattura il bucket, le sue richieste e il suo traffico in uscita.

### Spazio Procy {#procy-storage}

L’[archiviazione condivisa](/docs/remote-access/shared-storage/) nello **spazio Procy** è conservata in un bucket gestito
da Procy, perciò viene misurata per organizzazione: il massimo archiviato in ogni giorno, i byte scaricati e le richieste.
Queste cifre verranno fatturate; come e a che prezzo non è ancora deciso, e per ora non vengono addebitate.
L’archiviazione condivisa nel tuo bucket non viene misurata: te la fattura Google. Nessuna delle due conta nel
trasferimento.

## La prova gratuita {#the-free-trial}

Ogni nuova organizzazione inizia con una prova gratuita. Per iniziare non ti serve un metodo di pagamento. La pagina
della fatturazione mostra quanti giorni restano, e un banner lo ricorda agli amministratori 14 giorni e 3 giorni prima
della scadenza.

Alla fine della prova:

- con un metodo di pagamento registrato, l’organizzazione prosegue con il suo piano e viene fatturata mensilmente;
- senza, passa al piano gratuito, con i suoi limiti più bassi. Non viene eliminato nulla. I dispositivi oltre il
  limite del piano gratuito non possono connettersi finché non scegli un piano.

## Pagare Procy {#pay-for-procy}

I pagamenti passano da [Stripe](https://stripe.com). Procy non vede mai i dati della tua carta.

Apri **Utilizzo e fatturazione → Fatturazione** nella navigazione. Da lì puoi:

- **Aggiungi metodo di pagamento**: apre il checkout di Stripe. Una volta completato, l’abbonamento inizia.
- **Cambia piano**: inserisci l’ID del piano dal listino prezzi, per esempio `team`. Il piano e i suoi limiti cambiano
  subito.
- **Gestisci pagamento**: apre il portale clienti di Stripe. Aggiorna la carta, visualizza e scarica le fatture, oppure
  disdici.

La fatturazione è mensile. Il prezzo base viene addebitato in anticipo. I dispositivi in più e l’eccedenza di un mese
vengono fatturati all’inizio del mese successivo. Ogni mese viene chiuso due ore dopo la sua fine e le sue quantità
vengono congelate: l’utilizzo registrato in ritardo compare nella pagina Utilizzo ma non viene mai fatturato.

Se disdici, l’organizzazione passa al piano gratuito alla fine del periodo di fatturazione. Non viene eliminato nulla.

### Limite di spesa {#spending-limit}

Con un piano che fattura l’eccedenza puoi impostare un **Limite di spesa** nella pagina Fatturazione: l’eccedenza
massima che vuoi pagare in un mese. Raggiungerlo ha lo stesso effetto di un tetto al trasferimento (vedi sotto).
Lascialo vuoto per non avere alcun limite.

## Quando raggiungi la quota di trasferimento {#when-you-reach-the-transfer-allowance}

| Dove sei | Cosa succede |
| --- | --- |
| 80% della quota | Gli amministratori vedono un banner. Nulla viene limitato. |
| 100%, con un piano con eccedenza | Gli amministratori vedono un banner. L’eccedenza inizia a essere conteggiata. Nulla viene limitato. |
| Il tetto (piano con tetto o limite di spesa raggiunto) | Nuovi tunnel e caricamenti vengono rifiutati fino al mese successivo. I tunnel aperti restano attivi ma vengono rallentati. |

In ogni caso **i dispositivi restano connessi**. Comandi, script, pianificazioni e monitoraggio continuano a
funzionare e i tunnel aperti non vengono mai interrotti. I limiti si azzerano all’inizio di ogni mese (UTC). Per
continuare subito, aumenta il limite di spesa o passa a un piano più grande.

## Se un pagamento non va a buon fine {#if-a-payment-fails}

Stripe ritenta il pagamento. Procy invia un’email agli amministratori e mostra loro un banner.

1. **I primi 14 giorni:** tutto continua a funzionare. Usa **Gestisci pagamento** per pagare.
2. **I 14 giorni successivi:** l’organizzazione è in **sola lettura**. Puoi accedere e vedere tutto, ma modifiche,
   nuovi job, tunnel e caricamenti vengono rifiutati e le pianificazioni vengono sospese. I dispositivi restano
   connessi e i tunnel aperti restano attivi.
3. **Dopo:** l’organizzazione può essere sospesa. Nessuno può accedere e i dispositivi non possono connettersi.

Il pagamento della fattura scaduta ripristina subito tutto.

## La pagina Utilizzo {#the-usage-page}

**Utilizzo e fatturazione → Utilizzo** nella navigazione mostra ciò che la tua organizzazione ha usato in un mese. Scegli il mese in alto. La
pagina viene aggiornata ogni pochi minuti.

- **Trasferimento**: il trasferimento dei tunnel e dei caricamenti, rispetto alla tua quota.
- **Dispositivi fatturabili**: il conteggio fatturabile fino a quel momento, con il giorno di picco e il numero massimo
  di dispositivi connessi contemporaneamente.
- **Job eseguiti** e **Caricamenti sui dispositivi**.
- **Trasferimento giornaliero**: il trasferimento per giorno UTC, suddiviso in dati verso di te, dati verso i
  dispositivi e caricamenti.
- **Dispositivi con più trasferimento**: i dispositivi che hanno spostato più dati questo mese. Usalo per scoprire cosa
  ha consumato la quota.
- **Altre misurazioni**: giorni-dispositivo, ore di connessione dei dispositivi e misurazioni del monitoraggio. Queste
  non vengono fatturate.
- **Spazio Procy**, se la tua organizzazione lo usa: **Spazio Procy, massimo archiviato**, **Spazio Procy, scaricato** e
  **Spazio Procy, richieste**. I tuoi bucket non vengono contati qui.

Il trasferimento si conta in byte di dati utili. Il sovraccarico di cifratura e protocolli non viene conteggiato.
