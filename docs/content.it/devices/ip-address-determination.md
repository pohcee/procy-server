---
title: "Indirizzo IP esterno (pubblico) dei dispositivi"
weight: 80
slug: "ip-address-determination"
source_hash: 5257d5068a329c2a481f3315eb535cdfba2bc6f726e30d0179717e3c77c7b19f
---
{{< toc >}}

Procy può mostrare gli indirizzi IPv4 e IPv6 pubblici che ogni dispositivo usa su internet. Il client li scopre
chiedendoli a un servizio esterno di tipo "qual è il mio IP". Questo funziona anche quando il server si trova dietro un
load balancer o un reverse proxy, come su Procy in hosting, e vede quindi solo l’indirizzo del proxy. Vale per Procy
in hosting e per i server self-hosted.

Per motivi di privacy la funzionalità è disattivata per impostazione predefinita:

- genera un po’ di traffico in più;
- il servizio interrogato può registrare le richieste e scoprire così dove si trovano i tuoi dispositivi. Il client
  non invia alcuno user agent, quindi a prima vista le richieste non identificano Procy.

## Attivarla {#turn-it-on}

Imposta `ip_api_url` nella sezione `[client]` di `rport.conf` e riavvia il client:

```toml
[client]
  ip_api_url = "https://api.seeip.org/jsonip"
  ## Ogni quanti minuti controllare. Predefinito 30.
  #ip_refresh_min = 30
```

Gli indirizzi compaiono come `ext_ip_addresses` nei dati del dispositivo nell’API. L’interfaccia web non li mostra
ancora.

## Quali servizi funzionano {#which-services-work}

Funziona qualsiasi servizio che risponda sia alle richieste IPv4 sia a quelle IPv6 con un JSON come questo:

```json
{"ip": "<IP ADDRESS>"}
```

Gli altri campi della risposta vengono ignorati. Questi servizi funzionano di sicuro:

- `https://api.seeip.org/jsonip`
- `https://api64.ipify.org?format=json`

{{< hint type=note title="IPv4 e IPv6" >}}
Prima di usare un servizio, verifica che risponda su entrambi: `curl -4 <URL>` e `curl -6 <URL>`.
{{< /hint >}}

## Gestire un servizio tuo {#run-your-own-service}

I servizi pubblici possono sparire o bloccarti dopo troppe richieste. Per evitare entrambe le cose, gestiscine uno tuo
su un qualsiasi server web. Basta questo script PHP:

```php
<?php
header('Content-Type: application/json; charset=utf-8');
echo json_encode(['ip' => $_SERVER['REMOTE_ADDR']]);
```

Per proteggerlo con l’autenticazione HTTP basic, inserisci utente e password nell’URL:
`ip_api_url = "https://user:password@ip.example.com"`.
