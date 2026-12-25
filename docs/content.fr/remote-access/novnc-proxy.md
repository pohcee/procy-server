---
title: "VNC dans le navigateur (noVNC)"
weight: 40
slug: novnc-proxy
source_hash: 77cbd222d0900703ae9997527c7fa1533ebeb43ad1e0392960505dba391b3eb5
---
{{< toc >}}

**Auto-hébergement uniquement.** Un serveur Procy auto-hébergé peut afficher un bureau VNC dans votre navigateur avec [noVNC](https://novnc.com/) ; vous n’avez alors pas besoin de visionneuse VNC, et la session passe par HTTPS au lieu du protocole VNC non chiffré. Sur Procy hébergé, et sur les serveurs où cela n’est pas configuré, ouvrez un tunnel VNC et utilisez une visionneuse VNC (voir [gérer les tunnels](/docs/remote-access/managing-tunnels/#connect)).

{{< hint type=note >}}
Cela ouvre un port sur le serveur et suit donc le paramètre [ports publics](/docs/hosted/organizations/#public-ports) de votre organisation : lorsque les ports publics sont désactivés, cette fonction n’est pas disponible. Utilisez plutôt le [bureau à distance dans le navigateur](/docs/remote-access/remote-desktop/) ou une visionneuse VNC avec `procy forward`.
{{< /hint >}}

## Fonctionnement {#how-it-works}

Le serveur ouvre un tunnel vers le port VNC de l’appareil et ne le rend disponible que sur localhost. Devant lui, le proxy HTTPS du serveur sert l’application noVNC sur le port du serveur du tunnel et relaie le trafic VNC par un WebSocket. Ouvrir cette adresse dans un navigateur démarre la session.

## Prérequis {#prerequisites}

* Le [proxy HTTPS des tunnels](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages) : `tunnel_proxy_cert_file` et `tunnel_proxy_key_file` dans `[server]`.
* L’application noVNC sur le système de fichiers du serveur. Procy est testé avec noVNC 1.3.0.

## Installer noVNC {#install-novnc}

Téléchargez noVNC et décompressez-le à un endroit où `rportd` peut le lire, par exemple :

```shell
cd /tmp
curl -LO https://github.com/novnc/noVNC/archive/refs/tags/v1.3.0.zip
sudo unzip -d /var/lib/rport v1.3.0.zip
rm -f v1.3.0.zip
```

L’application se trouve alors dans `/var/lib/rport/noVNC-1.3.0`.

## Configurer le serveur {#configure-the-server}

Définissez `novnc_root` sur ce répertoire dans la section `[server]` de `rportd.conf` et redémarrez `rportd` :

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
  novnc_root = "/var/lib/rport/noVNC-1.3.0"
```

`GET /api/v1/status` indique alors `"browser_vnc": true` sous `capabilities`.

## Ouvrir un bureau {#open-a-desktop}

Créez le tunnel avec le schéma `vnc` et le proxy activé :

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=5900 \
  -d scheme=vnc \
  -d http_proxy=1 \
  -d acl=203.0.113.7 | jq
```

Ouvrez `https://procy.example.com:<lport>/` (ou la `tunnel_url` de la réponse, avec des [sous-domaines](/docs/remote-access/tunnels-on-subdomains/)) et saisissez le mot de passe VNC de l’appareil.
