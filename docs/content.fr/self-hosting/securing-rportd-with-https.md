---
title: "HTTPS pour l’API et l’interface web"
weight: 30
slug: securing-rportd-with-https
source_hash: 0cb09d5b448e9ceb70f5c037d282d5ea261937de5f2575fbce37cba9c2433740
---
{{< toc >}}

Servez l’API et l’interface web d’un serveur auto-hébergé en HTTPS. `rportd` le fait lui-même, sans proxy inverse : avec des certificats Let’s Encrypt obtenus par son client ACME intégré, ou avec des fichiers de certificat que vous gérez. Sur [procy.sh](https://procy.sh), c’est déjà fait pour vous.

{{< hint type=caution title="Chiffrez toujours" >}}
Même sur votre intranet. Le HTTP en clair est très facile à intercepter, et vos mots de passe et jetons transitent avec chaque requête.
{{< /hint >}}

## Utiliser l’ACME intégré {#use-the-built-in-acme}

Le client ACME intégré obtient et renouvelle les certificats Let’s Encrypt pendant que le serveur tourne, sans redémarrage. Il vous faut un nom d’hôte doté d’un enregistrement DNS public pointant vers le serveur. Dans `rportd.conf` :

```text
[api]
  address = "0.0.0.0:443"
  ## Le nom d’hôte doit avoir un enregistrement DNS public avant le démarrage du serveur.
  base_url = "https://procy.example.com"
  enable_acme = true
```

Let’s Encrypt valide la demande par le port 443 ou le port 80 ; aucun autre port ne fonctionne. Si l’API n’écoute pas sur 443, répondez à la validation sur le port 80 dans la section `[server]` :

```text
[server]
  acme_http_port = 80
```

`acme_http_port` peut être un autre port local, mais le pare-feu ou un proxy doit alors faire correspondre le port public 80 à celui-ci. Si vous ne pouvez exposer ni le port 80 ni le port 443 à Internet, ni l’ACME intégré ni `certbot` ne fonctionneront : utilisez des certificats provenant d’une autre source (voir plus bas).

Pour le **proxy des tunnels** de [noVNC](/docs/remote-access/novnc-proxy/), de [RDP](/docs/remote-access/rdp-proxy/) et des autres tunnels HTTP, définissez `tunnel_enable_acme = true` et un `tunnel_host` doté d’un enregistrement DNS public dans `[server]`. Le certificat est demandé pour `tunnel_host`.

Les certificats sont stockés dans `<data_dir>/acme`, généralement `/var/lib/rport/acme`. En cas de problème, exécutez le serveur avec `log_level = "debug"` dans `[logging]` pour obtenir des détails.

## Utiliser vos propres fichiers de certificat {#use-your-own-certificate-files}

Indiquez à `rportd` un certificat (ou une chaîne) et sa clé. La clé ne doit pas être protégée par un mot de passe. Lorsque les deux sont définis, l’API passe de HTTP à HTTPS :

```text
[api]
  address = "0.0.0.0:3000"
  ## Incluez les certificats intermédiaires dans cert_file.
  cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
```

Redémarrez `rportd` après avoir modifié les fichiers dans la configuration, puis vérifiez l’installation :

```shell
curl -Iv -u admin:$PASSWORD https://procy.example.com:3000/api/v1/status
```

### Obtenir des certificats avec certbot {#get-certificates-with-certbot}

Le port 80 doit être libre et accessible depuis Internet pendant l’exécution de certbot. Si `rportd` utilise le port 80, arrêtez-le d’abord.

```shell
DOMAIN=procy.example.com
sudo apt install certbot
sudo certbot certonly -d $DOMAIN -n --agree-tos --standalone -m <YOUR_EMAIL>
# les fichiers de certbot ne sont lisibles que par root : laissez le groupe rport les lire
sudo chgrp -R rport /etc/letsencrypt/live/ /etc/letsencrypt/archive/
sudo chmod -R g+rX /etc/letsencrypt/live/ /etc/letsencrypt/archive/
```

La clé, les certificats et les chaînes se trouvent désormais dans `/etc/letsencrypt/live/$DOMAIN/`.

### Les renouveler {#renew-them}

Sous Ubuntu et Debian, le paquet certbot installe un minuteur systemd qui renouvelle les certificats (voir `systemctl list-timers certbot*`). Ailleurs, exécutez `certbot -q renew` depuis cron deux fois par jour.

{{< hint type=important title="Ajoutez un hook de déploiement" >}}
Sans lui, `rportd` continue de servir l’ancien certificat, et les nouveaux fichiers peuvent ne pas lui être lisibles. Ajoutez dans `/etc/letsencrypt/renewal-hooks/deploy/` un script qui répète les `chgrp`/`chmod` ci-dessus et exécute `systemctl restart rportd`.
{{< /hint >}}

## Derrière un proxy inverse {#behind-a-reverse-proxy}

Si un proxy inverse (Caddy, nginx, un répartiteur de charge cloud) termine le TLS devant l’API, listez ses adresses dans `trusted_proxies` :

```text
[api]
  ## Proxys inverses (adresses IP ou plages CIDR) placés devant rportd.
  trusted_proxies = ["127.0.0.1/32"]
```

`rportd` ne prend l’adresse IP du client dans `X-Forwarded-For` que lorsque la requête provient de l’une de ces adresses ; sinon, il utilise l’adresse de la connexion. L’IP sert aux bannissements de connexion, au journal d’audit, aux sessions et à l’appairage. Sans `trusted_proxies`, toutes les requêtes semblent provenir du proxy ; les échecs de connexion d’un seul utilisateur bannissent donc tout le monde. Ne listez pas d’adresses qui ne sont pas des proxys : quiconque s’y connecterait pourrait falsifier son IP.

Définissez `base_url` sur l’URL publique en `https://`, afin que les liens générés par le serveur (appairage, e-mails) pointent vers le proxy. Les clients peuvent aussi atteindre l’écouteur de clients via un proxy TLS (SSH sur HTTPS) ; donnez-leur alors une URL de serveur en `https://`.
