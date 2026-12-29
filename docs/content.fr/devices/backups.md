---
title: "Sauvegardes"
weight: 28
slug: backups
source_hash: b6bbd8e75295c19c91f6e26fe42422209d664dcb503723a1f6e1e8e314cda001
---
{{< toc >}}

{{< hint type=note >}}
**Bêta.** Les sauvegardes nécessitent la version 0.50.0 ou ultérieure du client Procy sur l’appareil, et du serveur Procy
si vous l’hébergez vous-même.
{{< /hint >}}

Beaucoup d’appareils font déjà des sauvegardes : par exemple, un programme de l’appareil en écrit une dans un dossier
chaque nuit. Les **Sauvegardes** de Procy copient la plus récente de ces sauvegardes vers un bucket de votre propre
Google Cloud Storage, selon une planification. Par défaut, Procy garde une sauvegarde par semaine, supprime les plus
anciennes, et envoie un e-mail aux administrateurs quand les sauvegardes n’arrivent plus.

Procy copie les sauvegardes. Il ne les fait pas : l’appareil, ou un programme sur celui-ci, doit toujours les écrire
dans le dossier.

Les sauvegardes reposent sur le [stockage cloud](/docs/remote-access/cloud-storage/). Le contenu des fichiers va
directement de l’appareil à Google ; les serveurs Procy ne le reçoivent jamais. Google vous facture le bucket.

## Copies et sauvegardes {#copies-and-backups}

| | Copie | Sauvegarde |
| --- | --- | --- |
| Ce qu’elle copie | tout un dossier, synchronisé avec le bucket | seulement la sauvegarde la plus récente d’un dossier, une fois terminée |
| Quand | toutes les quelques minutes, ou dans une plage horaire quotidienne | quand une [planification](#when-it-runs) l’indique, ou avec **Exécuter maintenant** |
| Ce que l’appareil peut faire dans le bucket | ajouter, modifier, supprimer des fichiers, sauf en ajout seul | seulement ajouter et lire des fichiers |
| Anciens fichiers | conservés, ou supprimés avec **Répercuter** | Procy en garde une par semaine, ou les quelques plus récentes, et supprime le reste |
| Alertes | aucune | un e-mail quand aucune sauvegarde n’est arrivée à temps |

## Noms {#names}

| Nom | Ce que c’est |
| --- | --- |
| **Sauvegarde** | le réglage : quel appareil et quel dossier, quel emplacement de stockage, ce qui est conservé et quand elle s’exécute |
| **Une sauvegarde faite par l’appareil** | un dossier ou un fichier dans le dossier de l’appareil, comme `nightly_2026-12-28`. Procy le copie en entier |
| **Emplacement de stockage en ajout seul** | un [emplacement de stockage](/docs/remote-access/cloud-storage/#names) où les appareils peuvent ajouter et lire des fichiers, mais jamais en modifier ni en supprimer un |

## Configurer {#set-it-up}

Il vous faut un projet Google Cloud avec la facturation, et la commande [`gcloud`](https://cloud.google.com/sdk/docs/install).
Les exemples utilisent le projet `example-project` et le bucket `example-backups`.

### 1. Créer le bucket {#1-create-the-bucket}

```shell
gcloud storage buckets create gs://example-backups --project=example-project \
  --location=europe-west1 --uniform-bucket-level-access --public-access-prevention
```

Utilisez un bucket réservé aux sauvegardes. Choisissez une région proche de vos appareils.

### 2. Conserver les fichiers supprimés pendant 7 jours {#2-keep-deleted-files-for-7-days}

Activez la **suppression réversible** pour 7 jours, afin qu’une sauvegarde supprimée par Procy puisse encore être
récupérée pendant une semaine :

```shell
gcloud storage buckets update gs://example-backups --soft-delete-duration=7d
```

Google l’active pour 7 jours sur les nouveaux buckets, sauf si votre organisation a changé ce réglage. **Vérifier
l’accès**, sur le site web, indique pendant combien de temps les fichiers supprimés peuvent être récupérés. Les fichiers
supprimés de façon réversible sont facturés comme des données stockées tant qu’ils sont conservés.

### 3. Donner l’accès à Procy {#3-give-procy-access}

Un administrateur ayant l’autorisation `vault` ajoute l’emplacement de stockage sous **Paramètres → Stockage cloud →
Ajouter l’emplacement**. Les sauvegardes ont besoin d’un emplacement où **Les appareils peuvent seulement ajouter des
fichiers** est activé. Pour **Accès**, choisissez l’une de ces options :

* **Le compte Google de Procy** : aucune clé à garder. Vous donnez au propre compte Google de Procy l’accès à votre
  bucket (voir [l’accès sans clé](#access-without-a-key)). Le site web ne propose ce choix que si le serveur l’offre.
* **Clé de compte de service** : comme pour les copies, voir [donner l’accès](/docs/remote-access/cloud-storage/#3-give-access).
  Le compte de la clé a besoin de `roles/storage.objectUser` sur le bucket. Procy s’en sert pour supprimer les anciennes
  sauvegardes.

**Accès propre de l’appareil** ne peut pas servir aux sauvegardes, car Procy ne peut pas limiter ce que l’appareil en
fait.

Cochez ensuite **Les appareils peuvent seulement ajouter des fichiers** et enregistrez. Procy vérifie l’accès et montre
ce qui a fonctionné (voir [les emplacements en ajout seul](#add-only-locations)).

### 4. Ajouter la sauvegarde {#4-add-the-backup}

Ouvrez **Sauvegardes** dans le menu et cliquez sur **Ajouter une sauvegarde**. Vous pouvez aussi cliquer sur **Ajouter
une sauvegarde** dans l’onglet **Fichiers → Stockage cloud** d’un appareil.

| Réglage | Ce que c’est | Par défaut |
| --- | --- | --- |
| **Nom** | par exemple « Sauvegardes nocturnes » | aucun |
| **Appareil** | l’appareil qui fait les sauvegardes. Il ne peut pas changer ensuite | aucun |
| **Dossier** | là où l’appareil enregistre ses sauvegardes, comme `D:\Backups` ou `/srv/backups` | aucun |
| **Quelles entrées sont des sauvegardes** | un motif ; voir [quelles entrées sont des sauvegardes](#which-entries-are-backups) | `*` |
| **Emplacement de stockage** | un emplacement en ajout seul | aucun |
| **Dossier dans l’emplacement** | là où vont les sauvegardes dans le bucket | `<nom de l’appareil>/<nom de la sauvegarde>/` |
| **Ce qui est conservé** | **Une par semaine, sur les dernières** N **semaines**, **En plus les dernières** N **sauvegardes** | une par semaine, 4 semaines |
| **Quand elle s’exécute** | **Ces jours-là**, **Tous les jours**, **Cron** ou **Uniquement « Exécuter maintenant »** | dimanche à 03:00, votre fuseau horaire |
| **Envoyer un e-mail aux administrateurs si aucune sauvegarde n’est arrivée depuis** | des heures ; 0 désactive les alertes | 192 heures |
| **Terminée après aucun changement pendant** (sous **Avancé**) | voir [quand une sauvegarde est terminée](#when-a-backup-is-finished) | 10 minutes |
| **Limite de débit** (sous **Avancé**) | Mbit/s | aucune limite |
| **Ignorer les fichiers nommés** (sous **Avancé**) | un motif par ligne ; `*` remplace n’importe quels caractères | aucun |

Pour **Quand elle s’exécute**, choisissez aussi **À** et **Fuseau horaire**.

Le formulaire enregistre la sauvegarde et, sauf si vous avez choisi **Uniquement « Exécuter maintenant »**, une
[planification](/docs/automation/schedules/) de type **Sauvegarde** qui l’exécute.

### 5. La première exécution {#5-the-first-run}

Cliquez sur **Exécuter maintenant** dans le menu de la sauvegarde, ou attendez la planification. La page de la sauvegarde
montre l’exécution : **En attente de démarrage**, **En cours**, **Vérification du bucket**, puis **Sauvegardée**. Sous
**Sauvegardes copiées**, vous voyez la sauvegarde arrivée, avec sa taille et la façon dont elle est conservée.

## Accès sans clé {#access-without-a-key}

Avec **Le compte Google de Procy**, Procy ne garde aucune clé à vous. Le site web affiche l’e-mail du compte et les
commandes à exécuter, avec votre bucket et votre organisation déjà remplis. Exécutez-les dans Google Cloud Shell, ou là
où `gcloud` est connecté à votre projet :

```shell
# 1. Access to its files and labels
gcloud storage buckets add-iam-policy-binding gs://example-backups \
  --member=serviceAccount:<Procy's account> --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-backups \
  --member=serviceAccount:<Procy's account> --role=roles/storage.legacyBucketReader

# 2. The label of your organization
gcloud storage buckets update gs://example-backups --update-labels=procy-organization=<organization id>
```

* **Storage Object Admin** permet à Procy de lister les fichiers, de donner aux appareils l’accès pour ajouter des
  fichiers, et de supprimer les anciennes sauvegardes.
* **Storage Legacy Bucket Reader** permet à Procy de lire les étiquettes du bucket et son réglage de suppression
  réversible.
* **L’étiquette** `procy-organization=<organization id>` indique que le bucket appartient à votre organisation. Le
  compte de Procy est le même pour toutes les organisations. Sans l’étiquette, quiconque connaît le nom de votre bucket
  pourrait essayer de l’utiliser via Procy. Procy lit l’étiquette avant d’ajouter l’emplacement, et de nouveau avant de
  donner un nouvel accès à un appareil. Si l’étiquette manque ou nomme une autre organisation, Procy n’utilise pas le
  bucket.

Donnez les rôles sur le bucket, pas sur le projet, afin que le compte de Procy n’atteigne que ce bucket. Pour retirer
l’accès de Procy, supprimez les deux attributions de rôle.

## Emplacements en ajout seul {#add-only-locations}

Dans un emplacement avec **Les appareils peuvent seulement ajouter des fichiers**, les appareils reçoivent un accès qui
peut ajouter des fichiers et les lire, mais jamais en modifier ni en supprimer un. Ainsi, un appareil compromis, ou un
programme qui s’y dérègle, ne peut ni supprimer ni écraser les sauvegardes déjà présentes dans le bucket.

Les anciennes sauvegardes sont supprimées par le serveur Procy, avec l’accès propre de l’emplacement, jamais par un
appareil. L’accès du serveur n’est jamais envoyé à un appareil.

Chaque sauvegarde, copie ou lecteur cloud d’un emplacement en ajout seul n’a accès qu’à son propre dossier. Plusieurs
appareils peuvent donc partager un emplacement, et aucun ne peut lire les sauvegardes d’un autre appareil ni y ajouter
quoi que ce soit. Un élément dont le dossier est vide (le haut de l’emplacement) atteint tout de même tout l’emplacement
: donnez à chacun son propre dossier.

Un emplacement en ajout seul a besoin de son propre dossier dans le bucket. Un autre emplacement de stockage de
l’organisation dans le même bucket ne peut pas avoir le même dossier, un dossier à l’intérieur ou un dossier autour,
qu’il soit en ajout seul ou non. Le stockage partagé ne peut pas être dans un emplacement en ajout seul.

Sur un emplacement en ajout seul, **Vérifier l’accès** vérifie, en plus de la lecture et de l’écriture :

* **Les appareils ne peuvent pas supprimer de fichiers, comme prévu** : Procy a essayé de supprimer son fichier de test
  avec l’accès d’un appareil, et Google a refusé. C’est le bon résultat.
* **Procy peut supprimer les anciennes sauvegardes** : l’accès propre de l’emplacement peut supprimer. Sinon, les
  anciennes sauvegardes restent dans le bucket.
* **Le bucket a l’étiquette de cette organisation** (seulement avec le compte Google de Procy).

En plus des sauvegardes, un emplacement en ajout seul n’accepte que les copies Envoyer avec **Conserver**, les copies
Télécharger et les lecteurs cloud en lecture seule.

## Quelles entrées sont des sauvegardes {#which-entries-are-backups}

**Quelles entrées sont des sauvegardes** est un motif pour les entrées de **Dossier**. Chaque dossier ou fichier qui
correspond est une sauvegarde. Chaque exécution copie seulement la plus récente, une fois terminée. Les plus anciennes ne
sont jamais copiées.

* `*` prend toutes les entrées du dossier. Cela convient à un programme qui écrit chaque sauvegarde dans un fichier ou
  un dossier à part, comme `D:\Backups\2026-12-28.zip`.
* `*/nightly_*` prend les entrées dont le nom commence par `nightly_`, un dossier plus bas. Avec le dossier
  `/srv/backups`, ce sont `/srv/backups/web/nightly_2026-12-28` et `/srv/backups/mail/nightly_2026-12-28`, mais pas
  `/srv/backups/web/weekly_2026-12-27`.

Un motif a jusqu’à 4 parties, séparées par `/`. Dans chaque partie, `*` remplace n’importe quels caractères et `?` un
seul caractère. Les liens ne sont jamais pris, et les fichiers de **Ignorer les fichiers nommés** sont laissés de côté.
Le formulaire montre un exemple de chemin sous le champ.

Pour trouver la sauvegarde la plus récente, l’appareil regarde les dates de modification de ses fichiers. Un fichier
daté de plus de 5 minutes dans le futur n’est pas pris en compte, car sa date vient d’une horloge fausse. Si toutes les
sauvegardes sont datées dans le futur, l’exécution échoue avec un message sur l’horloge de l’appareil.

## Quand une sauvegarde est terminée {#when-a-backup-is-finished}

Une sauvegarde est terminée quand rien n’y a changé pendant **Terminée après aucun changement pendant**, 10 minutes par
défaut : aucun fichier n’a été ajouté, retiré, ni n’a changé de taille ou de date. Une sauvegarde encore en cours
d’écriture attend jusque-là. Si vos sauvegardes sont longues et marquent des pauses pendant leur écriture, choisissez
une durée plus longue.

Si une sauvegarde change pendant son envoi, l’exécution échoue, et l’exécution suivante réessaie.

Après l’envoi, le serveur Procy liste lui-même les fichiers de la sauvegarde dans le bucket, et compare leur nombre et
leur taille avec ce que l’appareil a envoyé. La sauvegarde ne compte comme complète que s’ils correspondent. Si Procy ne
peut pas vérifier pour une raison passagère, comme une erreur chez Google, il réessaie toutes les 2 minutes, pendant 24
heures au plus. Une vraie différence fait échouer l’exécution tout de suite.

## Quand elle s’exécute {#when-it-runs}

Une sauvegarde ne s’exécute que lorsqu’une planification de type **Sauvegarde** l’indique, ou quand quelqu’un clique
sur **Exécuter maintenant**. Elle ne s’exécute jamais d’elle-même.

Dans le formulaire, **Quand elle s’exécute** propose :

* **Ces jours-là** : à une heure donnée, les jours que vous choisissez, par exemple le mardi, le jeudi et le samedi à
  04:30.
* **Tous les jours** : à une heure donnée, chaque jour.
* **Cron** : une [expression cron](/docs/automation/schedules/#cron-expressions).
* **Uniquement « Exécuter maintenant »** : aucune planification.

**Fuseau horaire** est par défaut votre propre fuseau horaire, ou l’heure du serveur. Les heures suivent l’heure d’été
de ce fuseau. Faites exécuter la sauvegarde au moins une heure après le moment où l’appareil finit habituellement sa
sauvegarde.

Vous pouvez aussi créer la planification sur la page **Planifications** : **Nouvelle planification**, puis
**Sauvegarde** sous **Quoi exécuter**. Vous y écrivez le fuseau horaire dans l’expression cron, comme
`CRON_TZ=America/Chicago 30 4 * * 2,4,6` (voir [fuseaux horaires](/docs/automation/schedules/#time-zones)). Une
planification peut exécuter une seule sauvegarde, ou la sauvegarde d’un profil d’appareils sur tous les appareils du
profil. Chaque exécution figure dans l’historique des exécutions de la planification.

Si l’exécution précédente est encore en cours quand la planification se déclenche de nouveau, cette exécution de la
planification est sautée. L’exécution sautée compte comme un échec dès que l’exécution en cours a été demandée depuis
plus longtemps que la durée de **Envoyer un e-mail aux administrateurs si aucune sauvegarde n’est arrivée depuis**, ou
24 heures quand les alertes sont désactivées.

## Appareils hors ligne et envois interrompus {#offline-devices-and-interrupted-uploads}

* **L’appareil est hors ligne** au moment prévu : l’exécution démarre quand l’appareil se connecte. La sauvegarde
  affiche **En attente de l’appareil**.
* **La connexion se coupe** pendant l’envoi, ou l’appareil ou le client redémarre : les gros fichiers reprennent là où
  ils s’étaient arrêtés. Procy réessaie toutes les 5 minutes jusqu’à ce que la sauvegarde soit complète.
* **Rien de nouveau** : si la sauvegarde la plus récente a déjà été copiée par une exécution précédente, l’exécution se
  termine avec **Rien de nouveau**.
* **Un fichier dans le bucket avec un autre contenu** : si un fichier de la sauvegarde se trouve déjà dans le bucket
  avec un contenu différent, l’exécution échoue. Procy ne le remplace jamais.

## Ce qui est conservé {#what-is-kept}

**Ce qui est conservé** décide quelles sauvegardes complètes restent dans le bucket. Procy se fie à l’heure où chaque
sauvegarde est arrivée complète dans le bucket, pas aux dates sur l’appareil : cette heure décide quelle sauvegarde est
la plus récente, et à quelle semaine elle appartient.

* **Une par semaine, sur les dernières** tant de **semaines** : la sauvegarde la plus récente de chaque semaine, pour ce
  nombre de semaines les plus récentes qui ont une sauvegarde, semaine en cours comprise. Les semaines commencent le
  lundi, en UTC. Par défaut, une par semaine, sur les 4 dernières semaines.
* **En plus les dernières** tant de **sauvegardes** : les plus récentes, quelle que soit leur semaine. Avec 0 semaine,
  mettez ici 1 ou plus.

Une sauvegarde peut compter pour les deux. La sauvegarde la plus récente est toujours conservée. Si la planification
s’exécute plus d’une fois par semaine, la sauvegarde la plus récente remplace l’ancienne de la même semaine une fois
complète.

Procy supprime le reste juste après qu’une nouvelle sauvegarde est complète, et seulement à ce moment-là. Ainsi, quand
les sauvegardes n’arrivent plus, rien n’est supprimé.

* **Seulement ce que Procy a copié.** Procy ne supprime que les sauvegardes qu’il a copiées lui-même, dans le dossier
  propre à la sauvegarde. Les autres fichiers du bucket ne sont jamais touchés.
* **Supprimer une sauvegarde, ou changer son emplacement ou son dossier,** ne supprime rien dans le bucket.
* **Une suppression qui échoue** est réessayée. Chaque suppression figure dans le journal d’audit.

### Plus petite que d’habitude {#smaller-than-usual}

Si la sauvegarde la plus récente fait moins de la moitié de la plus grande sauvegarde conservée depuis la dernière
acceptée, la sauvegarde affiche **Plus petite que d’habitude**, et les administrateurs reçoivent un e-mail. Une
sauvegarde qui rétrécit un peu à chaque exécution est donc repérée aussi. Procy garde la nouvelle sauvegarde, mais ne
supprime rien jusqu’à ce qu’une sauvegarde de taille habituelle arrive.

Vérifiez que l’appareil l’a bien faite, par exemple que rien ne manquait. Si elle est correcte, cliquez sur
**Accepter** sur la page de la sauvegarde : Procy conserve et supprime alors les sauvegardes comme d’habitude.

## Alertes {#alerts}

Les e-mails vont aux administrateurs de l’organisation, dans leur langue, une fois à chaque fois :

* **En retard** : aucune sauvegarde complète n’est arrivée pendant **Envoyer un e-mail aux administrateurs si aucune
  sauvegarde n’est arrivée depuis**. Le délai est compté depuis la dernière sauvegarde complète ou, avant la première,
  depuis l’ajout ou la reprise de la sauvegarde.
* **Plus petite que d’habitude** : voir [ci-dessus](#smaller-than-usual).
* **Les sauvegardes reviennent** : des sauvegardes complètes arrivent de nouveau après un retard.

Le formulaire suggère le plus long intervalle entre deux exécutions de la planification, plus un jour : 192 heures pour
une planification hebdomadaire. Une sauvegarde en pause n’envoie aucun e-mail.

## Restaurer une sauvegarde {#restore-a-backup}

Procy ne restaure pas les sauvegardes. Téléchargez une sauvegarde depuis le bucket avec `gcloud`, ou dans la console
Google Cloud.

Sur la page de la sauvegarde, **Sauvegardes copiées** liste chaque sauvegarde et son nom. Dans le bucket, elle se trouve
dans le dossier de l’emplacement, puis le dossier de la sauvegarde, puis sous son nom :

```shell
gcloud storage ls gs://example-backups/web-01/Nightly/
gcloud storage cp --recursive gs://example-backups/web-01/Nightly/nightly_2026-12-28 ./restore/
```

Une sauvegarde que Procy a supprimée au cours des 7 derniers jours peut être récupérée grâce à la suppression
réversible :

```shell
gcloud storage ls --soft-deleted gs://example-backups/web-01/Nightly/**
gcloud storage restore gs://example-backups/web-01/Nightly/nightly_2026-12-14/** --async
```

{{< hint type=important >}}
**Testez une restauration.** Une sauvegarde ne vaut que ce que vaut sa restauration. De temps en temps, téléchargez une
sauvegarde sur une autre machine et vérifiez que le programme qui l’a faite peut la lire.
{{< /hint >}}

## États {#states}

| État | Signification |
| --- | --- |
| **À jour** | la dernière sauvegarde est arrivée |
| **En cours** | recherche de la sauvegarde la plus récente et envoi |
| **En attente de l’appareil** | l’exécution démarre quand l’appareil est en ligne |
| **En retard** | aucune sauvegarde complète n’est arrivée à temps. L’appareil fait-il encore des sauvegardes dans le dossier ? |
| **Erreur** | la dernière exécution a échoué ; le message dit pourquoi |
| **Plus petite que d’habitude** | voir [plus petite que d’habitude](#smaller-than-usual) |
| **En pause** | les planifications l’ignorent et aucune alerte n’est envoyée jusqu’à sa reprise |
| **Mise à jour du client requise** | le client Procy de l’appareil est antérieur à la 0.50.0 |
| **Jamais exécutée** | aucune sauvegarde n’est encore arrivée |

Le menu de la sauvegarde contient **Exécuter maintenant**, **Pause** et **Reprendre**, **Modifier** et **Supprimer**.
**Supprimer** arrête la copie. Les sauvegardes déjà copiées restent dans le bucket. Une sauvegarde qu’exécute une
planification ne peut pas être supprimée tant que la planification n’est pas supprimée ou modifiée.

**Exécuter maintenant** n’est pas possible tant que la sauvegarde est en pause. **Pause** termine une exécution en
cours, comme un échec.

## Sauvegardes dans les profils d’appareils {#backups-in-device-profiles}

Un [profil d’appareils](/docs/devices/device-profiles/#backups) peut donner une sauvegarde à chacun de ses appareils.
Ajoutez ensuite pour lui une planification de type **Sauvegarde** sur la page **Planifications** : elle s’exécute sur
tous les appareils du profil.

## Dépannage {#troubleshooting}

| Message ou symptôme | Que faire |
| --- | --- |
| « Le bucket n’a pas encore l’étiquette de votre organisation » (`bucket_not_marked`) | exécutez la commande d’étiquette du site web, puis enregistrez |
| La sauvegarde de l’appareil indique que le bucket n’est pas marqué comme celui de cette organisation | l’étiquette a été retirée après coup. Remettez-la |
| « Ce serveur ne propose pas le compte Google de Procy pour les emplacements de stockage. » | utilisez une clé de compte de service, ou voir [les réglages du serveur](/docs/self-hosting/fine-tuning-the-server/#locations-without-a-key) |
| Aucun emplacement à choisir | il faut un emplacement avec **Les appareils peuvent seulement ajouter des fichiers** activé. Activez-le, ou ajoutez-en un |
| « … is in the bucket with other content; it isn't replaced » | ce fichier est déjà dans le dossier. Choisissez un autre **Dossier dans l’emplacement** |
| « nothing in … matches … » | aucune entrée ne correspond à **Quelles entrées sont des sauvegardes**. Comparez dossier et motif à l’exemple du formulaire |
| « every set is dated in the future … » | l’horloge de l’appareil, ou les dates des fichiers de la sauvegarde, sont fausses. Remettez l’horloge à l’heure |
| « the newest set, …, has no files » | l’entrée la plus récente est un dossier vide. Vérifiez que les sauvegardes de l’appareil fonctionnent |
| **Mise à jour du client requise** | [mettez à jour le client](/docs/devices/client-pairing/#updating-clients) vers la 0.50.0 ou plus récente. D’ici là, la sauvegarde est enregistrée mais ne s’exécute pas |
| **En retard** | vérifiez que l’appareil écrit toujours des sauvegardes dans le dossier, et que la planification s’exécute |
| **Plus petite que d’habitude** | vérifiez la sauvegarde la plus récente, puis cliquez sur **Accepter**, ou attendez une sauvegarde de taille habituelle |
| « Procy ne peut pas supprimer de fichiers : les anciennes sauvegardes resteront » | compte de Procy : Storage Object Admin ; clé : Storage Object User |
| Rejeté : « Non autorisé par la configuration de cet appareil » | le dossier ou le bucket n’est pas autorisé dans les [réglages `[storage]`](/docs/devices/cloud-storage/#what-the-device-refuses) de l’appareil |

Le journal de l’appareil donne les détails : voir [journaux](/docs/devices/cloud-storage/#logs).

## Qui peut faire quoi {#who-may}

Tous ceux qui peuvent voir un appareil voient ses sauvegardes. Seuls les administrateurs les ajoutent, les modifient,
les exécutent, les mettent en pause, les acceptent et les suppriment, et créent des planifications de type
**Sauvegarde**. Voir [autorisations](/docs/hosted/permissions-model/#cloud-storage).

## Par l’API {#through-the-api}

Voir la [référence de l’API](/docs/api/) (*Cloud Storage*) :

| Point de terminaison | Ce qu’il fait |
| --- | --- |
| `GET`, `POST /backups` ; `GET`, `PUT`, `DELETE /backups/{id}` | sauvegardes |
| `POST /backups/{id}/run`, `/pause`, `/resume`, `/accept` | Exécuter maintenant, Pause, Reprendre, Accepter |
| `GET /backups/{id}/runs` | les 100 dernières exécutions, la plus récente d’abord |
| `GET /backups/{id}/sets` | les sauvegardes que Procy a copiées, la plus récente d’abord |
| `POST /schedules` avec `"type": "backup"` | une planification qui exécute une sauvegarde |

```shell
curl -s -u 'you@example.com:<api-token>' -X POST https://procy.sh/api/v1/backups/<backup-id>/run
```
