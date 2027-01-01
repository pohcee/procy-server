---
title: "procy-cli : la ligne de commande de Procy"
weight: 20
slug: cli
source_hash: 00a0a0ede4f7e9a655c1b264f3bb0903a862091199886110f9cd924b48a513b3
---
{{< toc >}}

`procy` est un programme unique pour travailler avec vos appareils depuis votre terminal : les lister, ouvrir des sessions SSH et des bureaux
à distance, copier et synchroniser des fichiers, monter des lecteurs, rediriger des ports et ouvrir des tunnels, le tout
via votre connexion à Procy. Il fonctionne sous
Linux, macOS, FreeBSD et Windows, avec Procy hébergé comme avec les serveurs auto-hébergés. Le code source se trouve sur [github.com/pohcee/procy-cli](https://github.com/pohcee/procy-cli).

## Installation {#install}

Sous Linux, macOS et FreeBSD (relancez-le pour mettre à jour) :

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

Sous Windows, dans PowerShell (relancez-le pour mettre à jour) :

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Connectez-vous ensuite, avec le nom de votre propre serveur si vous l’hébergez vous-même :

```shell
procy login --host procy.sh
```

Le programme d’installation installe la dernière version pour vous seul, sans administrateur. Sous Linux, macOS et FreeBSD, les
commandes de `~/.local/bin` mènent toutes au même programme, avec la complétion pour bash et zsh. Certaines commandes utilisent des programmes du
système : `ssh`, `scp`, `rsync`, `sshfs` et, pour les [lecteurs](#procy-mount), FUSE 3. Le programme d’installation indique ceux qui
manquent et n’installe rien d’autre. Avec `PROCY_INSTALL_PACKAGES=yes`, il les installe avec votre gestionnaire de
paquets (Debian, Ubuntu, Fedora, openSUSE, Arch et leurs dérivés), pour lequel `sudo` peut vous demander votre mot de passe.

Sous Windows, `procy.exe` dispose des mêmes commandes, sauf `rsync` et `sshfs`. Le programme d’installation installe aussi le pilote des
lecteurs, pour lequel Windows demande un administrateur.

Les commandes utilisent le proxy défini dans `HTTPS_PROXY` ou `ALL_PROXY` (y compris SOCKS5) et respectent `NO_PROXY`. Derrière un proxy qui
inspecte le HTTPS, faites pointer `PROCY_CA_FILE` vers son certificat.

Pour supprimer les commandes sous Linux, exécutez `~/.local/share/procy/cli/uninstall.sh`.

### Avec un jeton d’API {#with-an-api-token}

Pour l’automatisation, ou au lieu de vous connecter, créez un [jeton d’API](/docs/api-and-cli/api-authentication/) (portée
**Lecture + écriture**, puisque les commandes créent des tunnels) et définissez ces variables dans le profil de votre shell :

```bash
export PROCY_HOST=procy.sh                          # le serveur ; l'API est https://$PROCY_HOST/api/v1
export PROCY_CREDENTIALS='you@example.com:<api-token>'
```

Pour un serveur auto-hébergé, donnez à `PROCY_HOST` son nom d’hôte. Le serveur doit être joignable en HTTPS.

{{< hint type=note >}}
Les commandes s’appelaient auparavant `rport-*`. `rport-clients`, `rport-ssh` et les autres sont toujours installées sous forme
d’enveloppes qui exécutent la commande `procy-*` correspondante, et `RPORT_HOST` / `RPORT_CREDENTIALS` sont toujours lues lorsque les
variables `PROCY_*` ne sont pas définies. Passez aux nouveaux noms ; les anciens seront supprimés dans une future version majeure.
{{< /hint >}}

## Comment il trouve et atteint les appareils {#how-it-finds-and-reaches-devices}

Les commandes désignent un appareil par son **nom**, qui doit correspondre à exactement un appareil.

Pour atteindre un appareil, `procy ssh`, `scp`, `rsync`, `sshfs` et `rdp` passent par votre connexion à Procy, avec
[`procy connect`](#procy-connect) : aucun port n’est ouvert sur le serveur, et votre ordinateur n’a besoin que du port sortant 443.
Voir [se connecter avec procy](/docs/remote-access/connecting-with-procy/) pour la signification des messages concernant le chiffrement.

Lorsque le serveur ne peut pas encore le faire, elles ouvrent (ou réutilisent) à la place un [tunnel à la demande](/docs/remote-access/on-demand-tunnels/)
vers le port de l’appareil, autorisé uniquement depuis votre adresse IP publique actuelle et fermé après 5 minutes d’inactivité, et
le signalent. Avec `--end-to-end` ou `PROCY_END_TO_END=1`, elles s’arrêtent à la place. Si votre organisation a désactivé les
[ports publics](/docs/hosted/organizations/#public-ports), elles s’arrêtent aussi, avec le code de sortie 2 : « This Procy server can’t
connect through a sign-in, and public ports are off in your organization. Ask an administrator. »

Un appareil peut refuser des connexions (voir
[ce que l’appareil accepte](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Les commandes affichent alors
le message du serveur, par exemple « NAME doesn’t accept connections from people’s procy (its [connections] accept_people
setting). », et s’arrêtent avec le code de sortie 2. Rien d’autre n’est tenté.

Le nom d’utilisateur SSH provient des [identifiants](/docs/remote-access/terminal/#credentials) SSH par défaut de l’appareil ; ajoutez-en dans
l’onglet **Paramètres → Identifiants et métadonnées** de l’appareil. À défaut, l’entrée de coffre-fort `ssh-user` de l’appareil est utilisée, puis le nom d’utilisateur de ses
identifiants RDP : un appareil Windows n’a pas besoin d’identifiants SSH. Seul le nom d’utilisateur est lu : authentifiez-vous auprès de SSH comme d’habitude, par
exemple avec votre clé SSH.

Avec `--path direct-first` ou `--path direct`, ou avec `PROCY_PATH`, les données vont directement à l’appareil au lieu de passer par le
serveur Procy. Voir [directement vers l’appareil](/docs/remote-access/connecting-with-procy/#straight-to-the-device).

## Commandes {#commands}

Toutes les commandes affichent leur aide avec `-h` ou `--help`.

### procy-clients {#procy-clients}

Liste les appareils avec leur état, leur nom d’hôte et leur nombre de tunnels.

```text
$ procy-clients
CLIENT_NAME   CLIENT_ID                              STATUS   HOSTNAME    TUNNELS
client-01     e0668077-d9b8-40aa-b5e6-420f38b05637   online   10.2.20.10  1
client-02     e0668077-d9b8-40aa-b5e6-420f38b05638   offline  10.2.20.11  0
```

* `--status=online` ou `--status=offline` (`-o` est l’abréviation de online) filtre par état.
* `--json` affiche la réponse brute de l’API, pour les scripts.

### procy forward {#procy-forward}

Redirige un port d’un appareil, ou d’un hôte de son réseau, vers `localhost` sur votre ordinateur :

```text
$ procy forward erp-gateway 11112
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
$ procy forward --local 8443 web-01 192.168.1.50:443
```

* `--local PORT` écoute sur un autre port local que celui de l’appareil. Un port déjà utilisé provoque une erreur.
* `--end-to-end` refuse les connexions qui ne seraient pas chiffrées jusqu’à l’appareil.
* `--path` indique le chemin des connexions : `relay`, `direct-first` ou `direct`.
* `--wait SECONDS` est la durée pendant laquelle il attend un serveur ou un appareil absent un instant (60, sauf si
  `PROCY_CONNECT_WAIT` indique une autre durée ; `0` n’attend pas).

Il écoute uniquement sur `127.0.0.1` et `::1`, jusqu’à Ctrl+C, une déconnexion, la perte de votre accès ou un refus de
l’appareil. Lorsque le serveur ou l’appareil est absent un instant, il reste à l’écoute et les nouvelles connexions attendent. Détails dans
[se connecter avec procy](/docs/remote-access/connecting-with-procy/#forward-a-port).

### procy connect {#procy-connect}

Relie l’entrée et la sortie standard à un port d’un appareil, pour le `ProxyCommand` de votre configuration SSH et pour les scripts :

```text
procy connect --stdio --scheme ssh -- web-01 22
procy connect --check -- web-01 22
```

* `--stdio` transmet les octets ; les messages vont sur la sortie d’erreur standard. `--quiet` omet les premiers, mais jamais la
  phrase qui indique que la connexion n’est pas chiffrée jusqu’à l’appareil.
* `--check` demande seulement au serveur si vous avez le droit de vous connecter, et affiche sa réponse au format JSON. Il répond immédiatement, sauf si
  `--wait` ou `PROCY_CONNECT_WAIT` est indiqué.
* `--wait SECONDS` : durée d’attente pendant la connexion lorsque le serveur ou l’appareil est absent un instant (60 par
  défaut, `0` n’attend pas). Voir
  [lorsque le serveur ou l’appareil est absent](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment).
* `--scheme` nomme le service (`ssh`, `rdp`, `scp`, `rsync`, `sshfs`, `forward`) dans l’activité des tunnels.
* Une connexion chiffrée jusqu’à l’appareil continue après une courte coupure de son chemin, là où le serveur et l’appareil le permettent ;
  `PROCY_RESUME=0` le désactive. Voir
  [les connexions qui reprennent après une coupure](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break).
* `--end-to-end` refuse une connexion qui ne serait pas chiffrée jusqu’à l’appareil.
* `--path` indique le chemin de la connexion : `relay`, `direct-first` ou `direct`.

| Code de sortie | Signification |
| --- | --- |
| `0` | terminé |
| `1` | une erreur : le réseau, un proxy, la connexion à Procy a pris fin |
| `2` | refusé (pas d’accès, appareil hors ligne, non autorisé sur l’appareil, ...) ; rien d’autre n’est tenté |
| `3` | le serveur Procy est trop ancien pour cela ; l’appelant peut ouvrir un tunnel à la place |
| `4` | `--end-to-end`, et la connexion ne serait pas chiffrée jusqu’à l’appareil |
| `5` | `--path direct`, et il n’y a pas de connexion directe |

Un exemple de `ssh_config` figure dans [se connecter avec procy](/docs/remote-access/connecting-with-procy/#your-own-ssh-configuration).

### procy-status {#procy-status}

Affiche l’état du serveur au format JSON (`GET /status`).

### procy-ssh {#procy-ssh}

Ouvre une session SSH sur un appareil, ou y exécute une commande :

```text
procy-ssh client-01
procy-ssh client-01 "ls -l /tmp"
```

`-v` affiche ce qu’il fait, pour le dépannage, y compris le `ProxyCommand` qu’il transmet à SSH. Les vérifications de clé d’hôte sont ignorées,
comme auparavant.

Sous Windows, `procy ssh` utilise le client OpenSSH de Windows (Paramètres → Système → Fonctionnalités facultatives → Client OpenSSH).
Rien d’autre dans procy n’en a besoin.

### procy-rdp {#procy-rdp}

Ouvre sur un appareil le programme de bureau à distance de votre ordinateur :

```text
procy rdp client-01
procy rdp -u 'CORP\jo' client-01
procy rdp client-01 3389 192.168.1.50
```

Le port de l’appareil est `3389`, sauf si vous en indiquez un autre. Avec un troisième argument, vous vous connectez à travers l’appareil à un autre
hôte de son réseau.

Il redirige un port local libre vers l’appareil (comme le fait [`procy forward`](#procy-forward)), y lance votre programme de bureau
à distance, et s’arrête lorsque le programme est fermé. Il lance le premier programme qu’il trouve : Connexion Bureau à distance
(Windows), FreeRDP, Remmina, KRDC, rdesktop, ou l’application associée aux fichiers `.rdp` sous macOS (Windows App). S’il n’y en a aucun, il
le signale et ne connecte rien.

Le nom d’utilisateur est celui des [identifiants](/docs/remote-access/terminal/#credentials) de bureau à distance par défaut de l’appareil,
ou celui que vous indiquez avec `-u`. Le programme demande le mot de passe : les mots de passe enregistrés ne sont pas utilisés. `procy rdp` nécessite
procy-cli 1.3.0 ou plus récent.

### procy-scp {#procy-scp}

Copie des fichiers vers un appareil ou depuis un appareil. Écrivez le côté distant sous la forme `<device name>:<path>` :

```text
procy-scp local-file.txt client-01:/tmp/remote-file.txt
procy-scp client-01:/var/log/syslog ./
```

### procy-rsync {#procy-rsync}

Synchronise des fichiers ou des dossiers avec rsync par SSH. `-d` supprime à la destination les fichiers qui ne sont pas dans la source
(`rsync --delete`) :

```text
procy-rsync ./site/ client-01:/var/www/site/
procy-rsync -d client-01:/etc/nginx/ ./nginx-backup/
```

### procy-sshfs {#procy-sshfs}

Monte localement un dossier d’un appareil avec SSHFS :

```text
procy-sshfs client-01:/home/admin /mnt/client-01
```

### procy mount {#procy-mount}

{{< hint type=note >}}
Ceci est une version bêta, depuis procy-cli 1.4.0. Gardez une sauvegarde de vos fichiers importants.
{{< /hint >}}

[Monte un dossier d’un appareil](/docs/remote-access/drives/), ou un partage de son réseau, comme lecteur de cet ordinateur. Cela
n’utilise pas SSH sur votre ordinateur, et un appareil Windows n’en a pas besoin non plus.

```bash
procy mount web-01:/var/www ~/www               # un dossier d'un appareil
procy mount web-01://nas/projects ~/projects    # un partage que l'appareil peut atteindre
procy mount 'office-pc:C:\Data' ~/data          # un dossier d'un appareil Windows
procy mounts                                    # vos lecteurs, et ce qui n'est pas encore enregistré
procy mount                                     # la même chose, et comment monter le stockage partagé si vous le pouvez
procy unmount ~/www
```

| Option | Effet |
| --- | --- |
| `--as 'DOMAIN\user'` | se connecte avec ce compte : avec son mot de passe enregistré dans Procy, ou en vous le demandant |
| `--read-only` | ne modifie rien sur l’appareil |
| `--at-login` | monte de nouveau le lecteur à chaque connexion à cet ordinateur |
| `procy unmount --now` | n’attend pas les fichiers qui ne sont pas encore enregistrés ; ils sont envoyés lorsque vous montez de nouveau le lecteur |
| `procy unmount --forget` | met aussi fin à `--at-login`, et supprime ce qui est conservé pour le lecteur sur cet ordinateur |
| `procy unmount --all` | démonte tous vos lecteurs |

`--forget` supprime aussi les fichiers qui ne sont pas encore enregistrés, si vous ajoutez `--now` ou si le lecteur n’est pas monté.

**Sous Linux**, il vous faut FUSE 3 (le paquet `fuse3`), sur amd64 ou arm64. La première fois, la commande télécharge le programme
`procy-drive` depuis la [version publiée](https://github.com/pohcee/procy-cli/releases) correspondant à sa version et le vérifie.

**Sous Windows**, vous n’avez besoin ni de Bash ni des autres commandes. Exécutez ceci dans PowerShell. Cela installe `procy.exe` et le pilote
de lecteurs [WinFsp](https://winfsp.dev), pour lequel Windows demande un administrateur :

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Connectez-vous ensuite à votre serveur, et montez un lecteur sur une lettre :

```shell
procy login --host procy.sh
procy mount office-pc:C:/ P:
```

Un appareil avec `accept_from_server = false` n’accepte pas de lecteurs. `procy mount` affiche alors « NAME doesn’t accept connections
made by the Procy server (its [connections] accept_from_server setting). », et sous Linux et macOS
« Use procy sshfs DEVICE instead. », puis s’arrête avec le code de sortie 2.

### procy mount shared {#procy-mount-shared}

{{< hint type=note >}}
Il s’agit d’une bêta, depuis procy-cli 1.16.0. Elle nécessite un serveur doté du stockage partagé (0.45.0 ou ultérieur).
{{< /hint >}}

Ouvre le [stockage partagé](/docs/remote-access/shared-storage/) de votre organisation comme lecteur de cet ordinateur. Un
administrateur l’active et donne l’accès à des groupes d’utilisateurs sur le site web (**Paramètres → Stockage cloud → Stockage
partagé**).

```shell
procy mount shared S:                     # Windows : une lettre de lecteur
procy mount shared ~/shared               # Linux : un dossier vide
procy mount shared S: --read-only
procy mount shared S: --cache-size 20GB   # la quantité de ce qui a seulement été lu que l'on garde ici (par défaut 10 Gio)
procy unmount shared
```

Les fichiers passent directement entre cet ordinateur et Google ; le serveur ne fait que donner l’accès, pour 15 minutes à la
fois, aux dossiers que vos groupes d’utilisateurs peuvent utiliser. Les dossiers que vous pouvez seulement lire sont en lecture
seule sur le lecteur, et les dossiers que vous ne pouvez pas voir ne s’affichent pas. `--at-login` le monte de nouveau à chaque
connexion, comme pour les autres lecteurs. `--as` ne sert pas pour le stockage partagé : il utilise votre connexion à Procy.
Comme `procy mount`, il fonctionne sous Linux (amd64 et arm64) et Windows.

| Message | Ce qu’il signifie |
| --- | --- |
| « shared storage isn't turned on in this organization » | un administrateur l’active sur le site web |
| « you have no access to shared storage » | aucune règle ne donne accès à l’un de vos groupes d’utilisateurs |
| un programme ne peut pas enregistrer : lecture seule | ce dossier est en lecture seule pour vous. `procy mounts` montre ce qui attendait : « Read only: … » |
| un programme ne peut pas enregistrer : disque plein | le stockage Procy dépasse sa limite. Ce qui attendait reste ici (`procy mounts`) et part plus tard |
| « Shared storage can't be used: … » | le stockage partagé a été désactivé, ou son emplacement n’est pas utilisable pour l’instant |
| « An administrator ended this session of shared storage. » | le lecteur a été déconnecté sur le site web. Ce qui n’est pas encore enregistré reste ici |
| « An administrator moved shared storage to another place. » | montez-le de nouveau : `procy mount shared` |
| « this Procy server has no shared storage » | le serveur est antérieur à la 0.45.0 |

### procy storage {#procy-storage}

{{< hint type=note >}}
Il s’agit d’une bêta, depuis procy-cli 1.15.0. Elle nécessite un serveur doté du stockage cloud (0.44.0 ou plus récent).
{{< /hint >}}

Consultez et exécutez le [stockage cloud](/docs/remote-access/cloud-storage/) de votre organisation : les copies de dossiers d’appareils vers des
buckets Google Cloud Storage, et les lecteurs cloud. Ils sont configurés sur le site web ; ces commandes les affichent, et démarrent,
suspendent et reprennent les copies.

```shell
procy storage locations          # les emplacements de stockage (buckets), et comment les appareils y accèdent
procy storage list               # chaque copie et chaque lecteur cloud, avec son état
procy storage list file-server   # ceux d'un seul appareil
procy storage run COPY           # démarrer une copie maintenant, pas à sa prochaine vérification
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # laisser continuer une copie retenue qui supprimerait beaucoup de fichiers
```

`COPY` est l’identifiant qu’affiche `procy storage list`. `--json` affiche la réponse du serveur. Exécuter, suspendre,
reprendre et poursuivre des copies est réservé aux administrateurs. Avec un serveur sans stockage cloud, les commandes l’indiquent.

`procy storage drive` et `procy storage capabilities` sont destinés au client Procy d’un appareil, qui les utilise pour faire fonctionner les
lecteurs cloud. Ils ne sont pas destinés aux personnes.

### procy operator {#procy-operator}

Pour les opérateurs de la plateforme, les administrateurs de l’organisation `_system` : les
[fonctionnalités que les opérateurs activent](/docs/self-hosting/multi-tenancy/#operator-enabled-features) pour chaque
organisation, et les demandes des organisations pour celles-ci. Depuis procy-cli 1.16.0, avec un serveur 0.45.0 ou ultérieur.

```shell
procy operator org show ORG                                # les fonctionnalités d'une organisation et ses demandes ouvertes
procy operator org set ORG procy-storage on --limit 50GB   # le stockage Procy, avec la limite de taille de l'organisation
procy operator org set ORG desktop-recordings off
procy operator requests                                    # les demandes ouvertes de toutes les organisations
procy operator requests --decline ID --answer "TEXT"       # les administrateurs reçoivent la réponse par e-mail
```

`ORG` est l’identifiant ou le nom d’une organisation. Activer une fonctionnalité clôt aussi sa demande ouverte. Sans
`--limit`, l’organisation garde sa limite, ou celle du serveur par défaut. Désactiver le stockage Procy coupe aussitôt son
accès, et ses fichiers sont supprimés au bout de 30 jours, sauf s’il est réactivé d’ici là. `--json` affiche la réponse du
serveur. Les autres reçoivent « Only Procy's operators (administrators of the organization _system) may do this. »

### procy direct {#procy-direct}

Pour les administrateurs : les [connexions directes](/docs/devices/direct-connections/).

```text
procy direct                                      # ce qui est réglé pour l'organisation
procy direct path direct-first                    # comment procy se connecte si une commande n'indique rien d'autre
procy direct key add 2026-a public.pem            # la clé avec laquelle votre application web signe
procy direct page add https://app.example.com     # ses pages
procy direct tunnel DEVICE 8090                   # laisser les pages atteindre ce seul port de l'appareil
procy direct tunnel DEVICE 8090 --path direct     # la même chose, mais jamais par le serveur Procy
procy direct port DEVICE 7651                     # un port UDP que le routeur du site redirige vers l'appareil
procy direct check DEVICE                         # si les connexions directes peuvent y fonctionner
```

`procy direct --help` liste toutes les commandes. `--json` affiche la réponse du serveur.

### procy-tunnel {#procy-tunnel}

Ouvre (ou réutilise) un tunnel et affiche comment l’atteindre, pour vos propres scripts. Pour atteindre un port sans en ouvrir un sur
le serveur, utilisez plutôt [`procy forward`](#procy-forward). Le second argument est le port de
l’appareil (`22` par défaut) :

```text
$ procy-tunnel client-01
admin|usc1-1.connect.procy.sh|20417
$ procy-tunnel client-01 3389
|usc1-1.connect.procy.sh|20533
```

La sortie est `<ssh-user>|<host>|<port>` ; pour un bureau à distance (port 3389), aucun nom d’utilisateur SSH n’est nécessaire et ce champ est vide.
Indiquez un troisième argument pour rediriger plutôt, à travers l’appareil, vers un autre hôte de son réseau ; la sortie est alors
`<host>|<port>` et le tunnel se ferme après 60 minutes d’inactivité :

```text
$ procy-tunnel client-01 80 192.168.1.50
usc1-1.connect.procy.sh|20871
```

Un tunnel est un port public : il faut donc que les
[ports publics](/docs/hosted/organizations/#public-ports) de votre organisation l’autorisent. Lorsque ce n’est pas le cas, `procy tunnel` affiche la raison sur
la sortie d’erreur standard et s’arrête avec le code de sortie 2 :

* **Ports publics désactivés :** « Public ports are off in your organization. Use procy forward DEVICE PORT instead. » Pour SSH et le
  bureau à distance, il ajoute « (procy ssh DEVICE / procy rdp DEVICE connect without a port.) »
* **Une liste d’IP est exigée, ou celle fournie est trop large :** le message du serveur, par exemple « This organization allows public
  ports only with an IP list. Add the addresses that may connect. »

### procy-metadata {#procy-metadata}

Affiche toutes les entrées du [coffre-fort](/docs/automation/vault/) d’un appareil sous la forme d’un seul objet JSON :

```text
$ procy-metadata client-01
{
  "ssh-user": "admin"
}
```

### procy credentials {#procy-credentials}

Liste les identifiants enregistrés d’un appareil, sans mots de passe ni clés. `--json` les affiche au format JSON :

```shell
procy credentials client-01
```

## Dépannage {#troubleshooting}

* **Authentication failed (HTTP 401) :** vérifiez `PROCY_CREDENTIALS` (nom d’utilisateur et jeton). Les commandes s’arrêtent au
  premier `401`, car des échecs répétés vous valent un bannissement temporaire.
* **Rate limited (HTTP 429) :** trop de tentatives infructueuses ; attendez avant de réessayer.
* **Unable to find exact match for client :** le nom ne correspond à aucun appareil, ou à plusieurs. Vérifiez avec `procy-clients`.
* **Client is not connected :** l’appareil est hors ligne.
* **Un proxy, ou de l’inspection TLS :** définissez `HTTPS_PROXY`, et `PROCY_CA_FILE` pour un proxy disposant de son propre certificat ; voir
  [proxys](/docs/remote-access/connecting-with-procy/#proxies).
* **Aucun nom d’utilisateur SSH pour l’appareil :** ajoutez des identifiants SSH, ou sous Windows des identifiants RDP, dans l’onglet **Paramètres → Identifiants et métadonnées** de l’appareil.
