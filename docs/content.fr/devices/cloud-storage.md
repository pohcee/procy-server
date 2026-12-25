---
title: "Le stockage cloud sur un appareil"
weight: 27
slug: cloud-storage
source_hash: be75e65db2c7f6292dedda55292d2fb237caecb409eb9d6a1a36c5fea1bfd265
---
{{< toc >}}

{{< hint type=note >}}
**Bêta.** Le stockage cloud nécessite la version 0.44.0 ou ultérieure du client Procy.
{{< /hint >}}

Le [stockage cloud](/docs/remote-access/cloud-storage/) copie des dossiers d’un appareil vers un bucket Google Cloud
Storage, et y crée des lecteurs cloud. Il se configure sur le site web, mais c’est l’appareil qui fait le travail, et
son `rport.conf` décide de ce que le site web peut configurer. Cette page traite du côté appareil.

Les copies et lecteurs cloud dans le [stockage partagé](/docs/remote-access/shared-storage/) de l’organisation fonctionnent de la même façon
sur l’appareil : le stockage partagé est pour lui un emplacement de stockage de plus, avec l’identifiant `shared`.

## Les réglages {#the-settings}

Le stockage cloud est présent dans les clients depuis la 0.44.0. La section `[storage]` de `rport.conf` le règle. Voici les valeurs par défaut :

```toml
[storage]
  ## Activé lorsque [remote-commands] l'est (sa valeur par défaut) ;
  ## avec les commandes à distance désactivées, désactivé sauf s'il est mis à true
  #enabled = true
  ## Seuls ces dossiers (avec tout leur contenu) peuvent être copiés ou utilisés pour des lecteurs cloud.
  ## Non défini : n'importe lequel.
  #allowed_paths = []
  ## Seuls ces buckets peuvent être utilisés, exactement tels que nommés. Non défini : n'importe lequel.
  #allowed_buckets = []
  ## Un fichier de clé Google, pour les emplacements de stockage avec l'accès propre de l'appareil
  #google_credentials = ''
  ## Le programme procy qui fait fonctionner les lecteurs cloud, lorsqu'il n'est pas à côté de rport
  #procy_path = ''
  ## Nombre de fichiers qu'une copie transfère à la fois, de 1 à 64
  #max_parallel = 8
```

Redémarrez le client après une modification. La section ne peut apparaître qu’une fois dans le fichier ; sous Linux et
Windows, les programmes d’installation la placent avant `[file-reception]`.

| Réglage | Ce qu’il fait |
| --- | --- |
| `enabled` | `false` désactive le stockage cloud : le site web ne peut rien y configurer. Non défini : activé, sauf avec `[remote-commands] enabled = false` |
| `allowed_paths` | les dossiers utilisables par les copies et lecteurs cloud, avec leur contenu ; `\\host\share` pour un partage ; `Z:` pour une lettre |
| `allowed_buckets` | les noms de buckets qui peuvent être utilisés. Définissez-le sur les appareils qui utilisent leur propre accès Google (ci-dessous) |
| `google_credentials` | un chemin absolu vers un fichier de clé Google, pour [l’accès propre de l’appareil](/docs/remote-access/cloud-storage/#3-give-access). Seul le chemin est signalé au serveur, jamais le fichier |
| `procy_path` | un chemin absolu vers `procy`, s’il n’est pas à côté du client |
| `max_parallel` | combien de fichiers une copie transfère à la fois |

Avec les commandes à distance désactivées, le stockage cloud est lui aussi désactivé, sauf si `enabled = true` est défini.

Avec [l’accès propre de l’appareil](/docs/remote-access/cloud-storage/#3-give-access), les administrateurs de
l’organisation peuvent utiliser n’importe quel bucket qu’atteint le compte Google de l’appareil. Nommez les buckets dans
`allowed_buckets`.

Avec `allowed_buckets` défini, une copie ou un lecteur cloud dans le [stockage
partagé](/docs/remote-access/shared-storage/) est refusé, sauf si le bucket du stockage partagé figure aussi dans la
liste. Le refus nomme le bucket. Dans le stockage partagé, les appareils n’atteignent que les dossiers de leurs propres
copies et lecteurs, avec des jetons du serveur, jamais avec leur propre accès Google. Un appareil reçoit un jeton pour
les dossiers qu’il lit seulement, et un pour les dossiers où il écrit. Si l’un d’eux devait avoir plus de 10 dossiers,
il couvre à la place le seul dossier qui les contient tous, comme `devices/<nom de l’appareil>/`.

Une erreur dans la section, comme un chemin relatif, désactive le stockage cloud. Le client démarre et fonctionne
normalement par ailleurs, et son journal indique ce qui ne va pas.

### N’autoriser que certains dossiers {#allow-only-some-folders}

```toml
[storage]
  allowed_paths = ['D:\Exports', '\\nas01\exports', 'Z:']
  allowed_buckets = ['example-archive']
```

```toml
[storage]
  allowed_paths = ['/srv/exports', '/mnt/archive']
```

Avec ces réglages, une copie de `D:\Exports\2026` est autorisée, une copie de `D:\Finance` ne l’est pas, et un lecteur
cloud ne peut utiliser que la lettre `Z:`. Un chemin est vérifié après avoir suivi les liens symboliques et les `..`.

### Ce que l’appareil refuse {#what-the-device-refuses}

L’appareil vérifie chaque copie et chaque lecteur cloud que le serveur lui envoie. Celui qu’il refuse affiche **Rejeté** sur le site web, avec la raison :

| Refus | Pourquoi |
| --- | --- |
| **config** : « Non autorisé par la configuration de cet appareil » | hors de `allowed_paths` ou `allowed_buckets`, ou dossier ou élément interdit |
| **disabled** | `[storage] enabled = false`, ou la section contient une erreur |
| **unsupported** | un lecteur cloud sur un appareil qui ne peut pas en faire fonctionner (voir [lecteurs cloud](#cloud-drives)) |
| **invalid** | un réglage que l’appareil ne peut pas utiliser, comme une plage horaire mal formée |

Quoi que dise `allowed_paths`, l’appareil refuse aussi :

* tout dossier qui est, ou contient, le dossier de données du client, qui contient ses clés ;
* comme dossier qu’une copie lit, un dossier qui est ou contient le dossier de données du client ou son fichier de configuration ;
* un chemin qui passe par une jonction Windows ou un autre point de montage ;
* avec `[file-reception] enabled = false` : les copies Télécharger et dans les deux sens, et les lecteurs cloud qui ne
  sont pas en lecture seule. L’appareil ne reçoit alors rien du stockage cloud, de même qu’il ne reçoit aucun fichier
  qu’on lui envoie ;
* comme dossier dans lequel une copie écrit (copies Télécharger et dans les deux sens) ou comme dossier d’un lecteur
  cloud : la racine d’un disque, comme `C:\` ou `/`, un dossier protégé en écriture (ci-dessous), et un dossier qui est,
  se trouve dans ou contient un dossier `protected` de [`[file-reception]`](/docs/automation/file-reception/).

Les dossiers protégés en écriture le sont toujours, quoi que dise `[file-reception]` :

| Système | Dossiers |
| --- | --- |
| Linux, Unix | `/etc`, `/boot`, `/bin`, `/sbin`, `/lib`, `/lib32`, `/lib64`, `/usr`, `/root`, `/var/spool/cron`, `/var/lib/rport` |
| Windows | le dossier Windows, `Program Files`, `Program Files (x86)`, `ProgramData\Microsoft\Windows\Start Menu` |

Et sur tous les systèmes : le dossier de données du client, le dossier de son fichier de configuration et, sous Windows, le dossier d’installation du client.

## Ce dont l’appareil a besoin {#what-the-device-needs}

Les **copies** fonctionnent sur tous les systèmes où le client tourne. L’appareil a besoin d’un accès HTTPS à
`storage.googleapis.com` et, avec son propre accès, à `oauth2.googleapis.com` (voir [exigences
réseau](/docs/hosted/network-requirements/#cloud-storage)). Les copies utilisent le réglage `proxy` de `[client]` du
client, ou à défaut le proxy du système.

**Le stockage partagé dans le stockage Procy** a une limite de taille. Tant qu’il est plein, un client 0.45.0 ou ultérieur retient ses
copies qui envoient, et les relance de lui-même dès qu’il y a de la place. Les clients plus anciens reçoivent alors un accès en lecture
seule, et leurs copies qui envoient affichent des erreurs jusqu’à ce qu’il y ait de la place.

Une copie d’un lecteur partagé enregistré dans Procy lit elle-même le partage, en SMB, port 445, depuis l’appareil. Si
le serveur de fichiers refuse le mot de passe enregistré, l’appareil cesse d’essayer, pour que le compte ne soit pas
verrouillé, jusqu’à ce que le mot de passe du lecteur partagé soit modifié dans Procy, que la copie soit modifiée, ou
que quelqu’un clique sur **Exécuter maintenant**.

### Lecteurs cloud {#cloud-drives}

Les lecteurs cloud nécessitent Linux sur amd64 ou arm64, ou Windows, et le programme `procy` à côté du client. Les
programmes d’installation Linux et Windows l’y placent (voir [procy sur un appareil](/docs/devices/procy-on-a-device/)).
Le client démarre un `procy storage drive` pour chaque lecteur cloud, et le redémarre s’il s’arrête.

* **Linux** : FUSE 3, le paquet `fuse3`. Les conteneurs n’ont souvent pas de `/dev/fuse`, et rien ne peut alors être
  monté. Le client s’exécute sous l’utilisateur `rport` : le lecteur appartient donc à l’utilisateur `rport`. Pour un
  lecteur que tous les comptes voient, ajoutez `user_allow_other` à `/etc/fuse.conf`. Le dossier du lecteur doit être
  vide, ou un dossier que l’utilisateur `rport` peut créer.
* **Windows** : le pilote WinFsp, que le programme d’installation ajoute. Le lecteur appartient au service du client
  (Local System) : tous les comptes de l’appareil le voient donc, comme un lecteur réseau.

Lorsque `procy` est absent ou trop ancien, l’onglet Stockage cloud de l’appareil l’indique, et les copies fonctionnent
toujours. Vérifiez-le sur l’appareil avec :

```shell
procy storage capabilities
```

## Où l’appareil conserve ses données {#where-the-device-keeps-things}

Dans le dossier de données du client (`/var/lib/rport` sous Linux, `C:\Program Files\rport\data` sous Windows avec le programme d’installation) :

| Chemin | Ce que c’est |
| --- | --- |
| `storage.key` | la clé de secrets de l’appareil, créée au premier démarrage (lisible par le client seul). Les jetons et mots de passe y sont scellés |
| `storage/copies/<copy id>/` | l’index de chaque copie : ce sur quoi les deux côtés se sont accordés en dernier, et les envois en cours |
| `storage/drives/<drive id>/` | le cache de chaque lecteur cloud, avec les fichiers qui ne sont pas encore envoyés |

* **Ne copiez pas `storage.key` sur un autre appareil.** Le client ne la remplace jamais de lui-même. Si elle est
  perdue, le client en crée une nouvelle au démarrage suivant, et le serveur envoie de nouveaux secrets.
* **Supprimer l’index d’une copie** fait comparer entièrement les deux côtés lors de l’exécution suivante. Rien de ce
  qui est identique des deux côtés n’est recopié, et cette exécution ne supprime rien sans **Continuer** sur le site
  web.
* **L’index d’une copie supprimée** est conservé pendant 7 jours, au cas où la copie reviendrait.
* **Le cache d’un lecteur cloud** est supprimé avec le lecteur une fois que tout est envoyé. Si quelque chose n’a pas pu être envoyé, le cache reste.

L’appareil ne conserve aucune liste de ses copies et de ses lecteurs. Après un redémarrage du client, ils redémarrent
lorsque le serveur les envoie, juste après la connexion du client.

* **Lorsque le client s’arrête**, les lecteurs cloud disposent d’une seconde pour se démonter et sont arrêtés au bout de
  trois secondes. Les fichiers qui n’avaient pas encore été envoyés restent dans le cache et partent lorsque le lecteur
  redémarre.
* **Une connexion perdue** ne change rien : les copies et les lecteurs continuent, et rendent compte lorsque l’appareil est de retour.
* **Un serveur Procy sans stockage cloud** (antérieur à la 0.44.0, ou avec le stockage cloud désactivé) : lorsque
  l’appareil s’y connecte, il arrête ses copies et ses lecteurs cloud, et ne supprime rien. Les copies conservent leur
  index ; les lecteurs envoient ce qui attend, pendant 10 minutes au plus, puis se démontent et conservent leur cache.
  Ils redémarrent lorsqu’un serveur doté du stockage cloud les envoie.

## Journaux {#logs}

Le client consigne le stockage cloud dans son journal (`/var/log/rport/rport.log`, `C:\Program Files\rport\rport.log`),
avec `storage` sur chaque ligne. Ce que consigne `procy storage drive` s’y trouve aussi, sous `drive <id>`. L’onglet
Stockage cloud de l’appareil, sur le site web, affiche les dernières erreurs de chaque copie et de chaque lecteur.

## Le désactiver {#turn-it-off}

Pour empêcher un appareil de copier quoi que ce soit vers le stockage cloud, ou de créer des lecteurs cloud :

```toml
[storage]
  enabled = false
```

Redémarrez le client. Les copies et les lecteurs cloud s’arrêtent. Les fichiers déjà copiés restent où ils sont, et rien
n’est supprimé. Les fichiers d’un lecteur cloud qui n’avaient pas encore été envoyés restent dans son dossier de cache.
L’onglet Stockage cloud de l’appareil indique « Le stockage cloud est désactivé dans la configuration de NAME », et
conserve ses copies et ses lecteurs au cas où vous le réactiveriez.

Pour retirer proprement un lecteur cloud, supprimez-le d’abord sur le site web : l’appareil envoie alors ce qui attend avant de retirer le lecteur.

Les clients antérieurs à la 0.44.0 n’ont pas de stockage cloud et n’ont besoin de rien.

### Lorsque le serveur le désactive {#when-the-server-turns-it-off}

Si le stockage cloud du serveur est désactivé, ou si le serveur est antérieur à la 0.44, un appareil en 0.44 qui y est
connecté arrête toutes ses copies et tous ses lecteurs cloud, y compris ceux qui utilisent l’accès propre de l’appareil.
Rien n’est supprimé : les index des copies et les caches des lecteurs restent, avec les fichiers qui n’avaient pas
encore été envoyés, et tout redémarre lorsque le serveur envoie de nouveau les réglages.
