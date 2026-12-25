---
title: "Appairer et mettre à jour les clients"
weight: 20
slug: client-pairing
source_hash: f2f4e567af02b26c57afb9d95002e04dfb62dead36c45e4afc6c975ba4eec33e
---
{{< toc >}}

L’appairage installe un client avec une commande d’une seule ligne. Vous créez un code d’appairage, exécutez la commande générée sur l’appareil,
et le programme d’installation configure `rport` avec la bonne adresse de serveur, la bonne empreinte et les bons identifiants. Le même service vous fournit
un script pour mettre à jour les clients en toute sécurité. Sur Procy hébergé, l’appairage est toujours activé. Sur un serveur auto-hébergé, vous l’activez dans
`rportd.conf`. Pour les étapes dans l’interface web, voir [Ajouter un appareil](/docs/devices/install-and-run-a-client/).

![Appairage : créez un code dans l’interface web, exécutez la commande d’une ligne sur l’appareil, le programme d’installation configure le client Procy, et le client se connecte](/docs/images/procy-pairing.svg)

## Fonctionnement de l’appairage {#how-pairing-works}

1. L’interface web crée des identifiants de client et les confie au serveur (`POST /pairing`). Le serveur
   répond avec un code d’appairage et les commandes Linux et Windows.
2. Sur l’appareil, la commande télécharge `<server>/pairing/<code>`. Le serveur renvoie un programme d’installation dans lequel sont intégrés les
   identifiants, l’URL de connexion et l’empreinte du serveur : un script shell pour `curl` et `wget`,
   du PowerShell pour `Invoke-WebRequest`.
3. Le programme d’installation télécharge le paquet du client, le vérifie par rapport aux sommes de contrôle publiées, écrit `rport.conf`,
   installe le service et le démarre. Le client se connecte.

Sur Procy hébergé, le serveur est `https://procy.sh` et les clients se connectent à `https://connect.procy.sh`.

### Sécurité {#security}

- Un code d’appairage donne accès aux identifiants du client contenus dans le programme d’installation. Les codes comptent 20 caractères aléatoires, ne servent qu’une fois
  et expirent au bout d’une heure (en auto-hébergement : `code_ttl`).
- Les codes sont conservés en mémoire. Sur un serveur auto-hébergé, redémarrer `rportd` invalide tous les codes en cours.
- Les recherches de code infructueuses sont limitées en débit par adresse IP, et les réponses ne sont jamais mises en cache.
- Le programme d’installation refuse un paquet dont la somme de contrôle ne correspond pas.

## Activer l’appairage (auto-hébergé) {#enable-pairing-self-hosted}

Ajoutez une section `[pairing]` à `/etc/rport/rportd.conf` :

```toml
[pairing]
  enabled = true
  ## URL publique de base de rportd utilisée dans les commandes. Par défaut, [api] base_url,
  ## et à défaut le schéma et l'hôte de chaque requête.
  url = "https://procy.example.com"
  ## Emplacement depuis lequel le programme d'installation télécharge les paquets du client. Obligatoire.
  downloads_url = "https://procy.example.com/downloads"
  ## Durée de validité d'un code. 1h par défaut.
  #code_ttl = "1h"
  ## Un code cesse de fonctionner après son premier téléchargement. Mettre à true pour permettre sa réutilisation jusqu'à son expiration.
  #allow_code_reuse = false
```

Listez dans `[server] url` les adresses auxquelles les clients doivent se connecter. La première est celle proposée par défaut dans l’interface web.
Les adresses non spécifiées et de bouclage (`0.0.0.0`, `127.0.0.1`, `localhost`) ne sont jamais données aux clients.

```toml
[server]
  url = ["https://connect.example.com", "http://connect.example.com"]
```

Redémarrez le serveur avec `sudo systemctl restart rportd.service`. Servez `rportd` en
[HTTPS](/docs/self-hosting/securing-rportd-with-https/), puisque les programmes d’installation contiennent des identifiants.

Lorsque l’appairage est activé, `rportd` sert ces routes :

| Route | Accès | Renvoie |
| --- | --- | --- |
| `POST /pairing` | administrateurs de l’API | un code d’appairage et les commandes Linux et Windows |
| `GET /pairing/<code>` | toute personne disposant du code | le programme d’installation |
| `GET /pairing/update` | tout le monde | le script de mise à jour du client |

L’[API de statut](/docs/api/) indique `<url>/pairing` comme `pairing_url`, si bien que l’interface web la trouve sans autre
configuration.

### Servir les paquets du client {#serve-the-client-packages}

Le programme d’installation ne télécharge pas depuis GitHub. Il s’attend à trouver les paquets du client sous `downloads_url`, selon cette arborescence :

```text
<downloads_url>/rport/stable/VERSION
<downloads_url>/rport/stable/SHA256SUMS
<downloads_url>/rport/stable/rport_linux_<arch>.tar.gz
<downloads_url>/rport/stable/rport_windows_x86_64.zip
```

`VERSION` contient le numéro de version et `SHA256SUMS` les sommes de contrôle des archives. `<arch>` est la sortie de
`uname -m`, avec `aarch64` sous la forme `arm64` et `armv6l`/`armv7l` sous la forme `armv6`/`armv7`. Prenez les archives sur la
[page des versions](https://github.com/pohcee/procy-server/releases/latest) et renommez-les sans le numéro de version. Pour
l’option `-t` (instable), publiez la même arborescence sous `rport/unstable/`. Pour proposer Tacoscript, publiez-le sous
`<downloads_url>/tacoscript/stable/`.

N’importe quel serveur web statique convient, par exemple un dossier sous le `doc_root` de `rportd`.

### Créer un code par l’API {#create-a-code-through-the-api}

Vous pouvez créer un code sans l’interface web. Il vous faut un administrateur et des identifiants de client que le serveur
accepte, par exemple issus du [point de terminaison `/clients-auth`](/docs/self-hosting/client-authentication/) :

```shell
curl -s -u admin:$TOKEN https://procy.example.com/pairing \
  -H "Content-Type: application/json" \
  --data-raw '{
    "connect_url": "https://connect.example.com",
    "fingerprint": "<FINGERPRINT>",
    "client_id": "client7",
    "password": "<CLIENT_PASSWORD>"
  }'
```

La réponse contient `pairing_code`, `expires` et les commandes dans `installers.linux` et `installers.windows`. L’empreinte
est affichée dans **Paramètres → Infos serveur**.

## Mettre à jour les clients {#updating-clients}

`GET /pairing/update` renvoie le script de mise à jour du client. Exécutez-le en tant que root sous Linux ou en tant qu’administrateur sous Windows,
sur l’appareil ou en tant que commande à distance. Le plus simple est l’élément intégré **Client update** de la
**Bibliothèque de scripts** : exécutez-le sur un appareil, sur un groupe d’appareils ou sur tous.

À la main sous Linux :

```shell
curl -fsSL https://procy.sh/pairing/update -o rport-update.sh && sudo sh rport-update.sh -n -m
```

Sous Windows :

```powershell
Invoke-WebRequest -UseBasicParsing https://procy.sh/pairing/update -OutFile rport-update.ps1
powershell -ExecutionPolicy Bypass -File .\rport-update.ps1 -m
```

Sur un serveur auto-hébergé, utilisez l’adresse de votre propre serveur au lieu de `https://procy.sh`.

Sur un appareil qui dispose de [`procy`](/docs/devices/procy-on-a-device/), `procy service update` fait la même chose : il télécharge
le script de mise à jour depuis le serveur à partir duquel l’appareil a été installé et l’exécute comme le fait l’élément **Client update**.

```shell
procy service update
procy service update --status
```

Sous Windows, `procy service update` demande les droits d’administrateur lorsque vous l’exécutez dans un terminal. Ajoutez
`--server https://procy.sh` (ou l’adresse de votre propre serveur) sur un appareil installé avant l’arrivée de `procy`, jusqu’à sa
première mise à jour. L’élément de la bibliothèque et les commandes ci-dessus continuent de fonctionner tels quels.

La page Appareils considère un client comme obsolète lorsqu’il est plus ancien que le client le plus récent de votre parc ou que la
version publiée sur le canal stable de votre site de téléchargement (`<downloads_url>/rport/stable/VERSION`, celle
qu’installe le script de mise à jour), la plus récente des deux étant retenue. Le serveur lit ce fichier toutes les 10 minutes.

La mise à jour est supervisée, de sorte qu’une mise à jour ratée ne rend pas un appareil injoignable :

1. Le script télécharge le dernier client, le vérifie par rapport à `SHA256SUMS` et sauvegarde le programme actuel,
   `rport.conf` et `procy` (si un programme d’installation ou une mise à jour l’a placé là). Les téléchargements qui échouent à cause de la
   connexion ou d’une erreur temporaire du serveur sont retentés, pendant 100 secondes au total au maximum. Un fichier manquant ou une
   somme de contrôle erronée met fin à la mise à jour immédiatement ; le client continue de tourner sans changement.
2. Un superviseur, lancé séparément du client (une unité `systemd-run` sous Linux, une tâche s’exécutant en tant que SYSTEM sous
   Windows), arrête le client, installe la nouvelle version et le redémarre. Lorsque le nouveau paquet contient `procy`, le
   superviseur l’installe dans la même étape, à côté du client (`/usr/local/bin/procy`,
   `C:\Program Files\rport\procy.exe`), sauf si un autre programme portant ce nom s’y trouve déjà.
3. Le nouveau client doit se connecter au serveur dans les 120 secondes et continuer de tourner 20 secondes de plus. Sinon, le
   superviseur restaure le programme et la configuration précédents et redémarre le client. Il restaure aussi le
   `procy` précédent, ou le supprime si l’appareil ne l’avait pas auparavant.

Exécuté comme commande à distance, le script rend la main dès que le superviseur a démarré, et le client redémarre quelques
secondes plus tard. Le résultat se trouve dans `/var/lib/rport-update/status.json` sous Linux et
`C:\Program Files\rport\update\status.json` sous Windows, à côté d’un `update.log`. Windows consigne aussi dans le
journal d’événements Application (source `rport-update`). `status` vaut `success`, `rolled_back` ou `rollback_failed`.
`procy service update --status` affiche le même résultat, et son code de sortie permet de les distinguer (voir
[codes de sortie](/docs/devices/procy-on-a-device/#exit-codes)).

Utilisez `-t` pour le canal instable. Pour installer un paquet précis, passez `-z <url or file>` sous Linux (`tar.gz`, `deb`
ou `rpm` ; définissez `PKG_SHA256` pour le vérifier) ou `-pkgUrl <url or file>` sous Windows. Exécutez le script avec `-h` pour voir toutes les
options.

{{< hint type=note >}}
Les versions de Windows antérieures à Windows 11 et Server 2022 ne peuvent pas utiliser TLS 1.3. Sur un serveur auto-hébergé avec de tels appareils, laissez
`tls_min` dans `[api]` à sa valeur par défaut, `"1.2"`. Avec `"1.3"`, ils ne peuvent télécharger ni le programme d’installation, ni le script de mise à jour, ni
le client.
{{< /hint >}}

## Faire passer les clients à une nouvelle adresse de serveur (auto-hébergé) {#moving-clients-to-a-new-server-address-self-hosted}

Les clients se connectent au `server` indiqué dans leur `rport.conf`, et essaient les `fallback_servers` lorsqu’il est injoignable. Pour les faire passer
à une nouvelle adresse, par exemple après un changement de domaine, gardez l’ancienne adresse en service jusqu’à ce que tous les clients aient migré :

1. Faites pointer les nouveaux noms vers le serveur et listez-les dans `[server] url` dans `rportd.conf`, en premier celui que les clients doivent utiliser
   en priorité. Les autres deviennent les serveurs de repli des clients :

   ```toml
   [server]
     url = ["http://connect.example.com", "http://eu.connect.example.com"]
   ```

   Redémarrez `rportd`. Les nouvelles commandes d’installation utilisent désormais la première URL.
2. Exécutez l’élément intégré **Switch server** de la bibliothèque sur quelques clients de test, puis sur les autres. Il ne modifie que
   `server` et `fallback_servers` dans la section `[client]` et redémarre le client sous le même superviseur qu’une
   mise à jour : si le client ne se reconnecte pas dans les deux minutes, le `rport.conf` précédent est restauré. Le résultat se trouve
   dans le même `status.json`.
3. Suivez la progression. Chaque appareil affiche le nom d’hôte avec lequel il s’est connecté : **Connecté via** dans l’onglet Vue d’ensemble
   de l’appareil, `connected_host` dans l’API :

   ```text
   GET /api/v1/clients?fields[clients]=id,name,connected_host,disconnected_at
   ```

   Un client a migré lorsque son `connected_host` est l’un des nouveaux noms. Un `connected_host` vide signifie que le client
   ne s’est pas connecté depuis que le serveur a commencé à l’enregistrer : considérez-le comme non migré. Les clients hors ligne gardent le nom de
   leur dernière connexion jusqu’à ce qu’ils reviennent et soient basculés.
4. Laissez l’ancien nom pointer vers le serveur jusqu’à ce que tous les clients affichent un nouveau nom, plus un délai de grâce pour les appareils qui
   sont rarement en ligne.
