---
title: 'Démarrage rapide : installer le serveur Procy'
weight: 10
slug: quick-start
source_hash: 41385600a792bab695279d4bc236f052f08d0d17d9ee54b4dfc702a0c52d9b2a
---

{{< toc >}}

Installez le serveur Procy (`rportd`) sur votre propre machine et connectez un premier client (`rport`) à la main. Cette page concerne l’auto-hébergement. Si vous préférez ne pas faire tourner de serveur, utilisez Procy hébergé : nous le faisons tourner pour vous sur [procy.sh](https://procy.sh), et vous commencez par [vous inscrire](/docs/hosted/getting-started/).

Le faire une fois à la main montre ce qui se passe en coulisses. Par la suite, vous ajouterez généralement les clients par [appairage](/docs/devices/client-pairing/) depuis l’interface web.

![Démarrage rapide : installer le serveur, le démarrer et copier l’empreinte, connecter un client, puis se connecter en SSH à travers le tunnel](/docs/images/procy-quick-start.svg)

## Obtenir les binaires {#get-the-binaries}

Téléchargez depuis la [dernière version](https://github.com/pohcee/procy-server/releases/latest) :

* le serveur : `rportd_<version>_linux_x86_64.tar.gz` ;
* le client : des archives `tar.gz` pour Linux, macOS et FreeBSD sur de nombreuses architectures, un `zip` et un `msi` pour Windows, ainsi que des paquets DEB et RPM.

Pour compiler à partir des sources, exécutez `make build` ; les binaires `rport` et `rportd` apparaissent dans le répertoire courant.

Les commandes ci-dessous recherchent d’abord la dernière version :

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
```

## Essayer sans installer {#try-it-without-installing}

Pour voir Procy fonctionner, lancez le serveur depuis n’importe quel compte non privilégié :

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rportd_${VERSION}_linux_x86_64.tar.gz"
tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz rportd
KEY=$(openssl rand -hex 18)
CLIENT_PASSWORD=$(openssl rand -hex 12)
./rportd --log-level info --data-dir /var/tmp/ --key $KEY --auth client1:$CLIENT_PASSWORD
```

`rportd` écoute les clients sur le port 8080 et écrit son empreinte dans `/var/tmp/rportd-fingerprint.txt`. Les clients utilisent l’empreinte pour vérifier qu’ils communiquent bien avec votre serveur.

Sur une autre machine, connectez un client et associez le port 2222 du serveur au port 22 du client :

```shell
./rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> <SERVER_IP>:8080 2222:22
```

Désormais, `ssh -p 2222 <SERVER_IP>` mène au client. Omettez le port du serveur (`./rport ... 22`) et le serveur en choisit un libre. `./rportd --help` et `./rport --help` listent toutes les options.

## Installer le serveur {#install-the-server}

Utilisez une machine accessible depuis Internet, idéalement dotée d’un nom DNS. Ci-dessous, elle s’appelle `procy.example.com`.

{{< hint type=caution >}}
**N’exécutez pas le serveur en root.** Il n’a pas besoin des droits root, et `rportd` refuse de démarrer en root sauf si vous définissez `allow_root`. Utilisez un utilisateur non privilégié, généralement `rport`.
{{< /hint >}}

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rportd_${VERSION}_linux_x86_64.tar.gz"
sudo tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rportd
sudo useradd -d /var/lib/rport -m -U -r -s /bin/false rport
sudo mkdir /etc/rport/ /var/log/rport/
sudo chown rport /var/log/rport/
sudo tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz -C /etc/rport/ rportd.example.conf
sudo cp /etc/rport/rportd.example.conf /etc/rport/rportd.conf
```

### Définir vos propres secrets {#set-your-own-secrets}

`rportd` refuse de démarrer avec les espaces réservés et valeurs d’exemple de `rportd.example.conf` (`<YOUR_SEED>`, `<YOUR_SECRET>`, `admin:foobaz`, `clientAuth1:1234`). Ouvrez `/etc/rport/rportd.conf` et définissez :

* `key_seed` dans `[server]` : une chaîne aléatoire dont est dérivée la paire de clés du serveur. Les clients épinglent l’empreinte qui en résulte ; conservez-la donc et ne la modifiez jamais.
* Les identifiants des clients dans `[server]`, par exemple `auth = "client1:<a strong password>"`. Pour des identifiants propres à chaque client, voir [authentification des clients](/docs/self-hosting/client-authentication/).
* Les identifiants de l’API dans `[api]`, par exemple `auth = "admin:<a strong password>"`. La configuration d’exemple active l’API sur le port 3000, et `rportd` ne la démarre pas sans authentification. Pour plusieurs utilisateurs, voir [authentification de l’API](/docs/api-and-cli/api-authentication/).

Pour définir `key_seed` depuis la ligne de commande :

```shell
KEY_SEED=$(openssl rand -hex 18)
sudo sed -i "s/key_seed = .*/key_seed = \"${KEY_SEED}\"/g" /etc/rport/rportd.conf
```

Laissez `jwt_secret` vide : `rportd` en génère un au premier démarrage et l’enregistre sous `rportd-jwt-secret.txt` dans le répertoire de données ; les sessions ouvertes survivent ainsi aux redémarrages.

### Vérifier qu’il démarre {#check-that-it-starts}

Démarrez le serveur au premier plan sous l’utilisateur `rport` :

```shell
sudo -u rport rportd -c /etc/rport/rportd.conf --log-level info
```

Suivez le journal avec `tail -f /var/log/rport/rportd.log`, et copiez l’empreinte depuis `/var/lib/rport/rportd-fingerprint.txt` : vos clients en ont besoin.

### L’exécuter avec systemd {#run-it-with-systemd}

Arrêtez `rportd` et enregistrez-le comme service :

```shell
sudo rportd --service install --service-user rport --config /etc/rport/rportd.conf
sudo systemctl enable --now rportd
```

Cela crée `/etc/systemd/system/rportd.service`.

{{< hint type=note title="La connexion est-elle chiffrée ?" >}}
Toujours. Les clients communiquent avec le serveur en SSH encapsulé dans HTTP, à l’aide de la paire de clés ECDSA du serveur. L’empreinte garantit qu’un client ne se connecte qu’à votre serveur : sans elle, un intermédiaire malveillant pourrait se faire passer pour votre serveur et prendre le contrôle de vos tunnels. Placez un proxy inverse TLS devant pour obtenir du SSH sur HTTPS.
{{< /hint >}}

## Connecter un client {#connect-a-client}

### L’essayer en ligne de commande {#try-it-on-the-command-line}

Sur le client, ici `client1.example.com`, installez le binaire :

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_linux_x86_64.tar.gz"
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rport
```

Redirigez le port 2222 de `procy.example.com` vers le port 22 du client :

```shell
rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> --data-dir=/tmp \
  procy.example.com:8080 2222:0.0.0.0:22
```

Le journal du serveur affiche le nouveau tunnel. `ssh -p 2222 procy.example.com` vous mène désormais au client, même s’il se trouve derrière un pare-feu.

### Exécuter un client Linux avec systemd {#run-a-linux-client-with-systemd}

```shell
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rport
sudo useradd -d /var/lib/rport -U -m -r -s /bin/false rport
sudo mkdir /etc/rport/ /var/log/rport/
sudo chown rport /var/log/rport/
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /etc/rport/ rport.example.conf
sudo cp /etc/rport/rport.example.conf /etc/rport/rport.conf
sudo rport --service install --service-user rport --config /etc/rport/rport.conf
```

Modifiez `/etc/rport/rport.conf`. Une configuration minimale :

```text
[client]
server = "procy.example.com:8080"
fingerprint = "<FINGERPRINT>"
auth = "client1:<CLIENT_PASSWORD>"
remotes = ['2222:22']
```

`remotes` met en place un tunnel permanent : le port 22 du client devient le port 2222 du serveur. Omettez-le pour vous connecter sans tunnel et ouvrir des tunnels [à la demande](/docs/remote-access/on-demand-tunnels/).

```shell
sudo systemctl enable --now rport
```

### Exécuter un client Windows {#run-a-windows-client}

Téléchargez `rport_<version>_windows_x86_64.zip` depuis la [dernière version](https://github.com/pohcee/procy-server/releases/latest) et extrayez-le dans `C:\Program Files\rport`. Renommez `rport.example.conf` en `rport.conf` et modifiez-le :

```text
[client]
server = "procy.example.com:8080"
fingerprint = "<FINGERPRINT>"
auth = "client1:<CLIENT_PASSWORD>"
remotes = ['3300:3389']
```

Cela rend le port 3389 (Bureau à distance) du client disponible sur le port 3300 du serveur. Testez-le depuis une invite de commandes disposant des droits d’administrateur :

```shell
cd "C:\Program Files\rport"
rport.exe -c rport.conf
```

S’il n’y a pas d’erreur, essayez une connexion Bureau à distance vers `procy.example.com:3300`. Arrêtez ensuite le client avec CTRL-C, puis enregistrez-le et démarrez-le comme service :

```shell
rport.exe --service install -c rport.conf
sc start rport
```

Le service démarre avec le système. Pour changer cela, exécutez `sc config rport start=disabled`.

### Autres systèmes {#other-systems}

[Installer et exécuter un client](/docs/devices/install-and-run-a-client/) couvre macOS et les autres programmes d’installation.

## Fichiers de configuration {#configuration-files}

Les deux programmes lisent le fichier de configuration indiqué avec `--config` (ou `-c`). Les exemples commentés [`rportd.example.conf`](https://github.com/pohcee/procy-server/blob/main/rportd.example.conf) et [`rport.example.conf`](https://github.com/pohcee/procy-server/blob/main/rport.example.conf) se trouvent dans les archives de version et listent tous les paramètres. Les options de ligne de commande et les variables d’environnement priment sur le fichier de configuration.

## Mises à niveau {#upgrades}

Arrêtez `rportd`, copiez le répertoire de données (`/var/lib/rport`) en lieu sûr, installez la nouvelle version et redémarrez-la. Elle migre ses bases de données au démarrage. Sur Postgres, suivez plutôt [les mises à niveau Postgres](/docs/self-hosting/postgres/#upgrades).

### Revenir de la 0.38 à la 0.37 {#going-back-from-038-to-037}

La 0.37 ne démarre pas sur des bases de données que la 0.38 a migrées. Avec la 0.38 encore installée, arrêtez le serveur, copiez le répertoire de données et ramenez les bases de données à la 0.37 :

```shell
sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.37
```

Installez ensuite la 0.37 et démarrez-la. Les [enregistrements de bureau](/docs/remote-access/session-recording/#remote-desktops) disparaissent de `recordings.db`, de même que le paramètre des bureaux ; les enregistrements de terminal restent. Leurs images restent dans `desktop-recordings` dans le répertoire de données (ou le `desktop_directory` que vous avez défini) : supprimez ce répertoire pour les supprimer. La 0.37 ouvre les bureaux à distance sans les enregistrer.

Les approbations d’un [bureau à distance enregistré](/docs/remote-access/access-requests/#recorded-remote-desktop-only) ou des deux prennent fin, et leurs demandes sont annulées. Un groupe de clients qui autorisait les bureaux enregistrés, ou les deux, n’autorise plus que les terminaux enregistrés, le paramètre le plus restrictif que connaisse la 0.37 ; dans une organisation dotée d’un groupe de bureaux enregistrés uniquement, les approbations de l’appareil et d’un terminal enregistré prennent fin aussi, et leurs demandes sont annulées, afin qu’aucune n’autorise un terminal là où seul un bureau était autorisé. Les personnes refont une demande.

### Revenir de la 0.36 à la 0.35 {#going-back-from-036-to-035}

La 0.35 ne démarre pas sur des bases de données que la 0.36 a migrées. Avec la 0.36 encore installée, arrêtez le serveur, copiez le répertoire de données comme ci-dessous et ramenez les bases de données à la 0.35 :

```shell
sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

Installez ensuite la 0.35 et démarrez-la. Ce que seule la 0.36 possède disparaît : les appareils d’entrée et de sortie supplémentaires des [tunnels entre appareils](/docs/remote-access/tunnels-between-devices/) (chacun conserve ses premiers), le paramètre des groupes de clients qui exigent [un terminal enregistré uniquement](/docs/remote-access/access-requests/#recorded-terminal-only) et les approbations correspondantes, ainsi que l’[accès des agents](/docs/automation/agent-access/). Aucune approbation ne laisse passer davantage qu’avant : dans une organisation où un groupe de clients exigeait des terminaux enregistrés uniquement, les approbations en cours d’un appareil prennent fin, de même que les approbations des agents. Les personnes refont une demande.

Pour remonter plus loin, jusqu’à la 0.34, ramenez plutôt les bases de données à la 0.34, de la même manière.

### Revenir de la 0.35 à la 0.34 {#going-back-from-035-to-034}

La 0.34 ne démarre pas sur des bases de données que la 0.35 a migrées : elle s’arrête avec `failed to open …: failed to migrate DB to the latest version: file does not exist`. Avec la 0.35 encore installée, ramenez-les d’abord en arrière :

1. Si `[oidc]` liste plusieurs fournisseurs, remettez la configuration à fournisseur unique, comme décrit dans [revenir en arrière](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster).
2. Arrêtez le serveur et copiez le répertoire de données :

   ```shell
   sudo systemctl stop rportd
   sudo cp -a /var/lib/rport /var/lib/rport.0.35
   ```

3. Ramenez les bases de données à la 0.34. La commande affiche une ligne par fichier :

   ```shell
   sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
   ```

4. Installez la 0.34 et démarrez-la.

Les appareils, les utilisateurs et leurs sessions, les groupes de clients et les tunnels entre appareils restent. Ce que seule la 0.35 possède disparaît : les [demandes d’accès](/docs/remote-access/access-requests/) et leurs paramètres, ainsi que les connexions par les autres fournisseurs d’identité. La 0.34 n’enregistre pas les terminaux : `recordings.db` et `recording-modes.json` restent dans le répertoire de données, inutilisés, et une organisation qui exige l’enregistrement obtient des terminaux sans enregistrement.

Pour avancer de nouveau, installez la 0.35 et démarrez-la. Elle migre de nouveau les bases de données, et les enregistrements reviennent. Configurez de nouveau les demandes d’accès.

## Étapes suivantes {#next-steps}

* Installez l’[interface web](/docs/self-hosting/web-ui/) et [activez HTTPS](/docs/self-hosting/securing-rportd-with-https/).
* Lisez comment [sécuriser le serveur](/docs/self-hosting/securing-the-server/).
* Laissez les clients attendre sans tunnel et ouvrez des [tunnels à la demande](/docs/remote-access/on-demand-tunnels/).
* Pour faire tourner plusieurs serveurs, ou plusieurs organisations sur un seul, passez à [Postgres](/docs/self-hosting/postgres/).
