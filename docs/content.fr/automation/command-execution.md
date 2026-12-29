---
title: "Exécuter des commandes à distance"
weight: 10
slug: command-execution
source_hash: f8b29aa28f00e184db3b731c9da5e8ccb46f0ded55913811305bb2f859661699
---
{{< toc >}}

Exécutez une commande ou un script sur un ou plusieurs appareils et voyez la sortie de chaque appareil au fur et à mesure qu’elle arrive. Cela fonctionne sur Procy
hébergé et sur les serveurs auto-hébergés. La commande et sa sortie transitent par la connexion que l’appareil maintient déjà ;
aucun tunnel n’est nécessaire.

![Exécution de commandes : vous envoyez une commande pour un groupe d’appareils ; le serveur crée une tâche par client ; chaque client vérifie la commande selon ses propres règles, l’exécute et renvoie le résultat](/docs/images/procy-commands.svg)

Chaque exécution est une **multi-tâche** : le serveur crée une **tâche** par appareil, chaque appareil vérifie la commande selon ses
propres règles, l’exécute et renvoie le code de sortie, la sortie standard et la sortie d’erreur.

## Avant de commencer {#before-you-start}

* L’appareil doit autoriser les commandes à distance. Lorsque vous installez un client depuis l’interface web, cochez **Activer les scripts et commandes
  à distance** (option `-x` du programme d’installation). Sans elle, l’appareil refuse les commandes avec « remote commands
  execution is disabled ». Pour exécuter des choses en tant que root sous Linux, cochez aussi **Donner les droits sudo aux scripts et commandes à distance**
  (`-s`). Voir [sécuriser votre environnement](#securing-your-environment) pour modifier cela plus tard.
* Votre groupe d’utilisateurs a besoin de l’autorisation **commands** (voir [autorisations](/docs/hosted/permissions-model/)).

## Exécuter depuis l’interface web {#run-from-the-web-interface}

Ouvrez **Commandes → Exécuter** dans le menu pour exécuter sur plusieurs appareils, ou la page d’un appareil, onglet **Commandes → Exécuter**, pour cet appareil seul.

1. **Cibles** (page Exécuter uniquement) : choisissez **Appareils**, **Groupes** ou **Tags** et ajoutez des cibles. Avec les tags, choisissez
   si un appareil doit avoir **Tous les tags** ou **N’importe quel tag**. Le nombre affiché à côté de Cibles indique combien d’appareils correspondent.
2. Choisissez **Code** pour saisir quelque chose, ou **Élément de la bibliothèque** pour exécuter un [élément de la bibliothèque](/docs/automation/scripts/) enregistré.
3. Saisissez la commande ou le script. **Exécuter en tant que** détermine comment il est envoyé :
   * **Auto** (par défaut) : une seule ligne s’exécute comme une commande ; plusieurs lignes, ou une première ligne commençant par `#!`, s’exécutent comme
     un script.
   * **Commande** : envoyée comme une seule ligne de commande. L’appareil la vérifie par rapport à sa liste de commandes autorisées.
   * **Script** : écrit dans un fichier temporaire sur l’appareil et exécuté avec l’interpréteur. Les scripts ne sont pas soumis à
     la liste de commandes autorisées.
4. **Options** :
   * **Interpréteur** : **Par défaut** (`/bin/sh`, ou la ligne `#!` du script ; `cmd.exe` sous Windows), **Bash**,
     **PowerShell (Windows)**, **cmd.exe (Windows)** ou **Tacoscript**. Vous pouvez aussi saisir le chemin d’un interpréteur ou un
     [alias d’interpréteur](/docs/automation/scripts/#customizing-an-interpreter).
   * **Répertoire de travail** : l’endroit où il s’exécute, comme `/var/www`.
   * **Délai d’expiration (secondes)** : combien de temps l’appareil surveille la commande (300 par défaut dans l’interface web). Après
     ce délai, le résultat est indiqué comme `unknown`, mais la commande continue de s’exécuter sur l’appareil.
   * **Exécuter avec sudo (Unix uniquement)** : l’exécute via `sudo -n`. L’appareil a besoin d’une règle sudo correspondante.
   * **Arrêter en cas d’erreur** : s’arrêter au premier appareil qui échoue, lorsque les appareils s’exécutent l’un après l’autre.
5. Cliquez sur **Exécuter sur _N_ appareils** (ou **Exécuter** sur la page d’un appareil).

Les résultats apparaissent par appareil au fur et à mesure, avec l’état, le code de sortie et la sortie. **Relancer les échecs** exécute de nouveau la même
chose sur les appareils qui ont échoué, et **Télécharger la sortie** enregistre toute la sortie dans un fichier. Si certains appareils ont refusé
l’exécution en tant que commande à cause de leur liste de commandes autorisées, la page propose de **l’exécuter en tant que script** sur ces appareils.

**Enregistrer dans la bibliothèque** conserve le code sous forme d’[élément de la bibliothèque](/docs/automation/scripts/) (donnez-lui d’abord un nom). Dans
l’onglet Exécuter d’un appareil, **Planification** transforme le code en [planification](/docs/automation/schedules/) pour cet appareil.

Les exécutions précédentes sont listées dans **Exécutions récentes** sur la page Exécuter ; ouvrez-en une pour voir le résultat de chaque appareil.

## Exécuter par l’API {#run-through-the-api}

Les exemples utilisent un [jeton d’API](/docs/api-and-cli/api-authentication/) et Procy hébergé :

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

### Un seul appareil {#one-device}

```shell
CLIENT_ID=my-client
curl -s -u "$CREDS" -X POST "$PROCY/clients/$CLIENT_ID/commands" \
  -H 'Content-Type: application/json' \
  --data-raw '{"command": "/usr/bin/uptime", "timeout_sec": 30}' | jq
```

La réponse contient l’ID de la tâche (`jid`). Récupérez le résultat avec cet ID :

```shell
JOB_ID=f72b69fd-f418-40c3-ab62-4ce2c2022c58
curl -s -u "$CREDS" "$PROCY/clients/$CLIENT_ID/commands/$JOB_ID" | jq
```

```json
{
  "data": {
    "jid": "f72b69fd-f418-40c3-ab62-4ce2c2022c58",
    "status": "successful",
    "client_id": "my-client",
    "command": "/usr/bin/uptime",
    "interpreter": "/bin/sh",
    "started_at": "2026-11-25T15:30:12.934238782Z",
    "finished_at": "2026-11-25T15:30:12.937267522Z",
    "created_by": "you@example.com",
    "timeout_sec": 30,
    "result": {
      "stdout": " 15:30:12 up 12 days,  3:04,  0 users,  load average: 0.01, 0.03, 0.00\n",
      "stderr": ""
    }
  }
}
```

`GET /clients/{client_id}/commands` liste les tâches précédentes de l’appareil.

### Plusieurs appareils {#several-devices}

`POST /commands` prend les cibles et les options dans le corps de la requête :

```shell
curl -s -u "$CREDS" -X POST "$PROCY/commands" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "command": "/usr/bin/uptime",
    "client_ids": ["client-1", "client-2"],
    "group_ids": ["web-servers"],
    "timeout_sec": 30,
    "execute_concurrently": true
  }' | jq
```

La réponse contient l’ID de la multi-tâche. `GET /commands/{job_id}` renvoie la multi-tâche avec la tâche de chaque appareil dans
`jobs` ; `GET /commands/{job_id}/jobs` liste uniquement les tâches. `GET /commands` liste les multi-tâches précédentes.

Champs du corps :

`command` (obligatoire)
: La ligne de commande.

`client_ids`, `group_ids`
: Les appareils et [groupes d’appareils](/docs/devices/client-groups/) sur lesquels exécuter. Vous pouvez les combiner.

`tags`
: Au lieu des ID, exécuter sur les appareils selon leurs tags : `{"tags": ["linux", "berlin"], "operator": "AND"}` (`AND` ou `OR`).
  Ne le combinez pas avec `client_ids` ni `group_ids`.

`interpreter`, `cwd`, `is_sudo`
: Comme dans l’interface web.

`timeout_sec`
: Combien de temps chaque appareil surveille la commande. Par défaut, le `run_remote_cmd_timeout_sec` du serveur (60 secondes).

`execute_concurrently`
: `true` exécute sur tous les appareils à la fois. La valeur par défaut `false` les exécute l’un après l’autre.

`abort_on_error`
: Avec des exécutions séquentielles, s’arrêter au premier appareil qui échoue (`true` par défaut). Sans effet avec
  `execute_concurrently: true`.

Pour exécuter un script plutôt qu’une commande, utilisez les points de terminaison des scripts décrits dans
[scripts et bibliothèque](/docs/automation/scripts/#run-a-script-through-the-api). Pour suivre la sortie en direct, utilisez le
point de terminaison WebSocket `/api/v1/ws/commands` ; voir la [référence de l’API](/docs/api/).

## Sécuriser votre environnement {#securing-your-environment}

Une commande s’exécute sous l’utilisateur sous lequel tourne le client Procy. Sous Linux, c’est l’utilisateur non privilégié `rport` (n’exécutez jamais le
client en tant que root) ; sous Windows, le client s’exécute sous un compte de service doté de droits d’administration.

Ce qu’un appareil accepte est défini dans son propre `rport.conf`, si bien qu’un compte serveur compromis ou négligent ne peut pas passer outre.
La section `[remote-commands]` :

```toml
[remote-commands]
  ## Activer ou désactiver les commandes à distance (et les scripts).
  enabled = true

  ## Les commandes qui correspondent à l'une de ces expressions régulières sont autorisées. Utilisez des chemins complets.
  allow = ['^/usr/bin/.*', '^/usr/local/bin/.*', '^C:\\Windows\\System32\\.*']

  ## Les commandes qui correspondent à l'une de celles-ci sont refusées. Par défaut, les tubes, redirections et enchaînements de commandes sont refusés.
  deny = ['(\||<|>|;|,|\n|&)']

  ## Quelle liste est appliquée en premier.
  order = ['allow', 'deny']

  ## Quantité maximale de sortie lue, pour stdout et pour stderr, en octets (4 Mo par défaut).
  send_back_limit = 4194304
```

Le résultat enregistré d’une commande fait au plus 240 Ko environ, quelle que soit la valeur de `send_back_limit` : une sortie plus longue est tronquée, et le
résultat l’indique. Pour en obtenir davantage, écrivez la sortie dans un fichier et téléchargez ce fichier.

`order` fonctionne ainsi :

* `['allow', 'deny']` (par défaut) : une commande doit correspondre à une entrée `allow`, et ne doit correspondre à aucune entrée `deny`.
* `['deny', 'allow']` : une commande qui correspond à une entrée `deny` est refusée, sauf si elle correspond aussi à une entrée `allow` ;
  ce qui ne correspond à aucune des deux est autorisé. Par exemple, `deny = ['.*']` avec `allow = ['zip$']` n’autorise que les commandes
  qui se terminent par `zip`.

L’option **Activer les scripts et commandes à distance** du programme d’installation définit `allow = ['.*']` et `deny = []`, ce qui autorise
tout. Restreignez-la si un appareil ne doit exécuter que des commandes connues, par exemple :

```toml
allow = [
  '^/usr/bin/.*',
  '^/usr/local/bin/.*',
  '^sudo -n .*'
]
```

Sous Windows, par exemple :

```toml
allow = [
  '^C:\\Windows\\System32\\.*',
  '^C:\\Users\\Administrator\\scripts\\.*\.bat'
]
```

Avec une liste d’autorisation de ce type, envoyez les commandes avec leur chemin complet. Les scripts ne sont pas vérifiés par rapport à la liste d’autorisation ;
désactivez-les avec `[remote-scripts] enabled = false` si un appareil ne doit exécuter que des commandes autorisées. Redémarrez le
client après avoir modifié `rport.conf`.
