---
title: "Sécuriser le serveur"
weight: 40
slug: securing-the-server
source_hash: 1ca2d0845c4b3c2eac486d5c598b399fa23531201739c77fdcde10b163335f14
---
{{< toc >}}

Renforcez un serveur Procy auto-hébergé : ce qu’il protège par défaut, et ce qu’il faut ajouter. Sur [procy.sh](https://procy.sh), c’est déjà fait pour vous.

Un serveur expose généralement deux ports TCP à Internet :

* l’**écouteur de clients** (`[server] address`, port 8080 par défaut), auquel se connectent les clients ;
* l’**API** (`[api] address`), qui sert aussi l’interface web.

Les deux exigent une authentification ; des mots de passe robustes vous protègent donc. Les tentatives de connexion coûtent tout de même un peu de travail au serveur ; il ralentit donc et bannit les personnes qui devinent des mots de passe, et vous pouvez les bannir au niveau du réseau avec [fail2ban](https://www.fail2ban.org/).

## Secrets {#secrets}

`rportd` refuse de démarrer avec les espaces réservés et valeurs d’exemple de `rportd.example.conf` et de cette documentation (`<YOUR_SEED>`, `<YOUR_SECRET>`, le secret JWT d’exemple documenté, `admin:foobaz`, `clientAuth1:1234`), ainsi qu’avec un `jwt_secret` de moins de 16 caractères.

Si `jwt_secret` est vide, `rportd` en génère un au premier démarrage et l’enregistre sous `rportd-jwt-secret.txt` (mode 0600) dans le répertoire de données. Gardez ce fichier privé et sauvegardez-le avec le reste du répertoire de données. Ne définissez `jwt_secret` vous-même que lorsque plusieurs serveurs doivent accepter les mêmes jetons (par exemple avec `openssl rand -hex 32`) ; sur [Postgres](/docs/self-hosting/postgres/), il est obligatoire.

## L’écouteur de clients {#the-client-listener}

### Protection par défaut {#default-protection}

Ces valeurs par défaut dans `[server]` protègent contre la découverte de mots de passe :

```text
  ## Les clients attendent ce nombre de secondes entre deux échecs de connexion, par ID d’authentification client.
  #client_login_wait = 2.0
  ## Après ce nombre d’échecs de connexion consécutifs, l’IP source est bannie pendant ban_time secondes (HTTP 423).
  #max_failed_login = 5
  #ban_time = 3600
```

Les compteurs ne sont remis à zéro que par une connexion réussie ou un redémarrage. Les bannissements se font par adresse IP : si plusieurs clients partagent une même connexion Internet et que l’un d’eux a un mauvais mot de passe, les autres sont bannis aussi lorsqu’ils se reconnectent. Si tous les clients arrivent par un répartiteur de charge, ils partagent son adresse ; définissez alors `max_failed_login = 0` pour désactiver le bannissement par IP (l’attente par ID s’applique toujours).

{{< hint type=note >}}
Les connexions refusées ne sont pas des erreurs ; elles ne sont donc pas consignées au niveau de journalisation `error`. Définissez `log_level = "info"` dans `[logging]` pour les voir, ce dont fail2ban a aussi besoin.
{{< /hint >}}

### Bannir avec fail2ban {#ban-with-fail2ban}

Deux types de visiteurs méritent d’être bannis sur le port des clients :

* **Les personnes qui devinent des mots de passe.** Le journal affiche `Failed login attempt for client auth id "abc", forcing to wait for 2s (<ip>)` et, une fois le bannissement prononcé, `Maximum of 5 login attempts reached. Visitor (<ip>) banned.`
* **Les scanners.** Internet regorge de scanners à la recherche d’applications web vulnérables. Ils reçoivent une erreur HTTP 404 sur le port des clients, ce qui n’arrive jamais à un client Procy ; toute IP qui provoque une erreur 404 peut donc être bannie. Trouvez-les avec `egrep " 404 [0-9]+\w+ \(.*\)" /var/log/rport/rportd.log`.

Créez le filtre `/etc/fail2ban/filter.d/rportd-client-connect.conf` :

```text
# Filtre Fail2Ban pour l’écouteur de clients de rportd
[Definition]
failregex = 404 [0-9]+\w+ \(<HOST>\)
            Failed login attempt for client auth id .* \(<HOST>\)$
            Visitor \(<HOST>\) banned
```

Testez-le :

```shell
fail2ban-regex /var/log/rport/rportd.log /etc/fail2ban/filter.d/rportd-client-connect.conf
```

La sortie compte les lignes correspondantes, c’est-à-dire les requêtes qui seraient bannies. Créez ensuite la prison (jail) `/etc/fail2ban/jail.d/rportd-client-connect.conf`. Réglez `port` sur le port de votre écouteur de clients (`grep "address =" /etc/rport/rportd.conf`) :

```text
[rportd-client-connect]
enabled  = true
port     = 8080
filter   = rportd-client-connect
logpath  = /var/log/rport/rportd.log
# bannir une IP pendant une heure après deux correspondances en 20 secondes
maxretry = 2
findtime = 20
bantime  = 3600
```

Redémarrez fail2ban avec `systemctl restart fail2ban` et vérifiez la prison avec `fail2ban-client status rportd-client-connect`.

{{< hint type=caution >}}
fail2ban est livré avec de nombreuses règles par défaut, et la prison SSH est activée par défaut. Pour n’exécuter que la prison `rportd-client-connect`, ne conservez que son fichier dans `/etc/fail2ban/jail.d/` (sous Debian, supprimez ou commentez `defaults-debian.conf`). `fail2ban-client status` indique quelles prisons sont actives.
{{< /hint >}}

## L’API {#the-api}

### Utiliser HTTPS {#use-https}

N’exposez jamais l’API et l’interface web en HTTP simple. Utilisez la [prise en charge HTTPS ou l’ACME](/docs/self-hosting/securing-rportd-with-https/) intégrés, ou un proxy inverse TLS.

### Découverte de mots de passe {#password-guessing}

L’API a sa propre protection dans `[api]` :

```text
  ## Les utilisateurs attendent ce nombre de secondes entre deux échecs de connexion, par nom d’utilisateur.
  #user_login_wait = 2.0
  ## Après ce nombre d’échecs de connexion, l’IP source est bannie pendant ban_time secondes.
  #max_failed_login = 5
  #ban_time = 3600
```

Les bannissements se font par adresse IP. Derrière un proxy inverse, listez le proxy dans `trusted_proxies` ; sinon, tous les utilisateurs partagent l’adresse du proxy et les échecs de connexion d’un seul utilisateur bannissent tout le monde. Voir [derrière un proxy inverse](/docs/self-hosting/securing-rportd-with-https/#behind-a-reverse-proxy).

Pour une protection supplémentaire, activez l’[authentification à deux facteurs](/docs/self-hosting/user-authentication/#two-factor-auth), ou laissez les utilisateurs [se connecter avec Google ou Microsoft](/docs/self-hosting/oidc/), qui appliquent leur propre second facteur (la validation en deux étapes de Google, l’authentification multifacteur de Microsoft).

### Utilisateurs et autorisations {#users-and-permissions}

* Les utilisateurs qui ne sont pas administrateurs ne peuvent utiliser que ce que leurs groupes d’utilisateurs autorisent. Si le stockage des utilisateurs ne peut pas contenir d’autorisations de groupe (un `auth_file` JSON ou un utilisateur unique), seuls les administrateurs peuvent exécuter des commandes et des scripts, créer des tunnels, ou utiliser le coffre-fort, le planificateur et les envois de fichiers. Voir le [modèle d’autorisations](/docs/hosted/permissions-model/).
* Avec l’[authentification déléguée](/docs/self-hosting/user-authentication/#delegated-authentication), `auth_header` n’est accepté que depuis `trusted_proxies`, et les utilisateurs ne sont créés à la volée qu’avec `create_missing_users = true`.
* Les nouveaux mots de passe doivent compter au moins `password_min_length` caractères (14 par défaut) et réussir la vérification `password_zxcvbn_minscore`.
* Supprimer un utilisateur met fin immédiatement à ses sessions et révoque ses jetons d’API.

### Journal d’audit {#audit-log}

Chaque action effectuée via l’API est écrite dans le journal d’audit (`enable_audit_log`, activé par défaut). Définissez `use_ip_obfuscation = true` si le stockage des adresses IP complètes est contraire à vos règles de confidentialité.

## Ports des tunnels {#tunnel-ports}

Chaque [tunnel de port](/docs/remote-access/managing-tunnels/) ouvre un port public sur le serveur, dans la plage de `[server] used_ports`, protégé uniquement par sa liste d’IP. Les personnes n’en ont pas besoin : `procy` et le site web se connectent grâce à une connexion à Procy par le port de l’API.

* **Laissez les organisations les désactiver.** Chaque organisation choisit Désactivés, Avec une liste d’IP (aucune entrée plus large que /8 en IPv4, /32 en IPv6) ou Ouverts à tous sur sa page Organisation. `[public_ports] max` dans `rportd.conf` plafonne ce choix pour toutes ; voir [ports publics](/docs/self-hosting/fine-tuning-the-server/#public-ports). Avec `max = "off"`, fermez aussi la plage des tunnels dans le pare-feu.
* **Une liste d’IP autorise par adresse.** Toute personne située derrière une adresse autorisée entre, comme tous les ordinateurs situés derrière l’adresse NAT d’un bureau.
* **Surveillez-les** dans l’[activité des tunnels](/docs/remote-access/tunnel-activity/) : qui s’est connecté, d’où, et les tunnels ouverts à toutes les adresses.

## Ce qu’un appareil refuse {#what-a-device-refuses}

Le `rport.conf` propre à un appareil peut refuser les connexions que le serveur établit lui-même (`accept_from_server = false` : le terminal, le bureau et les fichiers du site web, les lecteurs, les tunnels de port) et les connexions provenant du `procy` des personnes (`accept_people = false`). C’est l’appareil qui l’impose, quoi que fasse le serveur. Les commandes, les scripts et la réception de fichiers ne sont pas concernés. Pour tenir à l’écart un serveur contrôlé par quelqu’un d’autre, un site règle les deux sur `false`. Voir [ce que l’appareil accepte](/docs/devices/install-and-run-a-client/#what-the-device-accepts).
