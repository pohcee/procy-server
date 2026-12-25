---
title: "Externe IP-Adresse eines Geräts ermitteln"
weight: 80
slug: "ip-address-determination"
source_hash: 5257d5068a329c2a481f3315eb535cdfba2bc6f726e30d0179717e3c77c7b19f
---
{{< toc >}}

Procy kann die öffentlichen IPv4- und IPv6-Adressen anzeigen, die jedes Gerät im Internet verwendet. Der Client ermittelt sie,
indem er einen externen „Wie ist meine IP“-Dienst fragt. Das funktioniert auch, wenn der Server hinter einem Load Balancer oder
Reverse Proxy steht, wie beim gehosteten Procy, und nur die Adresse des Proxys sieht. Es gilt für das gehostete Procy und für
selbst gehostete Server.

Die Funktion ist aus Datenschutzgründen standardmäßig ausgeschaltet:

- sie verursacht etwas zusätzlichen Datenverkehr;
- der befragte Dienst kann die Anfragen protokollieren und so erfahren, wo Ihre Geräte stehen. Der Client sendet keinen User
  Agent, daher geben sich die Anfragen nicht auf den ersten Blick als Procy zu erkennen.

## Einschalten {#turn-it-on}

Setzen Sie `ip_api_url` im Abschnitt `[client]` der `rport.conf` und starten Sie den Client neu:

```toml
[client]
  ip_api_url = "https://api.seeip.org/jsonip"
  ## Wie oft geprüft wird, in Minuten. Standard 30.
  #ip_refresh_min = 30
```

Die Adressen erscheinen in den Daten des Geräts in der API als `ext_ip_addresses`. Die Weboberfläche zeigt sie noch nicht an.

## Welche Dienste funktionieren {#which-services-work}

Jeder Dienst funktioniert, der IPv4- und IPv6-Anfragen mit JSON wie diesem beantwortet:

```json
{"ip": "<IP ADDRESS>"}
```

Andere Felder in der Antwort werden ignoriert. Diese Dienste funktionieren bekanntermaßen:

- `https://api.seeip.org/jsonip`
- `https://api64.ipify.org?format=json`

{{< hint type=note title="IPv4 und IPv6" >}}
Prüfen Sie vor der Verwendung, dass ein Dienst über beide antwortet: `curl -4 <URL>` und `curl -6 <URL>`.
{{< /hint >}}

## Einen eigenen Dienst betreiben {#run-your-own-service}

Öffentliche Dienste können verschwinden oder Sie nach zu vielen Anfragen sperren. Um beides zu vermeiden, betreiben Sie einen
eigenen auf einem beliebigen Webserver. Mehr als dieses PHP-Skript braucht es nicht:

```php
<?php
header('Content-Type: application/json; charset=utf-8');
echo json_encode(['ip' => $_SERVER['REMOTE_ADDR']]);
```

Um ihn mit HTTP-Basic-Authentifizierung zu schützen, geben Sie Benutzer und Passwort in der URL an:
`ip_api_url = "https://user:password@ip.example.com"`.
