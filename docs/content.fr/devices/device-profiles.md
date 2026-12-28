---
title: "Profils d’appareils"
weight: 32
slug: device-profiles
source_hash: 4aaf80e8fde85fc1c35e66096e4c592e4da6fea1cbd5636c226cb4499317949f
---
{{< toc >}}

Un profil d’appareils définit des paramètres sur de nombreux appareils à la fois. Vous le gérez dans Procy plutôt que dans le
fichier `rport.conf` de chaque appareil, vous choisissez à quels [groupes d’appareils](/docs/devices/client-groups/) il
s’applique, et Procy l’envoie à leurs appareils en quelques secondes, sans redémarrage. Un appareil qui rejoint un groupe plus
tard reçoit la même chose. Les profils définissent comment les appareils sont [surveillés](/docs/devices/monitoring/) et
quels [tunnels entre appareils](/docs/remote-access/tunnels-between-devices/) ils ont.

Les appareils ont besoin du client Procy 0.47.0, et vous avez besoin du serveur 0.47.0 si vous l’hébergez vous-même. Les
appareils dotés de clients plus anciens continuent de fonctionner avec leur `rport.conf`. Les tunnels dans les profils nécessitent le serveur 0.48.0, et aucun
client plus récent.

## Créer un profil {#create-a-profile}

Les administrateurs trouvent les profils sous **Paramètres → Profils d’appareils**.

1. Cliquez sur **Ajouter un profil** et donnez-lui un nom.
2. Choisissez les groupes d’appareils auxquels il s’applique. Vous pouvez aussi ajouter des appareils un par un.
3. Cochez ce que le profil définit. Ce que vous ne cochez pas dépend du profil suivant et du `rport.conf` de chaque appareil.
4. Ajoutez des [tunnels](#tunnels) si les appareils en ont besoin.
5. Cliquez sur **Créer le profil**. Ouvrez-le depuis la liste pour voir où il en est sur chacun de ses
   appareils.

Un profil peut définir :

- **Supervision** : activée ou désactivée.
- **Intervalle de mesure** : de 60 à 3600 secondes.
- **Types de systèmes de fichiers** : seuls les lecteurs et points de montage avec ces systèmes de fichiers sont mesurés.
- **Lecteurs et points de montage exclus** : par exemple `/mnt/*` ou `h:`.
- **Cartes réseau** : la carte de la route par défaut, quel que soit son nom sur l’appareil ; une carte LAN et une carte WAN
  désignées par leur nom ; ou aucune.

## Tunnels {#tunnels}

Un profil peut donner à chacun de ses appareils son propre [tunnel entre appareils](/docs/remote-access/tunnels-between-devices/),
au lieu que vous en créiez un par appareil. Cliquez sur **Ajouter un tunnel** dans le profil et choisissez le sens :

- **Depuis chaque appareil** : les machines du réseau de chaque appareil se connectent à lui et atteignent un service situé
  ailleurs. Par exemple, chaque agence atteint le système de commandes du siège.
- **Vers chaque appareil** : les machines d’un site se connectent à un appareil de ce site et atteignent un service sur chaque
  appareil ou derrière lui. Par exemple, le siège atteint l’imprimante de chaque agence.

L’autre extrémité est la même pour tous les appareils : un appareil, ou jusqu’à 8 pour le
[basculement](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices). Un appareil du profil
qui est lui-même l’autre extrémité ne reçoit pas le tunnel.

**Adresse** indique où l’appareil d’entrée écoute. Depuis chaque appareil, vous pouvez choisir **L’adresse réseau de
l’appareil** : chaque appareil écoute alors sur sa propre adresse, sur la carte réseau de la route par défaut, et le tunnel
suit quand cette adresse change. Il faut pour cela le client Procy 0.47.0 sur les appareils ; pour les autres choix, 0.46.0
suffit. Si les appareils reçoivent leur adresse par DHCP, réservez-la, car les machines qui se connectent doivent la connaître.

**Premier port** et **Dernier port** : vers chaque appareil, tous les tunnels partent du même appareil d’entrée, donc chacun a
besoin de son propre port. Procy attribue à chaque appareil un port libre de la plage, et l’appareil le garde. La page du
profil indique lequel.

**Sources autorisées** commence avec les réseaux privés (`10.0.0.0/8`, `172.16.0.0/12` et `192.168.0.0/16`), car les réseaux
des sites diffèrent. Saisissez des réseaux plus restreints si vous le pouvez.

Ce sont des tunnels ordinaires : ils figurent sur la page **Tunnels** avec leur statut et leur activité, et portent le nom du
tunnel du profil et de l’appareil, par exemple « Orders (branch-12) ». Vous ne les modifiez que dans le profil. Les tunnels de
plusieurs profils s’additionnent, et les tunnels que vous avez créés vous-même restent tels quels. Comme tout appareil doté
d’un tunnel entre appareils, ces appareils restent dans la liste des appareils tant qu’ils sont hors ligne, quelle que soit la
durée, jusqu’à ce que vous les supprimiez. Ils gardent aussi leurs tunnels, même si le groupe du profil ne contient que des
appareils connectés.

{{< hint type=important >}}
Quand un appareil quitte le profil, ou que vous supprimez le tunnel ou le profil, Procy supprime le tunnel de l’appareil et
ses connexions prennent fin.
{{< /hint >}}

La page du profil montre le tunnel de chaque appareil, ou pourquoi il n’en a pas :

- **En cours de configuration** : il est créé ou modifié en quelques secondes.
- **En attente de l’adresse de l’appareil** : son client est trop ancien, ou il ne s’est pas connecté depuis que vous l’avez
  mis à jour.
- **Un autre tunnel utilise cette adresse et ce port** : modifiez l’un des deux.
- **Aucun port de la plage n’est libre** : agrandissez la plage.
- **L’appareil d’entrée a le nombre maximal de tunnels autorisé par ce serveur** : 50, sauf si le serveur fixe une autre
  valeur ([`max_per_client`](/docs/remote-access/tunnels-between-devices/#limits)). Utilisez un autre appareil d’entrée pour
  une partie des appareils.
- **L’appareil à l’autre extrémité n’existe plus** : choisissez-en un autre dans le profil.

## Quel paramètre compte {#which-setting-counts}

Plusieurs profils peuvent s’appliquer à un appareil. Pour chaque paramètre, le premier de ces éléments qui le définit compte :

1. les paramètres propres à l’appareil
2. les profils, dans l’ordre de la liste ; déplacez-les vers le haut et le bas avec les flèches
3. le `rport.conf` de l’appareil

Un profil pour tous les appareils peut ainsi définir l’intervalle, et un autre placé au-dessus un intervalle plus court pour
quelques-uns d’entre eux.

Quand vous supprimez un profil, ou qu’un appareil quitte son groupe, l’élément suivant dans cet ordre compte de nouveau.

## Paramètres d’un seul appareil {#settings-of-one-device}

L’onglet **Paramètres** d’un appareil montre chaque paramètre, sa valeur et d’où elle vient. Les administrateurs le modifient
pour cet appareil seul avec **Modifier pour cet appareil**. Sous **Cartes réseau → Ces cartes**, ils voient les
cartes que l’appareil a signalées.

L’appareil peut être dans l’un de ces états :

- **Appliqué** : l’appareil fonctionne avec les paramètres.
- **En cours d’envoi** : les paramètres sont en route.
- **En attente de l’appareil** : l’appareil est hors ligne et les recevra dès qu’il se connectera.
- **Problème** : l’appareil ne peut pas utiliser l’un d’eux, par exemple parce qu’il n’a pas de carte réseau de ce nom,
  ou il n’a pas accepté les paramètres. Pour celui qu’il ne peut pas utiliser, son `rport.conf` s’applique ; les autres sont
  utilisés.
- **Mise à jour nécessaire** : son client est antérieur à 0.47.0.
- **Refusé par l’appareil** : son `rport.conf` refuse les paramètres du serveur.

## Refuser les paramètres du serveur {#refuse-settings-from-the-server}

Pour que seul le fichier d’un appareil décide, ajoutez ceci à son `rport.conf` et redémarrez le client :

```toml
[client]
  settings_from_server = false
```

## Par l’API {#through-the-api}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/device-profiles \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Branch offices",
    "client_group_ids": ["branches"],
    "settings": {
      "monitoring": {
        "interval_s": 300,
        "fs_path_exclude": ["/mnt/*"],
        "network": {"mode": "auto"}
      }
    },
    "tunnels": [{
      "name": "Orders",
      "direction": "from_device",
      "client_ids": ["head-office"],
      "listen_host": "lan",
      "port": 8080,
      "sources": ["192.168.0.0/16"],
      "target": "127.0.0.1:80"
    }]
  }'
```

`PUT /api/v1/device-profiles/{id}` remplace un profil (renvoyez l’`id` de chaque tunnel, sinon les appareils reçoivent de
nouveaux tunnels), `PUT /api/v1/device-profiles-order` change l’ordre, et
`/api/v1/clients/{client_id}/settings` contient les paramètres d’un appareil. Voir la [référence de l’API](/docs/api/). Les
modifications figurent dans le journal d’audit.
