---
title: "Abrechnung, Tarife und Nutzung"
weight: 50
slug: billing-and-usage
source_hash: d58ff828478d1c59e258f7844155590b10a4e3f45f07a58845d7573996553097
---
{{< toc >}}

Diese Seite erklärt die Tarife des gehosteten Procy, die kostenlose Testphase, wie Sie bezahlen und was die Seite Nutzung
anzeigt. Sie richtet sich an Administratoren von Organisationen auf procy.sh. Nur Mitglieder der Gruppe **Administratoren**
sehen die Seiten **Abrechnung** und **Nutzung**. Selbst gehostete Server haben keine Abrechnung, es sei denn, ihr Betreiber
richtet sie ein, siehe [Zahlungen mit Stripe](/docs/self-hosting/payment-provider/).

{{< hint type=note title="Vorschau" >}}
Gehostetes Procy befindet sich in der Vorschauphase. Tarife und Preise können sich ändern.
{{< /hint >}}

## Tarife {#plans}

Die aktuellen Tarife und Preise finden Sie auf der Startseite von [procy.sh](https://procy.sh). Ein Tarif legt fest:

- einen **Monatspreis**, der eine bestimmte Anzahl von Geräten enthält, plus einen Preis für jedes weitere Gerät;
- die maximale Anzahl von Geräten, die Sie registrieren können;
- ein **Transferkontingent**: wie viele Daten Tunnel und Datei-Uploads pro Monat übertragen dürfen;
- was jenseits des Kontingents geschieht: Bei manchen Tarifen bezahlen Sie den zusätzlichen Datentransfer (**Mehrverbrauch**),
  bei anderen ist der Datentransfer gedeckelt.

Die Testphase enthält alle Funktionen: Geräte, Befehle, Skripte, Tunnel, Zeitpläne, den Tresor und Teammitglieder.

### Was als Gerät zählt {#what-counts-as-a-device}

Ein Gerät zählt für einen Tag (UTC), wenn es an diesem Tag zu irgendeinem Zeitpunkt verbunden war. Geräte, die registriert
sind, sich aber nie verbinden, zählen nicht. Ihre **abrechenbaren Geräte** für den Monat sind der aufgerundete Durchschnitt
der täglichen Zahlen; ein Gerät, das nur einen Teil des Monats eingeschaltet ist, kostet also auch nur einen Teil des Monats.

### Was als Datentransfer zählt {#what-counts-as-transfer}

Datentransfer ist das, was Ihre Tunnel in beide Richtungen übertragen, plus die Dateien, die Sie auf Geräte hochladen.
Befehle, Skripte, Zeitpläne, Monitoring und die Weboberfläche selbst zählen nicht dazu.

Auch [Cloud-Speicher](/docs/remote-access/cloud-storage/) zählt nicht dazu und kostet in Procy nichts: Seine Dateien gehen
direkt zwischen Ihren Geräten und Ihrem eigenen Google Cloud Storage-Bucket, nie über Procy. Google stellt Ihnen den
Bucket, seine Anfragen und seinen ausgehenden Datenverkehr in Rechnung.

### Procy-Speicher {#procy-storage}

[Gemeinsamer Speicher](/docs/remote-access/shared-storage/) im **Procy-Speicher** liegt in einem Bucket, den Procy
betreibt, und wird daher pro Organisation gemessen: der höchste Stand an jedem Tag, die daraus heruntergeladenen Bytes und
die Anfragen daran. Diese Werte werden abgerechnet werden; wie und zu welchem Preis, ist noch nicht entschieden, und
derzeit wird dafür nichts berechnet. Gemeinsamer Speicher in Ihrem eigenen Bucket wird nicht gemessen: Google stellt ihn
Ihnen in Rechnung. Beides zählt nicht zum Datentransfer.

## Die kostenlose Testphase {#the-free-trial}

Jede neue Organisation beginnt mit einer kostenlosen Testphase. Für den Start brauchen Sie keine Zahlungsmethode. Die Seite
Abrechnung zeigt, wie viele Tage noch übrig sind, und ein Banner erinnert Administratoren 14 Tage und 3 Tage vor dem Ende daran.

Wenn die Testphase endet:

- mit hinterlegter Zahlungsmethode läuft die Organisation in ihrem Tarif weiter und wird monatlich abgerechnet;
- ohne Zahlungsmethode wechselt sie in den kostenlosen Tarif mit seinen niedrigeren Grenzen. Es wird nichts gelöscht. Geräte
  über der Grenze des kostenlosen Tarifs können sich erst wieder verbinden, wenn Sie einen Tarif wählen.

## Procy bezahlen {#pay-for-procy}

Zahlungen laufen über [Stripe](https://stripe.com). Procy sieht Ihre Kartendaten nie.

Öffnen Sie **Nutzung und Abrechnung → Abrechnung** in der Navigation. Dort können Sie:

- **Zahlungsmethode hinzufügen**: öffnet den Bezahlvorgang von Stripe. Sobald er abgeschlossen ist, beginnt Ihr Abonnement.
- **Tarif ändern**: Geben Sie die ID des Tarifs aus der Preisliste ein, zum Beispiel `team`. Der Tarif und seine Grenzen ändern
  sich sofort.
- **Zahlung verwalten**: öffnet das Kundenportal von Stripe. Aktualisieren Sie Ihre Karte, sehen Sie Rechnungen ein und laden
  Sie sie herunter, oder kündigen Sie.

Die Abrechnung erfolgt monatlich. Der Grundpreis wird im Voraus berechnet. Zusätzliche Geräte und Mehrverbrauch eines Monats
werden zu Beginn des Folgemonats in Rechnung gestellt. Jeder Monat wird zwei Stunden nach seinem Ende abgeschlossen, und seine
Mengen werden eingefroren: Nutzung, die später eintrifft, erscheint auf der Seite Nutzung, wird aber nie berechnet.

Wenn Sie kündigen, wechselt die Organisation am Ende des Abrechnungszeitraums in den kostenlosen Tarif. Es wird nichts gelöscht.

### Ausgabenlimit {#spending-limit}

Bei einem Tarif mit Abrechnung des Mehrverbrauchs können Sie auf der Seite Abrechnung ein **Ausgabenlimit** festlegen: den
höchsten Mehrverbrauch, den Sie in einem Monat bezahlen möchten. Wird es erreicht, wirkt es wie eine Transfergrenze (siehe
unten). Lassen Sie das Feld leer, wenn Sie kein Limit wünschen.

## Wenn Sie das Transferkontingent erreichen {#when-you-reach-the-transfer-allowance}

| Stand | Was geschieht |
| --- | --- |
| 80 % des Kontingents | Administratoren sehen ein Banner. Nichts wird eingeschränkt. |
| 100 %, bei einem Tarif mit Mehrverbrauch | Administratoren sehen ein Banner. Der Mehrverbrauch wird ab jetzt gezählt. Nichts wird eingeschränkt. |
| Die Grenze (gedeckelter Tarif oder erreichtes Ausgabenlimit) | Neue Tunnel und Uploads werden bis zum nächsten Monat abgelehnt. Offene Tunnel bleiben bestehen, werden aber gedrosselt. |

In jedem Fall **bleiben die Geräte verbunden**. Befehle, Skripte, Zeitpläne und Monitoring funktionieren weiter, und offene
Tunnel werden nie getrennt. Die Grenzen werden zu Beginn jedes Monats (UTC) zurückgesetzt. Um sofort weiterzumachen, erhöhen
Sie Ihr Ausgabenlimit oder wechseln Sie in einen größeren Tarif.

## Wenn eine Zahlung fehlschlägt {#if-a-payment-fails}

Stripe versucht die Zahlung erneut. Procy benachrichtigt die Administratoren per E-Mail und zeigt ihnen ein Banner an.

1. **Die ersten 14 Tage:** Alles funktioniert weiter. Bezahlen Sie über **Zahlung verwalten**.
2. **Die nächsten 14 Tage:** Die Organisation ist **schreibgeschützt**. Sie können sich anmelden und alles sehen, aber
   Änderungen, neue Jobs, Tunnel und Uploads werden abgelehnt, und Zeitpläne pausieren. Geräte bleiben verbunden, und offene
   Tunnel bleiben bestehen.
3. **Danach:** Die Organisation kann gesperrt werden. Niemand kann sich anmelden, und Geräte können sich nicht verbinden.

Sobald die überfällige Rechnung bezahlt ist, ist alles sofort wiederhergestellt.

## Die Seite Nutzung {#the-usage-page}

**Nutzung und Abrechnung → Nutzung** in der Navigation zeigt, was Ihre Organisation in einem Monat genutzt hat. Wählen Sie den Monat oben aus. Die
Seite wird alle paar Minuten aktualisiert.

- **Datentransfer**: Datentransfer von Tunneln und Uploads, gemessen an Ihrem Kontingent.
- **Abrechenbare Geräte**: die bisherige abrechenbare Anzahl, mit dem Spitzentag und der größten Zahl gleichzeitig verbundener Geräte.
- **Ausgeführte Jobs** und **Uploads auf Geräte**.
- **Täglicher Datentransfer**: Datentransfer pro UTC-Tag, aufgeteilt in Daten an Sie, Daten an Geräte und Uploads.
- **Geräte mit dem meisten Datentransfer**: die Geräte, die in diesem Monat am meisten übertragen haben. Damit finden Sie
  heraus, was das Kontingent aufgebraucht hat.
- **Ebenfalls gemessen**: Gerätetage, verbundene Gerätestunden und Monitoring-Messwerte. Diese werden nicht berechnet.
- **Procy-Speicher**, wenn Ihre Organisation ihn nutzt: **Procy-Speicher, höchster Stand**,
  **Procy-Speicher, heruntergeladen** und **Procy-Speicher, Anfragen**. Ihre eigenen Buckets werden hier nicht gezählt.

Der Datentransfer wird in Nutzdaten-Bytes gezählt. Der Overhead von Verschlüsselung und Protokollen zählt nicht mit.
