---
title: "Qui peut accéder à un appareil"
weight: 35
slug: who-can-reach-a-device
source_hash: d72ad86ea289a764d77af324877d63ca61167c353b90b41512d8e22cb24f8d28
---
{{< toc >}}

Cette page explique qui peut accéder à un appareil, comment donner à un groupe d’utilisateurs l’accès à un appareil ou à plusieurs, et comment voir pourquoi
quelqu’un peut accéder à un appareil. Elle s’applique à Procy hébergé et aux serveurs auto-hébergés.

## En bref {#the-short-answer}

Une personne peut accéder à un appareil si l’une de ces conditions est remplie :

1. Elle est **administrateur** (membre du groupe d’utilisateurs `Administrators`). Les administrateurs accèdent à tous les appareils.
2. L’un de ses groupes d’utilisateurs figure sur la **liste propre de l’appareil**.
3. L’un de ses groupes d’utilisateurs est autorisé sur un **groupe d’appareils** dont l’appareil fait partie.

Cela détermine les appareils auxquels elle accède. Ce qu’elle peut y faire découle des
[autorisations de fonction](/docs/hosted/permissions-model/#function-permissions) de ses groupes d’utilisateurs : un groupe d’utilisateurs qui n’a que
`tunnels` peut ouvrir des tunnels et des bureaux à distance, mais ne peut pas exécuter de commandes. Sur les appareils qui nécessitent des
[demandes d’accès](/docs/remote-access/access-requests/), les personnes qui ne sont pas administrateurs ont aussi besoin d’une approbation à chaque
fois.

Un appareil dont la propre liste est vide, et qui ne fait partie d’aucun groupe d’appareils autorisant un groupe d’utilisateurs, n’est accessible qu’aux
administrateurs.

## Donner à un groupe d’utilisateurs l’accès à un appareil {#give-a-user-group-access-to-one-device}

1. Ouvrez l’appareil. Dans son onglet **Vue d’ensemble**, repérez la carte **Accès**.
2. Choisissez **Donner l’accès** et sélectionnez un ou plusieurs groupes d’utilisateurs.
3. Enregistrez.

Les membres de ces groupes peuvent accéder à l’appareil immédiatement. Pour retirer l’accès, retirez le groupe d’utilisateurs de la liste. Seuls les
administrateurs modifient la liste.

Utilisez cette méthode pour un appareil ou une poignée d’appareils. Pour de nombreux appareils, utilisez un groupe d’appareils.

## Donner à un groupe d’utilisateurs l’accès à de nombreux appareils {#give-a-user-group-access-to-many-devices}

Un [groupe d’appareils](/docs/devices/client-groups/) (appelé client group dans l’API) est un ensemble nommé d’appareils. Un groupe d’utilisateurs
autorisé sur un groupe d’appareils accède à tous les appareils qu’il contient, y compris ceux qui rejoignent le groupe plus tard.

1. Ouvrez **Paramètres → Groupes d’appareils** et choisissez **Ajouter un groupe**.
2. Choisissez les appareils qui en font partie :
   - **Appareils choisis** : choisissez des appareils dans la liste.
   - **Appareils avec un tag** : tous les appareils portant ce tag, par exemple `ci`.
   - **Règles personnalisées** : des règles sur le nom, l’OS, les libellés et plus encore (voir [Comment les règles correspondent](#how-rules-match)).
3. Vérifiez l’**aperçu**. Il liste les appareils qui correspondent en ce moment, et quelle règle a correspondu pour chacun.
4. Sous **Groupes d’utilisateurs autorisés**, choisissez les groupes d’utilisateurs qui peuvent accéder à ces appareils, par exemple `support`.
5. Enregistrez.

Vous pouvez aussi le faire du côté du groupe d’utilisateurs : ouvrez **Paramètres → Groupes d’utilisateurs**, ouvrez un groupe et choisissez les groupes
d’appareils sur lesquels il est autorisé.

Pour ajouter un appareil à un groupe d’appareils choisis, ouvrez l’appareil et choisissez **Ajouter au groupe** sur sa carte **Accès**.
Cela ne fonctionne que pour les groupes d’appareils choisis. Un groupe qui sélectionne les appareils par des règles prend les appareils qui correspondent à ses
règles : pour placer un appareil dans un tel groupe, modifiez les tags ou les libellés de l’appareil, ou modifiez les règles du groupe.

## Du côté du groupe d’utilisateurs {#the-user-groups-side}

Ouvrez **Paramètres → Groupes d’utilisateurs** et ouvrez un groupe pour tout voir à son sujet au même endroit :

- ses **membres**, que les administrateurs peuvent modifier ici ;
- ses **autorisations**, qui disent ce que les membres peuvent faire sur les appareils auxquels ils accèdent ;
- les **groupes d’appareils** sur lesquels il est autorisé, que les administrateurs peuvent modifier ici ;
- les **appareils qui le mentionnent** dans leur propre liste ;
- le **nombre d’appareils** auxquels il accède, par l’une ou l’autre voie.

Avant la suppression d’un groupe d’utilisateurs, Procy vous indique d’abord où il est utilisé. La suppression le retire aussi de tous les groupes d’appareils et de la
propre liste de chaque appareil, si bien qu’un groupe créé plus tard sous le même nom n’hérite pas de ses accès.

## Comment les règles correspondent {#how-rules-match}

Les règles d’un groupe d’appareils déterminent quels appareils en font partie.

- Un appareil doit correspondre à **toutes** les règles (ET). Au sein d’une même règle, **une seule** valeur suffit (OU). Par exemple, le tag `ci` et la famille
  d’OS `linux*` sélectionnent les appareils Linux portant le tag `ci`.
- `*` est un caractère générique : `web-*` correspond à `web-01` et à `web-02`.
- La correspondance ne tient pas compte de la casse : `Linux` correspond à `linux`.
- Une règle de tag correspond aux appareils qui ont **n’importe lequel** de ses tags ou, si vous choisissez **tous**, uniquement aux appareils qui les ont tous.
- Une règle de libellé nomme une clé de libellé et les valeurs qu’elle peut prendre, par exemple `site` = `lab-*`. L’appareil doit avoir ce libellé,
  et sa valeur doit correspondre à l’une des valeurs.
- Un groupe **sans règles ne correspond à aucun appareil**.
- **Supprimer une règle élargit le groupe** : la règle ne le limite plus, et davantage d’appareils peuvent correspondre. Vérifiez l’aperçu avant
  d’enregistrer.

Les règles peuvent porter sur l’ID du client, le nom, le nom d’hôte, l’OS, la famille d’OS, l’architecture, le noyau, les adresses IP, les tags, les libellés, la version
du client, les identifiants d’appareil avec lesquels il se connecte et le fait qu’il soit en ligne ou non. Un groupe qui porte sur l’état en ligne de l’appareil
donne et retire l’accès au fil des connexions et déconnexions des appareils.

## Ce que l’appareil transmet et ce que les administrateurs définissent {#what-the-device-reports-and-what-administrators-set}

Certaines valeurs proviennent de l’appareil à chaque connexion : son **nom, son nom d’hôte, son OS, ses adresses et la version de son client**.
Quelqu’un qui dispose d’un shell sur l’appareil peut les modifier.

D’autres sont conservées par Procy et ne peuvent pas être modifiées depuis l’appareil :

- l’**ID du client** et les **identifiants d’appareil** avec lesquels il se connecte ;
- ses **tags et libellés**. Le [fichier d’attributs](/docs/devices/attributes/) d’un nouvel appareil les définit lors de sa première connexion.
  Ensuite, vous les modifiez sur le site web ou par l’API, en ligne ou hors ligne. Modifier le fichier sur l’appareil ne les
  change plus.

Pour les groupes d’appareils qui donnent un accès, et surtout pour les groupes qui [exigent une approbation](/docs/remote-access/access-requests/),
basez les règles sur les ID de client, les identifiants, les tags ou les libellés, et non sur ce que l’appareil transmet.

## Voir pourquoi {#see-why}

**Sur l’appareil.** La carte **Accès** liste qui peut accéder à l’appareil et comment :

- les **Administrateurs**, toujours ;
- chaque groupe d’utilisateurs, avec chacune des voies par lesquelles il accède à l’appareil : « sur la liste propre de cet appareil » ou « via le groupe d’appareils `ci-runners` » ;
- si une approbation est nécessaire, de la part de qui et pour combien de temps ;
- les groupes d’appareils dont l’appareil fait partie, et pour chacun les règles qui ont correspondu, par exemple « tag `ci` » ;
- les groupes d’appareils dans lesquels l’appareil est retenu par des demandes d’accès alors qu’il n’y correspond plus.

Les personnes qui ne sont pas administrateurs voient comment elles-mêmes accèdent à l’appareil.

**Sur un groupe d’appareils.** L’aperçu de l’éditeur liste les appareils qui correspondent, avec les valeurs de règle qui ont correspondu. Lorsqu’une modification
retirerait des appareils du groupe, il les liste avant que vous enregistriez.

**Par l’API.** `GET /api/v1/clients/{client_id}/access` renvoie la même chose que la carte Accès :

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/clients/web-01/access
```

```json
{
  "data": {
    "client_id": "web-01",
    "admins_only": false,
    "own_list": ["support"],
    "groups": [
      {
        "id": "ci-runners",
        "member": true,
        "held": false,
        "list_group": false,
        "rules": [
          { "rule": "tag", "operator": "or", "patterns": ["ci*"], "values": ["ci", "linux"],
            "matched": true, "matched_values": ["ci"] }
        ],
        "allowed_user_groups": ["dev"],
        "approval": null
      }
    ],
    "user_groups": [
      { "name": "dev", "via": [{ "kind": "client_group", "id": "ci-runners" }], "approval": null },
      { "name": "support", "via": [{ "kind": "device" }], "approval": null }
    ]
  }
}
```

`via` indique comment un groupe d’utilisateurs accède à l’appareil : `device` est la liste propre de l’appareil, `client_group` un groupe d’appareils.
Les administrateurs obtiennent tous les groupes d’appareils, y compris ceux dont l’appareil ne fait pas partie, avec les règles qui n’ont pas correspondu. Les autres utilisateurs n’obtiennent
que ce qui concerne leurs propres groupes d’utilisateurs, et `you` indique comment ils accèdent à l’appareil.

## Les identifiants d’appareil ne donnent pas d’accès {#device-credentials-are-not-access}

**Paramètres → Identifiants d’appareil** (client authentication IDs dans l’API) liste les identifiants que les appareils utilisent pour se connecter à
Procy. Ils permettent à un appareil de se connecter. Ils ne déterminent pas qui peut accéder à l’appareil : c’est le rôle de la liste propre de l’appareil et de ses
groupes d’appareils. Voir [Installer et exécuter un client Procy](/docs/devices/install-and-run-a-client/).

## Référence de l’API {#api-reference}

Remplacez `https://procy.sh` par l’adresse de votre propre serveur si vous êtes en auto-hébergement. Consultez
[Authentification à l’API](/docs/api-and-cli/api-authentication/) pour les jetons. Tous ces appels nécessitent un administrateur, sauf
`GET /clients/{client_id}/access`.

| Point de terminaison | Rôle |
| --- | --- |
| `POST /api/v1/clients/{client_id}/acl` | définit la liste propre de l’appareil : `{"allowed_user_groups": ["support"]}` |
| `GET /api/v1/clients/{client_id}/access` | qui peut accéder à l’appareil et pourquoi |
| `GET`, `POST`, `PUT`, `DELETE /api/v1/client-groups` | groupes d’appareils, voir [Groupes d’appareils](/docs/devices/client-groups/) |
| `POST /api/v1/client-groups/preview` | les appareils auxquels des règles données correspondent, avant l’enregistrement |
| `POST /api/v1/client-groups/{id}/clients` | ajoute un appareil à un groupe d’appareils choisis |
| `DELETE /api/v1/client-groups/{id}/clients/{client_id}` | retire un appareil d’un groupe d’appareils choisis |
| `GET /api/v1/user-groups/{name}/access` | les membres, groupes d’appareils et appareils d’un groupe d’utilisateurs |
| `PUT /api/v1/user-groups/{name}/members` | définit les membres d’un groupe d’utilisateurs |
| `PUT /api/v1/user-groups/{name}/client-groups` | définit les groupes d’appareils sur lesquels un groupe d’utilisateurs est autorisé |

`GET /api/v1/status` renvoie `capabilities.device_access` à `true` sur les serveurs qui disposent de ces points de terminaison.
