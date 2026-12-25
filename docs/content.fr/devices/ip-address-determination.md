---
title: "Adresse IP externe"
weight: 80
slug: "ip-address-determination"
source_hash: 5257d5068a329c2a481f3315eb535cdfba2bc6f726e30d0179717e3c77c7b19f
---
{{< toc >}}

Procy peut afficher les adresses IPv4 et IPv6 publiques que chaque appareil utilise sur Internet. Le client les découvre en
interrogeant un service externe du type « quelle est mon IP ». Cela fonctionne même lorsque le serveur se trouve derrière un équilibreur de charge ou un proxy
inverse, comme sur Procy hébergé, et ne voit que l’adresse du proxy. Cela s’applique à Procy hébergé et aux serveurs auto-hébergés.

La fonctionnalité est désactivée par défaut, pour des raisons de confidentialité :

- elle génère un peu de trafic supplémentaire ;
- le service interrogé peut journaliser les requêtes et ainsi apprendre où se trouvent vos appareils. Le client n’envoie pas d’user agent, si bien que les
  requêtes n’identifient pas Procy au premier coup d’œil.

## L’activer {#turn-it-on}

Définissez `ip_api_url` dans la section `[client]` de `rport.conf` et redémarrez le client :

```toml
[client]
  ip_api_url = "https://api.seeip.org/jsonip"
  ## Fréquence de vérification, en minutes. 30 par défaut.
  #ip_refresh_min = 30
```

Les adresses apparaissent sous `ext_ip_addresses` dans les données de l’appareil dans l’API. L’interface web ne les affiche pas encore.

## Quels services fonctionnent {#which-services-work}

Tout service qui répond aux requêtes IPv4 comme IPv6 avec un JSON de ce type fonctionne :

```json
{"ip": "<IP ADDRESS>"}
```

Les autres champs de la réponse sont ignorés. Ceux-ci sont connus pour fonctionner :

- `https://api.seeip.org/jsonip`
- `https://api64.ipify.org?format=json`

{{< hint type=note title="IPv4 et IPv6" >}}
Vérifiez qu’un service répond sur les deux avant de l’utiliser : `curl -4 <URL>` et `curl -6 <URL>`.
{{< /hint >}}

## Exécuter votre propre service {#run-your-own-service}

Les services publics peuvent disparaître, ou vous bloquer après un trop grand nombre de requêtes. Pour éviter les deux, faites tourner le vôtre sur n’importe quel serveur web.
Ce script PHP suffit :

```php
<?php
header('Content-Type: application/json; charset=utf-8');
echo json_encode(['ip' => $_SERVER['REMOTE_ADDR']]);
```

Pour le protéger par une authentification HTTP basique, placez l’utilisateur et le mot de passe dans l’URL :
`ip_api_url = "https://user:password@ip.example.com"`.
