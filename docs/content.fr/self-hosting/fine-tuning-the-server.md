---
title: "Réglage fin du serveur"
weight: 110
slug: fine-tuning-the-server
source_hash: 60888f6ef91a5fd2b4589ea4af8e5ae5c004f89d62ee0a64155d70fa52eef5b0
---
{{< toc >}}

Paramètres d’un serveur auto-hébergé : combien de clients se reconnectent en même temps après un redémarrage (`max_concurrent_ssh_handshakes`), ce que ses organisations peuvent autoriser en matière de [ports publics](#public-ports), les [tunnels entre appareils](#tunnels-between-devices) et le [stockage cloud](#cloud-storage).

## Reconnexion des clients {#reconnecting-clients}

Réglez un serveur doté de nombreux clients pour qu’ils se reconnectent tous rapidement après un redémarrage. Le paramètre est `max_concurrent_ssh_handshakes` dans la section `[server]` de `rportd.conf`.

### Ce qu’il fait {#what-it-does}

Lorsque le serveur revient après une interruption, tous les clients tentent de se reconnecter en même temps (l’effet « thundering herd »). Chaque connexion commence par une négociation SSH, qui coûte du temps processeur. Si trop de négociations se déroulent en même temps, elles ralentissent toutes, dépassent leurs délais et recommencent.

`max_concurrent_ssh_handshakes` plafonne le nombre de négociations simultanées ; les autres attendent dans une file. La valeur par défaut est la moitié du nombre de cœurs du processeur (au moins 1). `rportd` consigne un avertissement si vous la réglez au-dessus du double du nombre de cœurs.

```text
[server]
  ## Par défaut, la moitié du nombre de cœurs du processeur.
  #max_concurrent_ssh_handshakes = 4
```

### Questions {#questions}

#### Puis-je supprimer la limite ? {#can-i-remove-the-limit}

Non. Sans plafond, le serveur est surchargé précisément au moment où il a le plus besoin de ses ressources : lors des reconnexions massives.

#### Que se passe-t-il si je l’augmente ? {#what-happens-if-i-raise-it}

Davantage de négociations se déroulent en même temps. Cela n’aide que si le serveur dispose du processeur nécessaire pour les terminer avant que les clients n’abandonnent. Sur une machine à 2 cœurs lents, 100 négociations se disputent le temps processeur, dépassent toutes leur délai, et aucun client ne se connecte. Sur une machine à 256 cœurs, 100 serait une valeur prudente.

#### Que se passe-t-il si je la règle trop bas ? {#what-happens-if-i-set-it-too-low}

Les clients font la queue et attendent plus longtemps, et les longues attentes se transforment en dépassements de délai côté client. Les clients réessaient avec un intervalle croissant (jusqu’à leur `max_retry_interval`) ; chaque dépassement de délai retarde donc la tentative suivante, et il faut plus de temps pour que tous les clients soient revenus.

#### Comment la régler ? {#how-should-i-tune-it}

* **Commencez par la valeur par défaut.** Le processeur est généralement le facteur limitant, et la moitié du nombre de cœurs a donné les résultats les plus stables.
* **Dimensionnez le serveur** pour le pic qui suit une interruption : processeur, mémoire et réseau.
* **Mesurez** l’utilisation du processeur, la bande passante et le temps nécessaire pour que tous les clients reviennent après un redémarrage, puis ajustez par petites étapes.

### Autres recommandations {#further-recommendations}

* **Planifiez les interruptions.** Gardez les redémarrages courts et évitez les heures de forte activité.
* **Surveillez** le processeur, la bande passante et la part de connexions réussies, surtout juste après un redémarrage.
* **Testez** les tempêtes de reconnexions dans un environnement de test avant de modifier la valeur en production.
* **Répartissez la charge.** Avec [plusieurs nœuds sur Postgres](/docs/self-hosting/postgres/#run-several-nodes) et les appels entre pairs, n’importe quel nombre de nœuds accepte des clients, et le paramètre s’applique à chacun d’eux.

## Ports publics {#public-ports}

Chaque organisation choisit si elle dispose de ports publics : **Désactivés**, **Avec une liste d’IP** ou **Ouverts à tous** (voir [organisations](/docs/hosted/organizations/#public-ports)). Un serveur à une seule organisation, sur SQLite, a le même paramètre sur sa page Organisation. Dans `rportd.conf`, vous définissez le maximum qu’une organisation peut choisir, et la valeur de départ d’une nouvelle organisation :

```toml
[public_ports]
  ## Le maximum qu’une organisation peut choisir : "open" (par défaut), "list" ou "off".
  #max = "open"
  ## La valeur de départ d’une nouvelle organisation : "open" (par défaut), "list" ou "off". Au plus max.
  #new_organizations = "open"
```

* **`max`** plafonne ce qu’une organisation peut choisir. Une organisation obtient la plus basse des deux valeurs entre son propre choix et `max`. Son propre choix est conservé ; relever `max` le lui rend donc ; d’ici là, la page Organisation indique que le serveur autorise moins, et les choix plus élevés ne peuvent pas être sélectionnés. Un choix supérieur à `max` est refusé avec `ERR_CODE_PUBLIC_PORTS_ABOVE_MAX`.
* **`new_organizations`** est la valeur avec laquelle une organisation démarre lors de sa création : par `rportd org add`, l’inscription ou la console d’exploitation, ainsi que l’organisation `default` d’une nouvelle base de données SQLite. Elle vaut `open` pour l’instant. `rportd` ne démarre pas avec une valeur qu’il ne connaît pas, ni avec `new_organizations` supérieur à `max`.
* **La mise à niveau ne change rien.** Toute organisation qui existait avant l’arrivée de ce paramètre est sur Ouverts à tous, sur SQLite comme sur Postgres, jusqu’à ce que ses administrateurs le modifient.
* **Abaisser `max` ferme ce qu’il n’autorise plus.** Au démarrage, une fois ses appareils revenus, chaque serveur ferme les tunnels que le paramètre de leur organisation et `max` n’autorisent plus, avec leurs connexions ouvertes. Les propres tunnels d’un appareil (`remotes`) et les tunnels qu’il retrouve à la reconnexion sont vérifiés à leur ouverture.

Dans un cluster, définissez le même `max` sur chaque nœud : chaque nœud vérifie les tunnels des appareils qu’il détient. Une modification du paramètre d’une organisation atteint chaque nœud en quelques secondes. Tant qu’un nœud exécute une version plus ancienne, abaisser le paramètre est refusé avec `ERR_CODE_PUBLIC_PORTS_NODES_UPDATING` (« Try again when the update is finished. ») ; le relever fonctionne.

Si un nœud ne peut pas lire le paramètre d’une organisation, par exemple pendant que Postgres est indisponible, il n’ouvre aucun nouveau port public pour elle (`ERR_CODE_PUBLIC_PORTS_UNKNOWN`) et n’en ferme aucun qui soit ouvert. Les appareils se connectent toujours.

## Tunnels entre appareils {#tunnels-between-devices}

{{< anchor "local-doors" >}}

Les [tunnels entre appareils](/docs/remote-access/tunnels-between-devices/) (bêta, à partir de la version 0.33.0) permettent à une machine d’un réseau d’atteindre un service situé derrière un autre appareil. À partir de la version 0.34.0, ils sont activés ; auparavant, ils nécessitaient `enabled = true`. `rportd.conf` les appelle des doors. Pour les désactiver, définissez ceci et redémarrez `rportd` :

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

* Toutes doivent être supérieures à 0. Avec `enabled = true` dans le fichier, `rportd` ne démarre pas dans le cas contraire. Sans cette ligne, les tunnels entre appareils sont alors désactivés, et le journal indique pourquoi.
* Les limites s’appliquent à chaque tunnel, pas au serveur entier.
* Le fait qu’ils soient activés n’ouvre rien en soi. Un administrateur doit créer chaque tunnel, et celui-ci doit aussi figurer dans le `rport.conf` de ses deux appareils.
* Les tunnels entre appareils n’utilisent aucun port sur le serveur.
* Lorsqu’ils sont désactivés, le serveur refuse leurs connexions et l’API `/doors` répond `404`. Les tunnels que vous avez créés sont conservés.

Dans un cluster, utilisez les mêmes paramètres sur chaque nœud.

## Stockage cloud {#cloud-storage}

Le [stockage cloud](/docs/remote-access/cloud-storage/) (bêta, à partir de la version 0.44.0) est activé par défaut. Le contenu des fichiers passe directement entre les appareils et Google ; le serveur conserve les réglages, envoie à chaque appareil des jetons de courte durée et affiche ce que les appareils signalent. `rportd.conf` appelle la section `[cloud_storage]`, car `[storage]` est l’endroit où le serveur conserve ses propres données. Pour le désactiver, définissez ceci et redémarrez `rportd` :

```toml
[cloud_storage]
  enabled = false
```

Les autres paramètres, avec leurs valeurs par défaut :

```toml
[cloud_storage]
  ## Au bout de combien de temps, au plus, on indique à un appareil que son jeton expire, pour qu’il en demande un nouveau : de 10 minutes à 1 heure
  #token_lifetime = '1h'
  ## À quelle fréquence chaque appareil ayant des copies ou des lecteurs cloud reçoit de nouveau ses réglages, avec de nouveaux jetons.
  ## Doit être plus court que token_lifetime.
  #push_interval = '30m'
  ## Combien de temps le dernier état d’une copie ou d’un lecteur cloud dont on n’a plus de nouvelles est conservé
  #status_retention = '720h'
```

* **Désactivé**, l’API `/storage` et `/clients/{id}/storage` répond `404`, les appareils ne reçoivent rien et le site web masque le stockage cloud. Les emplacements, copies et lecteurs sont conservés. Les appareils en 0.44 arrêtent toutes leurs copies et tous leurs lecteurs cloud lorsqu’ils se connectent au serveur redémarré, y compris ceux qui utilisent l’accès Google propre de l’appareil. Rien n’est supprimé : les appareils conservent les index des copies et les caches des lecteurs, et reprennent lorsqu’il est réactivé.
* **Accès sortant.** Pour les emplacements de stockage avec une clé de compte de service, le serveur se connecte à `oauth2.googleapis.com` et restreint chaque jeton auprès de `sts.googleapis.com`. **Vérifier l’accès** atteint aussi `storage.googleapis.com`. Le tout sur TCP 443 ; le serveur utilise la variable d’environnement `HTTPS_PROXY` si elle est définie. Les emplacements avec l’accès propre de l’appareil n’ont besoin de rien de tout cela.
* **Le coffre-fort.** Les clés sont conservées dans le [coffre-fort](/docs/automation/vault/) de l’organisation. Il doit être déverrouillé pour ajouter ou remplacer une clé, et pour créer des jetons.
* **Postgres.** `rportd migrate` ajoute les tables du stockage cloud (migration 2600) et accorde au rôle des appareils les deux fonctions par lesquelles les processus d’appareils enregistrent ce que signalent les appareils. Tant qu’elles ne sont pas accordées, les processus d’appareils ne conservent aucun état, et les appareils ne reçoivent leurs réglages que des processus d’API. Des nœuds en 0.43 à côté de nœuds en 0.44 n’ont besoin de rien, et la 0.43 fonctionne sur la base de données de la 0.44 (les appareils qui se connectent à la 0.43 arrêtent leurs copies et leurs lecteurs cloud, comme lorsque le stockage cloud est désactivé). Voir [Postgres](/docs/self-hosting/postgres/#upgrades).
* **Un cluster.** Utilisez les mêmes paramètres `[cloud_storage]` sur chaque nœud. Seuls les processus d’API, qui ont le coffre-fort, créent des jetons ; les processus d’appareils les transmettent scellés et ne peuvent pas les lire.

Les appareils ont besoin de la version 0.44.0 ou ultérieure du client. Les clients plus anciens ne reçoivent rien de nouveau et ne voient aucune différence.
