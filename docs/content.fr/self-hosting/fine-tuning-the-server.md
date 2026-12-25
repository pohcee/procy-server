---
title: "Réglage fin du serveur"
weight: 110
slug: fine-tuning-the-server
source_hash: 53b0a1681366b3ea1fbebcdafc9800dcaa6c483b8cf106c96b6841eff9885bdc
---
{{< toc >}}

Paramètres d’un serveur auto-hébergé : combien de clients se reconnectent en même temps après un redémarrage (`max_concurrent_ssh_handshakes`), ce que ses organisations peuvent autoriser en matière de [ports publics](#public-ports), et les [tunnels entre appareils](#tunnels-between-devices).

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
