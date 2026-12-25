---
title: "Bureaux à distance sur votre propre serveur (guacd)"
weight: 45
slug: remote-desktop
source_hash: d08dba2f335446cea9ae64f0751bca50a8412e513e4e61c40a3f0c3601f327ad
---
{{< toc >}}

Les [bureaux à distance dans le navigateur](/docs/remote-access/remote-desktop/) nécessitent un programme de plus sur le serveur : `guacd` 1.6 ou ultérieur, la partie d’[Apache Guacamole](https://guacamole.apache.org/) qui parle RDP. Vous n’avez besoin de rien d’autre de Guacamole. Tant que `guacd` n’est pas configuré, Procy ne propose pas de bureaux à distance.

## Fonctionnement {#how-it-works}

{{< mermaid class="text-center">}}
flowchart LR
  0[Navigateur] -->|HTTPS| 1[Serveur Procy] -->|port 4822| 2[guacd] -->|un port par bureau| 1 -->|connexion existante| 3[Client Procy] --> 4[RDP]
{{< /mermaid >}}

`guacd` ne se connecte jamais à un appareil. Pour chaque bureau, `rportd` ouvre sur `127.0.0.1` un port qui accepte une seule connexion, laquelle doit présenter un secret qui n’a été remis qu’à la connexion `guacd` de ce bureau. Les autres programmes de la machine n’obtiennent rien de ce port.

`guacd` lit ce qu’envoient les machines distantes, et il est écrit en C. Exécutez-le donc **cloisonné** : sans privilèges, et incapable de se connecter à autre chose qu’aux ports de `rportd`. Sinon, une machine malveillante qui s’introduit dans `guacd` peut atteindre depuis celui-ci votre base de données, votre réseau interne ou le serveur de métadonnées de votre cloud. Les étapes ci-dessous mettent cela en place.

## Un seul guacd, ou un par bureau {#one-guacd-or-one-for-each-desktop}

Le cloisonnement tient `guacd` à l’écart de tout le reste, mais pas les bureaux les uns des autres. `guacd` a un processus par bureau, et chaque processus hérite des connexions ouvertes des autres et du port où arrivent les nouvelles. Avec un seul `guacd`, **une machine qui s’introduit dans le processus de son bureau doit donc être considérée comme ayant tous les bureaux de ce serveur** : elle peut voir et contrôler ceux qui sont ouverts, et obtenir le nom d’utilisateur et le mot de passe de ceux qui sont ouverts après elle.

* **Un seul `guacd`** (étapes 1 à 4) est simple. Utilisez-le si tous vos utilisateurs peuvent de toute façon utiliser tous vos appareils, et si vous faites confiance aux appareils.
* **Un par bureau** ([plus bas](#one-guacd-for-each-desktop)) les sépare. Utilisez-le si des personnes qui ne se font pas mutuellement confiance, ou des machines que vous ne contrôlez pas, partagent le serveur.

## 1. Mettre en place le cloisonnement {#1-set-up-the-fence}

Cela fonctionne avec `nftables` (`apt install nftables` ou `dnf install nftables`) pour un `guacd` qui tourne sous l’ID utilisateur 4822. Enregistrez ceci sous `/etc/guacd.nft` :

```shell
#!/usr/sbin/nft -f
# Ce à quoi guacd peut se connecter : les ports de rportd pour les bureaux ([remote_desktop] bridge_ports), et rien d’autre.
table inet guacd_fence
delete table inet guacd_fence
table inet guacd_fence {
  chain output {
    type filter hook output priority filter; policy accept;
    meta skuid 4822 jump guacd
    oifname "lo" ip daddr 127.0.0.1 tcp dport 31000-31099 ct state new meta skuid != 4822 reject with tcp reset
  }
  chain guacd {
    ct state established accept
    oifname "lo" ip daddr 127.0.0.1 tcp dport 31000-31099 accept
    counter reject
  }
}
```

Chargez-le au démarrage, avant que quoi que ce soit ne puisse démarrer `guacd`. Enregistrez ceci sous `/etc/systemd/system/guacd-fence.service` :

```ini
[Unit]
Description=What guacd may connect to
After=nftables.service
PartOf=nftables.service
Before=docker.service guacd.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f /etc/guacd.nft

[Install]
WantedBy=multi-user.target
```

```shell
systemctl daemon-reload
systemctl enable --now guacd-fence
```

`nftables.service` supprime toutes les règles lorsqu’il démarre ou se recharge. Faites-lui recharger le cloisonnement, ou arrêter `guacd` en cas d’échec, avec `systemctl edit nftables` (pour le paquet, écrivez `systemctl stop guacd` à la place de `docker stop guacd`) :

```ini
[Service]
ExecStartPost=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
ExecReload=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
```

Si un autre outil de votre serveur remplace toutes les règles, comme votre propre `nft flush ruleset`, incluez-y aussi le fichier.

## 2. Installer guacd {#2-install-guacd}

### Avec Docker {#with-docker}

```shell
docker run -d --name guacd --restart unless-stopped \
  --network host --user 4822:4822 \
  --read-only --tmpfs /tmp -e HOME=/tmp \
  --cap-drop ALL --security-opt no-new-privileges \
  --memory 1g --memory-swap 1g --pids-limit 1024 \
  guacamole/guacd:1.6.0 -b 127.0.0.1 -l 4822 -L warning
```

Utilisez-la telle quelle : `--network host` avec `--user 4822:4822` est ce à quoi s’applique le cloisonnement, et `-b 127.0.0.1` empêche les autres de s’y connecter. Ne publiez pas le port avec `-p`. Avec Docker sans root (rootless) ou les espaces de noms utilisateur (`userns-remap`), le cloisonnement ne s’applique pas, car l’ID utilisateur est différent sur le serveur.

### En paquet {#as-a-package}

EPEL 9 et 10 (RHEL, AlmaLinux, Rocky Linux) proposent `guacd` 1.6. Les paquets de Debian et Ubuntu sont plus anciens ou absents ; utilisez donc Docker sur ces systèmes.

```shell
dnf install epel-release
dnf install guacd libguac-client-rdp
groupadd --system --gid 4822 procy-guacd
useradd --system --uid 4822 --gid 4822 --no-create-home --shell /sbin/nologin procy-guacd
```

Donnez-lui l’ID utilisateur du cloisonnement et retirez-lui ce dont il n’a pas besoin, avec `systemctl edit guacd` :

```ini
[Service]
User=4822
Group=4822
ExecStart=
ExecStart=/usr/sbin/guacd -f -b 127.0.0.1 -l 4822 -L warning
Environment=HOME=/tmp
MemoryMax=1G
CapabilityBoundingSet=
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
```

Puis `systemctl enable --now guacd`.

## 3. Configurer le serveur {#3-configure-the-server}

Ajoutez ceci à `rportd.conf` et redémarrez `rportd` :

```toml
[remote_desktop]
  guacd_address = "127.0.0.1:4822"
  ## les ports qu’autorise le cloisonnement
  bridge_ports = "31000-31099"
  ## combien de bureaux peuvent être ouverts en même temps, tous utilisateurs confondus
  max_sessions = 10
  ## combien d’entre eux une organisation peut avoir ; sans cela, tous
  # max_sessions_per_organization = 5
```

Un utilisateur peut avoir au plus la moitié de `max_sessions`, afin que personne n’en prive les autres. Lorsque tous sont utilisés, le bureau d’un onglet fermé depuis plus de 30 secondes libère la place pour un nouveau, ou au bout de 3 secondes pour un nouveau bureau du même utilisateur.

Gardez `guacd` sur la même machine que `rportd` : la connexion entre eux n’est pas chiffrée, et des mots de passe y transitent.

`GET /api/v1/status` indique désormais `"remote_desktop": true` sous `capabilities`, et les appareils Windows ont le bouton **Bureau à distance**. Sinon, cherchez `guacd` dans le journal de `rportd`.

Il ne s’agit pas du `guacd_address` de la section `[server]`, qui sert aux [tunnels RDP avec un proxy](/docs/remote-access/rdp-proxy/). Les deux peuvent utiliser le même `guacd`, mais avec ce cloisonnement, ces tunnels ne fonctionnent pas.

## 4. Vérifier le cloisonnement {#4-check-the-fence}

Chacune de ces commandes doit échouer immédiatement. `4822` est l’utilisateur sous lequel tourne `guacd` :

```shell
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 https://example.com
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 http://127.0.0.1:3000   # l’adresse de votre API Procy
```

Réessayez après `systemctl reload nftables`.

## Un guacd par bureau {#one-guacd-for-each-desktop}

Chaque `guacd` sert alors un seul bureau à la fois, avec son propre utilisateur et son propre réseau, dans lequel il n’y a rien d’autre que `rportd`. Avant qu’il ne serve un autre bureau, `systemd` met fin à tous ses processus et à son réseau, et le redémarre à neuf. `rportd` l’attend, et ne donne jamais de mot de passe à un `guacd` qui a déjà servi un bureau. Il demande le redémarrage par un socket Unix que seul `rportd` peut utiliser, et qui ne peut rien faire d’autre.

Il vous faut Linux avec `systemd` 252 ou ultérieur, `nftables` et `iproute2`, ainsi que Docker ou le paquet de `guacd` 1.6. `rportd` doit tourner sous l’utilisateur `rport`. Les fichiers se trouvent dans [opt/guacd/each](https://github.com/pohcee/procy-server/tree/main/opt/guacd/each). Faites ceci à la place des étapes 1 à 4 :

```shell
git clone --depth 1 https://github.com/pohcee/procy-server
cd procy-server/opt/guacd/each
./install.sh docker 3    # ou : ./install.sh package 3
```

Le nombre indique combien de bureaux peuvent être ouverts en même temps. Avec `docker`, l’image est seulement téléchargée et décompressée dans `/opt/guacd` : aucun conteneur ne tourne, car des conteneurs avec `--network host` pourraient se transmettre des connexions ouvertes. `guacd` tourne sous forme des services `guacd@4831`, `guacd@4832` et ainsi de suite. Relancez le script pour un autre nombre, ou avec une image plus récente dans `GUACD_IMAGE`.

Ajoutez ensuite ceci à `rportd.conf`, et redémarrez `rportd` :

```toml
[remote_desktop]
  ## un guacd sur chacun de ces ports
  guacd_address = "127.0.0.1:4831-4833"
  guacd_restart_socket = "/run/guacd-restart.sock"
  ## un port par guacd : les mêmes numéros précédés d’un 2
  bridge_ports = "24831-24833"
```

Un seul `rportd` peut utiliser un ensemble de `guacd`.

Pour le vérifier, exécutez `./test.sh` en root pendant que personne n’a de bureau ouvert. Il essaie ce que pourrait faire un `guacd` dans lequel on se serait introduit, comme atteindre votre base de données ou transmettre son port à un autre, et il met fin à tous les bureaux. Chaque ligne indique `ok`, `WRONG`, ou `SKIP` pour ce que votre machine ne peut pas vérifier. Il nécessite `python3` et au moins trois `guacd`.

Si `rportd` consigne que le gestionnaire de services a refusé, `journalctl -u 'guacd-restart@*'` indique pourquoi. `rportd` n’utilise pas ce `guacd`, et réessaie toutes les 15 secondes.

## Mémoire {#memory}

Un bureau de 1920 × 1080 nécessite environ 80 Mo : 75 Mo dans `guacd` et 5 Mo dans `rportd`, mesurés avec `xrdp`. Un `guacd` sans bureau nécessite 10 Mo. Avec un `guacd` par bureau, ajoutez 3 Mo pour ses connexions. Windows peut utiliser jusqu’à 100 Mo de plus, car il conserve des images à l’autre extrémité pour ne les envoyer qu’une fois. Prévoyez donc 200 Mo par bureau. Le plus grand bureau, 3840 × 2160, nécessite environ 260 Mo avec `xrdp` ; prévoyez 400 Mo si vos utilisateurs ont de tels écrans. `max_sessions` multiplié par cette valeur donne ce dont `guacd` a besoin ; sa limite de mémoire ci-dessus doit y correspondre.

Un bureau où peu de choses bougent n’a presque pas besoin de processeur. Un bureau qui affiche une vidéo en plein écran utilise un cœur de processeur entier, voire plus. Donnez une limite à `guacd` (`--cpus 1.5`, ou `CPUQuota=150%` pour le paquet) sur un petit serveur qui sert aussi vos appareils.

## Proxy inverse {#reverse-proxy}

Laissez les websockets sous `/api/v1/ws/` ouverts longtemps, par exemple avec `proxy_read_timeout 24h;` dans nginx, comme pour le [terminal](/docs/remote-access/terminal/#self-hosted-settings). Avec plusieurs processus d’API, chacun a besoin de son propre `guacd` et de ses propres ports sur sa machine, et le répartiteur de charge doit envoyer un navigateur toujours vers le même processus (affinité par cookie). Sans cela, un bureau qui perd sa connexion demande à se reconnecter.

## Mises à jour {#updates}

`guacd` est exposé à toutes les machines auxquelles vos utilisateurs se connectent. Suivez les [bulletins de sécurité de Guacamole](https://guacamole.apache.org/security/), et mettez-le à jour rapidement après un correctif. Les bureaux ouverts se ferment lorsqu’il redémarre ; les utilisateurs se reconnectent et retrouvent leurs programmes tels qu’ils les avaient laissés.
