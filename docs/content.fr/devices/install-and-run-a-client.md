---
title: "Ajouter un appareil : installer le client Procy"
weight: 10
slug: install-and-run-a-client
source_hash: f4bd826a95c2ea743ad085824be75d37e4df83397bb7639c96fb486a3668798f
---
{{< toc >}}

Un appareil rejoint Procy lorsque le client Procy (`rport`) s’y exécute et se connecte à votre serveur. Cette page montre comment
installer le client : avec le programme d’installation en une ligne fourni par l’interface web sous Linux et Windows, ou à la main sous macOS
et sur d’autres systèmes. Elle s’applique à Procy hébergé et aux serveurs auto-hébergés.

## Avec le programme d’installation (Linux et Windows) {#with-the-installer-linux-and-windows}

L’interface web crée les identifiants de l’appareil et vous donne une commande d’une ligne qui installe et configure le
client. C’est ce qu’on appelle l’[appairage](/docs/devices/client-pairing/). Sur Procy hébergé, cela fonctionne d’emblée. Sur un
serveur auto-hébergé, [activez d’abord l’appairage](/docs/devices/client-pairing/#enable-pairing-self-hosted).

1. Ouvrez **Appareils** et choisissez **Ajouter un appareil**.
2. Saisissez un **ID** pour l’appareil, ou gardez celui qui a été généré, et un **Mot de passe** d’au moins 12 caractères (lettres,
   chiffres et `_ + - . :`), puis confirmez.
3. Dans la boîte de dialogue **Installer le client**, choisissez l’URL de connexion que l’appareil doit utiliser. Sur Procy hébergé, gardez
   `https://connect.procy.sh`.
4. Choisissez les [options du programme d’installation](#installer-options).
5. Copiez la commande correspondant au système de l’appareil et exécutez-la sur l’appareil.

Sous Linux, en tant que root ou avec `sudo` :

```shell
curl -fsSL https://procy.sh/pairing/<code> -o rport-installer.sh && sudo sh rport-installer.sh -x -r
```

Sous Windows, dans PowerShell en tant qu’administrateur :

```powershell
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$url="https://procy.sh/pairing/<code>"
try {
  Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile "rport-installer.ps1"
} catch {
  Write-Warning "Download failed: $_"
  Remove-Item rport-installer.ps1 -ErrorAction SilentlyContinue
}
powershell -ExecutionPolicy Bypass -File .\rport-installer.ps1 -x -r
```

Le programme d’installation vérifie que l’appareil peut joindre le serveur, télécharge et vérifie le client, écrit sa configuration,
l’installe en tant que service et le démarre. Les problèmes de connexion et les erreurs temporaires du serveur sont retentés pendant un court
moment ; si le serveur reste injoignable, le programme d’installation s’arrête et le signale.
Quelques secondes plus tard, l’appareil apparaît sur la page **Appareils**.

La commande contient un code qui ne fonctionne qu’une fois et expire au bout d’une heure. Si le téléchargement du programme d’installation échoue (par
exemple avec « error: 404 » pour un code déjà utilisé ou expiré), rien n’est exécuté. Pour obtenir un nouveau code, ouvrez **Paramètres → Identifiants
d’appareil**, trouvez l’ID de l’appareil et choisissez **Installer le client** dans son menu d’actions.

Sur Procy hébergé, et sur tout serveur fonctionnant avec Postgres, le mot de passe n’est stocké que sous forme de hachage : il ne peut donc plus être affiché une fois
la boîte de dialogue **Ajouter un appareil** fermée. **Installer le client** propose alors **Générer un nouveau mot de passe** : cela remplace le
mot de passe des identifiants par un nouveau, l’affiche une seule fois et crée la commande d’installation avec celui-ci. Un appareil qui utilise déjà
l’ancien mot de passe reste connecté jusqu’à sa prochaine connexion (une reconnexion ou un redémarrage), puis cesse de se connecter jusqu’à ce que
vous réinstalliez le client avec la nouvelle commande ou que vous placiez le nouveau mot de passe dans son paramètre `auth`.
L’[API](/docs/self-hosting/client-authentication/#manage-credentials-through-the-api) fait la même chose avec
`POST /clients-auth/{id}/password`.

{{< hint type=note >}}
Chaque jeu d’identifiants est destiné à un seul appareil. Pour ajouter un autre appareil, choisissez de nouveau **Ajouter un appareil**.
{{< /hint >}}

### Options du programme d’installation {#installer-options}

| Option | Option de ligne de commande | Effet |
| --- | --- | --- |
| Activer les scripts et commandes à distance | `-x` | Permet à Procy d’exécuter n’importe quelle [commande ou script](/docs/automation/command-execution/) sur l’appareil. Sans elle, les commandes à distance sont désactivées. |
| Donner les droits sudo aux scripts et commandes à distance | `-s` | Linux uniquement. Permet à l’utilisateur du client d’exécuter n’importe quoi avec `sudo` (`/etc/sudoers.d/rport-all-cmd`). |
| Activer le transfert de fichiers | `-r` | Vous permet d’[envoyer des fichiers](/docs/automation/file-reception/) à l’appareil. |
| Activer les droits sudo pour le transfert de fichiers | `-b` | Linux uniquement. Permet d’écrire les fichiers reçus n’importe où. Nécessite `-r`. |
| Installer Tacoscript avec le client Procy | `-i` | Installe aussi Tacoscript, un interpréteur de scripts. |

{{< hint type=note >}}
Sous Linux, le programme d’installation ignore actuellement `-r` et `-b` : la réception de fichiers est activée, sans droits sudo, après toute installation.
Le [script de mise à jour](/docs/devices/client-pairing/#updating-clients) applique ces deux options. Sous Windows, la réception de fichiers
n’est activée qu’avec `-r`.
{{< /hint >}}

Le programme d’installation Linux accepte aussi `-g <tag>` (ajouter un tag), `-a <user>` (exécuter le client sous un autre utilisateur que `rport`),
`-l` (SELinux), `-d` (un ID aléatoire au lieu de `/etc/machine-id`) et `-u` (désinstaller). Exécutez `sh rport-installer.sh -h`
pour la liste complète.

### Ce que met en place le programme d’installation {#what-the-installer-sets-up}

| | Linux | Windows |
| --- | --- | --- |
| Programme | `/usr/local/bin/rport` | `C:\Program Files\rport\rport.exe` |
| Configuration | `/etc/rport/rport.conf` | `C:\Program Files\rport\rport.conf` |
| Journal | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| Service | `rport` (systemd ou OpenRC) | `rport` |
| S’exécute en tant que | l’utilisateur `rport` | Local System |
| [`procy`](/docs/devices/procy-on-a-device/) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`, dans le `PATH` du système |
| Ses paramètres | `/etc/rport/procy.json` | `C:\Program Files\rport\procy.json` |

Les programmes d’installation des versions du client qui incluent `procy` le placent aussi à côté du client, pour que vous puissiez vérifier, redémarrer et
mettre à jour le client sur l’appareil avec `procy service` (voir [procy sur un appareil](/docs/devices/procy-on-a-device/)).
`procy.json` contient l’adresse d’appairage qu’utilise `procy service update`, et aucun identifiant. Si `/usr/local/bin/procy`
est déjà un autre programme, le programme d’installation n’y touche pas et le signale. Installer `procy` de cette façon ne connecte
personne.

Il écrit aussi un [fichier d’attributs](/docs/devices/attributes/) avec la ville et le pays de l’appareil comme libellés et, sous
Debian, Ubuntu et SUSE, les règles sudo dont le client a besoin pour lire l’[état des mises à jour](/docs/devices/supervising-update-status/).

Pour garder les clients à jour, voir [Mettre à jour les clients](/docs/devices/client-pairing/#updating-clients).

## À la main (macOS et autres systèmes) {#by-hand-macos-and-other-systems}

Le programme d’installation prend en charge Linux et Windows. Sous macOS, FreeBSD ou sur un système non couvert par le programme d’installation, installez le client
à la main. Il vous faut :

- l’**URL de connexion** : `https://connect.procy.sh` sur Procy hébergé, ou la `[server] url` de votre serveur ;
- l’**empreinte** du serveur, affichée dans **Paramètres → Infos serveur** ;
- un **ID et un mot de passe de client** : créez-les dans **Paramètres → Identifiants d’appareil** avec **Ajouter des identifiants**.

Les paquets du client pour tous les systèmes se trouvent sur la [page des versions](https://github.com/pohcee/procy-server/releases/latest).

### macOS {#macos}

Téléchargez le client et créez ses répertoires :

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
curl -L -o rport-mac.tar.gz \
  "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_darwin_$(uname -m).tar.gz"
test -e /usr/local/bin/ || sudo mkdir /usr/local/bin
sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ rport
rport --version
tar tzf rport-mac.tar.gz | grep -qx procy && sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ procy
sudo mkdir -p /etc/rport /private/var/log/rport /private/var/lib/rport
sudo tar xzf rport-mac.tar.gz -C /etc/rport rport.example.conf
sudo mv /etc/rport/rport.example.conf /etc/rport/rport.conf
```

Définissez le serveur, les identifiants et l’empreinte dans la configuration :

```shell
CONNECT_URL="https://connect.procy.sh"
FINGERPRINT="<FINGERPRINT>"
CLIENT_ID="<CLIENT_ID>"
PASSWORD="<CLIENT_PASSWORD>"
CONFIG_FILE=/etc/rport/rport.conf
sudo sed -i '' "s|#*server = .*|server = \"${CONNECT_URL}\"|g" "$CONFIG_FILE"
sudo sed -i '' "s/#*auth = .*/auth = \"${CLIENT_ID}:${PASSWORD}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*fingerprint = .*/fingerprint = \"${FINGERPRINT}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = .*C.*Program Files.*/""/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = /log_file = /g" "$CONFIG_FILE"
```

Testez-le d’abord au premier plan :

```shell
sudo rport -c /etc/rport/rport.conf
```

Il n’affiche rien lorsqu’il fonctionne, et l’appareil apparaît dans l’interface web. Arrêtez-le avec Ctrl+C.

Le client doit s’exécuter sous son propre utilisateur, ni en root ni sous l’utilisateur intégré `daemon`. Créez un utilisateur système
`rport` :

```shell
cat <<"EOF" | sudo bash
set -e
username="rport"
if id ${username} >/dev/null 2>&1; then echo "User ${username} exists"; exit 0; fi
for (( uid = 500;; --uid )); do
  if ! id -u $uid &>/dev/null && ! dscl /Local/Default -ls Groups gid | grep -q [^0-9]$uid\$; then
    dscl /Local/Default -create Groups/_$username
    dscl /Local/Default -create Groups/_$username Password \*
    dscl /Local/Default -create Groups/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Groups/_$username RealName "Procy client"
    dscl /Local/Default -create Groups/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username
    dscl /Local/Default -create Users/_$username NFSHomeDirectory /private/var/lib/rport
    dscl /Local/Default -create Users/_$username Password \*
    dscl /Local/Default -create Users/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Users/_$username RealName "Procy client"
    dscl /Local/Default -create Users/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username UniqueID $uid
    dscl /Local/Default -create Users/_$username UserShell /bin/sh
    dscl /Local/Default -delete /Users/_$username AuthenticationAuthority
    dscl /Local/Default -delete /Users/_$username PasswordPolicyOptions
    break
  fi
done
chown rport /private/var/log/rport /private/var/lib/rport
EOF
```

Installez et démarrez le service avec `procy`, qui vérifie d’abord que `rport.conf` contient un serveur et des identifiants :

```shell
procy service install --config /etc/rport/rport.conf
procy service status
```

Les versions antérieures à l’arrivée de `procy` n’ont pas de `procy` dans l’archive. Installez et démarrez alors le service avec `rport`
lui-même :

```shell
sudo rport --service install --service-user rport -c /etc/rport/rport.conf
sudo rport --service start
sudo launchctl list | grep "rport$"
```

La première colonne affiche l’ID du processus lorsque le client tourne, par exemple `9942 0 rport`. Un `-` à la place signifie que le
service est installé mais que le client ne peut pas démarrer. La cause habituelle est que l’utilisateur `rport` ne peut pas écrire dans le répertoire
des journaux. Pour voir l’erreur, faites pointer `StandardOutPath` et `StandardErrorPath` dans `/Library/LaunchDaemons/rport.plist` vers
des fichiers sous `/tmp`, puis rechargez :

```shell
sudo launchctl unload /Library/LaunchDaemons/rport.plist
sudo launchctl load /Library/LaunchDaemons/rport.plist
sudo launchctl start rport
```

Le service démarre au démarrage du système. `procy service restart` et `procy service logs` redémarrent le client et affichent son
journal. macOS n’a pas encore de script de mise à jour : pour mettre à jour le client, remplacez `rport` (et `procy`) par les fichiers d’une archive
plus récente et redémarrez le service.

### Autres systèmes {#other-systems}

Sur les autres systèmes, téléchargez l’archive correspondant à votre système et à votre architecture depuis la
[page des versions](https://github.com/pohcee/procy-server/releases/latest), copiez `rport` dans un répertoire du PATH et
partez du fichier `rport.example.conf` fourni : définissez `server`, `auth` et `fingerprint` dans la section `[client]`.
Si l’archive contient `procy` (sous FreeBSD, par exemple), copiez-le à côté de `rport`, créez un utilisateur système `rport` et exécutez
`procy service install --config <config file>` : cela enregistre le service, qui s’exécute sous l’utilisateur `rport`, et le
démarre. Sans `procy`, `rport --service install -c <config file>` l’enregistre comme service là où le système
le permet.

## Ce que l’appareil accepte {#what-the-device-accepts}

Par défaut, un appareil accepte toutes les connexions que Procy peut établir vers lui. La section `[connections]` de son `rport.conf`
peut en refuser deux types :

```toml
[connections]
  ## Connexions que le serveur Procy établit lui-même : terminal, bureau, fichiers et pages web sur le site, lecteurs
  ## (procy mount), ports publics et anciennes versions de procy. Elles peuvent être lues sur le serveur.
  #accept_from_server = true
  ## Personnes qui utilisent procy sur leur propre ordinateur. Leurs connexions sont chiffrées jusqu'à cet appareil.
  #accept_people = true
```

Redémarrez le client après une modification.

**`accept_from_server = false`** refuse ce que fait le serveur Procy lui-même : le terminal, le bureau
à distance et les fichiers du site web, les [lecteurs](/docs/remote-access/drives/), les [tunnels de port](/docs/remote-access/managing-tunnels/),
y compris les `remotes` propres à l’appareil, et les connexions `procy` qui ne seraient pas chiffrées jusqu’à l’appareil. Les personnes peuvent toujours
se connecter avec `procy ssh`, `procy rdp` et `procy forward`, avec un chiffrement de leur ordinateur jusqu’à l’appareil.

**`accept_people = false`** refuse [`procy`](/docs/remote-access/connecting-with-procy/) sur les ordinateurs des personnes :
`forward`, `connect`, `ssh`, `scp`, `rsync`, `sshfs` et `rdp`, y compris dans des scripts avec un jeton d’API. Le site web, les lecteurs
et les tunnels fonctionnent toujours, sauf si `accept_from_server` vaut aussi `false`.

- **Les commandes, scripts et la réception de fichiers ne sont pas concernés.** Ils servent à gérer l’appareil, ce ne sont pas des connexions vers
  lui, et ils ont leurs propres paramètres.
- **`tunnel_allowed` s’applique aux deux**, comme avant : ce qui est accepté ne peut toujours atteindre que les cibles qu’il liste.
- **Les `remotes` propres à l’appareil nécessitent `accept_from_server`.** Avec `accept_from_server = false`, le client les ignore,
  consigne `remotes are ignored: [connections] accept_from_server = false` et se connecte sans eux.
- **C’est l’appareil qui l’impose.** Il rejette une connexion qu’il n’accepte pas, quoi que fasse le serveur. Le serveur
  connaît aussi ces paramètres et refuse en amont, avec un message qui indique ce qui fonctionne à la place.

La page de l’appareil indique ce qu’il accepte : « Accepte les connexions de » « Le serveur Procy » et « Les personnes avec procy », chacun avec
oui ou non. Les anciens clients n’ont pas ces paramètres et acceptent les deux ; leur page n’affiche rien.

Lorsqu’un appareil n’accepte pas le serveur, le site web indique « NAME n’accepte pas les connexions établies par le serveur Procy :
le site web ne peut donc pas y ouvrir de terminal, de bureau ni de fichiers. Depuis votre ordinateur : … » avec le moyen d’y accéder : `procy ssh NAME`,
ou `procy rdp NAME` pour un appareil Windows. Rien sous Windows ne nécessite SSH.

**Pour tenir à l’écart un serveur Procy contrôlé par quelqu’un d’autre**, mettez les deux à `false`. Un serveur pourrait sinon se porter garant
de la clé d’une personne de son choix. Une liste de clés de personnes que l’appareil accepte quoi que dise le serveur
(`people_keys`) n’est pas encore disponible. Avec les deux à `false`, il ne reste que les commandes, les scripts et la réception de fichiers.

### Des connexions qui survivent à une coupure {#connections-that-survive-a-break}

La connexion `procy` d’une personne (`ssh`, `scp`, `rsync`, `rdp`, `forward`) continue après une courte coupure de son chemin : un
redémarrage ou une mise à jour du serveur Procy, ou un changement de réseau de part ou d’autre. L’application constate une pause, puis
continue ; rien n’est perdu ni répété. Pendant ce temps, l’appareil garde ouverte sa connexion au service (sshd, RDP, …).
Trois paramètres de `[connections]` contrôlent ce comportement :

```toml
[connections]
  #resume = true
  #resume_hold = '90s'
  #resume_memory = '64MiB'
```

- **`resume`** le désactive avec `false`. Les connexions se terminent alors à la moindre coupure, comme avant.
- **`resume_hold`** est la durée pendant laquelle l’appareil conserve une connexion dont le chemin a été coupé, de `10s` à `10m`. Au-delà, il
  ferme la connexion au service.
- **`resume_memory`** est la mémoire maximale pour les données de toutes ces connexions, de `1MiB` à `4GiB`. Au-delà, les nouvelles
  connexions fonctionnent toujours mais se terminent à la coupure suivante. Un petit appareil peut indiquer `'8MiB'`.

Une valeur inutilisable n’empêche pas le client de fonctionner : il consigne l’erreur et utilise la valeur par défaut. Redémarrez le client après
une modification.

Tant qu’une telle connexion est ouverte, l’appareil vérifie sa connexion au serveur toutes les 5 secondes, et la considère comme perdue
après 20 secondes sans rien recevoir. Lorsqu’il conserve une connexion dont le chemin a été coupé, il se reconnecte dans les 5
secondes. Une connexion qu’il conserve est fermée en 15 secondes environ lorsque la personne a perdu l’accès à l’appareil. Lorsque la
personne s’est déconnectée pendant la coupure, personne ne peut la poursuivre, et elle est fermée à la fin de son délai de conservation.

Ce que cela ne permet pas : un redémarrage du client, ou du `procy` de la personne, met fin aux connexions, comme avant. Cela nécessite un
client, un serveur et un `procy` qui le prennent tous en charge ; avec une version plus ancienne, les connexions fonctionnent comme avant.

## Vérifier la connexion {#check-the-connection}

Si l’appareil n’apparaît pas :

- Consultez le journal du client (voir le tableau ci-dessus).
- Vérifiez que l’appareil peut joindre le serveur. Pour Procy hébergé, voir
  [Exigences réseau](/docs/hosted/network-requirements/#checking-from-a-device).
- Vérifiez que les identifiants existent toujours dans **Paramètres → Identifiants d’appareil**, et qu’aucun autre appareil ne les utilise.

## Supprimer un appareil {#remove-a-device}

1. Sur l’appareil, désinstallez le client : exécutez `procy service uninstall` (sous Windows, cela demande les droits
   d’administrateur), ou sous Linux le programme d’installation avec `-u` ; sur les autres systèmes sans `procy`, exécutez
   `rport --service uninstall` et supprimez les fichiers. La connexion `procy` d’une personne sur l’appareil est conservée.
2. Dans l’interface web, supprimez l’appareil et ses identifiants dans **Paramètres → Identifiants d’appareil**. Un appareil dont les
   identifiants existent toujours peut se reconnecter.
