---
title: "Jetons d’API et authentification"
weight: 10
slug: api-authentication
source_hash: ffdff20db7812a546278c2d3f8ec3d505822c9557a163eaae58dd81c5587b085
---
{{< toc >}}

Les scripts et les intégrations appellent l’API de Procy avec un **jeton d’API** personnel. Cette page montre comment en créer un, comment
appeler l’API avec, et les autres moyens de s’authentifier. Elle s’applique à Procy hébergé et aux serveurs auto-hébergés.
Pour savoir où un serveur auto-hébergé conserve ses utilisateurs, ainsi que la connexion à deux facteurs et l’authentification déléguée, voir
[l’authentification des utilisateurs](/docs/self-hosting/user-authentication/).

## Créer un jeton d’API {#create-an-api-token}

1. Dans l’interface web, ouvrez **Paramètres → Jetons d’API** et cliquez sur **Ajouter un jeton d’API**.
2. Saisissez un **Nom**, comme « script de sauvegarde ».
3. Choisissez une **Portée** :

   | Portée | Autorise |
   | --- | --- |
   | **Lecture** | Uniquement les requêtes `GET`, pas de WebSockets. |
   | **Lecture + écriture** | Tout ce que vous pouvez faire vous-même. |
   | **Accès clients (admin)** | Uniquement les points de terminaison des identifiants de client (`/clients-auth`). Réservé aux administrateurs. |

4. Définissez éventuellement une **Expiration**. Sans elle, le jeton est valable jusqu’à ce que vous le supprimiez.
5. Copiez le jeton depuis **Jeton créé**. Il n’est affiché qu’une seule fois.

Le jeton ressemble à `Ab3dE6gH_8f14e45f-ceea-467f-a0a6-1e6f2c7b3d9a`. La partie située avant le trait de soulignement est son
**préfixe**, que la liste des jetons affiche pour que vous puissiez distinguer les jetons. **Modifier** change le nom et l’expiration d’un jeton ;
**Supprimer** le révoque immédiatement.

Un jeton agit en votre nom, avec vos autorisations, dans l’organisation où vous l’avez créé. Si vous appartenez à plusieurs
organisations, créez un jeton dans chacune de celles que vous voulez piloter par script. Vous retirer d’une organisation révoque vos jetons
dans celle-ci.

Les jetons d’API continuent de fonctionner lorsque vous vous connectez avec Google, Microsoft ou un autre fournisseur d’identité, lorsque votre organisation exige
cette connexion, et lorsque vous utilisez la connexion à deux facteurs : ce ne sont pas des mots de passe.

## Appeler l’API {#call-the-api}

Envoyez votre nom d’utilisateur et le jeton avec l’authentification HTTP basique. Sur Procy hébergé, votre nom d’utilisateur est l’adresse e-mail
avec laquelle vous vous connectez, et l’API se trouve à l’adresse `https://procy.sh/api/v1` :

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:Ab3dE6gH_8f14e45f-ceea-467f-a0a6-1e6f2c7b3d9a'

curl -s -u "$CREDS" "$PROCY/me" | jq
curl -s -u "$CREDS" "$PROCY/clients" | jq '.data[] | {id, name, connection_state}'
```

Sur un serveur auto-hébergé, utilisez son adresse, par exemple `https://procy.example.com/api/v1`.

L’API répond en JSON ; [jq](https://jqlang.github.io/jq/) le rend lisible. Les résultats se trouvent dans `data` ; les erreurs arrivent
sous forme de liste dans `errors`, chacune avec un `code`, un `title` et un `detail`. Un jeton erroné ou expiré donne `401`. Une requête
que la portée du jeton n’autorise pas est refusée avec « the scope of the provided token is not authorized for this
operation ». Après plusieurs tentatives infructueuses, le serveur répond `429` pendant un certain temps : un script doit donc s’arrêter au premier
`401` au lieu de réessayer.

Voir la [référence de l’API](/docs/api-and-cli/api-reference/) pour les points de terminaison, et
[procy-cli](/docs/api-and-cli/cli/) pour des commandes prêtes à l’emploi qui les utilisent.

{{< hint type=important >}}
Traitez un jeton comme un mot de passe : ne le mettez pas dans des scripts sous contrôle de version (lisez-le depuis une variable d’environnement ou un
gestionnaire de secrets), donnez-lui la plus petite portée qui fonctionne, et définissez une expiration pour les jetons que vous confiez à d’autres systèmes.
{{< /hint >}}

## Gérer les jetons par l’API {#manage-tokens-through-the-api}

| Méthode et chemin | Effet |
| --- | --- |
| `GET /me/tokens` | Lister vos jetons (préfixe, nom, portée, création, expiration ; jamais le secret). |
| `POST /me/tokens` | Créer un jeton : `{"name": "...", "scope": "read", "expires_at": "2027-01-01T00:00:00Z"}`. La réponse contient le jeton, une seule fois. |
| `PUT /me/tokens/{prefix}` | Modifier `name` et `expires_at`. |
| `DELETE /me/tokens/{prefix}` | Révoquer le jeton. |

## Comptes de service {#service-accounts}

Un script ou une tâche de CI ne doit pas utiliser le jeton d’une personne : il cesse de fonctionner lorsque cette personne s’en va, et dans une organisation
qui exige l’authentification unique, la tâche n’a pas de compte Google ou Microsoft avec lequel se connecter. Utilisez plutôt un **compte de service**
(serveurs avec `[storage] backend = "postgres"`, comme Procy hébergé) :

* C’est un membre dont la méthode de connexion est **service**. Il ne se connecte jamais : ni mot de passe, ni authentification unique, ni sessions. Son
  identifiant peut être n’importe quel nom, comme `ci-rollout` ; ce n’est pas forcément une adresse e-mail.
* Ses groupes déterminent ce qu’il peut faire, comme pour n’importe qui. Donnez-lui le plus petit ensemble qui fonctionne.
* Un administrateur crée et révoque ses jetons d’API ; la tâche en envoie un avec l’authentification basique sous la forme
  `<login>:<token>`. Les modifications de jetons figurent dans le journal d’audit de l’organisation.

Sur la page **Utilisateurs**, choisissez **Ajouter un compte de service**, puis **Jetons d’API** sur sa ligne. Par l’API :

```shell
# créer le compte de service (session ou jeton d'un administrateur)
curl -s -u "$ADMIN:$ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"username": "ci-rollout", "sign_in": "service", "groups": ["ci-rollout"]}' \
  https://procy.example.com/api/v1/users
# lui donner un jeton (la réponse le contient, une seule fois)
curl -s -u "$ADMIN:$ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"name": "ci 2026-12", "scope": "read+write", "expires_at": "2027-12-01T00:00:00Z"}' \
  https://procy.example.com/api/v1/users/ci-rollout/tokens | jq -r .data.token
```

| Méthode et chemin (administrateurs) | Effet |
| --- | --- |
| `GET /users/{login}/tokens` | Lister les jetons du compte de service. |
| `POST /users/{login}/tokens` | En créer un (comme `POST /me/tokens`). |
| `PUT /users/{login}/tokens/{prefix}` | Modifier son `name` et son `expires_at`. |
| `DELETE /users/{login}/tokens/{prefix}` | Le révoquer. |

Ces routes répondent `409` pour toute personne qui n’est pas un compte de service : les personnes gèrent leurs propres jetons.

Un membre existant devient un compte de service avec `PUT /users/{login}` `{"sign_in": "service"}` (ou **Modifier** sur la
page Utilisateurs) : ses sessions se terminent immédiatement, son mot de passe cesse de fonctionner, et les jetons qu’il possède déjà continuent de fonctionner. Un identifiant
qui appartient aussi à d’autres organisations ne peut pas le devenir, et personne ne peut se transformer soi-même en compte de service.

**Renouveler un jeton :** créez le nouveau jeton, faites passer la tâche dessus, puis révoquez l’ancien. Une requête avec un jeton révoqué
compte comme un échec de connexion, et après plusieurs échecs le serveur répond `429` pour tout l’identifiant pendant un certain temps, ce qui
bloquerait aussi le nouveau jeton.

## Jetons de session {#session-tokens}

L’interface web utilise des jetons de session de courte durée (JWT). Vous pouvez aussi en obtenir un pour un script, en vous connectant à
`/login` avec votre **mot de passe** et en envoyant le jeton comme jeton bearer :

```shell
TOKEN=$(curl -s -u admin:$PASSWORD "https://procy.example.com/api/v1/login?token-lifetime=3600" | jq -r .data.token)
curl -s -H "Authorization: Bearer $TOKEN" https://procy.example.com/api/v1/clients | jq
```

`token-lifetime` s’exprime en secondes : 10 minutes par défaut, 90 jours au maximum. `DELETE /logout` met fin à la session.

Cela nécessite un mot de passe, et sert donc surtout aux serveurs auto-hébergés. Sur Procy hébergé, vous vous connectez avec Google ou Microsoft et
n’avez pas de mot de passe ; utilisez un jeton d’API.

Lorsque la connexion à deux facteurs est activée, `/login` renvoie un jeton qui ne vaut que pour `/verify-2fa`. Envoyez-y le code avec
ce jeton pour obtenir un jeton de session complet ; voir
[l’authentification à deux facteurs](/docs/self-hosting/user-authentication/#two-factor-auth).

### Jetons de session pour une CLI, sans mot de passe {#session-tokens-for-a-cli-without-a-password}

Un outil en ligne de commande peut obtenir un jeton de session à la manière d’une télévision qui se connecte (une autorisation d’appareil, comme dans la RFC 8628), avec
Google, Microsoft ou un mot de passe, la connexion à deux facteurs se faisant dans le navigateur :

1. `POST /cli-login` (sans authentification, `{"client_name": "laptop"}` facultatif) renvoie un `device_code`, un court
   `user_code` comme `ABCD-EFGH`, une `verification_uri` (la page `/cli-login` de l’interface web), `expires_in`
   (600 secondes) et `interval` (5 secondes).
2. Vous ouvrez la page, en étant connecté à l’organisation que l’outil doit utiliser, vérifiez le code et l’approuvez. La page
   vous avertit lorsque la connexion a été lancée depuis un autre réseau que le vôtre (`same_ip`) : n’approuvez que les codes que votre propre outil
   vous affiche.
3. L’outil interroge `POST /cli-login/token` avec `{"device_code": "..."}` toutes les `interval` secondes. Tant que vous n’avez pas approuvé,
   il reçoit une erreur 400 avec le code `authorization_pending` (ou `slow_down`, `expired_token`, `access_denied`) ;
   puis, une seule fois, `{"token", "username", "organization", "expires_at"}`. Ajoutez `"token_lifetime"` en secondes pour choisir
   la durée de vie de la session : 30 jours par défaut, 90 jours au maximum.

La session appartient à l’identifiant qui l’a approuvée, dans l’organisation de la session d’approbation, et est connectée de la même
manière (le même fournisseur, ou un mot de passe), si bien que la politique de connexion de l’organisation s’applique. Elle peut changer d’organisation avec
`POST /me/organization`, figure parmi vos autres sessions, et `DELETE /logout` y met fin. L’adresse de la page provient
de `[oidc] ui_url`, sinon de `[signup] public_url`, sinon de `[api] base_url`, sinon de l’adresse que l’outil a appelée.

## Authentification basique avec un mot de passe {#basic-authentication-with-a-password}

Un serveur auto-hébergé accepte aussi votre nom d’utilisateur et votre mot de passe sur chaque requête, de la même manière qu’un jeton :

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/clients | jq
```

Cela cesse de fonctionner lorsque la connexion à deux facteurs est activée, lorsque votre organisation exige une connexion par un fournisseur
d’identité, et pour les identifiants qui appartiennent à plus d’une organisation. Utilisez un jeton d’API dans ces cas (et de préférence
toujours), pour que le script ne contienne pas votre mot de passe.

**Auto-hébergé :** les jetons de session sont signés avec `[api] jwt_secret`. Si vous ne le définissez pas, un secret aléatoire est créé
au premier démarrage et enregistré sous `rportd-jwt-secret.txt` dans le répertoire de données. Les serveurs qui doivent accepter les jetons les uns des autres
ont besoin du même secret (au moins 16 caractères, par exemple `openssl rand -hex 32`).
