---
title: 'Authentification des clients'
weight: 50
slug: client-authentication
source_hash: 92ca97f96e69a5532e7bb4cec7e392172ae799c14ab265c818c6329442672eaf
---

{{< toc >}}

Choisissez où un serveur auto-hébergé conserve les identifiants avec lesquels les clients se connectent : un ID d’authentification client et un mot de passe. Sur [procy.sh](https://procy.sh), et sur tout serveur fonctionnant sur [Postgres](/docs/self-hosting/postgres/), les identifiants sont stockés dans la base de données et vous les gérez sur la page **Identifiants d’appareil** de l’interface web ou via l’API ; vous pouvez ignorer cette page.

Un serveur autonome lit les identifiants des clients depuis l’une de ces trois sources :

1. des identifiants uniques dans le fichier de configuration ;
2. un fichier JSON ;
3. une table de base de données.

N’en utilisez qu’une ; vous ne pouvez pas les combiner. Avec un fichier ou une table, vous pouvez gérer les identifiants via l’API et l’interface.

## Des identifiants uniques {#a-single-credential}

{{< hint type=caution >}}
Pas pour la production. Si tous les clients partagent les mêmes identifiants, vous ne pouvez pas bloquer un seul client, et si le mot de passe fuite, vous devez reconfigurer tous les clients.
{{< /hint >}}

Dans la section `[server]` de `rportd.conf` :

```text
auth = "rport:a-strong-password12345"
```

`rportd` refuse de démarrer avec les identifiants d’exemple `clientAuth1:1234` de `rportd.example.conf`. Redémarrez `rportd` pour appliquer la modification.

Un client transmet les identifiants de l’une de ces trois manières ; la première trouvée l’emporte :

1. la ligne de commande : `--auth rport:a-strong-password12345` ;
2. son fichier de configuration, dans la section `[client]` : `auth = "rport:a-strong-password12345"` ;
3. la variable d’environnement `RPORT_AUTH`.

## Un fichier {#a-file}

Pour des identifiants propres à chaque client, créez un fichier JSON, par exemple `/var/lib/rport/client-auth.json` :

```json
{
    "client1": "yienei5Ch-quoo3Eiv",
    "client2": "ieRi1Noo2-Thaech4u",
    "client3": "Oow8ooqu-ahGh2iet"
}
```

et indiquez-le dans la section `[server]` :

```text
auth_file = "/var/lib/rport/client-auth.json"
```

`rportd` ne lit le fichier qu’au démarrage ; les modifications faites pendant qu’il tourne n’ont aucun effet avant un redémarrage. Pour gérer les identifiants via l’API et l’interface, rendez le fichier accessible en écriture à l’utilisateur `rport` (`chown rport /var/lib/rport/client-auth.json`).

## Utiliser une table de base de données {#using-a-database-table}

Configurez d’abord la connexion à la base de données dans la section `[database]` de `rportd.conf`. MySQL/MariaDB et SQLite sont pris en charge ; la [configuration d’exemple](https://github.com/pohcee/procy-server/blob/main/rportd.example.conf) explique les paramètres. Créez la table vous-même :

{{< tabs "create-table" >}}
{{< tab "MySQL/MariaDB" >}}

```sql
CREATE TABLE `clients_auth` (
  `id` varchar(100) PRIMARY KEY,
  `password` varchar(100) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
```

{{< /tab >}}
{{< tab "SQLite" >}}

```sql
CREATE TABLE `clients_auth` (
  `id` varchar(100) PRIMARY KEY,
  `password` varchar(100) NOT NULL
);
```

{{< /tab >}}
{{< /tabs >}}

Nommez ensuite la table dans la section `[server]` et redémarrez `rportd` :

```text
auth_table = "clients_auth"
```

## Sur Postgres {#on-postgres}

Sur un serveur avec `[storage] backend = "postgres"`, les paramètres `auth`, `auth_file` et `auth_table` sont refusés : les identifiants sont stockés dans Postgres, sous forme de hachages argon2id. Lorsque vous en créez, le mot de passe est affiché une seule fois (laissez-le vide et le serveur en génère un) ; ensuite, personne ne peut le lire, pas même un administrateur. Les ID d’authentification client sont uniques sur l’ensemble des organisations du serveur, car l’ID indique au serveur à quelle organisation appartient un client. [Passer à Postgres](/docs/self-hosting/postgres/#move-a-standalone-server-to-postgres) conserve les ID et mots de passe existants ; les clients continuent donc sans modification.

## Gérer les identifiants via l’API {#manage-credentials-through-the-api}

Le point de terminaison `/clients-auth` de l’[API](/docs/api/) liste, ajoute et supprime des identifiants et définit de nouveaux mots de passe (administrateurs uniquement). Il n’est pas disponible avec des identifiants uniques.

Lister les identifiants (les serveurs autonomes affichent les mots de passe, les serveurs Postgres non) :

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/clients-auth | jq
```

En ajouter :

```shell
curl -X POST https://procy.example.com/api/v1/clients-auth \
  -u admin:$PASSWORD \
  -H 'Content-Type: application/json' \
  --data-raw '{"id": "client4", "password": "<CLIENT_PASSWORD>"}'
```

Les ID et les mots de passe doivent comporter au moins 3 caractères. L’API prend en charge le filtrage et la pagination.

Donner un nouveau mot de passe à des identifiants existants (un corps vide, ou `{}`, fait générer un mot de passe par le serveur ; ou envoyez `{"password": "<NEW_PASSWORD>"}`). La réponse contient le nouveau mot de passe, une seule fois :

```shell
curl -X POST https://procy.example.com/api/v1/clients-auth/client4/password \
  -u admin:$PASSWORD
```

```json
{"data": {"id": "client4", "password": "<NEW_PASSWORD>"}}
```

Le nouveau mot de passe remplace l’ancien ; c’est ainsi que vous obtenez un mot de passe à afficher de nouveau sur Postgres, où l’ancien ne peut pas être lu. Un appareil connecté avec l’ancien mot de passe reste connecté, mais le serveur refuse l’ancien mot de passe à la prochaine connexion de l’appareil (une reconnexion ou un redémarrage) ; mettez donc à jour le paramètre `auth` de l’appareil ou réinstallez le client avec le nouveau mot de passe. Un ID inconnu reçoit une erreur HTTP 404. La modification est consignée dans le journal d’audit, sans le mot de passe.

Si un outil tiers écrit directement dans le fichier ou la table, désactivez l’accès en écriture de l’API dans `[server]` ; les écritures reçoivent alors une erreur HTTP 403 :

```text
auth_write = false
```
