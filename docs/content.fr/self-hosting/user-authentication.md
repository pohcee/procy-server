---
title: "Authentification des utilisateurs"
weight: 25
slug: user-authentication
source_hash: b621a46097ccca8dd36c3ff08282d7305534dcab42b0059f709c8508fb1d3cf2
---
{{< toc >}}

**Auto-hébergement uniquement.** Cette page explique où un `rportd` auto-hébergé conserve ses utilisateurs et mots de passe, la connexion à deux facteurs, et la délégation de l’authentification à un proxy inverse. Sur Procy hébergé, les personnes se connectent avec Google ou Microsoft et les membres sont gérés dans les [organisations](/docs/hosted/organizations/). Pour les jetons d’API et l’appel de l’API, voir [jetons d’API et authentification](/docs/api-and-cli/api-authentication/).

{{< hint type=tip >}}
Dans la mesure du possible, laissez les personnes se connecter par votre fournisseur d’identité avec [OIDC](/docs/self-hosting/oidc/) plutôt que de conserver des mots de passe sur le serveur. Les scripts utilisent alors des [jetons d’API](/docs/api-and-cli/api-authentication/).
{{< /hint >}}

## Stocker les identifiants, gérer les utilisateurs {#storing-credentials-managing-users}

`rportd` lit ses utilisateurs à l’un de ces trois endroits :

1. un utilisateur unique avec un mot de passe en clair dans `rportd.conf`,
2. un fichier d’utilisateurs avec des mots de passe hachés par bcrypt,
3. des tables de base de données avec des mots de passe hachés par bcrypt.

Utilisez-en exactement un ; `rportd` refuse de démarrer avec plusieurs. Pour gérer les utilisateurs dans l’interface web ou via l’API, stockez-les dans une base de données. Un serveur sur [Postgres](/docs/self-hosting/postgres/) conserve les utilisateurs dans Postgres et n’a besoin d’aucune des options ci-dessous.

{{< hint type=important title="Les autorisations nécessitent une base de données" >}}
Seule une base de données dotée d’une table `group_details` (`auth_group_details_table`) peut stocker les [autorisations des groupes d’utilisateurs](/docs/hosted/permissions-model/). Avec un utilisateur unique ou un fichier d’utilisateurs, les autorisations ne peuvent pas être évaluées ; seuls les membres de `Administrators` peuvent donc exécuter des commandes et des scripts, créer des tunnels, ou utiliser le coffre-fort, le planificateur et les envois de fichiers ; tous les autres utilisateurs reçoivent « 403 Forbidden ». `rportd` consigne un avis à ce sujet au démarrage.
{{< /hint >}}

### Utilisateur unique codé en dur {#hardcoded-single-user}

Dans la section `[api]` de `rportd.conf` :

```toml
[api]
  auth = "admin:<your-password>"
```

`rportd` refuse de démarrer avec les identifiants d’exemple de `rportd.example.conf`. La connexion à deux facteurs n’est pas disponible avec un utilisateur unique.

### Fichier d’utilisateurs {#user-file}

Pour plusieurs utilisateurs, créez un fichier JSON avec des mots de passe hachés par bcrypt :

{{< tabs "user-file" >}}
{{< tab "2FA désactivée" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"]
  },
  {
    "username": "bunny",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Bunnies"]
  }
]
```

{{< /tab >}}
{{< tab "2FA par e-mail ou Pushover" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"],
    "two_fa_send_to": "admin@example.com"
  }
]
```

{{< /tab >}}
{{< tab "Application d’authentification (TOTP)" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"],
    "totp_secret": ""
  }
]
```

`totp_secret` est rempli lorsque l’utilisateur crée un secret avec `/me/totp-secret`.

{{< /tab >}}
{{< /tabs >}}

Indiquez-le à `rportd`, par exemple `/var/lib/rport/api-auth.json`, et assurez-vous qu’aucune autre option d’authentification n’est définie :

```toml
[api]
  auth_file = "/var/lib/rport/api-auth.json"
```

Le fichier est lu au démarrage et lors d’un rechargement (`kill -SIGUSR1 <pid>`) ; les modifications faites pendant que `rportd` tourne n’ont aucun effet d’ici là. Créez des hachages bcrypt avec `htpasswd` des utilitaires Apache et copiez la partie située après les deux-points :

```shell
htpasswd -nbB admin 'Super-Secret$Passw0rD'
admin:$2y$05$Wgzg0fwtiCNYfP69k2uYKuYbmmFtd5RPK7W7mkgemuGkfXB2kgcdW
```

### Base de données {#database}

Pour conserver les utilisateurs dans une base de données (par exemple pour les partager avec d’autres logiciels), configurez la connexion globale à la base de données dans la section `[database]` de `rportd.conf` (MySQL/MariaDB ou SQLite ; voir `rportd.example.conf`), puis nommez les tables dans `[api]` :

```toml
[api]
  #auth = ... et auth_file = ... ne doivent pas être définis
  auth_user_table = "users"
  auth_group_table = "groups"
  auth_group_details_table = "group_details"
```

Créez les tables. Les mots de passe sont hachés par bcrypt ; `two_fa_send_to` et `totp_secret` sont nécessaires pour la connexion à deux facteurs.

{{< tabs "db-tables" >}}
{{< tab "MySQL/MariaDB" >}}

```toml
[database]
  db_type = "mysql"
  db_host = "localhost:3306"
  #db_host = "socket:/var/run/mysqld/mysqld.sock"
  db_user = "rport"
  db_password = "<password>"
  db_name = "rport"
```

```sql
CREATE TABLE `users` (
  `username` varchar(150) NOT NULL,
  `password` varchar(255) NOT NULL,
  `password_expired` bool NOT NULL default false,
  `two_fa_send_to` varchar(150),
  `token` varchar(128) default NULL,
  `totp_secret` longtext,
  UNIQUE KEY `username` (`username`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
CREATE TABLE `groups` (
  `username` varchar(150) NOT NULL,
  `group` varchar(150) NOT NULL,
  UNIQUE KEY `username_group` (`username`,`group`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
CREATE TABLE `group_details` (
  `name` varchar(150) NOT NULL,
  `permissions` longtext DEFAULT '{}',
  UNIQUE KEY `name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
```

{{< /tab >}}
{{< tab "SQLite" >}}

```toml
[database]
  db_type = "sqlite"
  db_name = "/var/lib/rport/database.sqlite3"
```

Créez le fichier, appartenant à l’utilisateur `rport`, ainsi que les tables :

```shell
sudo -u rport sqlite3 /var/lib/rport/database.sqlite3
```

```sql
CREATE TABLE "users" (
  "username" TEXT(150) NOT NULL,
  "password" TEXT(255) NOT NULL,
  "password_expired" BOOLEAN NOT NULL CHECK (password_expired IN (0, 1)) DEFAULT 0,
  "token" TEXT(36) DEFAULT NULL,
  "two_fa_send_to" TEXT(150),
  "totp_secret" TEXT
);
CREATE UNIQUE INDEX "main"."username" ON "users" ("username" ASC);
CREATE TABLE "groups" (
  "username" TEXT(150) NOT NULL,
  "group" TEXT(150) NOT NULL
);
CREATE UNIQUE INDEX "main"."username_group" ON "groups" ("username" ASC, "group" ASC);
CREATE TABLE "group_details" (
  "name" TEXT(150) NOT NULL,
  "permissions" TEXT DEFAULT "{}"
);
CREATE UNIQUE INDEX "main"."group_details_name" ON "group_details" ("name" ASC);
```

{{< /tab >}}
{{< /tabs >}}

Redémarrez `rportd`, puis ajoutez le premier administrateur. Hachez un mot de passe robuste avec `htpasswd -nbB admin '<password>'` et insérez-le :

```sql
INSERT INTO users (username, password) VALUES ('admin', '<bcrypt hash>');
INSERT INTO groups VALUES ('admin', 'Administrators');
```

Avec la connexion à deux facteurs par e-mail ou Pushover, définissez aussi `two_fa_send_to` pour l’utilisateur.

### Gérer les utilisateurs {#manage-users}

Lorsque les utilisateurs sont dans une base de données, les administrateurs les gèrent dans l’interface web (**Paramètres → Utilisateurs** et **Groupes d’utilisateurs**) ou via l’API :

```shell
# lister
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/users | jq
# ajouter
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/users \
  -H 'Content-Type: application/json' \
  --data-raw '{"username": "willy", "password": "<NEW_PASSWORD>", "groups": ["Administrators"]}'
# changer un mot de passe
curl -s -u admin:$PASSWORD -X PUT https://procy.example.com/api/v1/users/willy \
  -H 'Content-Type: application/json' \
  --data-raw '{"password": "<NEW_PASSWORD>"}'
```

Les nouveaux mots de passe doivent compter au moins 14 caractères (`password_min_length`) et réussir une vérification contre les mots et motifs courants (`password_zxcvbn_minscore`).

### Gérer les utilisateurs en ligne de commande {#manage-users-from-the-command-line}

`rportd user` ajoute, modifie et supprime des utilisateurs directement dans le fichier d’utilisateurs ou la base de données configurés, selon ce que vous utilisez. Exécutez-le sous l’utilisateur sous lequel tourne `rportd` (généralement `rport`), et non en root, afin que les permissions des fichiers restent correctes :

```shell
sudo -u rport rportd user change -u <USERNAME> -p -c /etc/rport/rportd.conf
```

`rportd user help` liste les commandes (`add`, `change`, `delete`) et leurs options.

## Authentification à deux facteurs {#two-factor-auth}

La connexion à deux facteurs confirme chaque connexion par un code, soit **envoyé** à l’utilisateur (e-mail, Pushover, votre propre script ou URL), soit généré par une **application d’authentification** (TOTP). Utilisez l’un ou l’autre, pas les deux. La connexion à deux facteurs nécessite un fichier d’utilisateurs ou une base de données (pas un utilisateur unique dans `rportd.conf`). Une fois qu’elle est activée, l’authentification basique avec un mot de passe cesse de fonctionner sur tous les points de terminaison sauf `/login` ; les scripts utilisent des [jetons d’API](/docs/api-and-cli/api-authentication/).

### Codes envoyés à l’utilisateur {#codes-sent-to-the-user}

1. Choisissez le mode d’envoi dans `[api]` :

   ```toml
   [api]
     two_fa_token_delivery = 'smtp'   # ou 'pushover', une URL, ou le chemin d’un script
     two_fa_token_ttl_seconds = 600
   ```

2. Configurez l’envoi : [SMTP](/docs/self-hosting/2fa-messaging/#smtp), [Pushover](/docs/self-hosting/2fa-messaging/#pushover), ou un script ou une URL comme décrit dans [messages 2FA](/docs/self-hosting/2fa-messaging/).
3. Donnez à chaque utilisateur un `two_fa_send_to` (une adresse e-mail ou une clé utilisateur Pushover). Avec un script ou une URL, `two_fa_send_to_type` définit comment ses modifications sont vérifiées : `'email'`, ou `'regex'` avec `two_fa_send_to_regex`.
4. Redémarrez `rportd`.

La connexion se fait alors en deux étapes. `/login` envoie le code et renvoie un jeton de connexion qui ne sert qu’à `/verify-2fa` :

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/login | jq
```

```json
{
  "data": {
    "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
    "two_fa": {"send_to": "admin@example.com", "delivery_method": "email"}
  }
}
```

Envoyez le code avec ce jeton pour obtenir un jeton de session complet :

```shell
curl -s https://procy.example.com/api/v1/verify-2fa -X POST \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $LOGIN_TOKEN" \
  --data-raw '{"username": "admin", "token": "05Nfqm"}' | jq
```

Un code ne fonctionne qu’une fois, et uniquement avec le jeton de connexion pour lequel il a été envoyé.

### Application d’authentification (TOTP) {#authenticator-app-totp}

1. Définissez `totp_enabled = true` dans `[api]` (et laissez `two_fa_token_delivery` non défini). Les utilisateurs ont besoin d’un champ `totp_secret` dans le fichier d’utilisateurs ou la base de données.
2. Redémarrez `rportd`.

À la première connexion, `/login` répond avec `"delivery_method": "totp_authenticator_app"` et `"totp_key_status": "pending"`. Dans l’interface web, les utilisateurs configurent l’application sous **Paramètres → Profil**, qui affiche un code QR à scanner. Via l’API, créez le secret avec le jeton de connexion :

```shell
curl -s -X POST -H "Authorization: Bearer $LOGIN_TOKEN" https://procy.example.com/api/v1/me/totp-secret
```

La réponse contient le `secret` et un code `qr` (une image PNG en base64). Ajoutez-le à l’application d’authentification, puis envoyez le code actuel de l’application à `/verify-2fa` comme ci-dessus. Un secret ne peut être créé qu’une seule fois ; conservez-le en lieu sûr.

Paramètres dans `[api]` :

* `totp_login_session_ttl` (par défaut `600s`) : combien de temps après `/login` un code est accepté.
* `totp_account_name` : le nom de compte affiché dans l’application d’authentification ; donnez-en un propre à chaque serveur.

Si un utilisateur perd le secret :

* un autre administrateur peut le supprimer : `DELETE /api/v1/users/{username}/totp-secret`,
* l’utilisateur peut supprimer le sien avec un jeton de session complet : `DELETE /api/v1/me/totp-secret`,
* ou videz `totp_secret` pour cet utilisateur dans le fichier d’utilisateurs ou la base de données.

L’utilisateur crée alors un nouveau secret à la connexion suivante.

## Authentification déléguée {#delegated-authentication}

Vous pouvez laisser un proxy inverse authentifier les utilisateurs, par exemple avec Keycloak, un module d’authentification Apache ou un portail d’authentification Caddy. Si le proxy envoie un en-tête configuré, `rportd` considère la requête comme authentifiée et prend le nom d’utilisateur dans un en-tête. Il n’accepte ces en-têtes que depuis les proxys listés dans `trusted_proxies`, et refuse de démarrer avec `auth_header` mais sans `trusted_proxies` ; sinon, quiconque peut atteindre directement `rportd` pourrait se connecter sous n’importe quel nom. L’authentification déléguée n’est pas prise en charge sur Postgres ; utilisez-y [OIDC](/docs/self-hosting/oidc/).

```toml
[api]
  ## La requête est considérée comme authentifiée si cet en-tête est présent.
  auth_header = "Authentication-IsAuthenticated"
  ## L’en-tête qui contient le nom d’utilisateur (peut être le même en-tête).
  user_header = "Authentication-User"
  ## L’authentification par en-tête n’est acceptée que depuis ces proxys. Obligatoire.
  trusted_proxies = ["127.0.0.1/32"]
  ## Créer les utilisateurs qui n’existent pas encore, dans ce groupe.
  create_missing_users = true
  default_user_group = "Users"
```

Les clients appellent toujours `/api/v1/login` pour obtenir un jeton de session et l’envoient avec chaque requête. Pour se connecter directement à l’interface web, envoyez les utilisateurs vers `https://<SERVER>/auth/?auto-login=1&remember-me=24h`.

Le proxy ne doit exiger sa propre authentification que sur `/api/v1/login`. S’il exige une authentification basique sur tous les chemins, l’interface web ne fonctionne plus, car ses requêtes d’arrière-plan portent un jeton bearer à la place.

Exemple avec Caddy, qui vérifie un mot de passe sur `/api/v1/login` et transmet un nom d’utilisateur fixe :

```text
https://procy.example.com {
  reverse_proxy * 127.0.0.1:3000 {
    header_up Authentication-IsAuthenticated 1
    header_up Authentication-User jopapa
  }
  basicauth /api/v1/login {
    jomama <hash from caddy hash-password>
  }
}
```

Ici, vous vous connectez en tant que `jomama` avec le mot de passe du proxy, et Procy vous traite comme `jopapa`. En pratique, le proxy définirait l’utilisateur à partir de la session de votre fournisseur d’identité.
