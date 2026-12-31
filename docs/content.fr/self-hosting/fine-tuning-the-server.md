---
title: "Réglage fin du serveur"
weight: 110
slug: fine-tuning-the-server
source_hash: 206e4e39099d0489a783f5d95ddea898e4f5030d3c42a496ef00332037e96784
---
{{< toc >}}

Paramètres d’un serveur auto-hébergé : combien de clients se reconnectent en même temps après un redémarrage
(`max_concurrent_ssh_handshakes`), ce que ses organisations peuvent autoriser en matière de [ports
publics](#public-ports), les [tunnels entre appareils](#tunnels-between-devices) et le [stockage cloud](#cloud-storage).

## Reconnexion des clients {#reconnecting-clients}

Réglez un serveur doté de nombreux clients pour qu’ils se reconnectent tous rapidement après un redémarrage. Le
paramètre est `max_concurrent_ssh_handshakes` dans la section `[server]` de `rportd.conf`.

### Ce qu’il fait {#what-it-does}

Lorsque le serveur revient après une interruption, tous les clients tentent de se reconnecter en même temps (l’effet
« thundering herd »). Chaque connexion commence par une négociation SSH, qui coûte du temps processeur. Si trop de
négociations se déroulent en même temps, elles ralentissent toutes, dépassent leurs délais et recommencent.

`max_concurrent_ssh_handshakes` plafonne le nombre de négociations simultanées ; les autres attendent dans une file. La
valeur par défaut est la moitié du nombre de cœurs du processeur (au moins 1). `rportd` consigne un avertissement si
vous la réglez au-dessus du double du nombre de cœurs.

```text
[server]
  ## Par défaut, la moitié du nombre de cœurs du processeur.
  #max_concurrent_ssh_handshakes = 4
```

### Questions {#questions}

#### Puis-je supprimer la limite ? {#can-i-remove-the-limit}

Non. Sans plafond, le serveur est surchargé précisément au moment où il a le plus besoin de ses ressources : lors des reconnexions massives.

#### Que se passe-t-il si je l’augmente ? {#what-happens-if-i-raise-it}

Davantage de négociations se déroulent en même temps. Cela n’aide que si le serveur dispose du processeur nécessaire
pour les terminer avant que les clients n’abandonnent. Sur une machine à 2 cœurs lents, 100 négociations se disputent le
temps processeur, dépassent toutes leur délai, et aucun client ne se connecte. Sur une machine à 256 cœurs, 100 serait
une valeur prudente.

#### Que se passe-t-il si je la règle trop bas ? {#what-happens-if-i-set-it-too-low}

Les clients font la queue et attendent plus longtemps, et les longues attentes se transforment en dépassements de délai
côté client. Les clients réessaient avec un intervalle croissant (jusqu’à leur `max_retry_interval`) ; chaque
dépassement de délai retarde donc la tentative suivante, et il faut plus de temps pour que tous les clients soient
revenus.

#### Comment la régler ? {#how-should-i-tune-it}

* **Commencez par la valeur par défaut.** Le processeur est généralement le facteur limitant, et la moitié du nombre de cœurs a donné les résultats les plus stables.
* **Dimensionnez le serveur** pour le pic qui suit une interruption : processeur, mémoire et réseau.
* **Mesurez** l’utilisation du processeur, la bande passante et le temps nécessaire pour que tous les clients reviennent
  après un redémarrage, puis ajustez par petites étapes.

### Autres recommandations {#further-recommendations}

* **Planifiez les interruptions.** Gardez les redémarrages courts et évitez les heures de forte activité.
* **Surveillez** le processeur, la bande passante et la part de connexions réussies, surtout juste après un redémarrage.
* **Testez** les tempêtes de reconnexions dans un environnement de test avant de modifier la valeur en production.
* **Répartissez la charge.** Avec [plusieurs nœuds sur Postgres](/docs/self-hosting/postgres/#run-several-nodes) et les
  appels entre pairs, n’importe quel nombre de nœuds accepte des clients, et le paramètre s’applique à chacun d’eux.

## Ports publics {#public-ports}

Chaque organisation choisit si elle dispose de ports publics : **Désactivés**, **Avec une liste d’IP** ou **Ouverts à
tous** (voir [organisations](/docs/hosted/organizations/#public-ports)). Un serveur à une seule organisation, sur
SQLite, a le même paramètre sur sa page Organisation. Dans `rportd.conf`, vous définissez le maximum qu’une organisation
peut choisir, et la valeur de départ d’une nouvelle organisation :

```toml
[public_ports]
  ## Le maximum qu’une organisation peut choisir : "open" (par défaut), "list" ou "off".
  #max = "open"
  ## La valeur de départ d’une nouvelle organisation : "open" (par défaut), "list" ou "off". Au plus max.
  #new_organizations = "open"
```

* **`max`** plafonne ce qu’une organisation peut choisir. Une organisation obtient la plus basse des deux valeurs entre
  son propre choix et `max`. Son propre choix est conservé ; relever `max` le lui rend donc ; d’ici là, la page
  Organisation indique que le serveur autorise moins, et les choix plus élevés ne peuvent pas être sélectionnés. Un
  choix supérieur à `max` est refusé avec `ERR_CODE_PUBLIC_PORTS_ABOVE_MAX`.
* **`new_organizations`** est la valeur avec laquelle une organisation démarre lors de sa création : par `rportd org
  add`, l’inscription ou la console d’exploitation, ainsi que l’organisation `default` d’une nouvelle base de données
  SQLite. Elle vaut `open` pour l’instant. `rportd` ne démarre pas avec une valeur qu’il ne connaît pas, ni avec
  `new_organizations` supérieur à `max`.
* **La mise à niveau ne change rien.** Toute organisation qui existait avant l’arrivée de ce paramètre est sur Ouverts à
  tous, sur SQLite comme sur Postgres, jusqu’à ce que ses administrateurs le modifient.
* **Abaisser `max` ferme ce qu’il n’autorise plus.** Au démarrage, une fois ses appareils revenus, chaque serveur ferme
  les tunnels que le paramètre de leur organisation et `max` n’autorisent plus, avec leurs connexions ouvertes. Les
  propres tunnels d’un appareil (`remotes`) et les tunnels qu’il retrouve à la reconnexion sont vérifiés à leur
  ouverture.

Dans un cluster, définissez le même `max` sur chaque nœud : chaque nœud vérifie les tunnels des appareils qu’il détient.
Une modification du paramètre d’une organisation atteint chaque nœud en quelques secondes. Tant qu’un nœud exécute une
version plus ancienne, abaisser le paramètre est refusé avec `ERR_CODE_PUBLIC_PORTS_NODES_UPDATING` (« Try again when
the update is finished. ») ; le relever fonctionne.

Si un nœud ne peut pas lire le paramètre d’une organisation, par exemple pendant que Postgres est indisponible, il
n’ouvre aucun nouveau port public pour elle (`ERR_CODE_PUBLIC_PORTS_UNKNOWN`) et n’en ferme aucun qui soit ouvert. Les
appareils se connectent toujours.

## Tunnels entre appareils {#tunnels-between-devices}

{{< anchor "local-doors" >}}

Les [tunnels entre appareils](/docs/remote-access/tunnels-between-devices/) (bêta, à partir de la version 0.33.0)
permettent à une machine d’un réseau d’atteindre un service situé derrière un autre appareil. À partir de la version
0.34.0, ils sont activés ; auparavant, ils nécessitaient `enabled = true`. `rportd.conf` les appelle des doors. Pour les
désactiver, définissez ceci et redémarrez `rportd` :

```toml
[doors]
  enabled = false
```

Les autres paramètres sont leurs limites. Voici les valeurs par défaut :

```toml
[doors]
  ## Combien de connexions un tunnel peut avoir ouvertes en même temps
  #max_connections = 100
  ## Combien de nouvelles connexions un tunnel accepte par seconde, et en rafale
  #new_per_second = 20
  #burst = 100
  ## Combien de tunnels un appareil d’entrée peut avoir
  #max_per_client = 50
  ## Le délai maximal d’établissement d’une connexion
  #setup_timeout = '30s'
```

* Toutes doivent être supérieures à 0. Avec `enabled = true` dans le fichier, `rportd` ne démarre pas dans le cas
  contraire. Sans cette ligne, les tunnels entre appareils sont alors désactivés, et le journal indique pourquoi.
* Les limites s’appliquent à chaque tunnel, pas au serveur entier.
* Le fait qu’ils soient activés n’ouvre rien en soi. Un administrateur doit créer chaque tunnel.
* Les tunnels entre appareils n’utilisent aucun port sur le serveur.
* Lorsqu’ils sont désactivés, le serveur refuse leurs connexions et l’API `/doors` répond `404`. Les tunnels que vous avez créés sont conservés.

Dans un cluster, utilisez les mêmes paramètres sur chaque nœud.

## Connexions directes {#direct-connections}

Pour les [connexions directes](/docs/devices/direct-connections/) (à partir de la version 0.52.0), indiquez des serveurs STUN dans
`[direct]` ; ce serveur peut lui-même en être un. Voir [sur votre propre serveur](/docs/devices/direct-connections/#on-your-own-server).

## Stockage cloud {#cloud-storage}

Le [stockage cloud](/docs/remote-access/cloud-storage/) (bêta, à partir de la version 0.44.0) est activé par défaut. Le
contenu des fichiers passe directement entre les appareils et Google ; le serveur conserve les réglages, envoie à chaque
appareil des jetons de courte durée et affiche ce que les appareils signalent. `rportd.conf` appelle la section
`[cloud_storage]`, car `[storage]` est l’endroit où le serveur conserve ses propres données. Pour le désactiver,
définissez ceci et redémarrez `rportd` :

```toml
[cloud_storage]
  enabled = false
```

Les autres paramètres, avec leurs valeurs par défaut :

```toml
[cloud_storage]
  ## La durée maximale pendant laquelle un appareil peut utiliser un jeton avant de devoir en demander un nouveau :
  ## de 10 minutes à 1 heure
  #token_lifetime = '1h'
  ## À quelle fréquence chaque appareil ayant des copies ou des lecteurs cloud reçoit de nouveau ses réglages,
  ## avec de nouveaux jetons.
  ## Doit être plus court que token_lifetime.
  #push_interval = '30m'
  ## Combien de temps le dernier état d’une copie ou d’un lecteur cloud dont on n’a plus de nouvelles est conservé
  #status_retention = '720h'
```

* **Désactivé**, l’API `/storage` et `/clients/{id}/storage` répond `404`, les appareils ne reçoivent rien et le site
  web masque le stockage cloud. Les emplacements, copies et lecteurs sont conservés. Les appareils en 0.44 arrêtent
  toutes leurs copies et tous leurs lecteurs cloud lorsqu’ils se connectent au serveur redémarré, y compris ceux qui
  utilisent l’accès Google propre de l’appareil. Rien n’est supprimé : les appareils conservent les index des copies et
  les caches des lecteurs, et reprennent lorsqu’il est réactivé.
* **Accès sortant.** Pour les emplacements de stockage avec une clé de compte de service, le serveur se connecte à
  `oauth2.googleapis.com` et restreint chaque jeton auprès de `sts.googleapis.com`. **Vérifier l’accès** atteint aussi
  `storage.googleapis.com`. Pour les jetons des personnes du [stockage partagé](/docs/remote-access/shared-storage/), il
  atteint aussi `iamcredentials.googleapis.com`. Le tout sur TCP 443 ; le serveur utilise la variable d’environnement
  `HTTPS_PROXY` si elle est définie. Les emplacements avec l’accès propre de l’appareil n’ont besoin de rien de tout
  cela.
* **Le coffre-fort.** Les clés sont conservées dans le [coffre-fort](/docs/automation/vault/) de l’organisation. Il doit
  être déverrouillé pour ajouter ou remplacer une clé, et pour créer des jetons.
* **Postgres.** `rportd migrate` ajoute les tables du stockage cloud (migration 2600) et accorde au rôle des appareils
  les deux fonctions par lesquelles les processus d’appareils enregistrent ce que signalent les appareils. Tant qu’elles
  ne sont pas accordées, les processus d’appareils ne conservent aucun état, et les appareils ne reçoivent leurs
  réglages que des processus d’API. Des nœuds en 0.43 à côté de nœuds en 0.44 n’ont besoin de rien, et la 0.43
  fonctionne sur la base de données de la 0.44 (les appareils qui se connectent à la 0.43 arrêtent leurs copies et leurs
  lecteurs cloud, comme lorsque le stockage cloud est désactivé). Voir
  [Postgres](/docs/self-hosting/postgres/#upgrades).
* **Un cluster.** Utilisez les mêmes paramètres `[cloud_storage]` sur chaque nœud. Seuls les processus d’API, qui ont le
  coffre-fort, créent des jetons ; les processus d’appareils les transmettent scellés et ne peuvent pas les lire.

Les appareils ont besoin de la version 0.44.0 ou ultérieure du client. Les clients plus anciens ne reçoivent rien de nouveau et ne voient aucune différence.

### Stockage Procy {#procy-storage}

Le [stockage partagé](/docs/remote-access/shared-storage/) se trouve dans le propre bucket d’une organisation, qui ne
nécessite rien de plus, ou dans le **Stockage Procy** : un bucket que vous, l’opérateur du serveur, gérez pour les
organisations qui n’ont pas leur propre compte Google Cloud. Chaque organisation y reçoit un dossier, avec une limite de
taille. Les fichiers passent directement entre les appareils ou les ordinateurs des personnes et Google, avec des jetons de
courte durée que le serveur limite au dossier de l’organisation (et, pour les personnes, aux dossiers que leur donnent leurs
règles). Serveur 0.45.0 et ultérieur ; sans `procy_bucket`, le stockage Procy n’est pas proposé.

```toml
[cloud_storage]
  ## Le bucket du stockage Procy. Par défaut : '' (non proposé)
  #procy_bucket = 'example-procy-storage'
  ## Le dossier des dossiers des organisations : chacune reçoit <procy_prefix><organization id>/. Par défaut : 'orgs/'
  #procy_prefix = 'orgs/'
  ## La limite de taille d'une organisation, sauf si un opérateur en fixe une autre (GB = 10^9 octets, GiB = 2^30).
  ## Par défaut : '10GB'
  #procy_default_limit = '10GB'
  ## Le bucket où Google écrit les journaux d'utilisation de procy_bucket, pour les téléchargements et requêtes de
  ## chaque organisation. Par défaut : '' (seuls les octets stockés sont comptés)
  #procy_usage_logs_bucket = 'example-procy-storage-logs'
  ## Un fichier d'identifiants Google d'un compte qui peut gérer procy_bucket. Par défaut : '' (les identifiants
  ## par défaut de l'application : sur Google Cloud, le compte de service de la machine)
  #procy_credentials = ''
  ## Le compte de service à partir duquel les jetons des personnes sont créés, pour qu'un jeton copié hors d'un
  ## ordinateur cesse de fonctionner au bout de 15 minutes. Par défaut : '' (les jetons des personnes sont créés à
  ## partir du propre jeton du serveur et fonctionnent jusqu'à une heure)
  #procy_token_account = 'procy-storage-tokens@example-project.iam.gserviceaccount.com'
```

Configurez les buckets une fois, avec la commande [`gcloud`](https://cloud.google.com/sdk/docs/install). Les exemples
utilisent le projet `example-project` et les buckets ci-dessus :

```shell
# Le bucket : privé, les fichiers supprimés et écrasés conservés 7 jours (les administrateurs les restaurent depuis le site)
gcloud storage buckets create gs://example-procy-storage --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention --soft-delete-duration=7d

# Les journaux d'utilisation : Google les écrit toutes les heures ; supprimés au bout de 30 jours (le serveur retient
# ce qu'il a lu pendant 40)
gcloud storage buckets create gs://example-procy-storage-logs --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention
gcloud storage buckets update gs://example-procy-storage-logs --clear-soft-delete \
  --lifecycle-file=logs-lifecycle.json   # {"rule": [{"action": {"type": "Delete"}, "condition": {"age": 30}}]}
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=group:cloud-storage-analytics@google.com --role=roles/storage.objectCreator
gcloud storage buckets update gs://example-procy-storage \
  --log-bucket=gs://example-procy-storage-logs --log-object-prefix=example-procy-storage

# Le compte du serveur (ici le compte de service des nœuds) gère les fichiers et lit les journaux
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectViewer
```

Désactivez le versionnage des objets : la suppression réversible conserve déjà ce qui a été écrasé. N’ajoutez aucune
règle de cycle de vie qui supprime des fichiers dans le bucket : le serveur supprime lui-même le dossier d’une
organisation, à l’échéance. Une règle qui abandonne les envois multipart incomplets au bout de quelques jours convient.

Les jetons des personnes sont créés à partir d’un jeton de 15 minutes de `procy_token_account`, puis limités à leurs
dossiers. Un jeton copié hors d’un ordinateur cesse donc de fonctionner au bout de 15 minutes. Le compte a besoin de
`roles/storage.objectAdmin` sur le bucket, et le compte du serveur (celui de `procy_credentials`) a besoin du rôle
Créateur de jetons du compte de service sur lui. Ce peut être le propre compte du serveur ; il a alors besoin du rôle
sur lui-même. L’API IAM Service Account Credentials doit être activée dans le projet du compte :

```shell
# Le compte à partir duquel les jetons des personnes sont créés (procy_token_account)
gcloud iam service-accounts create procy-storage-tokens --project=example-project
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-storage-tokens@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud iam service-accounts add-iam-policy-binding procy-storage-tokens@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

Sans `procy_token_account`, les jetons des personnes sont créés à partir du propre jeton du serveur, et fonctionnent
jusqu’à une heure après leur création ; le serveur le signale au démarrage. Si le serveur ne peut pas créer les jetons
du compte, les personnes ne peuvent pas ouvrir le stockage partagé dans le stockage Procy, et le serveur en journalise
la raison.

Les organisations ne voient jamais votre compte ni le message de Google. Un échec du stockage Procy (création de
jetons, liste ou restauration des fichiers supprimés) leur répond 503 `shared_storage_unavailable` en termes généraux,
et un problème d’un appareil avec lui est aussi signalé en termes généraux ; la cause figure uniquement dans le journal
du serveur.

* **Qui en dispose.** Sur un serveur avec des
  [opérateurs de la plateforme](/docs/self-hosting/multi-tenancy/#operator-enabled-features), un opérateur active le
  stockage Procy pour chaque organisation, et peut fixer sa limite ; les organisations peuvent le demander. Sur un
  serveur sans opérateurs, chaque organisation peut le choisir.
* **La limite est souple.** Le serveur compte le dossier de chaque organisation toutes les heures. Entre-temps, ce que
  `procy` et les copies et lecteurs cloud des appareils signalent avoir écrit compte aussitôt dans la limite ; il cesse
  donc de donner un accès en écriture quelques minutes après qu’une organisation a dépassé sa limite, et avec certitude
  en une heure. Là où les appareils se connectent à un [processus d’appareils](/docs/self-hosting/postgres/#node-roles)
  séparé, ce qu’ils téléversent ne compte qu’au comptage horaire. Les administrateurs reçoivent un e-mail à 80 % et à
  100 %. Seuls les fichiers présents comptent : les fichiers supprimés de façon réversible vous sont facturés par Google,
  mais ne comptent pas dans la limite.
* **Utilisation.** Le comptage horaire, ainsi que les téléchargements et requêtes lus dans les journaux d’utilisation,
  sont les métriques `shared_storage_bytes`, `shared_storage_download_bytes` et `shared_storage_requests` de la
  [mesure de l’utilisation](/docs/self-hosting/payment-provider/), sur les pages Utilisation et dans les estimations de
  coûts. Sans `procy_usage_logs_bucket`, seuls les octets stockés sont comptés.
* **Suppression.** Le dossier d’une organisation est supprimé 30 jours après que l’organisation a été supprimée, a
  désactivé le stockage Procy, a déplacé le stockage partagé hors de celui-ci, ou qu’un opérateur a désactivé le
  stockage Procy pour elle ; le choisir de nouveau d’ici là l’annule. Un dossier vide est programmé aussi, car des
  jetons donnés auparavant peuvent encore y écrire. Un dossier n’est jamais supprimé tant que l’organisation utilise le
  stockage Procy : votre interrupteur est activé pour elle, et son stockage partagé est activé dans le stockage Procy.
  La tâche horaire s’y conforme : elle programme la suppression d’un dossier qui contient des fichiers et que personne
  n’utilise, et annule celle d’un dossier utilisé. Une modification d’une organisation qui quitte le stockage Procy
  réussit donc même si la suppression ne peut pas être programmée à ce moment-là ; la tâche horaire rattrape. Chaque
  étape figure dans le journal d’audit.
* **Tâches.** Le comptage, la lecture des journaux et la suppression s’exécutent sur un seul nœud d’un cluster à la
  fois.
* **Accès sortant.** Le serveur crée des jetons avec `sts.googleapis.com` et `iamcredentials.googleapis.com`, se
  connecte à `oauth2.googleapis.com` (ou au serveur de métadonnées sur Google Cloud, où la VM a besoin du niveau d’accès
  `cloud-platform` ; IAM le limite toujours) et liste, restaure et supprime sur `storage.googleapis.com`, en TCP 443.
  Les ordinateurs des personnes et les appareils atteignent eux-mêmes `storage.googleapis.com`.
* **Coûts.** Google vous facture ce qui est stocké (y compris les fichiers supprimés de façon réversible, pendant 7
  jours), les requêtes, et les données téléchargées vers internet. Voir les
  [tarifs de Google](https://cloud.google.com/storage/pricing).
* **Confidentialité.** Vous pouvez lire les fichiers du stockage Procy, et Procy ne les chiffre pas. Informez-en vos
  organisations, comme le fait procy.sh dans sa [politique de confidentialité](https://procy.sh/privacy).

### Emplacements sans clé {#locations-without-a-key}

Les organisations peuvent donner l’accès à un emplacement de stockage avec **Le compte Google de Procy** au lieu d’une
clé à elles (voir [sauvegardes](/docs/devices/backups/#access-without-a-key)). Ce compte est un compte de service à
vous, l’opérateur. Serveur 0.50.0 et ultérieur ; sans `customer_account`, ce choix n’est pas proposé, et les
emplacements de ce type qui existent déjà ne reçoivent aucun jeton.

```toml
[cloud_storage]
  ## The service account of storage locations without a key. Default: '' (not offered)
  #customer_account = 'procy-customers@example-project.iam.gserviceaccount.com'
```

Configurez-le une fois :

```shell
# The account that organizations give access to their buckets
gcloud iam service-accounts create procy-customers --project=example-project \
  --display-name="Procy for customers"

# The server's account (of procy_credentials, here the nodes' service account) makes its tokens
gcloud iam service-accounts add-iam-policy-binding procy-customers@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

* **Ne donnez au compte aucun rôle propre.** Les organisations lui donnent des rôles sur leurs propres buckets :
  Storage Object Admin, et Storage Legacy Bucket Reader pour lire les étiquettes du bucket. Ne lui donnez jamais accès à
  l’un de vos buckets. Le serveur refuse de toute façon `procy_bucket`, `procy_usage_logs_bucket` et le bucket des
  enregistrements de bureau.
* **L’étiquette.** Avant d’ajouter un tel emplacement, et avant chaque nouveau jeton, le serveur lit avec ce compte
  l’étiquette `procy-organization` du bucket. Il n’utilise le bucket que si l’étiquette est l’identifiant de
  l’organisation. Ainsi, une organisation ne peut pas indiquer le bucket d’une autre, même si le compte est le même pour
  toutes.
* **Les jetons.** Le serveur crée les jetons du compte avec `procy_credentials` (ou les identifiants par défaut de
  l’application), et les limite au bucket et au dossier de l’emplacement, comme avec une clé. Les appareils voient un
  tel emplacement comme un emplacement avec clé : les clients n’ont besoin de rien de nouveau.
* **Accès sortant.** `iamcredentials.googleapis.com`, `sts.googleapis.com` et `storage.googleapis.com`, en TCP 443.
* **Un cluster.** Définissez le même `customer_account` sur chaque nœud.

Les [sauvegardes](/docs/devices/backups/) envoient aussi un e-mail aux administrateurs de l’organisation quand les
sauvegardes n’arrivent plus. Les e-mails passent par [`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp).
