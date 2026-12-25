---
title: "Une application via un tunnel TCP"
weight: 12
slug: tcp-tunnel
source_hash: 1ab4ebe3f3cb7ba12ed6753d5b6a0c6e07d1c4726bdd42c4f906eecd667bc94f
---
{{< toc >}}

{{< hint type=note >}}
**Bêta.** Les tunnels entre appareils sont une nouveauté. Testez d’abord avec des données fictives.
{{< /hint >}}

Cet exemple relie les terminaux d’un entrepôt au serveur d’une application métier plus ancienne, un ERP, situé sur un autre site, au moyen d’un [tunnel entre appareils](/docs/remote-access/tunnels-between-devices/). Les terminaux reçoivent seulement une nouvelle adresse pour le serveur. Les mêmes étapes conviennent à toute application qui communique avec son serveur en TCP : un programme et sa base de données, une machine et son contrôleur, une application et son serveur de licences. Cette page traite des points à surveiller avec une telle application ; la page générale donne les étapes de configuration.

Un tunnel transporte n’importe quel protocole TCP sans le modifier. L’application et son serveur n’ont pas besoin de connaître Procy, et Procy n’a pas besoin de connaître leur protocole.

Les serveurs Procy relaient ce trafic chiffré et n’en voient pas le contenu. Procy ne chiffre pas les deux autres parties du trajet : des terminaux à l’appareil d’entrée, et de l’appareil de sortie au serveur. De nombreux protocoles anciens n’y sont pas chiffrés.

{{< hint type=important >}}
**Données sensibles sur Procy hébergé :** vérifiez les règles qui s’appliquent à vos données avant d’en envoyer.
{{< /hint >}}

## Où placer les deux appareils {#where-to-put-the-two-devices}

* **Appareil de sortie : le serveur de l’application lui-même**, avec la cible `127.0.0.1:11112` (utilisez le port de votre serveur). La partie non chiffrée reste alors sur ce serveur.
* **Appareil d’entrée : sur le même commutateur ou VLAN que les terminaux.** Les terminaux n’exécutent pas le client Procy ; c’est donc un petit ordinateur placé à côté d’eux qui s’en charge.

## Combien de tunnels il vous faut {#how-many-tunnels-you-need}

{{< anchor "how-many-doors-you-need" >}}

Un tunnel mène dans un seul sens : aucune connexion ne peut être ouverte depuis sa cible vers les machines du réseau local.

| Ce que fait l’application | Tunnels |
| --- | --- |
| Les terminaux ouvrent toutes les connexions vers le serveur | un seul, des terminaux vers le serveur |
| Le serveur ouvre aussi des connexions vers l’entrepôt, par exemple pour imprimer des étiquettes | deux : un second tunnel mène en sens inverse |

Un protocole qui négocie de nouveaux ports en cours de route, puis s’y connecte, a besoin d’un tunnel pour chacun de ces ports. De nombreuses applications permettent de fixer ces ports.

## Mettre en place le chemin vers le serveur {#set-up-the-way-to-the-server}

1. [Mettez en place un tunnel entre appareils](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices) :

   | Paramètre | Exemple |
   | --- | --- |
   | Appareil d’entrée, écoute sur | `warehouse-gateway`, `192.0.2.20:11112` |
   | Sources autorisées | les terminaux, `192.0.2.0/28` |
   | Appareil de sortie | `erp-gateway` |
   | Cible | `127.0.0.1:11112` |

2. Sur les terminaux, remplacez l’**hôte** du serveur par `192.0.2.20` et son **port** par `11112`. Tout le reste, comme les noms d’utilisateur et les paramètres propres à l’application, passe sans modification.
3. Sur le serveur, vérifiez s’il distingue ses clients par leur adresse IP, par exemple dans une liste d’autorisation ou une licence par adresse. Il voit désormais l’**adresse de l’appareil de sortie** pour chaque terminal, ou `127.0.0.1` lorsque l’appareil de sortie est le serveur lui-même. Modifiez les paramètres du serveur si nécessaire. Plusieurs terminaux derrière un même tunnel ont tous cette adresse, et seul ce qu’ils envoient permet de les distinguer.
4. Lancez le test de connexion propre à l’application, puis travaillez avec des données fictives.

Pour tester uniquement le port depuis une machine Windows faisant partie des sources autorisées :

```powershell
Test-NetConnection 192.0.2.20 -Port 11112
```

Cela montre que l’appareil d’entrée répond, pas le serveur. Examinez la connexion dans l’[activité des tunnels](/docs/remote-access/tunnel-activity/) : `allowed` signifie que l’appareil de sortie a atteint le serveur.

## Ajouter le chemin de retour {#add-the-way-back}

Créez un second tunnel dans l’autre sens, ici pour que le serveur imprime sur une imprimante d’étiquettes de l’entrepôt. L’appareil d’entrée est désormais celui qui se trouve côté serveur :

| Paramètre | Exemple |
| --- | --- |
| Appareil d’entrée, écoute sur | `erp-gateway`, `127.0.0.1:11113` |
| Sources autorisées | `127.0.0.1` |
| Appareil de sortie | `warehouse-gateway` |
| Cible | l’imprimante d’étiquettes, `192.0.2.40:515` |

`127.0.0.1` convient lorsque `erp-gateway` est le serveur lui-même. Sinon, écoutez sur l’adresse de réseau local de cet appareil et autorisez l’adresse du serveur.

Sur le serveur, réglez l’hôte de l’imprimante sur `127.0.0.1` et son port sur `11113`. Ici aussi, Procy ne chiffre pas la partie qui va de l’appareil de sortie `warehouse-gateway` à l’imprimante.

Chaque appareil est désormais l’appareil d’entrée d’un tunnel et l’appareil de sortie de l’autre. Son `rport.conf` contient les deux parties. Sur `erp-gateway` :

```toml
[[doors.exit]]
  # tunnel Entrepôt vers ERP, depuis l’appareil d’entrée warehouse-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of warehouse-gateway>']

[[doors.entry]]
  # tunnel ERP vers imprimante d’étiquettes, vers l’appareil de sortie warehouse-gateway
  listen = '127.0.0.1:11113'
  target = '192.0.2.40:515'
  exit_key = 'SHA256:<key of warehouse-gateway>'
  sources = ['127.0.0.1/32']
```

Un client en version 0.33.0 a aussi besoin de la [section `[doors]`](/docs/remote-access/tunnels-between-devices/#clients-of-version-0330) au-dessus d’elles.

Redémarrez les deux clients, et vérifiez que les deux tunnels sont en état `listening`.

## À quoi s’attendre {#what-to-expect}

* **Une connexion ouverte se termine lorsque l’un des deux appareils se reconnecte à Procy.** Sur Procy hébergé, comptez au moins une fois par jour. Le renvoi d’un travail interrompu dépend de l’application ; vérifiez donc qu’elle se reconnecte, et que ce qu’elle envoie arrive complet.
* **Il n’y a pas encore de basculement.** Ne faites pas d’un tunnel le seul chemin pour un travail urgent.
* **Un pare-feu sur l’appareil d’entrée** doit laisser entrer les terminaux, uniquement sur le port du tunnel. Voir [Laisser l’appareil d’entrée écouter](/docs/remote-access/tunnels-between-devices/#5-let-the-entry-device-listen). L’appareil de sortie n’a besoin d’aucun port ouvert.
* **Un port inférieur à 1024 sur un appareil d’entrée Linux**, par exemple lorsque les terminaux ne peuvent utiliser que le port standard du protocole, nécessite [une étape de plus](/docs/remote-access/tunnels-between-devices/#5-let-the-entry-device-listen). Ou bien faites écouter le tunnel sur un port plus élevé : son port n’a pas besoin d’être celui du serveur.

Lorsqu’une connexion échoue, voir [quand une connexion échoue](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails). Si la connexion apparaît comme `allowed` dans l’[activité des tunnels](/docs/remote-access/tunnel-activity/) mais que le serveur refuse l’application, vérifiez les paramètres du serveur concernant l’adresse de l’expéditeur.
