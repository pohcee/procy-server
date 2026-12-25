---
title: "Tunnels RDP dans le navigateur"
weight: 30
slug: rdp-proxy
source_hash: 598a7d12fad82e32bdd12b6815da679826d69bb3c426b8cea215a652afc6290a
---
{{< toc >}}

**Auto-hébergement uniquement.** Un serveur Procy auto-hébergé peut afficher un bureau à distance Windows dans votre navigateur ; vous n’avez alors pas besoin de client RDP. Sur Procy hébergé, et sur les serveurs où cela n’est pas configuré, ouvrez plutôt un tunnel RDP et connectez-vous avec n’importe quel client RDP (voir [gérer les tunnels](/docs/remote-access/managing-tunnels/#connect)).

{{< hint type=tip >}}
Le [bureau à distance dans le navigateur](/docs/remote-access/remote-desktop/), plus récent, n’a besoin ni de tunnel ni de page de connexion, se connecte avec des identifiants enregistrés et vérifie le certificat de la machine. Utilisez-le, sauf si vous avez besoin du tunnel. Les deux peuvent être configurés sur un même serveur.
{{< /hint >}}

{{< hint type=note >}}
Cela ouvre un port sur le serveur et suit donc le paramètre [ports publics](/docs/hosted/organizations/#public-ports) de votre organisation : lorsque les ports publics sont désactivés, cette fonction n’est pas disponible. Le [bureau à distance dans le navigateur](/docs/remote-access/remote-desktop/) fonctionne dans tous les cas.
{{< /hint >}}

## Fonctionnement {#how-it-works}

Le serveur ouvre un tunnel RDP vers l’appareil et place son proxy HTTPS devant lui. Lorsque vous ouvrez l’adresse du proxy, le serveur affiche une petite page de connexion (nom d’utilisateur, mot de passe, domaine, sécurité et clavier). Une fois connecté, le navigateur communique avec le serveur par un WebSocket, et le serveur se connecte au port RDP par l’intermédiaire du démon proxy d’Apache Guacamole, `guacd`.

{{< mermaid class="text-center">}}
flowchart LR
  0[Votre navigateur] -->|HTTPS, WebSocket| 1[Serveur Procy] --> 2[guacd] --> 3[Tunnel RDP] --> 4[Client Procy] --> 5[RDP Windows]
{{< /mermaid >}}

## Prérequis {#prerequisites}

* Le [proxy HTTPS des tunnels](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages) : `tunnel_proxy_cert_file` et `tunnel_proxy_key_file` dans `[server]`.
* `guacd` (1.4.x), exécuté à un endroit que `rportd` peut atteindre. Vous n’avez pas besoin d’une installation complète de Guacamole, seulement du démon, qui ne nécessite aucune configuration.

## Installer guacd {#install-guacd}

Au choix :

* Installez le paquet `guacd` de votre distribution, s’il existe.
* Compilez le serveur Guacamole à partir des sources, comme décrit dans le [guide d’installation de Guacamole](https://guacamole.apache.org/doc/gug/installing-guacamole.html).
* Exécutez-le dans Docker, sur le réseau de l’hôte, afin qu’il puisse atteindre les tunnels que `rportd` ouvre sur `127.0.0.1` :

  ```shell
  docker run -d --name=guacd --net=host --restart unless-stopped lscr.io/linuxserver/guacd
  ```

## Configurer le serveur {#configure-the-server}

Indiquez `guacd` à `rportd` dans la section `[server]` de `rportd.conf` et redémarrez `rportd` :

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
  guacd_address = "127.0.0.1:4822"
```

`GET /api/v1/status` indique alors `"browser_rdp": true` sous `capabilities`.

## Ouvrir un bureau {#open-a-desktop}

Créez le tunnel avec le schéma `rdp` et le proxy activé :

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=3389 \
  -d scheme=rdp \
  -d http_proxy=1 \
  -d acl=203.0.113.7 | jq
```

Ouvrez `https://procy.example.com:<lport>/` (ou la `tunnel_url` de la réponse, avec des [sous-domaines](/docs/remote-access/tunnels-on-subdomains/)) et connectez-vous avec un compte Windows.

La page de connexion peut être préremplie avec des paramètres de requête, par exemple `/?username=Administrator&width=1280&height=800&security=nla&keyboard=en-us-qwerty`. Le mot de passe ne peut pas être transmis de cette manière.

`username`
: Le compte avec lequel se connecter.

`width`, `height`
: La taille de l’écran en pixels. 1024 × 768 par défaut.

`security`
: `any`, `nla`, `nla-ext`, `tls`, `vmconnect` ou `rdp`. Windows utilise généralement `nla`. Voir la [documentation de Guacamole](https://guacamole.apache.org/doc/gug/configuring-guacamole.html#authentication-and-security).

`keyboard`
: La disposition de *votre* clavier : `en-us-qwerty`, `en-gb-qwerty`, `de-de-qwertz`, `de-ch-qwertz`, `fr-fr-azerty`, `fr-be-azerty`, `fr-ch-qwertz`, `it-it-qwerty`, `es-es-qwerty`, `es-latam-qwerty`, `pt-br-qwerty`, `hu-hu-qwertz`, `ja-jp-qwerty`, `no-no-qwerty`, `sv-se-qwerty` ou `tr-tr-qwerty`.
