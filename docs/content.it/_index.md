---
title: "Procy: accesso remoto e gestione dei dispositivi"
draft: false
source_hash: 40a664ca5bad42d86650a2490fe423f79187cfe8dfc335f6a84bc463ed239e2b
---

![Procy: il procione astuto che fa passare un tunnel sicuro sotto un firewall fino a un server](/docs/images/procy-hero.svg)

Procy ti permette di raggiungere e gestire da remoto server, router e workstation, senza VPN, jump host né port
forwarding. Un piccolo client (`rport`) su ogni dispositivo si collega in uscita al server Procy (`rportd`) e
tiene aperta la connessione. Attraverso di essa puoi vedere la tua flotta di dispositivi, eseguire comandi e script,
pianificare job, aprire dal browser tunnel SSH, desktop remoto e web, e conservare segreti condivisi in una cassaforte.

![Come funziona Procy: amministratori e utenti raggiungono il server Procy tramite HTTPS; i client nelle reti private si collegano a esso in uscita attraverso il loro firewall e i tunnel viaggiano su quella connessione](/docs/images/procy-principle.svg)

Ogni connessione parte dal lato del dispositivo. Nulla nella rete del dispositivo deve accettare connessioni in
entrata. Le persone raggiungono i dispositivi tramite il proprio accesso a Procy, con il sito web o con il comando
[`procy`](/docs/api-and-cli/cli/), senza aprire una porta su internet. I tunnel possono anche collegare direttamente
due dispositivi, per esempio i terminali di un magazzino e il loro server ERP in sedi diverse.

**Novità di dicembre 2026:** connessioni tramite il tuo accesso come comportamento predefinito, porte pubbliche
regolabili per ogni organizzazione, tunnel tra dispositivi e un unico programma `procy` per ogni sistema. Vedi
[Novità](/docs/whats-new/).

## Scegli il tuo percorso {#choose-your-path}

**Procy in hosting.** Gestiamo noi il server per te su [procy.sh](https://procy.sh). Registrati con Google o Microsoft,
ottieni una prova gratuita, invita il tuo team e aggiungi dispositivi in pochi minuti.
{{< button relref="/hosted/getting-started" >}}Inizia su procy.sh{{< /button >}}

**Self-hosted.** Esegui lo stesso server open source su una tua macchina, con SQLite o Postgres, e su più nodi se ti
servono.
{{< button relref="/self-hosting/quick-start" >}}Guida rapida al self-hosting{{< /button >}}

Entrambe le varianti eseguono lo stesso software. La maggior parte delle pagine vale per tutte e due. Le pagine e le
sezioni che valgono solo per una di esse lo indicano all’inizio.

## Cosa trovi in questa documentazione {#whats-in-these-docs}

| Sezione | Cosa tratta |
| --- | --- |
| [Procy in hosting](/docs/hosted/) | Registrazione, organizzazioni, membri, autorizzazioni, fatturazione e regole del firewall per procy.sh. |
| [Dispositivi](/docs/devices/) | Installazione e associazione del client, chi può raggiungere un dispositivo, gruppi di dispositivi, tag ed etichette, stato degli aggiornamenti e monitoraggio. |
| [Tunnel e accesso remoto](/docs/remote-access/) | Tunnel SSH, RDP, VNC e web, su richiesta o permanenti, e i proxy nel browser. |
| [Comandi e automazione](/docs/automation/) | Comandi, script e libreria di script, pianificazioni, invio di file e la cassaforte. |
| [API e CLI](/docs/api-and-cli/) | Token API e autenticazione, l’API REST e la riga di comando `procy`. |
| [Self-hosting](/docs/self-hosting/) | Installare, proteggere e scalare il tuo server: HTTPS, Postgres, accesso con Google o Microsoft, 2FA. |

L’API REST è descritta nel [riferimento dell’API](/docs/api/).

{{< hint type=note >}}
I programmi, i pacchetti e i file di configurazione usano ancora i nomi `rport`: `rportd` (server), `rport` (client),
`/etc/rport/rportd.conf` e `/etc/rport/rport.conf`.
{{< /hint >}}

## Aiuto e feedback {#help-and-feedback}

- **Bug e richieste di funzionalità:** [apri una issue](https://github.com/pohcee/procy-server/issues) su GitHub.
- **Domande e chat:** unisciti al [Discord di Procy](https://discord.gg/uyTU7WkCrx).
- **Supporto per Procy in hosting:** [support@procy.sh](mailto:support@procy.sh).
- **Segnalazioni di sicurezza:** [security@procy.sh](mailto:security@procy.sh). Per favore non aprire una issue pubblica.

## Perché Procy? {#why-procy}

Ogni progetto ha bisogno di una mascotte, e la nostra è un procione: abile con le mani, attivo di notte e bravissimo a
infilarsi in posti che non avrebbe mai dovuto raggiungere. Proprio il lavoro di un tunnel remoto.

Il primo nome sul tavolo era **Cannie**. In inglese suona come *canny*, cioè scaltro, che è esattamente ciò che è un
procione, e suona anche come *can*, il bidone della spazzatura che ogni procione sa aprire. Purtroppo metà di internet
aveva avuto la stessa idea.

Così siamo passati al latino. Il genere del procione è *Procyon*, e *callidus* significa astuto o abile:
***Procyon callidus***, il procione astuto. Come bonus, Procyon è anche la stella più luminosa del *Canis Minor*, così
un po’ di Cannie sopravvive nel cielo notturno.

*Procyon callidus* è un po’ lungo da dire, così è diventato **Procy** (si pronuncia "PRÒ-si"). Suona molto come
*proxy*, e per uno strumento di tunnel e accesso remoto abbiamo deciso che è una funzionalità, non un bug.

## Licenza e riconoscimenti {#license-and-credits}

Procy è open source sotto la [GNU Affero General Public License v3.0](https://github.com/pohcee/procy-server/blob/main/LICENSE)
(AGPL-3.0-only). Se esegui una versione modificata come servizio di rete, devi offrirne il codice sorgente agli
utenti di quel servizio.

Procy prosegue i progetti open source rport e OpenRPort. Il loro codice è stato pubblicato sotto la licenza MIT ed è
incluso secondo i suoi termini originali. La nota di licenza si trova in
[LICENSES/MIT-rport-openrport.txt](https://github.com/pohcee/procy-server/blob/main/LICENSES/MIT-rport-openrport.txt),
e il file [NOTICE](https://github.com/pohcee/procy-server/blob/main/NOTICE) contiene i dettagli. Grazie a
[jpillora/chisel](https://github.com/jpillora/chisel) per le basi dei tunnel.
