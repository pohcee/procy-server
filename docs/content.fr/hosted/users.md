---
title: "Utilisateurs et groupes d’utilisateurs"
weight: 30
slug: users
source_hash: 1c3a08dd2de7f4a60f64e27118c1ef63b8c3f3ba49ad3af50b4199a3b084f286
---
{{< toc >}}

Les utilisateurs sont les personnes qui se connectent à Procy. Cette page montre comment gérer les utilisateurs, leurs groupes et leurs sessions dans
l’interface web et par l’API. Elle s’applique à Procy hébergé et aux serveurs auto-hébergés. Sur Procy hébergé, les utilisateurs sont
les membres de votre organisation : pour inviter des personnes et savoir comment elles se connectent, voir
[Organisations et membres](/docs/hosted/organizations/).

## Dans l’interface web {#in-the-web-interface}

Les administrateurs gèrent les utilisateurs dans **Paramètres** :

- **Utilisateurs** liste toutes les personnes qui peuvent se connecter, avec leurs groupes. Sur Procy hébergé, vous ajoutez des personnes avec **Inviter un membre** ;
  sur un serveur auto-hébergé avec une seule organisation, avec **Ajouter un utilisateur**. Le menu d’actions de chaque utilisateur propose **Modifier**,
  **Gérer les sessions** (voir et terminer ses connexions), **Moyens de connexion** (les comptes Google ou Microsoft liés à
  l’utilisateur, que vous pouvez dissocier) et **Retirer de l’organisation** ou **Supprimer**.
- **Groupes d’utilisateurs** liste les groupes, les autorisations que chacun accorde et le nombre d’appareils auxquels chacun accède. Un utilisateur obtient
  toutes les autorisations de tous les groupes dont il fait partie. Voir le [modèle d’autorisations](/docs/hosted/permissions-model/). Ouvrez un groupe
  pour voir et modifier ses **membres** et les **groupes d’appareils** sur lesquels il est autorisé, et pour voir les appareils qui le mentionnent dans
  leur propre liste. Voir [Qui peut accéder à un appareil](/docs/devices/who-can-reach-a-device/#the-user-groups-side).

Chaque utilisateur gère son propre mot de passe, son authentification à deux facteurs et sa méthode de connexion dans **Paramètres → Profil**.

Retirer ou supprimer un utilisateur met fin à ses sessions et révoque ses jetons d’API immédiatement.

## Mots de passe {#passwords}

Lorsque les utilisateurs ont des mots de passe, le serveur les hache avant de les stocker. Un nouveau mot de passe doit compter au moins 14 caractères
et passer une vérification contre les mots et motifs courants. Sur un serveur auto-hébergé, `password_min_length` et
`password_zxcvbn_minscore` dans la section `[api]` modifient ces règles.

Les comptes qui [se connectent uniquement par authentification unique](/docs/hosted/organizations/#require-single-sign-on) n’ont pas besoin de mot de passe.

## Par l’API {#through-the-api}

Les points de terminaison `/users` et `/user-groups` gèrent les utilisateurs et les groupes. Ils nécessitent un administrateur. La
[référence de l’API](/docs/api/) liste tous les champs. Les exemples utilisent un [jeton d’API](/docs/api-and-cli/api-authentication/) ;
remplacez `https://procy.sh` par l’adresse de votre propre serveur si vous êtes en auto-hébergement.

### Lister les utilisateurs {#list-users}

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/users
```

```json
{
  "data": [
    { "username": "admin@example.com", "groups": ["Administrators"] },
    { "username": "ops@example.com", "groups": ["Operators"] }
  ]
}
```

La liste ne contient jamais les hachages des mots de passe.

### Créer un utilisateur {#create-a-user}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/users \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "username": "ops@example.com",
    "password": "<NEW_PASSWORD>",
    "groups": ["Operators"]
  }'
```

Sur Procy hébergé, préférez **Inviter un membre** dans l’interface web : cette action gère aussi les personnes qui ont déjà un compte dans
une autre organisation.

### Modifier un utilisateur {#change-a-user}

N’envoyez que les champs que vous voulez modifier. `groups` remplace la liste entière : incluez donc tous les groupes dans lesquels l’utilisateur doit
rester :

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/users/ops@example.com \
  -H 'Content-Type: application/json' \
  --data-raw '{ "groups": ["Operators", "Support"] }'
```

Les modifications de groupes prennent effet immédiatement, y compris pour les sessions déjà ouvertes. Un changement de mot de passe prend effet à la
prochaine connexion de l’utilisateur : une session déjà ouverte continue de fonctionner jusqu’à sa fin. Pour y mettre fin tout de suite, supprimez les
sessions de l’utilisateur (`DELETE /api/v1/users/{user}/sessions`) ou utilisez **Gérer les sessions** dans l’interface web.

### Supprimer un utilisateur {#delete-a-user}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/users/ops@example.com
```

Sur Procy hébergé, cela retire l’utilisateur de votre organisation uniquement.

### Définir les autorisations d’un groupe {#set-a-groups-permissions}

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/Operators \
  -H 'Content-Type: application/json' \
  --data-raw '{ "permissions": { "commands": true, "tunnels": true, "monitoring": true } }'
```

### Définir les membres d’un groupe {#set-a-groups-members}

Envoyez la liste complète des membres du groupe dans cette organisation. Les personnes omises quittent le groupe :

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/support/members \
  -H 'Content-Type: application/json' \
  --data-raw '{ "users": ["alice@example.com", "bob@example.com"] }'
```

Les mêmes règles s’appliquent que lorsque vous modifiez les groupes d’un utilisateur : une organisation garde au moins un administrateur, et là où
les utilisateurs ne peuvent pas être modifiés (un seul utilisateur statique), le serveur refuse.

### Définir les groupes d’appareils sur lesquels un groupe est autorisé {#set-the-device-groups-a-group-is-allowed-on}

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/support/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{ "client_groups": ["ci-runners", "web-servers"] }'
```

Cela définit exactement quels [groupes d’appareils](/docs/devices/client-groups/) autorisent le groupe d’utilisateurs : il est ajouté à ceux qui sont listés
et retiré des autres. `GET /api/v1/user-groups/support/access` affiche ses membres, ses groupes d’appareils, les appareils
qui le mentionnent et le nombre d’appareils auxquels il accède.

### Supprimer un groupe {#delete-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/user-groups/support
```

Cela retire aussi le groupe de tous les groupes d’appareils et de la propre liste de chaque appareil, et enregistre chaque retrait dans le journal
d’audit. Un groupe créé plus tard sous le même nom commence sans aucun accès.

## Auto-hébergé : où les utilisateurs sont stockés {#self-hosted-where-users-are-stored}

Sur un serveur auto-hébergé, les utilisateurs se trouvent dans une base de données, un fichier JSON ou un seul utilisateur statique, comme décrit dans
[Authentification à l’API](/docs/api-and-cli/api-authentication/). Cela change ce que vous pouvez faire :

- **Base de données :** tout ce qui figure sur cette page fonctionne. Les autorisations des groupes nécessitent la table `group_details`
  (`auth_group_details_table`).
- **Fichier JSON (`auth_file`) :** l’API des utilisateurs fonctionne, mais les modifications faites en dehors de l’API ne sont lues qu’au redémarrage de `rportd`.
  Les autorisations des groupes ne peuvent pas être stockées : seuls les `Administrators` peuvent donc utiliser la plupart des fonctions.
- **Utilisateur statique unique (`auth`) :** il n’y a pas de gestion des utilisateurs.

Créez au moins un utilisateur dans le groupe `Administrators` avant d’utiliser l’API des utilisateurs.
