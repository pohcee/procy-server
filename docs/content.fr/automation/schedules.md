---
title: "Planifications : tâches récurrentes avec cron"
weight: 30
slug: schedules
source_hash: 64fabf3bf4ae79bd54c0a328a3d9c01300f688b5cd5ad606981e41762b824635
---
{{< toc >}}

Une planification exécute une commande, un script ou un [élément de la bibliothèque](/docs/automation/scripts/#library-entries) sur un ensemble
d’appareils à heures fixes, exprimées sous forme d’expression cron. Elle peut aussi exécuter une
[sauvegarde](/docs/devices/backups/). Utilisez-la pour les travaux récurrents comme les mises à jour du système, les mises à jour du client
ou les nettoyages. Cette page s’applique à Procy hébergé et aux serveurs auto-hébergés.

Une exécution planifiée fonctionne comme une exécution lancée depuis la page Exécuter : les appareils doivent avoir les commandes à distance (et, pour les scripts, les scripts
à distance) activées ; voir [exécuter des commandes](/docs/automation/command-execution/#before-you-start). Votre groupe d’utilisateurs a besoin de
l’autorisation **scheduler** (voir [autorisations](/docs/hosted/permissions-model/)).

## Créer une planification {#create-a-schedule}

Ouvrez **Commandes → Planifications** dans le menu et cliquez sur **Nouvelle planification**.

1. **Nom de la planification**, par exemple « Nettoyage nocturne ».
2. **Expression cron** : quand exécuter ; voir [expressions cron](#cron-expressions).
3. **Cibles** : **Appareils**, **Groupes** ou **Tags**, comme sur la page Exécuter. Les groupes et les tags sont résolus à chaque
   exécution : les appareils ajoutés plus tard à un groupe sont donc inclus.
4. **Quoi exécuter** :
   * **Code** : saisissez une commande ou un script (ou utilisez **Insérer depuis la bibliothèque** pour partir d’un élément), et définissez
     **Interpréteur**, **Répertoire de travail**, **Délai d’expiration (secondes, 0 = valeur du serveur)** et sudo. Lorsque **Exécuter en tant que** est sur
     Auto, une commande unique avec un chemin complet (comme `/usr/bin/uptime`) s’exécute comme une commande, tout le reste comme un script.
   * **Élément de la bibliothèque** : choisissez un élément. Le formulaire affiche sa **Version active** et les OS indiqués sous **Implémenté pour**.
     Chaque exécution utilise la version active de l’élément à ce moment-là, et chaque appareil exécute l’implémentation correspondant à son OS ;
     l’élément définit l’interpréteur, le répertoire de travail, le délai d’expiration et sudo.
   * **Sauvegarde** : choisissez une sauvegarde, ou la sauvegarde d’un profil d’appareils pour tous les appareils du
     profil. La sauvegarde indique ce qui est copié et depuis quel appareil : il n’y a donc pas de cibles. Seuls les
     administrateurs créent ou modifient ces planifications.
5. Options :
   * **Un appareil à la fois** : exécuter sur les appareils l’un après l’autre plutôt que sur tous à la fois.
   * **Arrêter en cas d’erreur** : avec un appareil à la fois, s’arrêter au premier appareil qui échoue.
6. Enregistrez.

Pour planifier du code pour un seul appareil, écrivez-le dans l’onglet **Commandes → Exécuter** de l’appareil et cliquez sur **Planification**. L’onglet
**Commandes → Planifications** d’un appareil liste les planifications qui le ciblent.

{{< hint type=tip >}}
Pour garder un parc à jour, planifiez les éléments intégrés **OS updates** et **Client update**. Chacun est un seul élément
avec une implémentation Linux et une implémentation Windows, si bien qu’une seule planification couvre les deux. Pour un déploiement par étapes, créez une planification
par groupe (par exemple un groupe de test d’abord, le reste un jour plus tard).
{{< /hint >}}

## Expressions cron {#cron-expressions}

L’expression comporte cinq champs : minute, heure, jour du mois, mois et jour de la semaine.

| Expression | S’exécute |
| --- | --- |
| `*/15 * * * *` | toutes les 15 minutes |
| `0 3 * * *` | tous les jours à 03:00 |
| `30 2 * * 0` | le dimanche à 02:30 |
| `0 6 1 * *` | le premier de chaque mois à 06:00 |
| `@daily`, `@hourly`, `@weekly`, `@monthly` | au début de chaque jour, heure, semaine ou mois |
| `@every 6h` | toutes les 6 heures |

Les heures sont exprimées dans le fuseau horaire du serveur, sauf si l’expression en indique un autre (voir [fuseaux
horaires](#time-zones)). Procy hébergé fonctionne en UTC.

### Fuseaux horaires {#time-zones}

Chaque planification peut s’exécuter dans son propre fuseau horaire. Placez `CRON_TZ=` et le nom du fuseau devant
l’expression :

| Expression | S’exécute |
| --- | --- |
| `CRON_TZ=America/Chicago 30 4 * * 2,4,6` | le mardi, le jeudi et le samedi à 04:30, heure de Chicago |
| `CRON_TZ=Europe/Berlin 0 3 * * *` | tous les jours à 03:00, heure de Berlin |

Utilisez un nom de la [base de données des fuseaux horaires](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones),
comme `America/Chicago`. Les heures suivent l’heure d’été de ce fuseau. `TZ=` fonctionne aussi. Un fuseau inconnu est
refusé à l’enregistrement. Dans un cluster, chaque exécution ne démarre qu’une fois.

Une planification ne lance pas de nouvelle exécution tant que la précédente est encore en cours ; cette exécution est ignorée. Pour un élément
de la bibliothèque, « encore en cours » est évalué d’après le plus long délai d’expiration parmi les implémentations de l’élément.

## Suivre les résultats {#watch-the-results}

La page Planifications affiche la dernière exécution de chaque planification : **Réussi**, **Échec partiel**, **Échec**, **En cours**,
**Ignoré** ou **Aucun appareil**, avec le nombre d’appareils qui ont réussi. Cliquez sur l’icône d’historique pour l’**Historique des exécutions** : toutes les exécutions,
de la plus récente à la plus ancienne ; ouvrez-en une pour voir le résultat et la sortie de chaque appareil. Les exécutions planifiées apparaissent aussi dans l’historique des exécutions de la
page Exécuter, marquées comme planifiées, avec un lien vers la planification.

Si un élément de la bibliothèque exécuté par une planification n’a d’implémentation pour aucune de ses cibles, l’exécution est enregistrée comme échouée ; elle n’est
jamais ignorée en silence. Un élément ne peut pas être supprimé tant qu’une planification l’exécute.

## Planifications par l’API {#schedules-through-the-api}

Les exemples utilisent un [jeton d’API](/docs/api-and-cli/api-authentication/) et Procy hébergé :

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Exécuter un élément de la bibliothèque chaque dimanche à 02:30 sur deux groupes :

```shell
curl -s -u "$CREDS" -X POST "$PROCY/schedules" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Weekly OS updates",
    "schedule": "30 2 * * 0",
    "type": "library",
    "library_entry_id": "4943d682-7874-4f7a-999c-b4ff5493fc3f",
    "group_ids": ["linux-servers", "windows-servers"],
    "execute_concurrently": true,
    "abort_on_error": false
  }' | jq
```

Champs :

`name`, `schedule` (obligatoires)
: Le nom et l’expression cron.

`type` (obligatoire)
: `command`, `script`, `library` ou `backup`.

`command`, `script`, `library_entry_id`
: Ce qu’il faut exécuter, selon le type. `script` est encodé en base64.

`backup_id`, `profile_backup_id`
: Pour `backup` : une sauvegarde, ou la sauvegarde d’un profil d’appareils sur tous les appareils du profil. Exactement
  l’une des deux. Une planification de sauvegarde n’a pas de cibles. Chaque exécution est une multi-tâche, avec une tâche
  par appareil.

`client_ids`, `group_ids`, `tags`
: Les cibles, comme pour les [commandes sur plusieurs appareils](/docs/automation/command-execution/#several-devices).

`interpreter`, `cwd`, `is_sudo`, `timeout_sec`
: Pour `command` et `script` uniquement ; un élément de la bibliothèque apporte les siens.

`execute_concurrently`, `abort_on_error`
: Comme pour les commandes sur plusieurs appareils.

`overlaps`
: `true` permet de lancer une nouvelle exécution alors que la précédente est encore en cours. Par défaut `false`.

`GET /schedules` liste les planifications (avec `filter[...]` et `sort`) ; `GET`, `PUT` et `DELETE /schedules/{id}` en lisent une,
la remplacent et la suppriment. Les exécutions d’une planification sont des multi-tâches : `GET /commands?filter[schedule_id]=<id>&sort=-started_at`.

## Déplacer les planifications vers un autre serveur {#moving-schedules-to-another-server}

**Auto-hébergé uniquement.** Lorsque vous migrez un serveur autonome vers Postgres avec `rportd import`, les planifications suivent. Chaque
locataire a ses propres copies des éléments intégrés, sous leurs propres ID : l’import fait donc pointer les planifications qui exécutent un
élément intégré (comme **OS updates**) vers la copie du locataire ; vos propres éléments gardent leurs ID. Voir
[migrer un serveur autonome vers Postgres](/docs/self-hosting/postgres/#move-a-standalone-server-to-postgres).
