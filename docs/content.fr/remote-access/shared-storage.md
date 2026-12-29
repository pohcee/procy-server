---
title: "Stockage partagé"
weight: 8
slug: shared-storage
source_hash: 58a97f9edd53cecd1b15f7df0e499346ae9a67e9ffbb61eb2b6ba6f691d385fe
---
{{< toc >}}

{{< hint type=note >}}
**Bêta.** Le stockage partagé est une nouveauté. On l’ouvre avec `procy` 1.16.0 ou ultérieur. Si vous hébergez Procy
vous-même, il nécessite le serveur 0.45.0 ou ultérieur. Conservez une sauvegarde de vos fichiers importants, et
[signalez-nous](https://github.com/pohcee/procy-server/issues) tout problème.
{{< /hint >}}

Le stockage partagé est un seul lieu de stockage pour toute l’organisation. Les appareils de chaque site y copient des
dossiers, et chacun l’ouvre comme lecteur sur son propre ordinateur, au lieu de connecter un lecteur sur chaque appareil.
Les fichiers de nombreux sites se retrouvent au même endroit, restent accessibles quand un site est hors ligne, et
forment une copie hors du site.

* **Les appareils** y copient des dossiers, chacun dans son propre dossier, avec les
  [copies](/docs/remote-access/cloud-storage/#copies) du stockage cloud. Un appareil peut aussi l’avoir comme
  [lecteur cloud](/docs/remote-access/cloud-storage/#cloud-drives).
* **Les personnes** l’ouvrent comme lecteur sur leur ordinateur Windows ou Linux avec
  [`procy mount shared`](#open-it-as-a-drive). Ce qu’elles peuvent lire et modifier dépend de leurs groupes
  d’utilisateurs.

Un administrateur le configure sous **Paramètres → Stockage cloud → Stockage partagé**. Il reste désactivé tant qu’un
administrateur ne l’a pas activé. Une organisation a un seul stockage partagé.

## Où vont vos fichiers {#where-your-files-go}

```text
 sites                                     Google Cloud
┌──────────────────────────┐              ┌──────────────────────────┐
│ device ── folder / NAS   │ ── HTTPS ──▶ │ shared storage           │
└──────────────────────────┘              │ (your bucket, or         │
┌──────────────────────────┐              │  Procy storage)          │
│ your computer:           │ ◀─ direct ─▶ │                          │
│ procy mount shared (S:)  │              └──────────────────────────┘
└──────────▲───────────────┘
           │ settings, short-lived access
    ┌──────┴──────┐
    │ Procy       │  never receives file contents
    └─────────────┘
```

Les fichiers passent directement entre les appareils ou les ordinateurs des personnes et Google Cloud Storage ; les
serveurs Procy ne les reçoivent jamais. Le serveur conserve les réglages et les règles, et fournit des accès de courte
durée que Google limite aux bons dossiers. Procy ne chiffre pas les fichiers ; Google les chiffre au repos. Ce sont des
fichiers ordinaires que d’autres programmes et services cloud peuvent lire.

## Votre propre bucket ou le stockage Procy {#your-own-bucket-or-procy-storage}

Le stockage partagé se trouve à l’un de deux endroits :

| Endroit | Ce que c’est | Qui paie |
| --- | --- | --- |
| **Votre propre bucket** | l’un de vos [emplacements de stockage](/docs/remote-access/cloud-storage/#set-up-a-bucket) qui utilise une clé de compte de service, et éventuellement un dossier à l’intérieur | vous payez Google, et gardez le contrôle |
| **Stockage Procy** | un dossier dans un bucket géré par les opérateurs du serveur, avec une limite de taille, pour les organisations sans leur propre Google Cloud | mesuré ([ci-dessous](#usage-and-costs)) |

**Votre propre bucket** : les emplacements qui utilisent l’accès propre de l’appareil ne peuvent pas servir : les
ordinateurs des personnes n’en disposent pas. Le dossier ne peut pas être un dossier que les copies ou lecteurs cloud de
l’emplacement utilisent déjà, ni un dossier à l’intérieur ou autour de celui-ci, et aucun autre emplacement de stockage
ne peut l’utiliser dans le même bucket.

Le compte de service de l’emplacement a aussi besoin de deux choses dans Google Cloud, pour que l’accès des personnes
cesse de fonctionner au bout de 15 minutes :

* le rôle **Créateur de jetons du compte de service** (`roles/iam.serviceAccountTokenCreator`) sur lui-même ;
* l’**API IAM Service Account Credentials** (`iamcredentials.googleapis.com`) activée dans son projet.

```shell
gcloud iam service-accounts add-iam-policy-binding procy-storage@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

Sans elles, les personnes ne peuvent pas ouvrir le lecteur : le message nomme ce qui manque, et les administrateurs le
voient dans les réglages pendant 30 minutes. Les copies et les lecteurs cloud des appareils n’en ont pas besoin.

Tant que le stockage partagé se trouve dans un emplacement de stockage, cet emplacement ne peut pas être supprimé, et
son bucket, son dossier et son accès ne peuvent pas être modifiés.

**Le stockage Procy** est proposé quand le serveur en dispose (c’est le cas sur procy.sh). Les opérateurs de Procy
peuvent lire les fichiers du stockage Procy. Voir [confidentialité](#security-and-privacy).

### Demander le stockage Procy {#asking-for-procy-storage}

Le stockage Procy coûte aux opérateurs de Procy pour chaque organisation ; sur procy.sh, et sur les autres serveurs
avec des [opérateurs de la plateforme](/docs/self-hosting/multi-tenancy/#operator-enabled-features), ce sont donc eux
qui l’activent pour chaque organisation. Tant qu’ils ne l’ont pas fait, le réglage affiche **Activé par les opérateurs
de Procy** et **Le demander** :

1. Activez l’interrupteur (ci-dessous) pour voir **Emplacement**, et cliquez sur **Le demander**. Dans **Message**,
   vous pouvez écrire ce pour quoi vous en avez besoin.
2. Cliquez sur **Envoyer la demande**. Les opérateurs reçoivent un e-mail. Vous et les autres administrateurs recevez
   leur réponse par e-mail.
3. Tant que la demande est ouverte, le réglage indique quand elle a été faite, et affiche **Retirer**.

Si les opérateurs l’activent, vous pouvez le choisir. S’ils refusent, leur réponse s’affiche, avec **Redemander**.
Seuls les administrateurs peuvent le demander. En attendant, vous pouvez utiliser votre propre bucket.

## L’activer {#turn-it-on}

**Paramètres → Stockage cloud → Stockage partagé**. Seuls les administrateurs peuvent le modifier ; les autres voient
les réglages en lecture seule, avec leur propre accès et leurs propres lecteurs ouverts.

1. Activez l’interrupteur (**Le stockage partagé est activé**).
2. **Nom** : le nom du lecteur que voient les personnes. Par défaut : « Stockage partagé ».
3. **Emplacement** : **Stockage Procy**, ou **Votre propre bucket** avec un **Emplacement de stockage** et,
   éventuellement, un **Dossier dans l’emplacement** comme `shared/`.
4. Cliquez sur **Enregistrer**.
5. Ajoutez des règles sous **Qui peut utiliser le stockage partagé** (ci-dessous). D’ici là, seuls les administrateurs
   peuvent l’utiliser.

## Qui peut utiliser le stockage partagé {#who-can-use-shared-storage}

L’accès est donné à des [groupes d’utilisateurs](/docs/hosted/users/), avec des règles par dossier. Chaque règle
comprend :

| Champ | Ce que c’est |
| --- | --- |
| **Groupe d’utilisateurs** | le groupe auquel s’applique la règle |
| **Dossier** | un dossier du stockage partagé, comme `reports/` ; vide pour **Tout**. Une règle couvre les dossiers qu’il contient |
| **Accès** | **Lecture seule** ou **Lecture et écriture** |

Cliquez sur **Ajouter une règle**, remplissez-la, et cliquez sur **Enregistrer les règles**.

* **Les administrateurs** peuvent toujours tout lire et tout écrire. Les autres ont besoin d’une règle pour l’un de
  leurs groupes d’utilisateurs. Sans règle, ils n’ont aucun accès.
* **Une personne dans plusieurs groupes** reçoit chaque dossier une seule fois, avec l’accès le plus large que lui donne
  l’un de ses groupes. Par exemple, avec `staff` en **Lecture seule** sur **Tout** et `finance` en **Lecture et
  écriture** sur `reports/`, une personne membre des deux groupes peut modifier les fichiers de `reports/` et seulement
  lire tout le reste.
* **Les dossiers qu’une personne ne peut pas voir ne s’affichent pas** sur son lecteur.
* **10 dossiers au maximum par personne.** Google limite chaque accès à 10 dossiers : les règles qui donneraient à une
  personne plus de 10 dossiers, après regroupement, sont donc refusées. Le message nomme la personne : regroupez des
  règles, ou donnez un dossier plus large. Un dossier ne compte pas s’il se trouve dans un autre de ses dossiers qui
  donne déjà le même accès ou un accès plus large.
* Un groupe peut avoir une règle par dossier, et il y a 200 règles au maximum.
* Une règle pour un groupe qui n’existe pas encore s’applique dès qu’il existe.

**Les modifications prennent effet en 15 minutes au plus**, y compris sur les lecteurs ouverts : une nouvelle règle, une
règle supprimée, une personne retirée d’un groupe ou de l’organisation.

## L’ouvrir comme lecteur {#open-it-as-a-drive}

{{< hint type=note >}}
`procy mount shared` fonctionne sous Linux (amd64 et arm64) et Windows, comme
[`procy mount`](/docs/api-and-cli/cli/#procy-mount). Il nécessite `procy` 1.16.0 ou ultérieur. Sous Windows, il n’a pas
besoin de SSH, seulement du pilote de lecteurs WinFsp, qu’ajoute le
[programme d’installation Windows](/docs/api-and-cli/cli/#procy-mount) de `procy`. Sous macOS, il indique qu’il ne peut
pas y être monté.
{{< /hint >}}

Connectez-vous avec [`procy login`](/docs/api-and-cli/cli/), puis :

```shell
procy mount shared S:                     # Windows : comme lettre de lecteur
procy mount shared ~/shared               # Linux : dans un dossier vide
procy mount shared S: --read-only         # ne rien modifier, même là où vous le pouvez
procy mount shared S: --cache-size 20GB   # garder davantage de ce que vous lisez sur cet ordinateur
procy mount                               # vos lecteurs, et comment monter le stockage partagé si vous le pouvez
procy unmount shared
```

| Option | Ce qu’elle fait |
| --- | --- |
| `--read-only` | le lecteur est en lecture seule, quoi que vos règles autorisent |
| `--cache-size SIZE` | la quantité de ce qui a seulement été lu que garde cet ordinateur, par exemple `20GB`. Par défaut : 10 Gio |
| `--at-login` | le monte de nouveau chaque fois que vous vous connectez à cet ordinateur |

`procy mount` sans arguments liste vos lecteurs et, si le stockage partagé peut être monté ici et ne l’est pas,
indique comment.

Le lecteur fonctionne comme un [lecteur cloud](/docs/remote-access/cloud-storage/#how-it-behaves) :

* **Enregistrement.** Un fichier est d’abord enregistré sur votre ordinateur, puis dans le stockage partagé quelques
  secondes après l’enregistrement. Les programmes n’attendent jamais le réseau.
* **Lecture.** Les fichiers sont lus par morceaux, à mesure que les programmes les demandent, et conservés dans un cache
  sur votre ordinateur.
* **Modifié par quelqu’un d’autre.** Si un fichier a été modifié dans le stockage partagé après que vous l’avez ouvert,
  votre enregistrement ne le remplace pas : il va dans une copie à côté, dont le nom contient « conflict ».
* **Dossiers en lecture seule.** Dans un dossier que vous pouvez seulement lire, les programmes ne peuvent pas
  enregistrer : le système indique que le dossier est en lecture seule. Un enregistrement qui attendait d’être envoyé
  quand votre accès a été réduit reste sur votre ordinateur, et `procy mounts` l’affiche avec « Read only: your access
  to shared storage lets you read this folder, not change it. »
* **Coupures.** Les fichiers qui ne sont pas encore enregistrés dans le stockage partagé restent sur votre ordinateur,
  y compris après un redémarrage, et sont enregistrés quand il est de nouveau joignable.

N’y conservez pas de bases de données, de disques de machines virtuelles ni de fichiers que plusieurs personnes écrivent
en même temps : deux lecteurs ne verrouillent pas les fichiers l’un pour l’autre. Voir
[pas pour tout](/docs/remote-access/cloud-storage/#not-for-everything).

### L’accès est vérifié toutes les 15 minutes {#access-is-checked-every-15-minutes}

Votre ordinateur reçoit du serveur Procy un accès que Google limite à vos dossiers : en lecture seule là où vous pouvez
seulement lire. `procy` demande un nouvel accès au moins toutes les 15 minutes. Ainsi, quand une règle est supprimée ou
qu’un administrateur vous déconnecte, cela prend effet en 15 minutes au plus :

* **Moins d’accès :** enregistrer dans un dossier que vous ne pouvez plus modifier échoue en lecture seule, et les
  dossiers que vous ne pouvez plus voir disparaissent.
* **Aucun accès :** le lecteur indique « You have no access to shared storage » et s’arrête.
* **Plus de 10 dossiers :** quand vos groupes changent de sorte que vous recevriez plus de 10 dossiers, le lecteur ne
  reçoit plus d’accès tant qu’un administrateur n’a pas corrigé les règles.
* **Désactivé, ou inutilisable :** le lecteur indique « Shared storage can't be used: » et la raison du serveur, et
  s’arrête.
* **Déconnecté par un administrateur :** le lecteur indique « An administrator ended this session of shared storage. »
  et est démonté.
* **Déplacé ailleurs par un administrateur :** le lecteur indique « An administrator moved shared storage to another
  place. Mount it again: procy mount shared ».

Dans chaque cas, ce que vous avez enregistré et qui n’a pas encore pu l’être dans le stockage partagé reste sur votre
ordinateur, dans le dossier de `procy` pour le lecteur. `procy` indique combien de fichiers et où, et les enregistre
quand vous montez de nouveau le stockage partagé. Rien n’est abandonné sans le dire.

## Lecteurs ouverts {#open-drives}

Le site web indique qui a ouvert le stockage partagé :

* **Paramètres → Stockage cloud → Stockage partagé**, sous **Lecteurs ouverts** : qui, sur quel ordinateur, et en
  lecture seule ou non. Les administrateurs voient ceux de tout le monde ; les autres voient **Vos lecteurs ouverts**.
* **Tunnels**, dans la liste sous **Lecteurs** : chaque lecteur ouvert est une ligne **Stockage partagé** avec
  l’ordinateur de la personne, **Ouvert sur un ordinateur** ou **Ouvert sur un ordinateur, en lecture seule**. Sur la
  carte, le stockage partagé est le nuage des appareils qui y copient ou qui l’ont comme lecteur cloud ; les lecteurs
  sur les ordinateurs des personnes ne figurent que dans la liste.

Les administrateurs peuvent **Déconnecter** un lecteur. Le lecteur se ferme en 15 minutes au plus ; les fichiers qui
n’étaient pas encore enregistrés restent sur cet ordinateur. Un lecteur sans nouvelles depuis 30 minutes (son
ordinateur est peut-être en veille ou éteint) apparaît comme **Sans nouvelles depuis un moment**. Il reste listé
jusqu’à 7 jours, puisque son ordinateur peut revenir avec lui ; les administrateurs peuvent donc encore le déconnecter
entre-temps.

## Copies et lecteurs cloud sur les appareils {#copies-and-cloud-drives-on-devices}

Les appareils copient dans le stockage partagé avec les copies du stockage cloud. Ouvrez l’appareil, puis son onglet
**Fichiers → Stockage cloud**, cliquez sur **Ajouter la copie**, et choisissez le stockage partagé (il porte le nom que vous lui
avez donné) sous **Vers**. Son dossier par défaut est `devices/<nom de l’appareil>/<dernière partie du dossier>/` : chaque
appareil copie donc dans son propre dossier. Tous les sens fonctionnent : Envoyer, Télécharger et Dans les deux sens.
Un appareil peut aussi avoir le stockage partagé, ou un dossier à l’intérieur, comme **lecteur cloud**.

* **Seuls les administrateurs** ajoutent des copies et des lecteurs cloud, comme pour tout emplacement de stockage. Ils
  lisent et écrivent tout le stockage partagé ; aucune règle n’est donc nécessaire.
* **Un appareil n’atteint que les dossiers de ses propres copies et lecteurs cloud** dans le stockage partagé, pas le
  reste. C’est plus strict que dans vos autres emplacements de stockage, où un appareil atteint tout l’emplacement.
* **10 dossiers au maximum par accès.** Un appareil reçoit un accès pour les dossiers qu’il lit seulement, et un pour
  les dossiers où il écrit. Si l’un d’eux devait avoir plus de 10 dossiers, il couvre à la place le seul dossier qui les
  contient tous, comme `devices/<nom de l’appareil>/`.
* **Ils suivent le stockage partagé.** Les copies et les lecteurs pointent vers le stockage partagé, pas vers un bucket :
  quand un administrateur le déplace, ils utilisent le nouvel endroit.
* Les appareils ont besoin du client Procy 0.44.0 ou ultérieur, comme pour le stockage cloud. Un appareil dont les
  [réglages](/docs/devices/cloud-storage/#the-settings) contiennent `allowed_buckets` doit autoriser le bucket du
  stockage partagé.

## La limite de taille (stockage Procy) {#the-size-limit-procy-storage}

Dans le stockage Procy, chaque organisation a une limite de taille : 10 Go, sauf si les opérateurs en fixent une autre.
**Paramètres → Stockage cloud → Stockage partagé** indique la part utilisée.

* **Les administrateurs reçoivent un e-mail** quand 80 % sont utilisés, et quand il est plein.
* **Quand il est plein**, les personnes et les appareils peuvent encore lire, et supprimer des fichiers pour libérer de
  la place, mais rien de nouveau ne peut être écrit tant que des fichiers ne sont pas supprimés ou que les opérateurs
  n’ont pas relevé la limite. Les nouveaux enregistrements sur un lecteur échouent, comme sur un disque plein. Les
  enregistrements qui attendaient déjà restent sur l’ordinateur, `procy mounts` les affiche avec « Shared storage is
  full », et ils sont enregistrés quand il y a de nouveau de la place. Les copies qui envoient attendent avec « Le
  stockage Procy est plein : cette copie attend » pour les fichiers nouveaux et modifiés, transmettent quand même les
  suppressions, et reprennent d’elles-mêmes dès qu’il y a de la place. Les copies qui téléchargent continuent.
* **La limite est souple.** Les fichiers vont directement chez Google : Procy n’apprend donc qu’après coup combien a
  été écrit. Ce que les lecteurs sur les ordinateurs des personnes, et les copies et lecteurs cloud des appareils,
  signalent avoir écrit compte aussitôt dans la limite, en quelques minutes ; le comptage horaire du dossier le corrige
  ensuite. Une organisation peut donc dépasser quelque peu sa limite avant que l’écriture ne s’arrête.
* Seuls les fichiers présents comptent ; les fichiers supprimés qui peuvent encore être restaurés ne comptent pas.

Les nouvelles écritures sont refusées par procy 1.16.1 et versions ultérieures et par les clients Procy 0.45.0 et
versions ultérieures, qui suppriment quand même. Les plus anciens n’ont qu’un accès en lecture tant qu’il est plein :
ils ne peuvent pas non plus supprimer, et leurs copies qui envoient affichent des erreurs jusqu’à ce qu’il y ait de la
place.

Votre propre bucket n’a pas de limite dans Procy, et Procy ne le compte pas : Google vous le facture.

## Restaurer des fichiers supprimés {#restore-deleted-files}

Un fichier supprimé ou écrasé peut être restauré tant que le bucket le conserve. Dans le stockage Procy, c’est 7 jours
(sur un serveur auto-hébergé, aussi longtemps que ses opérateurs l’ont fixé). Dans votre propre bucket, c’est aussi
longtemps que l’indique son réglage de
[suppression réversible](/docs/remote-access/cloud-storage/#2-keep-deleted-files-for-a-while).

Administrateurs : **Paramètres → Stockage cloud → Stockage partagé → Supprimés récemment**, **Afficher les fichiers
supprimés**. Saisissez un **Dossier** pour ne voir que ce dossier. Chaque fichier indique sa taille, quand il a été
supprimé, et pendant combien de jours encore il peut être restauré. Cliquez sur **Restaurer** : le fichier revient sous
son nom. Un fichier qui porte ce nom actuellement n’est jamais remplacé : la restauration est refusée avec « A file with
this name exists now: rename or delete it first. » Il en va de même quand vous restaurez un fichier déjà restauré.

Dans votre propre bucket, la clé de l’emplacement a besoin des autorisations `storage.objects.list` et
`storage.objects.restore`. Le rôle `roles/storage.objectUser` de la
[configuration d’un bucket](/docs/remote-access/cloud-storage/#3-give-access) a les deux.

## Changer d’emplacement {#change-where-it-lives}

Choisissez un autre endroit et cliquez sur **Enregistrer**. **Déplacer le stockage partagé ?** indique ce qui se passe :

* **Aucun fichier n’est déplacé.** Le nouvel endroit commence vide, sauf s’il contient déjà des fichiers. Copiez
  vous-même les fichiers si vous en avez besoin là-bas.
* **Les copies** recommencent au nouvel endroit, comme de nouvelles copies. Les copies **Répercuter** et **Dans les
  deux sens** s’arrêtent et demandent avant de supprimer quoi que ce soit (elles sont
  [retenues](/docs/remote-access/cloud-storage/#held-a-run-that-would-delete-a-lot) avec un nouvel index).
* **Les lecteurs cloud sur les appareils** utilisent le nouvel endroit dès leur prochain accès.
* **Les lecteurs ouverts sur les ordinateurs des personnes** s’arrêtent en 15 minutes au plus et demandent à être
  montés de nouveau.
* **Quitter le stockage Procy** entraîne la suppression de ses fichiers au bout de 30 jours, sauf si vous choisissez à
  nouveau le stockage Procy d’ici là.

Cliquez sur **Déplacer** pour continuer.

## Le désactiver {#turn-it-off}

Désactivez l’interrupteur et cliquez sur **Enregistrer**. Les lecteurs et les copies n’y ont plus accès. Les fichiers
de votre propre bucket restent. Dans le stockage Procy, **Désactiver le stockage partagé ?** demande d’abord : ses
fichiers sont supprimés au bout de 30 jours, sauf si vous le réactivez d’ici là.

Les paramètres indiquent la date à laquelle les fichiers du stockage Procy sont supprimés, même quand le dossier est
vide. Un dossier n’est jamais supprimé tant que l’organisation utilise le stockage Procy : tant que le stockage partagé
y est activé et que les opérateurs de Procy l’ont activé pour l’organisation. Si la suppression ne peut pas être
programmée au moment où vous déplacez ou désactivez le stockage partagé, votre modification est tout de même
enregistrée, et la suppression est programmée dans l’heure.

## Quand l’organisation est supprimée {#when-the-organization-is-deleted}

Quand l’organisation est [supprimée](/docs/hosted/organizations/#delete-your-organization), ses fichiers dans le
stockage Procy sont supprimés 30 jours plus tard. Procy ne vide jamais votre propre bucket : ses fichiers restent les
vôtres.

Les opérateurs peuvent aussi désactiver le stockage Procy pour une organisation. Les administrateurs reçoivent un
e-mail, les personnes et les appareils ne peuvent plus atteindre les fichiers, et les fichiers sont supprimés au bout de
30 jours, sauf si le stockage Procy est réactivé d’ici là.

## Sécurité et confidentialité {#security-and-privacy}

* **Le contenu des fichiers passe directement entre les appareils ou les ordinateurs des personnes et Google Cloud
  Storage ; les serveurs Procy ne le reçoivent jamais.** Il est chiffré par HTTPS en chemin.
* **L’accès est limité par Google.** Les ordinateurs des personnes et les appareils reçoivent des jetons d’accès que
  Google limite aux dossiers qu’ils peuvent utiliser, et à la lecture là où ils peuvent seulement lire. Les jetons des
  personnes cessent de fonctionner au bout de 15 minutes, même copiés hors de l’ordinateur : une règle supprimée ou une
  déconnexion prend donc effet en 15 minutes au plus. Les jetons des appareils durent jusqu’à une heure, comme pour
  leurs autres copies ; le serveur leur en envoie de nouveaux.
* **Le stockage Procy.** Les fichiers du stockage Procy sont conservés dans Google Cloud Storage aux États-Unis, ne sont
  pas chiffrés par Procy (Google les chiffre au repos), peuvent être lus par les opérateurs de Procy, ne servent jamais à
  autre chose, peuvent être restaurés pendant 7 jours après leur suppression, et sont supprimés 30 jours après que votre
  organisation a été supprimée ou a désactivé le stockage Procy. Déplacer le stockage partagé hors du stockage Procy
  compte comme le désactiver. Procy compte ce que chaque organisation stocke et télécharge d’après les journaux d’accès
  du bucket lui-même. Sur un serveur auto-hébergé, le bucket se trouve là où ses opérateurs l’ont placé. Quand le
  stockage Procy échoue, les personnes, les appareils et les administrateurs reçoivent un message général, comme
  « Procy storage can't make your token at the moment; try again shortly ». Les détails, qui peuvent nommer le compte
  des opérateurs ou contenir le message de Google, vont uniquement dans le journal du serveur.
* **Votre propre bucket.** Sa clé est conservée chiffrée dans le [coffre-fort](/docs/automation/vault/) de
  l’organisation et ne va jamais sur un appareil ni sur un ordinateur. Procy ne supprime jamais vos fichiers qui s’y
  trouvent, pas même quand le stockage partagé est désactivé ou que l’organisation est supprimée.
* **Qui peut faire quoi.** Les administrateurs configurent le stockage partagé, ses règles et ses copies, restaurent des
  fichiers et déconnectent des lecteurs. Les autres ne reçoivent que ce que leur donnent les règles de leurs groupes.
  Voir [autorisations](/docs/hosted/permissions-model/#shared-storage).
* **Le journal d’audit** contient chaque modification des réglages et des règles, chaque lecteur ouvert, fermé ou
  déconnecté, chaque restauration, et le moment où la suppression du stockage Procy a été planifiée, annulée et
  effectuée. Il ne contient jamais de jeton ni de clé.

## Utilisation et coûts {#usage-and-costs}

Dans le stockage Procy, Procy mesure par organisation le maximum stocké sur une journée, les octets téléchargés et les
requêtes. Ils figurent sur la [page Utilisation](/docs/hosted/billing-and-usage/#the-usage-page). Votre propre bucket
n’est pas compté : Google vous le facture, comme pour le [stockage cloud](/docs/remote-access/cloud-storage/#costs).
Le stockage partagé ne fait passer aucune donnée par Procy ; il n’est donc pas compté dans votre transfert.

## Par l’API {#through-the-api}

Voir la [référence de l’API](/docs/api/) (*Shared Storage* et *Features*) :

| Point de terminaison | Ce qu’il fait |
| --- | --- |
| `GET`, `PUT /shared-storage` | les réglages ; `GET` indique aussi ce que l’appelant peut faire |
| `GET`, `PUT /shared-storage/rules` | les règles |
| `GET`, `POST /shared-storage/sessions` ; `PUT`, `DELETE /shared-storage/sessions/{id}` | lecteurs ouverts ; le `DELETE` d’un administrateur en déconnecte un |
| `POST /shared-storage/token` | accès de courte durée pour un lecteur ouvert (ce qu’utilise `procy`) |
| `GET /shared-storage/deleted` ; `POST /shared-storage/deleted/restore` | fichiers supprimés récemment, et restauration de l’un d’eux |
| `GET /features` ; `POST`, `DELETE /features/{key}/requests` | fonctionnalités que les opérateurs activent, et leur demande |

Les copies et lecteurs cloud dans le stockage partagé utilisent l’identifiant d’emplacement `shared` dans
l’[API du stockage cloud](/docs/remote-access/cloud-storage/#through-the-api).

## Serveurs auto-hébergés {#self-hosted-servers}

Le stockage partagé dans les propres buckets de vos organisations nécessite le [stockage
cloud](/docs/self-hosting/fine-tuning-the-server/#cloud-storage), et le serveur doit atteindre
`iamcredentials.googleapis.com`. Pour proposer le stockage Procy, vous gérez un bucket pour lui : voir [stockage
Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage). Définissez son `procy_token_account`, pour que les
jetons des personnes cessent de fonctionner au bout de 15 minutes. Sur un serveur avec des opérateurs de la plateforme,
ceux-ci activent le stockage Procy par organisation ; voir [fonctionnalités activées par les
opérateurs](/docs/self-hosting/multi-tenancy/#operator-enabled-features). Un serveur sans opérateurs le propose à toutes
les organisations.
