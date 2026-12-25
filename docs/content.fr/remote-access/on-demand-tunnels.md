---
title: "Tunnels à la demande"
weight: 20
slug: on-demand-tunnels
source_hash: 1feeebd4cc87b42d984cfe49fba34134f5d6378566bb04cf905243437ee89c60
---
{{< toc >}}

Procy n’ouvre des [tunnels vers un appareil](/docs/remote-access/managing-tunnels/) que lorsque vous en demandez un, et les ferme lorsqu’ils sont inactifs. Cette page explique ce fonctionnement et ce dont un serveur auto-hébergé a besoin pour cela. Sur Procy hébergé, cela fonctionne d’emblée : installez le client et [créez un tunnel](/docs/remote-access/managing-tunnels/).

![Tunnels à la demande : le client se connecte vers l’extérieur et attend ; vous demandez un tunnel via l’API ; le serveur ouvre un port et en informe le client par la connexion existante ; vous vous connectez à ce port et arrivez sur le port 22 du client](/docs/images/procy-on-demand-tunnel.svg)

## Fonctionnement {#how-it-works}

1. Le client se connecte vers l’extérieur au serveur et garde cette unique connexion ouverte. Aucun port n’est encore ouvert pour lui sur le serveur, et rien n’est ouvert sur le réseau du client.
2. Vous demandez un tunnel dans l’interface web ou via l’API.
3. Le serveur ouvre un port de sa plage de tunnels et indique au client, par la connexion existante, vers quel port de l’appareil (ou d’un hôte que l’appareil peut atteindre) rediriger.
4. Vous vous connectez au port du serveur. Seules les adresses de la liste d’accès du tunnel passent.
5. Lorsque le tunnel est resté inactif pendant son délai (5 minutes par défaut), ou que sa durée de vie fixe se termine, le serveur le ferme et le port redevient libre.

Par rapport aux tunnels que le client ouvre au démarrage (`remotes` dans `rport.conf`), les tunnels à la demande n’exposent rien tant que personne ne travaille sur un appareil, et vous choisissez à chaque fois qui peut se connecter.

Chaque tunnel vers un appareil est un port public ; il suit donc le paramètre [ports publics](/docs/remote-access/managing-tunnels/#public-ports-in-your-organization) de votre organisation. Lorsque les ports sont désactivés, le serveur n’en ouvre aucun et répond `ERR_CODE_PUBLIC_PORTS_OFF`. Lorsqu’une liste d’IP est exigée, chaque tunnel a besoin d’une liste, et aucune entrée ne peut être plus large que /8 en IPv4 ou /32 en IPv6 (`ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED`, `ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE`). Modifier la liste d’un tunnel met fin aux connexions ouvertes depuis des adresses qu’elle n’autorise plus. [`procy forward`](/docs/remote-access/connecting-with-procy/) atteint les ports TCP d’un appareil sans port public ; UDP en nécessite un.

## Ce dont un serveur auto-hébergé a besoin {#what-a-self-hosted-server-needs}

**Auto-hébergement uniquement.**

* **L’API.** Les tunnels sont demandés via l’API ; `[api] address` doit donc être défini dans `rportd.conf` (l’interface web utilise la même API). Voir le [démarrage rapide](/docs/self-hosting/quick-start/) et [l’interface web](/docs/self-hosting/web-ui/).
* **Une plage de ports de tunnel** sur laquelle les clients sont joignables depuis l’endroit où vous travaillez. `used_ports` dans `[server]` définit la plage (par défaut `20000-30000`), et `excluded_ports` en retire des ports (par défaut `1-1024`). Ouvrez cette plage dans le pare-feu du serveur pour les adresses depuis lesquelles vous vous connectez.
* **Un hôte de tunnel**, si l’API se trouve derrière un proxy inverse incapable de transmettre du TCP brut. Définissez `[server] tunnel_host` sur un nom qui atteint directement `rportd` ; les liens et les commandes de connexion des tunnels l’utilisent alors.

```toml
[server]
  used_ports = ['20000-30000']
  excluded_ports = ['1-1024']
  #tunnel_host = "tunnels.procy.example.com"
```

Vérifiez le serveur avec `curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/status | jq`. La réponse contient un objet `capabilities` qui liste les fonctions proposées par ce serveur, par exemple `"port_tunnels": true` et `"http_proxy_tunnels": false`. L’interface web masque ce qui n’est pas disponible.

## Connecter un client sans tunnel {#connect-a-client-without-a-tunnel}

Un client installé par le programme d’installation de Procy se connecte sans tunnel et attend. Si vous configurez un client à la main, laissez `remotes` non défini dans `rport.conf`, ou démarrez-le sans argument de tunnel :

```shell
rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> procy.example.com:8080
```

Le client apparaît comme connecté, sans tunnel. Ouvrez-en un quand vous en avez besoin, comme décrit dans [gérer les tunnels](/docs/remote-access/managing-tunnels/).

## Faire tourner l’API sur un port privilégié {#running-the-api-on-a-privileged-port}

**Auto-hébergement uniquement.** `rportd` s’exécute sous un utilisateur non privilégié, et il doit le rester. Les utilisateurs non privilégiés ne peuvent pas ouvrir de ports inférieurs à 1024, mais vous pouvez donner au binaire `rportd` la capacité de le faire :

```shell
sudo setcap CAP_NET_BIND_SERVICE=+eip /usr/local/bin/rportd
```

Vous pouvez désormais utiliser `0.0.0.0:443` comme adresse de l’API. Relancez la commande à chaque modification du binaire `rportd`, par exemple après chaque mise à jour.
