---
title: "Migrer depuis OpenRPort"
weight: 120
slug: upgrading-from-openrport
source_hash: 36fd4a27c2e96580b0b51044ff23bc0feef5dca92aade34ad457d11f93e5d4b6
---

{{< toc >}}

Un serveur [OpenRPort](https://github.com/openrport/openrport) peut être mis à niveau vers Procy sur place. Les binaires, le fichier de configuration et le répertoire de données conservent leurs noms (`rportd`, `rport`, `/etc/rport/rportd.conf`), et Procy migre les bases de données SQLite à son premier démarrage.

## Ce qui reste compatible {#what-stays-compatible}

* **Clients.** Les clients OpenRPort (testés avec la version 0.9.14) se connectent à un serveur Procy sans modification, et leurs tunnels, commandes, scripts et envois de fichiers continuent de fonctionner. Vous n’avez pas besoin de mettre à niveau les clients en même temps que le serveur. Un client Procy se connecte aussi à un serveur OpenRPort.
* **Données.** Les clients, les identifiants des clients, les utilisateurs et groupes, les tunnels enregistrés, les planifications, les groupes de clients, l’historique des tâches, les commandes et scripts enregistrés, et le coffre-fort sont tous repris. Les jetons d’API et les sessions de connexion restent valides.
* **Configuration.** Tous les paramètres d’OpenRPort sont toujours acceptés. Certaines valeurs sont désormais refusées ou nécessitent un paramètre supplémentaire ; voir [modifications de configuration](#config-changes).

## Mettre à niveau le serveur {#upgrade-the-server}

1. Arrêtez le serveur : `sudo systemctl stop rportd`.
2. **Sauvegardez le répertoire de données** (`data_dir` dans `rportd.conf`, généralement `/var/lib/rport`). Procy migre les bases de données, et OpenRPort ne peut plus les ouvrir ensuite ; la sauvegarde est donc votre seul moyen de revenir en arrière.
3. Téléchargez `rportd_<version>_linux_x86_64.tar.gz` depuis la [dernière version](https://github.com/pohcee/procy-server/releases/latest) et remplacez le binaire `rportd` (généralement `/usr/local/bin/rportd`).
4. Démarrez le serveur : `sudo systemctl start rportd`. Les clients se reconnectent d’eux-mêmes, et leurs tunnels reviennent.
5. S’il ne démarre pas, consultez le journal (`journalctl -u rportd`). Chaque erreur de configuration nomme le paramètre concerné ; voir [modifications de configuration](#config-changes).

L’interface web d’OpenRPort n’est pas testée avec Procy. Installez plutôt l’[interface web de Procy](/docs/self-hosting/web-ui/).

## Modifications de configuration {#config-changes}

### Les valeurs d’exemple sont refusées {#example-values-are-refused}

Procy ne démarre pas avec les valeurs d’espace réservé de la configuration d’exemple :

| Paramètre | Valeur refusée |
| ------- | ------------- |
| `[server] key_seed` | `<YOUR_SEED>` |
| `[server] auth` | `clientAuth1:1234` |
| `[api] auth` | `admin:foobaz` |
| `[api] jwt_secret` | `<YOUR_SECRET>`, la valeur d’exemple de la documentation, ou toute valeur de moins de 16 caractères |

Si votre serveur utilise encore l’une de ces valeurs, il vous en faut de nouvelles, et deux de ces modifications touchent vos clients :

* **Un nouveau `key_seed` donne au serveur une nouvelle empreinte.** Mettez à jour `fingerprint` dans le `rport.conf` de chaque client, sinon les clients refusent de se connecter avec `ssh: handshake failed: invalid fingerprint`.
* **De nouveaux identifiants de clients** dans `[server] auth` impliquent de mettre à jour `auth` dans le `rport.conf` de chaque client.

Pour `jwt_secret`, vous pouvez aussi supprimer la ligne. Procy génère alors un secret et l’enregistre dans le répertoire de données, ce qui déconnecte tout le monde une fois.

### L’authentification par en-tête nécessite des proxys de confiance {#header-authentication-needs-trusted-proxies}

Si vous connectez les utilisateurs via un proxy inverse avec `[api] auth_header`, listez les adresses des proxys dans `[api] trusted_proxies`, par exemple `trusted_proxies = ["127.0.0.1"]`. Procy ne démarre pas sans cela. En outre :

* Les utilisateurs inconnus ne sont pas créés lors de leur première connexion, sauf si vous définissez `create_missing_users = true`. OpenRPort les créait dès que l’authentification par en-tête était activée.
* Les utilisateurs créés de cette façon ne reçoivent aucun groupe, sauf si vous définissez `default_user_group`. OpenRPort les plaçait dans Administrateurs.

### Adresses IP des clients derrière un proxy inverse {#client-ip-addresses-behind-a-reverse-proxy}

Procy ne lit `X-Forwarded-For` que depuis les adresses de `[api] trusted_proxies`. Si l’API se trouve derrière un proxy inverse et que ce paramètre est vide, le serveur démarre, mais le journal d’audit, les sessions et les bannissements de connexion enregistrent l’adresse du proxy au lieu de celle de l’utilisateur. Ajoutez le proxy à `trusted_proxies`.

## Modifications des autorisations {#permission-changes}

### Les utilisateurs issus de `auth` ou `auth_file` sont désormais réservés aux administrateurs {#users-from-auth-or-auth_file-are-now-admin-only}

OpenRPort laissait les utilisateurs extérieurs au groupe Administrateurs exécuter des commandes, ouvrir des tunnels et lire le coffre-fort lorsque leurs utilisateurs provenaient de `[api] auth` ou de `auth_file`, qui ne peuvent pas stocker d’autorisations de groupe. Procy le refuse. Seuls les administrateurs peuvent utiliser les commandes, les scripts, les tunnels, le coffre-fort et les planifications, et le serveur consigne un avertissement au démarrage.

Si vous avez des utilisateurs non administrateurs, déplacez-les vers une [base de données des utilisateurs](/docs/self-hosting/user-authentication/) avec `auth_group_details_table`, où vous pouvez donner à leurs groupes les autorisations dont ils ont besoin. L’autre solution consiste à les ajouter à Administrateurs.

### Commandes et scripts partagent une seule autorisation {#commands-and-scripts-share-one-permission}

L’autorisation distincte `scripts` a disparu. Un groupe qui peut exécuter des commandes peut aussi exécuter des scripts. Les clients appliquent toujours leurs propres paramètres ; un client dont les scripts à distance sont désactivés refuse donc toujours les scripts.

## Autres différences {#other-differences}

* **L’appairage est intégré.** Les commandes en une ligne de « Installer le client » n’utilisent plus pairing.openrport.io. Activez l’[appairage](/docs/devices/client-pairing/) propre à Procy avec la section `[pairing]`.
* **Éléments de bibliothèque intégrés.** À son premier démarrage, Procy ajoute quelques éléments à la bibliothèque de commandes et de scripts, comme les mises à jour du client et du système d’exploitation.
* **Postgres.** SQLite reste la valeur par défaut. Pour passer à Postgres plus tard, voir [Postgres et clusters](/docs/self-hosting/postgres/).
