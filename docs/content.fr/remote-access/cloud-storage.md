---
title: "Stockage cloud"
weight: 8
slug: cloud-storage
source_hash: 857f04d41eae580312cb3401fce77945e1f241e7a897bb1013985be8c9f17628
---
{{< toc >}}

{{< hint type=note >}}
**Bêta.** Le stockage cloud est une nouveauté. Il nécessite la version 0.44.0 ou ultérieure du client Procy sur
l’appareil, ainsi que du serveur Procy si vous l’hébergez vous-même. Conservez une sauvegarde de vos fichiers
importants, et [signalez-nous](https://github.com/pohcee/procy-server/issues) tout problème.
{{< /hint >}}

Le stockage cloud relie un appareil à un bucket de votre propre Google Cloud Storage. Il fait deux choses :

* **Les copies.** Copiez un dossier d’un appareil, ou un lecteur partagé de son réseau, vers un bucket. Dans un sens, ou
  dans les deux sens avec les suppressions. Les copies s’exécutent selon une planification, et la première peut être
  très volumineuse.
* **Les lecteurs cloud.** Créez sur l’appareil une lettre de lecteur ou un dossier dont le contenu est un bucket. Les
  programmes de l’appareil y ouvrent et y enregistrent des fichiers comme sur un disque local. Un cache sur le disque de
  l’appareil garde l’enregistrement rapide.

Les deux se configurent sur le site web, dans l’onglet **Fichiers → Stockage cloud** de l’appareil. C’est l’appareil qui fait le travail. Pour
donner les mêmes copies et lecteurs cloud à de nombreux appareils à la fois, utilisez un [profil d’appareils](/docs/devices/device-profiles/#cloud-storage).

Pour copier les sauvegardes qu’un appareil fait déjà, et en garder une par semaine, voir
[sauvegardes](/docs/devices/backups/). Une copie garde tout un dossier synchronisé avec le bucket ; une sauvegarde ne
copie que la sauvegarde la plus récente d’un dossier, selon une planification, et les appareils ne peuvent rien y
supprimer.

Pour un seul lieu de stockage que partagent tous les sites et toutes les personnes de l’organisation, et que chacun
ouvre aussi comme lecteur sur son propre ordinateur, voir le [stockage partagé](/docs/remote-access/shared-storage/).
Les copies et les lecteurs cloud peuvent aussi y aller.

## Où vont vos fichiers {#where-your-files-go}

```text
 site                                                         Google Cloud
┌───────────────────────────────────────────┐               ┌───────────────────┐
│ device: Procy client ── folder / NAS      │ ── HTTPS ───▶ │ your bucket       │
│           └─ cloud drive (Z:)             │ ◀── direct ──▶│                   │
└─────────────▲─────────────────────────────┘               └───────────────────┘
              │ settings, short-lived access, status
       ┌──────┴──────┐
       │ Procy       │  never receives file contents
       └─────────────┘
```

Le contenu des fichiers passe directement entre votre appareil et votre bucket Google Cloud Storage ; les serveurs Procy
ne le reçoivent jamais. Procy conserve le nom du bucket, les réglages, l’état que signale l’appareil, les chemins de
fichiers figurant dans les messages d’erreur et, si vous le choisissez, la clé du compte de service, chiffrée.

Une première copie volumineuse s’exécute donc à la vitesse de la connexion internet du site lui-même, et n’est pas
comptée dans votre transfert Procy. Google vous facture le bucket.

## Noms {#names}

| Nom | Ce que c’est |
| --- | --- |
| **Emplacement de stockage** | un bucket, éventuellement avec un dossier, et la façon dont les appareils y accèdent. Configuré une fois pour l’organisation |
| **Copie** | un dossier ou un lecteur partagé d’un appareil, copié vers un dossier d’un emplacement de stockage selon une planification |
| **Lecteur cloud** | un dossier d’un emplacement de stockage qui apparaît comme lecteur ou comme dossier sur un appareil |
| **Emplacement en ajout seul** | un emplacement de stockage où les appareils peuvent ajouter et lire des fichiers, mais jamais en modifier ni en supprimer un. Les [sauvegardes](/docs/devices/backups/) en ont besoin |

## Configurer un bucket {#set-up-a-bucket}

Il vous faut un projet Google Cloud avec la facturation activée, et la commande
[`gcloud`](https://cloud.google.com/sdk/docs/install). Procy ne crée pas de buckets. Les exemples utilisent le projet
`example-project` et le bucket `example-archive`.

### 1. Créer le bucket {#1-create-the-bucket}

```shell
gcloud storage buckets create gs://example-archive --project=example-project \
  --location=europe-west1 --uniform-bucket-level-access
```

Choisissez une région proche de vos appareils : le trafic entre régions, et vers internet, coûte plus cher.

### 2. Conserver les fichiers supprimés pendant un certain temps {#2-keep-deleted-files-for-a-while}

Une copie dans les deux sens, une copie **Répercuter** et un lecteur cloud suppriment des fichiers dans le bucket
lorsqu’ils sont supprimés sur l’appareil. Assurez-vous qu’une erreur puisse être annulée :

* La **suppression réversible** (soft delete) conserve les fichiers supprimés pendant un certain nombre de jours. Google
  l’active pour les nouveaux buckets, pour 7 jours, sauf si votre organisation a modifié ce réglage. Pour la définir
  vous-même :

  ```shell
  gcloud storage buckets update gs://example-archive --soft-delete-duration=14d
  ```

* La **gestion des versions des objets** (object versioning) conserve aussi les versions qu’avait un fichier avant
  d’être remplacé. Ajoutez une règle de cycle de vie qui supprime les anciennes versions au bout d’un certain temps,
  sinon elles sont conservées, et facturées, indéfiniment.

  ```shell
  gcloud storage buckets update gs://example-archive --versioning
  ```

**Vérifier l’accès**, sur le site web, indique pendant combien de temps les fichiers supprimés peuvent être récupérés.

### 3. Donner l’accès {#3-give-access}

Choisissez comment les appareils accèdent au bucket. Vous ne pouvez pas les mélanger dans un même emplacement de
stockage, mais vous pouvez avoir plusieurs emplacements pour le même bucket.

| Accès | Procy conserve | L’appareil reçoit |
| --- | --- | --- |
| **Clé de compte de service** (par défaut) | la clé, chiffrée dans le [coffre-fort](/docs/automation/vault/) de l’organisation | uniquement des jetons valables une heure, qui ne fonctionnent que dans ce bucket et ce dossier |
| **Le compte Google de Procy** | rien de secret : vous donnez au compte Google de Procy l’accès au bucket | les mêmes jetons courts qu’avec une clé |
| **Accès propre de l’appareil** | rien de secret | rien de Procy : il utilise des identifiants Google qui se trouvent déjà sur lui |

**Avec une clé de compte de service**, créez un compte de service, donnez-lui l’accès au bucket, et créez une clé :

```shell
gcloud iam service-accounts create procy-storage --project=example-project \
  --display-name="Procy cloud storage"

gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com \
  --role=roles/storage.objectUser

# Facultatif : permet à Vérifier l'accès de lire le réglage de suppression réversible du bucket
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com \
  --role=roles/storage.legacyBucketReader

gcloud iam service-accounts keys create procy-storage.json \
  --iam-account=procy-storage@example-project.iam.gserviceaccount.com
```

Donnez le rôle sur le bucket, pas sur le projet, afin que la clé n’ouvre que ce bucket. Envoyez `procy-storage.json` à
l’étape suivante, puis supprimez le fichier. Si votre organisation n’autorise pas les clés de compte de service,
utilisez le compte Google de Procy ou l’accès propre de l’appareil.

**Avec le compte Google de Procy**, vous ne gardez aucune clé. Le site web ne propose ce choix que si le serveur l’offre.
Il affiche l’e-mail du compte et les commandes à exécuter, avec votre bucket et votre organisation déjà remplis :

```shell
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:<Procy's account> --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:<Procy's account> --role=roles/storage.legacyBucketReader
gcloud storage buckets update gs://example-archive --update-labels=procy-organization=<organization id>
```

Le compte de Procy est le même pour toutes les organisations. Le bucket doit donc porter l’étiquette
`procy-organization=<organization id>`, qui indique qu’il appartient à votre organisation : aucune autre organisation ne
peut utiliser votre bucket via Procy. Procy lit l’étiquette avant d’ajouter l’emplacement, et avant de donner un nouvel
accès à un appareil. Voir [l’accès sans clé](/docs/devices/backups/#access-without-a-key).

**Avec l’accès propre de l’appareil**, l’appareil utilise, dans cet ordre :

1. le fichier de clé indiqué dans `google_credentials` de ses [réglages `[storage]`](/docs/devices/cloud-storage/) ;
2. le fichier désigné par la variable d’environnement `GOOGLE_APPLICATION_CREDENTIALS` du client Procy ;
3. les identifiants par défaut de l’application de gcloud (`gcloud auth application-default login`) du compte sous lequel le client s’exécute ;
4. sur une VM Google Cloud, le compte de service de la VM. La VM a besoin du niveau d’accès au stockage « Read Write » ou « Full ».

Donnez à ce compte `roles/storage.objectUser` sur le bucket, ou `roles/storage.objectViewer` s’il ne fait que
télécharger. Procy ne peut pas vérifier cet accès pour vous : chaque copie et chaque lecteur cloud indique ce que
l’appareil a constaté.

{{< hint type=warning >}}
**L’accès propre de l’appareil prête son identité Google à vos administrateurs.** Les administrateurs de l’organisation
peuvent configurer sur l’appareil une copie ou un lecteur cloud pour n’importe quel bucket que le compte de l’appareil
peut atteindre, pas seulement ceux que vous aviez en tête. Limitez-le avec `allowed_buckets` dans les [réglages
`[storage]`](/docs/devices/cloud-storage/#the-settings) de l’appareil, et ne donnez au compte de l’appareil des rôles
que sur les buckets dont il a besoin.
{{< /hint >}}

### 4. Ajouter l’emplacement de stockage {#4-add-the-storage-location}

**Paramètres → Stockage cloud → Ajouter l’emplacement**. Saisissez :

* **Nom**, par exemple « Archives ».
* **Bucket** : son nom, `example-archive`.
* **Dossier dans le bucket** (facultatif) : les appareils ne voient que ce dossier, par exemple `procy/`. Laissez vide pour tout le bucket.
* **Accès** : envoyez le fichier de clé, choisissez le compte Google de Procy, ou choisissez l’accès propre de
  l’appareil.
* **Les appareils peuvent seulement ajouter des fichiers** (facultatif) : voir [les emplacements en ajout
  seul](#add-only-locations).

La clé n’est plus jamais affichée. Pour la remplacer, envoyez-en une nouvelle. Avec une clé ou le compte Google de Procy,
Procy vérifie ensuite l’accès : il liste le dossier, y écrit puis supprime un fichier d’un octet `.procy-check-…`, et lit le réglage de
suppression réversible du bucket. Il indique lesquelles de ces opérations ont réussi. **Vérifier l’accès**, dans le menu
de l’emplacement, recommence la vérification.

Modifier le bucket ou le dossier d’un emplacement, ou le supprimer, est refusé tant que des copies ou des lecteurs cloud l’utilisent. Le message les liste.

**Un emplacement de stockage est la frontière entre les sites.** Chaque appareil ayant une copie ou un lecteur cloud sur
un emplacement peut lire et écrire tout ce qui se trouve sous le dossier de l’emplacement, pas seulement le dossier de
sa propre copie : les jetons que crée Procy sont limités au bucket et au dossier de l’emplacement. Les appareils qui ne
font que télécharger ou qui n’y ont que des lecteurs en lecture seule reçoivent un accès en lecture seule. Pour séparer
des sites ou des services, donnez à chacun son propre emplacement, avec son propre dossier (ou bucket), par exemple
`site-1/` et `site-2/`. Dans un [emplacement en ajout seul](#add-only-locations), chaque élément n’atteint que son
propre dossier.

### Emplacements en ajout seul {#add-only-locations}

Avec **Les appareils peuvent seulement ajouter des fichiers**, les appareils reçoivent un accès qui peut ajouter des
fichiers et les lire, mais jamais en modifier ni en supprimer un. Un appareil compromis ne peut pas abîmer ce qui se
trouve déjà dans le bucket. Cela fonctionne avec une clé et avec le compte Google de Procy, pas avec l’accès propre de
l’appareil.

Les [sauvegardes](/docs/devices/backups/) ont besoin d’un tel emplacement. En plus des sauvegardes, il n’accepte que les
copies Envoyer avec **Conserver**, les copies Télécharger et les lecteurs cloud en lecture seule. Les copies qui
suppriment ou modifient des fichiers dans le bucket, et les lecteurs qui écrivent, ne peuvent pas l’utiliser. **Vérifier
l’accès** essaie aussi de supprimer son fichier de test avec l’accès d’un appareil : **Les appareils ne peuvent pas
supprimer de fichiers, comme prévu** est le bon résultat.

Dans un emplacement en ajout seul, chaque copie, lecteur cloud ou sauvegarde n’a accès qu’à son propre dossier, pas à
tout l’emplacement. Les appareils peuvent donc partager l’emplacement sans lire les sauvegardes des autres. Un élément
dont le dossier est le haut de l’emplacement atteint tout de même tout l’emplacement : donnez à chacun son propre
dossier.

Un emplacement en ajout seul ne peut pas partager son dossier avec un autre emplacement de stockage de l’organisation
dans le même bucket : ni le même dossier, ni un dossier à l’intérieur, ni un dossier autour. Le [stockage
partagé](/docs/remote-access/shared-storage/) ne peut pas être dans un emplacement en ajout seul.

## Copies {#copies}

Ouvrez l’appareil, puis son onglet **Fichiers → Stockage cloud**, et cliquez sur **Ajouter la copie**.

| Réglage | Choix | Par défaut |
| --- | --- | --- |
| **De** | un dossier sur l’appareil (`D:\Exports`, `/srv/exports`, `\\nas01\exports`), ou un lecteur partagé enregistré et un dossier à l’intérieur | — |
| **Vers** | un emplacement de stockage, ou le [stockage partagé](/docs/remote-access/shared-storage/#copies-and-cloud-drives-on-devices), et un dossier à l’intérieur | `<nom de l’appareil>/<dernière partie du dossier>/` (dans le stockage partagé `devices/<nom de l’appareil>/<dernière partie du dossier>/`), ou un dossier libre ([ci-dessous](#one-folder-one-writer)) |
| **Sens** | **Envoyer** (appareil → bucket), **Télécharger** (bucket → appareil), **Dans les deux sens** | Envoyer |
| **Suppressions** (un sens) | **Conserver** : un fichier supprimé à la source reste en face. **Répercuter** : il y est supprimé si copié par elle | Conserver |
| **Quand les deux côtés ont modifié un fichier** (dans les deux sens) | **Garder les deux**, **La plus récente l’emporte**, **L’appareil l’emporte**, **Le bucket l’emporte** | Garder les deux |
| **Intervalle de vérification** | de 1 minute à 24 heures | 5 minutes |
| **Uniquement pendant une plage horaire quotidienne** | de et jusqu’à, à l’heure locale de l’appareil, par exemple de 20:00 à 06:00 | toujours |
| **Limite de débit** | Mbit/s | aucune limite |
| **Ignorer les fichiers nommés** | un modèle par ligne ; `*` remplace n’importe quels caractères | `~$*`, `*.tmp`, `Thumbs.db`, `desktop.ini`, `.DS_Store` |
| **Arrêter et demander si une exécution devait supprimer plus de** | un pourcentage des fichiers | 25 % |

Chaque copie affiche son état, sa dernière exécution, les fichiers et octets synchronisés, le nombre de conflits qu’elle
a enregistrés, et les erreurs de sa dernière exécution (jusqu’à 20 chemins). Son menu contient **Exécuter maintenant**,
**Pause** et **Reprendre**, **Modifier** et **Supprimer**.

**Supprimer** arrête la copie. Cela ne supprime rien, ni dans le bucket ni sur l’appareil. L’appareil conserve l’index
de la copie pendant 7 jours, au cas où elle reviendrait.

### Un dossier, un seul rédacteur {#one-folder-one-writer}

Dans un même emplacement de stockage, deux copies ou lecteurs cloud ne peuvent pas utiliser le même dossier, ni l’un à
l’intérieur de l’autre (`a/` et `a/b/` ; la racine de l’emplacement contient tous les dossiers), lorsqu’au moins l’un
d’eux écrit dans le bucket : une copie Envoyer ou dans les deux sens, ou un lecteur cloud qui n’est pas en lecture
seule. Ils écraseraient et supprimeraient les fichiers l’un de l’autre. Cela vaut pour tous les appareils de
l’organisation. Les copies Télécharger et les lecteurs en lecture seule peuvent partager un dossier.

Ajouter ou modifier une telle copie ou un tel lecteur est refusé, avec un message qui liste les copies et lecteurs qui
gênent. Choisissez un autre dossier. Le dossier par défaut d’une nouvelle copie évite un dossier déjà pris : si
`web-01/Exports/` est pris, il devient `web-01/Exports 2/`, puis `web-01/Exports 3/`. Il ne peut pas éviter un lecteur
cloud qui écrit dans tout l’emplacement, ou dans le dossier de l’appareil (`web-01/`) : donnez à un tel lecteur son
propre dossier, ou un accès en lecture seule.

### Sens et suppressions {#direction-and-deletions}

* **Envoyer** : le bucket reçoit ce que l’appareil contient. Un fichier modifié dans le bucket est remplacé par la
  version de l’appareil la prochaine fois que Procy compare l’ensemble du bucket (voir [les copies
  volumineuses](#large-copies)). Les fichiers qui ne se trouvent que dans le bucket restent, sauf s’ils y ont été copiés
  depuis l’appareil puis supprimés sur celui-ci, avec **Répercuter**.
* **Télécharger** : l’appareil reçoit ce que le bucket contient. Même chose, dans l’autre sens.
* **Dans les deux sens** : les modifications d’un côté passent de l’autre, suppressions comprises. C’est une vraie
  synchronisation bidirectionnelle ; elle n’a donc pas de réglage Suppressions.

**Répercuter** ne supprime à la destination que les fichiers que cette copie a copiés et qui ont ensuite été supprimés à
la source. Les fichiers qu’elle n’a jamais copiés, comme ceux qui se trouvaient déjà dans le dossier du bucket, ou que
quelqu’un d’autre y a placés, ne sont jamais supprimés. De même, une copie dans les deux sens ne supprime jamais un
fichier dont elle n’a aucune trace : un fichier trouvé d’un seul côté est copié de l’autre.

### Dans les deux sens : les règles {#both-ways-the-rules}

Procy conserve, pour chaque fichier, l’état sur lequel les deux côtés se sont accordés en dernier. Une exécution compare chaque côté à cet état :

| Appareil | Bucket | Ce qui se passe |
| --- | --- | --- |
| modifié | inchangé | envoyé |
| inchangé | modifié | téléchargé |
| modifié | modifié, avec le même contenu | rien ne bouge |
| modifié | modifié | **Quand les deux côtés ont modifié un fichier** décide |
| nouveau | nouveau, différent | **Quand les deux côtés ont modifié un fichier** décide |
| supprimé | inchangé | supprimé dans le bucket |
| inchangé | supprimé | supprimé sur l’appareil |
| supprimé | modifié | téléchargé : une modification l’emporte sur une suppression |
| modifié | supprimé | envoyé |

Quand les deux côtés ont modifié un fichier :

| Choix | Ce qui se passe |
| --- | --- |
| **Garder les deux** | le fichier de l’appareil garde son nom des deux côtés ; la version du bucket est enregistrée à côté (ci-dessous) |
| **La plus récente l’emporte** | la version modifiée en dernier est conservée des deux côtés ; celle de l’appareil si les heures sont égales |
| **L’appareil l’emporte** | la version de l’appareil est conservée des deux côtés |
| **Le bucket l’emporte** | la version du bucket est conservée des deux côtés |

Avec **Garder les deux**, la version du bucket est enregistrée des deux côtés sous `name (conflict, bucket, 2026-12-25
14.03).ext`. L’heure est l’heure locale de l’appareil ; `, 2`, `, 3` et ainsi de suite sont ajoutés lorsque le nom est
déjà pris.

**La plus récente l’emporte** compare les dates de modification des fichiers : un appareil dont l’horloge est fausse choisit donc le mauvais gagnant.

Seul **Garder les deux** conserve les deux versions. Avec les autres choix, la version perdante disparaît, sauf si le
bucket conserve les fichiers supprimés ou les anciennes versions (voir l’[étape 2](#2-keep-deleted-files-for-a-while)),
ou si l’appareil a une sauvegarde.

### Retenu : une exécution qui supprimerait beaucoup {#held-a-run-that-would-delete-a-lot}

Une exécution s’arrête avant de modifier quoi que ce soit, et la copie affiche **Retenu**, lorsque :

| Raison | Ce que Procy a constaté |
| --- | --- |
| Le dossier source est introuvable | le dossier n’est pas là, alors que des fichiers ont déjà été copiés. Un disque ou un partage est peut-être déconnecté |
| Le dossier source est vide | il est là et vide, et l’exécution supprimerait des fichiers de l’autre côté |
| Le dossier du bucket est vide | il est vide, et l’exécution supprimerait des fichiers sur l’appareil |
| Un nouvel index | l’index de la copie est nouveau ou a été reconstruit (voir [les copies volumineuses](#large-copies)), et l’exécution supprimerait des fichiers |
| Trop de suppressions | l’exécution supprimerait plus que le pourcentage défini des fichiers de la copie |
| Le stockage Procy est plein | la copie envoie vers le [stockage partagé dans le stockage Procy](/docs/remote-access/shared-storage/#the-size-limit-procy-storage), qui dépasse sa limite de taille. Elle reprend d’elle-même dès qu’il y a de la place ; il n’y a pas de **Continuer** |

Un dossier source ou un dossier du bucket vide retient une exécution qui supprimerait des fichiers, quoi que contienne
l’index. La première exécution après un index nouveau ou reconstruit ne supprime jamais rien sans **Continuer**. Une
exécution qui supprime 10 fichiers ou moins n’est jamais retenue pour le pourcentage. Un pourcentage de 0 ou de 100
désactive cette vérification ; les autres retiennent toujours.

Examinez ce qui s’est passé. Si les suppressions sont justes, cliquez sur **Continuer** : l’exécution se poursuit, cette
fois-ci. **Annuler et suspendre** suspend la copie et ne supprime rien. Pour trop de suppressions, augmenter le
pourcentage dans **Modifier** laisse aussi se poursuivre l’exécution suivante.

### La plage horaire quotidienne {#the-daily-window}

Une exécution ne démarre qu’à l’intérieur de la plage. Les fichiers en cours de copie lorsque la plage se ferme sont
terminés ; le reste attend la plage suivante. **Exécuter maintenant** en dehors de la plage l’attend aussi. Sans plage,
la copie s’exécute à tout moment.

### Copies volumineuses {#large-copies}

Les copies sont conçues pour les dossiers contenant de nombreux fichiers et pour des premières copies de plusieurs téraoctets.

* **Rien n’est copié deux fois.** Un fichier ayant la même taille et le même contenu (CRC32C) des deux côtés n’est
  jamais transféré. Si le bucket contient déjà les fichiers, par exemple grâce à `gcloud storage rsync`, la première
  exécution ne fait donc que les comparer.
* **Les envois interrompus reprennent.** Les fichiers de plus de 8 Mio sont envoyés par parties. Après un redémarrage de
  l’appareil ou du client, ou une perte de connexion, l’envoi reprend là où il s’était arrêté, pendant six jours au
  plus.
* **Les fichiers inchangés ne sont pas relus.** L’appareil conserve un index de ce qu’il a copié. Un fichier dont la
  taille et la date de modification n’ont pas changé n’est pas lu.
* **Le bucket n’est pas listé à chaque exécution.** Une copie Envoyer liste le bucket lors de sa première exécution,
  puis une fois par jour, après une exécution qui ne s’est pas terminée proprement, et lorsque le bucket a refusé une
  écriture parce que quelque chose y avait changé. Entre-temps, elle se fie à son index : une exécution sur un million
  de fichiers inchangés n’envoie donc aucune requête à Google. Les copies Télécharger et dans les deux sens listent le
  bucket à chaque exécution.
* **Les fichiers en cours d’écriture attendent.** Un fichier modifié dans les 10 dernières secondes est laissé pour l’exécution suivante.
* **Plusieurs fichiers à la fois.** 8 par défaut ; le réglage `max_parallel` de l’appareil le modifie.
* **Contenu vérifié.** Chaque envoi porte son CRC32C : Google refuse donc un fichier modifié en route. Les
  téléchargements sont écrits dans un fichier temporaire `.procy-….tmp` à côté du fichier, vérifiés, puis renommés à
  leur place. Rien de ce qui a changé entre-temps dans le bucket n’est écrasé : Procy regarde de nouveau lors de
  l’exécution suivante.

L’index se trouve dans le dossier de données de l’appareil, `storage/copies/<copy id>`. S’il est supprimé, l’exécution
suivante compare entièrement les deux côtés. Les fichiers déjà identiques ne sont pas recopiés, et cette exécution ne
supprime rien sans **Continuer**.

L’utilisation de la mémoire n’augmente pas avec le nombre de fichiers. Un appareil 32 bits peut copier jusqu’à environ 10 millions de fichiers dans une copie.

### Ce qui n’est pas copié {#what-isnt-copied}

* **Les liens et fichiers spéciaux** (liens symboliques, jonctions Windows, périphériques, et espaces réservés cloud
  illisibles) sont laissés tels quels. Ils ne sont jamais supprimés, d’un côté comme de l’autre.
* **Les noms que l’autre côté ne peut pas accepter**, comme `a:b.txt` sous Windows, sont ignorés. Ils figurent dans les erreurs de la copie et ne sont jamais renommés.
* **Les liens physiques et les permissions.** Un fichier doté de deux liens physiques est copié deux fois. Les fichiers
  du bucket n’ont ni propriétaire ni permissions ; les fichiers que l’appareil télécharge reçoivent les valeurs par
  défaut du dossier.
* **La date de modification est conservée**, dans le champ `goog-reserved-file-mtime` de l’objet, comme le fait `gcloud storage`.
* **Les dossiers vides** deviennent des objets `folder/` dans le bucket, comme ceux que crée la console Google Cloud.
* **Les fichiers ignorés** et les fichiers temporaires `.procy-*.tmp`.

### Un lecteur partagé comme source {#a-shared-drive-as-the-source}

Une copie peut lire un lecteur partagé [enregistré dans l’onglet Lecteurs de
l’appareil](/docs/remote-access/drives/#save-a-shared-drive). L’appareil reçoit alors le mot de passe du lecteur partagé
pour le lire. Ce mot de passe est scellé pour que seul cet appareil puisse l’ouvrir, gardé uniquement dans la mémoire de
l’appareil, et oublié lorsque la copie est supprimée. L’appareil lit le partage comme le fait le lecteur : signé,
chiffré lorsque le serveur de fichiers le propose, jamais en tant qu’invité.

Si vous ne voulez pas que l’appareil reçoive le mot de passe, faites connecter le partage par le système d’exploitation
de l’appareil, et copiez-le comme un dossier : `\\nas01\exports`, ou `/mnt/exports` sous Linux. Le client Procy doit
pouvoir le lire avec le compte sous lequel il s’exécute. Sous Windows, il s’agit de Local System, qui accède à un
partage avec le compte de l’ordinateur lui-même dans un domaine.

## Lecteurs cloud {#cloud-drives}

{{< hint type=note >}}
Les lecteurs cloud fonctionnent sur les appareils Linux (amd64 et arm64) et Windows. Ils nécessitent le programme
`procy` à côté du client Procy, où les programmes d’installation le placent. Voir [le côté
appareil](/docs/devices/cloud-storage/#cloud-drives).
{{< /hint >}}

Ouvrez l’appareil, puis son onglet **Fichiers → Stockage cloud**, et cliquez sur **Ajouter un lecteur cloud**.

| Réglage | Choix | Par défaut |
| --- | --- | --- |
| **Emplacement de stockage** | un emplacement de stockage, ou le stockage partagé, et un dossier à l’intérieur | — |
| **Comme lettre de lecteur** ou **Dans un dossier vide** | Windows : lettre (`Z:`) ou dossier vide ; Linux : dossier vide (`/mnt/x`) | Windows : lettre libre |
| **Lecture seule** | oui ou non | non |
| **Cache local**, **Au maximum** | la part du disque de l’appareil que le cache peut utiliser, en Gio (1 024 Mio) | 10 Gio |
| **Laisser libre sur le disque** | le cache laisse au moins cet espace libre sur le disque | 1 Gio |
| **Garder les fichiers inutilisés pendant** | les fichiers que personne n’a ouverts depuis cette durée sont retirés du cache | 7 jours |
| **Envoyer après** | le nombre de secondes pendant lesquelles un fichier doit être fermé et inchangé avant d’être envoyé | 5 secondes |
| **Actualiser le contenu des dossiers après** | validité de la liste d’un dossier ; ce que d’autres changent dans le bucket apparaît après | 60 secondes |
| **Pour tous les utilisateurs de l’appareil** | activé : chaque compte de l’appareil voit le lecteur ; désactivé : seul le compte du client Procy | activé |

Un dossier est créé s’il n’existe pas. Sous Windows, sans choix de votre part, le lecteur reçoit la première lettre, en
partant de `Z:` vers le bas, qu’aucun autre lecteur cloud de l’appareil n’utilise. Procy ne peut pas voir quelles
lettres sont prises sur l’appareil : choisissez-en une qui ne l’est pas.

Chaque lecteur indique s’il est monté (ou pourquoi il ne l’est pas), le cache qu’il utilise, les fichiers en attente
d’envoi, les conflits qu’il a enregistrés, et ses dernières erreurs.

### Comment il se comporte {#how-it-behaves}

* **Lecture.** Les fichiers sont lus par morceaux, à mesure que les programmes les demandent, et conservés dans le
  cache. Ouvrir un fichier de 10 Go pour lire sa première page ne lit que cette page.
* **Enregistrement.** Un fichier est d’abord enregistré dans le cache, puis envoyé une fois qu’il est resté fermé et
  inchangé pendant **Envoyer après**. Les programmes n’attendent jamais le réseau.
* **Redémarrages et coupures.** Les fichiers qui ne sont pas encore envoyés restent dans le cache, y compris lorsque
  l’appareil ou le client redémarre, et sont envoyés lorsque le bucket est de nouveau joignable. Les fichiers présents
  dans le cache restent lisibles tant que le bucket est injoignable.
* **Modifié par quelqu’un d’autre.** Si un fichier a été modifié dans le bucket après qu’un programme de l’appareil l’a
  lu, l’enregistrement ne le remplace pas : il va dans une copie à côté, dont le nom contient « conflict ».
* **Dossiers.** Un dossier est un nom par lequel commencent les fichiers qu’il contient, ou un objet `folder/`. Les
  buckets écrits par d’autres programmes s’affichent donc correctement. Renommer un fichier le copie et supprime
  l’ancien. Renommer un dossier renomme chacun de ses fichiers, l’un après l’autre : pendant un moment, les autres
  voient certains fichiers sous chacun des deux noms.
* **Espace.** Le lecteur affiche l’espace libre du disque du cache. Le bucket n’a pas de taille.
* **Qui le voit.** Sous Windows, le lecteur appartient au service du client Procy et tous les comptes le voient, comme
  un lecteur réseau. Sous Linux, **Pour tous les utilisateurs** nécessite `user_allow_other` dans `/etc/fuse.conf`, ou
  un client exécuté en tant que root. Sans cela, seul le compte du client voit le lecteur, et son état l’indique. Les
  fichiers apparaissent comme appartenant au compte du client.

**Supprimer** attend que chaque fichier en attente ait été envoyé, pendant 10 minutes au plus, puis retire le lecteur.
Rien n’est supprimé dans le bucket. Les fichiers qui n’ont pas pu être envoyés d’ici là restent dans le dossier de cache
de l’appareil.

### Pas pour tout {#not-for-everything}

Ne conservez pas ceci sur un lecteur cloud :

* les bases de données, les disques de machines virtuelles et les fichiers de données Outlook (`.pst`) ;
* les fichiers que plusieurs programmes ou ordinateurs écrivent en même temps. Deux lecteurs cloud sur le même bucket ne
  verrouillent pas les fichiers l’un pour l’autre.

Copiez-les plutôt avec la sauvegarde propre au programme.

## La page Tunnels {#the-tunnels-page}

La page **Tunnels** affiche aussi les lecteurs et le stockage cloud :

* Sur la **carte**, chaque appareil montre ses lecteurs connectés, ses lecteurs cloud et ses copies. Chaque emplacement
  de stockage est un nuage à droite, relié par une ligne à chaque appareil qui l’utilise. La ligne s’anime pendant que
  des fichiers sont copiés ou envoyés, et devient rouge et pointillée lorsque quelque chose est à vérifier. Cliquez sur
  un appareil pour voir ses lecteurs et ses copies, avec des boutons pour **Connecter un lecteur** et pour ouvrir
  **Stockage cloud**.
* Dans la **liste**, choisissez **Lecteurs** pour lister les lecteurs connectés (qui les a connectés, depuis quel
  ordinateur), les lecteurs cloud et les copies, par appareil. Chacun renvoie à son onglet. Le [stockage
  partagé](/docs/remote-access/shared-storage/#open-drives) que des personnes ont ouvert sur leur ordinateur est aussi
  listé.

## États et dépannage {#states-and-troubleshooting}

### États d’une copie {#states-of-a-copy}

| État | Signification |
| --- | --- |
| **En attente de l’appareil** | l’appareil n’a pas encore signalé la copie. Il recevra les réglages lorsqu’il sera en ligne |
| **En attente** | jusqu’à la prochaine exécution, ou jusqu’à l’ouverture de la plage horaire |
| **Analyse en cours** | comparaison de l’appareil avec le bucket |
| **Copie en cours** | des fichiers sont transférés ; elle indique combien, et ce qu’il reste |
| **À jour** | la dernière exécution s’est terminée |
| **Retenu** | voir [retenu](#held-a-run-that-would-delete-a-lot) |
| **Suspendue** | quelqu’un l’a suspendue |
| **Erreur** | l’exécution a échoué ; le message indique pourquoi |
| **Rejeté** | l’appareil ne l’a pas acceptée ; voir ci-dessous |

### États d’un lecteur cloud {#states-of-a-cloud-drive}

| État | Signification |
| --- | --- |
| **Monté** | en service ; il indique combien de fichiers attendent d’être envoyés |
| **Montage en cours** | démarrage |
| **Non monté** | le message indique pourquoi |
| **Arrêt en cours** | envoi de ce qui attend avant d’être retiré |

Lorsque l’appareil est hors ligne, les deux affichent son dernier rapport, avec son heure.

### Problèmes courants {#common-problems}

| Message ou symptôme | Que faire |
| --- | --- |
| « Mettez à jour le client Procy sur NAME vers la version 0.44.0 ou plus récente pour utiliser le stockage cloud. » | [Mettez à jour le client](/docs/devices/client-pairing/#updating-clients). Les clients plus anciens continuent de fonctionner ; ils n’ont simplement pas le stockage cloud |
| Rejeté : « Non autorisé par la configuration de cet appareil » | absent de `allowed_paths` ou de `allowed_buckets`, un dossier protégé, ou la réception de fichiers est désactivée. Voir [le côté appareil](/docs/devices/cloud-storage/#what-the-device-refuses) |
| L’enregistrement indique qu’une autre copie ou un autre lecteur cloud utilise le même dossier | une autre copie ou un autre lecteur de l’emplacement utilise le même dossier, ou un dossier à l’intérieur ou autour de celui-ci, et l’un d’eux écrit. Voir [un dossier, un seul rédacteur](#one-folder-one-writer) |
| Copie de lecteur partagé arrêtée : mauvais mot de passe | elle attend un nouveau mot de passe enregistré, une copie modifiée, ou **Exécuter maintenant** |
| « Le stockage cloud est désactivé dans la configuration de NAME » | `[storage] enabled = false` dans son `rport.conf`, ou une erreur à cet endroit |
| Rejeté : non pris en charge | un lecteur cloud sur un appareil qui ne peut pas en avoir : ni Linux ni Windows, ou pas de `procy` utilisable près du client |
| Rejeté par le serveur | l’emplacement ou le partage n’existe plus, le coffre-fort est verrouillé, ou la clé ne crée pas de jeton. Le message dit lequel |
| « Le bucket n’a pas encore l’étiquette de votre organisation » | compte Google de Procy : exécutez la commande d’étiquette du site web, puis enregistrez |
| L’enregistrement indique que l’emplacement de stockage est en ajout seul | seuls les sauvegardes, les copies Envoyer avec **Conserver**, les copies Télécharger et les lecteurs en lecture seule peuvent l’utiliser. Voir [les emplacements en ajout seul](#add-only-locations) |
| 403 ou « permission denied » de Google | le compte n’a pas le rôle sur le bucket. **Vérifier l’accès** montre ce qui fonctionne |
| Ne peut pas écrire | seules les copies Télécharger et les lecteurs en lecture seule marchent. Donnez `roles/storage.objectUser`, pas `objectViewer` |
| Retenu : le dossier est introuvable ou vide | reconnectez le disque ou le partage. **Continuer** seulement s’il est vraiment vide désormais |
| Certains fichiers sont listés comme erreurs | des noms que l’autre côté refuse, ou des fichiers verrouillés. Les autres fichiers sont tout de même copiés |
| Le lecteur n’est visible que du compte du client (Linux) | ajoutez `user_allow_other` à `/etc/fuse.conf` |

Le journal de l’appareil donne les détails : voir [journaux](/docs/devices/cloud-storage/#logs).

## Coûts {#costs}

Google vous facture le bucket : le stockage, les opérations (chaque listage, lecture et écriture est une requête), et
les données qui quittent le réseau de Google ou traversent des régions. L’envoi vers Google n’entraîne aucun frais de
transfert ; le téléchargement vers un appareil, si. La suppression réversible et les anciennes versions sont facturées
comme données stockées tant qu’elles sont conservées. Voir les [tarifs de
Google](https://cloud.google.com/storage/pricing).

Procy ne transporte aucune de ces données : le stockage cloud ne coûte donc rien côté Procy et n’est pas compté dans votre [transfert](/docs/hosted/billing-and-usage/).

Les copies limitent le nombre de requêtes à Google : une copie Envoyer liste le bucket une fois par jour, pas à chaque
exécution, et les fichiers inchangés n’entraînent aucune requête. Une copie Télécharger ou dans les deux sens liste son
dossier du bucket à chaque exécution, à raison d’une requête par tranche de 1 000 fichiers : choisissez donc un
**Intervalle de vérification** plus long pour les grandes copies dans les deux sens.

## Sécurité et confidentialité {#security-and-privacy}

* **Le contenu des fichiers passe directement entre votre appareil et votre bucket Google Cloud Storage ; les serveurs
  Procy ne le reçoivent jamais.** Il est chiffré par HTTPS en chemin.
* **La clé du compte de service** est conservée chiffrée dans le coffre-fort de l’organisation et n’est plus jamais
  affichée. Elle ne va jamais sur un appareil. Le serveur l’utilise pour créer des jetons valables une heure, que Google
  limite au bucket et au dossier de l’emplacement : en lecture seule pour les copies Télécharger et les lecteurs en
  lecture seule.
* **Le compte Google de Procy** n’a besoin d’aucune clé. Il n’utilise que les buckets qui portent l’étiquette de votre
  organisation, et le serveur limite ses jetons au bucket et au dossier de l’emplacement, comme avec une clé.
* **Les emplacements en ajout seul** donnent aux appareils des jetons qui peuvent ajouter et lire des fichiers, jamais en
  modifier ni en supprimer un, et seulement dans le dossier de leur propre élément.
* **L’emplacement de stockage est la frontière de sécurité.** Un appareil ayant une copie ou un lecteur cloud quelconque
  sur un emplacement peut lire et écrire tout ce qui se trouve sous le dossier de l’emplacement, pas seulement le
  dossier de sa propre copie ou de son propre lecteur (en lecture seule, s’il n’y a que des copies Télécharger et des
  lecteurs en lecture seule). Utilisez un emplacement par site ou par dossier pour séparer les sites.
* **L’accès propre de l’appareil** prête l’identité Google de l’appareil aux administrateurs de l’organisation, pour
  tout bucket que le compte de l’appareil peut atteindre. Limitez-le avec `allowed_buckets` sur l’appareil.
* **Des secrets pour un seul appareil.** Les jetons et les mots de passe des partages sont scellés avec une clé que seul
  l’appareil possède (`storage.key` dans son dossier de données). Les serveurs Procy qui les transmettent ne peuvent pas
  les ouvrir. L’appareil ne les garde qu’en mémoire.
* **L’appareil décide aussi.** `[storage] enabled = false` dans son `rport.conf` désactive le stockage cloud (il est
  désactivé par défaut lorsque les commandes à distance le sont), et `allowed_paths` et `allowed_buckets` limitent ce
  que le site web peut configurer. Les dossiers système et les dossiers propres au client sont toujours protégés en
  écriture. Voir [le côté appareil](/docs/devices/cloud-storage/).
* **Qui peut faire quoi.** Tous ceux qui peuvent voir un appareil voient ses copies et ses lecteurs cloud. Seuls les
  administrateurs les ajoutent, les modifient, les exécutent et les suppriment. Seuls les administrateurs ayant
  l’autorisation `vault` gèrent les emplacements de stockage. Voir
  [autorisations](/docs/hosted/permissions-model/#cloud-storage).
* **Le journal d’audit** contient chaque modification des emplacements, des copies et des lecteurs, et chaque **Exécuter
  maintenant**, **Pause**, **Reprendre** et **Continuer**. Il ne contient jamais de clé, de jeton ni de mot de passe.

Comme avec les commandes et les scripts, un administrateur peut déjà tout exécuter sur un appareil. Le stockage cloud
n’y change rien. Désactivez-le sur les appareils qui ne doivent jamais copier de fichiers vers l’extérieur.

## Par l’API {#through-the-api}

L’API offre tout ce que fait le site web. Voir la [référence de l’API](/docs/api/) (*Cloud Storage*) :

| Point de terminaison | Ce qu’il fait |
| --- | --- |
| `GET`, `POST /storage/locations` ; `GET`, `PUT`, `DELETE /storage/locations/{id}` | emplacements de stockage |
| `POST /storage/locations/{id}/check` | vérifier l’accès d’un emplacement |
| `/backups` | [sauvegardes](/docs/devices/backups/#through-the-api) |
| `GET /storage` | chaque copie et chaque lecteur cloud que vous pouvez voir, avec son état |
| `GET /clients/{id}/storage` | les copies et lecteurs cloud d’un appareil, et s’il les prend en charge |
| `GET`, `POST /clients/{id}/storage/copies` ; `GET`, `PUT`, `DELETE …/copies/{copy_id}` | copies |
| `POST …/copies/{copy_id}/run`, `/pause`, `/resume`, `/continue` | Exécuter maintenant, Pause, Reprendre, Continuer |
| `GET`, `POST /clients/{id}/storage/drives` ; `GET`, `PUT`, `DELETE …/drives/{drive_id}` | lecteurs cloud |

Une copie ou un lecteur cloud dans le [stockage partagé](/docs/remote-access/shared-storage/#through-the-api) a l’identifiant d’emplacement
`shared`. `GET /storage/locations` ne le liste pas.

```shell
curl -s -u 'you@example.com:<api-token>' -X POST \
  https://procy.sh/api/v1/clients/<client-id>/storage/copies/<copy-id>/run
```

## En ligne de commande {#from-the-command-line}

[`procy`](/docs/api-and-cli/cli/#procy-storage) 1.15.0 ou ultérieur :

```shell
procy storage locations          # les emplacements de stockage, et comment les appareils y accèdent
procy storage list               # chaque copie et chaque lecteur cloud, avec son état
procy storage list file-server   # ceux d'un seul appareil
procy storage run COPY           # démarrer une copie maintenant
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # laisser continuer une copie retenue
```

## Serveurs auto-hébergés {#self-hosted-servers}

Le stockage cloud est activé par défaut. Le serveur a besoin d’un accès HTTPS sortant vers Google pour les emplacements
avec une clé. Voir [stockage cloud](/docs/self-hosting/fine-tuning-the-server/#cloud-storage) dans les paramètres du
serveur.

Si vous désactivez le stockage cloud sur le serveur, ou revenez à un serveur antérieur à la 0.44, les appareils en 0.44
qui s’y connectent arrêtent toutes leurs copies et tous leurs lecteurs cloud, y compris ceux qui utilisent l’accès
propre de l’appareil. Rien n’est supprimé : les index des copies et les caches des lecteurs restent sur les appareils,
pour le moment où il sera réactivé.
