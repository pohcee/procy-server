---
title: "Nutzung, Tarife und Zahlungen (Vorschau)"
weight: 100
slug: payment-provider
source_hash: 12dcccded15187600560aabf44481f37340b92e4dd4011473e200cc4d09e41ce
---
{{< toc >}}

Messen Sie, was jede Organisation nutzt, ordnen Sie Organisationen Tarifen mit Grenzen zu und ziehen Sie Zahlungen über
Stripe ein, auf einem selbst gehosteten Server mit [Organisationen](/docs/self-hosting/multi-tenancy/). So rechnet
[procy.sh](https://procy.sh) ab (zu seinen Tarifen siehe [Abrechnung und Nutzung](/docs/hosted/billing-and-usage/)); ein
Server für Ihr eigenes Team braucht das nicht.

{{< hint type=caution title="Vorschau" >}}
Nur auf [Postgres](/docs/self-hosting/postgres/). Jeder Teil ist standardmäßig ausgeschaltet und baut auf dem vorherigen
auf: `[metering]` zählt die Nutzung, `[billing]` (braucht `[metering]`) fügt Tarife, Grenzen und monatliche
Abrechnungszeiträume hinzu, und `[billing] provider = "stripe"` fügt Zahlungen hinzu. Ein Server ohne sie verwendet
keine Abrechnungsrouten, -aufgaben oder -tabellen.
{{< /hint >}}

Nachdem Sie einen davon eingeschaltet haben, führen Sie `rportd migrate --grant-to <application role>
--grant-device-to <device role>` noch einmal aus: Die Rollen brauchen Rechte an den Funktionen, über die Nutzung und Abrechnung
geschrieben werden. Ein Prozess, dessen Rolle sie fehlen, verweigert den Start.

In einem [Cluster](/docs/self-hosting/postgres/#run-several-nodes) setzen Sie `[metering]` und `[billing]` für jeden
Prozess, Geräteprozesse eingeschlossen: Sie zählen Tunnelbytes und setzen Übertragungsgrenzen durch. Die
Hintergrundaufgaben laufen jeweils auf einem Knoten.

## Nutzungsmessung {#usage-metering}

```toml
[metering]
  enabled = true
  flush_interval = "60s"          # wie oft jeder Prozess seine Zählungen schreibt (5 s bis 30 min)
  # hourly_retention = "2160h"    # stündliche Nutzung und tägliche Übertragung pro Gerät, Standard 90 Tage (mindestens 10)
  # daily_retention = "18600h"    # tägliche Nutzung und Gerätetage, Standard 25 Monate (mindestens hourly_retention)
```

Jeder Prozess zählt pro Organisation und UTC-Stunde:

| Messgröße | Was |
| --- | --- |
| `tunnel_bytes_to_user`, `tunnel_bytes_to_device` | Tunnelverkehr in beide Richtungen (Port, HTTP-Proxy, RDP/VNC, UDP) |
| `upload_bytes_to_devices` | die Bytes, die jedes Gerät von einem Upload liest (an 100 Geräte gesendet: 100-mal gezählt) |
| `api_bytes_out` | API-Antworten auf die Anfragen der Organisation, WebSockets eingeschlossen; keine statischen Dateien |
| `jobs_command`, `jobs_script`, `jobs_library` | Aufträge, die ein Gerät gestartet hat (ein Auftrag für mehrere Geräte zählt einmal pro Gerät) |
| `device_seconds`, `devices_peak` | verbundene Geräte, alle 15 s erfasst: Gerätesekunden pro Stunde und die meisten gleichzeitig |
| Gerätetage | die Geräte, die an einem UTC-Tag eine Sitzung hatten, einmal pro Gerät, egal wie viele Knoten es gesehen haben |
| `monitoring_rows` | die gespeicherten Messwerte, einmal täglich gezählt |
| `stream_bytes_to_user` | der Teil von `tunnel_bytes_to_user`, der am Server endete und als `api_bytes_out` weiterging (siehe unten) |
| `desktop_seconds` | auf der Website geöffnete Remotedesktops, aufgezeichnet oder nicht |
| `recording_terminal_seconds`, `recording_desktop_seconds` | aufgezeichnete Zeit |
| `agent_calls` | ausgeführte Tool-Aufrufe von KI-Agenten |
| `recording_terminal_bytes`, `recording_desktop_bytes` | gespeicherte Aufzeichnungen, erfasst bei der stündlichen Wartung: der höchste Wert des Tages |
| `shared_storage_bytes` | im [Procy-Speicher](/docs/self-hosting/fine-tuning-the-server/#procy-storage) gehaltene Bytes, stündlich gemessen: der höchste Wert des Tages |
| `shared_storage_download_bytes`, `shared_storage_requests` | aus dem Procy-Speicher geladene Bytes und Anfragen daran, aus den Nutzungsprotokollen des Buckets |

Jeder Prozess schreibt seine Zählungen alle `flush_interval` mit einem eindeutigen Schlüssel, sodass Wiederholungen nie
doppelt zählen. Geräteprozesse liefern sie über ihren Ausgang.

Administratoren sehen die Nutzung ihrer Organisation auf der Seite **Nutzung** (`GET /api/v1/usage?from&to&granularity=
hour|day|month`); Betreiber sehen die aller Organisationen in der Konsole (`GET /api/v1/operator/usage` und
`/operator/organizations/{id}/usage`). Bei eingeschalteter Messung zeigt jeder Tunnel in der API außerdem seine
bisherigen Bytes.

Wie genau das ist:

* Bytes sind Nutzdatenbytes: TLS-, WebSocket- und SSH-Rahmen (etwa 5–10 %) werden nicht gezählt.
* Ein Prozess, der abstürzt, verliert höchstens die Zählungen eines Schreibintervalls plus das, was sein Ausgang nicht
  ausgeliefert hat. Verluste führen nur zu Unterzählung.
* `devices_peak` ist die höchste Zahl eines Knotens, nicht des Clusters; Gerätetage und `device_seconds` werden über Knoten hinweg korrekt addiert.
* Gespeicherte Bytes werden in Byte-Monaten angegeben: der höchste Wert jedes Tages, geteilt durch die Tage seines
  Monats, aufsummiert. Ein GiB, das einen ganzen Monat lang gespeichert ist, ist ein GiB-Monat, unabhängig vom höchsten
  Wert des Monats. Ein Tag, an dem die Wartung nicht lief, zählt als nichts gespeichert.
* Ein Knoten der Version 0.37 im Cluster zählt keine der neuen Messgrößen. Datenströme über ihn zählen in der Schätzung
  des ausgehenden Verkehrs doppelt, bis jeder Knoten aktualisiert ist.

### Kostenschätzungen für Betreiber {#cost-estimates-for-operators}

Die Nutzungsseite für Betreiber schätzt, was Sie jede Organisation kostet, als Grundlage für Ihre Preise. Es ist eine
Schätzung nur für die Plattformbetreiber: Damit wird nichts abgerechnet, und Organisationen sehen weder die Sätze noch
die Kosten.

```toml
[metering]
  enabled = true
  egress_cost_per_gib = 0.12              # USD pro GiB, das die Server nach außen senden
  database_cost_per_gib_month = 0.17      # USD pro GiB-Monat in der Datenbank: Terminal-Aufzeichnungen
  object_cost_per_gib_month = 0.02        # USD pro GiB-Monat außerhalb der Datenbank: Desktop-Aufzeichnungen, Procy-Speicher
  [metering.fixed_monthly_costs]          # USD pro Monat, die keine Organisation allein verursacht, getrennt ausgewiesen
    servers = 26.00
    database = 30.00
    load_balancer = 18.00
```

Die Sätze haben keine Standardwerte: Preise unterscheiden sich nach Anbieter und Region, und ein geschätzter Satz würde
falsche Kosten zeigen. Ein Teil ohne Satz zeigt keine Kosten, und die Summe ebenso wenig, bis Sie einen setzen; auf der
Seite können Sie auch andere Sätze ausprobieren. `egress_cost_per_gib` greift ersatzweise auf `[billing]
egress_cost_per_gib` zurück. Verwenden Sie die aktuellen Listenpreise Ihres Anbieters, in USD, zwischen 0 und 1000.
Namen fester Kosten bestehen aus Kleinbuchstaben, Ziffern, Leerzeichen, `.`, `_` oder `-`; höchstens 20.

Was jeder Teil zählt:

* **Ausgehender Verkehr** ist alles, was die Server nach außen senden, einmal: Tunnelbytes in beide Richtungen, von
  Geräten gelesene Uploads und API-Bytes (die Website, die API, `procy connect`), ohne `stream_bytes_to_user`: Die Bytes
  von Terminals, Desktops und Laufwerken auf der Website, von `procy connect` und den HTTP-Tools von Agenten kommen vom
  Gerät herein, und der Server sendet sie als API-Bytes weiter, sodass das Addieren beider sie doppelt zählen würde.
  Verkehr zwischen Knoten und kostenlose Kontingente werden nicht berücksichtigt.
* **Datenbank** sind die gespeicherten Terminal-Aufzeichnungen, in GiB-Monaten.
* **Objektspeicher** sind die gespeicherten Desktop-Aufzeichnungen und Dateien im Procy-Speicher, in GiB-Monaten. Die
  Downloads und Anfragen des Procy-Speichers werden gemessen, haben hier aber keinen Satz.

Feste Kosten werden getrennt aufgeführt und nie auf Organisationen verteilt. Die Seite exportiert die Zahlen als CSV.

Die Rückkehr zu 0.37 erfordert für die Messung nichts: Die Datenbankfunktionen antworten für jede Messgröße, die 0.37
kennt, wie bisher, und 0.37 ignoriert die neuen Messgrößen und die Kosteneinstellungen.

## Tarife und Grenzen {#plans-and-limits}

```toml
[billing]
  enabled = true
  provider = "none"                      # Tarife, Grenzen und Zeiträume ohne Zahlungen
  plans_file = "/etc/rport/plans.toml"   # privat: Namen, Preise, Kontingente, Raten
  overage_review_above = 100.00          # einen abgeschlossenen Monat mit mehr Mehrverbrauch (USD) für einen Betreiber zurückhalten
  # implausible_growth_factor = 20       # nicht begrenzen bei einer Stunde, die so viel mal größer ist als die durchschnittliche Stunde des Monats
  # egress_cost_per_gib = 0.13           # Ersatzwert für [metering] egress_cost_per_gib
```

Wird die Abrechnung eingeschaltet, bekommt jede Organisation ohne Abrechnungsdatensatz einen im kostenlosen Tarif, aber
ohne gewählten Tarif: Sie wird gemessen und angezeigt, ohne Übertragungsgrenzen, und ihr Gerätelimit bleibt unverändert.
Sobald ein Betreiber ihren Tarif festlegt, gelten die Grenzen des Tarifs, und das Gerätelimit folgt dem Tarif. Ein
danach von Hand gesetztes Gerätelimit (`rportd org set-limit`) bleibt bestehen, bis sich der Tarif ändert. Neue
Organisationen aus der Registrierung beginnen mit der Testphase.

### Die Tarifdatei {#the-plans-file}

Die Zahlen sind Platzhalter. Größen sind `B`, `KiB` … `TiB` (oder `KB` … `TB`), Raten sind Bit pro Sekunde (`kbit`,
`Mbit`, `Gbit`), Preise sind in USD. Unbekannte Schlüssel werden abgelehnt.

```toml
free_plan = "free"            # Organisationen ohne Datensatz sind darin; kein Preis, overage = "cap"

[trial]                       # die Testphase einer neuen Organisation; so begrenzt, bis eine Zahlungsmethode hinterlegt ist
  plan = "team"
  days = 14
  max_clients = 25
  transfer = "25GiB"

[[plan]]
  id = "free"
  name = "Free"
  max_clients = 10            # das Gerätelimit folgt dem Tarif
  transfer_base = "10GiB"
  overage = "cap"             # die harte Grenze gilt bei hard_cap Prozent (Standard 100)
  tunnel_rate_limit = "2Mbit" # jede Tunnelverbindung, jede Richtung
  throttle_rate = "256kbit"   # jenseits der harten Grenze

[[plan]]
  id = "team"
  name = "Team"
  base_price = 49.00          # pro Monat, enthält included_devices
  included_devices = 50
  price_per_device = 0.80     # jedes abrechenbare Gerät darüber
  transfer_base = "250GiB"    # Kontingent = Basis + pro Gerät × abrechenbare Geräte
  transfer_per_device = "5GiB"
  overage = "bill"            # jenseits des Kontingents: overage_price_per_gib; keine harte Grenze außer einem Ausgabenlimit
  overage_price_per_gib = 0.20
  soft_cap = 80               # Prozent: die Administratoren werden benachrichtigt
  provider_prices = { base = "price_…", devices = "price_…", overage = "price_…" }   # nur Stripe
```

Der öffentliche Tarifkatalog für eine Startseite ist `GET /api/v1/plans` (ohne IDs des Anbieters).

### Abrechnungsstatus {#billing-status}

| Status | Berechnet | Hinweise |
| --- | --- | --- |
| `paying` | ja | der Standard; im kostenlosen Tarif ist das nichts |
| `trial` | nein, bis `trial_ends_at` | danach zahlend im selben Tarif mit Zahlungsmethode, sonst der kostenlose Tarif |
| `exempt` | nie | braucht einen Grund; `exempt_limits = "plan"` behält die Grenzen des Tarifs, `"none"` hebt sie auf |
| `comped` | nein, bis `comped_until` (der letzte kostenlose Tag) | danach wie eine endende Testphase |

Betreiber legen Tarife und Status in der Konsole oder per CLI fest; jede Änderung wird in die Audit-Protokolle von `_system` und der Organisation geschrieben:

```shell
rportd org set-plan acme team
rportd org set-billing acme trial --trial-ends 2026-12-08
rportd org set-billing partner exempt --reason "reseller partner" --exempt-limits none
rportd org set-billing acme comped --comped-until 2027-03-31 --reason "launch customer"
rportd org lift-cap acme --until 2026-12-01      # oder --end, --extra-transfer 50GiB, --clear-fail-open
rportd org billing [acme]                        # alle Organisationen oder eine mit ihren abgeschlossenen Zeiträumen
rportd org approve-period acme 2026-11           # einen zurückgehaltenen Zeitraum freigeben
```

### Übertragungsgrenzen {#transfer-limits}

Alle 5 Minuten vergleicht ein Knoten die Übertragung jeder Organisation in diesem Monat (Tunnelbytes in beide Richtungen
plus Upload-Bytes) mit ihrem Kontingent:

| Zustand | Wann | Wirkung |
| --- | --- | --- |
| `normal` | unter der weichen Grenze | keine |
| `soft` | bei `soft_cap` Prozent | die Administratoren werden benachrichtigt |
| `over` | über 100 % in einem Tarif, der Mehrverbrauch abrechnet | Benachrichtigung; Mehrverbrauch fällt an |
| `capped` | an der harten Grenze | Benachrichtigung; Tunnel auf `throttle_rate` gedrosselt; neue Tunnel und Uploads erhalten 403 `ERR_CODE_TRANSFER_LIMIT` |

Die harte Grenze ist `hard_cap` Prozent bei Tarifen mit `cap` (Free und Testphasen ohne Zahlungsmethode) und das
Ausgabenlimit der Organisation bei Tarifen, die Mehrverbrauch abrechnen. Administratoren legen ein Ausgabenlimit auf der
Seite **Abrechnung** fest (`PUT /api/v1/billing/spending-limit`).

Gerätesitzungen werden nie geschlossen und offene Tunnel nie getrennt: Befehle, Skripte, Zeitpläne, Monitoring und
Updates funktionieren weiter. Jede Tunnelverbindung wird außerdem auf das `tunnel_rate_limit` des Tarifs begrenzt, pro
Richtung und pro Knoten. Benachrichtigungen werden einmal pro Art und Monat per E-Mail gesendet; Testphasen und
kostenlose Zeiträume ohne Zahlungsmethode werden 14 und 3 Tage vor ihrem Ende angekündigt.

**Im Zweifel bleibt es offen.** Die harte Grenze wird nicht angewendet, solange die Messung stockt (die neueste Nutzung
einer Organisation ist älter als 2 Stunden) oder wenn die letzte Stunde einer Organisation mehr als
`implausible_growth_factor`-mal so viel übertragen hat wie ihre durchschnittliche Stunde (mindestens 10 GiB). Der
Zustand ist dann `over`, und `fail_open` nennt den Grund. Ein Monat, in dem das geschah, bleibt offen, bis ein Betreiber
ihn geprüft und `rportd org lift-cap <id> --clear-fail-open` ausgeführt hat; die Betreiber erhalten einmal pro
Organisation und Monat eine E-Mail. Ein Prozess, der die Grenzen nicht lesen kann, behält die letzten eine Stunde lang
und wendet danach nur die Raten pro Tunnel an.

### Abrechnungszeiträume {#billing-periods}

Zwei Stunden nach Monatsende (UTC) wird der Monat für jede Organisation mit festgeschriebenen Mengen abgeschlossen:
abrechenbare Geräte (der Durchschnitt der täglichen Gerätezahlen, aufgerundet) und der Spitzentag, die Übertragung nach
Art, das Kontingent und der Mehrverbrauch (in ganzen GiB, aufgerundet) sowie die Beträge zu den Preisen des Tarifs. Der
erste Monat wird ab dem Tag, an dem die Abrechnung begann, anteilig berechnet. Nutzung, die nach dem Abschluss
eintrifft, wird angezeigt, aber nie abgerechnet. Ein Monat wird mit dem Status und Tarif abgeschlossen, die an seinem
Ende galten.

| Zustand des Zeitraums | Bedeutung |
| --- | --- |
| `ready` | zur Abrechnung bereit |
| `held` | Mehrverbrauch über `overage_review_above`; wartet auf die Freigabe eines Betreibers |
| `not_charged` | den ganzen Monat in Testphase oder kostenlos, oder nichts abzurechnen |
| `never_charged` | befreit |
| `reported` | an den Zahlungsanbieter gesendet |

Administratoren sehen ihren Tarif, die Nutzung im Verhältnis zum Kontingent und abgeschlossene Zeiträume auf der Seite
**Abrechnung** (`GET /api/v1/billing`, `/billing/periods`). Betreiber sehen die aller Organisationen in der Konsole
(`/api/v1/operator/billing…`). Die Abrechnungsdatensätze einer gelöschten Organisation werden für die Buchhaltung
losgelöst aufbewahrt.

## Zahlungen mit Stripe {#payments-with-stripe}

Mit `provider = "stripe"` zahlen Organisationen in einem kostenpflichtigen Tarif über Stripe. Die eigene Nutzungsmessung
des Servers bleibt maßgeblich: Er meldet jeden abgeschlossenen Monat an Stripe, und Stripe macht daraus eine Rechnung,
zieht das Geld ein und berechnet die Umsatzsteuer. Befreite Organisationen werden nie an Stripe gesendet.

```toml
[billing]
  enabled = true
  provider = "stripe"
  plans_file = "/etc/rport/plans.toml"
  stripe_secret_key_file = "/run/secrets/stripe-key"          # geheimer oder eingeschränkter Schlüssel
  stripe_webhook_secret_file = "/run/secrets/stripe-webhook"   # das Signaturgeheimnis des Endpunkts, whsec_…
  return_url = "https://procy.example.com/billing"             # Checkout und Portal kehren hierher zurück
  # stripe_automatic_tax = true                                # Stripe Tax im Checkout (standardmäßig ein)
  # grace_days = 14                                            # voller Dienst nach einer fehlgeschlagenen Zahlung
  # read_only_days = 14                                        # dann schreibgeschützt, dann wird die Sperrung vorgeschlagen
```

Geheimnisse werden nur aus Dateien gelesen, nie aus der Konfigurationsdatei, der Datenbank oder der Oberfläche, und nie
protokolliert. In einem Cluster brauchen nur die API-Prozesse die Stripe-Einstellungen; Geräteprozesse behalten
`provider = "none"`.

### Stripe einrichten {#set-up-stripe}

Der Server legt Kunden, Checkout-Sitzungen, Portal-Sitzungen und Meter-Ereignisse an. Er legt nie Produkte, Preise oder Meter an; richten Sie diese selbst ein:

1. **Meter**, einen pro Messgröße, Aggregation *sum*, Standard-Payload-Schlüssel (`stripe_customer_id`, `value`):
   zusätzliche Geräte (abrechenbare Geräte über den im Tarif enthaltenen) und GiB Mehrverbrauch. Alle Tarife können sie
   gemeinsam nutzen.
2. **Preise** pro Tarif: ein lizenzierter monatlicher Grundpreis und nutzungsbasierte Preise für zusätzliche Geräte und
   Mehrverbrauch, gestützt auf die Meter. Tragen Sie ihre IDs in `provider_prices` des Tarifs ein.
3. **Ein Webhook-Endpunkt** unter `https://<server>/api/v1/billing/webhook` mit den Ereignissen
   `checkout.session.completed`, `customer.subscription.created`, `customer.subscription.updated`,
   `customer.subscription.deleted`, `customer.subscription.trial_will_end`, `invoice.paid` und `invoice.payment_failed`.
   Legen Sie ihn auf eine API-Version des Release-Zugs des Servers fest (`2026-10-28.endive` oder eine spätere
   `.endive`-Version): Ereignisse eines anderen Zugs werden mit 400 abgelehnt und von Stripe erneut versucht.
4. **Eine Kulanzfrist für die Rechnungsfinalisierung** (Billing → Invoice settings) von **mindestens 6 Stunden** (bis zu
   72) für Rechnungen des Abonnementzyklus mit nutzungsbasierten Preisen. Nutzung zählt auf einer Monatsrechnung nur,
   wenn sie eintrifft, bevor die Rechnung finalisiert wird, standardmäßig eine Stunde nach Monatsende; der Server
   schließt den Monat zwei Stunden nach seinem Ende ab und meldet innerhalb der nächsten 15 Minuten. Ohne diese Frist
   wird die Nutzung in Stripe erfasst, aber nicht in Rechnung gestellt.
5. **Stripe-Tax**-Registrierungen für die Orte, an denen Sie Steuern erheben, und das **Kundenportal**
   (Zahlungsmethoden, Rechnungen, Steuernummern, Kündigung). Tarifwechsel laufen über den Server, damit sich die Grenzen
   mit dem Preis ändern.

### So funktioniert es {#how-it-works}

* **Checkout.** Ein Administrator einer Organisation wählt auf der Seite **Abrechnung** einen Tarif. Der Server legt den
  Stripe-Kunden und einen Abonnement-Checkout an, dessen Abrechnungszyklus am 1. des nächsten Monats (UTC) verankert
  ist, mit anteilig berechnetem erstem Teilmonat, eingeschaltetem Stripe Tax und Erfassung von Rechnungsadresse und
  Steuernummern. Bei einem laufenden Abonnement ersetzt ein neuer Tarif sofort die Preise des Abonnements.
* **Nutzung nachträglich.** Für jeden abgeschlossenen, zur Abrechnung bereiten Zeitraum ein Meter-Ereignis pro
  Organisation und Messgröße (zusätzliche Geräte, GiB Mehrverbrauch) mit der Kennung
  `procy:<organization>:<metric>:<YYYY-MM-01>`. Nullmengen werden nicht gesendet; zurückgehaltene Zeiträume warten auf
  einen Betreiber.
* **Abgleich.** Täglich wird jede Meldung mit der Meter-Ereignis-Zusammenfassung von Stripe verglichen: Gleichheit
  ergibt `confirmed`; ist nach 6 Stunden nichts da, wird mit derselben Kennung erneut gesendet; alles andere ist ein
  `mismatch` für die Betreiber und wird nie automatisch korrigiert.
* **Webhooks** tragen keine Sitzung: Der Header `Stripe-Signature` wird geprüft (5 Minuten Toleranz), bevor irgendetwas
  geparst wird. Jede Ereignis-ID wird in derselben Transaktion festgehalten, die das Ereignis anwendet, sodass eine
  Wiederholung nichts ändert und ein Fehlschlag von Stripe erneut versucht wird. Abonnementereignisse in falscher
  Reihenfolge werden ignoriert. Änderungen werden mit dem Akteur `billing:stripe` und der Ereignis-ID protokolliert.
* **Mahnwesen.** Eine fehlgeschlagene Zahlung startet `grace_days` voller Dienst und benachrichtigt die Administratoren
  der Organisation per E-Mail. Danach ist die Organisation **schreibgeschützt**: Benutzer melden sich an und sehen
  alles, aber jede Änderung wird mit 403 `ERR_CODE_BILLING_READ_ONLY` abgelehnt (keine neuen Aufträge, Tunnel, Uploads
  oder Konfigurationsänderungen; geplante Ausführungen pausieren). Geräte bleiben verbunden, offene Tunnel bleiben
  bestehen, und das Kundenportal funktioniert weiter. Nach weiteren `read_only_days` wird den Betreibern **die Sperrung
  vorgeschlagen**, die sie bestätigen. Eine erfolgreiche Zahlung stellt sofort alles wieder her. Ein gekündigtes
  Abonnement versetzt die Organisation in den kostenlosen Tarif, nie in die Sperrung.

### API {#api}

| Methode | Pfad | Für |
| --- | --- | --- |
| `POST` | `/billing/webhook` | Stripe (signaturgeprüft, keine Sitzung) |
| `GET` | `/billing/payment` | Administratoren: Abonnement, Zahlungsmethode, Überfälligkeitsstatus |
| `GET` | `/billing/invoices?limit` | Administratoren: die neuesten Rechnungen, mit Links zu den Seiten von Stripe |
| `POST` | `/billing/portal` | Administratoren: ein Link zum Kundenportal von Stripe |
| `POST` | `/billing/checkout` `{"plan": "team"}` | Administratoren: ein Checkout-Link oder der direkt geänderte Tarif |
| `GET` | `/operator/billing/provider/accounts` | Betreiber: Kunde, Abonnement und Mahnstatus jeder Organisation |
| `GET` | `/operator/billing/provider/reports?period=YYYY-MM` | Betreiber: die gemeldete Nutzung und ihr Abgleich |
| `GET` | `/operator/billing/provider/stats` | Betreiber: die Webhook- und Meldezähler dieses Knotens |
| `POST` | `/operator/billing/provider/accounts/{id}/restore` | Betreiber: Aufheben des Schreibschutzes ohne Zahlung |
| `POST` | `/operator/billing/provider/accounts/{id}/confirm-suspension` | Betreiber: eine Organisation sperren, deren Sperrung vorgeschlagen ist |
