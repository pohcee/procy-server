---
title: "Profils d’appareils"
weight: 32
slug: device-profiles
source_hash: 1e6755d36260fbec3154137abda4b8d997141074ff3d8d0a3e472878f437a7a1
---
{{< toc >}}

Un profil d’appareils définit des paramètres sur de nombreux appareils à la fois. Vous le gérez dans Procy plutôt que dans le
fichier `rport.conf` de chaque appareil, vous choisissez à quels [groupes d’appareils](/docs/devices/client-groups/) il
s’applique, et Procy l’envoie à leurs appareils en quelques secondes, sans redémarrage. Un appareil qui rejoint un groupe plus
tard reçoit les mêmes paramètres. Pour l’instant, les profils définissent comment les appareils sont
[surveillés](/docs/devices/monitoring/).

Les appareils ont besoin du client Procy 0.47.0, et vous avez besoin du serveur 0.47.0 si vous l’hébergez vous-même. Les
appareils dotés de clients plus anciens continuent de fonctionner avec leur `rport.conf`.

## Créer un profil {#create-a-profile}

Les administrateurs trouvent les profils sous **Paramètres → Profils d’appareils**.

1. Cliquez sur **Ajouter un profil** et donnez-lui un nom.
2. Choisissez les groupes d’appareils auxquels il s’applique. Vous pouvez aussi ajouter des appareils un par un.
3. Cochez ce que le profil définit. Ce que vous ne cochez pas dépend du profil suivant et du `rport.conf` de chaque appareil.
4. Cliquez sur **Créer le profil**. Ouvrez-le depuis la liste pour voir où il en est sur chacun de ses
   appareils.

Un profil peut définir :

- **Supervision** : activée ou désactivée.
- **Intervalle de mesure** : de 60 à 3600 secondes.
- **Types de systèmes de fichiers** : seuls les lecteurs et points de montage avec ces systèmes de fichiers sont mesurés.
- **Lecteurs et points de montage exclus** : par exemple `/mnt/*` ou `h:`.
- **Cartes réseau** : la carte de la route par défaut, quel que soit son nom sur l’appareil ; une carte LAN et une carte WAN
  désignées par leur nom ; ou aucune.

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
    }
  }'
```

`PUT /api/v1/device-profiles/{id}` remplace un profil, `PUT /api/v1/device-profiles-order` change l’ordre, et
`/api/v1/clients/{client_id}/settings` contient les paramètres d’un appareil. Voir la [référence de l’API](/docs/api/). Les
modifications figurent dans le journal d’audit.
