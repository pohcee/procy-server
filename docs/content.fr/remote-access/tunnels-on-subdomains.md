---
title: "Tunnels sur des sous-domaines"
weight: 50
slug: tunnels-on-subdomains
source_hash: 6c0d47bbc17e80110604e09c075ae2f66254f7484694bd9e54c94d067e0bba73
---
{{< toc >}}

**Auto-hébergement uniquement.** Un serveur auto-hébergé peut publier les tunnels de navigateur sur un sous-domaine aléatoire, sur le port 443, comme `https://pio0toazivaeGheif2.tunnels.example.com`, au lieu d’un port aléatoire comme `https://procy.example.com:34567`. Utilisez cette fonction là où des pare-feu bloquent les connexions sortantes vers des ports inhabituels.

Les sous-domaines sont destinés aux tunnels qui passent par le proxy HTTPS du serveur : les pages web avec le [proxy inverse](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages), [VNC dans le navigateur](/docs/remote-access/novnc-proxy/) et [RDP dans le navigateur](/docs/remote-access/rdp-proxy/). Les simples tunnels de port (comme SSH) conservent leur port.

Un tunnel sur un sous-domaine reste un port public, accessible à toute personne qui trouve son nom. Il suit le paramètre [ports publics](/docs/remote-access/managing-tunnels/#public-ports-in-your-organization) de l’organisation comme tout autre tunnel : lorsque les ports sont désactivés, aucun ne s’ouvre, et lorsqu’une liste d’IP est exigée, le proxy a besoin d’une liste, sans entrée plus large que /8 en IPv4 ou /32 en IPv6. Modifier la liste met fin aux pages et websockets ouverts depuis des adresses qu’elle n’autorise plus.

`rportd` achemine les sous-domaines avec [Caddy](https://caddyserver.com/). Il démarre, configure et arrête Caddy lui-même ; vous n’écrivez aucune configuration Caddy.

## Prérequis {#prerequisites}

* Le [proxy HTTPS des tunnels](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages) est activé.
* Caddy est installé sur le même hôte que `rportd` (pas dans un conteneur séparé ; `rportd` communique avec lui par un socket Unix).
* Un enregistrement DNS générique et un certificat générique (wildcard) pour les sous-domaines.

### Installer Caddy {#install-caddy}

Installez Caddy [avec votre gestionnaire de paquets](https://caddyserver.com/docs/install#debian-ubuntu-raspbian), afin qu’il soit mis à jour avec le système, ou téléchargez le binaire :

```bash
sudo curl -L "https://caddyserver.com/api/download?os=linux&arch=amd64" -o /usr/local/bin/caddy
sudo chmod +x /usr/local/bin/caddy
```

Ensuite :

* **Autorisez-le à utiliser le port 443.** Ni `rportd` ni Caddy ne s’exécutent en root ; donnez donc cette capacité à Caddy : `sudo setcap 'cap_net_bind_service=+ep' $(which caddy)`. Si `setcap` est absent, installez `libcap2-bin`.
* **Désactivez le service propre à Caddy** si le paquet en a installé un, afin qu’il n’entre pas en concurrence avec le Caddy que démarre `rportd` : `sudo systemctl disable --now caddy`.

### Enregistrement DNS générique {#wildcard-dns-record}

Créez un enregistrement générique pour les sous-domaines, par exemple `*.tunnels.example.com` pointant vers le serveur. L’API et l’interface web peuvent se trouver sous le même enregistrement générique (par exemple `*.example.com` pour les tunnels et `procy.example.com` pour l’API) ; vous n’avez alors pas besoin d’un second enregistrement.

### Certificat générique {#wildcard-certificate}

Il vous faut un certificat pour `*.tunnels.example.com`. Avec Let’s Encrypt, un certificat générique nécessite le challenge DNS :

```bash
sudo certbot certonly --manual --preferred-challenges dns -d '*.tunnels.example.com'
```

certbot affiche un enregistrement TXT à créer, puis attend. Vérifiez que l’enregistrement est visible avant de continuer :

```shell
dig -t txt _acme-challenge.tunnels.example.com
```

Vérifiez que le résultat est bien un certificat générique :

```bash
openssl x509 -noout -subject -in /etc/letsencrypt/live/tunnels.example.com/fullchain.pem
```

L’utilisateur sous lequel s’exécute `rportd` (généralement `rport`) doit pouvoir lire le certificat et la clé. Let’s Encrypt ne les rend lisibles que par root ; donnez l’accès en lecture à l’utilisateur `rport`, par exemple par l’intermédiaire d’un groupe.

## Configurer le serveur {#configure-the-server}

Deux dispositions sont possibles :

1. **Ports séparés :** les sous-domaines écoutent sur 443, et l’API et l’interface web sur un autre port (comme 8443) avec leur propre serveur web intégré.
2. **Port partagé :** les sous-domaines, l’API et l’interface web utilisent tous le port 443. Caddy achemine tout, et l’API tourne derrière lui sans TLS.

### Ports séparés {#split-ports}

Ajoutez une section `[caddy-integration]` à `rportd.conf` :

```toml
[caddy-integration]
  ## Chemin du binaire caddy.
  caddy = "/usr/bin/caddy"
  ## Où caddy écoute pour les tunnels sur sous-domaine.
  address = "0.0.0.0:443"
  ## Le domaine sous lequel sont créés les sous-domaines aléatoires, sans le « *. ».
  subdomain_prefix = "tunnels.example.com"
  ## Le certificat générique de ce domaine.
  cert_file = "/etc/letsencrypt/live/tunnels.example.com/fullchain.pem"
  key_file = "/etc/letsencrypt/live/tunnels.example.com/privkey.pem"
```

Le port de `address` doit être différent de celui de `[api] address`. Redémarrez `rportd`.

### Port partagé {#shared-port}

Ajoutez le nom d’hôte et le certificat de l’API à la même section :

```toml
  ## Le nom d’hôte de l’API et de l’interface web.
  api_hostname = "procy.example.com"
  ## Son certificat, même si le certificat générique le couvre.
  api_cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  api_key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
  ## Le port de [api] address. L’API doit tourner sans TLS.
  api_port = "3000"
```

et faites tourner l’API sur ce port sans TLS (mettez en commentaire `cert_file` et `key_file` dans `[api]`) :

```toml
[api]
  address = "127.0.0.1:3000"
  #cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  #key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
```

Redémarrez `rportd`.

## Utilisation {#use-it}

Créez un tunnel avec le proxy de navigateur (`http_proxy=1` via l’API, ou **Ouvrir dans le navigateur via le proxy HTTP intégré** dans le formulaire de tunnel). La réponse contient une `tunnel_url` avec le sous-domaine, et l’interface web ouvre cette URL au lieu du port. `GET /api/v1/status` indique `"subdomain_tunnels": true` sous `capabilities`.

## Dépannage {#troubleshooting}

1. Si `rportd` ne démarre pas, lisez la raison avec `journalctl -u rportd.service --no-pager -e`, et consultez `/var/log/rport/rportd.log`.
2. Définissez `log_level = "debug"` dans `rportd.conf` pour obtenir plus de détails.
3. Listez les routes actuelles de Caddy et les sous-domaines actifs (le socket se trouve dans le `data_dir` du serveur) :

    ```bash
    curl -s http://localhost/config/apps/http/servers/srv0/routes \
      --unix-socket /var/lib/rport/caddy-admin.sock -H "host:unix" | jq
    ```
