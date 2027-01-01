---
title: "Se connecter avec procy : SSH, RDP et redirection de ports"
weight: 9
slug: connecting-with-procy
source_hash: 212a00994d2642fe41a39831ddeb4a0ba19bc4cbdd61aac0f6bdb8eb599cb69d
---
{{< toc >}}

La commande `procy` relie votre ordinateur à un service d’un appareil (SSH, bureau à distance, page web, base de données, n’importe quel port TCP) en s’appuyant sur votre session Procy. Aucun port n’est ouvert pour cela sur le serveur Procy, et votre ordinateur n’a besoin que d’un accès HTTPS sortant (port 443) vers votre serveur Procy. Elle fonctionne avec Procy hébergé comme avec les serveurs auto-hébergés, sous Linux, macOS et Windows.

```shell
procy ssh web-01                    # une session SSH
procy rdp office-pc                 # votre application de bureau à distance
procy forward erp-gateway 11112     # un port de l’appareil sur localhost:11112
```

## Installation {#install}

Sous Linux, et sous macOS dans Terminal (relancez-la pour mettre à jour) :

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

Sous macOS, le programme d’installation ne peut pas ajouter à votre place les programmes manquants ; s’il en nomme un, comme `jq`, installez-le (par exemple avec Homebrew) et relancez le programme d’installation.

Sous Windows, dans PowerShell (relancez-la pour mettre à jour) :

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Connectez-vous ensuite, avec le nom de votre propre serveur si vous l’hébergez vous-même :

```shell
procy login --host procy.sh
```

Les connexions sont établies par un petit programme fourni avec procy-cli : `procy.exe` sous Windows, et sous Linux et macOS `procy-drive`, que `procy` télécharge la première fois depuis la [version publiée](https://github.com/pohcee/procy-cli/releases) correspondant à sa propre version, puis vérifie. Il fonctionne sous Linux (64 bits et 32 bits, Intel et ARM), macOS (Intel et Apple silicon) et Windows. Voir [procy-cli](/docs/api-and-cli/cli/) pour toutes les commandes.

Vous avez besoin de l’autorisation **tunnels** et d’un accès à l’appareil, comme pour les tunnels dans l’interface web.

`procy` est destiné aux personnes. Pour une machine qui ne peut ni l’exécuter ni ouvrir de session, comme un terminal d’entrepôt, utilisez un [tunnel entre appareils](/docs/remote-access/tunnels-between-devices/) (bêta).

## Rediriger un port {#forward-a-port}

```shell
procy forward erp-gateway 11112
procy forward --local 8443 web-01 443
procy forward web-01 192.168.1.50:80
```

`procy forward DEVICE [HOST:]PORT` écoute sur votre ordinateur, uniquement sur `localhost` (`127.0.0.1` et `::1`), et transmet chaque connexion à ce port vers l’appareil. Indiquez un hôte pour atteindre une autre machine du réseau de l’appareil ; sans hôte, c’est l’appareil lui-même. La commande affiche :

```text
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
```

* Le port local est celui de l’appareil, sauf si vous en indiquez un autre avec `--local`. S’il est déjà utilisé, `procy` le signale et s’arrête ; il ne choisit jamais un autre port de lui-même.
* La commande tourne jusqu’à ce que vous appuyiez sur Ctrl+C. Il n’y a pas de limite d’inactivité. Elle s’arrête lorsque vous vous déconnectez, perdez l’accès à l’appareil, ou que l’appareil ou ses paramètres refusent la connexion. Lorsque le serveur ou l’appareil est brièvement indisponible, elle continue d’écouter (voir [plus bas](#when-the-server-or-the-device-is-away-for-a-moment)).
* Faites pointer votre programme vers `localhost:11112`.

## SSH, fichiers et bureau à distance {#ssh-files-and-remote-desktop}

Ces commandes utilisent la même connexion et n’ont besoin d’aucun port sur le serveur :

```shell
procy ssh web-01
procy ssh web-01 "uptime"
procy scp ./backup.tar web-01:/tmp/
procy rsync ./site/ web-01:/var/www/site/
procy sshfs web-01:/home/admin ~/web-01
procy rdp office-pc
```

`procy rdp` écoute sur un port local libre, y ouvre votre application de bureau à distance et s’arrête lorsque l’application est fermée.

**Sous Windows**, `procy rdp`, `procy forward` et `procy clients` n’ont besoin de rien d’autre : SSH n’est nécessaire ni sur votre ordinateur ni sur l’appareil. Seuls `procy ssh` et `procy scp` utilisent le client OpenSSH de Windows ; s’il n’est pas présent, ils indiquent comment l’ajouter (Paramètres → Système → Fonctionnalités facultatives → Client OpenSSH).

`procy rsync` et `procy sshfs` sont disponibles sous Linux et macOS.

## Directement vers l’appareil {#straight-to-the-device}

Normalement, les données passent par le serveur Procy, chiffrées jusqu’à l’appareil. Elles peuvent aussi aller directement de votre ordinateur à l’appareil, sans le serveur entre les deux, chiffrées avec les mêmes clés. Elles ne comptent alors pas comme trafic de votre organisation :

```shell
procy scp --path direct-first backup.tar web-01:/srv/
procy --path direct forward web-01 8443
export PROCY_PATH=direct-first
```

| `--path` | Effet |
| --- | --- |
| `relay` | Par le serveur Procy. |
| `direct-first` | En direct là où les réseaux le permettent, sinon par le serveur. |
| `direct` | Uniquement en direct. Si ce n’est pas possible, `procy` s’arrête avec le code de sortie 5 au bout de 15 secondes au plus. |

* Avec `direct-first`, la première connexion attend jusqu’à 4 secondes la voie directe, ou une seconde si l’appareil n’a pas été joint en direct récemment. Après un échec, les connexions vers cet appareil passent par le serveur pendant 2 minutes sans nouvel essai.
* Cela fonctionne pour `ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` et `connect`. Placez `--path` en premier parmi les options, ou avant la commande. `PROCY_PATH` le règle pour toutes les commandes.
* Sans l’un ni l’autre, c’est le choix de votre organisation qui s’applique : **Paramètres → Organisation → Connexions directes → Connexions des personnes**, ou `procy direct path` pour les administrateurs. C’est `relay`, sauf si un administrateur l’a changé. C’est une valeur par défaut et non une règle : une commande peut choisir une autre voie, et un `procy` antérieur à 1.17.0 passe toujours par le serveur.
* La première ligne d’une commande indique par quelle voie elle est passée.
* Il faut `procy` 1.17.0, et la version 0.52.0 du client Procy de l’appareil et d’un serveur que vous hébergez vous-même. La connexion doit être chiffrée jusqu’à l’appareil.
* Votre accès compte comme toujours : le serveur met les deux extrémités en relation, et une connexion directe prend fin quand votre session ou votre accès prend fin.
* Une connexion directe [reprend après une coupure](#connections-that-go-on-after-a-break) comme les autres : de nouveau en direct ou, avec `direct-first`, par le serveur s’il n’y a plus de voie directe.
* `procy mount` passe toujours par le serveur, qui se connecte à l’appareil à sa place.

Ce que les réseaux doivent autoriser est décrit dans [connexions directes](/docs/devices/direct-connections/#what-the-network-must-allow).

## Votre propre configuration SSH {#your-own-ssh-configuration}

`procy connect --stdio DEVICE [HOST:]PORT` relie son entrée et sa sortie standard au port de l’appareil. Utilisez-la comme `ProxyCommand`, par exemple dans `~/.ssh/config` :

```text
Host web-01.procy
    User admin
    HostKeyAlias procy-web-01
    ProxyCommand procy connect --stdio --scheme ssh -- web-01 22
```

Ensuite, `ssh web-01.procy`, `scp`, `rsync -e ssh`, Git, VS Code Remote et tout autre programme qui lit ce fichier passent par Procy. `--scheme` ne fait que nommer le service dans l’[activité des tunnels](/docs/remote-access/tunnel-activity/).

`procy connect --check DEVICE PORT` se contente de demander au serveur si vous pouvez vous connecter, et affiche sa réponse au format JSON.

`procy connect` se termine avec l’un de ces codes de sortie :

| Code | Signification |
| --- | --- |
| `0` | terminé |
| `1` | une erreur : le réseau, un proxy, la fin de votre session Procy |
| `2` | le serveur ou l’appareil a refusé la connexion ; `procy` n’essaie pas d’autre moyen |
| `3` | le serveur Procy est trop ancien pour cela (voir [serveurs plus anciens](#older-servers-and-devices)) |
| `4` | `--end-to-end` a été indiqué, et la connexion ne serait pas chiffrée jusqu’à l’appareil |
| `5` | `--path direct` a été indiqué, et il n’y a pas de connexion directe |

`procy ssh`, `scp`, `rsync` et `sshfs` s’arrêtent avec les mêmes codes `2`, `4` et `5` lorsqu’ils ne peuvent pas se connecter ; sinon, ils se terminent avec le code de `ssh`, `scp`, `rsync` ou `sshfs`.

## Quand le serveur ou l’appareil est brièvement indisponible {#when-the-server-or-the-device-is-away-for-a-moment}

Le serveur Procy redémarre lors d’une mise à jour, et les appareils se reconnectent de temps à autre. `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` et `connect --stdio` l’attendent pendant la connexion, et l’indiquent en une ligne :

```text
The Procy server is stopping. Trying again for up to 60 s (Ctrl+C to stop).
```

* Ils attendent jusqu’à 60 secondes, avec des pauses de 1 à 8 secondes qui varient d’un ordinateur à l’autre, afin que les ordinateurs d’une organisation ne reviennent pas tous en même temps. Seule la connexion est retentée : rien n’est envoyé deux fois.
* Un appareil hors ligne depuis plus de deux minutes n’est pas attendu.
* Les refus ne sont jamais retentés : votre session Procy, votre accès, les règles de votre organisation, les paramètres de l’appareil. L’attente n’abaisse jamais `--end-to-end` et n’ouvre jamais de tunnel de port à la place.
* `PROCY_CONNECT_WAIT=SECONDS` définit l’attente, `PROCY_CONNECT_WAIT=0` la désactive ; `procy connect` et `procy forward` acceptent aussi `--wait SECONDS`. `procy connect --check` répond immédiatement, sauf si l’une de ces options est indiquée.

### Connexions qui reprennent après une coupure {#connections-that-go-on-after-a-break}

Une connexion chiffrée de votre ordinateur jusqu’à l’appareil reprend après une brève coupure de son chemin : redémarrage ou mise à jour du serveur Procy, répartiteur de charge qui coupe les connexions longues, réseau de l’appareil ou de votre ordinateur, ou courte mise en veille de votre ordinateur. L’appareil garde ouverte sa connexion au service (sshd, Bureau à distance, une base de données) pendant que `procy` se reconnecte de lui-même, par n’importe quel serveur, et chaque extrémité renvoie ce que l’autre a manqué. Votre programme voit un temps d’arrêt, jamais un trou ni une répétition : le shell est le même, une copie reprend là où elle en était.

```text
Connection to web-01 paused (server restarting); continuing…
Connection to web-01 continued after 7 s.
```

* Rien n’est affiché pour une pause de moins de 3 secondes ; `--quiet` n’affiche rien sur les pauses.
* Cela nécessite le serveur 0.42.0, un client Procy 0.42.0 sur l’appareil et `procy` 1.13.0, ou plus récents. Avec des versions plus anciennes, ou sur un appareil où c’est désactivé, les connexions fonctionnent comme avant. `PROCY_RESUME=0` le désactive dans `procy`. `PROCY_CONNECT_WAIT` n’a pas d’effet sur ce comportement.
* L’appareil conserve une connexion en pause pendant 90 secondes, sauf indication contraire dans ses paramètres ; `procy` essaie pendant cette durée plus 15 secondes, de manière étalée pour que de nombreux ordinateurs ne reviennent pas en même temps.
* Chaque nouvel essai est vérifié comme une nouvelle connexion : votre session Procy, votre accès, l’appareil qui ne doit pas être en pause. Un refus met fin à la connexion, tout comme une fin décidée par le serveur (une déconnexion, un accès perdu, la limite de transfert). L’appareil doit prouver la même clé qu’auparavant, et seul votre `procy` peut reprendre la connexion : il lui faut la clé de votre ordinateur et un secret que le serveur ne voit jamais. Un essai qui rencontre une autre clé n’envoie rien et compte comme un échec : les essais suivants continuent et, si aucun n’aboutit à temps, `procy` indique que la clé ne correspondait pas.
* Si vous perdez l’accès pendant que la connexion est en pause, l’appareil y met fin. Le serveur Procy ne peut la reprendre pour personne.
* Un serveur auto-hébergé peut désactiver cette fonction avec `resume = false` dans la section `[connect]` de `rportd.conf`.
* Ctrl+C, ou la fin du programme, met fin immédiatement à une connexion en pause ; `procy` demande à l’appareil de fermer son côté s’il peut l’atteindre, sinon l’appareil la ferme à la fin de son délai de conservation.
* Un redémarrage du client Procy de l’appareil, ou de `procy` lui-même, met fin à la connexion : elle est alors perdue, comme ci-dessous.

Lorsqu’une connexion est perdue après avoir été ouverte (elle n’a pas pu reprendre, ou n’est pas de celles qui le peuvent) :

* `procy ssh` dans un terminal, sans commande, se reconnecte et ouvre un nouveau shell, en indiquant qu’il s’agit d’un nouveau. Il le fait au plus trois fois de suite. Ctrl+C l’arrête.
* `procy ssh` avec une commande ne l’exécute jamais une seconde fois. Il indique que la connexion a été perdue et que la commande s’est peut-être terminée, peut-être pas, et se termine avec le code de `ssh` (`255`).
* `procy scp` et `procy rsync` recommencent la copie depuis le début, au plus trois fois, sauf si l’un des côtés est l’entrée ou la sortie standard, un tube ou un fichier spécial.
* `procy forward` et `procy rdp` continuent d’écouter. La connexion ouverte se termine ; les nouvelles connexions attendent le serveur ou l’appareil, et une connexion en attente se termine dès que son programme la ferme.
* `procy sshfs` se reconnecte de lui-même, et chaque nouvelle connexion attend comme ci-dessus.

## Ce que signifient les messages {#what-the-messages-mean}

Lorsqu’il se connecte, `procy` indique le chemin que prend la connexion. Il n’affirme que ce qui est vrai pour cette connexion :

* **« Encrypted from this computer to DEVICE. »** Le client Procy de l’appareil est suffisamment récent, et la connexion est chiffrée de `procy` sur votre ordinateur jusqu’à l’appareil. Les serveurs Procy relaient ce trafic chiffré et n’en voient pas le contenu.
* **« Encrypted to Procy, and from Procy to DEVICE. »** Le client Procy de l’appareil est plus ancien. La connexion est chiffrée de votre ordinateur jusqu’au serveur Procy, puis de là jusqu’à l’appareil ; entre les deux, le serveur peut la lire, comme pour un tunnel.
* **« Not encrypted between this computer and Procy. »** Affiché à la place de la deuxième phrase lorsque votre serveur auto-hébergé est joint en `http://`. Configurez-le en `https://`.

Le premier cas ne vaut que pour `procy forward`, `procy connect` et les commandes construites sur eux, vers un appareil doté d’un client récent. Il ne vaut pas pour le site web (terminal et bureau à distance dans le navigateur), les [lecteurs](/docs/remote-access/drives/), les tunnels de port ni les appareils dotés d’un client plus ancien.

L’[activité des tunnels](/docs/remote-access/tunnel-activity/) indique pour chaque connexion qui l’a ouverte et lequel des deux premiers cas s’appliquait.

### Uniquement chiffré jusqu’à l’appareil {#only-encrypted-to-the-device}

Pour refuser toute connexion qui ne serait pas chiffrée jusqu’à l’appareil, ajoutez `--end-to-end`, ou définissez `PROCY_END_TO_END=1` pour toutes les commandes :

```shell
procy forward --end-to-end erp-gateway 11112
PROCY_END_TO_END=1 procy ssh web-01
```

`procy` s’arrête alors avec le code de sortie 4 avant d’envoyer quoi que ce soit, et ne se rabat jamais sur un tunnel de port.

## Serveurs et appareils plus anciens {#older-servers-and-devices}

* **Un appareil doté d’un client Procy plus ancien** continue de fonctionner : la connexion est établie comme pour un tunnel, et `procy` affiche « Encrypted to Procy, and from Procy to DEVICE. ». Mettez à jour le client sur l’appareil pour changer cela. Comme à travers un tunnel, lorsque votre côté d’une telle connexion cesse d’envoyer, l’appareil ferme la connexion dans les deux sens : un programme qui cesse d’envoyer puis attend la suite de la réponse risque de ne pas la recevoir en entier. SSH, `scp` et `rsync` ne sont pas concernés.
* **Pendant la mise à jour des serveurs Procy**, une connexion peut passer en « Encrypted to Procy, and from Procy to DEVICE. » pendant quelques minutes, et `--end-to-end` s’arrête avec « The Procy server is being updated. Try again in a few minutes. ».
* **Un serveur Procy plus ancien** ne sait pas établir de connexion à partir de votre session Procy. `procy forward`, `ssh`, `scp`, `rsync`, `sshfs` et `rdp` ouvrent alors un [tunnel à la demande](/docs/remote-access/on-demand-tunnels/) ouvert à votre seule adresse, comme auparavant, et l’indiquent : « This Procy server can’t connect through a sign-in yet; using a tunnel. ». Avec `--end-to-end`, ils s’arrêtent à la place. Si votre organisation a désactivé les ports publics, ce tunnel n’existe pas : ils s’arrêtent avec « This Procy server can’t connect through a sign-in, and public ports are off in your organization. Ask an administrator. ».
* **Une connexion refusée** (pas d’accès, appareil hors ligne, `tunnel_allowed` sur l’appareil n’inclut pas le port) n’est jamais retentée par un autre moyen.

## Avec les ports publics désactivés {#with-public-ports-off}

`procy` n’a besoin d’aucun port public. Lorsque votre organisation désactive les [ports publics](/docs/hosted/organizations/#public-ports), `procy forward`, `connect`, `ssh`, `scp`, `rsync`, `sshfs` et `rdp` continuent de fonctionner comme avant, de même que [`procy mount`](/docs/remote-access/drives/) et le site web.

Seul `procy tunnel` ouvre un port public. Lorsque les ports sont désactivés, il s’arrête avec le code de sortie 2 et indique quoi utiliser :

```text
$ procy tunnel web-01 443
Public ports are off in your organization. Use procy forward DEVICE PORT instead.
```

Pour une liste d’adresses IP exigée par l’organisation, ou une liste trop large, il affiche le message du serveur. UDP nécessite un port public : `procy forward` ne transporte que du TCP.

## Appareils qui refusent {#devices-that-refuse}

Un appareil peut refuser certaines connexions dans son `rport.conf` (voir [ce que l’appareil accepte](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). `procy` s’arrête alors avec le code de sortie 2 et le message du serveur, et n’essaie aucun autre moyen :

* **Un appareil qui n’accepte pas le procy des personnes :** « NAME doesn’t accept connections from people’s procy (its [connections] accept_people setting). ». Rien dans `procy` ne l’atteint. Utilisez le site web, si l’appareil l’accepte.
* **Un appareil qui n’accepte pas les connexions établies par le serveur** accepte toujours `procy forward`, `ssh` et `rdp`, chiffrés de votre ordinateur jusqu’à l’appareil. Une connexion qui ne pourrait pas être chiffrée jusqu’à l’appareil est refusée.

## Proxys {#proxies}

`procy` joint le serveur via un proxy HTTPS lorsque vous en définissez un :

* `HTTPS_PROXY` (ou `HTTP_PROXY`), par exemple `http://proxy.example.com:3128`, avec `user:password@` si le proxy l’exige. `NO_PROXY` liste les hôtes à joindre sans le proxy. Les majuscules comme les minuscules fonctionnent.
* Sous Windows, sans ces variables, c’est le proxy défini dans les Options Internet qui est utilisé. La configuration automatique (scripts PAC, WPAD) n’est pas prise en charge : définissez plutôt `HTTPS_PROXY`.
* Le proxy doit autoriser les connexions WebSocket vers votre serveur Procy.
* Un proxy qui inspecte le TLS présente son propre certificat. Ajoutez son certificat d’autorité au magasin de certificats de votre ordinateur, ou faites pointer `PROCY_CA_FILE` vers lui (un fichier PEM, contenant un ou plusieurs certificats).

## Scripts et jetons d’API {#scripts-and-api-tokens}

Avec un [jeton d’API](/docs/api-and-cli/api-authentication/) au lieu d’une session ouverte, définissez `PROCY_HOST` et `PROCY_CREDENTIALS` comme décrit dans [procy-cli](/docs/api-and-cli/cli/#with-an-api-token). Le jeton doit avoir la portée **Lecture + écriture** : les jetons en lecture seule ne peuvent pas se connecter.

## Limites {#limits}

* Chaque connexion est une connexion HTTPS (un WebSocket) vers le serveur. Sur Procy hébergé, le répartiteur de charge y met fin au bout de 24 heures ; `procy forward` continue d’écouter, et la connexion suivante est une nouvelle connexion.
* TCP uniquement. Pour UDP, utilisez un [tunnel de port](/docs/remote-access/managing-tunnels/), là où votre organisation autorise les ports publics.
* Votre ordinateur a besoin du port 443 sortant vers le serveur Procy, rien d’autre, sauf si les données vont [directement vers l’appareil](#straight-to-the-device). Voir la [configuration réseau requise](/docs/hosted/network-requirements/).
