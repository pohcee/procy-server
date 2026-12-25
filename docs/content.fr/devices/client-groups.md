---
title: "Groupes d’appareils"
weight: 30
slug: client-groups
source_hash: 9a8e4d1e7db9a1b8094e2ae2ace91dacba14b11018dd0bcca61470483d13c0fa
---
{{< toc >}}

Un groupe d’appareils est un ensemble nommé d’appareils. L’API et la configuration l’appellent **client group** (`/client-groups`).
Utilisez les groupes pour [donner à des groupes d’utilisateurs l’accès](/docs/devices/who-can-reach-a-device/) à de nombreux appareils à la fois, pour exécuter des commandes
et des planifications sur de nombreux appareils, et pour filtrer la liste des appareils. Un groupe peut lister des appareils choisis ou les sélectionner par des règles,
par exemple tous les appareils Linux portant un tag. Les appareils qui correspondent aux règles rejoignent le groupe d’eux-mêmes. Cette page s’applique à
Procy hébergé et aux serveurs auto-hébergés.

## Gérer les groupes {#manage-groups}

Les administrateurs voient les groupes dans **Paramètres → Groupes d’appareils**, avec le nombre d’appareils de chacun, combien d’entre eux
sont en ligne, ses règles en toutes lettres et ses **Groupes d’utilisateurs autorisés**. Un groupe sans groupe d’utilisateurs autorisé affiche
**Administrateurs uniquement** : personne d’autre n’accède à ses appareils par son intermédiaire. Sur la page **Appareils**, le sélecteur de groupe filtre
la liste par groupe.

**Ajouter un groupe** ouvre l’éditeur. Donnez au groupe un ID et une description, puis choisissez ses appareils :

- **Appareils choisis** : choisissez des appareils dans une liste. Le groupe contient exactement ces appareils, et vous pouvez en ajouter ou en retirer un à la
  fois, y compris depuis la carte **Accès** de l’appareil (**Ajouter au groupe**).
- **Appareils avec un tag** : tous les appareils portant un tag, par exemple `ci`.
- **Règles personnalisées** : une ligne par règle, comme la famille d’OS, le nom ou un libellé, avec « Appareils qui correspondent à **toutes** ces règles ».
  Les valeurs sont des pastilles ; `*` est un caractère générique. Une règle de tag peut exiger **n’importe lequel** ou **tous** ses tags.

Pendant la modification, l’**aperçu** liste les appareils qui correspondraient, avec les valeurs de règle qui ont correspondu pour chacun. Lorsqu’une
modification ferait sortir des appareils du groupe, l’aperçu les liste. L’enregistrement d’un groupe qui ne correspond à aucun appareil vous demande
une confirmation.

Sous **Groupes d’utilisateurs autorisés**, choisissez parmi vos groupes d’utilisateurs existants. Leurs membres accèdent à tous les appareils du groupe. Vous
pouvez aussi le définir depuis le groupe d’utilisateurs : voir [Qui peut accéder à un appareil](/docs/devices/who-can-reach-a-device/#the-user-groups-side).

Modifier les règles d’un groupe dans l’éditeur envoie les nouvelles règles. Ne modifier que sa description ou ses groupes d’utilisateurs autorisés laisse
les règles telles quelles.

## Règles {#rules}

Les `params` d’un groupe déterminent quels appareils en font partie. Chaque paramètre accepte une liste de valeurs :

- une valeur exacte, sans tenir compte de la casse : `"client_id": ["web-01", "web-02"]` sélectionne ces deux appareils ;
- une valeur avec des caractères génériques `*`, sans tenir compte de la casse : `"os_family": ["linux*", "*win*"]` sélectionne les appareils dont la famille d’OS commence
  par `linux` ou contient `win`.

Un appareil correspond à un paramètre s’il correspond à l’une de ses valeurs. Avec plusieurs paramètres, un appareil doit correspondre à tous :

```json
"params": {
  "tag": ["QA", "my-tag*"],
  "os_family": ["linux*", "ubuntu*"]
}
```

sélectionne les appareils qui ont le tag `QA` ou un tag commençant par `my-tag`, **et** dont la famille d’OS commence par `linux`
ou `ubuntu`. Pour un paramètre qui a plusieurs valeurs sur l’appareil, comme les tags ou les adresses IP, une seule valeur correspondante
suffit.

Pour exiger plusieurs tags à la fois, utilisez `and` :

```json
"params": {
  "tag": { "and": ["Linux", "Datacenter 3"] }
}
```

`or` fonctionne de la même manière et c’est la valeur par défaut pour une simple liste.

Une règle de libellé liste des clés de libellé et les valeurs que chacune peut prendre :

```json
"params": {
  "label": { "site": ["lab-*"], "role": ["web", "db"] }
}
```

sélectionne les appareils qui ont un libellé `site` commençant par `lab-` **et** un libellé `role` valant `web` ou `db`. Chaque clé listée doit
être présente sur l’appareil.

Trois points à garder à l’esprit :

- Un groupe **sans règles** (`"params": {}`) ne correspond à aucun appareil.
- Une règle omise ne limite pas le groupe : **supprimer une règle l’élargit** donc. Une règle avec une liste vide
  (`"client_id": []`) ne correspond à aucun appareil.
- Les tags et libellés sont [conservés par Procy](/docs/devices/attributes/) et ne peuvent pas être modifiés depuis l’appareil. Le nom, le nom d’hôte,
  l’OS, les adresses et la version proviennent de l’appareil à chaque connexion.

Les paramètres sont `client_id`, `name`, `hostname`, `os`, `os_arch`, `os_family`, `os_kernel`, `ipv4`, `ipv6`,
`tag`, `label`, `version` (version du client), `address`, `client_auth_id` (les
[identifiants d’appareil](/docs/devices/who-can-reach-a-device/#device-credentials-are-not-access) avec lesquels l’appareil se connecte)
et `connection_state`.

Le champ `client_ids` d’un groupe liste les appareils qui en font partie. Il est en lecture seule.

## Gérer les groupes par l’API {#manage-groups-through-the-api}

Les points de terminaison `/client-groups` créent, modifient, listent et suppriment les groupes d’appareils. Modifier un groupe nécessite un administrateur.
Remplacez `https://procy.sh` par l’adresse de votre propre serveur si vous êtes en auto-hébergement, et consultez
[Authentification à l’API](/docs/api-and-cli/api-authentication/) pour les jetons.

### Créer un groupe {#create-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### Modifier un groupe {#change-a-group}

Une modification remplace la description et les groupes d’utilisateurs autorisés. Omettez `params` pour conserver les règles du groupe telles
quelles, ou envoyez `"params": {}` pour les supprimer. Cette modification définit les trois :

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/client-groups/qa-linux \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA", "my-tag*"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### Afficher un groupe {#show-a-group}

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/client-groups/qa-linux
```

```json
{
  "data": {
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "os_family": ["linux*", "ubuntu*"],
      "tag": ["QA", "my-tag*"]
    },
    "allowed_user_groups": ["QA"],
    "client_ids": ["qa-ubuntu-16", "qa-ubuntu-20"]
  }
}
```

La réponse liste tous les paramètres ; ceux qui ne sont pas définis valent `null` (omis ci-dessus). `GET /api/v1/client-groups` liste
tous les groupes.

### Prévisualiser les règles d’un groupe {#preview-a-groups-rules}

`POST /api/v1/client-groups/preview` renvoie les appareils auxquels des règles correspondraient, sans rien enregistrer. Ajoutez
`group_id` lorsque vous modifiez un groupe, pour voir aussi les appareils qui en sortiraient :

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/preview \
  -H 'Content-Type: application/json' \
  --data-raw '{"params": {"tag": ["ci"]}, "group_id": "ci-runners"}'
```

```json
{
  "data": {
    "total": 2,
    "connected": 1,
    "clients": [
      { "id": "runner-01", "name": "runner-01", "hostname": "runner-01", "connection_state": "connected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci", "linux"],
                    "matched": true, "matched_values": ["ci"] }] },
      { "id": "runner-02", "name": "runner-02", "hostname": "runner-02", "connection_state": "disconnected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci"],
                    "matched": true, "matched_values": ["ci"] }] }
    ],
    "truncated": false,
    "leaving": [{ "id": "web-01", "name": "web-01" }]
  }
}
```

`clients` liste au plus 200 appareils, triés par nom ; `total` les compte tous. Les règles que l’enregistrement refuserait donnent une erreur 400
avec le même message.

### Ajouter ou retirer un seul appareil {#add-or-remove-one-device}

Pour un groupe d’appareils choisis (sa seule règle est `client_id`, ou il n’a pas de règles), ajoutez ou retirez un appareil sans
envoyer le groupe entier :

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/ci-runners/clients \
  -H 'Content-Type: application/json' \
  --data-raw '{"client_id": "web-01"}'

curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/ci-runners/clients/web-01
```

Un groupe qui sélectionne les appareils selon d’autres règles répond 409 (`group_has_rules`). Retirer le dernier appareil laisse
`"client_id": []`, qui ne correspond à aucun appareil.

### Supprimer un groupe {#delete-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/qa-linux
```

Les appareils eux-mêmes ne sont pas affectés.
