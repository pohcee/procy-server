---
title: "Connecter un lecteur réseau à distance"
weight: 8
slug: drives
source_hash: f5ae3de70ec118f7da72e95120fc8e81c49c78fc4565199e752cb26fcfddd57c
---
{{< toc >}}

{{< hint type=note >}}
**Bêta.** Les lecteurs sont une nouveauté. Conservez une sauvegarde de vos fichiers importants, et
[signalez-nous](https://github.com/pohcee/procy-cli/issues) tout problème.
{{< /hint >}}

Utilisez un dossier d’un appareil, ou un lecteur partagé de son réseau, comme lecteur sur votre ordinateur Windows ou
Linux. Les programmes y ouvrent et y enregistrent des fichiers comme sur n’importe quel autre lecteur. L’appareil n’a
besoin d’aucun port ouvert ni d’aucun nouveau logiciel, pas plus que le serveur de fichiers.

| Ce que vous connectez | Comment le serveur y accède |
| --- | --- |
| un disque ou un dossier d’un appareil Windows | le partage de fichiers Windows sur l’appareil lui-même |
| un dossier d’un appareil Linux | le serveur SSH de l’appareil |
| un lecteur partagé (Windows, Samba, un NAS) | par un appareil du même réseau, y compris un appareil Linux |

Pour copier un dossier d’un appareil vers un bucket Google Cloud Storage, ou faire d’un bucket un lecteur sur l’appareil
lui-même, voir le [stockage cloud](/docs/remote-access/cloud-storage/). Pour un seul endroit que toute l’organisation
ouvre comme lecteur, sans appareil intermédiaire, voir le [stockage partagé](/docs/remote-access/shared-storage/).

## Connecter un lecteur {#map-a-drive}

1. Ouvrez l’appareil, puis son onglet **Fichiers → Lecteurs**. **Connecter un lecteur**, en haut de la page, y mène aussi.
2. Cliquez sur **Connecter comme lecteur** sur un disque, un dossier ou un lecteur partagé.
3. Copiez la commande et exécutez-la sur votre ordinateur.

```shell
procy mount office-pc:C:/ P:
procy mount office-pc://nas/projects P:
procy mount web-01:/var/www ~/www
```

La première fois sur un ordinateur, installez `procy` et connectez-vous avec `procy login` :

```text
curl -fsSL https://procy.sh/install-cli | bash      on Linux
irm https://procy.sh/install-cli.ps1 | iex          on Windows, in PowerShell
```

Le lien **Première fois sur cet ordinateur ?**, sous la commande, le rappelle aussi. Sous Windows, le programme
d’installation installe également le pilote de lecteur (WinFsp), pour lequel Windows demande un administrateur.
Connecter un lecteur n’en demande aucun : faites-le depuis une invite de commandes normale, car l’Explorateur n’affiche
pas les lecteurs d’une invite ouverte avec « Exécuter en tant qu’administrateur ».

La connexion utilise les [identifiants](/docs/remote-access/terminal/#credentials) enregistrés pour l’appareil ; à
défaut, un nom d’utilisateur et un mot de passe vous sont demandés.

**Vous avez besoin de :** l’autorisation `tunnels` et un accès à l’appareil (voir [autorisations](/docs/hosted/permissions-model/)).

Un appareil dont le `rport.conf` contient `accept_from_server = false` n’accepte aucun lecteur, car c’est le serveur
Procy lui-même qui se connecte aux fichiers (voir [ce que l’appareil
accepte](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Son bouton **Connecter comme lecteur** est
désactivé, et `procy mount` s’arrête avec « NAME doesn’t accept connections made by the Procy server (its [connections]
accept_from_server setting). ». Sous Linux et macOS, `procy sshfs NAME:/path ~/mountpoint` monte à la place un dossier
d’un appareil doté d’un serveur SSH, chiffré de votre ordinateur jusqu’à l’appareil. Pour un appareil Windows, utilisez
`procy rdp NAME` : SSH n’y est pas nécessaire.

## Enregistrer un lecteur partagé {#save-a-shared-drive}

Cliquez sur **Ajouter un lecteur partagé** dans l’onglet Lecteurs, puis saisissez son adresse, comme `\\nas\projects`,
et un compte. Les autres le connectent ensuite en un clic sans jamais voir le mot de passe. Cela nécessite
l’autorisation `vault`. Vous pouvez réserver un lecteur partagé à un groupe d’utilisateurs, et le mettre en **lecture
seule** pour tous ceux qui le connectent avec ce compte. Les lecteurs ouverts se ferment en moins d’une minute lorsque
vous faites cela, ou lorsque vous le supprimez.

## Appareils Windows {#windows-devices}

Le partage de fichiers doit être activé, et le compte doit être autorisé à l’utiliser. Windows n’ouvre les disques
entiers (`C$`) qu’au compte Administrateur intégré et aux administrateurs d’un domaine. Pour les autres comptes,
partagez le dossier dont vous avez besoin et connectez ce partage, ou définissez `LocalAccountTokenFilterPolicy` sur
l’appareil, ce qui donne à tous ses administrateurs locaux les pleins droits via le réseau.

Des identifiants RDP enregistrés pour l’appareil ouvrent aussi les partages de l’appareil lui-même ; vous n’avez donc pas à en saisir d’autres.

## Enregistrement et connexions interrompues {#saving-and-broken-connections}

Un fichier que vous enregistrez est d’abord conservé sur votre ordinateur, puis envoyé quelques secondes plus tard.
L’onglet Lecteurs indique combien de fichiers ne sont **pas encore enregistrés**, de même que `procy mounts`.

* **Lorsque la connexion tombe**, le programme se reconnecte de lui-même. Ce que vous avez enregistré entre-temps est alors envoyé.
* **Lorsque vous déconnectez un lecteur**, `procy unmount` attend que tout soit envoyé. Avec `--now`, il n’attend pas,
  et le reste est envoyé lorsque vous connectez de nouveau le lecteur.
* **Lorsque votre ordinateur est éteint trop tôt**, le reste est envoyé lui aussi lorsque vous connectez de nouveau le lecteur.
* **Lorsque quelqu’un d’autre a modifié le fichier** après que votre programme l’a lu, rien n’est écrasé : votre version
  est enregistrée à côté, sous forme de copie dont le nom contient « conflict », de même que vos enregistrements
  suivants jusqu’à ce que vous renommiez ou supprimiez la copie.
* **Lorsqu’un fichier ne peut pas être enregistré pendant quelques minutes**, ou que le lecteur a besoin de votre mot de passe, un message à l’écran l’indique.

Un programme qui a lu la version la plus récente la remplace normalement. Supprimer un fichier le supprime, même si
quelqu’un l’a modifié depuis que vous l’avez vu.

Les modifications des autres apparaissent en moins d’une demi-minute, ou en quelques minutes dans les très gros dossiers.

L’ouverture d’un fichier verrouillé par un autre programme peut échouer, et les verrous que vous posez ne sont pas vus
par les autres. Ne conservez pas de bases de données ni de fichiers de données Outlook sur un lecteur connecté.

## Qui a connecté quoi {#who-has-mapped-what}

**Connectés actuellement**, dans l’onglet Lecteurs, liste les lecteurs d’un appareil : qui les a connectés, sur quel
ordinateur, et ce qui n’est pas encore enregistré. Vous pouvez y déconnecter vos propres lecteurs, et les
administrateurs ceux de tout le monde. La page Tunnels les affiche également : sur la carte, sur chaque appareil, et
dans la liste lorsque vous choisissez **Lecteurs**, avec les [lecteurs cloud et les
copies](/docs/remote-access/cloud-storage/#the-tunnels-page) des appareils.

Le journal d’audit indique qui a ouvert et fermé un lecteur, ainsi que le nom et la taille de chaque fichier modifié par
son intermédiaire. Il indique aussi quand un fichier a été endommagé parce que son enregistrement a été interrompu. Il
ne contient jamais le contenu d’un fichier, ni quels fichiers ont été lus.

## Sécurité {#security}

* Le contenu des fichiers passe par le serveur Procy, qui ne le stocke pas. Il est chiffré entre votre ordinateur et le serveur, et entre le serveur et l’appareil.
* Les connexions à un lecteur partagé qui n’est ni signé ni chiffré sont refusées, de même que les comptes invités. Un
  partage signé mais **non chiffré** est signalé comme tel : l’appareil, et le réseau entre lui et le serveur de
  fichiers, pourraient lire ce qui transite.
* NFS n’est pas encore pris en charge. Connectez le dossier d’un appareil Linux qui a monté le partage NFS.

## Paramètres en auto-hébergement {#self-hosted-settings}

Les lecteurs ne nécessitent aucune configuration. Pour modifier les limites, ou désactiver les lecteurs :

```toml
[drives]
  #disabled = false
  ## en même temps, dans ce processus, et pour un utilisateur
  #max_drives = 50
  #max_per_user = 10
  ## pour une organisation ; sans cela, il n’y a pas de limite propre
  #max_per_organization = 10
```

La copie de fichiers occupe jusqu’à 30 Mo de mémoire dans `rportd` par lecteur, et 60 Mo au pire, avec de très gros
dossiers. Un lecteur inactif n’en occupe presque pas. Derrière un proxy inverse, laissez les websockets sous
`/api/v1/ws/` ouverts longtemps, comme pour le [terminal](/docs/remote-access/terminal/#self-hosted-settings).
