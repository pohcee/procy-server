---
title: "Exigences réseau : pare-feu et proxy pour procy.sh"
weight: 60
slug: network-requirements
source_hash: 7f59239a2a6d1921228f3b74918d8efec93ae3f7e55a4928eb04472dc025a9f3
---
{{< toc >}}

Cette page indique ce que votre pare-feu, votre proxy ou votre liste d’autorisation doit laisser passer pour Procy hébergé sur `procy.sh`. Elle s’adresse aux
administrateurs informatiques et réseau des sites où se trouvent vos appareils et vos utilisateurs. Si vous exploitez votre propre serveur Procy, les
mêmes règles s’appliquent avec les noms et les ports de votre serveur.

Tout est **sortant** depuis votre réseau. Procy n’a jamais besoin d’un port entrant ni d’une redirection de port de votre côté :
l’appareil se connecte vers l’extérieur et garde la connexion ouverte. La seule exception est facultative : pour les
[connexions directes](/docs/devices/direct-connections/), un site dont le routeur est strict peut rediriger un port UDP vers un appareil.

## Appareils (le client Procy) {#devices-the-procy-client}

Chaque appareil qui exécute le client a besoin de :

| Destination | Port | Pourquoi |
| --- | --- | --- |
| `connect.procy.sh` | TCP 80 (ou 443) | La connexion de l’appareil à Procy (un WebSocket de longue durée). |
| `us-central1.connect.procy.sh` | TCP 80 | Repli régional, utilisé si `connect.procy.sh` est injoignable (lorsqu’il est défini comme serveur de repli). |
| `us-east1.connect.procy.sh` | TCP 80 | Repli régional (lorsqu’il est défini comme serveur de repli). |
| `procy.sh` | TCP 443 | Installation et mise à jour du client (`https://procy.sh/downloads/...`) et appairage. |

Pendant l’installation, les programmes d’installation Linux et Windows interrogent aussi `ip-api.com` (TCP 80) pour connaître la ville et le pays de l’appareil,
afin de les définir comme [libellés](/docs/devices/attributes/). Si cela échoue, l’appareil n’a simplement pas de libellés de localisation.

**Ports 80 et 443 :** les clients se connectent normalement à `connect.procy.sh:80`. Là où seul le HTTPS est autorisé en sortie, définissez
`https://connect.procy.sh` (port 443) comme serveur du client. Le client vérifie dans les deux cas l’empreinte de la clé propre du serveur,
si bien qu’en pratique le port 80 n’est pas moins sûr.

**Proxys web et inspection TLS :** la connexion est un WebSocket. Un proxy doit autoriser l’`Upgrade` HTTP vers WebSocket
et ne doit pas couper les connexions de longue durée ; le client se reconnecte de lui-même après une coupure, mais chaque coupure interrompt les
sessions en cours. Si votre proxy inspecte le TLS, excluez `connect.procy.sh` de l’inspection, ou utilisez le port 80.

### Stockage cloud {#cloud-storage}

Les appareils qui ont des [copies ou des lecteurs cloud](/docs/remote-access/cloud-storage/) accèdent eux-mêmes à Google. Le contenu des fichiers passe
directement entre l’appareil et le bucket, pas par Procy :

| Destination | Port | Pourquoi |
| --- | --- | --- |
| `storage.googleapis.com` | TCP 443 | Lecture et écriture du bucket. |
| `oauth2.googleapis.com` | TCP 443 | Seulement pour les emplacements avec l’accès propre de l’appareil (son fichier de clé ou les identifiants gcloud). |
| `169.254.169.254` | TCP 80 | Uniquement sur une VM Google Cloud qui utilise son propre compte de service (le serveur de métadonnées ; jamais via un proxy). |
| le serveur de fichiers du lecteur partagé | TCP 445 | Uniquement pour une copie d’un lecteur partagé enregistré dans Procy, que l’appareil lit en SMB. |

Les copies passent par le réglage de proxy du client (`[client] proxy`) s’il en a un. Si votre proxy inspecte le TLS, excluez
`storage.googleapis.com` de l’inspection.

## Personnes qui utilisent l’interface web et procy {#people-using-the-web-interface-and-procy}

Les ordinateurs des personnes qui gèrent les appareils ont besoin de :

| Destination | Port | Pourquoi |
| --- | --- | --- |
| `procy.sh` | TCP 443 | L’interface web, l’API, cette documentation et les commandes `procy`. |
| `accounts.google.com` | TCP 443 | Uniquement pour la connexion avec Google. |
| `login.microsoftonline.com` | TCP 443 | Uniquement pour la connexion avec Microsoft. |
| `usc1-1.connect.procy.sh`, `use1-1.connect.procy.sh` | TCP 20000–30000 | Uniquement pour les tunnels de port (voir ci-dessous). |
| `storage.googleapis.com` | TCP 443 | Uniquement pour le [stockage partagé](/docs/remote-access/shared-storage/) comme lecteur (`procy mount shared`) : ses fichiers passent directement entre l’ordinateur et Google. |

L’interface web et les [commandes `procy`](/docs/remote-access/connecting-with-procy/) (`procy forward`,
`procy connect`, `procy ssh`, `scp`, `rsync`, `sshfs` et `rdp`) n’ont besoin que du port sortant 443. Elles fonctionnent à travers un
proxy HTTPS qui autorise les WebSockets ; voir [proxys](/docs/remote-access/connecting-with-procy/#proxies).

Les ports 20000–30000 ne sont nécessaires que pour les [tunnels de port](/docs/remote-access/managing-tunnels/) : un tunnel s’ouvre sur le
serveur qui gère l’appareil, sur un port de cette plage ; son lien indique lequel. Lorsque vous ouvrez un tunnel, vous pouvez le restreindre
à votre propre adresse (la liste d’accès du tunnel). Faites-le pour tout ce qui est sensible.

Si votre organisation a désactivé les [ports publics](/docs/hosted/organizations/#public-ports), personne n’a besoin de cette plage : il n’y a
pas de tunnels de port, et tout passe par le port 443. L’UDP vers un appareil est la seule chose qui nécessite un tunnel de port.

Ceci concerne les ordinateurs des personnes. Les appareils eux-mêmes se connectent toujours comme décrit
[plus haut](#devices-the-procy-client), sur le port 80 ou 443.

## Connexions directes {#direct-connections}

Les [connexions directes](/docs/devices/direct-connections/) vont directement entre deux appareils, ou entre l’ordinateur ou le
navigateur d’une personne et un appareil, sans passer par Procy. Elles sont facultatives, et désactivées tant qu’un administrateur
de votre organisation ne les active pas pour un tunnel ou pour `procy`. Les deux extrémités ont alors aussi besoin, en sortie, de :

| Destination | Port | Pourquoi |
| --- | --- | --- |
| `us-central1.connect.procy.sh`, `us-east1.connect.procy.sh` | UDP 3478 | Connaître sa propre adresse extérieure (STUN). Ne transporte aucune donnée. |
| l’autre extrémité, donc n’importe quelle adresse | UDP, tous les ports | La connexion elle-même, chiffrée de bout en bout. |

Si ce n’est pas autorisé, ou si les routeurs des deux côtés sont stricts, un port UDP peut être
[redirigé vers l’appareil](/docs/devices/direct-connections/#forward-a-port). Sans voie directe, les tunnels entre appareils et
`procy` peuvent passer par Procy comme toujours.

## Si votre pare-feu n’autorise que des adresses IP {#if-your-firewall-allows-ip-addresses-only}

Préférez des règles par nom d’hôte : les adresses peuvent changer lorsque Procy ajoute des régions. Si votre équipement ne peut autoriser que des
adresses, voici les adresses actuelles :

| Nom | Adresse |
| --- | --- |
| `connect.procy.sh`, `procy.sh` | `34.149.36.189` (équilibreur de charge global de Google ; une seule adresse dans le monde entier) |
| `us-central1.connect.procy.sh`, `usc1-1.connect.procy.sh` | `35.232.37.46` |
| `us-east1.connect.procy.sh`, `use1-1.connect.procy.sh` | `34.26.223.147` |

Ces adresses sont statiques. Consultez cette page lorsqu’un appareil ne se connecte plus après une modification du pare-feu.

## E-mails de Procy {#email-from-procy}

Les e-mails d’inscription, d’invitation et de notification proviennent de `procy@procy.sh` via Google Workspace (SPF, DKIM et
DMARC sont configurés pour `procy.sh`). Si votre filtre de messagerie les retient, autorisez cet expéditeur. Les questions vont à
[support@procy.sh](mailto:support@procy.sh) ; les signalements de sécurité à [security@procy.sh](mailto:security@procy.sh).

## Vérification depuis un appareil {#checking-from-a-device}

Depuis le réseau de l’appareil :

```sh
# Linux / macOS : un 404 signifie que la connexion fonctionne (le serveur répond 404 aux simples requêtes web).
curl -s -o /dev/null -w '%{http_code}\n' http://connect.procy.sh/
curl -s -o /dev/null -w '%{http_code}\n' https://connect.procy.sh/
```

```powershell
# Windows
Test-NetConnection connect.procy.sh -Port 80
Test-NetConnection connect.procy.sh -Port 443
```

Si ces tests échouent alors que d’autres sites web fonctionnent, votre pare-feu ou votre proxy bloque Procy : autorisez les destinations ci-dessus.
