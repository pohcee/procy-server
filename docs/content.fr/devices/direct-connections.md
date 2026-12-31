---
title: "Connexions directes"
weight: 28
slug: direct-connections
source_hash: 7f408a1c67f4037f15a0c71d9ce72e712eb020ce89e7d3ef0bf5ff9a3f146739
---
{{< toc >}}

{{< hint type=note >}}
**Bêta.** Les connexions directes nécessitent la version 0.52.0 ou ultérieure du client Procy.
{{< /hint >}}

Cette page s’adresse aux administrateurs informatiques et réseau d’un site où une application web utilise des connexions
directes. Elle explique ce que c’est, ce que le pare-feu doit laisser passer et ce que cela ouvre.

## À quoi elles servent {#what-they-are-for}

Certaines applications web affichent ou chargent des données conservées sur un ordinateur de votre site : l’**appareil**.
Sans connexion directe, ces données font un détour par un serveur sur Internet. Avec elle, le navigateur d’une personne et
l’appareil les échangent directement, chiffrées de bout en bout. Si les deux sont dans le même réseau, les données y restent.
Le navigateur peut alors demander une fois à la personne si la page peut accéder aux appareils du réseau local.

Procy est le logiciel de l’appareil qui rend cela possible. Son serveur ne fait que mettre en relation le navigateur et
l’appareil : il transmet une courte demande et sa réponse. **Les données elles-mêmes ne passent jamais par Procy.**

Quand les deux ne peuvent pas se joindre directement, il n’y a pas de connexion directe, et le navigateur l’apprend après
10 à 12 secondes. L’application utilise alors son autre voie, si elle en a une. Renseignez-vous auprès de son fournisseur.

## Devez-vous changer quelque chose ? {#do-you-need-to-change-anything}

Souvent non. Le navigateur et l’appareil demandent tous deux leur adresse extérieure à un serveur sur Internet (cela
s’appelle STUN), puis s’envoient des paquets depuis l’intérieur. La plupart des routeurs laissent entrer les réponses : il
n’y a donc rien à ouvrir.

Cela ne fonctionne pas quand le routeur ou le pare-feu utilise **un autre port extérieur pour chaque destination** (on parle
aussi de NAT symétrique), ce qui est courant dans les réseaux d’entreprise. Redirigez alors un port vers l’appareil, comme
décrit plus bas.

## Ce que le pare-feu doit laisser passer {#what-the-firewall-must-let-through}

**En sortie**, depuis l’appareil et les navigateurs :

| Depuis | Destination | Port | Pourquoi |
| --- | --- | --- | --- |
| Appareil | `connect.procy.sh` | TCP 80 ou 443 | La connexion de l’appareil à Procy, voir les [exigences réseau](/docs/hosted/network-requirements/#devices-the-procy-client) |
| Navigateurs | `procy.sh` | TCP 443 | La mise en relation |
| Appareil et navigateurs | les serveurs STUN des réglages de l’appareil | UDP, en général 3478 | Connaître l’adresse extérieure |
| Appareil et navigateurs | toutes | UDP, tous les ports | La connexion directe elle-même |

**En entrée**, seulement si vous redirigez un port :

| Règle | Valeur |
| --- | --- |
| Protocole | UDP |
| Port extérieur | un port de votre choix, par exemple 7651 |
| Rediriger vers | l’adresse intérieure de l’appareil, son `udp_port` |
| Sources autorisées | toutes les adresses : les navigateurs peuvent être n’importe où |

- Le pare-feu de l’appareil lui-même doit aussi laisser entrer ce port, voir les [exemples](#examples).
- La règle doit aussi couvrir ce que l’appareil **envoie** depuis ce port : cela doit sortir avec l’adresse et le port
  extérieurs qui sont redirigés. La plupart des routeurs le font d’eux-mêmes pour un port redirigé. Sur un site qui a
  plusieurs adresses extérieures, vous devrez peut-être le régler explicitement, avec une règle de NAT sortant (source) pour
  ce port.
- En IPv6, rien n’est redirigé. Si votre pare-feu bloque l’IPv6 entrant, vous pouvez ouvrir le même port UDP vers l’appareil.

## Ce que le port ouvert expose {#what-the-open-port-exposes}

- **Il ne répond qu’aux connexions annoncées.** Une connexion doit d’abord être annoncée par Procy, avec un laissez-passer que
  l’application a signé pour un seul navigateur et pour ce seul appareil, et qui expire en quelques minutes. Tout ce qui
  arrive d’autre sur le port ne reçoit aucune réponse : un scan de ports ne peut pas savoir qu’il y a quelque chose.
- **Il ne mène qu’à un seul programme.** Les réglages de l’appareil désignent l’unique programme local que les navigateurs
  atteignent. Ni un navigateur, ni le laissez-passer de l’application, ni le serveur de Procy ne peuvent choisir un autre
  programme, un autre port ou un autre ordinateur.
- **Il ne donne aucun accès de maintenance.** L’accès à distance à l’appareil avec Procy utilise une autre connexion, que
  l’appareil ouvre depuis l’intérieur. Les connexions directes ont leur propre processus.
- **Tout est chiffré** entre le navigateur et l’appareil, et chacun vérifie la clé de l’autre.
- **Les journaux** ne contiennent ni adresses de navigateurs, ni laissez-passer, ni aucune des données.

Ce qu’une personne peut voir ou faire dépend de l’application, comme sans connexion directe.

## Les réglages {#the-settings}

Ils se trouvent dans la section `[direct]` du fichier de configuration du client : `/etc/rport/rport.conf` sous Linux,
`C:\Program Files\rport\rport.conf` sous Windows. Le fournisseur de l’application vous donne `target`, `keys` et `stun`.

| Réglage | Par défaut | Effet |
| --- | --- | --- |
| `enabled` | `false` | Active les connexions directes |
| `target` | aucun, obligatoire | Le programme de l’appareil que les navigateurs atteignent. Une adresse sur l’appareil lui-même, par exemple `127.0.0.1:8090` |
| `keys` | aucun, obligatoire | Les clés publiques de l’application, sous la forme `'ID:KEY'`. L’appareil ne laisse entrer personne sans un laissez-passer signé avec l’une d’elles |
| `stun` | aucun | Les serveurs qui indiquent à l’appareil son adresse extérieure, sous la forme `'NAME:PORT'` |
| `udp_port` | un port libre quelconque | Le port de l’appareil vers lequel vous redirigez. Non défini : rien n’a besoin d’être redirigé |
| `outside_port` | le même que `udp_port` | Le port redirigé à l’extérieur, si c’en est un autre |
| `outside_addresses` | ce que voit le serveur STUN | Vos adresses IP extérieures depuis lesquelles le port est redirigé |
| `program_group` | aucun | Le groupe du programme, voir [plus bas](#the-programs-access). Sous Windows, aussi un utilisateur |
| `max_browsers` | `16` | Le nombre maximal de navigateurs connectés en même temps |
| `idle` | `'15m'` | La durée pendant laquelle une connexion inutilisée reste ouverte |
| `listen` | `'127.0.0.1:7650'` | Où les programmes de l’appareil consultent les connexions. Uniquement une adresse sur l’appareil lui-même |
| `dir` | le dossier `direct` dans `data_dir` | Contient la clé de l’appareil et `program.json`, qui indique au programme son adresse et son secret |

Redémarrez le client après une modification. Une erreur dans la section désactive les connexions directes, et le journal du
client dit ce qui ne va pas. Tout le reste continue de fonctionner.

**Plusieurs adresses extérieures ou lignes Internet :** indiquez dans `outside_addresses` chaque adresse depuis laquelle le
port est redirigé. Sinon, l’appareil n’annonce que celle par laquelle il sort, qui peut être différente de celle qui est
redirigée.

### L’accès du programme {#the-programs-access}

Le programme de l’appareil lit son adresse et son secret dans `program.json`. Les administrateurs peuvent lire ce fichier. Un
programme exécuté par un autre utilisateur y accède grâce à `program_group`. Sous Linux, le dossier du client est fermé aux
autres : donnez donc aux fichiers un dossier à eux, ici pour un programme du groupe `example-app` :

```sh
sudo usermod -aG example-app rport
sudo install -d -o rport -g example-app -m 750 /var/lib/procy-direct
```

```toml
  dir = '/var/lib/procy-direct'
  program_group = 'example-app'
```

## Exemples {#examples}

### Linux {#linux}

Dans `/etc/rport/rport.conf` :

```toml
[direct]
  enabled = true
  target = '127.0.0.1:8090'
  keys = ['2026-a:11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo']
  stun = ['stun.example.com:3478']
  udp_port = 7651
  outside_addresses = ['203.0.113.10']
```

Ouvrez ensuite le port sur l’appareil et redémarrez le client :

```sh
sudo ufw allow 7651/udp                                                         # Ubuntu, Debian with ufw
sudo firewall-cmd --permanent --add-port=7651/udp && sudo firewall-cmd --reload # Red Hat and others with firewalld
sudo systemctl restart rport
```

### Windows {#windows}

La même section va dans `C:\Program Files\rport\rport.conf`. Ensuite, dans PowerShell en tant qu’administrateur :

```powershell
New-NetFirewallRule -DisplayName 'Direct connections' -Direction Inbound -Action Allow `
  -Protocol UDP -LocalPort 7651 -Program 'C:\Program Files\rport\rport.exe'
Restart-Service rport
```

### Deux appareils derrière un même routeur {#two-devices-behind-one-router}

Chaque appareil a besoin de son propre port extérieur. Le port sur l’appareil peut être le même :

| Extérieur | Redirigé vers | Réglages de cet appareil |
| --- | --- | --- |
| `203.0.113.10`, UDP 7651 | `10.1.0.2`, UDP 7651 | `udp_port = 7651` |
| `203.0.113.10`, UDP 7652 | `10.1.0.3`, UDP 7651 | `udp_port = 7651` et `outside_port = 7652` |

L’application indique quel appareil un navigateur doit atteindre. Une page peut être connectée à plusieurs à la fois.

## Vérifier que cela fonctionne {#check-that-it-works}

**1. Le client.** Après un redémarrage, son journal (`/var/log/rport/rport.log`, `C:\Program Files\rport\rport.log`) contient
une ligne avec `direct:` et `msg=ready`. S’il indique `Direct connections are off`, la raison se trouve à côté.

**2. Le port redirigé.** Un scanner de ports ne peut pas le vérifier, car le port ne répond pas. Regardez plutôt sur
l’appareil si des paquets arrivent. Sous Linux :

```sh
sudo tcpdump -n -i any udp port 7651
```

Envoyez ensuite quelque chose depuis **l’extérieur** de votre réseau, par exemple depuis un ordinateur sous Linux :

```sh
echo test | nc -u -w1 203.0.113.10 7651
```

Le paquet doit apparaître sur l’appareil. Il n’y a pas de réponse, et c’est normal.

**3. Une connexion.** Ouvrez l’application depuis l’extérieur de votre réseau et utilisez-la. Affichez ensuite les connexions
sur l’appareil :

```sh
S=$(sudo sed -n 's/.*"secret": *"\([^"]*\)".*/\1/p' /var/lib/rport/direct/program.json) # or in your dir
curl -s -H "Authorization: Bearer $S" http://127.0.0.1:7650/v1/connections
```

Une connexion dont `links` est supérieur à 0 est ouverte. Celles qui se sont terminées dans la dernière heure figurent aussi
dans la liste.

| Ce que vous voyez | Raison probable |
| --- | --- |
| Aucune ligne avec `msg=ready` | `enabled` n’est pas `true`, ou le client est antérieur à 0.52.0 |
| Le paquet de test n’arrive pas | La règle de redirection, ou un pare-feu devant l’appareil |
| Le paquet arrive, mais il n’y a pas de connexion | Le pare-feu de l’appareil, un `outside_port` ou des `outside_addresses` incorrects, ou une règle de sortie manquante |
| Cela ne fonctionne que depuis certains endroits | L’autre réseau bloque l’UDP. L’application y utilise son autre voie |

## Pour les développeurs d’une application {#for-developers-of-an-application}

L’application signe les laissez-passer, et ses pages utilisent un petit module JavaScript. Le protocole, le module et le
format des laissez-passer sont décrits
[avec le code source](https://github.com/pohcee/procy-server/blob/main/share/direct/PROTOCOL.md). Un administrateur de
l’organisation Procy définit les clés de l’application et les adresses de ses pages avec l’[API](https://procy.sh/docs/api/) :
`PUT /organization/direct`.
