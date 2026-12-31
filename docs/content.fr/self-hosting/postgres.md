---
title: "Postgres et clusters (aperçu)"
weight: 60
slug: postgres
source_hash: 59d229e863dce55e00b25760e45a42fd429e7e61265d1507aed0927edc4401e6
---
{{< toc >}}

Conservez les données d’un serveur auto-hébergé dans Postgres plutôt que dans SQLite, et faites tourner plusieurs
serveurs (des *nœuds*) sur une même base de données partagée. C’est sur cette base que fonctionne
[procy.sh](https://procy.sh). Vous en avez besoin pour les [organisations](/docs/self-hosting/multi-tenancy/),
l’inscription en libre-service, les [règles d’authentification unique](/docs/self-hosting/oidc/),
l’[utilisation et la facturation](/docs/self-hosting/payment-provider/) et le fonctionnement en cluster. Un serveur
unique pour une seule équipe n’a besoin de rien de tout cela : sans section `[storage]`, le serveur continue
d’utiliser ses fichiers SQLite.

{{< hint type=caution title="Aperçu" >}}
Le stockage dans Postgres et le fonctionnement en cluster sont récents. Testez d’abord les mises à niveau sur une copie de votre base de données.
{{< /hint >}}

## Ce qui change {#what-changes}

Avec `[storage] backend = "postgres"`, toutes les données sont dans Postgres : utilisateurs, jetons d’API, sessions,
identifiants des clients, clients, tâches, planifications, bibliothèque, coffre-fort, journal d’audit, données de
supervision et notifications. Le répertoire de données contient toujours des fichiers d’exécution, comme les fichiers
téléversés (et, pour un processus d’appareils, sa file d’envoi).

* **Locataires.** Chaque ligne appartient à un locataire (une organisation). Un serveur pour une seule organisation
  conserve tout dans le locataire `default`. La sécurité au niveau des lignes de Postgres sépare les locataires, en
  plus des contrôles du serveur lui-même.
* **Les utilisateurs et les identifiants des clients** sont stockés dans Postgres. Les paramètres `auth`, `auth_file`
  et `auth_table` de `[server]`, les paramètres `auth`, `auth_file`, `auth_user_table`, `auth_group_table` et
  `auth_group_details_table` de `[api]`, ainsi que la section `[database]`, sont refusés. La connexion par en-tête de
  proxy (`auth_header`) et `[plus-oauth]` ne sont pas pris en charge. Gérez les utilisateurs avec `rportd user`,
  `rportd org`, l’interface web ou l’API.
* **Les identifiants des clients sont hachés** (argon2id) : le mot de passe n’est affiché qu’une fois, à la création.
* **Moindre privilège.** Le serveur se connecte avec un *rôle applicatif* qui ne possède pas les tables et n’est pas
  superutilisateur ; sinon, il refuse de démarrer, car la sécurité au niveau des lignes ne s’appliquerait pas. Un
  *propriétaire du schéma* distinct exécute les migrations.
* **Pas de migrations automatiques.** Exécutez `rportd migrate` après chaque mise à niveau.
* **Secrets partagés.** Lorsque l’API est active, `[api] jwt_secret` est obligatoire (il n’est pas généré dans
  `data_dir`, car chaque nœud doit signer et vérifier les jetons avec le même secret). Définissez aussi
  `[server] key_seed` : sans lui, l’empreinte change à chaque démarrage.
* **Coffre-fort.** Le coffre-fort à phrase secrète est refusé ; utilisez des clés `kms` ou `local` (voir
  [Le coffre-fort](#the-vault)).

## Préparer la base de données {#set-up-the-database}

Le serveur est testé avec Postgres 17. Créez un propriétaire du schéma, un rôle applicatif et une base de données :

```sql
CREATE ROLE rport_owner LOGIN PASSWORD '…';
CREATE ROLE rport_app LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
CREATE DATABASE rport OWNER rport_owner;
```

Si vous comptez faire tourner des [processus d’appareils](#node-roles), créez aussi un identifiant de connexion pour
les appareils. Il ne doit être membre d’aucun rôle :

```sql
CREATE ROLE rport_device LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
```

Configurez ensuite le serveur :

```toml
[storage]
  backend = "postgres"
  ## Le rôle applicatif. Ou dsn_file = "/etc/rport/postgres-dsn", un fichier contenant l'URL.
  dsn = "postgres://rport_app:…@db.example.com:5432/rport?sslmode=require"
  ## "all" (par défaut) : API et écoute des clients ; "api" : API seule ; "device" : écoute des clients seule.
  role = "all"
  ## Nombre maximal de connexions ouvertes par ce processus (20 par défaut). Le total sur tous les processus doit
  ## rester sous le max_connections de la base, avec quelques connexions en réserve pour les migrations.
  max_open_conns = 20

[server]
  key_seed = "…"

[api]
  ## Obligatoire avec Postgres ; identique sur tous les nœuds (openssl rand -hex 32).
  jwt_secret = "…"

[vault]
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"

[cluster]
  ## Le nom de ce nœud parmi les nœuds qui partagent la base. Par défaut : le nom d'hôte.
  #node_id = "node-1"
```

`node_id` compte au plus 63 lettres, chiffres, `.`, `_` ou `-`, et commence par une lettre ou un chiffre. Si le nom
d’hôte n’est pas un identifiant de nœud valide (ou ne peut pas être lu), définissez-le, sinon le serveur refuse de
démarrer.

Créez le schéma en tant que propriétaire et accordez aux rôles les droits dont ils ont besoin :

```shell
rportd migrate -c /etc/rport/rportd.conf \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport?sslmode=require' \
  --grant-to rport_app --grant-device-to rport_device
```

Omettez `--grant-device-to` si vous n’avez pas d’identifiant de connexion pour les appareils. Une nouvelle exécution de
`rportd migrate` répond `nothing to migrate`.

Ajoutez le premier utilisateur et démarrez le serveur :

```shell
rportd user add -c /etc/rport/rportd.conf -u admin -g Administrators
rportd -c /etc/rport/rportd.conf
```

Pour faire tourner plusieurs organisations, créez-les avec leurs administrateurs à l’aide de `rportd org` ; voir
[organisations](/docs/self-hosting/multi-tenancy/).

## Mises à niveau {#upgrades}

Après avoir installé une nouvelle version, exécutez la même commande `rportd migrate`, avec `--grant-to` et
`--grant-device-to`, avant de démarrer la nouvelle version. Les nouvelles versions ajoutent des tables et des fonctions
sur lesquelles les rôles ont besoin de droits ; un nœud dont le rôle ne les a pas refuse de démarrer (ou une
fonctionnalité échoue) avec un message qui indique la correction. L’exécuter deux fois ne fait aucun mal.

Dans un cluster, mettez à niveau les processus d’appareils avant les processus d’API : un processus d’API peut avoir
besoin, de la part d’un processus d’appareils, de quelque chose que les anciennes versions n’offrent pas, comme les
connexions du [terminal dans le navigateur](/docs/remote-access/terminal/) et du
[bureau à distance](/docs/remote-access/remote-desktop/).

Depuis la 0.34, les [tunnels entre appareils](/docs/remote-access/tunnels-between-devices/) sont actifs sans aucun
paramètre. Le rôle des appareils a besoin de droits sur les fonctions arrivées avec eux en 0.33, que la même commande
`rportd migrate` accorde. Sans ces droits, un processus d’appareils démarre, ne sert aucun tunnel entre appareils et le
signale une fois dans son journal. Tant que certains nœuds tournent encore sous une version plus ancienne, ou les ont
désactivés, ces tunnels ne fonctionnent pas pour les appareils connectés à ces nœuds. Tout le reste fonctionne.

Les [demandes d’accès](/docs/remote-access/access-requests/) exigent que tous les nœuds soient sur la nouvelle version,
et que le rôle des appareils ait des droits sur `device_access_policies(text)` et
`device_access_gating(text, text, text[])`, que la même commande `rportd migrate` accorde : les processus d’appareils
y lisent quels appareils nécessitent une approbation, afin de leur refuser les ports publics, et enregistrent, à la
connexion de chaque appareil, les groupes d’appareils soumis à approbation auxquels il correspond. D’ici là, le serveur
refuse d’activer les demandes d’accès.

### Mise à niveau vers la 0.52 {#upgrading-to-052}

La 0.52 ajoute les [connexions directes](/docs/devices/direct-connections/). `rportd migrate` ajoute les tables
`direct_connections`, `direct_devices` et `direct_reports`, la colonne `path` à `doors` et à `tunnel_connections`, et une
nouvelle version de `ingest_tunnel_connections`. Le rôle des appareils a besoin de droits sur deux nouvelles fonctions,
`device_entry_doors_path(text, text)` et `device_door_path(text, text)` : exécutez la commande avec `--grant-device-to`,
comme toujours.

Mettez d’abord à niveau les processus d’appareils. Tant que tous les nœuds ne sont pas en 0.52, un nœud plus ancien fait
passer par le serveur les connexions des tunnels entre appareils, et ne fait passer aucune connexion d’un tunnel qui passe
uniquement en direct. Les connexions directes ont besoin de `stun_servers` dans la
[section `[direct]`](/docs/devices/direct-connections/#on-your-own-server) de chaque nœud.

### Revenir de la 0.52 à la 0.51 {#going-back-from-052-to-051}

Un processus d’appareils en 0.51 refuse de démarrer tant que son rôle de base de données peut exécuter des fonctions qu’il
ne connaît pas, avec un message qui les nomme. Avant que le premier nœud ne revienne en arrière, retirez ces droits, en
tant que propriétaire des fonctions ou superutilisateur. Remplacez `procy_device` par le nom de votre rôle des appareils :

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors_path(text, text), device_door_path(text, text) FROM procy_device;
```

Remettez ensuite l’ancienne version sur un nœud après l’autre. Pour revenir à la nouvelle version, exécutez `rportd migrate`
avec `--grant-device-to`.

Les tunnels qui passent en direct si possible passent alors par le serveur. Les tunnels qui passent uniquement en direct, et
ceux depuis des pages web, s’arrêtent. Les réglages sont conservés et fonctionnent de nouveau quand vous revenez à la 0.52.

### Mise à niveau vers la 0.50 {#upgrading-to-050}

La 0.50 ajoute les [sauvegardes](/docs/devices/backups/), les emplacements de stockage en ajout seul et les emplacements
sans clé. `rportd migrate` ajoute les colonnes `add_only` et `keyless` à `storage_locations`, les tables
`storage_backups`, `storage_backup_runs`, `storage_backup_sets`, `storage_backup_objects`, `storage_backup_alerts` et
`storage_backup_reports`, et une nouvelle version de `device_storage_report`. Rien de nouveau pour le rôle des appareils.

Un nœud en 0.49 à côté d’un nœud en 0.50 ne lit aucune des nouvelles tables. Il ne connaît pas les emplacements en ajout
seul : les jetons qu’il crée pour eux permettent donc aux appareils de modifier et de supprimer des fichiers. Et il ne
crée aucun jeton pour les emplacements sans clé. Mettez à niveau tous les nœuds avant d’activer **Les appareils peuvent
seulement ajouter des fichiers** ou d’ajouter des sauvegardes.

### Revenir de la 0.50 à la 0.49 {#going-back-from-050-to-049}

La 0.49 démarre sur la base de données de la 0.50 sans SQL : remettez l’ancienne version sur un nœud après l’autre. Les
sauvegardes s’arrêtent, et les emplacements en ajout seul se comportent comme des emplacements ordinaires, comme
ci-dessus. Les sauvegardes déjà copiées restent dans le bucket.

### Mise à niveau vers la 0.49 {#upgrading-to-049}

La 0.49 ajoute les [copies et lecteurs cloud dans les profils d’appareils](/docs/devices/device-profiles/#cloud-storage).
`rportd migrate` ajoute la colonne `storage` à `device_profiles`, et `profile_id`, `profile_item_id` et `profile_folder` à
`storage_copies` et `storage_drives`. Rien de nouveau pour le rôle des appareils.

Tant que tous les nœuds ne sont pas en 0.49, un nœud en 0.48 permet encore de modifier ou de supprimer sur l’appareil les copies
et lecteurs cloud d’un profil ; un nœud en 0.49 les rétablit ensuite tels que le profil les définit.

### Revenir de la 0.49 à la 0.48 {#going-back-from-049-to-048}

La 0.48 démarre sur la base de données de la 0.49 sans SQL : remettez l’ancienne version sur un nœud après l’autre. Les copies et
lecteurs cloud créés par les profils restent en place et fonctionnent, mais ne suivent plus leur profil tant que vous n’êtes pas
revenu à la 0.49.

### Mise à niveau vers la 0.48 {#upgrading-to-048}

La 0.48 ajoute les [tunnels dans les profils d’appareils](/docs/devices/device-profiles/#tunnels). `rportd migrate` ajoute la colonne
`tunnels` à `device_profiles`, et `profile_id`, `profile_tunnel_id` et `profile_client_id` à `doors`. Rien de nouveau pour le
rôle des appareils.

Des nœuds en 0.47 à côté de nœuds en 0.48 ne posent aucun problème : ils relaient ces tunnels comme les autres, et laissent
intacts les tunnels d’un profil quand ils modifient celui-ci.

### Revenir de la 0.48 à la 0.47 {#going-back-from-048-to-047}

La 0.47 démarre sur la base de données de la 0.48 sans SQL : remettez l’ancienne version sur un nœud après l’autre. Les tunnels
créés par les profils restent en place et fonctionnent, mais ne suivent plus leur profil tant que vous n’êtes pas revenu à la 0.48.

### Mise à niveau vers la 0.47 {#upgrading-to-047}

La 0.47 ajoute les [profils d’appareils](/docs/devices/device-profiles/). `rportd migrate` ajoute leurs tables (`device_profiles`, `device_profile_groups`,
`device_profile_clients`, `device_settings`, `device_settings_status`).
Rien de nouveau pour le rôle des appareils : seuls les processus d’API utilisent ces tables. Les appareils connectés à un
processus d’appareils de la 0.46 ne reçoivent aucun réglage du serveur tant qu’ils ne se sont pas reconnectés à un
processus de la 0.47.

### Revenir de la 0.47 à la 0.46 {#going-back-from-047-to-046}

La 0.46 démarre sur la base de données de la 0.47 sans SQL : remettez l’ancienne version sur un nœud après l’autre. Les
appareils qui se connectent à la 0.46 appliquent ce que dit leur fichier de configuration. Les tables sont conservées
pour votre retour à la 0.47.

### Mise à niveau vers la 0.45 {#upgrading-to-045}

La 0.45 ajoute le [stockage partagé](/docs/remote-access/shared-storage/), le
[stockage Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage) et les
[fonctionnalités activées par les opérateurs](/docs/self-hosting/multi-tenancy/#operator-enabled-features).
`rportd migrate` ajoute leurs tables (`organization_features`, `feature_requests`, `shared_storage`,
`shared_storage_rules`, `shared_storage_sessions`, `procy_storage_orgs`, `procy_storage_logs`) et la fonction
`rport_operator_feature_requests(text)` pour la console des opérateurs, qu’il accorde aux rôles qui exécutent déjà les
lectures des opérateurs. Rien de nouveau pour le rôle des appareils : seuls les processus d’API utilisent ces tables.

La même migration active les enregistrements de bureau pour chaque organisation qui enregistre actuellement des bureaux
à distance, pour qu’ils continuent comme avant ; les autres organisations ont besoin qu’un opérateur les active.

Les nœuds en 0.44 à côté de nœuds en 0.45 ne lisent aucune des nouvelles tables : ils ne servent pas le stockage
partagé, et ils laissent les administrateurs activer l’enregistrement des bureaux sans les opérateurs. Mettez à jour
chaque nœud avant de proposer le stockage partagé.

### Revenir de la 0.45 à la 0.44 {#going-back-from-045-to-044}

La 0.44 démarre sur la base de données de la 0.45 sans SQL : installez l’ancienne version sur un nœud après l’autre. Le
stockage partagé s’arrête : les lecteurs des personnes ne reçoivent plus d’accès, et les copies et lecteurs cloud vers
celui-ci s’arrêtent. Si des appareils ont copié vers le stockage partagé, la 0.44 liste un emplacement de stockage
**Shared storage** (identifiant `shared`) sans bucket : laissez-le tel quel. Rien n’est supprimé, pas même dans le
stockage Procy, dont les suppressions attendent la 0.45. Les tables restent pour votre retour en 0.45.

### Mise à niveau vers la 0.44 {#upgrading-to-044}

La 0.44 ajoute le [stockage cloud](/docs/remote-access/cloud-storage/). `rportd migrate` ajoute ses tables (`storage_locations`,
`storage_copies`, `storage_drives`, `storage_status`, `storage_pushes`) et deux fonctions pour le rôle des appareils,
`device_storage_report(text, text, jsonb)` et `device_storage_request_push(text, text, text)`, que la même commande
accorde avec `--grant-device-to`. Tant qu’elles ne sont pas accordées, les processus d’appareils démarrent, ne conservent
aucun état signalé par les appareils et ne demandent aucun réglage aux processus d’API : les appareils ne reçoivent alors
les leurs que lorsqu’un processus d’API les envoie (lors d’une modification, et toutes les 30 minutes). Les clés de compte
de service ne sont transformées en jetons que dans les processus d’API, qui ont le coffre-fort.

Des nœuds en 0.43 à côté de nœuds en 0.44 ne posent aucun problème : ils ne lisent aucune des nouvelles tables. Les
appareils connectés à un processus d’appareils en 0.43 arrêtent leurs copies et leurs lecteurs cloud (rien n’est
supprimé) jusqu’à ce qu’ils se reconnectent à un processus en 0.44.

### Mise à niveau vers la 0.38 {#upgrading-to-038}

La 0.38 peut [enregistrer les bureaux à distance](/docs/remote-access/session-recording/#remote-desktops).
`rportd migrate` ajoute les tables `desktop_recording_parts` et `desktop_stores` (l’espace de stockage que voit chaque
nœud) et des colonnes aux tables des enregistrements ; aucune nouvelle fonction ni aucun nouveau droit pour le rôle des
appareils. Les images des enregistrements sont conservées hors de la base, dans
l’[espace de stockage](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept) défini par
`[recordings] desktop_store`, que tous les nœuds doivent partager. Mettez à jour tous les nœuds avant qu’un
administrateur n’active l’enregistrement des bureaux : le serveur refuse de l’activer tant qu’un nœud d’une version
antérieure tourne, ou qu’un nœud voit un autre espace de stockage.

Des nœuds en 0.37 à côté de nœuds en 0.38 ne nuisent pas aux enregistrements de bureau : ils les affichent comme des
enregistrements sans contenu, n’en rejouent rien, n’en comptent rien dans les limites des terminaux, et leur
conservation supprime leurs lignes (la 0.38 supprime les fichiers restants un jour plus tard). En revanche, ils ouvrent
les bureaux sans les enregistrer, même là où les bureaux doivent être enregistrés : c’est pourquoi le paramètre attend
que tous les nœuds soient à jour.

La 0.38 ajoute aussi les approbations d’un
[bureau à distance enregistré](/docs/remote-access/access-requests/#recorded-remote-desktop-only) ou des deux (sessions
enregistrées) : la colonne `recorded_kind` des règles des groupes d’appareils, avec un déclencheur qui la vide lorsque
`recorded_terminal_only` est désactivé. Elles ne peuvent être choisies qu’une fois que tous les nœuds tournent en 0.38.
Un nœud en 0.37 ne laisse rien passer pour elles et lit un groupe de bureaux enregistrés, ou des deux, comme un groupe
de terminaux enregistrés uniquement ; lorsqu’il modifie un tel groupe, le type est conservé, sauf s’il désactive le
paramètre. Là où les groupes d’un appareil n’autorisent aucun terminal enregistré (bureaux enregistrés uniquement, ou
rien dans l’ensemble), la 0.38 met fin, dans la minute, aux approbations d’un terminal enregistré et annule leurs
demandes, y compris celles faites par un nœud en 0.37.

### Revenir de la 0.44 à la 0.43 {#going-back-from-044-to-043}

La 0.43 démarre sur la base de données de la 0.44 une fois que le rôle des appareils n’a plus le droit d’exécuter les
fonctions de stockage cloud de la 0.44 (un processus d’appareils en 0.43 refuse de démarrer avec une fonction qu’il ne
connaît pas) :

```sql
-- Revenir de la 0.44 à la 0.43 : à exécuter en tant que propriétaire du schéma
REVOKE EXECUTE ON FUNCTION device_storage_report(text, text, jsonb),
  device_storage_request_push(text, text, text) FROM procy_device;
```

Remettez ensuite l’ancienne version nœud après nœud, comme pour une mise à niveau. Les appareils en 0.44 qui se
connectent à un nœud en 0.43 arrêtent toutes leurs copies vers le stockage cloud et tous leurs lecteurs cloud, y compris
ceux qui utilisent l’accès Google propre de l’appareil. Rien n’est supprimé : les fichiers déjà copiés restent où ils
sont, et les appareils conservent les index des copies et les caches des lecteurs, avec les fichiers qui n’avaient pas
encore été envoyés. Les tables de stockage restent en place pour votre retour en 0.44
(`rportd migrate --grant-device-to procy_device` accorde de nouveau les fonctions) ; les appareils reprennent alors là
où ils s’étaient arrêtés.

### Revenir de la 0.42 à la 0.41 {#going-back-from-042-to-041}

La 0.41 démarre et fonctionne sur la base de données de la 0.42 sans aucun SQL : remettez l’ancienne version nœud
après nœud, comme pour une mise à niveau. Retirez d’abord `resume` de la section `[connect]` si vous l’avez défini : la
0.41 ne connaît pas ce paramètre et ne démarre pas avec. Les connexions se terminent de nouveau à la moindre coupure, et
les tunnels ouverts sur le site web ou par l’API sont perdus lorsqu’un processus d’appareils redémarre.

### Revenir de la 0.41 à la 0.40 {#going-back-from-041-to-040}

La 0.40 démarre et fonctionne sur la base de données de la 0.41 sans aucun SQL : remettez l’ancienne version nœud
après nœud, comme pour une mise à niveau. Tant que vous êtes de nouveau en 0.40, tous les e-mails sont en anglais et la
langue de l’organisation ne peut être ni vue ni modifiée ; elle est conservée pour votre retour en 0.41.

### Revenir de la 0.40 à la 0.39 {#going-back-from-040-to-039}

La 0.40 conserve les tags et les libellés des appareils sur le serveur, et sa migration fait en sorte que la base de
données les conserve aussi. La 0.39 démarre et fonctionne sur cette base sans aucun SQL : remettez l’ancienne version
nœud après nœud, comme pour une mise à niveau. Ce qui change tant que vous êtes de nouveau en 0.39 :

* Les tags et les libellés restent tels que Procy les a. Les appareils ne peuvent pas les modifier, et les modifier sur
  le site web ou par l’API répond « ok » mais ne change rien. Prévoyez les changements de tags pour votre retour en 0.40.
* La 0.39 ne connaît pas la règle `label` : un groupe d’appareils qui en contient une ne correspond à aucun appareil,
  et enregistrer un tel groupe en 0.39 supprime la règle. Notez ces groupes avant de revenir en arrière, et redéfinissez
  leurs règles en 0.40.
* Les nouveaux points de terminaison (`/clients/{id}/access`, `/client-groups/preview`, l’ajout d’un appareil à un
  groupe, les membres et les groupes d’appareils des groupes d’utilisateurs) répondent 404, et le site web masque ce qui
  en a besoin.

Revenir ensuite à la nouvelle version ne demande rien non plus. Des nœuds de versions différentes se comportent de la
même façon pendant la minute que dure une mise à niveau : un changement de tag traité par un nœud en 0.39 est perdu.

### Revenir de la 0.38 à la 0.37 {#going-back-from-038-to-037}

1. Avant que le premier nœud ne revienne en arrière, passez l’enregistrement des bureaux sur **Désactivé** dans chaque
   organisation où il est actif, ou prévenez leurs administrateurs : la 0.37 n’enregistre pas les bureaux et les ouvre
   sans les enregistrer, quel que soit le paramètre.
2. Arrêtez tous les nœuds en 0.38, puis exécutez ceci en tant que propriétaire du schéma (le rôle qui exécute
   `rportd migrate`), pour toutes les organisations à la fois, avant de démarrer le moindre nœud en 0.37. Les nœuds
   étant arrêtés, personne ne demande ni n’approuve quoi que ce soit entre le SQL et la 0.37. La 0.37 ne connaît pas
   les approbations d’un bureau enregistré ni celles de sessions enregistrées : le SQL met fin à celles qui sont en
   cours et annule celles qui sont en attente. Un groupe d’appareils qui autorisait les bureaux enregistrés, ou les
   deux, devient un groupe qui autorise uniquement les terminaux enregistrés, le réglage le plus restrictif que
   connaisse la 0.37. Pour qu’aucune approbation n’autorise un terminal là où seul un bureau était autorisé, il met
   aussi fin aux approbations en cours de l’appareil et d’un terminal enregistré, et annule leurs demandes en attente,
   dans les organisations qui ont un groupe de bureaux enregistrés uniquement. Les personnes concernées refont leur
   demande. Les tables imposent la sécurité au niveau des lignes à leur propriétaire aussi : la transaction la lève donc
   pour ses propres instructions, puis la rétablit :

   ```sql
   -- Revenir de la 0.38 à la 0.37 : à exécuter en tant que propriétaire du schéma
   BEGIN;
   ALTER TABLE access_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies NO FORCE ROW LEVEL SECURITY;
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.37', end_reason = 'revoked'
    WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'approved' AND ended_at IS NULL
      AND ends_at > now();
   UPDATE access_requests SET state = 'cancelled', ended_at = now(), ended_by = 'going back to 0.37'
    WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'pending';
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.37', end_reason = 'revoked'
    WHERE kind IN ('device', 'recorded_terminal') AND state = 'approved' AND ended_at IS NULL AND ends_at > now()
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies
                         WHERE recorded_terminal_only AND recorded_kind = 'recorded_desktop');
   UPDATE access_requests SET state = 'cancelled', ended_at = now(), ended_by = 'going back to 0.37'
    WHERE kind IN ('device', 'recorded_terminal') AND state = 'pending'
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies
                         WHERE recorded_terminal_only AND recorded_kind = 'recorded_desktop');
   UPDATE access_request_policies SET recorded_kind = '' WHERE recorded_kind <> '';
   ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies FORCE ROW LEVEL SECURITY;
   COMMIT;
   ```

   Ne choisissez plus les bureaux enregistrés pour un groupe d’appareils avant d’être revenu à la nouvelle version.

3. Installez la 0.37 sur chaque nœud, puis démarrez-les. Ne démarrez jamais un nœud en 0.37 sur une base de la 0.38
   avant que le SQL ci-dessus n’ait été exécuté : la 0.37 lit un groupe de bureaux enregistrés uniquement comme un
   groupe de terminaux enregistrés uniquement, et y laisserait passer les terminaux. Rien d’autre ne doit changer dans
   Postgres : la 0.37 ignore les nouvelles colonnes et tables, conserve le réglage des bureaux tel quel lorsqu’un
   administrateur modifie celui des terminaux, et affiche les enregistrements de bureau comme des enregistrements sans
   contenu. Sa conservation supprime leurs lignes à leur échéance.
4. Les images restent dans l’espace de stockage. La 0.37 ne les lit ni ne les supprime. Pour les supprimer, supprimez
   `desktop/` dans l’espace de stockage (le répertoire ou le bucket) ; pour les garder en vue de votre retour à la
   nouvelle version, laissez-les. De retour en 0.38, les fichiers sans ligne sont supprimés un jour plus tard, les
   autres se rejouent comme avant.

### Mise à niveau vers la 0.36 {#upgrading-to-036}

La 0.36 ajoute la
[bascule pour les tunnels entre appareils](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices),
les [approbations d’un terminal enregistré uniquement](/docs/remote-access/access-requests/#recorded-terminal-only) et
l’[accès des agents](/docs/automation/agent-access/). `rportd migrate` ajoute leurs tables, la colonne `kind` des
demandes d’accès et le paramètre `recorded_terminal_only` des groupes d’appareils. Un processus d’appareils reçoit deux
nouvelles fonctions, `device_door_members` et `device_member_entry_doors`, accordées avec `--grant-device-to`. Elles
sont facultatives : sans elles, un processus d’appareils sert chaque tunnel par son premier appareil d’entrée et de
sortie uniquement, et le signale une fois dans son journal. L’ordre :

1. Exécutez `rportd migrate --grant-device-to ROLE` avec la nouvelle version.
2. Mettez à jour tous les nœuds, en commençant par le nœud d’amorçage. Ne redémarrez pas entre-temps un nœud de
   l’ancienne version : une fois les fonctions accordées, son processus d’appareils refuse de démarrer tant qu’il n’est
   pas mis à jour.
3. Seulement ensuite, donnez à un tunnel un deuxième appareil d’entrée ou de sortie, exigez des terminaux enregistrés
   pour un groupe d’appareils ou activez l’accès des agents. Un nœud en 0.35 ne sert que le premier appareil d’entrée et
   de sortie d’un tunnel, ne connaît pas le paramètre d’un groupe d’appareils (il y laisse passer une approbation de
   l’appareil) et n’a pas d’accès des agents.

Lorsqu’un opérateur de la plateforme modifie les agents d’une organisation, leurs jetons ou les outils qui leur sont
publiés, les administrateurs de l’organisation en sont informés par e-mail, comme pour le jeton d’API d’un compte de
service.

### Revenir de la 0.36 à la 0.35 {#going-back-from-036-to-035}

Suivez ces étapes dans cet ordre :

1. Avant que le premier nœud ne revienne en arrière, exécutez ceci en tant que propriétaire du schéma (le rôle qui
   exécute `rportd migrate`), pour toutes les organisations à la fois. La 0.35 laisse passer une approbation de
   l’appareil sur tous les appareils et ne connaît pas les agents IA : le SQL met donc fin aux approbations de
   l’appareil en cours dans les organisations où un groupe d’appareils exige uniquement des terminaux enregistrés (ces
   approbations valaient pour un terminal enregistré), désactive ce paramètre, met fin aux approbations des agents,
   annule leurs demandes et désactive l’accès des agents. Les approbations d’un terminal enregistré sont conservées et ne
   laissent rien passer en 0.35. Les agents, leurs jetons et leurs outils sont conservés pour votre retour à la nouvelle
   version. Les tables imposent la sécurité au niveau des lignes à leur propriétaire aussi : la transaction la lève donc
   pour ses propres instructions, puis la rétablit :

   ```sql
   -- Revenir de la 0.36 à la 0.35 : à exécuter en tant que propriétaire du schéma
   BEGIN;
   ALTER TABLE access_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_settings NO FORCE ROW LEVEL SECURITY;
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.35', end_reason = 'revoked'
    WHERE kind = 'device' AND state = 'approved' AND ended_at IS NULL AND ends_at > now()
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies WHERE recorded_terminal_only);
   UPDATE access_request_policies SET recorded_terminal_only = false WHERE recorded_terminal_only;
   UPDATE access_requests r SET ended_at = now(), ended_by = 'going back to 0.35', end_reason = 'revoked'
    WHERE r.state = 'approved' AND r.ended_at IS NULL AND r.ends_at > now()
      AND (r.requested_by LIKE 'agent:%/%'
           OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = r.tenant_id AND a.request_id = r.id));
   UPDATE access_requests r SET state = 'cancelled'
    WHERE r.state = 'pending'
      AND (r.requested_by LIKE 'agent:%/%'
           OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = r.tenant_id AND a.request_id = r.id));
   UPDATE agent_settings SET enabled = false, updated_at = now(), updated_by = 'going back to 0.35' WHERE enabled;
   ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_settings FORCE ROW LEVEL SECURITY;
   COMMIT;
   ```

   Ne réactivez ni l’accès des agents ni ce paramètre avant que les nœuds ne tournent en 0.35.

2. Retirez au rôle des appareils ses droits sur les fonctions arrivées avec la bascule, en tant que propriétaire des
   fonctions ou superutilisateur, avant que le premier nœud ne revienne en arrière. Un processus d’appareils en 0.35
   refuse de démarrer tant que son rôle peut les exécuter. Remplacez `procy_device` par le nom de votre rôle des
   appareils :

   ```sql
   REVOKE EXECUTE ON FUNCTION device_door_members(text, text[]), device_member_entry_doors(text, text) FROM procy_device;
   ```

   À partir de là, les processus d’appareils en 0.36 qui tournent encore ne servent plus que le premier appareil
   d’entrée de chaque tunnel entre appareils : passez donc tout de suite à l’étape suivante.

3. Installez la 0.35 sur chaque nœud, l’un juste après l’autre.

Les tunnels conservent leur premier appareil d’entrée et de sortie ; les autres sont conservés dans `door_members` et
ignorés. Sur chaque nœud, avec la 0.36 encore installée, ramenez aussi les fichiers SQLite de son répertoire de données
à l’ancienne version (cela ne change rien dans Postgres) :

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

Là où un nœud fait tourner des processus d’API et d’appareils séparés, utilisez le fichier de configuration du
processus d’appareils : c’est son répertoire de données qui contient les fichiers.

Pour revenir à la nouvelle version, exécutez de nouveau `rportd migrate` avec `--grant-device-to` avant de démarrer la
0.36, et réactivez ce que vous avez désactivé.

Avec SQLite, voir [revenir de la 0.36 à la 0.35](/docs/self-hosting/quick-start/#going-back-from-036-to-035).

### Revenir de la 0.35 à la 0.34 {#going-back-from-035-to-034}

Suivez ces étapes dans cet ordre :

1. Désactivez les demandes d’accès pour chaque groupe d’appareils : supprimez chaque règle de demande d’accès, dans
   l’interface web ou avec `DELETE /api/v1/access-requests/policies/{group_id}`. La 0.34 ne vérifie pas les
   approbations, et les règles ne sont pas conservées pour votre retour à la nouvelle version.
2. Si `[oidc]` liste plusieurs fournisseurs, remettez d’abord la configuration à fournisseur unique, comme décrit dans
   [revenir en arrière sur un cluster](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster).
3. Retirez au rôle des appareils ses droits sur les fonctions arrivées avec les demandes d’accès, en tant que
   propriétaire des fonctions ou superutilisateur, avant que le premier nœud ne revienne en arrière. Remplacez
   `procy_device` par le nom de votre rôle des appareils :

   ```sql
   REVOKE EXECUTE ON FUNCTION device_access_policies(text) FROM procy_device;
   REVOKE EXECUTE ON FUNCTION device_access_gating(text, text, text[]) FROM procy_device;
   ```

4. Installez la 0.34 sur chaque nœud, l’un juste après l’autre.

Un processus d’appareils en 0.35.0 laisse les fichiers SQLite de son répertoire de données dans un état que la 0.34
peut ouvrir. Celui de la 0.35.0-rc.1 migrait `api_sessions.db`, et la 0.34 s’arrête alors au démarrage avec
`failed to open …/api_sessions.db: failed to migrate DB to the latest version: file does not exist`. Sur ces nœuds,
avant de démarrer la 0.34, exécutez, avec la 0.35 encore installée :

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
```

Cela ne modifie que les fichiers SQLite du répertoire de données, pas Postgres. Un processus d’appareils ne conserve
aucune session dans ce fichier : supprimer `api_sessions.db` et ses fichiers `-wal` et `-shm` fonctionne aussi.

Pour revenir à la nouvelle version, exécutez `rportd migrate` avec `--grant-device-to` avant de démarrer la 0.35, et
mettez à jour les nœuds l’un juste après l’autre : dès que la commande a été exécutée, un processus d’appareils en 0.34
qui redémarre refuse de démarrer tant que son nœud ne tourne pas en 0.35. Redéfinissez les règles de demande d’accès.

Avec SQLite, voir [revenir de la 0.35 à la 0.34](/docs/self-hosting/quick-start/#going-back-from-035-to-034).

### Revenir de la 0.34 à la 0.33 {#going-back-from-034-to-033}

En 0.33, les tunnels entre appareils sont désactivés, sauf indication contraire dans `rportd.conf`. Si vous les
utilisez, définissez d’abord `enabled = true` dans `[doors]` sur chaque nœud. Il en va de même pour `rport.conf` sur un
appareil dont le client revient à la 0.33. Les tunnels que vous avez créés sont conservés dans tous les cas.

### Revenir de la 0.33 ou d’une version ultérieure à la 0.32 {#going-back-from-033-or-later-to-032}

Si `rportd.conf` contient `enabled = true` dans `[doors]`, retirez-le d’abord sur chaque nœud : avec Postgres, la 0.32
ne démarre pas avec ce paramètre. Si vous ne l’avez jamais défini, il n’y a rien à changer : en 0.32, les tunnels entre
appareils sont désactivés.

Un processus d’appareils en 0.32 refuse de démarrer tant que son rôle de base de données peut exécuter des fonctions
qu’il ne connaît pas, avec un message qui les nomme. Avant que le premier nœud ne revienne en arrière, retirez ces
droits, en tant que propriétaire des fonctions ou superutilisateur. Remplacez `procy_device` par le nom de votre rôle
des appareils :

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors(text, text), device_door(text, text), device_client_node(text, text)
  FROM procy_device;
```

Si vous venez de la 0.36 ou d’une version ultérieure, retirez aussi les droits indiqués pour le
[retour à la 0.35](#going-back-from-036-to-035).

Pour revenir à la nouvelle version, exécutez de nouveau `rportd migrate` avec `--grant-device-to` avant de démarrer la
0.33.

### Revenir de la 0.32 à la 0.31 {#going-back-from-032-to-031}

Un processus d’appareils en 0.31 refuse de démarrer tant que son rôle de base de données peut exécuter des fonctions
qu’il ne connaît pas, avec un message qui les nomme. Avant que le premier nœud ne revienne en arrière, retirez ces
droits, en tant que propriétaire des fonctions ou superutilisateur. Remplacez `procy_device` par le nom de votre rôle
des appareils :

```sql
REVOKE EXECUTE ON FUNCTION device_public_ports(text), ingest_port_openers(jsonb) FROM procy_device;
```

La 0.31 ne connaît pas le paramètre des [ports publics](/docs/self-hosting/fine-tuning-the-server/#public-ports) : les
ports d’une organisation réglée sur Désactivé ou sur Avec une liste d’IP peuvent de nouveau s’ouvrir à tout le monde.
Pour revenir à la nouvelle version, exécutez de nouveau `rportd migrate` avec `--grant-device-to` avant de démarrer la
0.32.

Avec SQLite, la 0.31 ne démarre pas sur une base de données que la 0.32 a modifiée. Restaurez le répertoire de données
à partir d’une sauvegarde faite avant la mise à niveau.

## Le coffre-fort {#the-vault}

```toml
[vault]
  ## "kms" ou "local" (obligatoire avec Postgres)
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"
  ## pour "kms" :
  #kms_key = "projects/<project>/locations/<location>/keyRings/<ring>/cryptoKeys/<key>"
```

Chaque locataire reçoit sa propre clé de coffre-fort aléatoire, stockée dans Postgres et chiffrée par une clé de
32 octets issue d’un fichier local (`local` : hexadécimal ou base64 ; créez-en une avec `openssl rand -hex 32`) ou par
une clé Google Cloud KMS (`kms`, avec les identifiants par défaut de l’application Google, qui doivent avoir les droits
de chiffrement et de déchiffrement sur la clé). Le coffre-fort ne demande aucune phrase secrète et ne peut pas être
verrouillé.

{{< hint type=important >}}
**Sauvegardez la clé de chiffrement.** Perdre le fichier de clé ou la clé KMS, c’est perdre le coffre-fort de tous les locataires.
{{< /hint >}}

## Passer un serveur autonome à Postgres {#move-a-standalone-server-to-postgres}

`rportd import` copie les données d’un serveur autonome **arrêté** dans un locataire. Elle ne fait que lire la source,
et refuse un répertoire de données encore utilisé par un serveur en marche. Importez avant de démarrer les serveurs
Postgres (ou pendant qu’ils sont arrêtés) : des connexions et des écritures dans le coffre-fort pendant une importation
peuvent entrer en conflit avec les identifiants importés.

```shell
rportd import -c /etc/rport/rportd.conf \
  --from /var/lib/rport --from-config /etc/rport/rportd.conf.sqlite \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport' \
  --with-history --dry-run
```

* `-c` est la configuration du serveur Postgres ; `--from`, l’ancien répertoire de données ; `--from-config`, l’ancien
  fichier de configuration. Les utilisateurs et les identifiants des clients sont lus depuis les anciens paramètres
  d’authentification (fichiers d’authentification, `auth`, ou tables `[database]` avec SQLite).
* `--tenant` (`default` par défaut) est le locataire dans lequel importer. Avec `--dsn` (le propriétaire du schéma), il
  est créé s’il n’existe pas.
* `--with-history` copie aussi les tâches, le journal d’audit, les données de supervision et les notifications.
* `--dry-run` lit et vérifie tout et affiche les totaux, mais n’écrit rien.
* Les valeurs du coffre-fort sont déchiffrées avec l’ancienne phrase secrète et chiffrées avec la nouvelle clé du
  locataire. Passez la phrase secrète dans `RPORT_VAULT_PASSPHRASE`, ou avec `--vault-passphrase-stdin` sur la première
  ligne de l’entrée standard.

L’importation s’exécute en une seule transaction et affiche, pour chaque type de données, combien de lignes elle a
lues, ajoutées, trouvées déjà présentes et ignorées, avec les raisons. La relancer n’ajoute rien de nouveau. Les
identifiants des clients, leurs identifiants de connexion, les mots de passe, les jetons d’API et les identifiants des
tâches sont conservés : les clients et les utilisateurs continuent donc sans aucun changement. Les utilisateurs
conservent aussi leurs propres clés SSH, sauf si le locataire a déjà un autre utilisateur de ce nom.

Les entrées intégrées de la bibliothèque (comme `client-update` et `os-updates`) existent une fois par locataire.
L’importation ne copie pas une entrée intégrée que le locataire possède déjà ; elle fait pointer les planifications et
les tâches qui l’utilisent vers l’entrée du locataire et liste les identifiants qu’elle a ainsi associés. Vos propres
entrées de bibliothèque conservent leurs identifiants.

## Faire tourner plusieurs nœuds {#run-several-nodes}

Plusieurs nœuds peuvent partager une même base de données et servir les mêmes utilisateurs, organisations, appareils
et données, derrière un répartiteur de charge. Les nœuds ne se répliquent pas de données entre eux : la base de données
est le seul état partagé, et tous les nœuds exécutent le même binaire.

### Ce que les nœuds partagent {#what-the-nodes-share}

Donnez à chaque nœud :

* le même `[api] jwt_secret`, pour qu’un jeton émis par un nœud soit accepté par les autres ;
* le même `[server] key_seed`, pour que les appareils voient la même empreinte quel que soit le nœud qu’ils atteignent ;
* la même clé de chiffrement du coffre-fort (la même `kms_key`, ou le même fichier de clé) ;
* la même `[server] url`, les adresses publiques des appareils que l’appairage communique ;
* les mêmes `purge_disconnected_clients` et `keep_disconnected_clients` (les limites d’appareils sont calculées avec
  eux) ;
* le même fuseau horaire (`TZ`) : les planifications se déclenchent à l’heure cron du fuseau du nœud ;
* le même espace de stockage des enregistrements de bureau (serveur 0.38.0 et ultérieur) : le même `[recordings]
  desktop_bucket`, ou un `desktop_directory` qui est un seul et même répertoire partagé par tous les nœuds (voir
  [où sont conservés les enregistrements de bureau](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept)) ;
* son **propre** `[cluster] node_id`. Deux nœuds ayant le même identifiant revendiqueraient tous deux les mêmes clients.

### Rôles des nœuds {#node-roles}

`[storage] role` définit ce que sert un processus :

| Rôle | Sert | Connexion à la base |
| --- | --- | --- |
| `all` (par défaut) | l’API, l’interface web et l’écoute des clients | le rôle applicatif |
| `api` | l’API et l’interface web ; pas d’écoute des clients | le rôle applicatif |
| `device` | l’écoute des clients uniquement (`[api] address` doit être vide) | le rôle des appareils |

Un **processus d’appareils** se connecte avec le rôle restreint des appareils : il ne peut qu’appeler les fonctions
dont les appareils ont besoin (vérification des identifiants, fiches des clients, règles des tunnels, fonctions
d’ingestion), jamais lire les utilisateurs, les jetons, les sessions ou le coffre-fort. Ce que les appareils
remontent va dans une file d’envoi locale (`outbox.db` dans son répertoire de données) et est envoyé à la base par
lots : rien n’est perdu lorsque la base est brièvement injoignable. Un processus d’appareils n’a besoin ni de
`jwt_secret` ni de `[vault]`. Une intrusion par l’écoute des clients aboutit dans un processus qui ne peut pas lire les
comptes.

Les petits clusters peuvent faire tourner un seul processus `all` par nœud. Pour l’isolation la plus forte, faites
tourner sur chaque nœud deux processus du même binaire, sous des utilisateurs système différents avec des connexions
différentes à la base : un processus `api` et un processus `device`, tous deux avec le même `node_id`.

### Appels entre nœuds {#peer-calls}

Sans appels entre nœuds, **un seul** nœud peut accepter les connexions des clients. Faites-le tourner avec
`role = "all"` et tous les autres nœuds avec `role = "api"`. Le nœud `all` détient un bail dans la base de données ; un
second nœud `all` refuse de démarrer (« node … accepts the client connections of this database ») tant que le premier
n’est pas arrêté depuis une minute. Les nœuds d’API répondent « client is not connected » pour le travail sur les
clients (commandes, scripts, tunnels) : envoyez donc ce travail au nœud `all`.

Avec les appels entre nœuds, un nombre quelconque de nœuds acceptent des clients, et chaque processus d’API peut
travailler sur chaque client : il cherche dans la base le nœud qui détient la connexion du client et lui transmet le
travail (commandes et scripts avec sortie en direct, téléversements, tunnels, vérifications de ports, état des mises à
jour, tags et libellés). Les nœuds s’appellent entre eux en HTTPS avec TLS mutuel :

```toml
[cluster]
  node_id = "node-1"
  region = "us-central1"            # à titre indicatif
  ## L'adresse où les autres nœuds joignent ce processus (processus avec écoute des clients uniquement).
  peer_address = "10.20.0.5:7443"
  #peer_listen = "0.0.0.0:7443"     # l'adresse d'écoute, si ce n'est pas peer_address
  trust_domain = "rport"            # par défaut
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/node.crt"
  key_file = "/etc/rport/peer/node.key"
```

Les appels entre nœuds sont actifs lorsque les fichiers de certificat sont définis. Tous les certificats proviennent
d’une même autorité de certification et portent l’identifiant du nœud et les rôles du processus sous forme d’URI
`spiffe://<trust_domain>/role/<role>/node/<node_id>` : le rôle `api` pour un processus qui fait des appels, `device`
pour un processus qui y répond, et les deux pour un processus `all`. Un processus ne répond qu’aux appelants ayant le
rôle `api` : un processus d’appareils ne peut donc pas faire exécuter de commandes à d’autres nœuds, et un appelant
vérifie que le certificat qui répond est celui du `device` du nœud que la base désigne. Les fichiers de certificat sont
relus lorsqu’ils changent : des certificats de courte durée peuvent donc être renouvelés sans redémarrage.

L’émission des certificats relève de votre déploiement. Pour le développement et les tests, `rportd cluster ca` et
`rportd cluster cert` créent une autorité de certification et des certificats de nœud. Toujours pour le développement
uniquement, `peer_secret_file` (un secret partagé d’au moins 16 caractères) avec `insecure_dev = true` remplace les
certificats : HTTP en clair, et quiconque détient le secret peut se faire passer pour n’importe quel rôle. Ne rendez le
port des appels entre nœuds accessible qu’aux nœuds du cluster.

### Un processus d’API et un processus d’appareils {#an-api-process-and-a-device-process}

Les deux moitiés d’un même nœud, qui partagent `node_id`, `key_seed` et l’autorité de certification. Le processus
d’API :

```toml
[server]
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-api"

[api]
  address = "0.0.0.0:3000"
  base_url = "https://procy.example.com"
  jwt_secret = "…"
  doc_root = "/opt/procy/docroot"
  trusted_proxies = ["10.0.0.0/8"]

[storage]
  backend = "postgres"
  dsn_file = "/etc/rport/api-dsn"
  role = "api"

[vault]
  key_provider = "kms"
  kms_key = "projects/…/cryptoKeys/…"

[cluster]
  node_id = "node-1"
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/api.crt"
  key_file = "/etc/rport/peer/api.key"
```

Le processus d’appareils :

```toml
[server]
  address = "0.0.0.0:8080"
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-device"
  ## le nom public propre à ce nœud : les tunnels ouverts ici sont joints par ce nom
  tunnel_host = "node-1.connect.example.com"
  used_ports = ['20000-30000']

[api]
  address = ""

[storage]
  backend = "postgres"
  dsn_file = "/etc/rport/device-dsn"
  role = "device"

[cluster]
  node_id = "node-1"
  peer_address = "10.20.0.5:7443"
  peer_listen = "0.0.0.0:7443"
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/device.crt"
  key_file = "/etc/rport/peer/device.key"
```

Si vous activez le [comptage ou la facturation](/docs/self-hosting/payment-provider/), définissez `[metering]` et
`[billing]` dans les deux processus : les processus d’appareils comptent eux aussi les octets des tunnels et appliquent
les limites de transfert.

### Répartiteur de charge {#load-balancer}

Utilisez deux noms d’hôte, par exemple `procy.example.com` pour l’interface web et l’API, et `connect.example.com` pour
les appareils.

* **L’interface web et l’API** vont vers les processus d’API (ou `all`). Gardez-les près de la base de données : une
  requête d’API enchaîne de nombreuses requêtes SQL, si bien qu’un processus d’API situé dans une autre région est
  beaucoup plus lent.
* **Les appareils** vont vers les processus d’appareils (ou `all`) de chaque région. Les connexions des appareils sont
  des websockets de longue durée : réglez le délai d’expiration du backend bien au-dessus du keepalive du client, et
  videz les connexions progressivement lorsqu’un nœud disparaît. Les appareils se reconnectent d’eux-mêmes à un autre
  nœud.
* **TLS** se termine au répartiteur de charge ; indiquez ses adresses dans `trusted_proxies` des processus d’API.
  Derrière un répartiteur de charge, tous les appareils semblent venir de ses adresses : définissez donc
  `max_failed_login = 0` dans `[server]` des processus d’appareils, sinon le mauvais mot de passe d’un seul appareil
  bannit tout le monde (voir [sécuriser le serveur](/docs/self-hosting/securing-the-server/)).
* **Les tunnels** contournent le répartiteur de charge : un tunnel de port se joint au `tunnel_host` du nœud qui le
  détient, avec son port ; donnez donc à chaque nœud d’appareils son propre nom public et ouvrez ses `used_ports` dans
  le pare-feu. Les ports sont attribués par nœud. Les
  [tunnels sur sous-domaines](/docs/remote-access/tunnels-on-subdomains/) ne sont pas encore configurés par nœud.

Une partie de l’état reste dans le processus d’API qui l’a créé. Si plusieurs processus d’API servent l’interface web,
le répartiteur de charge doit envoyer les requêtes d’un utilisateur toujours au même processus (affinité de session)
pour :

* la connexion à deux facteurs : le code envoyé à la connexion n’est connu que du processus qui l’a envoyé ;
* les tentatives de connexion et les bannissements : chaque processus compte de son côté les connexions échouées ;
* les codes d’appairage des appareils ;
* la sortie en direct des tâches dans l’interface web (websockets) et les téléversements en cours.

### Comment les nœuds restent synchronisés {#how-the-nodes-stay-in-sync}

* **Caches.** Chaque nœud garde en cache les clients et les sessions d’API. Une modification sur un nœud atteint les
  autres en une seconde environ, grâce à un flux de modifications dans la base de données (`NOTIFY` et interrogation
  périodique). Une session révoquée sur un nœud (déconnexion, changement de mot de passe, utilisateur supprimé) est
  refusée par les autres. Un nœud qui ne parvient pas à lire un client ou une planification modifiés réessaie toutes
  les quelques secondes jusqu’à y parvenir.
* **Travail en arrière-plan.** Les nettoyages, l’élagage de la bibliothèque, les agrégations du comptage et les tâches
  de facturation tournent sur un seul nœud à la fois : un nœud prend un bail dans la base et le renouvelle ; lorsqu’il
  s’arrête, un autre prend le relais en un intervalle et demi environ.
* **Planifications.** Chaque nœud connaît toutes les planifications. Chaque exécution est enregistrée dans la base
  avant de commencer : elle ne démarre donc qu’une fois, quel que soit le nombre de nœuds censés la lancer. Sans appels
  entre nœuds, seul le nœud `all` lance les exécutions.
* **Appareils connectés.** Les processus d’appareils enregistrent chaque connexion dans la base et la renouvellent
  toutes les 20 secondes. Un appareil qui se connecte à un second nœud remplace sa session précédente. Lorsqu’un nœud
  s’arrête sans prévenir, ses appareils apparaissent déconnectés en une minute environ.
* **Redémarrage d’un nœud.** Ses appareils se reconnectent au bout de 5 à 16 secondes environ, éventuellement à un
  autre nœud. Le travail destiné à un appareil qui a perdu sa connexion il y a moins de 30 secondes environ (commandes,
  scripts, tunnels, téléversements, terminaux) l’attend jusqu’à 20 secondes environ, et échoue avec « client is not
  connected » si l’appareil met plus longtemps. Une commande qui a pu atteindre l’appareil n’est jamais envoyée deux
  fois : si la connexion entre les nœuds se rompt avant la réponse, l’erreur indique qu’on ne sait pas si la commande a
  été exécutée.
* **Tunnels après un redémarrage.** Les tunnels d’un appareil reviennent lorsqu’il se reconnecte, au nœud redémarré ou
  à un autre : le nœud les lit dans la base de données, et un processus d’appareils aussi dans sa file d’envoi, de
  sorte qu’un tunnel fermé juste avant le redémarrage reste fermé. Chacun est vérifié de nouveau comme s’il était ouvert
  maintenant (voir
  [lorsque l’appareil se reconnecte](/docs/remote-access/managing-tunnels/#when-the-device-reconnects)). Les nœuds en
  0.41 et antérieurs ne le font pas ; un cluster qui mélange les deux ne rétablit les tunnels que sur les nœuds les plus
  récents. Cela ne demande ni migration ni nouveau droit pour le rôle des appareils. Un processus d’appareils envoie sa
  file d’envoi avant de s’arrêter, et ne confirme la fermeture d’un tunnel qu’une fois celle-ci enregistrée dans la
  base. Son fichier de file d’envoi reçoit un index des états des clients au premier démarrage ; la 0.41 peut toujours
  utiliser ce fichier. Tant que le cluster a des nœuds des deux versions, ne déplacez pas d’appareils d’une
  organisation à une autre : un tunnel écrit par la 0.41 n’enregistre pas son organisation, si bien qu’un nœud plus
  récent pourrait le rouvrir dans la nouvelle organisation de l’appareil.

### Exploiter un cluster {#operating-a-cluster}

* **Les transactions longues retardent tous les nœuds.** Une transaction restée ouverte dans la base (une session
  `psql` inactive qui a modifié quelque chose, une longue importation) retarde le flux de modifications jusqu’à sa fin ;
  les nœuds consignent un avertissement. Définissez `idle_in_transaction_session_timeout` sur la base, et préférez un
  serveur de base de données qui n’exécute pas aussi de longues transactions pour d’autres applications.
* **Le flux de modifications conserve trois jours.** Un nœud arrêté plus longtemps (ou coupé de la base) recharge ce
  qu’il garde en cache.
* **Après la restauration d’une sauvegarde sur un autre serveur Postgres**, exécutez `rportd migrate` avant de démarrer
  les nœuds : la commande réinitialise le flux de modifications, dont les identifiants de transaction proviennent de
  l’ancien serveur. D’ici là, les nœuds refusent de démarrer.
* **Lorsque la base de données est indisponible**, les appareils connectés conservent leurs sessions et leurs tunnels,
  et les processus d’appareils mettent les résultats en attente dans leur file d’envoi. Les nouvelles connexions
  d’appareils sont refusées puis retentées, et l’interface web et l’API renvoient des erreurs.
* **Quel nœud sert quoi.** La page **Servers** de la console des opérateurs liste les nœuds dotés d’une écoute des
  clients, avec leur état, leur version, les appareils en ligne et le trafic
  ([Organisations](/docs/self-hosting/multi-tenancy/)).

## Organisations, inscription et facturation {#organizations-signup-and-billing}

Ces fonctions nécessitent Postgres et ont leurs propres pages :

* [Organisations](/docs/self-hosting/multi-tenancy/) : opérateurs de la plateforme, organisations, membres de plusieurs
  organisations, limites d’appareils et inscription en libre-service.
* [Utilisation, forfaits et paiements](/docs/self-hosting/payment-provider/) : comptage, forfaits de facturation,
  limites de transfert et Stripe.
* [Se connecter avec Google ou Microsoft](/docs/self-hosting/oidc/) : obligatoire pour les opérateurs de la plateforme.

## Développement {#developing}

`go run ./server/storage/postgres/pgtest/devdb` démarre une instance Postgres jetable sans Docker et affiche une section
`[storage]` pour elle. Lancez les tests Postgres avec `make test-postgres`, ou avec `RPORT_TEST_POSTGRES_URL` défini sur
l’URL d’un superutilisateur ; sans elle, ils sont ignorés.
