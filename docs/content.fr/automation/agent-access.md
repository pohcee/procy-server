---
title: "Agents IA (MCP) : un accès encadré à vos appareils"
weight: 60
slug: agent-access
source_hash: c7f57b3faeeee7e9a34164796f24886d95126b564c773080500ac3b574394ebf
---
{{< toc >}}

L’accès des agents IA permet à un agent IA, comme Claude, un assistant dans votre éditeur ou votre propre agent, de faire quelques actions choisies sur
vos appareils, et rien d’autre. Un administrateur publie des **outils** nommés ; l’agent se connecte au point de terminaison
[MCP](https://modelcontextprotocol.io) du serveur avec un jeton, et voit et utilise exactement les outils qui lui sont publiés. Chaque appel
figure dans le journal d’audit, les appels risqués attendent l’approbation d’une personne, et un seul interrupteur arrête tous les agents à la fois.

C’est désactivé tant qu’un administrateur ne l’active pas, et rien n’est disponible pour un agent tant que cela ne lui a pas été publié.

## Comment les éléments s’articulent {#how-it-fits-together}

- Un **agent** est l’identité propre d’un agent IA, avec ses propres jetons et ses propres limites. Ce n’est pas un utilisateur : il n’a pas de mot de passe, pas
  de droits d’utilisateur, et il ne peut ni se connecter à l’interface web ni utiliser l’API. Dans les demandes d’accès et les historiques de tâches, il apparaît sous la forme
  `agent:<name>/<id>` (aucun identifiant ne peut commencer par `agent:`).
- Un **outil** est une action qu’un agent peut effectuer, sur des appareils que vous choisissez un par un :
  - un **script** de la bibliothèque, dans la version que vous choisissez, avec des **paramètres** que vous déclarez (type, longueur, motif, valeurs
    autorisées), ou
  - des **requêtes HTTP** vers un service atteint à travers les appareils (par exemple une API web locale sur `127.0.0.1:8080`),
    limitées aux méthodes et aux préfixes de chemin que vous choisissez, avec des en-têtes dont les valeurs proviennent du coffre-fort.
- Un **appel** est une utilisation d’un outil par un agent. Les appels sont listés dans **Agents IA → Activité** et dans le journal d’audit.

Les agents ne voient jamais d’appareils, d’outils ni quoi que ce soit d’autre qui ne leur est pas publié, pas même leurs noms.

## L’activer {#turn-it-on}

Les administrateurs ouvrent **Paramètres → Agents IA** :

1. Activez l’**Accès des agents** pour l’organisation.
2. Dans **Agents**, créez un agent, par exemple `triage`. Ses limites sont par défaut de 30 appels par minute et 2 simultanés.
3. Créez un **jeton** pour lui et copiez-le : il n’est affiché qu’une seule fois. Donnez-lui une date d’expiration si vous le pouvez.
4. Dans **Outils**, publiez un outil pour l’agent (voir ci-dessous).
5. Dans **Se connecter**, copiez la configuration pour le client de l’agent.

## Publier un script {#publish-a-script}

Choisissez un élément de la bibliothèque, la version à exécuter, les appareils et les agents. L’outil exécute exactement cette version : modifier
l’élément plus tard ne change rien tant qu’un administrateur ne publie pas de nouveau l’outil avec la nouvelle version (l’éditeur le propose).
Si l’élément ou la version est supprimé, l’outil cesse de fonctionner plutôt que d’exécuter autre chose.

Déclarez les paramètres du script. Chaque valeur parvient au script sous la forme d’une variable nommée `PROCY_PARAM_<NAME>`, définie en tête du
script et protégée par des guillemets adaptés à son shell :

| Appareil | Script | Variable |
| --- | --- | --- |
| Linux, macOS | `sh`, `bash`, `dash`, `zsh`, `ksh` (ainsi qu’un interpréteur vide avec une telle ligne `#!`) | `$PROCY_PARAM_SERVICE` |
| Windows | PowerShell | `$PROCY_PARAM_SERVICE` |
| Windows | `cmd` | `%PROCY_PARAM_SERVICE%` |

```sh
#!/bin/sh
# redémarre un service désigné par l'agent (un paramètre « service », motif [a-z0-9-]+)
systemctl restart "$PROCY_PARAM_SERVICE"
```

Procy vérifie chaque valeur par rapport à sa déclaration avant toute exécution, et refuse les valeurs qu’un shell pourrait interpréter comme
du code : les sauts de ligne et caractères de contrôle partout, les caractères hors ASCII pour PowerShell et, pour `cmd`, tout ce qui n’est pas
lettres, chiffres, espaces et `_ . , : @ + = / \ -`. Un script dont Procy ne sait pas protéger les valeurs pour l’interpréteur (par exemple Python)
ne peut être publié que sans paramètres. Malgré tout, écrivez des scripts qui utilisent les variables comme des données : mettez-les entre guillemets, et ne
les passez pas à `eval`, `Invoke-Expression` ni à un autre shell. Les guillemets n’empêchent pas une valeur d’être lue comme une option
ou un chemin par la commande qui la reçoit : une valeur qui commence par `-` (`--force`) est une option pour la plupart des commandes, et `..`
ou `\` (autorisé pour `cmd`) peut sortir d’un dossier. Donnez aux paramètres un motif qui refuse ce que le script n’attend pas, comme
`[a-z0-9][a-z0-9-]*`, et placez `--` avant les valeurs sur les lignes de commande qui l’acceptent.

L’éditeur d’outils indique lorsque la version choisie s’exécute en tant que root (ou en tant qu’administrateur) : l’appel d’un agent peut alors faire
tout ce que le script fait avec ces droits.

N’utilisez jamais de paramètres pour des secrets : un agent les envoie, et le script que Procy envoie à l’appareil les définit en tête, si bien que
la valeur figure dans la commande de la tâche, que le serveur conserve dans l’historique des tâches de l’appareil (les membres qui peuvent exécuter des commandes
peuvent la lire) et que l’appareil affiche dans sa liste de processus pendant l’exécution. Marquez un paramètre comme **sensible** pour que sa valeur
n’apparaisse ni dans le journal d’audit, ni dans la liste d’activité de Procy, ni dans ce qui est montré aux approbateurs ; l’historique des tâches la contient toujours.

## Publier des requêtes HTTP {#publish-http-requests}

Indiquez l’hôte et le port du service tels que l’appareil les voit (`127.0.0.1` par défaut), en HTTPS ou non, les **méthodes** (`GET` et
`HEAD`, sauf si vous en ajoutez) et les **préfixes de chemin** qu’un agent peut utiliser, par exemple `/api/v1/status/`. Procy refuse les chemins
qui sortent des préfixes, y compris par `..`, des caractères encodés ou un second hôte, et il ne suit jamais de redirection, si bien qu’un
service ne peut pas envoyer la requête de l’agent ailleurs.

Les en-têtes issus du coffre-fort (par exemple `Authorization: Bearer <value>`) sont ajoutés par le serveur. Un agent ne voit jamais leurs
valeurs : Procy les retire de ce que le service répond, y compris sous forme encodée. Une valeur doit compter au moins 6 caractères ; Procy
la lit avec le groupe du coffre-fort qu’elle avait au moment de la publication de l’outil, si bien que déplacer la valeur dans un autre groupe arrête l’outil.

Les réponses sont tronquées à 64 Kio sauf si vous choisissez davantage (jusqu’à 1 Mio), et une requête dispose de 30 secondes sauf si vous choisissez jusqu’à 120.

## Approbations {#approvals}

Chaque outil indique quels appels nécessitent l’approbation d’une personne :

- **Chaque appel**, la valeur par défaut pour les scripts.
- **Écritures**, la valeur par défaut pour les outils HTTP : les méthodes autres que `GET` et `HEAD`.
- **Jamais** : uniquement pour les scripts et requêtes qui ne peuvent rien endommager.

La demande dans Procy montre à l’approbateur l’agent, l’outil, ce qui serait exécuté, et chaque argument en entier : pour un script,
la valeur de chaque paramètre ; pour une requête HTTP, la méthode, le chemin complet et le corps exact. Les caractères de contrôle et de mise en forme
invisibles sont écrits en toutes lettres (`<U+202E>`), un `<U+` envoyé par l’agent est écrit `<U+003C>U+` pour qu’il ne puisse pas se faire passer
pour l’un d’eux, et les caractères hors ASCII sont signalés, si bien qu’un approbateur lit ce qui serait envoyé. Les seules valeurs non affichées sont
celles des paramètres sensibles : l’approbateur voit que l’agent en a choisi une, et combien de caractères elle compte. L’e-mail
envoyé aux approbateurs ne nomme que l’agent et l’appareil, et renvoie vers la demande dans Procy : rien de ce que l’appel envoie n’y figure.

Un appel qui nécessite une approbation envoie au total 16 Ko au maximum (ses arguments, son chemin et son corps, tels qu’ils sont montrés à l’approbateur), sinon
il est refusé avec la raison : en dehors des valeurs sensibles, Procy ne demande jamais à une personne d’approuver ce qu’il ne peut pas montrer
en entier. La demande d’un agent ne peut être approuvée que sur sa page, sous ses détails : la liste des demandes propose **Examiner**
pour elle, et non **Approuver**, et le serveur refuse une approbation qui n’est pas accompagnée des détails affichés par la page (une page plus
ancienne est invitée à se recharger). Procy oublie les détails une fois l’appel exécuté, ou une fois la demande refusée, annulée ou
expirée (en une minute environ), et au plus tard au bout d’une journée.

Un appel qui nécessite une approbation ne s’exécute pas. Procy dépose une [demande d’accès](/docs/remote-access/access-requests/) qui nomme
l’agent, l’outil et les arguments (les sensibles étant masqués), et répond à l’agent que l’appel attend une approbation,
avec un `call_id`. Une fois qu’une personne a approuvé, l’agent appelle de nouveau l’outil avec exactement les mêmes arguments, et il s’exécute
une fois : l’approbation prend fin après cet appel. Un autre appel, ou le même outil avec d’autres arguments, nécessite sa propre approbation.
L’agent peut demander à l’outil intégré `procy_call_status` si une décision a été prise sur son appel.

Sur un appareil d’un groupe d’appareils qui exige des demandes d’accès approuvées, un agent a aussi besoin d’une approbation avant les appels qui n’en nécessitent
pas eux-mêmes : il demande une heure sur l’appareil (ou le service), ou l’approbation la plus longue du groupe si elle est plus courte,
et ses appels s’exécutent jusqu’à la fin de l’approbation. Seule une telle demande de temps compte : l’approbation d’un appel permet à cet appel
de s’exécuter une fois et rien d’autre, même tant qu’elle dure. Modifier ou supprimer un outil met fin aux approbations de ses appels et annule
celles qui sont en attente.

Les personnes qui approuvent sont définies par les paramètres de demande d’accès des groupes d’appareils ; sur les appareils qui n’en ont pas, ce sont les administrateurs qui décident. Seule
une personne connectée à l’interface web peut approuver.

Un agent ne peut pas utiliser un appareil d’un groupe d’appareils qui n’autorise que les approbations de sessions enregistrées (un
[terminal enregistré](/docs/remote-access/access-requests/#recorded-terminal-only), un
[bureau à distance enregistré](/docs/remote-access/access-requests/#recorded-remote-desktop-only) ou les deux) : il ne peut pas y faire de
demande, et une approbation obtenue avant l’activation de ce paramètre ne permet plus d’exécuter un appel.

Les approbations d’un agent prennent fin, et ses demandes en attente sont annulées, lorsque l’agent est désactivé ou supprimé, lorsque son dernier
jeton est supprimé, et lorsque l’accès des agents est désactivé ; une demande que l’agent était en train de déposer entre-temps est annulée elle aussi. Un agent
fait ses demandes en tant que `agent:<name>/<id>`, si bien qu’un agent créé plus tard sous le même nom n’hérite d’aucune des approbations d’un ancien. Un agent peut
avoir au plus 10 demandes en attente et en faire 100 par jour ; au-delà, les appels qui nécessitent une approbation sont refusés, avec la
raison, pendant un certain temps.

## Connecter un agent {#connect-an-agent}

Le point de terminaison est `https://<your server>/api/v1/mcp` (affiché dans **Agents IA → Se connecter**). Les agents envoient leur jeton sous la forme
`Authorization: Bearer <token>`.

Avec **Claude Code** :

```sh
claude mcp add --transport http procy https://procy.example.com/api/v1/mcp \
  --header "Authorization: Bearer <token>"
```

**Claude** (web, bureau) : dans **Settings → Connectors**, ajoutez un connecteur personnalisé avec le point de terminaison comme URL, et ajoutez
l’en-tête `Authorization` avec la valeur `Bearer <token>` dans ses paramètres avancés.

**VS Code** (`.vscode/mcp.json` ; VS Code demande le jeton une fois et le conserve) :

```json
{
  "inputs": [{ "type": "promptString", "id": "procy-token", "description": "Procy agent token", "password": true }],
  "servers": {
    "procy": {
      "type": "http",
      "url": "https://procy.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer ${input:procy-token}" }
    }
  }
}
```

**Cursor** (`~/.cursor/mcp.json`) :

```json
{
  "mcpServers": {
    "procy": {
      "url": "https://procy.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer <token>" }
    }
  }
}
```

Les autres clients qui parlent MCP en Streamable HTTP fonctionnent aussi : le point de terminaison sert la version de protocole `2026-07-28` et les
versions antérieures `2025-03-26` à `2025-11-25`.

## Arrêter les agents {#stop-agents}

- **Arrêter tous les agents** : désactivez l’accès des agents dans **Paramètres → Agents IA**. Chaque nœud refuse immédiatement les nouveaux appels, et les appels
  en cours sont arrêtés en quelques secondes.
- Désactiver ou supprimer un agent, ou supprimer son jeton : même effet, pour cet agent.
- Dépublier un outil, ou le modifier : les appels en cours de cet outil sont arrêtés.

Un agent peut envoyer 300 requêtes par minute, comptées sur tous les nœuds, requêtes refusées comprises ; au-delà, le point de terminaison répond
`429` jusqu’à la minute suivante (chaque nœud s’en souvient et ne compte donc pas ces requêtes). Un échec de connexion (un mauvais
jeton) n’est pas compté contre une adresse : les jetons d’agent contiennent un secret de 256 bits impossible à deviner, et bloquer une adresse bloquerait tous les agents qui se trouvent derrière.

Un script déjà lancé sur un appareil continue de s’y exécuter jusqu’à sa fin ou jusqu’à sa limite de temps : Procy cesse
de l’attendre et enregistre l’appel comme annulé, mais ne peut pas l’arrêter sur l’appareil.

## Ce qui est enregistré {#what-is-recorded}

Chaque appel figure dans le journal d’audit (application `agent.tool`) avec l’agent (`agent:<name>/<id>`), l’outil et sa version,
l’appareil, les arguments (les sensibles sous la forme `[redacted]`, les longs tronqués ; pour HTTP, la méthode, le chemin et un hachage du
corps) et le résultat. Un refus est enregistré une fois ; le même type de refus, du même outil sur le même appareil, est ensuite
compté, quoi que l’agent ait envoyé, et le total est enregistré environ une minute plus tard. Le texte choisi par un agent (un nom, une valeur)
est tronqué à 64 caractères partout où Procy le répète, dans ses réponses, le journal du serveur et le journal d’audit. Une organisation
en lecture seule, ou ayant dépassé sa limite de transfert, refuse aussi les agents, mais seulement une fois leur jeton vérifié. Les modifications des
agents, des jetons, des outils et de l’interrupteur sont enregistrées avec l’administrateur qui les a faites ; lorsqu’un opérateur de la plateforme les
fait, les administrateurs de l’organisation en sont aussi informés par e-mail, comme pour le jeton d’API d’un compte de service. Ce qu’un agent a reçu
en retour est conservé un jour, pour que `procy_call_status` puisse lui répondre, puis oublié ; les appels eux-mêmes sont
conservés 90 jours (le journal d’audit garde son propre enregistrement). Les versions de la bibliothèque qu’un outil exécute sont conservées lorsque les anciennes versions sont
purgées.

## Le risque qui demeure {#the-risk-that-remains}

Considérez un agent comme un utilisateur que peut piloter quiconque est en mesure de placer du texte sous ses yeux : une page web, un e-mail, un ticket ou
la sortie d’un appareil. Procy limite ce qu’il peut faire ; il ne peut pas le forcer à faire ce qu’il faut.

- **La sortie n’est pas fiable.** Procy marque ce qu’un appareil ou un service a répondu comme données non fiables, entre des marqueurs que l’appareil
  ne peut pas falsifier, et le signale à l’agent, mais c’est au client et à son modèle de décider d’en tenir compte.
- **Les outils sont aussi sûrs que vous les faites.** Un script qui exécute ce qu’on lui donne, ou un point de terminaison de service qui modifie des choses
  via `GET`, confère ce pouvoir à l’agent. Publiez des outils restreints, gardez l’approbation **Chaque appel** pour tout ce qui
  modifie un appareil, et donnez aux agents le moins d’appareils possible.
- **Les approbations montrent ce qui s’exécute, pas ce que cela signifie.** Lisez les arguments, et le corps, avant d’approuver.
- **Les jetons sont des clés.** Quiconque possède le jeton d’un agent est cet agent. Donnez une expiration aux jetons, conservez-les dans le gestionnaire de secrets
  du client, et supprimez-les quand vous n’en avez plus besoin.
- **Des secrets dans d’autres encodages.** Procy retire une valeur du coffre-fort des réponses dans les encodages qu’il connaît (brut, URL,
  Base64, JSON) ; un service qui la renvoie transformée d’une autre manière, ou comme partie d’une valeur encodée plus grande, pourrait encore
  la révéler.
- **Les noms des appareils parviennent à l’agent.** Un outil liste ses appareils par leur nom (lettres, chiffres, espaces et `. _ : -` uniquement ; deux
  appareils de même nom reçoivent leurs ID entre parenthèses), si bien que quiconque nomme un appareil peut placer des mots sous les yeux de l’agent.
  Un appel désigne un appareil par un libellé exact que possède un seul appareil, sinon il est refusé.
- **Les paramètres sont visibles sur l’appareil et dans l’historique des tâches**, sensibles compris, pour quiconque peut lire les
  processus de l’appareil ou a le droit d’exécuter des commandes dans Procy.
