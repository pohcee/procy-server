---
title: "procy sur un appareil"
weight: 25
slug: procy-on-a-device
source_hash: ad645f2b64741c3d4720aa09f6efbee97b152be057b8a5116180e0443a3d8456
---
{{< toc >}}

`procy` est un seul programme qui remplit deux rôles. Les personnes l’utilisent pour [se connecter aux appareils](/docs/remote-access/connecting-with-procy/).
Sur un appareil, ce même `procy` gère le client Procy avec `procy service` : il indique si le client tourne, le démarre
et l’arrête, affiche son journal et le met à jour. Le client lui-même reste un programme et un service distincts, `rport`, avec les
mêmes fichiers qu’auparavant.

Les archives et programmes d’installation du client qui incluent `procy` le placent à côté du client :

| | Linux | Windows |
| --- | --- | --- |
| Programme d’installation (appairage) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`, ajouté au `PATH` du système |
| Paquet deb ou rpm | `/usr/bin/procy` | |
| MSI | | `C:\Program Files\rport\procy.exe`, ajouté au `PATH` du système |

Une [mise à jour du client](/docs/devices/client-pairing/#updating-clients) installe ou met à jour `procy` en même temps que le
client, et les restaure ensemble en cas de retour arrière. Un appareil installé avant l’arrivée de `procy` l’obtient lors de sa prochaine mise à jour, et
continue de fonctionner de la même manière d’ici là. Si `/usr/local/bin/procy` est déjà un autre programme, le programme d’installation et la
mise à jour n’y touchent pas et le signalent ; le client est installé ou mis à jour malgré tout.

Sous macOS et FreeBSD, il n’y a pas de programme d’installation : l’archive du client contient `procy` à côté de `rport`, et vous copiez les deux à la main
(voir [Ajouter un appareil](/docs/devices/install-and-run-a-client/#by-hand-macos-and-other-systems)).

Pour vérifier si un appareil en dispose, exécutez `procy service status`. Si `procy` est introuvable, ou n’a pas de commande `service`,
l’appareil n’en dispose pas encore : [mettez à jour le client](/docs/devices/client-pairing/#updating-clients),
ou utilisez les commandes de [Sans procy](#without-procy).

## Installer procy ne fait pas d’un ordinateur un appareil {#installing-procy-doesnt-make-a-device}

Installer `procy` et se connecter à Procy ne font jamais d’un ordinateur un appareil, et ne permettent jamais à quiconque d’y accéder. Seul
l’appairage le fait : la commande d’installation issue de **Appareils → Ajouter un appareil**, qui écrit la configuration du client avec
les identifiants de l’appareil et démarre le client.

## Trois interrupteurs {#three-switches}

Tout ordinateur doté de `procy` a trois interrupteurs :

| Interrupteur | Ce qu’il signifie | Sur un portable après `procy login` | Sur un appareil après l’appairage |
| --- | --- | --- | --- |
| **Connect out** | Utiliser des services sur d’autres appareils | Activé | Désactivé, tant que personne ne s’y connecte |
| **Accept connections** | Permettre à Procy d’atteindre des services sur cet ordinateur | Désactivé | Activé |
| **Be managed** | Commandes à distance, scripts et réception de fichiers | Désactivé | Selon les [options du programme d’installation](/docs/devices/install-and-run-a-client/#installer-options) choisies |

- **Connect out** est activé pour un utilisateur qui s’est connecté avec `procy login`, ou qui utilise un jeton d’API. C’est par utilisateur : si
  une personne se connecte sur un appareil, il n’est activé que pour cette personne.
- **Accept connections** est activé lorsque le client est appairé et tourne. `tunnel_allowed` dans la section `[client]` de
  `rport.conf` limite les services que Procy peut atteindre.
- **Be managed** est activé lorsque l’appareil est appairé et qu’au moins l’un des éléments suivants est activé dans `rport.conf` : commandes à distance (`[remote-commands]`), scripts
  à distance (`[remote-scripts]`) ou réception de fichiers (`[file-reception]`). Pour les modifier, éditez
  `rport.conf` et exécutez `procy service restart`.

Accept connections peut être activé alors que Be managed est désactivé.

### Voir les interrupteurs {#see-the-switches}

```text
$ sudo "$(command -v procy)" status --switches
This computer: erp-gateway
  Connect out          off   Nobody is signed in to Procy here.
  Accept connections   on    Device erp-gateway on connect.procy.sh. The client is running.
                             Only these services: 127.0.0.1:22, 127.0.0.1:11112
  Be managed           on    Commands on, scripts off, file reception on.
Client: rport 0.31.0 (/usr/local/bin/rport, systemd). Last update: success, 0.30.3 to 0.31.0, 2026-12-20 10:04 UTC.
```

Sur un portable où quelqu’un s’est connecté :

```text
$ procy status --switches
This computer: alex-laptop
  Connect out          on    Signed in to procy.sh as alex (Example Org) until 2027-01-18.
  Accept connections   off   This computer isn't a device. Pairing makes it one.
  Be managed           off   This computer isn't a device.
```

`procy status` sans `--switches` affiche ce qu’il affichait auparavant. `procy service` et `procy status --switches` fonctionnent
aussi dans la version Bash de `procy` sur l’ordinateur d’une personne, qui exécute pour elle le programme `procy`. Sous Linux, un utilisateur normal ne peut pas lire
`rport.conf` : sans `sudo`, `procy status --switches` indique si le client tourne et invite à le relancer avec `sudo`
pour les détails. L’exemple donne à `sudo` le chemin complet, car sur certains systèmes il ne cherche pas dans `/usr/local/bin`. `--json` affiche la même chose au format JSON.
Aucune des deux commandes n’affiche jamais le mot de passe du client.

### Ce que dit le client lui-même {#what-the-client-says-itself}

`rport --print-switches` affiche les deux derniers interrupteurs au format JSON et se termine. Il ne fait que lire le fichier de configuration : il
ne se connecte pas et ne modifie rien.

```shell
sudo rport --print-switches -c /etc/rport/rport.conf
```

Sous Windows :

```powershell
& 'C:\Program Files\rport\rport.exe' --print-switches -c 'C:\Program Files\rport\rport.conf'
```

```json
{
  "v": 1,
  "accept_connections": {
    "on": true,
    "device": {
      "id": "",
      "name": "erp-gateway",
      "server": "https://connect.procy.sh"
    },
    "tunnel_allowed": ["127.0.0.1:22", "127.0.0.1:11112"],
    "accept_from_server": null,
    "accept_people": null
  },
  "be_managed": {
    "on": true,
    "commands": true,
    "scripts": false,
    "file_reception": true
  },
  "client": {
    "version": "0.32.0"
  }
}
```

- `v` est la version du format.
- Un `id` ou un `name` vide signifie que le client utilise l’ID ou le nom d’hôte du système.
- `tunnel_allowed` vaut `null` lorsque tous les services sont autorisés.
- `accept_from_server` et `accept_people` valent `null` lorsque `rport.conf` ne les définit pas, ce qui revient à accepter les deux.

Le client écrit le même JSON dans `switches.json` dans son répertoire de données à chaque démarrage (`/var/lib/rport` sous
Linux, `C:\Program Files\rport\data` sous Windows en cas d’installation avec le programme d’installation). Après une modification de `rport.conf`,
redémarrez le client.

Tout utilisateur de l’appareil peut lire ce fichier, s’il peut ouvrir le répertoire de données. Certains systèmes Linux créent ce
répertoire pour le seul utilisateur du client ; là, la lecture nécessite toujours `sudo`. Le fichier ne contient jamais de mot de passe ni d’autre
identifiant. Si le client ne peut pas l’écrire, il le consigne et fonctionne normalement. Les anciens clients ne l’écrivent pas.

## procy service {#procy-service}

```shell
procy service status [--json]
procy service start | stop | restart [--yes]
procy service logs [-f] [-n LINES]
procy service install --pairing-code CODE --server URL [-- INSTALLER FLAGS]
procy service install --config FILE
procy service update [--unstable] [--server URL] [--wait | --no-wait] [-- UPDATE SCRIPT FLAGS]
procy service update --status [--json]
procy service uninstall [--server URL] [--yes]
```

| Commande | Effet |
| --- | --- |
| `status` | La version du client, son chemin, le gestionnaire de services, s’il tourne, son fichier de configuration et le résultat de la dernière mise à jour. |
| `start`, `stop`, `restart` | Démarre, arrête ou redémarre le client avec le gestionnaire de services du système, et vérifie qu’il tourne ensuite ou qu’il est bien arrêté. |
| `logs` | Le journal du client : le `log_file` de `rport.conf`, sinon le journal systemd. `-f` le suit, `-n` définit le nombre de lignes. |
| `install --pairing-code` | Télécharge et exécute le programme d’installation d’un code d’appairage, comme le fait la commande issue de **Ajouter un appareil**. Ses options se placent après `--`. |
| `install --config` | Pour un client installé à la main : enregistre et démarre le service pour un `rport.conf` appairé. |
| `update` | Exécute le [script de mise à jour](/docs/devices/client-pairing/#updating-clients) comme le fait **Client update**. Ses options se placent après `--` ; `--unstable` pour le canal instable. Dans un terminal, il attend le résultat ; depuis un script, seulement avec `--wait`. `--no-wait` n’attend jamais. |
| `update --status` | Le résultat de la dernière mise à jour : `success`, `rolled_back`, `rollback_failed` ou `running`, avec les versions et les heures. |
| `uninstall` | Supprime le client, comme le fait la désinstallation du programme d’installation. La connexion d’une personne est conservée. Il demande d’abord confirmation ; `--yes` répond à la question. |

`--config FILE` sert pour un fichier de configuration situé ailleurs. Il fonctionne avec `status`, `logs` et `install` ; les autres
commandes utilisent toujours le service installé.

`status`, `logs` (lorsque le journal est lisible) et `update --status` fonctionnent en tant qu’utilisateur normal. Les autres nécessitent root ou un
administrateur. Sous Linux, macOS et FreeBSD, lancé depuis un terminal sans `sudo`, `procy` se relance lui-même avec `sudo` et
le signale ; depuis un script, il affiche la commande à exécuter et se termine avec le code 1. Sous Windows, il demande une élévation dans un terminal ;
depuis un script, exécutez-le dans un terminal ouvert en tant qu’administrateur.

Sur un système sans `sudo`, `procy` affiche la commande à exécuter en tant que root.

`procy service update` et, sous Linux, `procy service uninstall` ont besoin de connaître votre serveur. Ils utilisent `--server`, ou l’adresse que le programme d’installation ou la dernière mise à jour
a enregistrée dans `procy.json`. Un appareil installé avant l’arrivée de `procy` n’a pas de `procy.json` jusqu’à sa première mise à jour ; d’ici
là, ajoutez `--server https://procy.sh` (ou l’adresse de votre propre serveur). Utilisez `https` : en `http` simple, n’importe qui sur le
chemin peut modifier le script qui s’exécute ensuite en tant qu’administrateur, et `procy` vous en avertit.

Si vous tapez vous-même `sudo procy` : sous RHEL, Rocky et les autres systèmes dont `sudo` ne cherche pas dans `/usr/local/bin`, vous obtenez
« command not found ». Utilisez-y `sudo "$(command -v procy)"`.

macOS et FreeBSD n’ont pas encore de programme d’installation ni de script de mise à jour : sur ces systèmes, `install --pairing-code` et `update` le signalent et
se terminent avec le code 1. `install --config` et les autres commandes fonctionnent.

### À travers Procy lui-même {#over-procy-itself}

Vous êtes peut-être connecté à l’appareil à travers le client même que vous arrêtez, par exemple avec `procy ssh` ou par une commande
à distance. `procy` s’en charge :

- **`restart`** s’exécute en arrière-plan. Votre connexion est interrompue, mais le client est redémarré. Reconnectez-vous et
  consultez `procy service status`.
- **`stop` et `uninstall`** mettent l’appareil hors ligne, et personne ne peut le ramener par Procy. À travers la connexion propre du
  client, `procy` le signale et demande d’abord confirmation ; depuis un script, il ne change rien sans `--yes`. Il termine ensuite en
  arrière-plan.

`procy` reconnaît une commande à distance et une session SSH qui passent par le client de cet appareil. Il ne peut pas reconnaître une
connexion qui atteint l’appareil à travers un autre appareil. Dans une session de bureau à distance sous Windows, il ne peut pas le savoir, et
demande donc toujours confirmation.

### Désinstaller sous Windows {#uninstalling-on-windows}

`procy service uninstall` supprime un client mis en place par le programme d’installation (appairage). Supprimez un client installé par le MSI dans
**Paramètres → Applications** ; `procy` vous l’indique. Windows ne peut pas supprimer un programme en cours d’exécution : `procy` lance donc la désinstallation depuis
une copie de lui-même placée dans un dossier de `C:\Windows\Temp`, que seuls les administrateurs peuvent ouvrir. Windows supprime cette copie à son
prochain redémarrage.

### Codes de sortie {#exit-codes}

| Code | Signification |
| --- | --- |
| 0 | Terminé. Pour `update --status` : la dernière mise à jour a réussi |
| 1 | Erreur |
| 2 | Utilisation incorrecte |
| 10 | Une mise à jour est en cours |
| 11 | La mise à jour a été annulée : l’ancienne version tourne de nouveau |
| 12 | La mise à jour a échoué, et son annulation aussi |
| 13 | Aucune mise à jour enregistrée |

`procy service update` se termine aussi avec 11 et 12 lorsqu’il attend le résultat.

## Deux identités {#two-identities}

Un appareil a deux types d’identifiants, et `procy` n’utilise jamais l’un à la place de l’autre :

| | La connexion de la personne | Les identifiants de l’appareil |
| --- | --- | --- |
| Créés par | `procy login` | L’appairage |
| Stockés dans | `~/.config/procy` (Windows : `%APPDATA%\Procy`) de cet utilisateur | `/etc/rport/rport.conf` (Windows : `C:\Program Files\rport\rport.conf`) |
| Accordent | Ce que la personne a le droit de faire, jusqu’à expiration | Uniquement la connexion de cet appareil au serveur |

- `procy service` et `procy status` n’envoient jamais les identifiants de l’appareil nulle part et ne les affichent jamais.
- `procy login` n’écrit jamais sous `/etc/rport` ni sous `C:\Program Files\rport`, et refuse de s’exécuter sous le compte propre du client
  (`rport`, ou Local System sous Windows).
- Exécuté en tant que root, `procy service` ne prend l’adresse du serveur que dans sa ligne de commande, dans `/etc/rport/procy.json` ou dans
  `rport.conf`, jamais dans la connexion ou l’environnement d’un utilisateur.

`procy.json` (`/etc/rport/procy.json`, `C:\Program Files\rport\procy.json`) contient l’adresse d’appairage et l’emplacement où
`procy` a été installé. Il ne contient jamais d’identifiants.

## Windows n’a pas besoin de SSH {#windows-needs-no-ssh}

Rien dans le programme d’installation, la mise à jour, le MSI ou `procy service` ne demande SSH ni ne l’installe. Le bureau à distance fonctionne
sans lui.

## Sans procy {#without-procy}

Sur un appareil sans `procy`, les mêmes tâches fonctionnent comme avant :

| Tâche | Linux | Windows |
| --- | --- | --- |
| État | `systemctl status rport` | `Get-Service rport` |
| Redémarrage | `sudo systemctl restart rport` | `Restart-Service rport` (en tant qu’administrateur) |
| Journal | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| Mise à jour | [le script de mise à jour](/docs/devices/client-pairing/#updating-clients) | [le script de mise à jour](/docs/devices/client-pairing/#updating-clients) |
| Dernière mise à jour | `/var/lib/rport-update/status.json` | `C:\Program Files\rport\update\status.json` |

Sous Linux sans systemd, utilisez `sudo rc-service rport restart` (OpenRC) ou `sudo service rport restart`.
