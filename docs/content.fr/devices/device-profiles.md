---
title: "Profils d’appareils"
weight: 32
slug: device-profiles
source_hash: c9f6dad47a2d974da928d6453ba339a8f55ab51b98a6414771249232ccb0120a
---
{{< toc >}}

Un profil d’appareils définit des paramètres sur de nombreux appareils à la fois. Vous le gérez dans Procy plutôt que dans le
fichier `rport.conf` de chaque appareil, vous choisissez à quels [groupes d’appareils](/docs/devices/client-groups/) il
s’applique, et Procy l’envoie à leurs appareils en quelques secondes, sans redémarrage. Un appareil qui rejoint un groupe plus
tard reçoit la même chose. Les profils définissent comment les appareils sont [surveillés](/docs/devices/monitoring/) et
quels [tunnels entre appareils](/docs/remote-access/tunnels-between-devices/), copies, [lecteurs
cloud](/docs/remote-access/cloud-storage/) et [sauvegardes](/docs/devices/backups/) ils ont.

Les appareils ont besoin du client Procy 0.47.0, et vous avez besoin du serveur 0.47.0 si vous l’hébergez vous-même. Les
appareils dotés de clients plus anciens continuent de fonctionner avec leur `rport.conf`. Les tunnels dans les profils nécessitent le serveur 0.48.0, et aucun
client plus récent. Les copies et lecteurs cloud dans les profils nécessitent le serveur 0.49.0 et le client 0.44.0. Les
sauvegardes dans les profils nécessitent le serveur 0.50.0 et le client 0.50.0.

## Créer un profil {#create-a-profile}

Les administrateurs trouvent les profils sous **Paramètres → Profils d’appareils**.

1. Cliquez sur **Ajouter un profil** et donnez-lui un nom.
2. Choisissez les groupes d’appareils auxquels il s’applique. Vous pouvez aussi ajouter des appareils un par un.
3. Cochez ce que le profil définit. Ce que vous ne cochez pas dépend du profil suivant et du `rport.conf` de chaque appareil.
4. Ajoutez des [tunnels](#tunnels), des [copies et lecteurs cloud](#cloud-storage), et des [sauvegardes](#backups), si
   les appareils en ont besoin.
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

**Chemin des données** : par le serveur Procy, directement entre les deux appareils si possible, ou uniquement en direct. Ce
choix s’applique au tunnel de chaque appareil. Le direct nécessite le client Procy 0.52.0 sur les deux ; voir
[connexions directes](/docs/devices/direct-connections/).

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

## Stockage cloud {#cloud-storage}

Un profil peut donner à chacun de ses appareils des [copies](/docs/remote-access/cloud-storage/#copies) et des [lecteurs
cloud](/docs/remote-access/cloud-storage/#cloud-drives), dans un emplacement de stockage ou dans le [stockage
partagé](/docs/remote-access/shared-storage/). Par exemple, chaque agence copie `D:\Exports` dans le même bucket, chacune dans
son propre dossier. Cliquez sur **Ajouter la copie** ou **Ajouter un lecteur cloud** dans le profil. Les paramètres sont ceux
de la copie ou du lecteur d’un seul appareil, sauf ceux-ci :

- **Dossier dans l’emplacement** : `{device}` représente le dossier propre à chaque appareil. Il doit être l’un des dossiers
  quand les appareils y écrivent, pour qu’ils n’écrasent pas les fichiers les uns des autres : `{device}/Exports/` devient
  `branch-12/Exports/` sur l’appareil « branch-12 ». Sans lui, tous les appareils utilisent le même dossier, ce que seuls
  peuvent faire une copie en téléchargement et un lecteur en lecture seule.
- **Dossier sur chaque appareil** : un dossier Windows comme `D:\Exports`, ou un dossier comme `/srv/exports` pour les autres
  appareils. Pour un groupe qui a les deux, ajoutez une copie pour chacun. Les lecteurs partagés enregistrés ne sont pas
  possibles, car ils appartiennent à un seul appareil.
- **Première lettre de lecteur libre** : chaque appareil Windows reçoit la première lettre à partir de Z: en descendant
  qu’aucun autre de ses lecteurs cloud n’utilise. Procy ne voit pas quelles autres lettres y sont prises. Choisissez une lettre
  si elle doit être la même sur tous les appareils.

Le dossier d’un appareil prend le nom de l’appareil au moment où sa copie ou son lecteur est créé, ou ce nom suivi d’un numéro
si une autre copie ou un autre lecteur utilise déjà ce dossier. Il reste le même si vous renommez l’appareil plus tard.

Un dossier dans lequel un appareil a écrit reste celui de cet appareil, même si vous le retirez du profil ou le supprimez. Un
autre appareil du même nom reçoit un dossier avec un numéro : ses fichiers ne se mélangent donc jamais à ceux du premier.

Ce sont des copies et des lecteurs cloud ordinaires : chacun figure dans l’onglet **Fichiers → Stockage cloud** de son appareil, où vous
pouvez aussi lancer ou mettre en pause une copie. Vous ne les modifiez et ne les supprimez que dans le profil. Ceux de
plusieurs profils s’additionnent, et ceux que vous avez créés vous-même restent tels quels.

{{< hint type=important >}}
Quand un appareil quitte le profil, ou que vous supprimez la copie, le lecteur ou le profil, la copie s’arrête, et le lecteur
est retiré une fois les fichiers en attente envoyés. Tous les autres fichiers restent, sur l’appareil et dans le bucket.
{{< /hint >}}

La page du profil montre où en est la copie ou le lecteur de chaque appareil, ou pourquoi il n’en a pas :

- **Une autre copie ou un autre lecteur cloud utilise ce dossier de l’emplacement de stockage** : voir [un dossier, un seul
  rédacteur](/docs/remote-access/cloud-storage/#one-folder-one-writer). Choisissez un autre dossier dans le profil.
- **Un autre lecteur cloud de l’appareil a cette lettre de lecteur ou ce dossier** : modifiez l’un des deux.
- **Ce dossier est destiné à un autre système d’exploitation**, ou **ce n’est pas un appareil Windows** : rien à faire si le
  groupe contient les deux types d’appareils.
- **L’emplacement de stockage n’existe plus, ou le stockage partagé est désactivé** : choisissez-en un autre dans le profil.
- **Le client Procy de cet appareil ne prend pas en charge le stockage cloud** : mettez-le à jour, ou retirez
  `enabled = false` sous [`[storage]`](/docs/devices/cloud-storage/) dans son `rport.conf`.

## Sauvegardes {#backups}

Un profil peut donner une [sauvegarde](/docs/devices/backups/) à chacun de ses appareils. Par exemple, chaque agence
copie la sauvegarde la plus récente de `D:\Backups` dans le même bucket, chacune dans son propre dossier. Cliquez sur
**Ajouter une sauvegarde** dans le profil. Les réglages sont ceux de la sauvegarde d’un seul appareil, sauf ceux-ci :

- **Dossier dans l’emplacement** : `{device}` remplace le dossier propre à chaque appareil, et doit être l’un des
  dossiers, par exemple `{device}/Nightly/`.
- **Dossier sur chaque appareil** : un dossier Windows comme `D:\Backups`, ou un dossier comme `/srv/backups` pour les
  autres appareils.

Le profil n’indique pas quand les sauvegardes s’exécutent. Une fois le profil enregistré, ajoutez pour lui une
planification de type **Sauvegarde** sur la page **Planifications** : choisissez la sauvegarde du profil sous **Quoi
exécuter**. Elle s’exécute sur tous les appareils du profil.

Chaque appareil dont le client Procy est en version 0.50.0 ou ultérieure reçoit une sauvegarde. Ce sont des sauvegardes
ordinaires : chacune figure sur la page **Sauvegardes** et dans l’onglet **Fichiers → Stockage cloud** de son appareil, où vous
pouvez aussi l’exécuter et la mettre en pause. Vous ne les modifiez et ne les supprimez que dans le profil.

{{< hint type=important >}}
Quand un appareil quitte le profil, ou que vous supprimez la sauvegarde ou le profil, Procy supprime le réglage de
sauvegarde de l’appareil. Les sauvegardes déjà copiées restent dans le bucket.
{{< /hint >}}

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
      "target": "127.0.0.1:80",
      "path": "direct_first"
    }]
  }'
```

`PUT /api/v1/device-profiles/{id}` remplace un profil (renvoyez l’`id` de chaque tunnel, copie, lecteur cloud et
sauvegarde, sinon les appareils en reçoivent de nouveaux), `PUT /api/v1/device-profiles-order` change l’ordre, et
`/api/v1/clients/{client_id}/settings` contient les paramètres d’un appareil. Voir la [référence de l’API](/docs/api/). Les
modifications figurent dans le journal d’audit.
