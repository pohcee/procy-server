---
title: "Scripts et bibliothèque de scripts"
weight: 20
slug: scripts
source_hash: 954cdddf1b75c9be00b6c996660b9bc6f8b3b235fd2c5ef414de4083476fd6b4
---
{{< toc >}}

La bibliothèque de scripts conserve les commandes et scripts que vous exécutez souvent, avec une version Linux, Windows et macOS de chacun, un
historique complet des modifications, et des éléments intégrés maintenus par Procy. Exécutez un élément sur un ensemble d’appareils variés, et chaque appareil
exécute la version correspondant à son OS. Cette page explique aussi comment les scripts s’exécutent sur un appareil. Elle s’applique à Procy hébergé et aux
serveurs auto-hébergés.

## Éléments de la bibliothèque {#library-entries}

Un **élément de la bibliothèque** a un nom, une description, des tags et une **implémentation** par système d’exploitation : Linux, Windows
et macOS. Chaque implémentation a son propre code, son propre choix **Exécuter en tant que** (Auto, Commande ou Script), son interpréteur, son répertoire
de travail, son délai d’expiration et son réglage sudo. Un élément a besoin d’au moins une implémentation.

Lorsque vous exécutez un élément, chaque appareil exécute l’implémentation correspondant à son OS. Un appareil dont l’OS n’a pas d’implémentation est
**ignoré** : rien ne lui est envoyé, il apparaît comme ignoré dans les résultats, et il ne compte pas comme un échec. Si aucune
cible n’a d’implémentation correspondante, l’exécution est refusée.

Ouvrez **Commandes → Bibliothèque de scripts** dans le menu pour voir tous les éléments, avec leurs badges d’OS, leurs tags et leur version. Utilisez le champ de recherche pour
filtrer par nom, tag ou type.

### Créer et modifier un élément {#create-and-edit-an-entry}

1. Cliquez sur **Nouvel élément**.
2. Saisissez un **Nom** (unique) et, éventuellement, une **Description** et des tags.
3. Ajoutez un onglet pour chaque **Système d’exploitation** que vous prenez en charge et écrivez son code. Définissez **Interpréteur**, **Répertoire
   de travail**, **Délai d’expiration (secondes)** et sudo pour cet OS. **Retirer cet OS** supprime une implémentation.
4. Décrivez éventuellement la modification sous **Ce qui a changé** ; cela s’affiche dans l’historique.
5. Enregistrez.

Vous pouvez aussi enregistrer du code depuis la page Exécuter ou l’onglet Exécuter d’un appareil avec **Enregistrer dans la bibliothèque** ; il est enregistré comme
implémentation pour l’OS que vous choisissez sous **Enregistrer comme version pour**.

### Versions et historique {#versions-and-history}

Chaque enregistrement crée une nouvelle **version** (1, 2, 3, ...). Seule la version la plus récente, la **version active**, s’exécute ; les anciennes
versions sont conservées en lecture seule dans l’historique. **Historique**, dans l’éditeur de l’élément, liste chaque version avec qui l’a enregistrée, quand,
et ce qui a changé. Choisissez une version pour voir ses modifications ou la comparer à une autre, et **Restaurer cette version** pour
la rendre de nouveau active. Une restauration enregistre une nouvelle version avec l’ancien contenu : rien n’est perdu.

Si quelqu’un d’autre a enregistré l’élément pendant que vous le modifiiez, votre enregistrement est refusé et la version plus récente vous est présentée,
pour que vous n’écrasiez pas sa modification par accident.

**Auto-hébergé :** limitez le nombre de versions conservées avec la section `[library]` de `rportd.conf`. Les deux valent `0` par défaut
(tout conserver) ; la version active et la version 1 ne sont jamais supprimées.

```toml
[library]
  ## Ne conserver que les N versions les plus récentes de chaque élément.
  keep_versions = 20
  ## Supprimer les versions de plus de N jours.
  keep_versions_days = 365
```

### Supprimer et restaurer {#delete-and-undelete}

Supprimer un élément le masque mais conserve son historique. Cochez **Afficher les éléments supprimés** sur la page Bibliothèque de scripts pour voir les éléments
supprimés et en **Restaurer** un. Un élément qu’une [planification](/docs/automation/schedules/) exécute ne peut pas être supprimé ; l’éditeur
liste ces planifications sous **Utilisé par**, pour que vous puissiez d’abord les modifier ou les supprimer.

### Éléments intégrés {#built-in-entries}

Procy fournit certains éléments, marqués **Intégré**. Ils sont en lecture seule et mis à jour à chaque version de Procy (l’historique
affiche « Updated with Procy _version_ »). Cliquez sur **Dupliquer** pour en faire votre propre copie modifiable.

| Élément | Effet | Linux | Windows |
| --- | --- | --- | --- |
| **Client update** | Met à jour le client vers la dernière version stable si elle est plus récente ; revient en arrière s’il ne se reconnecte pas. | sh, sudo | PowerShell |
| **OS updates** | Installe toutes les mises à jour du système en attente et redémarre l’hôte si nécessaire. | sh, sudo, 30 min | PowerShell, 60 min |
| **Restart** | Redémarre l’hôte 1 minute après avoir rendu compte ; refuse sur un hôte qui exécute le serveur Procy. | sh, sudo | PowerShell |
| **Switch server** | Fait pointer le client vers les adresses de connexion du serveur ; revient en arrière s’il ne se reconnecte pas. | sh, sudo | PowerShell |

**OS updates** sous Linux fonctionne avec apt (Debian, Ubuntu, Proxmox VE), dnf ou yum (famille RHEL) et zypper (SUSE). Il
attend jusqu’à 10 minutes la fin des mises à jour automatiques déjà en cours, respecte les paquets bloqués (holds) et conserve les fichiers de configuration
locaux. Un `apt-get update` qui détient le verrou des listes de paquets depuis plus d’une heure est considéré comme bloqué et
arrêté. Lorsque le miroir n’a plus certains paquets (404, fréquent une fois qu’une version de l’OS n’est plus prise en charge), l’exécution
actualise les listes de paquets, réessaie une fois puis échoue avec cette raison : mettez à niveau l’OS. Lorsque les listes de
paquets ne peuvent pas être actualisées à cause d’un problème de réseau ou de serveur, l’exécution attend 30 à 90 secondes et réessaie, jusqu’à 3
fois au total. Ensuite, elle échoue ou, si apt a pu actualiser au moins une partie des listes, installe ce que celles-ci proposent et l’indique
dans le résultat.
Un hôte qui exécute le serveur Procy n’est jamais redémarré automatiquement. Le résultat est écrit dans
`/var/lib/procy-os-updates/last.json` sur l’appareil.
Sous Windows, la recherche et le téléchargement des mises à jour sont aussi retentés jusqu’à 3 fois après une erreur de réseau ou de serveur.
L’installation n’est jamais répétée après une telle erreur, quel que soit le système.
À la fin de l’exécution, le serveur demande à l’appareil de transmettre de nouveau l’état de ses mises à jour du système, si bien que la liste des appareils
affiche le résultat sans attendre la prochaine vérification du client.

**Client update** et **Switch server** téléchargent d’abord le script de mise à jour du client. Si la connexion échoue ou si le serveur
répond par une erreur temporaire, ils réessaient pendant 75 secondes au maximum, avec des pauses aléatoires croissantes ; la sortie l’indique.
Le script de mise à jour fait de même pour le paquet du client (voir
[Mettre à jour les clients](/docs/devices/client-pairing/#updating-clients)).

**Restart** programme le redémarrage 1 minute plus tard, pour que l’exécution puisse d’abord rendre compte. Exécutez-le sur les appareils qui affichent
**Redémarrage en attente** : sur la page Appareils, filtrez sur **Redémarrage en attente**, sélectionnez-les et cliquez sur **Redémarrer**. Un hôte qui
exécute le serveur Procy n’est pas redémarré ; dupliquez l’élément et définissez `FORCE=yes` (Linux) ou `$Force = $true`
(Windows) si c’est bien votre intention. Le résultat est écrit dans `/var/lib/procy-restart/last.json` sous Linux.

Les éléments intégrés s’exécutent comme des scripts et utilisent sudo sous Linux : l’appareil a donc besoin de **Activer les scripts et commandes à distance** et
de **Donner les droits sudo aux scripts et commandes à distance** (options `-x` et `-s` du programme d’installation).

**Auto-hébergé :** **Client update** et **Switch server** téléchargent le script de mise à jour du client depuis le service d’appairage
intégré de votre serveur : `[pairing] enabled` doit donc être activé et le serveur doit connaître son adresse publique (`[pairing] url`,
ou à défaut `[api] base_url`). Sans cela, l’exécution est refusée avec « enable [pairing] and set its url (or api.base_url) ».
**Switch server** définit les adresses listées dans `[server] url`. Voir [l’appairage des clients](/docs/devices/client-pairing/).

### Exécuter un élément {#run-an-entry}

* Page **Exécuter** ou onglet **Commandes → Exécuter** d’un appareil : choisissez **Élément de la bibliothèque**, sélectionnez l’élément et les cibles, puis cliquez sur
  **Exécuter**. La page affiche la version active, les OS indiqués sous **Implémenté pour**, et la répartition des cibles, par
  exemple « 3 Linux, 1 Windows, 1 macOS ignoré ». La sortie arrive en direct, comme pour du code saisi.
* **Insérer depuis la bibliothèque**, dans l’éditeur de code, copie plutôt une implémentation dans l’éditeur, pour la modifier avant de
  l’exécuter. Modifier la copie ne modifie pas l’élément.
* **Planifications** : une planification peut exécuter un élément ; chaque exécution utilise la version active de l’élément à ce moment-là. Voir
  [planifications](/docs/automation/schedules/).

Chaque tâche enregistre l’élément, la version et l’implémentation d’OS qui a été exécutée.

### Éléments de la bibliothèque par l’API {#library-entries-through-the-api}

Les exemples utilisent un [jeton d’API](/docs/api-and-cli/api-authentication/) et Procy hébergé :

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Créer un élément :

```shell
curl -s -u "$CREDS" -X POST "$PROCY/library/entries" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Disk usage",
    "description": "Shows free space",
    "tags": ["diagnostics"],
    "implementations": {
      "linux":   {"kind": "command", "code": "/usr/bin/df -h", "interpreter": "",
                  "is_sudo": false, "cwd": "", "timeout_sec": 60},
      "windows": {"kind": "script", "code": "Get-PSDrive -PSProvider FileSystem", "interpreter": "powershell",
                  "is_sudo": false, "cwd": "", "timeout_sec": 60}
    }
  }' | jq
```

Les clés d’OS sont `linux`, `windows` et `darwin` (macOS). `kind` vaut `auto`, `command` ou `script`.

L’exécuter. Le corps accepte les mêmes cibles et options que les
[commandes sur plusieurs appareils](/docs/automation/command-execution/#several-devices) (`client_ids`, `group_ids`, `tags`,
`execute_concurrently`, `abort_on_error`) et renvoie une multi-tâche :

```shell
ENTRY_ID=4943d682-7874-4f7a-999c-b4ff5493fc3f
curl -s -u "$CREDS" -X POST "$PROCY/library/entries/$ENTRY_ID/run" \
  -H 'Content-Type: application/json' \
  --data-raw '{"group_ids": ["web-servers"], "execute_concurrently": true}' | jq
```

| Méthode et chemin | Effet |
| --- | --- |
| `GET /library/entries` | Lister les éléments. Filtres `filter[name]`, `filter[tags]`, `filter[os]`, `filter[builtin]`, `filter[deleted]=true` ; `sort` ; pagination. |
| `POST /library/entries` | Créer un élément (version 1). |
| `GET /library/entries/{id}` | Un élément avec ses implémentations. |
| `PUT /library/entries/{id}` | Enregistrer une nouvelle version : l’élément entier plus `base_version` ; `409 Conflict` si ce n’est pas la version active. `message` facultatif. |
| `DELETE /library/entries/{id}` | Supprimer. `409` avec les planifications qui l’utilisent, s’il y en a. |
| `POST /library/entries/{id}/undelete` | Restaurer un élément supprimé. |
| `GET /library/entries/{id}/used-by` | Les planifications qui exécutent l’élément. |
| `GET /library/entries/{id}/versions` | Les versions (métadonnées). |
| `GET /library/entries/{id}/versions/{n}` | Le contenu d’une version. |
| `POST /library/entries/{id}/versions/{n}/restore` | Restaurer la version `n` sous forme de nouvelle version (envoyer `base_version`). |
| `POST /library/entries/{id}/run` | Exécuter sur des appareils. |

Les anciens points de terminaison `/library/scripts` et `/library/commands` fonctionnent toujours, comme vues sur des éléments ayant une implémentation
principale, mais ils sont obsolètes. Utilisez `/library/entries` pour les nouveaux scripts.

## Comment les scripts s’exécutent sur un appareil {#how-scripts-run-on-a-device}

Le code s’exécute comme **script** lorsque vous choisissez Script, ou lorsque Auto détecte plusieurs lignes ou une ligne `#!`. L’appareil :

1. écrit le script dans un fichier temporaire au nom aléatoire dans `{data_dir}/scripts` (sous Linux, généralement
   `/var/lib/rport/scripts`),
2. l’exécute avec l’interpréteur, par exemple `sh /var/lib/rport/scripts/f68a779d-....sh`, ou
   `powershell -executionpolicy bypass -file C:\...\f68a779d-....ps1` sous Windows,
3. supprime le fichier, que le script ait réussi ou non.

### Exécution des scripts {#scripts-execution}

Les scripts nécessitent que les commandes à distance et les scripts à distance soient tous deux activés dans le `rport.conf` de l’appareil. L’option
**Activer les scripts et commandes à distance** (`-x`) du programme d’installation active les deux.

```toml
[remote-commands]
  enabled = true

[remote-scripts]
  enabled = true
```

Les scripts ne sont pas vérifiés par rapport à la liste de commandes autorisées (voir
[sécuriser votre environnement](/docs/automation/command-execution/#securing-your-environment)) : désactivez donc
`[remote-scripts]` sur un appareil qui ne doit exécuter que des commandes autorisées.

### Personnaliser un interpréteur {#customizing-an-interpreter}

L’interpréteur par défaut est `/bin/sh` sous Linux et macOS (ou l’interpréteur indiqué sur la ligne `#!` du script) et `cmd` sous
Windows. Autres valeurs :

* `powershell` sous Windows.
* `tacoscript` sous Linux et Windows (voir [ci-dessous](#tacoscript)).
* Un chemin absolu vers l’interpréteur de votre choix, comme `/usr/local/bin/zsh` ou
  `C:\Program Files\PowerShell\7\pwsh.exe`. Sous Linux et macOS, il doit accepter `-c`. Sous Windows, si le chemin contient
  « powershell » (quelle que soit la casse), `-Noninteractive -executionpolicy bypass -File` est ajouté pour vous.
* Un **alias** défini sur l’appareil, dans la section `[interpreter-aliases]` de `rport.conf`. L’alias peut aussi définir l’encodage
  d’entrée et de sortie :

  ```toml
  [interpreter-aliases]
    pwsh7 = 'C:\Program Files\PowerShell\7\pwsh.exe'
    pwsh7enc = ['C:\Program Files\PowerShell\7\pwsh.exe', 'windows-1252', 'cp437']
    bash = 'C:\Program Files\Git\bin\bash.exe'
  ```

  Envoyez ensuite `pwsh7` comme interpréteur.

### Exécuter un script par l’API {#run-a-script-through-the-api}

Envoyez le script encodé en base64. Sur un seul appareil :

```shell
CLIENT_ID=my-client
curl -s -u "$CREDS" -X POST "$PROCY/clients/$CLIENT_ID/scripts" \
  -H 'Content-Type: application/json' \
  --data-raw "{
    \"script\": \"$(base64 -w0 ./check.sh)\",
    \"interpreter\": \"/bin/bash\",
    \"cwd\": \"/tmp\",
    \"is_sudo\": false,
    \"timeout_sec\": 60
  }" | jq
```

La réponse contient l’ID de la tâche ; récupérez le résultat avec
`GET /clients/{client_id}/commands/{job_id}`, comme pour les [commandes](/docs/automation/command-execution/#one-device).

Sur plusieurs appareils, `POST /scripts` accepte les mêmes champs plus `client_ids`, `group_ids` ou `tags`,
`execute_concurrently` et `abort_on_error`, et renvoie une multi-tâche (`GET /commands/{job_id}`). Pour la sortie en direct,
utilisez le point de terminaison WebSocket `/api/v1/ws/scripts`.

Les requêtes d’API sont limitées à 10 Ko par défaut (`[api] max_request_bytes` sur les serveurs auto-hébergés). Pour un
script plus long, enregistrez-le comme élément de la bibliothèque et exécutez cet élément : la requête reste petite, quelle que soit la longueur du script.

### Tacoscript {#tacoscript}

[Tacoscript](https://github.com/openrport/tacoscript) exécute des scripts dans un format semblable aux états SaltStack sous Linux et
Windows, sans autre outil nécessaire : conditions sur les codes de sortie, les fichiers et les caractéristiques de l’hôte, installation de paquets, création de fichiers,
dépendances entre tâches et variables. Installez-le sur l’appareil (option **Installer Tacoscript avec le client Procy** du programme
d’installation, `-i`) et utilisez `tacoscript` comme interpréteur :

```yaml
# Affiche la date du jour.
date command:
  cmd.run:
    - names:
      - date
```
