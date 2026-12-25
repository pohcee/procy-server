---
title: "Utilizzo, piani e pagamenti (anteprima)"
weight: 100
slug: payment-provider
source_hash: 12dcccded15187600560aabf44481f37340b92e4dd4011473e200cc4d09e41ce
---
{{< toc >}}

Misura ciò che ogni organizzazione utilizza, assegna le organizzazioni a piani con limiti e incassa i pagamenti tramite Stripe, su un server in self-hosting con [organizzazioni](/docs/self-hosting/multi-tenancy/). È il modo in cui fattura [procy.sh](https://procy.sh) (per i suoi piani, vedi [fatturazione e utilizzo](/docs/hosted/billing-and-usage/)); un server per il tuo team non ne ha bisogno.

{{< hint type=caution title="Anteprima" >}}
Solo su [Postgres](/docs/self-hosting/postgres/). Ogni parte è disattivata per impostazione predefinita e si basa su quella precedente: `[metering]` conta l’utilizzo, `[billing]` (richiede `[metering]`) aggiunge piani, limiti e periodi mensili, e `[billing] provider = "stripe"` aggiunge i pagamenti. Un server senza di esse non usa route, job o tabelle di fatturazione.
{{< /hint >}}

Dopo averne attivata una qualsiasi, esegui ancora una volta `rportd migrate --grant-to <application role> --grant-device-to <device role>`: i ruoli hanno bisogno di diritti sulle funzioni tramite cui vengono scritti utilizzo e fatturazione. Un processo il cui ruolo non li ha si rifiuta di avviarsi.

In un [cluster](/docs/self-hosting/postgres/#run-several-nodes), imposta `[metering]` e `[billing]` su ogni processo, compresi i processi dei dispositivi: contano i byte dei tunnel e applicano i limiti di trasferimento. I job in background vengono eseguiti su un nodo alla volta.

## Misurazione dell’utilizzo {#usage-metering}

```toml
[metering]
  enabled = true
  flush_interval = "60s"          # ogni quanto ogni processo scrive i propri conteggi (da 5 s a 30 min)
  # hourly_retention = "2160h"    # utilizzo orario e trasferimento giornaliero per dispositivo, predefinito 90 giorni (almeno 10)
  # daily_retention = "18600h"    # utilizzo giornaliero e giorni-dispositivo, predefinito 25 mesi (almeno hourly_retention)
```

Ogni processo conta per organizzazione e per ora UTC:

| Metrica | Cosa |
| --- | --- |
| `tunnel_bytes_to_user`, `tunnel_bytes_to_device` | traffico dei tunnel, in entrambe le direzioni (porta, proxy HTTP, RDP/VNC, UDP) |
| `upload_bytes_to_devices` | i byte che ogni dispositivo legge di un caricamento (inviato a 100 dispositivi: contato 100 volte) |
| `api_bytes_out` | risposte dell’API alle richieste dell’organizzazione, websocket compresi; non i file statici |
| `jobs_command`, `jobs_script`, `jobs_library` | job avviati da un dispositivo (un job per più dispositivi conta una volta per dispositivo) |
| `device_seconds`, `devices_peak` | dispositivi connessi, campionati ogni 15 s: secondi-dispositivo per ora e il massimo contemporaneo |
| giorni-dispositivo | i dispositivi che hanno avuto una sessione in ogni giorno UTC, una volta per dispositivo indipendentemente da quanti nodi lo hanno visto |
| `monitoring_rows` | le misurazioni archiviate, contate una volta al giorno |
| `stream_bytes_to_user` | la parte di `tunnel_bytes_to_user` terminata sul server e proseguita come `api_bytes_out` (vedi sotto) |
| `desktop_seconds` | desktop remoti aperti sul sito web, registrati o meno |
| `recording_terminal_seconds`, `recording_desktop_seconds` | tempo registrato |
| `agent_calls` | chiamate di strumenti degli agenti AI eseguite |
| `recording_terminal_bytes`, `recording_desktop_bytes` | registrazioni archiviate, rilevate dalla manutenzione oraria: il valore più alto del giorno |
| `shared_storage_bytes` | byte conservati nello [spazio Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage), misurati ogni ora: il valore più alto del giorno |
| `shared_storage_download_bytes`, `shared_storage_requests` | byte scaricati dallo spazio Procy e richieste a esso, dai log di utilizzo del bucket |

Ogni processo scrive i propri conteggi ogni `flush_interval`, con una chiave univoca, così i tentativi ripetuti non contano mai due volte. I processi dei dispositivi li inviano tramite la propria coda di uscita.

Gli amministratori vedono l’utilizzo della propria organizzazione nella pagina **Utilizzo** (`GET /api/v1/usage?from&to&granularity=
hour|day|month`); gli operatori vedono quello di ogni organizzazione nella console (`GET /api/v1/operator/usage` e `/operator/organizations/{id}/usage`). Con la misurazione attiva, ogni tunnel nell’API mostra anche i byte trasferiti fino a quel momento.

Quanto è precisa:

* I byte sono byte di payload: l’overhead di TLS, websocket e SSH (circa 5–10 %) non viene contato.
* Un processo che si interrompe perde al massimo un intervallo di flush di conteggi più ciò che la sua coda di uscita non ha inviato. Le perdite portano solo a contare meno.
* `devices_peak` è il conteggio più alto di un singolo nodo, non del cluster; i giorni-dispositivo e `device_seconds` si sommano correttamente tra i nodi.
* I byte archiviati vengono riportati in byte-mese: il valore più alto di ogni giorno diviso per i giorni del suo mese, sommato. Un GiB conservato per un mese intero è un GiB-mese, qualunque sia il valore più alto del mese. Un giorno in cui la manutenzione non è stata eseguita conta come nulla archiviato.
* Un nodo della versione 0.37 nel cluster non conta nessuna delle nuove metriche. I flussi che lo attraversano contano due volte nella stima del traffico in uscita finché tutti i nodi non sono aggiornati.

### Stime dei costi per gli operatori {#cost-estimates-for-operators}

La pagina dell’utilizzo per gli operatori stima quanto ti costa ogni organizzazione, come base per i tuoi prezzi. È una stima riservata agli operatori della piattaforma: non viene fatturato nulla in base a essa e le organizzazioni non vedono mai le tariffe né i costi.

```toml
[metering]
  enabled = true
  egress_cost_per_gib = 0.12              # USD per GiB inviato all’esterno dai server
  database_cost_per_gib_month = 0.17      # USD per GiB-mese nel database: registrazioni dei terminali
  object_cost_per_gib_month = 0.02        # USD per GiB-mese fuori dal database: registrazioni dei desktop, spazio Procy
  [metering.fixed_monthly_costs]          # USD al mese non causati da nessuna organizzazione da sola, mostrati a parte
    servers = 26.00
    database = 30.00
    load_balancer = 18.00
```

Le tariffe non hanno valori predefiniti: i prezzi variano in base al provider e alla regione, e una tariffa ipotizzata mostrerebbe un costo sbagliato. Una parte senza tariffa non mostra alcun costo, e lo stesso vale per il totale, finché non ne imposti una; nella pagina puoi anche provare altre tariffe. `egress_cost_per_gib` ripiega su `[billing] egress_cost_per_gib`. Usa i prezzi di listino attuali del tuo provider, in USD, tra 0 e 1000. I nomi dei costi fissi sono composti da lettere minuscole, cifre, spazi, `.`, `_` o `-`; al massimo 20.

Cosa conta ogni parte:

* **Traffico in uscita** è tutto ciò che i server inviano all’esterno, una volta sola: byte dei tunnel in entrambe le direzioni, caricamenti letti dai dispositivi e byte dell’API (il sito web, l’API, `procy connect`), senza `stream_bytes_to_user`: i byte di terminali, desktop e unità sul sito web, di `procy connect` e degli strumenti HTTP degli agenti arrivano dal dispositivo e il server li inoltra come byte dell’API, quindi sommarli entrambi li conterebbe due volte. Il traffico tra i nodi e le fasce gratuite non vengono considerati.
* **Database** sono le registrazioni dei terminali archiviate, in GiB-mese.
* **Object storage** sono le registrazioni dei desktop e i file nello spazio Procy archiviati, in GiB-mese. I download e
  le richieste dello spazio Procy vengono misurati, ma qui non hanno una tariffa.

I costi fissi vengono elencati a parte e non vengono mai ripartiti tra le organizzazioni. La pagina esporta le cifre in CSV.

Tornare alla versione 0.37 non richiede nulla per la misurazione: le funzioni del database rispondono come prima per ogni metrica che la 0.37 conosce, e la 0.37 ignora le nuove metriche e le impostazioni dei costi.

## Piani e limiti {#plans-and-limits}

```toml
[billing]
  enabled = true
  provider = "none"                      # piani, limiti e periodi senza pagamenti
  plans_file = "/etc/rport/plans.toml"   # privato: nomi, prezzi, franchigie, tariffe
  overage_review_above = 100.00          # trattiene per un operatore un mese chiuso con un’eccedenza superiore (USD)
  # implausible_growth_factor = 20       # non applica il tetto in base a un’ora pari a questo multiplo dell’ora media del mese
  # egress_cost_per_gib = 0.13           # valore di riserva di [metering] egress_cost_per_gib
```

Quando la fatturazione viene attivata, ogni organizzazione senza un record di fatturazione ne riceve uno sul piano gratuito, ma senza un piano scelto: viene misurata e mostrata, senza limiti di trasferimento, e il suo limite di dispositivi resta invariato. Una volta che un operatore ne imposta il piano, si applicano i limiti del piano e il limite di dispositivi segue il piano. Un limite di dispositivi impostato a mano in seguito (`rportd org set-limit`) viene mantenuto finché il piano non cambia. Le nuove organizzazioni create dalla registrazione partono con la prova.

### Il file dei piani {#the-plans-file}

I numeri sono segnaposto. Le dimensioni sono `B`, `KiB` … `TiB` (oppure `KB` … `TB`), le velocità sono in bit al secondo (`kbit`, `Mbit`, `Gbit`), i prezzi sono in USD. Le chiavi sconosciute vengono rifiutate.

```toml
free_plan = "free"            # le organizzazioni senza record sono su questo piano; nessun prezzo, overage = "cap"

[trial]                       # la prova di una nuova organizzazione; limitata così finché non è registrato un metodo di pagamento
  plan = "team"
  days = 14
  max_clients = 25
  transfer = "25GiB"

[[plan]]
  id = "free"
  name = "Free"
  max_clients = 10            # il limite di dispositivi segue il piano
  transfer_base = "10GiB"
  overage = "cap"             # il tetto rigido si applica a hard_cap percento (predefinito 100)
  tunnel_rate_limit = "2Mbit" # ogni connessione di tunnel, in ogni direzione
  throttle_rate = "256kbit"   # oltre il tetto rigido

[[plan]]
  id = "team"
  name = "Team"
  base_price = 49.00          # al mese, comprende included_devices
  included_devices = 50
  price_per_device = 0.80     # ogni dispositivo fatturabile oltre quelli inclusi
  transfer_base = "250GiB"    # franchigia = base + per dispositivo × dispositivi fatturabili
  transfer_per_device = "5GiB"
  overage = "bill"            # oltre la franchigia: overage_price_per_gib; nessun tetto rigido salvo un limite di spesa
  overage_price_per_gib = 0.20
  soft_cap = 80               # percento: gli amministratori ricevono un avviso
  provider_prices = { base = "price_…", devices = "price_…", overage = "price_…" }   # solo Stripe
```

Il catalogo pubblico dei piani per una home page è `GET /api/v1/plans` (senza id del provider).

### Stato di fatturazione {#billing-status}

| Stato | Addebitato | Note |
| --- | --- | --- |
| `paying` | sì | il valore predefinito; sul piano gratuito non è nulla |
| `trial` | no, fino a `trial_ends_at` | poi pagante sullo stesso piano con un metodo di pagamento, altrimenti il piano gratuito |
| `exempt` | mai | richiede un motivo; `exempt_limits = "plan"` mantiene i limiti del piano, `"none"` li rimuove |
| `comped` | no, fino a `comped_until` (l’ultimo giorno gratuito) | poi come una prova che termina |

Gli operatori impostano piani e stati nella console o nella CLI; ogni modifica viene scritta nei registri di audit di `_system` e dell’organizzazione:

```shell
rportd org set-plan acme team
rportd org set-billing acme trial --trial-ends 2026-12-08
rportd org set-billing partner exempt --reason "reseller partner" --exempt-limits none
rportd org set-billing acme comped --comped-until 2027-03-31 --reason "launch customer"
rportd org lift-cap acme --until 2026-12-01      # oppure --end, --extra-transfer 50GiB, --clear-fail-open
rportd org billing [acme]                        # tutte le organizzazioni, o una con i suoi periodi chiusi
rportd org approve-period acme 2026-11           # sblocca un periodo trattenuto
```

### Limiti di trasferimento {#transfer-limits}

Ogni 5 minuti un nodo confronta il trasferimento di questo mese di ogni organizzazione (byte dei tunnel in entrambe le direzioni più byte dei caricamenti) con la sua franchigia:

| Stato | Quando | Effetto |
| --- | --- | --- |
| `normal` | sotto il tetto morbido | nessuno |
| `soft` | a `soft_cap` percento | gli amministratori ricevono un avviso |
| `over` | oltre il 100 % su un piano che fattura l’eccedenza | avviso; l’eccedenza si accumula |
| `capped` | al tetto rigido | avviso; tunnel rallentati a `throttle_rate`; nuovi tunnel e caricamenti ricevono 403 `ERR_CODE_TRANSFER_LIMIT` |

Il tetto rigido è `hard_cap` percento sui piani `cap` (Free, e prove senza metodo di pagamento), e il limite di spesa dell’organizzazione sui piani che fatturano l’eccedenza. Gli amministratori impostano un limite di spesa nella pagina **Fatturazione** (`PUT /api/v1/billing/spending-limit`).

Le sessioni dei dispositivi non vengono mai chiuse e i tunnel aperti non vengono mai interrotti: comandi, script, pianificazioni, monitoraggio e aggiornamenti continuano a funzionare. Ogni connessione di tunnel è inoltre soggetta al `tunnel_rate_limit` del piano, per direzione e per nodo. Gli avvisi vengono inviati via email una volta per tipo e per mese; le prove e i periodi omaggio senza metodo di pagamento vengono annunciati 14 e 3 giorni prima della loro fine.

**In caso di dubbio non blocca.** Il tetto rigido non viene applicato mentre la misurazione è ferma (l’utilizzo più recente di un’organizzazione è più vecchio di 2 ore), oppure quando l’ultima ora di un’organizzazione ha trasferito più di `implausible_growth_factor` volte la sua ora media (almeno 10 GiB). In questi casi lo stato è `over`, con `fail_open` che ne indica il motivo. Un mese in cui il blocco non è stato applicato resta così finché un operatore non lo ha controllato ed esegue `rportd org lift-cap <id> --clear-fail-open`; gli operatori ricevono un’email una volta per organizzazione e mese. Un processo che non riesce a leggere i limiti mantiene gli ultimi per un’ora, poi applica solo le velocità per tunnel.

### Periodi di fatturazione {#billing-periods}

Due ore dopo la fine di un mese (UTC), il mese viene chiuso per ogni organizzazione con quantità congelate: dispositivi fatturabili (la media dei conteggi giornalieri dei dispositivi, arrotondata per eccesso) e il giorno di picco, il trasferimento per tipo, la franchigia e l’eccedenza (in GiB interi, arrotondati per eccesso), e gli importi ai prezzi del piano. Il primo mese viene calcolato in proporzione dal giorno di inizio della fatturazione. L’utilizzo che arriva dopo la chiusura viene mostrato ma mai fatturato. Un mese viene chiuso con lo stato e il piano in vigore alla sua fine.

| Stato del periodo | Significato |
| --- | --- |
| `ready` | da addebitare |
| `held` | eccedenza oltre `overage_review_above`; attende l’approvazione di un operatore |
| `not_charged` | prova o omaggio per tutto il mese, oppure nulla da addebitare |
| `never_charged` | esente |
| `reported` | inviato al provider di pagamento |

Gli amministratori vedono il proprio piano, l’utilizzo rispetto alla franchigia e i periodi chiusi nella pagina **Fatturazione** (`GET /api/v1/billing`, `/billing/periods`). Gli operatori vedono quelli di ogni organizzazione nella console (`/api/v1/operator/billing…`). I record di fatturazione di un’organizzazione eliminata vengono conservati, scollegati, a fini contabili.

## Pagamenti con Stripe {#payments-with-stripe}

Con `provider = "stripe"`, le organizzazioni con un piano a pagamento pagano tramite Stripe. L’utilizzo misurato dal server resta il riferimento: il server comunica a Stripe ogni mese chiuso e Stripe lo trasforma in una fattura, incassa il denaro e calcola l’imposta sulle vendite. Le organizzazioni esenti non vengono mai inviate a Stripe.

```toml
[billing]
  enabled = true
  provider = "stripe"
  plans_file = "/etc/rport/plans.toml"
  stripe_secret_key_file = "/run/secrets/stripe-key"          # chiave segreta o con restrizioni
  stripe_webhook_secret_file = "/run/secrets/stripe-webhook"   # il segreto di firma dell’endpoint, whsec_…
  return_url = "https://procy.example.com/billing"             # il checkout e il portale ritornano qui
  # stripe_automatic_tax = true                                # Stripe Tax nel checkout (attivo per impostazione predefinita)
  # grace_days = 14                                            # servizio completo dopo un pagamento non riuscito
  # read_only_days = 14                                        # poi sola lettura, poi proposta di sospensione
```

I segreti vengono letti solo da file, mai dal file di configurazione, dal database o dall’interfaccia, e non vengono mai registrati nei log. In un cluster solo i processi dell’API hanno bisogno delle impostazioni di Stripe; i processi dei dispositivi mantengono `provider = "none"`.

### Configurare Stripe {#set-up-stripe}

Il server crea clienti, sessioni di checkout, sessioni del portale ed eventi dei meter. Non crea mai prodotti, prezzi o meter; configurali tu:

1. **Meter**, uno per metrica, aggregazione *sum*, chiavi del payload predefinite (`stripe_customer_id`, `value`): dispositivi aggiuntivi (i dispositivi fatturabili oltre quelli inclusi nel piano) e GiB di eccedenza. Tutti i piani possono condividerli.
2. **Prezzi** per piano: un prezzo base mensile con licenza, e prezzi a consumo per i dispositivi aggiuntivi e l’eccedenza, collegati ai meter. Inserisci i loro id nei `provider_prices` del piano.
3. **Un endpoint webhook** su `https://<server>/api/v1/billing/webhook` con gli eventi `checkout.session.completed`, `customer.subscription.created`, `customer.subscription.updated`, `customer.subscription.deleted`, `customer.subscription.trial_will_end`, `invoice.paid` e `invoice.payment_failed`. Fissalo su una versione dell’API della serie di release del server (`2026-10-28.endive` o una versione `.endive` successiva): gli eventi di un’altra serie vengono rifiutati con 400 e ritentati da Stripe.
4. **Un periodo di tolleranza per la finalizzazione delle fatture** (Billing → Invoice settings) di **almeno 6 ore** (fino a 72) per le fatture di ciclo di abbonamento con prezzi a consumo. L’utilizzo compare in una fattura mensile solo se arriva prima della finalizzazione della fattura, per impostazione predefinita un’ora dopo la fine del mese; il server chiude il mese due ore dopo la sua fine e lo comunica entro i successivi 15 minuti. Senza questa impostazione, l’utilizzo viene registrato in Stripe ma non fatturato.
5. **Le registrazioni di Stripe Tax** per i luoghi in cui riscuoti le imposte, e il **portale clienti** (metodi di pagamento, fatture, partite IVA, disdetta). I cambi di piano passano per il server, così i limiti cambiano insieme al prezzo.

### Come funziona {#how-it-works}

* **Checkout.** L’amministratore di un’organizzazione sceglie un piano nella pagina **Fatturazione**. Il server crea il cliente Stripe e un checkout di abbonamento, con il ciclo di fatturazione ancorato al 1° del mese successivo (UTC) e il primo mese parziale calcolato in proporzione, Stripe Tax attivo, indirizzo di fatturazione e partite IVA raccolti. Con un abbonamento attivo, un nuovo piano sostituisce subito i prezzi dell’abbonamento.
* **Utilizzo a consuntivo.** Per ogni periodo chiuso pronto per l’addebito, un evento di meter per organizzazione e metrica (dispositivi aggiuntivi, GiB di eccedenza) con l’identificatore `procy:<organization>:<metric>:<YYYY-MM-01>`. Le quantità pari a zero non vengono inviate; i periodi trattenuti attendono un operatore.
* **Riconciliazione.** Ogni giorno, ogni comunicazione viene confrontata con il riepilogo degli eventi dei meter di Stripe: se coincide è `confirmed`; se dopo 6 ore non c’è nulla, viene inviata di nuovo con lo stesso identificatore; qualsiasi altra cosa è un `mismatch` per gli operatori, mai corretto automaticamente.
* **I webhook** non hanno una sessione: l’intestazione `Stripe-Signature` viene verificata (5 minuti di tolleranza) prima di analizzare qualsiasi cosa. L’id di ogni evento viene registrato nella stessa transazione che lo applica, quindi una ripetizione non modifica nulla e un errore viene ritentato da Stripe. Gli eventi di abbonamento fuori ordine vengono ignorati. Le modifiche vengono registrate nell’audit con l’attore `billing:stripe` e l’id dell’evento.
* **Solleciti.** Un pagamento non riuscito avvia `grace_days` di servizio completo e invia un’email agli amministratori dell’organizzazione. Poi l’organizzazione passa in **sola lettura**: gli utenti accedono e vedono tutto, ma ogni modifica viene rifiutata con 403 `ERR_CODE_BILLING_READ_ONLY` (niente nuovi job, tunnel, caricamenti o modifiche di configurazione; le esecuzioni pianificate vengono sospese). I dispositivi restano connessi, i tunnel aperti restano attivi e il portale clienti continua a funzionare. Dopo altri `read_only_days`, la **sospensione viene proposta** agli operatori, che la confermano. Un pagamento riuscito ripristina subito tutto. Un abbonamento disdetto sposta l’organizzazione sul piano gratuito, mai alla sospensione.

### API {#api}

| Metodo | Percorso | Per |
| --- | --- | --- |
| `POST` | `/billing/webhook` | Stripe (firma verificata, nessuna sessione) |
| `GET` | `/billing/payment` | amministratori: abbonamento, metodo di pagamento, stato di eventuali insoluti |
| `GET` | `/billing/invoices?limit` | amministratori: le fatture più recenti, con i link alle pagine di Stripe |
| `POST` | `/billing/portal` | amministratori: un link al portale clienti di Stripe |
| `POST` | `/billing/checkout` `{"plan": "team"}` | amministratori: un link di checkout, oppure il piano modificato direttamente |
| `GET` | `/operator/billing/provider/accounts` | operatori: cliente, abbonamento e stato dei solleciti di ogni organizzazione |
| `GET` | `/operator/billing/provider/reports?period=YYYY-MM` | operatori: l’utilizzo comunicato e la sua riconciliazione |
| `GET` | `/operator/billing/provider/stats` | operatori: i contatori dei webhook e delle comunicazioni di questo nodo |
| `POST` | `/operator/billing/provider/accounts/{id}/restore` | operatori: uscita dalla sola lettura senza un pagamento |
| `POST` | `/operator/billing/provider/accounts/{id}/confirm-suspension` | operatori: sospendere un’organizzazione la cui sospensione è stata proposta |
